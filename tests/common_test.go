package tests

import (
	"testing"

	"github.com/ctkqiang/pwncamera/internal/network/common"
)

func TestNetwork24(t *testing.T) {
	cases := []struct {
		ip   string
		want string
	}{
		{"192.168.1.117", "192.168.1.0/24"},
		{"10.1.5.7", "10.1.5.0/24"},
		{"172.16.31.254", "172.16.31.0/24"},
		{"not-an-ip", ""},
		{"", ""},
	}

	for _, item := range cases {
		if got := common.Network24(item.ip); got != item.want {
			t.Errorf("Network24(%q) = %q，期望 %q", item.ip, got, item.want)
		}
	}
}

func TestIsPrivateIPv4(t *testing.T) {
	cases := map[string]bool{
		"192.168.1.10": true,
		"10.0.0.5":     true,
		"172.16.0.1":   true,
		"172.32.0.1":   false,
		"8.8.8.8":      false,
		"127.0.0.1":    false,
		"not-an-ip":    false,
	}

	for ip, want := range cases {
		if got := common.IsPrivateIPv4(ip); got != want {
			t.Errorf("IsPrivateIPv4(%q) = %v，期望 %v", ip, got, want)
		}
	}
}

func TestInterfaceNameHeuristics(t *testing.T) {
	cellular := []string{"rmnet_data0", "rmnet0", "ccmni0", "pdp0", "wwan0", "clat4"}
	for _, name := range cellular {
		if !common.IsCellularInterfaceName(name) {
			t.Errorf("%q 应判为蜂窝网卡", name)
		}
	}

	lan := []string{"wlan0", "wlp2s0", "en0", "eth0", "ap0"}
	for _, name := range lan {
		if !common.IsLANInterfaceName(name) {
			t.Errorf("%q 应判为局域网网卡", name)
		}
	}

	if common.IsLANInterfaceName("rmnet_data0") {
		t.Errorf("蜂窝网卡不应判为局域网网卡")
	}
}
