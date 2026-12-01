package functions

import (
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
)

func TestParseHuntOptionsDefaults(t *testing.T) {
	options, _, err := parseHuntOptions(nil)
	if err != nil {
		t.Fatalf("默认参数不应报错: %v", err)
	}

	if options.Threads != huntDefaultThreads {
		t.Errorf("默认并发应为 %d，实际 %d", huntDefaultThreads, options.Threads)
	}

	if options.Timeout != huntDefaultTimeout {
		t.Errorf("默认超时应为 %s，实际 %s", huntDefaultTimeout, options.Timeout)
	}

	if len(options.Ports) != len(baseHuntPorts) {
		t.Errorf("默认端口数应为 %d，实际 %d", len(baseHuntPorts), len(options.Ports))
	}

	if options.Target != "" || options.JSON || options.Deep {
		t.Errorf("默认开关异常: %+v", options)
	}
}

func TestParseHuntOptionsPorts(t *testing.T) {
	options, _, err := parseHuntOptions([]string{"--ports", "554,8554,18080"})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	want := []int{554, 8554, 18080}
	if len(options.Ports) != len(want) {
		t.Fatalf("端口列表应为 %v，实际 %v", want, options.Ports)
	}

	for index, port := range want {
		if options.Ports[index] != port {
			t.Errorf("第 %d 个端口应为 %d，实际 %d", index, port, options.Ports[index])
		}
	}
}

func TestParseHuntOptionsDeepAddsKnowledgeBasePorts(t *testing.T) {
	options, _, err := parseHuntOptions([]string{"--deep"})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	if len(options.Ports) <= len(baseHuntPorts) {
		t.Fatalf("--deep 应并入知识库端口，实际 %d 个", len(options.Ports))
	}

	for _, want := range []int{554, 8554, 8899} {
		found := false

		for _, port := range options.Ports {
			if port == want {
				found = true
				break
			}
		}

		if !found {
			t.Errorf("--deep 端口列表缺少 %d", want)
		}
	}

	// 去重与排序是 --deep 的基本要求：知识库与默认列表大量重叠。
	for index := 1; index < len(options.Ports); index++ {
		if options.Ports[index-1] >= options.Ports[index] {
			t.Fatalf("端口未去重排序: %v", options.Ports)
		}
	}
}

func TestParseHuntOptionsRejects(t *testing.T) {
	cases := [][]string{
		{"--threads", "0"},
		{"--threads", "999"},
		{"--timeout", "0"},
		{"--timeout", "31"},
		{"--no-onvif", "--no-rtsp", "--no-http"},
		{"--target", "192.168.1.0/24", "192.168.1.1"},
		{"a", "b"},
		{"--ports", "not-a-port"},
		{"--ports", "9999-1"},
	}

	for _, arguments := range cases {
		if _, _, err := parseHuntOptions(arguments); err == nil {
			t.Errorf("参数 %v 应报错", arguments)
		}
	}
}

func TestParseHuntOptionsTarget(t *testing.T) {
	options, _, err := parseHuntOptions([]string{"en0", "--json", "--all-http", "-v"})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	if options.Target != "en0" {
		t.Errorf("目标应为 en0，实际 %q", options.Target)
	}

	if !options.JSON || !options.AllHTTP || !options.Verbose {
		t.Errorf("开关未生效: %+v", options)
	}
}

func TestHuntHostsSingleIP(t *testing.T) {
	hosts, label, err := huntHosts(huntOptions{Target: "192.168.1.10"})
	if err != nil {
		t.Fatalf("解析单 IP 失败: %v", err)
	}

	if len(hosts) != 1 || hosts[0] != "192.168.1.10" {
		t.Errorf("单 IP 应只返回自身，实际 %v", hosts)
	}

	if label != "192.168.1.10" {
		t.Errorf("标签错误: %q", label)
	}
}

func TestHuntHostsCIDRSorted(t *testing.T) {
	// 用 10.0.0.0/24：不会与本机所在网段重合（sweepHosts 会跳过本机地址）。
	hosts, label, err := huntHosts(huntOptions{Target: "10.0.0.0/24"})
	if err != nil {
		t.Fatalf("解析 CIDR 失败: %v", err)
	}

	if len(hosts) != 254 {
		t.Fatalf("/24 应有 254 台主机，实际 %d", len(hosts))
	}

	if hosts[0] != "10.0.0.1" || hosts[len(hosts)-1] != "10.0.0.254" {
		t.Errorf("主机顺序错误: 首 %s 尾 %s", hosts[0], hosts[len(hosts)-1])
	}

	if label != "10.0.0.0/24" {
		t.Errorf("标签错误: %q", label)
	}
}

