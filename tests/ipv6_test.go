// ipv6_test.go 覆盖 IPv6 基础工具：方括号归一化、ULA 判定、
// CIDR 地址族与网段格式化。这些是上层扫描与校验的地基，
// 算错会让整块地址族静默漏掉。
package tests

import "testing"

import . "github.com/ctkqiang/pwncamera/internal/network/common"

// TestNormalizeHost 剥掉 URL 方括号与 %zone；IPv4 / 主机名不动。
func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"[2001:db8::1]": "2001:db8::1",
		"2001:db8::1":   "2001:db8::1",
		"fe80::1%en0":   "fe80::1",
		"[fe80::1%en0]": "fe80::1",
		"192.168.1.10":  "192.168.1.10",
		"cam-301":       "cam-301",
		"  [::1]  ":     "::1",
	}

	for input, want := range cases {
		if got := NormalizeHost(input); got != want {
			t.Errorf("NormalizeHost(%q) = %q，期望 %q", input, got, want)
		}
	}
}

// TestBracketHost 只给 IPv6 字面量加方括号。
func TestBracketHost(t *testing.T) {
	cases := map[string]string{
		"2001:db8::1":   "[2001:db8::1]",
		"[2001:db8::1]": "[2001:db8::1]", // 幂等：不叠双层括号
		"192.168.1.10":  "192.168.1.10",
		"cam-301":       "cam-301",
		"":              "",
	}

	for input, want := range cases {
		if got := BracketHost(input); got != want {
			t.Errorf("BracketHost(%q) = %q，期望 %q", input, got, want)
		}
	}
}

// TestIsPrivateIPv6 ULA（fc00::/7）判定：fc/fd 开头为真，
// 公网 2001: 与 v4 输入为假。
func TestIsPrivateIPv6(t *testing.T) {
	allowed := []string{"fc00::1", "fd12:3456::1", "[fd00::1]"}
	for _, value := range allowed {
		if !IsPrivateIPv6(value) {
			t.Errorf("IsPrivateIPv6(%q) 应为 true", value)
		}
	}

	rejected := []string{"2001:db8::1", "fe80::1", "192.168.1.1", "not-an-ip"}
	for _, value := range rejected {
		if IsPrivateIPv6(value) {
			t.Errorf("IsPrivateIPv6(%q) 应为 false", value)
		}
	}
}

// TestIsPrivateOrLocalIP v4 / v6 的「受控本地目标」统一判定：
// 回环、链路本地、RFC1918、ULA 放行，公网拒绝。
func TestIsPrivateOrLocalIP(t *testing.T) {
	allowed := []string{"127.0.0.1", "192.168.1.10", "10.0.0.1", "172.16.0.1",
		"::1", "fe80::1", "fd00::1", "[fc00::1]"}
	for _, value := range allowed {
		if !IsPrivateOrLocalIP(value) {
			t.Errorf("IsPrivateOrLocalIP(%q) 应为 true", value)
		}
	}

	rejected := []string{"8.8.8.8", "2001:db8::1", "example.com"}
	for _, value := range rejected {
		if IsPrivateOrLocalIP(value) {
			t.Errorf("IsPrivateOrLocalIP(%q) 应为 false", value)
		}
	}
}

// TestIsIPv6Subnet 与 SubnetPrefixLen 地址族 / 前缀配套判定。
func TestIsIPv6Subnet(t *testing.T) {
	if !IsIPv6Subnet("2001:db8::/64") {
		t.Error("2001:db8::/64 应判为 v6 网段")
	}

	if IsIPv6Subnet("192.168.1.0/24") {
		t.Error("192.168.1.0/24 不应判为 v6 网段")
	}

	if IsIPv6Subnet("2001:db8::1") {
		t.Error("裸地址不是网段")
	}

	if got := SubnetPrefixLen("2001:db8::/118"); got != 118 {
		t.Errorf("SubnetPrefixLen = %d，期望 118", got)
	}

	if got := SubnetPrefixLen("not-a-cidr"); got != -1 {
		t.Errorf("非法 CIDR 应返回 -1，得到 %d", got)
	}
}

// TestFormatInterfaceIPv6Subnet 按接口前缀取网络地址；
// 未配置 v6 或前缀非法时返回空串。
func TestFormatInterfaceIPv6Subnet(t *testing.T) {
	got := FormatInterfaceIPv6Subnet(InterfaceSelection{
		IPv6:          "2001:db8:1:2::5",
		IPv6PrefixLen: 64,
	})
	if got != "2001:db8:1:2::/64" {
		t.Errorf("FormatInterfaceIPv6Subnet = %q", got)
	}

	if FormatInterfaceIPv6Subnet(InterfaceSelection{IPv4: "10.0.0.1"}) != "" {
		t.Error("未配置 v6 应返回空串")
	}

	if FormatInterfaceIPv6Subnet(InterfaceSelection{IPv6: "2001:db8::1"}) != "" {
		t.Error("前缀为 0 应返回空串")
	}
}
