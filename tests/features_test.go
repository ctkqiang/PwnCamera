package tests

import (
	"encoding/json"
	. "github.com/ctkqiang/pwncamera/internal/mcp"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/ctkqiang/pwncamera/internal/storage"
)

func hasCJK(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func hasLatinLetter(text string) bool {
	for _, r := range text {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

// TestToolAnnotationsAndBilingualDescriptions 验证所有工具都具备合法的 MCP ToolAnnotations，
// 且描述同时包含中文和英文（不只是包含换行符）。
func TestToolAnnotationsAndBilingualDescriptions(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "initialize", map[string]any{
			"protocolVersion": "2025-11-25",
			"clientInfo":      map[string]any{"name": "test-client", "version": "1.0"},
		}),
		requestLine(2, "tools/list", nil),
	})

	init := resultOf(t, responses[0])
	if init["protocolVersion"] != "2025-11-25" {
		t.Errorf("最新协议版本协商失败: %v", init["protocolVersion"])
	}

	caps, _ := init["capabilities"].(map[string]any)
	for _, capName := range []string{"tools", "resources", "prompts", "logging"} {
		if _, ok := caps[capName]; !ok {
			t.Errorf("initialize capabilities 缺少 %q: %#v", capName, caps)
		}
	}

	tools := resultOf(t, responses[1])["tools"].([]any)
	if len(tools) != 19 {
		t.Errorf("工具总数 = %d，期望 19", len(tools))
	}

	byName := make(map[string]map[string]any, len(tools))
	for _, raw := range tools {
		entry := raw.(map[string]any)
		name := entry["name"].(string)
		byName[name] = entry

		desc, _ := entry["description"].(string)
		parts := strings.SplitN(desc, "\n", 2)
		if len(parts) != 2 || !hasCJK(parts[0]) || !hasLatinLetter(parts[1]) {
			t.Errorf("工具 %s 的描述必须为中英双语两行，实际: %q", name, desc)
		}

		ann, ok := entry["annotations"].(map[string]any)
		if !ok {
			t.Errorf("工具 %s 缺少 annotations", name)
			continue
		}

		for _, key := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			if _, exists := ann[key]; !exists {
				t.Errorf("工具 %s 的 annotations 缺少 %s", name, key)
			}
		}
	}

	// 校验关键工具的语义标注。
	for _, destructiveTool := range []string{"onvif_control", "cache_manage"} {
		ann := byName[destructiveTool]["annotations"].(map[string]any)
		if ann["destructiveHint"] != true || ann["readOnlyHint"] != false {
			t.Errorf("危险工具 %s 的 annotations 异常: %#v", destructiveTool, ann)
		}
	}

	for _, localReadOnly := range []string{"pwncamera_version", "pwncamera_help", "vendors_list", "scope_status", "diff_reports"} {
		ann := byName[localReadOnly]["annotations"].(map[string]any)
		if ann["readOnlyHint"] != true || ann["destructiveHint"] != false || ann["openWorldHint"] != false {
			t.Errorf("本地只读工具 %s 的 annotations 异常: %#v", localReadOnly, ann)
		}
	}

	// 回归测试：discover_devices schema 必须包含 allow_untrusted_discovery_text。
	discoverProps := byName["discover_devices"]["inputSchema"].(map[string]any)["properties"].(map[string]any)
	if _, ok := discoverProps["allow_untrusted_discovery_text"]; !ok {
		t.Errorf("discover_devices inputSchema 缺少 allow_untrusted_discovery_text")
	}
}

