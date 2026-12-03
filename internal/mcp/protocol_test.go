package mcp

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/storage"
)

// runSession 把若干请求喂给服务端并解析全部应答。
func runSession(t *testing.T, requests []string) []map[string]any {
	t.Helper()

	responses, _ := runSessionWithOptions(t, requests, Options{})

	return responses
}

// runSessionWithOptions 与 runSession 相同，但返回 stderr 日志，方便断言可观测性。
func runSessionWithOptions(t *testing.T, requests []string, options Options) ([]map[string]any, string) {
	t.Helper()

	input := strings.NewReader(strings.Join(requests, "\n") + "\n")

	var output bytes.Buffer
	var logs bytes.Buffer

	if err := ServeWithOptions(input, &output, &logs, options); err != nil {
		t.Fatalf("Serve 报错: %v", err)
	}

	responses := make([]map[string]any, 0, len(requests))

	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}

		var payload map[string]any
		if err := json.Unmarshal([]byte(line), &payload); err != nil {
			t.Fatalf("应答不是合法 JSON: %v\n%s", err, line)
		}

		responses = append(responses, payload)
	}

	return responses, logs.String()
}

func requestLine(id int, method string, params any) string {
	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}

	encoded, _ := json.Marshal(payload)

	return string(encoded)
}

func resultOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()

	result, ok := response["result"].(map[string]any)
	if !ok {
		t.Fatalf("应答缺少 result: %#v", response)
	}

	return result
}

func TestInitializeAndToolsList(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "claude-desktop", "version": "1.0"},
		}),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		requestLine(2, "tools/list", nil),
		requestLine(3, "tools/call", map[string]any{
			"name":      "pwncamera_version",
			"arguments": map[string]any{},
		}),
	})

	if len(responses) != 3 {
		t.Fatalf("应收到 3 条应答（通知不回复），实际 %d", len(responses))
	}

	init := resultOf(t, responses[0])
	if init["protocolVersion"] != "2025-06-18" {
		t.Errorf("协议版本 = %v", init["protocolVersion"])
	}

	serverInfo, _ := init["serverInfo"].(map[string]any)
	if serverInfo["name"] != "pwncamera" {
		t.Errorf("serverInfo.name = %v", serverInfo["name"])
	}

	instructions, _ := init["instructions"].(string)
	for _, fragment := range []string{"授权", "confirm=true", "AUTHORIZED"} {
		if !strings.Contains(instructions, fragment) {
			t.Errorf("instructions 缺少 %q", fragment)
		}
	}

	tools := resultOf(t, responses[1])["tools"].([]any)
	if len(tools) < 10 {
		t.Fatalf("工具数量过少: %d", len(tools))
	}

	names := make(map[string]bool, len(tools))

	for _, raw := range tools {
		entry := raw.(map[string]any)

		name, _ := entry["name"].(string)
		names[name] = true

		description, _ := entry["description"].(string)
		if !strings.Contains(description, "\n") {
			t.Errorf("工具 %s 的描述应为中英双语", name)
		}

		if _, ok := entry["inputSchema"].(map[string]any); !ok {
			t.Errorf("工具 %s 缺少 inputSchema", name)
		}
	}

	for _, expected := range []string{
		"discover_devices", "scan_target", "onvif_query", "onvif_control",
		"rtsp_banner", "rtsp_probe", "rtsp_bruteforce", "rtsp_channels",
		"rtsp_snapshot", "vendors_list", "cache_manage", "update_check",
	} {
		if !names[expected] {
			t.Errorf("缺少工具 %s", expected)
		}
	}

	versionResult := resultOf(t, responses[2])
	if isError, _ := versionResult["isError"].(bool); isError {
		t.Fatalf("pwncamera_version 不应报错: %#v", versionResult)
	}

	content := versionResult["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)

	if !strings.Contains(text, "版本") {
		t.Errorf("版本输出异常: %s", text)
	}

	// 捕获输出里绝不能出现 ANSI，否则模型读到转义垃圾。
	if strings.Contains(text, "\x1b[") {
		t.Errorf("工具输出含 ANSI 转义: %q", text)
	}
}

