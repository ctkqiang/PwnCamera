// hunt.go 实现 `pwncamera hunt`：局域网摄像头狩猎。
//
// 与 discover 的分工：
//   - discover 只回答「网段里有哪些 ONVIF 设备」，协议单一、依赖组播；
//   - hunt 回答「网段里哪些服务像摄像头」：ONVIF、RTSP、HTTP(S) 面板、
//     MJPEG 流、WebRTC 网关（MediaMTX / go2rtc）、手机端 IP 摄像头 App。
//
// 三个现场事实决定了它的形态：
//   - 手机上的 IP Webcam / DroidCam 不是 ONVIF 设备，但确实在往外供流；
//   - 组播在 VPN / Termux / macOS 本地网络权限下经常不可用，所以先做 TCP 扫描；
//   - 只暴露 HTTP 面板的设备没有发现协议，只能靠已知端点做启发式判定，
//     因此每条结果都带证据字符串，能复核「为什么把它算成摄像头」。
package functions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/network/camproto"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/discovery"
	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const (
	// huntDefaultThreads 是主机并发数：/24 网段 19 个端口下通常 10 秒内出结果。
	huntDefaultThreads = 64
	// huntMaxThreads 防止把家用路由器打满。
	huntMaxThreads = 128
	// huntProbeWorkers 是「端口指纹」阶段的并发：每个任务会发多个请求，
	// 比 TCP 探活重，因此并发收紧。
	huntProbeWorkers = 16
	// huntMaxPorts 是单次扫描的端口上限（--deep 会接近这个值）。
	huntMaxPorts = 128
	// huntRTSPTimeout 是 RTSP 确认（OPTIONS）的超时。
	huntRTSPTimeout = 1500 * time.Millisecond
)

// huntONVIFTimeout 是 ONVIF 确认（SOAP）的超时。
var huntONVIFTimeout = time.Duration(constants.ONVIF_PROBE_TIMEOUT * float64(time.Second))

// huntDefaultTimeout 是单次 TCP / HTTP 探测的超时。
const huntDefaultTimeout = time.Second

// baseHuntPorts 是默认端口：覆盖标准摄像机、手机端 IP 摄像头 App、
// WebRTC 网关，以及雄迈/大华私有监控端口。刻意不把 RTSP 知识库的 63 个端口全放进来——
// 那会让一次 /24 扫描从十几秒变成几分钟；需要时用 --deep。
var baseHuntPorts = []int{
	80, 81, 88, 443, // HTTP / HTTPS 面板
	554, 8554, // RTSP
	1984,       // go2rtc
	4747,       // DroidCam
	8000, 8001, // 常见摄像机 HTTP
	8080, 8081, 8088, // 手机端 IP 摄像头 / HLS
	8443,       // HTTPS 面板
	8888, 8889, // MediaMTX HLS / WebRTC
	8899, 9000, // 常见摄像机 HTTP
	9997,  // MediaMTX API
	34567, // 雄迈 / XMEye DVRIP
	37777, // 大华 DHIP 私有协议
}

// deepExtraPorts 是 --deep 额外补的常见摄像头/网关端口。
var deepExtraPorts = []int{
	1935,  // RTMP（MediaMTX）
	3000,  // 常见开发/面板端口
	5000,  // 常见摄像头 HTTP
	8008,  // Chromecast / 面板
	8082,  // 常见摄像头 HTTP
	8090,  // 常见摄像头 HTTP
	8880,  // 常见摄像头 HTTP
	9001,  // 常见摄像头 HTTP
	10080, // 常见摄像头 HTTP
}

// huntOptions 是 hunt 子命令的运行参数。
type huntOptions struct {
	// Target 是网卡名、CIDR 或单个 IP；为空时用默认出口的 /24。
	Target  string
	Ports   []int
	Timeout time.Duration
	Threads int

	NoONVIF       bool
	NoRTSP        bool
	NoHTTP        bool
	NoProprietary bool
	MDNS          bool
	SSDP          bool
	// AllHTTP 把普通 HTTP 面板也列出来，而不只报「像摄像头」的服务。
	AllHTTP bool
	Deep    bool
	JSON    bool
	Verbose bool

	// onvifPorts 是 ONVIF 知识库端口，运行时由 sweepPorts 填充。
	onvifPorts []int
}

