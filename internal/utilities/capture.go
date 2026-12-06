// capture.go 提供「把命令输出收集或实时流式转发」的能力，供 MCP 与移动端终端复用。
//
// MCP 的 stdio 通道只允许 JSON-RPC 报文，移动端终端需要把 CLI 输出实时渲染
// 到界面控件；而 pwncamera 的各个子命令面向人类排版输出到 stdout。这里在调用
// 期间临时把输出重定向到指定 writer，同时关闭颜色、动画与交互提示，调用结束后
// 还原 —— 既复用了全部现有实现，又不会污染协议流或终端动画。
package utilities

import (
	"bytes"
	"fmt"
	"io"
	"sync/atomic"
)

var (
	// capturedOutput 为真时：颜色关闭、动态行退化为纯文本、宽度视为未知。
	capturedOutput atomic.Bool
	// interactiveMode 为假时：Confirm 直接返回默认值，Select 报错。
	// MCP 服务器与移动端终端必须设置，否则会去读 stdin。
	interactiveMode atomic.Bool
	// autoConfirm 为真时：Confirm 一律返回 true（MCP 工具或移动端 --yes 显式确认）。
	autoConfirm atomic.Bool
)

func init() {
	interactiveMode.Store(true)
}

// CaptureOutput 执行 fn 并返回其写入 stdout 的全部文本。
//
// fn 返回错误时，已捕获的输出仍然返回（调用方通常把两者一起给模型看）。
func CaptureOutput(fn func() error) (string, error) {
	var buffer bytes.Buffer
	err := StreamOutput(&buffer, fn)

	return buffer.String(), err
}

// StreamOutput 执行 fn 并把输出实时写入 writer。
//
// 调用期间强制进入捕获模式（无 ANSI 颜色、无光标动画），fn 返回或 panic 后
// 自动清理未关闭的动态行并恢复原输出目标。
func StreamOutput(writer io.Writer, fn func() error) error {
	if writer == nil {
		writer = io.Discard
	}

	// 先结束可能存在的动态行，避免动画 goroutine 继续写。
	StopLive("")

	outputMu.Lock()
	previousWriter := liveWriter
	previousCaptured := capturedOutput.Swap(true)
	liveWriter = writer
	outputMu.Unlock()

	defer func() {
		StopLive("")

		outputMu.Lock()
		liveWriter = previousWriter
		capturedOutput.Store(previousCaptured)
		outputMu.Unlock()
	}()

	var err error

	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				err = fmt.Errorf("内部错误: %v", recovered)
			}
		}()

		err = fn()
	}()

	return err
}

// OutputCaptured 报告当前是否处于捕获模式。
func OutputCaptured() bool {
	return capturedOutput.Load()
}

// SetInteractive 切换交互模式。MCP 服务器启动时设为 false。
func SetInteractive(enabled bool) {
	interactiveMode.Store(enabled)
}

// Interactive 报告当前是否允许交互。
func Interactive() bool {
	return interactiveMode.Load()
}

// SetAutoConfirm 让 Confirm 无条件返回 true；用于 MCP 工具显式确认后的执行。
func SetAutoConfirm(enabled bool) {
	autoConfirm.Store(enabled)
}
