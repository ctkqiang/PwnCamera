// common.go 收纳与「目标是否在线」相关的底层探测：ICMP 可达性、
// TCP 端口存活、本机网卡枚举。这些函数被 ONVIF/RTSP 两条链路共用，
// 放在 network/common 而不是 functions，避免扫描逻辑互相 import。
package common

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// InterfaceSelection 描述一块用于发现/探测的本机网卡。
// Name 为空表示由系统自选出口网卡。
//
// IPv6 / IPv6PrefixLen 与 IPv4 并列保存：双栈网络上摄像头可能只在
// v6 侧可达（运营商 CPE、IPv6-only 实验网），只留 v4 会整块漏掉。
// IPv4 的语义保持不变——它仍是「优先出口」，IPv6 是附加信息。
type InterfaceSelection struct {
	Name          string
	IPv4          string
	PrefixLen     int
	IPv6          string
	IPv6PrefixLen int
}

// PingAvailable 报告系统里是否存在 ping 命令。
//
// Termux 默认镜像不带 ping（在 iputils 包内），容器镜像也常常精简掉。
// 缺少它时可达性探测只能给出「未知」，调用方据此跳过而不是误报不可达。
func PingAvailable() bool {
	_, err := exec.LookPath("ping")
	return err == nil
}

// IsHostReachable 先做 DNS/IP 解析，再尽力 ICMP。
//
// 返回 false 不代表主机一定离线：大量摄像头与防火墙直接丢弃 ICMP，
// 所以 false 只用于「提示用户是否继续」，不作为中止依据。
func IsHostReachable(target string, timeout time.Duration, attempts int) bool {
	// 0. 归一化：URL 风格的方括号不被 DNS 与 ping 接受；%zone 保留，
	// 链路本地目标（fe80::…%en0）必须带 zone 才能拨通。
	normalized := strings.TrimSpace(target)
	if strings.HasPrefix(normalized, "[") {
		if close := strings.Index(normalized, "]"); close > 0 {
			normalized = normalized[1:close]
		}
	}

	// 1. 名称解析：解析不到的输入一定是错的，没必要继续。
	// IPv6 字面量允许带 %zone，它不是域名，不能送去 DNS。
	if !isIPv6Literal(normalized) && net.ParseIP(normalized) == nil {
		if _, err := net.LookupHost(normalized); err != nil {
			return false
		}
	}

	// 2. ICMP：不引入原始套接字特权，直接借系统 ping 的退出码。
	// 最多 2 次尝试：单次丢包在无线环境很常见，再多只是拖慢启动。
	for attempt := 0; attempt < attempts; attempt++ {
		if icmpReachable(normalized, timeout) {
			return true
		}
	}

	return false
}

// NormalizeHost 归一化主机字面量：去掉 URL 用的方括号与 %zone 后缀，
// IPv4 / 主机名原样返回。扫描与校验场景用它——展开网段时 zone 无意义。
func NormalizeHost(value string) string {
	trimmed := strings.TrimSpace(value)

	if strings.HasPrefix(trimmed, "[") {
		if close := strings.Index(trimmed, "]"); close > 0 {
			trimmed = trimmed[1:close]
		}
	}

	if index := strings.Index(trimmed, "%"); index > 0 && strings.Contains(trimmed[:index], ":") {
		trimmed = trimmed[:index]
	}

	return trimmed
}

// icmpReachable 调用系统 ping 判定可达性。macOS/Linux 参数一致
// （-c 次数、-W 超时秒），Windows 走不同分支。
func icmpReachable(target string, timeout time.Duration) bool {
	seconds := int(timeout.Seconds())
	if seconds < 1 {
		seconds = 1
	}

	if runPing(pingArgs(target, seconds, ""), timeout) {
		return true
	}

	// 部分实现（busybox、老版 iputils、个别 Termux 镜像）不会按地址
	// 字面量自动选网络族，IPv6 目标必须显式给 -6；补一次再判不可达。
	if isIPv6Literal(target) {
		return runPing(pingArgs(target, seconds, "-6"), timeout)
	}

	return false
}

