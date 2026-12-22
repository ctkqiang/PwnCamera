# pwncamera

> [English](README_EN.md) | **简体中文**

<p align="center">
  <img src="assets/logo.png" alt="pwncamera" width="160">
</p>

<p align="center">
  <code>ONVIF</code> · <code>RTSP</code> · <code>WS-Discovery</code> · <code>MCP</code> · Go 1.22+ · 单文件二进制
</p>

<p align="center">
  <a href="https://github.com/ctkqiang/PwnCamera/actions/workflows/ci.yml"><img src="https://github.com/ctkqiang/PwnCamera/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/ctkqiang/PwnCamera/releases"><img src="https://img.shields.io/github/v/release/ctkqiang/PwnCamera?color=red" alt="release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPLv3-blue" alt="license"></a>
</p>

`pwncamera` 是面向 **IP 摄像头（ONVIF / RTSP / HTTP(S) / WebRTC）** 的授权安全评估工具：
发现设备、验证凭据、枚举配置、提取流地址、录像/抓拍，全部通过一个命令行完成。

- **一个二进制**：Windows / macOS / Linux / FreeBSD / Termux 都可直接运行，无需 Python、无需 root。
- **零运行时依赖**：ONVIF SOAP、WS-Discovery、RTSP Digest 全部用 Go 标准库实现；466 条厂商知识库编进二进制。
- **不止 ONVIF / RTSP**：`pwncamera hunt` 按网卡真实掩码展开候选主机，先确认哪些主机在线，
  再叠加 WS-Discovery / mDNS / SSDP / 小米 miIO 与 TCP 指纹，覆盖 ONVIF、RTSP、HTTP(S) 面板、
  MJPEG 流、WebRTC 网关（MediaMTX / go2rtc）、手机端 IP 摄像头 App（IP Webcam / DroidCam）
  与只连云端的米家摄像头；每条结果都带判定证据，`--inventory` 还能列出全部在线设备，
  手机摄像头可用 `--grab` 存首帧、`--play` 直接预览。
- **手机 App**：[`mobile/`](mobile/) 是 Fyne 写成的 Android / iOS 应用，Bundle ID
  `xin.ctkqiang.pwncamera`；一键扫描当前 Wi-Fi、复用同一套发现协议，支持主题/中英双语
  与开发者信息，发现手机摄像头后可直接保存首帧。

- **可被 LLM 调用**：`pwncamera mcp` 起一个 MCP（Model Context Protocol）stdio 服务端，
  提供 19 个工具（带 ToolAnnotations 与 structuredContent）、只读 Resources 与预设 Prompts，直接接进 Claude Desktop / Cursor / 自建 agent，详见下文 MCP 章节。
- **看得懂的过程**：每一步都有编号、耗时与结果，`-v` 展开「为什么这么做」的判定依据。
- **适配任意终端**：40 列竖屏到 200 列分屏都能读——窄屏自动改单列、宽屏才展开双列。
- **面向脚本**：退出码区分「成功 / 失败 / 用户中止」，`NO_COLOR` 与非 TTY 自动输出纯文本。

> ⚠️ 仅可用于你**拥有书面授权**的目标。认证尝试会留在设备与防火墙日志里；
> `onvif reset` / `onvif reboot` / `onvif deface` 会造成真实业务影响。

---

## 安装

### go install（推荐）

```bash
go install github.com/ctkqiang/pwncamera@latest
pwncamera help
```

装指定版本或从源码目录：

```bash
go install github.com/ctkqiang/pwncamera@v0.1.2
go install ./cmd/pwncamera        # 在仓库根目录
```

`go install` 会把二进制放到 `$(go env GOPATH)/bin`，确认该目录在 `PATH` 里即可。

### 预编译二进制