// TestOnvifActionAllowlists 验证 onvif_query 拒绝非只读动作、onvif_control 拒绝 shell/非法方向。
func TestOnvifActionAllowlists(t *testing.T) {
	requests := []string{
		requestLine(1, "tools/call", map[string]any{
			"name":      "onvif_query",
			"arguments": map[string]any{"target": "192.0.2.10", "action": "reboot"},
		}),
		requestLine(2, "tools/call", map[string]any{
			"name":      "onvif_query",
			"arguments": map[string]any{"target": "192.0.2.10", "action": "shell"},
		}),
		requestLine(3, "tools/call", map[string]any{
			"name":      "onvif_control",
			"arguments": map[string]any{"target": "192.0.2.10", "action": "shell", "confirm": true},
		}),
		requestLine(4, "tools/call", map[string]any{
			"name":      "onvif_control",
			"arguments": map[string]any{"target": "192.0.2.10", "action": "move", "direction": "diagonal"},
		}),
	}

	responses := runSession(t, requests)
	for idx, resp := range responses {
		result := resultOf(t, resp)
		if isError, _ := result["isError"].(bool); !isError {
			t.Errorf("第 %d 条非法 ONVIF 调用必须返回 isError: %#v", idx+1, result)
		}
	}
}

// TestRtspProbeRejectsNonRtspScheme 验证 rtsp_probe 只允许 rtsp:// 或 rtsps:// URL。
func TestRtspProbeRejectsNonRtspScheme(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "tools/call", map[string]any{
			"name":      "rtsp_probe",
			"arguments": map[string]any{"url": "http://192.168.1.10/stream"},
		}),
	})

	result := resultOf(t, responses[0])
	if isError, _ := result["isError"].(bool); !isError {
		t.Fatalf("非 rtsp:// scheme 必须被拒绝: %#v", result)
	}
}

// TestAuditTargetOnlineRespectsScopeAndLogsBlocked 验证在线 audit_target 遵守 --scope 边界并写入 blocked 审计记录。
func TestAuditTargetOnlineRespectsScopeAndLogsBlocked(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)
	auditFile := filepath.Join(home, "mcp-audit.jsonl")

	responses, _ := runSessionWithOptions(t, []string{
		requestLine(1, "tools/call", map[string]any{
			"name": "audit_target",
			"arguments": map[string]any{
				"target":  "10.0.0.99",
				"confirm": true,
			},
		}),
	}, Options{
		Scope:    "192.168.1.0/24",
		AuditLog: auditFile,
	})

	result := resultOf(t, responses[0])
	if isError, _ := result["isError"].(bool); !isError {
		t.Fatalf("越界在线 audit_target 必须返回 isError: %#v", result)
	}

	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "超出授权范围") {
		t.Errorf("错误信息应说明越界拦截: %s", text)
	}

	entries, Err := storage.ReadAuditEntries(auditFile, 0)
	if Err != nil {
		t.Fatalf("读取审计日志失败: %v", Err)
	}
	if len(entries) != 1 || entries[0].Status != "blocked" || entries[0].Command != "audit_target" {
		t.Errorf("审计日志应记录 blocked 的 audit_target: %+v", entries)
	}
}

