// discover.go 实现 `pwncamera discover`：ONVIF 设备发现。
//
// 设计目标是「永远让人看得出它在干活」：
//   - 默认有明确时长（30 秒），不再无限等待；
//   - 每轮输出心跳行（轮次 / 已用时间 / 剩余时间 / 已发现数量）；
//   - 组播被系统拦掉时立刻停止等待并给出可执行的下一步；
//   - 提供 TCP 扫描兜底（--sweep），在 VPN / Termux / 开了防火墙的机器上仍能出结果。
//
// 这些改进来自现场反馈：组播发不出去时，旧实现会静默循环，看起来就是「卡死」。
package functions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/discovery"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const (
	// defaultDiscoverDuration 是默认发现总时长。0 表示持续到 CTRL-C。
	defaultDiscoverDuration = 15 * time.Second
	// defaultDiscoverRound 是单轮组播监听窗口。
	defaultDiscoverRound = time.Duration(constants.ONVIF_DISCOVERY_TIMEOUT) * time.Second
)

// discoverOptions 是 discover 子命令的运行参数。
type discoverOptions struct {
	Interface    string
	Duration     time.Duration
	Round        time.Duration
	NoCache      bool
	Sweep        bool
	SweepOnly    bool
	SweepTarget  string
	MDNS         bool
	SSDP         bool
	AllProtocols bool
}

// Discover 是 discover 子命令的实现。
func Discover(arguments []string) error {
	options, done, err := parseDiscoverOptions(arguments)
	if err != nil {
		return err
	}

	// 帮助已打印：直接返回，避免 `discover --help` 真的开始 15 秒发现。
	if done {
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(interrupts)

	go func() {
		<-interrupts
		utilities.StopProgress()
		cancel()
	}()

	started := time.Now()
	targetLabel := options.SweepTarget
	if targetLabel == "" {
		targetLabel = options.Interface
	}
	if targetLabel == "" {
		targetLabel = "default"
	}

	if runError := runDiscovery(ctx, options); runError != nil {
		if ctx.Err() != nil {
			RecordCommandAudit("discover", "discover", targetLabel, false, started, utilities.ErrInterrupted, "")
			return utilities.ErrInterrupted
		}

		RecordCommandAudit("discover", "discover", targetLabel, false, started, runError, "")
		return runError
	}

	if ctx.Err() != nil {
		RecordCommandAudit("discover", "discover", targetLabel, false, started, utilities.ErrInterrupted, "")
		return utilities.ErrInterrupted
	}

	RecordCommandAudit("discover", "discover", targetLabel, false, started, nil, "")
	return nil
}

// parseDiscoverOptions 解析参数。
func parseDiscoverOptions(arguments []string) (discoverOptions, bool, error) {
	options := discoverOptions{
		Duration: defaultDiscoverDuration,
		Round:    defaultDiscoverRound,
	}

	flagSet := NewFlagSet("discover")

	duration := flagSet.Int("duration", int(defaultDiscoverDuration/time.Second),
		"发现总时长（秒，0 = 持续到 CTRL-C）")
	round := flagSet.Int("round", int(defaultDiscoverRound/time.Second),
		"单轮组播监听窗口（秒）")
	flagSet.BoolVar(&options.NoCache, "no-cache", false, "不写入缓存")
	flagSet.BoolVar(&options.Sweep, "sweep", false,
		"组播之外追加 TCP 扫描（VPN / Termux / 防火墙环境）")
	flagSet.BoolVar(&options.SweepOnly, "sweep-only", false, "跳过组播，只做 TCP 扫描")
	flagSet.StringVar(&options.SweepTarget, "sweep-target", "",
		"TCP 扫描目标（CIDR 或单个 IP），默认取网卡所在 /24")
	flagSet.BoolVar(&options.MDNS, "mdns", false, "同时执行 mDNS / DNS-SD 摄像头发现（224.0.0.251:5353）")
	flagSet.BoolVar(&options.SSDP, "ssdp", false, "同时执行 SSDP / UPnP 摄像头发现（239.255.255.250:1900）")
	flagSet.BoolVar(&options.AllProtocols, "all-protocols", false, "同时启用 WS-Discovery + mDNS + SSDP 全部发现协议")

	verbose := flagSet.Bool("verbose", false, "输出判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出判定依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--duration": true, "--round": true, "--sweep-target": true,
	})

	done, err := ParseFlagSet(flagSet, flags, discoverUsage)
	if done {
		return options, true, err
	}

	if err != nil {
		return options, true, err
	}

	if len(positional) > 1 {
		return options, false, fmt.Errorf("只接受一个网卡参数，收到 %d 个：%s",
			len(positional), strings.Join(positional, " "))
	}

	if len(positional) == 1 {
		options.Interface = positional[0]
	}

	utilities.SetVerbose(*verbose)

	if *duration < 0 {
		return options, false, errors.New("--duration 不能为负（0 表示持续到 CTRL-C）")
	}

	if *round < 1 {
		return options, false, errors.New("--round 至少 1 秒")
	}

	options.Duration = time.Duration(*duration) * time.Second
	options.Round = time.Duration(*round) * time.Second

	// 总时长比单轮窗口还短时，把窗口收紧到总时长：
	// 否则 --duration 1 会实际跑满 3 秒，看起来像「不听话」。
	if options.Duration > 0 && options.Round > options.Duration {
		options.Round = options.Duration
	}

	if options.AllProtocols {
		options.MDNS = true
		options.SSDP = true
	}

	return options, false, nil
}

