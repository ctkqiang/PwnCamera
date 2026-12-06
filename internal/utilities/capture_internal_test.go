package utilities

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestStreamOutputStreamsIncrementally(t *testing.T) {
	var chunks []string
	writer := &recordingWriter{
		onWrite: func(text string) {
			chunks = append(chunks, text)
		},
	}

	err := StreamOutput(writer, func() error {
		if !OutputCaptured() {
			t.Error("StreamOutput 执行期间 OutputCaptured() 应为 true")
		}
		if ColorEnabled() {
			t.Error("StreamOutput 执行期间应关闭颜色输出")
		}

		Info("step one")
		Success("step two")
		return nil
	})
	if err != nil {
		t.Fatalf("StreamOutput 返回意外错误: %v", err)
	}

	if OutputCaptured() {
		t.Error("StreamOutput 结束后 OutputCaptured() 应恢复为 false")
	}

	if len(chunks) < 2 {
		t.Fatalf("期望实时收到多段流式写入，实际收到 %d 段: %q", len(chunks), chunks)
	}

	joined := strings.Join(chunks, "")
	if !strings.Contains(joined, "[*] step one") || !strings.Contains(joined, "[+] step two") {
		t.Fatalf("流式输出内容不完整: %q", joined)
	}
}

func TestStreamOutputRecoversPanicAndRestoresState(t *testing.T) {
	var buffer bytes.Buffer

	err := StreamOutput(&buffer, func() error {
		Info("before panic")
		panic("boom")
	})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("期望捕获 panic 并转为错误，实际得到: %v", err)
	}

	if OutputCaptured() {
		t.Error("panic 恢复后 OutputCaptured() 应恢复为 false")
	}

	if !strings.Contains(buffer.String(), "before panic") {
		t.Fatalf("panic 前的输出应已写入 writer，实际: %q", buffer.String())
	}
}

func TestCaptureOutputReturnsOutputOnError(t *testing.T) {
	wantErr := errors.New("failed")
	output, err := CaptureOutput(func() error {
		Warn("partial detail")
		return wantErr
	})

	if !errors.Is(err, wantErr) {
		t.Fatalf("期望错误 %v，实际得到 %v", wantErr, err)
	}

	if !strings.Contains(output, "[!] partial detail") {
		t.Fatalf("出错时仍应保留已捕获输出，实际: %q", output)
	}
}

type recordingWriter struct {
	onWrite func(string)
}

func (w *recordingWriter) Write(payload []byte) (int, error) {
	if w.onWrite != nil {
		w.onWrite(string(payload))
	}

	return len(payload), nil
}
