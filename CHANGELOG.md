# Changelog

## [0.19.0] — 文档：`pwncamera web` 实时看板与公开摄像头

### 文档

- **README（中文）** 新增「公开摄像头实时看板（web）」整节：默认地址
  `http://127.0.0.1:8080`、快速开始、全部开关表（`--addr` / `--refresh` /
  `-q` / `--limit` / `--available-only` / `--has-video` …）、页面内容说明、
  5 个 HTTP 端点、设计取舍（默认只监听本机、非开放代理、短 TTL 缓存、
  慢源 pending 软截止、离线可用）；「快速开始」补充 `pwncamera web sg`；
  换端口示例覆盖 `--addr 0.0.0.0:880`（已放行端口）。
- **README_EN.md** 同步新增 “Live public-camera dashboard (web)” 整节与快速开始示例。
- **文档站（Vue）**：
  - 新增 `WebSection.vue`（`#web`，导航「Web 看板」）：本地地址卡片、快速开始、
    HTTP 端点表、五条设计取舍与安全提示；
  - `content.ts` 新增 `webEndpoints` / `webQuickStart` / `webNotes`，功能卡片补
    「浏览器实时看板」，命令参考新增 `feeds / tui`（公开摄像头数据源）与
    `web`（本地实时看板）两组，页脚加入看板入口；
  - 章节编号顺延（原理 06、输出 07、平台 08、常见问题 09）。

## [0.18.0] — `pwncamera web`：Gin 本地 Web 看板（公开摄像头实时浏览）

### 新增

- **`pwncamera web [数据源|all]`**：用 Gin 起本地 HTTP 服务，把 `feeds` 的
  5 个公开数据源（SG / HK / FI / UK / OSM）渲染成浏览器里自动刷新的看板，
  默认监听 `127.0.0.1:8080`、每 5 秒刷新。
- 页面（`GET /`）：单文件内联样式与脚本、无外部 CDN；顶部状态胶囊
  （刷新中 / 更新于 HH:MM:SS · 耗时）、展示/快照统计；数据源下拉、关键词
  过滤（`/` 聚焦）、仅可用、刷新间隔（2/5/10/30/60s）、暂停/继续；
  卡片含快照缩略图（点击开原图）、名称、`#ID`、地区/道路、坐标、可用/离线、
  媒体类型与数据源徽标；上游报错按数据源分条提示。
- 接口：`GET /api/cameras`（`provider/q/available/video/limit`，每个数据源
  一块，带 `error`/`warnings`/`elapsed_ms`）、`GET /api/sources`、
  `GET /api/snapshot/:provider/:id`、`GET /healthz`。
- **快照代理**：只按「已注册数据源 + 摄像头 ID」查表取图，页面不能指定任意
  URL（挡掉 SSRF）；清单与快照都带短 TTL 缓存（刷新间隔的一半），多个标签页
  同时开着只回源一次。
- 选项：`--addr`（默认只监听本机，改成 `0.0.0.0` 启动时告警）、`--refresh`
  （1–300 秒）、`-q/--query`、`--limit`（默认每个源 60，`0` 不限）、
  `--available-only`、`--has-video`、`--api-key`、`--format`、`--bbox`、
  `--lat/--lon`、`--radius`、`--endpoint`、`--timeout`、`-v`。
- `feeds` 清单输出新增「浏览器实时看板: pwncamera web <id>」提示；
  `help` / `feeds --help` 风格一致，新增手册页 `man web`。
- 依赖：引入 `github.com/gin-gonic/gin`。

### 测试

- `tests/webui_test.go`：首页模板与无外部 CDN、`/api/cameras` 过滤
  （q / available / limit）、`snapshot_path`、未知数据源 400、快照代理
  字节与 Content-Type、TTL 缓存只回源一次、未知摄像头/伪造 URL 404、
  `/api/sources`、`/healthz`、`ParseWebOptions` 全量校验；
- `tests/cli_smoke.sh` 新增 7 项 `web` 冒烟（帮助、非法刷新间隔、未知数据源、
  多余位置参数、`help web`、`man web`）。

## [0.17.0] — MCP 事件日志：毫秒时间戳 · pid · 通道 · 固定事件列

### 改进

- MCP 服务端日志改为运维友好的固定列布局，一行四段：
  `HH:MM:SS.mmm pid:<pid> [<通道>] <事件> <结构化字段…> [耗时]`。时间精确到毫秒，
  便于与客户端日志按时间对齐；pid 让一个客户端拉起多个服务进程时仍能分辨来源。
- 事件固定 8 列宽：`START` / `INIT` / `NOTIFY` / `RPC ->` / `RPC <-` / `RPC ERR` /
  `WARN` / `DEBUG` / `EXIT`。`grep "RPC ERR"` 能直接捞出所有失败应答。
- 通道列 14 列定宽：`initialize` 之前是 `stdio`，握手之后换成客户端名——
  多客户端混流时一眼看出是谁在调。
- `START` 取代原先 6 行 `[mcp]` 启动横幅，一行给出：版本、传输、协议、工具 /
  资源 / 模板 / 提示词规模、日志级别、授权边界、审计日志、输出上限。
- `INIT` 记录客户端名与版本、协商后的协议版本、framing 与客户端 capabilities。
- `RPC <-` / `RPC ERR` 统一带 `method=`、`name=`（工具名）、输出体积与 `[耗时]`；
  字符串请求 id 保留引号（`id="probe-1"`），与数字 id 区分。
- `EXIT` 给出退出原因（`eof` / `context canceled` / `read error`）、报文数、
  错误数与进程总耗时。
- `-32601` 改用 JSON-RPC 规范文案 `Method not found: <method>`。
- `pwncamera mcp --help`、手册页 `mcp`、README（中英）同步日志格式说明。

