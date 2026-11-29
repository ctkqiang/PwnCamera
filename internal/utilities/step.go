package utilities

import (
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// 步骤追踪器，给「一次运行到底做了什么」一个稳定的骨架。
//
// 输出形如：
//
//	[*] 4/11  RTSP 凭据爆破        1080 组合 · 8 并发
//	[+] 4/11  RTSP 凭据爆破        admin:admin @ /live  (312ms)
//
// 设计要点：
//   - 计数器 n/total 让用户随时知道「还剩几步」，比一串无编号日志更容易判断进度；
//   - 标题列对齐，纵向扫读时状态与结果分列清楚；
//   - 结果行带耗时：判断「慢在探测还是慢在爆破」只差这一列；
//   - 窄屏（compact）自动把明细折到下一行，不撑破布局。
//
// 所有方法都容忍 nil 接收者，调用点不必层层判空。

// Step 是一次编号步骤。
type Step struct {
	Index int
	Total int
	Title string

	started  time.Time
	finished bool

	// titleWidth 是本步骤排版时标题列的目标宽度。
	titleWidth int
	// detailIndent 是明细换行时的缩进。
	detailIndent int
}

// StepStart 打印步骤起始行并返回句柄。
// detail 为补充信息（规模、范围等），可以为空。
func StepStart(index int, total int, title string, detail string) *Step {
	step := &Step{
		Index:   index,
		Total:   total,
		Title:   title,
		started: time.Now(),
	}

	counter := step.counter()
	budget := ContentWidth()

	// 标题列宽：默认 26 列；窄屏时按「计数 + 标题」能放下为准压缩。
	step.titleWidth = 26
	if budget > 0 {
		available := budget - Width(counter) - 2
		if available < step.titleWidth {
			step.titleWidth = available
		}
	}

	if step.titleWidth < 10 {
		step.titleWidth = 10
	}

	// 明细换行统一缩进 4 格：不论是 40 列还是 200 列，
	// 「骨架行」与「补充说明」的层级关系都一致。
	step.detailIndent = 4

	step.print(prefixInfo, constants.ColorBlue, step.Title, detail)

	return step
}

// Done 标记成功并输出结果行与耗时。
func (s *Step) Done(detail string) {
	if s == nil || s.finished {
		return
	}

	s.finished = true
	s.print(prefixSuccess, constants.ColorGreen, s.Title, withElapsed(detail, time.Since(s.started)))
}

// Fail 标记失败。
func (s *Step) Fail(detail string) {
	if s == nil || s.finished {
		return
	}

	s.finished = true
	s.print(prefixError, constants.ColorRed, s.Title, withElapsed(detail, time.Since(s.started)))
}

// Skip 标记跳过（用户要求或前置条件不满足）。
func (s *Step) Skip(detail string) {
	if s == nil || s.finished {
		return
	}

	s.finished = true
	s.print(prefixSkip, constants.ColorDim, s.Title, detail)
}

// Warn 输出警告但保持步骤未结束：用于「继续执行但有风险」的情况。
func (s *Step) Warn(detail string) {
	if s == nil {
		return
	}

	s.print(prefixWarn, constants.ColorYellow, s.Title, detail)
}

// Note 输出解释性说明，仅 verbose 模式可见。
func (s *Step) Note(format string, args ...any) {
	if s == nil {
		return
	}

	Note(format, args...)
}

// Elapsed 返回步骤已耗时。
func (s *Step) Elapsed() time.Duration {
	if s == nil {
		return 0
	}

	return time.Since(s.started)
}

// counter 返回 "n/total" 文本。序号左补空格，保证 1/10 与 10/10
// 占同一宽度，标题列不会在最后一步跳一格。
func (s *Step) counter() string {
	if s.Total <= 0 {
		return "·"
	}

	width := len(fmt.Sprintf("%d", s.Total))

	return fmt.Sprintf("%*d/%d", width, s.Index, s.Total)
}

// print 是步骤行的实际排版：计数 + 标题 + 明细，超宽则明细换行缩进。
func (s *Step) print(prefix string, color string, title string, detail string) {
	counter := s.counter()
	label := PadRight(title, s.titleWidth)

	// 标题本身超过预算时截断，保证起始行不折行。
	if budget := ContentWidth(); budget > 0 {
		label = PadRight(Ellipsis(strings.TrimRight(label, " "), s.titleWidth), s.titleWidth)
	}

	if detail == "" {
		// 无明细时去掉补齐用的尾随空格，避免日志里出现不可见空白。
		emitPrefixed(prefix, color, strings.TrimRight(counter+" "+label, " "))
		return
	}

	budget := ContentWidth()
	line := counter + " " + label + " " + detail
	if budget > 0 && Width(line) > budget {
		emitPrefixed(prefix, color, strings.TrimRight(counter+" "+label, " "))
		indent := strings.Repeat(" ", s.detailIndent)

		// 明细折行：40 列终端里宁可多两行，也不要出现「…probe」这种
		// 看不懂的截断。超长单词由 Wrap 硬切兜底。
		lines := []string{detail}
		if budget > 0 {
			lines = Wrap(detail, budget-s.detailIndent)
			lines = mergeElapsedLine(lines, budget-s.detailIndent)
		}

		for _, line := range lines {
			emitPrefixed(prefixSpace(prefix), constants.ColorDim, indent+line)
		}
		return
	}

	emitPrefixed(prefix, color, line)
}

// emitPrefixed 输出「带颜色的前缀 + 正文」。
// 前缀着色、正文原色；无颜色时退化为纯文本。
func emitPrefixed(prefix string, color string, message string) {
	if !ColorEnabled() {
		fmt.Printf("%s %s\n", prefix, message)
		return
	}

	fmt.Printf("%s%s%s %s\n", color, prefix, "\033[0m", message)
}

// prefixSpace 生成明细行的占位前缀，宽度与前缀一致，保持对齐。
func prefixSpace(prefix string) string {
	return strings.Repeat(" ", Width(prefix))
}

// mergeElapsedLine 把被折到单独一行的耗时 "(12ms)" 拉回上一行。
//
// 折行算的是纯文本宽度，耗时后缀恰好常在边界上被切走；单独一行的
// "(1ms)" 既浪费一行也难读，能塞回去就塞回去。
func mergeElapsedLine(lines []string, limit int) []string {
	if len(lines) < 2 {
		return lines
	}

	last := lines[len(lines)-1]
	previous := lines[len(lines)-2]

	if !strings.HasPrefix(last, "(") || !strings.HasSuffix(last, ")") {
		return lines
	}

	if Width(previous)+1+Width(last) > limit {
		return lines
	}

	merged := append([]string{}, lines[:len(lines)-2]...)
	merged = append(merged, previous+" "+last)

	return merged
}

// withElapsed 把耗时接到明细后面。
func withElapsed(detail string, elapsed time.Duration) string {
	stamp := "(" + FormatDuration(elapsed) + ")"

	if strings.TrimSpace(detail) == "" {
		return stamp
	}

	return detail + "  " + stamp
}

// FormatDuration 输出人类可读的耗时：ms / s / m s。
func FormatDuration(elapsed time.Duration) string {
	switch {
	case elapsed < time.Millisecond:
		return fmt.Sprintf("%dµs", elapsed.Microseconds())
	case elapsed < time.Second:
		return fmt.Sprintf("%dms", elapsed.Milliseconds())
	case elapsed < time.Minute:
		return fmt.Sprintf("%.1fs", elapsed.Seconds())
	default:
		minutes := int(elapsed.Minutes())
		seconds := int(elapsed.Seconds()) % 60
		return fmt.Sprintf("%dm%02ds", minutes, seconds)
	}
}
