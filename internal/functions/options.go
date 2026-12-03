// options.go 是各子命令共享的参数与输入解析层。
//
// 每个子命令一个独立 FlagSet，而不是一张全局开关表：扫描用 scan 的
// 开关，录像用 rtsp record 的开关，帮助文本因此能贴着动作讲清楚，
// 而不是堆一张 40 项的大表。
package functions

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

var (
	ipPattern = regexp.MustCompile(`^(?:[0-9]{1,3}\.){3}[0-9]{1,3}$`)

	// hostnamePattern 是主机名规则。RE2 不支持环视（(?!-) 与 (?<!-)），
	// 因此写成等价的「字符类 + 首尾边界」：每段必须以字母数字开头结尾，
	// 中间允许连字符。
	hostnamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
)

// ValidateTarget 校验目标是否为 IP（v4/v6）、FQDN 或短主机名。
// 拒绝尾点：尾点会改变 DNS 查询语义，在渗透脚本里通常是笔误。
//
// IPv6 接受两种写法：裸地址（2001:db8::1）与 URL 风格的方括号
// （[2001:db8::1]）；返回值统一为去括号的裸地址——拨号层用
// net.JoinHostPort 自己加括号，URL 拼装层用 BracketHost 加括号。
// 带 %zone 的链路本地地址（fe80::1%en0）暂不接受：扫描展开拿不到
// zone，放进来只会在后续步骤产生连不通的目标。
func ValidateTarget(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errors.New("目标不能为空")
	}

	if strings.HasSuffix(trimmed, ".") {
		return "", errors.New("目标不允许以点结尾")
	}

	candidate := trimmed
	if strings.HasPrefix(candidate, "[") && strings.HasSuffix(candidate, "]") {
		candidate = candidate[1 : len(candidate)-1]
	}

	// 冒号只可能来自 IPv6 字面量：主机名规则不允许冒号，
	// 提前分族能让报错信息直接指出「IPv6 非法」而不是「不是主机名」。
	if strings.Contains(candidate, ":") {
		if strings.Contains(candidate, "%") {
			return "", fmt.Errorf("IPv6 地址不支持 %%zone 后缀: %s", trimmed)
		}

		if net.ParseIP(candidate) == nil {
			return "", fmt.Errorf("非法的 IPv6 地址: %s", trimmed)
		}

		return candidate, nil
	}

	if ipPattern.MatchString(trimmed) {
		for _, segment := range strings.Split(trimmed, ".") {
			number, err := strconv.Atoi(segment)
			if err != nil || number < 0 || number > 255 {
				return "", fmt.Errorf("非法的 IPv4 地址: %s", trimmed)
			}
		}

		return trimmed, nil
	}

	if hostnamePattern.MatchString(trimmed) {
		return trimmed, nil
	}

	return "", fmt.Errorf("必须是合法的 IP 地址或主机名: %s", trimmed)
}

// ValidatePort 校验 TCP 端口范围。
func ValidatePort(value string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, errors.New("端口必须是 1 到 65535 之间的整数")
	}

	if port < 1 || port > 65535 {
		return 0, errors.New("端口必须是 1 到 65535 之间的整数")
	}

	return port, nil
}

// ResolveCredentialValues 解析「单个值或字典文件」形式的输入。
//
// 约定：
//   - 值为空字符串 -> 一条空凭据（许多摄像头出厂允许匿名）
//   - 值指向存在的文件 -> 逐行读取，跳过空行与 UTF-8 BOM
//   - 其余情况 -> 字面值
func ResolveCredentialValues(value string) []string {
	if value == "" {
		return []string{""}
	}

	candidate := value
	if strings.HasPrefix(candidate, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			candidate = filepath.Join(home, strings.TrimPrefix(candidate, "~"))
		}
	}

	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() {
		return []string{value}
	}

	raw, err := os.ReadFile(candidate)
	if err != nil {
		return []string{value}
	}

	credentials := make([]string, 0, 64)

	for _, line := range strings.Split(string(raw), "\n") {
		credential := strings.TrimRight(line, "\r")
		credential = strings.TrimPrefix(credential, "\ufeff")

		if credential != "" {
			credentials = append(credentials, credential)
		}
	}

	return credentials
}

// ResolveConnectionStrings 解析 RTSP 连接串（可来自文件），
// 并归一化成以 / 开头的路径。
func ResolveConnectionStrings(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	raw := ResolveCredentialValues(value)
	paths := make([]string, 0, len(raw))

	for _, candidate := range raw {
		paths = append(paths, NormalizeConnectionString(candidate))
	}

	return paths
}

// NormalizeConnectionString 把完整的 rtsp:// URL 或裸路径统一成路径。
func NormalizeConnectionString(value string) string {
	candidate := strings.TrimSpace(value)

	if strings.HasPrefix(strings.ToLower(candidate), "rtsp://") {
		candidate = rtsp.ParseURL(candidate).Path
	}

	if candidate == "" {
		candidate = "/"
	}

	if !strings.HasPrefix(candidate, "/") {
		candidate = "/" + candidate
	}

	return candidate
}

