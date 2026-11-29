package utilities

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// 进度行。不依赖第三方库，用 \r + 清行实现原地刷新。
// 非 TTY（管道/重定向）退化为不输出，以免日志里出现成千上万行
// 回车覆盖的垃圾。

var progressState struct {
	sync.Mutex
	active  bool
	lastLen int
	started time.Time
}

// SetProgressStart 记录本轮进度起点，用于计算速率与 ETA。
func SetProgressStart() {
	progressState.Lock()
	defer progressState.Unlock()

	progressState.started = time.Now()
}

// titleBudget 返回进度行里留给「消息」的列数。
func titleBudget(rate string) int {
	width := ContentWidth()
	if width <= 0 {
		return 0
	}

	reserved := len("[ 100%] [1000/1000]") + len(rate) + 2

	budget := width - reserved
	if budget < 8 {
		return 8
	}

	return budget
}

// StartProgress 开始一行可原地刷新的进度。
func StartProgress(message string) {
	if !ColorEnabled() || !stdoutIsTerminal() {
		return
	}

	progressState.Lock()
	defer progressState.Unlock()

	progressState.active = true
	progressState.lastLen = 0
	fmt.Printf("\r%s", message)
}

// UpdateProgress 刷新进度行，形如 [ 42%] [ 21/50] 3.2/s eta 9s 消息。
//
// 速率与 ETA 只在有 start 时间时计算；调用方用 SetProgressStart 标记
// 本轮开始，便于「1080 个组合要跑多久」这种问题的即时回答。
func UpdateProgress(completed int, total int, message string) {
	progressState.Lock()
	defer progressState.Unlock()

	if !progressState.active {
		return
	}

	if total < 0 {
		total = 0
	}

	completed = clamp(completed, 0, total)

	percent := 0
	if total > 0 {
		percent = completed * 100 / total
	}

	rate := ""
	if !progressState.started.IsZero() && completed > 0 {
		elapsed := time.Since(progressState.started)
		if elapsed > 0 {
			perSecond := float64(completed) / elapsed.Seconds()
			rate = fmt.Sprintf(" %.1f/s", perSecond)

			if total > completed && perSecond > 0 {
				remaining := time.Duration(float64(total-completed)/perSecond) * time.Second
				rate += " eta " + FormatDuration(remaining)
			}
		}
	}

	// 窄屏下截断消息，避免进度行折行把光标搞乱。
	messageBudget := titleBudget(rate)
	if messageBudget > 0 {
		message = Ellipsis(message, messageBudget)
	}

	// 用 \033[2K 清整行：消息长度会变，仅靠空格覆盖会留残影。
	line := fmt.Sprintf("\033[2K\r[%3d%%] [%d/%d]%s %s", percent, completed, total, rate, message)

	padding := progressState.lastLen - len(line)
	if padding > 0 {
		line += strings.Repeat(" ", padding)
	}

	progressState.lastLen = len(line)
	fmt.Print(line)
}

// StopProgress 结束进度行并换行，保证后续日志从新行开始。
func StopProgress() {
	progressState.Lock()
	defer progressState.Unlock()

	if !progressState.active {
		return
	}

	progressState.active = false
	fmt.Print("\033[2K\r")
}

func clamp(value int, lower int, upper int) int {
	if value < lower {
		return lower
	}
	if value > upper {
		return upper
	}

	return value
}
