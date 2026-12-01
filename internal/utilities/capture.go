// capture.go 提供「把命令输出收集成字符串」的能力，供 MCP 服务器使用。
//
// MCP 的 stdio 通道只允许 JSON-RPC 报文；而 pwncamera 的各个子命令是
// 面向人类排版输出到 stdout 的。这里在调用期间临时把输出写进内存缓冲，
// 同时关闭颜色、动画与交互提示，调用结束后还原，再把文本塞回 MCP 的
// content[].text —— 既复用了全部现有实现，又不会污染协议流。
package utilities

import (
	"bytes"
	"fmt"
	"sync/atomic"
)

var (
	// capturedOutput 为真时：颜色关闭、动态行退化为纯文本、宽度视为未知。
	capturedOutput atomic.Bool
	// interactiveMode 为假时：Confirm 直接返回默认值，Select 报错。
	// MCP 服务器必须设置，否则会去读 stdin（那正是协议通道）。
	interactiveMode atomic.Bool
	// autoConfirm 为真时：Confirm 一律返回 true（MCP 工具显式 confirm=true）。
	autoConfirm atomic.Bool
)

func init() {
	interactiveMode.Store(true)
}

// CaptureOutput 执行 fn 并返回其写入 stdout 的全部文本。
//
// fn 返回错误时，已捕获的输出仍然返回（调用方通常把两者一起给模型看）。
func CaptureOutput(fn func() error) (string, error) {
	// 先结束可能存在的动态行，避免动画 goroutine 继续写。
	StopLive("")

	outputMu.Lock()
	previous := liveWriter
	var buffer bytes.Buffer
	liveWriter = &buffer
	capturedOutput.Store(true)
	outputMu.Unlock()

	defer func() {
		outputMu.Lock()
		liveWriter = previous
		capturedOutput.Store(false)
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

	return buffer.String(), err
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
