// Package camproto 实现常见监控厂商私有二进制端口的只读协议指纹探测：
//   - XMEye / 雄迈（Sofia）DVRIP-Web 协议（默认 TCP 34567）；
//   - Dahua / 大华 DHIP 私有协议（默认 TCP 37777）。
//
// 所有探测仅发单条只读握手/探测包并校验协议魔数与响应帧结构，
// 不执行任何修改配置或破坏性操作。
package camproto

import (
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
	// XMEyeDefaultPort 是雄迈 / Sofia DVRIP-Web 协议的默认 TCP 端口。
	XMEyeDefaultPort = 34567
	// DahuaDefaultPort 是大华 DHIP 私有协议的默认 TCP 端口。
	DahuaDefaultPort = 37777

	DvripHeaderSize = 20
	DvripHeadFlag   = 0xFF
	dvripMsgLogin   = 1000
	dvripMaxPayload = 64 << 10
)

// ProbeResult 描述私有协议指纹探测的结论与证据。
type ProbeResult struct {
	Host         string
	Port         int
	Protocol     string // dvrip / dhip
	Kind         string // xmeye / dahua
	Vendor       string
	App          string
	DeviceType   string
	Channels     int
	AuthRequired bool
	Evidence     []string
}

// IsXMEyePort 判断端口是否为 XMEye/DVRIP 常见端口。
func IsXMEyePort(port int) bool {
	return port == XMEyeDefaultPort
}

// IsDahuaPort 判断端口是否为大华 DHIP 常见端口。
func IsDahuaPort(port int) bool {
	return port == DahuaDefaultPort
}

// BuildDVRIPPacket 构造一条标准 20 字节头 + JSON 负载的 DVRIP-Web 报文。
//
// 帧格式（小端）：
//
//	[0]     HeadFlag (0xFF)
//	[1]     Version  (0x00)
//	[2..3]  Reserved (0x00, 0x00)
//	[4..7]  SessionID
//	[8..11] Sequence
//	[12]    TotalPacket
//	[13]    CurPacket
//	[14..15] MessageID (uint16 LE)
//	[16..19] DataLen   (uint32 LE)
func BuildDVRIPPacket(sessionID uint32, seq uint32, messageID uint16, payload []byte) []byte {
	frame := make([]byte, DvripHeaderSize+len(payload))
	frame[0] = DvripHeadFlag
	frame[1] = 0x00
	binary.LittleEndian.PutUint32(frame[4:8], sessionID)
	binary.LittleEndian.PutUint32(frame[8:12], seq)
	binary.LittleEndian.PutUint16(frame[14:16], messageID)
	binary.LittleEndian.PutUint32(frame[16:20], uint32(len(payload)))
	copy(frame[DvripHeaderSize:], payload)

	return frame
}

// ProbeXMEye 对目标端口做 XMEye / 雄迈 DVRIP-Web 协议指纹确认。
//
// 发送一条最小只读探测报文（空凭据 LOGIN_REQ2），即使设备拒绝登录（Ret=203/205/207），
// 真正的 DVRIP 设备也会返回带 0xFF 魔数头与 JSON 正文（含 Ret/SessionID）的应答帧，
// 足以与普通 TCP/HTTP 服务严格区分。
func ProbeXMEye(ctx context.Context, host string, port int, timeout time.Duration) *ProbeResult {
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

	deadline := time.Now().Add(timeout)
	_ = conn.SetDeadline(deadline)

	probeBody := []byte(`{"EncryptType":"MD5","LoginType":"DVRIP-Web","PassWord":"","UserName":""}` + "\n")
	packet := BuildDVRIPPacket(0, 0, dvripMsgLogin, probeBody)

	if _, err := conn.Write(packet); err != nil {
		return nil
	}

	header := make([]byte, DvripHeaderSize)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil
	}

	if header[0] != DvripHeadFlag {
		return nil
	}

	msgID := binary.LittleEndian.Uint16(header[14:16])
	dataLen := binary.LittleEndian.Uint32(header[16:20])
	if dataLen == 0 || dataLen > dvripMaxPayload {
		return nil
	}

	body := make([]byte, dataLen)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil
	}

	return parseDVRIPResponse(host, port, msgID, body)
}

func parseDVRIPResponse(host string, port int, msgID uint16, body []byte) *ProbeResult {
	cleaned := strings.TrimRight(strings.TrimSpace(string(body)), "\x00")
	if !strings.HasPrefix(cleaned, "{") {
		return nil
	}

	var parsed struct {
		Ret             *int   `json:"Ret"`
		SessionID       string `json:"SessionID"`
		DeviceType      string `json:"DeviceType"`
		ChannelNum      int    `json:"ChannelNum"`
		ExtraChannel    int    `json:"ExtraChannel"`
		AliveInterval   int    `json:"AliveInterval"`
		SoftWareVersion string `json:"SoftWareVersion"`
	}

	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil
	}

	if parsed.Ret == nil && parsed.SessionID == "" && parsed.DeviceType == "" {
		return nil
	}

	evidence := []string{
		fmt.Sprintf("DVRIP 私有协议应答（头魔数 0xFF，MsgID=%d）", msgID),
	}

	authRequired := true
	if parsed.Ret != nil {
		if *parsed.Ret == 100 {
			authRequired = false
			evidence = append(evidence, "空凭据探测返回 Ret=100（允许匿名/空口令登录）")
		} else {
			evidence = append(evidence, fmt.Sprintf("DVRIP 返回码 Ret=%d（需有效凭据）", *parsed.Ret))
		}
	}

	if parsed.DeviceType != "" {
		evidence = append(evidence, "设备类型: "+parsed.DeviceType)
	}
	if parsed.ChannelNum > 0 {
		evidence = append(evidence, fmt.Sprintf("通道数: %d", parsed.ChannelNum))
	}
	if parsed.SoftWareVersion != "" {
		evidence = append(evidence, "固件版本: "+parsed.SoftWareVersion)
	}

	return &ProbeResult{
		Host:         host,
		Port:         port,
		Protocol:     "dvrip",
		Kind:         "xmeye",
		Vendor:       "Xiongmai",
		App:          "雄迈 / XMEye DVRIP 监控服务",
		DeviceType:   parsed.DeviceType,
		Channels:     parsed.ChannelNum,
		AuthRequired: authRequired,
		Evidence:     evidence,
	}
}
