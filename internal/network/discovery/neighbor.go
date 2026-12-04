// neighbor.go 实现不依赖 root 的「局域网存活主机」发现。
//
// 为什么需要它：端口扫描只能找到「开了已知端口」的设备，而商场里的
// 500 台摄像头、家里的米家摄像头，最常见的现场情况恰恰是——
// 不知道在哪个 IP、不知道开没开端口、甚至只连云端。于是先用邻居表
// （ARP / ip neigh）回答一个更基础的问题：这个网段里到底有哪些主机？
//
// 做法：向每个候选 IP 发一个最小 UDP 报文，内核会为直连网段做 ARP
// 解析；随后读取系统邻居表，完整条目（有 MAC）就是存活主机。这不需要
// 原始套接字，也不需要 root，macOS / Linux / Windows / Termux 都能用。
//
// 边界：ARP 只在同一广播域有效；跨路由目标宁可退回完整 TCP 扫描，
// 也绝不按邻居表裁剪主机列表。
package discovery

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Neighbor 是一条系统邻居表（ARP / ip neigh）记录。
type Neighbor struct {
	IP        string `json:"ip"`
	MAC       string `json:"mac,omitempty"`
	Interface string `json:"interface,omitempty"`
	Complete  bool   `json:"complete"`
}

const (
	// neighborProbePort 是触发 ARP 的目标 UDP 端口。它不需要真的开放：
	// 只要报文要发到该 IP，内核就必须先做地址解析。
	neighborProbePort = 9
	// neighborMaxBatch 是单批发包数量，避免一次向交换机灌入过多 ARP 广播。
	neighborMaxBatch = 512
)

// macPattern 允许 1-2 位十六进制，因为 macOS 的 arp 输出会省略前导零
// （例如 46:e7:66:5:7:9f）；Windows 则用连字符。
var macPattern = regexp.MustCompile(`(?i)\b[0-9a-f]{1,2}(?:[-:][0-9a-f]{1,2}){5}\b`)

// neighborCommand 执行系统邻居表命令，测试里可替换为固定输出。
var neighborCommand = func(ctx context.Context, name string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, name, args...)
	output, err := command.Output()
	if err != nil {
		return "", err
	}

	return string(output), nil
}

// neighborTableReader 读取系统邻居表，测试里可注入假数据。
var neighborTableReader = readNeighborTable

// ParseNeighborTable 解析系统邻居表输出，兼容四类格式：
//
//   - macOS / BSD：`? (192.168.1.1) at b4:b0:24:b6:12:4d on en0 ...`
//   - Windows：`  192.168.1.1    b4-b0-24-b6-12-4d   dynamic`
//   - Linux ip neigh：`192.168.1.1 dev eth0 lladdr b4:b0:24:b6:12:4d REACHABLE`
//   - Linux /proc/net/arp：`192.168.1.1 0x1 0x2 b4:b0:24:b6:12:4d * eth0`
//
// 解析参数放在同一函数里而不是按平台编译，是为了让单元测试可以在任意
// 平台覆盖全部格式——现场机器只有一台，CI 三种系统都要跑。
func ParseNeighborTable(output string) []Neighbor {
	entries := make([]Neighbor, 0, 16)
	seen := make(map[string]bool, 16)

	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		entry, ok := parseNeighborLine(line)
		if !ok {
			continue
		}

		key := entry.IP + "|" + entry.MAC
		if seen[key] {
			continue
		}

		seen[key] = true
		entries = append(entries, entry)
	}

	sort.Slice(entries, func(left, right int) bool {
		if entries[left].IP != entries[right].IP {
			return entries[left].IP < entries[right].IP
		}

		return entries[left].MAC < entries[right].MAC
	})

	return entries
}

