// live_internal_test.go 覆盖动态行引擎的两条路径：
//   - TTY：spinner 原地重绘，结束时恢复光标；
//   - 非 TTY：不做动画，按间隔输出纯文本心跳（不污染日志）。
//
// 这些测试会替换包级变量（liveWriter / liveTerminalCheck / 间隔），
// 因此必须串行执行，不能 t.Parallel。
package tests

import (
	"bytes"
	. "github.com/ctkqiang/pwncamera/internal/utilities"
	"strings"
	"sync"
	"testing"
	"time"
)

// withTestLive 把动态行引擎切到测试用 writer / 终端判定，并在结束后还原。
func withTestLive(t *testing.T, terminal bool, Buffer *bytes.Buffer) {
	t.Helper()

	originalWriter := LiveWriter
	originalTerminal := LiveTerminalCheck
	originalFrame := LiveFrameInterval
	originalPlain := LivePlainInterval

	// 隔离环境变量：避免宿主机设置了 FORCE_COLOR 时在纯文本断言里混入 ANSI 转义。
	t.Setenv("NO_COLOR", "1")

	LiveWriter = Buffer
	LiveTerminalCheck = func() bool { return terminal }
	// Windows 默认系统时钟粒度约 15.6ms，测试间隔略大于一个时钟片以避免抖动。
	LiveFrameInterval = 20 * time.Millisecond
	LivePlainInterval = 25 * time.Millisecond

	t.Cleanup(func() {
		StopLive("")

		LiveWriter = originalWriter
		LiveTerminalCheck = originalTerminal
		LiveFrameInterval = originalFrame
		LivePlainInterval = originalPlain
	})
}

func TestBuildProgressText(t *testing.T) {
	started := time.Now().Add(-2 * time.Second)

	text := BuildProgressText(21, 50, "尝试 rtsp://1.2.3.4/live", started)

	for _, fragment := range []string{"[ 42%]", "21/50", "/s", "eta", "尝试 rtsp://1.2.3.4/live"} {
		if !strings.Contains(text, fragment) {
			t.Errorf("进度文本缺少 %q: %s", fragment, text)
		}
	}

	// total<=0 时只保留消息（例如录像的「写到多少 MB」）。
	if got := BuildProgressText(0, 0, "录制中 1.2 MB", time.Time{}); got != "录制中 1.2 MB" {
		t.Errorf("total<=0 应只返回消息，得到 %q", got)
	}

	// 越界值必须夹紧，不能出现 120% 或负数。
	if got := BuildProgressText(999, 100, "x", started); !strings.Contains(got, "[100%]") {
		t.Errorf("超额完成应显示 100%%: %s", got)
	}

	if got := BuildProgressText(-5, 100, "x", started); !strings.Contains(got, "[  0%]") {
		t.Errorf("负值应显示 0%%: %s", got)
	}
}

func TestPlainModeEmitsHeartbeatWithoutEscape(t *testing.T) {
	var Buffer bytes.Buffer
	withTestLive(t, false, &Buffer)

	StartLive("发现中 · en0")

	for _, text := range []string{"第 1 轮", "第 2 轮", "第 3 轮"} {
		UpdateLive(text)
		time.Sleep(35 * time.Millisecond)
	}

	StopLive("")

	output := Buffer.String()

	if strings.Contains(output, "\x1b[") || strings.Contains(output, "\r") {
		t.Errorf("非 TTY 模式不应输出转义序列: %q", output)
	}

	if !strings.Contains(output, "发现中 · en0") {
		t.Errorf("缺少起始心跳: %q", output)
	}

	// 限流：3 次快速更新 + 起始行，行数必须远小于更新次数。
	lines := 0
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}

	if lines > 4 {
		t.Errorf("非 TTY 心跳过于频繁（%d 行）:\n%s", lines, output)
	}
}

