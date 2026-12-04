// hunt_scope.go 负责 hunt 的「扫描范围」：把网卡掩码 / 显式 CIDR 展开成
// 候选主机，并决定哪些网段可以用邻居表（ARP）做存活裁剪。
//
// 旧实现把一切大于 /24 的网段收紧到 /24，导致商场 /16 网络里只扫了
// 254 个地址；这里改成按真实掩码展开（上限 /16），大网段再配合
// 邻居发现只探测真实在线的主机，避免「扫得全」变成「扫到超时」。
package functions

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/discovery"
)

const (
	// huntMaxHosts 是单次狩猎的候选主机上限（一个 /16 的可用主机数）。
	// 再大的网段要求用户给更小的 CIDR：扫描 /8 既不现实，也会让
	// 结果里混入过多无关主机。
	huntMaxHosts = 65534
	// huntAutoSubnetBudget 是「不加 --wide 时」自动按掩码扫描的上限。
	// /22 恰好 1022 台，覆盖商场常见的 /22 分区；更大的网段默认退回
	// 本 /24 并提示用 --wide，避免默认命令突然跑上几十分钟。
	huntAutoSubnetBudget = 1024
	// huntNeighborFallbackLimit 是邻居发现不可用时允许完整扫描的主机上限。
	// 超过这个规模又没有存活裁剪，TCP 扫描的时间不可接受；此时宁可
	// 报错并让用户缩小 CIDR（或显式 --no-neighbor 接受长扫描）。
	huntNeighborFallbackLimit = 4096
)

// huntScope 是候选主机与网段元数据。
type huntScope struct {
	// Hosts 是按地址排序后的候选主机。
	Hosts []string
	// Label 是展示用目标（如 en0 192.168.1.0/24）。
	Label string
	// Subnets 是实际扫描的 CIDR 列表，用于过滤广播发现结果。
	Subnets []string
	// OnLink 表示所有 IPv4 候选都位于网卡直连广播域，可以做 ARP 存活裁剪。
	OnLink bool
	// InterfaceIP 是直连网卡的 IPv4 地址，邻居发现从它发包。
	InterfaceIP string
	// Hint 是「网段被限制」时给用户的下一步提示。
	Hint string
}

// contains 判断主机是否属于本次扫描范围。
func (scope huntScope) contains(host string) bool {
	if len(scope.Subnets) == 0 {
		for _, candidate := range scope.Hosts {
			if candidate == host {
				return true
			}
		}

		return false
	}

	for _, subnet := range scope.Subnets {
		if !strings.Contains(subnet, "/") {
			if subnet == host {
				return true
			}

			continue
		}

		if common.SubnetContains(subnet, host) {
			return true
		}
	}

	return false
}