### 测试

- 新增 `TestLogLineFormat`：正则逐行校验「时间 pid 通道 事件」列布局、通道补位、
  字符串 id 引号与 `[耗时]` 结尾；
- `TestLoggingObservability` / `TestVerboseLogging` / 取消通知断言迁移到新格式；
- `tests/mcp_smoke.sh` 增加事件日志列布局检查。

## [0.16.0] — 移动端信号定位页、全命令终端与中英双语文档

### 新增

- **移动端「信号定位」页**：底部导航新增「定位」页签，复用桌面 `locate` 的
  同一套实现（`functions.ReadWifiNetworks` / `BuildLocateReading` /
  `SelectLocateNetworks`），展示实时信号条、`▲ 变热 / ▼ 变冷 / — 持平`
  趋势、「像摄像头」标记与附近信号统计，停止后输出整趟走动的峰值表；
  读数间隔可选 1 / 2 / 5 秒。Android / iOS 不向第三方应用开放 Wi-Fi 扫描
  结果，页面会明确说明并指向桌面 CLI，桌面调试构建可直接使用。
- **移动端终端补齐全部子命令**：新增 `locate` 与快捷命令按钮，
  `hunt` / `scan` / `onvif` / `rtsp` / `crack` / `diff` / `scope` / `cache` /
  `man` / `vendors` / `version` / `help` 与桌面 CLI 一一对应；`mcp`、`update`、
  `onvif shell`、`rtsp play` 给出「为什么只在桌面运行」的说明而不是静默失败。
- **CLI 复用层导出**：`LocateReading` / `LocatePeak` / `BuildLocateReading` /
  `SelectLocateNetworks` / `LocateUnavailable` 公开给移动端复用；趋势基线改为
  在 `BuildLocateReading` 内就地更新，调用方不必再自己维护上一轮读数。
- **Makefile 覆盖全部移动端目标**：新增 `mobile-build` / `mobile-run` /
  `mobile-fmt` / `mobile-fmt-check` / `mobile-vet` / `mobile-check` /
  `mobile-lint` / `mobile-clean` 与一条命令跑完两套检查的 `check-all`；
  `mobile-test` 改为 `-count=1`，避免缓存掩盖失败。
- **中英双语文档**：新增 [`README_EN.md`](README_EN.md)（英文版），
  `README.md` 保持中文并在标题下提供语言切换；移动端新增文案全部中英对照，
  `mobile/README.md` 同步定位页、终端命令与 make 目标。

### 测试

- 移动端新增 `locate_page_test.go`：页签顺序、间隔校验、状态行 / 趋势中英
  本地化、峰值表定宽补位、两种语言下重建页面；
- 移动端页签数量与标题断言更新为「发现 / 定位 / 终端 / 设置」；
- `make mobile-check`（格式 → vet → 单测）与 `make check-all` 全绿。

## [0.15.0] — Wi-Fi 信号定位（locate）与 hunt 主机评分判定

### 新增

- **`pwncamera locate`**：拿着笔记本走一圈的「更热 / 更冷」信号表。只读系统
  自带的 Wi-Fi 扫描结果（macOS `system_profiler`、Linux `nmcli`、Windows
  `netsh`），不向任何设备发包，与 `hunt` 的主动扫描职责分开。
  `--ssid <名称|BSSID>` 只跟踪一个网络，`--interval` 调读数间隔（0.5–60s），
  `--once` 单次读数（脚本友好，没给 `--ssid` 时默认列全部），`--all` 列出
  附近全部网络，`--json` 输出 NDJSON，`-v` 输出判定依据。
- **实时表**：ASCII 信号条（`#` / `-`，0-100 与 camwho 同口径）、趋势
  `▲ 变热 / ▼ 变冷 / — 持平`（超过 ±3 才算变化）、像摄像头标记与厂商；
  交互终端逐帧清屏滚动，管道 / `--json` 下只追加输出，方便重定向。
- **收尾峰值表**：CTRL-C 结束时列出整趟走动里各网络出现过的最强信号，
  优先给「像摄像头」的网络；`--all` 下一个都没命中时退回全程最强的信号
  （标题注明「均未判定为摄像头」）。SSID 被系统写成 `<redacted>` 时会先
  警告一次——那是没开定位服务，不是附近没信号；峰值行补序号
  （`<redacted>#7`），避免 macOS 拿不到 BSSID 时整表都是重复行。
- **hunt 主机评分判定**：`hunt` 清单与报告给每台主机一个分数和结论。
  ONVIF +3；端口 554/8554 +3、8000/37777/34567 +2；dvrip / dhip / miio /
  mdns / ssdp / mjpeg / snapshot / webrtc 等摄像头服务 +2；强摄像头厂商
  MAC +3、模组类 OUI +1；私网 / 随机 MAC 只记依据不计分。≥3 判「疑似摄像头」、
  1–2 判「需要人工确认」、0 判「正常」。
- 文本与 JSON 同时带上 `score` / `verdict` / `reasons`；清单表新增「判定」列，
  结尾的「主机判定」汇总表替代原先的厂商候选表；`locate` 与 `hunt` 的帮助、
  手册页、README 同步。

### 测试

- 三个平台的 Wi-Fi 解析器（`system_profiler` / `nmcli` / `netsh` 含多语言
  信号标签）、BSSID 归一化、dBm→0-100 换算、像摄像头判定与选项解析；
- 趋势阈值、信号条宽度、`<redacted>` 全隐藏检测、峰值行命名与稳定排序；
- 评分表（端口 / 服务 / OUI 强弱 / 私网 MAC / 阈值分档）与清单聚合；
- `tests/cli_smoke.sh` 新增 7 项 `locate` 冒烟（帮助、平台限制、非法参数、
  `help` / `man` 入口）；交互终端实测滚动表、趋势箭头与 CTRL-C 收尾峰值表。