// pingArgs 按平台拼 ping 参数；family 为空表示不指定地址族。
func pingArgs(target string, seconds int, family string) []string {
	if runtime.GOOS == "windows" {
		args := make([]string, 0, 6)
		if family != "" {
			args = append(args, family)
		}

		return append(args, "-n", "1", "-w", fmt.Sprintf("%d", seconds*1000), target)
	}

	args := make([]string, 0, 6)
	if family != "" {
		args = append(args, family)
	}

	return append(args, "-c", "1", "-W", fmt.Sprintf("%d", seconds), target)
}

// runPing 执行一次 ping，超时后按不可达处理。
func runPing(args []string, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, "ping", args...)
	return command.Run() == nil
}

// isIPv6Literal 判断目标是否为 IPv6 字面量（容忍 %zone 后缀）。
func isIPv6Literal(value string) bool {
	trimmed := strings.TrimSpace(value)
	if index := strings.Index(trimmed, "%"); index >= 0 {
		trimmed = trimmed[:index]
	}

	parsed := net.ParseIP(trimmed)
	return parsed != nil && parsed.To4() == nil
}

// IsTCPPortOpen 判断目标端口是否接受连接。connect 扫描免 root，
// 与 portscan 相同的取舍：只取「能不能握手」这一位信息。
func IsTCPPortOpen(target string, port int, timeout time.Duration) bool {
	address := net.JoinHostPort(target, fmt.Sprintf("%d", port))

	connection, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return false
	}

	_ = connection.Close()
	return true
}

// ListDiscoveryInterfaces 返回每块网卡的第一个可用 IPv4 与 IPv6 地址。
// 发现阶段按网卡逐个发 WS-Discovery 组播，多网卡主机常把摄像头
// 挂在第二块网卡上，只发默认出口会漏设备。
func ListDiscoveryInterfaces() ([]InterfaceSelection, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	selections := make([]InterfaceSelection, 0, len(interfaces))
	seen := make(map[string]bool)

	for _, networkInterface := range interfaces {
		if networkInterface.Flags&net.FlagUp == 0 || networkInterface.Flags&net.FlagLoopback != 0 {
			continue
		}

		name := networkInterface.Name
		if seen[name] {
			continue
		}

		addresses, addressError := networkInterface.Addrs()
		if addressError != nil {
			continue
		}

		selection := InterfaceSelection{Name: name}

		for _, address := range addresses {
			ipNet, ok := address.(*net.IPNet)
			if !ok {
				continue
			}

			prefix, _ := ipNet.Mask.Size()

			// 两个分支各自独立判断：只配了 IPv6 的网卡也要能被枚举到，
			// 用 if/else 会让「先遇到 v6 地址」的网卡永远填不上 v4。
			if selection.IPv4 == "" {
				if ipv4 := ipNet.IP.To4(); ipv4 != nil && !ipv4.IsLoopback() && !ipv4.IsUnspecified() {
					selection.IPv4 = ipv4.String()
					selection.PrefixLen = prefix
				}
			}

			if selection.IPv6 == "" {
				if ipv6 := usableIPv6(ipNet.IP); ipv6 != "" {
					selection.IPv6 = ipv6
					selection.IPv6PrefixLen = prefix
				}
			}
		}

		if selection.IPv4 == "" && selection.IPv6 == "" {
			continue
		}

		seen[name] = true
		selections = append(selections, selection)
	}

	sort.Slice(selections, func(left, right int) bool {
		return selections[left].Name < selections[right].Name
	})

	return selections, nil
}

// usableIPv6 返回网卡上可用于扫描的 IPv6 地址（空串表示没有）。
//
// 排除三类：
//   - 回环 / 未指定：没有扫描价值；
//   - 链路本地（fe80::/10）：拨号必须带 %zone，而按网段展开出的目标
//     拿不到 zone，生成的地址连不通，留着只会污染扫描列表；
//   - v4 映射地址（::ffff:a.b.c.d）：那本质是 IPv4，交给 v4 分支处理。
func usableIPv6(ip net.IP) string {
	if ip == nil || ip.To4() != nil {
		return ""
	}

	ipv6 := ip.To16()
	if ipv6 == nil || ipv6.IsLoopback() || ipv6.IsUnspecified() || ipv6.IsLinkLocalUnicast() {
		return ""
	}

	return ipv6.String()
}

