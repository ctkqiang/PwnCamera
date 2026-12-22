//go:build linux || android

package tui

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	ioctlReadTermios  = 0x5401 // TCGETS
	ioctlWriteTermios = 0x5402 // TCSETS
)

type terminalState struct {
	fd      uintptr
	termios syscall.Termios
}

// enableRawMode 将 stdin 切入原始模式（关闭行缓冲与回显），返回恢复状态。
func enableRawMode() (*terminalState, error) {
	fd := os.Stdin.Fd()
	var oldState syscall.Termios

	if _, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		fd,
		uintptr(ioctlReadTermios),
		uintptr(unsafe.Pointer(&oldState)),
		0, 0, 0,
	); errno != 0 {
		return nil, errno
	}

	raw := oldState
	raw.Iflag &^= syscall.BRKINT | syscall.ICRNL | syscall.INPCK | syscall.ISTRIP | syscall.IXON
	raw.Lflag &^= syscall.ECHO | syscall.ICANON | syscall.IEXTEN | syscall.ISIG
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0

	if _, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		fd,
		uintptr(ioctlWriteTermios),
		uintptr(unsafe.Pointer(&raw)),
		0, 0, 0,
	); errno != 0 {
		return nil, errno
	}

	return &terminalState{fd: fd, termios: oldState}, nil
}

func restoreTerminal(state *terminalState) {
	if state == nil {
		return
	}

	_, _, _ = syscall.Syscall6(
		syscall.SYS_IOCTL,
		state.fd,
		uintptr(ioctlWriteTermios),
		uintptr(unsafe.Pointer(&state.termios)),
		0, 0, 0,
	)
}

// terminalSize 返回当前终端可见区域的 (width, height)。
func terminalSize() (int, int) {
	var dim [4]uint16
	_, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		os.Stdout.Fd(),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&dim)),
		0, 0, 0,
	)
	if errno != 0 || dim[1] == 0 || dim[0] == 0 {
		return 100, 30
	}

	return int(dim[1]), int(dim[0])
}