// runDiscovery 是发现主流程：先组播，再按需 TCP 扫描兜底。
func runDiscovery(ctx context.Context, options discoverOptions) error {
	selections, err := resolveDiscoveryInterfaces(options.Interface)
	if err != nil {
		return err
	}

	utilities.Heading("发现", constants.TOOL_NAME)

	durationLabel := "持续到 CTRL-C"
	if options.Duration > 0 {
		durationLabel = utilities.FormatDuration(options.Duration)
	}

	utilities.Block([]utilities.KeyValue{
		{Key: "网卡", Value: describeSelections(selections)},
		{Key: "总时长", Value: durationLabel},
		{Key: "单轮窗口", Value: utilities.FormatDuration(options.Round)},
		{Key: "组播目标", Value: constants.ONVIF_DISCOVERY_ADDR},
	}, 2)

	started := time.Now()

	seen := make(map[string]bool, 8)
	found := discoverCounts{}

	// TCP 扫描先跑：开启 --sweep 时用户要的是「确定结果」，
	// 组播只是补充手段，不该让确定能出结果的动作排在后面等。
	if options.Sweep || options.SweepOnly {
		if sweepError := runSweep(ctx, options, selections, seen, &found); sweepError != nil {
			utilities.Warn("TCP 扫描未完成: %v", sweepError)

			return sweepError
		}

		if options.SweepOnly {
			if options.MDNS || options.SSDP {
				runExtraProtocolDiscovery(ctx, options, selections, seen, &found)
			}

			return reportDiscoverySummary(found, seen, started, options, ctx.Err() != nil)
		}
	}

	if options.MDNS || options.SSDP {
		runExtraProtocolDiscovery(ctx, options, selections, seen, &found)
	}

	// 组播阶段使用「总时长」作为预算；已消耗的扫描时间会自然压缩剩余窗口。
	utilities.Info("开始监听 WS-Discovery 组播应答（每轮 %s）", utilities.FormatDuration(options.Round))
	utilities.Note("组播不跨网段；被防火墙 / VPN / Termux 限制时用 --sweep 走 TCP 扫描")

	// 动态行：TTY 上是一个原地转圈的 spinner + 进度条；
	// 管道 / CI 里自动降级成每 5 秒一行心跳。
	totalRounds := roundsFor(options)

	utilities.StartLive(discoveryStatusText(selections[0], 0, totalRounds, 0, options.Duration, 0))

	blocked := runMulticastRounds(ctx, options, selections, seen, &found, started, totalRounds)

	utilities.StopLive("")

	if blocked && !options.Sweep && ctx.Err() == nil {
		printMulticastDiagnosis(selections)
	}

	return reportDiscoverySummary(found, seen, started, options, ctx.Err() != nil)
}

// discoverCounts 记录不同来源的命中数。
type discoverCounts struct {
	Multicast int
	Sweep     int
	MDNS      int
	SSDP      int
}