// GetDefaultInterface 取默认路由出口网卡的 IPv4：向外部地址建一个
// UDP socket（不实际发包）即可让内核选出源地址。
func GetDefaultInterface() InterfaceSelection {
	localIP := defaultLocalIPv4()
	if localIP == "" {
		return InterfaceSelection{}
	}

	selections, err := ListDiscoveryInterfaces()
	if err != nil {
		return InterfaceSelection{IPv4: localIP}
	}

	for _, selection := range selections {
		if selection.IPv4 == localIP {
			return selection
		}
	}

	return InterfaceSelection{IPv4: localIP}
}

func defaultLocalIPv4() string {
	// 必须用 udp4：不加网络族时系统可能选中 IPv6 源地址，
	// Termux / 双栈 Wi-Fi 上会拿到 2409:... 这类地址，后续按 IPv4 处理全部失败。
	connection, err := net.Dial("udp4", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer func() { _ = connection.Close() }()

	localAddress, ok := connection.LocalAddr().(*net.UDPAddr)
	if !ok {
		return ""
	}

	return localAddress.IP.String()
}

// ResolveInterfaceSelection 把用户给的网卡名解析成 IPv4 / IPv6 地址；
// 找不到时返回仅带名字的选择，让上层报错并提示可用网卡。
func ResolveInterfaceSelection(name string) InterfaceSelection {
	expected := strings.TrimSpace(name)

	interfaces, err := net.Interfaces()
	if err != nil {
		return InterfaceSelection{Name: expected}
	}

	for _, networkInterface := range interfaces {
		if !strings.EqualFold(networkInterface.Name, expected) {
			continue
		}

		addresses, addressError := networkInterface.Addrs()
		if addressError != nil {
			return InterfaceSelection{Name: networkInterface.Name}
		}

		selection := InterfaceSelection{Name: networkInterface.Name}

		for _, address := range addresses {
			ipNet, ok := address.(*net.IPNet)
			if !ok {
				continue
			}

			prefix, _ := ipNet.Mask.Size()

			if selection.IPv4 == "" {
				if ipv4 := ipNet.IP.To4(); ipv4 != nil && !ipv4.IsLoopback() {
					selection.IPv4 = ipv4.String()
					selection.PrefixLen = prefix
				}
			}

			if selection.IPv6 == "" {
				if ipv6 := usableIPv6(ipNet.IP); ipv6 != "" {
					selection.IPv6 = ipv6
					selection.IPv6PrefixLen = prefix
				}
			}
		}

		return selection
	}

	return InterfaceSelection{Name: expected}
}

// FormatInterfaceSubnet 返回 192.168.1.0/24 形式的网络地址。
// 仅在 IPv4 与掩码都已知时有效，否则返回空串。
func FormatInterfaceSubnet(selection InterfaceSelection) string {
	if selection.IPv4 == "" || selection.PrefixLen <= 0 {
		return ""
	}

	parsed := net.ParseIP(selection.IPv4)
	if parsed == nil {
		return ""
	}

	mask := net.CIDRMask(selection.PrefixLen, 32)
	network := parsed.To4().Mask(mask)
	if network == nil {
		return ""
	}

	return fmt.Sprintf("%s/%d", network.String(), selection.PrefixLen)
}

// FormatInterfaceIPv6Subnet 返回 2001:db8::/64 形式的 IPv6 网络地址。
// 仅在 IPv6 与前缀都已知时有效，否则返回空串。
//
// 与 v4 的 /24 兜底不同，这里严格按接口前缀：IPv6 的接口前缀通常
// 就是 /64，人为收紧到别的前缀会得到与现场不符的地址空间。
func FormatInterfaceIPv6Subnet(selection InterfaceSelection) string {
	if selection.IPv6 == "" || selection.IPv6PrefixLen <= 0 || selection.IPv6PrefixLen > 128 {
		return ""
	}

	parsed := net.ParseIP(NormalizeHost(selection.IPv6))
	if parsed == nil || parsed.To4() != nil {
		return ""
	}

	network := parsed.Mask(net.CIDRMask(selection.IPv6PrefixLen, 128))
	if network == nil {
		return ""
	}

	return fmt.Sprintf("%s/%d", network.String(), selection.IPv6PrefixLen)
}

// IPv6AutoScanMaxPrefix 是自动扫描 IPv6 网段时允许的最宽前缀。
//
// /118 恰好 1024 个地址，与发现扫描的主机上限一致；而接口上常见的
// /64 是 2^64 个地址，任何实现都无法枚举——遇到比 /118 更宽的网段
// 时应提示用户显式给出紧凑 CIDR，而不是静默跳过或扫到超时。
const IPv6AutoScanMaxPrefix = 118

// SubnetPrefixLen 取 CIDR 字符串的前缀长度；不是合法 CIDR 返回 -1。
func SubnetPrefixLen(subnet string) int {
	_, network, err := net.ParseCIDR(strings.TrimSpace(subnet))
	if err != nil {
		return -1
	}

	ones, _ := network.Mask.Size()
	return ones
}

// IsIPv6Subnet 判断 CIDR 字符串是否属于 IPv6 地址族。
func IsIPv6Subnet(subnet string) bool {
	trimmed := strings.TrimSpace(subnet)
	if !strings.Contains(trimmed, "/") {
		return false
	}

	_, network, err := net.ParseCIDR(trimmed)
	if err != nil {
		return false
	}

	return network.IP.To4() == nil
}

// IsCellularInterfaceName 判断网卡名是否像移动数据出口。
//
// Termux / Android 上 rmnet、ccmni、pdp、wwan 都是蜂窝链路：手机同开
// Wi-Fi 与移动数据时，默认路由可能指向蜂窝，按默认出口扫描会扫到
// 运营商网段而不是摄像头所在的局域网。
func IsCellularInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))

	for _, prefix := range []string{"rmnet", "ccmni", "pdp", "wwan", "clat", "seth", "v4-rmnet"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}

	return false
}

