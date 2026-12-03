// Package discovery 实现除 ONVIF WS-Discovery 之外的局域网摄像头发现协议：
//   - mDNS / DNS-SD（224.0.0.251:5353）：覆盖 Axis、Reolink、Ubiquiti、HomeKit/go2rtc 等关闭 ONVIF 的设备；
//   - SSDP / UPnP（239.255.255.250:1900）：覆盖支持 UPnP DigitalSecurityCamera 或携带厂商特征的摄像头与 NVR。
//
// 全部基于 Go 标准库 net/http/encoding/xml 实现，保持零外部运行时依赖。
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
	// mdnsMulticastAddr 是 RFC 6762 规定的 IPv4 mDNS 组播地址与端口。
	mdnsMulticastAddr = "224.0.0.251:5353"

	dnsTypeA   = 1
	dnsTypePTR = 12
	dnsTypeTXT = 16
	dnsTypeSRV = 33
)

// defaultMDNSServices 列出与摄像头 / 视频流网关最相关的 DNS-SD 服务类型。
var defaultMDNSServices = []string{
	"_rtsp._tcp.local.",
	"_axis-video._tcp.local.",
	"_onvif._tcp.local.",
	"_http._tcp.local.",
	"_hap._tcp.local.",
}

// Service 描述一条通过 mDNS 或 SSDP 发现的局域网摄像头/网关服务。
type Service struct {
	Source       string   `json:"source"` // mdns / ssdp
	Host         string   `json:"host"`
	Port         int      `json:"port"`
	Protocol     string   `json:"protocol"`
	ServiceType  string   `json:"service_type,omitempty"`
	Instance     string   `json:"instance,omitempty"`
	Hostname     string   `json:"hostname,omitempty"`
	Manufacturer string   `json:"manufacturer,omitempty"`
	Model        string   `json:"model,omitempty"`
	App          string   `json:"app,omitempty"`
	Location     string   `json:"location,omitempty"`
	Server       string   `json:"server,omitempty"`
	TXT          []string `json:"txt,omitempty"`
	Evidence     []string `json:"evidence,omitempty"`
}

// DiscoverMDNS 在指定网卡上发送 DNS-SD PTR 组播查询并收集摄像头相关应答。
func DiscoverMDNS(ctx context.Context, interfaceIP string, timeout time.Duration) ([]Service, error) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	multicastAddr, err := net.ResolveUDPAddr("udp4", mdnsMulticastAddr)
	if err != nil {
		return nil, fmt.Errorf("mDNS 组播地址解析失败: %w", err)
	}

	localAddr := &net.UDPAddr{IP: net.IPv4zero}
	if interfaceIP != "" {
		if parsed := net.ParseIP(interfaceIP); parsed != nil {
			localAddr.IP = parsed
		}
	}

	conn, err := net.ListenUDP("udp4", localAddr)
	if err != nil {
		return nil, fmt.Errorf("mDNS 套接字创建失败: %w", err)
	}
	defer func() { _ = conn.Close() }()

	queries := make([][]byte, 0, len(defaultMDNSServices))
	for _, serviceType := range defaultMDNSServices {
		queries = append(queries, BuildMDNSQuery(serviceType))
	}

	sendAll := func() error {
		var lastErr error
		for _, packet := range queries {
			if _, writeErr := conn.WriteToUDP(packet, multicastAddr); writeErr != nil {
				lastErr = writeErr
			}
		}

		return lastErr
	}

	started := time.Now()
	deadline := started.Add(timeout)

	sendErr := sendAll()
	resent := false

	buffer := make([]byte, 65535)
	seen := make(map[string]Service)

	for {
		select {
		case <-ctx.Done():
			return sortedServices(seen), nil
		default:
		}

		if !resent && time.Since(started) >= 400*time.Millisecond {
			resent = true
			if retryErr := sendAll(); retryErr == nil {
				sendErr = nil
			}
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}

		readTimeout := remaining
		if readTimeout > 200*time.Millisecond {
			readTimeout = 200 * time.Millisecond
		}

		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))

		read, source, readErr := conn.ReadFromUDP(buffer)
		if readErr != nil {
			continue
		}

		sourceIP := ""
		if source != nil && source.IP != nil {
			sourceIP = source.IP.String()
		}

		parsed := ParseMDNSResponse(buffer[:read], sourceIP)
		for _, item := range parsed {
			key := fmt.Sprintf("%s|%d|%s|%s", item.Host, item.Port, item.ServiceType, item.Instance)
			if existing, exists := seen[key]; exists {
				seen[key] = mergeService(existing, item)
			} else {
				seen[key] = item
			}
		}
	}

	if sendErr != nil && len(seen) == 0 {
		return nil, fmt.Errorf("mDNS 组播发送失败: %w", sendErr)
	}

	return sortedServices(seen), nil
}