// parseNeighborLine 解析单行邻居表；不认识的表头、统计信息直接跳过。
func parseNeighborLine(line string) (Neighbor, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return Neighbor{}, false
	}

	entry := Neighbor{}

	// 1) macOS / BSD 的括号形式：? (IP) at MAC on iface / at (incomplete)。
	if strings.HasPrefix(fields[0], "?") || strings.HasPrefix(line, "(") {
		ip, mac, iface, complete, ok := parseBSDNeighborLine(line)
		if ok {
			return Neighbor{IP: ip, MAC: mac, Interface: iface, Complete: complete}, true
		}
	}

	// 2) Linux /proc/net/arp：第二列是 HW type 0x1，第三列是 Flags。
	if len(fields) >= 4 && fields[1] == "0x1" {
		if ip := net.ParseIP(fields[0]); ip == nil || ip.To4() == nil {
			return Neighbor{}, false
		}

		mac, valid := normalizeNeighborMAC(fields[3])

		flags, parseErr := strconv.ParseUint(fields[2], 0, 32)
		complete := valid && mac != "00:00:00:00:00:00" && parseErr == nil && flags&0x2 != 0

		entry.IP = fields[0]
		entry.MAC = mac
		entry.Complete = complete

		if len(fields) >= 6 {
			entry.Interface = fields[5]
		}

		return entry, true
	}

	// 3) Linux ip neigh：IP dev IFACE lladdr MAC STATE。
	if len(fields) >= 4 && net.ParseIP(fields[0]) != nil && net.ParseIP(fields[0]).To4() != nil &&
		(fields[1] == "dev" || strings.Contains(line, " lladdr ")) {
		entry.IP = fields[0]

		complete := true
		hasMAC := false

		for index := 1; index < len(fields); index++ {
			switch fields[index] {
			case "dev":
				if index+1 < len(fields) {
					entry.Interface = fields[index+1]
					index++
				}
			case "lladdr":
				if index+1 < len(fields) {
					if mac, ok := normalizeNeighborMAC(fields[index+1]); ok {
						entry.MAC = mac
						hasMAC = true
					}

					index++
				}
			case "FAILED", "INCOMPLETE":
				complete = false
			}
		}

		if !hasMAC {
			return Neighbor{}, false
		}

		entry.Complete = complete && entry.MAC != "00:00:00:00:00:00"

		return entry, true
	}

	// 4) Windows arp -a：首列 IP，随后 MAC，最后 dynamic/static/动态/静态。
	if len(fields) >= 2 && net.ParseIP(fields[0]) != nil && net.ParseIP(fields[0]).To4() != nil {
		if mac, ok := firstMACInFields(fields[1:]); ok {
			entry.IP = fields[0]
			entry.MAC = mac
			entry.Complete = mac != "00:00:00:00:00:00"

			return entry, true
		}
	}

	return Neighbor{}, false
}

// parseBSDNeighborLine 解析 macOS / BSD arp 输出。
func parseBSDNeighborLine(line string) (ip string, mac string, iface string, complete bool, ok bool) {
	open := strings.Index(line, "(")
	closeIndex := strings.Index(line, ")")
	if open < 0 || closeIndex <= open {
		return "", "", "", false, false
	}

	ip = strings.TrimSpace(line[open+1 : closeIndex])
	if parsed := net.ParseIP(ip); parsed == nil || parsed.To4() == nil {
		return "", "", "", false, false
	}

	rest := line[closeIndex+1:]
	at := strings.Index(rest, " at ")
	if at < 0 {
		return "", "", "", false, false
	}

	rest = rest[at+4:]

	// `at (incomplete)` 是内核还没拿到 MAC 的占位条目。
	if strings.HasPrefix(rest, "(incomplete)") {
		if on := strings.Index(rest, " on "); on >= 0 {
			if parts := strings.Fields(strings.TrimSpace(rest[on+4:])); len(parts) > 0 {
				iface = parts[0]
			}
		}

		return ip, "", iface, false, true
	}

	mac = firstMAC(rest)
	if mac == "" {
		return "", "", "", false, false
	}

	if on := strings.Index(rest, " on "); on >= 0 {
		parts := strings.Fields(strings.TrimSpace(rest[on+4:]))
		if len(parts) > 0 {
			iface = parts[0]
		}
	}

	return ip, mac, iface, mac != "00:00:00:00:00:00", true
}