// IsLANInterfaceName 判断网卡名是否像 Wi-Fi / 以太网。
func IsLANInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))

	for _, prefix := range []string{"wlan", "wlp", "wl", "en", "eth", "ap", "bridge"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}

	return false
}

// IsPrivateIPv4 判断是否为 RFC1918 私有地址。
func IsPrivateIPv4(value string) bool {
	parsed := net.ParseIP(strings.TrimSpace(value)).To4()
	if parsed == nil {
		return false
	}

	switch {
	case parsed[0] == 10:
		return true
	case parsed[0] == 172 && parsed[1] >= 16 && parsed[1] <= 31:
		return true
	case parsed[0] == 192 && parsed[1] == 168:
		return true
	}

	return false
}

// IsPrivateIPv6 判断是否为 ULA 唯一本地地址（fc00::/7）。
//
// 这是 RFC1918 在 v6 侧的对应物：fc00::/7 覆盖 fc00::–fdff::，
// 现场里写作 fc00:: / fd00:: 开头。链路本地（fe80::/10）与回环
// 单独由 IsLocalIP 判定，不混在这里——「私有」与「本地」的语义
// 在排查问题时需要分开看。
func IsPrivateIPv6(value string) bool {
	parsed := net.ParseIP(NormalizeHost(value))
	if parsed == nil || parsed.To4() != nil {
		return false
	}

	ipv6 := parsed.To16()
	if ipv6 == nil {
		return false
	}

	// fc00::/7：首字节高 7 位为 1111110，即 0xfc 与 0xfd。
	return ipv6[0]&0xfe == 0xfc
}