## [0.14.0] — Fyne 移动端应用（Android / iOS）

### 新增

- 新增 [`mobile/`](mobile/) 独立 Go module 的 Fyne 移动应用，Bundle ID
  `xin.ctkqiang.pwncamera`，复用主仓库的 ONVIF / RTSP / HTTP / mDNS / SSDP /
  miIO 发现逻辑。
- **发现页**：一键扫描当前 Wi-Fi `/24`，卡片展示服务、手机摄像头标记、
  协议/厂商/认证状态；扫描进度、停止、设备统计（已扫描 / 服务 / 设备）。
- **设备详情**：协议、应用、面板、厂商、Server、证据、媒体地址；复制地址、
  复制流地址、浏览器打开、保存 HTTP 流首帧到 Fyne 应用存储。
- **偏好设置**：主题（跟随系统 / 浅色 / 深色）、语言（跟随系统 / English /
  简体中文）即时生效并持久化；展示开发者（钟智强 / ctkqiang、哪吒网络安全、
  邮箱、GitHub）、版本、包名、项目主页与授权提示。
- **手机摄像头**：IP Webcam / DroidCam / Iriun / EpocCam / Camo / CameraFi
  识别；详情可直接保存首帧（复用 `httpcam.GrabFrame`）。
- 应用图标复用 `assets/logo.png`；FyneApp.toml 配置应用名、版本、bundle ID。
- Makefile 新增 `mobile` / `mobile-test` / `mobile-android` / `mobile-ios`，
  `.gitignore` 忽略 APK / IPA 打包产物。
- Android debug APK 在 Android 模拟器上完成端到端验证：发现宿主上的
  fake IP Webcam（10.0.2.2:8081）、展示手机摄像头卡片、详情与首帧保存入口。
- **构建体验**：`make mobile-android` 自动探测 Android Studio 的
  SDK / NDK / JBR 与 fyne / adb，不再要求用户 export 一堆变量；打包后
  若只有一台授权设备，自动 `adb install -r` 并启动应用。多设备时用
  `ADB_SERIAL` 指定；`make mobile-install` 可单独安装已有 APK。
- **构建产物统一**：APK 输出到 `build/android/PwnCamera.apk`；GitHub Actions
  与 GitLab CI 都新增 Android APK 构建作业（默认 arm64，上传 artifact）；
  Release 与 GitLab 的二进制产物也统一落到 `build/`，不再使用 `dist/`。

### 限制

- 移动端只扫当前 Wi-Fi 的 `/24`；`/16` 或跨 VLAN 目标请用桌面版
  `pwncamera hunt --wide`。
- 只发现已暴露的网络服务，不远程打开摄像头；AP 隔离 / 纯云端设备不可见。
- iOS 14+ 的局域网权限需要 Info.plist 的 `NSLocalNetworkUsageDescription`，
  当前 Fyne CLI 模板未包含；Android 已验证。

### 测试

- `internal/lanscan`：/24 上限、服务合并、HTTP 手机摄像头指纹、端口扫描、设备清单；
- `mobile`：i18n 中英 key 对齐、语言解析、偏好标签映射；`go test` / `go vet`；
- Android APK：`aapt2 dump badging` 确认包名 `xin.ctkqiang.pwncamera`、版本
  1.0.0、INTERNET 权限；模拟器实测发现 fake IP Webcam。

## [0.13.0] — 手机摄像头抓帧、实时预览与 HTML 取证报告

### 新增

- **`hunt --grab`**：对发现的 HTTP(S) MJPEG / 抓拍端点抓取首帧，支持
  `multipart/x-mixed-replace` 流、单帧 JPEG/PNG，以及 Content-Type 标错但正文
  带图片魔数的设备；默认保存到 `~/.pwncamera/snapshots`，`--grab-dir` 可改目录。
  单帧上限 8 MiB、每次最多 32 个服务，快照路径写入文本「快照」与 JSON `snapshot`。
- **`hunt --play`**：用 ffplay 打开第一条 HTTP(S) 媒体流做实时预览；优先手机端
  摄像头结果，需要安装 ffmpeg 套件，且不能与 `--json` 同用。
- **手机摄像头汇总**：IP Webcam / DroidCam / Iriun / EpocCam / Camo / CameraFi
  等结果单独成表，给出主机、端口、应用与实时流地址 / DroidCam 接入方式。
- **更多手机端指纹**：Iriun、EpocCam、Camo（Reincubate / Camo Studio）、
  CameraFi、USB Camera；标题特征补充 phone camera / mobile camera。
- **抓帧安全边界**：只发一次 GET，不提交凭据、不修改设备；单次请求超时、
  读取上限与图片完整性校验（JPEG SOI/EOI、PNG 签名/IEND）都在抓取层完成。
- **`hunt --report auto|<文件>|<目录>`**：把本次结果写成一个自包含 HTML 取证报告，
  包含目标/扫描规模/邻居摘要/设备清单/服务证据/媒体链接与 base64 内嵌首帧；
  不依赖网络、不含 JavaScript、不引用外部静态资源；设备自报字段全部 HTML 转义，
  非 HTTP(S) 链接直接丢弃。`auto` 落到 `~/.pwncamera/reports/`，报告路径写入
  JSON 的 `report_path` 字段；`--report` 自动开启抓帧，单图超过 3 MiB 只存路径。
- **运行期目录**新增 `reports/`（`PWNCAMERA_HOME` 可整体迁移），首次运行自动创建。
- 手册页、`hunt --help`、README 与文档站同步手机摄像头抓帧/预览与 HTML 报告说明。

### 测试

