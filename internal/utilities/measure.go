package utilities

// 度量导出。functions 包需要与表格渲染完全一致的宽度算法与终端宽度，
// 否则 help 的对齐会和 Block/Table 的输出错位。把它们包成导出函数，
// 而不是让调用方各写一份 CJK 宽度表。

// Width 返回字符串的显示宽度（CJK/全角 = 2 列，组合符 = 0 列）。
func Width(text string) int {
	return cellWidth(text)
}

// TerminalWidth 返回终端列数；非 TTY 或查询失败返回 0（调用方应回落到固定宽度）。
func TerminalWidth() int {
	return terminalWidth()
}

// TerminalIsTTY 报告 stdout 是否为交互终端。
func TerminalIsTTY() bool {
	return stdoutIsTerminal()
}