// runExtraProtocolDiscovery 按开关执行 mDNS 与 SSDP 发现，补齐关闭 ONVIF 的摄像头设备。
func runExtraProtocolDiscovery(
	ctx context.Context,
	options discoverOptions,
	selections []common.InterfaceSelection,
	seen map[string]bool,
	found *discoverCounts,
) {
	window := options.Round
	if window <= 0 {
		window = 3 * time.Second
	}

	if options.MDNS {
		utilities.Info("开始执行 mDNS / DNS-SD 摄像头发现（窗口 %s）", utilities.FormatDuration(window))

		for _, selection := range selections {
			if ctx.Err() != nil {
				return
			}

			services, err := discovery.DiscoverMDNS(ctx, selection.IPv4, window)
			if err != nil {
				utilities.Warn("mDNS 发现失败（%s）: %v", displayInterface(selection), err)
				continue
			}

			for _, service := range services {
				key := fmt.Sprintf("mdns|%s|%d|%s", service.Host, service.Port, service.Instance)
				if seen[key] {
					continue
				}

				seen[key] = true
				found.MDNS++
				utilities.Success("mDNS 发现摄像头服务: %s:%d（%s）", service.Host, service.Port, service.App)
				printExtraDiscoveredService(service, "mDNS / DNS-SD")
				saveExtraDiscovery(service, options.NoCache)
			}
		}
	}

	if options.SSDP {
		utilities.Info("开始执行 SSDP / UPnP 摄像头发现（窗口 %s）", utilities.FormatDuration(window))

		for _, selection := range selections {
			if ctx.Err() != nil {
				return
			}

			services, err := discovery.DiscoverSSDP(ctx, selection.IPv4, window)
			if err != nil {
				utilities.Warn("SSDP 发现失败（%s）: %v", displayInterface(selection), err)
				continue
			}

			for _, service := range services {
				key := fmt.Sprintf("ssdp|%s|%d|%s", service.Host, service.Port, service.Location)
				if seen[key] {
					continue
				}

				seen[key] = true
				found.SSDP++
				utilities.Success("SSDP 发现摄像头设备: %s:%d（%s）", service.Host, service.Port, service.App)
				printExtraDiscoveredService(service, "SSDP / UPnP")
				saveExtraDiscovery(service, options.NoCache)
			}
		}
	}
}

func printExtraDiscoveredService(service discovery.Service, source string) {
	pairs := []utilities.KeyValue{
		{Key: "主机", Value: service.Host},
		{Key: "端口", Value: fmt.Sprintf("%d", service.Port)},
		{Key: "来源", Value: source},
	}

	if service.App != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "识别", Value: service.App})
	}
	if service.Manufacturer != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "厂商", Value: service.Manufacturer})
	}
	if service.Model != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "型号", Value: service.Model})
	}
	if service.Instance != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "实例", Value: service.Instance})
	}
	if service.ServiceType != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "服务类型", Value: service.ServiceType})
	}
	if service.Location != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "描述地址", Value: service.Location})
	}
	if len(service.Evidence) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "依据", Value: strings.Join(service.Evidence, "；")})
	}

	utilities.Block(pairs, 3)
}

func saveExtraDiscovery(service discovery.Service, noCache bool) {
	if noCache || service.Host == "" || service.Manufacturer == "" {
		return
	}

	storage.UpsertOnvifDiscovery(service.Host, service.Manufacturer)
	utilities.Note("已写入缓存：%s（%s）", service.Host, service.Manufacturer)
}

