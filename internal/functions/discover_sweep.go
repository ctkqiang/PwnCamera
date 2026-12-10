// discover_sweep.go 实现 `discover --sweep`：不依赖组播的 TCP 扫描兜底。
//
// 为什么需要它：WS-Discovery 走组播，而组播在以下场景经常直接不可用——
// VPN / 代理接管路由、企业防火墙丢弃、macOS 未授予「本地网络」权限、
// Termux 拿不到 Android 的 MulticastLock。此时设备本身完全正常，
// 只是「喊不到」。TCP 扫描不依赖组播，只要路由可达就能发现。
package functions

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const (
	// sweepWorkers 是并发探测的主机数：/24 网段 254 台主机，
	// 64 并发下单个网段通常 10 秒内扫完，又不会把家用路由器打满。
	sweepWorkers = 64
	// sweepDialTimeout 是单端口 TCP 存活判定超时。
	sweepDialTimeout = 600 * time.Millisecond
	// sweepProbeTimeout 是确认「确实是 ONVIF」的 SOAP 探测超时。
	sweepProbeTimeout = 1500 * time.Millisecond
	// maxSweepHosts 是单次扫描的主机上限，防止手滑写个 /8。
	maxSweepHosts = 1024
)

// fallbackOnvifPorts 在知识库加载失败时使用。
var fallbackOnvifPorts = []int{80, 443, 8000, 8001, 8080, 8899}

// runSweep 扫描网段内的 ONVIF 端口并把命中写入 seen。
//
// 目标来源：--sweep-target 显式指定，否则逐块网卡取其所在 /24。
// 多网卡（all）时逐个扫描，避免只扫了默认出口。
func runSweep(
	ctx context.Context,
	options DiscoverOptions,
	selections []common.InterfaceSelection,
	seen map[string]bool,
	found *discoverCounts,
) error {
	type Target struct {
		network string
		localIP string
	}

	targets := make([]Target, 0, len(selections))
	seenNetworks := make(map[string]bool, len(selections))

	if explicit := strings.TrimSpace(options.SweepTarget); explicit != "" {
		// 显式目标的地址族决定本机地址用哪一侧：v6 网段要拿 IPv6 做
		// 「跳过本机」比对，用 v4 永远匹配不上。
		normalized := common.NormalizeHost(explicit)
		localIP := ""

		parsed := net.ParseIP(normalized)
		isIPv6 := common.IsIPv6Subnet(explicit) || (parsed != nil && parsed.To4() == nil)

		if len(selections) > 0 {
			if isIPv6 {
				localIP = selections[0].IPv6
			} else {
				localIP = selections[0].IPv4
			}
		}

		targets = append(targets, Target{network: explicit, localIP: localIP})
	} else {
		for _, selection := range selections {
			if subnet := common.FormatInterfaceSubnet(selection); subnet != "" && !seenNetworks[subnet] {
				seenNetworks[subnet] = true
				targets = append(targets, Target{network: subnet, localIP: selection.IPv4})
			}

			// IPv6 是附加目标：前缀过宽（接口常见的 /64）时跳过并给出
			// 可执行的下一步，不能让整轮扫描因为一个无法枚举的网段失败。
			if subnet := common.FormatInterfaceIPv6Subnet(selection); subnet != "" && !seenNetworks[subnet] {
				if common.SubnetPrefixLen(subnet) < common.IPv6AutoScanMaxPrefix {
					utilities.Info("网卡 %s 的 IPv6 网段 %s 过宽，已跳过；如需扫描请用 --sweep-target 指定 /%d 以内的 CIDR",
						selection.Name, subnet, common.IPv6AutoScanMaxPrefix)
				} else {
					seenNetworks[subnet] = true
					targets = append(targets, Target{network: subnet, localIP: selection.IPv6})
				}
			}
		}
	}

	if len(targets) == 0 {
		return errors.New("没有可用的网卡地址，请用 --sweep-target 指定 CIDR 或 IP")
	}

	for _, entry := range targets {
		if err := sweepNetwork(ctx, options, entry.network, entry.localIP, seen, found); err != nil {
			return err
		}

		if ctx.Err() != nil {
			return nil
		}
	}

	return nil
}

