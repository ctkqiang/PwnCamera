package tests

import (
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// 布局层是「所有屏幕尺寸都能看」的地基：这些测试钉住
// 断点判定、中间截断与折行，避免以后改排版时悄悄回归。

func TestLayoutSizeBreakpoints(t *testing.T) {
	cases := []struct {
		columns int
		want    utilities.Size
	}{
		{40, utilities.SizeCompact},
		{63, utilities.SizeCompact},
		{64, utilities.SizeNormal},
		{80, utilities.SizeNormal},
		{99, utilities.SizeNormal},
		{100, utilities.SizeWide},
		{200, utilities.SizeWide},
		// 0 表示宽度未知（管道），按 normal 处理：不激进折行
		{0, utilities.SizeNormal},
	}

	for _, testCase := range cases {
		t.Setenv("COLUMNS", "")
		if testCase.columns > 0 {
			t.Setenv("COLUMNS", itoa(testCase.columns))
		} else {
			// 让 Getenv 返回空串，ContentWidth 会回落到 ioctl
			t.Setenv("COLUMNS", "")
		}

		got := utilities.SizeNow()
		if got != testCase.want {
			t.Errorf("COLUMNS=%d: SizeNow() = %v，期望 %v", testCase.columns, got, testCase.want)
		}
	}
}

func TestEllipsisMiddleTruncation(t *testing.T) {
	long := "rtsp://admin:admin@192.168.1.10:554/Streaming/Channels/101"

	truncated := utilities.Ellipsis(long, 30)

	if utilities.Width(truncated) > 30 {
		t.Errorf("截断后仍超宽: %q (%d)", truncated, utilities.Width(truncated))
	}

	if !strings.Contains(truncated, "…") {
		t.Errorf("截断结果应含省略号: %q", truncated)
	}

	// 两端信息都要保留：scheme 与路径片段。
	if !strings.HasPrefix(truncated, "rtsp://") {
		t.Errorf("应保留头部: %q", truncated)
	}

	if !strings.HasSuffix(truncated, "/101") {
		t.Errorf("应保留尾部: %q", truncated)
	}

	// 不超宽时原样返回。
	if got := utilities.Ellipsis("short", 30); got != "short" {
		t.Errorf("未超宽不应改动: %q", got)
	}

	// 宽度 <= 1 时只留省略号。
	if got := utilities.Ellipsis("abc", 1); got != "…" {
		t.Errorf("极窄宽度应只留省略号: %q", got)
	}
}

func TestEllipsisCJKWidth(t *testing.T) {
	// 中文占 2 列：截断必须按显示宽而不是 rune 数。
	text := "哪吒网络安全的钟智强与摄像头评估工具"

	for _, limit := range []int{10, 16, 24} {
		got := utilities.Ellipsis(text, limit)
		if utilities.Width(got) > limit {
			t.Errorf("limit=%d: %q 显示宽 %d 超限", limit, got, utilities.Width(got))
		}
	}
}

func TestWrap(t *testing.T) {
	text := "端口有 ONVIF 响应，但没有凭据通过认证，回退到完整字典继续尝试"

	lines := utilities.Wrap(text, 20)

	if len(lines) == 0 {
		t.Fatal("折行结果为空")
	}

	for _, line := range lines {
		if utilities.Width(line) > 20 {
			t.Errorf("折行后超宽: %q (%d)", line, utilities.Width(line))
		}
	}

	// 折行不能丢字：忽略空白后拼回去应与原文一致。
	// （硬切长词会引入空白，因此比较时两边都去掉空格。）
	normalize := func(value string) string {
		return strings.Join(strings.Fields(value), "")
	}

	if normalize(strings.Join(lines, " ")) != normalize(text) {
		t.Errorf("折行丢字:\n得到 %q\n期望 %q", strings.Join(lines, " "), text)
	}

	// 超长单词硬切。
	long := "rtsp://admin:admin@192.168.1.10:554/Streaming/Channels/101"
	for _, line := range utilities.Wrap(long, 16) {
		if utilities.Width(line) > 16 {
			t.Errorf("长词硬切超宽: %q (%d)", line, utilities.Width(line))
		}
	}

	// 宽度未知（0）时不折行。
	if lines := utilities.Wrap(text, 0); len(lines) != 1 {
		t.Errorf("宽度未知不应折行，得到 %d 行", len(lines))
	}
}

func TestPadHelpers(t *testing.T) {
	if got := utilities.PadRight("ab", 5); got != "ab   " {
		t.Errorf("PadRight = %q", got)
	}

	if got := utilities.PadRight("abcdef", 3); got != "abcdef" {
		t.Errorf("已超宽不应截断: %q", got)
	}

	if got := utilities.PadLeft("ab", 5); got != "   ab" {
		t.Errorf("PadLeft = %q", got)
	}

	// CJK 按 2 列补齐。
	if got := utilities.PadRight("中", 4); utilities.Width(got) != 4 {
		t.Errorf("CJK 补齐宽度错误: %q (%d)", got, utilities.Width(got))
	}
}

// itoa 避免为测试引入 strconv。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}

	digits := make([]byte, 0, 4)

	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}

	return string(digits)
}
