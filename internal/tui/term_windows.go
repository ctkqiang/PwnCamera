//go:build windows

package tui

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
	enableProcessedInput = 0x0001
	enableLineInput      = 0x0002
	enableEchoInput      = 0x0004
	enableVTInput        = 0x0200
)

type consoleScreenBufferInfo struct {
	size              struct{ x, y int16 }
	cursorPosition    struct{ x, y int16 }
	attributes        uint16
	window            struct{ left, top, right, bottom int16 }
	maximumWindowSize struct{ x, y int16 }
}

type terminalState struct {
	handle syscall.Handle
	mode   uint32
}

func enableRawMode() (*terminalState, error) {
	handle := syscall.Handle(os.Stdin.Fd())
	var oldMode uint32

	r, _, err := procGetConsoleMode.Call(uintptr(handle), uintptr(unsafe.Pointer(&oldMode)))
	if r == 0 {
		return nil, err
	}

	rawMode := (oldMode &^ (enableEchoInput | enableLineInput | enableProcessedInput)) | enableVTInput
	r, _, err = procSetConsoleMode.Call(uintptr(handle), uintptr(rawMode))
	if r == 0 {
		// 部分旧版控制台不支持 ENABLE_VIRTUAL_TERMINAL_INPUT，降级重试。
		rawMode = oldMode &^ (enableEchoInput | enableLineInput | enableProcessedInput)
		r, _, err = procSetConsoleMode.Call(uintptr(handle), uintptr(rawMode))
		if r == 0 {
			return nil, err
		}
	}

	return &terminalState{handle: handle, mode: oldMode}, nil
}

func restoreTerminal(state *terminalState) {
	if state == nil {
		return
	}

	_, _, _ = procSetConsoleMode.Call(uintptr(state.handle), uintptr(state.mode))
}

func terminalSize() (int, int) {
	handle := syscall.Handle(os.Stdout.Fd())
	var info consoleScreenBufferInfo

	r, _, _ := procGetConsoleScreenBufferInfo.Call(uintptr(handle), uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return 100, 30
	}

	width := int(info.window.right-info.window.left) + 1
	height := int(info.window.bottom-info.window.top) + 1
	if width < 20 || height < 10 {
		return 100, 30
	}

	return width, height
}
