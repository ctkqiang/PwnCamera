package tests

import (
	"bytes"
	"context"
	. "github.com/ctkqiang/pwncamera/internal/network/camproto"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func startMockTCPServer(t *testing.T, handler func(conn net.Conn)) (string, int) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("启动本地模拟 TCP 服务失败: %v", err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				handler(c)
			}(conn)
		}
	}()

	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("解析模拟监听地址失败: %v", err)
	}

	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("解析模拟端口失败: %v", err)
	}

	return host, port
}

func TestProbeXMEyeDVRIP(t *testing.T) {
	host, port := startMockTCPServer(t, func(conn net.Conn) {
		header := make([]byte, DvripHeaderSize)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		if header[0] != DvripHeadFlag {
			return
		}

		replyBody := []byte(`{"AliveInterval":20,"ChannelNum":4,"DeviceType":"IPC","Ret":203,"SessionID":"0x00000012"}` + "\n\x00")
		_, _ = conn.Write(BuildDVRIPPacket(0x12, 0, 1001, replyBody))
	})

	result := ProbeXMEye(context.Background(), host, port, time.Second)
	if result == nil {
		t.Fatal("应识别出雄迈 DVRIP 协议服务")
	}

	if result.Protocol != "dvrip" || result.Kind != "xmeye" || result.Vendor != "Xiongmai" {
		t.Errorf("XMEye 识别字段异常: %+v", result)
	}

	if result.Channels != 4 || result.DeviceType != "IPC" || !result.AuthRequired {
		t.Errorf("XMEye 画像解析异常: %+v", result)
	}

	if len(result.Evidence) == 0 {
		t.Error("XMEye 命中必须携带证据")
	}
}

func TestProbeDahuaDHIP(t *testing.T) {
	host, port := startMockTCPServer(t, func(conn net.Conn) {
		header := make([]byte, DhipHeaderSize)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		if !bytes.Equal(header[4:8], DhipMagic) {
			return
		}

		replyBody := []byte(`{"error":{"code":268632079,"message":"Component error: login challenge!"},"id":1,"params":{"encryption":"Default","random":"193847261","realm":"Login to 4K01234PAZ"},"result":false,"session":12345}`)
		_, _ = conn.Write(BuildDHIPPacket(12345, 1, replyBody))
	})

	result := ProbeDahua(context.Background(), host, port, time.Second)
	if result == nil {
		t.Fatal("应识别出大华 DHIP 协议服务")
	}

	if result.Protocol != "dhip" || result.Kind != "dahua" || result.Vendor != "Dahua" {
		t.Errorf("Dahua 识别字段异常: %+v", result)
	}

	if !result.AuthRequired {
		t.Error("返回挑战码时 AuthRequired 应为 true")
	}

	joined := strings.Join(result.Evidence, " ")
	if !strings.Contains(joined, "Login to 4K01234PAZ") || !strings.Contains(joined, "DHIP") {
		t.Errorf("证据缺少关键字段: %v", result.Evidence)
	}
}

func TestProbeProprietaryRejectsPlainHTTP(t *testing.T) {
	host, port := startMockTCPServer(t, func(conn net.Conn) {
		buf := make([]byte, 64)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte("HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n"))
	})

	if res := ProbeXMEye(context.Background(), host, port, time.Second); res != nil {
		t.Errorf("普通 HTTP 应答不应误报为 XMEye: %+v", res)
	}

	if res := ProbeDahua(context.Background(), host, port, time.Second); res != nil {
		t.Errorf("普通 HTTP 应答不应误报为 Dahua: %+v", res)
	}
}
