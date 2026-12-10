// discovery_internal_test.go 覆盖 WS-Discovery 的接收路径。
//
// 重点不是「能不能发组播」（CI 环境通常不允许），而是「收到单播应答
// 后能不能正确解析」——旧实现用 DialUDP 把 socket 连到组播地址，
// 会把这些单播应答全部丢掉，这里用本地 UDP 回环把该行为钉死。
package tests

import (
	"context"
	"errors"
	. "github.com/ctkqiang/pwncamera/internal/network/onvif"
	"net"
	"strings"
	"testing"
	"time"
)

const probeMatchesReply = `<?xml version="1.0" encoding="UTF-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"
            xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"
            xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing"
            xmlns:dn="http://www.onvif.org/ver10/network/wsdl">
  <s:Body>
    <d:ProbeMatches>
      <d:ProbeMatch>
        <a:EndpointReference>
          <a:Address>urn:uuid:11111111-2222-3333-4444-555555555555</a:Address>
        </a:EndpointReference>
        <d:Types>dn:NetworkVideoTransmitter</d:Types>
        <d:Scopes>onvif://www.onvif.org/type/video_encoder onvif://www.onvif.org/manufacturer/HIKVISION onvif://www.onvif.org/name/Front-Door</d:Scopes>
        <d:XAddrs>http://192.168.1.10/onvif/device_service</d:XAddrs>
        <d:MetadataVersion>1</d:MetadataVersion>
      </d:ProbeMatch>
    </d:ProbeMatches>
  </s:Body>
</s:Envelope>`

func TestParseProbeMatch(t *testing.T) {
	device, ok := ParseProbeMatch([]byte(probeMatchesReply))
	if !ok {
		t.Fatal("合法 ProbeMatches 应解析成功")
	}

	if device.Host != "192.168.1.10" || device.Port != 80 {
		t.Fatalf("host/port = %s:%d，期望 192.168.1.10:80", device.Host, device.Port)
	}

	if len(device.XAddrs) != 1 {
		t.Fatalf("XAddrs = %v", device.XAddrs)
	}

	if len(device.Scopes) != 3 {
		t.Fatalf("Scopes = %v", device.Scopes)
	}

	// 非 ProbeMatches 报文必须被拒绝（组播端口上会出现无关流量）。
	if _, ok := ParseProbeMatch([]byte("not-xml")); ok {
		t.Error("垃圾报文不应解析成功")
	}

	if _, ok := ParseProbeMatch([]byte("<s:Envelope/>")); ok {
		t.Error("空 Body 不应解析成功")
	}
}

// TestCollectProbeMatchesReceivesUnicastReply 验证接收路径：
// 设备以「单播」把 ProbeMatches 发回我们的端口，必须收得到。
func TestCollectProbeMatchesReceivesUnicastReply(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("创建监听 socket 失败: %v", err)
	}
	defer func() { _ = listener.Close() }()

	// 探针发往本地真实监听的临时 UDP 端口：避免向未监听端口发包时在 Windows 上触发
	// ICMP Port Unreachable / WSAECONNRESET 风暴。
	sink, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("创建吸收端 socket 失败: %v", err)
	}
	defer func() { _ = sink.Close() }()

	destination := sink.LocalAddr().(*net.UDPAddr)
	local := listener.LocalAddr().(*net.UDPAddr)

	go func() {
		time.Sleep(80 * time.Millisecond)

		sender, err := net.DialUDP("udp4", nil, local)
		if err != nil {
			return
		}
		defer func() { _ = sender.Close() }()

		// 连发两次同样的应答：结果必须去重成 1 台。
		_, _ = sender.Write([]byte(probeMatchesReply))
		time.Sleep(40 * time.Millisecond)
		_, _ = sender.Write([]byte(probeMatchesReply))
	}()

	devices, err := CollectProbeMatches(
		context.Background(), listener, destination, []byte("<probe/>"), 1200*time.Millisecond)

	if err != nil {
		t.Fatalf("collectProbeMatches 报错: %v", err)
	}

	if len(devices) != 1 {
		t.Fatalf("应收到 1 台设备（去重后），实际 %d 台: %+v", len(devices), devices)
	}

	if devices[0].SourceAddress != "127.0.0.1" {
		t.Errorf("SourceAddress = %q，期望 127.0.0.1", devices[0].SourceAddress)
	}
}

// TestCollectProbeMatchesRespectsContext 验证取消能立即返回：
// 旧实现会一直阻塞在 Read 上，CTRL-C 后要等超时才退出。
func TestCollectProbeMatchesRespectsContext(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("创建监听 socket 失败: %v", err)
	}
	defer func() { _ = listener.Close() }()

	sink, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("创建吸收端 socket 失败: %v", err)
	}
	defer func() { _ = sink.Close() }()

	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		time.Sleep(80 * time.Millisecond)
		cancel()
	}()

	started := time.Now()

	devices, err := CollectProbeMatches(
		ctx, listener, sink.LocalAddr().(*net.UDPAddr),
		[]byte("<probe/>"), 5*time.Second)

	if err != nil {
		t.Fatalf("取消不应报错: %v", err)
	}

	if len(devices) != 0 {
		t.Errorf("取消后不应有设备: %+v", devices)
	}

	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("取消后仍在阻塞：耗时 %s", elapsed)
	}
}

func TestMulticastErrorWrapping(t *testing.T) {
	cause := errors.New("no route to host")
	err := &MulticastError{InterfaceIP: "192.168.1.117", Err: cause}

	if !strings.Contains(err.Error(), "no route to host") {
		t.Errorf("错误信息缺少原因: %v", err)
	}

	var target *MulticastError
	if !errors.As(err, &target) {
		t.Fatal("应能用 errors.As 识别 MulticastError")
	}

	if !errors.Is(err, cause) {
		t.Error("Unwrap 应能还原底层错误")
	}
}
