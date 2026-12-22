// help.go 实现 `pwncamera help` 与各子命令的用法总览。
//
// 三档布局（见 utilities.SizeNow）：
//
//	wide   (>=100) banner 带右栏 / 命令双列 + 描述
//	normal (64..99) banner 只留品牌行 / 命令双列
//	compact(<64)   banner 单行 / 命令改为「签名一行、描述换行缩进」
//
// 输出被重定向时（宽度未知）按 normal 处理但不折行：
// 落盘给人看的内容优先保持整行完整。
package functions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// bannerWordmark 是启动 banner 的字标（PWN CAMERA 的 ASCII 字形）。
//
// 三条约束决定了它长这样：
//   - 纯 ASCII：不依赖 Unicode 框线/块字符，CJK 宽度设置不同的终端也不会错位；
//   - 定宽 67 列：80 列终端可完整显示，更窄时退回单行品牌；
//   - 大写字形：小写 figlet 在 13px 字号与 SSH 低对比度下容易糊。
var BannerWordmark = []string{
	" ______        ___   _    ____    _    __  __ _____ ____      _",
	"|  _ \\ \\      / / \\ | |  / ___|  / \\  |  \\/  | ____|  _ \\    / \\",
	"| |_) \\ \\ /\\ / /|  \\| | | |     / _ \\ | |\\/| |  _| | |_) |  / _ \\",
	"|  __/ \\ V  V / | |\\  | | |___ / ___ \\| |  | | |___|  _ <  / ___ \\",
	"|_|     \\_/\\_/  |_| \\_|  \\____/_/   \\_\\_|  |_|_____|_| \\_\\/_/   \\_\\",
}

// bannerWordmarkWidth 是字标的显示宽（纯 ASCII，宽度即列数）。
const BannerWordmarkWidth = 67

// organizationName 是项目署名，出现在启动 banner 与 version 命令里。
const OrganizationName = "哪吒网络安全"

// helpSignatureCap 限定签名列最大显示宽；超过的命令签名独占一行。
const helpSignatureCap = 34

// helpGroup 是一组命令。
type helpGroup struct {
	Title    string
	Note     string
	Commands []helpCommand
}

type helpCommand struct {
	Signature string
	Summary   string
	Usage     string
}

