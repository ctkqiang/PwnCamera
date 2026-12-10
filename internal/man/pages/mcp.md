# mcp — 以 MCP 服务端运行，供 LLM 客户端接入

`pwncamera mcp` 启动一个 **MCP（Model Context Protocol）stdio 服务端**：
stdin/stdout 上讲 JSON-RPC 2.0，日志走 stderr。Claude Desktop、Cursor、
自建 agent 都能把它当成一组「摄像头评估工具 + 只读资源 + 预设工作流提示词」调用。

## 启动

```bash
pwncamera mcp
pwncamera mcp -v
pwncamera mcp --scope 192.168.1.0/24 --audit-log auto
pwncamera mcp --max-output 524288
pwncamera mcp --help
```

也可以构建独立入口（适合客户端只能填可执行文件路径的场景）：

```bash
go build -o pwncamera-mcp ./cmd/mcp
./pwncamera-mcp
```

## 客户端配置

```json
{
  "mcpServers": {
    "pwncamera": {
      "command": "pwncamera",
      "args": ["mcp", "--scope", "192.168.1.0/24", "--audit-log", "auto"]
    }
  }
}
```

## 用法

接好之后不用在对话里写 JSON——直接说目标，模型按工具描述与注解选动作：

- 「看看局域网里有哪些摄像头」→ `hunt_lan` / `discover_devices`
- 「评估 192.168.1.10，ONVIF 试 admin/admin」→ `scan_target`
- 「离线排查 Hikvision DS-2CD2042WD V5.4.5 的 CVE」→ `audit_target`（`offline=true`）
- 「列出 192.168.1.10 的 ONVIF 流地址」→ `onvif_query`（`action=streams`）
- 「抓一张 192.168.1.10 的画面给我看」→ `rtsp_snapshot`（`include_image=true`，需要 ffmpeg）
- 「对比基线与复测 JSON 报告」→ `diff_reports`

推荐流程（`initialize` 返回的 instructions 里同样给出）：
`scope_status` → `discover_devices` / `hunt_lan` → `audit_target` → `onvif_query`（info / streams）→ `rtsp_inspect` / `rtsp_channels` → `rtsp_snapshot` → `diff_reports`。

不接客户端时可以直接用管道验证（stdin 关闭后服务端退出）：

```bash
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pwncamera_version","arguments":{}}}' \
  | pwncamera mcp 2>/dev/null
```

`tools/call` 的结果在 `content[].text`（`json=true` 成功时同时提供 `structuredContent`；
`rtsp_snapshot` 开启 `include_image=true` 时附带 `image` 块）；缺参或危险动作没带
`confirm=true` 返回 `isError=true`，未知工具返回 JSON-RPC 错误并附可用工具列表。

## 协议行为

| 方法 | 说明 |
| --- | --- |
| `initialize` | 协商协议版本（2025-11-25 / 2025-06-18 / 2025-03-26 / 2024-11-05），声明 tools / resources / prompts / logging 能力与双语说明 |
| `notifications/initialized` | 标记初始化完成（不回复） |
| `notifications/cancelled` | 记录客户端取消通知（不回复） |
| `tools/list` | 返回 19 个工具、JSON Schema 与 MCP `annotations`（readOnly/destructive/idempotent/openWorld） |
| `tools/call` | 执行工具（含 panic 隔离与输出体积截断保护），返回 `content[]` 与可选 `structuredContent` |
| `resources/list` | 返回 4 个只读资源（`pwncamera://status`、`scope`、`cache`、`audit/recent`） |
| `resources/templates/list` | 返回离线手册页模板 `pwncamera://man/{page}` |
| `resources/read` | 读取只读运行状态、边界、缓存摘要、审计日志或离线手册页 |
| `prompts/list` / `prompts/get` | 返回 4 个内置授权评估工作流提示词（`assess-camera`、`lan-discovery`、`offline-cve-triage`、`remediation-verify`） |
| `logging/setLevel` | 动态调整日志级别（支持 RFC 5424 级别，`debug` 开启详细报文日志） |
| `ping` | 返回空结果 |

## 日志

日志只写 stderr（stdout 是 JSON-RPC 通道，多一个字节都会破坏握手）。

每行固定四段：`HH:MM:SS.mmm pid:<pid> [<通道>] <事件> <结构化字段…>`。
时间精确到毫秒，便于与客户端日志按时间对齐；通道在 `initialize` 之前是
`stdio`，握手之后换成客户端名；事件固定 8 列宽，`grep "RPC ERR"` 能直接
捞出所有失败应答。

| 事件 | 含义 |
| --- | --- |
| `START` | 进程启动：版本、传输、协议、工具/资源/提示词规模、日志级别、授权边界、审计日志 |
| `INIT` | `initialize` 握手：客户端名与版本、协商后的协议版本、framing、客户端 capabilities |
| `NOTIFY` | 客户端通知（`notifications/initialized`、`notifications/cancelled`） |
| `RPC ->` | 入站请求；默认只记 `tools/call`（长任务需要「开始」行），`-v` 记录全部 |
| `RPC <-` | 成功应答：方法、工具名、输出体积、耗时 |
| `RPC ERR` | 错误应答：错误码、消息、耗时（同时计入 `EXIT` 的 `errors`） |
| `WARN` | 协议层拒绝：超长帧、批处理数组、非法 JSON、缺少 method |
| `DEBUG` | 仅 `-v`：脱敏后的报文原文、应答原文、工具输出预览 |
| `EXIT` | 退出：原因（`eof` / `context canceled` / `read error`）、报文数、错误数、进程总耗时 |

