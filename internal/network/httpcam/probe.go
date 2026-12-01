// Package httpcam 用「面板特征 + 已知端点 + 应答形态」识别 HTTP(S) 上的
// 摄像头服务。
//
// 为什么需要它：ONVIF / RTSP 只覆盖「标准摄像头」。手机端 IP 摄像头 App
// （IP Webcam、DroidCam）、MJPEG 网页流、ESP32 摄像头、WebRTC 网关
// （MediaMTX / go2rtc）都只在 80/8080/8443 这类端口上开一个普通 HTTP 服务，
// 没有发现协议可用，只能靠指纹。
//
// 所有探测都是单次、未认证、浅读取：只拉面板首页、少量已知端点与响应头，
// 不提交表单、不触发设备动作。判定结果带证据字符串，宁可少报也不硬猜。
package httpcam

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 探测规模上限：避免对一台慢设备做无休止的请求。
const (
	// defaultTimeout 是单次 HTTP 请求的超时。
	defaultTimeout = 1200 * time.Millisecond
	// defaultMaxBody 是面板首页最多读取的字节数。
	defaultMaxBody = 64 << 10
	// maxEvidence 是单个端口保留的证据条数。
	maxEvidence = 8
	// maxStreams 是从网关 API 里保留的流名称条数。
	maxStreams = 32
)

// userAgent 带工具名，方便设备管理员在日志里识别来源。
const userAgent = "pwncamera (authorized camera assessment)"

// Options 控制单次探测的规模。
type Options struct {
	// Timeout 是单次 HTTP 请求超时；0 表示使用默认值。
	Timeout time.Duration
	// MaxBody 是面板首页最多读取的字节数；0 表示使用默认值。
	MaxBody int
}

func (options Options) normalized() Options {
	if options.Timeout <= 0 {
		options.Timeout = defaultTimeout
	}

	if options.MaxBody <= 0 {
		options.MaxBody = defaultMaxBody
	}

	return options
}

// Probe 描述一个端口的 HTTP 指纹结果。
type Probe struct {
	Host     string
	Port     int
	Scheme   string
	Server   string
	Title    string
	Auth     string
	App      string
	Kinds    []string
	Evidence []string
	Streams  []string
	WebRTC   []string
	Media    []string
}

// Camera 报告这个 HTTP 服务是否像摄像头。
//
// 只有「通用面板」不算：任何路由器的管理页都能打开，把它报成摄像头
// 会让结果失去意义。至少要有一种媒体端点、网关特征或已知应用。
func (p *Probe) Camera() bool {
	if p == nil {
		return false
	}

	if p.App != "" {
		return true
	}

	for _, kind := range p.Kinds {
		if kind != KindPanel {
			return true
		}
	}

	return false
}

// baseURL 返回该端口的 HTTP 根地址。
func (p *Probe) baseURL() string {
	return p.Scheme + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}

// addKind 去重追加服务类型。
func (p *Probe) addKind(kind string) {
	for _, existing := range p.Kinds {
		if existing == kind {
			return
		}
	}

	p.Kinds = append(p.Kinds, kind)
}

// addEvidence 去重追加证据，最多保留 maxEvidence 条。
func (p *Probe) addEvidence(evidence string) {
	if evidence == "" || len(p.Evidence) >= maxEvidence {
		return
	}

	for _, existing := range p.Evidence {
		if existing == evidence {
			return
		}
	}

	p.Evidence = append(p.Evidence, evidence)
}

// ProbePort 对一台主机的指定端口做 HTTP(S) 指纹。
//
// 端口先按常见约定选协议（443/8443 走 HTTPS），失败后再换另一种协议试一次：
// 手机端 IP 摄像头 App 允许把 HTTPS 开在 8080，反过来也有设备把 HTTP 开在
// 8443。两次探测都失败时返回 nil，表示「这个端口不像 HTTP 服务」。
func ProbePort(ctx context.Context, host string, port int, options Options) *Probe {
	options = options.normalized()

	primary := "http"
	if port == 443 || port == 8443 || port == 9443 {
		primary = "https"
	}

	if probe, ok := probeScheme(ctx, host, port, primary, options); ok {
		return probe
	}

	if ctx.Err() != nil {
		return nil
	}

	alternate := "https"
	if primary == "https" {
		alternate = "http"
	}

	if probe, ok := probeScheme(ctx, host, port, alternate, options); ok {
		return probe
	}

	return nil
}

