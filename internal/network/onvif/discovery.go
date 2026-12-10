// discovery.go 实现 WS-Discovery（SOAP-over-UDP 组播 239.255.255.250:3702）。
//
// 只实现 Probe/ProbeMatches 这一对最小报文：ONVIF 设备的发现流程就是
// 「向组播地址发 Probe，收若干单播 ProbeMatches」，Hello/Bye 事件流对
// 一次性枚举没有价值。
package onvif

import (
	"context"
	"encoding/xml"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
)

const discoveryProbeTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<e:Envelope xmlns:e="http://www.w3.org/2003/05/soap-envelope"
            xmlns:w="http://schemas.xmlsoap.org/ws/2004/08/addressing"
            xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"
            xmlns:dn="http://www.onvif.org/ver10/network/wsdl">
  <e:Header>
    <w:MessageID>uuid:%s</w:MessageID>
    <w:To e:mustUnderstand="true">urn:schemas-xmlsoap-org:ws:2005:04:discovery</w:To>
    <w:Action e:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</w:Action>
  </e:Header>
  <e:Body>
    <d:Probe>
      <d:Types>dn:NetworkVideoTransmitter</d:Types>
    </d:Probe>
  </e:Body>
</e:Envelope>`

// probeMatchEnvelope 映射 ProbeMatches 应答。
// XAddrs 是空格分隔的地址串；Scopes 同为空格分隔，且单个 scope
// 内部可能包含 URL 编码的 "/"，不能按 "/" 无脑拆分。
type probeMatchEnvelope struct {
	XMLName xml.Name
	Body    struct {
		ProbeMatches struct {
			ProbeMatch []struct {
				EndpointReference struct {
					Address string `xml:"Address"`
				} `xml:"EndpointReference"`
				Types           string `xml:"Types"`
				Scopes          string `xml:"Scopes"`
				XAddrs          string `xml:"XAddrs"`
				MetadataVersion string `xml:"MetadataVersion"`
			} `xml:"ProbeMatch"`
		} `xml:"ProbeMatches"`
	} `xml:"Body"`
}

// MulticastError 表示「探针根本发不出去」。
//
// 与「发出去了但没人回应」区分开：前者是环境限制（防火墙、VPN、
// macOS 本地网络权限、Termux 组播限制），调用方应直接给出诊断并
// 建议改用 TCP 扫描，而不是继续等。
type MulticastError struct {
	InterfaceIP string
	Err         error
}

func (e *MulticastError) Error() string {
	return fmt.Sprintf("WS-Discovery 探针发送失败（网卡 %s）: %v", e.InterfaceIP, e.Err)
}

func (e *MulticastError) Unwrap() error {
	return e.Err
}

// Discover 在指定网卡上做一次 WS-Discovery，最多等待 timeout 收回应答。
//
// interfaceIP 为空时由系统选择出口；多网卡主机应逐块网卡调用，
// 组播不会跨越网段，只发默认出口会漏掉挂在第二块网卡上的设备。
//
// 传输层用 ListenUDP + WriteToUDP/ReadFromUDP，而不是 DialUDP + Read：
// DialUDP 会把 socket「连接」到 239.255.255.250，内核之后只交付源地址
// 是该组播地址的报文；而设备的 ProbeMatches 是从设备 IP **单播**回我们
// 的临时端口的，源地址不匹配 → 永远读不到回应。这是「discover 看起来
// 卡死、什么都发现不了」的根因之一。
func Discover(ctx context.Context, interfaceIP string, timeout time.Duration) ([]model.DiscoveryDevice, error) {
	multicastAddress, err := net.ResolveUDPAddr("udp4", constants.ONVIF_DISCOVERY_ADDR)
	if err != nil {
		return nil, fmt.Errorf("WS-Discovery 组播地址解析失败: %w", err)
	}

	// 绑定到网卡 IP 而不是 0.0.0.0：源地址决定组播从哪块网卡发出，
	// 免去跨平台设置 IP_MULTICAST_IF 的麻烦（Windows 上还需要另一套 API）。
	localAddress := &net.UDPAddr{IP: net.IPv4zero}
	if interfaceIP != "" {
		if parsed := net.ParseIP(interfaceIP); parsed != nil {
			localAddress.IP = parsed
		}
	}

	connection, err := net.ListenUDP("udp4", localAddress)
	if err != nil {
		return nil, &MulticastError{InterfaceIP: interfaceIP, Err: err}
	}
	defer func() { _ = connection.Close() }()

	messageID := newUUID()
	probe := []byte(fmt.Sprintf(discoveryProbeTemplate, messageID))

	return CollectProbeMatches(ctx, connection, multicastAddress, probe, timeout)
}

// probeSchedule 是探针重发时刻：部分固件会丢掉第一包，
// 重发两次能明显提高同一窗口内的命中率。
var probeSchedule = []time.Duration{0, 350 * time.Millisecond, 800 * time.Millisecond}

// collectProbeMatches 负责「按时重发探针 + 接收单播应答」，直到超时或取消。
func CollectProbeMatches(
	ctx context.Context,
	connection *net.UDPConn,
	destination *net.UDPAddr,
	probe []byte,
	timeout time.Duration,
) ([]model.DiscoveryDevice, error) {
	started := time.Now()
	deadline := started.Add(timeout)

	devices := make([]model.DiscoveryDevice, 0, 4)
	seen := make(map[string]bool, 4)

	buffer := make([]byte, 65535)
	sent := 0
	var sendError error

	for {
		select {
		case <-ctx.Done():
			return devices, nil
		default:
		}

		// 到点就把还没发的探针补发出去。
		for sent < len(probeSchedule) && time.Since(started) >= probeSchedule[sent] {
			if _, err := connection.WriteToUDP(probe, destination); err != nil {
				sendError = err
			} else {
				sendError = nil
			}

			sent++
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}

		// 读超时取「剩余时间」与「下一次发送时刻」的较小值，
		// 保证既不会错过重发时机，也不会因为一次 Read 把取消拖住。
		readTimeout := remaining
		if sent < len(probeSchedule) {
			if untilNext := probeSchedule[sent] - time.Since(started); untilNext > 0 && untilNext < readTimeout {
				readTimeout = untilNext
			}
		}
		if readTimeout > 200*time.Millisecond {
			readTimeout = 200 * time.Millisecond
		}

		_ = connection.SetReadDeadline(time.Now().Add(readTimeout))

		read, source, err := connection.ReadFromUDP(buffer)
		if err != nil {
			if netError, ok := err.(net.Error); ok && netError.Timeout() {
				continue
			}

			// 收到 ICMP 之类的瞬时错误：继续等下一包。
			continue
		}

		device, parsed := ParseProbeMatch(buffer[:read])
		if !parsed {
			continue
		}

		key := fmt.Sprintf("%s|%d|%s", device.Host, device.Port, strings.Join(device.XAddrs, ","))
		if seen[key] {
			continue
		}

		seen[key] = true
		device.SourceAddress = source.IP.String()
		devices = append(devices, device)
	}

	// 探针一个都没发出去，才算「组播不可用」；只发失败一两次仍继续等应答。
	if sendError != nil && sent > 0 && len(devices) == 0 {
		return devices, &MulticastError{Err: sendError}
	}

	return devices, nil
}

// parseProbeMatch 解析单条 ProbeMatches 报文。
//
// 设备可能返回多个 ProbeMatch，这里逐个展开；XAddr 优先取第一个
// 可解析出主机与端口的地址作为 Host/Port。
func ParseProbeMatch(payload []byte) (model.DiscoveryDevice, bool) {
	device := model.DiscoveryDevice{}

	var envelope probeMatchEnvelope
	if err := xml.Unmarshal(payload, &envelope); err != nil {
		return device, false
	}

	if len(envelope.Body.ProbeMatches.ProbeMatch) == 0 {
		return device, false
	}

	match := envelope.Body.ProbeMatches.ProbeMatch[0]

	if match.Types != "" {
		device.Types = strings.Fields(match.Types)
	}

	if match.Scopes != "" {
		device.Scopes = strings.Fields(match.Scopes)
	}

	if match.XAddrs != "" {
		device.XAddrs = strings.Fields(match.XAddrs)
	}

	for _, address := range device.XAddrs {
		parsed, ok := parseXAddr(address)
		if !ok {
			continue
		}

		device.Host = parsed.Host
		device.Port = parsed.Port
		device.UseHTTPS = parsed.UseHTTPS
		return device, true
	}

	return device, false
}

type xaddr struct {
	Host     string
	Port     int
	UseHTTPS bool
}

// parseXAddr 解析 "http://192.168.1.10/onvif/device_service" 这类地址。
func parseXAddr(raw string) (xaddr, bool) {
	result := xaddr{}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return result, false
	}

	lowered := strings.ToLower(trimmed)

	switch {
	case strings.HasPrefix(lowered, "https://"):
		result.UseHTTPS = true
		trimmed = trimmed[len("https://"):]
	case strings.HasPrefix(lowered, "http://"):
		trimmed = trimmed[len("http://"):]
	default:
		return result, false
	}

	if slash := strings.Index(trimmed, "/"); slash >= 0 {
		trimmed = trimmed[:slash]
	}

	if colon := strings.LastIndex(trimmed, ":"); colon >= 0 {
		result.Host = trimmed[:colon]

		port, err := strconv.Atoi(trimmed[colon+1:])
		if err != nil {
			return result, false
		}

		result.Port = port
	} else {
		result.Host = trimmed
		if result.UseHTTPS {
			result.Port = 443
		} else {
			result.Port = 80
		}
	}

	if result.Host == "" {
		return result, false
	}

	return result, true
}

// newUUID 生成一个 v4 UUID 字符串，作为 WS-Discovery 的 MessageID。
// 只需要唯一性，不校验版本位——设备侧不会检查。
func newUUID() string {
	random := make([]byte, 16)
	if _, err := generateRandom(random); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}

	random[6] = (random[6] & 0x0f) | 0x40
	random[8] = (random[8] & 0x3f) | 0x80

	return fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		random[0:4], random[4:6], random[6:8], random[8:10], random[10:16],
	)
}

// ParseScopes 从 WS-Discovery 的 Scopes 提取可读字段。
//
// ONVIF 的 scope 形如 onvif://www.onvif.org/type/video_encoder；
// 厂商还会塞入 location/country、hardware、name 等自定义段。
func ParseScopes(scopes []string) model.OnvifScopeInfo {
	info := model.OnvifScopeInfo{}

	if len(scopes) == 0 {
		return info
	}

	profiles := make([]string, 0, 2)
	capabilities := make([]string, 0, 2)
	other := make([]string, 0, 2)

	for _, scope := range scopes {
		value := strings.TrimSpace(scope)
		if value == "" {
			continue
		}

		value = strings.TrimPrefix(value, constants.ONVIF_SCOPE_PREFIX)

		parts := strings.Split(value, "/")
		filtered := make([]string, 0, len(parts))
		for _, part := range parts {
			if part != "" {
				filtered = append(filtered, part)
			}
		}

		if len(filtered) == 0 {
			continue
		}

		head := strings.ToLower(filtered[0])
		headValue := filtered[len(filtered)-1]

		switch {
		case head == "manufacturer" && len(filtered) >= 2:
			info.Manufacturer = headValue

		case head == "name" && len(filtered) >= 2:
			info.Name = headValue

		case head == "hardware" && len(filtered) >= 2:
			info.Hardware = headValue

		case head == "mac" && len(filtered) >= 2:
			info.MAC = headValue

		case head == "profile" && len(filtered) >= 2:
			profiles = append(profiles, headValue)

		case head == "type" && len(filtered) >= 2:
			capabilities = append(capabilities, headValue)

		case head == "location" && len(filtered) >= 3 && strings.EqualFold(filtered[1], "country"):
			info.Country = headValue

		default:
			other = append(other, value)
		}
	}

	info.Profiles = strings.Join(dedup(profiles), ", ")
	info.Capabilities = strings.Join(dedup(capabilities), ", ")
	info.Other = strings.Join(dedup(other), ", ")

	return info
}

// FormatTypes 只保留类型串的最后一段（如 NetworkVideoTransmitter）。
func FormatTypes(types []string) string {
	normalized := make([]string, 0, len(types))

	for _, item := range types {
		segments := strings.Split(item, ":")
		value := strings.TrimSpace(segments[len(segments)-1])
		if value != "" {
			normalized = append(normalized, value)
		}
	}

	return strings.Join(dedup(normalized), ", ")
}

// dedup 保序去重，与 storage.uniqueStrings 同语义但避免跨包依赖。
func dedup(values []string) []string {
	seen := make(map[string]bool, len(values))
	output := make([]string, 0, len(values))

	for _, value := range values {
		if seen[value] {
			continue
		}

		seen[value] = true
		output = append(output, value)
	}

	return output
}
