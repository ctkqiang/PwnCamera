// miio.go 实现小米 miIO 设备的局域网发现。
//
// 背景：小米摄像头/网关默认不一定打开 ONVIF / RTSP，也不一定广播 mDNS，
// 但多数米家设备监听 UDP 54321 并回应 miIO 握手。对「家里的小米摄像头
// 扫不到」这类反馈，只靠端口扫描与 HTTP 指纹命中率很低：这里主动发一次
// 32 字节 hello，从应答里拿到 device id 与源 IP，即可标记成小米设备。
//
// 关键改进是「广播 + 逐台单播」双通道：
//   - 商场 / 企业 AP 常把广播与组播一起过滤，只发广播会 0 命中；
//   - 逐台单播走的是已知主机列表，不需要广播权限，也不依赖 mDNS。
//
// 安全边界：只发送固定 32 字节的 hello 包，不携带 token、不解密回复，
// 也不读取设备状态；回复只用于提取 device id 与来源地址。
package discovery

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// MiIODefaultPort 是 miIO 设备的 UDP 监听端口。
	MiIODefaultPort = 54321
	// miioHelloSize 是握手包固定长度（magic 2 + len 2 + 12 header + 16 checksum）。
	miioHelloSize = 32
	// miioMagic 是 miIO 包头魔数 0x2131。
	miioMagic = 0x2131
	// miioResendDelay 是 hello 的重发间隔：UDP 无重传，掉一个包就少一台设备。
	miioResendDelay = 400 * time.Millisecond
)

// BuildMiIOHello 构造 miIO discovery 握手包。
//
// 布局：magic(2) + length(2) + unknown/did/stamp(12) + checksum(16)。
// 未初始化设备的 did/stamp/checksum 用 0xFF 填充，设备会用自己的
// device id 与 stamp 回一个同结构应答。
func BuildMiIOHello() []byte {
	packet := make([]byte, miioHelloSize)
	binary.BigEndian.PutUint16(packet[0:2], miioMagic)
	binary.BigEndian.PutUint16(packet[2:4], miioHelloSize)

	for index := 4; index < miioHelloSize; index++ {
		packet[index] = 0xFF
	}

	return packet
}

// parseMiIOHello 解析设备应答，返回 device id 与 stamp。
//
// 只接受「魔数正确、长度字段合理、device id 非 0 / 非全 FF」的包：
// 广播出去的 hello 包可能被本机回环收到，它的 did 就是全 FF，必须排除。
func parseMiIOHello(packet []byte) (uint32, uint32, bool) {
	if len(packet) < miioHelloSize {
		return 0, 0, false
	}

	if binary.BigEndian.Uint16(packet[0:2]) != miioMagic {
		return 0, 0, false
	}

	declared := int(binary.BigEndian.Uint16(packet[2:4]))
	if declared < miioHelloSize || declared > 512 {
		return 0, 0, false
	}

	deviceID := binary.BigEndian.Uint32(packet[8:12])
	if deviceID == 0 || deviceID == 0xFFFFFFFF {
		return 0, 0, false
	}

	stamp := binary.BigEndian.Uint32(packet[12:16])

	return deviceID, stamp, true
}

// miioService 把一条 miIO 应答转成 discovery.Service。
func miioService(host string, deviceID uint32, port int) Service {
	return Service{
		Source:       "miio",
		Host:         host,
		Port:         port,
		Protocol:     "miio",
		ServiceType:  "_miio._udp",
		Manufacturer: "Xiaomi",
		App:          "Xiaomi 米家设备（miIO，可能是摄像头）",
		Evidence: []string{
			fmt.Sprintf("miIO 握手应答 device=0x%08x（UDP %d）", deviceID, port),
		},
		TXT: []string{fmt.Sprintf("device_id=0x%08x", deviceID)},
	}
}

// MiIODiscoveryOptions 描述一次 miIO 发现。
type MiIODiscoveryOptions struct {
	// InterfaceIP 指定从哪块网卡发包；留空由系统选出口。
	InterfaceIP string
	// Port 是设备监听端口，默认 54321；测试可指向随机端口。
	Port int
	// Broadcasts 是额外尝试的广播地址（可带端口）；失败不影响单播。
	Broadcasts []string
	// Hosts 是逐台单播的候选地址（不带端口）。
	Hosts []string
	// Timeout 是等待应答的总窗口。
	Timeout time.Duration
}

