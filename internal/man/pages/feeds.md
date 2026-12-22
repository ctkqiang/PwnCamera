# feeds — 公开摄像头数据源与监控点位注册表

`pwncamera feeds` 以纯 Go 只读方式接入 5 个公开开放数据摄像头与监控点位注册表，
涵盖新加坡、香港、芬兰、英国伦敦的官方交通/气象快照以及全球 OpenStreetMap
Overpass 监控点位元数据（`man_made=surveillance`）。

## 内置数据源

| ID | 地区 / 范围 | 数据源 / 提供方 | 分类 | 格式 / 协议 | 端点 / 说明 |
| --- | --- | --- | --- | --- | --- |
| `sg` | Singapore | LTA / Data.gov.sg | Traffic | JSON + JPEG snapshot | `https://api.data.gov.sg/v1/transport/traffic-images`（可选 `x-api-key` 提额） |
| `hk` | Hong Kong | Transport Dept / DATA.GOV.HK | Traffic | XML / CSV registry + JPEG snapshot | `https://tdcctv.data.one.gov.hk/`（如 `BC101F.JPG`） |
| `fi` | Finland | Fintraffic Digitraffic | Traffic / Weather | REST JSON + snapshot | `digitraffic.fi`（`/api/weathercam/v1/...`） |
| `uk` | UK (London) | TfL JamCams | Traffic | JSON + JPEG / MP4 | `https://api.tfl.gov.uk/Place/Type/JamCam`（推荐但不强制 `app_key`） |
| `osm` | Global (Metadata) | OpenStreetMap Overpass | Map / Registry | Overpass JSON / GeoJSON | `man_made=surveillance`（位置/密度元数据，通常无实时视频 URL） |

## 常用命令

```bash
pwncamera feeds
pwncamera feeds list sg --limit 20
pwncamera feeds hk --format csv --query Central
pwncamera feeds fi --query Helsinki --geojson --out helsinki.geojson
pwncamera feeds uk --has-video --limit 15
pwncamera feeds osm --bbox 51.500,-0.145,51.520,-0.115 --geojson
pwncamera feeds show uk JamCams_00001.08003
pwncamera feeds grab hk BC101F --direct --out auto
pwncamera feeds tui uk
```

## 环境变量

- `PWNCAMERA_SG_API_KEY`（或 `DATA_GOV_SG_API_KEY`）：新加坡 Data.gov.sg 可选 `x-api-key`
- `PWNCAMERA_TFL_API_KEY`（或 `TFL_APP_KEY`）：伦敦 TfL 可选 `app_key`
