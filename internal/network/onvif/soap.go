// Package onvif 用标准库实现 ONVIF 的最小客户端。
//
// Go 生态里没有轻量的 WSDL 驱动 SOAP 库，而 ONVIF 真正用到的动作只有
// 十几个，因此这里手写 SOAP 信封与响应结构体。好处是零依赖、可控超时、
// 错误信息直接来自设备应答；
// 代价是每个新动作都要补一个请求模板与响应结构——这个取舍对
// 「只做发现/认证/枚举/少量控制」的工具是划算的。
package onvif

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
)

// Client 持有一个已认证的 ONVIF 会话。
//
// ServiceURLs 保存从 GetCapabilities 拿到的真实服务地址：部分设备把
// media/ptz 挂在非标准路径上，硬编码 /onvif/media_service 会失败。
type Client struct {
	Auth    model.OnvifAuth
	HTTP    *http.Client
	Enabled bool

	DeviceServiceURL  string
	MediaServiceURL   string
	PtzServiceURL     string
	ImagingServiceURL string
}

// NewClient 构造客户端。启用 HTTPS 时跳过证书校验：摄像头自签证书
// 是常态，此处目的是认证测试而非建立可信信道。
func NewClient(auth model.OnvifAuth) *Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // 目标设备普遍自签
		Proxy:           nil,

		// 禁用长连接：不少 ONVIF 固件对 keep-alive 处理拙劣（连接池
		// 只认第一条请求，后续复用会挂死），表现为「第二个 SOAP 调用
		// 永久无响应」。每个动作独立建连的代价可控，换来确定性。
		DisableKeepAlives: true,
	}

	return &Client{
		Auth:             auth,
		HTTP:             &http.Client{Transport: transport, Timeout: 10 * time.Second},
		DeviceServiceURL: serviceURL(auth, constants.ONVIF_DEVICE_PATH),
	}
}

// serviceURL 按设备端口与协议拼出服务地址。
// IPv6 字面量加方括号，否则 http://2001:db8::1:80/ 会被解析成
// 主机 2001:db8:、端口 "::1:80"。
func serviceURL(auth model.OnvifAuth, path string) string {
	scheme := "http"
	if auth.UseHTTPS || auth.Port == 443 || auth.Port == 8443 {
		scheme = "https"
	}

	return fmt.Sprintf("%s://%s:%d%s", scheme, common.BracketHost(auth.Host), auth.Port, path)
}

// soapEnvelope 是请求信封的最小骨架。
type soapEnvelope struct {
	XMLName xml.Name
	Body    soapBody `xml:"Body"`
}

type soapBody struct {
	Content []byte `xml:",innerxml"`
}

// securityHeader 生成 WS-Security UsernameToken。
//
// ONVIF 规范要求 Digest 而非明文（明文仅在部分老固件上可用）：
// PasswordDigest = Base64(SHA1(nonce_raw || created || password))，
// 其中 nonce 在头里以 Base64 出现，参与哈希的却是原始字节——
// 这一步错了会得到空 Body 的 400，是最常见的实现坑。
func (c *Client) securityHeader() string {
	if c.Auth.Username == "" && c.Auth.Password == "" {
		return ""
	}

	nonceRaw := make([]byte, 16)
	if _, err := rand.Read(nonceRaw); err != nil {
		return ""
	}

	created := time.Now().UTC().Format("2006-01-02T15:04:05Z")

	digest := WssePasswordDigest(nonceRaw, created, c.Auth.Password)

	nonce := base64.StdEncoding.EncodeToString(nonceRaw)

	return `<s:Header>` +
		`<wsse:Security xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd" ` +
		`xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">` +
		`<wsse:UsernameToken>` +
		`<wsse:Username>` + xmlEscape(c.Auth.Username) + `</wsse:Username>` +
		`<wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` + digest + `</wsse:Password>` +
		`<wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` + nonce + `</wsse:Nonce>` +
		`<wsu:Created>` + created + `</wsu:Created>` +
		`</wsse:UsernameToken>` +
		`</wsse:Security>`
}

// WssePasswordDigest 计算 WS-Security UsernameToken 的 PasswordDigest：
// Base64(SHA1(nonce_raw || created || password))。
//
// nonce 传「原始字节」而不是 Base64 文本——这正是在线构造与离线破解
// 共用的那一步：抓包拿到的 Nonce 是 Base64，破解前必须先解码，
// 否则算出来的摘要永远对不上。导出该函数供 `crack wsse` 复用。
func WssePasswordDigest(nonceRaw []byte, created string, password string) string {
	digestInput := make([]byte, 0, len(nonceRaw)+len(created)+len(password))
	digestInput = append(digestInput, nonceRaw...)
	digestInput = append(digestInput, created...)
	digestInput = append(digestInput, password...)

	sum := sha1.Sum(digestInput) //nolint:gosec // WS-Security 规范指定 SHA-1
	return base64.StdEncoding.EncodeToString(sum[:])
}

