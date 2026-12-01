package utilities

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// 动态行（spinner / 进度）引擎。
//
// 目标是 Ubuntu 的 apt / pip 那种手感：一行原地转圈，随时更新，
// 不刷屏；打印普通日志时先擦掉动态行、打完再接着转。
//
// 两条降级路径：
//   - 非 TTY（管道 / CI / 输出重定向）不做动画，改为每 5 秒打一行心跳，
//     避免 \r 与光标控制字符污染日志；
//   - 宽度未知时不截断文本（多出来的部分交给终端换行）。
//
// 并发模型：所有状态由 live.mu 保护；动画 goroutine 只在持锁时渲染，
// 日志输出通过 pause/resume 与动画互斥，保证两者不会写串。

var (
	liveWriter        io.Writer = os.Stdout
	liveTerminalCheck           = stdoutIsTerminal
	liveFrameInterval           = 90 * time.Millisecond
	livePlainInterval           = 5 * time.Second
)

// liveSpinnerFrames 用纯 ASCII：CJK 宽度设置不同的终端也不会因宽字符抖动。
var liveSpinnerFrames = []string{"|", "/", "-", "\\"}

type liveSession struct {
	mu       sync.Mutex
	active   bool
	animated bool
	paused   bool

	text    string
	frame   int
	started time.Time

	stopCh chan struct{}
	doneCh chan struct{}

	lastPlain time.Time
}

var live = &liveSession{}

// StartLive 开始一行动态状态；重复调用等同于更新文本。
func StartLive(text string) {
	outputMu.Lock()
	defer outputMu.Unlock()

	live.mu.Lock()
	defer live.mu.Unlock()

	live.startLocked(text)
}

func (s *liveSession) startLocked(text string) {
	if s.active {
		s.text = text
		s.renderLocked()

		return
	}

	s.active = true
	s.animated = liveTerminalCheck() && !OutputCaptured()
	s.text = text
	s.frame = 0
	s.started = time.Now()
	s.paused = false
	s.lastPlain = time.Now()
	s.stopCh = make(chan struct{})
	s.doneCh = make(chan struct{})

	if !s.animated {
		// 非 TTY：先给一行起始信息，之后按间隔心跳。
		s.writePlainLocked(text)
		return
	}

	// 隐藏光标，避免动画时闪烁；StopLive 负责恢复。
	fmt.Fprint(liveWriter, "\x1b[?25l")
	s.renderLocked()

	go s.animate(s.stopCh, s.doneCh)
}

// animate 按固定节奏推进帧。只负责「到点重绘」，具体排版在 renderLocked。
func (s *liveSession) animate(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	ticker := time.NewTicker(liveFrameInterval)
	defer ticker.Stop()
	defer close(doneCh)

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.active && s.animated && !s.paused {
				s.frame++
				s.renderLocked()
			}
			s.mu.Unlock()
		}
	}
}

// UpdateLive 更新动态行文本；非 TTY 下按 livePlainInterval 限流成心跳行。
func UpdateLive(text string) {
	outputMu.Lock()
	defer outputMu.Unlock()

	live.mu.Lock()
	defer live.mu.Unlock()

	if !live.active {
		return
	}

	live.text = text

	if live.animated {
		live.renderLocked()
		return
	}

	if time.Since(live.lastPlain) >= livePlainInterval {
		live.lastPlain = time.Now()
		live.writePlainLocked(text)
	}
}

// StopLive 停止动态行并恢复光标；final 非空时在收尾后打一行普通日志。
func StopLive(final string) {
	outputMu.Lock()

	live.mu.Lock()

	if !live.active {
		live.mu.Unlock()
		outputMu.Unlock()

		if final != "" {
			Info("%s", final)
		}

		return
	}

	live.active = false
	animated := live.animated

	if animated {
		close(live.stopCh)
	}

	live.mu.Unlock()

	if animated {
		// 等动画 goroutine 退出，确保之后不会再有渲染写进来。
		<-live.doneCh

		live.mu.Lock()
		fmt.Fprint(liveWriter, "\r\x1b[2K\x1b[?25h")
		live.mu.Unlock()
	}

	outputMu.Unlock()

	if final != "" {
		Info("%s", final)
	}
}