// BuildMDNSQuery 构造单条 RFC 6762 PTR 查询报文（QU 位置 1，要求单播回传以适配非特权端口）。
func BuildMDNSQuery(serviceType string) []byte {
	packet := make([]byte, 12, 64)
	// Header: ID=0, Flags=0 (标准查询), QDCOUNT=1
	binary.BigEndian.PutUint16(packet[4:6], 1)

	packet = appendDNSName(packet, serviceType)

	// QTYPE=PTR (12), QCLASS=IN (1) | QU bit (0x8000)
	var tail [4]byte
	binary.BigEndian.PutUint16(tail[0:2], dnsTypePTR)
	binary.BigEndian.PutUint16(tail[2:4], 0x8001)

	return append(packet, tail[:]...)
}

type dnsRecord struct {
	name  string
	rtype uint16
	rdata []byte
	// packet 保存完整原始报文，便于 PTR/SRV 内部做名称指针解压。
	packet []byte
	offset int
}

// ParseMDNSResponse 解析一条 mDNS 应答报文，关联 PTR / SRV / TXT / A 记录并过滤出摄像头相关服务。
func ParseMDNSResponse(packet []byte, sourceIP string) []Service {
	if len(packet) < 12 {
		return nil
	}

	flags := binary.BigEndian.Uint16(packet[2:4])
	// QR 位（最高位）为 0 说明是查询而不是应答，直接忽略。
	if flags&0x8000 == 0 {
		return nil
	}

	qdCount := int(binary.BigEndian.Uint16(packet[4:6]))
	anCount := int(binary.BigEndian.Uint16(packet[6:8]))
	nsCount := int(binary.BigEndian.Uint16(packet[8:10]))
	arCount := int(binary.BigEndian.Uint16(packet[10:12]))

	offset := 12

	// 跳过 Question 区。
	for index := 0; index < qdCount; index++ {
		_, next, ok := readDNSName(packet, offset)
		if !ok || next+4 > len(packet) {
			return nil
		}

		offset = next + 4
	}

	totalRR := anCount + nsCount + arCount
	records := make([]dnsRecord, 0, totalRR)

	for index := 0; index < totalRR; index++ {
		name, next, ok := readDNSName(packet, offset)
		if !ok || next+10 > len(packet) {
			break
		}

		rtype := binary.BigEndian.Uint16(packet[next : next+2])
		rdLength := int(binary.BigEndian.Uint16(packet[next+8 : next+10]))
		rdataOffset := next + 10
		if rdataOffset+rdLength > len(packet) {
			break
		}

		records = append(records, dnsRecord{
			name:   name,
			rtype:  rtype,
			rdata:  packet[rdataOffset : rdataOffset+rdLength],
			packet: packet,
			offset: rdataOffset,
		})

		offset = rdataOffset + rdLength
	}

	hostIPs := make(map[string]string)
	srvMap := make(map[string]struct {
		target string
		port   int
	})
	txtMap := make(map[string][]string)
	ptrs := make([]struct {
		serviceType string
		instance    string
	}, 0, 4)

	for _, rec := range records {
		lowerName := strings.ToLower(rec.name)

		switch rec.rtype {
		case dnsTypeA:
			if len(rec.rdata) == 4 {
				ip := net.IPv4(rec.rdata[0], rec.rdata[1], rec.rdata[2], rec.rdata[3]).String()
				hostIPs[lowerName] = ip
			}

		case dnsTypePTR:
			target, _, ok := readDNSName(rec.packet, rec.offset)
			if ok && target != "" {
				ptrs = append(ptrs, struct {
					serviceType string
					instance    string
				}{serviceType: lowerName, instance: target})
			}

		case dnsTypeSRV:
			if len(rec.rdata) < 7 {
				continue
			}

			port := int(binary.BigEndian.Uint16(rec.rdata[4:6]))
			target, _, ok := readDNSName(rec.packet, rec.offset+6)
			if ok {
				srvMap[lowerName] = struct {
					target string
					port   int
				}{target: target, port: port}
			}

		case dnsTypeTXT:
			txtMap[lowerName] = parseDNSTXT(rec.rdata)
		}
	}

	// 有些设备只回 SRV + A 而未携带 PTR，补充从 SRV 名反推实例。
	if len(ptrs) == 0 {
		for instanceLower := range srvMap {
			serviceType := extractServiceType(instanceLower)
			if serviceType != "" {
				ptrs = append(ptrs, struct {
					serviceType string
					instance    string
				}{serviceType: serviceType, instance: instanceLower})
			}
		}
	}

	services := make([]Service, 0, len(ptrs))

	for _, ptr := range ptrs {
		instanceLower := strings.ToLower(ptr.instance)
		srv := srvMap[instanceLower]
		txts := txtMap[instanceLower]

		host := ""
		if srv.target != "" {
			host = hostIPs[strings.ToLower(srv.target)]
		}
		if host == "" {
			host = sourceIP
		}
		if host == "" {
			continue
		}

		port := srv.port
		if port == 0 {
			port = defaultPortForMDNS(ptr.serviceType)
		}

		service := Service{
			Source:      "mdns",
			Host:        host,
			Port:        port,
			Protocol:    protocolForMDNS(ptr.serviceType),
			ServiceType: strings.TrimSuffix(ptr.serviceType, "."),
			Instance:    cleanInstanceName(ptr.instance, ptr.serviceType),
			Hostname:    strings.TrimSuffix(srv.target, "."),
			TXT:         txts,
		}

		if !classifyMDNSService(&service) {
			continue
		}

		services = append(services, service)
	}

	return services
}

