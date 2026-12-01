package tests

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
)

// probeFromServer 解析 httptest 服务的 host/port 并做一次探测。
func probeFromServer(t *testing.T, server *httptest.Server) *httpcam.Probe {
	t.Helper()

	raw := strings.TrimPrefix(server.URL, "http://")
	raw = strings.TrimPrefix(raw, "https://")

	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		t.Fatalf("解析测试服务地址失败: %v", err)
	}

	port := 0
	parsed, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("解析测试服务端口失败: %v", err)
	}
	port = parsed

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return httpcam.ProbePort(ctx, host, port, httpcam.Options{Timeout: 500 * time.Millisecond})
}

// TestProbeAndroidIPWebcam 模拟手机端 IP Webcam 暴露的一组端点。
func TestProbeAndroidIPWebcam(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = writer.Write([]byte("<html><head><title>IP Webcam</title></head><body>camera</body></html>"))
	})
	mux.HandleFunc("/video", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		_, _ = writer.Write([]byte("--frame\r\nContent-Type: image/jpeg\r\n\r\n\xff\xd8\xff\xe0payload"))
	})
	mux.HandleFunc("/shot.jpg", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "image/jpeg")
		_, _ = writer.Write([]byte("\xff\xd8\xff\xe0jpegdata"))
	})
	mux.HandleFunc("/sensors.json", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"battery": 87, "light": 120}`))
	})
	mux.HandleFunc("/whep", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Allow", "POST, OPTIONS")
		writer.WriteHeader(http.StatusMethodNotAllowed)
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	probe := probeFromServer(t, server)
	if probe == nil {
		t.Fatalf("应识别出 HTTP 服务")
	}

	if !probe.Camera() {
		t.Fatalf("IP Webcam 端点应判为摄像头: %+v", probe)
	}

	if !strings.Contains(probe.App, "IP Webcam") {
		t.Errorf("应用识别错误: %q", probe.App)
	}

	for _, kind := range []string{httpcam.KindPanel, httpcam.KindMJPEG, httpcam.KindSnapshot, httpcam.KindTelemetry, httpcam.KindWebRTC} {
		if !hasKind(probe.Kinds, kind) {
			t.Errorf("缺少类型 %q，实际 %v", kind, probe.Kinds)
		}
	}

	if len(probe.Evidence) == 0 {
		t.Errorf("命中端点必须带证据")
	}
}

// TestProbeGo2RTC 模拟 go2rtc 的流列表与 WebRTC 入口。
func TestProbeGo2RTC(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<html><title>go2rtc</title></html>"))
	})
	mux.HandleFunc("/api/streams", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"cam1": {}, "cam2": {}}`))
	})
	mux.HandleFunc("/api/webrtc", func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusBadRequest)
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	probe := probeFromServer(t, server)
	if probe == nil || !probe.Camera() {
		t.Fatalf("go2rtc 应判为摄像头/网关: %+v", probe)
	}

	if !strings.Contains(probe.App, "go2rtc") {
		t.Errorf("应用识别错误: %q", probe.App)
	}

	if len(probe.Streams) != 2 {
		t.Errorf("应列出 2 路流，实际 %v", probe.Streams)
	}

	if len(probe.WebRTC) == 0 {
		t.Errorf("应给出 WebRTC 入口，实际 %v", probe.WebRTC)
	}
}

// TestProbeMediaMTX 模拟 MediaMTX 的 /v3/paths/list。
func TestProbeMediaMTX(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v3/paths/list", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"items":[{"name":"frontdoor"},{"name":"garden"}]}`))
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	probe := probeFromServer(t, server)
	if probe == nil {
		t.Fatalf("MediaMTX API 应被识别")
	}

	if !strings.Contains(probe.App, "MediaMTX") {
		t.Errorf("应用识别错误: %q", probe.App)
	}

	if len(probe.Streams) != 2 {
		t.Errorf("应列出 2 路流，实际 %v", probe.Streams)
	}
}

// TestProbeGenericPanelIsNotCamera 路由器的管理页不能被当成摄像头。
func TestProbeGenericPanelIsNotCamera(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<html><title>TP-LINK Router Admin</title></html>"))
	})
	mux.HandleFunc("/login", func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte("login"))
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	probe := probeFromServer(t, server)
	if probe == nil {
		t.Fatalf("应识别出 HTTP 面板")
	}

	if probe.Camera() {
		t.Errorf("普通路由器面板不应判为摄像头: %+v", probe)
	}
}

// TestProbeTLSFallback 端口先按 HTTP 探测失败后应回退到 HTTPS。
func TestProbeTLSFallback(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<html><title>Network Camera</title></html>"))
	}))
	// 明文 HTTP 打到 TLS 端口时测试服务器会记录握手错误，这里静音。
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()

	raw := strings.TrimPrefix(server.URL, "https://")
	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		t.Fatalf("解析测试服务地址失败: %v", err)
	}

	port := 0
	parsed, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("解析端口失败: %v", err)
	}
	port = parsed

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	probe := httpcam.ProbePort(ctx, host, port, httpcam.Options{Timeout: 500 * time.Millisecond})
	if probe == nil || probe.Scheme != "https" {
		t.Fatalf("应回退到 HTTPS: %+v", probe)
	}

	if !probe.Camera() {
		t.Errorf("标题含 Network Camera 应判为摄像头: %+v", probe)
	}
}

// hasKind 判断类型是否在列表里。
func hasKind(kinds []string, want string) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}

	return false
}