// DiscoverMiIO 发送 miIO 握手并收集应答。
//
// 单播与广播同时进行：只有至少一个报文成功发出时才返回 nil 错误；
// 发出去了但没人应答属于正常结果（0 台设备），由调用方决定如何提示。
func DiscoverMiIO(ctx context.Context, options MiIODiscoveryOptions) ([]Service, error) {
	if options.Port <= 0 || options.Port > 65535 {
		options.Port = MiIODefaultPort
	}

	if options.Timeout <= 0 {
		options.Timeout = 2 * time.Second
	}

	localAddress := &net.UDPAddr{IP: net.IPv4zero}
	if options.InterfaceIP != "" {
		if parsed := net.ParseIP(options.InterfaceIP); parsed != nil && parsed.To4() != nil {
			localAddress.IP = parsed
		}
	}

	connection, err := net.ListenUDP("udp4", localAddress)
	if err != nil {
		return nil, fmt.Errorf("miIO 套接字创建失败: %w", err)
	}
	defer func() { _ = connection.Close() }()

	destinations := make([]*net.UDPAddr, 0, len(options.Broadcasts)+len(options.Hosts))
	seenDestination := make(map[string]bool, len(options.Broadcasts)+len(options.Hosts))

	addDestination := func(raw string) {
		raw = normalizeMiIOTarget(raw, options.Port)
		if raw == "" || seenDestination[raw] {
			return
		}

		address, resolveErr := net.ResolveUDPAddr("udp4", raw)
		if resolveErr != nil {
			return
		}

		seenDestination[raw] = true
		destinations = append(destinations, address)
	}

	for _, host := range options.Hosts {
		if parsed := net.ParseIP(host); parsed != nil && parsed.To4() != nil {
			addDestination(net.JoinHostPort(host, fmt.Sprintf("%d", options.Port)))
		}
	}

	for _, broadcast := range options.Broadcasts {
		addDestination(broadcast)
	}

	if len(destinations) == 0 {
		return nil, fmt.Errorf("miIO 没有可用的广播或单播地址")
	}

	hello := BuildMiIOHello()
	sent := 0
	started := time.Now()
	deadline := started.Add(options.Timeout)
	nextResend := started.Add(miioResendDelay)

	sendAll := func() int {
		count := 0
		for _, destination := range destinations {
			if _, writeErr := connection.WriteToUDP(hello, destination); writeErr == nil {
				count++
			}
		}

		return count
	}

	sent += sendAll()

	found := make(map[string]Service, 8)
	buffer := make([]byte, 512)

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		if !time.Now().Before(nextResend) && nextResend.Before(deadline) {
			sent += sendAll()
			nextResend = nextResend.Add(miioResendDelay)
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}

		readTimeout := remaining
		if readTimeout > 250*time.Millisecond {
			readTimeout = 250 * time.Millisecond
		}

		_ = connection.SetReadDeadline(time.Now().Add(readTimeout))

		read, address, readErr := connection.ReadFromUDP(buffer)
		if readErr != nil {
			if netError, ok := readErr.(net.Error); ok && netError.Timeout() {
				continue
			}

			continue
		}

		if address == nil || address.IP == nil {
			continue
		}

		deviceID, _, ok := parseMiIOHello(buffer[:read])
		if !ok {
			continue
		}

		host := address.IP.String()
		found[host] = miioService(host, deviceID, options.Port)
	}

	if sent == 0 {
		return nil, fmt.Errorf("miIO 握手发送失败（可能是权限限制或网络隔离）")
	}

	services := make([]Service, 0, len(found))
	for _, service := range found {
		services = append(services, service)
	}

	sort.Slice(services, func(left, right int) bool {
		return services[left].Host < services[right].Host
	})

	return services, nil
}

// normalizeMiIOTarget 补上端口：广播地址可能只给了 IP，Hosts 走 JoinHostPort。
func normalizeMiIOTarget(raw string, port int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}

	if _, _, err := net.SplitHostPort(trimmed); err == nil {
		return trimmed
	}

	if parsed := net.ParseIP(trimmed); parsed != nil {
		if parsed.To4() == nil {
			return ""
		}

		return net.JoinHostPort(trimmed, fmt.Sprintf("%d", port))
	}

	return ""
}

// probeMiIODestination 向单个目标发送 hello 并等待应答（点对点探测，供测试使用）。
func probeMiIODestination(ctx context.Context, destination string, timeout time.Duration) (Service, bool) {
	host, portText, err := net.SplitHostPort(destination)
	if err != nil {
		return Service{}, false
	}

	portNumber, parseErr := strconv.Atoi(portText)
	if parseErr != nil || portNumber <= 0 {
		portNumber = MiIODefaultPort
	}

	services, discoverErr := DiscoverMiIO(ctx, MiIODiscoveryOptions{
		Port:    portNumber,
		Hosts:   []string{host},
		Timeout: timeout,
	})
	if discoverErr != nil || len(services) == 0 {
		return Service{}, false
	}

	return services[0], true
}
