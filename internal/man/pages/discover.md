# discover — WS-Discovery 持续发现 ONVIF 设备

`pwncamera discover [网卡|all]` 向 `239.255.255.250:3702` 发 WS-Discovery
Probe，收到 ProbeMatches 后解析主机、端口、类型与 scopes。

## 参数

| 参数 | 说明 |
| --- | --- |
| 省略 | 用默认出口网卡 |
| `<网卡名>` | 指定网卡（如 `en0` / `eth0` / `wlan0`） |
| `all` | 轮换全部已配置 IPv4 的网卡 |
| `--no-cache` | 不把发现结果写入缓存 |

## 为什么按网卡指定

WS-Discovery 走链路层组播，不跨网段。多网卡主机（如同时连着办公网
与摄像头网段）只发默认出口会漏设备，因此 `all` 会逐块网卡轮换发送。

## 输出的 scopes

ONVIF 设备把元数据放在 `onvif://www.onvif.org/...` 形式的 scope 里。
常见字段：

- `manufacturer` — 厂商（Hikvision / Dahua / Axis ...）
- `name` — 设备名
- `hardware` — 硬件型号
- `profile` — 支持的 ONVIF profile（S/T/G/M）
- `type` — 设备能力（NetworkVideoTransmitter 等）
- `location/country` — 部署国家

## 缓存

发现的厂商会写入 `~/.pwncamera/cache/<host>.yaml`，后续 `scan` 会用它
把 RTSP 路径集从「通用」收窄到「该厂商」，显著减少组合数。

## 示例

    # 默认网卡，持续发现
    pwncamera discover

    # 指定网卡
    pwncamera discover en0

    # 轮换全部网卡
    pwncamera discover all

CTRL-C 停止并汇报总数；已发现的设备不会重复打印。