// NewFlagSet 构造一个静默的 FlagSet：错误信息由我们自己排版，
// 默认的 "flag provided but not defined" 前缀对使用者不友好。
func NewFlagSet(name string) *flag.FlagSet {
	flagSet := flag.NewFlagSet(name, flag.ContinueOnError)
	flagSet.SetOutput(os.Stdout)

	// flag 包在 -h 时会先调用自身 Usage 打一份 "Usage of xxx:" 再返回
	// ErrHelp；那份输出没有分组、没有中文，和本工具的帮助风格冲突。
	// 置空后统一由 printUsage 渲染。
	flagSet.Usage = func() {}

	return flagSet
}

// ParseFlagSet 解析参数并统一处理 -h/--help 与错误。
// 返回 done=true 表示调用方应直接返回（帮助已打印）。
func ParseFlagSet(flagSet *flag.FlagSet, arguments []string, usage string) (done bool, err error) {
	if err := flagSet.Parse(arguments); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(usage)
			return true, nil
		}

		return true, err
	}

	return false, nil
}

// printUsage 渲染用法文本。
//
// usage.go 里的文本只负责「内容」，列对齐与折行交给这里：
//   - 两列行（"  标签    描述"）按本段最长标签对齐；
//   - 窄屏（compact）改成「标签一行、描述缩进换行」；
//   - 中等宽度下描述超长时在描述列内折行，保持悬挂缩进。
func printUsage(usage string) {
	lines := strings.Split(strings.TrimSpace(usage), "\n")
	compact := utilities.SizeNow() == utilities.SizeCompact
	contentWidth := utilities.ContentWidth()

	for index := 0; index < len(lines); {
		label, description, ok := splitUsageItem(lines[index])

		if !ok {
			printUsageRawLine(lines[index])
			index++
			continue
		}

		type item struct{ label, description string }

		items := []item{{label: label, description: description}}
		index++

		for index < len(lines) {
			nextLabel, nextDescription, nextOk := splitUsageItem(lines[index])
			if !nextOk {
				break
			}

			items = append(items, item{label: nextLabel, description: nextDescription})
			index++
		}

		width := 0
		for _, entry := range items {
			if current := utilities.Width(entry.label); current > width {
				width = current
			}
		}

		for _, entry := range items {
			if compact {
				utilities.Printf("  %s\n", utilities.Green(entry.label))

				budget := contentWidth - 6
				for _, line := range utilities.Wrap(entry.description, budget) {
					utilities.Printf("      %s\n", utilities.Dim(line))
				}

				continue
			}

			padding := strings.Repeat(" ", width-utilities.Width(entry.label))
			budget := 0
			if contentWidth > 0 {
				budget = contentWidth - 2 - width - 2
			}

			if budget > 0 && utilities.Width(entry.description) > budget {
				utilities.Printf("  %s%s\n", utilities.Green(entry.label), padding)
				utilities.Printf("    %s\n", "")

				for _, line := range utilities.Wrap(entry.description, contentWidth-4) {
					utilities.Printf("    %s\n", utilities.Dim(line))
				}

				continue
			}

			utilities.Printf("  %s%s  %s\n",
				utilities.Green(entry.label), padding,
				utilities.Dim(entry.description))
		}
	}

	utilities.Println()
}

// splitUsageItem 把「  标签    描述」拆成两段；不匹配返回 ok=false。
//
// 判定条件刻意保守：必须以两个空格缩进，且标签与描述之间至少两个空格；
// 三个空格缩进视为续行。这样 "用法:"、"ONVIF"、"示例:" 这类整行内容
// 会原样透传，不会被误拆成两列。
func splitUsageItem(line string) (string, string, bool) {
	if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
		return "", "", false
	}

	body := strings.TrimPrefix(line, "  ")

	for offset := 1; offset < len(body)-1; offset++ {
		if body[offset] != ' ' || body[offset+1] != ' ' {
			continue
		}

		label := strings.TrimSpace(body[:offset])
		description := strings.TrimSpace(body[offset:])

		if label == "" || description == "" {
			continue
		}

		return label, description, true
	}

	return "", "", false
}

// printUsageRawLine 输出不需要对齐的单行内容。
func printUsageRawLine(line string) {
	switch {
	case line == "":
		utilities.Println()

	case strings.HasPrefix(line, "用法:"):
		utilities.Printf("%s%s\n", utilities.Bold("用法:"), strings.TrimPrefix(line, "用法:"))

	case !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t"):
		// 分组名：空行已由上一行的 "" 分支输出，这里不再补空行。
		utilities.Printf("%s\n", utilities.Cyan(line))

	default:
		utilities.Println(line)
	}
}

