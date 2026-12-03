// Package mcp 实现 pwncamera 的 Model Context Protocol 服务端。
//
// 目标：让 Claude Desktop / Cursor / 自建 agent 之类的 LLM 客户端
// 通过标准 MCP stdio 通道调用 pwncamera 的能力（发现设备、ONVIF 枚举、
// RTSP 探测、抓拍等），而不需要模型自己去拼 shell 命令。
//
// 协议要点（MCP stdio transport）：
//   - 每条 JSON-RPC 2.0 报文一行，行内不允许有裸换行；
//   - 只允许 stdout 写协议报文，日志一律走 stderr；
//   - 工具返回 content[].text，模型直接读文本。
package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// JSON-RPC 2.0 错误码。
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// 支持的协议版本（新到旧）。客户端请求哪个就回哪个，未知版本回最新的。
var supportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// request 是入站报文。通知（notification）没有 id。
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (r request) isNotification() bool {
	return len(r.ID) == 0 || string(r.ID) == "null"
}

// response 是出站报文。
type response struct {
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
}

// requestMeta 记录当前报文，供响应日志复用（服务端顺序处理，用字段足够）。
type requestMeta struct {
	method  string
	id      string
	tool    string
	started time.Time
}

// server 持有的运行状态。
type server struct {
	input  *bufio.Reader
	output *bufio.Writer
	logger io.Writer

	writeMu sync.Mutex

	verbose  bool
	messages int
	current  requestMeta

	tools       map[string]tool
	initialized bool
	clientInfo  string
}

// Serve 在给定的读写流上跑 MCP 服务，直到输入关闭。
//
// 生产入口：stdin/stdout；测试入口：内存管道。
func Serve(input io.Reader, output io.Writer, logger io.Writer) error {
	return ServeWithOptions(input, output, logger, Options{})
}

// ServeWithOptions 与 Serve 相同，但可以打开详细日志。
//
// 日志只写 stderr：stdout 是 JSON-RPC 通道，客户端会按行解析，
// 多一个字节都会破坏握手（这一点在 MCP 日志改造时最容易踩到）。
func ServeWithOptions(input io.Reader, output io.Writer, logger io.Writer, options Options) error {
	if logger == nil {
		logger = io.Discard
	}

	// MCP 没有终端：禁止读 stdin 的交互提示，也禁止任何「自动确认」残留。
	utilities.SetInteractive(false)
	utilities.SetAutoConfirm(false)

	previousSource := storage.AuditSource()
	storage.SetAuditSource("mcp")
	defer storage.SetAuditSource(previousSource)

	if strings.TrimSpace(options.Scope) != "" {
		policy, err := storage.ParseScopeSpec(options.Scope, "MCP 选项")
		if err != nil {
			return err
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

	instance := &server{
		input:   bufio.NewReaderSize(input, 1<<20),
		output:  bufio.NewWriterSize(output, 1<<20),
		logger:  logger,
		verbose: options.Verbose,
		tools:   buildTools(),
	}

	if instance.verbose {
		instance.logVerbose("工具清单: %s", strings.Join(registeredToolNames(), ", "))
	}

	return instance.loop()
}

// loop 逐行读报文、逐条应答。
//
// 顺序处理而不是并发：工具调用里可能有扫描、探测等长任务，并发会让
// 输出顺序与模型预期不符；MCP 客户端本身也是「一次调用等一个结果」。
func (s *server) loop() error {
	for {
		line, err := s.input.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				if handleErr := s.handleLine(trimmed); handleErr != nil {
					return handleErr
				}
			}
		}

		if errors.Is(err, io.EOF) {
			s.logf("输入已关闭，服务退出（共处理 %d 条报文）", s.messages)
			return nil
		}

		if err != nil {
			s.logf("!! 读取 stdin 失败: %v", err)
			return err
		}
	}
}

// handleLine 处理一条报文。
func (s *server) handleLine(line []byte) error {
	started := time.Now()

	// 超长行直接拒绝：避免被畸形输入拖死内存。
	if len(line) > 8<<20 {
		s.logf("!! 拒绝超长报文: %d 字节（上限 8MB）", len(line))
		return s.writeError(nil, codeInvalidRequest, "报文超过 8MB 上限", nil)
	}

	var incoming request
	if err := json.Unmarshal(line, &incoming); err != nil {
		s.logf("!! 报文解析失败: %v", err)
		return s.writeError(nil, codeParseError, "JSON 解析失败: "+err.Error(), nil)
	}

	if incoming.JSONRPC != "2.0" {
		s.logf("!! 拒绝非 JSON-RPC 2.0 报文: %s", truncateLog(string(line), 160))
		return s.writeError(incoming.ID, codeInvalidRequest, "只支持 JSON-RPC 2.0", nil)
	}

	s.messages++
	s.current = requestMeta{
		method:  incoming.Method,
		id:      formatRequestID(incoming.ID),
		tool:    requestToolName(incoming),
		started: started,
	}

	s.logIncoming(incoming, line)

	return s.dispatch(incoming)
}