// sweepNetwork 扫描单个网段。
func sweepNetwork(
	ctx context.Context,
	options DiscoverOptions,
	Target string,
	localIP string,
	seen map[string]bool,
	found *discoverCounts,
) error {
	hosts, networkLabel, err := SweepHosts(Target, localIP)
	if err != nil {
		return err
	}

	if len(hosts) == 0 {
		return fmt.Errorf("%s 里没有可扫描的主机", networkLabel)
	}

	hosts, err = GuardTargetHosts("discover", "sweep", hosts, networkLabel)
	if err != nil {
		return err
	}

	ports := SweepPorts()

	utilities.Heading("TCP 扫描", networkLabel)
	utilities.Block([]utilities.KeyValue{
		{Key: "目标", Value: networkLabel},
		{Key: "主机", Value: fmt.Sprintf("%d 台", len(hosts))},
		{Key: "端口", Value: joinInts(ports)},
		{Key: "并发", Value: fmt.Sprintf("%d", sweepWorkers)},
	}, 2)

	utilities.Info("不依赖组播：先 TCP 探活，再用 SOAP 确认是否为 ONVIF 设备")

	tasks := make(chan string)
	started := time.Now()

	var (
		waitGroup sync.WaitGroup
		stateLock sync.Mutex
		completed int
	)

	workers := sweepWorkers
	if workers > len(hosts) {
		workers = len(hosts)
	}

	utilities.StartProgress("准备 TCP 扫描...")
	utilities.SetProgressStart()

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

				device, ok := probeOnvifHost(ctx, host, ports)

				stateLock.Lock()

				if ok {
					key := fmt.Sprintf("%s|%d", device.Host, device.Port)
					if !seen[key] {
						seen[key] = true
						found.Sweep++

						utilities.Success("TCP 扫描发现 ONVIF 设备: %s:%d", device.Host, device.Port)
						printDiscoveredDevice(device, "TCP 扫描")
						saveDiscovery(device, options.NoCache)
					}
				}

				completed++
				utilities.UpdateProgress(completed, len(hosts), "扫描 "+host)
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

			return nil
		case tasks <- host:
		}
	}

	close(tasks)
	waitGroup.Wait()
	utilities.StopProgress()

	utilities.Info("TCP 扫描完成：%d 台主机 / %s", len(hosts), utilities.FormatDuration(time.Since(started)))

	return nil
}

// probeOnvifHost 依次尝试端口，命中一个就停止（同一台设备通常只开一个）。
func probeOnvifHost(ctx context.Context, host string, ports []int) (model.DiscoveryDevice, bool) {
	for _, port := range ports {
		select {
		case <-ctx.Done():
			return model.DiscoveryDevice{}, false
		default:
		}

		if !common.IsTCPPortOpen(host, port, sweepDialTimeout) {
			continue
		}

		if !onvif.ProbeService(ctx, host, port, sweepProbeTimeout) {
			continue
		}

		return model.DiscoveryDevice{
			Host:     host,
			Port:     port,
			UseHTTPS: UsesHTTPS(port),
			XAddrs: []string{fmt.Sprintf("%s://%s:%d/onvif/device_service",
				schemeFor(port), common.BracketHost(host), port)},
		}, true
	}

	return model.DiscoveryDevice{}, false
}

// sweepPorts 返回要尝试的 ONVIF 端口；知识库不可用时退回内置子集。
func SweepPorts() []int {
	knowledge, err := storage.LoadOnvifKnowledgeBase()
	if err != nil || len(knowledge.Ports) == 0 {
		return append([]int(nil), fallbackOnvifPorts...)
	}

	seen := make(map[int]bool, len(knowledge.Ports))
	ports := make([]int, 0, len(knowledge.Ports))

	for _, port := range knowledge.Ports {
		if port <= 0 || port > 65535 || seen[port] {
			continue
		}

		seen[port] = true
		ports = append(ports, port)
	}

	sort.Ints(ports)

	return ports
}

