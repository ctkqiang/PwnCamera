// help.go 实现 `pwncamera help` 与裸跑时的用法总览。
//
// 排版三条规矩：
//  1. banner 只由 main 打一次（help 自己不再重复，避免出现两个眼睛）；
//  2. 每组命令的签名列按「本组最长签名」对齐，中英混排也不会错位；
//  3. 非 TTY 或 NO_COLOR 时退化成纯 ASCII，落盘与 CI 日志里没有转义残留。
package functions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// bannerArt 是 banner 左侧的眼睛：五行纯 ASCII，任何等宽终端渲染一致，
// 不依赖 Unicode 线框字符。
const bannerArt = `   )))
  ( (@@@
   \|/|
    | |
  '-----'`

// helpSignatureCap 限定签名列最大显示宽：超过的命令签名独占一行、
// 描述换行缩进，避免描述列被单一长签名拉出屏幕。
const helpSignatureCap = 34

// helpUsage 是 help 自身的用法（`pwncamera help <命令>`）。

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

// helpGroups 按攻击阶段分组：先发现、再 ONVIF/RTSP 两条协议链路，
// 最后是数据与维护。
var helpGroups = []helpGroup{
	{
		Title: "侦察",
		Note:  "无需凭据",
		Commands: []helpCommand{
			{Signature: "discover [iface|all]", Summary: "持续发现 ONVIF 设备，CTRL-C 停止", Usage: discoverUsage},
			{Signature: "scan <target> [flags]", Summary: "完整评估：认证 → 枚举 → 拉流", Usage: scanUsage},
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
			{Signature: "rtsp brute <target>", Summary: "只做凭据爆破，输出可用组合", Usage: rtspUsage},
			{Signature: "rtsp channels <target>", Summary: "枚举 DVR/NVR 可用通道", Usage: rtspUsage},
			{Signature: "rtsp record <target> --out auto", Summary: "录像到 mp4（CTRL-C 优雅收尾）", Usage: rtspUsage},
			{Signature: "rtsp snapshot <target> --out auto", Summary: "抓取单帧 JPEG", Usage: rtspUsage},
			{Signature: "rtsp play <target>", Summary: "ffplay 实时预览", Usage: rtspUsage},
		},
	},
	{
		Title: "数据与维护",
		Commands: []helpCommand{
			{Signature: "vendors [keyword]", Summary: "内建 RTSP 厂商清单", Usage: vendorsUsage},
			{Signature: "cache list|show|clear|path", Summary: "查看/清理本机缓存", Usage: cacheUsage},
			{Signature: "update [--check]", Summary: "检查并升级到最新版本", Usage: updateUsage},
			{Signature: "man [page]", Summary: "离线手册", Usage: manUsage},
			{Signature: "version", Summary: "版本、平台与数据目录", Usage: ""},
			{Signature: "help [command]", Summary: "显示本帮助或指定命令的用法", Usage: ""},
		},
	},
}

// examples 是 help 尾部的常用示例。
var examples = [][2]string{
	{"pwncamera discover en0", "发现同一网段里的摄像头"},
	{"pwncamera scan 192.168.1.10", "完整评估（默认弱口令表）"},
	{"pwncamera onvif info 192.168.1.10 -ou admin -op admin", "已知账号时直接读设备画像"},
	{"pwncamera rtsp record 192.168.1.10 --out auto", "找到流后录像"},
	{"pwncamera vendors hikvision", "确认厂商是否在知识库里"},
}