// huntService 是一条狩猎结果（一台主机的一个端口）。
type huntService struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Protocol string   `json:"protocol"`
	Scheme   string   `json:"scheme,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
	App      string   `json:"app,omitempty"`
	Title    string   `json:"title,omitempty"`
	Server   string   `json:"server,omitempty"`
	Auth     string   `json:"auth,omitempty"`
	Media    []string `json:"media,omitempty"`
	Streams  []string `json:"streams,omitempty"`
	WebRTC   []string `json:"webrtc,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
}

// Hunt 是 hunt 子命令的实现。
func Hunt(arguments []string) error {
	options, done, err := parseHuntOptions(arguments)
	if err != nil {
		return err
	}

	// 帮助已打印：直接返回，避免 `hunt --help` 真的开始扫网段。
	if done {
		return nil
	}

	ctx, cancel := interruptContext()
	defer cancel()

	if runError := runHunt(ctx, options); runError != nil {
		return runError
	}

	if ctx.Err() != nil {
		return utilities.ErrInterrupted
	}

	return nil
}

// parseHuntOptions 解析参数。
func parseHuntOptions(arguments []string) (huntOptions, bool, error) {
	options := huntOptions{
		Timeout: huntDefaultTimeout,
		Threads: huntDefaultThreads,
	}

	flagSet := NewFlagSet("hunt")

	target := flagSet.String("target", "", "扫描目标（CIDR 或单个 IP），留空用网卡所在 /24")
	portSpec := flagSet.String("ports", "", "只扫描这些端口（逗号分隔，支持区间）")
	timeoutSeconds := flagSet.Int("timeout", int(huntDefaultTimeout/time.Second), "单次探测超时（秒）")
	threads := flagSet.Int("threads", huntDefaultThreads, "主机并发数（上限 128）")
	deep := flagSet.Bool("deep", false, "附加 RTSP / ONVIF 知识库端口（更慢更全）")
	noONVIF := flagSet.Bool("no-onvif", false, "跳过 ONVIF 确认")
	noRTSP := flagSet.Bool("no-rtsp", false, "跳过 RTSP 确认")
	noHTTP := flagSet.Bool("no-http", false, "跳过 HTTP(S) 指纹")
	noProprietary := flagSet.Bool("no-proprietary", false, "跳过雄迈/大华私有协议指纹")
	useMDNS := flagSet.Bool("mdns", false, "追加 mDNS / DNS-SD 摄像头发现")
	useSSDP := flagSet.Bool("ssdp", false, "追加 SSDP / UPnP 摄像头发现")
	allHTTP := flagSet.Bool("all-http", false, "普通 HTTP 面板也列出来")
	jsonOutput := flagSet.Bool("json", false, "以 JSON 输出（适合脚本）")

	verbose := flagSet.Bool("verbose", false, "输出判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出判定依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--target": true, "--ports": true, "--timeout": true, "--threads": true,
	})

	done, err := ParseFlagSet(flagSet, flags, huntUsage)
	if done {
		return options, true, err
	}

	if err != nil {
		return options, true, err
	}

	if len(positional) > 1 {
		return options, false, fmt.Errorf("只接受一个目标（网卡 / CIDR / IP），收到 %d 个：%s",
			len(positional), strings.Join(positional, " "))
	}

	if *target != "" && len(positional) == 1 {
		return options, false, errors.New("--target 与位置参数只能给一个")
	}

	if len(positional) == 1 {
		options.Target = strings.TrimSpace(positional[0])
	} else {
		options.Target = strings.TrimSpace(*target)
	}

	options.NoONVIF = *noONVIF
	options.NoRTSP = *noRTSP
	options.NoHTTP = *noHTTP
	options.NoProprietary = *noProprietary
	options.MDNS = *useMDNS
	options.SSDP = *useSSDP
	options.AllHTTP = *allHTTP
	options.Deep = *deep
	options.JSON = *jsonOutput
	options.Verbose = *verbose
	options.Threads = *threads
	options.Timeout = time.Duration(*timeoutSeconds) * time.Second

	utilities.SetVerbose(*verbose)

	if options.Threads < 1 || options.Threads > huntMaxThreads {
		return options, false, fmt.Errorf("--threads 必须在 1 到 %d 之间", huntMaxThreads)
	}

	if options.Timeout < time.Second || options.Timeout > 30*time.Second {
		return options, false, errors.New("--timeout 必须在 1 到 30 秒之间")
	}

	if options.NoONVIF && options.NoRTSP && options.NoHTTP && !options.MDNS && !options.SSDP {
		return options, false, errors.New("--no-onvif / --no-rtsp / --no-http 不能同时生效")
	}

	if *portSpec != "" {
		ports, portError := PortList(*portSpec)
		if portError != nil {
			return options, false, fmt.Errorf("端口规格无效: %w", portError)
		}

		options.Ports = ports
	} else {
		options.Ports = defaultHuntPorts(*deep)
	}

	if len(options.Ports) == 0 {
		return options, false, errors.New("没有可扫描的端口")
	}

	if len(options.Ports) > huntMaxPorts {
		return options, false, fmt.Errorf("端口太多（%d 个），一次最多 %d 个", len(options.Ports), huntMaxPorts)
	}

	return options, false, nil
}