// classifyMDNSService 根据服务类型、实例名、主机名与 TXT 字段判断是否像摄像头服务，并补齐证据。
func classifyMDNSService(service *Service) bool {
	serviceType := strings.ToLower(service.ServiceType)
	haystack := strings.ToLower(strings.Join([]string{
		service.ServiceType,
		service.Instance,
		service.Hostname,
		strings.Join(service.TXT, " "),
	}, " "))

	// 明确专属于视频/监控的服务类型直接采信。
	switch {
	case strings.Contains(serviceType, "_rtsp._tcp"):
		service.App = inferVendorHint(haystack, "RTSP 摄像头/流服务")
		service.Evidence = append(service.Evidence, "mDNS 广播 _rtsp._tcp（端口 "+strconv.Itoa(service.Port)+"）")
		fillMDNSMetadata(service)
		return true

	case strings.Contains(serviceType, "_axis-video._tcp"):
		service.Manufacturer = "Axis"
		service.App = "Axis 网络摄像头"
		service.Evidence = append(service.Evidence, "mDNS 广播 _axis-video._tcp")
		fillMDNSMetadata(service)
		return true

	case strings.Contains(serviceType, "_onvif._tcp"):
		service.App = inferVendorHint(haystack, "ONVIF 摄像头")
		service.Evidence = append(service.Evidence, "mDNS 广播 _onvif._tcp")
		fillMDNSMetadata(service)
		return true
	}

	// _http._tcp / _hap._tcp 等通用服务类型必须命中摄像头厂商或明确关键字，避免把打印机/音箱当成摄像头。
	if vendor, app := matchCameraHint(haystack); vendor != "" || app != "" {
		service.Manufacturer = vendor
		service.App = app
		service.Evidence = append(service.Evidence,
			fmt.Sprintf("mDNS %s 命中摄像头特征（%s）", service.ServiceType, nonEmpty(app, vendor)))
		fillMDNSMetadata(service)
		return true
	}

	return false
}

