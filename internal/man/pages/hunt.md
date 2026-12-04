# hunt — 局域网摄像头狩猎

`pwncamera hunt` 在局域网里找「像摄像头」的服务：ONVIF、RTSP、HTTP(S) 面板、
MJPEG 流、WebRTC 网关（MediaMTX / go2rtc）、小米米家设备（miIO），以及手机端
IP 摄像头 App（IP Webcam / DroidCam）。与 `discover` 的分工：discover 只找 ONVIF
设备、依赖组播；hunt 先把网段里的在线主机找出来，再叠多协议发现与 TCP 指纹。

## 启动

```bash
pwncamera hunt en0
pwncamera hunt 192.168.1.0/24 --deep
pwncamera hunt 10.0.0.0/16 --wide --inventory
pwncamera hunt 192.168.1.23 --play
pwncamera hunt en0 --grab --grab-dir ~/Pictures/pwncamera
pwncamera hunt 10.0.0.0/16 --wide --report auto
pwncamera hunt --target 192.168.1.0/24 --json
pwncamera hunt --help
```

## 工作方式

| 阶段 | 动作 |
| --- | --- |
| 1. 展开网段 | 按网卡真实掩码计算候选主机；`--wide` 上限 `/16`，默认 `/22` 以内按掩码、更大只扫本 `/24` |
| 2. 存活发现 | 向候选 IP 发最小 UDP 报文触发 ARP，读系统邻居表；只扫描在线主机 |
| 3. 协议发现 | WS-Discovery、mDNS、SSDP、miIO（UDP 54321 广播 + 逐台单播）并行执行 |
| 4. TCP 指纹 | 对开放端口做 ONVIF SOAP、RTSP OPTIONS、HTTP(S) 面板 / MJPEG / 抓拍 / 遥测、雄迈 / 大华私有协议确认 |
| 5. 汇总 | 按主机/端口列出类型、应用、证据与可用地址；`--inventory` 另列全部在线设备 |

默认端口：80, 81, 88, 443, 554, 1984, 4747, 8000, 8001, 8080, 8081, 8088,
8443, 8554, 8888, 8889, 8899, 9000, 9997, 34567, 37777。`--ports` 可完全替换；
`--deep` 并入 RTSP / ONVIF 知识库端口（更慢）。

网段与网卡选择：

- 自动挑默认路由所在的物理网卡（`en0` / `wlan0` / `eth0`），不会误选 macOS
  Internet Sharing 的 `bridge0` 或 Linux 的 `docker0`；
- Termux / 双卡手机优先 Wi-Fi（`wlan*` / `wlp*`），不扫移动数据（`rmnet` / `ccmni` / `pdp`）；
- 默认 `/22` 以内完整扫描；更大的网段（典型：商场 `/16`）要加 `--wide`；
  显式 `--target 10.0.0.0/16` 总是按原样展开，`/8` 会明确报错而不是静默截断；
- 邻居表不可读（Android 10+ / 精简容器）时自动退回完整 TCP 扫描；
  候选超过 4096 台时要求更小 CIDR 或显式 `--no-neighbor`。

## 能识别什么

| 目标 | 依据 |
| --- | --- |
| ONVIF 设备 | WS-Discovery 组播应答，或 `/onvif/device_service` 的 SOAP 应答 |
| RTSP 服务 | OPTIONS 返回 RTSP/1.0，并读取 Server 横幅 |
| MJPEG 摄像头 | `/video`、`/mjpeg`、`/videostream.cgi` 等返回 multipart/x-mixed-replace |
| 抓拍端点 | `/shot.jpg`、`/snapshot.jpg` 等返回 image/jpeg |
| JSON 遥测 | `/sensors.json`（IP Webcam）、`/info.json`、`/status.json` |
| 手机端 App | IP Webcam（`/sensors.json` + 面板标题）、DroidCam（TCP 4747） |
| 小米 / 米家 | miIO 握手应答（UDP 54321，device id + 源 IP），广播被 AP 过滤时靠逐台单播 |
| 雄迈 / XMEye DVRIP | TCP 34567 的 0xFF 20 字节二进制头 + JSON 应答帧（提取设备类型与通道数） |
| 大华 DHIP 私有协议 | TCP 37777 的 32 字节 `"DHIP"` 帧头 + JSON 认证挑战（提取 realm / 加密模式） |
| mDNS / SSDP 广播 | `_rtsp._tcp`、`_axis-video._tcp`、`_miio._udp` 与 UPnP 安全摄像头发现 |
| 手机摄像头应用 | IP Webcam（`/sensors.json` + 标题）、DroidCam（4747）、Iriun / EpocCam / Camo / CameraFi 面板特征 |
| WebRTC 网关 | MediaMTX（`/v3/paths/list` + 8889）、go2rtc（`/api/streams`）、WHEP/WHIP 信令 |
| HTTP 面板 | 标题 / Server 命中摄像头特征；普通路由器面板默认不报 |
| 需认证面板 | 根路径返回 401/403 的网页面板（摄像头/NVR Web UI 常要求登录），单独标注、不丢弃 |

设备清单还会用 MAC OUI 标注厂商：Xiaomi、Hikvision、Dahua、Axis、Reolink、Uniview
等常见摄像头/智能家居厂商。OUI 只作为线索，是否摄像头仍以协议证据为准。

## 手机摄像头：抓帧与实时预览

