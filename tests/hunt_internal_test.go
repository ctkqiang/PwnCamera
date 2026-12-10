package tests

import (
	"context"
	. "github.com/ctkqiang/pwncamera/internal/functions"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/discovery"
	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
)

func TestParseHuntOptionsDefaults(t *testing.T) {
	options, _, err := ParseHuntOptions(nil)
	if err != nil {
		t.Fatalf("默认参数不应报错: %v", err)
	}

	if options.Threads != HuntDefaultThreads {
		t.Errorf("默认并发应为 %d，实际 %d", HuntDefaultThreads, options.Threads)
	}

	if options.Timeout != HuntDefaultTimeout {
		t.Errorf("默认超时应为 %s，实际 %s", HuntDefaultTimeout, options.Timeout)
	}

	if len(options.Ports) != len(BaseHuntPorts) {
		t.Errorf("默认端口数应为 %d，实际 %d", len(BaseHuntPorts), len(options.Ports))
	}

	if options.Target != "" || options.JSON || options.Deep {
		t.Errorf("默认开关异常: %+v", options)
	}
}

func TestParseHuntOptionsPorts(t *testing.T) {
	options, _, err := ParseHuntOptions([]string{"--ports", "554,8554,18080"})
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
	options, _, err := ParseHuntOptions([]string{"--deep"})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	if len(options.Ports) <= len(BaseHuntPorts) {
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
		{"--no-onvif", "--no-rtsp", "--no-http", "--no-proprietary", "--no-broadcast", "--no-miio", "--no-neighbor"},
		{"--target", "192.168.1.0/24", "192.168.1.1"},
		{"a", "b"},
		{"--ports", "not-a-port"},
		{"--ports", "9999-1"},
	}

	for _, arguments := range cases {
		if _, _, err := ParseHuntOptions(arguments); err == nil {
			t.Errorf("参数 %v 应报错", arguments)
		}
	}
}

func TestParseHuntOptionsTarget(t *testing.T) {
	options, _, err := ParseHuntOptions([]string{"en0", "--json", "--all-http", "-v"})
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
	hosts, label, err := HuntHosts(HuntOptions{Target: "192.168.1.10"})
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
	hosts, label, err := HuntHosts(HuntOptions{Target: "10.0.0.0/24"})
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
	SortHosts(hosts)

	want := []string{"192.168.1.2", "192.168.1.9", "192.168.1.10", "192.168.1.100"}
	for index, host := range want {
		if hosts[index] != host {
			t.Fatalf("排序错误: %v", hosts)
		}
	}
}

func TestHuntHostsHonorsExplicitLargeSubnet(t *testing.T) {
	// 显式 CIDR 是用户的授权声明，不能再偷偷收紧到 /24：
	// 商场 /16 里 500 台摄像头正是靠这一步才进入扫描列表。
	hosts, label, err := HuntHosts(HuntOptions{Target: "10.0.0.0/16"})
	if err != nil {
		t.Fatalf("解析 /16 失败: %v", err)
	}

	if label != "10.0.0.0/16" {
		t.Errorf("显式 /16 应完整展开，实际 %q", label)
	}

	if len(hosts) != 65534 {
		t.Errorf("/16 应有 65534 台可用主机，实际 %d", len(hosts))
	}

	if hosts[0] != "10.0.0.1" || hosts[65533] != "10.0.255.254" {
		t.Errorf("主机边界错误: 首 %s 尾 %s", hosts[0], hosts[len(hosts)-1])
	}
}

func TestHuntHostsRejectsTooLargeSubnet(t *testing.T) {
	if _, _, err := HuntHosts(HuntOptions{Target: "10.0.0.0/8"}); err == nil {
		t.Fatal("/8 超过单次扫描上限，应报错而不是静默截断")
	}
}