// TestDiffReportsInlineAndFiles 验证 diff_reports 的内联 JSON 与文件两种对比模式及 structuredContent。
func TestDiffReportsInlineAndFiles(t *testing.T) {
	baseline := `{"target":"192.168.1.10","findings":[{"id":"CVE-2021-36260","severity":"critical","title":"命令注入"},{"id":"WEAK-TLS","severity":"medium","title":"弱 TLS"}]}`
	current := `{"target":"192.168.1.10","findings":[{"id":"WEAK-TLS","severity":"medium","title":"弱 TLS"},{"id":"ANON-RTSP","severity":"high","title":"匿名流"}]}`

	dir := t.TempDir()
	baseFile := filepath.Join(dir, "base.json")
	currFile := filepath.Join(dir, "curr.json")
	if Err := os.WriteFile(baseFile, []byte(baseline), 0o600); Err != nil {
		t.Fatal(Err)
	}
	if Err := os.WriteFile(currFile, []byte(current), 0o600); Err != nil {
		t.Fatal(Err)
	}

	responses := runSession(t, []string{
		requestLine(1, "tools/call", map[string]any{
			"name": "diff_reports",
			"arguments": map[string]any{
				"baseline_json": baseline,
				"current_json":  current,
				"json":          true,
			},
		}),
		requestLine(2, "tools/call", map[string]any{
			"name": "diff_reports",
			"arguments": map[string]any{
				"baseline_file": baseFile,
				"current_file":  currFile,
			},
		}),
		requestLine(3, "tools/call", map[string]any{
			"name": "diff_reports",
			"arguments": map[string]any{
				"baseline_file": baseFile,
				"current_json":  current,
			},
		}),
	})

	// 1. 内联 JSON 对比 + structuredContent
	res1 := resultOf(t, responses[0])
	if isError, _ := res1["isError"].(bool); isError {
		t.Fatalf("内联 diff_reports 不应报错: %#v", res1)
	}
	structured, ok := res1["structuredContent"].(map[string]any)
	if !ok {
		t.Fatalf("json=true 时应返回 structuredContent: %#v", res1)
	}
	if structured["mode"] != "audit" {
		t.Errorf("mode = %v，期望 audit", structured["mode"])
	}
	fixed := structured["fixed_findings"].([]any)
	added := structured["new_findings"].([]any)
	if len(fixed) != 1 || len(added) != 1 {
		t.Errorf("期望已修复 1 / 新增 1，实际 fixed=%d new=%d", len(fixed), len(added))
	}

	// 2. 文件对比文本输出
	res2 := resultOf(t, responses[1])
	if isError, _ := res2["isError"].(bool); isError {
		t.Fatalf("文件 diff_reports 不应报错: %#v", res2)
	}
	text2 := res2["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text2, "CVE-2021-36260") || !strings.Contains(text2, "ANON-RTSP") {
		t.Errorf("文件对比文本异常:\n%s", text2)
	}

	// 3. 混用文件与内联 JSON 应拒绝
	res3 := resultOf(t, responses[2])
	if isError, _ := res3["isError"].(bool); !isError {
		t.Fatalf("混用 file 与 inline JSON 必须报错")
	}
}

// TestResourcesAndTemplates 验证 resources/list、resources/templates/list 与 resources/read。
func TestResourcesAndTemplates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)
	auditFile := filepath.Join(home, "audit.jsonl")

	responses, _ := runSessionWithOptions(t, []string{
		requestLine(1, "resources/list", nil),
		requestLine(2, "resources/templates/list", nil),
		requestLine(3, "resources/read", map[string]any{"uri": "pwncamera://status"}),
		requestLine(4, "resources/read", map[string]any{"uri": "pwncamera://man/mcp"}),
		requestLine(5, "resources/read", map[string]any{"uri": "pwncamera://man/../../etc/passwd"}),
		requestLine(6, "resources/read", map[string]any{"uri": "pwncamera://nonexistent"}),
		requestLine(7, "resources/read", map[string]any{"uri": "pwncamera://audit/recent"}),
	}, Options{
		Scope:    "192.168.1.0/24",
		AuditLog: auditFile,
	})

	// resources/list
	resources := resultOf(t, responses[0])["resources"].([]any)
	if len(resources) < 4 {
		t.Fatalf("期望至少 4 个资源，实际 %d", len(resources))
	}

	// resources/templates/list
	templates := resultOf(t, responses[1])["resourceTemplates"].([]any)
	if len(templates) != 1 {
		t.Fatalf("期望 1 个资源模板，实际 %d", len(templates))
	}

	// pwncamera://status
	statusText := resultOf(t, responses[2])["contents"].([]any)[0].(map[string]any)["text"].(string)
	var statusDoc map[string]any
	if Err := json.Unmarshal([]byte(statusText), &statusDoc); Err != nil {
		t.Fatalf("status 资源不是合法 JSON: %v\n%s", Err, statusText)
	}
	if statusDoc["name"] != "pwncamera" {
		t.Errorf("status.name = %v", statusDoc["name"])
	}
	scopeDoc := statusDoc["scope"].(map[string]any)
	if scopeDoc["enabled"] != true {
		t.Errorf("status.scope.enabled 应为 true: %#v", scopeDoc)
	}

	// pwncamera://man/mcp
	manText := resultOf(t, responses[3])["contents"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(manText, "pwncamera mcp") {
		t.Errorf("man/mcp 内容异常: %s", TruncateLog(manText, 120))
	}

	// 路径穿越被拒绝
	if _, ok := responses[4]["error"]; !ok {
		t.Errorf("非法手册页名应返回 error: %#v", responses[4])
	}

	// 不存在的资源返回 -32002
	errObj := responses[5]["error"].(map[string]any)
	if int(errObj["code"].(float64)) != CodeResourceNotFound {
		t.Errorf("未知资源错误码 = %v，期望 %d", errObj["code"], CodeResourceNotFound)
	}

	// audit/recent 返回合法 JSON
	auditText := resultOf(t, responses[6])["contents"].([]any)[0].(map[string]any)["text"].(string)
	var auditDoc map[string]any
	if Err := json.Unmarshal([]byte(auditText), &auditDoc); Err != nil {
		t.Fatalf("audit/recent 不是合法 JSON: %v\n%s", Err, auditText)
	}
}