func TestHuntHostsNumericSort(t *testing.T) {
	hosts := []string{"192.168.1.10", "192.168.1.9", "192.168.1.100", "192.168.1.2"}
	sortHosts(hosts)

	want := []string{"192.168.1.2", "192.168.1.9", "192.168.1.10", "192.168.1.100"}
	for index, host := range want {
		if hosts[index] != host {
			t.Fatalf("排序错误: %v", hosts)
		}
	}
}

func TestHuntHostsTightensLargeNetwork(t *testing.T) {
	// 大于 /24 的网段会被收紧到 /24：一次扫太多主机对现场没有帮助。
	hosts, label, err := huntHosts(huntOptions{Target: "10.0.0.0/16"})
	if err != nil {
		t.Fatalf("解析大网段失败: %v", err)
	}

	if label != "10.0.0.0/24" {
		t.Errorf("大网段应收紧到 /24，实际 %q", label)
	}

	if len(hosts) != 254 {
		t.Errorf("收紧后应有 254 台主机，实际 %d", len(hosts))
	}
}

func TestHuntHeadline(t *testing.T) {
	onvif := huntService{Protocol: "onvif", App: "摄像头面板（通用指纹）"}
	if got := huntHeadline(onvif); got != "ONVIF 设备" {
		t.Errorf("ONVIF 标题错误: %q", got)
	}

	panel := huntService{Protocol: "http", Kinds: []string{httpcam.KindPanel}}
	if got := huntHeadline(panel); got != "HTTP 面板" {
		t.Errorf("面板标题错误: %q", got)
	}

	media := huntService{Protocol: "http", Kinds: []string{httpcam.KindPanel, httpcam.KindMJPEG}}
	if got := huntHeadline(media); got != "摄像头媒体服务" {
		t.Errorf("媒体标题错误: %q", got)
	}
}

func TestHuntNextCommand(t *testing.T) {
	onvif := huntService{Host: "192.168.1.10", Protocol: "onvif"}
	if command := huntNextCommand(onvif); !strings.Contains(command, "pwncamera scan") {
		t.Errorf("ONVIF 下一步应给出 scan，实际 %q", command)
	}

	rtspService := huntService{Host: "192.168.1.10", Protocol: "rtsp", Kinds: []string{"rtsp"}}
	if command := huntNextCommand(rtspService); !strings.Contains(command, "rtsp banner") {
		t.Errorf("RTSP 下一步错误: %q", command)
	}

	media := huntService{Host: "192.168.1.10", Protocol: "http", Kinds: []string{httpcam.KindMJPEG}, Media: []string{"http://192.168.1.10:8080/video"}}
	if command := huntNextCommand(media); !strings.Contains(command, "/video") {
		t.Errorf("媒体下一步错误: %q", command)
	}

	panel := huntService{Host: "192.168.1.10", Protocol: "http", Kinds: []string{httpcam.KindPanel}}
	if command := huntNextCommand(panel); command != "" {
		t.Errorf("普通面板不应给下一步命令，实际 %q", command)
	}
}

func TestDefaultHuntPortsSortedUnique(t *testing.T) {
	ports := defaultHuntPorts(false)
	if len(ports) == 0 {
		t.Fatal("默认端口不能为空")
	}

	seen := make(map[int]bool, len(ports))

	for index, port := range ports {
		if port < 1 || port > 65535 {
			t.Fatalf("非法端口: %d", port)
		}

		if seen[port] {
			t.Fatalf("端口重复: %d", port)
		}

		seen[port] = true

		if index > 0 && ports[index-1] >= port {
			t.Fatalf("端口未排序: %v", ports)
		}
	}
}

// TestParseHuntOptionsHelpStops 回归测试：`hunt --help` 只能打印帮助，
// 不能继续扫描默认网卡所在网段。
func TestParseHuntOptionsHelpStops(t *testing.T) {
	_, done, err := parseHuntOptions([]string{"--help"})
	if err != nil {
		t.Fatalf("--help 不应报错: %v", err)
	}

	if !done {
		t.Fatal("--help 应返回 done=true，避免继续执行狩猎")
	}
}
