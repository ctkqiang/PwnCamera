package utilities

import "testing"

// TestClearScreenSkippedWhenCaptured 捕获模式（MCP / 输出收集）下不得写清屏序列。
func TestClearScreenSkippedWhenCaptured(t *testing.T) {
	output, err := CaptureOutput(func() error {
		ClearScreen()
		return nil
	})
	if err != nil {
		t.Fatalf("CaptureOutput 报错: %v", err)
	}

	if output != "" {
		t.Fatalf("捕获模式下不应输出清屏序列: %q", output)
	}
}

// TestClearScreenRespectsNoClearEnv PWNCAMERA_NO_CLEAR 非空时直接跳过。
func TestClearScreenRespectsNoClearEnv(t *testing.T) {
	t.Setenv("PWNCAMERA_NO_CLEAR", "1")

	output, err := CaptureOutput(func() error {
		ClearScreen()
		return nil
	})
	if err != nil {
		t.Fatalf("CaptureOutput 报错: %v", err)
	}

	if output != "" {
		t.Fatalf("设置 PWNCAMERA_NO_CLEAR 后不应输出清屏序列: %q", output)
	}
}