// runMulticastRounds 执行组播轮次，返回「组播是否被系统拦掉」。
func runMulticastRounds(
	ctx context.Context,
	options discoverOptions,
	selections []common.InterfaceSelection,
	seen map[string]bool,
	found *discoverCounts,
	started time.Time,
	totalRounds int,
) bool {
	deadline := started.Add(options.Duration)

	blocked := false
	pass := 0
	lastErrorKey := ""

	for {
		if options.Duration > 0 && !time.Now().Before(deadline) {
			break
		}

		select {
		case <-ctx.Done():
			return blocked
		default:
		}

		pass++

		for _, selection := range selections {
			if options.Duration > 0 && !time.Now().Before(deadline) {
				break
			}

			// 动态行：即使组播一个回应都没有，也能看出「还在等」。
			utilities.UpdateLive(discoveryStatusText(
				selection, pass, totalRounds, time.Since(started), options.Duration, len(seen)))

			devices, err := onvif.Discover(ctx, selection.IPv4, options.Round)
			if err != nil {
				key := stableErrorKey(err)

				var multicastError *onvif.MulticastError
				if errors.As(err, &multicastError) {
					blocked = true

					if key != lastErrorKey {
						utilities.Warn("组播探针发不出去: %v", multicastError.Err)
						lastErrorKey = key
					}

					// 发送链路已经断了，继续空转只会让人以为卡死。
					return blocked
				}

				if key != lastErrorKey {
					utilities.Warn("本轮发现失败: %v", err)
					lastErrorKey = key
				}

				continue
			}

			for _, device := range devices {
				if policy := storage.ActiveScope(); policy != nil && policy.CheckHost(device.Host) != nil {
					utilities.Note("授权边界已忽略越界组播设备: %s:%d", device.Host, device.Port)
					continue
				}

				key := fmt.Sprintf("%s|%d", device.Host, device.Port)
				if seen[key] {
					continue
				}

				seen[key] = true
				found.Multicast++
				device.DiscoveryInterface = selection.Name

				utilities.Success("组播发现 ONVIF 设备: %s:%d", device.Host, device.Port)
				printDiscoveredDevice(device, "WS-Discovery 组播")
				saveDiscovery(device, options.NoCache)
			}
		}
	}

	return blocked
}

// resolveDiscoveryInterfaces 解析网卡参数。
func resolveDiscoveryInterfaces(interfaceName string) ([]common.InterfaceSelection, error) {
	switch {
	case strings.EqualFold(interfaceName, "all"):
		listed, err := common.ListDiscoveryInterfaces()
		if err != nil {
			return nil, fmt.Errorf("枚举网卡失败: %w", err)
		}

		if len(listed) == 0 {
			return nil, errors.New("没有可用的 IPv4 网卡（检查是否联网 / 是否只有回环）")
		}

		return listed, nil

	case interfaceName == "":
		selection := common.GetDefaultInterface()

		if selection.Name != "" {
			utilities.Warn("未指定网卡，使用默认出口 %s（%s）",
				selection.Name, common.FormatInterfaceSubnet(selection))
		} else if selection.IPv4 != "" {
			utilities.Warn("未指定网卡，使用默认地址 %s", selection.IPv4)
		} else {
			utilities.Warn("未指定网卡，交给系统自动选择")

			// 没有可用出口时不阻断：仍允许用 --sweep-target 指定目标。
		}

		return []common.InterfaceSelection{selection}, nil

	default:
		selection := common.ResolveInterfaceSelection(interfaceName)
		if selection.IPv4 == "" {
			return nil, fmt.Errorf("无法解析网卡 %q 的 IPv4 地址；可用网卡：%s",
				interfaceName, availableInterfaces())
		}

		return []common.InterfaceSelection{selection}, nil
	}
}

// describeSelections 生成「en0 192.168.1.0/24 · wlan0 …」形式的一行描述。
func describeSelections(selections []common.InterfaceSelection) string {
	parts := make([]string, 0, len(selections))

	for _, selection := range selections {
		name := selection.Name
		if name == "" {
			name = "默认网卡"
		}

		if subnet := common.FormatInterfaceSubnet(selection); subnet != "" {
			parts = append(parts, fmt.Sprintf("%s %s", name, subnet))
			continue
		}

		parts = append(parts, name)
	}

	return strings.Join(parts, " · ")
}

// availableInterfaces 列出可用网卡名，供报错提示。
func availableInterfaces() string {
	selections, err := common.ListDiscoveryInterfaces()
	if err != nil || len(selections) == 0 {
		return "（未检测到）"
	}

	names := make([]string, 0, len(selections))
	for _, selection := range selections {
		names = append(names, selection.Name)
	}

	return strings.Join(names, ", ")
}

// roundsFor 计算组播总轮次；持续模式返回 0（不显示第 n/N 轮）。
func roundsFor(options discoverOptions) int {
	if options.Duration <= 0 || options.Round <= 0 {
		return 0
	}

	rounds := int(options.Duration / options.Round)
	if rounds < 1 {
		rounds = 1
	}

	return rounds
}

