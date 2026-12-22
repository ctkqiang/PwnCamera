# tui — 交互式终端公开摄像头浏览器

`pwncamera tui`（等价于 `pwncamera feeds tui`）提供零外部依赖的纯 Go 全屏交互式终端界面，
可在任意支持 ANSI 的终端（macOS / Linux / Windows / Termux / FreeBSD）中浏览
SG / HK / FI / UK / OSM 5 个公开摄像头与监控点位数据源。

## 主要功能

- **多源即时切换**：数字键 `1`–`5` 或 `Tab` / `Shift+Tab` 切换数据源并自动缓存本次会话结果；
- **关键词过滤**：按 `/` 实时按 ID、道路、行政区或 OSM 标签过滤；
- **终端内联快照预览**：按 `p` 下载公开 JPEG 快照并用纯 Go 渲染 24-bit ANSI 半块字符画（`NO_COLOR=1` 自动降级纯 ASCII）；
- **快照保存与 GeoJSON 导出**：按 `g` 保存原图到 `~/.pwncamera/snapshots/`，按 `e` 导出 JSON / GeoJSON 到 `~/.pwncamera/reports/`；
- **OSM 空间控制**：按 `b` 编辑 `south,west,north,east` 边界框，按 `n` 循环切换内置城市预设（London / Singapore / Hong Kong / Helsinki / Tokyo）。

## 示例

```bash
pwncamera tui
pwncamera tui sg
pwncamera tui osm --bbox 22.275,114.148,22.288,114.172
```
