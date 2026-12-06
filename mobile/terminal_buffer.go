// terminal_buffer.go 维护终端输出缓冲、ANSI 清洗与按语义着色的 RichText 分段。
package main

import (
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const defaultMaxTerminalLines = 1500

type terminalLineKind int

const (
	linePlain terminalLineKind = iota
	lineCommand
	lineSuccess
	lineError
	lineWarn
	lineInfo
	lineDebug
	lineHeading
)

type terminalLine struct {
	kind terminalLineKind
	text string
}

// terminalBuffer 是线程安全的终端行缓冲，超出上限时自动裁掉最旧的历史行。
type terminalBuffer struct {
	mu       sync.Mutex
	maxLines int
	lines    []terminalLine
	partial  string
}

func newTerminalBuffer(maxLines int) *terminalBuffer {
	if maxLines <= 0 {
		maxLines = defaultMaxTerminalLines
	}

	return &terminalBuffer{
		maxLines: maxLines,
		lines:    make([]terminalLine, 0, 128),
	}
}

// appendLine 追加一行显式分类的终端文本（允许含换行，会自动拆分）。
func (b *terminalBuffer) appendLine(kind terminalLineKind, text string) {
	cleaned := strings.ReplaceAll(stripANSI(text), "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.partial != "" {
		b.pushLocked(classifyTerminalLine(b.partial), b.partial)
		b.partial = ""
	}

	for _, part := range strings.Split(cleaned, "\n") {
		b.pushLocked(kind, part)
	}
}

// appendRaw 追加原始流式字节块，按换行切分并自动识别日志前缀级别。
func (b *terminalBuffer) appendRaw(chunk string) {
	if chunk == "" {
		return
	}

	cleaned := strings.ReplaceAll(stripANSI(chunk), "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")

	b.mu.Lock()
	defer b.mu.Unlock()

	combined := b.partial + cleaned
	parts := strings.Split(combined, "\n")
	b.partial = parts[len(parts)-1]

	for _, line := range parts[:len(parts)-1] {
		b.pushLocked(classifyTerminalLine(line), line)
	}
}

// flushPartial 将未以换行结尾的残留文本落成完整行。
func (b *terminalBuffer) flushPartial() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.partial == "" {
		return
	}

	b.pushLocked(classifyTerminalLine(b.partial), b.partial)
	b.partial = ""
}

// clear 清空终端缓冲。
func (b *terminalBuffer) clear() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.lines = b.lines[:0]
	b.partial = ""
}

// lineCount 返回当前缓冲中的行数（含未换行尾部）。
func (b *terminalBuffer) lineCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	count := len(b.lines)
	if b.partial != "" {
		count++
	}

	return count
}

// plainText 导出纯文本副本，供复制到剪贴板。
func (b *terminalBuffer) plainText() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	parts := make([]string, 0, len(b.lines)+1)
	for _, entry := range b.lines {
		parts = append(parts, entry.text)
	}

	if b.partial != "" {
		parts = append(parts, b.partial)
	}

	return strings.Join(parts, "\n")
}

// segments 生成 RichText 分段；相邻同色行会合并为一个分段，减少大表格输出时的控件数。
func (b *terminalBuffer) segments() []widget.RichTextSegment {
	b.mu.Lock()
	defer b.mu.Unlock()

	total := len(b.lines)
	if b.partial != "" {
		total++
	}

	if total == 0 {
		return nil
	}

	all := make([]terminalLine, 0, total)
	all = append(all, b.lines...)
	if b.partial != "" {
		all = append(all, terminalLine{
			kind: classifyTerminalLine(b.partial),
			text: b.partial,
		})
	}

	result := make([]widget.RichTextSegment, 0, len(all))
	var builder strings.Builder
	currentKind := all[0].kind

	flush := func() {
		if builder.Len() == 0 {
			return
		}

		result = append(result, &widget.TextSegment{
			Style: styleForLineKind(currentKind),
			Text:  builder.String(),
		})
		builder.Reset()
	}

	for index, entry := range all {
		if index > 0 && entry.kind != currentKind {
			flush()
			currentKind = entry.kind
		}

		if builder.Len() > 0 {
			builder.WriteByte('\n')
		}

		// 空行写一个空格占位，避免 RichText 把纯空文本段折叠掉。
		if entry.text == "" {
			builder.WriteByte(' ')
		} else {
			builder.WriteString(entry.text)
		}
	}

	flush()

	return result
}