- JPEG / PNG / MJPEG multipart / Content-Type 标错四种抓帧路径（httptest 假设备）；
- 非图片响应、401、非 HTTP URL、截断 JPEG 的拒绝路径；
- 手机摄像头特征识别、播放 URL 选择（优先手机摄像头）、`--grab` 落盘与
  JSON `snapshot` 字段、`--grab-dir` / `--play --json` 参数校验；
- `--play` 在缺少 ffplay 时给出安装提示（PATH 隔离测试）；
- HTML 报告的自包含（data URI 内嵌、无外部链接）、HTML 转义与
  `javascript:` 链接过滤、`auto`/目录/文件三种报告路径、`--report` 隐含抓帧。

## [0.12.0] — 全网段发现：邻居表 · 小米 miIO · 多协议默认开启

### 修复

- **商场 / 大网段只扫一个 /24**：`hunt` 过去把所有大于 `/24` 的网段强行收紧，
  显式传入 `10.0.0.0/16` 也只扫 `10.0.0.1-254`。现在按真实掩码展开（上限 `/16`），
  `/8` 等超大网段明确报错而不是静默截断；网卡掩码为 `/22` 时默认就按 `/22` 扫，
  更大的网段用 `--wide` 显式开启。
- **默认网卡选错**：macOS 上 `bridge0`（Internet Sharing / 热点）按名称排序会排在
  `en0` 前面，默认 `hunt` 直接扫错网段。现在优先默认路由所在的物理网卡
  （`en0` / `wlan0` / `eth0`），跳过 `bridge0`、`docker0`、`veth`、蜂窝网卡。
- **只连云端的米家摄像头永远扫不到**：新增小米 miIO 发现（UDP `54321`）——
  同时发广播与**逐台单播**，AP 过滤广播时仍能靠单播找到摄像头/网关；
  握手只发 32 字节 hello，不携带 token、不解密、不读取设备状态。
- **组播发现默认关闭导致漏设备**：WS-Discovery / mDNS / SSDP 现在默认与 TCP
  指纹一起跑，四个协议并行，默认窗口约 3 秒；可用 `--no-broadcast` /
  `--no-mdns` / `--no-ssdp` / `--no-onvif-discovery` / `--no-miio` 单独关闭，
  旧的 `--mdns` / `--ssdp` 仍被接受。

### 新增

- **ARP / 邻居表存活发现**：向候选 IP 发最小 UDP 报文触发 ARP，再读系统邻居表
  （macOS `arp -an`、Linux `ip neigh` 与 `/proc/net/arp`、Windows `arp -a`）。
  只扫描真实在线主机，`/16` 大网段不必逐台空扫；邻居表不可读时自动退回完整扫描，
  候选超过 4096 台时要求更小 CIDR 或显式 `--no-neighbor`。
- **`hunt --inventory`**：输出全部在线设备清单（IP / MAC 厂商 / 开放端口 / 服务）；
  JSON 增加 `candidate_hosts` / `neighbor_discovery` / `hosts[]` 字段，
  `hosts[]` 含 `mac` / `vendor` / `ports` / `services`。
- **小米/米家 OUI**：离线 OUI 表补充 17 条 Xiaomi 前缀，设备清单可标注
  `Xiaomi（小米 / 米家）`；只有 MAC 厂商命中、没有协议指纹的设备会以
  「MAC 厂商候选（未验证）」单独列出，miIO 握手被过滤时仍有可见性。
- **端口级并发扫描**：`--threads` 仍控制主机并发，端口扫描按 4 倍放大并封顶 512，
  大网段里单台主机 21 个端口超时不再串行放大。
- **MCP `hunt_lan`**：新增 `wide` / `inventory` / `no_neighbor` 参数；未授权
  `allow_untrusted_discovery_text` 时默认追加 `--no-broadcast`，设备广播文本
  仍受「不可信数据」边界保护。

### 测试

- 邻居表四种格式解析（macOS 单数字八位组也补零）、incomplete/FAILED 不判存活；
- miIO hello 构造/解析、单播发现（本地 UDP 假设备）、广播地址归一化；
- 显式 `/16` 完整展开与 `/8` 拒绝、`/22` 默认范围、`--wide`；
- 物理网卡选择（避开 bridge0 / docker0 / 蜂窝）、`--no-broadcast` 等新开关；
- 设备清单合并（OUI 厂商 + 端口 + 服务）、WS-Discovery 与 miIO 结果转换。

## [0.11.0] — IPv6 支持与离线凭据破解

### 新增

- **IPv6 支持（全链路）**：
  - 目标校验接受 `2001:db8::1` 与 `[2001:db8::1]` 两种写法，统一返回裸地址；
  - `discover --sweep-target` / `hunt --target` 支持 v6 CIDR，前缀须 `≥ /118`
    （恰好 1024 台，与扫描上限一致），过宽网段带可执行提示地拒绝而不是扫到超时；
    v6 无广播地址，末位可用，偏移 0 的子网路由器任播地址跳过；
  - 网卡枚举同时记录 v4 与 v6 地址，双栈网卡两侧都扫，纯 v6 网卡不再漏掉；
  - 主机排序改为 `v4 → v6 → 主机名` 分族 + 地址字节比较，混排不再跳动；
  - `rtsp.BuildURL` / `ParseURL` / `DetectBanner`、ONVIF `serviceURL` 与 XAddrs
    按 RFC 3986 给 v6 加方括号；MCP 探测目标校验接受方括号写法。
  - WS-Discovery 仍为 IPv4 组播，v6 `ff02::c` 暂未接入。
