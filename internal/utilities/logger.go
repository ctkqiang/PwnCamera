package utilities

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// 日志层。面向「渗透测试现场」排版，刻意贴近 metasploit / nmap 的读法：
//
//	[*] 4/11  RTSP 凭据爆破        1080 组合 · 8 并发
//	[+] 4/11  RTSP 认证成功        admin:admin @ /live  (312ms)
//	[!] 7/11  通道枚举不可靠        目标忽略通道号
//	[-] 2/11  ONVIF 不可用         无响应端口
//	[.]       原因：端口表优先事实标准 80/443，其余按知识库顺序   ← 仅 verbose
//
// 与旧格式相比的三处变化：
//   - 去掉每行时间戳（会话总时长与单步耗时更有用，行首时间戳是噪声）；
//   - 前缀收敛为单字符符号，扫读时一眼分得出「成功/失败/警告」；
//   - 支持 verbose：把「为什么这么做」讲出来，但默认不刷屏。
//
// 所有输出仍然遵循 NO_COLOR / 非 TTY 去色，管道里得到纯文本。

const (
	prefixInfo    = "[*]"
	prefixSuccess = "[+]"
	prefixWarn    = "[!]"
	prefixError   = "[-]"
	prefixDebug   = "[>]"
	prefixNote    = "[.]"
	prefixSkip    = "[~]"
)

var (
	logOnce    sync.Once
	logLevel   = slog.LevelInfo
	verboseMu  sync.RWMutex
	verboseSet bool
)

// Init 记录最低级别。当前实现里 Info/Success/Warn/Error 恒输出，
// 只有 Debug/Verbose/Note 受 verbose 控制——现场更需要「说了什么」，
// 而不是可配置的级别阈值。保留 slog.Level 入参是为了未来接入文件日志。
func Init(minLevel slog.Level) {
	logOnce.Do(func() {
		logLevel = minLevel
	})

	if logLevel <= slog.LevelDebug-4 {
		SetVerbose(true)
	}
}

// SetVerbose 打开/关闭解释性输出（[.] 行与 [>] 调试行）。
func SetVerbose(enabled bool) {
	verboseMu.Lock()
	defer verboseMu.Unlock()

	verboseSet = enabled
}

// VerboseEnabled 报告是否处于 verbose 模式：
// 显式开关优先，其次读 PWNCAMERA_VERBOSE 环境变量（脚本里免传参）。
func VerboseEnabled() bool {
	verboseMu.RLock()
	defer verboseMu.RUnlock()

	if verboseSet {
		return true
	}

	value := strings.ToLower(strings.TrimSpace(os.Getenv("PWNCAMERA_VERBOSE")))
	return value == "1" || value == "true" || value == "yes" || value == "on"
}

func Info(format string, args ...any)    { emit(prefixInfo, constants.ColorBlue, format, args...) }
func Info2(format string, args ...any)   { emit(prefixInfo, constants.ColorDim, format, args...) }
func Success(format string, args ...any) { emit(prefixSuccess, constants.ColorGreen, format, args...) }
func Warn(format string, args ...any)    { emit(prefixWarn, constants.ColorYellow, format, args...) }
func Error(format string, args ...any)   { emit(prefixError, constants.ColorRed, format, args...) }

func Debug(format string, args ...any) {
	if !VerboseEnabled() {
		return
	}

	emit(prefixDebug, constants.ColorMagenta, format, args...)
}

func Verbose(format string, args ...any) {
	emit(prefixDebug, constants.ColorGray, format, args...)
}

// Note 输出解释性说明，仅 verbose 模式可见。
// 用于回答「工具为什么选这条路」：端口顺序、凭据来源、路径来源等。
func Note(format string, args ...any) {
	if !VerboseEnabled() {
		return
	}

	emit(prefixNote, constants.ColorDim, format, args...)
}

// Fatal 输出错误并退出。
func Fatal(format string, args ...any) {
	Error(format, args...)
	os.Exit(1)
}

// emit 是所有级别的唯一写出口：负责去色、按宽度截断、加前缀。
//
// 不用 slog：这里要的是「终端里好看、管道里干净」的行式输出，
// 结构化字段与级别过滤对现场排查没有增益。
func emit(prefix string, color string, format string, args ...any) {
	message := fmt.Sprintf(format, args...)

	// 行内换行统一补缩进，保证多行消息的第二行不会顶到最左边。
	message = strings.ReplaceAll(message, "\n", "\n    ")

	// 有动态行时先擦掉再打印、打完再恢复，避免日志与 spinner 写串。
	pauseForOutput()
	defer resumeAfterOutput()

	// 统一走 liveWriter：生产环境就是 os.Stdout，测试里可替换成 buffer。
	if !ColorEnabled() {
		fmt.Fprintf(liveWriter, "%s %s\n", prefix, message)
		return
	}

	// 前缀按语义着色，正文用原色：前缀要跳出来，正文要好读。
	fmt.Fprintf(liveWriter, "%s%s%s %s\n", color, prefix, constants.ColorReset, message)
}
