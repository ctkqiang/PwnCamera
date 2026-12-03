#!/bin/bash
# MCP 真实 stdio 会话冒烟：握手 → 工具列表 → 版本 → 厂商库 → 危险动作拦截。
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

requests = [
    {"jsonrpc": "2.0", "id": 1, "method": "initialize",
     "params": {"protocolVersion": "2025-06-18",
                "clientInfo": {"name": "smoke-test", "version": "0.1"}}},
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


for line in sys.stdin:
    line = line.strip()
    if not line:
        continue

    payload = json.loads(line)
    ident = payload.get("id")

    if ident == 1:
        result = payload["result"]
        check("协议版本协商", result["protocolVersion"] == "2025-06-18", str(result.get("protocolVersion")))
        check("服务器名", result["serverInfo"]["name"] == "pwncamera")
        check("工具能力", "tools" in result["capabilities"])
        check("双语说明", "授权" in result["instructions"] and "AUTHORIZED" in result["instructions"])
    elif ident == 2:
        tools = payload["result"]["tools"]
        check("工具数量 >= 10", len(tools) >= 10, str(len(tools)))
        check("工具描述双语", all("\n" in t["description"] for t in tools))
        check("工具含 Schema", all("inputSchema" in t for t in tools))
        names = {t["name"] for t in tools}
        for expected in ("discover_devices", "scan_target", "audit_target", "onvif_query",
                         "rtsp_inspect", "rtsp_channels", "rtsp_snapshot", "cache_manage"):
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

raise SystemExit(1 if failures else 0)
'

status=$?

# 日志可观测性：默认模式要能看到工具调用；-v 要能看到报文原文。
# 两者都只校验 stderr，stdout 必须始终是纯 JSON-RPC。
VERBOSE_SESSION="$(mktemp)"
VERBOSE_STDERR="$(mktemp)"
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' >"$VERBOSE_SESSION"
"$BIN" mcp -v <"$VERBOSE_SESSION" >/dev/null 2>"$VERBOSE_STDERR"

if [ "$status" -eq 0 ]; then
  if grep -q "tools/call" "$STDERR"; then
    printf '  \033[32m✓\033[0m stderr 记录请求与工具调用\n'
  else
    printf '  \033[31m✗\033[0m stderr 未记录 tools/call\n'
    status=1
  fi

  if grep -q "请求原文" "$VERBOSE_STDERR"; then
    printf '  \033[32m✓\033[0m -v 输出报文原文\n'
  else
    printf '  \033[31m✗\033[0m -v 未输出报文原文\n'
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