// logIncoming 输出入站报文摘要；详细模式下再附原文。
func (s *server) logIncoming(incoming request, line []byte) {
	suffix := ""
	if s.current.tool != "" {
		suffix = " name=" + s.current.tool
	}

	if incoming.isNotification() {
		s.logf(".. %s%s（通知，不回复）", incoming.Method, suffix)
	} else {
		s.logf("-> %s id=%s%s", incoming.Method, s.current.id, suffix)
	}

	if s.verbose {
		s.logVerbose("   请求原文: %s", truncateLog(string(bytes.TrimSpace(line)), 1500))
	}
}

// dispatch 按方法名分派。
func (s *server) dispatch(incoming request) error {
	switch incoming.Method {
	case "initialize":
		return s.handleInitialize(incoming)
	case "notifications/initialized", "initialized":
		s.initialized = true
		return nil
	case "ping":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{})
	case "tools/list":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{"tools": s.toolList()})
	case "tools/call":
		return s.handleToolCall(incoming)
	case "resources/list":
		// 本服务不暴露 resources，但部分客户端会先探测，回空列表更友好。
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{"resources": []any{}})
	case "prompts/list":
		if incoming.isNotification() {
			return nil
		}

		return s.writeResult(incoming.ID, map[string]any{"prompts": []any{}})
	default:
		if incoming.isNotification() {
			return nil
		}

		return s.writeError(incoming.ID, codeMethodNotFound, "不支持的方法: "+incoming.Method, nil)
	}
}

// handleInitialize 完成协议握手。
func (s *server) handleInitialize(incoming request) error {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}

	if len(incoming.Params) > 0 {
		_ = json.Unmarshal(incoming.Params, &params)
	}

	if params.ClientInfo.Name != "" {
		s.clientInfo = params.ClientInfo.Name
		s.logf("客户端: %s %s", params.ClientInfo.Name, params.ClientInfo.Version)
	}

	version := negotiateProtocolVersion(params.ProtocolVersion)

	result := map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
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

// handleToolCall 解析参数并执行工具。
func (s *server) handleToolCall(incoming request) error {
	if incoming.isNotification() {
		return nil
	}

	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}

	if len(incoming.Params) == 0 {
		return s.writeError(incoming.ID, codeInvalidParams, "tools/call 缺少参数", nil)
	}

	if err := json.Unmarshal(incoming.Params, &params); err != nil {
		return s.writeError(incoming.ID, codeInvalidParams, "参数解析失败: "+err.Error(), nil)
	}

	definition, exists := s.tools[params.Name]
	if !exists {
		return s.writeError(incoming.ID, codeInvalidParams, "未知工具: "+params.Name, map[string]any{
			"available": s.toolNames(),
		})
	}

	s.current.tool = params.Name

	toolStarted := time.Now()
	text, callErr := definition.handler(params.Arguments)
	isError := callErr != nil

	s.recordToolAudit(params.Name, params.Arguments, toolStarted, callErr)

	if callErr != nil {
		if text != "" {
			text += "\n"
		}

		text += "错误: " + callErr.Error()
	}

	if text == "" {
		text = "（无输出）"
	}

	// 工具行单独记录：客户端排障时最想看的就是「调了哪个工具、跑了多久、多大输出」。
	elapsed := utilities.FormatDuration(s.elapsed())

	if callErr != nil {
		s.logf("<- tools/call id=%s %s name=%s 失败: %s",
			s.current.id, elapsed, params.Name, truncateLog(callErr.Error(), 200))
	} else {
		s.logf("<- tools/call id=%s %s name=%s %d 字节",
			s.current.id, elapsed, params.Name, len(text))
	}

	if s.verbose {
		s.logVerbose("   工具输出预览: %s", truncateLog(strings.ReplaceAll(text, "\n", " | "), 600))
	}

	result := map[string]any{
		"content": []any{
			map[string]any{"type": "text", "text": text},
		},
		"isError": isError,
	}

	return s.writeResult(incoming.ID, result)
}

