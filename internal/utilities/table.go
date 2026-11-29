package utilities

import (
	"fmt"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// 输出原语：标题 / 分隔线 / 键值块 / 表格。
//
// 三种宽度形态都要能看：
//
//	wide   (>=100) 双列 + 完整边框
//	normal (64..99) 双列，列按优先级裁剪
//	compact(<64)   单列堆叠：标签一行、值换行缩进
//
// 所有排版只依赖 ContentWidth()（COLUMNS 或终端宽度）；宽度未知时
// （管道/重定向）不裁剪、不折行，保证落盘数据完整。

// 表格列定义；Color 为 nil 表示不着色。
type tableColumn[T any] struct {
	Header   string
	Value    func(T) string
	Color    func(string) string
	Priority int
	Shrink   bool
}

// Heading 输出小节标题：左侧竖条 + 标题 + 暗灰说明。
func Heading(title string, note string) {
	fmt.Println()

	bar := Paint("│", constants.ColorCyan)
	label := Bold(title)

	// 窄屏时说明另起一行，避免标题被挤压。
	if note != "" && SizeNow() == SizeCompact {
		fmt.Printf("%s %s\n", bar, label)
		fmt.Printf("  %s\n", Dim(note))
		return
	}

	if note == "" {
		fmt.Printf("%s %s\n", bar, label)
		return
	}

	fmt.Printf("%s %s %s\n", bar, label, Dim(note))
}

// Rule 输出一条暗灰分隔线，宽度随终端收缩（20..100）。
func Rule() {
	width := LayoutWidth()
	if width > 100 {
		width = 100
	}
	if width < 20 {
		width = 20
	}

	fmt.Println(Dim(strings.Repeat("─", width)))
}

// KeyValue 是键值块的一行。
type KeyValue struct {
	Key   string
	Value string
}

// Block 输出「标签 : 值」块。
//
// wide/normal：冒号对齐成两列，值过长时在值列内折行（悬挂缩进）；
// compact：标签一行、值缩进换行，避免标签与值互相挤压。
func Block(pairs []KeyValue, indent int) {
	if len(pairs) == 0 {
		return
	}

	prefix := strings.Repeat(" ", indent)

	labelWidth := 0
	for _, pair := range pairs {
		if width := Width(pair.Key); width > labelWidth {
			labelWidth = width
		}
	}

	contentWidth := ContentWidth()
	compact := SizeNow() == SizeCompact

	for _, pair := range pairs {
		value := pair.Value
		if value == "" {
			value = "—"
		}

		if compact {
			fmt.Printf("%s%s\n", prefix, Dim(pair.Key))
			fmt.Printf("%s  %s\n", prefix, value)

			continue
		}

		padding := strings.Repeat(" ", labelWidth-Width(pair.Key))

		valueBudget := 0
		if contentWidth > 0 {
			valueBudget = contentWidth - indent - labelWidth - 3
		}

		// 值太长：首行与标签同排，续行缩进到值列，保持「块」的视觉整体。
		if valueBudget > 0 && Width(value) > valueBudget {
			lines := Wrap(value, valueBudget)

			fmt.Printf("%s%s%s%s : %s\n",
				prefix, Dim(pair.Key), padding, "", lines[0])

			valueIndent := prefix + strings.Repeat(" ", labelWidth+3)
			for _, line := range lines[1:] {
				fmt.Printf("%s%s\n", valueIndent, line)
			}

			continue
		}

		fmt.Printf("%s%s%s : %s\n", prefix, Dim(pair.Key), padding, value)
	}
}

// KeyValues 是 Block 的语义化别名（不带缩进）。
func KeyValues(pairs []KeyValue) {
	Block(pairs, 2)
}

// Table 输出带标题的表格。
func Table(title string, headers []string, rows [][]string) {
	renderStringTable(title, headers, rows, nil)
}

// ColoredTable 与 Table 相同，但每列可指定着色函数（nil 表示不着色）。
func ColoredTable(title string, headers []string, colorizers []func(string) string, rows [][]string) {
	renderStringTable(title, headers, rows, colorizers)
}

// renderStringTable 是表格入口：宽度不够时退化为堆叠布局。
func renderStringTable(title string, headers []string, rows [][]string, colorizers []func(string) string) {
	if title != "" {
		Heading(title, "")
	}

	if len(rows) == 0 {
		fmt.Println("  " + Dim("(无数据)"))
		return
	}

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

	contentWidth := ContentWidth()

	// 窄屏直接堆叠；宽屏先尝试按优先级丢列，仍放不下再堆叠。
	if contentWidth > 0 {
		if SizeNow() == SizeCompact {
			renderStacked(headers, rows)
			return
		}

		natural := naturalWidth(columns, items)
		if natural > contentWidth {
			keep := fitColumns(columns, rowsFor(columns, items), contentWidth)
			if tableWidth(columnWidthsOf(columns, items, keep)) > contentWidth {
				renderStacked(headers, rows)
				return
			}

			renderTable("", columns, items)
			return
		}
	}

	renderTable("", columns, items)
}

// rowsFor 把 items 摊平成字符串行，供 fitColumns 计算宽度。
func rowsFor[T any](columns []tableColumn[T], items []T) [][]string {
	rows := make([][]string, 0, len(items))

	for _, item := range items {
		cells := make([]string, len(columns))
		for index, column := range columns {
			cells[index] = column.Value(item)
		}

		rows = append(rows, cells)
	}

	return rows
}

// naturalWidth 返回表格在「不裁剪」时的总宽。
func naturalWidth[T any](columns []tableColumn[T], items []T) int {
	widths := make([]int, len(columns))

	for index, column := range columns {
		widths[index] = Width(column.Header)
	}

	for _, item := range items {
		for index, column := range columns {
			if width := Width(column.Value(item)); width > widths[index] {
				widths[index] = width
			}
		}
	}

	return tableWidth(widths)
}

// columnWidthsOf 返回指定列的宽度（用于判断裁剪后是否真的放得下）。
func columnWidthsOf[T any](columns []tableColumn[T], items []T, keep []int) []int {
	widths := make([]int, len(keep))

	for position, index := range keep {
		widths[position] = Width(columns[index].Header)

		for _, item := range items {
			if width := Width(columns[index].Value(item)); width > widths[position] {
				widths[position] = width
			}
		}
	}

	return widths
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

// renderStacked 是窄屏布局：每个主键一行，其余列键值对缩进列出。
//
// 它的可读性依赖「第一列是主体」这个约定（主机、通道、厂商名），
// 与 Table 的调用方保持一致。
func renderStacked(headers []string, rows [][]string) {
	for index, row := range rows {
		if index > 0 {
			fmt.Println()
		}

		if len(row) == 0 {
			continue
		}

		fmt.Printf("  %s\n", Bold(row[0]))

		for column := 1; column < len(row) && column < len(headers); column++ {
			value := row[column]
			if value == "" {
				value = "—"
			}

			fmt.Printf("    %s %s\n", Dim(headers[column]+":"), value)
		}
	}
}

// renderTable 输出等宽表格；标题为空时省略标题行。
func renderTable[T any](title string, columns []tableColumn[T], items []T) {
	if len(items) == 0 {
		fmt.Println("  " + Dim("(无数据)"))
		return
	}

	rows := make([][]string, 0, len(items))
	for _, item := range items {
		cells := make([]string, len(columns))
		for index, column := range columns {
			value := column.Value(item)
			if value == "" {
				value = "—"
			}

			cells[index] = value
		}

		rows = append(rows, cells)
	}

	keep := fitColumns(columns, rows, ContentWidth())

	headers := make([]string, len(keep))
	widths := make([]int, len(keep))
	for position, index := range keep {
		headers[position] = columns[index].Header
		widths[position] = Width(columns[index].Header)
	}

	shown := make([][]string, 0, len(rows))
	rowColors := make([][]string, 0, len(rows))

	for _, row := range rows {
		cells := make([]string, len(keep))
		colors := make([]string, len(keep))

		for position, index := range keep {
			cells[position] = row[index]

			if width := Width(cells[position]); width > widths[position] {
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
		Heading(title, "")
	}

	fmt.Println(Dim(formatRow(headers, widths, nil)))
	fmt.Println(Dim(strings.Repeat("─", tableWidth(widths))))

	for index, row := range shown {
		fmt.Println(formatRow(row, widths, rowColors[index]))
	}
}

// fitColumns 在宽度不够时按优先级丢列；宽度未知（0）时不裁剪。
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
		widths[position] = Width(columns[index].Header)

		for _, row := range rows {
			if width := Width(row[index]); width > widths[position] {
				widths[position] = width
			}
		}
	}

	return widths
}

func formatRow(cells []string, widths []int, colors []string) string {
	parts := make([]string, len(cells))

	for index, cell := range cells {
		padding := widths[index] - Width(cell)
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
	case char >= 0x0300 && char <= 0x036F,
		char >= 0x200B && char <= 0x200F,
		char >= 0xFE00 && char <= 0xFE0F,
		char >= 0xFE20 && char <= 0xFE2F:
		return true
	}

	return false
}

// isWideRune 覆盖 East Asian Wide/Fullwidth 的主要区段。
func isWideRune(char rune) bool {
	switch {
	case char >= 0x1100 && char <= 0x115F,
		char >= 0x2E80 && char <= 0x303E,
		char >= 0x3041 && char <= 0x33FF,
		char >= 0x3400 && char <= 0x4DBF,
		char >= 0x4E00 && char <= 0x9FFF,
		char >= 0xA000 && char <= 0xA4CF,
		char >= 0xAC00 && char <= 0xD7A3,
		char >= 0xF900 && char <= 0xFAFF,
		char >= 0xFE30 && char <= 0xFE6F,
		char >= 0xFF00 && char <= 0xFF60,
		char >= 0xFFE0 && char <= 0xFFE6,
		char >= 0x1F300 && char <= 0x1F64F,
		char >= 0x1F900 && char <= 0x1F9FF,
		char >= 0x20000 && char <= 0x3FFFD:
		return true
	}

	return false
}