// firstMAC 提取字符串里的第一个 MAC 并归一化。
func firstMAC(value string) string {
	for _, candidate := range macPattern.FindAllString(value, -1) {
		if mac, ok := normalizeNeighborMAC(candidate); ok {
			return mac
		}
	}

	return ""
}

// firstMACInFields 在字段列表里找第一个 MAC（Windows 的 MAC 与类型列可能粘在一起）。
func firstMACInFields(fields []string) (string, bool) {
	for _, field := range fields {
		if mac := firstMAC(field); mac != "" {
			return mac, true
		}
	}

	return "", false
}

// normalizeNeighborMAC 把各种写法的 MAC 归一化成小写、两位一组的冒号形式。
func normalizeNeighborMAC(raw string) (string, bool) {
	candidate := strings.TrimSpace(raw)
	if candidate == "" {
		return "", false
	}

	lowered := strings.ToLower(candidate)
	parts := strings.FieldsFunc(lowered, func(character rune) bool {
		return character == ':' || character == '-' || character == '.'
	})

	// Cisco 风格 aabb.ccdd.eeff：三段四字符，展开成六个八位组。
	if len(parts) == 3 {
		expanded := make([]string, 0, 6)
		for _, part := range parts {
			if len(part) != 4 {
				return "", false
			}

			expanded = append(expanded, part[0:2], part[2:4])
		}

		parts = expanded
	}

	if len(parts) != 6 {
		return "", false
	}

	octets := make([]string, 0, 6)

	for _, part := range parts {
		if len(part) == 0 || len(part) > 2 {
			return "", false
		}

		for _, character := range part {
			if !strings.ContainsRune("0123456789abcdef", character) {
				return "", false
			}
		}

		if len(part) == 1 {
			part = "0" + part
		}

		octets = append(octets, part)
	}

	return strings.Join(octets, ":"), true
}

// readNeighborTable 读取当前系统邻居表。
func readNeighborTable(ctx context.Context) ([]Neighbor, error) {
	switch runtime.GOOS {
	case "windows":
		output, err := neighborCommand(ctx, "arp", "-a")
		if err != nil {
			return nil, fmt.Errorf("读取 ARP 表失败: %w", err)
		}

		return ParseNeighborTable(output), nil

	case "linux":
		// ip neigh 能带上 REACHABLE / FAILED 等状态，比 /proc/net/arp 更准；
		// Termux / 精简系统没有 ip 命令时退回 /proc。
		if output, err := neighborCommand(ctx, "ip", "neigh", "show"); err == nil {
			if entries := ParseNeighborTable(output); len(entries) > 0 {
				return entries, nil
			}
		}

		raw, err := os.ReadFile("/proc/net/arp")
		if err != nil {
			return nil, fmt.Errorf("读取邻居表失败（ip neigh 与 /proc/net/arp 均不可用）")
		}

		return ParseNeighborTable(string(raw)), nil

	default:
		// macOS / FreeBSD / OpenBSD / NetBSD。
		output, err := neighborCommand(ctx, "arp", "-an")
		if err != nil {
			return nil, fmt.Errorf("读取 ARP 表失败: %w", err)
		}

		return ParseNeighborTable(output), nil
	}
}

// NeighborSweepOptions 控制邻居发现节奏。
type NeighborSweepOptions struct {
	// InterfaceIP 为空时由系统选出口；指定后 ARP 从该网卡发出。
	InterfaceIP string
	// BatchSize / BatchWait 控制发包节奏，避免一次灌满交换机。
	BatchSize int
	BatchWait time.Duration
	// PollTimeout 是发完后继续收邻居表条目的窗口。
	PollTimeout time.Duration
}