func TestHuntSubnetForInterface(t *testing.T) {
	wideMask := common.InterfaceSelection{Name: "en0", IPv4: "10.1.2.3", PrefixLen: 16}

	scanned, hint, err := HuntSubnetForInterface(wideMask, "10.1.0.0/16", false)
	if err != nil {
		t.Fatalf("默认模式解析失败: %v", err)
	}

	if scanned != "10.1.2.0/24" || !strings.Contains(hint, "--wide") {
		t.Errorf("大掩码默认应收紧到 /24 并提示 --wide，实际 %q / %q", scanned, hint)
	}

	scanned, hint, err = HuntSubnetForInterface(wideMask, "10.1.0.0/16", true)
	if err != nil || scanned != "10.1.0.0/16" || hint != "" {
		t.Errorf("--wide 应完整展开 /16，实际 %q / %q / %v", scanned, hint, err)
	}

	normal := common.InterfaceSelection{Name: "wlan0", IPv4: "192.168.1.74", PrefixLen: 24}
	scanned, hint, err = HuntSubnetForInterface(normal, "192.168.1.0/24", false)
	if err != nil || scanned != "192.168.1.0/24" || hint != "" {
		t.Errorf("/24 应原样扫描，实际 %q / %q / %v", scanned, hint, err)
	}

	// /22 是商场常见分区：默认就该按真实掩码扫，而不是退回 /24。
	zone := common.InterfaceSelection{Name: "wlan0", IPv4: "10.10.5.7", PrefixLen: 22}
	scanned, hint, err = HuntSubnetForInterface(zone, "10.10.4.0/22", false)
	if err != nil || scanned != "10.10.4.0/22" || hint != "" {
		t.Errorf("/22 应完整扫描，实际 %q / %q / %v", scanned, hint, err)
	}

	huge := common.InterfaceSelection{Name: "wlan0", IPv4: "10.1.2.3", PrefixLen: 8}
	if _, _, err := HuntSubnetForInterface(huge, "10.0.0.0/8", true); err == nil {
		t.Error("超过 /16 的网段即使 --wide 也应拒绝")
	}
}

func TestHuntHeadline(t *testing.T) {
	onvif := HuntService{Protocol: "onvif", App: "摄像头面板（通用指纹）"}
	if got := HuntHeadline(onvif); got != "ONVIF 设备" {
		t.Errorf("ONVIF 标题错误: %q", got)
	}

	panel := HuntService{Protocol: "http", Kinds: []string{httpcam.KindPanel}}
	if got := HuntHeadline(panel); got != "HTTP 面板" {
		t.Errorf("面板标题错误: %q", got)
	}

	media := HuntService{Protocol: "http", Kinds: []string{httpcam.KindPanel, httpcam.KindMJPEG}}
	if got := HuntHeadline(media); got != "摄像头媒体服务" {
		t.Errorf("媒体标题错误: %q", got)
	}
}

func TestHuntNextCommand(t *testing.T) {
	onvif := HuntService{Host: "192.168.1.10", Protocol: "onvif"}
	if command := HuntNextCommand(onvif); !strings.Contains(command, "pwncamera scan") {
		t.Errorf("ONVIF 下一步应给出 scan，实际 %q", command)
	}

	rtspService := HuntService{Host: "192.168.1.10", Protocol: "rtsp", Kinds: []string{"rtsp"}}
	if command := HuntNextCommand(rtspService); !strings.Contains(command, "rtsp banner") {
		t.Errorf("RTSP 下一步错误: %q", command)
	}

	media := HuntService{Host: "192.168.1.10", Protocol: "http", Kinds: []string{httpcam.KindMJPEG}, Media: []string{"http://192.168.1.10:8080/video"}}
	if command := HuntNextCommand(media); !strings.Contains(command, "/video") {
		t.Errorf("媒体下一步错误: %q", command)
	}

	panel := HuntService{Host: "192.168.1.10", Protocol: "http", Kinds: []string{httpcam.KindPanel}}
	if command := HuntNextCommand(panel); command != "" {
		t.Errorf("普通面板不应给下一步命令，实际 %q", command)
	}
}

func TestDefaultHuntPortsSortedUnique(t *testing.T) {
	ports := DefaultHuntPorts(false)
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
	_, done, err := ParseHuntOptions([]string{"--help"})
	if err != nil {
		t.Fatalf("--help 不应报错: %v", err)
	}

	if !done {
		t.Fatal("--help 应返回 done=true，避免继续执行狩猎")
	}
}