// probeScheme 用指定协议探测一个端口。
func probeScheme(ctx context.Context, host string, port int, scheme string, options Options) (*Probe, bool) {
	client := newClient(options.Timeout)

	probe := &Probe{
		Host:   host,
		Port:   port,
		Scheme: scheme,
	}

	rootURL := probe.baseURL() + "/"

	response, body, err := fetch(ctx, client, rootURL, options.MaxBody)
	if err != nil || response == nil {
		return nil, false
	}

	// 明文 HTTP 打到 TLS 端口时，Go 的 http.Server 会回一个 400 并提示
	// "Client sent an HTTP request to an HTTPS server"。这不是真的面板，
	// 交给 ProbePort 换 HTTPS 再试。
	if scheme == "http" && looksLikeTLSMismatch(body) {
		return nil, false
	}

	probe.Server = strings.TrimSpace(response.Header.Get("Server"))
	probe.Title = extractTitle(body)
	probe.Auth = authScheme(response.Header.Get("WWW-Authenticate"))

	contentType := mediaType(response.Header.Get("Content-Type"))
	status := response.StatusCode

	switch {
	case strings.Contains(contentType, "multipart/x-mixed-replace"):
		probe.addKind(KindMJPEG)
		probe.Media = mergeStrings(probe.Media, []string{probe.baseURL() + "/"})
		probe.addEvidence(fmt.Sprintf("GET / → %d %s（MJPEG 流）", status, contentType))
	case status >= 200 && status < 400:
		probe.addKind(KindPanel)
		note := "面板"
		if probe.Title != "" {
			note = "面板: " + probe.Title
		}
		probe.addEvidence(fmt.Sprintf("GET / → %d %s（%s）", status, contentType, note))
	case status == 401 || status == 403:
		probe.addKind(KindPanel)
		probe.addEvidence(fmt.Sprintf("GET / → %d（面板需认证%s）", status, authLabel(probe.Auth)))
	}

	probe.App = matchApp(probe.Server, probe.Title)

	probeEndpoints(ctx, client, probe)

	if probe.App == "" {
		probe.App = genericTitleApp(probe.Title)
	}

	sortKinds(probe)

	return probe, true
}

// probeEndpoints 依次探测已知路径并把命中写进 probe。
func probeEndpoints(ctx context.Context, client *http.Client, probe *Probe) {
	for _, item := range endpoints {
		if ctx.Err() != nil {
			return
		}

		target := probe.baseURL() + item.path

		response, body, err := fetch(ctx, client, target, 8<<10)
		if err != nil || response == nil {
			continue
		}

		status := response.StatusCode
		contentType := mediaType(response.Header.Get("Content-Type"))

		// 受保护端点：只有摄像机专有路径才当作弱证据，普通 401 不作为结论。
		if status == 401 || status == 403 {
			if item.kind != KindWebRTC {
				probe.addEvidence(fmt.Sprintf("GET %s → %d（端点存在，需认证%s）",
					item.path, status, authLabel(probe.Auth)))
			}

			continue
		}

		note := endpointNote(item, status, contentType, response, body)
		if note == "" {
			continue
		}

		probe.addKind(item.kind)
		probe.addEvidence(note)

		if item.jsonApp != "" && item.kind == KindWebRTC {
			probe.App = item.jsonApp
		}

		if item.kind == KindWebRTC {
			collectWebRTCHints(item, status, contentType, response, body, probe)
		}

		if item.kind == KindMJPEG || item.kind == KindSnapshot {
			probe.Media = mergeStrings(probe.Media, []string{probe.baseURL() + item.path})
		}
	}
}

// endpointNote 判断一条端点响应是否算命中，命中时返回证据文本。
//
// 大量设备会对任意路径回 200 HTML（前端路由），所以每种类型都要
// 用内容类型 / 内容特征二次确认，不能只看状态码。
func endpointNote(
	item endpoint,
	status int,
	contentType string,
	response *http.Response,
	body []byte,
) string {
	success := status >= 200 && status < 300

	switch item.kind {
	case KindONVIF:
		if !success {
			return ""
		}

		lowerBody := strings.ToLower(string(body))
		if !strings.Contains(lowerBody, "onvif") &&
			!strings.Contains(lowerBody, "soap") &&
			!strings.Contains(lowerBody, "envelope") {
			return ""
		}

		return fmt.Sprintf("GET %s → %d（ONVIF 服务入口）", item.path, status)

	case KindMJPEG:
		if !success {
			return ""
		}

		if strings.Contains(contentType, "multipart/x-mixed-replace") {
			return fmt.Sprintf("GET %s → %d %s（MJPEG 流）", item.path, status, contentType)
		}

		if strings.Contains(contentType, "image/jpeg") || looksLikeJPEG(body) {
			return fmt.Sprintf("GET %s → %d %s（单帧抓拍）", item.path, status, contentType)
		}

		return ""

	case KindSnapshot:
		if !success {
			return ""
		}

		if strings.Contains(contentType, "image/") || looksLikeJPEG(body) || looksLikePNG(body) {
			return fmt.Sprintf("GET %s → %d %s（抓拍）", item.path, status, contentType)
		}

		return ""

	case KindTelemetry:
		if !success || !looksLikeJSON(body) {
			return ""
		}

		app := ""
		if item.jsonApp != "" {
			app = "，" + item.jsonApp
		}

		return fmt.Sprintf("GET %s → %d application/json（%s%s）", item.path, status, item.note, app)

	case KindWebRTC:
		if webrtcEndpoint(item, status, contentType, response, body) {
			return fmt.Sprintf("GET %s → %d（%s）", item.path, status, item.note)
		}

		return ""
	}

	return ""
}

