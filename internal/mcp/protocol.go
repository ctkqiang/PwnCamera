// Package mcp 实现 pwncamera 的 Model Context Protocol 服务端。
//
// 目标：让 Claude Desktop / Cursor / 自建 agent 之类的 LLM 客户端
// 通过标准 MCP stdio 通道调用 pwncamera 的能力（发现设备、ONVIF 枚举、
// RTSP 探测、抓拍、态势评估与整改复测对比等），而不需要模型自己去拼 shell 命令。
//
// 协议要点（MCP stdio transport）：
//   - 每条 JSON-RPC 2.0 报文一行，行内不允许有裸换行；
//   - 只允许 stdout 写协议报文，日志一律走 stderr；
//   - 支持 tools（含 ToolAnnotations / structuredContent / image）、resources、prompts 与 logging/setLevel。
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// JSON-RPC 2.0 & MCP 错误码。
const (
	CodeParseError       = -32700
	CodeInvalidRequest   = -32600
	CodeMethodNotFound   = -32601
	CodeInvalidParams    = -32602
	codeInternalError    = -32603
	CodeResourceNotFound = -32002
)

// defaultMaxOutputBytes 限制单次工具返回给 LLM 的最大文本字节数，防止巨型扫描输出撑爆上下文窗口。
const defaultMaxOutputBytes = 512 << 10

// 支持的协议版本（新到旧）。客户端请求哪个就回哪个，未知版本回最新的。
var supportedProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// validLogLevels 是 MCP 规范沿用的 RFC 5424 日志级别集合。
var validLogLevels = map[string]bool{
	"debug":     true,
	"info":      true,
	"notice":    true,
	"warning":   true,
	"error":     true,
	"critical":  true,
	"alert":     true,
	"emergency": true,
}

// sensitiveLogKeys 是在 -v 报文日志里需要脱敏的字段名（小写）。
var sensitiveLogKeys = map[string]bool{
	"password":       true,
	"onvif_password": true,
	"rtsp_password":  true,
	"pass":           true,
	"authorization":  true,
	"token":          true,
	"secret":         true,
}

// request 是入站报文。通知（notification）没有 id。
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (r request) isNotification() bool {
	trimmed := bytes.TrimSpace(r.ID)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// response 是出站报文。
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *responseError  `json:"error,omitempty"`
}

type responseError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Options 控制 MCP 服务端的日志与护栏选项。
type Options struct {
	// Verbose 输出逐条报文原文与工具输出预览（对应 -v / --verbose）。
	Verbose bool
	// Scope 可选覆盖授权边界表达式（测试与嵌入式调用使用）。
	Scope string
	// AuditLog 可选覆盖 JSONL 审计日志路径。
	AuditLog string
	// MaxOutputBytes 限制单次工具文本输出的最大字节数；<= 0 使用默认值（512KB）。
	MaxOutputBytes int
}

// requestMeta 记录当前报文，供响应日志复用（服务端顺序处理，用字段足够）。
type requestMeta struct {
	method  string
	id      string
	Tool    string
	started time.Time
}

// server 持有的运行状态。
type server struct {
	input  *bufio.Reader
	output *bufio.Writer
	log    *eventLog

	writeMu sync.Mutex

	verbose        bool
	logLevel       string
	maxOutputBytes int
	messages       int
	errors         int
	current        requestMeta

	tools       map[string]Tool
	prompts     map[string]promptDefinition
	initialized bool
	clientInfo  string
}

// Serve 在给定的读写流上跑 MCP 服务，直到输入关闭。
//
// 生产入口：stdin/stdout；测试入口：内存管道。
func Serve(input io.Reader, output io.Writer, logger io.Writer) error {
	return ServeWithOptions(input, output, logger, Options{})
}

// ServeWithOptions 与 Serve 相同，但可以打开详细日志与护栏选项。
//
// 日志只写 stderr：stdout 是 JSON-RPC 通道，客户端会按行解析，
// 多一个字节都会破坏握手（这一点在 MCP 日志改造时最容易踩到）。
func ServeWithOptions(input io.Reader, output io.Writer, logger io.Writer, options Options) error {
	return ServeContext(context.Background(), input, output, logger, options)
}