// TestHuntHeadlineAuthPanel 需认证面板必须与普通面板区分开。
func TestHuntHeadlineAuthPanel(t *testing.T) {
	service := HuntService{Protocol: "http", Kinds: []string{httpcam.KindPanel}, Auth: "basic"}

	if got := HuntHeadline(service); got != "HTTP 面板（需认证）" {
		t.Errorf("需认证面板标题错误: %q", got)
	}

	if HuntIsCamera(service) {
		t.Errorf("仅有登录页的面板不能算摄像头")
	}

	media := HuntService{Protocol: "http", Kinds: []string{httpcam.KindPanel, httpcam.KindMJPEG}}
	if !HuntIsCamera(media) {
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

	service := InspectHuntService(ctx, host, port, nil, HuntOptions{Timeout: time.Second})
	if service == nil {
		t.Fatal("需认证面板不应被丢弃")
	}

	if service.Auth != "basic" {
		t.Errorf("认证方式应为 basic，实际 %q", service.Auth)
	}

	if HuntIsCamera(*service) {
		t.Errorf("仅有登录页的面板不能算摄像头")
	}

	if headline := HuntHeadline(*service); !strings.Contains(headline, "需认证") {
		t.Errorf("标题应提示需认证，实际 %q", headline)
	}
}

// TestHuntInterfaceLabelAlwaysUsesNetwork24 接口掩码缺失时也要给出 /24 标签。
func TestHuntInterfaceLabelAlwaysUsesNetwork24(t *testing.T) {
	label := HuntInterfaceLabel(common.InterfaceSelection{Name: "wlan0", IPv4: "192.168.1.117"})
	if label != "wlan0 192.168.1.0/24" {
		t.Errorf("接口标签错误: %q", label)
	}
}

func TestHuntProprietaryAndBroadcastOptions(t *testing.T) {
	options, _, err := ParseHuntOptions([]string{"192.168.1.10", "--mdns", "--ssdp", "--no-proprietary"})
	if err != nil {
		t.Fatalf("解析新开关失败: %v", err)
	}

	if !options.MDNS || !options.SSDP || !options.NoProprietary {
		t.Errorf("开关状态异常: %+v", options)
	}

	xmeye := HuntService{Host: "192.168.1.10", Port: 34567, Protocol: "dvrip", Kinds: []string{"xmeye"}}
	if got := HuntHeadline(xmeye); !strings.Contains(got, "XMEye") {
		t.Errorf("雄迈标题异常: %q", got)
	}
	if !HuntIsCamera(xmeye) {
		t.Error("雄迈 DVRIP 服务应判为摄像头")
	}

	dahua := HuntService{Host: "192.168.1.11", Port: 37777, Protocol: "dhip", Kinds: []string{"dahua"}}
	if got := HuntHeadline(dahua); !strings.Contains(got, "大华") {
		t.Errorf("大华标题异常: %q", got)
	}
	if cmd := HuntNextCommand(dahua); !strings.Contains(cmd, "--vendor Dahua") {
		t.Errorf("大华下一步建议异常: %q", cmd)
	}
}

// TestParseHuntOptionsDiscoveryDefaults 钉住「默认就扫全协议」的现场修复：
// 只做 TCP 扫描会漏掉只连云端、不开放端口的米家 / 商场摄像头。
func TestParseHuntOptionsDiscoveryDefaults(t *testing.T) {
	options, _, err := ParseHuntOptions(nil)
	if err != nil {
		t.Fatalf("默认参数不应报错: %v", err)
	}

	if !options.MDNS || !options.SSDP || !options.ONVIFDiscovery || !options.MIIO {
		t.Errorf("组播/广播发现应默认开启: %+v", options)
	}

	if !options.Neighbor {
		t.Error("邻居发现应默认开启")
	}

	if options.Wide || options.Inventory {
		t.Errorf("--wide / --inventory 默认应关闭: %+v", options)
	}
}

func TestParseHuntOptionsDiscoveryDisables(t *testing.T) {
	options, _, err := ParseHuntOptions([]string{"--no-broadcast", "--no-miio", "--no-neighbor"})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	if options.MDNS || options.SSDP || options.ONVIFDiscovery || options.MIIO || options.Neighbor {
		t.Errorf("关闭开关未生效: %+v", options)
	}

	wide, _, err := ParseHuntOptions([]string{"--wide", "--inventory"})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	if !wide.Wide || !wide.Inventory {
		t.Errorf("--wide / --inventory 未生效: %+v", wide)
	}
}

func TestOnvifDeviceToHuntService(t *testing.T) {
	device := model.DiscoveryDevice{
		Host:     "10.0.0.8",
		Port:     80,
		XAddrs:   []string{"http://10.0.0.8/onvif/device_service"},
		Scopes:   []string{"onvif://www.onvif.org/name/Front%20Door", "onvif://www.onvif.org/hardware/DS-2CD"},
		UseHTTPS: false,
	}

	service := OnvifDeviceToHuntService(device)
	if service.Protocol != "onvif" || !ContainsKind(service.Kinds, httpcam.KindONVIF) {
		t.Errorf("WS-Discovery 结果转换错误: %+v", service)
	}

	if service.Host != "10.0.0.8" || service.Port != 80 {
		t.Errorf("地址错误: %+v", service)
	}

	if len(service.Evidence) == 0 || !strings.Contains(service.Evidence[0], "WS-Discovery") {
		t.Errorf("证据应说明来源: %+v", service.Evidence)
	}

	if !HuntIsCamera(service) {
		t.Error("ONVIF 设备应算相机")
	}
}

func TestDiscoveryToHuntServiceMiIO(t *testing.T) {
	service := DiscoveryToHuntService(discovery.Service{
		Source:       "miio",
		Host:         "192.168.1.20",
		Port:         54321,
		Protocol:     "miio",
		Manufacturer: "Xiaomi",
		App:          "Xiaomi 米家设备（miIO，可能是摄像头）",
		Evidence:     []string{"miIO 握手应答 device=0x01020304"},
	})

	if service.Protocol != "miio" || !ContainsKind(service.Kinds, "miio") {
		t.Errorf("miIO 转换错误: %+v", service)
	}

	if service.Vendor != "Xiaomi" {
		t.Errorf("厂商错误: %q", service.Vendor)
	}

	if got := HuntHeadline(service); !strings.Contains(got, "Xiaomi") {
		t.Errorf("miIO 标题错误: %q", got)
	}

	if got := HuntProtocolLabel(service); got != "miIO" {
		t.Errorf("miIO 协议标签错误: %q", got)
	}

	if !HuntIsCamera(service) {
		t.Error("米家设备应作为摄像头候选列出")
	}
}

func TestBuildHuntInventoryMergesSources(t *testing.T) {
	inventory := BuildHuntInventory(
		[]string{"192.168.1.20", "192.168.1.21"},
		[]discovery.Neighbor{
			{IP: "192.168.1.20", MAC: "34:CE:00:11:22:33", Complete: true},
			{IP: "192.168.1.21", MAC: "", Complete: false},
		},
		map[string][]int{"192.168.1.21": {80, 554}},
		[]HuntService{
			{Host: "192.168.1.21", Port: 554, Protocol: "rtsp", Kinds: []string{"rtsp"}},
		},
	)

	if len(inventory) != 2 {
		t.Fatalf("应合并出 2 台主机，实际 %+v", inventory)
	}

	byHost := make(map[string]HuntHost, len(inventory))
	for _, host := range inventory {
		byHost[host.Host] = host
	}

	xiaomi := byHost["192.168.1.20"]
	if !strings.Contains(xiaomi.Vendor, "Xiaomi") || xiaomi.MAC != "34:ce:00:11:22:33" {
		t.Errorf("小米 OUI 未识别: %+v", xiaomi)
	}

	rtspHost := byHost["192.168.1.21"]
	if len(rtspHost.Ports) != 2 || rtspHost.Ports[0] != 80 || rtspHost.Ports[1] != 554 {
		t.Errorf("开放端口未合并排序: %+v", rtspHost.Ports)
	}

	if len(rtspHost.Services) == 0 || rtspHost.Services[0] != "RTSP 服务" {
		t.Errorf("服务标签未合并: %+v", rtspHost.Services)
	}
}

func TestHuntScopeContains(t *testing.T) {
	scope := HuntScope{Subnets: []string{"10.0.0.0/16"}}
	if !scope.Contains("10.0.7.8") {
		t.Error("10.0.7.8 应在 10.0.0.0/16 内")
	}

	if scope.Contains("11.0.0.1") {
		t.Error("11.0.0.1 不应在扫描范围内")
	}

	single := HuntScope{Hosts: []string{"192.168.1.9"}}
	if !single.Contains("192.168.1.9") || single.Contains("192.168.1.10") {
		t.Error("单主机范围过滤错误")
	}
}

func TestMergeHuntHosts(t *testing.T) {
	merged := MergeHuntHosts(
		[]string{"192.168.1.10", "192.168.1.2"},
		[]string{"192.168.1.2", "192.168.1.100"},
	)

	want := []string{"192.168.1.2", "192.168.1.10", "192.168.1.100"}
	if len(merged) != len(want) {
		t.Fatalf("合并结果 = %v，期望 %v", merged, want)
	}

	for index, host := range want {
		if merged[index] != host {
			t.Errorf("第 %d 台 = %s，期望 %s", index, merged[index], host)
		}
	}
}

// TestScanHuntHostsPortLevelPool 验证端口级并发扫描：多台主机共用
// 一个端口任务池，命中结果按主机聚合，且 JSON 模式不输出进度。
func TestScanHuntHostsPortLevelPool(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	raw := strings.TrimPrefix(server.URL, "http://")
	_, portText, err := net.SplitHostPort(raw)
	if err != nil {
		t.Fatalf("解析测试服务地址失败: %v", err)
	}

	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("解析端口失败: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	openPorts := ScanHuntHosts(ctx,
		[]string{"127.0.0.1", "127.0.0.2", "127.0.0.3"},
		HuntOptions{Ports: []int{port}, Timeout: time.Second, Threads: 4, JSON: true})

	if len(openPorts) != 1 {
		t.Fatalf("应只有 127.0.0.1 有开放端口，实际 %+v", openPorts)
	}

	ports, ok := openPorts["127.0.0.1"]
	if !ok || len(ports) != 1 || ports[0] != port {
		t.Errorf("127.0.0.1 开放端口错误: %+v", openPorts)
	}
}

func TestHuntVendorCandidates(t *testing.T) {
	inventory := []HuntHost{
		{Host: "192.168.1.20", MAC: "34:ce:00:11:22:33", Vendor: "Xiaomi（小米 / 米家）"},
		{Host: "192.168.1.21", MAC: "00:40:8c:11:22:33", Vendor: "Axis（安讯士）", Services: []string{"ONVIF 设备"}},
		{Host: "192.168.1.22"},
	}

	candidates := HuntVendorCandidates(inventory)
	if len(candidates) != 1 || candidates[0].Host != "192.168.1.20" {
		t.Fatalf("只应保留无协议指纹的厂商候选，实际 %+v", candidates)
	}
}

func TestParseHuntOptionsGrabAndPlay(t *testing.T) {
	options, _, err := ParseHuntOptions([]string{"--grab", "--grab-dir", "/tmp/pwncamera-grab", "--play"})
	if err != nil {
		t.Fatalf("解析抓帧/播放参数失败: %v", err)
	}

	if !options.Grab || options.GrabDir != "/tmp/pwncamera-grab" || !options.Play {
		t.Errorf("抓帧/播放开关未生效: %+v", options)
	}

	if _, _, err := ParseHuntOptions([]string{"--grab-dir", "/tmp/x"}); err == nil {
		t.Error("--grab-dir 单独使用应报错")
	}

	if _, _, err := ParseHuntOptions([]string{"--play", "--json"}); err == nil {
		t.Error("--play 与 --json 同用应报错")
	}
}

func TestIsPhoneCameraService(t *testing.T) {
	phones := []HuntService{
		{App: "IP Webcam（Android 摄像头应用）"},
		{App: "DroidCam（Android 摄像头应用）", Kinds: []string{"droidcam"}},
		{App: "Iriun Webcam（手机摄像头应用）"},
		{App: "EpocCam（手机摄像头应用）"},
		{App: "Camo（手机摄像头应用）"},
		{App: "CameraFi（手机摄像头应用）"},
		{Title: "手机摄像头"},
	}

	for _, service := range phones {
		if !IsPhoneCameraService(service) {
			t.Errorf("应识别为手机摄像头: %+v", service)
		}
	}

	nonPhones := []HuntService{
		{App: "ONVIF 设备（WS-Discovery）"},
		{App: "摄像头面板（通用指纹）", Title: "Network Camera"},
		{Protocol: "rtsp"},
	}

	for _, service := range nonPhones {
		if IsPhoneCameraService(service) {
			t.Errorf("不应识别为手机摄像头: %+v", service)
		}
	}
}

func TestFirstHuntPlayableURLPrefersPhoneCamera(t *testing.T) {
	Services := []HuntService{
		{Host: "192.168.1.10", App: "ONVIF 设备", Media: []string{"http://192.168.1.10/onvif"}},
		{Host: "192.168.1.20", App: "IP Webcam（Android 摄像头应用）", Media: []string{"http://192.168.1.20:8080/video"}},
	}

	if got := FirstHuntPlayableURL(Services); got != "http://192.168.1.20:8080/video" {
		t.Errorf("应优先手机摄像头媒体，实际 %q", got)
	}

	if got := FirstHuntPlayableURL([]HuntService{{Media: []string{"rtsp://192.168.1.10/stream"}}}); got != "" {
		t.Errorf("非 HTTP 媒体不应返回，实际 %q", got)
	}
}

func TestGrabHuntMediaWritesFrame(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xFF, 0xD9}

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "image/jpeg")
		_, _ = writer.Write(jpeg)
	}))
	defer server.Close()

	directory := t.TempDir()

	Services := []HuntService{
		{
			Host:     "127.0.0.1",
			Port:     18080,
			Protocol: "http",
			Kinds:    []string{httpcam.KindMJPEG},
			Media:    []string{server.URL + "/video"},
		},
		{Host: "192.168.1.99", Port: 80, Protocol: "http", Kinds: []string{httpcam.KindPanel}},
	}

	result := GrabHuntMedia(context.Background(), Services,
		HuntOptions{Grab: true, GrabDir: directory, JSON: true})

	if len(result) != 2 {
		t.Fatalf("结果数量不应变化: %+v", result)
	}

	if result[0].Snapshot == "" {
		t.Fatal("抓到帧的服务应带 Snapshot 路径")
	}

	saved, err := os.ReadFile(result[0].Snapshot)
	if err != nil {
		t.Fatalf("读取快照失败: %v", err)
	}

	if !strings.HasPrefix(result[0].Snapshot, directory) {
		t.Errorf("快照应写入指定目录: %q", result[0].Snapshot)
	}

	if string(saved) != string(jpeg) {
		t.Errorf("快照内容不一致: %d 字节", len(saved))
	}

	if result[1].Snapshot != "" {
		t.Errorf("没有媒体地址的服务不应生成快照: %+v", result[1])
	}
}