// IsLocalIP 判断 IP 是否属于「本机 / 本地链路」：回环与链路本地
// （单播、组播）。v4 与 v6 通吃。未指定地址（0.0.0.0 / ::）不算——
// 它指向「本机全部接口」，作为探测目标只会得到歧义结果。
func IsLocalIP(value string) bool {
	parsed := net.ParseIP(NormalizeHost(value))
	if parsed == nil {
		return false
	}

	return parsed.IsLoopback() || parsed.IsLinkLocalUnicast() || parsed.IsLinkLocalMulticast()
}

// IsPrivateOrLocalIP 是探测目标放行的统一判定：回环 / 链路本地 /
// RFC1918 / ULA 都算「受控本地目标」，公网地址一律拒绝。
//
// MCP 的目标范围策略与 CLI 的提示文案共用它，避免两处规则漂移。
func IsPrivateOrLocalIP(value string) bool {
	parsed := net.ParseIP(NormalizeHost(value))
	if parsed == nil {
		return false
	}

	if IsLocalIP(parsed.String()) {
		return true
	}

	if v4 := parsed.To4(); v4 != nil {
		return IsPrivateIPv4(v4.String())
	}

	return IsPrivateIPv6(parsed.String())
}

// BracketHost 给 IPv6 字面量加方括号：URL 的主机部分必须写成
// [2001:db8::1]，否则端口分隔符会与地址里的冒号混淆。
// IPv4 与主机名原样返回。
func BracketHost(host string) string {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" || strings.HasPrefix(trimmed, "[") {
		return trimmed
	}

	if strings.Contains(trimmed, ":") {
		return "[" + trimmed + "]"
	}

	return trimmed
}

// Network24 返回 IP 所在的 /24 网段。
//
// hunt 始终以 /24 为单位扫描：摄像头几乎都在同一 /24 内，扫更大网段
// 对现场没有帮助，却会把耗时放大几十倍。这里不看接口掩码，是因为
// Termux / 部分 Android ROM 返回的掩码可能缺失或异常（/32、前缀 0），
// 用 /24 兜底比直接报「没有可用网段」更接近现场。
func Network24(ip string) string {
	parsed := net.ParseIP(strings.TrimSpace(ip)).To4()
	if parsed == nil {
		return ""
	}

	network := parsed.Mask(net.CIDRMask(24, 32))
	if network == nil {
		return ""
	}

	return fmt.Sprintf("%s/24", network.String())
}

// GetLANInterface 返回最适合扫描局域网的网卡。
//
// 现场优先级：默认路由所在物理网卡 > 任意物理网卡（en0 / wlan0 / eth0）>
// 默认路由网卡 > 其它私有 IPv4 网卡。这样即使 macOS 上存在 Internet
// Sharing 的 bridge0、Linux 上有 docker0，也不会把虚拟机 / 热点网桥
// 当成摄像头所在局域网——旧实现按网卡名排序，bridge0 会排在 en0 前面，
// 默认 hunt 直接扫错网段。
func GetLANInterface() InterfaceSelection {
	selections, err := ListDiscoveryInterfaces()
	if err != nil {
		return GetDefaultInterface()
	}

	return selectLANInterface(selections, defaultLocalIPv4())
}

// selectLANInterface 是 GetLANInterface 的纯函数内核，便于单元测试。
func selectLANInterface(selections []InterfaceSelection, defaultIP string) InterfaceSelection {
	var (
		defaultMatch InterfaceSelection
		anyPhysical  InterfaceSelection
		anyPrivate   InterfaceSelection
		ipv6Only     InterfaceSelection
	)

	for _, selection := range selections {
		if IsCellularInterfaceName(selection.Name) {
			continue
		}

		if selection.IPv4 == "" {
			if ipv6Only.Name == "" && selection.IPv6 != "" {
				ipv6Only = selection
			}

			continue
		}

		if selection.IPv4 == defaultIP {
			defaultMatch = selection
		}

		if IsPrivateIPv4(selection.IPv4) && anyPrivate.IPv4 == "" {
			anyPrivate = selection
		}

		// 物理网卡不要求 RFC1918：商场客人 Wi-Fi 常用 100.64/10（CGNAT），
		// 一些园区网也直接分配公网段；它们仍然是摄像头所在局域网。
		if isPhysicalLANInterfaceName(selection.Name) && anyPhysical.IPv4 == "" {
			anyPhysical = selection
		}
	}

	// 默认路由 + 物理网卡是最强信号：这通常就是 Wi-Fi / 有线口。
	if defaultMatch.IPv4 != "" && isPhysicalLANInterfaceName(defaultMatch.Name) {
		return defaultMatch
	}

	if anyPhysical.IPv4 != "" {
		return anyPhysical
	}

	if defaultMatch.IPv4 != "" {
		return defaultMatch
	}

	if anyPrivate.IPv4 != "" {
		return anyPrivate
	}

	if ipv6Only.Name != "" {
		return ipv6Only
	}

	if selection := GetDefaultInterface(); selection.IPv4 != "" {
		return selection
	}

	return InterfaceSelection{}
}

