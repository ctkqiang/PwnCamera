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
type InterfaceSelection struct {
	Name      string
	IPv4      string
	PrefixLen int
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
	// 1. 名称解析：解析不到的输入一定是错的，没必要继续。
	if net.ParseIP(target) == nil {
		if _, err := net.LookupHost(target); err != nil {
			return false
		}
	}

	// 2. ICMP：不引入原始套接字特权，直接借系统 ping 的退出码。
	// 最多 2 次尝试：单次丢包在无线环境很常见，再多只是拖慢启动。
	for attempt := 0; attempt < attempts; attempt++ {
		if icmpReachable(target, timeout) {
			return true
		}
	}

	return false
}

// icmpReachable 调用系统 ping 判定可达性。macOS/Linux 参数一致
// （-c 次数、-W 超时秒），Windows 走不同分支。
func icmpReachable(target string, timeout time.Duration) bool {
	seconds := int(timeout.Seconds())
	if seconds < 1 {
		seconds = 1
	}

	var args []string
	if runtime.GOOS == "windows" {
		args = []string{"-n", "1", "-w", fmt.Sprintf("%d", seconds*1000), target}
	} else {
		args = []string{"-c", "1", "-W", fmt.Sprintf("%d", seconds), target}
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, "ping", args...)
	return command.Run() == nil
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

// ListDiscoveryInterfaces 返回每块网卡的第一个可用 IPv4 地址。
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

		for _, address := range addresses {
			ipNet, ok := address.(*net.IPNet)
			if !ok {
				continue
			}

			ipv4 := ipNet.IP.To4()
			if ipv4 == nil || ipv4.IsLoopback() || ipv4.IsUnspecified() {
				continue
			}

			prefix, _ := ipNet.Mask.Size()
			selections = append(selections, InterfaceSelection{
				Name:      name,
				IPv4:      ipv4.String(),
				PrefixLen: prefix,
			})
			seen[name] = true
			break
		}
	}

	sort.Slice(selections, func(left, right int) bool {
		return selections[left].Name < selections[right].Name
	})

	return selections, nil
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

// ResolveInterfaceSelection 把用户给的网卡名解析成 IPv4；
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

		for _, address := range addresses {
			ipNet, ok := address.(*net.IPNet)
			if !ok {
				continue
			}

			ipv4 := ipNet.IP.To4()
			if ipv4 == nil || ipv4.IsLoopback() {
				continue
			}

			prefix, _ := ipNet.Mask.Size()
			return InterfaceSelection{
				Name:      networkInterface.Name,
				IPv4:      ipv4.String(),
				PrefixLen: prefix,
			}
		}

		return InterfaceSelection{Name: networkInterface.Name}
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
// 优先私有 IPv4 的 Wi-Fi / 以太网，跳过蜂窝接口；都找不到时退回
// 默认路由出口。Termux 双卡（Wi-Fi + 移动数据）场景靠这个方法避免
// 把「手机所在蜂窝网段」当成摄像头网段。
func GetLANInterface() InterfaceSelection {
	selections, err := ListDiscoveryInterfaces()
	if err == nil {
		var fallback InterfaceSelection

		for _, selection := range selections {
			if selection.IPv4 == "" || IsCellularInterfaceName(selection.Name) {
				continue
			}

			if !IsPrivateIPv4(selection.IPv4) {
				continue
			}

			if IsLANInterfaceName(selection.Name) {
				return selection
			}

			if fallback.IPv4 == "" {
				fallback = selection
			}
		}

		if fallback.IPv4 != "" {
			return fallback
		}
	}

	if selection := GetDefaultInterface(); selection.IPv4 != "" {
		return selection
	}

	return InterfaceSelection{}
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