func TestHuntGrabPathSanitizesHost(t *testing.T) {
	path := HuntGrabPath("/tmp/grabs", "../../etc/passwd", 8080, "png")
	if strings.Contains(path, "..") || !strings.HasSuffix(path, ".png") {
		t.Errorf("路径不安全或扩展名错误: %q", path)
	}

	if strings.Contains(filepath.Base(path), "/") {
		t.Errorf("文件名不应包含路径分隔符: %q", path)
	}

	if got := SanitizeGrabName(""); got != "device" {
		t.Errorf("空主机名应兜底为 device，实际 %q", got)
	}
}

func TestPlayHuntMediaWithoutMedia(t *testing.T) {
	if err := PlayHuntMedia(context.Background(), []HuntService{{Host: "192.168.1.10"}}); err == nil {
		t.Fatal("没有 HTTP 媒体时应报错")
	}
}

func TestPlayHuntMediaRequiresFFplay(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	Services := []HuntService{{Host: "127.0.0.1", Media: []string{"http://127.0.0.1:8080/video"}}}
	err := PlayHuntMedia(context.Background(), Services)
	if err == nil || !strings.Contains(err.Error(), "ffplay") {
		t.Fatalf("缺少 ffplay 时应给出安装提示，实际 %v", err)
	}
}

