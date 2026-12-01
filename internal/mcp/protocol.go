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
	"sync"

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

// server 持有的运行状态。
type server struct {
	input  *bufio.Reader
	output *bufio.Writer
	logger io.Writer

	writeMu sync.Mutex

	tools       map[string]tool
	initialized bool
	clientInfo  string
}

// Serve 在给定的读写流上跑 MCP 服务，直到输入关闭。
//
// 生产入口：stdin/stdout；测试入口：内存管道。
func Serve(input io.Reader, output io.Writer, logger io.Writer) error {
	if logger == nil {
		logger = io.Discard
	}

	// MCP 没有终端：禁止读 stdin 的交互提示，也禁止任何「自动确认」残留。
	utilities.SetInteractive(false)
	utilities.SetAutoConfirm(false)

	instance := &server{
		input:  bufio.NewReaderSize(input, 1<<20),
		output: bufio.NewWriterSize(output, 1<<20),
		logger: logger,
		tools:  buildTools(),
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
			return nil
		}

		if err != nil {
			return err
		}
	}
}

// handleLine 处理一条报文。
func (s *server) handleLine(line []byte) error {
	// 超长行直接拒绝：避免被畸形输入拖死内存。
	if len(line) > 8<<20 {
		return s.writeError(nil, codeInvalidRequest, "报文超过 8MB 上限", nil)
	}

	var incoming request
	if err := json.Unmarshal(line, &incoming); err != nil {
		return s.writeError(nil, codeParseError, "JSON 解析失败: "+err.Error(), nil)
	}

	if incoming.JSONRPC != "2.0" {
		return s.writeError(incoming.ID, codeInvalidRequest, "只支持 JSON-RPC 2.0", nil)
	}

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

	s.logf("调用工具 %s", params.Name)

	text, callErr := definition.handler(params.Arguments)
	isError := callErr != nil

	if callErr != nil {
		if text != "" {
			text += "\n"
		}

		text += "错误: " + callErr.Error()
	}

	if text == "" {
		text = "（无输出）"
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
	return s.write(response{JSONRPC: "2.0", ID: id, Result: result})
}

// writeError 写一条错误应答；id 为空时按规范用 null。
func (s *server) writeError(id json.RawMessage, code int, message string, data any) error {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}

	return s.write(response{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &responseError{Code: code, Message: message, Data: data},
	})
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
