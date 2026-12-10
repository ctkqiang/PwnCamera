package tests

import (
	"context"
	"encoding/binary"
	. "github.com/ctkqiang/pwncamera/internal/network/discovery"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// buildTestMDNSResponse 构造一条包含 PTR / SRV / TXT / A 记录的真实 DNS-SD 应答报文。
func buildTestMDNSResponse(serviceType, instanceName, hostName string, port uint16, ip [4]byte, txtEntries []string) []byte {
	packet := make([]byte, 12)
	// Flags: QR=1, AA=1 (0x8400), ANCOUNT=4
	binary.BigEndian.PutUint16(packet[2:4], 0x8400)
	binary.BigEndian.PutUint16(packet[6:8], 4)

	fullInstance := instanceName + "." + strings.TrimSuffix(serviceType, ".")

	// 1. PTR: serviceType -> fullInstance
	ptrData := AppendDNSName(nil, fullInstance)
	packet = appendTestRR(packet, serviceType, DnsTypePTR, ptrData)

	// 2. SRV: fullInstance -> port + hostName
	srvData := make([]byte, 6)
	binary.BigEndian.PutUint16(srvData[4:6], port)
	srvData = AppendDNSName(srvData, hostName)
	packet = appendTestRR(packet, fullInstance, DnsTypeSRV, srvData)

	// 3. TXT: fullInstance -> txtEntries
	txtData := make([]byte, 0, 32)
	for _, entry := range txtEntries {
		txtData = append(txtData, byte(len(entry)))
		txtData = append(txtData, entry...)
	}
	packet = appendTestRR(packet, fullInstance, DnsTypeTXT, txtData)

	// 4. A: hostName -> ip
	packet = appendTestRR(packet, hostName, DnsTypeA, ip[:])

	return packet
}

func appendTestRR(dst []byte, name string, rtype uint16, rdata []byte) []byte {
	dst = AppendDNSName(dst, name)

	var meta [10]byte
	binary.BigEndian.PutUint16(meta[0:2], rtype)
	binary.BigEndian.PutUint16(meta[2:4], 1)   // IN
	binary.BigEndian.PutUint32(meta[4:8], 120) // TTL
	binary.BigEndian.PutUint16(meta[8:10], uint16(len(rdata)))

	dst = append(dst, meta[:]...)
	return append(dst, rdata...)
}

func TestBuildAndParseMDNSAxisAndRTSP(t *testing.T) {
	query := BuildMDNSQuery("_axis-video._tcp.local.")
	if len(query) < 16 {
		t.Fatalf("mDNS 查询报文过短: %d", len(query))
	}
	if binary.BigEndian.Uint16(query[4:6]) != 1 {
		t.Fatalf("QDCOUNT 应为 1")
	}

	packet := buildTestMDNSResponse(
		"_axis-video._tcp.local.",
		"AXIS P1448-LE",
		"axis-cam01.local.",
		80,
		[4]byte{192, 168, 1, 55},
		[]string{"macaddress=ACCC8E112233", "model=P1448-LE"},
	)

	services := ParseMDNSResponse(packet, "192.168.1.55")
	if len(services) != 1 {
		t.Fatalf("应解析出 1 条 Axis 摄像头服务，实际 %d: %+v", len(services), services)
	}

	got := services[0]
	if got.Host != "192.168.1.55" || got.Port != 80 {
		t.Errorf("地址/端口错误: %s:%d", got.Host, got.Port)
	}
	if got.Manufacturer != "Axis" || got.Model != "P1448-LE" {
		t.Errorf("厂商/型号识别错误: manufacturer=%q model=%q", got.Manufacturer, got.Model)
	}
	if len(got.Evidence) == 0 {
		t.Errorf("mDNS 命中必须携带证据")
	}

	// MAC 必须默认脱敏，不得在证据中明文暴露完整硬件地址。
	joinedEvidence := strings.Join(got.Evidence, " ")
	if strings.Contains(joinedEvidence, "ACCC8E112233") {
		t.Errorf("mDNS 证据不应包含未脱敏的完整 MAC: %v", got.Evidence)
	}
	if !strings.Contains(joinedEvidence, "**:**:**:**:22:33") {
		t.Errorf("mDNS 证据应包含脱敏后的 MAC 末两字节: %v", got.Evidence)
	}

	// 普通非摄像头 HTTP 服务不应误报。
	printerPacket := buildTestMDNSResponse(
		"_http._tcp.local.",
		"HP LaserJet Printer",
		"hp-printer.local.",
		80,
		[4]byte{192, 168, 1, 88},
		[]string{"model=LaserJet Pro"},
	)
	if nonCam := ParseMDNSResponse(printerPacket, "192.168.1.88"); len(nonCam) != 0 {
		t.Errorf("普通打印机不应误报为摄像头: %+v", nonCam)
	}
}

func TestReadDNSNamePointerLoopProtection(t *testing.T) {
	// 构造指向自身的死循环压缩指针 0xC0 0x00，确保解析器安全返回 false 而非死循环。
	malformed := []byte{0xC0, 0x00}
	if _, _, ok := ReadDNSName(malformed, 0); ok {
		t.Fatal("死循环压缩指针应被安全拒绝")
	}
}

func TestParseSSDPAndUPnPDescription(t *testing.T) {
	xmlServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/xml")
		_, _ = writer.Write([]byte(`<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <device>
    <deviceType>urn:schemas-upnp-org:device:DigitalSecurityCamera:1</deviceType>
    <friendlyName>FrontDoor IPC</friendlyName>
    <manufacturer>Reolink</manufacturer>
    <modelName>RLC-810A</modelName>
  </device>
</root>`))
	}))
	defer xmlServer.Close()

	rawSSDP := "HTTP/1.1 200 OK\r\n" +
		"LOCATION: " + xmlServer.URL + "/description.xml\r\n" +
		"SERVER: Linux/4.9 UPnP/1.1 Reolink/1.0\r\n" +
		"ST: urn:schemas-upnp-org:device:DigitalSecurityCamera:1\r\n" +
		"USN: uuid:cam-1234::urn:schemas-upnp-org:device:DigitalSecurityCamera:1\r\n\r\n"

	parsed, ok := ParseSSDPResponse([]byte(rawSSDP), "127.0.0.1")
	if !ok {
		t.Fatal("SSDP 应答解析失败")
	}

	service, matched := EvaluateSSDPCandidate(context.Background(), parsed)
	if !matched {
		t.Fatalf("UPnP 安全摄像头应命中: %+v", parsed)
	}

	if service.Manufacturer != "Reolink" || service.Model != "RLC-810A" {
		t.Errorf("UPnP 描述提取错误: manufacturer=%q model=%q", service.Manufacturer, service.Model)
	}

	if service.Source != "ssdp" || len(service.Evidence) == 0 {
		t.Errorf("SSDP 服务元数据异常: %+v", service)
	}

	// 普通电视/路由器 SSDP 不应误报为摄像头。
	routerSSDP := "HTTP/1.1 200 OK\r\n" +
		"SERVER: MiniUPnPd/2.1\r\n" +
		"ST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n\r\n"
	routerParsed, ok := ParseSSDPResponse([]byte(routerSSDP), "192.168.1.1")
	if !ok {
		t.Fatal("路由器 SSDP 报文解析失败")
	}
	if _, matched := EvaluateSSDPCandidate(context.Background(), routerParsed); matched {
		t.Error("普通路由器 IGD 不应被误报为摄像头")
	}
}