// post 发送 SOAP 请求并返回原始状态码、响应头与正文。
//
// 与 call 的区别：不对状态码做解释，交给调用方判断。
// 探活（ProbeService）需要看正文才能区分「真 ONVIF」与「随便返回 200 的 Web 服务」。
func (c *Client) post(ctx context.Context, endpoint string, action string, body string) (int, http.Header, []byte, error) {
	envelope := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<s:Envelope xmlns:s="` + constants.ONVIF_SOAP_ENVELOPE_NS + `" ` +
		`xmlns:tds="` + constants.ONVIF_DEVICE_NS + `" ` +
		`xmlns:trt="` + constants.ONVIF_MEDIA_NS + `" ` +
		`xmlns:tptz="` + constants.ONVIF_PTZ_NS + `" ` +
		`xmlns:tt="` + constants.ONVIF_SCHEMA_NS + `">` +
		c.securityHeader() +
		`<s:Body>` + body + `</s:Body>` +
		`</s:Envelope>`

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte(envelope)))
	if err != nil {
		return 0, nil, nil, err
	}

	request.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="`+action+`"`)
	request.Header.Set("Accept", "application/soap+xml")

	response, err := c.HTTP.Do(request)
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() { _ = response.Body.Close() }()

	payload, readError := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if readError != nil {
		return 0, nil, nil, readError
	}

	return response.StatusCode, response.Header, payload, nil
}

// call 发送一条 SOAP 请求，返回 Body 内的原始 XML。
//
// 错误分三类：网络层（连不上）、HTTP 层（401/400）、SOAP Fault。
// 只有 HTTP 200 且无 Fault 才算成功，其余都把设备原文带回给上层。
func (c *Client) call(ctx context.Context, endpoint string, action string, body string) ([]byte, error) {
	status, _, payload, err := c.post(ctx, endpoint, action, body)
	if err != nil {
		return nil, err
	}

	if status == http.StatusUnauthorized {
		return nil, fmt.Errorf("ONVIF 认证失败 (401)")
	}

	// 400 常伴随明文错误说明（如「Sender not Authorized」），
	// 直接透传原文比自造错误有用。
	if status >= 400 {
		if fault := extractFault(payload); fault != "" {
			return nil, fmt.Errorf("ONVIF HTTP %d: %s", status, fault)
		}

		return nil, fmt.Errorf("ONVIF HTTP %d", status)
	}

	if fault := extractFault(payload); fault != "" {
		return nil, fmt.Errorf("ONVIF Fault: %s", fault)
	}

	return bodyOf(payload)
}

// bodyOf 从信封中取出 s:Body 的内部 XML。
func bodyOf(payload []byte) ([]byte, error) {
	var envelope soapEnvelope
	envelope.XMLName = xml.Name{Local: "Envelope"}

	if err := xml.Unmarshal(payload, &envelope); err != nil {
		return nil, fmt.Errorf("解析 SOAP 信封失败: %w", err)
	}

	if len(bytes.TrimSpace(envelope.Body.Content)) == 0 {
		return nil, fmt.Errorf("SOAP Body 为空")
	}

	return envelope.Body.Content, nil
}

// extractFault 提取 SOAP Fault 的可读文本；没有 Fault 时返回空串。
func extractFault(payload []byte) string {
	var fault struct {
		XMLName xml.Name
		Fault   struct {
			Code struct {
				Value string `xml:"Value"`
			} `xml:"Code"`
			Reason struct {
				Text string `xml:"Text"`
			} `xml:"Reason"`
			Detail string `xml:"Detail"`
		} `xml:"Fault"`
	}

	if err := xml.Unmarshal(payload, &fault); err != nil {
		return ""
	}

	if fault.Fault.Reason.Text != "" {
		return fault.Fault.Reason.Text
	}

	if fault.Fault.Code.Value != "" {
		return fault.Fault.Code.Value
	}

	return ""
}

// xmlEscape 转义用户名，防止含 & < 的账号破坏信封。
func xmlEscape(value string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)

	return replacer.Replace(value)
}

// mediaEndpoint 返回 media 服务地址，未协商时回落到默认路径。
func (c *Client) mediaEndpoint() string {
	if c.MediaServiceURL != "" {
		return c.MediaServiceURL
	}

	return serviceURL(c.Auth, constants.ONVIF_MEDIA_PATH)
}

// ptzEndpoint 返回 PTZ 服务地址，未协商时回落到默认路径。
func (c *Client) ptzEndpoint() string {
	if c.PtzServiceURL != "" {
		return c.PtzServiceURL
	}

	return serviceURL(c.Auth, constants.ONVIF_PTZ_PATH)
}

// imagingEndpoint 返回 Imaging 服务地址，未协商时回落到默认路径。
func (c *Client) imagingEndpoint() string {
	if c.ImagingServiceURL != "" {
		return c.ImagingServiceURL
	}

	return serviceURL(c.Auth, constants.ONVIF_IMAGING_PATH)
}

// deviceEndpoint 返回 device 服务地址。
func (c *Client) deviceEndpoint() string {
	if c.DeviceServiceURL != "" {
		return c.DeviceServiceURL
	}

	return serviceURL(c.Auth, constants.ONVIF_DEVICE_PATH)
}
