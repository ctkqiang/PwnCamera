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

## 能识别什么

| 目标 | 依据 |
| --- | --- |
| ONVIF 设备 | `/onvif/device_service` 的 SOAP 应答 |
| RTSP 服务 | OPTIONS 返回 RTSP/1.0，并读取 Server 横幅 |
| MJPEG 摄像头 | `/video`、`/mjpeg`、`/videostream.cgi` 等返回 multipart/x-mixed-replace |
| 抓拍端点 | `/shot.jpg`、`/snapshot.jpg` 等返回 image/jpeg |
| JSON 遥测 | `/sensors.json`（IP Webcam）、`/info.json`、`/status.json` |
| 手机端 App | IP Webcam（`/sensors.json` + 面板标题）、DroidCam（TCP 4747） |
| WebRTC 网关 | MediaMTX（`/v3/paths/list` + 8889）、go2rtc（`/api/streams`）、WHEP/WHIP 信令 |
| HTTP 面板 | 标题 / Server 命中摄像头特征；普通路由器面板默认不报 |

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

## 边界

- WebRTC 只覆盖「HTTP 信令面」（WHEP/WHIP、MediaMTX / go2rtc API）；
  纯 UDP 的 ICE / DTLS 端点无法通过主动扫描发现。
- 手机端 App 识别是启发式的：改了端口的 App 可能只能靠面板特征发现。
- HTTP 指纹只发送 GET，不提交凭据、不修改设备；ONVIF / RTSP 确认也只做探测。
- 仅对已授权网段使用。