func TestUnknownTool(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "tools/call", map[string]any{"name": "nope", "arguments": map[string]any{}}),
	})

	errorPayload, ok := responses[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("未知工具应返回 error: %#v", responses[0])
	}

	if code, _ := errorPayload["code"].(float64); int(code) != codeInvalidParams {
		t.Errorf("错误码 = %v，期望 %d", errorPayload["code"], codeInvalidParams)
	}

	message, _ := errorPayload["message"].(string)
	if !strings.Contains(message, "未知工具") {
		t.Errorf("错误信息 = %q", message)
	}
}

// TestDestructiveActionRequiresConfirm 保证危险动作在模型没显式确认时被拒绝，
// 且不会发起任何网络请求。
func TestDestructiveActionRequiresConfirm(t *testing.T) {
	for _, action := range []string{"reboot", "reset", "deface", "undeface"} {
		responses := runSession(t, []string{
			requestLine(1, "tools/call", map[string]any{
				"name": "onvif_control",
				"arguments": map[string]any{
					"target": "192.0.2.10",
					"action": action,
				},
			}),
		})

		result := resultOf(t, responses[0])
		if isError, _ := result["isError"].(bool); !isError {
			t.Errorf("%s 未确认时应返回 isError", action)
		}

		content := result["content"].([]any)
		text := content[0].(map[string]any)["text"].(string)

		if !strings.Contains(text, "confirm=true") {
			t.Errorf("%s 的提示应要求 confirm=true: %s", action, text)
		}
	}
}

func TestScanRequiresTarget(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "tools/call", map[string]any{
			"name":      "scan_target",
			"arguments": map[string]any{},
		}),
	})

	result := resultOf(t, responses[0])
	if isError, _ := result["isError"].(bool); !isError {
		t.Fatal("缺少 target 应报错")
	}

	content := result["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)

	if !strings.Contains(text, "target") {
		t.Errorf("错误信息应提到 target: %s", text)
	}
}

func TestPingAndUnknownMethod(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "ping", nil),
		requestLine(2, "nope/method", nil),
	})

	if _, ok := responses[0]["result"]; !ok {
		t.Errorf("ping 应返回 result: %#v", responses[0])
	}

	errorPayload, ok := responses[1]["error"].(map[string]any)
	if !ok {
		t.Fatalf("未知方法应返回 error: %#v", responses[1])
	}

	if code, _ := errorPayload["code"].(float64); int(code) != codeMethodNotFound {
		t.Errorf("错误码 = %v，期望 %d", errorPayload["code"], codeMethodNotFound)
	}
}

func TestNotificationsProduceNoResponse(t *testing.T) {
	responses := runSession(t, []string{
		`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"pwncamera_version","arguments":{}}}`,
		requestLine(1, "ping", nil),
	})

	if len(responses) != 1 {
		t.Fatalf("通知不应产生应答，实际 %d 条", len(responses))
	}
}

// TestLoggingObservability 校验默认日志能看出「谁在调什么、跑了多久、是否失败」。
func TestLoggingObservability(t *testing.T) {
	requests := []string{
		requestLine(1, "initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "claude-desktop", "version": "1.0"},
		}),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		requestLine(2, "tools/list", nil),
		requestLine(3, "tools/call", map[string]any{
			"name":      "pwncamera_version",
			"arguments": map[string]any{},
		}),
		requestLine(4, "tools/call", map[string]any{
			"name":      "no_such_tool",
			"arguments": map[string]any{},
		}),
	}

	responses, logs := runSessionWithOptions(t, requests, Options{})
	if len(responses) != 4 {
		t.Fatalf("应有 4 条应答，实际 %d", len(responses))
	}

	for _, fragment := range []string{
		"-> initialize id=1",
		"<- initialize id=1",
		"握手完成 protocol=2025-06-18",
		"客户端: claude-desktop 1.0",
		".. notifications/initialized（通知，不回复）",
		"-> tools/list id=2",
		"<- tools/list id=2",
		"个工具",
		"-> tools/call id=3 name=pwncamera_version",
		"<- tools/call id=3",
		"name=pwncamera_version",
		"!! tools/call id=4",
		"未知工具: no_such_tool",
		"共处理 5 条报文",
	} {
		if !strings.Contains(logs, fragment) {
			t.Errorf("日志缺少 %q，实际日志:\n%s", fragment, logs)
		}
	}

	if strings.Contains(logs, "请求原文") {
		t.Errorf("默认模式不应输出报文原文")
	}
}