// defaultHuntPorts 返回默认端口；--deep 时并入知识库端口。
func defaultHuntPorts(deep bool) []int {
	ports := append([]int(nil), baseHuntPorts...)

	if deep {
		ports = append(ports, sweepPorts()...)
		ports = append(ports, deepExtraPorts...)

		if knowledge, err := storage.LoadRtspKnowledgeBase(); err == nil {
			ports = append(ports, knowledge.Ports...)
		}
	}

	seen := make(map[int]bool, len(ports))
	unique := make([]int, 0, len(ports))

	for _, port := range ports {
		if port < 1 || port > 65535 || seen[port] {
			continue
		}

		seen[port] = true
		unique = append(unique, port)
	}

	sort.Ints(unique)

	return unique
}

// runHunt 是狩猎主流程：TCP 探活 → 端口指纹 → 汇总。
func runHunt(ctx context.Context, options huntOptions) error {
	hosts, label, err := huntHosts(options)
	if err != nil {
		return err
	}

	if len(hosts) == 0 {
		return fmt.Errorf("%s 里没有可扫描的主机", label)
	}

	hosts, err = GuardTargetHosts("hunt", "sweep", hosts, label)
	if err != nil {
		return err
	}

	options.onvifPorts = sweepPorts()

	started := time.Now()

	if !options.JSON {
		utilities.Heading("局域网狩猎", label)

		// Termux 双卡场景最常见的「0 结果」原因：默认路由走了蜂窝，
		// 扫描的是运营商网段而不是摄像头所在的 Wi-Fi。
		for _, marker := range []string{"rmnet", "ccmni", "pdp", "wwan", "clat"} {
			if strings.Contains(strings.ToLower(label), marker) {
				utilities.Warn("当前网卡像移动数据出口（%s），可能不是摄像头所在 Wi-Fi", marker)
				utilities.Info("改用 Wi-Fi 网卡：pwncamera hunt wlan0；或指定网段：pwncamera hunt <CIDR>")
				break
			}
		}

		pairs := []utilities.KeyValue{
			{Key: "目标", Value: label},
			{Key: "主机", Value: fmt.Sprintf("%d 台", len(hosts))},
			{Key: "端口", Value: joinInts(options.Ports)},
			{Key: "并发", Value: fmt.Sprintf("%d", options.Threads)},
			{Key: "超时", Value: utilities.FormatDuration(options.Timeout)},
		}

		utilities.Block(pairs, 2)
		utilities.Note("先 TCP 探活，再按端口做 ONVIF / RTSP / HTTP(S) 指纹；输出带证据，便于复核")
	}

	openPorts := scanHuntHosts(ctx, hosts, options)

	if ctx.Err() != nil {
		return nil
	}

	services := probeHuntServices(ctx, openPorts, options)

	if options.MDNS || options.SSDP {
		extra := runHuntBroadcastDiscovery(ctx, options)
		services = mergeHuntServices(services, extra)
	}

	return reportHuntServices(services, len(hosts), openPorts, time.Since(started), label, options)
}

