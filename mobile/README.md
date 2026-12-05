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
  可复制地址、复制流地址、浏览器打开、保存 HTTP 流首帧。
- **偏好设置**：
  - 主题：跟随系统 / 浅色 / 深色，立即生效并持久化；
  - 语言：跟随系统 / English / 简体中文，切换后界面即时重建；
  - 开发者信息、版本、包名、项目主页与授权提示。
- **手机摄像头识别**：结果卡片带「手机摄像头」标记；详情里可直接保存首帧。
- **不做的事**：不远程打开手机摄像头，不绕过 Android / iOS 权限，也不处理纯云端设备。

## 运行 / 构建

### 桌面调试

```bash
cd mobile
go run .
```

桌面窗口只是为了开发调试；真正的目标是移动端。

### Android

前置：

- Go 1.22+
- Fyne CLI：`go install fyne.io/tools/cmd/fyne@v1.7.5`
- Android SDK + NDK（`ANDROID_HOME` / `ANDROID_NDK_HOME`）
- JDK（Android Gradle 插件的要求）

```bash
cd mobile

export ANDROID_HOME="$HOME/Library/Android/sdk"
export ANDROID_NDK_HOME="$ANDROID_HOME/ndk/28.2.13676358"   # 换成你安装的版本

fyne package -os android \
  -app-id xin.ctkqiang.pwncamera \
  -name PwnCamera \
  -app-version 1.0.0 \
  -app-build 1 \
  -icon Icon.png
```

产物是当前目录下的 `PwnCamera.apk`（debug 签名，适合侧载测试）。
仓库根目录也提供了 `make mobile-android`（自动寻找最新 NDK）。

安装到已连接设备 / 模拟器：

```bash
adb install -r PwnCamera.apk
adb shell am start -n xin.ctkqiang.pwncamera/org.golang.app.GoNativeActivity
```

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
   └── Fyne v2.8.x（Material 主题、底部导航、持久化偏好）
```

`mobile` 是一个**独立 Go module**，通过 `replace github.com/ctkqiang/pwncamera => ../`
引用主仓库；构建移动端时不需要把 Fyne 依赖塞进 CLI 的 `go.mod`。

## 网络与授权

- 只扫描本机 Wi-Fi 的当前 `/24`，不扫移动数据网段。
- 需要 Wi-Fi 未开启 AP / 客户端隔离；隔离网络里手机无法访问摄像头。
- 只发现**已经暴露在网络上**的服务；不远程开启摄像头。
- 仅在已授权网段使用。应用内「偏好设置 → 仅限授权使用」有对应提示。

## 测试

```bash
cd mobile
go test ./...        # i18n key 完整性 / 语言解析 / 偏好映射
go vet ./...

cd ..
go test ./internal/lanscan   # 网段上限、合并、抓帧指纹、端口扫描
```

Android 端到端验证（模拟器 + 宿主 fake IP Webcam）：

1. 宿主上在 `8081` 起一个 MJPEG/IP Webcam 假服务；
2. 模拟器扫描 `10.0.2.0/24`；
3. 应用命中 `10.0.2.2:8081` 并显示「手机摄像头」；
4. 点开详情可保存首帧。
