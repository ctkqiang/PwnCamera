// discover_internal_test.go 覆盖 discover 的参数解析与 TCP 扫描的目标展开。
//
// 这两块是最容易回归、也最难在真实网络里复现的部分：
// 参数默认值一变就会让「卡住」的手感回来；目标展开错了会扫错网段。
package functions

import (
	"strings"
	"testing"
	"time"
)

func TestParseDiscoverOptionsDefaults(t *testing.T) {
	options, err := parseDiscoverOptions(nil)
	if err != nil {
		t.Fatalf("默认参数不应报错: %v", err)
	}

	if options.Duration != 15*time.Second {
		t.Errorf("默认时长 = %s，期望 15s", options.Duration)
	}

	if options.Round != 3*time.Second {
		t.Errorf("默认单轮窗口 = %s，期望 3s", options.Round)
	}

	if options.Sweep || options.SweepOnly {
		t.Error("默认不应开启扫描兜底")
	}
}

func TestParseDiscoverOptionsFlags(t *testing.T) {
	options, err := parseDiscoverOptions([]string{"en0", "--duration", "0", "--sweep"})
	if err != nil {
		t.Fatalf("合法参数报错: %v", err)
	}

	if options.Interface != "en0" {
		t.Errorf("网卡 = %q", options.Interface)
	}

	if options.Duration != 0 {
		t.Errorf("--duration 0 应表示持续，得到 %s", options.Duration)
	}

	if !options.Sweep {
		t.Error("--sweep 未生效")
	}

	options, err = parseDiscoverOptions([]string{"--sweep-only", "--sweep-target", "10.0.0.0/24"})
	if err != nil {
		t.Fatalf("合法参数报错: %v", err)
	}

	if !options.SweepOnly || options.SweepTarget != "10.0.0.0/24" {
		t.Errorf("--sweep-only/--sweep-target 未生效: %+v", options)
	}

	// 非法值必须被拒绝，而不是静默变成 0 或负数。
	if _, err := parseDiscoverOptions([]string{"--duration", "-1"}); err == nil {
		t.Error("负时长应报错")
	}

	if _, err := parseDiscoverOptions([]string{"--round", "0"}); err == nil {
		t.Error("0 秒单轮窗口应报错")
	}

	if _, err := parseDiscoverOptions([]string{"en0", "wlan0"}); err == nil {
		t.Error("多个网卡参数应报错")
	}
}

func TestSweepHosts(t *testing.T) {
	// 单个 IP：只扫这一台。
	hosts, label, err := sweepHosts("192.168.1.10", "")
	if err != nil {
		t.Fatalf("单 IP 报错: %v", err)
	}

	if len(hosts) != 1 || hosts[0] != "192.168.1.10" || label != "192.168.1.10" {
		t.Fatalf("单 IP 展开错误: %v / %q", hosts, label)
	}

	// /24：254 台主机，排除本机地址。
	hosts, label, err = sweepHosts("192.168.1.0/24", "192.168.1.10")
	if err != nil {
		t.Fatalf("/24 报错: %v", err)
	}

	if label != "192.168.1.0/24" {
		t.Errorf("网段标签 = %q", label)
	}

	if len(hosts) != 253 {
		t.Errorf("/24 排除本机后应有 253 台，得到 %d", len(hosts))
	}

	for _, host := range hosts {
		if host == "192.168.1.10" {
			t.Error("本机地址应被排除")
		}
	}

	if hosts[0] != "192.168.1.1" || hosts[len(hosts)-1] != "192.168.1.254" {
		t.Errorf("主机范围错误: 首 %s 尾 %s", hosts[0], hosts[len(hosts)-1])
	}

	// 小于 /24 的网段不能放大：/16 收紧到 /24。
	hosts, label, err = sweepHosts("10.1.0.0/16", "")
	if err != nil {
		t.Fatalf("/16 报错: %v", err)
	}

	if label != "10.1.0.0/24" || len(hosts) != 254 {
		t.Errorf("/16 应收紧为 /24，得到 %q / %d 台", label, len(hosts))
	}

	// /30：只有 2 台可用主机。
	hosts, _, err = sweepHosts("192.168.5.0/30", "")
	if err != nil {
		t.Fatalf("/30 报错: %v", err)
	}

	if len(hosts) != 2 || hosts[0] != "192.168.5.1" || hosts[1] != "192.168.5.2" {
		t.Errorf("/30 主机错误: %v", hosts)
	}

	// 非法输入。
	for _, target := range []string{"", "not-an-ip", "10.0.0.0/33"} {
		if _, _, err := sweepHosts(target, ""); err == nil {
			t.Errorf("%q 应报错", target)
		}
	}
}

func TestSweepPorts(t *testing.T) {
	ports := sweepPorts()
	if len(ports) == 0 {
		t.Fatal("端口表为空")
	}

	seen := make(map[int]bool, len(ports))
	for _, port := range ports {
		if port <= 0 || port > 65535 {
			t.Errorf("非法端口: %d", port)
		}

		if seen[port] {
			t.Errorf("端口重复: %d", port)
		}

		seen[port] = true
	}

	// 443 必须在表里（HTTPS 摄像头），且被识别为 https。
	if !seen[443] {
		t.Error("端口表缺少 443")
	}

	if !usesHTTPS(443) || usesHTTPS(80) {
		t.Error("usesHTTPS 判定错误")
	}
}

// TestDiscoverUsageDocumentsSweep 保证帮助里始终能看到绕开组播的办法：
// 用户遇到「卡住」时第一件事就是翻 --help。
func TestDiscoverUsageDocumentsSweep(t *testing.T) {
	for _, fragment := range []string{"--sweep", "--duration", "--sweep-target", "--sweep-only"} {
		if !strings.Contains(discoverUsage, fragment) {
			t.Errorf("discoverUsage 缺少 %q", fragment)
		}
	}
}