手机上的 IP Webcam / Iriun / Camo 等应用会在局域网里开 HTTP 服务；hunt 会把它们
单独汇总成「手机摄像头」表，给出主机、应用与流地址。

```bash
# 抓取发现的 MJPEG / 抓拍端点首帧（默认 ~/.pwncamera/snapshots）
pwncamera hunt en0 --grab

# 指定抓帧目录
pwncamera hunt en0 --grab --grab-dir ~/Pictures/pwncamera

# 用 ffplay 打开第一条手机摄像头 HTTP 媒体流
pwncamera hunt 192.168.1.23 --play
```

- `--grab` 每次最多抓 32 个服务；MJPEG 取第一个 JPEG/PNG 分片，单帧上限 8 MiB，
  抓到的路径写入文本输出的「快照」与 JSON 的 `snapshot` 字段。
- `--play` 需要安装 ffmpeg 套件（`ffplay`），只打开 HTTP(S) 媒体地址，不能与
  `--json` 同用。
- 这两个动作都**不会远程打开手机摄像头**：它们只处理已经在网络上供流的应用；
  手机关掉摄像头应用或处于锁屏/权限限制时，扫描看不到任何内容。

## HTML 取证报告

`--report auto|<文件>|<目录>` 把本次结果写成单文件 HTML：

```bash
# 自动落到 ~/.pwncamera/reports/hunt-<目标>-<时间>.html
pwncamera hunt en0 --report auto

# 指定文件或目录（目录内自动命名）
pwncamera hunt 10.0.0.0/16 --wide --report ./reports
pwncamera hunt en0 --report /tmp/mall-evidence.html

# 与 --json 同时用：JSON 里会多一个 report_path 字段
pwncamera hunt en0 --report auto --json
```

报告包含目标、候选/实际扫描规模、邻居发现摘要、在线设备清单、每个服务的
协议/应用/证据/媒体链接，以及 `--grab` 抓到的首帧（base64 内嵌）。`--report`
会自动开启抓帧；单张图超过 3 MiB 时只保留文件路径，不内嵌。

安全约束：报告不含 JavaScript、不引用外部静态资源；设备自报的标题、Server、
证据等全部经 HTML 转义，`javascript:` 等非 HTTP(S) 链接会被丢弃。离线打开即可
查看，适合授权评估的取证与交付。

## 输出

每条命中都带证据，能复核「为什么把它算成摄像头」：

```
[+] 192.168.1.42:8080  IP Webcam（Android 摄像头应用）
   类型 : panel · mjpeg · snapshot · telemetry · webrtc
   媒体 : http://192.168.1.42:8080/video
   证据 : GET /video → 200 multipart/x-mixed-replace（MJPEG 流）
```

只有 MAC 厂商命中、没有协议指纹的设备会先以「MAC 厂商候选（未验证）」列出；
`--inventory` 追加完整设备清单：

```
│ 局域网设备清单
主机           MAC / 厂商                    开放端口      服务
192.168.1.20   Xiaomi（小米 / 米家）(...)   54321         Xiaomi 米家设备（miIO）
```

`--json` 输出字段稳定的结构化结果：`target` / `candidate_hosts` / `scanned_hosts` /
`open_hosts` / `neighbor_discovery` / `hosts[]` / `services[]`
（host / port / protocol / kinds / app / vendor / media / streams / webrtc / evidence）。

## 结果为什么是 0

hunt 在零命中时会打印近邻发现结果、开放端口和设备清单。常见原因：

| 现象 | 处置 |
| --- | --- |
| 0 台有开放端口 | 手机可能走移动数据：`pwncamera hunt wlan0`；或 Wi-Fi 开了 AP 隔离 / 访客网络 |
| 邻居发现在线数远小于候选 | 目标跨路由 / 开了 AP 隔离；加 `--wide` 扫整个掩码网段，或指定真实 CIDR |
| 家中小米摄像头扫不到 | 确认手机与摄像头在同一 Wi-Fi；hunt 会发 miIO UDP 54321 单播，米家设备应出现在清单里 |
| 手机摄像头已列出但没有画面 | 用 `--grab` 确认首帧；部分应用需要先在 App 里点「开始」或允许局域网访问 |
| 有开放端口但无指纹 | `--all-http -v` 看网页面板；`--deep` 扩大端口；对具体 IP 跑 `pwncamera scan <IP>` |
| 摄像头需要登录 | 会以「HTTP 面板（需认证）」列出，登录后再确认功能 |
| 摄像头在别的网段 | `pwncamera hunt <CIDR> --wide` |
| 走 VPN / 代理 | 断开后重试（扫描请求被带出本网段） |

## 边界

- WebRTC 只覆盖「HTTP 信令面」（WHEP/WHIP、MediaMTX / go2rtc API）；
  纯 UDP 的 ICE / DTLS 端点无法通过主动扫描发现。
- 手机端 App 识别是启发式的：改了端口的 App 可能只能靠面板特征发现。
- miIO 只做握手识别，不携带 token、不解密、不读取设备状态；
  米家灯泡/插座等使用同一协议，清单里会标成「可能是摄像头/网关」，需结合厂商与端口判断。
- HTTP 指纹只发送 GET，不提交凭据、不修改设备；ONVIF / RTSP 确认也只做探测。
- ARP 存活发现只在本机直连广播域有效；跨网段目标自动退回完整扫描。
- 仅对已授权网段使用。