// ServeContext 与 ServeWithOptions 相同，额外支持通过 ctx 优雅停止循环。
func ServeContext(ctx context.Context, input io.Reader, output io.Writer, logger io.Writer, options Options) error {
	if logger == nil {
		logger = io.Discard
	}

	// MCP 没有终端：禁止读 stdin 的交互提示，也禁止任何「自动确认」残留；
	// 退出时恢复原有交互状态，避免污染同进程测试。
	previousInteractive := utilities.Interactive()
	utilities.SetInteractive(false)
	utilities.SetAutoConfirm(false)
	defer func() {
		utilities.SetAutoConfirm(false)
		utilities.SetInteractive(previousInteractive)
		common.SetGlobalRateLimit(0)
	}()

	previousSource := storage.AuditSource()
	storage.SetAuditSource("mcp")
	defer storage.SetAuditSource(previousSource)

	if strings.TrimSpace(options.Scope) != "" {
		policy, Err := storage.ParseScopeSpec(options.Scope, "MCP 选项")
		if Err != nil {
			return Err
		}

		previousScope := storage.ActiveScope()
		storage.SetActiveScope(policy)
		defer storage.SetActiveScope(previousScope)
	}

	if strings.TrimSpace(options.AuditLog) != "" {
		previousAudit := storage.ActiveAuditLogPath()
		storage.SetActiveAuditLogPath(storage.ResolveAuditLogPath(options.AuditLog))
		defer storage.SetActiveAuditLogPath(previousAudit)
	}

	maxOutputBytes := options.MaxOutputBytes
	if maxOutputBytes <= 0 {
		maxOutputBytes = defaultMaxOutputBytes
	}

	logLevel := "info"
	if options.Verbose {
		logLevel = "debug"
	}

	instance := &server{
		input:          bufio.NewReaderSize(input, 1<<20),
		output:         bufio.NewWriterSize(output, 1<<20),
		log:            newEventLog(logger, logStdioChannel),
		verbose:        options.Verbose,
		logLevel:       logLevel,
		maxOutputBytes: maxOutputBytes,
		tools:          buildTools(),
		prompts:        buildPrompts(),
	}

	instance.logStart()

	if instance.isVerbose() {
		instance.logVerbose("工具清单: %s", strings.Join(instance.toolNames(), ", "))
	}

	return instance.loop(ctx)
}

// logStart 输出 START 行：版本、传输、规模与边界一次说清。
//
// 排障时第一眼看的就是这一行——它能回答「起的是哪个二进制、暴露了多少
// 工具、有没有授权边界、审计日志落在哪」。
func (s *server) logStart() {
	scope := "none"
	if policy := storage.ActiveScope(); policy != nil {
		scope = policy.Summary()
	}

	audit := "none"
	if path := storage.ActiveAuditLogPath(); path != "" {
		audit = path
	}

	logMode := "info"
	if s.isVerbose() {
		logMode = "debug"
	}

	s.log.emit(logStart,
		"pwncamera %s transport=stdio protocol=%s tools=%d resources=%d templates=%d prompts=%d log=%s scope=%s audit=%s max_output=%s",
		serverVersion(),
		supportedProtocolVersions[0],
		len(s.tools),
		len(s.resourceList()),
		len(s.resourceTemplateList()),
		len(s.prompts),
		logMode,
		logValue(scope),
		logValue(audit),
		logSize(s.maxOutputBytes),
	)

	s.log.emit(logWarn, "authorized targets only; destructive tools require confirm=true")
}

func (s *server) isVerbose() bool {
	return s.verbose || s.logLevel == "debug"
}

// loop 逐行读报文、逐条应答。
//
// 顺序处理而不是并发：工具调用里可能有扫描、探测等长任务，并发会让
// 输出顺序与模型预期不符；MCP 客户端本身也是「一次调用等一个结果」。
func (s *server) loop(ctx context.Context) error {
	for {
		if ctx != nil && ctx.Err() != nil {
			s.logExit("context canceled")
			return nil
		}

		line, Err := s.input.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				if handleErr := s.handleLine(trimmed); handleErr != nil {
					return handleErr
				}
			}
		}

		if errors.Is(Err, io.EOF) {
			s.logExit("eof")
			return nil
		}

		if Err != nil {
			s.logExit("read error")
			s.log.emit(logWarn, "read stdin failed: %v", Err)
			return Err
		}
	}
}

// logExit 输出 EXIT 行：原因、报文数、错误数与进程总耗时。
func (s *server) logExit(reason string) {
	s.log.emit(logExit, "reason=%s messages=%d errors=%d duration=%s",
		reason, s.messages, s.errors, logDuration(s.log.elapse()))
}