// TestPromptsListAndGet 验证 prompts/list 与 prompts/get（含缺参校验）。
func TestPromptsListAndGet(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "prompts/list", nil),
		requestLine(2, "prompts/get", map[string]any{
			"name":      "assess-camera",
			"arguments": map[string]any{"target": "192.168.1.10"},
		}),
		requestLine(3, "prompts/get", map[string]any{
			"name":      "assess-camera",
			"arguments": map[string]any{},
		}),
		requestLine(4, "prompts/get", map[string]any{
			"name": "unknown-prompt",
		}),
	})

	prompts := resultOf(t, responses[0])["prompts"].([]any)
	if len(prompts) != 4 {
		t.Fatalf("期望 4 个提示词模板，实际 %d", len(prompts))
	}

	got := resultOf(t, responses[1])
	msgs := got["messages"].([]any)
	text := msgs[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	if !strings.Contains(text, "192.168.1.10") || !strings.Contains(text, "scope_status") {
		t.Errorf("assess-camera 生成内容异常: %s", text)
	}

	if _, ok := responses[2]["error"]; !ok {
		t.Errorf("缺少必填参数 target 应报错")
	}
	if _, ok := responses[3]["error"]; !ok {
		t.Errorf("未知提示词模板应报错")
	}
}

// TestLoggingSetLevelAndSecretRedaction 验证 logging/setLevel 与 -v 日志口令脱敏。
func TestLoggingSetLevelAndSecretRedaction(t *testing.T) {
	responses, logs := runSessionWithOptions(t, []string{
		requestLine(1, "logging/setLevel", map[string]any{"level": "debug"}),
		requestLine(2, "tools/call", map[string]any{
			"name": "onvif_control",
			"arguments": map[string]any{
				"target":   "192.0.2.10",
				"action":   "reboot",
				"username": "admin",
				"password": "SuperSecretPassword123!",
			},
		}),
		requestLine(3, "tools/call", map[string]any{
			"name": "rtsp_probe",
			"arguments": map[string]any{
				"url": "http://admin:AnotherSecret456!@192.0.2.10/live",
			},
		}),
		requestLine(4, "logging/setLevel", map[string]any{"level": "bogus"}),
	}, Options{})

	if _, ok := responses[0]["result"]; !ok {
		t.Fatalf("logging/setLevel(debug) 应成功: %#v", responses[0])
	}
	if _, ok := responses[3]["error"]; !ok {
		t.Fatalf("非法日志级别应返回 error: %#v", responses[3])
	}

	if strings.Contains(logs, "SuperSecretPassword123!") {
		t.Errorf("详细日志泄露了明文 password:\n%s", logs)
	}
	if strings.Contains(logs, "AnotherSecret456!") {
		t.Errorf("详细日志泄露了 URL 中的明文口令:\n%s", logs)
	}
	if !strings.Contains(logs, "[REDACTED]") || !strings.Contains(logs, "REDACTED") {
		t.Errorf("详细日志应包含脱敏占位符:\n%s", logs)
	}
}