func fillMDNSMetadata(service *Service) {
	for _, entry := range service.TXT {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.ToLower(strings.TrimSpace(parts[0]))
		value := strings.TrimSpace(parts[1])
		if value == "" {
			continue
		}

		switch key {
		case "md", "model":
			if service.Model == "" {
				service.Model = value
			}
		case "mf", "vendor", "manufacturer":
			if service.Manufacturer == "" {
				service.Manufacturer = value
			}
		case "mac", "macaddress":
			service.Evidence = appendUnique(service.Evidence, "MAC: "+value)
		}
	}
}

func appendDNSName(dst []byte, name string) []byte {
	trimmed := strings.Trim(strings.TrimSpace(name), ".")
	if trimmed == "" {
		return append(dst, 0)
	}

	for _, label := range strings.Split(trimmed, ".") {
		if len(label) == 0 || len(label) > 63 {
			continue
		}

		dst = append(dst, byte(len(label)))
		dst = append(dst, label...)
	}

	return append(dst, 0)
}

// readDNSName 安全解析 RFC 1035 域名（含压缩指针与循环跳转保护）。
func readDNSName(packet []byte, offset int) (string, int, bool) {
	if offset < 0 || offset >= len(packet) {
		return "", offset, false
	}

	labels := make([]string, 0, 6)
	current := offset
	nextOffset := 0
	jumped := false
	visited := make(map[int]bool, 8)

	for steps := 0; steps < 64; steps++ {
		if current < 0 || current >= len(packet) {
			return "", offset, false
		}

		length := int(packet[current])
		if length == 0 {
			if !jumped {
				nextOffset = current + 1
			}

			return strings.Join(labels, "."), nextOffset, true
		}

		// 压缩指针：高两位为 11。
		if length&0xC0 == 0xC0 {
			if current+1 >= len(packet) {
				return "", offset, false
			}

			pointer := int(binary.BigEndian.Uint16(packet[current:current+2]) & 0x3FFF)
			if pointer >= len(packet) || visited[pointer] {
				return "", offset, false
			}

			visited[pointer] = true
			if !jumped {
				nextOffset = current + 2
				jumped = true
			}

			current = pointer
			continue
		}

		if length > 63 || current+1+length > len(packet) {
			return "", offset, false
		}

		labels = append(labels, string(packet[current+1:current+1+length]))
		current += 1 + length
	}

	return "", offset, false
}

func parseDNSTXT(rdata []byte) []string {
	values := make([]string, 0, 4)

	for offset := 0; offset < len(rdata); {
		length := int(rdata[offset])
		offset++
		if length == 0 || offset+length > len(rdata) {
			break
		}

		entry := strings.TrimSpace(string(rdata[offset : offset+length]))
		if entry != "" {
			values = append(values, entry)
		}

		offset += length
	}

	return values
}

func defaultPortForMDNS(serviceType string) int {
	switch {
	case strings.Contains(serviceType, "_rtsp"):
		return 554
	case strings.Contains(serviceType, "_https"):
		return 443
	default:
		return 80
	}
}

func protocolForMDNS(serviceType string) string {
	switch {
	case strings.Contains(serviceType, "_rtsp"):
		return "rtsp"
	case strings.Contains(serviceType, "_onvif"):
		return "onvif"
	default:
		return "mdns"
	}
}

func cleanInstanceName(instance string, serviceType string) string {
	trimmed := strings.TrimSuffix(instance, ".")
	suffix := "." + strings.TrimSuffix(serviceType, ".")
	if strings.HasSuffix(strings.ToLower(trimmed), strings.ToLower(suffix)) {
		return trimmed[:len(trimmed)-len(suffix)]
	}

	return trimmed
}

func extractServiceType(instanceLower string) string {
	for _, candidate := range defaultMDNSServices {
		trimmed := strings.TrimSuffix(candidate, ".")
		if strings.HasSuffix(instanceLower, "."+trimmed) {
			return trimmed
		}
	}

	return ""
}

type cameraHint struct {
	needle       string
	manufacturer string
	app          string
}

