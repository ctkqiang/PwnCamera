// ssdp.go 实现 UPnP SSDP（239.255.255.250:1900）局域网发现。
//
// 为什么补充 SSDP：部分商用与消费级摄像头（Axis、Foscam、Amcrest、
// 部分海康/大华/宇视固件、家用 NVR）默认开启 UPnP 而不是 ONVIF，
// 响应报文里的 ST / SERVER / LOCATION XML 常直接暴露厂商、型号与管理端口。
package discovery

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const ssdpMulticastAddr = "239.255.255.250:1900"

// defaultSSDPSearchTargets 先查标准摄像头类型，再查 ssdp:all 兜底非标固件。
var defaultSSDPSearchTargets = []string{
	"urn:schemas-upnp-org:device:DigitalSecurityCamera:1",
	"ssdp:all",
}

// DiscoverSSDP 在指定网卡上发送 SSDP M-SEARCH 并筛选摄像头/NVR 设备。
func DiscoverSSDP(ctx context.Context, interfaceIP string, timeout time.Duration) ([]Service, error) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	multicastAddr, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		return nil, fmt.Errorf("SSDP 组播地址解析失败: %w", err)
	}

	localAddr := &net.UDPAddr{IP: net.IPv4zero}
	if interfaceIP != "" {
		if parsed := net.ParseIP(interfaceIP); parsed != nil {
			localAddr.IP = parsed
		}
	}

	conn, err := net.ListenUDP("udp4", localAddr)
	if err != nil {
		return nil, fmt.Errorf("SSDP 套接字创建失败: %w", err)
	}
	defer func() { _ = conn.Close() }()

	mx := int(timeout.Seconds())
	if mx < 1 {
		mx = 1
	}
	if mx > 3 {
		mx = 3
	}

	var sendErr error
	for _, st := range defaultSSDPSearchTargets {
		packet := BuildSSDPSearch(st, mx)
		if _, writeErr := conn.WriteToUDP(packet, multicastAddr); writeErr != nil {
			sendErr = writeErr
		} else {
			sendErr = nil
		}
	}

	deadline := time.Now().Add(timeout)
	buffer := make([]byte, 65535)
	candidates := make(map[string]ssdpResponse)

collectLoop:
	for {
		select {
		case <-ctx.Done():
			break collectLoop
		default:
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

		parsed, ok := ParseSSDPResponse(buffer[:read], sourceIP)
		if !ok {
			continue
		}

		key := parsed.Host + "|" + parsed.Location + "|" + parsed.ST
		candidates[key] = parsed
	}

	if sendErr != nil && len(candidates) == 0 {
		return nil, fmt.Errorf("SSDP 组播发送失败: %w", sendErr)
	}

	seen := make(map[string]Service)
	for _, candidate := range candidates {
		service, ok := EvaluateSSDPCandidate(ctx, candidate)
		if !ok {
			continue
		}

		key := fmt.Sprintf("%s|%d|%s", service.Host, service.Port, service.Location)
		if existing, exists := seen[key]; exists {
			seen[key] = mergeService(existing, service)
		} else {
			seen[key] = service
		}
	}

	return sortedServices(seen), nil
}

// BuildSSDPSearch 构造标准 UPnP M-SEARCH 报文。
func BuildSSDPSearch(searchTarget string, mxSeconds int) []byte {
	if mxSeconds < 1 {
		mxSeconds = 2
	}

	payload := fmt.Sprintf(
		"M-SEARCH * HTTP/1.1\r\n"+
			"HOST: %s\r\n"+
			"MAN: \"ssdp:discover\"\r\n"+
			"MX: %d\r\n"+
			"ST: %s\r\n"+
			"USER-AGENT: pwncamera/1.0 UPnP/1.1\r\n\r\n",
		ssdpMulticastAddr, mxSeconds, searchTarget,
	)

	return []byte(payload)
}

type ssdpResponse struct {
	Host     string
	Port     int
	Location string
	Server   string
	ST       string
	USN      string
}

// ParseSSDPResponse 解析单条 SSDP UDP 应答。
func ParseSSDPResponse(payload []byte, sourceIP string) (ssdpResponse, bool) {
	text := string(payload)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return ssdpResponse{}, false
	}

	firstLine := strings.ToUpper(strings.TrimSpace(lines[0]))
	if !strings.HasPrefix(firstLine, "HTTP/1.") && !strings.HasPrefix(firstLine, "NOTIFY ") {
		return ssdpResponse{}, false
	}

	headers := make(map[string]string, 8)
	for _, line := range lines[1:] {
		colon := strings.Index(line, ":")
		if colon <= 0 {
			continue
		}

		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		value := strings.TrimSpace(line[colon+1:])
		if key != "" && value != "" {
			headers[key] = value
		}
	}

	location := headers["location"]
	host := sourceIP
	port := 80

	if location != "" {
		if parsed, err := url.Parse(location); err == nil && parsed.Hostname() != "" {
			host = parsed.Hostname()
			if parsedPort, portErr := strconv.Atoi(parsed.Port()); portErr == nil && parsedPort > 0 {
				port = parsedPort
			} else if strings.EqualFold(parsed.Scheme, "https") {
				port = 443
			}
		}
	}

	if host == "" {
		return ssdpResponse{}, false
	}

	return ssdpResponse{
		Host:     host,
		Port:     port,
		Location: location,
		Server:   headers["server"],
		ST:       nonEmpty(headers["st"], headers["nt"]),
		USN:      headers["usn"],
	}, true
}