// huntHosts 把目标解析成主机列表与可读标签。
//
// 目标可以是网卡名（en0）、all、CIDR（192.168.1.0/24）或单个 IP。
// 多网卡时逐块扫描并去重，避免只扫了默认出口。
func huntHosts(options huntOptions) ([]string, string, error) {
	target := strings.TrimSpace(options.Target)
	normalizedTarget := common.NormalizeHost(target)

	if target != "" && (strings.Contains(target, "/") || net.ParseIP(normalizedTarget) != nil) {
		localIP := ""

		// 按地址族挑本机地址：CIDR 形式 ParseIP 返回 nil，
		// 必须先看网段族，否则 v6 目标会拿 v4 地址去比对「跳过自己」。
		parsed := net.ParseIP(normalizedTarget)
		isIPv6 := common.IsIPv6Subnet(target) || (parsed != nil && parsed.To4() == nil)

		selection := common.GetLANInterface()
		if isIPv6 {
			localIP = selection.IPv6
		} else {
			localIP = selection.IPv4
		}

		hosts, label, err := sweepHosts(target, localIP)
		if err != nil {
			return nil, "", err
		}

		sortHosts(hosts)

		return hosts, label, nil
	}

	selections, err := resolveHuntInterfaces(target)
	if err != nil {
		return nil, "", err
	}

	seenHosts := make(map[string]bool)
	seenNetworks := make(map[string]bool)
	hosts := make([]string, 0, 256)
	labels := make([]string, 0, len(selections))

	for _, selection := range selections {
		// 固定 /24：接口掩码在 Termux / 部分 Android ROM 上可能缺失或异常，
		// 直接按掩码算会出现空网段或错误 /24；摄像头几乎都在同一 /24。
		// v4 与 v6 各自独立收集：双栈网卡两侧都可能有目标，纯 v6 网卡
		// 也不能因为没有 v4 就整块漏掉。
		labelAdded := false

		collect := func(subnet string, localIP string) error {
			if subnet == "" || seenNetworks[subnet] {
				return nil
			}

			seenNetworks[subnet] = true

			subnetHosts, _, sweepError := sweepHosts(subnet, localIP)
			if sweepError != nil {
				return sweepError
			}

			// 同一网卡的 v4 与 v6 两侧各贡献一个网段，但标签只记一次。
			if !labelAdded {
				labels = append(labels, huntInterfaceLabel(selection))
				labelAdded = true
			}

			for _, host := range subnetHosts {
				if seenHosts[host] {
					continue
				}

				seenHosts[host] = true
				hosts = append(hosts, host)
			}

			return nil
		}

		if err := collect(common.Network24(selection.IPv4), selection.IPv4); err != nil {
			return nil, "", err
		}

		ipv6Subnet := common.FormatInterfaceIPv6Subnet(selection)
		if ipv6Subnet != "" && !seenNetworks[ipv6Subnet] {
			// 前缀过宽（接口常见的 /64）时跳过并给出可执行的下一步，
			// 而不是把整轮狩猎拖进无法枚举的地址空间。
			if common.SubnetPrefixLen(ipv6Subnet) < common.IPv6AutoScanMaxPrefix {
				utilities.Info("网卡 %s 的 IPv6 网段 %s 过宽，已跳过；如需狩猎请用 --target 指定 /%d 以内的 CIDR",
					selection.Name, ipv6Subnet, common.IPv6AutoScanMaxPrefix)
			} else if err := collect(ipv6Subnet, selection.IPv6); err != nil {
				return nil, "", err
			}
		}
	}

	if len(hosts) == 0 {
		return nil, "", errors.New("没有可用的网段，请用 --target 指定 CIDR 或 IP")
	}

	sortHosts(hosts)

	return hosts, strings.Join(labels, " · "), nil
}

// resolveHuntInterfaces 解析网卡参数。
//
// 与 discover 的版本相比刻意不打印「使用默认网卡」的警告：
// --json 模式要求 stdout 只有 JSON，解析阶段不能有任何输出。
func resolveHuntInterfaces(name string) ([]common.InterfaceSelection, error) {
	switch {
	case strings.EqualFold(name, "all"):
		listed, err := common.ListDiscoveryInterfaces()
		if err != nil {
			return nil, fmt.Errorf("枚举网卡失败: %w", err)
		}

		if len(listed) == 0 {
			return nil, errors.New("没有可用的网卡地址（检查是否联网 / 是否只有回环）")
		}

		// all 也跳过蜂窝：手机同时开 Wi-Fi 与移动数据时，扫运营商网段
		// 只会浪费时间（还容易触发运营商侧的风控）。
		lanOnly := make([]common.InterfaceSelection, 0, len(listed))
		for _, selection := range listed {
			if common.IsCellularInterfaceName(selection.Name) {
				continue
			}

			lanOnly = append(lanOnly, selection)
		}

		if len(lanOnly) > 0 {
			return lanOnly, nil
		}

		return listed, nil

	case name == "":
		// 优先 Wi-Fi / 以太网：Termux 上手机默认路由可能指向蜂窝（rmnet），
		// 按默认出口扫描会扫到运营商网段而不是摄像头局域网。
		selection := common.GetLANInterface()
		if selection.IPv4 == "" && selection.IPv6 == "" {
			return nil, errors.New("无法确定局域网网卡地址，请用 --target 指定 CIDR 或 IP")
		}

		return []common.InterfaceSelection{selection}, nil

	default:
		selection := common.ResolveInterfaceSelection(name)
		if selection.IPv4 == "" && selection.IPv6 == "" {
			return nil, fmt.Errorf("无法解析网卡 %q 的地址；可用网卡：%s",
				name, availableInterfaces())
		}

		return []common.InterfaceSelection{selection}, nil
	}
}

