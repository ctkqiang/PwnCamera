// hunt.go 实现 `pwncamera hunt`：局域网摄像头狩猎。
//
// 与 discover 的分工：
//   - discover 只回答「网段里有哪些 ONVIF 设备」，协议单一、依赖组播；
//   - hunt 回答「网段里哪些服务像摄像头」：ONVIF、RTSP、HTTP(S) 面板、
//     MJPEG 流、WebRTC 网关（MediaMTX / go2rtc）、手机端 IP 摄像头 App。
//
// 现场事实决定了它的形态：
//   - 手机上的 IP Webcam / DroidCam 不是 ONVIF 设备，但确实在往外供流；
//   - 商场 / 企业网段常是 /22、/16，必须按真实掩码展开，且先确认哪些主机在线；
//   - 米家摄像头只连云端、只监听 UDP 54321，TCP 端口扫描永远看不到它；
//   - 组播在 VPN / Termux / AP 隔离下经常不可用，所以组播之外还有 ARP 与 miIO 单播；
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
	"github.com/ctkqiang/pwncamera/internal/model"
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
	HuntDefaultThreads = 64
	// huntMaxThreads 防止把家用路由器打满。
	huntMaxThreads = 128
	// huntProbeWorkers 是「端口指纹」阶段的并发：每个任务会发多个请求，
	// 比 TCP 探活重，因此并发收紧。
	huntProbeWorkers = 16
	// huntMaxPorts 是单次扫描的端口上限（--deep 会接近这个值）。
	huntMaxPorts = 128
	// huntRTSPTimeout 是 RTSP 确认（OPTIONS）的超时。
	huntRTSPTimeout = 1500 * time.Millisecond
	// huntBroadcastWindow 是多播/广播发现（WS-Discovery / mDNS / SSDP / miIO）
	// 的默认窗口。默认开启是刻意的：只做 TCP 扫描会漏掉只连云端、不开放
	// 端口的设备（例如米家摄像头）。
	huntBroadcastWindow = 3 * time.Second
	// huntPortWorkerFactor 把一个「主机并发」换算成端口级并发：
	// 大网段里逐台串行扫端口会让单台超时被放大 20 倍。
	huntPortWorkerFactor = 4
	// huntMaxPortWorkers 是端口级并发上限，避免把家用路由器打满。
	huntMaxPortWorkers = 512
)

// huntONVIFTimeout 是 ONVIF 确认（SOAP）的超时。
var huntONVIFTimeout = time.Duration(constants.ONVIF_PROBE_TIMEOUT * float64(time.Second))

// huntDefaultTimeout 是单次 TCP / HTTP 探测的超时。
const HuntDefaultTimeout = time.Second

