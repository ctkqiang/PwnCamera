package tests

import (
	"context"
	. "github.com/ctkqiang/pwncamera/internal/network/onvif"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

// splitHostPort 从 httptest URL 里取主机与端口。
func splitHostPort(t *testing.T, rawURL string) (string, int) {
	t.Helper()

	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("解析测试服务器地址失败: %v", err)
	}

	host, portText, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatalf("拆分地址失败: %v", err)
	}

	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("端口解析失败: %v", err)
	}

	return host, port
}

func TestProbeServiceAcceptsSOAP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/soap+xml")
		_, _ = writer.Write([]byte(`<?xml version="1.0"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"
            xmlns:tds="http://www.onvif.org/ver10/device/wsdl">
  <s:Body><tds:GetSystemDateAndTimeResponse/></s:Body>
</s:Envelope>`))
	}))
	defer server.Close()

	host, port := splitHostPort(t, server.URL)

	if !ProbeService(context.Background(), host, port, 2*time.Second) {
		t.Fatal("SOAP 应答应被识别为 ONVIF")
	}
}

// TestProbeServiceRejectsWebPage 是这次修复的核心回归：
// 路由器/NAS 的管理页面对 POST 回 200 HTML，不能被当成 ONVIF。
func TestProbeServiceRejectsWebPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte(`<html><body><h1>Router Admin</h1><form action="/login"></form></body></html>`))
	}))
	defer server.Close()

	host, port := splitHostPort(t, server.URL)

	if ProbeService(context.Background(), host, port, 2*time.Second) {
		t.Fatal("普通 Web 页面不应被识别为 ONVIF")
	}
}

func TestProbeServiceUnauthorizedWithoutChallenge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = writer.Write([]byte("denied"))
	}))
	defer server.Close()

	host, port := splitHostPort(t, server.URL)

	if ProbeService(context.Background(), host, port, 2*time.Second) {
		t.Fatal("401 且无 WWW-Authenticate / SOAP 标记，不应判定为 ONVIF")
	}
}

func TestProbeServiceUnauthorizedWithChallenge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("WWW-Authenticate", `Digest realm="camera", nonce="abc"`)
		writer.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	host, port := splitHostPort(t, server.URL)

	if !ProbeService(context.Background(), host, port, 2*time.Second) {
		t.Fatal("带认证挑战的 401 应被视为可能的 ONVIF 端点")
	}
}

func TestLooksLikeONVIF(t *testing.T) {
	cases := []struct {
		status int
		header http.Header
		body   string
		want   bool
	}{
		{200, http.Header{}, `<s:Envelope xmlns:onvif="x"/>`, true},
		{200, http.Header{}, `<html>router</html>`, false},
		{400, http.Header{}, `Sender not Authorized`, false},
		{400, http.Header{}, `<s:Fault>soap</s:Fault>`, true},
		{404, http.Header{}, `<s:Envelope/>`, false},
		{401, http.Header{"Www-Authenticate": []string{"Basic realm=x"}}, ``, true},
		{401, http.Header{}, ``, false},
	}

	for _, testCase := range cases {
		if got := LooksLikeONVIF(testCase.status, testCase.header, []byte(testCase.body)); got != testCase.want {
			t.Errorf("looksLikeONVIF(%d, %q) = %v，期望 %v",
				testCase.status, testCase.body, got, testCase.want)
		}
	}
}