func TestWriteHuntHTMLReportSelfContained(t *testing.T) {
	directory := t.TempDir()
	snapshot := filepath.Join(directory, "snapshot.jpg")
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xFF, 0xD9}

	if err := os.WriteFile(snapshot, jpeg, 0o640); err != nil {
		t.Fatalf("写入测试快照失败: %v", err)
	}

	data := HuntReportData{
		Services: []HuntService{
			{
				Host:     "192.168.1.23",
				Port:     8080,
				Protocol: "http",
				App:      `<script>alert(1)</script>IP Webcam`,
				Title:    `Front "<Door>"`,
				Kinds:    []string{"panel", "mjpeg"},
				Media:    []string{"http://192.168.1.23:8080/video", "javascript:alert(2)"},
				Evidence: []string{`GET / → 200 <b>not html</b>`},
				Snapshot: snapshot,
			},
		},
		Inventory: []HuntHost{
			{Host: "192.168.1.23", MAC: "34:ce:00:11:22:33", Vendor: "Xiaomi", Ports: []int{8080}, Services: []string{"IP Webcam"}},
		},
		CandidateHosts: 254,
		ScannedHosts:   12,
		OpenPorts:      map[string][]int{"192.168.1.23": {8080}},
		Elapsed:        3 * time.Second,
		Label:          "en0 192.168.1.0/24",
		Neighbor:       "12/254 台 IPv4 主机在线",
	}

	path, err := WriteHuntHTMLReport(filepath.Join(directory, "report.html"), data)
	if err != nil {
		t.Fatalf("生成 HTML 报告失败: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 HTML 报告失败: %v", err)
	}

	text := string(content)

	if !strings.Contains(text, "data:image/jpeg;base64,") {
		t.Error("报告应内嵌快照 data URI")
	}

	if !strings.Contains(text, "http://192.168.1.23:8080/video") {
		t.Error("报告应保留合法媒体链接")
	}

	if strings.Contains(text, "javascript:alert(2)") {
		t.Error("报告不应保留 javascript: 链接")
	}

	if strings.Contains(text, "<script>alert(1)</script>") {
		t.Error("设备自报文本必须被 HTML 转义")
	}

	if !strings.Contains(text, "&lt;script&gt;") {
		t.Error("转义后的设备文本应出现在报告里")
	}

	if !strings.Contains(text, "en0 192.168.1.0/24") || !strings.Contains(text, "12/254") {
		t.Error("报告应包含目标与邻居发现摘要")
	}

	if strings.Contains(text, "http://") == false {
		t.Error("报告缺少链接")
	}

	// 单文件报告不能依赖外部静态资源。
	for _, external := range []string{"<link rel=", "src=\"http", "src='http"} {
		if strings.Contains(text, external) {
			t.Errorf("报告不应引用外部资源: %q", external)
		}
	}
}

