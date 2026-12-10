package tests

import (
	"context"
	"encoding/binary"
	. "github.com/ctkqiang/pwncamera/internal/network/discovery"
	"net"
	"strings"
	"testing"
	"time"
)

func TestBuildMiIOHello(t *testing.T) {
	packet := BuildMiIOHello()

	if len(packet) != MiioHelloSize {
		t.Fatalf("hello 包长度 = %d，期望 %d", len(packet), MiioHelloSize)
	}

	if binary.BigEndian.Uint16(packet[0:2]) != MiioMagic {
		t.Errorf("magic = %#x，期望 %#x", binary.BigEndian.Uint16(packet[0:2]), MiioMagic)
	}

	if binary.BigEndian.Uint16(packet[2:4]) != MiioHelloSize {
		t.Errorf("length = %d，期望 %d", binary.BigEndian.Uint16(packet[2:4]), MiioHelloSize)
	}

	for index := 4; index < MiioHelloSize; index++ {
		if packet[index] != 0xFF {
			t.Fatalf("byte %d = %#x，期望 0xFF", index, packet[index])
		}
	}
}

func TestParseMiIOHello(t *testing.T) {
	valid := make([]byte, MiioHelloSize)
	binary.BigEndian.PutUint16(valid[0:2], MiioMagic)
	binary.BigEndian.PutUint16(valid[2:4], MiioHelloSize)
	binary.BigEndian.PutUint32(valid[8:12], 0x12345678)
	binary.BigEndian.PutUint32(valid[12:16], 42)

	deviceID, stamp, ok := ParseMiIOHello(valid)
	if !ok || deviceID != 0x12345678 || stamp != 42 {
		t.Fatalf("合法应答解析失败: id=%#x stamp=%d ok=%v", deviceID, stamp, ok)
	}

	cases := map[string][]byte{
		"过短":             valid[:16],
		"magic 错误":       mutateMiIO(valid, 0, 0x00),
		"长度字段错误":         mutateMiIO(valid, 2, 0x10),
		"长度字段过大":         mutateMiIOUint16(valid, 2, 4096),
		"device id 为 0":  mutateMiIOUint32(valid, 8, 0),
		"device id 全 FF": mutateMiIOUint32(valid, 8, 0xFFFFFFFF),
	}
	for name, packet := range cases {
		if _, _, ok := ParseMiIOHello(packet); ok {
			t.Errorf("%s 应被拒绝", name)
		}
	}
}

func mutateMiIO(source []byte, offset int, value byte) []byte {
	copied := append([]byte(nil), source...)
	copied[offset] = value
	return copied
}

func mutateMiIOUint16(source []byte, offset int, value uint16) []byte {
	copied := append([]byte(nil), source...)
	binary.BigEndian.PutUint16(copied[offset:offset+2], value)
	return copied
}

func mutateMiIOUint32(source []byte, offset int, value uint32) []byte {
	copied := append([]byte(nil), source...)
	binary.BigEndian.PutUint32(copied[offset:offset+4], value)
	return copied
}

// TestProbeMiIODestination 用本地 UDP 服务模拟小米设备，验证握手与解析。
func TestProbeMiIODestination(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("启动测试 UDP 服务失败: %v", err)
	}
	defer func() { _ = listener.Close() }()

	done := make(chan struct{})

	go func() {
		defer close(done)

		buffer := make([]byte, 128)
		read, address, readErr := listener.ReadFromUDP(buffer)
		if readErr != nil {
			return
		}

		if read != MiioHelloSize {
			return
		}

		reply := make([]byte, MiioHelloSize)
		binary.BigEndian.PutUint16(reply[0:2], MiioMagic)
		binary.BigEndian.PutUint16(reply[2:4], MiioHelloSize)
		binary.BigEndian.PutUint32(reply[8:12], 0xA1B2C3D4)
		binary.BigEndian.PutUint32(reply[12:16], 7)

		_, _ = listener.WriteToUDP(reply, address)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	service, ok := ProbeMiIODestination(ctx, listener.LocalAddr().String(), time.Second)
	if !ok {
		t.Fatal("应识别出 miIO 设备")
	}

	<-done

	if service.Host != "127.0.0.1" {
		t.Errorf("host = %q，期望 127.0.0.1", service.Host)
	}

	if service.Source != "miio" || service.Protocol != "miio" {
		t.Errorf("来源/协议错误: %+v", service)
	}

	if !strings.Contains(service.App, "Xiaomi") {
		t.Errorf("应用识别错误: %q", service.App)
	}

	if len(service.Evidence) == 0 || !strings.Contains(service.Evidence[0], "a1b2c3d4") {
		t.Errorf("证据应包含 device id: %v", service.Evidence)
	}
}

// TestDiscoverMiIOUnicast 验证「逐台单播」路径：广播被 AP 过滤时仍能发现米家设备。
func TestDiscoverMiIOUnicast(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("启动测试 UDP 服务失败: %v", err)
	}
	defer func() { _ = listener.Close() }()

	port := listener.LocalAddr().(*net.UDPAddr).Port
	done := make(chan struct{})

	go func() {
		defer close(done)

		_ = listener.SetReadDeadline(time.Now().Add(3 * time.Second))

		buffer := make([]byte, 128)
		// 初始包 + 400ms 重发包，共两次。
		for replies := 0; replies < 2; replies++ {
			read, address, readErr := listener.ReadFromUDP(buffer)
			if readErr != nil {
				return
			}

			if read != MiioHelloSize || binary.BigEndian.Uint16(buffer[0:2]) != MiioMagic {
				return
			}

			reply := make([]byte, MiioHelloSize)
			binary.BigEndian.PutUint16(reply[0:2], MiioMagic)
			binary.BigEndian.PutUint16(reply[2:4], MiioHelloSize)
			binary.BigEndian.PutUint32(reply[8:12], 0x01020304)
			binary.BigEndian.PutUint32(reply[12:16], 9)

			_, _ = listener.WriteToUDP(reply, address)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	services, err := DiscoverMiIO(ctx, MiIODiscoveryOptions{
		InterfaceIP: "127.0.0.1",
		Port:        port,
		Hosts:       []string{"127.0.0.1"},
		Timeout:     1200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("miIO 单播发现失败: %v", err)
	}

	if len(services) != 1 {
		t.Fatalf("应发现 1 台 miIO 设备，实际 %d: %+v", len(services), services)
	}

	if services[0].Port != port || services[0].Host != "127.0.0.1" {
		t.Errorf("设备地址错误: %+v", services[0])
	}

	<-done
}

func TestDiscoverMiIORejectsEmptyTargets(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, err := DiscoverMiIO(ctx, MiIODiscoveryOptions{Timeout: 200 * time.Millisecond}); err == nil {
		t.Fatal("没有目标时应报错")
	}
}

func TestNormalizeMiIOTarget(t *testing.T) {
	cases := map[string]string{
		"192.168.1.20":     "192.168.1.20:54321",
		"192.168.1.255":    "192.168.1.255:54321",
		"192.168.1.5:7000": "192.168.1.5:7000",
		"255.255.255.255":  "255.255.255.255:54321",
		"fe80::1":          "",
		"not-an-ip":        "",
		"":                 "",
	}
	for raw, want := range cases {
		if got := NormalizeMiIOTarget(raw, MiIODefaultPort); got != want {
			t.Errorf("normalizeMiIOTarget(%q) = %q，期望 %q", raw, got, want)
		}
	}
}
