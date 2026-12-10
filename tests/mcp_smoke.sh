#!/bin/bash
# MCP 真实 stdio 会话冒烟：握手 → 工具列表(含注解) → 资源 → 提示词 → 工具调用 → 危险动作与越权拦截 → 日志脱敏。
#
# 用法: ./tests/mcp_smoke.sh [二进制路径]
# 需要先 make build（二进制里有 mcp 子命令）。
set -u

BIN="${1:-./build/pwncamera}"
SESSION="$(mktemp)"
STDERR="$(mktemp)"

if [ ! -x "$BIN" ]; then
  echo "找不到可执行文件：$BIN（先 make build）"
  exit 1
fi

python3 - "$SESSION" <<'PY'
import json, sys

baseline = json.dumps({
    "target": "192.168.1.10",
    "findings": [{"id": "CVE-2021-36260", "severity": "critical", "title": "命令注入"}],
}, ensure_ascii=False)
current = json.dumps({
    "target": "192.168.1.10",
    "findings": [],
}, ensure_ascii=False)

requests = [
    {"jsonrpc": "2.0", "id": 1, "method": "initialize",
     "params": {"protocolVersion": "2025-06-18",
                "clientInfo": {"name": "smoke-test", "version": "0.2"}}},
    {"jsonrpc": "2.0", "method": "notifications/initialized"},
    {"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
    {"jsonrpc": "2.0", "id": 3, "method": "tools/call",
     "params": {"name": "pwncamera_version", "arguments": {}}},
    {"jsonrpc": "2.0", "id": 4, "method": "tools/call",
     "params": {"name": "vendors_list", "arguments": {"keyword": "hik"}}},
    # 危险动作不带 confirm：必须被拒绝
    {"jsonrpc": "2.0", "id": 5, "method": "tools/call",
     "params": {"name": "onvif_control",
                "arguments": {"target": "192.0.2.10", "action": "reboot"}}},
    # 只读 onvif_query 传入破坏性动作：必须被拒绝
    {"jsonrpc": "2.0", "id": 6, "method": "tools/call",
     "params": {"name": "onvif_query",
                "arguments": {"target": "192.0.2.10", "action": "reboot"}}},
    # diff_reports 内联对比 + structuredContent
    {"jsonrpc": "2.0", "id": 7, "method": "tools/call",
     "params": {"name": "diff_reports",
                "arguments": {"baseline_json": baseline, "current_json": current, "json": True}}},
    # Resources 能力
    {"jsonrpc": "2.0", "id": 8, "method": "resources/list"},
    {"jsonrpc": "2.0", "id": 9, "method": "resources/read",
     "params": {"uri": "pwncamera://status"}},
    {"jsonrpc": "2.0", "id": 10, "method": "resources/read",
     "params": {"uri": "pwncamera://man/mcp"}},
    # Prompts 能力
    {"jsonrpc": "2.0", "id": 11, "method": "prompts/list"},
    {"jsonrpc": "2.0", "id": 12, "method": "prompts/get",
     "params": {"name": "assess-camera", "arguments": {"target": "192.168.1.10"}}},
    # Logging 能力
    {"jsonrpc": "2.0", "id": 13, "method": "logging/setLevel",
     "params": {"level": "info"}},
]

with open(sys.argv[1], "w", encoding="utf-8") as handle:
    for item in requests:
        handle.write(json.dumps(item, ensure_ascii=False) + "\n")
PY

NO_COLOR=1 PWNCAMERA_HOME="${PWNCAMERA_HOME:-/tmp/pwncamera-mcp-smoke}" \
  "$BIN" mcp < "$SESSION" 2>"$STDERR" | python3 -c '
import json
import sys

failures = 0


def check(name, condition, detail=""):
    global failures
    if condition:
        print("  \033[32m✓\033[0m " + name)
        return
    failures += 1
    print("  \033[31m✗\033[0m " + name + ("  " + detail if detail else ""))


seen_ids = set()

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue

    payload = json.loads(line)
    ident = payload.get("id")
    seen_ids.add(ident)

    if ident == 1:
        result = payload["result"]
        check("协议版本协商", result["protocolVersion"] == "2025-06-18", str(result.get("protocolVersion")))
        check("服务器名", result["serverInfo"]["name"] == "pwncamera")
        caps = result["capabilities"]
        check("完整能力声明 (tools/resources/prompts/logging)",
              all(k in caps for k in ("tools", "resources", "prompts", "logging")), str(list(caps.keys())))
        check("双语说明", "授权" in result["instructions"] and "AUTHORIZED" in result["instructions"])
    elif ident == 2:
        tools = payload["result"]["tools"]
        check("工具数量 == 19", len(tools) == 19, str(len(tools)))
        check("工具描述双语", all("\n" in t["description"] for t in tools))
        check("工具含 Schema", all("inputSchema" in t for t in tools))
        check("工具含 ToolAnnotations", all("annotations" in t for t in tools))
        names = {t["name"] for t in tools}
        for expected in ("discover_devices", "scan_target", "audit_target", "diff_reports",
                         "onvif_query", "rtsp_inspect", "rtsp_channels", "rtsp_snapshot", "cache_manage"):
            check("包含工具 " + expected, expected in names)
    elif ident == 3:
        text = payload["result"]["content"][0]["text"]
        check("版本工具返回文本", "版本" in text)
        check("输出无 ANSI", "\x1b[" not in text)
    elif ident == 4:
        text = payload["result"]["content"][0]["text"]
        check("厂商工具返回结果", "厂商" in text or "Hikvision" in text)
    elif ident == 5:
        result = payload["result"]
        check("危险动作未确认被拒绝", result["isError"] is True)
        check("拒绝信息要求 confirm", "confirm=true" in result["content"][0]["text"])
    elif ident == 6:
        result = payload["result"]
        check("onvif_query 拒绝破坏性动作", result["isError"] is True)
    elif ident == 7:
        result = payload["result"]
        check("diff_reports 成功执行", result["isError"] is False)
        sc = result.get("structuredContent", {})
        check("diff_reports 返回 structuredContent", sc.get("mode") == "audit" and len(sc.get("fixed_findings", [])) == 1)
    elif ident == 8:
        resources = payload["result"]["resources"]
        check("resources/list 返回只读资源", len(resources) >= 4, str(len(resources)))
    elif ident == 9:
        status_doc = json.loads(payload["result"]["contents"][0]["text"])
        check("resources/read status 返回合法 JSON", status_doc.get("name") == "pwncamera")
    elif ident == 10:
        man_text = payload["result"]["contents"][0]["text"]
        check("resources/read man/mcp 返回手册内容", "pwncamera mcp" in man_text)
    elif ident == 11:
        prompts = payload["result"]["prompts"]
        check("prompts/list 返回工作流模板", len(prompts) == 4, str(len(prompts)))
    elif ident == 12:
        msgs = payload["result"]["messages"]
        check("prompts/get assess-camera 注入目标", "192.168.1.10" in msgs[0]["content"]["text"])
    elif ident == 13:
        check("logging/setLevel 成功", payload["result"].get("level") == "info")

check("收到全部 13 条应答", seen_ids == set(range(1, 14)), str(sorted(seen_ids)))
raise SystemExit(1 if failures else 0)
'

status=$?

# 日志可观测性与脱敏：默认模式记录工具调用；-v 输出报文原文且脱敏口令。
VERBOSE_SESSION="$(mktemp)"
VERBOSE_STDERR="$(mktemp)"
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"onvif_control","arguments":{"target":"192.0.2.10","action":"reboot","password":"SmokeSecretPassword99!"}}}' >"$VERBOSE_SESSION"
"$BIN" mcp -v <"$VERBOSE_SESSION" >/dev/null 2>"$VERBOSE_STDERR"

