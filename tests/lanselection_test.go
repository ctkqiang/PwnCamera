package tests

import "testing"

import . "github.com/ctkqiang/pwncamera/internal/network/common"

func TestSelectLANInterfacePrefersPhysicalDefaultRoute(t *testing.T) {
	selections := []InterfaceSelection{
		{Name: "bridge0", IPv4: "192.168.3.1", PrefixLen: 24},
		{Name: "en0", IPv4: "192.168.1.74", PrefixLen: 24},
		{Name: "rmnet1", IPv4: "10.55.0.2", PrefixLen: 30},
	}

	got := SelectLANInterface(selections, "192.168.1.74")
	if got.Name != "en0" {
		t.Errorf("应选择默认路由物理网卡 en0，实际 %+v", got)
	}
}

func TestSelectLANInterfaceSkipsBridgeWhenPhysicalExists(t *testing.T) {
	// macOS Internet Sharing 的 bridge0 常排在 en0 前面；旧实现按名字
	// 排序会先选中 bridge0，默认 hunt 直接扫错网段。
	selections := []InterfaceSelection{
		{Name: "bridge0", IPv4: "192.168.3.1", PrefixLen: 24},
		{Name: "en0", IPv4: "192.168.1.74", PrefixLen: 24},
	}

	if got := SelectLANInterface(selections, "192.168.4.1"); got.Name != "en0" {
		t.Errorf("应优先物理网卡，实际 %+v", got)
	}
}

func TestSelectLANInterfaceSkipsDockerAndCellular(t *testing.T) {
	selections := []InterfaceSelection{
		{Name: "docker0", IPv4: "172.17.0.1", PrefixLen: 16},
		{Name: "rmnet0", IPv4: "10.55.0.2", PrefixLen: 30},
		{Name: "wlan0", IPv4: "192.168.1.20", PrefixLen: 24},
	}

	got := SelectLANInterface(selections, "10.55.0.2")
	if got.Name != "wlan0" {
		t.Errorf("应跳过蜂窝与 docker0，实际 %+v", got)
	}
}

func TestSelectLANInterfaceAcceptsCarrierGradeNAT(t *testing.T) {
	// 商场客人 Wi-Fi 常见 100.64.0.0/10（CGNAT），它不是 RFC1918，
	// 但仍然是本机直连的摄像头网段；不能因为不是 10/172/192 就跳过。
	selections := []InterfaceSelection{
		{Name: "wlan0", IPv4: "100.72.5.9", PrefixLen: 16},
		{Name: "rmnet0", IPv4: "10.55.0.2", PrefixLen: 30},
	}

	if got := SelectLANInterface(selections, "10.55.0.2"); got.Name != "wlan0" {
		t.Errorf("应选择 CGNAT 的物理 Wi-Fi，实际 %+v", got)
	}
}

func TestSelectLANInterfaceFallbacks(t *testing.T) {
	// 只有虚拟网桥时仍要返回可用网卡，而不是空。
	onlyBridge := []InterfaceSelection{{Name: "bridge0", IPv4: "192.168.3.1", PrefixLen: 24}}
	if got := SelectLANInterface(onlyBridge, ""); got.Name != "bridge0" {
		t.Errorf("只有 bridge0 时应兜底返回，实际 %+v", got)
	}

	// 只有 IPv6 的网卡作为最后兜底。
	Ipv6Only := []InterfaceSelection{{Name: "en1", IPv6: "fd00::1", IPv6PrefixLen: 64}}
	if got := SelectLANInterface(Ipv6Only, ""); got.Name != "en1" {
		t.Errorf("纯 IPv6 网卡应作为兜底，实际 %+v", got)
	}
}

func TestIsPhysicalLANInterfaceName(t *testing.T) {
	physical := []string{"en0", "enp3s0", "wlan0", "wlp2s0", "eth0"}
	for _, name := range physical {
		if !IsPhysicalLANInterfaceName(name) {
			t.Errorf("%q 应判为物理网卡", name)
		}
	}

	virtual := []string{"bridge0", "ap0", "docker0", "veth1", "utun3", "rmnet0"}
	for _, name := range virtual {
		if IsPhysicalLANInterfaceName(name) {
			t.Errorf("%q 不应判为物理网卡", name)
		}
	}
}