// sortHosts 按「IPv4 → IPv6 → 主机名」排序，保证输出稳定。
func sortHosts(hosts []string) {
	sort.Slice(hosts, func(left, right int) bool {
		return hostLess(hosts[left], hosts[right])
	})
}

// hostLess 是主机排序的唯一实现：先按地址族分组（IPv4 在前、IPv6 居中、
// 主机名最后），同族内 IPv4/IPv6 按地址字节比较，主机名按字典序。
//
// 分族是必须的：混在一起比字典序会得到 "10.0.0.10" < "9.9.9.9"
// 这类反直觉结果，报告里的设备顺序会随 IP位数变化而跳动。
func hostLess(left string, right string) bool {
	leftFamily, leftBytes := hostKey(left)
	rightFamily, rightBytes := hostKey(right)

	if leftFamily != rightFamily {
		return leftFamily < rightFamily
	}

	if leftFamily <= hostFamilyIPv6 {
		return bytes.Compare(leftBytes, rightBytes) < 0
	}

	return left < right
}

// 地址族编号：数值越小排序越靠前。
const (
	hostFamilyIPv4 = iota
	hostFamilyIPv6
	hostFamilyName
)

// hostKey 返回地址族与用于比较的规范化字节；主机名族的字节为 nil。
func hostKey(host string) (int, []byte) {
	parsed := net.ParseIP(strings.TrimSpace(host))
	if parsed == nil {
		return hostFamilyName, nil
	}

	if ipv4 := parsed.To4(); ipv4 != nil {
		return hostFamilyIPv4, ipv4
	}

	return hostFamilyIPv6, parsed.To16()
}

// scanHuntHosts 对每台主机做 TCP 探活，返回 host → 开放端口。
func scanHuntHosts(ctx context.Context, hosts []string, options huntOptions) map[string][]int {
	openPorts := make(map[string][]int, len(hosts))
	started := time.Now()

	if !options.JSON {
		utilities.Info("扫描 %d 台主机 × %d 个端口（并发 %d，单次超时 %s）",
			len(hosts), len(options.Ports), options.Threads, utilities.FormatDuration(options.Timeout))

		utilities.StartProgress("准备 TCP 探活...")
		utilities.SetProgressStart()
	}

	tasks := make(chan string)

	var (
		waitGroup sync.WaitGroup
		stateLock sync.Mutex
		completed int
	)

	workers := options.Threads
	if workers > len(hosts) {
		workers = len(hosts)
	}

	waitGroup.Add(workers)

	for worker := 0; worker < workers; worker++ {
		go func() {
			defer waitGroup.Done()

			for host := range tasks {
				select {
				case <-ctx.Done():
					return
				default:
				}

				ports := openPortsForHost(host, options.Ports, options.Timeout)

				stateLock.Lock()

				if len(ports) > 0 {
					openPorts[host] = ports

					if utilities.VerboseEnabled() {
						utilities.Verbose("%s 开放端口: %s", host, joinInts(ports))
					}
				}

				completed++

				if !options.JSON {
					utilities.UpdateProgress(completed, len(hosts), "探活 "+host)
				}

				stateLock.Unlock()
			}
		}()
	}

	for _, host := range hosts {
		select {
		case <-ctx.Done():
			close(tasks)
			waitGroup.Wait()
			utilities.StopProgress()

			return openPorts
		case tasks <- host:
		}
	}

	close(tasks)
	waitGroup.Wait()

	if !options.JSON {
		utilities.StopProgress()
		utilities.Info("TCP 探活完成：%d 台主机有开放端口，用时 %s",
			len(openPorts), utilities.FormatDuration(time.Since(started)))
	}

	return openPorts
}