// webrtcEndpoint 判断响应是否像 WebRTC 信令端点。
func webrtcEndpoint(
	item endpoint,
	status int,
	contentType string,
	response *http.Response,
	body []byte,
) bool {
	allow := strings.ToUpper(response.Header.Get("Allow"))
	sdp := strings.Contains(contentType, "application/sdp")
	jsonBody := strings.Contains(contentType, "application/json") || looksLikeJSON(body)

	// 网关 API：路径本身就是特征，只要有结构化响应即可。
	switch item.path {
	case "/api/streams", "/v3/paths/list":
		return status >= 200 && status < 300 && jsonBody
	case "/janus/info":
		return status >= 200 && status < 300 && jsonBody
	}

	// 通用 WHEP / WHIP：POST-only 端点最常见的表现是 405 + Allow: POST，
	// 或直接返回 SDP。200 但内容是 HTML 的（前端路由）不算。
	switch {
	case status == 405 || status == 415:
		return true
	case strings.Contains(allow, "POST"):
		return true
	case sdp:
		return status < 500
	case status >= 200 && status < 300 && jsonBody:
		return true
	}

	return false
}

// collectWebRTCHints 从网关 API / 信令端点里提取可直接使用的入口。
func collectWebRTCHints(
	item endpoint,
	status int,
	contentType string,
	response *http.Response,
	body []byte,
	probe *Probe,
) {
	switch item.path {
	case "/api/streams":
		probe.Streams = mergeStrings(probe.Streams, go2rtcStreams(body))
	case "/v3/paths/list":
		probe.Streams = mergeStrings(probe.Streams, mediaMTXStreams(body))
	case "/janus/info":
		probe.App = "Janus（WebRTC 网关）"
	}

	if status == 405 || strings.Contains(strings.ToUpper(response.Header.Get("Allow")), "POST") || strings.Contains(contentType, "application/sdp") {
		probe.WebRTC = mergeStrings(probe.WebRTC, []string{probe.baseURL() + item.path})
	}

	// go2rtc 的 WebRTC 入口在同一端口上，按流名展开成可用 URL。
	if item.path == "/api/streams" {
		for _, stream := range probe.Streams {
			query := url.Values{}
			query.Set("src", stream)
			probe.WebRTC = mergeStrings(probe.WebRTC, []string{
				probe.baseURL() + "/api/webrtc?" + query.Encode(),
			})
		}
	}
}

// go2rtcStreams 解析 go2rtc 的 /api/streams：{"cam1": {...}, "cam2": {...}}。
func go2rtcStreams(body []byte) []string {
	var document map[string]json.RawMessage
	if json.Unmarshal(body, &document) != nil {
		return nil
	}

	names := make([]string, 0, len(document))
	for name := range document {
		if name == "" {
			continue
		}

		names = append(names, name)
	}

	sort.Strings(names)

	if len(names) > maxStreams {
		names = names[:maxStreams]
	}

	return names
}

// mediaMTXStreams 解析 MediaMTX 的 /v3/paths/list：{"items": [{"name": "cam1"}]}。
func mediaMTXStreams(body []byte) []string {
	var document struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}

	if json.Unmarshal(body, &document) != nil {
		return nil
	}

	names := make([]string, 0, len(document.Items))
	for _, item := range document.Items {
		if item.Name == "" {
			continue
		}

		names = append(names, item.Name)
	}

	sort.Strings(names)

	if len(names) > maxStreams {
		names = names[:maxStreams]
	}

	return names
}

// newClient 构造只用于探测的 HTTP 客户端。
//
// 三个取舍：
//   - 不走环境代理：代理会把「局域网」请求带去远端，扫描结果会变成代理出口；
//   - 跳过证书校验并允许老 TLS：摄像头自签证书、TLS 1.0 固件都很常见；
//   - 关闭长连接：每个请求独立，避免保持连接把设备打挂（部分固件会挂死）。
func newClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   timeout,
			KeepAlive: -1,
		}).DialContext,
		TLSClientConfig: &tls.Config{
			// 目标是「把设备看清楚」，不是建立可信信道；厂设备几乎全是自签证书。
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS10,
		},
		DisableKeepAlives: true,
		MaxIdleConns:      0,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			// 面板常见 http → https 跳转；限制 3 跳，避免重定向环拖时间。
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}

			return nil
		},
	}
}

