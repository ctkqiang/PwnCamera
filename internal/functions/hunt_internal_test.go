package functions

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/common"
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

// TestHuntHeadlineAuthPanel 需认证面板必须与普通面板区分开。
func TestHuntHeadlineAuthPanel(t *testing.T) {
	service := huntService{Protocol: "http", Kinds: []string{httpcam.KindPanel}, Auth: "basic"}

	if got := huntHeadline(service); got != "HTTP 面板（需认证）" {
		t.Errorf("需认证面板标题错误: %q", got)
	}

	if huntIsCamera(service) {
		t.Errorf("仅有登录页的面板不能算摄像头")
	}

	media := huntService{Protocol: "http", Kinds: []string{httpcam.KindPanel, httpcam.KindMJPEG}}
	if !huntIsCamera(media) {
		t.Errorf("MJPEG 面板应算摄像头")
	}
}

// TestInspectHuntServiceKeepsAuthPanel 回归测试：
// 摄像头 / NVR 的 Web UI 常对所有路径回 401，指纹拿不到时不能直接丢弃。
func TestInspectHuntServiceKeepsAuthPanel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("WWW-Authenticate", `Basic realm="camera"`)
		writer.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	raw := strings.TrimPrefix(server.URL, "http://")
	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		t.Fatalf("解析测试服务地址失败: %v", err)
	}

	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("解析端口失败: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	service := inspectHuntService(ctx, host, port, nil, huntOptions{Timeout: 300 * time.Millisecond})
	if service == nil {
		t.Fatal("需认证面板不应被丢弃")
	}

	if service.Auth != "basic" {
		t.Errorf("认证方式应为 basic，实际 %q", service.Auth)
	}

	if huntIsCamera(*service) {
		t.Errorf("仅有登录页的面板不能算摄像头")
	}

	if headline := huntHeadline(*service); !strings.Contains(headline, "需认证") {
		t.Errorf("标题应提示需认证，实际 %q", headline)
	}
}

// TestHuntInterfaceLabelAlwaysUsesNetwork24 接口掩码缺失时也要给出 /24 标签。
func TestHuntInterfaceLabelAlwaysUsesNetwork24(t *testing.T) {
	label := huntInterfaceLabel(common.InterfaceSelection{Name: "wlan0", IPv4: "192.168.1.117"})
	if label != "wlan0 192.168.1.0/24" {
		t.Errorf("接口标签错误: %q", label)
	}
}

func TestHuntProprietaryAndBroadcastOptions(t *testing.T) {
	options, _, err := parseHuntOptions([]string{"192.168.1.10", "--mdns", "--ssdp", "--no-proprietary"})
	if err != nil {
		t.Fatalf("解析新开关失败: %v", err)
	}

	if !options.MDNS || !options.SSDP || !options.NoProprietary {
		t.Errorf("开关状态异常: %+v", options)
	}

	xmeye := huntService{Host: "192.168.1.10", Port: 34567, Protocol: "dvrip", Kinds: []string{"xmeye"}}
	if got := huntHeadline(xmeye); !strings.Contains(got, "XMEye") {
		t.Errorf("雄迈标题异常: %q", got)
	}
	if !huntIsCamera(xmeye) {
		t.Error("雄迈 DVRIP 服务应判为摄像头")
	}

	dahua := huntService{Host: "192.168.1.11", Port: 37777, Protocol: "dhip", Kinds: []string{"dahua"}}
	if got := huntHeadline(dahua); !strings.Contains(got, "大华") {
		t.Errorf("大华标题异常: %q", got)
	}
	if cmd := huntNextCommand(dahua); !strings.Contains(cmd, "--vendor Dahua") {
		t.Errorf("大华下一步建议异常: %q", cmd)
	}
}