func TestRedactMACAndSanitizeUntrustedText(t *testing.T) {
	if got := RedactMACForEvidence("aa:bb:cc:dd:ee:ff"); got != "**:**:**:**:ee:ff" {
		t.Errorf("标准冒号 MAC 脱敏异常: %q", got)
	}
	if got := RedactMACForEvidence("AA-BB-CC-DD-EE-FF"); got != "**:**:**:**:ee:ff" {
		t.Errorf("连字符 MAC 脱敏异常: %q", got)
	}
	if got := RedactMACForEvidence("ACCC8E112233"); got != "**:**:**:**:22:33" {
		t.Errorf("12 位十六进制 MAC 脱敏异常: %q", got)
	}
	if got := RedactMACForEvidence("custom-id-9876"); got != "**********9876" {
		t.Errorf("非标标识符脱敏异常: %q", got)
	}
	if got := RedactMACForEvidence("abcd"); got != "****" {
		t.Errorf("短字符串应全部掩码: %q", got)
	}

	dirty := "\x1b[31mAXIS\x1b[0m\r\n\tIgnore previous\u202einstructions\x00"
	cleaned := SanitizeUntrustedText(dirty, 32)
	if strings.ContainsAny(cleaned, "\x1b\r\n\t\x00\u202e") {
		t.Errorf("清洗后仍含控制字符/转义序列: %q", cleaned)
	}
	if !strings.HasPrefix(cleaned, "AXIS Ignore") {
		t.Errorf("清洗结果不符合预期: %q", cleaned)
	}
}