// PrintBanner 输出启动 banner。main 在分发前调用一次。
func PrintBanner() {
	version := displayVersion()

	brand := constants.TOOL_NAME + "  " + version + " · " + constants.CODENAME

	right := []string{
		brand,
		"ONVIF / RTSP 摄像头评估工具",
		"Go · 单文件二进制 · Termux 可用",
		"GPLv3 · 仅限已授权目标",
	}

	if !utilities.ColorEnabled() {
		right = []string{
			constants.TOOL_NAME + "  v" + version + " · " + constants.CODENAME,
			"ONVIF / RTSP camera assessment toolkit",
			"Go · single binary · Termux ready",
			"GPLv3 · authorized targets only",
		}
	}

	lines := strings.Split(bannerArt, "\n")

	width := 0
	for _, line := range lines {
		if current := utilities.Width(line); current > width {
			width = current
		}
	}

	gutter := "  "

	fmt.Println()

	for index, line := range lines {
		padding := strings.Repeat(" ", width-utilities.Width(line))

		annotation := ""
		if index < len(right) {
			annotation = gutter + right[index]
		}

		if !utilities.ColorEnabled() {
			fmt.Printf("%s%s%s%s\n", gutter, line, padding, annotation)
			continue
		}

		fmt.Printf("%s%s%s%s%s%s\n", gutter, constants.ColorDim, line, constants.ColorReset, padding, annotation)
	}

	fmt.Println()
}