// LiveActive 报告当前是否有动态行。
func LiveActive() bool {
	live.mu.Lock()
	defer live.mu.Unlock()

	return live.active
}

// pauseForOutput 在打印普通日志前擦掉动态行并暂停动画。
func pauseForOutput() {
	live.mu.Lock()
	defer live.mu.Unlock()

	if !live.active || !live.animated || live.paused {
		return
	}

	live.paused = true
	fmt.Fprint(liveWriter, "\r\x1b[2K")
}

// resumeAfterOutput 在普通日志打完后恢复动画。
func resumeAfterOutput() {
	live.mu.Lock()
	defer live.mu.Unlock()

	if !live.active || !live.animated || !live.paused {
		return
	}

	live.paused = false
	live.renderLocked()
}

// renderLocked 重绘整行；调用方必须持锁。
func (s *liveSession) renderLocked() {
	if !s.active || !s.animated {
		return
	}

	frame := liveSpinnerFrames[s.frame%len(liveSpinnerFrames)]
	message := s.text

	// 预留帧、空格与行首控制字符的宽度，超出部分截断，避免折行破坏动画。
	if width := ContentWidth(); width > 4 {
		message = Ellipsis(message, width-2)
	}

	if ColorEnabled() {
		fmt.Fprintf(liveWriter, "\r\x1b[2K%s%s%s %s",
			// 帧用青色，文本保持正文色。
			"\x1b[36m", frame, "\x1b[0m", message)
		return
	}

	fmt.Fprintf(liveWriter, "\r\x1b[2K%s %s", frame, message)
}

// writePlainLocked 在非 TTY 下输出一行心跳。
func (s *liveSession) writePlainLocked(text string) {
	fmt.Fprintf(liveWriter, "%s %s\n", prefixInfo, text)
}

// ---------------------------------------------------------------- 进度语义

// SetProgressStart 记录本轮进度起点，用于计算速率与 ETA。
func SetProgressStart() {
	outputMu.Lock()
	defer outputMu.Unlock()

	live.mu.Lock()
	defer live.mu.Unlock()

	live.started = time.Now()
}

// StartProgress 开始一行可原地刷新的进度。
func StartProgress(message string) {
	StartLive(message)
}

// UpdateProgress 刷新进度行：百分比、计数、速率与 ETA + 自定义消息。
func UpdateProgress(completed int, total int, message string) {
	live.mu.Lock()
	started := live.started
	live.mu.Unlock()

	UpdateLive(buildProgressText(completed, total, message, started))
}

// StopProgress 结束进度行，保证后续日志从新行开始。
func StopProgress() {
	StopLive("")
}

// buildProgressText 组装进度行文本；纯函数，便于单测。
//
// 形如：[ 42%] 210/500 · 12.4/s · eta 23s · 尝试 rtsp://…
// total<=0 时只显示消息（例如录像过程的「写到多少 MB」）。
func buildProgressText(completed int, total int, message string, started time.Time) string {
	if total <= 0 {
		return message
	}

	if completed < 0 {
		completed = 0
	}

	if completed > total {
		completed = total
	}

	percent := completed * 100 / total

	parts := []string{
		fmt.Sprintf("[%3d%%]", percent),
		fmt.Sprintf("%d/%d", completed, total),
	}

	if !started.IsZero() && completed > 0 {
		elapsed := time.Since(started)
		if elapsed > 0 {
			rate := float64(completed) / elapsed.Seconds()
			parts = append(parts, fmt.Sprintf("%.1f/s", rate))

			if total > completed && rate > 0 {
				remaining := time.Duration(float64(total-completed)/rate) * time.Second
				parts = append(parts, "eta "+FormatDuration(remaining))
			}
		}
	}

	line := strings.Join(parts, " · ")

	if strings.TrimSpace(message) != "" {
		line += " · " + message
	}

	return line
}