// isPhysicalLANInterfaceName 判断网卡名是否像真实 Wi-Fi / 以太网口。
// bridge / ap / veth / docker / tun 等虚拟接口不在此列。
func isPhysicalLANInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))

	for _, prefix := range []string{"en", "wlan", "wlp", "wl", "eth"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}

	// macOS 的 en0 已被 "en" 覆盖；排除容易误判的 "en" 例外没有必要。
	return false
}

// FormatInterfaceAddress 返回 ip/prefix 形式的地址，掩码未知时只给 IP。
func FormatInterfaceAddress(selection InterfaceSelection) string {
	if selection.IPv4 == "" {
		return ""
	}

	if selection.PrefixLen <= 0 {
		return selection.IPv4
	}

	return fmt.Sprintf("%s/%d", selection.IPv4, selection.PrefixLen)
}

// CheckDependencies 检查外部命令是否在 PATH 中，返回缺失清单。
// 失败即拒绝启动：缺 ffmpeg 时「录像成功」的假象比报错更糟。
func CheckDependencies(dependencies []string) (bool, []string) {
	missing := make([]string, 0, len(dependencies))

	for _, dependency := range dependencies {
		if _, err := exec.LookPath(dependency); err != nil {
			missing = append(missing, dependency)
		}
	}

	return len(missing) == 0, missing
}

// ErrNoHost 在目标字符串为空时给出统一错误。
var ErrNoHost = errors.New("目标主机不能为空")

// PortTimeout 把「秒」规格化成 time.Duration，并夹到最小 1 秒。
// 0 会让 dial 立刻超时，与「不限时」的直觉相反。
func PortTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = constants.PORT_DIAL_TIMEOUT
	}

	return time.Duration(seconds) * time.Second
}

// IPv4SubnetHosts 按真实掩码展开 IPv4 网段，不偷偷收紧到 /24。
//
// 这是 hunt 能扫到商场 /22、/20 这类大网段的基础：旧实现把一切大于
// /24 的网段强行收紧到 /24，用户传 10.0.0.0/16 也只会扫 10.0.0.1-254，
// 于是 500 台分布在 10.0.x.x 的摄像头一台都出现不了。
//
// 返回的地址已排除网络号与广播地址；maxHosts 是安全上限，超过时报错，
// 由调用方提示用户给更小的 CIDR（而不是悄悄截断）。
func IPv4SubnetHosts(cidr string, maxHosts int) ([]string, string, error) {
	trimmed := strings.TrimSpace(cidr)
	if strings.Contains(trimmed, "%") {
		return nil, "", fmt.Errorf("IPv4 网段不支持 %%zone 后缀: %s", trimmed)
	}

	_, network, err := net.ParseCIDR(trimmed)
	if err != nil {
		return nil, "", fmt.Errorf("扫描目标 %q 不是合法的 CIDR", cidr)
	}

	if network.IP.To4() == nil {
		return nil, "", fmt.Errorf("%q 不是 IPv4 网段", cidr)
	}

	ones, bits := network.Mask.Size()
	if bits != 32 {
		return nil, "", fmt.Errorf("%q 不是 IPv4 网段", cidr)
	}

	// 用 uint64 算地址数：/1 这类网段在 32 位平台上用 int 会溢出，
	// 溢出成负数后绕过上限检查。
	if maxHosts <= 0 {
		maxHosts = 65534
	}

	limit := uint64(1) << uint(32-ones)
	usable := limit
	if usable > 2 {
		usable -= 2
	}

	if usable > uint64(maxHosts) {
		return nil, "", fmt.Errorf("网段 %q 太大（%d 台可用主机），一次最多 %d 台；请给更小的 CIDR",
			trimmed, usable, maxHosts)
	}

	hostCount := int(limit)

	base := network.IP.To4()
	start := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	label := fmt.Sprintf("%s/%d", network.IP.String(), ones)

	// /32 是单主机；/31 按 RFC 3021 两个地址都可用。
	if hostCount <= 2 {
		hosts := make([]string, 0, hostCount)
		for offset := 0; offset < hostCount; offset++ {
			hosts = append(hosts, ipv4FromUint32(start+uint32(offset)))
		}

		return hosts, label, nil
	}

	hosts := make([]string, 0, hostCount-2)
	for offset := uint32(1); offset < uint32(hostCount-1); offset++ {
		hosts = append(hosts, ipv4FromUint32(start+offset))
	}

	return hosts, label, nil
}

