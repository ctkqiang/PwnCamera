// Package audit 实现非破坏性的摄像头被动安全态势评估：
//   - 未认证访问检测（匿名 ONVIF、匿名 RTSP、公开 MJPEG/抓拍端点、公开 WebRTC 网关 API）；
//   - 认证与账号弱点检测（出厂弱口令、ONVIF 明文口令返回、明文 HTTP/RTSP Basic 认证）；
//   - 传输安全检测（TLS 1.0/1.1 弱协议、证书过期/自签名、仅开放明文 HTTP 管理口）；
//   - 被动 CVE 指纹匹配（基于厂商/型号/固件版本/横幅，绝不发起漏洞利用）。
package audit

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

// Input 汇总一次被动安全态势评估可用的全部线索。
type Input struct {
	Target       string
	Offline      bool
	Manufacturer string
	Model        string
	Firmware     string
	RtspBanner   string

	OnvifPort      int
	OnvifAuth      *model.OnvifAuth
	OnvifUsers     []model.OnvifUser
	OnvifAnonymous bool

	RtspPort       int
	RtspAttempt    *model.RtspAttempt
	RtspAuthScheme string
	RtspAnonymous  bool

	HTTPProbes []*httpcam.Probe
	TLSChecks  []model.TLSInspection
}

// commonWeakPasswords 是监控设备最常见的出厂/默认弱口令集合。
var commonWeakPasswords = map[string]bool{
	"":         true,
	"admin":    true,
	"12345":    true,
	"123456":   true,
	"12345678": true,
	"password": true,
	"root":     true,
	"user":     true,
	"0000":     true,
	"000000":   true,
	"default":  true,
	"888888":   true,
	"666666":   true,
}

// InspectTLS 对单个端口执行只读 TLS 握手并检查协议版本与证书有效性。
func InspectTLS(ctx context.Context, host string, port int, timeout time.Duration) model.TLSInspection {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	result := model.TLSInspection{Host: host, Port: port}

	dialer := &net.Dialer{Timeout: timeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		result.Error = err.Error()
		return result
	}

	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName:         host,
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS10,
	})
	defer func() { _ = tlsConn.Close() }()

	_ = tlsConn.SetDeadline(time.Now().Add(timeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		result.Error = err.Error()
		return result
	}

	state := tlsConn.ConnectionState()
	result.Enabled = true
	result.Version = tlsVersionName(state.Version)
	result.WeakProtocol = state.Version < tls.VersionTLS12

	if len(state.PeerCertificates) > 0 {
		cert := state.PeerCertificates[0]
		now := time.Now()
		result.Subject = cert.Subject.String()
		result.Issuer = cert.Issuer.String()
		result.NotAfter = cert.NotAfter.UTC().Format(time.RFC3339)
		result.Expired = now.After(cert.NotAfter)
		result.NotYetValid = now.Before(cert.NotBefore)
		result.SelfSigned = cert.Subject.String() != "" && cert.Subject.String() == cert.Issuer.String()
	}

	return result
}

