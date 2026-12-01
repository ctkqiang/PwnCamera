package utilities

import (
	"os"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// 颜色开关。统一在这里判定，避免每个输出函数各查一次环境变量：
//   - NO_COLOR（任意非空值）=> 关闭，符合 no-color.org 约定；
//   - stdout 不是终端（管道/重定向/CI）=> 关闭，落盘内容不带转义序列。
//
// 注意这里只判断「能不能上色」，不判断「要不要打 banner」——两者
// 的语义不同（banner 还取决于是否交互场景），调用方各自决策。
func ColorEnabled() bool {
	// 捕获输出（MCP / 测试）时绝不上色，避免 ANSI 混进 JSON 文本。
	if OutputCaptured() {
		return false
	}

	// NO_COLOR 是最强的显式关闭（no-color.org 约定）。
	if os.Getenv("NO_COLOR") != "" {
		return false
	}

	// FORCE_COLOR / CLICOLOR_FORCE 用于「管道里也要颜色」的场景，
	// 例如 `pwncamera help | less -R`，或 CI 里截屏留档。
	if os.Getenv("FORCE_COLOR") != "" || os.Getenv("CLICOLOR_FORCE") != "" {
		return true
	}

	return stdoutIsTerminal()
}

// InteractiveOutput 判断是否值得输出装饰性内容（banner、规则线）。
//
// 与 ColorEnabled 的区别：NO_COLOR 只要求「不上色」，并不等于「不要
// banner」。交互终端上即便关掉颜色也应打印纯文本 banner；只有输出被
// 重定向到管道/文件时才整段省略，保持机器可读输出干净。
func InteractiveOutput() bool {
	if os.Getenv("FORCE_COLOR") != "" || os.Getenv("CLICOLOR_FORCE") != "" {
		return true
	}

	return stdoutIsTerminal()
}

// Paint 给文本上色；colors 关闭时原样返回。
//
// 统一入口的价值：调用方不再手写 "\033[36m"+text+"\033[0m"，
// 也就不会在 NO_COLOR 场景漏掉转义序列（这类泄漏会污染日志与管道输出）。
func Paint(text string, color string) string {
	if !ColorEnabled() || color == "" {
		return text
	}

	return color + text + constants.ColorReset
}

// 语义化着色快捷方式。
func Dim(text string) string     { return Paint(text, constants.ColorDim) }
func Bold(text string) string    { return Paint(text, constants.ColorBold) }
func Green(text string) string   { return Paint(text, constants.ColorGreen) }
func Cyan(text string) string    { return Paint(text, constants.ColorCyan) }
func Yellow(text string) string  { return Paint(text, constants.ColorYellow) }
func Red(text string) string     { return Paint(text, constants.ColorRed) }
func Magenta(text string) string { return Paint(text, constants.ColorMagenta) }