if [ "$status" -eq 0 ]; then
  if grep -q "tools/call" "$STDERR"; then
    printf '  \033[32m✓\033[0m stderr 记录请求与工具调用\n'
  else
    printf '  \033[31m✗\033[0m stderr 未记录 tools/call\n'
    status=1
  fi

  # 事件日志固定列布局：HH:MM:SS.mmm pid:<n> [<通道>] <事件>
  if grep -Eq '^[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3} pid:[0-9]+ \[[^]]+\] (START|INIT|NOTIFY|RPC ->|RPC <-|RPC ERR|WARN|DEBUG|EXIT)' "$STDERR"; then
    printf '  \033[32m✓\033[0m 事件日志为固定列布局（时间 pid 通道 事件）\n'
  else
    printf '  \033[31m✗\033[0m 事件日志列布局不符\n'
    status=1
  fi

  if grep -q "DEBUG.*frame <- " "$VERBOSE_STDERR"; then
    printf '  \033[32m✓\033[0m -v 输出报文原文\n'
  else
    printf '  \033[31m✗\033[0m -v 未输出报文原文\n'
    status=1
  fi

  if grep -q "SmokeSecretPassword99!" "$VERBOSE_STDERR"; then
    printf '  \033[31m✗\033[0m -v 泄露了明文口令\n'
    status=1
  elif grep -q "\[REDACTED\]" "$VERBOSE_STDERR"; then
    printf '  \033[32m✓\033[0m -v 自动脱敏敏感口令字段\n'
  else
    printf '  \033[31m✗\033[0m -v 未发现脱敏标记\n'
    status=1
  fi
fi

rm -f "$VERBOSE_SESSION" "$VERBOSE_STDERR"

echo
if [ "$status" -eq 0 ]; then
  echo "MCP 冒烟全部通过"
else
  echo "MCP 冒烟失败，stderr："
  cat "$STDERR"
fi

rm -f "$SESSION" "$STDERR"

exit "$status"
