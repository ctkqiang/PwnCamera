// i18n.go 提供中英双语界面文本。
//
// 语言偏好在偏好设置里持久化，取值为 system / en / zh；system 时按设备
// locale 自动选择（Android / iOS / 桌面都走 fyne CurrentDevice().Locale()）。
package main

import (
	"strings"

	"fyne.io/fyne/v2"
)

const (
	langSystem  = "system"
	langEnglish = "en"
	langChinese = "zh"
)

// translations 是全部界面文案；en 为兜底语言。
var translations = map[string]map[string]string{
	"en": {
		"app.title":   "PwnCamera",
		"app.tagline": "Mobile LAN camera scanner",
		"app.version": "Version",
		"app.bundle":  "Bundle ID",

		"tab.discover":    "Discover",
		"tab.locate":      "Locate",
		"tab.terminal":    "Terminal",
		"tab.preferences": "Preferences",

		"discover.title":             "Find cameras on your Wi-Fi",
		"discover.subtitle":          "ONVIF · RTSP · HTTP · mobile camera apps",
		"discover.target":            "Wi-Fi subnet",
		"discover.targetUnknown":     "Connect to a Wi-Fi network to scan",
		"discover.scan":              "Scan network",
		"discover.stop":              "Stop scan",
		"discover.scanning":          "Scanning…",
		"discover.ready":             "Ready to scan",
		"discover.live":              "Live hosts",
		"discover.scanned":           "Scanned",
		"discover.services":          "Services",
		"discover.hosts":             "Devices",
		"discover.noResults":         "No camera services found",
		"discover.noResultsHint":     "Try moving closer to the camera, disable guest Wi-Fi isolation, or open the device manager page.",
		"discover.emptyList":         "Tap “Scan network” to start.",
		"discover.cancelled":         "Scan stopped",
		"discover.failed":            "Scan failed",
		"discover.done":              "Scan complete",
		"discover.summary":           "%d services · %d devices",
		"discover.stage.neighbor":    "Checking live hosts",
		"discover.stage.scan":        "Scanning ports",
		"discover.stage.fingerprint": "Identifying services",
		"discover.stage.broadcast":   "Broadcast discovery",
		"discover.stage.done":        "Finishing",
		"discover.noWifi":            "No Wi-Fi IPv4 address. Connect to Wi-Fi first.",

		"locate.title":           "Wi-Fi signal locate",
		"locate.hint":            "Warmer means you are getting closer. Read-only system scan — no packets are sent to any device.",
		"locate.start":           "Start locate",
		"locate.stop":            "Stop",
		"locate.interval":        "Interval (s)",
		"locate.ready":           "Tap “Start locate” to begin.",
		"locate.scanning":        "Reading Wi-Fi…",
		"locate.stopped":         "Stopped",
		"locate.failed":          "Read failed",
		"locate.updated":         "Updated",
		"locate.signals":         "Nearby signals",
		"locate.cameraLike":      "Camera-like",
		"locate.cameraBadge":     "Camera-like",
		"locate.empty":           "No networks yet. Tap “Start locate”.",
		"locate.hidden":          "(hidden SSID)",
		"locate.noMeta":          "No vendor match",
		"locate.peak":            "Peak signal",
		"locate.peakEmpty":       "No peak recorded yet.",
		"locate.peakHint":        "Walk to the strongest signal; the device is probably nearby.",
		"locate.redacted":        "SSIDs are hidden as <redacted>. Allow Location Services to see real names.",
		"locate.unavailable":     "Wi-Fi signal reading is unavailable on %s; use the desktop CLI (macOS / Linux / Windows).",
		"locate.unavailableHint": "Mobile systems do not expose Wi-Fi scan results to third-party apps, so this page needs the desktop CLI.",
		"locate.trend.warmer":    "▲ Warmer",
		"locate.trend.colder":    "▼ Colder",
		"locate.trend.same":      "— Steady",

		"service.phone":    "Mobile camera",
		"service.camera":   "Camera",
		"service.unknown":  "Device",
		"service.auth":     "Auth required",
		"service.tap":      "Tap for details",
		"service.protocol": "Protocol",
		"service.app":      "App",
		"service.vendor":   "Vendor",
		"service.server":   "Server",
		"service.title":    "Panel",
		"service.evidence": "Evidence",
		"service.media":    "Stream / snapshot",

		"detail.title":         "Device details",
		"detail.close":         "Close",
		"detail.copyAddress":   "Copy address",
		"detail.copied":        "Copied to clipboard",
		"detail.copyStream":    "Copy stream URL",
		"detail.openStream":    "Open stream",
		"detail.saveSnapshot":  "Save snapshot",
		"detail.openTerminal":  "Inspect in terminal",
		"detail.saving":        "Saving…",
		"detail.saved":         "Snapshot saved",
		"detail.saveFailed":    "Snapshot failed",
		"detail.noStream":      "No HTTP stream available",
		"detail.evidenceEmpty": "No evidence recorded",
		"detail.openURLError":  "Cannot open link",

		"terminal.title":         "Technical Terminal",
		"terminal.subtitle":      "Live scan telemetry & in-process PwnCamera CLI",
		"terminal.ready":         "Ready",
		"terminal.running":       "Running: %s",
		"terminal.placeholder":   "Command (help, net, audit <ip>, onvif info <ip>)",
		"terminal.run":           "Run",
		"terminal.stop":          "Stop",
		"terminal.clear":         "Clear",
		"terminal.copy":          "Copy",
		"terminal.verbose":       "-v",
		"terminal.copied":        "Terminal output copied to clipboard",
		"terminal.emptyCopy":     "Terminal output is empty",
		"terminal.stopped":       "Command stopped",
		"terminal.welcomeTitle":  "PwnCamera Technical Console",
		"terminal.welcomeHint":   "Type 'help' or tap a quick command. Discover scan logs stream here live.",
		"terminal.quick.help":    "help",
		"terminal.quick.net":     "net",
		"terminal.quick.last":    "last",
		"terminal.quick.audit":   "audit",
		"terminal.quick.onvif":   "onvif info",
		"terminal.quick.rtsp":    "rtsp inspect",
		"terminal.quick.banner":  "rtsp banner",
		"terminal.quick.hunt":    "hunt",
		"terminal.quick.locate":  "locate",
		"terminal.quick.vendors": "vendors",
		"terminal.quick.scope":   "scope",
		"terminal.quick.cache":   "cache",
		"terminal.quick.version": "version",

		"prefs.title":      "Preferences",
		"prefs.appearance": "Appearance",
		"prefs.theme":      "Theme",
		"theme.system":     "System",
		"theme.light":      "Light",
		"theme.dark":       "Dark",
		"prefs.language":   "Language",
		"language.system":  "System",
		"language.english": "English",
		"language.chinese": "简体中文",
		"prefs.author":     "Author",
		"author.name":      "Zhiqiang Zhong (ctkqiang)",
		"author.role":      "Nezha Network Security / ctkqiang",
		"author.email":     "Email",
		"author.github":    "GitHub",
		"prefs.about":      "About",
		"prefs.aboutBody":  "PwnCamera discovers cameras on your local network for authorized security assessments. It reports exposed services and can save a frame from HTTP camera streams. It never turns on a remote camera.",
		"prefs.version":    "Version",
		"prefs.bundle":     "Bundle ID",
		"prefs.legal":      "Authorized use only",
		"prefs.legalBody":  "Only scan networks you own or have written permission to test.",
		"prefs.repo":       "Project homepage",

		"common.close":  "Close",
		"common.cancel": "Cancel",
		"common.ok":     "OK",
		"common.error":  "Error",
		"common.info":   "Notice",

		"error.noNetwork": "No local network found. Connect to Wi-Fi and try again.",
		"error.grab":      "Could not grab a frame from this stream.",
		"error.file":      "Could not save the file.",
	},
	"zh": {
		"app.title":   "PwnCamera",
		"app.tagline": "移动端局域网摄像头扫描器",
		"app.version": "版本",
		"app.bundle":  "包名",

		"tab.discover":    "发现",
		"tab.locate":      "定位",
		"tab.terminal":    "终端",
		"tab.preferences": "设置",

		"discover.title":             "发现 Wi-Fi 中的摄像头",
		"discover.subtitle":          "ONVIF · RTSP · HTTP · 手机摄像头",
		"discover.target":            "Wi-Fi 网段",
		"discover.targetUnknown":     "请连接 Wi-Fi 后扫描",
		"discover.scan":              "扫描网络",
		"discover.stop":              "停止扫描",
		"discover.scanning":          "扫描中…",
		"discover.ready":             "准备就绪",
		"discover.live":              "在线主机",
		"discover.scanned":           "已扫描",
		"discover.services":          "服务",
		"discover.hosts":             "设备",
		"discover.noResults":         "未发现摄像头服务",
		"discover.noResultsHint":     "尝试靠近摄像头、关闭访客网络隔离，或直接打开设备管理页。",
		"discover.emptyList":         "点击「扫描网络」开始。",
		"discover.cancelled":         "扫描已停止",
		"discover.failed":            "扫描失败",
		"discover.done":              "扫描完成",
		"discover.summary":           "%d 个服务 · %d 台设备",
		"discover.stage.neighbor":    "检测在线主机",
		"discover.stage.scan":        "扫描端口",
		"discover.stage.fingerprint": "识别服务",
		"discover.stage.broadcast":   "广播发现",
		"discover.stage.done":        "收尾",
		"discover.noWifi":            "没有 Wi-Fi IPv4 地址，请先连接 Wi-Fi。",

		"locate.title":           "Wi-Fi 信号定位",
		"locate.hint":            "信号变强说明你正在走近；只读系统扫描，不向任何设备发包。",
		"locate.start":           "开始定位",
		"locate.stop":            "停止",
		"locate.interval":        "读数间隔（秒）",
		"locate.ready":           "点「开始定位」开始。",
		"locate.scanning":        "正在读取 Wi-Fi…",
		"locate.stopped":         "已停止",
		"locate.failed":          "读取失败",
		"locate.updated":         "更新于",
		"locate.signals":         "附近信号",
		"locate.cameraLike":      "像摄像头",
		"locate.cameraBadge":     "像摄像头",
		"locate.empty":           "还没有读到网络，点「开始定位」。",
		"locate.hidden":          "（隐藏 SSID）",
		"locate.noMeta":          "未匹配厂商",
		"locate.peak":            "峰值信号",
		"locate.peakEmpty":       "还没有记录到峰值。",
		"locate.peakHint":        "走到信号最强的位置，设备多半就在附近。",
		"locate.redacted":        "SSID 被系统写成 <redacted>：允许定位服务后才有真实名称。",
		"locate.unavailable":     "%s 上读不到 Wi-Fi 信号；请用桌面 CLI（macOS / Linux / Windows）。",
		"locate.unavailableHint": "移动系统不向第三方应用开放 Wi-Fi 扫描结果，这个页面需要桌面 CLI。",
		"locate.trend.warmer":    "▲ 变热",
		"locate.trend.colder":    "▼ 变冷",
		"locate.trend.same":      "— 持平",

		"service.phone":    "手机摄像头",
		"service.camera":   "摄像头",
		"service.unknown":  "设备",
		"service.auth":     "需认证",
		"service.tap":      "点击查看详情",
		"service.protocol": "协议",
		"service.app":      "应用",
		"service.vendor":   "厂商",
		"service.server":   "服务端",
		"service.title":    "面板",
		"service.evidence": "依据",
		"service.media":    "流 / 抓拍地址",

		"detail.title":         "设备详情",
		"detail.close":         "关闭",
		"detail.copyAddress":   "复制地址",
		"detail.copied":        "已复制到剪贴板",
		"detail.copyStream":    "复制流地址",
		"detail.openStream":    "浏览器打开",
		"detail.saveSnapshot":  "保存截图",
		"detail.openTerminal":  "终端检测",
		"detail.saving":        "保存中…",
		"detail.saved":         "截图已保存",
		"detail.saveFailed":    "截图失败",
		"detail.noStream":      "没有可用的 HTTP 流",
		"detail.evidenceEmpty": "没有记录依据",
		"detail.openURLError":  "无法打开链接",

		"terminal.title":         "技术终端",
		"terminal.subtitle":      "实时扫描日志与内置 PwnCamera 命令行",
		"terminal.ready":         "就绪",
		"terminal.running":       "执行中：%s",
		"terminal.placeholder":   "输入命令（help、net、audit <ip>、onvif info <ip>）",
		"terminal.run":           "运行",
		"terminal.stop":          "停止",
		"terminal.clear":         "清空",
		"terminal.copy":          "复制",
		"terminal.verbose":       "-v",
		"terminal.copied":        "终端输出已复制到剪贴板",
		"terminal.emptyCopy":     "终端输出为空",
		"terminal.stopped":       "命令已中止",
		"terminal.welcomeTitle":  "PwnCamera 技术终端",
		"terminal.welcomeHint":   "输入 help 或点击快捷命令；「发现」页的扫描日志会实时同步到这里。",
		"terminal.quick.help":    "help",
		"terminal.quick.net":     "net",
		"terminal.quick.last":    "last",
		"terminal.quick.audit":   "audit",
		"terminal.quick.onvif":   "onvif info",
		"terminal.quick.rtsp":    "rtsp inspect",
		"terminal.quick.banner":  "rtsp banner",
		"terminal.quick.hunt":    "hunt",
		"terminal.quick.locate":  "locate",
		"terminal.quick.vendors": "vendors",
		"terminal.quick.scope":   "scope",
		"terminal.quick.cache":   "cache",
		"terminal.quick.version": "version",

		"prefs.title":      "偏好设置",
		"prefs.appearance": "外观",
		"prefs.theme":      "主题",
		"theme.system":     "跟随系统",
		"theme.light":      "浅色",
		"theme.dark":       "深色",
		"prefs.language":   "语言",
		"language.system":  "跟随系统",
		"language.english": "English",
		"language.chinese": "简体中文",
		"prefs.author":     "开发者",
		"author.name":      "钟智强 (ctkqiang)",
		"author.role":      "哪吒网络安全 / ctkqiang",
		"author.email":     "邮箱",
		"author.github":    "GitHub",
		"prefs.about":      "关于",
		"prefs.aboutBody":  "PwnCamera 用于已授权安全评估中的局域网摄像头发现：识别暴露的服务，并可保存 HTTP 摄像头首帧；不会远程打开摄像头。",
		"prefs.version":    "版本",
		"prefs.bundle":     "包名",
		"prefs.legal":      "仅限授权使用",
		"prefs.legalBody":  "仅扫描你拥有或已获得书面授权的网络。",
		"prefs.repo":       "项目主页",

		"common.close":  "关闭",
		"common.cancel": "取消",
		"common.ok":     "确定",
		"common.error":  "错误",
		"common.info":   "提示",

		"error.noNetwork": "未找到局域网，请连接 Wi-Fi 后重试。",
		"error.grab":      "无法从该流抓取画面。",
		"error.file":      "无法保存文件。",
	},
}

// translate 返回指定语言的文案；缺失时回退英文，再回退 key。
func translate(language, key string) string {
	table, ok := translations[language]
	if ok {
		if value, exists := table[key]; exists && value != "" {
			return value
		}
	}

	if value, exists := translations[langEnglish][key]; exists {
		return value
	}

	return key
}

// resolveLanguage 把 language 偏好解析成实际使用的 en / zh。
func resolveLanguage(preference, systemLanguage string) string {
	switch preference {
	case langEnglish:
		return langEnglish
	case langChinese:
		return langChinese
	default:
		if strings.HasPrefix(strings.ToLower(systemLanguage), "zh") {
			return langChinese
		}

		return langEnglish
	}
}

// systemLanguage 读取设备 locale；失败或空值时返回 en。
func systemLanguage() string {
	locale := fyne.CurrentDevice().Locale().LanguageString()
	if locale == "" {
		return langEnglish
	}

	return locale
}