// ProbeAnonymousONVIF 检查目标 ONVIF 端口是否允许空凭据直接调用 GetDeviceInformation。
func ProbeAnonymousONVIF(ctx context.Context, host string, port int, timeout time.Duration) bool {
	if port <= 0 {
		return false
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	client, err := onvif.Authenticate(ctx, host, port, "", "", timeout)
	return err == nil && client != nil
}

// Evaluate 根据已收集的只读探测线索生成结构化被动安全态势报告。
func Evaluate(input Input) model.PostureReport {
	report := model.PostureReport{
		Target:       input.Target,
		ScannedAt:    time.Now().UTC().Truncate(time.Second).Format(time.RFC3339),
		Offline:      input.Offline,
		Manufacturer: strings.TrimSpace(input.Manufacturer),
		Model:        strings.TrimSpace(input.Model),
		Firmware:     strings.TrimSpace(input.Firmware),
		Banner:       strings.TrimSpace(input.RtspBanner),
		TLS:          input.TLSChecks,
		Findings:     make([]model.AuditFinding, 0, 8),
		CVEMatches:   make([]model.CveMatch, 0, 4),
	}

	seenID := make(map[string]bool)
	addFinding := func(finding model.AuditFinding) {
		key := finding.ID + "|" + finding.Evidence
		if seenID[key] {
			return
		}
		seenID[key] = true
		report.Findings = append(report.Findings, finding)
	}

	// 1. ONVIF 认证与账号安全
	if input.OnvifAnonymous || (input.OnvifAuth != nil && input.OnvifAuth.Username == "" && input.OnvifAuth.Password == "") {
		addFinding(model.AuditFinding{
			ID:          "AUTH-001",
			Category:    "未认证暴露",
			Severity:    model.SeverityCritical,
			Title:       "ONVIF 接口允许匿名未认证访问",
			Evidence:    fmt.Sprintf("端口 %d 在空凭据下可直接调用 ONVIF 敏感接口", maxPort(input.OnvifPort, input.OnvifAuth)),
			Remediation: "在设备管理后台关闭 ONVIF 匿名访问，强制启用 WS-Security 认证并设置强口令。",
			Confidence:  "高",
		})
	} else if input.OnvifAuth != nil && isWeakPassword(input.OnvifAuth.Password) {
		addFinding(model.AuditFinding{
			ID:          "AUTH-002",
			Category:    "认证安全",
			Severity:    model.SeverityCritical,
			Title:       "ONVIF 命中常见出厂/默认弱口令",
			Evidence:    fmt.Sprintf("ONVIF 端口 %d 账号 %q 使用常见弱口令", input.OnvifAuth.Port, input.OnvifAuth.Username),
			Remediation: "立即更换为长度 >= 12 位的随机强口令，避免与 Web 管理或 RTSP 共用同一简单口令。",
			Confidence:  "高",
		})
	}

	plaintextUsers := make([]string, 0)
	for _, user := range input.OnvifUsers {
		if strings.TrimSpace(user.Password) != "" {
			plaintextUsers = append(plaintextUsers, user.Username)
		}
	}
	if len(plaintextUsers) > 0 {
		addFinding(model.AuditFinding{
			ID:          "AUTH-003",
			Category:    "认证安全",
			Severity:    model.SeverityHigh,
			Title:       "ONVIF GetUsers 响应暴露明文账号口令",
			Evidence:    fmt.Sprintf("设备在 GetUsers 中以明文返回 %d 个账号的口令（%s）", len(plaintextUsers), safeEvidenceList(plaintextUsers, 8, 64)),
			Remediation: "升级设备固件修复明文口令回显，同时严格限制 ONVIF 服务仅在隔离管理网段可达。",
			Confidence:  "高",
		})
	}

	// 2. RTSP 认证与暴露面
	if input.RtspAnonymous || (input.RtspAttempt != nil && input.RtspAttempt.Username == "" && input.RtspAttempt.Password == "") {
		evidence := fmt.Sprintf("RTSP 端口 %d 允许匿名拉流", input.RtspPort)
		if input.RtspAttempt != nil {
			evidence = fmt.Sprintf("RTSP 流 %s 无需凭据即可直接播放", safeEvidenceText(sanitizeURLForEvidence(input.RtspAttempt.URL), 120))
		}

		addFinding(model.AuditFinding{
			ID:          "AUTH-004",
			Category:    "未认证暴露",
			Severity:    model.SeverityCritical,
			Title:       "RTSP 视频流允许未认证直接拉取",
			Evidence:    evidence,
			Remediation: "立即开启 RTSP Digest 认证，禁止未授权终端直接读取实时视频流。",
			Confidence:  "高",
		})
	} else if input.RtspAttempt != nil && isWeakPassword(input.RtspAttempt.Password) {
		addFinding(model.AuditFinding{
			ID:          "AUTH-005",
			Category:    "认证安全",
			Severity:    model.SeverityHigh,
			Title:       "RTSP 凭据命中常见弱口令",
			Evidence:    fmt.Sprintf("RTSP 端口 %d 账号 %s（路径 %s）使用常见弱口令", input.RtspAttempt.Port, safeEvidenceText(input.RtspAttempt.Username, 64), safeEvidenceText(input.RtspAttempt.Path, 120)),
			Remediation: "为 RTSP 拉流账号配置高强度独立密码，并按最小权限分配只读流账号。",
			Confidence:  "高",
		})
	}

	if strings.EqualFold(strings.TrimSpace(input.RtspAuthScheme), "basic") {
		addFinding(model.AuditFinding{
			ID:          "AUTH-006",
			Category:    "传输安全",
			Severity:    model.SeverityMedium,
			Title:       "RTSP 使用明文 Basic 认证方案",
			Evidence:    fmt.Sprintf("RTSP 端口 %d 返回 WWW-Authenticate: Basic，凭据仅做 Base64 编码明文传输", input.RtspPort),
			Remediation: "在设备 RTSP 安全配置中将认证方式切换为 Digest（摘要认证），并隔离监控网段。",
			Confidence:  "高",
		})
	}

	// 3. HTTP(S) 未认证暴露面与传输安全
	hasPlainHTTPPanel := false
	hasHTTPS := false

	for _, probe := range input.HTTPProbes {
		if probe == nil {
			continue
		}

		if strings.EqualFold(probe.Scheme, "https") {
			hasHTTPS = true
		} else if containsString(probe.Kinds, httpcam.KindPanel) {
			hasPlainHTTPPanel = true
		}

		if len(probe.Media) > 0 {
			addFinding(model.AuditFinding{
				ID:          "EXPOSURE-001",
				Category:    "未认证暴露",
				Severity:    model.SeverityHigh,
				Title:       "HTTP(S) 暴露未认证 MJPEG 视频流或抓拍端点",
				Evidence:    fmt.Sprintf("无需认证即可访问媒体端点：%s", safeEvidenceList(probe.Media, 8, 120)),
				Remediation: "为 Web 媒体与快照端点启用身份认证，或关闭不需要的 HTTP MJPEG / snapshot 接口。",
				Confidence:  "高",
			})
		}

		if len(probe.Streams) > 0 && containsString(probe.Kinds, httpcam.KindWebRTC) {
			addFinding(model.AuditFinding{
				ID:          "EXPOSURE-002",
				Category:    "未认证暴露",
				Severity:    model.SeverityHigh,
				Title:       "WebRTC / 流媒体网关管理 API 未认证暴露",
				Evidence:    fmt.Sprintf("%s（端口 %d）未认证返回 %d 条流名称：%s", safeEvidenceText(nonEmptyStr(probe.App, "流媒体网关"), 80), probe.Port, len(probe.Streams), safeEvidenceList(probe.Streams, 8, 120)),
				Remediation: "为 go2rtc / MediaMTX / Janus 管理与拉流 API 启用访问鉴权，并仅监听内网管理地址。",
				Confidence:  "高",
			})
		}

		if containsString(probe.Kinds, httpcam.KindTelemetry) {
			addFinding(model.AuditFinding{
				ID:          "EXPOSURE-003",
				Category:    "未认证暴露",
				Severity:    model.SeverityMedium,
				Title:       "HTTP 未认证暴露设备状态/传感器遥测接口",
				Evidence:    fmt.Sprintf("端口 %d（%s）可未认证读取 JSON 设备遥测信息", probe.Port, safeEvidenceText(nonEmptyStr(probe.App, "HTTP 服务"), 80)),
				Remediation: "开启面板认证或限制该端口仅对可信主机开放。",
				Confidence:  "高",
			})
		}

		if strings.EqualFold(probe.Scheme, "http") && strings.EqualFold(probe.Auth, "basic") {
			addFinding(model.AuditFinding{
				ID:          "TRANSPORT-001",
				Category:    "传输安全",
				Severity:    model.SeverityHigh,
				Title:       "明文 HTTP 面板启用 Basic 认证（口令明文传输）",
				Evidence:    fmt.Sprintf("http://%s:%d/ 使用 HTTP Basic 认证且未启用 TLS", probe.Host, probe.Port),
				Remediation: "启用 HTTPS 并关闭明文 HTTP 管理口，或至少切换为 Digest 认证。",
				Confidence:  "高",
			})
		}
	}

	// 4. TLS 协议与证书检查
	for _, check := range input.TLSChecks {
		if !check.Enabled {
			continue
		}

		hasHTTPS = true

		if check.WeakProtocol {
			addFinding(model.AuditFinding{
				ID:          "TRANSPORT-003",
				Category:    "传输安全",
				Severity:    model.SeverityMedium,
				Title:       "HTTPS 服务协商了已淘汰的弱 TLS 协议",
				Evidence:    fmt.Sprintf("端口 %d 协商协议版本为 %s（低于 TLS 1.2）", check.Port, check.Version),
				Remediation: "在设备 HTTPS 安全设置中禁用 TLS 1.0/1.1，仅允许 TLS 1.2 及以上版本。",
				Confidence:  "高",
			})
		}

		if check.Expired || check.NotYetValid {
			addFinding(model.AuditFinding{
				ID:          "TRANSPORT-004",
				Category:    "传输安全",
				Severity:    model.SeverityMedium,
				Title:       "HTTPS 证书已过期或尚未生效",
				Evidence:    fmt.Sprintf("端口 %d 证书截止时间 %s（Subject: %s）", check.Port, check.NotAfter, safeEvidenceText(check.Subject, 120)),
				Remediation: "校对设备 NTP 时钟并签发替换有效期内的内部 CA 证书。",
				Confidence:  "高",
			})
		}

		if check.SelfSigned {
			addFinding(model.AuditFinding{
				ID:          "TRANSPORT-005",
				Category:    "传输安全",
				Severity:    model.SeverityLow,
				Title:       "HTTPS 使用出厂自签名证书",
				Evidence:    fmt.Sprintf("端口 %d 证书颁发者与主体相同（%s）", check.Port, safeEvidenceText(check.Subject, 120)),
				Remediation: "在企业监控专网内建议部署内部私有 CA 统一签发设备证书，防范中间人劫持。",
				Confidence:  "高",
			})
		}
	}

	if hasPlainHTTPPanel && !hasHTTPS {
		addFinding(model.AuditFinding{
			ID:          "TRANSPORT-002",
			Category:    "传输安全",
			Severity:    model.SeverityMedium,
			Title:       "管理面板仅开放明文 HTTP，未检测到 HTTPS",
			Evidence:    "已探测到明文 HTTP 管理界面，但常见 HTTPS 端口（443/8443）未启用 TLS",
			Remediation: "开启设备 HTTPS 管理功能，并将 HTTP 重定向至 HTTPS 或直接关闭明文端口。",
			Confidence:  "中",
		})
	}

	// 5. 被动 CVE 知识库匹配
	bannerHint := collectBannerHint(input)
	matches := storage.MatchCveAdvisories(report.Manufacturer, report.Model, report.Firmware, bannerHint)
	report.CVEMatches = matches

	for _, match := range matches {
		confidence := "中"
		if match.Confidence == "已确认" {
			confidence = "高"
		}

		addFinding(model.AuditFinding{
			ID:          match.Advisory.ID,
			Category:    "固件漏洞",
			Severity:    match.Advisory.Severity,
			Title:       fmt.Sprintf("[%s] %s（%s）", match.Confidence, match.Advisory.Title, match.Advisory.ID),
			Evidence:    match.Reason,
			Remediation: match.Advisory.Remediation,
			CVE:         match.Advisory.ID,
			Confidence:  confidence,
		})
	}

	sort.SliceStable(report.Findings, func(i, j int) bool {
		ri := model.SeverityRank(report.Findings[i].Severity)
		rj := model.SeverityRank(report.Findings[j].Severity)
		if ri != rj {
			return ri > rj
		}

		return report.Findings[i].ID < report.Findings[j].ID
	})

	report.Summary = summarizeFindings(report.Findings)
	return report
}

func summarizeFindings(findings []model.AuditFinding) model.PostureSummary {
	summary := model.PostureSummary{Total: len(findings)}

	for _, item := range findings {
		switch item.Severity {
		case model.SeverityCritical:
			summary.Critical++
		case model.SeverityHigh:
			summary.High++
		case model.SeverityMedium:
			summary.Medium++
		case model.SeverityLow:
			summary.Low++
		default:
			summary.Info++
		}
	}

	switch {
	case summary.Critical > 0:
		summary.RiskLevel = "严重"
	case summary.High > 0:
		summary.RiskLevel = "高危"
	case summary.Medium > 0:
		summary.RiskLevel = "中危"
	case summary.Low > 0:
		summary.RiskLevel = "低危"
	default:
		summary.RiskLevel = "未发现明显高危风险"
	}

	return summary
}

func collectBannerHint(input Input) string {
	parts := make([]string, 0, 4)
	if input.RtspBanner != "" {
		parts = append(parts, input.RtspBanner)
	}
	for _, probe := range input.HTTPProbes {
		if probe == nil {
			continue
		}
		if probe.Server != "" {
			parts = append(parts, probe.Server)
		}
		if probe.Title != "" {
			parts = append(parts, probe.Title)
		}
		if probe.App != "" {
			parts = append(parts, probe.App)
		}
	}

	return strings.Join(parts, " ")
}

func isWeakPassword(password string) bool {
	return commonWeakPasswords[strings.ToLower(strings.TrimSpace(password))]
}

func tlsVersionName(version uint16) string {
	switch version {
	case tls.VersionTLS10:
		return "TLS 1.0"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS13:
		return "TLS 1.3"
	default:
		return fmt.Sprintf("0x%04x", version)
	}
}

func maxPort(port int, auth *model.OnvifAuth) int {
	if port > 0 {
		return port
	}
	if auth != nil && auth.Port > 0 {
		return auth.Port
	}

	return 80
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}

	return false
}