// evaluateSSDPCandidate 判断 SSDP 应答是否像摄像头，并在命中弱特征时拉取 LOCATION XML 补齐厂商/型号。
func EvaluateSSDPCandidate(ctx context.Context, candidate ssdpResponse) (Service, bool) {
	haystack := strings.ToLower(strings.Join([]string{
		candidate.ST,
		candidate.USN,
		candidate.Server,
		candidate.Location,
	}, " "))

	vendor, app := matchCameraHint(haystack)
	isCameraST := strings.Contains(strings.ToLower(candidate.ST), "digitalsecuritycamera")

	var desc upnpDeviceDescription
	if candidate.Location != "" && (isCameraST || vendor != "" || app != "" || looksLikeCameraLocation(candidate.Location)) {
		desc = fetchSSDPDescription(ctx, candidate.Location, 900*time.Millisecond)
		xmlHaystack := strings.ToLower(strings.Join([]string{
			desc.DeviceType,
			desc.FriendlyName,
			desc.Manufacturer,
			desc.ModelName,
			desc.ModelDescription,
		}, " "))

		if vendor == "" || app == "" {
			xmlVendor, xmlApp := matchCameraHint(xmlHaystack)
			if vendor == "" {
				vendor = xmlVendor
			}
			if app == "" {
				app = xmlApp
			}
		}
	}

	if !isCameraST && vendor == "" && app == "" {
		return Service{}, false
	}

	manufacturer := sanitizeUntrustedText(nonEmpty(desc.Manufacturer, vendor), 80)
	model := sanitizeUntrustedText(nonEmpty(desc.ModelName, desc.FriendlyName), 120)
	friendlyName := sanitizeUntrustedText(desc.FriendlyName, 120)
	safeST := sanitizeUntrustedText(candidate.ST, 120)
	safeServer := sanitizeUntrustedText(candidate.Server, 120)
	safeLocation := sanitizeUntrustedText(candidate.Location, 200)
	if app == "" {
		app = "UPnP 摄像头设备"
	}

	evidence := make([]string, 0, 3)
	if safeST != "" {
		evidence = append(evidence, "SSDP ST: "+safeST)
	}
	if safeServer != "" {
		evidence = append(evidence, "SSDP Server: "+safeServer)
	}
	if friendlyName != "" {
		evidence = append(evidence, "UPnP 名称: "+friendlyName)
	}

	return Service{
		Source:       "ssdp",
		Host:         candidate.Host,
		Port:         candidate.Port,
		Protocol:     "ssdp",
		ServiceType:  safeST,
		Instance:     friendlyName,
		Manufacturer: manufacturer,
		Model:        model,
		App:          app,
		Location:     safeLocation,
		Server:       safeServer,
		Evidence:     evidence,
	}, true
}

func looksLikeCameraLocation(location string) bool {
	lower := strings.ToLower(location)
	for _, marker := range []string{"cam", "ipc", "nvr", "dvr", "onvif", "axis", "hik", "dahua", "foscam", "reolink"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}

	return false
}

type upnpDeviceDescription struct {
	DeviceType       string
	FriendlyName     string
	Manufacturer     string
	ModelName        string
	ModelDescription string
}

// ParseUPnPDescription 从 UPnP 设备描述 XML 提取基础画像字段。
func ParseUPnPDescription(body []byte) upnpDeviceDescription {
	var root struct {
		Device struct {
			DeviceType       string `xml:"deviceType"`
			FriendlyName     string `xml:"friendlyName"`
			Manufacturer     string `xml:"manufacturer"`
			ModelName        string `xml:"modelName"`
			ModelDescription string `xml:"modelDescription"`
		} `xml:"device"`
	}

	if err := xml.Unmarshal(body, &root); err != nil {
		return upnpDeviceDescription{}
	}

	return upnpDeviceDescription{
		DeviceType:       strings.TrimSpace(root.Device.DeviceType),
		FriendlyName:     strings.TrimSpace(root.Device.FriendlyName),
		Manufacturer:     strings.TrimSpace(root.Device.Manufacturer),
		ModelName:        strings.TrimSpace(root.Device.ModelName),
		ModelDescription: strings.TrimSpace(root.Device.ModelDescription),
	}
}

func fetchSSDPDescription(ctx context.Context, rawURL string, timeout time.Duration) upnpDeviceDescription {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return upnpDeviceDescription{}
	}

	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		},
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return upnpDeviceDescription{}
	}

	resp, err := client.Do(req)
	if err != nil || resp == nil {
		return upnpDeviceDescription{}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return upnpDeviceDescription{}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	if err != nil || len(body) == 0 {
		return upnpDeviceDescription{}
	}

	return ParseUPnPDescription(body)
}