// TestProtocolEdgeCasesAndErrorIsolation 验证批处理数组、空 method、残缺 JSON 不污染上一条请求日志元数据，以及输出截断保护。
func TestProtocolEdgeCasesAndErrorIsolation(t *testing.T) {
	responses, logs := runSessionWithOptions(t, []string{
		requestLine(1, "ping", nil),
		`{not-valid-json`,
		`[{"jsonrpc":"2.0","id":2,"method":"ping"}]`,
		`{"jsonrpc":"2.0","id":3,"method":""}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":99,"reason":"user abort"}}`,
		requestLine(4, "tools/call", map[string]any{"name": "pwncamera_help", "arguments": map[string]any{}}),
	}, Options{MaxOutputBytes: 120})

	// 1(ping) + 2(parse error) + 3(batch error) + 4(empty method error) + 5(truncated help); cancelled is notification
	if len(responses) != 5 {
		t.Fatalf("期望 5 条应答，实际 %d: %#v", len(responses), responses)
	}

	if int(responses[1]["error"].(map[string]any)["code"].(float64)) != CodeParseError {
		t.Errorf("畸形 JSON 应报 codeParseError")
	}
	if int(responses[2]["error"].(map[string]any)["code"].(float64)) != CodeInvalidRequest {
		t.Errorf("批处理数组应报 codeInvalidRequest")
	}
	if int(responses[3]["error"].(map[string]any)["code"].(float64)) != CodeInvalidRequest {
		t.Errorf("空 method 应报 codeInvalidRequest")
	}

	// 畸形 JSON 错误日志绝不能串用前一条 ping id=1 的元数据。
	if !strings.Contains(logs, "id=- method=? code=-32700") {
		t.Errorf("解析失败日志应使用空元数据（id=- method=?）:\n%s", logs)
	}
	if !strings.Contains(logs, "NOTIFY   method=notifications/cancelled request_id=99") {
		t.Errorf("日志应记录 notifications/cancelled:\n%s", logs)
	}

	helpText := resultOf(t, responses[4])["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(helpText, "输出已截断") {
		t.Errorf("超过 MaxOutputBytes 应截断并提示，实际:\n%s", helpText)
	}
}

// TestCacheStatusAndScopeLogTools 验证新增的 cache_manage(status) 与 scope_status(action=log)。
func TestCacheStatusAndScopeLogTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)
	auditFile := filepath.Join(home, "audit.jsonl")

	responses, _ := runSessionWithOptions(t, []string{
		requestLine(1, "tools/call", map[string]any{
			"name":      "cache_manage",
			"arguments": map[string]any{"action": "status"},
		}),
		requestLine(2, "tools/call", map[string]any{
			"name":      "scope_status",
			"arguments": map[string]any{"action": "log", "limit": 5},
		}),
	}, Options{AuditLog: auditFile})

	cacheRes := resultOf(t, responses[0])
	if isError, _ := cacheRes["isError"].(bool); isError {
		t.Fatalf("cache_manage(status) 不应报错: %#v", cacheRes)
	}
	cacheText := cacheRes["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(cacheText, "缓存加密状态") {
		t.Errorf("cache_manage(status) 输出异常:\n%s", cacheText)
	}

	logRes := resultOf(t, responses[1])
	if isError, _ := logRes["isError"].(bool); isError {
		t.Fatalf("scope_status(log) 不应报错: %#v", logRes)
	}
	logText := logRes["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(logText, "cache_manage") {
		t.Errorf("scope_status(log) 应包含前一条 cache_manage 审计记录:\n%s", logText)
	}
}