// ipv4FromUint32 把网络序整数转成点分十进制字符串。
func ipv4FromUint32(value uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d",
		byte(value>>24), byte(value>>16), byte(value>>8), byte(value))
}

// SubnetBroadcast 返回 IPv4 地址所在子网的定向广播地址；
// 前缀无效时退化为 /24，与 Network24 的兜底一致。
func SubnetBroadcast(ip string, prefixLen int) string {
	parsed := net.ParseIP(strings.TrimSpace(ip)).To4()
	if parsed == nil {
		return ""
	}

	if prefixLen <= 0 || prefixLen > 32 {
		prefixLen = 24
	}

	mask := net.CIDRMask(prefixLen, 32)
	network := parsed.Mask(mask)
	if network == nil {
		return ""
	}

	broadcast := make(net.IP, net.IPv4len)
	for index := 0; index < net.IPv4len; index++ {
		broadcast[index] = network[index] | ^mask[index]
	}

	return broadcast.String()
}

// SubnetContains 判断 IP 是否落在 CIDR 内；非法输入返回 false。
func SubnetContains(cidr string, ip string) bool {
	_, network, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return false
	}

	parsed := net.ParseIP(NormalizeHost(ip))
	if parsed == nil {
		return false
	}

	return network.Contains(parsed)
}

// SubnetWithinInterface 判断目标 IPv4 网段是否完全位于网卡的直连子网内。
//
// 只有直连（同一广播域）的网段才适合用 ARP / 邻居表做存活发现：
// 跨路由的目标不会被 ARP，强行按邻居表裁剪主机只会得到空列表。
func SubnetWithinInterface(cidr string, selection InterfaceSelection) bool {
	_, target, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil || target.IP.To4() == nil {
		return false
	}

	if selection.IPv4 == "" {
		return false
	}

	prefixLen := selection.PrefixLen
	if prefixLen <= 0 || prefixLen > 32 {
		prefixLen = 24
	}

	local := &net.IPNet{
		IP:   net.ParseIP(selection.IPv4).To4().Mask(net.CIDRMask(prefixLen, 32)),
		Mask: net.CIDRMask(prefixLen, 32),
	}
	if local.IP == nil {
		return false
	}

	ones, bits := target.Mask.Size()
	if bits != 32 {
		return false
	}

	// 目标前缀必须不宽于直连前缀（目标不能跨出本广播域），
	// 且目标首尾地址都要在直连网段内。
	targetOnes := ones
	if targetOnes < prefixLen {
		return false
	}

	first := target.IP.To4()
	last := make(net.IP, net.IPv4len)
	for index := 0; index < net.IPv4len; index++ {
		last[index] = first[index] | ^target.Mask[index]
	}

	return local.Contains(first) && local.Contains(last)
}