// openPortsForHost 返回一台主机上开放的端口。
func openPortsForHost(host string, ports []int, timeout time.Duration) []int {
	open := make([]int, 0, len(ports))

	for _, port := range ports {
		if common.IsTCPPortOpen(host, port, timeout) {
			open = append(open, port)
		}
	}

	return open
}

// hostPort 是一个待指纹的 host:port。
type hostPort struct {
	Host string
	Port int
}

// probeHuntServices 对开放端口做协议指纹，返回命中的服务。
func probeHuntServices(
	ctx context.Context,
	openPorts map[string][]int,
	options huntOptions,
) []huntService {
	pairs := make([]hostPort, 0, len(openPorts)*2)

	for host, ports := range openPorts {
		for _, port := range ports {
			pairs = append(pairs, hostPort{Host: host, Port: port})
		}
	}

	sort.Slice(pairs, func(left, right int) bool {
		if pairs[left].Host != pairs[right].Host {
			return hostLess(pairs[left].Host, pairs[right].Host)
		}

		return pairs[left].Port < pairs[right].Port
	})

	if len(pairs) == 0 {
		return nil
	}

	if !options.JSON {
		utilities.Info("对 %d 个开放端口做协议指纹（ONVIF / RTSP / HTTP / WebRTC）", len(pairs))
		utilities.StartProgress("准备指纹识别...")
		utilities.SetProgressStart()
	}

	tasks := make(chan hostPort)

	var (
		waitGroup sync.WaitGroup
		stateLock sync.Mutex
		services  []huntService
		completed int
	)

	workers := huntProbeWorkers
	if workers > len(pairs) {
		workers = len(pairs)
	}

	waitGroup.Add(workers)

	for worker := 0; worker < workers; worker++ {
		go func() {
			defer waitGroup.Done()

			for pair := range tasks {
				select {
				case <-ctx.Done():
					return
				default:
				}

				service := inspectHuntService(ctx, pair.Host, pair.Port, openPorts[pair.Host], options)

				stateLock.Lock()

				if service != nil {
					services = append(services, *service)

					if !options.JSON {
						printHuntService(*service)
					}
				}

				completed++

				if !options.JSON {
					utilities.UpdateProgress(completed, len(pairs), "指纹 "+pair.Host+":"+strconv.Itoa(pair.Port))
				}

				stateLock.Unlock()
			}
		}()
	}

	for _, pair := range pairs {
		select {
		case <-ctx.Done():
			close(tasks)
			waitGroup.Wait()
			utilities.StopProgress()

			return services
		case tasks <- pair:
		}
	}

	close(tasks)
	waitGroup.Wait()

	if !options.JSON {
		utilities.StopProgress()
	}

	sort.Slice(services, func(left, right int) bool {
		if services[left].Host != services[right].Host {
			return hostLess(services[left].Host, services[right].Host)
		}

		return services[left].Port < services[right].Port
	})

	return services
}