// discoveryStatusText 组装动态行文本：
//
//	[#####-------] 42% · en0 192.168.1.0/24 · 第 2/5 轮 · 已发现 0 台
//
// 进度条用 ASCII（#/-），不依赖 Unicode 块字符，CJK 宽度设置下不会错位。
func discoveryStatusText(
	selection common.InterfaceSelection,
	pass int,
	totalRounds int,
	elapsed time.Duration,
	duration time.Duration,
	discovered int,
) string {
	parts := make([]string, 0, 5)

	if duration > 0 {
		fraction := float64(elapsed) / float64(duration)
		parts = append(parts, progressBar(fraction, 12), fmt.Sprintf("%3.0f%%", fraction*100))
	}

	if pass > 0 {
		if totalRounds > 0 {
			parts = append(parts, fmt.Sprintf("第 %d/%d 轮", pass, totalRounds))
		} else {
			parts = append(parts, fmt.Sprintf("第 %d 轮", pass))
		}
	}

	parts = append(parts, displayInterface(selection))

	if duration <= 0 {
		parts = append(parts, "已用 "+utilities.FormatDuration(elapsed))
	}

	parts = append(parts, fmt.Sprintf("已发现 %d 台", discovered))

	return strings.Join(parts, " · ")
}

// progressBar 生成百分比条：[####--------]。
func progressBar(fraction float64, width int) string {
	if width <= 0 {
		return ""
	}

	if fraction < 0 {
		fraction = 0
	}

	if fraction > 1 {
		fraction = 1
	}

	filled := int(fraction*float64(width) + 0.5)
	if filled > width {
		filled = width
	}

	return "[" + strings.Repeat("#", filled) + strings.Repeat("-", width-filled) + "]"
}

// durationLabel 输出总时长标签；持续模式显示「∞」。
func durationLabel(duration time.Duration) string {
	if duration <= 0 {
		return "∞"
	}

	return utilities.FormatDuration(duration)
}

// printMulticastDiagnosis 在组播被系统拦掉时给出针对性建议。
//
// 三平台各有各的坑：macOS 需要「本地网络」权限、Termux 拿不到
// MulticastLock、其余多是 VPN / 防火墙丢弃组播。提示必须能直接照做。
func printMulticastDiagnosis(selections []common.InterfaceSelection) {
	utilities.Warn("组播发送被系统拒绝，继续等待不会有结果")

	utilities.Info("可能原因与处置：")
	utilities.Block([]utilities.KeyValue{
		{Key: "1", Value: "改用 TCP 扫描：pwncamera discover " + primaryInterfaceName(selections) + " --sweep"},
		{Key: "2", Value: "断开 VPN / 代理后重试（组播常被 VPN 路由吞掉）"},
		{Key: "3", Value: "macOS 13+：系统设置 → 隐私与安全性 → 本地网络，允许终端访问"},
		{Key: "4", Value: "Termux：Android 限制组播，建议统一用 --sweep 或直接 scan <IP>"},
	}, 2)
}

// primaryInterfaceName 返回第一块网卡名，用于拼接建议命令。
func primaryInterfaceName(selections []common.InterfaceSelection) string {
	if len(selections) == 0 {
		return ""
	}

	if selections[0].Name == "" {
		return ""
	}

	return selections[0].Name
}

// saveDiscovery 把发现结果写入缓存。
func saveDiscovery(device model.DiscoveryDevice, noCache bool) {
	if noCache || device.Host == "" {
		return
	}

	scope := onvif.ParseScopes(device.Scopes)
	manufacturer := scope.Manufacturer
	if manufacturer == "" && scope.MAC != "" {
		if oui, ok := storage.LookupOUI(scope.MAC); ok {
			manufacturer = oui.Vendor
		}
	}
	if manufacturer == "" {
		return
	}

	storage.UpsertOnvifDiscovery(device.Host, manufacturer)
	utilities.Note("已写入缓存：%s（%s）", device.Host, manufacturer)
}