// sweepHosts 把 --sweep-target 展开成主机列表，返回列表与可读网段标签。
//
// 规则：
//   - 单个 IP（v4/v6）→ 只扫这一台；
//   - IPv4 CIDR  → 展开主机位；小于 /24 时收紧到 /24，避免一次扫太多；
//   - IPv6 CIDR  → 展开主机位；不收紧（v6 没有「同 /24」的现场经验），
//     但前缀必须 ≥ /118，否则地址数超过 maxSweepHosts 直接报错；
//   - 空字符串 → 由调用方用网卡地址拼出网段。
func SweepHosts(Target string, localIP string) ([]string, string, error) {
	trimmed := common.NormalizeHost(strings.TrimSpace(Target))

	if trimmed == "" {
		return nil, "", errors.New("扫描目标为空")
	}

	if !strings.Contains(trimmed, "/") {
		if net.ParseIP(trimmed) == nil {
			return nil, "", fmt.Errorf("扫描目标 %q 不是合法的 IP 或 CIDR", Target)
		}

		return []string{trimmed}, trimmed, nil
	}

	_, network, err := net.ParseCIDR(trimmed)
	if err != nil {
		return nil, "", fmt.Errorf("扫描目标 %q 不是合法的 CIDR", Target)
	}

	ones, bits := network.Mask.Size()

	if bits == 128 {
		return sweepIPv6Hosts(Target, network, ones, localIP)
	}

	if bits != 32 {
		return nil, "", fmt.Errorf("只支持 IPv4 / IPv6 网段，收到 %q", Target)
	}

	// 小于 /24 的网段收紧到 /24：家用/办公场景里摄像头几乎都在同 /24，
	// 扫更大的网段对现场没有帮助，却会把耗时和噪声放大 256 倍。
	if ones < 24 {
		network = (&net.IPNet{
			IP:   network.IP.Mask(net.CIDRMask(24, 32)),
			Mask: net.CIDRMask(24, 32),
		})
		ones = 24
	}

	limit := 1 << (32 - ones)
	if limit > maxSweepHosts {
		return nil, "", fmt.Errorf("网段 %q 太大（%d 台主机），请用更小的 CIDR", Target, limit)
	}

	base := network.IP.To4()
	if base == nil {
		return nil, "", fmt.Errorf("无法解析网段 %q", Target)
	}

	start := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])

	hosts := make([]string, 0, limit)

	for offset := 1; offset < limit-1; offset++ {
		value := start + uint32(offset)

		host := fmt.Sprintf("%d.%d.%d.%d",
			byte(value>>24), byte(value>>16), byte(value>>8), byte(value))

		if host == localIP {
			continue
		}

		hosts = append(hosts, host)
	}

	return hosts, network.String(), nil
}

// sweepIPv6Hosts 展开 IPv6 网段的主机位。
//
// 与 v4 的两处差异来自协议本身：
//   - 没有广播地址，末位地址可用；偏移 0 是子网路由器任播地址，跳过；
//   - 前缀比 /118 更宽时地址数指数增长（/64 = 2^64），必须显式拒绝，
//     并提示用 --sweep-target 给出紧凑 CIDR，而不是让用户等到超时。
func sweepIPv6Hosts(Target string, network *net.IPNet, ones int, localIP string) ([]string, string, error) {
	if ones < ipv6SweepMinPrefix {
		return nil, "", fmt.Errorf(
			"IPv6 网段 %q 太宽（当前 /%d，需前缀 ≥ /%d 才能扫描，/64 等宽网段无法枚举），请给出更紧凑的 CIDR，如 %s/%d",
			Target, ones, ipv6SweepMinPrefix, network.IP, ipv6SweepMinPrefix)
	}

	limit := 1 << (128 - ones)
	if limit > maxSweepHosts {
		return nil, "", fmt.Errorf("网段 %q 太大（%d 台主机），请用更小的 CIDR", Target, limit)
	}

	base := network.IP.To16()
	if base == nil {
		return nil, "", fmt.Errorf("无法解析网段 %q", Target)
	}

	hosts := make([]string, 0, limit)

	for offset := 1; offset < limit; offset++ {
		host := addIPv6Offset(base, offset)
		if host == localIP {
			continue
		}

		hosts = append(hosts, host)
	}

	return hosts, network.String(), nil
}

// ipv6SweepMinPrefix 是 IPv6 扫描允许的最宽前缀：/118 恰好 1024 个
// 地址，与 maxSweepHosts 对齐。接口上常见的 /64 无法枚举，必须由
// 用户显式收紧（如 2001:db8:1:1::/118）。
const ipv6SweepMinPrefix = 118

// addIPv6Offset 在 128 位地址上加偏移并返回字符串形式（带进位）。
// 主机位不超过 10 位时偏移远小于 2^64，逐字节进位足够。
func addIPv6Offset(base net.IP, offset int) string {
	address := make(net.IP, net.IPv6len)
	copy(address, base)

	carry := offset
	for index := net.IPv6len - 1; index >= 0 && carry > 0; index-- {
		sum := int(address[index]) + carry
		address[index] = byte(sum)
		carry = sum >> 8
	}

	return address.String()
}

// usesHTTPS 判断端口是否按 HTTPS 处理。
func UsesHTTPS(port int) bool {
	return port == 443 || port == 8443
}

// schemeFor 返回端口对应的协议名。
func schemeFor(port int) string {
	if UsesHTTPS(port) {
		return "https"
	}

	return "http"
}