// baseHuntPorts 是默认端口：覆盖标准摄像机、手机端 IP 摄像头 App、
// WebRTC 网关，以及雄迈/大华私有监控端口。刻意不把 RTSP 知识库的 63 个端口全放进来——
// 那会让一次 /24 扫描从十几秒变成几分钟；需要时用 --deep。
var BaseHuntPorts = []int{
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
type HuntOptions struct {
	// Target 是网卡名、CIDR 或单个 IP；为空时用默认路由物理网卡的网段。
	Target  string
	Ports   []int
	Timeout time.Duration
	Threads int

	NoONVIF       bool
	NoRTSP        bool
	NoHTTP        bool
	NoProprietary bool
	// MDNS / SSDP / ONVIFDiscovery / MIIO 默认开启：只扫 TCP 端口会漏掉
	// 只连云端、不开放端口的设备（商场摄像头、米家摄像头）。
	MDNS           bool
	SSDP           bool
	ONVIFDiscovery bool
	MIIO           bool
	// Neighbor 开启 ARP / 邻居表存活发现；Wide 按真实掩码扫到 /16。
	Neighbor bool
	Wide     bool
	// Inventory 把发现的全部在线主机（不只摄像头）列成清单。
	Inventory bool
	// Grab 对发现的 HTTP(S) MJPEG / 抓拍端点抓取首帧；GrabDir 是落盘目录。
	Grab    bool
	GrabDir string
	// Play 用 ffplay 打开第一条 HTTP 媒体流做实时预览。
	Play bool
	// Report 生成自包含 HTML 报告（auto 或文件/目录路径）；隐含抓帧。
	Report string
	// AllHTTP 把普通 HTTP 面板也列出来，而不只报「像摄像头」的服务。
	AllHTTP bool
	Deep    bool
	JSON    bool
	Verbose bool

	// onvifPorts 是 ONVIF 知识库端口，运行时由 sweepPorts 填充。
	onvifPorts []int
	// broadcastHosts 是 miIO 单播扫描的候选主机，运行时由 runHunt 填充。
	broadcastHosts []string
}

// huntService 是一条狩猎结果（一台主机的一个端口）。
type HuntService struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Protocol string   `json:"protocol"`
	Scheme   string   `json:"scheme,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
	App      string   `json:"app,omitempty"`
	Vendor   string   `json:"vendor,omitempty"`
	Snapshot string   `json:"snapshot,omitempty"`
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
	options, done, err := ParseHuntOptions(arguments)
	if err != nil {
		return err
	}

	// 帮助已打印：直接返回，避免 `hunt --help` 真的开始扫网段。
	if done {
		return nil
	}

	ctx, cancel := InterruptContext()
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
func ParseHuntOptions(arguments []string) (HuntOptions, bool, error) {
	options := HuntOptions{
		Timeout:        HuntDefaultTimeout,
		Threads:        HuntDefaultThreads,
		MDNS:           true,
		SSDP:           true,
		ONVIFDiscovery: true,
		MIIO:           true,
		Neighbor:       true,
	}

	flagSet := NewFlagSet("hunt")

	Target := flagSet.String("target", "", "扫描目标（CIDR 或单个 IP），留空用网卡所在网段")
	portSpec := flagSet.String("ports", "", "只扫描这些端口（逗号分隔，支持区间）")
	timeoutSeconds := flagSet.Int("timeout", int(HuntDefaultTimeout/time.Second), "单次探测超时（秒）")
	threads := flagSet.Int("threads", HuntDefaultThreads, "主机并发数（上限 128）")
	deep := flagSet.Bool("deep", false, "附加 RTSP / ONVIF 知识库端口（更慢更全）")
	noONVIF := flagSet.Bool("no-onvif", false, "跳过 ONVIF 确认")
	noRTSP := flagSet.Bool("no-rtsp", false, "跳过 RTSP 确认")
	noHTTP := flagSet.Bool("no-http", false, "跳过 HTTP(S) 指纹")
	noProprietary := flagSet.Bool("no-proprietary", false, "跳过雄迈/大华私有协议指纹")
	// 兼容旧开关：--mdns / --ssdp 现已默认开启，保留是为了不让旧脚本报错。
	useMDNS := flagSet.Bool("mdns", false, "（兼容保留）mDNS / DNS-SD 摄像头发现；现已默认开启")
	useSSDP := flagSet.Bool("ssdp", false, "（兼容保留）SSDP / UPnP 摄像头发现；现已默认开启")
	noMDNS := flagSet.Bool("no-mdns", false, "跳过 mDNS / DNS-SD 发现")
	noSSDP := flagSet.Bool("no-ssdp", false, "跳过 SSDP / UPnP 发现")
	noONVIFDiscovery := flagSet.Bool("no-onvif-discovery", false, "跳过 WS-Discovery 组播/广播发现")
	noBroadcast := flagSet.Bool("no-broadcast", false, "跳过全部组播/广播发现（mDNS / SSDP / WS-Discovery）")
	noMIIO := flagSet.Bool("no-miio", false, "跳过小米 miIO 设备发现（UDP 54321）")
	noNeighbor := flagSet.Bool("no-neighbor", false, "跳过 ARP / 邻居表存活发现（直接扫描全部候选主机）")
	wide := flagSet.Bool("wide", false, "按网卡真实掩码扫描整个网段（上限 /16），而不是只扫 /24")
	inventory := flagSet.Bool("inventory", false, "列出发现的全部在线主机（MAC / 厂商 / 端口 / 服务）")
	grab := flagSet.Bool("grab", false, "对发现的 MJPEG / 抓拍端点抓取首帧（JPEG/PNG）")
	grabDir := flagSet.String("grab-dir", "", "抓帧保存目录（默认 ~/.pwncamera/snapshots）")
	play := flagSet.Bool("play", false, "对发现的第一条 HTTP 媒体流调用 ffplay 实时预览")
	report := flagSet.String("report", "", "生成自包含 HTML 报告（auto 或文件/目录路径；隐含抓帧）")
	allHTTP := flagSet.Bool("all-http", false, "普通 HTTP 面板也列出来")
	jsonOutput := flagSet.Bool("json", false, "以 JSON 输出（适合脚本）")

	verbose := flagSet.Bool("verbose", false, "输出判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出判定依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--target": true, "--ports": true, "--timeout": true, "--threads": true,
		"--grab-dir": true, "--report": true,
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

	if *Target != "" && len(positional) == 1 {
		return options, false, errors.New("--target 与位置参数只能给一个")
	}

	if len(positional) == 1 {
		options.Target = strings.TrimSpace(positional[0])
	} else {
		options.Target = strings.TrimSpace(*Target)
	}

	options.NoONVIF = *noONVIF
	options.NoRTSP = *noRTSP
	options.NoHTTP = *noHTTP
	options.NoProprietary = *noProprietary
	options.MDNS = !*noMDNS
	options.SSDP = !*noSSDP
	options.ONVIFDiscovery = !*noONVIFDiscovery
	options.MIIO = !*noMIIO
	options.Neighbor = !*noNeighbor
	options.Wide = *wide
	options.Inventory = *inventory
	options.Grab = *grab
	options.GrabDir = strings.TrimSpace(*grabDir)
	options.Play = *play
	options.Report = strings.TrimSpace(*report)

	// HTML 报告需要截图证据：用户只要 --report 就自动开启抓帧，
	// 不必再记一个开关。
	if options.Report != "" {
		options.Grab = true
	}

	// 兼容旧开关：显式 --mdns / --ssdp 只可能把已默认开启的能力重新打开。
	if *useMDNS {
		options.MDNS = true
	}

	if *useSSDP {
		options.SSDP = true
	}

	if *noBroadcast {
		options.MDNS = false
		options.SSDP = false
		options.ONVIFDiscovery = false
	}

	options.AllHTTP = *allHTTP
	options.Deep = *deep
	options.JSON = *jsonOutput
	options.Verbose = *verbose
	options.Threads = *threads
	options.Timeout = time.Duration(*timeoutSeconds) * time.Second

	utilities.SetVerbose(*verbose)

	if options.Play && options.JSON {
		return options, false, errors.New("--play 不能与 --json 同用（播放器会占用终端）")
	}

	if options.GrabDir != "" && !options.Grab {
		return options, false, errors.New("--grab-dir 需要与 --grab 或 --report 一起使用")
	}

	if options.Threads < 1 || options.Threads > huntMaxThreads {
		return options, false, fmt.Errorf("--threads 必须在 1 到 %d 之间", huntMaxThreads)
	}

	if options.Timeout < time.Second || options.Timeout > 30*time.Second {
		return options, false, errors.New("--timeout 必须在 1 到 30 秒之间")
	}

	if options.NoONVIF && options.NoRTSP && options.NoHTTP && options.NoProprietary &&
		!options.MDNS && !options.SSDP && !options.ONVIFDiscovery && !options.MIIO && !options.Neighbor {
		return options, false, errors.New("所有发现与探测方式都被关闭了；至少保留一种")
	}

	if *portSpec != "" {
		ports, portError := PortList(*portSpec)
		if portError != nil {
			return options, false, fmt.Errorf("端口规格无效: %w", portError)
		}

		options.Ports = ports
	} else {
		options.Ports = DefaultHuntPorts(*deep)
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
func DefaultHuntPorts(deep bool) []int {
	ports := append([]int(nil), BaseHuntPorts...)

	if deep {
		ports = append(ports, SweepPorts()...)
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
func runHunt(ctx context.Context, options HuntOptions) error {
	scope, err := huntScopeFor(options)
	if err != nil {
		return err
	}

	if len(scope.Hosts) == 0 {
		return fmt.Errorf("%s 里没有可扫描的主机", scope.Label)
	}

	hosts, err := GuardTargetHosts("hunt", "sweep", scope.Hosts, scope.Label)
	if err != nil {
		return err
	}

	options.onvifPorts = SweepPorts()

	started := time.Now()
	candidateCount := len(hosts)

	if !options.JSON {
		utilities.Heading("局域网狩猎", scope.Label)

		// Termux 双卡场景最常见的「0 结果」原因：默认路由走了蜂窝，
		// 扫描的是运营商网段而不是摄像头所在的 Wi-Fi。
		for _, marker := range []string{"rmnet", "ccmni", "pdp", "wwan", "clat"} {
			if strings.Contains(strings.ToLower(scope.Label), marker) {
				utilities.Warn("当前网卡像移动数据出口（%s），可能不是摄像头所在 Wi-Fi", marker)
				utilities.Info("改用 Wi-Fi 网卡：pwncamera hunt wlan0；或指定网段：pwncamera hunt <CIDR>")
				break
			}
		}

		if scope.Hint != "" {
			utilities.Note("%s", scope.Hint)
		}

		modes := make([]string, 0, 3)
		if options.Neighbor && scope.OnLink {
			modes = append(modes, "邻居发现")
		}

		if options.MDNS || options.SSDP || options.ONVIFDiscovery || options.MIIO {
			modes = append(modes, "协议发现（WS-Discovery/mDNS/SSDP/miIO）")
		}

		modes = append(modes, "TCP 指纹")
		discoveryMode := strings.Join(modes, " + ")

		pairs := []utilities.KeyValue{
			{Key: "目标", Value: scope.Label},
			{Key: "候选主机", Value: fmt.Sprintf("%d 台", candidateCount)},
			{Key: "端口", Value: joinInts(options.Ports)},
			{Key: "并发", Value: fmt.Sprintf("%d", options.Threads)},
			{Key: "超时", Value: utilities.FormatDuration(options.Timeout)},
			{Key: "发现方式", Value: discoveryMode},
		}

		utilities.Block(pairs, 2)
		utilities.Note("先确认网段里哪些主机在线，再按端口做 ONVIF / RTSP / HTTP(S) / miIO 指纹；输出带证据，便于复核")
	}

	scanHosts := hosts
	neighborLabel := "已关闭"

	if !options.Neighbor {
		neighborLabel = "已关闭（--no-neighbor）"
	} else if !scope.OnLink {
		neighborLabel = "不适用（目标不在本机直连网段）"
	}

	var neighbors []discovery.Neighbor

	if options.Neighbor && scope.OnLink {
		live, entries, neighborErr := discoverHuntNeighbors(ctx, scope, hosts)

		switch {
		case ctx.Err() != nil:
			return nil

		case neighborErr != nil:
			neighborLabel = "不可用：" + neighborErr.Error()

			if !options.JSON {
				utilities.Warn("邻居发现不可用：%v", neighborErr)
				utilities.Note("继续按候选列表完整扫描；Android 10+ / 精简容器常限制邻居表读取")
			}

			// 大网段没有存活裁剪时，完整 TCP 扫描会以小时计；
			// 与其让用户等着，不如报错并给出可执行的下一步。
			if candidateCount > huntNeighborFallbackLimit {
				return fmt.Errorf("候选 %d 台主机超过 %d 台，但邻居发现不可用（%v）；请用更小的 CIDR，或加 --no-neighbor 明确接受完整扫描",
					candidateCount, huntNeighborFallbackLimit, neighborErr)
			}

		case len(live) > 0:
			neighbors = entries
			remaining := huntNonIPv4Hosts(hosts)
			scanHosts = MergeHuntHosts(live, remaining)

			ipv4Total := len(huntNeighborHosts(hosts))
			neighborLabel = fmt.Sprintf("%d/%d 台 IPv4 主机在线", len(live), ipv4Total)

			if !options.JSON {
				utilities.Info("邻居发现（ARP）：%s，跳过离线地址", neighborLabel)
			}

		default:
			neighborLabel = fmt.Sprintf("0/%d 台解析到 MAC，退回完整扫描", len(huntNeighborHosts(hosts)))

			if !options.JSON {
				utilities.Warn("邻居发现没有拿到任何 MAC（可能是 AP 隔离或网段跨路由），改为完整 TCP 扫描")
			}
		}
	}

	options.broadcastHosts = scanHosts

	// 组播/广播发现先跑：WS-Discovery 与 miIO 能直接给出「只连云端、
	// 不开放端口」的设备地址；这些地址随后并入 TCP 扫描列表。
	var extra []HuntService
	if options.MDNS || options.SSDP || options.ONVIFDiscovery || options.MIIO {
		extra = runHuntBroadcastDiscovery(ctx, options)
	}

	if ctx.Err() != nil {
		return nil
	}

	broadcastHosts := make([]string, 0, len(extra))
	for _, service := range extra {
		if service.Host != "" && scope.Contains(service.Host) {
			broadcastHosts = append(broadcastHosts, service.Host)
		}
	}

	scanHosts = MergeHuntHosts(scanHosts, broadcastHosts)

	openPorts := ScanHuntHosts(ctx, scanHosts, options)

	if ctx.Err() != nil {
		return nil
	}

	Services := probeHuntServices(ctx, openPorts, options)
	Services = mergeHuntServices(Services, extra)

	Services = GrabHuntMedia(ctx, Services, options)

	// 清单只收有证据的主机（邻居表完整条目 / 开放端口 / 协议指纹），
	// 不把「只是被扫过、没回应」的候选地址塞进 JSON。
	inventory := BuildHuntInventory(huntNeighborHostsFromEntries(neighbors), neighbors, openPorts, Services)

	if ctx.Err() != nil {
		return nil
	}

	data := HuntReportData{
		Services:       Services,
		Inventory:      inventory,
		CandidateHosts: candidateCount,
		ScannedHosts:   len(scanHosts),
		OpenPorts:      openPorts,
		Elapsed:        time.Since(started),
		Label:          scope.Label,
		Neighbor:       neighborLabel,
	}

	if options.Report != "" {
		path, reportErr := WriteHuntHTMLReport(options.Report, data)
		if reportErr != nil {
			if !options.JSON {
				utilities.Warn("HTML 报告生成失败: %v", reportErr)
			}
		} else {
			data.ReportPath = path
		}
	}

	if reportError := reportHuntServices(data, options); reportError != nil {
		return reportError
	}

	if options.Play {
		return PlayHuntMedia(ctx, Services)
	}

	return nil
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
func SortHosts(hosts []string) {
	sort.Slice(hosts, func(left, right int) bool {
		return HostLess(hosts[left], hosts[right])
	})
}

// hostLess 是主机排序的唯一实现：先按地址族分组（IPv4 在前、IPv6 居中、
// 主机名最后），同族内 IPv4/IPv6 按地址字节比较，主机名按字典序。
//
// 分族是必须的：混在一起比字典序会得到 "10.0.0.10" < "9.9.9.9"
// 这类反直觉结果，报告里的设备顺序会随 IP位数变化而跳动。
func HostLess(left string, right string) bool {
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
func ScanHuntHosts(ctx context.Context, hosts []string, options HuntOptions) map[string][]int {
	openPorts := make(map[string][]int, len(hosts))

	if len(hosts) == 0 || len(options.Ports) == 0 {
		return openPorts
	}

	started := time.Now()
	totalPairs := len(hosts) * len(options.Ports)

	// 端口级并发：/16 网段里逐台串行扫端口会把「单台 21 次超时」
	// 放大成整轮小时级等待。--threads 仍表示主机并发，这里按倍数换算。
	workers := options.Threads * huntPortWorkerFactor
	if workers > huntMaxPortWorkers {
		workers = huntMaxPortWorkers
	}

	if workers < 1 {
		workers = 1
	}

	if workers > totalPairs {
		workers = totalPairs
	}

	if !options.JSON {
		utilities.Info("扫描 %d 台主机 × %d 个端口（主机并发 %d / 端口并发 %d，单次超时 %s）",
			len(hosts), len(options.Ports), options.Threads, workers, utilities.FormatDuration(options.Timeout))

		utilities.StartProgress("准备 TCP 探活...")
		utilities.SetProgressStart()
	}

	tasks := make(chan hostPort)
	openByHost := make(map[string][]int, len(hosts))
	remaining := make(map[string]int, len(hosts))

	for _, host := range hosts {
		remaining[host] = len(options.Ports)
	}

	var (
		waitGroup     sync.WaitGroup
		stateLock     sync.Mutex
		completedHost int
	)

	waitGroup.Add(workers)

	for worker := 0; worker < workers; worker++ {
		go func() {
			defer waitGroup.Done()

			for task := range tasks {
				select {
				case <-ctx.Done():
					return
				default:
				}

				if common.IsTCPPortOpen(task.Host, task.Port, options.Timeout) {
					stateLock.Lock()
					openByHost[task.Host] = append(openByHost[task.Host], task.Port)
					stateLock.Unlock()
				}

				stateLock.Lock()

				remaining[task.Host]--
				if remaining[task.Host] == 0 {
					completedHost++

					if !options.JSON {
						utilities.UpdateProgress(completedHost, len(hosts), "探活 "+task.Host)
					}
				}

				stateLock.Unlock()
			}
		}()
	}

feed:
	for _, host := range hosts {
		for _, port := range options.Ports {
			select {
			case <-ctx.Done():
				break feed
			case tasks <- hostPort{Host: host, Port: port}:
			}
		}
	}

	close(tasks)
	waitGroup.Wait()

	stateLock.Lock()
	for host, ports := range openByHost {
		sort.Ints(ports)
		openPorts[host] = ports
	}
	stateLock.Unlock()

	if !options.JSON {
		utilities.StopProgress()

		if ctx.Err() == nil {
			utilities.Info("TCP 探活完成：%d 台主机有开放端口，用时 %s",
				len(openPorts), utilities.FormatDuration(time.Since(started)))
		}
	}

	if utilities.VerboseEnabled() {
		sortedHosts := make([]string, 0, len(openPorts))
		for host := range openPorts {
			sortedHosts = append(sortedHosts, host)
		}

		SortHosts(sortedHosts)

		for _, host := range sortedHosts {
			utilities.Verbose("%s 开放端口: %s", host, joinInts(openPorts[host]))
		}
	}

	return openPorts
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
	options HuntOptions,
) []HuntService {
	pairs := make([]hostPort, 0, len(openPorts)*2)

	for host, ports := range openPorts {
		for _, port := range ports {
			pairs = append(pairs, hostPort{Host: host, Port: port})
		}
	}

	sort.Slice(pairs, func(left, right int) bool {
		if pairs[left].Host != pairs[right].Host {
			return HostLess(pairs[left].Host, pairs[right].Host)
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
		Services  []HuntService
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

				service := InspectHuntService(ctx, pair.Host, pair.Port, openPorts[pair.Host], options)

				stateLock.Lock()

				if service != nil {
					Services = append(Services, *service)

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

			return Services
		case tasks <- pair:
		}
	}

	close(tasks)
	waitGroup.Wait()

	if !options.JSON {
		utilities.StopProgress()
	}

	sort.Slice(Services, func(left, right int) bool {
		if Services[left].Host != Services[right].Host {
			return HostLess(Services[left].Host, Services[right].Host)
		}

		return Services[left].Port < Services[right].Port
	})

	return Services
}

// inspectHuntService 对单个端口做协议指纹。
//
// 顺序：先排除 DroidCam 专用端口，再确认 ONVIF、RTSP，最后做 HTTP(S)
// 指纹。ONVIF 与 HTTP 可以共存（同一端口既有 SOAP 也有面板），因此
// 结果按端口合并成一条，不拆成两条互相矛盾的记录。
func InspectHuntService(
	ctx context.Context,
	host string,
	port int,
	hostOpenPorts []int,
	options HuntOptions,
) *HuntService {
	service := &HuntService{Host: host, Port: port}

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
func mergeHTTPProbe(service *HuntService, probe *httpcam.Probe) {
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
func HuntInterfaceLabel(selection common.InterfaceSelection) string {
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

// runHuntBroadcastDiscovery 执行 hunt 模式的组播/广播发现：
// WS-Discovery（ONVIF）、mDNS、SSDP 与小米 miIO。
//
// 这四个协议并行跑：串行各 3 秒会让默认狩猎多等 10 秒。命中的服务
// 统一在窗口结束后打印，避免进度行与设备块交错。
func runHuntBroadcastDiscovery(ctx context.Context, options HuntOptions) []HuntService {
	window := huntBroadcastWindow
	if options.Timeout > window {
		window = options.Timeout
	}

	if window > 5*time.Second {
		window = 5 * time.Second
	}

	selection := common.GetLANInterface()
	interfaceIP := selection.IPv4

	if !options.JSON {
		utilities.Info("组播/广播发现：WS-Discovery / mDNS / SSDP / miIO（窗口 %s）",
			utilities.FormatDuration(window))
	}

	type broadcastResult struct {
		label    string
		Services []HuntService
		err      error
	}

	resultChannel := make(chan broadcastResult, 4)
	var waitGroup sync.WaitGroup

	launch := func(label string, runner func() ([]HuntService, error)) {
		waitGroup.Add(1)

		go func() {
			defer waitGroup.Done()

			Services, err := runner()
			resultChannel <- broadcastResult{label: label, Services: Services, err: err}
		}()
	}

	if options.ONVIFDiscovery {
		launch("WS-Discovery", func() ([]HuntService, error) {
			devices, err := onvif.Discover(ctx, interfaceIP, window)

			Services := make([]HuntService, 0, len(devices))
			for _, device := range devices {
				Services = append(Services, OnvifDeviceToHuntService(device))
			}

			return Services, err
		})
	}

	if options.MDNS {
		launch("mDNS", func() ([]HuntService, error) {
			found, err := discovery.DiscoverMDNS(ctx, interfaceIP, window)

			Services := make([]HuntService, 0, len(found))
			for _, item := range found {
				Services = append(Services, DiscoveryToHuntService(item))
			}

			return Services, err
		})
	}

	if options.SSDP {
		launch("SSDP", func() ([]HuntService, error) {
			found, err := discovery.DiscoverSSDP(ctx, interfaceIP, window)

			Services := make([]HuntService, 0, len(found))
			for _, item := range found {
				Services = append(Services, DiscoveryToHuntService(item))
			}

			return Services, err
		})
	}

	if options.MIIO {
		launch("miIO", func() ([]HuntService, error) {
			broadcasts := make([]string, 0, 2)
			if selection.IPv4 != "" {
				if address := common.SubnetBroadcast(selection.IPv4, selection.PrefixLen); address != "" {
					broadcasts = append(broadcasts, net.JoinHostPort(address, fmt.Sprintf("%d", discovery.MiIODefaultPort)))
				}
			}

			broadcasts = append(broadcasts,
				net.JoinHostPort("255.255.255.255", fmt.Sprintf("%d", discovery.MiIODefaultPort)))

			found, err := discovery.DiscoverMiIO(ctx, discovery.MiIODiscoveryOptions{
				InterfaceIP: interfaceIP,
				Broadcasts:  broadcasts,
				Hosts:       options.broadcastHosts,
				Timeout:     window,
			})

			Services := make([]HuntService, 0, len(found))
			for _, item := range found {
				Services = append(Services, DiscoveryToHuntService(item))
			}

			return Services, err
		})
	}

	go func() {
		waitGroup.Wait()
		close(resultChannel)
	}()

	labels := make([]string, 0, 4)
	byLabel := make(map[string]broadcastResult, 4)

	for result := range resultChannel {
		labels = append(labels, result.label)
		byLabel[result.label] = result
	}

	sort.Strings(labels)

	merged := make([]HuntService, 0, 8)

	for _, label := range labels {
		result := byLabel[label]

		if result.err != nil {
			if !options.JSON && ctx.Err() == nil {
				utilities.Warn("%s 发现失败: %v", label, result.err)
			}

			continue
		}

		merged = append(merged, result.Services...)
	}

	sort.Slice(merged, func(left, right int) bool {
		if merged[left].Host != merged[right].Host {
			return HostLess(merged[left].Host, merged[right].Host)
		}

		return merged[left].Port < merged[right].Port
	})

	if !options.JSON {
		printed := make(map[string]bool, len(merged))

		for _, service := range merged {
			key := fmt.Sprintf("%s|%d|%s", service.Host, service.Port, service.Protocol)
			if printed[key] {
				continue
			}

			printed[key] = true
			printHuntService(service)
		}
	}

	return merged
}

// onvifDeviceToHuntService 把 WS-Discovery 结果转成统一狩猎结果。
func OnvifDeviceToHuntService(device model.DiscoveryDevice) HuntService {
	scheme := "http"
	if device.UseHTTPS {
		scheme = "https"
	}

	scopeInfo := onvif.ParseScopes(device.Scopes)

	service := HuntService{
		Host:     device.Host,
		Port:     device.Port,
		Protocol: "onvif",
		Scheme:   scheme,
		Kinds:    []string{httpcam.KindONVIF},
		App:      "ONVIF 设备（WS-Discovery）",
		Vendor:   discovery.SanitizeUntrustedText(scopeInfo.Manufacturer, 64),
	}

	if scopeInfo.Name != "" {
		service.Title = discovery.SanitizeUntrustedText(scopeInfo.Name, 96)
	}

	evidence := "WS-Discovery ProbeMatches"
	if len(device.XAddrs) > 0 {
		evidence += " → " + discovery.SanitizeUntrustedText(device.XAddrs[0], 128)
	}

	service.Evidence = []string{evidence}

	return service
}

func DiscoveryToHuntService(item discovery.Service) HuntService {
	service := HuntService{
		Host:     item.Host,
		Port:     item.Port,
		Protocol: item.Source,
		Kinds:    []string{item.Source},
		App:      item.App,
		Vendor:   item.Manufacturer,
		Title:    item.Instance,
		Server:   item.Server,
		Evidence: append([]string(nil), item.Evidence...),
	}

	switch item.Protocol {
	case "rtsp":
		service.Kinds = appendUniqueStrings(service.Kinds, "rtsp")
	case "onvif":
		service.Kinds = appendUniqueStrings(service.Kinds, httpcam.KindONVIF)
	case "miio":
		service.Protocol = "miio"
		service.Kinds = appendUniqueStrings(service.Kinds, "miio")
	}
	if item.Source == "miio" {
		service.Protocol = "miio"
		service.Kinds = appendUniqueStrings(service.Kinds, "miio")
	}

	return service
}

func mergeHuntServices(primary []HuntService, extra []HuntService) []HuntService {
	if len(extra) == 0 {
		return primary
	}

	indexByKey := make(map[string]int, len(primary)+len(extra))
	merged := make([]HuntService, 0, len(primary)+len(extra))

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
			return HostLess(merged[left].Host, merged[right].Host)
		}

		return merged[left].Port < merged[right].Port
	})

	return merged
}