- **`pwncamera crack`**：离线凭据破解与目标字典生成，不向设备发任何数据包，
  不触发账号锁定，字典规模不受 `--rate` 限制：
  - `digest`：离线破解 RTSP Digest / Basic 挑战。`--url` 现场抓取 401 挑战，
    或 `--challenge` + `--authorization` 抓包重放（自动拆出 `response` / `uri` /
    `nc` / `cnonce`）；`qop=auth` 缺 `nc` / `cnonce` 时报错而不是算错。
  - `wsse`：离线破解 ONVIF WS-Security `Base64(SHA1(nonce_raw || created || password))`，
    抓到的 Base64 Nonce 先解码再参与哈希；摘要与用户名无关，只遍历口令。
  - `wordlist`：三类来源生成目标字典并逐条标注来源——知识库、厂商档案
    （`--vendor` / `--banner` / `--probe`）、目标推导（主机名标签与厂商的确定性
    变形）；`--out` 按 `0600` 落盘。
- **离线破解原语导出**：`rtsp.DigestResponse`（`DigestAuthorization` 改为复用）与
  `onvif.WssePasswordDigest`（`securityHeader` 改为复用），在线构造与离线破解
  共用同一份哈希逻辑。
- **RTSP 爆破接入设备保护熔断**：`RunRtspBruteforce` 接收 `LockoutGuard`，
  429 / 连续异常提前终止整轮并把原因带回（`BruteForceResult.LockoutReason`）；
  `scan` 两轮爆破共用一个 guard。请求节流仍只在 `rtsp.Send` 内做一次，
  工作协程不重复消耗配额。
- **IPv6 基础工具**：`common.NormalizeHost` / `BracketHost` / `IsPrivateIPv6` /
  `IsPrivateOrLocalIP` / `FormatInterfaceIPv6Subnet` / `IsIPv6Subnet` /
  `SubnetPrefixLen`；ICMP 探活对 v6 字面量补 `-6` 重试。
- 手册页 `crack.md`（随 embed 自动注册）。

### 测试

- RFC 2617 官方 Digest 算例、WS-Security 摘要独立实现核对；
  crack 参数归位与模式前置校验；目标推导的确定性与 IP 字面量排除。
- IPv6 目标校验、/126 展开与 /64 拒绝提示、分族排序；
  `common` 方括号归一化 / ULA 判定 / 网段格式化；
  RTSP URL 拼装-解析往返。

## [0.10.0] — RTSP SDP 深度解析与 AI 安全加固

### 新增

- **`pwncamera rtsp inspect`**：纯 Go 的 DESCRIBE + SDP 解析，输出编码、分辨率、
  帧率、控制轨与方向，并检测没有视频伴随的隐藏音频轨（麦克风隐私风险）；
  `--json` 给脚本，不依赖 ffmpeg。
- **MCP 工具 `rtsp_inspect`**：同样的 SDP 深度解析能力，供 LLM 客户端调用。

### 安全

- **提示词注入加固**：SDP 里的 SessionName / Content-Base / 编码参数等字段完全由
  设备控制，统一按 JSON 字符串字面量输出（降级为数据值），并过滤 Unicode 控制符与
  格式符（零宽、双向覆盖）；MCP 文本输出前置「不可信数据」提示。
- **MCP 目标范围策略**：`rtsp_inspect` 在 `confirm=true` 之外新增独立校验，默认只允许
  回环 / 私网 / 链路本地地址，以及解析结果全部落在这些范围内的主机名；`.local` 等
  mDNS 名通常无法解析，需用 IP 或加入 `PWNCAMERA_MCP_ALLOWED_TARGETS`（IP/CIDR/主机名）。
  公网目标需管理员设置 `PWNCAMERA_MCP_ALLOW_PUBLIC=1`。

### 修复

- 修复 `main` 构建：补上 `camera_oui.yaml` 的 embed 声明、缺失的 `diffUsage` 帮助文本；
  `rtsp` 参数解析在新增 `--json` 后返回值数量不一致。
- 回退 TypeScript 到 `~5.7.3`：TS 7 原生版不再导出 `lib/tsc.js`，vue-tsc 3.x 无法运行；
  Dependabot 忽略 TypeScript major，等 vue-tsc 支持后再放开。
- README / man / 文档站补齐 `rtsp inspect` 与 MCP 工具说明，工具总数同步为 17。

### 测试

- SDP 解析与字段清洗（控制符/零宽/双向覆盖）、JSON 数据字面量、MCP 目标范围
  （私网/公网/allowlist/公网开关）、`rtsp_inspect` 的 confirm + 范围双重门控；
  CLI 与 MCP 冒烟覆盖新命令与工具。

## [0.9.0] — 局域网摄像头狩猎（hunt）

### 新增

- **`pwncamera hunt`**：局域网多协议狩猎。先 TCP 探活，再按端口确认
  ONVIF、RTSP、HTTP(S) 面板、MJPEG 流、WebRTC 网关与手机端 IP 摄像头 App；
  每条命中带证据，`--json` 给脚本。
- **HTTP(S) 摄像头指纹**（`internal/network/httpcam`）：面板标题 / Server 特征、
  MJPEG（`/video`、`/videostream.cgi`…）、抓拍（`/shot.jpg`…）、JSON 遥测
  （`/sensors.json` = IP Webcam）、WebRTC 信令（`/whep`、`/whip`）。
- **WebRTC 网关识别**：MediaMTX（`/v3/paths/list` + 8889 WHEP）、go2rtc
  （`/api/streams`，按流名展开 `/api/webrtc?src=`）、Janus（`/janus/info`）。
- **手机端**：IP Webcam（端点 + 标题）、DroidCam（TCP 4747）。
- **规模控制**：默认只报像摄像头的服务，`--all-http` 才列出普通面板；
  `--ports` 自定义端口、`--deep` 并入知识库端口、`--threads` / `--timeout` 控制耗时。
