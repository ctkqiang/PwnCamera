package utilities

import (
	"fmt"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// 输出原语。所有子命令共用这一层，保证「标题/键值/表格/规则线」的
// 视觉语言一致：标题青色、标签暗灰、值正文色、分隔线暗灰。
//
// 设计约束：
//   - 始终按显示宽对齐（CJK 占 2 列），中英混排不会错位；
//   - 非 TTY（管道/重定向）自动去色，落盘内容保持纯文本；
//   - 不做整屏重绘，只逐行输出，日志可被 tee 完整捕获。

const placeholder = "—"

// 表格列定义；Color 为 nil 表示不着色。
type tableColumn[T any] struct {
	Header   string
	Value    func(T) string
	Color    func(string) string
	Priority int
	Shrink   bool
}

// Heading 输出小节标题：左侧竖条 + 标题 + 暗灰说明。
//
// 用「│ 标题 ────── 说明」这一种形态覆盖所有小节，比混用空行、
// 加粗、全大写更耐看，也让长输出的滚动定位更容易。
func Heading(title string, note string) {
	fmt.Println()

	if !ColorEnabled() {
		if note != "" {
			fmt.Printf("-- %s -- %s\n", title, note)
			return
		}

		fmt.Printf("-- %s --\n", title)
		return
	}

	bar := constants.ColorCyan + "│" + constants.ColorReset
	label := constants.ColorBold + title + constants.ColorReset

	if note == "" {
		fmt.Printf("%s %s\n", bar, label)
		return
	}

	fmt.Printf("%s %s %s%s%s\n", bar, label, constants.ColorDim, note, constants.ColorReset)
}

// Rule 输出一条暗灰横向分隔线，宽度跟随终端（未知时用 60）。
func Rule() {
	width := terminalWidth()
	if width <= 0 {
		width = 60
	}

	if width > 76 {
		width = 76
	}

	line := strings.Repeat("─", width)

	if !ColorEnabled() {
		fmt.Println(line)
		return
	}

	fmt.Printf("%s%s%s\n", constants.ColorDim, line, constants.ColorReset)
}

// KeyValue 是键值块的一行。
type KeyValue struct {
	Key   string
	Value string
}

// Block 输出对齐的「标签 : 值」块。
//
// 对齐而不是逐行自由排版：一次 10 项的枚举结果里，冒号能对齐才能
// 让人一眼扫完；标签宽度取本块最大值，块内自洽、跨块不强求。
func Block(pairs []KeyValue, indent int) {
	if len(pairs) == 0 {
		return
	}

	prefix := strings.Repeat(" ", indent)

	labelWidth := 0
	for _, pair := range pairs {
		if width := cellWidth(pair.Key); width > labelWidth {
			labelWidth = width
		}
	}

	for _, pair := range pairs {
		value := pair.Value
		if value == "" {
			value = placeholder
		}

		padding := strings.Repeat(" ", labelWidth-cellWidth(pair.Key))

		if !ColorEnabled() {
			fmt.Printf("%s%s%s : %s\n", prefix, pair.Key, padding, value)
			continue
		}

		fmt.Printf("%s%s%s%s%s : %s\n",
			prefix,
			constants.ColorDim, pair.Key, padding, constants.ColorReset,
			value,
		)
	}
}

// KeyValues 是 Block 的语义化别名（不带缩进），供简单场景使用。
func KeyValues(pairs []KeyValue) {
	Block(pairs, 2)
}

// Table 输出带标题的表格，列宽按内容自适应、终端过窄时按优先级裁剪。
//
// headers/rows 都是纯字符串，避免让调用方为了打一张表去定义类型；
// 需要着色时用 ColoredTable，按行给每列一个着色函数。
func Table(title string, headers []string, rows [][]string) {
	items := make([]tableRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, tableRow{Cells: row})
	}

	columns := make([]tableColumn[tableRow], len(headers))
	for index, header := range headers {
		columnIndex := index
		columns[index] = tableColumn[tableRow]{
			Header: header,
			Value:  func(row tableRow) string { return row.cell(columnIndex) },
		}
	}

	if title != "" {
		Heading(title, "")
	}

	renderTable("", columns, items)
}

// ColoredTable 与 Table 相同，但每列可指定着色函数（nil 表示不着色）。
func ColoredTable(title string, headers []string, colorizers []func(string) string, rows [][]string) {
	items := make([]tableRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, tableRow{Cells: row})
	}

	columns := make([]tableColumn[tableRow], len(headers))
	for index, header := range headers {
		columnIndex := index

		var color func(string) string
		if index < len(colorizers) {
			color = colorizers[index]
		}

		columns[index] = tableColumn[tableRow]{
			Header: header,
			Value:  func(row tableRow) string { return row.cell(columnIndex) },
			Color:  color,
		}
	}

	if title != "" {
		Heading(title, "")
	}

	renderTable("", columns, items)
}

// tableRow 让任意字符串行都能走通用表格渲染。
type tableRow struct {
	Cells []string
}

func (r tableRow) cell(index int) string {
	if index >= len(r.Cells) {
		return ""
	}

	return r.Cells[index]
}

