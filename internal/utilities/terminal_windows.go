//go:build windows

// terminal_windows.go 处理 Windows 控制台：判断是否 TTY、取窗口列数、
// 并开启 VT 转义支持。
//
// 不引入 golang.org/x/sys：这里只需要三个 kernel32 调用，用 syscall 的
// LazyDLL 足够，且保持「零依赖」这条打包底线。所有调用失败都返回
// 「非 TTY / 宽度未知」，UI 自动退化为纯文本，不会因为探测失败而崩。

package utilities

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode             = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
)

const (
	// ENABLE_VIRTUAL_TERMINAL_PROCESSING 让 cmd.exe / conhost 解释 ANSI 序列。
	enableVirtualTerminalProcessing = 0x0004
	// ENABLE_PROCESSED_OUTPUT 是 VT 处理的前置位，两者需同时置位。
	enableProcessedOutput = 0x0001
)

// consoleScreenBufferInfo 只声明用得到的字段：结构与 WinAPI 布局一致，
// 多声明字段反而会因对齐问题读到错值。
type consoleScreenBufferInfo struct {
	size              struct{ x, y int16 }
	cursorPosition    struct{ x, y int16 }
	attributes        uint16
	window            struct{ left, top, right, bottom int16 }
	maximumWindowSize struct{ x, y int16 }
}

func stdoutHandle() (syscall.Handle, bool) {
	file := os.Stdout
	if file == nil {
		return 0, false
	}

	return syscall.Handle(file.Fd()), true
}

// procCallOK 把 WinAPI 的「非零即成功」收敛成一个布尔判断。
func procCallOK(procedure *syscall.LazyProc, arguments ...uintptr) bool {
	result, _, _ := procedure.Call(arguments...)
	return result != 0
}

func consoleMode(handle syscall.Handle) (uint32, bool) {
	var mode uint32

	if !procCallOK(procGetConsoleMode, uintptr(handle), uintptr(unsafe.Pointer(&mode))) {
		return 0, false
	}

	return mode, true
}

// enableVirtualTerminal 尝试打开 ANSI 支持；失败时保持原样。
func enableVirtualTerminal(handle syscall.Handle) {
	mode, ok := consoleMode(handle)
	if !ok {
		return
	}

	updated := mode | enableProcessedOutput | enableVirtualTerminalProcessing
	if updated == mode {
		return
	}

	_, _, _ = procSetConsoleMode.Call(uintptr(handle), uintptr(updated))
}

func stdoutIsTerminal() bool {
	handle, ok := stdoutHandle()
	if !ok {
		return false
	}

	if _, isConsole := consoleMode(handle); !isConsole {
		return false
	}

	enableVirtualTerminal(handle)

	return true
}

// terminalWidth 用 GetConsoleScreenBufferInfo 取可见窗口宽度。
func terminalWidth() int {
	handle, ok := stdoutHandle()
	if !ok {
		return 0
	}

	var info consoleScreenBufferInfo

	if !procCallOK(procGetConsoleScreenBufferInfo, uintptr(handle), uintptr(unsafe.Pointer(&info))) {
		return 0
	}

	width := int(info.window.right-info.window.left) + 1
	if width < 1 {
		return 0
	}

	return width
}