- **MCP**：新增 `hunt_lan` 工具（共 15 个），LLM 客户端可对已授权网段发起狩猎。

### 改进

- **MCP 日志可观测性**：默认输出启动信息（版本 / 工具数 / 协议版本 / pid）、每次请求
  （method / id / 工具名）、耗时与输出大小、错误；`-v` / `--verbose` 或
  `PWNCAMERA_MCP_VERBOSE=1` 追加报文原文、应答原文与工具输出预览。日志只写 stderr。
- **hunt 现场诊断**：默认扫所选网卡所在 /24，Termux / 双卡优先 Wi-Fi、按 /24 兜底；
  摄像头 Web UI 的 401 面板以「需认证面板」列出；0 命中时打印开放端口与排查方向。

### 修复

- **`--help` 后仍继续执行**：`update --help` 打印帮助后会真的下载并替换当前二进制
  （`discover --help` / `hunt --help` 同样会继续跑扫描）。参数解析统一返回 `done` 信号，
  帮助分支立即返回；ONVIF / RTSP 子命令也不会在帮助之后再报「缺少目标」。
- 回归测试覆盖 `update` / `discover` / `hunt` 的 `--help` 短路。

### 文档

- README、`man hunt`、文档站命令表 / 内部机制 / FAQ 补齐 hunt 的用法与边界。

### 测试

- httptest 假设备：IP Webcam 端点组、go2rtc、MediaMTX、普通路由器面板不误报、
  明文 HTTP 打到 TLS 端口时的协议回退；
- hunt 参数解析、端口去重排序、网段展开与数值排序；
- CLI 冒烟新增 hunt 帮助 / 参数校验。

## [0.8.0] — MCP 服务端（LLM 接入）

### 新增

- **MCP 服务端**：`pwncamera mcp` 通过 stdio 讲 JSON-RPC 2.0，暴露 14 个工具
  （发现、完整评估、ONVIF 枚举/控制、RTSP 横幅/探测/爆破/通道/抓拍、
  厂商库、缓存、更新检查）。独立入口：`go build -o pwncamera-mcp ./cmd/mcp`。
- **双语工具描述**：每个工具的 description 中英各一段，模型用中文或英文提问都能对上；
  `initialize` 返回的 instructions 同样双语，并强调授权范围。
- **安全边界**：`onvif_control` 的 reboot/reset/deface/undeface 与
  `cache_manage clear` 必须 `confirm=true`，否则直接拒绝。
- **输出捕获**：工具执行期间把命令输出收集为纯文本（无 ANSI、无 spinner），
  直接塞进 `content[].text`；MCP 模式下禁用交互提示，绝不读 stdin。
- stdout 只走协议报文；banner、更新提醒、日志全部避开 stdout。

### 测试

- MCP 握手、tools/list（14 工具、双语描述）、`pwncamera_version` 调用、
  未知工具、危险动作缺少 confirm、缺 target、ping、通知不回复；
- 真实 stdio 会话冒烟：握手 → 工具列表 → 版本 → 厂商库 → 危险动作拦截。

## [0.7.4] — go install 用户的升级路径

### 新增

- `pwncamera update --via-go`：用 `go install <module>@latest` 升级，
  适合以 go install 安装的用户（不依赖预编译资产，复用本机 Go 工具链）；
  支持 `--version` 指定版本。
- `pwncamera version` 的「升级」一行按安装方式给出命令：
  go install 构建显示 `pwncamera update --via-go（或 go install …@latest）`。
- `pwncamera update` 在 go install 构建上会提示同样的替代路径。

### 文档

- README / man install / 文档站 FAQ 补充「已有安装如何升级」的两条路径。

## [0.7.3] — 移除内部代号

### 清理

- 删除 `CODENAME = "panopticon"` 及全部残留：启动 banner、`pwncamera version`、
  `version --json`、MOTD 数据。
- banner 头部改为 `pwncamera vX.Y.Z`，不再夹带对用户没有信息量的内部代号。

## [0.7.2] — banner 署名与版本信息

### 改进

- 启动 banner 在 ASCII 字标下方增加组织署名 **哪吒网络安全**
  （完整 banner 居中、窄屏紧凑 banner 首行；颜色用红色强调）；
- `pwncamera version` 与 `version --json` 增加「组织」字段；
- 文档站首页信息补「哪吒网络安全 出品」。

## [0.7.1] — 输出不再与 spinner 串行 + ONVIF 探活收紧

### 修复

- **结构化输出与动态行串行**：`Block` / `Table` / `Heading` / 帮助 / man
  原先直接 `fmt.Printf`，spinner 会插进设备信息块中间（表现为
  `| 准备 TCP 扫描...   主机 : ...`）。新增统一输出网关
  （`Printf/Println/Print/Blank`），所有 UI 文本先擦动态行、写完恢复。
- **双空行**：`Blank()` 折叠连续空行，banner 与区块标题之间不再出现两条空行。
- **ONVIF 误报**：探活原先只看状态码，路由器管理页对 POST 回 200 也会被判定为
  ONVIF 设备（现场表现：`192.168.1.1:80` 被列为摄像头）。现在看响应正文与
  `WWW-Authenticate`：200 必须出现 SOAP/ONVIF 标记，401 需有认证挑战。

### 测试

- `Block` 输出前必须出现清行动画（防止再次串行）；
- `Blank()` 不产生连续空行；
- 探活：接受 SOAP、拒绝 HTML 管理页、401 无挑战拒绝 / 带挑战接受。

## [0.7.0] — 版本语义化与一键升级

### 新增

- **`internal/version`**：统一的语义化版本层——解析/比较/规范化，
  兼容发布包（ldflags）、go install（含伪版本）、`git describe` 的
  `-3-gabc-dirty` 形态；`version` 命令展示来源、提交号与提交时间。