// huntScopeFor 把 huntOptions 解析成扫描范围。
func huntScopeFor(options huntOptions) (huntScope, error) {
	target := strings.TrimSpace(options.Target)
	normalized := common.NormalizeHost(target)

	// 显式 IP / CIDR：用户已经明确授权这个范围，按原样展开（上限 /16）。
	if target != "" && (strings.Contains(target, "/") || net.ParseIP(normalized) != nil) {
		return huntScopeForExplicit(target, normalized)
	}

	selections, err := resolveHuntInterfaces(target)
	if err != nil {
		return huntScope{}, err
	}

	scope := huntScope{}
	seenHosts := make(map[string]bool, 256)
	seenSubnets := make(map[string]bool, 4)
	labels := make([]string, 0, len(selections))
	multiInterface := len(selections) > 1

	addHosts := func(hosts []string) {
		for _, host := range hosts {
			if seenHosts[host] {
				continue
			}

			seenHosts[host] = true
			scope.Hosts = append(scope.Hosts, host)
		}
	}

	for _, selection := range selections {
		if selection.IPv4 != "" {
			subnet := common.FormatInterfaceSubnet(selection)
			if subnet == "" {
				subnet = common.Network24(selection.IPv4)
			}

			scannedSubnet, hint, subnetErr := huntSubnetForInterface(selection, subnet, options.Wide)
			if subnetErr != nil {
				return huntScope{}, subnetErr
			}

			hosts, label, expandErr := common.IPv4SubnetHosts(scannedSubnet, huntMaxHosts)
			if expandErr != nil {
				return huntScope{}, expandErr
			}

			addHosts(hosts)

			if !seenSubnets[label] {
				seenSubnets[label] = true
				scope.Subnets = append(scope.Subnets, label)
			}

			labels = append(labels, huntScannedLabel(selection, label))

			if hint != "" {
				scope.Hint = hint
			}

			if !multiInterface {
				scope.OnLink = true
				scope.InterfaceIP = selection.IPv4
			}
		}

		// IPv6 是附加目标：沿用 discover 的 /118 限制，并明确不参与 ARP 裁剪。
		ipv6Subnet := common.FormatInterfaceIPv6Subnet(selection)
		if ipv6Subnet != "" && !seenSubnets[ipv6Subnet] {
			if common.SubnetPrefixLen(ipv6Subnet) < common.IPv6AutoScanMaxPrefix {
				scope.Hint = fmt.Sprintf("网卡 %s 的 IPv6 网段 %s 过宽，已跳过；如需狩猎请用 --target 指定 /%d 以内的 CIDR",
					selection.Name, ipv6Subnet, common.IPv6AutoScanMaxPrefix)
				continue
			}

			subnetHosts, _, sweepError := sweepHosts(ipv6Subnet, selection.IPv6)
			if sweepError != nil {
				return huntScope{}, sweepError
			}

			seenSubnets[ipv6Subnet] = true
			scope.Subnets = append(scope.Subnets, ipv6Subnet)
			addHosts(subnetHosts)

			if len(labels) == 0 || labels[len(labels)-1] != huntScannedLabel(selection, ipv6Subnet) {
				labels = append(labels, huntScannedLabel(selection, ipv6Subnet))
			}
		}
	}

	if len(scope.Hosts) == 0 {
		return huntScope{}, errors.New("没有可用的网段，请用 --target 指定 CIDR 或 IP")
	}

	sortHosts(scope.Hosts)
	scope.Label = strings.Join(labels, " · ")

	return scope, nil
}

// huntScopeForExplicit 处理用户显式给出的 IP / CIDR。
func huntScopeForExplicit(target string, normalized string) (huntScope, error) {
	selection := common.GetLANInterface()
	scope := huntScope{Label: normalized}

	isIPv6 := strings.Contains(normalized, ":")

	if strings.Contains(target, "/") {
		if isIPv6 {
			localIP := ""
			if selection.IPv6 != "" {
				localIP = selection.IPv6
			}

			hosts, label, err := sweepHosts(target, localIP)
			if err != nil {
				return huntScope{}, err
			}

			scope.Hosts = hosts
			scope.Label = label
			scope.Subnets = []string{label}

			return scope, nil
		}

		hosts, label, err := common.IPv4SubnetHosts(target, huntMaxHosts)
		if err != nil {
			return huntScope{}, err
		}

		scope.Hosts = hosts
		scope.Label = label
		scope.Subnets = []string{label}

		matched, direct := interfaceForSubnet(label)
		scope.OnLink = direct
		scope.InterfaceIP = matched.IPv4

		return scope, nil
	}

	// 单个 IP：/32 只包含自身。
	scope.Hosts = []string{normalized}
	scope.Label = normalized

	if isIPv6 {
		return scope, nil
	}

	scope.Subnets = []string{normalized + "/32"}

	matched, direct := interfaceForSubnet(normalized + "/32")
	scope.OnLink = direct
	scope.InterfaceIP = matched.IPv4

	return scope, nil
}

// interfaceForSubnet 找到目标网段所在的直连网卡。
//
// 不能只看 GetLANInterface：默认网卡可能是 bridge0（热点网桥），
// 而目标 192.168.1.0/30 实际在 en0 上。
func interfaceForSubnet(subnet string) (common.InterfaceSelection, bool) {
	selections, err := common.ListDiscoveryInterfaces()
	if err == nil {
		for _, selection := range selections {
			if selection.IPv4 == "" {
				continue
			}

			if common.SubnetWithinInterface(subnet, selection) {
				return selection, true
			}
		}
	}

	return common.GetLANInterface(), false
}