// fetch 执行一次 GET 并读取最多 limit 字节。
//
// 读流式响应（MJPEG）时超时或连接被对端关闭是预期行为：只要拿到了
// 响应头，就已经能判断内容类型，因此读取错误不向上抛。
func fetch(ctx context.Context, client *http.Client, target string, limit int) (*http.Response, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, err
	}

	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "*/*")

	response, err := client.Do(request)
	if err != nil {
		return nil, nil, err
	}

	defer func() { _ = response.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(response.Body, int64(limit)))

	return response, body, nil
}

// extractTitle 从 HTML 里取 <title>，失败时返回空串。
func extractTitle(body []byte) string {
	matches := titlePattern.FindSubmatch(body)
	if len(matches) < 2 {
		return ""
	}

	title := strings.TrimSpace(string(matches[1]))
	title = htmlTagsPattern.ReplaceAllString(title, " ")
	title = strings.Join(strings.Fields(title), " ")

	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}

	return title
}

var (
	titlePattern    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	htmlTagsPattern = regexp.MustCompile(`(?s)<[^>]*>`)
)

// mediaType 取出去掉参数的内容类型，小写化。
func mediaType(raw string) string {
	if raw == "" {
		return ""
	}

	parsed, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	}

	return strings.ToLower(parsed)
}

// authScheme 把 WWW-Authenticate 归一成 digest / basic / 空。
func authScheme(header string) string {
	lower := strings.ToLower(header)

	switch {
	case strings.Contains(lower, "digest"):
		return "digest"
	case strings.Contains(lower, "basic"):
		return "basic"
	}

	return ""
}

// authLabel 返回「，basic」形式的认证说明。
func authLabel(scheme string) string {
	if scheme == "" {
		return ""
	}

	return "，" + scheme
}

// matchApp 用 Server / 标题匹配具体应用。
func matchApp(server string, title string) string {
	haystack := strings.ToLower(server + " " + title)

	for _, pattern := range appPatterns {
		if strings.Contains(haystack, pattern.needle) {
			return pattern.app
		}
	}

	return ""
}

// genericTitleApp 在标题里出现通用摄像头词时给出保守标注。
func genericTitleApp(title string) string {
	lower := strings.ToLower(title)
	if lower == "" {
		return ""
	}

	for _, marker := range genericTitleMarkers {
		if strings.Contains(lower, marker) {
			return "摄像头面板（通用指纹）"
		}
	}

	return ""
}

// looksLikeJSON 判断响应体是否是合法 JSON。
func looksLikeJSON(body []byte) bool {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return false
	}

	return json.Valid([]byte(trimmed))
}

// looksLikeJPEG 检查 JPEG 魔数。
func looksLikeJPEG(body []byte) bool {
	return len(body) >= 3 && body[0] == 0xFF && body[1] == 0xD8 && body[2] == 0xFF
}

// looksLikePNG 检查 PNG 魔数。
func looksLikePNG(body []byte) bool {
	return len(body) >= 8 && string(body[:8]) == "\x89PNG\r\n\x1a\n"
}

// looksLikeTLSMismatch 判断响应是否是「明文 HTTP 打到了 HTTPS 端口」。
func looksLikeTLSMismatch(body []byte) bool {
	lower := strings.ToLower(string(body))

	return strings.Contains(lower, "http request to an https server") ||
		strings.Contains(lower, "plain http request was sent to https port")
}

// mergeStrings 追加去重后的字符串。
func mergeStrings(existing []string, extra []string) []string {
	for _, item := range extra {
		if item == "" {
			continue
		}

		duplicate := false
		for _, current := range existing {
			if current == item {
				duplicate = true
				break
			}
		}

		if !duplicate {
			existing = append(existing, item)
		}
	}

	return existing
}

// kindOrder 固定类型输出顺序，保证 JSON 与表格稳定。
var kindOrder = map[string]int{
	KindPanel:     0,
	KindONVIF:     1,
	KindMJPEG:     2,
	KindSnapshot:  3,
	KindTelemetry: 4,
	KindWebRTC:    5,
}

// sortKinds 按固定顺序排列类型。
func sortKinds(probe *Probe) {
	sort.SliceStable(probe.Kinds, func(left, right int) bool {
		return kindOrder[probe.Kinds[left]] < kindOrder[probe.Kinds[right]]
	})
}
