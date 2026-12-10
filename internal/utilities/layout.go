package utilities

import (
	"os"
	"strconv"
	"strings"
)

// 布局层：把「终端有多宽」与「文字怎么摆」从输出逻辑里抽出来。
//
// 为什么要单独一层：同一个二进制会被塞进 40 列的 Termux 竖屏、80 列的
// 经典终端、200 列的分屏 iTerm，也会被 `| tee` 到文件。硬编码缩进的
// 排版在窄屏上会折行错位，在管道里又会被无谓截断。这里统一给出：
//
//	ContentWidth()  真实可用列数（0 = 未知，通常是管道）
//	SizeNow()       三档断点：compact / normal / wide
//	Wrap/Ellipsis   按显示宽（CJK=2）折行与中间截断
//
// 约定：宽度未知时不做截断也不强制折行，保证重定向到文件的数据完整。

const (
	// sizeCompact 以下按单列排版：一行只放标签，值/描述换行。
	sizeCompact = 64
	// sizeWide 以上才启用最宽松的双列 + 完整 banner。
	sizeWide = 100
	// fallbackWidth 是「装饰性元素」（banner 副栏、分隔线）的默认预算。
	fallbackWidth = 80
	// minUsefulWidth 以下的 COLUMNS 视为无效输入（很多脚本乱设）。
	minUsefulWidth = 20
)

// Size 是排版断点。
type Size int

const (
	SizeCompact Size = iota
	SizeNormal
	SizeWide
)

// ContentWidth 返回真实可用列数：
//  1. COLUMNS 环境变量（最权威：用户/CI 显式指定，less 与重定向也生效）
//  2. 终端 ioctl 查询结果
//  3. 0 —— 未知，调用方不应截断
func ContentWidth() int {
	// 捕获模式没有「终端宽度」概念，返回 0 表示不截断、不折行。
	if OutputCaptured() {
		return 0
	}

	if raw := strings.TrimSpace(os.Getenv("COLUMNS")); raw != "" {
		if width, Err := strconv.Atoi(raw); Err == nil && width >= minUsefulWidth {
			return width
		}
	}

	return terminalWidth()
}

// LayoutWidth 返回排版预算：宽度未知时用 80 兜底。
// 只用于「装饰」（banner 对齐、分隔线长度），不要用它截断数据。
func LayoutWidth() int {
	if width := ContentWidth(); width > 0 {
		return width
	}

	return fallbackWidth
}

// SizeNow 返回当前断点。宽度未知时按 normal 处理：
// 既不激进折行，也不假设超宽屏。
func SizeNow() Size {
	width := ContentWidth()
	switch {
	case width <= 0:
		return SizeNormal
	case width < sizeCompact:
		return SizeCompact
	case width < sizeWide:
		return SizeNormal
	default:
		return SizeWide
	}
}

// Ellipsis 按显示宽从中间截断，形如 "rtsp://192.168…/live"。
//
// 为什么从中间截：URL、口令、路径的有效信息在两端，截尾会把路径丢掉，
// 截头会把 scheme/host 丢掉。中间省略能同时保住「这是什么」和「指向哪」。
func Ellipsis(text string, limit int) string {
	if limit <= 0 || Width(text) <= limit {
		return text
	}

	if limit <= 1 {
		return "…"
	}

	// 预留 1 列给省略号，剩下的左右各半。
	budget := limit - 1
	headBudget := budget / 2
	tailBudget := budget - headBudget

	head := takeWidth(text, headBudget)
	tail := takeTailWidth(text, tailBudget)

	return head + "…" + tail
}

// PadRight 用空格补齐到给定显示宽；已超宽时原样返回。
func PadRight(text string, width int) string {
	padding := width - Width(text)
	if padding <= 0 {
		return text
	}

	return text + strings.Repeat(" ", padding)
}

// PadLeft 左补空格，用于右对齐的状态列。
func PadLeft(text string, width int) string {
	padding := width - Width(text)
	if padding <= 0 {
		return text
	}

	return strings.Repeat(" ", padding) + text
}

// Wrap 按显示宽折行，返回每行内容（不含缩进）。
//
// 规则：
//   - 优先在空格处断行；
//   - 单个词超过 limit 时按显示宽硬切（长 URL 的典型情况）；
//   - 保留原有换行。
func Wrap(text string, limit int) []string {
	if limit <= 0 {
		return []string{text}
	}

	lines := make([]string, 0, 2)

	for _, paragraph := range strings.Split(text, "\n") {
		current := strings.Builder{}

		flush := func() {
			if current.Len() > 0 {
				lines = append(lines, current.String())
				current.Reset()
			}
		}

		for _, word := range strings.Fields(paragraph) {
			wordWidth := Width(word)

			if wordWidth > limit {
				flush()
				lines = append(lines, hardWrap(word, limit)...)
				continue
			}

			if current.Len() == 0 {
				current.WriteString(word)
				continue
			}

			if Width(current.String())+1+wordWidth > limit {
				flush()
				current.WriteString(word)
				continue
			}

			current.WriteString(" ")
			current.WriteString(word)
		}

		flush()

		if strings.TrimSpace(paragraph) == "" {
			lines = append(lines, "")
		}
	}

	return lines
}

// Indent 给多行文本统一加前缀，用于折行后的悬挂缩进。
func Indent(lines []string, prefix string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			out = append(out, line)
			continue
		}

		out = append(out, prefix+line)
	}

	return out
}

// takeWidth 从头取不超过 limit 显示宽的文本。
func takeWidth(text string, limit int) string {
	width := 0
	end := 0

	for index, char := range text {
		charWidth := runeWidth(char)
		if width+charWidth > limit {
			return text[:index]
		}

		width += charWidth
		end = index + len(string(char))
	}

	return text[:end]
}

// takeTailWidth 从尾取不超过 limit 显示宽的文本。
func takeTailWidth(text string, limit int) string {
	runes := []rune(text)
	width := 0
	start := len(runes)

	for index := len(runes) - 1; index >= 0; index-- {
		charWidth := runeWidth(runes[index])
		if width+charWidth > limit {
			break
		}

		width += charWidth
		start = index
	}

	return string(runes[start:])
}

// hardWrap 把超长单词按显示宽切开，避免窄屏上撑破布局。
func hardWrap(word string, limit int) []string {
	lines := make([]string, 0, 2)
	current := make([]rune, 0, limit)
	width := 0

	for _, char := range word {
		charWidth := runeWidth(char)
		if width+charWidth > limit && len(current) > 0 {
			lines = append(lines, string(current))
			current = current[:0]
			width = 0
		}

		current = append(current, char)
		width += charWidth
	}

	if len(current) > 0 {
		lines = append(lines, string(current))
	}

	return lines
}
