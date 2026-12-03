# mcp — 以 MCP 服务端运行，供 LLM 客户端接入

`pwncamera mcp` 启动一个 **MCP（Model Context Protocol）stdio 服务端**：
stdin/stdout 上讲 JSON-RPC 2.0，日志走 stderr。Claude Desktop、Cursor、
自建 agent 都能把它当成一组「摄像头评估工具」调用。

## 启动

```bash
pwncamera mcp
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
      "args": ["mcp"]
    }
  }
}
```

## 用法

接好之后不用在对话里写 JSON——直接说目标，模型按工具描述选动作：

- 「看看局域网里有哪些摄像头」→ `discover_devices`
- 「评估 192.168.1.10，ONVIF 试 admin/admin」→ `scan_target`
- 「列出 192.168.1.10 的 ONVIF 流地址」→ `onvif_query`（`action=streams`）
- 「抓一张 192.168.1.10 的画面」→ `rtsp_snapshot`（需要 ffmpeg）

推荐流程（`initialize` 返回的 instructions 里同样给出）：
`discover_devices` → `onvif_query`（info / streams）→ `rtsp_channels` → `rtsp_snapshot`。

不接客户端时可以直接用管道验证（stdin 关闭后服务端退出）：

```bash
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pwncamera_version","arguments":{}}}' \
  | pwncamera mcp 2>/dev/null
```

`tools/call` 的结果在 `content[].text`；缺参或危险动作没带 `confirm=true` 返回
`isError=true`，未知工具返回 JSON-RPC 错误并附可用工具列表。

## 协议行为

| 方法 | 说明 |
| --- | --- |
| `initialize` | 协商协议版本（2025-06-18 / 2025-03-26 / 2024-11-05），返回工具能力与双语说明 |
| `notifications/initialized` | 忽略 |
| `tools/list` | 返回 18 个工具及 JSON Schema |
| `tools/call` | 执行工具，返回 `content[].text`；失败时 `isError=true` |
| `ping` | 返回空结果 |
| `resources/list`、`prompts/list` | 返回空列表（兼容客户端探测） |

## 日志

日志只写 stderr（stdout 是 JSON-RPC 通道，多一个字节都会破坏握手）：

| 开关 | 输出 |
| --- | --- |
| 默认 | 启动信息（版本 / 工具数 / 协议版本 / pid）+ 每次请求（method / id / 工具名）+ 耗时与输出大小 + 错误 |
| `-v` / `--verbose` / `PWNCAMERA_MCP_VERBOSE=1` | 追加报文原文、应答原文与工具输出预览 |

```text
[mcp] pwncamera v0.1.4 MCP 服务已启动（stdio / JSON-RPC 2.0）
[mcp] 工具 15 个 · 协议 2025-06-18 / 2025-03-26 / 2024-11-05 · pid 4242
[mcp] 日志: 默认（请求 / 耗时 / 错误）
[mcp] -> tools/call id=3 name=scan_target
[mcp] <- tools/call id=3 1.2s name=scan_target 812 字节
[mcp] 输入已关闭，服务退出（共处理 8 条报文）
```

排障时把客户端配置里的 `args` 改成 `["mcp", "-v"]` 即可拿到完整报文。

## 工具

| 工具 | 参数要点 |
| --- | --- |
| `discover_devices` | `interface`、`sweep`、`sweep_only`、`sweep_target`、`duration`(≤300s)、`no_cache` |
| `scan_target` | `target` 必填；`onvif_*`/`rtsp_*` 凭据、`threads`(≤32)、`timeout`、`no_video`(默认 true) |
| `audit_target` | 在线需 `confirm=true`；`offline` 离线匹配 CVE；可带 vendor/model/firmware/banner |
| `hunt_lan` | `target` 必填（CIDR/IP/网卡/all）；`ports`、`deep`、`all_http`、`no_http`、`threads`(≤128)、`timeout` |
| `onvif_query` | `target`、`action`（info/users/network/profiles/streams/snapshots/osd/logs/ptz） |
| `onvif_control` | `target`、`action`、`confirm`、PTZ 方向/秒数、OSD 文本 |
| `rtsp_banner` / `rtsp_probe` | 目标或完整 `rtsp://` URL |
| `rtsp_bruteforce` / `rtsp_channels` | 目标 + 凭据 + 端口 |
| `rtsp_snapshot` | 目标 + 凭据 + `out`（留空自动命名） |
| `rtsp_inspect` | `target` 或 `url` + `confirm=true`；默认仅私网/回环（主机名需解析到这些范围），SDP 输出为不可信数据 |
| `vendors_list` / `scope_status` / `cache_manage` / `update_check` | 关键词 / 边界预检 / list-show-clear-path / 无参数 |

## 安全

- 仅限**已获得书面授权**的目标；
- `onvif_control` 的 reboot/reset/deface/undeface 与 `cache_manage clear`
  必须 `confirm=true`，否则拒绝执行并返回提示；
- 工具输出是纯文本（无 ANSI、无 spinner），可直接进模型上下文；
- MCP 模式不会打印 banner，也不会做版本检查，避免污染 stdout。
- `rtsp_inspect` 的目标范围独立于 `confirm`：默认只允许回环 / 私网 / 链路本地地址，
  以及解析结果全部落在这些范围内的主机名；`.local` 等 mDNS 名通常无法解析，
  需用 IP 或加入 `PWNCAMERA_MCP_ALLOWED_TARGETS`。公网目标需管理员设置
  `PWNCAMERA_MCP_ALLOW_PUBLIC=1`。

## 排障

- 客户端连不上：确认 `command` 是 PATH 里的 `pwncamera`，且 `args` 为 `["mcp"]`；
- 看不到工具：先发 `initialize` 再 `tools/list`；
- 工具报「缺少 target」：检查 `arguments` 字段名是否与 Schema 一致。
