// log.go 实现 MCP 服务端的事件日志格式。
//
// 目标形态（与运维侧既有的 MCP 日志管道保持一致，便于多服务混流检索）：
//
//	15:04:05.123 pid:20329 [opencode      ] RPC <-   id=2 method=tools/list 19 tools (12.3 KB) [0.7ms]
//	15:04:05.124 pid:20329 [opencode      ] RPC ERR  id=3 method=resources/templates/list code=-32601 ... [0.0ms]
//
// 一行固定四段：时间戳（毫秒） · pid · [通道] · 事件 · 详情。
//   - 时间戳精确到毫秒，客户端与服务端日志按时间对齐时不会丢序；
//   - pid 让「一个客户端拉起多个服务进程」的日志仍能分辨来源；
//   - 通道在 initialize 之前是 stdio，握手后换成客户端名；
//   - 事件固定 8 列宽，`grep "RPC ERR"` 能直接捞出所有失败应答。
//
// 所有输出只写 stderr：stdout 是 JSON-RPC 通道，多一个字节就会破坏握手。
package mcp

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// 日志事件标签。宽度固定，方便按列扫描。
const (
	logStart    = "START"   // 进程启动：版本、传输、工具规模、边界
	logInit     = "INIT"    // initialize 握手：客户端、协议版本
	logNotify   = "NOTIFY"  // 客户端通知（initialized / cancelled）
	logInbound  = "RPC ->"  // 入站请求（默认只记 tools/call，-v 全记）
	logResponse = "RPC <-"  // 成功应答
	logError    = "RPC ERR" // 错误应答
	logWarn     = "WARN"    // 协议层拒绝（坏报文、超长帧等）
	logDebug    = "DEBUG"   // -v：报文原文、工具输出预览（已脱敏）
	logExit     = "EXIT"    // 进程退出：原因、报文数、错误数、总耗时
)

const (
	logTimeLayout = "15:04:05.000"
	// logChannelWidth / logEventWidth 是 [通道] 与事件两个定宽列。
	// 客户端名常带版本后缀（opencode、claude-desktop），14 列足够，
	// 更长的名字按 rune 截断，避免把后面的字段挤歪。
	logChannelWidth = 14
	logEventWidth   = 8
	// logStdioChannel 是握手前的通道名：此时还不知道对面是谁。
	logStdioChannel = "stdio"
)

// eventLog 把事件行串行写到 stderr。
//
// 服务端是单 goroutine 顺序处理报文的，但工具内部可能起并发日志，
// 因此仍然加锁，保证一行不会被另一行从中间劈开。
type eventLog struct {
	mu      sync.Mutex
	out     io.Writer
	pid     int
	channel string
	started time.Time
}

// newEventLog 创建事件日志；out 为 nil 时整体静默（测试里常见）。
func newEventLog(out io.Writer, channel string) *eventLog {
	if channel == "" {
		channel = logStdioChannel
	}

	return &eventLog{
		out:     out,
		pid:     os.Getpid(),
		channel: channel,
		started: time.Now(),
	}
}

// setChannel 在 initialize 之后把通道切换成客户端名。
func (l *eventLog) setChannel(name string) {
	name = sanitizeLogChannel(name)
	if name == "" {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.channel = name
}

// emit 写一行事件日志。
func (l *eventLog) emit(event string, format string, args ...any) {
	if l == nil || l.out == nil {
		return
	}

	message := fmt.Sprintf(format, args...)

	l.mu.Lock()
	defer l.mu.Unlock()

	channel := l.channel
	if channel == "" {
		channel = logStdioChannel
	}

	fmt.Fprintf(l.out, "%s pid:%d [%-*s] %-*s %s\n",
		time.Now().Format(logTimeLayout),
		l.pid,
		logChannelWidth, channel,
		logEventWidth, event,
		message)
}

// elapse 返回进程启动至今的耗时，供 EXIT 行使用。
func (l *eventLog) elapse() time.Duration {
	if l == nil {
		return 0
	}

	return time.Since(l.started)
}

// sanitizeLogChannel 把客户端名收拾成适合放进 [ ] 的短标签：
// 去掉控制字符与方括号，按 rune 截断到定宽列。
func sanitizeLogChannel(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}

	builder := strings.Builder{}

	for _, char := range name {
		switch {
		case char == '[' || char == ']':
			builder.WriteRune('_')
		case char < 0x20:
			continue
		default:
			builder.WriteRune(char)
		}

		if builder.Len() >= logChannelWidth {
			break
		}
	}

	trimmed := builder.String()
	if runes := []rune(trimmed); len(runes) > logChannelWidth {
		trimmed = string(runes[:logChannelWidth])
	}

	return strings.TrimSpace(trimmed)
}

// logValue 渲染结构化字段值：普通标识符原样输出，含空格或引号时加引号，
// 让 `scope=none` 与 `scope="192.168.1.0/24, !10.0.0.0/8"` 都保持可解析。
func logValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "none"
	}

	if strings.ContainsAny(value, " \t\"'") {
		return fmt.Sprintf("%q", value)
	}

	return value
}

// logSize 把字节数渲染成日志里的可读体积（B / KB / MB）。
// 整数值不加小数位（512 KB 而不是 512.0 KB）。
func logSize(bytes int) string {
	switch {
	case bytes < 1024:
		return fmt.Sprintf("%d B", bytes)
	case bytes < 1<<20:
		return formatSizeUnit(float64(bytes)/1024, "KB")
	default:
		return formatSizeUnit(float64(bytes)/(1<<20), "MB")
	}
}

// formatSizeUnit 整数结果省略小数位，其余保留一位。
func formatSizeUnit(value float64, unit string) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%.0f %s", value, unit)
	}

	return fmt.Sprintf("%.1f %s", value, unit)
}

// logDuration 把耗时渲染成毫秒优先的定宽形态：
// 亚秒带一位小数（0.0ms / 17.4ms），一分钟内用秒（1.25s），更长用分。
func logDuration(elapsed time.Duration) string {
	switch {
	case elapsed < time.Second:
		return fmt.Sprintf("%.1fms", float64(elapsed)/float64(time.Millisecond))
	case elapsed < time.Minute:
		return fmt.Sprintf("%.2fs", elapsed.Seconds())
	default:
		return fmt.Sprintf("%.1fm", elapsed.Minutes())
	}
}

// logDurationBracket 是日志行尾的 [耗时] 形态。
func logDurationBracket(elapsed time.Duration) string {
	return "[" + logDuration(elapsed) + "]"
}