// Help 是 help 子命令的实现。可选参数为命令名，打印该命令的详细用法。
func Help(arguments []string) error {
	if len(arguments) > 0 {
		topic := strings.ToLower(strings.TrimSpace(arguments[0]))

		if topic == "-h" || topic == "--help" || topic == "help" {
			printUsage(helpUsage)
			return nil
		}

		if usage, ok := topicUsage(topic); ok {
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

	for _, group := range helpGroups {
		groupHeading(group.Title, group.Note)

		signatureWidth := 0
		for _, command := range group.Commands {
			if width := utilities.Width(command.Signature); width > signatureWidth && width <= helpSignatureCap {
				signatureWidth = width
			}
		}

		for _, command := range group.Commands {
			printCommandRow(command, signatureWidth)
		}
	}

	printExamples()
	printFooter()
}

// printUsageLine 输出最上方的一行式用法。
func printUsageLine() {
	hint := constants.TOOL_NAME + " 192.168.1.10   （等价 scan）"

	fmt.Printf("%s  %s <命令> [参数]\n",
		utilities.Bold("用法"), constants.TOOL_NAME)
	fmt.Printf("      %s\n", utilities.Dim(hint))
}

// groupHeading 输出带填充线的分组标题，例如：
//
//	── ONVIF ────────────────────────── 认证、枚举与设备控制
func groupHeading(title string, note string) {
	width := terminalColumnBudget()

	label := "── " + title + " "
	line := strings.Repeat("─", maxInt(0, width-utilities.Width(label)-utilities.Width(note)-1))

	fmt.Println()

	tail := ""
	if note != "" {
		tail = " " + note
	}

	if !utilities.ColorEnabled() {
		fmt.Printf("%s%s%s\n", label, line, tail)
		return
	}

	if note == "" {
		fmt.Printf("%s%s%s%s%s\n",
			constants.ColorDim, label, constants.ColorReset,
			constants.ColorDim, line+constants.ColorReset)
		return
	}

	fmt.Printf("%s%s%s%s%s%s%s%s\n",
		constants.ColorDim, label, constants.ColorReset,
		constants.ColorDim, line, constants.ColorReset,
		" "+constants.ColorDim, note+constants.ColorReset)
}

// printCommandRow 输出「签名 + 描述」一行。
func printCommandRow(command helpCommand, signatureWidth int) {
	width := utilities.Width(command.Signature)

	if width > helpSignatureCap {
		if !utilities.ColorEnabled() {
			fmt.Printf("    %s\n", command.Signature)
			fmt.Printf("        %s\n", command.Summary)
			return
		}

		fmt.Printf("    %s%s%s\n", constants.ColorBold, command.Signature, constants.ColorReset)
		fmt.Printf("        %s%s%s\n", constants.ColorDim, command.Summary, constants.ColorReset)

		return
	}

	padding := strings.Repeat(" ", signatureWidth-width)

	if !utilities.ColorEnabled() {
		fmt.Printf("    %s%s  %s\n", command.Signature, padding, command.Summary)
		return
	}

	fmt.Printf("    %s%s%s%s  %s%s%s\n",
		constants.ColorGreen, command.Signature, constants.ColorReset,
		padding,
		constants.ColorDim, command.Summary, constants.ColorReset)
}

// printExamples 输出示例段，命令用 $ 前缀提示这是可直接复制的行。
func printExamples() {
	groupHeading("示例", "可直接复制")

	width := 0
	for _, example := range examples {
		if value := utilities.Width(example[0]); value > width {
			width = value
		}
	}

	for _, example := range examples {
		padding := strings.Repeat(" ", width-utilities.Width(example[0]))

		if !utilities.ColorEnabled() {
			fmt.Printf("    $ %s%s  %s\n", example[0], padding, example[1])
			continue
		}

		fmt.Printf("    %s$%s %s%s  %s%s%s\n",
			constants.ColorCyan, constants.ColorReset,
			example[0], padding,
			constants.ColorDim, example[1], constants.ColorReset)
	}
}

// printFooter 输出尾部的进阶入口。
func printFooter() {
	groupHeading("更多", "")

	rows := [][2]string{
		{constants.TOOL_NAME + " man scan", "完整手册（scan / onvif / rtsp / discover / cache / install）"},
		{constants.TOOL_NAME + " help onvif", "单个命令的详细用法"},
		{constants.TOOL_NAME + " cache path", "查看缓存、录像与抓拍目录"},
	}

	width := 0
	for _, row := range rows {
		if value := utilities.Width(row[0]); value > width {
			width = value
		}
	}

	for _, row := range rows {
		padding := strings.Repeat(" ", width-utilities.Width(row[0]))

		if !utilities.ColorEnabled() {
			fmt.Printf("    %s%s  %s\n", row[0], padding, row[1])
			continue
		}

		fmt.Printf("    %s%s%s%s  %s%s%s\n",
			constants.ColorGreen, row[0], constants.ColorReset,
			padding,
			constants.ColorDim, row[1], constants.ColorReset)
	}

	fmt.Println()
}

// topicUsage 返回某命令的详细用法文本。
func topicUsage(topic string) (string, bool) {
	table := map[string]string{
		"scan":     scanUsage,
		"install":  installUsage,
		"discover": discoverUsage,
		"onvif":    onvifUsage,
		"rtsp":     rtspUsage,
		"vendors":  vendorsUsage,
		"cache":    cacheUsage,
		"update":   updateUsage,
		"man":      manUsage,
		"help":     helpUsage,
	}

	usage, ok := table[topic]

	return usage, ok
}

// HelpTopics 返回可查询帮助的命令名，供报错提示使用。
func HelpTopics() []string {
	topics := []string{"scan", "discover", "onvif", "rtsp", "vendors", "cache", "update", "man", "install", "help"}
	sort.Strings(topics)

	return topics
}

// terminalColumnBudget 返回分组标题可用的显示宽，未知时取 68。
func terminalColumnBudget() int {
	width := utilities.TerminalWidth()
	if width <= 0 {
		return 68
	}

	if width > 76 {
		return 76
	}

	return width
}

// displayVersion 归一化展示用版本号：
// 构建注入值可能是 "v0.1.0+dirty" 或 "dev"，统一成 "v0.1.0" / "dev"。
func displayVersion() string {
	version := constants.EffectiveVersion()

	if version == "" {
		return "dev"
	}

	version = strings.TrimPrefix(version, "v")

	// 构建注入值与 git describe 的后缀形态都去掉：
	// "v0.1.0+dirty"、"v0.1.0-dirty"、"v0.1.0-3-gabc1234" 一律归一成 "v0.1.0"。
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

// maxInt 是 math.Max 的整型替身，避免为一个比较引入 math。
func maxInt(left int, right int) int {
	if left > right {
		return left
	}

	return right
}
