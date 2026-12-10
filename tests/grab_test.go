package tests

import (
	"bytes"
	"context"
	. "github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 最小但结构完整的 JPEG/PNG 字节，用于验证帧定位而不是解码。
var (
	testJPEG = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0xFF, 0xD9}
	testPNG  = append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'},
		0, 0, 0, 0, 'I', 'H', 'D', 'R', 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 'I', 'E', 'N', 'D', 0, 0, 0, 0)
)

func grab(t *testing.T, handler http.HandlerFunc) (*GrabResult, error) {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	return GrabFrame(ctx, server.URL, time.Second)
}

func TestGrabFrameJPEG(t *testing.T) {
	result, err := grab(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "image/jpeg")
		_, _ = writer.Write(testJPEG)
	})
	if err != nil {
		t.Fatalf("抓取 JPEG 失败: %v", err)
	}

	if result.Extension != "jpg" || !bytes.Equal(result.Data, testJPEG) {
		t.Errorf("JPEG 结果错误: ext=%q len=%d", result.Extension, len(result.Data))
	}
}

func TestGrabFramePNG(t *testing.T) {
	result, err := grab(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(testPNG)
	})
	if err != nil {
		t.Fatalf("抓取 PNG 失败: %v", err)
	}

	if result.Extension != "png" || !bytes.Equal(result.Data, testPNG) {
		t.Errorf("PNG 结果错误: ext=%q len=%d", result.Extension, len(result.Data))
	}
}

func TestGrabFrameMJPEGMultipart(t *testing.T) {
	result, err := grab(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		_, _ = writer.Write([]byte("--frame\r\nContent-Type: image/jpeg\r\n\r\n"))
		_, _ = writer.Write(testJPEG)
		_, _ = writer.Write([]byte("\r\n--frame--\r\n"))
	})
	if err != nil {
		t.Fatalf("抓取 MJPEG 失败: %v", err)
	}

	if result.Extension != "jpg" || !bytes.Equal(result.Data, testJPEG) {
		t.Errorf("MJPEG 结果错误: ext=%q len=%d", result.Extension, len(result.Data))
	}
}

func TestGrabFrameMislabelledContentType(t *testing.T) {
	// 部分廉价固件返回 text/plain 或 application/octet-stream，
	// 但正文其实是 MJPEG；按魔数兜底仍应抓到第一帧。
	payload := append(append([]byte{}, testJPEG...), testJPEG...)

	result, err := grab(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/octet-stream")
		_, _ = writer.Write(payload)
	})
	if err != nil {
		t.Fatalf("魔数兜底失败: %v", err)
	}

	if !bytes.Equal(result.Data, testJPEG) {
		t.Errorf("应只取第一帧，实际长度 %d", len(result.Data))
	}
}

func TestGrabFrameRejectsNonImage(t *testing.T) {
	if _, err := grab(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<html><title>router</title></html>"))
	}); err == nil {
		t.Fatal("HTML 面板不应被当成图片帧")
	}
}

func TestGrabFrameRejectsHTTPError(t *testing.T) {
	if _, err := grab(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
	}); err == nil {
		t.Fatal("401 响应应报错")
	}
}

func TestGrabFrameRejectsUnsupportedScheme(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, err := GrabFrame(ctx, "rtsp://192.168.1.10/stream", time.Second); err == nil {
		t.Fatal("rtsp URL 不是抓帧目标")
	}
}

func TestExtractTruncatedJPEGRejected(t *testing.T) {
	if frame := ExtractJPEG([]byte{0xFF, 0xD8, 0xFF, 0xE0}); frame != nil {
		t.Fatal("没有 EOI 的 JPEG 必须被拒绝")
	}
}