// SplitArguments 把原始参数拆成「开关」与「位置参数」两部分。
//
// 为什么需要它：Go 的 flag 包在遇到第一个非开关参数时就停止解析，
// 而现场习惯是 `pwncamera scan 192.168.1.10 --record auto`——目标在前、
// 开关在后。若不预先拆分，后面的开关会被当成位置参数静默忽略，
// 这类「命令看起来生效了但没生效」的失败比报错更危险。
//
// valueFlags 列出必须吃掉下一个 token 的开关名；带 "=" 的写法
// （--record=auto）不消耗额外 token。
func SplitArguments(arguments []string, valueFlags map[string]bool) ([]string, []string) {
	flags := make([]string, 0, len(arguments))
	positional := make([]string, 0, len(arguments))

	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]

		// 单独的 "-" 通常表示 stdin，按位置参数处理。
		if !strings.HasPrefix(argument, "-") || argument == "-" {
			positional = append(positional, argument)
			continue
		}

		flags = append(flags, argument)

		if strings.Contains(argument, "=") {
			continue
		}

		if valueFlags[argument] && index+1 < len(arguments) {
			index++
			flags = append(flags, arguments[index])
		}
	}

	return flags, positional
}

// PortList 把用户给的端口规格（"554"、"554,8554"、"1-1000"）
// 展开成端口切片，非法输入返回错误而不是静默忽略。
func PortList(spec string) ([]int, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, nil
	}

	ports := make([]int, 0, 8)
	seen := make(map[int]bool, 8)

	for _, chunk := range strings.Split(trimmed, ",") {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}

		if strings.Contains(chunk, "-") {
			bounds := strings.SplitN(chunk, "-", 2)
			lower, lowerError := ValidatePort(bounds[0])
			if lowerError != nil {
				return nil, lowerError
			}

			upper, upperError := ValidatePort(bounds[1])
			if upperError != nil {
				return nil, upperError
			}

			if upper < lower {
				return nil, fmt.Errorf("端口区间非法: %s", chunk)
			}

			for port := lower; port <= upper; port++ {
				if seen[port] {
					continue
				}
				seen[port] = true
				ports = append(ports, port)
			}

			continue
		}

		port, portError := ValidatePort(chunk)
		if portError != nil {
			return nil, portError
		}

		if seen[port] {
			continue
		}

		seen[port] = true
		ports = append(ports, port)
	}

	sortInts(ports)

	return ports, nil
}

// ParsePtzMove 解析 "DIRECTION,DURATION"，返回规范化方向与时长。
func ParsePtzMove(value string) (model.PtzMove, error) {
	move := model.PtzMove{}

	parts := strings.Split(value, ",")
	if len(parts) != 2 {
		return move, errors.New("PTZ 移动格式应为 方向,时长（如 right,2）")
	}

	direction := strings.ToLower(strings.TrimSpace(parts[0]))
	aliases := map[string]string{
		"l": "left", "r": "right", "u": "up", "d": "down",
		"left": "left", "right": "right", "up": "up", "down": "down",
	}

	normalized, ok := aliases[direction]
	if !ok {
		return move, errors.New("方向必须是 left/right/up/down 或 l/r/u/d")
	}

	duration, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return move, errors.New("时长必须是数字")
	}

	if duration <= 0 {
		return move, errors.New("时长必须大于 0")
	}

	move.Direction = normalized
	move.Duration = duration

	return move, nil
}

// PtzVelocity 把方向映射成归一化速度矢量。
// 0.5 是经验值：更快会在低端云台上有明显过冲。
func PtzVelocity(direction string) (float64, float64) {
	switch direction {
	case "left":
		return -0.5, 0
	case "right":
		return 0.5, 0
	case "up":
		return 0, 0.5
	case "down":
		return 0, -0.5
	default:
		return 0, 0
	}
}

// sortInts 是小规模切片的插入排序；端口表最多几十项，
// 引入 sort 包不值得，且插入排序在此规模下更快。
func sortInts(values []int) {
	for index := 1; index < len(values); index++ {
		for inner := index; inner > 0 && values[inner] < values[inner-1]; inner-- {
			values[inner], values[inner-1] = values[inner-1], values[inner]
		}
	}
}

// uniqueStrings 保序去重。
func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	output := make([]string, 0, len(values))

	for _, value := range values {
		if seen[value] {
			continue
		}

		seen[value] = true
		output = append(output, value)
	}

	return output
}

// defaultThreads 兜底并发数，同时防止用户传入 0 或负数。
func defaultThreads(value int) int {
	if value < 1 {
		return constants.DEFAULT_THREADS
	}

	return value
}

// applyRateLimitOptions 解析 --rate / --gentle / --lockout-limit，并归一化到 ScanOptions。
func applyRateLimitOptions(options *model.ScanOptions, rateSpec string, gentle bool, lockoutLimit int) error {
	if lockoutLimit < 0 {
		return errors.New("--lockout-limit 不能为负数（0 表示禁用自动熔断）")
	}

	rps, err := common.ParseRateSpec(rateSpec)
	if err != nil {
		return err
	}

	options.Gentle = gentle
	options.RateLimit = rps
	options.LockoutThreshold = lockoutLimit

	if gentle {
		options.Threads = 1
		if options.RateLimit == 0 || options.RateLimit > common.GentleRatePerSecond {
			options.RateLimit = common.GentleRatePerSecond
		}
		if options.LockoutThreshold == 0 {
			options.LockoutThreshold = common.DefaultLockoutThreshold
		}
	}

	common.SetGlobalRateLimit(options.RateLimit)
	return nil
}