var cameraHints = []cameraHint{
	{needle: "axis", manufacturer: "Axis", app: "Axis 网络摄像头"},
	{needle: "hikvision", manufacturer: "Hikvision", app: "海康威视摄像头/NVR"},
	{needle: "dahua", manufacturer: "Dahua", app: "大华摄像头/NVR"},
	{needle: "reolink", manufacturer: "Reolink", app: "Reolink 摄像头"},
	{needle: "ubiquiti", manufacturer: "Ubiquiti", app: "Ubiquiti UniFi 摄像头"},
	{needle: "unifi video", manufacturer: "Ubiquiti", app: "Ubiquiti UniFi 摄像头"},
	{needle: "unifi protect", manufacturer: "Ubiquiti", app: "Ubiquiti UniFi Protect"},
	{needle: "uvc-", manufacturer: "Ubiquiti", app: "Ubiquiti UniFi 摄像头"},
	{needle: "tapo", manufacturer: "TP-Link", app: "TP-Link Tapo 摄像头"},
	{needle: "foscam", manufacturer: "Foscam", app: "Foscam 摄像头"},
	{needle: "amcrest", manufacturer: "Amcrest", app: "Amcrest 摄像头"},
	{needle: "uniview", manufacturer: "Uniview", app: "宇视摄像头/NVR"},
	{needle: "xmeye", manufacturer: "Xiongmai", app: "雄迈 / XMEye 摄像头"},
	{needle: "go2rtc", manufacturer: "", app: "go2rtc（WebRTC/RTSP 网关）"},
	{needle: "mediamtx", manufacturer: "", app: "MediaMTX（流媒体网关）"},
	{needle: "scrypted", manufacturer: "", app: "Scrypted（摄像头桥接）"},
	{needle: "frigate", manufacturer: "", app: "Frigate（NVR）"},
	{needle: "surveillance", manufacturer: "", app: "监控录像服务（NVR）"},
	{needle: "ipcam", manufacturer: "", app: "IP 摄像头"},
	{needle: "ip camera", manufacturer: "", app: "IP 摄像头"},
	{needle: "network camera", manufacturer: "", app: "网络摄像头"},
	{needle: "digitalsecuritycamera", manufacturer: "", app: "UPnP 安全摄像头"},
	{needle: "webcam", manufacturer: "", app: "网络摄像头服务"},
	{needle: "camera", manufacturer: "", app: "摄像头候选服务"},
}

func matchCameraHint(haystack string) (manufacturer string, app string) {
	for _, hint := range cameraHints {
		if strings.Contains(haystack, hint.needle) {
			return hint.manufacturer, hint.app
		}
	}

	return "", ""
}

func inferVendorHint(haystack string, fallback string) string {
	_, app := matchCameraHint(haystack)
	if app != "" {
		return app
	}

	return fallback
}

func mergeService(left Service, right Service) Service {
	if left.Manufacturer == "" {
		left.Manufacturer = right.Manufacturer
	}
	if left.Model == "" {
		left.Model = right.Model
	}
	if left.App == "" {
		left.App = right.App
	}
	if left.Location == "" {
		left.Location = right.Location
	}
	if left.Server == "" {
		left.Server = right.Server
	}
	for _, item := range right.Evidence {
		left.Evidence = appendUnique(left.Evidence, item)
	}
	for _, item := range right.TXT {
		left.TXT = appendUnique(left.TXT, item)
	}

	return left
}

func sortedServices(items map[string]Service) []Service {
	list := make([]Service, 0, len(items))
	for _, item := range items {
		list = append(list, item)
	}

	sort.Slice(list, func(i int, j int) bool {
		if list[i].Host != list[j].Host {
			return list[i].Host < list[j].Host
		}
		if list[i].Port != list[j].Port {
			return list[i].Port < list[j].Port
		}

		return list[i].Source < list[j].Source
	})

	return list
}

func appendUnique(values []string, item string) []string {
	if item == "" {
		return values
	}

	for _, existing := range values {
		if existing == item {
			return values
		}
	}

	return append(values, item)
}

func nonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}