- **一键升级**：`pwncamera update` 支持 `--check`、`--version <tag>`、
  `--force`、`--json`；下载后校验 sha256、原子替换，Windows 写 `.new`。
- **升级提醒**：交互终端启动时读本地缓存（24 小时一次），有新版本打一行
  提示并在后台刷新；脚本/CI 不打扰，`PWNCAMERA_NO_UPDATE_CHECK=1` 关闭。
- **全局 `--version` / `-V`**：不打印 banner，直接输出版本，脚本友好。
- **镜像支持**：`PWNCAMERA_RELEASE_API` 覆盖发布查询地址（代理/离线/测试）。
- 安装目录不可写时提前报错并提示 `sudo` 或 `go install`；
  资产缺失时列出发布里可用的资产名。

### 发布流程

- `release.yml` 增加 tag 形态校验（必须 `vMAJOR.MINOR.PATCH`），
  避免 `v0.1`、`nightly` 之类的 tag 产出无法比较的版本。

### 测试

- 版本解析/比较/规范化（含伪版本、dirty、dev）；
- `update` 参数解析、API base 覆盖、release JSON 解析（latest 与指定 tag）；
- 升级检查缓存读写（路径、0600 权限）与后台刷新；
- 端到端：本地伪造 Releases，验证「查询 → 下载 → 校验 → 替换 → 运行新二进制」。

## [0.6.1] — 动态状态行（spinner）

### 改进