// handleLine 处理一条报文。
func (s *server) handleLine(line []byte) error {
	started := time.Now()
	// 每次先清空上一条报文的元数据，避免解析失败时错误日志串用前一次请求的 method/id。
	s.current = requestMeta{started: started}

	// 超长行直接拒绝：避免被畸形输入拖死内存。
	if len(line) > 8<<20 {
		s.log.emit(logWarn, "reject oversized frame bytes=%d limit=%d", len(line), 8<<20)
		return s.writeError(nil, CodeInvalidRequest, "报文超过 8MB 上限", nil)
	}

	// MCP 2025-06-18 起移除 JSON-RPC 批处理数组；遇到数组给出明确错误而非 Go 类型解析报错。
	if len(line) > 0 && line[0] == '[' {
		s.log.emit(logWarn, "reject batch array (single frame per line required)")
		return s.writeError(nil, CodeInvalidRequest, "MCP stdio 传输不支持 JSON-RPC 批处理数组，请逐行发送单条报文", nil)
	}

	var incoming request
	if Err := json.Unmarshal(line, &incoming); Err != nil {
		s.log.emit(logWarn, "parse error err=%q", TruncateLog(Err.Error(), 160))
		return s.writeError(nil, CodeParseError, "JSON 解析失败: "+Err.Error(), nil)
	}

	if incoming.JSONRPC != "2.0" {
		s.log.emit(logWarn, "reject non jsonrpc=2.0 frame=%q", TruncateLog(string(line), 160))
		return s.writeError(incoming.ID, CodeInvalidRequest, "只支持 JSON-RPC 2.0", nil)
	}

	if strings.TrimSpace(incoming.Method) == "" {
		s.log.emit(logWarn, "reject frame without method")
		return s.writeError(incoming.ID, CodeInvalidRequest, "请求缺少 method 字段", nil)
	}

	s.messages++
	s.current = requestMeta{
		method:  incoming.Method,
		id:      formatRequestID(incoming.ID),
		Tool:    requestToolName(incoming),
		started: started,
	}

	s.logIncoming(incoming, line)

	return s.dispatch(incoming)
}

// logIncoming 输出入站请求行。
//
// 默认只为 tools/call 记一行：工具可能跑几分钟，没有「开始」行的话日志会
// 一直停在上一条应答上；握手与列表类方法只在 -v 下逐条记录，避免默认日志
// 变成双倍行数。通知走 NOTIFY（见 logNotify）。
func (s *server) logIncoming(incoming request, line []byte) {
	if incoming.isNotification() {
		// 取消通知由 handleCancelledNotification 记录更完整的字段。
		if incoming.Method != "notifications/cancelled" {
			s.logNotify(incoming)
		}

		return
	}

	if s.isVerbose() || incoming.Method == "tools/call" {
		fields := fmt.Sprintf("id=%s method=%s", s.current.id, incoming.Method)
		if s.current.Tool != "" {
			fields += " name=" + s.current.Tool
		}

		s.log.emit(logInbound, "%s", fields)
	}

	if s.isVerbose() {
		s.logVerbose("frame <- %s", TruncateLog(redactSensitiveLine(line), 1500))
	}
}

// logNotify 记录一条客户端通知。
func (s *server) logNotify(incoming request) {
	fields := "method=" + incoming.Method
	if s.current.Tool != "" {
		fields += " name=" + s.current.Tool
	}

	s.log.emit(logNotify, "%s", fields)
}

// dispatch 按方法名分派。
func (s *server) dispatch(incoming request) error {
	switch incoming.Method {
	case "initialize":
		return s.handleInitialize(incoming)
	case "notifications/initialized", "initialized":
		s.initialized = true
		return nil
	case "notifications/cancelled":
		s.handleCancelledNotification(incoming)
		return nil
	case "ping":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{})
	case "logging/setLevel":
		return s.handleLoggingSetLevel(incoming)
	case "tools/list":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{"tools": s.toolList()})
	case "tools/call":
		return s.handleToolCall(incoming)
	case "resources/list":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{"resources": s.resourceList()})
	case "resources/templates/list":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{"resourceTemplates": s.resourceTemplateList()})
	case "resources/read":
		return s.handleResourceRead(incoming)
	case "prompts/list":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{"prompts": s.promptList()})
	case "prompts/get":
		return s.handlePromptGet(incoming)
	default:
		if incoming.isNotification() {
			return nil
		}

		return s.writeError(incoming.ID, CodeMethodNotFound, "Method not found: "+incoming.Method, nil)
	}
}

