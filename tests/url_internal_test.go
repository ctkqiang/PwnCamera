// url_internal_test.go 覆盖 RTSP URL 的 IPv6 方括号处理。
//
// 方括号是 v6 支持里最易错的一段：不加括号，端口分隔符会与地址
// 冒号混淆；只改拼装不改解析，则拼出来的 URL 自己读不回去。
package tests

import "testing"

import . "github.com/ctkqiang/pwncamera/internal/network/rtsp"

// TestBuildURLBracketsIPv6 拼装时给 v6 加方括号，v4 与主机名不动。
func TestBuildURLBracketsIPv6(t *testing.T) {
	cases := map[string]struct {
		host string
		want string
	}{
		"v6 加括号":  {host: "2001:db8::1", want: "rtsp://[2001:db8::1]:554/stream1"},
		"v6 已括号":  {host: "[2001:db8::1]", want: "rtsp://[2001:db8::1]:554/stream1"},
		"v4 不变":   {host: "192.168.1.10", want: "rtsp://192.168.1.10:554/stream1"},
		"主机名不变":   {host: "cam-301", want: "rtsp://cam-301:554/stream1"},
		"带凭据的 v6": {host: "2001:db8::1", want: "rtsp://admin:pass@[2001:db8::1]:554/stream1"},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			username, password := "", ""
			if name == "带凭据的 v6" {
				username, password = "admin", "pass"
			}

			got := BuildURL(testCase.host, 554, "/stream1", username, password)
			if got != testCase.want {
				t.Errorf("BuildURL = %q，期望 %q", got, testCase.want)
			}
		})
	}
}

// TestParseURLIPv6 带方括号的 URL 必须还原出裸地址与端口。
func TestParseURLIPv6(t *testing.T) {
	parts := ParseURL("rtsp://[2001:db8::1]:8554/live/ch00_0")

	if parts.Host != "2001:db8::1" {
		t.Errorf("Host = %q，期望裸地址 2001:db8::1", parts.Host)
	}

	if parts.Port != 8554 {
		t.Errorf("Port = %d，期望 8554", parts.Port)
	}

	if parts.Path != "/live/ch00_0" {
		t.Errorf("Path = %q", parts.Path)
	}
}

// TestParseURLIPv6NoPort 无端口的 v6 URL 默认端口 554。
func TestParseURLIPv6NoPort(t *testing.T) {
	parts := ParseURL("rtsp://[::1]/stream1")

	if parts.Host != "::1" {
		t.Errorf("Host = %q", parts.Host)
	}

	if parts.Port != 554 {
		t.Errorf("Port = %d，期望默认 554", parts.Port)
	}
}

// TestBuildParseRoundTripIPv6 拼装 → 解析必须回到同一组值，
// 否则「生成 URL 再自己探测」的链路在 v6 上会断。
func TestBuildParseRoundTripIPv6(t *testing.T) {
	url := BuildURL("2001:db8::ab", 554, "/cam", "", "")

	parts := ParseURL(url)
	if parts.Host != "2001:db8::ab" {
		t.Errorf("往返后 Host = %q", parts.Host)
	}

	if parts.Port != 554 {
		t.Errorf("往返后 Port = %d", parts.Port)
	}

	if parts.Path != "/cam" {
		t.Errorf("往返后 Path = %q", parts.Path)
	}
}