- 新增统一的「动态行」引擎（`internal/utilities/progress.go`）：
  - 交互终端上原地转圈（ASCII 帧 `| / - \`，避免 CJK 宽字符抖动）、
    显示进度条、百分比、计数、速率与 ETA，结束时清除并恢复光标；
  - 非 TTY（管道 / CI / 重定向）自动降级为每 5 秒一行纯文本心跳，
    不输出 `\r` 与光标控制序列；
  - 打印普通日志时自动暂停动画、打完恢复，日志与 spinner 不再互相覆盖；
    交互确认（y/n、选择菜单）同样会让位。
- `discover` 不再每轮刷一行心跳，改为单行动态状态：
  `| [####--------]  33% · 第 2/5 轮 · en0 192.168.1.0/24 · 已发现 0 台`
- RTSP 端口扫描、通道枚举、录像、`--sweep` TCP 扫描的进度也统一走动态行。
- 新增测试：进度文本拼装、非 TTY 心跳限流与零转义、动画光标隐藏/恢复、
  未启动即停止不 panic、日志暂停/恢复互斥。

## [0.6.0] — discover 不再「卡死」

### 修复

- **WS-Discovery 收不到应答**：原实现用 `DialUDP` 把 socket 连接到组播地址，
  内核只交付源地址为 239.255.255.250 的报文；设备的 ProbeMatches 是从设备 IP
  单播回来的，因此永远读不到——表现为「discover 卡住且什么都发现不了」。
  改为 `ListenUDP` + `WriteToUDP`/`ReadFromUDP`，并补发 3 次探针。
- 组播发送失败（防火墙 / VPN / macOS 本地网络权限 / Termux 限制）时立刻停止
  等待并给出针对性建议，不再无限空转。
- 组播读取支持 context 取消，CTRL-C 立即返回（原来要等一次读取超时）。

### 新增

- `discover` 默认有时长（15 秒），每轮输出心跳行：
  轮次 / 已用 / 总时长 / 已发现数量——不会再被当成「卡死」。
- `--duration`（0 = 持续）、`--round`、`--sweep`、`--sweep-only`、
  `--sweep-target`：组播不可用时用 TCP 探活 + SOAP 确认兜底，
  VPN / Termux / 企业防火墙环境也能出结果。
- 收尾摘要区分「组播命中 / TCP 扫描命中」，0 台时直接给出下一步命令。
- 新增测试：ProbeMatches 解析、单播应答接收与去重、取消响应、
  MulticastError 识别、扫描目标展开（/24、/16 收紧、/30、单 IP）与参数校验。

## [0.5.0] — 终端 banner 重做

### 改进

- 启动 banner 从 5 行手绘小眼睛换成 **PWN CAMERA** 的 ASCII 字标
  （figlet standard 字体），5 行、67 列定宽：
  - 纯 ASCII，不依赖 Unicode 框线/块字符，CJK 宽度设置不同的终端也不会错位；
  - 上下两行压暗、中间两行提亮，形成纵向层次；
  - 按终端宽度居中；80 列以下放不下时自动退回两行紧凑品牌；
  - 宽屏（≥100 列）额外显示「9 个平台」与许可证行。
- 新增测试钉住字标约束：纯 ASCII、最宽行等于声明宽度、紧凑 banner 不超 40 列。

## [0.4.0] — 中文文档站

### 新增

- **`docs/` 文档站**：Vue 3 + TypeScript + Vite，全中文，静态部署到 GitHub Pages。
  包含落地页（hero + 终端输出演示）、能力矩阵、安装方式（go install / 预编译包 /
  Termux / 源码）、快速开始、命令参考（scan / onvif / rtsp / 维护）、
  内部机制（ONVIF 认证链、RTSP 状态码判定、通道哨兵、缓存原子写）、
  输出规范（前缀语义、状态码、屏幕宽度断点）、平台矩阵、授权声明与 7 条 FAQ。
- **`pages.yml`**：`docs/**` 变更时自动构建并发布 Pages；base 路径按仓库名自动推导，
  fork 后无需改代码。
- **CI `docs build` job**：PR 阶段即验证文档站类型检查与构建。
- 文档站页脚、`meta author/copyright`、`package.json` 标注版权归属：
  © 哪吒网络安全 · 仅限已授权目标使用。

## [0.3.0] — 面向现场的 UI/UX

### 新增

- **步骤化日志**：`scan` 拆成 10 个编号步骤（目标解析 → 运行环境 → 知识库 →
  缓存 → 可达性 → ONVIF 认证 → ONVIF 枚举 → RTSP 端口 → RTSP 凭据 → 通道与拉流），
  每步给出结果与耗时；跳过的步骤以 `[~]` 占位，编号稳定。
- **Metasploit 风格前缀**：`[*]` 进行中 / `[+]` 成功 / `[!]` 警告 / `[-]` 失败 /
  `[~]` 跳过 / `[.]` 说明 / `[>]` 调试，扫读时一眼分辨状态。
- **`-v/--verbose`**：输出每一步的判定依据（端口优先级、凭据来源、路径来源、
  缓存命中、组合规模），也可用 `PWNCAMERA_VERBOSE=1`。
- **收尾摘要**：结果块列出凭据/URL/厂商/缓存路径，并给出可直接复制的下一步命令。
- **响应式布局**：按 `COLUMNS` 或终端宽度分 compact/normal/wide 三档；
  窄屏命令与用法改单列、表格改堆叠、banner 收成一行；`COLUMNS` 可显式指定。
- **进度行**：显示百分比、已完成/总数、速率与 ETA，窄屏自动截断消息。

### 修复

- CI 的 macOS 任务去掉 `-race`（macos arm64 runner 上 race 运行时与 dyld
  组合会崩溃，表现为 `dyld`/`signal` 报错），race 只在 Linux 跑。
- CI 的 Windows 任务显式 `CGO_ENABLED=0`，并新增「Windows 测试包可编译」检查。
- 测试不再依赖 POSIX 绝对路径（`/tmp/...` 在 Windows 上不是绝对路径），
  权限断言在 Windows 跳过。

## [0.2.0] — Termux 与发布流水线

### 新增

- **两种 `go install` 路径**：`go install github.com/ctkqiang/pwncamera@latest`
  与 `go install .../cmd/pwncamera@latest` 都能得到 `pwncamera` 二进制；
  注册与启动逻辑收敛到 `internal/app`。
- **Termux 支持**：新增 `android/arm64` 构建目标与 `make termux` /
  `make install-termux`；系统缺少 `ping` 时自动跳过可达性检查而不是报错。
- **发布流水线**：`.github/workflows/` 下新增 CI（3 平台测试 + 9 目标交叉编译）、
  Release（tag 触发，产出带校验和的 9 个平台包）与 Tag on main
  （main 提交自动递增 patch tag 并调起 Release）。
- **就地升级**：`pwncamera update` 从 Releases 下载匹配当前平台的包，
  校验 sha256 后原子替换；Windows 退化为写 `.new` 文件。
- **`pwncamera version`**：输出版本、GOOS/GOARCH、Go 版本与数据目录。

### UI

- `help` 重排：分组标题带填充线、签名列按组对齐、示例与「更多」分区；
  banner 只由入口打印一次（此前 `make help` / `go run ... help` 会打两遍）。
- 新增 `Heading` / `Table` / `Rule` 输出原语；`vendors`、`cache list`、
  `rtsp channels`、交互式 shell 的帮助改为表格，`cache show`、`onvif info`、
  `scan` 的阶段输出改为分节标题。
- 新增 `Paint/Dim/Bold/Green/Cyan` 等语义化着色函数：`NO_COLOR` 与非 TTY
  场景不会漏出 ANSI 序列。
- Windows 控制台：用 `GetConsoleMode` 判断 TTY 并开启 VT 转义，
  `GetConsoleScreenBufferInfo` 取窗口宽度，表格与 banner 不再退化为纯文本。

### Makefile

- `make help` / `make discover` / `make scan TARGET=...` / `make onvif ACTION=...`
  / `make rtsp ACTION=...` / `make vendors` / `make cache` / `make man` /
  `make update` / `make run ARGS="..."` 等直通目标。
- `make cross-build` 扩展到 9 个目标（含 android/arm64、freebsd）；
  所有构建统一 `-trimpath` 并注入版本号。

### 行为

- `onvif` / `rtsp` 子命令先校验动作名再发起网络请求：拼错的子命令不再
  在设备日志里留下一次认证尝试。
- 新增 `man install` 手册页，覆盖 go install、预编译包、Termux、升级与
  外部依赖。
- `FORCE_COLOR` / `CLICOLOR_FORCE` 支持：管道里也能强制上色
  （`pwncamera help | less -R`）。

### 修复

- 解析错误曾被 help 分支吞掉（`pwncamera scan` 缺目标时静默退出 0）。
- Go `flag` 在首个位置参数处停止解析，导致 `scan <IP> --record auto`
  的开关被忽略；改为先拆分开关与位置参数。
- ONVIF 客户端禁用 HTTP 长连接：部分固件会挂死复用连接，表现为第二个
  SOAP 调用永久无响应。
- `discover` 失败时缺少退避，会以 CPU 速度刷屏；现在按 750ms/2s 退避，
  同一失败原因只提示一次。
- 移除入口处抢占 SIGINT 的兜底退出：录像需要把 SIGINT 转发给 ffmpeg，
  才能写入完整的 moov atom。

## [0.1.0] — 首个版本

- ONVIF：发现、认证、设备信息/账号/网络/配置档/流地址/快照、重启、
  恢复出厂、PTZ 移动、OSD 覆盖与还原、交互式 shell。
- RTSP：端口发现、横幅识别、按厂商的凭据与路径组合、多通道枚举、
  录像、抓拍、ffplay 预览、ffprobe 兜底。
- 内建 466 条厂商知识库；目标缓存；离线手册；32 个测试用例。
