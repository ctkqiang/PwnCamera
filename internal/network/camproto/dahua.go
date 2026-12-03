// dahua.go 实现大华（Dahua）私有端口 TCP 37777 的只读 DHIP 协议指纹探测。
//
// 大华设备在 37777 端口普遍运行 DHIP 二进制封装的 JSON-RPC 协议：
// 32 字节二进制头中偏移 [4..7] 固定为 ASCII 魔数 "DHIP"，随后跟随
// JSON 负载。发送只读的 global.login 探针后，设备会返回携带 realm、
// random、encryption 字段的认证挑战（或错误 JSON），据此可在不触发
// 账户锁定与修改的前提下准确识别大华私有服务。
package camproto

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	dhipHeaderSize = 32
	dhipMaxPayload = 64 << 10
)

var dhipMagic = []byte("DHIP")

// BuildDHIPPacket 构造一条标准 32 字节头 + JSON 负载的 DHIP 报文。
//
// 帧格式（小端）：
//
//	[0..3]   HeaderSize (0x20 0x00 0x00 0x00)
//	[4..7]   Magic ("DHIP")
//	[8..11]  SessionID
//	[12..15] RequestID
//	[16..19] PayloadLen
//	[20..23] TotalLen
//	[24..27] ExtendedLen
//	[28..31] Reserved
func BuildDHIPPacket(sessionID uint32, requestID uint32, payload []byte) []byte {
	frame := make([]byte, dhipHeaderSize+len(payload))
	binary.LittleEndian.PutUint32(frame[0:4], dhipHeaderSize)
	copy(frame[4:8], dhipMagic)
	binary.LittleEndian.PutUint32(frame[8:12], sessionID)
	binary.LittleEndian.PutUint32(frame[12:16], requestID)
	binary.LittleEndian.PutUint32(frame[16:20], uint32(len(payload)))
	binary.LittleEndian.PutUint32(frame[20:24], uint32(len(payload)))
	copy(frame[dhipHeaderSize:], payload)

	return frame
}

// ProbeDahua 对目标端口执行大华 DHIP 私有协议指纹探测。
func ProbeDahua(ctx context.Context, host string, port int, timeout time.Duration) *ProbeResult {
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}

	dialer := &net.Dialer{Timeout: timeout}
	address := net.JoinHostPort(host, strconv.Itoa(port))

	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetDeadline(time.Now().Add(timeout))

	probePayload := []byte(`{"id":1,"method":"global.login","params":{"authorityType":"Default","clientType":"NetKeyboard","loginType":"Direct","password":"","userName":""},"session":0}`)
	packet := BuildDHIPPacket(0, 1, probePayload)

	if _, err := conn.Write(packet); err != nil {
		return nil
	}

	header := make([]byte, dhipHeaderSize)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil
	}

	// 兼容两代大华私有帧：现代 DHIP（[4..7] == "DHIP"）与老款 0xB0/0xB1 二进制帧。
	if bytes.Equal(header[4:8], dhipMagic) {
		payloadLen := binary.LittleEndian.Uint32(header[16:20])
		if payloadLen == 0 || payloadLen > dhipMaxPayload {
			return nil
		}

		body := make([]byte, payloadLen)
		if _, err := io.ReadFull(conn, body); err != nil {
			return nil
		}

		return parseDHIPResponse(host, port, body)
	}

	// 老款大华私有协议首字节常见 0xB0 / 0xB1，且保留头长特征 [1..3]==0x00。
	if (header[0] == 0xB0 || header[0] == 0xB1) && header[1] == 0x00 && header[2] == 0x00 && header[3] == 0x00 {
		return &ProbeResult{
			Host:         host,
			Port:         port,
			Protocol:     "dhip",
			Kind:         "dahua",
			Vendor:       "Dahua",
			App:          "大华私有协议服务（旧版帧）",
			AuthRequired: true,
			Evidence: []string{
				fmt.Sprintf("大华私有协议应答（32 字节帧头 0x%02X）", header[0]),
			},
		}
	}

	return nil
}

func parseDHIPResponse(host string, port int, body []byte) *ProbeResult {
	cleaned := strings.TrimRight(strings.TrimSpace(string(body)), "\x00")
	if !strings.HasPrefix(cleaned, "{") {
		return nil
	}

	var parsed struct {
		ID      any `json:"id"`
		Result  any `json:"result"`
		Session any `json:"session"`
		Params  struct {
			Realm      string `json:"realm"`
			Encryption string `json:"encryption"`
			Random     string `json:"random"`
			DeviceType string `json:"deviceType"`
		} `json:"params"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}

	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil
	}

	evidence := []string{"DHIP 私有协议应答（魔数 DHIP + JSON 负载）"}

	if parsed.Params.Realm != "" {
		evidence = append(evidence, "Realm: "+parsed.Params.Realm)
	}
	if parsed.Params.Encryption != "" {
		evidence = append(evidence, "加密模式: "+parsed.Params.Encryption)
	}
	if parsed.Params.DeviceType != "" {
		evidence = append(evidence, "设备型号: "+parsed.Params.DeviceType)
	}

	authRequired := true
	if parsed.Error != nil && parsed.Error.Code != 0 {
		evidence = append(evidence, fmt.Sprintf("认证挑战码: %d", parsed.Error.Code))
	} else if ok, isBool := parsed.Result.(bool); isBool && ok {
		authRequired = false
		evidence = append(evidence, "空凭据探测返回 result=true（可能允许匿名访问）")
	}

	return &ProbeResult{
		Host:         host,
		Port:         port,
		Protocol:     "dhip",
		Kind:         "dahua",
		Vendor:       "Dahua",
		App:          "大华 DHIP 私有监控服务",
		DeviceType:   parsed.Params.DeviceType,
		AuthRequired: authRequired,
		Evidence:     evidence,
	}
}