func TestAnimatedModeRendersAndRestoresCursor(t *testing.T) {
	var Buffer bytes.Buffer
	withTestLive(t, true, &Buffer)

	StartLive("发现中 · 0 台")
	time.Sleep(60 * time.Millisecond)
	UpdateLive("发现中 · 1 台")
	time.Sleep(60 * time.Millisecond)
	StopLive("")

	output := Buffer.String()

	if !strings.Contains(output, "\x1b[?25l") {
		t.Error("动画开始时应隐藏光标")
	}

	if !strings.Contains(output, "\x1b[?25h") {
		t.Error("动画结束时应恢复光标")
	}

	if !strings.Contains(output, "\r\x1b[2K") {
		t.Error("动画应原地重绘（\\r + 清行）")
	}

	if !strings.Contains(output, "发现中") {
		t.Errorf("输出缺少文本: %q", output)
	}

	// 动画帧必须是 ASCII 转圈字符之一。
	if !containsAny(output, "|", "/", "-", `\`) {
		t.Error("输出里没有 spinner 帧")
	}
}

func TestStopLiveWithoutStart(t *testing.T) {
	var Buffer bytes.Buffer
	withTestLive(t, true, &Buffer)

	// 未启动就停止（例如异常路径）不应 panic，也不应写光标控制字符。
	StopLive("")
	StopLive("收尾")

	if strings.Contains(Buffer.String(), "\x1b[?25h") {
		t.Errorf("未启动时不应输出光标恢复: %q", Buffer.String())
	}

	if !strings.Contains(Buffer.String(), "收尾") {
		t.Errorf("StopLive 的 final 文本应作为普通日志输出: %q", Buffer.String())
	}
}

// TestLivePauseSupportsLogging 模拟「打印日志时暂停、打完恢复」：
// 暂停期间打印的内容不应被动画覆盖，恢复后动画继续。
func TestLivePauseSupportsLogging(t *testing.T) {
	var Buffer bytes.Buffer
	withTestLive(t, true, &Buffer)

	StartLive("扫描中")

	var waitGroup sync.WaitGroup
	waitGroup.Add(1)

	go func() {
		defer waitGroup.Done()

		time.Sleep(35 * time.Millisecond)

		PauseForOutput()
		Buffer.WriteString("LOG-LINE\n")
		ResumeAfterOutput()
	}()

	waitGroup.Wait()
	time.Sleep(50 * time.Millisecond)

	StopLive("")

	output := Buffer.String()

	if !strings.Contains(output, "LOG-LINE") {
		t.Errorf("日志行丢失: %q", output)
	}

	// 恢复后应继续渲染，最后才清除整行。
	if index := strings.Index(output, "LOG-LINE"); index < 0 || index >= len(output)-1 {
		t.Errorf("日志之后没有恢复渲染: %q", output)
	}
}

// containsAny 判断字符串是否包含任意一个子串。
func containsAny(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}

	return false
}

// TestBlockOutputInterruptsAnimation 验证结构化输出（Block）会先清掉动态行：
// 否则就会出现「| 扫描中   主机 : ...」这种串行输出。
func TestBlockOutputInterruptsAnimation(t *testing.T) {
	var Buffer bytes.Buffer
	withTestLive(t, true, &Buffer)

	StartLive("扫描 192.168.1.0/24")
	time.Sleep(50 * time.Millisecond)

	Block([]KeyValue{{Key: "主机", Value: "192.168.1.10"}}, 0)

	time.Sleep(50 * time.Millisecond)
	StopLive("")

	output := Buffer.String()

	if !strings.Contains(output, "主机 : 192.168.1.10") {
		t.Fatalf("设备信息块丢失: %q", output)
	}

	// 块内容前必须是「回车 + 清行」，而不是直接贴在 spinner 文本后面。
	if !strings.Contains(output, "\r\x1b[2K主机 : 192.168.1.10") {
		index := strings.Index(output, "主机 : 192.168.1.10")
		prefix := output[:index]
		if len(prefix) > 40 {
			prefix = prefix[len(prefix)-40:]
		}

		t.Errorf("块输出前没有清行动画，实际前缀: %q", prefix)
	}
}

// TestBlankCollapsesConsecutive 保证 Blank 不会产生连续空行。
func TestBlankCollapsesConsecutive(t *testing.T) {
	var Buffer bytes.Buffer
	withTestLive(t, false, &Buffer)

	Printf("第一行\n")
	Blank()
	Blank()
	Blank()
	Printf("第二行\n")

	output := Buffer.String()

	if strings.Contains(output, "\n\n\n") {
		t.Errorf("出现连续空行: %q", output)
	}

	if !strings.Contains(output, "\n\n第二行") {
		t.Errorf("应保留一个空行分隔: %q", output)
	}
}