// TestBuildSnapshotImageBlock 验证抓拍图片内联校验逻辑（JPEG/PNG 放行、非图像/超大文件拒绝）。
func TestBuildSnapshotImageBlock(t *testing.T) {
	dir := t.TempDir()

	jpegFile := filepath.Join(dir, "frame.jpg")
	if Err := os.WriteFile(jpegFile, []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}, 0o600); Err != nil {
		t.Fatal(Err)
	}
	block, Err := BuildSnapshotImageBlock(jpegFile)
	if Err != nil {
		t.Fatalf("合法 JPEG 应成功构建 image block: %v", Err)
	}
	if block["type"] != "image" || block["mimeType"] != "image/jpeg" || block["data"] == "" {
		t.Errorf("image block 结构异常: %#v", block)
	}

	textFile := filepath.Join(dir, "not-image.txt")
	if Err := os.WriteFile(textFile, []byte("hello world"), 0o600); Err != nil {
		t.Fatal(Err)
	}
	if _, Err := BuildSnapshotImageBlock(textFile); Err == nil {
		t.Errorf("非图像文件必须被拒绝")
	}
}

// TestHelpManAndDiscoverGuardrails 验证 pwncamera_help(man=true)、discover/hunt 不可信广播门控、
// boolArg 大小写兼容、panic 恢复与 parseMaxOutput。
func TestHelpManAndDiscoverGuardrails(t *testing.T) {
	responses := runSession(t, []string{
		requestLine(1, "tools/call", map[string]any{
			"name":      "pwncamera_help",
			"arguments": map[string]any{"topic": "mcp", "man": true},
		}),
		requestLine(2, "tools/call", map[string]any{
			"name":      "discover_devices",
			"arguments": map[string]any{"mdns": true},
		}),
		requestLine(3, "tools/call", map[string]any{
			"name":      "hunt_lan",
			"arguments": map[string]any{"target": "192.168.1.0/24", "ssdp": true},
		}),
	})

	helpRes := resultOf(t, responses[0])
	if isError, _ := helpRes["isError"].(bool); isError {
		t.Fatalf("pwncamera_help(man=true) 不应报错: %#v", helpRes)
	}
	helpText := helpRes["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(helpText, "pwncamera mcp") {
		t.Errorf("man=true 应返回手册正文: %s", TruncateLog(helpText, 120))
	}

	for _, idx := range []int{1, 2} {
		res := resultOf(t, responses[idx])
		if isError, _ := res["isError"].(bool); !isError {
			t.Errorf("第 %d 条未授权广播发现必须被拒绝: %#v", idx+1, res)
		}
		text := res["content"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(text, "allow_untrusted_discovery_text=true") {
			t.Errorf("拒绝信息应提示 allow_untrusted_discovery_text=true: %s", text)
		}
	}

	if !BoolArg(map[string]any{"flag": "TRUE"}, "flag", false) {
		t.Errorf("boolArg 应不区分大小写识别 TRUE")
	}
	if BoolArg(map[string]any{"flag": "False"}, "flag", true) {
		t.Errorf("boolArg 应不区分大小写识别 False")
	}

	// panic 恢复测试
	panickingTool := NewTool("panic_test", func(map[string]any) (ToolResult, error) {
		panic("boom")
	})
	if _, Err := InvokeToolSafely(panickingTool, nil); Err == nil || !strings.Contains(Err.Error(), "boom") {
		t.Errorf("invokeToolSafely 应捕获 panic 并返回错误，实际: %v", Err)
	}

	if _, Err := ParseMaxOutput("100"); Err == nil {
		t.Errorf("过小的 --max-output 应报错")
	}
	if val, Err := ParseMaxOutput("65536"); Err != nil || val != 65536 {
		t.Errorf("合法 --max-output 解析失败: val=%d err=%v", val, Err)
	}
}