// handleCancelledNotification 记录客户端取消通知。
func (s *server) handleCancelledNotification(incoming request) {
	var Params struct {
		RequestID json.RawMessage `json:"requestId"`
		Reason    string          `json:"reason"`
	}

	if len(incoming.Params) > 0 {
		_ = json.Unmarshal(incoming.Params, &Params)
	}

	reqID := formatRequestID(Params.RequestID)

	fields := "method=notifications/cancelled request_id=" + reqID
	if reason := strings.TrimSpace(Params.Reason); reason != "" {
		fields += fmt.Sprintf(" reason=%q", TruncateLog(reason, 160))
	}

	s.log.emit(logNotify, "%s", fields)
}

// handleLoggingSetLevel 实现 MCP logging/setLevel 方法。
func (s *server) handleLoggingSetLevel(incoming request) error {
	if incoming.isNotification() {
		return nil
	}

	if len(incoming.Params) == 0 {
		return s.writeError(incoming.ID, CodeInvalidParams, "logging/setLevel 缺少参数", nil)
	}

	var Params struct {
		Level string `json:"level"`
	}

	if Err := json.Unmarshal(incoming.Params, &Params); Err != nil {
		return s.writeError(incoming.ID, CodeInvalidParams, "参数解析失败: "+Err.Error(), nil)
	}

	level := strings.ToLower(strings.TrimSpace(Params.Level))
	if !validLogLevels[level] {
		return s.writeError(incoming.ID, CodeInvalidParams, "无效的日志级别: "+Params.Level, map[string]any{
			"allowed": []string{"debug", "info", "notice", "warning", "error", "critical", "alert", "emergency"},
		})
	}

	s.logLevel = level
	if level == "debug" {
		s.verbose = true
	}

	return s.writeResult(incoming.ID, map[string]any{"level": level})
}

// handleInitialize 完成协议握手。
func (s *server) handleInitialize(incoming request) error {
	if incoming.isNotification() {
		return nil
	}

	var Params struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
		Capabilities json.RawMessage `json:"capabilities"`
	}

	if len(incoming.Params) > 0 {
		_ = json.Unmarshal(incoming.Params, &Params)
	}

	version := negotiateProtocolVersion(Params.ProtocolVersion)

	clientLabel := strings.TrimSpace(Params.ClientInfo.Name)
	if clientVersion := strings.TrimSpace(Params.ClientInfo.Version); clientVersion != "" {
		clientLabel = strings.TrimSpace(clientLabel + " " + clientVersion)
	}

	if name := strings.TrimSpace(Params.ClientInfo.Name); name != "" {
		s.clientInfo = name
		// 握手后日志通道改成客户端名：多客户端混流时一眼看出是谁在调。
		s.log.setChannel(name)
	}

	s.log.emit(logInit, "client=%q protocol=%s framing=ndjson caps=[%s]",
		clientLabel, version, strings.Join(initializeCapabilities(Params.Capabilities), ","))

	result := map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
			"resources": map[string]any{
				"subscribe":   false,
				"listChanged": false,
			},
			"prompts": map[string]any{"listChanged": false},
			"logging": map[string]any{},
		},
		"serverInfo": map[string]any{
			"name":    "pwncamera",
			"title":   "pwncamera · ONVIF/RTSP 摄像头评估",
			"version": serverVersion(),
		},
		"instructions": serverInstructions,
	}

	return s.writeResult(incoming.ID, result)
}

// negotiateProtocolVersion 优先回客户端请求的版本，未知则回最新支持版本。
func negotiateProtocolVersion(requested string) string {
	for _, version := range supportedProtocolVersions {
		if requested == version {
			return version
		}
	}

	return supportedProtocolVersions[0]
}

// initializeCapabilities 取出客户端 capabilities 的键名（排序），
// 日志里只关心「开了哪些能力」，不展开具体参数。
func initializeCapabilities(raw json.RawMessage) []string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}

	var capabilities map[string]json.RawMessage
	if Err := json.Unmarshal(raw, &capabilities); Err != nil {
		return nil
	}

	names := make([]string, 0, len(capabilities))
	for name := range capabilities {
		names = append(names, name)
	}

	sort.Strings(names)

	return names
}

