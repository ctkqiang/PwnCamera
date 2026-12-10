# PwnCamera Mobile（Fyne）

PwnCamera 的移动端伴侣应用：在已授权的 Wi-Fi 网段里发现摄像头服务，
展示 ONVIF / RTSP / HTTP / 手机摄像头应用，并支持保存 HTTP 摄像头首帧。

- **Bundle ID**：`xin.ctkqiang.pwncamera`
- **技术栈**：Go + [Fyne v2](https://fyne.io/)（Material 风格、Android / iOS / 桌面）
- **语言**：English / 简体中文 / 跟随系统
- **主题**：System / Light / Dark
- **作者**：钟智强（ctkqiang）/ 哪吒网络安全

## 截图

| 发现设备 | 偏好设置 |
| --- | --- |
| ![发现页](screenshots/scan-en.png) | ![偏好设置](screenshots/prefs-zh.png) |

## 功能

- **一键扫描当前 Wi-Fi 网段**：限制在本机 `/24`，避免手机上误扫 /16 造成几分钟等待。
- **复用仓库协议逻辑**：`internal/lanscan` 调用的就是 CLI 的
  `internal/network/onvif`、`rtsp`、`httpcam`、`discovery`、`storage` 等实现，
  不是移动端另写一套。
- **多协议结果卡片**：ONVIF、RTSP、HTTP(S) 面板、MJPEG、手机端 IP Webcam /
  DroidCam / Iriun / EpocCam / Camo / CameraFi、雄迈 / 大华私有端口、mDNS / SSDP / miIO。
- **设备详情**：查看协议、应用、厂商、面板标题、Server、证据列表与媒体地址；
  可复制地址、复制流地址、浏览器打开、保存 HTTP 流首帧，或一键跳到「终端」页继续排查。
- **信号定位（Locate）**：桌面 `pwncamera locate` 的移动端页面，复用同一套
  读取与判定（`functions.ReadWifiNetworks` / `BuildLocateReading`）：
  - 实时信号条 + `▲ 变热 / ▼ 变冷 / — 持平` 趋势（±3 阈值）；
  - 「像摄像头」标记（SSID 正则 + 厂商 OUI），`附近信号 / 像摄像头` 统计；
  - 停止后输出整趟走动的峰值表（前 5 名）；
  - 读数间隔可选 1 / 2 / 5 秒；
  - Android / iOS 不向第三方应用开放 Wi-Fi 扫描结果，页面会明确说明，
    桌面调试构建可直接使用。
- **技术终端（Terminal）**：面向技术用户的深色等宽控制台：
  - 实时同步「发现」页的扫描阶段、命中服务、广播告警与抓拍日志；
  - 进程内直接执行 PwnCamera CLI 命令（`help`、`audit`、`onvif`、`rtsp`、`hunt`、`locate`、`discover`、`crack`、`diff`、`scope`、`vendors`、`cache`、`man`、`version` 等）并实时流式输出；
  - 内建诊断命令（`net`、`last [--json]`、`target`、`verbose`、`history`、`clear`）与单手快捷命令栏；
  - 支持 `-v` 详细日志开关、历史翻阅（↑ / ↓）、复制输出、清空与随时中止正在运行的命令；
  - 仅桌面可用的命令会给出明确说明：`mcp`（stdio JSON-RPC 服务端）、`update`（自更新）、
    `onvif shell`（交互式会话）、`rtsp play`（需要 ffplay）。
- **偏好设置**：
  - 主题：跟随系统 / 浅色 / 深色，立即生效并持久化；
  - 语言：跟随系统 / English / 简体中文，切换后界面即时重建；
  - 开发者信息、版本、包名、项目主页与授权提示。
- **手机摄像头识别**：结果卡片带「手机摄像头」标记；详情里可直接保存首帧。
- **不做的事**：不远程打开手机摄像头，不绕过 Android / iOS 权限，也不处理纯云端设备。

## 运行 / 构建

所有移动端操作都能从仓库根目录的 `make` 完成：

```bash
make mobile               # 桌面调试产物：build/pwncamera-mobile
make mobile-run           # 直接跑移动端界面（桌面调试）
make mobile-test          # 单元测试（i18n / 定位页 / 终端）
make mobile-check         # 格式 → vet → 单测
make mobile-fmt           # go fmt ./...
make mobile-vet           # go vet ./...
make mobile-android-env   # 查看检测到的 Android SDK / NDK / JDK / adb
make mobile-android       # 打包 APK（唯一设备时自动安装并启动）
make mobile-install       # 安装已有 APK
make mobile-ios           # iOS 打包
make mobile-clean         # 清理移动端产物
make check-all            # 桌面 CLI + 移动端全部检查
```

### 桌面调试

```bash
cd mobile
go run .
```

桌面窗口只是为了开发调试；真正的目标是移动端。信号定位页在桌面构建上可直接使用。

### Android

前置：

- Go 1.22+
- Android Studio（已装 Android SDK + NDK）
- `make`；Fyne CLI 若缺失会由脚本自动安装

不需要 `export ANDROID_HOME` / `ANDROID_NDK_HOME`：仓库根目录的
`make mobile-android` 会自动从 Android Studio 的默认安装路径读取
SDK / NDK / JBR，并在打包完成后自动 `adb install -r` + 启动应用。

```bash
cd /path/to/PwnCamera
make mobile-android-env     # 只查看检测结果（SDK / NDK / JDK / adb / fyne）
make mobile-android         # 打包到 build/android/；唯一设备时自动安装并启动
make mobile-install         # 安装已有 build/android/PwnCamera.apk
```

检测顺序：

1. 环境变量（`ANDROID_HOME`、`ANDROID_SDK_ROOT`、`ANDROID_NDK_HOME`、
   `ANDROID_NDK_ROOT`、`JAVA_HOME`、`FYNE_BIN`、`ADB_SERIAL`）
2. Android Studio 默认路径（macOS：`~/Library/Android/sdk`、
   `/Applications/Android Studio.app/Contents/jbr/...`；Linux：`~/Android/Sdk`、
   `/opt/android-studio/jbr`）
3. SDK 下最新的 NDK

多设备（手机 + 模拟器）时脚本不会猜目标，避免装错；指定序列号即可：

```bash
ADB_SERIAL=emulator-5554 make mobile-android
```

产物统一落在 `build/android/PwnCamera.apk`（debug 签名，适合侧载测试），
不会污染 `mobile/` 目录。CI 默认构建 arm64 版本以控制 artifact 体积：

```bash
ANDROID_ARCH=android/arm64 make mobile-android   # 仅 arm64（CI 使用）
ANDROID_ARCH=android make mobile-android         # 通用 APK（本机默认）
```
所有构建都走 `mobile/scripts/android.sh`；它会在打包完成后把 APK 移到
`build/android/`，并恢复 Fyne 自动改写的 `FyneApp.toml`。不要直接原地运行
`fyne package`，否则会在 `mobile/` 留下松散 APK。

### iOS

```bash
cd mobile
fyne package -os ios -app-id xin.ctkqiang.pwncamera \
  -certificate "Apple Development: ..." -profile "你的 Provisioning Profile"
```

需要 macOS + Xcode + 有效开发者证书。

> iOS 14+ 访问局域网需要 Info.plist 的 `NSLocalNetworkUsageDescription`，
> 当前 Fyne CLI 生成的 Info.plist 不包含该键；在正式 iOS 发布前需要补上
> （Android 已验证可用）。这也是本项目优先验证 Android 的原因。

## 复用关系

```text
mobile/ (Fyne UI)
   │
   ├── internal/lanscan   ← 移动端结构化扫描编排（/24、进度、并发）
   │      ├── internal/network/discovery  (WS-Discovery / mDNS / SSDP / miIO / ARP)
   │      ├── internal/network/httpcam    (HTTP 摄像头指纹 / 抓帧)
   │      ├── internal/network/onvif
   │      ├── internal/network/rtsp
   │      └── internal/storage            (OUI 厂商库)
   │
   ├── internal/functions ← CLI 同一套实现（终端命令表 + 信号定位读取/判定）
   │
   └── Fyne v2.8.x（Material 主题、底部导航、持久化偏好）
```

`mobile` 是一个**独立 Go module**，通过 `replace github.com/ctkqiang/pwncamera => ../`
引用主仓库；构建移动端时不需要把 Fyne 依赖塞进 CLI 的 `go.mod`。

## 网络与授权

- 只扫描本机 Wi-Fi 的当前 `/24`，不扫移动数据网段。
- 需要 Wi-Fi 未开启 AP / 客户端隔离；隔离网络里手机无法访问摄像头。
- 只发现**已经暴露在网络上**的服务；不远程开启摄像头。
- 信号定位页只读系统 Wi-Fi 扫描结果，**不向任何设备发包**；Android / iOS
  不向第三方应用开放该接口，页面会说明这一限制，桌面调试构建可直接使用。
- 仅在已授权网段使用。应用内「偏好设置 → 仅限授权使用」有对应提示。

## 测试

```bash
cd mobile
go test ./...        # i18n key 完整性 / 语言解析 / 偏好映射 / 定位页 / 终端
go vet ./...

cd ..
make mobile-check    # 同上，一条命令跑完格式 + vet + 单测
make check-all       # 桌面 CLI 与移动端全部检查
```

移动端用例覆盖：

- 中英文案 key 一一对应且非空（`i18n_test.go`）；
- 语言解析、主题 / 语言偏好映射、终端命令表与历史；
- 信号定位页：页签顺序、读数间隔校验、状态行与趋势本地化、
  峰值表定宽补位、中英两种语言下重建页面（`locate_page_test.go`）。

Android 端到端验证（模拟器 + 宿主 fake IP Webcam）：

1. 宿主上在 `8081` 起一个 MJPEG/IP Webcam 假服务；
2. 模拟器扫描 `10.0.2.0/24`；
3. 应用命中 `10.0.2.2:8081` 并显示「手机摄像头」；
4. 点开详情可保存首帧。
