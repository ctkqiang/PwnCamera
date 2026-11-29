package utilities

import (
	"fmt"
	"strings"
	"sync"
)

// 进度行。不依赖第三方库，用 \r + 清行实现原地刷新。
// 非 TTY（管道/重定向）退化为不输出，以免日志里出现成千上万行
// 回车覆盖的垃圾。

var progressState struct {
	sync.Mutex
	active  bool
	lastLen int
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

// UpdateProgress 刷新进度行，形如 [ 42%] [ 21/50] 消息。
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

	// 用 \033[2K 清整行：消息长度会变，仅靠空格覆盖会留残影。
	line := fmt.Sprintf("\033[2K\r[%3d%%] [%d/%d] %s", percent, completed, total, message)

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