// handleToolCall 解析参数并执行工具。
func (s *server) handleToolCall(incoming request) error {
	if incoming.isNotification() {
		return nil
	}

	var Params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}

	if len(incoming.Params) == 0 {
		return s.writeError(incoming.ID, CodeInvalidParams, "tools/call 缺少参数", nil)
	}

	if Err := json.Unmarshal(incoming.Params, &Params); Err != nil {
		return s.writeError(incoming.ID, CodeInvalidParams, "参数解析失败: "+Err.Error(), nil)
	}

	toolName := strings.TrimSpace(Params.Name)
	if toolName == "" {
		return s.writeError(incoming.ID, CodeInvalidParams, "tools/call 缺少 name 参数", map[string]any{
			"available": s.toolNames(),
		})
	}

	definition, exists := s.tools[toolName]
	if !exists {
		return s.writeError(incoming.ID, CodeInvalidParams, "未知工具: "+toolName, map[string]any{
			"available": s.toolNames(),
		})
	}

	s.current.Tool = toolName

	toolStarted := time.Now()
	toolRes, callErr := InvokeToolSafely(definition, Params.Arguments)
	isError := callErr != nil

	s.recordToolAudit(toolName, Params.Arguments, toolStarted, callErr)

	Text := toolRes.Text
	if callErr != nil {
		if Text != "" {
			Text += "\n"
		}

		Text += "错误: " + callErr.Error()
	}

	if Text == "" && len(toolRes.extraContent) == 0 {
		Text = "（无输出）"
	}

	truncated := false
	if s.maxOutputBytes > 0 && len(Text) > s.maxOutputBytes {
		Text = truncateOutputBytes(Text, s.maxOutputBytes)
		truncated = true
		toolRes.structuredContent = nil
	}

	// 工具行单独记录：客户端排障时最想看的就是「调了哪个工具、跑了多久、多大输出」。
	elapsed := s.elapsed()

	if callErr != nil {
		s.errors++
		s.log.emit(logError, "id=%s method=tools/call name=%s isError=true msg=%q %s",
			s.current.id, toolName, TruncateLog(callErr.Error(), 200), logDurationBracket(elapsed))
	} else {
		extra := ""
		if len(toolRes.extraContent) > 0 {
			extra = fmt.Sprintf(" +%d attachments", len(toolRes.extraContent))
		}
		if truncated {
			extra += " truncated=true"
		}

		s.log.emit(logResponse, "id=%s method=tools/call name=%s %s%s %s",
			s.current.id, toolName, logSize(len(Text)), extra, logDurationBracket(elapsed))
	}

	if s.isVerbose() {
		s.logVerbose("tool output preview: %s", TruncateLog(strings.ReplaceAll(Text, "\n", " | "), 600))
	}

	content := make([]any, 0, 1+len(toolRes.extraContent))
	if Text != "" {
		content = append(content, map[string]any{"type": "text", "text": Text})
	}
	for _, block := range toolRes.extraContent {
		content = append(content, block)
	}

	result := map[string]any{
		"content": content,
		"isError": isError,
	}

	if !isError && len(toolRes.structuredContent) > 0 {
		result["structuredContent"] = toolRes.structuredContent
	}

	return s.writeResult(incoming.ID, result)
}

// invokeToolSafely 带 panic 恢复与全局状态清理地执行工具，防止单次工具异常拖垮整个 MCP 进程。
func InvokeToolSafely(definition Tool, arguments map[string]any) (res ToolResult, Err error) {
	defer func() {
		common.SetGlobalRateLimit(0)
		utilities.SetVerbose(false)
		if recovered := recover(); recovered != nil {
			Err = fmt.Errorf("工具 %s 发生内部错误: %v", definition.name, recovered)
		}
	}()

	return definition.handler(arguments)
}

// truncateOutputBytes 按 UTF-8 字符边界安全截断超长文本，避免截断多字节中文产生乱码。
func truncateOutputBytes(Text string, limit int) string {
	if len(Text) <= limit {
		return Text
	}

	cut := limit
	for cut > 0 && !utf8.RuneStart(Text[cut]) {
		cut--
	}

	notice := fmt.Sprintf("\n\n...[输出已截断：原始 %d 字节，保留前 %d 字节，可缩小范围或关闭 inventory/deep 后重试]", len(Text), cut)
	return Text[:cut] + notice
}