// helpGroups 按攻击阶段分组：发现 → ONVIF / RTSP 两条协议链路 → 数据与维护。
var HelpGroups = []helpGroup{
	{
		Title: "侦察",
		Note:  "无需凭据",
		Commands: []helpCommand{
			{Signature: "hunt [iface|CIDR|all]", Summary: "狩猎局域网：ONVIF/RTSP/HTTP/WebRTC 摄像头", Usage: huntUsage},
			{Signature: "locate", Summary: "边走边看：Wi-Fi 信号冷热定位摄像头", Usage: locateUsage},
			{Signature: "discover [iface|all]", Summary: "持续发现 ONVIF 设备，CTRL-C 停止", Usage: DiscoverUsage},
			{Signature: "feeds [sources|list|show|grab|tui]", Summary: "公开交通/气象摄像头源与 OSM 监控点位注册表（SG/HK/FI/UK/OSM）", Usage: feedsUsage},
			{Signature: "tui [sg|hk|fi|uk|osm]", Summary: "交互式终端界面：浏览公开源、搜索、预览与保存快照", Usage: tuiUsage},
			{Signature: "web [sg|hk|fi|uk|osm|all]", Summary: "Gin 本地 Web 看板：浏览器里实时轮询公开摄像头清单与快照", Usage: webUsage},
			{Signature: "scan <target> [flags]", Summary: "完整评估：认证 → 枚举 → 拉流", Usage: scanUsage},
			{Signature: "audit <target> [flags]", Summary: "被动安全态势评估与已知 CVE 指纹匹配", Usage: auditUsage},
		},
	},
	{
		Title: "ONVIF",
		Note:  "认证、枚举与设备控制",
		Commands: []helpCommand{
			{Signature: "onvif info <target>", Summary: "设备画像 + 账号 + 网络 + 流地址", Usage: onvifUsage},
			{Signature: "onvif users <target>", Summary: "枚举设备账号与权限", Usage: onvifUsage},
			{Signature: "onvif network <target>", Summary: "主机名 / 网关 / DNS / NTP / 网卡", Usage: onvifUsage},
			{Signature: "onvif profiles <target>", Summary: "媒体配置档与分辨率", Usage: onvifUsage},
			{Signature: "onvif streams <target>", Summary: "提取 RTSP 流地址", Usage: onvifUsage},
			{Signature: "onvif snapshots <target>", Summary: "提取快照地址", Usage: onvifUsage},
			{Signature: "onvif osd <target>", Summary: "读取 OSD 条目", Usage: onvifUsage},
			{Signature: "onvif logs <target>", Summary: "读取系统日志", Usage: onvifUsage},
			{Signature: "onvif ptz <target>", Summary: "读取当前 PTZ 位置", Usage: onvifUsage},
			{Signature: "onvif reboot <target>", Summary: "重启设备（需确认）", Usage: onvifUsage},
			{Signature: "onvif reset <target>", Summary: "恢复出厂设置（破坏性）", Usage: onvifUsage},
			{Signature: "onvif move <target> <dir,sec>", Summary: "PTZ 移动，如 right,2", Usage: onvifUsage},
			{Signature: "onvif deface <target> [message]", Summary: "OSD 覆盖并保存还原档案", Usage: onvifUsage},
			{Signature: "onvif undeface <target>", Summary: "从档案还原 OSD 文字", Usage: onvifUsage},
			{Signature: "onvif shell <target>", Summary: "交互式 ONVIF 会话", Usage: onvifUsage},
		},
	},
	{
		Title: "RTSP",
		Note:  "认证、通道枚举与拉流",
		Commands: []helpCommand{
			{Signature: "rtsp banner <target>", Summary: "读取 Server 横幅并反推厂商", Usage: rtspUsage},
			{Signature: "rtsp probe --url <rtsp://...>", Summary: "探测一条显式 URL", Usage: rtspUsage},
			{Signature: "rtsp inspect <target>", Summary: "纯 Go 深度解析 SDP 编码与隐藏音频轨（免 ffmpeg）", Usage: rtspUsage},
			{Signature: "rtsp brute <target>", Summary: "只做凭据爆破，输出可用组合", Usage: rtspUsage},
			{Signature: "rtsp channels <target>", Summary: "枚举 DVR/NVR 可用通道", Usage: rtspUsage},
			{Signature: "rtsp record <target> --out auto", Summary: "录像到 mp4（CTRL-C 优雅收尾）", Usage: rtspUsage},
			{Signature: "rtsp snapshot <target> --out auto", Summary: "抓取单帧 JPEG", Usage: rtspUsage},
			{Signature: "rtsp play <target>", Summary: "ffplay 实时预览", Usage: rtspUsage},
		},
	},
	{
		Title: "凭据",
		Note:  "离线破解与字典生成",
		Commands: []helpCommand{
			{Signature: "crack digest --url <rtsp://...>", Summary: "离线破解 RTSP Digest / Basic 挑战", Usage: crackUsage},
			{Signature: "crack wsse --nonce <b64> ...", Summary: "离线破解 ONVIF WS-Security PasswordDigest", Usage: crackUsage},
			{Signature: "crack wordlist --target <host>", Summary: "生成目标相关字典（知识库 + 厂商 + 推导）", Usage: crackUsage},
		},
	},
	{
		Title: "数据与维护",
		Commands: []helpCommand{
			{Signature: "diff <old.json> <new.json>", Summary: "对比整改前后的安全态势或狩猎 JSON 报告", Usage: diffUsage},
			{Signature: "scope show|set|check|clear|log", Summary: "授权边界白名单与 JSONL 审计日志", Usage: scopeUsage},
			{Signature: "vendors [keyword]", Summary: "内建 RTSP 厂商清单", Usage: vendorsUsage},
			{Signature: "cache list|show|clear|path", Summary: "查看/清理本机缓存", Usage: cacheUsage},
			{Signature: "update [--check]", Summary: "检查并升级到最新版本", Usage: updateUsage},
			{Signature: "man [page]", Summary: "离线手册", Usage: manUsage},
			{Signature: "mcp", Summary: "以 MCP 服务端运行，供 LLM 客户端接入", Usage: mcpUsage},
			{Signature: "version", Summary: "版本、平台与数据目录", Usage: versionUsage},
			{Signature: "help [command]", Summary: "本帮助或单命令用法", Usage: helpUsage},
		},
	},
}