func (b *terminalBuffer) pushLocked(kind terminalLineKind, text string) {
	b.lines = append(b.lines, terminalLine{kind: kind, text: text})

	if len(b.lines) > b.maxLines {
		excess := len(b.lines) - b.maxLines
		copy(b.lines, b.lines[excess:])
		b.lines = b.lines[:b.maxLines]
	}
}

// styleForLineKind 把语义行类别映射为等宽字体样式与主题色名。
func styleForLineKind(kind terminalLineKind) widget.RichTextStyle {
	style := widget.RichTextStyle{
		ColorName: theme.ColorNameForeground,
		TextStyle: fyne.TextStyle{Monospace: true},
	}

	switch kind {
	case lineCommand:
		style.ColorName = theme.ColorNameHyperlink
	case lineSuccess:
		style.ColorName = theme.ColorNameSuccess
	case lineError:
		style.ColorName = theme.ColorNameError
	case lineWarn:
		style.ColorName = theme.ColorNameWarning
	case lineInfo:
		style.ColorName = theme.ColorNamePrimary
	case lineDebug:
		style.ColorName = theme.ColorNamePlaceHolder
	case lineHeading:
		style.ColorName = theme.ColorNameHyperlink
	}

	return style
}

// classifyTerminalLine 按 PwnCamera CLI 日志前缀识别输出语义。
func classifyTerminalLine(line string) terminalLineKind {
	trimmed := strings.TrimSpace(line)
	switch {
	case trimmed == "":
		return linePlain
	case strings.HasPrefix(trimmed, "$ "):
		return lineCommand
	case strings.HasPrefix(trimmed, "[+]"):
		return lineSuccess
	case strings.HasPrefix(trimmed, "[-]"),
		strings.HasPrefix(trimmed, "错误:"),
		strings.HasPrefix(trimmed, "执行错误:"),
		strings.HasPrefix(strings.ToLower(trimmed), "error:"):
		return lineError
	case strings.HasPrefix(trimmed, "[!]"):
		return lineWarn
	case strings.HasPrefix(trimmed, "[*]"):
		return lineInfo
	case strings.HasPrefix(trimmed, "[>]"),
		strings.HasPrefix(trimmed, "[.]"),
		strings.HasPrefix(trimmed, "[~]"):
		return lineDebug
	case strings.HasPrefix(trimmed, "──"),
		strings.HasPrefix(trimmed, "==="):
		return lineHeading
	default:
		return linePlain
	}
}

// stripANSI 移除残留的 ANSI CSI / OSC 转义序列，防止控制字符污染终端控件。
func stripANSI(text string) string {
	if !strings.ContainsRune(text, '\x1b') {
		return text
	}

	var builder strings.Builder
	builder.Grow(len(text))

	runes := []rune(text)
	for index := 0; index < len(runes); index++ {
		if runes[index] != '\x1b' {
			builder.WriteRune(runes[index])
			continue
		}

		if index+1 >= len(runes) {
			break
		}

		next := runes[index+1]
		if next == '[' {
			index += 2
			for index < len(runes) && (runes[index] < '@' || runes[index] > '~') {
				index++
			}
			continue
		}

		if next == ']' {
			index += 2
			for index < len(runes) && runes[index] != '\x07' {
				if runes[index] == '\x1b' && index+1 < len(runes) && runes[index+1] == '\\' {
					index++
					break
				}
				index++
			}
			continue
		}

		index++
	}

	return builder.String()
}

// terminalStreamWriter 把 io.Writer 写入实时转发给 terminalBuffer 并触发界面刷新回调。
type terminalStreamWriter struct {
	buffer   *terminalBuffer
	onChange func()
}

func (w *terminalStreamWriter) Write(payload []byte) (int, error) {
	if len(payload) == 0 {
		return 0, nil
	}

	w.buffer.appendRaw(string(payload))
	if w.onChange != nil {
		w.onChange()
	}

	return len(payload), nil
}
