package tests

import (
	"context"
	. "github.com/ctkqiang/pwncamera/internal/lanscan"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/discovery"
)

func TestScanSubnetCapsToSlash24(t *testing.T) {
	cases := []struct {
		selection common.InterfaceSelection
		want      string
	}{
		{common.InterfaceSelection{Name: "wlan0", IPv4: "10.1.2.3", PrefixLen: 16}, "10.1.2.0/24"},
		{common.InterfaceSelection{Name: "wlan0", IPv4: "10.1.5.7", PrefixLen: 22}, "10.1.5.0/24"},
		{common.InterfaceSelection{Name: "wlan0", IPv4: "192.168.1.74", PrefixLen: 24}, "192.168.1.0/24"},
		{common.InterfaceSelection{Name: "wlan0", IPv4: "192.168.1.74", PrefixLen: 25}, "192.168.1.0/25"},
		{common.InterfaceSelection{Name: "wlan0", IPv4: "192.168.1.74", PrefixLen: 0}, "192.168.1.0/24"},
	}

	for _, testCase := range cases {
		if got := ScanSubnet(testCase.selection); got != testCase.want {
			t.Errorf("scanSubnet(%+v) = %q，期望 %q", testCase.selection, got, testCase.want)
		}
	}
}

func phoneCameraServer(t *testing.T) *httptest.Server {
	t.Helper()

	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xFF, 0xD9}

	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/":
			writer.Header().Set("Content-Type", "text/html")
			_, _ = writer.Write([]byte("<html><title>IP Webcam</title></html>"))
		case "/video", "/mjpeg", "/stream":
			writer.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
			_, _ = writer.Write([]byte("--frame\r\nContent-Type: image/jpeg\r\n\r\n"))
			_, _ = writer.Write(jpeg)
			_, _ = writer.Write([]byte("\r\n--frame--\r\n"))
		case "/sensors.json":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"name":"IP Webcam"}`))
		case "/shot.jpg":
			writer.Header().Set("Content-Type", "image/jpeg")
			_, _ = writer.Write(jpeg)
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestFingerprintPortDetectsPhoneCamera(t *testing.T) {
	server := phoneCameraServer(t)
	defer server.Close()

	raw := strings.TrimPrefix(server.URL, "http://")
	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		t.Fatalf("解析测试地址失败: %v", err)
	}

	port := mustPort(t, portText)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	service := FingerprintPort(ctx, host, port, 500*time.Millisecond)
	if service == nil {
		t.Fatal("IP Webcam 面板应被识别为摄像头服务")
	}

	if service.Protocol != "http" || !service.Phone {
		t.Errorf("手机摄像头识别错误: %+v", service)
	}

	if !strings.Contains(service.App, "IP Webcam") {
		t.Errorf("应用识别错误: %q", service.App)
	}

	if len(service.Media) == 0 {
		t.Errorf("缺少媒体地址: %+v", service)
	}
}

func TestFingerprintPortRejectsGenericPanel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<html><title>Router Admin</title></html>"))
	}))
	defer server.Close()

	raw := strings.TrimPrefix(server.URL, "http://")
	host, portText, _ := net.SplitHostPort(raw)
	port := mustPort(t, portText)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if service := FingerprintPort(ctx, host, port, 300*time.Millisecond); service != nil {
		t.Fatalf("普通路由器面板不应算摄像头: %+v", service)
	}
}

func TestMergeServices(t *testing.T) {
	merged := MergeServices([]Service{
		{Host: "192.168.1.20", Port: 8080, Protocol: "http", App: "IP Webcam", Kinds: []string{"panel"}},
		{Host: "192.168.1.20", Port: 8080, Protocol: "http", Media: []string{"http://192.168.1.20:8080/video"}, Phone: true},
		{Host: "192.168.1.2", Port: 554, Protocol: "rtsp"},
	})

	if len(merged) != 2 {
		t.Fatalf("合并后应为 2 条，实际 %+v", merged)
	}

	if merged[0].Host != "192.168.1.2" || merged[1].Host != "192.168.1.20" {
		t.Errorf("排序错误: %+v", merged)
	}

	if len(merged[1].Media) != 1 || !merged[1].Phone {
		t.Errorf("重复项未合并媒体/手机标记: %+v", merged[1])
	}
}

func TestBuildHosts(t *testing.T) {
	hosts := BuildHosts(
		[]discovery.Neighbor{
			{IP: "192.168.1.20", MAC: "34:ce:00:11:22:33", Complete: true},
			{IP: "192.168.1.21", MAC: "", Complete: false},
		},
		map[string][]int{"192.168.1.21": {80, 554}},
		[]Service{
			{Host: "192.168.1.20", Port: 8080, Protocol: "http", App: "IP Webcam"},
		},
	)

	if len(hosts) != 2 {
		t.Fatalf("设备清单应有 2 台，实际 %+v", hosts)
	}

	byHost := make(map[string]Host, len(hosts))
	for _, host := range hosts {
		byHost[host.Host] = host
	}

	xiaomi := byHost["192.168.1.20"]
	if !strings.Contains(xiaomi.Vendor, "Xiaomi") || len(xiaomi.Ports) != 1 || xiaomi.Ports[0] != 8080 {
		t.Errorf("Xiaomi OUI / 端口合并错误: %+v", xiaomi)
	}

	other := byHost["192.168.1.21"]
	if len(other.Ports) != 2 || other.Ports[0] != 80 || other.Ports[1] != 554 {
		t.Errorf("端口未排序合并: %+v", other.Ports)
	}
}

func TestScanPortsFindsLocalListener(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	raw := strings.TrimPrefix(server.URL, "http://")
	_, portText, _ := net.SplitHostPort(raw)
	port := mustPort(t, portText)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	openPorts := ScanPorts(ctx, []string{"127.0.0.1"}, []int{port, port + 1}, Options{Timeout: 200 * time.Millisecond}, nil)

	if len(openPorts["127.0.0.1"]) != 1 || openPorts["127.0.0.1"][0] != port {
		t.Fatalf("开放端口识别错误: %+v", openPorts)
	}
}

func mustPort(t *testing.T, value string) int {
	t.Helper()

	port, err := net.LookupPort("tcp", value)
	if err != nil {
		t.Fatalf("解析端口失败: %v", err)
	}

	return port
}
