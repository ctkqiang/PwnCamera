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

日志只写 stderr（stdout 是 JSON-RPC 通道，多一个字节都会破坏握手）：

| 开关 | 输出 |
| --- | --- |
| 默认 | 启动信息（版本 / 工具数 / 资源与提示词 / 协议版本 / pid）+ 每次请求（method / id / 工具名）+ 耗时与输出大小 + 错误 |
| `-v` / `--verbose` / `PWNCAMERA_MCP_VERBOSE=1` / `logging/setLevel(debug)` | 追加**自动脱敏**后的报文原文、应答原文与工具输出预览（口令与 URL 凭据替换为 `[REDACTED]`） |

```text
[mcp] pwncamera v0.1.31 MCP 服务已启动（stdio / JSON-RPC 2.0）
[mcp] 工具 19 个 · 资源 4+模板 · 提示词 4 个 · 协议 2025-11-25 / 2025-06-18 / 2025-03-26 / 2024-11-05 · pid 4242
[mcp] 日志: 默认（请求 / 耗时 / 错误）
[mcp] -> tools/call id=3 name=scan_target
[mcp] <- tools/call id=3 1.2s name=scan_target 812 字节
[mcp] 输入已关闭，服务退出（共处理 8 条报文）
```

排障时把客户端配置里的 `args` 改成 `["mcp", "-v"]` 即可拿到完整脱敏报文。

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