// TestVerboseLogging 校验 -v 才会附加报文原文、应答原文与工具输出预览。
func TestVerboseLogging(t *testing.T) {
	requests := []string{
		requestLine(1, "tools/call", map[string]any{
			"name":      "pwncamera_version",
			"arguments": map[string]any{},
		}),
	}

	_, logs := runSessionWithOptions(t, requests, Options{Verbose: true})

	for _, fragment := range []string{
		"工具清单: ",
		"请求原文: ",
		"工具输出预览: ",
	} {
		if !strings.Contains(logs, fragment) {
			t.Errorf("详细日志缺少 %q，实际日志:\n%s", fragment, logs)
		}
	}
}

// TestLogsNeverReachStdout 回归测试：日志只能走 stderr，stdout 必须仍是纯 JSON-RPC。
func TestLogsNeverReachStdout(t *testing.T) {
	requests := []string{
		requestLine(1, "ping", nil),
	}

	input := strings.NewReader(strings.Join(requests, "\n") + "\n")

	var output bytes.Buffer

	if err := Serve(input, &output, nil); err != nil {
		t.Fatalf("Serve 报错: %v", err)
	}

	if strings.Contains(output.String(), "[mcp]") {
		t.Fatalf("stdout 不应出现日志: %q", output.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(output.Bytes(), &payload); err != nil {
		t.Fatalf("stdout 不是合法 JSON: %v\n%s", err, output.String())
	}
}

// TestScopeGuardAndAuditLogInMCP 验证 MCP 模式下的授权边界拦截与 JSONL 审计留痕。
func TestScopeGuardAndAuditLogInMCP(t *testing.T) {
	auditFile := filepath.Join(t.TempDir(), "mcp-audit.jsonl")

	requests := []string{
		requestLine(1, "tools/call", map[string]any{
			"name":      "scope_status",
			"arguments": map[string]any{"target": "192.168.1.20"},
		}),
		requestLine(2, "tools/call", map[string]any{
			"name":      "scan_target",
			"arguments": map[string]any{"target": "10.0.0.99"},
		}),
		requestLine(3, "tools/call", map[string]any{
			"name": "onvif_control",
			"arguments": map[string]any{
				"target":  "10.0.0.99",
				"action":  "reboot",
				"confirm": true,
			},
		}),
	}

	responses, _ := runSessionWithOptions(t, requests, Options{
		Scope:    "192.168.1.0/24,!192.168.1.1",
		AuditLog: auditFile,
	})

	if len(responses) != 3 {
		t.Fatalf("应收到 3 条应答，实际 %d", len(responses))
	}

	// 1. 范围内的 scope_status 预检通过。
	statusRes := resultOf(t, responses[0])
	if isError, _ := statusRes["isError"].(bool); isError {
		t.Fatalf("授权范围内目标预检不应失败: %#v", statusRes)
	}

	// 2. 越界 scan_target 被硬拦截。
	scanRes := resultOf(t, responses[1])
	if isError, _ := scanRes["isError"].(bool); !isError {
		t.Fatalf("越界 scan_target 必须被拦截: %#v", scanRes)
	}
	scanText := scanRes["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(scanText, "超出授权范围") {
		t.Errorf("越界提示应说明超出授权范围: %s", scanText)
	}

	// 3. 即使传了 confirm=true，越界的 onvif_control 也必须被边界拦截。
	ctrlRes := resultOf(t, responses[2])
	if isError, _ := ctrlRes["isError"].(bool); !isError {
		t.Fatalf("越界 onvif_control 必须被拦截: %#v", ctrlRes)
	}

	// 4. 校验 JSONL 审计日志完整记录了 3 条 MCP 调用。
	entries, err := storage.ReadAuditEntries(auditFile, 0)
	if err != nil {
		t.Fatalf("读取 MCP 审计日志失败: %v", err)
	}

	if len(entries) != 3 {
		t.Fatalf("应写入 3 条 MCP 审计记录，实际 %d: %+v", len(entries), entries)
	}

	if entries[0].Source != "mcp" || entries[0].Status != "success" || entries[0].Command != "scope_status" {
		t.Errorf("第 1 条审计异常: %+v", entries[0])
	}
	if entries[1].Status != "blocked" || entries[1].Command != "scan_target" || entries[1].Target != "10.0.0.99" {
		t.Errorf("第 2 条审计异常: %+v", entries[1])
	}
	if entries[2].Status != "blocked" || !entries[2].Destructive || entries[2].Action != "reboot" {
		t.Errorf("第 3 条审计异常: %+v", entries[2])
	}
}