// examples 是 help 尾部的常用示例：命令 + 一句话说明。
var examples = [][2]string{
	{"pwncamera hunt en0", "狩猎网段：ONVIF/RTSP/HTTP/WebRTC 摄像头"},
	{"pwncamera locate", "拿着笔记本走一圈：Wi-Fi 信号冷热定位摄像头"},
	{"pwncamera feeds list sg --limit 10", "拉取新加坡 LTA 公开交通摄像头快照清单"},
	{"pwncamera tui uk", "进入 TUI 交互式浏览伦敦 TfL JamCams"},
	{"pwncamera web sg", "浏览器实时看板：新加坡 LTA 交通摄像头（默认 127.0.0.1:8080）"},
	{"pwncamera discover en0", "只发现 ONVIF 设备"},
	{"pwncamera scan 192.168.1.10 -v", "完整评估（-v 输出每一步的判定理由）"},
	{"pwncamera onvif info 192.168.1.10 -ou admin -op admin", "已知账号时直接读设备画像"},
	{"pwncamera rtsp record 192.168.1.10 --out auto", "找到流后录像"},
	{"pwncamera vendors hikvision", "确认厂商是否在知识库里"},
}

// PrintBanner 输出启动 banner；由 app.Run 在交互场景调用一次。
//
// 布局：字标居中，下面两行说明（组织、版本与定位），宽屏再加一行许可证。
// 终端窄到放不下字标时退回单行品牌，避免折行把 ASCII 字标打散。
func PrintBanner() {
	version := DisplayVersion()
	utilities.Println()

	artWidth := BannerWordmarkWidth
	contentWidth := utilities.ContentWidth()

	if utilities.SizeNow() == utilities.SizeCompact || (contentWidth > 0 && contentWidth-4 < artWidth) {
		printCompactBanner(version)
		return
	}

	indent := 2
	if contentWidth > 0 {
		indent = (contentWidth - artWidth) / 2
		if indent < 2 {
			indent = 2
		}
	}

	gutter := strings.Repeat(" ", indent)

	// 上下两行压暗、中间两行提亮：不做逐字渐变，避免每一行都换色反而花。
	for index, line := range BannerWordmark {
		// 顶部两行压暗、中间两行提亮、末行压暗：给字标一点纵深感，
		// 又不至于逐行换色显得花。
		paint := utilities.Cyan
		switch {
		case index < 2, index == len(BannerWordmark)-1:
			paint = utilities.Dim
		}

		utilities.Println(paint(gutter + line))
	}

	// 署名放在字标正下方：先认组织，再读工具与版本。
	utilities.Println(centered(indent, artWidth, utilities.Bold(utilities.Red(OrganizationName))))

	headline := constants.TOOL_NAME + " " + version

	subtitle := "ONVIF / RTSP 摄像头评估工具 · 单文件二进制"
	if utilities.SizeNow() == utilities.SizeWide {
		subtitle += " · 9 个平台"
	}

	utilities.Println(centered(indent, artWidth, utilities.Bold(headline)))
	utilities.Println(centered(indent, artWidth, utilities.Dim(subtitle)))

	if utilities.SizeNow() == utilities.SizeWide {
		utilities.Println(centered(indent, artWidth, utilities.Dim("GPLv3 · 仅限已授权目标")))
	}

	utilities.Println()
}

// centered 在给定缩进与宽度内居中一行文本（按显示宽，CJK 占 2 列）。
func centered(indent int, width int, text string) string {
	padding := (width - utilities.Width(stripAnsi(text))) / 2
	if padding < 0 {
		padding = 0
	}

	return strings.Repeat(" ", indent+padding) + text
}

// stripAnsi 去掉 ANSI 转义，只用于计算显示宽（上色后的文本不能直接量宽）。
func stripAnsi(text string) string {
	if !strings.Contains(text, "\x1b[") {
		return text
	}

	var builder strings.Builder
	runes := []rune(text)

	for index := 0; index < len(runes); index++ {
		if runes[index] != 0x1b || index+1 >= len(runes) || runes[index+1] != '[' {
			builder.WriteRune(runes[index])
			continue
		}

		index += 2
		for index < len(runes) && !(runes[index] >= 'a' && runes[index] <= 'z') {
			index++
		}
	}

	return builder.String()
}