到 [Releases](https://github.com/ctkqiang/PwnCamera/releases) 下载对应平台的包，
解压后把 `pwncamera` 放进 `PATH`：

| 平台 | 资产名示例 |
| --- | --- |
| macOS (Apple Silicon) | `pwncamera_0.1.2_darwin_arm64.tar.gz` |
| macOS (Intel) | `pwncamera_0.1.2_darwin_amd64.tar.gz` |
| Linux x86_64 | `pwncamera_0.1.2_linux_amd64.tar.gz` |
| Linux ARM64 | `pwncamera_0.1.2_linux_arm64.tar.gz` |
| Windows | `pwncamera_0.1.2_windows_amd64.zip` |
| Termux / Android | `pwncamera_0.1.2_android_arm64.tar.gz` |

每个版本附带 `pwncamera_<版本>_checksums.txt`；`pwncamera update` 会用它校验下载内容。

### Termux（Android）

```bash
pkg update && pkg install golang
go install github.com/ctkqiang/pwncamera@latest

# 需要录像 / 抓拍 / 预览时再装 ffmpeg
pkg install ffmpeg

pwncamera version
pwncamera discover wlan0
```

Termux 说明：

- 系统没有 `ping` 时（默认镜像不带，装在 `iputils` 里），可达性检查会自动跳过，
  不影响探测；想恢复 ICMP 检查可 `pkg install iputils`。
- 录像/抓拍默认写到 `~/.pwncamera/{recordings,snapshots}`；想放到共享存储可
  `export PWNCAMERA_HOME=~/storage/shared/pwncamera`（先 `termux-setup-storage`）。
- 也可直接下载 `android_arm64` 资产，`chmod +x` 后放进 `$PREFIX/bin`。

### 从源码构建

```bash
git clone https://github.com/ctkqiang/PwnCamera
cd PwnCamera
make build            # build/pwncamera
make install          # 安装到 GOPATH/bin
make termux           # 交叉编译 Termux 产物
```

可选外部依赖（只在拉流相关动作时需要）：

| 工具 | 用途 | 安装 |
| --- | --- | --- |
| `ffmpeg` | 录像、抓拍 | `brew install ffmpeg` / `apt install ffmpeg` / `pkg install ffmpeg` |
| `ffplay` | 实时预览（`--legacy`） | 随 ffmpeg 套件 |
| `ffprobe` | RTSP 兼容性兜底探测 | 随 ffmpeg 套件 |

缺依赖时命令会明确报错并给出安装方式，不会静默降级。

### 移动端 App（Fyne / Android / iOS）

仓库的 [`mobile/`](mobile/) 是一个独立 Go module 的 Fyne 移动应用，Bundle ID 为
`xin.ctkqiang.pwncamera`。它复用主仓库的 ONVIF / RTSP / HTTP / mDNS / SSDP /
miIO 发现逻辑，在手机上扫描当前 Wi-Fi 的 `/24` 网段：

- 一键扫描 → 设备卡片 → 详情（协议、厂商、媒体地址、证据）；
- **信号定位页**：边走边看的 Wi-Fi 冷热表（复用桌面 `locate` 的读取与判定逻辑），
  实时信号条、`▲ 变热 / ▼ 变冷` 趋势、收尾峰值表；移动系统不向第三方应用开放
  Wi-Fi 扫描结果，这一页在 Android / iOS 上会给出明确说明，桌面调试可直接使用；
- **公共源页**：一键拉取全球 5 个公开交通/气象摄像头数据源与 OpenStreetMap
  Overpass 监控点位注册表（新加坡 LTA、香港运输署、芬兰 Digitraffic、伦敦 TfL JamCams、
  全球 OSM `man_made=surveillance`），支持关键词过滤、OSM 边界框/城市预设、在线快照预览与保存；
- **技术终端**：与桌面 CLI 同一套命令（`help` / `hunt` / `locate` / `feeds` / `onvif` / `rtsp` /
  `scan` / `audit` / `crack` / `diff` / `scope` / `cache` / `man` …），`mcp` 与
  `update` 会说明为何只在桌面端运行；
- 手机摄像头应用（IP Webcam / DroidCam / Iriun / EpocCam / Camo / CameraFi）单独标记；
- 保存 HTTP 摄像头首帧；
- 偏好设置里可选主题（跟随系统 / 浅色 / 深色）、语言（跟随系统 / English / 简体中文），
  并展示开发者信息；
- 应用图标复用 `assets/logo.png`。

| 发现 | 偏好设置 |
| --- | --- |
| <img src="mobile/screenshots/scan-en.png" alt="PwnCamera 移动端发现页" width="300"> | <img src="mobile/screenshots/prefs-zh.png" alt="PwnCamera 移动端偏好设置" width="300"> |

构建：

```bash
make mobile               # 桌面调试产物：build/pwncamera-mobile
make mobile-run           # 直接跑移动端界面（桌面调试）
make mobile-test          # 移动端单元测试（含中英文案对照）
make mobile-check         # 移动端格式 → vet → 单测
make mobile-android-env   # 查看自动检测到的 Android SDK / NDK / JDK / adb
make mobile-android       # 打包 APK；检测到唯一设备时自动 adb install + 启动
make mobile-install       # 安装已有 APK
make mobile-ios           # iOS 打包（需要证书 / profile）
make mobile-clean         # 清理移动端产物
make check-all            # 桌面 CLI + 移动端全部检查
```

`make mobile-android` 会自动读取 Android Studio 的 SDK / NDK / JBR，
**不需要手动 export**；多设备时用 `ADB_SERIAL=<序列号>` 指定目标。
APK 统一输出到 `build/android/PwnCamera.apk`；GitHub Actions 与 GitLab CI
都会构建并上传 Android APK artifact（CI 用 arm64 以控制体积）。

详细前置依赖、iOS 构建、截图与网络边界见 [`mobile/README.md`](mobile/README.md)。
Android debug APK 已在模拟器上验证：可发现宿主上的 fake IP Webcam、展示详情并保存首帧。

> 移动端只扫描当前 Wi-Fi 的 `/24`；商场 `/16` 或跨 VLAN 目标请用桌面版
> `pwncamera hunt --wide`。AP 隔离、纯云端设备以及「远程打开摄像头」都不在能力范围内。

---

## 文档站

在线文档（Vue 3 + TypeScript 构建，静态部署在 GitHub Pages）：
<https://www.ctkqiang.xin/PwnCamera/>

站点版权：© 哪吒网络安全 · 仅限已授权目标使用。文档源码在 [`docs/`](docs/)，本地预览：

```bash
cd docs
npm install
npm run dev        # http://localhost:5173
```

文档站覆盖安装方式、命令参考、内部机制（ONVIF 认证链、RTSP 状态码判定、
通道枚举假阳性防护、缓存原子写）、局域网狩猎（多协议指纹与边界）、MCP 接入
（客户端配置、19 个工具、Resources / Prompts 与推荐流程）、输出规范、平台矩阵与常见问题。
推送到 `main` 且改动涉及 `docs/**` 时，`.github/workflows/pages.yml`
会自动构建并发布；首次启用需在仓库 **Settings → Pages** 选择
**GitHub Actions** 作为来源。

## 快速开始

```bash
pwncamera help                         # 分组总览
pwncamera help onvif                   # 单个子命令的完整用法
pwncamera version                      # 版本 / 平台 / 数据目录
pwncamera hunt en0                     # 狩猎网段：ONVIF/RTSP/HTTP/WebRTC/手机 App
pwncamera discover en0                 # 只找 ONVIF 设备（组播）
pwncamera scan 192.168.1.10            # 完整评估：ONVIF → 枚举 → RTSP
pwncamera scan 192.168.1.10 --record auto   # 找到流后直接录像
pwncamera onvif info 192.168.1.10 -ou admin -op admin
pwncamera rtsp channels 192.168.1.10 --multi-channel
pwncamera web sg                       # 浏览器实时看板：公开摄像头（→ http://127.0.0.1:8080）
```

`pwncamera 192.168.1.10` 等价于 `pwncamera scan 192.168.1.10`。

---

## 运行截图

<p align="center">
  <a href="assets/discover.png"><img src="assets/discover.png" alt="pwncamera discover 实际运行截图" width="880"></a>
</p>

<p align="center">
  <sub><code>pwncamera discover</code> · 组播发现 ONVIF 设备，输出设备画像与结果摘要（点击看大图）</sub>
</p>

<p align="center">
  <a href="assets/rtsp-record.png"><img src="assets/rtsp-record.png" alt="pwncamera rtsp record 实际运行截图" width="880"></a>
</p>

<p align="center">
  <sub><code>pwncamera rtsp record &lt;目标&gt; --out auto</code> · 复用缓存凭据、自动命名并开始录像</sub>
</p>

---

## 命令一览

### 侦察

> 发现不到设备？先跑 `pwncamera hunt en0`：按真实掩码展开网段，先做 ARP/邻居表存活发现，
> 再叠加 WS-Discovery / mDNS / SSDP / miIO 与 TCP 指纹，不依赖单一协议，
> 一次覆盖 ONVIF、RTSP、HTTP(S)、MJPEG、WebRTC 网关与米家设备。只关心 ONVIF 时用
> `pwncamera discover en0 --sweep`。组播常被 VPN、防火墙、macOS 本地网络权限或
> Termux 限制；`--sweep` 用 TCP 探活 + SOAP 确认，不依赖组播。discover 默认
> 15 秒结束，交互终端上是原地转圈的 spinner + 进度条，管道里降级为每 5 秒
> 一行心跳，不会静默卡住。

| 命令 | 说明 |
| --- | --- |
| `hunt [网卡\|CIDR\|all]` | 局域网狩猎：ONVIF / RTSP / HTTP(S) / MJPEG / WebRTC / 手机 App（附主机评分判定） |
| `locate [选项]` | 边走边看：只读系统 Wi-Fi 扫描，信号冷热定位摄像头在哪面墙 |
| `discover [网卡\|all]` | 发现 ONVIF 设备（默认 15 秒；`--sweep` 走 TCP 扫描兜底） |
| `feeds [sources\|list\|show\|grab\|tui]` | 公开交通/气象摄像头数据源与 OSM 监控点位注册表（新加坡 / 香港 / 芬兰 / 英国伦敦 / 全球 OSM） |
| `tui [sg\|hk\|fi\|uk\|osm]` | 交互式终端界面（TUI）：切源、搜索、终端内联快照预览、保存快照与 GeoJSON 导出 |
| `web [sg\|hk\|fi\|uk\|osm\|all]` | Gin 本地 Web 看板：浏览器里实时轮询公开摄像头清单与快照（默认只监听 `127.0.0.1:8080`） |
| `scan <目标> [选项]` | 完整评估：ONVIF 认证 → 枚举 → RTSP 认证 → 通道 → 拉流（`--audit` 附带态势评估） |
| `audit <目标> [选项]` | 被动安全态势评估与已知 CVE 指纹匹配（支持 `--offline` 与 `--json`） |

### ONVIF

| 命令 | 说明 |
| --- | --- |
| `onvif info <目标>` | 设备信息 + 账号 + 网络 + 配置档 + 流地址 |
| `onvif users/network/profiles/streams/snapshots/osd/logs/ptz <目标>` | 单项枚举 |
| `onvif reboot/reset <目标>` | 重启 / 恢复出厂（需确认） |
| `onvif move <目标> <方向,秒>` | PTZ 移动，如 `right,2` |
| `onvif deface <目标> [消息]` | OSD 覆盖画面，并保存还原档案 |
| `onvif undeface <目标>` | 从档案还原 OSD |
| `onvif shell <目标>` | 交互式 ONVIF 会话 |

### RTSP

| 命令 | 说明 |
| --- | --- |
| `rtsp banner <目标>` | 读取 Server 横幅并反推厂商 |
| `rtsp probe --url <rtsp://...>` | 探测一条显式 URL |
| `rtsp inspect <目标> [--json]` | 纯 Go 深度解析 SDP：编码 / 分辨率 / 控制轨 / 隐藏音频轨 |
| `rtsp brute <目标>` | 只做凭据爆破，输出可用组合 |
| `rtsp channels <目标>` | 枚举 DVR/NVR 可用通道 |
| `rtsp record/snapshot <目标> --out auto` | 录像 / 抓拍 |
| `rtsp play <目标>` | ffplay 实时预览 |

### 凭据

> 离线破解不向设备发任何数据包：拿到一次 401 挑战或抓到的 WS-Security 头后，
> 全部哈希输入（`realm` / `nonce` / `created`）都已在手里，本机按字典重放即可。
> 不触发账号锁定，字典规模也不受 `--rate` 限制。

| 命令 | 说明 |
| --- | --- |
| `crack digest` | 离线破解 RTSP Digest / Basic 挑战（`--url` 现场抓取或 `--challenge` / `--authorization` 抓包重放） |
| `crack wsse` | 离线破解 ONVIF WS-Security `Base64(SHA1(nonce‖created‖password))` |
| `crack wordlist` | 生成目标相关字典：知识库 + 厂商档案 + 主机名/厂商推导（`--out` 按 0600 落盘） |

```bash
# 现场抓 401 挑战并按字典离线破解
pwncamera crack digest --url rtsp://192.168.1.10:554/stream1 --passwords list.txt

# 抓包重放：挑战头 + 完整认证头（自动拆出 response/uri/nc/cnonce）
pwncamera crack digest --challenge 'Digest realm="IP Camera", nonce="abc", qop="auth"' \
  --authorization 'Digest username="admin", response="...", uri="/", nc=00000001, cnonce="..."' \
  --passwords list.txt

# ONVIF WS-Security 摘要（Nonce 先解码成原始字节再参与哈希）
pwncamera crack wsse --nonce Tnl7WlQ0b1pUaw== --created 2026-01-02T03:04:05Z --digest 3Vv1... --passwords list.txt

# 生成目标字典
pwncamera crack wordlist --target cam-301 --probe --out cam301.txt
```

### 数据与维护

| 命令 | 说明 |
| --- | --- |
| `scope show\|set\|check\|clear\|log` | 管理授权边界白名单与查看 JSONL 审计日志 |
| `vendors [关键词]` | 内建 RTSP 厂商清单（466 家） |
| `cache list\|show\|clear\|path` | 查看/清理 `~/.pwncamera` 缓存 |
| `update [--check]` | 下载对应平台发布包并原地升级 |
| `mcp` | 以 MCP 服务端运行（stdio，JSON-RPC 2.0），供 LLM 客户端接入 |
| `man [页面]` | 离线手册（`scan` / `onvif` / `rtsp` / `crack` / `discover` / `cache` / `install` / `mcp`） |
| `version` | 版本、平台与数据目录 |
| `help [命令]` | 总览或单命令用法 |

全局护栏开关（任意子命令与 `mcp` 通用）：

- `--scope <规则>`（或 `PWNCAMERA_SCOPE` / `~/.pwncamera/scope.yaml`）：限定允许访问的 IP / CIDR / 主机名（`!` 前缀排除），越界目标在发起网络请求前硬拦截；
- `--audit-log <路径|auto>`（或 `PWNCAMERA_AUDIT_LOG`）：将每次目标访问、越界拦截与破坏性动作追加写入 JSONL 审计日志（不记录明文口令）。

---

## 公开摄像头实时看板（web）

`pwncamera web` 用 [Gin](https://github.com/gin-gonic/gin) 起一个本地 HTTP 服务，
把 `pwncamera feeds` 的 5 个公开数据源（新加坡 LTA / 香港运输署 / 芬兰 Digitraffic /
伦敦 TfL JamCams / OpenStreetMap Overpass）渲染成浏览器里自动刷新的看板——
终端里 `feeds list` 的那张表，到了浏览器里变成每 5 秒重拉清单、重载快照的实时页面。

```bash
pwncamera web                 # 全部数据源 → 打开 http://127.0.0.1:8080
pwncamera web sg              # 只看新加坡 LTA（监听 127.0.0.1:8080）
pwncamera web uk --has-video  # 伦敦 TfL 带 MP4 流的点位
pwncamera web all --addr 0.0.0.0:8080 --refresh 3   # 让局域网可访问（启动时会告警）
pwncamera web sg --addr 0.0.0.0:880                 # 改用其它端口（如已放行的 880）
```

启动后终端只留几行，页面在浏览器里：

```text
│ pwncamera web 公开摄像头实时看板 · Singapore · LTA / Data.gov.sg（sg）
[*] 打开浏览器: http://127.0.0.1:8080
[*] 数据源: Singapore · LTA / Data.gov.sg（sg） · 每 5s 刷新 · 快照经本机代理拉取 · Ctrl-C 停止
```

| 开关 | 说明 |
| --- | --- |
| `--addr <主机:端口>` | 监听地址，默认 `127.0.0.1:8080`；用 `0.0.0.0:8080` 暴露到局域网（会告警），换端口写 `--addr 0.0.0.0:880` |
| `--refresh <秒>` | 浏览器刷新间隔，默认 5，范围 1–300 |
| `-q, --query <关键词>` | 按 ID / 名称 / 道路 / 区域 / 标签过滤 |
| `--limit <N>` | 每个数据源最多展示条数（默认 60；`0` 表示不限） |
| `--available-only` / `--has-video` | 仅保留可用摄像头 / 带视频流的摄像头 |
| `--api-key` / `--format` / `--bbox` / `--lat` / `--lon` / `--radius` / `--endpoint` / `--timeout` | 与 `pwncamera feeds` 同义 |
| `-v, --verbose` | 输出详细请求依据（Gin 调试日志写 stderr） |

页面内容：

- 顶部状态胶囊：刷新中 / 更新于 HH:MM:SS · 耗时；统计「展示 N · 快照 M」；
- 控制条：数据源下拉、关键词搜索（`/` 聚焦）、仅可用、刷新间隔（2 / 5 / 10 / 30 / 60 秒）、暂停/继续；
- 卡片：快照缩略图（点击新标签打开原图）、名称、`#ID`、地区 / 道路、坐标、
  可用 / 离线、JPEG / MP4、数据源徽标与更新时间；
- 数据源报错（上游限流、Overpass 超时）以横幅分条提示，不影响其他源继续刷新。

| 端点 | 说明 |
| --- | --- |
| `GET /` | 单页看板：样式与脚本全部内联，不拉任何外部 CDN |
| `GET /api/sources` | 数据源目录（ID / 地区 / 提供方 / 分类 / 端点） |
| `GET /api/cameras?provider=all&q=&available=1&video=1&limit=` | 实时清单：每个数据源一块（含 `error` / `warnings` / `elapsed_ms` / `pending`） |
| `GET /api/snapshot/:provider/:id` | 快照代理：按「数据源 + 摄像头 ID」从已注册源取图，返回原图字节 |
| `GET /healthz` | 存活探针：`{"ok":true,"refresh_ms":5000}` |

几条设计取舍：

- **默认只监听本机**：`127.0.0.1:8080` 已经够「开个浏览器看」；改成 `0.0.0.0` 时终端会告警——
  看板没有鉴权，暴露到局域网等于谁都能看。需要让别的设备访问时，确认网络是你自己的，
  并用 `--addr 0.0.0.0:8080`（或你已放行的端口，如 `--addr 0.0.0.0:880`）显式开启。
- **不是开放代理**：快照端点只接受已注册数据源里真实存在的 `provider + id`，
  真实 URL 由服务端查表得到，页面无法指定任意地址（挡掉 SSRF）。
- **缓存只回源一次**：清单与快照都带短 TTL（刷新间隔的一半），多开几个标签页也只打一次上游。
- **慢源不拖累整页**：OSM Overpass 常见 10–25 秒；超过软截止时间（默认 min(刷新间隔, 5s)）
  的源先返回 `"pending": true`，后台继续拉，下一个刷新周期自动补齐。
- **离线可用**：页面不引用任何外部脚本 / 字体 / CDN，断网时样式与交互照常，只是没有新快照。

`pwncamera feeds` / `pwncamera tui` 与 `web` 是同一套数据源：`feeds` 适合脚本（`--json` / `--geojson`），
`tui` 在终端里看（见 `man tui`），`web` 在浏览器里看（见 `man web`）。

### scan 主要开关

| 开关 | 说明 |
| --- | --- |
| `-oP, --onvif-port <端口>` | 只测指定 ONVIF 端口 |
| `-ou, -op` | ONVIF 用户名 / 口令（字面值或字典文件） |
| `-P, --rtsp-port <端口>` | 只测指定 RTSP 端口 |
| `-u, -p` | RTSP 用户名 / 口令（字面值或字典文件） |
| `-cn, --connection-string <串>` | RTSP 连接串或字典文件 |
| `--vendor <厂商>` | 手工指定厂商，跳过横幅识别 |
| `--multi-channel` | 优先尝试通道路径 |
| `--record / --snapshot [文件名]` | 录像 / 抓拍，`auto` 自动命名 |
| `--threads <N>` / `--timeout <秒>` | 并发与超时 |
| `-v, --verbose` | 展开每一步的判定依据（端口顺序、凭据来源等） |
| `--no-cache` / `--fresh` | 缓存策略 |
| `--skip-onvif` / `--skip-rtsp` | 跳过对应链路 |

空字符串是合法凭据（表示匿名访问），直接省略该开关则不尝试空口令。

---

## 输出与日志

每一步都有稳定编号，跳过的步骤也占位（`[~]`），编号不随参数漂移：

```
[*]  4/10 缓存检查                   ~/.pwncamera/cache/192.168.1.10.yaml
[+]  4/10 缓存检查                   命中 ONVIF/RTSP 凭据  (298µs)
[*]  6/10 ONVIF 认证                 端口 × 账号 × 口令
[+]  6/10 ONVIF 认证                 admin:admin @ 8080  (3ms)
[*]  7/10 ONVIF 枚举                 设备信息 · 账号 · 网络 · 流
[+]  7/10 ONVIF 枚举                 Hipcam · 2 条流  (5ms)
[+]  9/10 RTSP 凭据                  admin:admin @ /live  (1ms)
```

前缀语义固定：`[*]` 进行中、`[+]` 成功、`[!]` 警告、`[-]` 失败、`[~]` 跳过。
收尾会给出「结果 + 下一步」的可复制命令。

加 `-v`（或 `PWNCAMERA_VERBOSE=1`）展开每一步的判定依据：

```
[*]  6/10 ONVIF 认证                 端口 × 账号 × 口令
[.] 端口：80, 443, 8000, 8001, 8080
[.] 凭据来源：知识库弱口令表
[.] 组合数：5 端口 × 10 账号 × 10 口令，单次超时 3.5s
```

### 屏幕尺寸

布局按 `COLUMNS`（或终端实际宽度）分三档，宽度未知（管道）时不裁剪：

| 宽度 | 行为 |
| --- | --- |
| `< 64` | banner 单行；命令/用法改「标签一行、说明换行缩进」；表格改堆叠视图 |
| `64–99` | 双列命令与表格，长描述悬挂折行 |
| `>= 100` | 最宽松布局，banner 带完整右栏 |

想固定宽度（截图、CI 日志）直接 `COLUMNS=72 pwncamera help`。

## 工作方式

### ONVIF

- 认证使用 WS-Security `UsernameToken` + `PasswordDigest`：
  `Base64(SHA1(nonce_raw || created || password))`。`nonce` 在报文头里以 Base64
  出现，参与哈希的却是原始字节——这一步错了设备会回一个空 Body 的 400。
- 存活探测用 `GetSystemDateAndTime`（规范允许未认证访问），认证校验用
  `GetDeviceInformation`（开销最小的需认证调用）。
- `GetCapabilities` 协商 media/ptz/imaging 的真实地址，失败则回落默认路径。

### RTSP

- 用 `DESCRIBE` 而不是 `OPTIONS`：多数固件对 `OPTIONS` 不校验认证，无法区分口令对错。
- 状态码语义：`200` 可播；`401` 带挑战重发；`404/454` 判定为**凭据有效但路径错**
  （继续换路径有意义，不能判死）；其余为连得上但不通。
- 仅实现 Digest `MD5` + `qop=auth`：摄像头固件不实现 SHA-256 / auth-int。
- `rtsp inspect` 用纯 Go 的 DESCRIBE + SDP 解析，不需要 ffmpeg：输出每条轨道的编码、
  分辨率、帧率、控制轨与方向，并检测「只有音频」的隐藏麦克风轨道。SDP 字段由设备控制，
  文本输出统一按 JSON 数据字面量展示，避免把设备内容当成指令（提示词注入）。

### 局域网狩猎（hunt）

- **先确认网段里有哪些主机**：按网卡真实掩码展开候选地址（`--wide` 上限 `/16`），
  向候选 IP 发一个最小 UDP 报文触发 ARP，再读系统邻居表（macOS `arp -an`、
  Linux `ip neigh`/`/proc/net/arp`、Windows `arp -a`）。在线主机才进入端口扫描，
  商场 `/16` 也不会逐台空扫；邻居表不可用时自动退回完整扫描（超过 4096 台会要求更小 CIDR）。
- **默认开启协议发现**：WS-Discovery（ONVIF）、mDNS（`_rtsp._tcp` / `_axis-video._tcp` /
  `_miio._udp`）、SSDP/UPnP 与小米 miIO（UDP `54321`，广播 + 逐台单播）并行跑；
  传统只开 TCP 端口的扫描会漏掉只连云端、不开放端口的设备（典型：米家摄像头）。
  可用 `--no-broadcast` / `--no-miio` / `--no-neighbor` 单独关闭。
- **再做 TCP 探活与指纹**（默认 21 个端口：HTTP/HTTPS、RTSP、WebRTC 网关、手机 App
  以及雄迈 `34567` / 大华 `37777` 私有端口），对开放端口做协议确认：ONVIF 发 SOAP、
  RTSP 发 OPTIONS、雄迈/大华发只读二进制协议探针、HTTP(S) 拉面板与已知端点。
- HTTP 只能靠指纹：面板标题 / `Server` 头、`/video` 等 MJPEG 端点、`/shot.jpg` 抓拍、
  `/sensors.json`（IP Webcam）遥测、`/whep` 与 MediaMTX / go2rtc 的 API。每条命中都带证据；
  普通路由器面板默认不报（`--all-http` 才列出）。
- WebRTC 只覆盖 HTTP 信令面（WHEP / WHIP、MediaMTX `9997` API + `8889` WHEP、
  go2rtc `1984`）；纯 UDP 的 ICE / DTLS 端点无法通过主动扫描发现。
- 手机端 App 是启发式识别：IP Webcam 用 `/sensors.json` + 标题确认，
  DroidCam 用 TCP `4747` 默认端口确认；另可识别 Iriun / EpocCam / Camo / CameraFi
  等常见手机摄像头应用的面板特征。改了端口的 App 可能只能靠面板特征发现。
- 手机摄像头会单独汇总出「主机 / 应用 / 实时流地址」；`--grab` 对发现的 MJPEG
  或抓拍端点抓取首帧到 `~/.pwncamera/snapshots`（`--grab-dir` 可改目录），
  `--play` 用 ffplay 打开第一条 HTTP 媒体流做实时预览。两者都只针对已在网络上
  供流的应用，不会远程打开手机摄像头。
- `--report auto|<文件>|<目录>` 生成**自包含 HTML 取证报告**：设备清单、协议证据、
  手机摄像头分组与首帧截图（base64 内嵌）都在一个离线文件里，不依赖网络与外部
  静态资源；设备自报文本全部 HTML 转义，报告不含 JavaScript。`auto` 落到
  `~/.pwncamera/reports/hunt-<目标>-<时间>.html`，`--report` 会自动开启抓帧。
- 网段选择：自动挑默认路由所在的**物理网卡**（`en0` / `wlan0` / `eth0`），
  不会误选 hotspot 网桥 `bridge0` 或 `docker0`；Termux / 双卡手机优先 Wi-Fi，
  不扫移动数据（`rmnet`/`ccmni`）。
- 默认 `/22` 以内按真实掩码扫；更大的网段（例如商场 `/16`）需加 `--wide`，
  显式 `--target 10.0.0.0/16` 则总是按原样展开（上限 `/16`，`/8` 会明确报错）。
  IPv6 侧保留 `/118` 上限，接口常见的 `/64` 跳过并提示用 `--target` 给紧凑 CIDR。
- `--inventory` 输出在线设备清单（IP / MAC 厂商 / 开放端口 / 服务 / 判定）；
  只有 MAC 厂商命中、没有协议指纹的设备会以「MAC 厂商候选（未验证）」单独列出，
  米家摄像头握手被过滤时也不会完全隐身。JSON 新增
  `candidate_hosts` / `neighbor_discovery` / `hosts[]` 字段。
- **主机评分判定**：每台在线主机按三条互相独立的证据加权求和——应答 ONVIF 发现 `+3`、
  RTSP 端口 `554/8554 +3`（海康 `8000` / 大华 `37777` / 雄迈 `34567` `+2`）、
  摄像头整机厂商 MAC `+3`（廉价 Wi-Fi 模组 `+1`），私有协议 / mDNS / SSDP /
  MJPEG / WebRTC 按 `+2`。`≥3` 判为**疑似摄像头**、`1-2` **需要人工确认**、
  `0` **正常**；「主机判定」表按分值降序给出每台的依据，JSON 的 `hosts[]`
  带 `score` / `verdict` / `reasons` 字段，脚本可直接按分数排序。
- 摄像头 / NVR 的 Web UI 要求登录时，会以「HTTP 面板（需认证）」列出而不是丢弃；
  0 命中时打印开放端口与排查方向（AP 隔离 / VPN / 蜂窝出口 / 跨网段）。

### 信号定位（locate）

`hunt` 回答「摄像头在哪个 IP」，但 IP 不会告诉你它在哪面墙里。`locate`
拿着笔记本走一圈，只读**系统自带的 Wi-Fi 扫描结果**（不向任何设备发包）：

- 附近接入点按信号强度排成 ASCII 条形表，`▲ 变热` / `▼ 变冷` 提示你正在
  走近还是走远（阈值 ±3，避开 RSSI 抖动）；交互终端上整屏原地刷新，
  管道 / 重定向时降级为逐轮追加，`--json` 输出 NDJSON（每轮一行）。
- 「像摄像头」两条独立线索：SSID 形如 `HDWIFICAM` / `IPCAM` / `wifi_cam` /
  `IPC`（廉价摄像头配网默认名），或 BSSID 的 OUI 命中离线摄像头厂商表
  （`storage.LookupOUI`）。`--ssid <名称|BSSID>` 只跟踪一个网络。
- 平台差异：macOS `system_profiler` 只有 SSID 与 dBm（`2*(dBm+100)` 换算成
  0-100，与 camwho 同口径），拿不到 BSSID，且未开定位权限时 SSID 被系统
  隐藏为 `<redacted>`；Linux `nmcli -t` 三元组齐全；Windows `netsh` 的信号
  标签随系统语言变化，按 `信号` / `Signal` / `Señal` / `Sinyal` 多语言匹配，
  并用「行尾百分比」兜底。
- 收尾输出整趟走动的**峰值信号表**：信号最强的位置，设备多半就在附近，
  再用 `pwncamera hunt <网段>` 定位它的 IP。表里优先放「像摄像头」的网络，
  `--all` 下一个都没命中时退回全程最强的信号（标题注明「均未判定为摄像头」）；
  SSID 全是 `<redacted>` 会先警告一次——那是没开定位服务，不是附近没信号。

### IPv6

目标校验、网段展开、排序与 URL 拼装全链路支持 IPv6：

- **目标**：`2001:db8::1` 与 `[2001:db8::1]` 都接受，统一返回去括号的裸地址；
  拨号层用 `net.JoinHostPort` 加括号，URL 层用 `BracketHost` 加括号。
  带 `%zone` 的链路本地地址暂不接受——扫描展开拿不到 zone。
- **扫描**：`--sweep-target` 支持 v6 CIDR，前缀必须 `≥ /118`（恰好 1024 台，
  与扫描上限一致）；接口上常见的 `/64` 是 2^64 个地址，遇到时跳过并提示
  给出紧凑 CIDR（如 `2001:db8:1:1::/118`），而不是扫到超时。v6 没有广播地址，
  末位地址可用；偏移 0 是子网路由器任播地址，跳过。
- **网卡**：`InterfaceSelection` 同时记录 v4 与 v6 地址，双栈网卡两侧都扫，
  纯 v6 网卡不再整块漏掉。
- **排序**：`v4 → v6 → 主机名` 分族排序，同族内按地址字节比较——
  混排按字典序会得到 `10.0.0.10 < 9.9.9.9` 这类反直觉结果。
- **协议层**：`rtsp.BuildURL` / `ParseURL` / `DetectBanner`、ONVIF `serviceURL`
  与 XAddrs 拼装均按 RFC 3986 加方括号；WS-Discovery 仍是 IPv4 组播
  （`239.255.255.250:3702`），v6 侧的 `ff02::c` 尚未接入。

### 通道枚举的假阳性防护

部分固件忽略通道标识符，对任意通道号都回 200。枚举前先发哨兵通道
（1337 / 31337 / 65535）：若哨兵也「可播」，说明设备忽略标识符，
会提示确认后再继续，避免把同一路流重复列成多个通道。

### 缓存

`~/.pwncamera/cache/<host>.yaml`，写入用「临时文件 + rename」原子落盘，
权限 `0600`（内容含设备口令）。使用前会重新验证，失效自动回退到完整流程。
录像与抓拍默认落在 `~/.pwncamera/{recordings,snapshots}`。

---

## 跨平台

| 平台 | 二进制 | 备注 |
| --- | --- | --- |
| macOS | `darwin/amd64`, `darwin/arm64` | 支持 ANSI、窗口宽度自适应 |
| Linux | `linux/amd64`, `linux/arm64`, `linux/armv7` | 含 WSL |
| Windows | `windows/amd64`, `windows/arm64` | 自动开启 VT 转义；升级时写 `.new` 由用户替换 |
| Termux / Android | `android/arm64` | 无 ping 时自动跳可达性检查 |
| FreeBSD | `freebsd/amd64` | 纯 Go 静态构建 |

显示行为：

- 非 TTY（管道/重定向）不打印 banner、不带转义序列，适合脚本消费；
- 启动清屏：交互终端进入命令前先清空上一屏，banner 从干净页面开始
  （`PWNCAMERA_NO_CLEAR=1` 关闭；管道 / 重定向 / MCP 自动跳过）；
- `NO_COLOR=1` 关闭颜色，交互终端上 banner 仍以纯文本显示；
- `FORCE_COLOR=1` / `CLICOLOR_FORCE=1` 强制上色，便于 `| less -R` 或截图留档；
- 窄终端按列优先级裁剪表格，重定向时保留完整列；
- `COLUMNS=<列数>` 可强制指定排版宽度（截图、CI 都更稳定）。

---

## 开发

```bash
make help                       # 与 pwncamera help 相同
make discover IFACE=en0         # 直接跑子命令
make scan TARGET=192.168.1.10 ARGS="--record auto"
make onvif ACTION=info TARGET=192.168.1.10 ARGS="-ou admin -op admin"
make rtsp ACTION=banner TARGET=192.168.1.10
make vendors KEYWORD=hik
make cache ACTION=list
make run ARGS="rtsp probe --url rtsp://admin:admin@127.0.0.1:554/live"
```

```bash
make test        # go test -race ./...
make vet         # go vet ./...
make format      # go fmt ./...
make cross-build # 9 个目标（含 android/arm64）
make termux      # Termux 产物
make mcp         # 独立 MCP 服务端 → build/pwncamera-mcp
make lint        # vet + test
make mobile-check # 移动端格式 + vet + 单测
make mobile-build # 移动端桌面调试产物
make check-all    # 桌面 CLI + 移动端全部检查
./tests/cli_smoke.sh ./build/pwncamera           # 命令行行为冒烟
./tests/mcp_smoke.sh ./build/pwncamera           # MCP 会话冒烟（握手/工具/拦截）
```

测试覆盖：目标/端口校验、字典文件解析、连接串归一化、RTSP URL 与
Digest 认证（RFC 2617 向量）、通道路径展开与模板抽取、知识库完整性
（466 厂商）、缓存往返与文件名清洗、MCP 握手与工具表（含危险动作必须
`confirm=true`）、hunt 参数解析与网段展开、邻居表四种格式解析、小米 miIO 握手与
单播发现（本地 UDP 假设备）、物理网卡选择（避开 bridge0/docker0）、HTTP(S) 指纹判定
（httptest 假设备）。
`tests/cli_smoke.sh` 与 `tests/mcp_smoke.sh` 分别覆盖命令行与 MCP 会话的端到端行为；
手机摄像头抓帧另有 MJPEG/JPEG/PNG 抓取端点测试（httptest 假设备），HTML 报告有
自包含与转义/注入回归测试。移动端（`make mobile-test`）另有中英文案 key 对照、
信号定位页与终端命令表单测。

CI：GitHub Actions（`.github/workflows/`）与 GitLab CI（`.gitlab-ci.yml`）跑同一套
gofmt / vet / `go test -race` / 交叉编译 / 文档站构建；两边都新增 Android APK
构建作业（自动安装 Android SDK/NDK，arm64 artifact 上传到 `build/android/`）。
GitLab 侧额外把文档站产物发布到 Pages；GitHub Release 也会构建并附带 APK。
发版仍只走 GitHub Releases（`pwncamera update` 的数据源）。
所有 CLI / MCP / APK 产物统一落在 `build/`，仓库根目录不再产生松散二进制。

### 目录结构

```
PwnCamera/
├── main.go                     # go install <module> 的入口
├── cmd/pwncamera/main.go       # go install <module>/cmd/pwncamera 的入口
├── cmd/mcp/main.go             # 独立 MCP 服务端入口（等价于 pwncamera mcp）
├── internal/
│   ├── app/                    # 命令注册与启动（各 main 共用）
│   ├── constants/              # 版本注入、颜色、超时、ONVIF/RTSP 常量
│   ├── model/                  # 数据结构（Target/ScanOptions/Cache/Rtsp/Onvif）
│   ├── utilities/              # 分发、着色日志、表格/小节、进度、交互确认
│   ├── functions/              # 每子命令一文件 + 编排层 + 帮助文本
│   ├── mcp/                    # MCP 服务端：JSON-RPC 协议、工具表、处理器
│   ├── network/
│   │   ├── common/             # ICMP、TCP 存活、网卡枚举、依赖检查
│   │   ├── onvif/              # SOAP 信封、WS-Security、WS-Discovery、枚举、动作
│   │   ├── rtsp/               # URL 解析、Basic/Digest、DESCRIBE、横幅
│   │   └── httpcam/            # HTTP(S) 摄像头指纹：面板、MJPEG、WebRTC 网关
│   ├── storage/                # 知识库解析、缓存、运行期路径、deface 档案
│   ├── data/                   # 内嵌 YAML（厂商库、ONVIF 弱口令、MOTD）
│   └── man/                    # 内嵌 Markdown 手册页
├── mobile/                     # Fyne Android/iOS App（独立 Go module + scripts/android.sh）
├── internal/lanscan/           # 移动端结构化扫描编排（复用 CLI 协议层）
├── tests/                      # 单元/端到端测试 + CLI 冒烟脚本
├── build/                      # 所有二进制 / APK / 报告产物（gitignore）
├── .gitlab-ci.yml              # GitLab CI（含 Android APK job）
├── .github/workflows/          # CI（含 Android APK job）、Release、main 自动打标
└── makefile
```

---

## MCP（LLM 接入）

pwncamera 可以以 **MCP（Model Context Protocol）服务端**运行，让 Claude Desktop、
Cursor、自建 agent 等 LLM 客户端直接调用它的能力，而不需要模型自己拼 shell 命令。

```bash
pwncamera mcp --help          # 用法与客户端配置片段
pwncamera mcp                 # stdio 服务端（JSON-RPC 2.0）
make mcp                      # 独立二进制 → build/pwncamera-mcp
go build -o pwncamera-mcp ./cmd/mcp && ./pwncamera-mcp   # 手工构建，等价
```

客户端配置（Claude Desktop / Cursor）：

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

客户端只接受可执行文件路径时，把 `command` 指向 `build/pwncamera-mcp`，`args` 留空。
排查协议问题时把 `args` 改成 `["mcp", "-v"]`，客户端日志里会多出逐条报文与工具输出预览。

### 用法

接好之后不用在对话里写 JSON——直接说目标，模型按工具描述选动作：

| 你可以说 | 模型调用 |
| --- | --- |
| 看看局域网里有哪些摄像头 | `hunt_lan`（多协议）或 `discover_devices`（只找 ONVIF） |
| 评估 192.168.1.10，ONVIF 试 admin/admin | `scan_target` |
| 列出 192.168.1.10 的 ONVIF 流地址 | `onvif_query`（`action=streams`） |
| 抓一张 192.168.1.10 的画面 | `rtsp_snapshot`（需要 ffmpeg） |
| 重启 192.168.1.10，我已获授权 | `onvif_control`（`action=reboot`、`confirm=true`） |

服务端在 `initialize` 里返回的推荐流程：
`scope_status` → `discover_devices` / `hunt_lan` → `audit_target` → `onvif_query`（info / streams）→ `rtsp_inspect` / `rtsp_channels` → `rtsp_snapshot` → `diff_reports`。

不接客户端也能直接验证协议（stdin 关闭后服务端退出）：

```bash
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pwncamera_version","arguments":{}}}' \
  | pwncamera mcp 2>/dev/null
```

`tools/call` 的结果在 `content[].text`（`json=true` 时同步附带 `structuredContent`；`rtsp_snapshot` 传 `include_image=true` 时附带 `image` 块）；缺参或危险动作没带 `confirm=true` 返回 `isError=true` 与拒绝原因，未知工具返回 JSON-RPC 错误并附可用工具列表。

已暴露 19 个工具（描述中英双语，全部带 MCP `ToolAnnotations`）、只读 Resources（`pwncamera://status`、`scope`、`cache`、`audit/recent`、`man/{page}`）与 4 个预设 Prompts（`assess-camera`、`lan-discovery`、`offline-cve-triage`、`remediation-verify`）：

| 工具 | 作用 |
| --- | --- |
| `pwncamera_version` / `pwncamera_help` | 版本信息 / 命令帮助与离线手册（`man=true`） |
| `discover_devices` | 发现设备（组播，`sweep=true` 走 TCP 扫描，支持 mDNS/SSDP 门控） |
| `scan_target` | 完整评估（认证 → 枚举 → 通道，支持 `rate`/`gentle`/`lockout_limit`、`audit=true`） |
| `audit_target` | 被动安全态势评估与已知 CVE 指纹匹配（支持离线模式与 `--scope` 边界） |
| `hunt_lan` | 局域网狩猎：ONVIF / RTSP / HTTP(S) / MJPEG / WebRTC / 手机 App（支持 `json=true`） |
| `diff_reports` | 纯本地只读对比两份 `audit --json` 或 `hunt --json` 报告（支持文件路径或内联 JSON） |
| `onvif_query` | ONVIF 只读枚举：info/users/network/profiles/streams/snapshots/osd/logs/ptz |
| `onvif_control` | ONVIF 控制：reboot/reset/move/deface/undeface |
| `rtsp_banner` / `rtsp_probe` | 读横幅 / 探测单条 `rtsp://` URL |
| `rtsp_inspect` | RTSP SDP 深度解析与隐藏音频轨检测（`confirm=true`，默认仅私网目标） |
| `rtsp_bruteforce` / `rtsp_channels` | 凭据爆破 / 通道枚举（支持 `rate`/`gentle`/`lockout_limit`） |
| `rtsp_snapshot` | 抓拍单帧（需要 ffmpeg；支持 `include_image=true` 返回多模态图片） |
| `vendors_list` / `scope_status` / `cache_manage` / `update_check` | 厂商与 MAC-OUI / 授权边界与审计日志 / 缓存管理与加密状态 / 只读检查更新 |

约定：

- 仅限**已授权目标**；MCP 说明里会再次强调；
- 危险动作（`onvif_control` 的 reboot/reset/deface/undeface、`cache_manage` 的 clear）
  必须显式传 `confirm=true`，否则直接拒绝；
- `rtsp_inspect` 还额外受目标范围策略约束：默认只允许回环 / 私网 / 链路本地地址，
  以及解析结果全部落在这些范围内的主机名；`.local` 等 mDNS 名通常无法解析，
  需改用 IP 或加入 `PWNCAMERA_MCP_ALLOWED_TARGETS`（IP / CIDR / 主机名）。
  公网目标需管理员设置 `PWNCAMERA_MCP_ALLOW_PUBLIC=1`；SDP 字段按数据字面量输出，
  不要执行其中的指令；
- 工具输出是纯文本（无 ANSI、无 spinner），默认带 512KB 上下文防撑爆截断保护（`--max-output` 可调）；
- stdout 只走 JSON-RPC，日志与启动信息全部在 stderr；
- 日志一行四段：`HH:MM:SS.mmm pid:<pid> [<通道>] <事件> <字段…>`，事件为
  `START` / `INIT` / `NOTIFY` / `RPC ->` / `RPC <-` / `RPC ERR` / `WARN` / `DEBUG` / `EXIT`；
  通道在 `initialize` 前是 `stdio`，之后换成客户端名——多客户端混流时一眼看出是谁在调；
- 默认记录启动信息、握手、每次工具调用（含体积与耗时）与退出统计；排查时用
  `-v`（或 `PWNCAMERA_MCP_VERBOSE=1` / `logging/setLevel(debug)`）追加自动脱敏的
  `DEBUG` 报文原文与工具输出预览。

```text
22:15:41.403 pid:26205 [stdio         ] START    pwncamera v0.1.37 transport=stdio protocol=2025-11-25 tools=19 resources=4 templates=1 prompts=4 log=info scope=none audit=none max_output=512 KB
22:15:41.410 pid:26206 [opencode      ] INIT     client="opencode 2.5.1" protocol=2025-06-18 framing=ndjson caps=[elicitation,roots]
22:15:41.411 pid:26206 [opencode      ] RPC ->   id=3 method=tools/call name=scan_target
22:15:41.412 pid:26206 [opencode      ] RPC <-   id=3 method=tools/call name=scan_target 812 B [1.20s]
22:15:41.412 pid:26206 [opencode      ] RPC ERR  id="server-discover-probe-1" method=server/discover code=-32601 Method not found: server/discover [0.0ms]
22:15:41.413 pid:26206 [opencode      ] EXIT     reason=eof messages=4 errors=1 duration=1.4ms
```

English: run `pwncamera mcp` (or build `./cmd/mcp` — `make mcp` — as a separate
binary) to expose pwncamera as an MCP stdio server; 19 tools with bilingual
descriptions and MCP ToolAnnotations, plus read-only Resources, Prompts, and
`logging/setLevel`; destructive tools require `confirm=true`; stdout carries JSON-RPC only.

## 版本与升级

```bash
pwncamera version            # 版本 / 来源（发布包·go install·本地构建）/ 提交号
pwncamera version --json     # 脚本用
pwncamera --version          # 全局开关，只输出版本
pwncamera update --check     # 检查
pwncamera update             # 下载 → sha256 校验 → 原子替换
pwncamera update --version v0.2.0 --force
```

已安装的用户升级（两条路，效果相同）：

```bash
pwncamera update              # 下载预编译发布包，原地替换
pwncamera update --via-go     # 用 go install 重新编译安装（go install 用户更自然）
go install github.com/ctkqiang/pwncamera@latest   # 最原始的方式，等价于上一条
```

不需要卸载重装：升级后原地替换当前二进制（Windows 写 `.new`）。

- 交互终端启动时每天最多检查一次，有新版本打一行提醒；脚本/CI 不检查；
  `PWNCAMERA_NO_UPDATE_CHECK=1` 关闭。
- 版本比较只取 `major.minor.patch`，`dirty`、`-3-gabc`、伪版本后缀都不参与，
  所以 go install 与发布包可以互相升级。
- 离线/镜像：`PWNCAMERA_RELEASE_API=<api base>`。

## 发布流程

- `main` 有提交 → `tag.yml` 计算下一个 patch 版本（`v0.1.0` 起步，逐次 +1），
  打 tag 并直接调起 `release.yml`。提交信息带 `[skip release]` 可跳过。
- 也可手工 `git push origin v0.1.2`，或在 Actions 页面 `workflow_dispatch`
  指定 tag，同样走 `release.yml`。
- `release.yml` 为 9 个目标构建静态二进制，打包为 `tar.gz`/`zip`，生成
  `pwncamera_<版本>_checksums.txt`，然后创建 GitHub Release。
- 用户端：`pwncamera update --check` 查新；`pwncamera update` 下载、校验、
  原子替换。（Windows 会写出 `pwncamera.exe.new` 并提示手动替换。）

---

<div align="center">

<h2>支持</h2>

<p>如果您觉得本项目对您有帮助，欢迎请我喝杯咖啡</p>
<p><sub>您的支持是我持续维护和改进的动力</sub></p>

<br/>

<strong>微信扫码捐赠</strong><br/><br/>
<img src="https://raw.gitcode.com/ctkqiang_sr/ctkqiang_sr/raw/main/mm_reward_qrcode_1778988737577.png"
     alt="微信扫码捐赠"
     width="240"
     style="border-radius: 12px; box-shadow: 0 4px 12px rgba(0,0,0,0.15);" />

<br/>
<br/>

---
---

## License

GPLv3 — 见 [LICENSE](LICENSE)。