// inspectHuntService 对单个端口做协议指纹。
//
// 顺序：先排除 DroidCam 专用端口，再确认 ONVIF、RTSP，最后做 HTTP(S)
// 指纹。ONVIF 与 HTTP 可以共存（同一端口既有 SOAP 也有面板），因此
// 结果按端口合并成一条，不拆成两条互相矛盾的记录。
func inspectHuntService(
	ctx context.Context,
	host string,
	port int,
	hostOpenPorts []int,
	options huntOptions,
) *huntService {
	service := &huntService{Host: host, Port: port}

	// DroidCam 走自定义 TCP 协议，端口本身就是特征。
	if httpcam.IsDroidCamPort(port) {
		service.Protocol = "tcp"
		service.Kinds = append(service.Kinds, "droidcam")
		service.App = "DroidCam（Android 摄像头应用）"
		service.Evidence = append(service.Evidence,
			fmt.Sprintf("TCP %d 开放（DroidCam 默认端口）", port))

		return service
	}

	// 雄迈 / XMEye DVRIP-Web 私有协议（TCP 34567）。
	if !options.NoProprietary && camproto.IsXMEyePort(port) {
		if result := camproto.ProbeXMEye(ctx, host, port, options.Timeout); result != nil {
			service.Protocol = result.Protocol
			service.Kinds = append(service.Kinds, result.Kind)
			service.App = result.App
			service.Evidence = append(service.Evidence, result.Evidence...)
			if result.AuthRequired {
				service.Auth = "dvrip"
			}

			return service
		}
	}

	// 大华 DHIP 私有协议（TCP 37777）。
	if !options.NoProprietary && camproto.IsDahuaPort(port) {
		if result := camproto.ProbeDahua(ctx, host, port, options.Timeout); result != nil {
			service.Protocol = result.Protocol
			service.Kinds = append(service.Kinds, result.Kind)
			service.App = result.App
			service.Evidence = append(service.Evidence, result.Evidence...)
			if result.AuthRequired {
				service.Auth = "dhip"
			}

			return service
		}
	}

	// ONVIF：只对知识库端口做 SOAP 确认，避免向任意 HTTP 服务发 SOAP。
	if !options.NoONVIF && httpcam.IsONVIFPort(port, options.onvifPorts) {
		if onvif.ProbeService(ctx, host, port, huntONVIFTimeout) {
			service.Protocol = "onvif"
			service.Kinds = append(service.Kinds, httpcam.KindONVIF)
			service.Evidence = append(service.Evidence, "POST /onvif/device_service → ONVIF SOAP 应答")
		}
	}

	// RTSP：只对 554/8554 这类端口发 OPTIONS。
	if !options.NoRTSP && httpcam.IsRTSPPortHint(port) {
		if rtsp.IsPort(ctx, host, port, huntRTSPTimeout) {
			service.Protocol = "rtsp"
			service.Kinds = append(service.Kinds, "rtsp")
			service.Evidence = append(service.Evidence, "OPTIONS * → RTSP/1.0 应答")

			if banner, err := rtsp.DetectBanner(ctx, host, port, huntRTSPTimeout); err == nil && banner != "" {
				service.Server = banner
				service.Evidence = append(service.Evidence, "RTSP Server: "+banner)
			}
		}
	}

	// HTTP(S)：RTSP 已确认的端口不再当网页处理（避免 554 上误发 HTTP）。
	if !options.NoHTTP && service.Protocol != "rtsp" {
		probe := httpcam.ProbePort(ctx, host, port, httpcam.Options{Timeout: options.Timeout})
		// 需认证的网页面板也保留：大量摄像头/NVR 的 Web UI 对未认证请求
		// 直接回 401，指纹（标题、MJPEG 端点）根本拿不到。把它们列为
		// 「HTTP 面板（需认证）」候选，比直接丢掉更接近现场。
		if probe != nil && (probe.Camera() || options.AllHTTP || probe.Auth != "") {
			mergeHTTPProbe(service, probe)

			if service.Protocol == "" {
				service.Protocol = "http"
			}
		}

		// MediaMTX 的 API（默认 9997）与 WebRTC（默认 8889）是两个端口：
		// 从 API 拿到流名后，如果 8889 也开着，就把 WHEP 地址拼出来。
		if probe != nil && strings.Contains(probe.App, "MediaMTX") && len(probe.Streams) > 0 {
			if containsPort(hostOpenPorts, 8889) {
				for _, stream := range probe.Streams {
					service.WebRTC = appendUniqueStrings(service.WebRTC,
						fmt.Sprintf("http://%s:8889/%s/whep", host, stream))
				}
			}
		}
	}

	service.Kinds = appendUniqueStrings(nil, service.Kinds...)
	service.Evidence = appendUniqueStrings(nil, service.Evidence...)
	service.Media = appendUniqueStrings(nil, service.Media...)
	service.Streams = appendUniqueStrings(nil, service.Streams...)
	service.WebRTC = appendUniqueStrings(nil, service.WebRTC...)

	if len(service.Kinds) == 0 && service.Protocol == "" {
		return nil
	}

	return service
}

// mergeHTTPProbe 把 HTTP 指纹并入端口结果。
func mergeHTTPProbe(service *huntService, probe *httpcam.Probe) {
	service.Scheme = probe.Scheme
	service.Kinds = appendUniqueStrings(service.Kinds, probe.Kinds...)
	service.Evidence = appendUniqueStrings(service.Evidence, probe.Evidence...)
	service.Media = appendUniqueStrings(service.Media, probe.Media...)
	service.Streams = appendUniqueStrings(service.Streams, probe.Streams...)
	service.WebRTC = appendUniqueStrings(service.WebRTC, probe.WebRTC...)

	if service.App == "" {
		service.App = probe.App
	}

	if service.Title == "" {
		service.Title = probe.Title
	}

	if service.Server == "" {
		service.Server = probe.Server
	}

	if service.Auth == "" {
		service.Auth = probe.Auth
	}
}

