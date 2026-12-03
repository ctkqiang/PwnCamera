# hunt — 局域网摄像头狩猎

`pwncamera hunt` 在局域网里找「像摄像头」的服务：ONVIF、RTSP、HTTP(S) 面板、
MJPEG 流、WebRTC 网关（MediaMTX / go2rtc），以及手机端 IP 摄像头 App
（IP Webcam / DroidCam）。与 `discover` 的分工：discover 只找 ONVIF 设备、依赖组播；
hunt 先做 TCP 扫描，再按端口做多协议指纹。

## 启动

```bash
pwncamera hunt en0
pwncamera hunt 192.168.1.0/24 --deep
pwncamera hunt --target 192.168.1.0/24 --json
pwncamera hunt --help
```

## 工作方式

| 阶段 | 动作 |
| --- | --- |
| 1. TCP 探活 | 对网段内主机并发探测默认端口（HTTP/HTTPS、RTSP、WebRTC 网关、手机 App 端口） |
| 2. 协议确认 | ONVIF SOAP、RTSP OPTIONS、HTTP(S) 面板与已知端点指纹 |
| 3. 汇总 | 按主机/端口列出类型、应用、证据与可用地址 |

默认端口：80, 81, 88, 443, 554, 1984, 4747, 8000, 8001, 8080, 8081, 8088,
8443, 8554, 8888, 8889, 8899, 9000, 9997。`--ports` 可完全替换；
`--deep` 并入 RTSP / ONVIF 知识库端口（更慢）。

默认扫描所选网卡所在 /24：

- Termux / 双卡手机会优先选 Wi-Fi（`wlan*` / `wlp*`），不会误扫移动数据
  （`rmnet` / `ccmni` / `pdp`）；
- 接口掩码缺失或异常（`/32`、前缀 0）时按 /24 兜底；
- 摄像头几乎都在同一 /24，扫更大网段对现场没有帮助。

## 能识别什么

| 目标 | 依据 |
| --- | --- |
| ONVIF 设备 | `/onvif/device_service` 的 SOAP 应答 |
| RTSP 服务 | OPTIONS 返回 RTSP/1.0，并读取 Server 横幅 |
| MJPEG 摄像头 | `/video`、`/mjpeg`、`/videostream.cgi` 等返回 multipart/x-mixed-replace |
| 抓拍端点 | `/shot.jpg`、`/snapshot.jpg` 等返回 image/jpeg |
| JSON 遥测 | `/sensors.json`（IP Webcam）、`/info.json`、`/status.json` |
| 手机端 App | IP Webcam（`/sensors.json` + 面板标题）、DroidCam（TCP 4747） |
| 雄迈 / XMEye DVRIP | TCP 34567 的 0xFF 20 字节二进制头 + JSON 应答帧（提取设备类型与通道数） |
| 大华 DHIP 私有协议 | TCP 37777 的 32 字节 `"DHIP"` 帧头 + JSON 认证挑战（提取 realm / 加密模式） |
| mDNS / SSDP 广播 | `--mdns` / `--ssdp` 追加 `_rtsp._tcp`、`_axis-video._tcp` 与 UPnP 安全摄像头发现 |
| WebRTC 网关 | MediaMTX（`/v3/paths/list` + 8889）、go2rtc（`/api/streams`）、WHEP/WHIP 信令 |
| HTTP 面板 | 标题 / Server 命中摄像头特征；普通路由器面板默认不报 |
| 需认证面板 | 根路径返回 401/403 的网页面板（摄像头/NVR Web UI 常要求登录），单独标注、不丢弃 |

## 输出

每条命中都带证据，能复核「为什么把它算成摄像头」：

```
[+] 192.168.1.42:8080  IP Webcam（Android 摄像头应用）
   类型 : panel · mjpeg · snapshot · telemetry · webrtc
   媒体 : http://192.168.1.42:8080/video
   证据 : GET /video → 200 multipart/x-mixed-replace（MJPEG 流）
```

`--json` 输出字段稳定的结构化结果：`target` / `scanned_hosts` / `open_hosts` /
`services[]`（host / port / protocol / kinds / app / media / streams / webrtc / evidence）。

## 结果为什么是 0

hunt 在零命中时会打印「开放端口」和排查方向。常见原因：

| 现象 | 处置 |
| --- | --- |
| 0 台有开放端口 | 手机可能走移动数据：`pwncamera hunt wlan0`；或 Wi-Fi 开了 AP 隔离 / 访客网络 |
| 有开放端口但无指纹 | `--all-http -v` 看网页面板；`--deep` 扩大端口；对具体 IP 跑 `pwncamera scan <IP>` |
| 摄像头需要登录 | 会以「HTTP 面板（需认证）」列出，登录后再确认功能 |
| 摄像头在别的网段 | `pwncamera hunt <CIDR>`（默认只扫本机 /24） |
| 走 VPN / 代理 | 断开后重试（扫描请求被带出本网段） |

## 边界

- WebRTC 只覆盖「HTTP 信令面」（WHEP/WHIP、MediaMTX / go2rtc API）；
  纯 UDP 的 ICE / DTLS 端点无法通过主动扫描发现。
- 手机端 App 识别是启发式的：改了端口的 App 可能只能靠面板特征发现。
- HTTP 指纹只发送 GET，不提交凭据、不修改设备；ONVIF / RTSP 确认也只做探测。
- 仅对已授权网段使用。