// writeResult 写一条成功应答。
func (s *server) writeResult(id json.RawMessage, result any) error {
	if Err := s.write(Response{JSONRPC: "2.0", ID: id, Result: result}); Err != nil {
		return Err
	}

	s.logResult(result)

	return nil
}

// writeError 写一条错误应答；id 为空时按规范用 null。
func (s *server) writeError(id json.RawMessage, code int, message string, data any) error {
	if len(bytes.TrimSpace(id)) == 0 {
		id = json.RawMessage("null")
	}

	if Err := s.write(Response{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &responseError{Code: code, Message: message, Data: data},
	}); Err != nil {
		return Err
	}

	method := s.current.method
	if method == "" {
		method = "?"
	}

	requestID := s.current.id
	if requestID == "" {
		requestID = "-"
	}

	s.errors++

	subject := "id=" + requestID + " method=" + method
	if s.current.Tool != "" {
		subject += " name=" + s.current.Tool
	}

	s.log.emit(logError, "%s code=%d %s %s",
		subject, code, TruncateLog(message, 300), logDurationBracket(s.elapsed()))

	if s.isVerbose() {
		s.logVerbose("error data: %s", TruncateLog(toJSON(data), 600))
	}

	return nil
}

// write 序列化并输出一行；所有写操作串行，避免报文交错。
func (s *server) write(payload Response) error {
	encoded, Err := json.Marshal(payload)
	if Err != nil {
		return fmt.Errorf("序列化应答失败: %w", Err)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if _, Err := s.output.Write(encoded); Err != nil {
		return Err
	}

	if Err := s.output.WriteByte('\n'); Err != nil {
		return Err
	}

	return s.output.Flush()
}

// elapsed 返回当前报文的耗时；解析失败的报文没有开始时间，按 0 处理。
func (s *server) elapsed() time.Duration {
	if s.current.started.IsZero() {
		return 0
	}

	return time.Since(s.current.started)
}

// logResult 输出成功应答摘要。
//
// initialize 由 INIT 行记录、tools/call 在 handler 里带工具名与体积记录，
// 这里跳过它们，避免同一次调用出现两行。
func (s *server) logResult(result any) {
	switch s.current.method {
	case "initialize", "tools/call":
		return
	}

	method := s.current.method
	if method == "" {
		method = "?"
	}

	s.log.emit(logResponse, "id=%s method=%s %s %s",
		s.current.id, method, summarizeResult(method, result), logDurationBracket(s.elapsed()))

	if s.isVerbose() {
		s.logVerbose("frame -> %s", TruncateLog(toJSON(result), 1500))
	}
}

// summarizeResult 给不同方法生成一句中文摘要，并在末尾附上应答体积。
func summarizeResult(method string, result any) string {
	size := logSize(len(toJSON(result)))

	document, ok := result.(map[string]any)
	if !ok {
		return "(" + size + ")"
	}

	switch method {
	case "tools/list":
		if tools, ok := document["tools"].([]any); ok {
			return fmt.Sprintf("%d tools (%s)", len(tools), size)
		}

	case "resources/list":
		if resources, ok := document["resources"].([]any); ok {
			return fmt.Sprintf("%d resources (%s)", len(resources), size)
		}

	case "resources/templates/list":
		if templates, ok := document["resourceTemplates"].([]any); ok {
			return fmt.Sprintf("%d templates (%s)", len(templates), size)
		}

	case "resources/read":
		if contents, ok := document["contents"].([]any); ok {
			return fmt.Sprintf("%d contents (%s)", len(contents), size)
		}

	case "prompts/list":
		if prompts, ok := document["prompts"].([]any); ok {
			return fmt.Sprintf("%d prompts (%s)", len(prompts), size)
		}

	case "prompts/get":
		return fmt.Sprintf("prompt generated (%s)", size)

	case "logging/setLevel":
		if level, ok := document["level"].(string); ok {
			return fmt.Sprintf("level=%s (%s)", level, size)
		}

		return fmt.Sprintf("level updated (%s)", size)

	case "ping":
		return "pong"
	}

	return "(" + size + ")"
}

// logVerbose 只在详细模式输出：报文原文、输出预览这类可能很长的内容。
func (s *server) logVerbose(format string, args ...any) {
	if !s.isVerbose() {
		return
	}

	s.log.emit(logDebug, format, args...)
}

// formatRequestID 把 JSON-RPC 的 id 渲染成日志字段。
//
// 数字 id 原样输出（id=1）；字符串 id 保留引号（id="probe-1"），
// 这样日志里一眼能区分「客户端给的是字符串还是序号」。
func formatRequestID(id json.RawMessage) string {
	trimmed := strings.TrimSpace(string(id))
	if trimmed == "" || trimmed == "null" {
		return "-"
	}

	if strings.HasPrefix(trimmed, `"`) {
		return trimmed
	}

	return trimmed
}

// requestToolName 从 tools/call 的 params 里取出工具名，供入站日志使用。
func requestToolName(incoming request) string {
	if incoming.Method != "tools/call" || len(incoming.Params) == 0 {
		return ""
	}

	var Params struct {
		Name string `json:"name"`
	}

	if json.Unmarshal(incoming.Params, &Params) != nil {
		return ""
	}

	return Params.Name
}

// redactSensitiveLine 在 -v 详细日志里对口令与 URL 凭据脱敏，避免客户端日志文件落盘明文密码。
func redactSensitiveLine(line []byte) string {
	trimmed := bytes.TrimSpace(line)
	var decoded any
	if Err := json.Unmarshal(trimmed, &decoded); Err != nil {
		return string(trimmed)
	}

	redacted := redactValue("", decoded)
	encoded, Err := json.Marshal(redacted)
	if Err != nil {
		return string(trimmed)
	}

	return string(encoded)
}

func redactValue(key string, value any) any {
	lowerKey := strings.ToLower(strings.TrimSpace(key))

	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = redactValue(k, v)
		}
		return out

	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactValue(key, item)
		}
		return out

	case string:
		if typed == "" {
			return typed
		}
		if sensitiveLogKeys[lowerKey] {
			return "[REDACTED]"
		}
		if (lowerKey == "url" || lowerKey == "uri") && strings.Contains(typed, "://") && strings.Contains(typed, "@") {
			return redactURLCredentials(typed)
		}
		return typed

	default:
		return value
	}
}

