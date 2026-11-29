package utilities

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// 日志层沿用 wifisec 的 slog + 着色输出：安全工具的输出经常被人
// tail/重定向，统一走一个写出口才能在管道场景把 ANSI 关掉。

var (
	logger *slog.Logger
	once   sync.Once
	level  *slog.LevelVar
)

type ColoredHandler struct {
	slog.Handler
	writer io.Writer
}

func Init(minLevel slog.Level) {
	once.Do(func() {
		level = &slog.LevelVar{}
		level.Set(minLevel)

		opts := &slog.HandlerOptions{
			Level: level,
			ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
				if a.Key == slog.TimeKey {
					return slog.String("time", a.Value.Time().Format("15:04:05.000"))
				}

				return a
			},
		}

		handler := NewColoredHandler(os.Stdout, opts)
		logger = slog.New(handler)
	})
}

func getLogger() *slog.Logger {
	if logger == nil {
		Init(constants.LevelVerbose)
	}

	return logger
}

func Verbose(format string, args ...any) {
	logMsg(constants.LevelVerbose, "[详细]", constants.ColorGray, format, args...)
}

func Debug(format string, args ...any) {
	logMsg(constants.LevelDebug, "[调试]", constants.ColorWhite, format, args...)
}

func Info(format string, args ...any) {
	logMsg(constants.LevelInfo, "[信息]", constants.ColorBlue, format, args...)
}

func Warn(format string, args ...any) {
	logMsg(constants.LevelWarn, "[警告]", constants.ColorYellow, format, args...)
}

// Info2 是次级信息：比 Info 更弱化，用于「已写入缓存」这类
// 不需要注意力的确认行，用暗灰与 Info 区分主次。
func Info2(format string, args ...any) {
	logMsg(constants.LevelInfo, "[信息]", constants.ColorGray, format, args...)
}

func Success(format string, args ...any) {
	logMsg(constants.LevelInfo, "[成功]", constants.ColorGreen, format, args...)
}

func Error(format string, args ...any) {
	logMsg(constants.LevelError, "[错误]", constants.ColorRed, format, args...)
}

func Fatal(format string, args ...any) {
	logMsg(constants.LevelError, "[致命]", constants.ColorMagenta, format, args...)
	os.Exit(1)
}

// logMsg 是所有级别的唯一写出口。colorEnabled 在非 TTY 场景被置 false，
// 保证 grep/tee 落盘的内容里不残留转义序列。
func logMsg(lvl slog.Level, levelStr string, color string, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	l := getLogger()

	if !l.Enabled(context.Background(), lvl) {
		return
	}

	timestamp := time.Now().Format("15:04:05.000")

	if !ColorEnabled() {
		fmt.Printf("%s %s %s\n", timestamp, levelStr, msg)
		return
	}

	fmt.Printf(
		"%s %s %s%s%s\n",
		timestamp,
		color+levelStr+constants.ColorReset,
		color,
		msg,
		constants.ColorReset,
	)
}

func NewColoredHandler(w io.Writer, opts *slog.HandlerOptions) *ColoredHandler {
	return &ColoredHandler{
		Handler: slog.NewTextHandler(w, opts),
		writer:  w,
	}
}