// compactBannerLines 返回窄屏 banner 的纯文本行（不含颜色，便于测试宽度）。
func CompactBannerLines(version string) []string {
	return []string{
		OrganizationName,
		constants.TOOL_NAME + " " + version,
		"ONVIF / RTSP 评估 · Termux 可用",
	}
}

// printCompactBanner 是窄屏 banner：组织名 + 品牌行 + 定位行，不占垂直空间。
func printCompactBanner(version string) {
	lines := CompactBannerLines(version)

	utilities.Println(utilities.Bold(utilities.Red(lines[0])))

	for _, line := range lines[1:] {
		utilities.Println(utilities.Dim(line))
	}

	utilities.Println()
}

// Help 是 help 子命令的实现。可选参数为命令名，打印该命令的详细用法。
func Help(arguments []string) error {
	if len(arguments) > 0 {
		topic := strings.ToLower(strings.TrimSpace(arguments[0]))

		if topic == "-h" || topic == "--help" || topic == "help" {
			printUsage(helpUsage)
			return nil
		}

		if usage, ok := TopicUsage(topic); ok {
			printUsage(usage)
			return nil
		}

		return fmt.Errorf("没有 %q 的帮助页\n可用: %s", topic, strings.Join(HelpTopics(), ", "))
	}

	printOverview()

	return nil
}

// printOverview 输出分组总览。
func printOverview() {
	printUsageLine()

	for _, group := range HelpGroups {
		groupHeading(group.Title, group.Note)
		printCommands(group.Commands)
	}

	printExamples()
	printFooter()
}

// printUsageLine 输出最上方的一行式用法。
func printUsageLine() {
	hint := constants.TOOL_NAME + " 192.168.1.10   （等价 scan）"

	utilities.Printf("%s  %s <命令> [参数]\n", utilities.Bold("用法"), constants.TOOL_NAME)
	utilities.Printf("      %s\n", utilities.Dim(hint))
}

// groupHeading 输出带填充线的分组标题；窄屏时不画填充线。
func groupHeading(title string, note string) {
	utilities.Println()

	label := "── " + title + " "

	// 填充线不跟随超宽屏：一行 140 个破折号既难看也难分辨边界，
	// 统一封顶在 76 列。
	width := utilities.LayoutWidth()
	if width > 76 {
		width = 76
	}

	if utilities.SizeNow() == utilities.SizeCompact || width-utilities.Width(label)-utilities.Width(note)-1 < 3 {
		if note == "" {
			utilities.Println(utilities.Cyan(label + "──"))
			return
		}

		utilities.Println(utilities.Cyan(label+"──") + " " + utilities.Dim(note))
		return
	}

	filler := strings.Repeat("─", width-utilities.Width(label)-utilities.Width(note)-1)

	if note == "" {
		utilities.Printf("%s%s\n", utilities.Dim(label+filler), "")
		return
	}

	utilities.Printf("%s %s\n", utilities.Dim(label+filler), utilities.Dim(note))
}

// printCommands 输出一组命令：宽屏双列，窄屏签名/描述两行。
func printCommands(commands []helpCommand) {
	if utilities.SizeNow() == utilities.SizeCompact {
		for _, command := range commands {
			utilities.Printf("  %s\n", utilities.Green(command.Signature))

			budget := utilities.ContentWidth() - 6
			for _, line := range utilities.Wrap(command.Summary, budget) {
				utilities.Printf("      %s\n", utilities.Dim(line))
			}
		}

		return
	}

	signatureWidth := 0
	for _, command := range commands {
		if width := utilities.Width(command.Signature); width > signatureWidth && width <= helpSignatureCap {
			signatureWidth = width
		}
	}

	for _, command := range commands {
		width := utilities.Width(command.Signature)

		if width > helpSignatureCap {
			utilities.Printf("  %s\n", utilities.Green(command.Signature))

			budget := utilities.ContentWidth() - 6
			for _, line := range utilities.Wrap(command.Summary, budget) {
				utilities.Printf("      %s\n", utilities.Dim(line))
			}

			continue
		}

		padding := strings.Repeat(" ", signatureWidth-width)
		budget := utilities.ContentWidth() - 6 - signatureWidth

		if budget > 0 && utilities.Width(command.Summary) > budget {
			utilities.Printf("  %s%s\n", utilities.Green(command.Signature), padding)

			for _, line := range utilities.Wrap(command.Summary, budget+signatureWidth) {
				utilities.Printf("      %s\n", utilities.Dim(line))
			}

			continue
		}

		utilities.Printf("  %s%s  %s\n",
			utilities.Green(command.Signature), padding,
			utilities.Dim(command.Summary))
	}
}