// containsPort 判断端口是否在列表里。
func containsPort(ports []int, want int) bool {
	for _, port := range ports {
		if port == want {
			return true
		}
	}

	return false
}

// appendUniqueStrings 追加去重后的字符串。
func appendUniqueStrings(existing []string, extra ...string) []string {
	for _, item := range extra {
		if item == "" {
			continue
		}

		duplicate := false
		for _, current := range existing {
			if current == item {
				duplicate = true
				break
			}
		}

		if !duplicate {
			existing = append(existing, item)
		}
	}

	return existing
}

// huntInterfaceLabel 生成「wlan0 192.168.1.0/24」形式的网卡标签。
func huntInterfaceLabel(selection common.InterfaceSelection) string {
	name := selection.Name
	if name == "" {
		name = "默认网卡"
	}

	subnet := common.Network24(selection.IPv4)
	if subnet == "" {
		return name
	}

	return name + " " + subnet
}

// runHuntBroadcastDiscovery 执行 hunt 模式下的 mDNS / SSDP 补充发现。
func runHuntBroadcastDiscovery(ctx context.Context, options huntOptions) []huntService {
	window := 3 * time.Second
	if options.Timeout > window {
		window = options.Timeout
	}

	interfaceIP := ""
	if selection := common.GetLANInterface(); selection.IPv4 != "" {
		interfaceIP = selection.IPv4
	}

	results := make([]huntService, 0, 4)

	if options.MDNS {
		if !options.JSON {
			utilities.Info("追加 mDNS / DNS-SD 局域网发现（窗口 %s）", utilities.FormatDuration(window))
		}

		if found, err := discovery.DiscoverMDNS(ctx, interfaceIP, window); err == nil {
			for _, item := range found {
				service := discoveryToHuntService(item)
				results = append(results, service)
				if !options.JSON {
					printHuntService(service)
				}
			}
		} else if !options.JSON {
			utilities.Warn("mDNS 发现失败: %v", err)
		}
	}

	if options.SSDP {
		if !options.JSON {
			utilities.Info("追加 SSDP / UPnP 局域网发现（窗口 %s）", utilities.FormatDuration(window))
		}

		if found, err := discovery.DiscoverSSDP(ctx, interfaceIP, window); err == nil {
			for _, item := range found {
				service := discoveryToHuntService(item)
				results = append(results, service)
				if !options.JSON {
					printHuntService(service)
				}
			}
		} else if !options.JSON {
			utilities.Warn("SSDP 发现失败: %v", err)
		}
	}

	return results
}

func discoveryToHuntService(item discovery.Service) huntService {
	service := huntService{
		Host:     item.Host,
		Port:     item.Port,
		Protocol: item.Source,
		Kinds:    []string{item.Source},
		App:      item.App,
		Title:    item.Instance,
		Server:   item.Server,
		Evidence: append([]string(nil), item.Evidence...),
	}

	if item.Protocol == "rtsp" {
		service.Kinds = appendUniqueStrings(service.Kinds, "rtsp")
	} else if item.Protocol == "onvif" {
		service.Kinds = appendUniqueStrings(service.Kinds, httpcam.KindONVIF)
	}

	return service
}

func mergeHuntServices(primary []huntService, extra []huntService) []huntService {
	if len(extra) == 0 {
		return primary
	}

	indexByKey := make(map[string]int, len(primary)+len(extra))
	merged := make([]huntService, 0, len(primary)+len(extra))

	for _, item := range primary {
		key := fmt.Sprintf("%s|%d", item.Host, item.Port)
		indexByKey[key] = len(merged)
		merged = append(merged, item)
	}

	for _, item := range extra {
		key := fmt.Sprintf("%s|%d", item.Host, item.Port)
		if idx, exists := indexByKey[key]; exists {
			merged[idx].Kinds = appendUniqueStrings(merged[idx].Kinds, item.Kinds...)
			merged[idx].Evidence = appendUniqueStrings(merged[idx].Evidence, item.Evidence...)
			if merged[idx].App == "" {
				merged[idx].App = item.App
			}
			continue
		}

		indexByKey[key] = len(merged)
		merged = append(merged, item)
	}

	sort.Slice(merged, func(left, right int) bool {
		if merged[left].Host != merged[right].Host {
			return hostLess(merged[left].Host, merged[right].Host)
		}

		return merged[left].Port < merged[right].Port
	})

	return merged
}