func nonEmptyStr(value string, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}

	return fallback
}

// sanitizeURLForEvidence 脱敏 URL 中的凭据部分，避免报告或日志直接暴露明文口令。
func sanitizeURLForEvidence(raw string) string {
	at := strings.Index(raw, "@")
	scheme := strings.Index(raw, "://")
	if scheme >= 0 && at > scheme+3 {
		return raw[:scheme+3] + "***@" + raw[at+1:]
	}

	return raw
}

// safeEvidenceText 对来自远端设备的不可信文本做控制字符清洗、长度裁剪与引号边界封装，
// 降低恶意设备响应在通过 MCP 透传给上游模型时触发提示词注入的风险。
func safeEvidenceText(raw string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 120
	}

	var builder strings.Builder
	builder.Grow(len(raw))

	for _, char := range raw {
		if char < 0x20 || char == 0x7f {
			builder.WriteByte(' ')
			continue
		}

		builder.WriteRune(char)
	}

	cleaned := strings.Join(strings.Fields(builder.String()), " ")
	runes := []rune(cleaned)
	if len(runes) > maxRunes {
		cleaned = string(runes[:maxRunes]) + "…"
	}

	return fmt.Sprintf("%q", cleaned)
}

// safeEvidenceList 对不可信字符串列表逐项清洗、限流并加引号边界后拼接。
func safeEvidenceList(items []string, maxItems int, maxRunes int) string {
	if maxItems <= 0 {
		maxItems = 8
	}

	limit := len(items)
	truncated := false
	if limit > maxItems {
		limit = maxItems
		truncated = true
	}

	encoded := make([]string, 0, limit)
	for index := 0; index < limit; index++ {
		encoded = append(encoded, safeEvidenceText(items[index], maxRunes))
	}

	joined := strings.Join(encoded, ", ")
	if truncated {
		joined += fmt.Sprintf("（其余 %d 项已省略）", len(items)-maxItems)
	}

	return joined
}