// printExamples 输出示例段。
func printExamples() {
	groupHeading("示例", "可直接复制")

	width := 0
	for _, example := range examples {
		if value := utilities.Width(example[0]); value > width {
			width = value
		}
	}

	compact := utilities.SizeNow() == utilities.SizeCompact

	for _, example := range examples {
		if compact {
			utilities.Printf("  %s %s\n", utilities.Cyan("$"), example[0])
			utilities.Printf("      %s\n", utilities.Dim(example[1]))
			continue
		}

		padding := strings.Repeat(" ", width-utilities.Width(example[0]))
		utilities.Printf("  %s %s%s  %s\n",
			utilities.Cyan("$"), example[0], padding,
			utilities.Dim(example[1]))
	}
}

// printFooter 输出尾部的进阶入口。
func printFooter() {
	groupHeading("更多", "")

	rows := [][2]string{
		{constants.TOOL_NAME + " man scan", "完整手册（scan / onvif / rtsp / discover / cache / install）"},
		{constants.TOOL_NAME + " help onvif", "单个命令的详细用法"},
		{constants.TOOL_NAME + " -v scan <target>", "逐步解释每一步的判定依据"},
	}

	width := 0
	for _, row := range rows {
		if value := utilities.Width(row[0]); value > width {
			width = value
		}
	}

	compact := utilities.SizeNow() == utilities.SizeCompact

	for _, row := range rows {
		if compact {
			utilities.Printf("  %s\n", utilities.Green(row[0]))
			utilities.Printf("      %s\n", utilities.Dim(row[1]))
			continue
		}

		padding := strings.Repeat(" ", width-utilities.Width(row[0]))
		utilities.Printf("  %s%s  %s\n", utilities.Green(row[0]), padding, utilities.Dim(row[1]))
	}

	utilities.Println()
}

// topicUsage 返回某命令的详细用法文本。
func TopicUsage(topic string) (string, bool) {
	usage, ok := map[string]string{
		"scan":     scanUsage,
		"audit":    auditUsage,
		"hunt":     huntUsage,
		"locate":   locateUsage,
		"feeds":    feedsUsage,
		"tui":      tuiUsage,
		"web":      webUsage,
		"install":  installUsage,
		"discover": DiscoverUsage,
		"onvif":    onvifUsage,
		"rtsp":     rtspUsage,
		"crack":    crackUsage,
		"vendors":  vendorsUsage,
		"diff":     diffUsage,
		"scope":    scopeUsage,
		"cache":    cacheUsage,
		"update":   updateUsage,
		"man":      manUsage,
		"mcp":      mcpUsage,
		"help":     helpUsage,
	}[topic]

	return usage, ok
}

// HelpTopics 返回可查询帮助的命令名。
func HelpTopics() []string {
	topics := []string{"scan", "audit", "hunt", "locate", "discover", "feeds", "tui", "web", "onvif", "rtsp", "crack", "diff", "scope", "vendors", "cache", "update", "man", "install", "mcp", "help"}
	sort.Strings(topics)

	return topics
}

// displayVersion 归一化展示用版本号：去掉构建后缀，保留 v 前缀。
func DisplayVersion() string {
	version := constants.EffectiveVersion()

	if version == "" {
		return "dev"
	}

	version = strings.TrimPrefix(version, "v")

	for _, separator := range []string{"+", "-"} {
		if index := strings.Index(version, separator); index >= 0 {
			version = version[:index]
		}
	}

	if version == "dev" || version == "" {
		return "dev"
	}

	return "v" + version
}