// writeResult 写一条成功应答。
func (s *server) writeResult(id json.RawMessage, result any) error {
	if err := s.write(response{JSONRPC: "2.0", ID: id, Result: result}); err != nil {
		return err
	}

	s.logResult(result)

	return nil
}

// writeError 写一条错误应答；id 为空时按规范用 null。
func (s *server) writeError(id json.RawMessage, code int, message string, data any) error {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}

	if err := s.write(response{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &responseError{Code: code, Message: message, Data: data},
	}); err != nil {
		return err
	}

	method := s.current.method
	if method == "" {
		method = "?"
	}

	requestID := s.current.id
	if requestID == "" {
		requestID = "-"
	}

	elapsed := utilities.FormatDuration(s.elapsed())
	if s.elapsed() == 0 {
		elapsed = "-"
	}

	s.logf("!! %s id=%s %s 错误 %d: %s",
		method, requestID, elapsed, code, truncateLog(message, 300))

	if s.verbose {
		s.logVerbose("   错误数据: %s", truncateLog(toJSON(data), 600))
	}

	return nil
}

// write 序列化并输出一行；所有写操作串行，避免报文交错。
func (s *server) write(payload response) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("序列化应答失败: %w", err)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if _, err := s.output.Write(encoded); err != nil {
		return err
	}

	if err := s.output.WriteByte('\n'); err != nil {
		return err
	}

	return s.output.Flush()
}

// logf 只往 stderr 写：stdout 是协议通道，任何多余字节都会破坏握手。
func (s *server) logf(format string, args ...any) {
	if s.logger == nil {
		return
	}

	fmt.Fprintf(s.logger, "[mcp] "+format+"\n", args...)
}

// elapsed 返回当前报文的耗时；解析失败的报文没有开始时间，按 0 处理。
func (s *server) elapsed() time.Duration {
	if s.current.started.IsZero() {
		return 0
	}

	return time.Since(s.current.started)
}

// logResult 输出成功应答摘要；tools/call 的细节已经在 handler 里输出，这里跳过。
func (s *server) logResult(result any) {
	if s.current.method == "tools/call" {
		return
	}

	method := s.current.method
	if method == "" {
		method = "?"
	}

	s.logf("<- %s id=%s %s %s",
		method, s.current.id, utilities.FormatDuration(s.elapsed()),
		summarizeResult(method, result))

	if s.verbose {
		s.logVerbose("   应答原文: %s", truncateLog(toJSON(result), 1500))
	}
}

// summarizeResult 给不同方法生成一句人话摘要。
func summarizeResult(method string, result any) string {
	document, ok := result.(map[string]any)
	if !ok {
		return fmt.Sprintf("%d 字节", len(toJSON(result)))
	}

	switch method {
	case "initialize":
		version, _ := document["protocolVersion"].(string)
		return "握手完成 protocol=" + version

	case "tools/list":
		if tools, ok := document["tools"].([]any); ok {
			return fmt.Sprintf("%d 个工具", len(tools))
		}

	case "ping":
		return "pong"

	case "resources/list", "prompts/list":
		return "空列表"
	}

	return fmt.Sprintf("%d 字节", len(toJSON(result)))
}

// logVerbose 只在详细模式输出：报文原文、输出预览这类可能很长的内容。
func (s *server) logVerbose(format string, args ...any) {
	if !s.verbose {
		return
	}

	s.logf(format, args...)
}

// formatRequestID 把 JSON-RPC 的 id 渲染成日志字段（去掉 JSON 字符串的引号）。
func formatRequestID(id json.RawMessage) string {
	trimmed := strings.TrimSpace(string(id))
	if trimmed == "" || trimmed == "null" {
		return "-"
	}

	return strings.Trim(trimmed, "\"")
}

// requestToolName 从 tools/call 的 params 里取出工具名，供入站日志使用。
func requestToolName(incoming request) string {
	if incoming.Method != "tools/call" || len(incoming.Params) == 0 {
		return ""
	}

	var params struct {
		Name string `json:"name"`
	}

	if json.Unmarshal(incoming.Params, &params) != nil {
		return ""
	}

	return params.Name
}

// truncateLog 按字符截断日志正文，并去掉换行，保证一条日志只占一行。
func truncateLog(value string, limit int) string {
	value = strings.ReplaceAll(value, "\r", "")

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

	encoded, err := json.Marshal(value)
	if err != nil {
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

		detail = truncateLog(callErr.Error(), 300)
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