// renderTable 输出等宽表格；标题为空时省略标题行。
func renderTable[T any](title string, columns []tableColumn[T], items []T) {
	if len(items) == 0 {
		fmt.Println("  (无数据)")
		return
	}

	rows := make([][]string, 0, len(items))
	for _, item := range items {
		cells := make([]string, len(columns))
		for index, column := range columns {
			value := column.Value(item)
			if value == "" {
				value = placeholder
			}

			cells[index] = value
		}

		rows = append(rows, cells)
	}

	keep := fitColumns(columns, rows, terminalWidth())

	headers := make([]string, len(keep))
	widths := make([]int, len(keep))
	for position, index := range keep {
		headers[position] = columns[index].Header
		widths[position] = cellWidth(columns[index].Header)
	}

	shown := make([][]string, 0, len(rows))
	rowColors := make([][]string, 0, len(rows))

	for _, row := range rows {
		cells := make([]string, len(keep))
		colors := make([]string, len(keep))

		for position, index := range keep {
			cells[position] = row[index]

			if width := cellWidth(cells[position]); width > widths[position] {
				widths[position] = width
			}

			if columns[index].Color != nil {
				colors[position] = columns[index].Color(cells[position])
			}
		}

		shown = append(shown, cells)
		rowColors = append(rowColors, colors)
	}

	if title != "" {
		fmt.Println()
		if ColorEnabled() {
			fmt.Printf("%s%s%s\n", constants.ColorCyan, title, constants.ColorReset)
		} else {
			fmt.Println(title)
		}
	}

	// 表头 + 下划线：这两行是「表格」与「段落」的视觉分界。
	if ColorEnabled() {
		fmt.Printf("%s%s%s\n", constants.ColorDim, formatRow(headers, widths, nil), constants.ColorReset)
		fmt.Printf("%s%s%s\n", constants.ColorDim, strings.Repeat("─", tableWidth(widths)), constants.ColorReset)
	} else {
		fmt.Println(formatRow(headers, widths, nil))
		fmt.Println(strings.Repeat("-", tableWidth(widths)))
	}

	for index, row := range shown {
		fmt.Println(formatRow(row, widths, rowColors[index]))
	}
}

// fitColumns 在终端过窄时按优先级丢列；宽度未知（0）时不裁剪，
// 保证重定向到文件的数据完整。
func fitColumns[T any](columns []tableColumn[T], rows [][]string, available int) []int {
	keep := make([]int, len(columns))
	for index := range columns {
		keep[index] = index
	}

	if available <= 0 {
		return keep
	}

	for {
		widths := columnWidths(keep, columns, rows)
		if tableWidth(widths) <= available || len(keep) <= 1 {
			return keep
		}

		dropAt := -1
		dropPriority := 0

		for position, index := range keep {
			priority := columns[index].Priority
			if priority == 0 {
				continue
			}

			if dropAt == -1 || priority > dropPriority {
				dropAt = position
				dropPriority = priority
			}
		}

		if dropAt == -1 {
			return keep
		}

		keep = append(keep[:dropAt], keep[dropAt+1:]...)
	}
}

func columnWidths[T any](keep []int, columns []tableColumn[T], rows [][]string) []int {
	widths := make([]int, len(keep))
	for position, index := range keep {
		widths[position] = cellWidth(columns[index].Header)

		for _, row := range rows {
			if width := cellWidth(row[index]); width > widths[position] {
				widths[position] = width
			}
		}
	}

	return widths
}

func formatRow(cells []string, widths []int, colors []string) string {
	parts := make([]string, len(cells))

	for index, cell := range cells {
		padding := widths[index] - cellWidth(cell)
		if padding < 0 {
			padding = 0
		}

		text := cell + strings.Repeat(" ", padding)
		if colors != nil && colors[index] != "" {
			text = colors[index]
		}

		parts[index] = text
	}

	return strings.Join(parts, "  ")
}

func tableWidth(widths []int) int {
	total := 0
	for index, width := range widths {
		if index > 0 {
			total += 2
		}

		total += width
	}

	return total
}

// cellWidth 计算显示宽度：CJK 与全角字符占 2 列，其余按 1 列。
func cellWidth(text string) int {
	width := 0
	for _, char := range text {
		width += runeWidth(char)
	}

	return width
}

func runeWidth(char rune) int {
	if char == 0 {
		return 0
	}

	if isZeroWidth(char) {
		return 0
	}

	if isWideRune(char) {
		return 2
	}

	return 1
}

// isZeroWidth 覆盖组合符、格式字符与变体选择符。
func isZeroWidth(char rune) bool {
	switch {
	case char >= 0x0300 && char <= 0x036F, // 组合附加符号
		char >= 0x200B && char <= 0x200F, // 零宽空格、方向标记
		char >= 0xFE00 && char <= 0xFE0F, // 变体选择符
		char >= 0xFE20 && char <= 0xFE2F: // 组合半标记
		return true
	}

	return false
}

// isWideRune 覆盖 East Asian Wide/Fullwidth 的主要区段。
func isWideRune(char rune) bool {
	switch {
	case char >= 0x1100 && char <= 0x115F, // 韩文字母
		char >= 0x2E80 && char <= 0x303E, // CJK 部首与标点
		char >= 0x3041 && char <= 0x33FF, // 假名、CJK 兼容
		char >= 0x3400 && char <= 0x4DBF, // CJK 扩展 A
		char >= 0x4E00 && char <= 0x9FFF, // CJK 统一表意
		char >= 0xA000 && char <= 0xA4CF, // 彝文
		char >= 0xAC00 && char <= 0xD7A3, // 韩文音节
		char >= 0xF900 && char <= 0xFAFF, // CJK 兼容表意
		char >= 0xFE30 && char <= 0xFE6F, // CJK 兼容形式
		char >= 0xFF00 && char <= 0xFF60, // 全角 ASCII
		char >= 0xFFE0 && char <= 0xFFE6,
		char >= 0x1F300 && char <= 0x1F64F, // 表情符号
		char >= 0x1F900 && char <= 0x1F9FF,
		char >= 0x20000 && char <= 0x3FFFD: // CJK 扩展 B+
		return true
	}

	return false
}