func redactURLCredentials(raw string) string {
	parsed, Err := url.Parse(raw)
	if Err != nil || parsed.User == nil {
		return raw
	}

	username := parsed.User.Username()
	if _, hasPassword := parsed.User.Password(); hasPassword {
		parsed.User = url.UserPassword(username, "REDACTED")
	}

	return parsed.String()
}

// truncateLog 按字符截断日志正文，并去掉换行，保证一条日志只占一行。
func TruncateLog(value string, limit int) string {
	value = strings.ReplaceAll(value, "\r", "")
	value = strings.ReplaceAll(value, "\n", " ")

	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}

	return string(runes)
}

// toJSON 把任意结构渲染成单行 JSON，失败时退化为类型名。
func toJSON(value any) string {
	if value == nil {
		return "null"
	}

	encoded, Err := json.Marshal(value)
	if Err != nil {
		return fmt.Sprintf("<%T>", value)
	}

	return string(encoded)
}

// recordToolAudit 将单次 MCP 工具调用写入 JSONL 审计日志（启用审计时生效）。
func (s *server) recordToolAudit(toolName string, arguments map[string]any, started time.Time, callErr error) {
	if storage.ActiveAuditLogPath() == "" {
		return
	}

	action := stringArg(arguments, "action", "")
	target := stringArg(arguments, "target", "")
	if target == "" {
		target = stringArg(arguments, "sweep_target", "")
	}
	if target == "" {
		target = stringArg(arguments, "url", "")
	}
	if target == "" {
		target = stringArg(arguments, "interface", "")
	}
	if target == "" {
		target = stringArg(arguments, "baseline_file", "")
	}
	if target == "" && toolName == "audit_target" && BoolArg(arguments, "offline", false) {
		target = "offline"
	}

	destructive := false
	if toolName == "onvif_control" && destructiveOnvifActions[strings.ToLower(action)] {
		destructive = true
	}
	if toolName == "cache_manage" && strings.EqualFold(action, "clear") {
		destructive = true
	}

	status := "success"
	detail := ""
	if callErr != nil {
		if errors.Is(callErr, storage.ErrOutOfScope) {
			status = "blocked"
		} else {
			status = "failed"
		}

		detail = TruncateLog(callErr.Error(), 300)
	}

	_ = storage.RecordAudit(model.AuditEntry{
		Source:      "mcp",
		Command:     toolName,
		Action:      action,
		Target:      target,
		Status:      status,
		Destructive: destructive,
		DurationMs:  time.Since(started).Milliseconds(),
		Detail:      detail,
	})
}
