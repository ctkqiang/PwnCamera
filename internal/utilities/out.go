package utilities

import (
	"fmt"
	"strings"
	"sync"
)

// 统一输出网关。
//
// 之前只有日志（emit）会暂停动态行，而 Block / Table / Heading / 帮助文本
// 直接 fmt.Printf —— 于是 spinner 会插进设备信息块中间，出现
// 「| 准备 TCP 扫描...   主机 : ...」这种串行输出。
//
// 现在所有 UI 文本都必须经过这里：持锁 → 擦掉动态行 → 写 → 恢复动态行。
// 顺序固定为 outputMu → live.mu，避免死锁。

var (
	outputMu sync.Mutex
	// lastWriteBlank 记录上一次输出是否以空行结尾，用于避免连续空行。
	lastWriteBlank = true
)

// Printf 输出格式化文本；会先让出动态行。
func Printf(format string, args ...any) {
	outputMu.Lock()
	defer outputMu.Unlock()

	writeLocked(fmt.Sprintf(format, args...))
}

// Println 输出一行文本（自动补换行）。
func Println(args ...any) {
	outputMu.Lock()
	defer outputMu.Unlock()

	writeLocked(fmt.Sprintln(args...))
}

// Print 输出不带换行的文本。
func Print(args ...any) {
	outputMu.Lock()
	defer outputMu.Unlock()

	writeLocked(fmt.Sprint(args...))
}

// Blank 输出一个空行，但连续空行只保留一个。
//
// 解决「banner 已留空行，Heading 又补一个」导致的双空行。
func Blank() {
	outputMu.Lock()
	defer outputMu.Unlock()

	if lastWriteBlank {
		return
	}

	writeLocked("\n")
}

// writeLocked 是唯一真正写 stdout 的地方；调用方必须持 outputMu。
func writeLocked(text string) {
	PauseForOutput()
	fmt.Fprint(LiveWriter, text)
	ResumeAfterOutput()

	if strings.HasSuffix(text, "\n") {
		lastWriteBlank = strings.HasSuffix(text, "\n\n") || text == "\n"
		return
	}

	lastWriteBlank = false
}