// huntSubnetForInterface 决定自动模式下实际扫描的网段。
//
// /22 以内按真实掩码扫；更大的网段默认退回本 /24 并给出 --wide 提示，
// 只有显式 --wide 才展开到 /16。这样默认命令不会因为运营商 /16 掩码
// 突然扫描 6 万台主机。
func huntSubnetForInterface(selection common.InterfaceSelection, subnet string, wide bool) (string, string, error) {
	prefix := common.SubnetPrefixLen(subnet)
	if prefix < 0 {
		subnet = common.Network24(selection.IPv4)
		prefix = 24
	}

	if prefix < 16 {
		if wide {
			return "", "", fmt.Errorf("网卡 %s 的网段 %s 超过单个 /16，请用 --target 指定更小的 CIDR",
				selection.Name, subnet)
		}

		return common.Network24(selection.IPv4), fmt.Sprintf(
			"网卡 %s 的掩码为 /%d（%s），默认只扫本 /24；加 --wide 可扫描整个网段（上限 /16）",
			selection.Name, prefix, subnet), nil
	}

	if wide {
		return subnet, "", nil
	}

	// /22（1022 台）以内默认完整扫描；/21 及更宽（>1024 台）退回本 /24。
	if prefix >= 22 {
		return subnet, "", nil
	}

	hostCount := uint64(1)<<uint(32-prefix) - 2
	return common.Network24(selection.IPv4), fmt.Sprintf(
		"网卡 %s 的掩码为 /%d（约 %d 台主机），默认只扫本 /24；加 --wide 可扫描整个网段（上限 /16）",
		selection.Name, prefix, hostCount), nil
}

// huntScannedLabel 生成「网卡 + 实际扫描网段」的展示标签。
func huntScannedLabel(selection common.InterfaceSelection, subnet string) string {
	name := selection.Name
	if name == "" {
		name = "默认网卡"
	}

	if subnet == "" {
		return name
	}

	return name + " " + subnet
}

// huntHosts 是 huntScopeFor 的简化包装，保留给单元测试使用。
func huntHosts(options huntOptions) ([]string, string, error) {
	scope, err := huntScopeFor(options)
	if err != nil {
		return nil, "", err
	}

	return scope.Hosts, scope.Label, nil
}

// huntNeighborHosts 返回可参与 ARP 裁剪的 IPv4 候选。
func huntNeighborHosts(hosts []string) []string {
	ipv4Hosts := make([]string, 0, len(hosts))

	for _, host := range hosts {
		parsed := net.ParseIP(host)
		if parsed == nil || parsed.To4() == nil {
			continue
		}

		ipv4Hosts = append(ipv4Hosts, host)
	}

	return ipv4Hosts
}

// huntNonIPv4Hosts 返回 IPv6 / 主机名候选：它们不参与 ARP 裁剪，必须保留。
func huntNonIPv4Hosts(hosts []string) []string {
	kept := make([]string, 0, len(hosts))

	for _, host := range hosts {
		parsed := net.ParseIP(host)
		if parsed == nil || parsed.To4() == nil {
			kept = append(kept, host)
		}
	}

	return kept
}

// huntNeighborHostsFromEntries 提取完整邻居条目的 IP，用于设备清单。
func huntNeighborHostsFromEntries(entries []discovery.Neighbor) []string {
	hosts := make([]string, 0, len(entries))

	for _, entry := range entries {
		if !entry.Complete || entry.MAC == "" {
			continue
		}

		hosts = append(hosts, entry.IP)
	}

	return hosts
}

// mergeHuntHosts 合并两组主机并去重。
func mergeHuntHosts(primary []string, extra []string) []string {
	seen := make(map[string]bool, len(primary)+len(extra))
	merged := make([]string, 0, len(primary)+len(extra))

	for _, host := range primary {
		if seen[host] {
			continue
		}

		seen[host] = true
		merged = append(merged, host)
	}

	for _, host := range extra {
		if seen[host] {
			continue
		}

		seen[host] = true
		merged = append(merged, host)
	}

	sortHosts(merged)

	return merged
}

// discoverHuntNeighbors 对候选网段做邻居发现，返回存活 IPv4 主机与邻居条目。
func discoverHuntNeighbors(ctx context.Context, scope huntScope, hosts []string) ([]string, []discovery.Neighbor, error) {
	ipv4Hosts := huntNeighborHosts(hosts)
	if len(ipv4Hosts) == 0 {
		return nil, nil, nil
	}

	live, entries, err := discovery.SweepNeighbors(ctx, ipv4Hosts, discovery.NeighborSweepOptions{
		InterfaceIP: scope.InterfaceIP,
	})
	if err != nil {
		return nil, entries, err
	}

	return live, entries, nil
}
