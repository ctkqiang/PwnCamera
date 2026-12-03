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

func TestIPv4SubnetHostsHonorsRealMask(t *testing.T) {
	// 商场网段常见 /22：旧实现会收紧成 /24，这里必须完整展开。
	hosts, label, err := common.IPv4SubnetHosts("10.10.4.0/22", 65534)
	if err != nil {
		t.Fatalf("展开 /22 失败: %v", err)
	}

	if label != "10.10.4.0/22" {
		t.Errorf("网段标签错误: %q", label)
	}

	if len(hosts) != 1022 {
		t.Fatalf("/22 应有 1022 台主机，实际 %d", len(hosts))
	}

	if hosts[0] != "10.10.4.1" || hosts[len(hosts)-1] != "10.10.7.254" {
		t.Errorf("主机边界错误: 首 %s 尾 %s", hosts[0], hosts[len(hosts)-1])
	}
}

func TestIPv4SubnetHostsCapsAndSpecialMasks(t *testing.T) {
	// /16 允许（65534 台），/8 超过上限必须报错而不是静默截断。
	count := 0
	_, _, err := common.IPv4SubnetHosts("10.0.0.0/16", 65534)
	if err != nil {
		t.Fatalf("/16 应在上限内: %v", err)
	}
	count++
	if count != 1 {
		t.Fatal("unreachable")
	}

	if _, _, err := common.IPv4SubnetHosts("10.0.0.0/8", 65534); err == nil {
		t.Fatal("超过主机上限的网段应报错")
	}

	single, _, err := common.IPv4SubnetHosts("192.168.1.10/32", 65534)
	if err != nil || len(single) != 1 || single[0] != "192.168.1.10" {
		t.Errorf("/32 应只返回单主机: %v %v", single, err)
	}

	pair, _, err := common.IPv4SubnetHosts("192.168.1.10/31", 65534)
	if err != nil || len(pair) != 2 {
		t.Errorf("/31 应返回两个地址: %v %v", pair, err)
	}

	if _, _, err := common.IPv4SubnetHosts("192.168.1.0/24", 100); err == nil {
		t.Error("超过调用方上限时应报错")
	}
}

func TestSubnetHelpers(t *testing.T) {
	if got := common.SubnetBroadcast("192.168.1.74", 24); got != "192.168.1.255" {
		t.Errorf("SubnetBroadcast /24 = %q", got)
	}

	if got := common.SubnetBroadcast("10.1.5.7", 22); got != "10.1.7.255" {
		t.Errorf("SubnetBroadcast /22 = %q", got)
	}

	if got := common.SubnetBroadcast("fe80::1", 64); got != "" {
		t.Errorf("IPv6 不应生成 v4 广播地址: %q", got)
	}

	if !common.SubnetContains("10.0.0.0/16", "10.0.99.1") {
		t.Error("10.0.99.1 应位于 10.0.0.0/16")
	}

	if common.SubnetContains("10.0.0.0/16", "11.0.0.1") {
		t.Error("11.0.0.1 不应位于 10.0.0.0/16")
	}
}

func TestSubnetWithinInterface(t *testing.T) {
	wide := common.InterfaceSelection{Name: "en0", IPv4: "10.1.2.3", PrefixLen: 16}

	if !common.SubnetWithinInterface("10.1.9.0/24", wide) {
		t.Error("直连 /16 下的 /24 应判为同广播域")
	}

	if common.SubnetWithinInterface("10.2.0.0/24", wide) {
		t.Error("跨网段 /24 不应判为同广播域")
	}

	narrow := common.InterfaceSelection{Name: "en0", IPv4: "192.168.1.74", PrefixLen: 24}

	if common.SubnetWithinInterface("192.168.0.0/16", narrow) {
		t.Error("比直连掩码更宽的网段不应判为完全同广播域")
	}

	if !common.SubnetWithinInterface("192.168.1.0/24", narrow) {
		t.Error("同一 /24 应判为同广播域")
	}
}