func TestHuntReportPath(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())

	auto := HuntReportPath("auto", "en0 192.168.1.0/24")
	if !strings.HasSuffix(auto, ".html") || !strings.Contains(auto, "reports") {
		t.Errorf("auto 报告路径错误: %q", auto)
	}

	directory := t.TempDir()
	inside := HuntReportPath(directory, "10.0.0.0/16")
	if filepath.Dir(inside) != directory || !strings.HasSuffix(inside, ".html") {
		t.Errorf("目录报告路径错误: %q", inside)
	}

	file := filepath.Join(directory, "custom.html")
	if got := HuntReportPath(file, "x"); got != file {
		t.Errorf("显式文件路径应被尊重: %q", got)
	}

	noExt := filepath.Join(directory, "reports")
	if got := HuntReportPath(noExt, "x"); filepath.Dir(got) != noExt {
		t.Errorf("无扩展名路径应按目录处理: %q", got)
	}
}

func TestParseHuntOptionsReportImpliesGrab(t *testing.T) {
	options, _, err := ParseHuntOptions([]string{"--report", "auto"})
	if err != nil {
		t.Fatalf("解析 --report 失败: %v", err)
	}

	if options.Report != "auto" || !options.Grab {
		t.Errorf("--report 应隐含 --grab: %+v", options)
	}

	if _, _, err := ParseHuntOptions([]string{"--report", "auto", "--json"}); err != nil {
		t.Errorf("--report 可与 --json 同用: %v", err)
	}
}
