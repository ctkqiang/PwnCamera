# web — Gin 本地 Web 看板：浏览器实时浏览公开摄像头

`pwncamera web` 用 [Gin](https://github.com/gin-gonic/gin) 起一个本地 HTTP 服务，
把 `pwncamera feeds` 的 5 个公开数据源（新加坡 LTA / 香港运输署 / 芬兰 Digitraffic /
伦敦 TfL JamCams / OpenStreetMap Overpass）渲染成自动刷新的浏览器页面。

每个刷新周期（默认 5 秒）：

1. 浏览器轮询 `GET /api/cameras`；
2. 服务端按短 TTL 缓存重新拉取各数据源清单（多个标签页只回源一次）；
3. 页面重建卡片，带上新的 `?t=` 时间戳，图片经 `GET /api/snapshot/:provider/:id` 重新代理。

## 快速开始

```bash
pwncamera web                 # 全部数据源 → http://127.0.0.1:8080
pwncamera web sg              # 只看新加坡 LTA
pwncamera web uk --has-video  # 伦敦 TfL（含 MP4 流的点位）
pwncamera web all --addr 0.0.0.0:8080 --refresh 3
```

## 端点

| 方法与路径 | 说明 |
| --- | --- |
| `GET /` | 单页看板：内联样式与脚本，无外部 CDN，离线可用 |
| `GET /api/sources` | 数据源目录（`id` / 地区 / 提供方 / 分类 / 端点） |
| `GET /api/cameras?provider=all&q=&available=1&video=1&limit=` | 实时清单：每个数据源一块，含 `cameras[]`、`error`、`warnings`、`elapsed_ms` |
| `GET /api/snapshot/:provider/:id` | 快照代理：按「数据源 + 摄像头 ID」从已注册源取图，返回原图字节 |
| `GET /healthz` | 存活探针：`{"ok":true,"refresh_ms":5000}` |

> 慢数据源（典型是 OSM Overpass，常见 10–25 秒）超过软截止时间（默认取刷新间隔，
> 上限 5 秒）时先返回 `"pending": true`，后台继续拉取；下一个刷新周期命中缓存自动补齐，
> 不会把其他数据源一起拖住。

## 选项

| 开关 | 说明 |
| --- | --- |
| `--addr <主机:端口>` | 监听地址，默认 `127.0.0.1:8080`（只监听本机） |
| `--refresh <秒>` | 浏览器刷新间隔，默认 5，范围 1–300 |
| `-q, --query <关键词>` | 按 ID / 名称 / 道路 / 区域 / 标签过滤 |
| `--limit <N>` | 每个数据源最多展示条数（默认 60；`0` 表示不限） |
| `--available-only` / `--has-video` | 仅保留可用摄像头 / 带视频流的摄像头 |
| `--api-key` / `--format` / `--bbox` / `--lat` / `--lon` / `--radius` / `--endpoint` / `--timeout` | 与 `pwncamera feeds` 同义 |
| `-v, --verbose` | 输出详细请求依据（并打开 Gin 调试日志，写 stderr） |

## 安全边界

- **默认只监听 `127.0.0.1`**：改成 `0.0.0.0` 会在启动时告警——局域网内任何人都能打开看板。
- **不是开放代理**：快照端点只接受已注册数据源里存在的 `provider + camera id`，
  真实 URL 由服务端查表得到，页面无法指定任意地址（天然挡掉 SSRF）。
- **只读**：不写缓存目录、不发任何扫描流量，只请求公开数据源端点。
- 页面不含外部脚本/字体/CDN，断网时样式与交互仍可用（只是没有新快照）。

## 示例：页面长什么样

- 顶部：标题、范围、状态胶囊（刷新中 / 更新于 HH:MM:SS · 123ms）、统计（展示 N · 快照 M）。
- 控制条：数据源下拉、关键词搜索（`/` 聚焦）、仅可用、刷新间隔、暂停/继续。
- 卡片网格：快照缩略图（点击新标签打开原图）、名称、`#ID`、地区 / 道路、坐标、
  可用/离线徽标、媒体类型（JPEG / MP4）、数据源徽标、更新时间。
- 数据源报错（例如上游限流）以横幅提示，不影响其他源继续刷新。

## 相关

- `pwncamera feeds` — 命令行清单 / 详情 / 抓拍 / JSON / GeoJSON
- `pwncamera tui` — 终端内交互式浏览器（同一套数据源）