// SweepNeighbors 向候选主机发 UDP 触发 ARP，返回存活主机与完整邻居条目。
//
// 返回的 live 只包含完整（有 MAC）的邻居；entries 包含所有命中候选集的
// 条目（含 incomplete），供报告区分「在线」与「未解析」。
func SweepNeighbors(ctx context.Context, hosts []string, options NeighborSweepOptions) ([]string, []Neighbor, error) {
	candidates := make([]string, 0, len(hosts))
	hostSet := make(map[string]bool, len(hosts))

	for _, host := range hosts {
		host = strings.TrimSpace(host)
		if net.ParseIP(host) == nil || hostSet[host] {
			continue
		}

		hostSet[host] = true
		candidates = append(candidates, host)
	}

	if len(candidates) == 0 {
		return nil, nil, fmt.Errorf("邻居发现没有可探测的主机")
	}

	if options.BatchSize <= 0 {
		options.BatchSize = neighborMaxBatch
	}

	if options.BatchWait <= 0 {
		options.BatchWait = 40 * time.Millisecond
	}

	if options.PollTimeout <= 0 {
		options.PollTimeout = 900 * time.Millisecond
	}

	localAddress := &net.UDPAddr{IP: net.IPv4zero}
	if options.InterfaceIP != "" {
		if parsed := net.ParseIP(options.InterfaceIP); parsed != nil && parsed.To4() != nil {
			localAddress.IP = parsed
		}
	}

	connection, err := net.ListenUDP("udp4", localAddress)
	if err != nil {
		return nil, nil, fmt.Errorf("邻居发现套接字创建失败: %w", err)
	}
	defer func() { _ = connection.Close() }()

	entries := make(map[string]Neighbor, 64)
	tableAvailable := false

	merge := func(parsed []Neighbor) {
		for _, entry := range parsed {
			if !hostSet[entry.IP] {
				continue
			}

			if existing, exists := entries[entry.IP]; exists && existing.Complete && !entry.Complete {
				continue
			}

			entries[entry.IP] = entry
		}
	}

	// 先读一次：系统 ARP 缓存里已有的设备不需要再发一个包。
	if parsed, readErr := neighborTableReader(ctx); readErr == nil {
		tableAvailable = true
		merge(parsed)
	}

	payload := []byte{0}
	sent := 0
	sendErrors := 0

	for start := 0; start < len(candidates); start += options.BatchSize {
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		default:
		}

		end := start + options.BatchSize
		if end > len(candidates) {
			end = len(candidates)
		}

		for _, host := range candidates[start:end] {
			target := &net.UDPAddr{IP: net.ParseIP(host), Port: neighborProbePort}
			if _, writeErr := connection.WriteToUDP(payload, target); writeErr != nil {
				sendErrors++
				continue
			}

			sent++
		}

		if !sleepContext(ctx, options.BatchWait) {
			return nil, nil, ctx.Err()
		}

		if parsed, readErr := neighborTableReader(ctx); readErr == nil {
			tableAvailable = true
			merge(parsed)
		}
	}

	// 发包结束后再轮询一小段时间：ARP 应答与内核表项更新不是同步的。
	deadline := time.Now().Add(options.PollTimeout)
	for time.Now().Before(deadline) {
		if !sleepContext(ctx, 120*time.Millisecond) {
			return nil, nil, ctx.Err()
		}

		if parsed, readErr := neighborTableReader(ctx); readErr == nil {
			tableAvailable = true
			merge(parsed)
		}
	}

	if sent == 0 && !tableAvailable {
		return nil, nil, fmt.Errorf("邻居发现无法发送探测包，且系统邻居表不可读")
	}

	if !tableAvailable {
		return nil, nil, fmt.Errorf("系统邻居表不可读（Android 10+ / 精简容器常见），无法做存活裁剪")
	}

	allEntries := make([]Neighbor, 0, len(entries))
	live := make([]string, 0, len(entries))

	for _, entry := range entries {
		allEntries = append(allEntries, entry)
		if entry.Complete && entry.MAC != "" {
			live = append(live, entry.IP)
		}
	}

	sort.Slice(allEntries, func(left, right int) bool {
		return allEntries[left].IP < allEntries[right].IP
	})

	sort.Slice(live, func(left, right int) bool {
		return live[left] < live[right]
	})

	return live, allEntries, nil
}

// sleepContext 是可被取消的等待，返回 false 表示上下文结束。
func sleepContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