// printDiscoveredDevice 输出一台设备的发现块。
func printDiscoveredDevice(device model.DiscoveryDevice, source string) {
	protocol := "http"
	if device.UseHTTPS {
		protocol = "https"
	}

	scopes := onvif.ParseScopes(device.Scopes)

	pairs := []utilities.KeyValue{
		{Key: "主机", Value: device.Host},
		{Key: "端口", Value: fmt.Sprintf("%d", device.Port)},
		{Key: "协议", Value: protocol},
		{Key: "来源", Value: source},
	}

	if len(device.Types) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "类型", Value: onvif.FormatTypes(device.Types)})
	}

	if len(device.XAddrs) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "XAddrs", Value: strings.Join(device.XAddrs, ", ")})
	}

	if scopes.Manufacturer != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "厂商", Value: scopes.Manufacturer})
	}
	if scopes.Name != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "名称", Value: scopes.Name})
	}
	if scopes.Hardware != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "硬件", Value: scopes.Hardware})
	}
	if scopes.MAC != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "MAC", Value: scopes.MAC})
		if oui, ok := storage.LookupOUI(scopes.MAC); ok {
			pairs = append(pairs, utilities.KeyValue{Key: "OUI 推断", Value: oui.Display})
		}
	}
	if scopes.Country != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "国家", Value: scopes.Country})
	}
	if scopes.Capabilities != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "能力", Value: scopes.Capabilities})
	}

	utilities.Block(pairs, 3)
}

// reportDiscoverySummary 输出收尾摘要。
func reportDiscoverySummary(
	found discoverCounts,
	seen map[string]bool,
	started time.Time,
	options discoverOptions,
	interrupted bool,
) error {
	utilities.StopProgress()

	utilities.Heading("结果", "")

	elapsed := time.Since(started)

	if len(seen) == 0 {
		utilities.Warn("未发现 ONVIF 设备（用时 %s）", utilities.FormatDuration(elapsed))
		utilities.Info("组播监听：%s · TCP 扫描：%s",
			doneLabel(!options.SweepOnly), doneLabel(options.Sweep || options.SweepOnly))

		if !options.Sweep && !options.SweepOnly {
			command := "pwncamera discover --sweep"
			if name := strings.TrimSpace(options.Interface); name != "" {
				command = "pwncamera discover " + name + " --sweep"
			}

			utilities.Info("下一步：%s（TCP 扫描，不依赖组播）", utilities.Bold(command))
			utilities.Info("或直接对已知 IP 评估：pwncamera scan <IP>")
		}

		return nil
	}

	summaryPairs := []utilities.KeyValue{
		{Key: "合计", Value: fmt.Sprintf("%d 台", len(seen))},
		{Key: "组播", Value: fmt.Sprintf("%d 台", found.Multicast)},
		{Key: "TCP 扫描", Value: fmt.Sprintf("%d 台", found.Sweep)},
	}

	if options.MDNS || found.MDNS > 0 {
		summaryPairs = append(summaryPairs, utilities.KeyValue{Key: "mDNS", Value: fmt.Sprintf("%d 条", found.MDNS)})
	}
	if options.SSDP || found.SSDP > 0 {
		summaryPairs = append(summaryPairs, utilities.KeyValue{Key: "SSDP", Value: fmt.Sprintf("%d 条", found.SSDP)})
	}

	summaryPairs = append(summaryPairs, utilities.KeyValue{Key: "用时", Value: utilities.FormatDuration(elapsed)})

	utilities.Block(summaryPairs, 2)

	if interrupted {
		utilities.Info("已由 CTRL-C 中断，以上为已发现结果")
	}

	return nil
}

// doneLabel 把布尔值渲染成「已执行 / 未执行」。
func doneLabel(value bool) string {
	if value {
		return "已执行"
	}

	return "未执行"
}

// stableErrorKey 提取错误的稳定部分用于去重。
//
// 网络错误里带本地临时端口（"write udp4 192.168.1.117:49618->..."），
// 每次重试都不一样；直接比较全文会让去重失效，退化成刷屏。
func stableErrorKey(err error) string {
	message := err.Error()

	if index := strings.LastIndex(message, ": "); index >= 0 {
		return message[index+2:]
	}

	return message
}

// displayInterface 格式化网卡标签用于心跳行。
func displayInterface(selection common.InterfaceSelection) string {
	name := selection.Name
	if name == "" {
		name = "默认网卡"
	}

	subnet := common.FormatInterfaceSubnet(selection)
	if subnet == "" {
		return name
	}

	return fmt.Sprintf("%s %s", name, subnet)
}