```text
22:15:41.403 pid:26205 [stdio         ] START    pwncamera v0.1.37 transport=stdio protocol=2025-11-25 tools=19 resources=4 templates=1 prompts=4 log=info scope=none audit=none max_output=512 KB
22:15:41.404 pid:26205 [stdio         ] WARN     authorized targets only; destructive tools require confirm=true
22:15:41.410 pid:26206 [opencode      ] INIT     client="opencode 2.5.1" protocol=2025-06-18 framing=ndjson caps=[elicitation,roots]
22:15:41.411 pid:26206 [opencode      ] RPC ->   id=3 method=tools/call name=scan_target
22:15:41.412 pid:26206 [opencode      ] RPC <-   id=3 method=tools/call name=scan_target 812 B [1.20s]
22:15:41.412 pid:26206 [opencode      ] RPC ERR  id="server-discover-probe-1" method=server/discover code=-32601 Method not found: server/discover [0.0ms]
22:15:41.413 pid:26206 [opencode      ] EXIT     reason=eof messages=4 errors=1 duration=1.4ms
```

排障时把客户端配置里的 `args` 改成 `["mcp", "-v"]` 即可拿到 `DEBUG` 行。

## 工具（19 个）

| 工具 | 参数要点 |
| --- | --- |
| `discover_devices` | `interface`、`sweep`、`sweep_only`、`sweep_target`、`duration`(≤300s)、`round`、`mdns`/`ssdp`/`all_protocols`（需 `allow_untrusted_discovery_text=true`）、`no_cache` |
| `scan_target` | `target` 必填；`onvif_*`/`rtsp_*` 凭据、`threads`(≤32)、`timeout`、`rate`/`gentle`/`lockout_limit`、`no_video`(默认 true)、`audit` |
| `audit_target` | 在线需 `confirm=true`（且遵守 `--scope`）；`offline` 离线匹配 CVE；支持 `vendor`/`model`/`firmware`/`banner`/`http_ports`/`json` |
| `hunt_lan` | `target` 必填（CIDR/IP/网卡/all）；`ports`、`deep`、`all_http`、`wide`、`inventory`、`json`、`no_*`、`mdns`/`ssdp`（需 `allow_untrusted_discovery_text=true`）、`threads`(≤128) |
| `diff_reports` | 纯本地只读对比两份 `audit --json` 或 `hunt --json` 报告：传 `baseline_file`+`current_file` 或 `baseline_json`+`current_json`，支持 `json=true` |
| `onvif_query` | `target`、`action`（仅允许只读动作 info/users/network/profiles/streams/snapshots/osd/logs/ptz）、`rate`/`gentle`/`lockout_limit` |
| `onvif_control` | `target`、`action`（reboot/reset/move/deface/undeface）、`confirm`、PTZ 方向/秒数、OSD 文本、`rate`/`gentle`/`lockout_limit` |
| `rtsp_banner` / `rtsp_probe` | 目标或完整 `rtsp://`/`rtsps://` URL |
| `rtsp_bruteforce` / `rtsp_channels` | 目标 + 凭据 + 端口 + `rate`/`gentle`/`lockout_limit` |
| `rtsp_snapshot` | 目标 + 凭据 + `out`（留空自动命名）+ `include_image`（多模态直接回传 JPEG） |
| `rtsp_inspect` | `target` 或 `url` + `confirm=true`；默认仅私网/回环（主机名需解析到这些范围）且遵守 `--scope`，SDP 输出为不可信数据 |
| `vendors_list` / `scope_status` / `cache_manage` / `update_check` | 厂商/MAC-OUI 离线查询 / 边界与审计日志（show-check-log）/ 缓存管理（list-show-status-clear-path）/ 只读检查更新 |
| `pwncamera_version` / `pwncamera_help` | 版本信息 / 命令帮助与离线手册（`man=true`） |

## 安全

- 仅限**已获得书面授权**的目标；
- `onvif_control` 的 reboot/reset/deface/undeface 与 `cache_manage clear`
  必须 `confirm=true`，否则拒绝执行并返回提示；
- `onvif_query` 与 `onvif_control` 均做动作白名单硬校验，防止越权或触发交互 shell；
- 全局 `--scope` 同时作用于 `scan_target`、`audit_target`（在线）、`hunt_lan`、`discover_devices`、`onvif_*`、`rtsp_*`；
- `-v` 详细日志自动对 `password` / `onvif_password` / `rtsp_password` 与 URL 凭据脱敏；
- 单次工具文本输出默认上限 512KB（`--max-output` 可调），防止超大扫描结果撑爆上下文窗口；
- 工具输出是纯文本（无 ANSI、无 spinner），可直接进模型上下文；
- MCP 模式不会打印 banner，也不会做版本检查，避免污染 stdout；
- `rtsp_inspect` 的目标范围独立于 `confirm`：默认只允许回环 / 私网 / 链路本地地址，
  以及解析结果全部落在这些范围内的主机名；`.local` 等 mDNS 名通常无法解析，
  需用 IP 或加入 `PWNCAMERA_MCP_ALLOWED_TARGETS`。公网目标需管理员设置
  `PWNCAMERA_MCP_ALLOW_PUBLIC=1`。

## 排障

- 客户端连不上：确认 `command` 是 PATH 里的 `pwncamera`，且 `args` 为 `["mcp"]`；
- 看不到工具：先发 `initialize` 再 `tools/list`；
- 工具报「缺少 target」：检查 `arguments` 字段名是否与 Schema 一致。
