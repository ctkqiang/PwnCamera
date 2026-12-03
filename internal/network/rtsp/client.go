// Package rtsp 实现最小可用的 RTSP 客户端：只做到「发一条 DESCRIBE、
// 解析状态行与头部、按 Basic/Digest 挑战重发」这一步。
//
// 不引入第三方 RTSP 库：此处的需求是认证探测而不是媒体流转发，
// 标准库 net + crypto 足够，且能精确控制超时与取消。
package rtsp

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/common"
)

// Response 是一条 RTSP 应答的解析结果。头部键统一小写，
// 因为不同固件对 Header 名的大小写并不一致。
type Response struct {
	StatusCode int
	Reason     string
	Headers    map[string]string
	Body       string
}

// RTSPError 用于区分「协议层错误」与「网络层错误」，
// 上层据此决定要不要用 ffprobe 兜底重试。
type RTSPError struct {
	Message string
	Err     error
}

func (e *RTSPError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}

	return e.Message
}

func (e *RTSPError) Unwrap() error { return e.Err }

// BuildURL 拼装 rtsp:// URL。
//
// 特殊约定：用户名与口令都为空串时视为「匿名」，
// 不写 userinfo；只要有一项非空就都写进去，让
// rtsp://admin:@host 与 rtsp://admin:pass@host 都能表达。
// IPv6 字面量按 RFC 3986 加方括号，否则端口分隔符会与地址冒号混淆。
func BuildURL(host string, port int, path string, username string, password string) string {
	if port == 0 {
		port = 554
	}

	if path == "" {
		path = "/"
	}

	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	authorization := ""
	if username != "" || password != "" {
		authorization = username + ":" + password + "@"
	}

	return fmt.Sprintf("rtsp://%s%s:%d%s", authorization, common.BracketHost(host), port, path)
}

// URLParts 是 RTSP URL 的分解结果。
type URLParts struct {
	Host     string
	Port     int
	Path     string
	Username string
	Password string
}

// ParseURL 手工解析 rtsp:// URL。不用 net/url 的原因：url.Parse 会把
// 未转义的 @ 与 ? 当成结构符，而摄像头路径里 "?channel=1&subtype=0"
// 这类查询串必须原样保留在 path 中。
func ParseURL(raw string) URLParts {
	parts := URLParts{Port: 554, Path: "/"}

	remaining := raw
	if index := strings.Index(remaining, "://"); index >= 0 {
		remaining = remaining[index+3:]
	}

	// userinfo 取最后一个 @：口令里含 @ 是常见现场情况。
	if index := strings.LastIndex(remaining, "@"); index >= 0 {
		credentials := remaining[:index]
		remaining = remaining[index+1:]

		if colon := strings.Index(credentials, ":"); colon >= 0 {
			parts.Username = credentials[:colon]
			parts.Password = credentials[colon+1:]
		} else {
			parts.Username = credentials
		}
	}

	if index := strings.Index(remaining, "/"); index >= 0 {
		parts.Path = remaining[index:]
		remaining = remaining[:index]
	}

	// IPv6 字面量必须带方括号：不先识别方括号，地址里的冒号会被
	// 下面的 LastIndex(":") 当成端口分隔符，host 会被截成 "2001:db8"。
	if strings.HasPrefix(remaining, "[") {
		if close := strings.Index(remaining, "]"); close > 0 {
			parts.Host = remaining[1:close]
			rest := remaining[close+1:]

			if strings.HasPrefix(rest, ":") {
				if parsed, err := strconv.Atoi(rest[1:]); err == nil && parsed > 0 {
					parts.Port = parsed
				}
			}

			if parts.Path == "" {
				parts.Path = "/"
			}

			return parts
		}
	}

	if index := strings.LastIndex(remaining, ":"); index >= 0 {
		parts.Host = remaining[:index]
		if parsed, err := strconv.Atoi(remaining[index+1:]); err == nil && parsed > 0 {
			parts.Port = parsed
		}
	} else {
		parts.Host = remaining
	}

	if parts.Path == "" {
		parts.Path = "/"
	}

	return parts
}

// Port 从 URL 中取端口，缺省 554。
func Port(raw string) int {
	return ParseURL(raw).Port
}

// dial 建立 TCP 连接并把截止时间与 context 取消同时纳入考虑。
// context 负责「用户 CTRL-C 后立刻放弃」，deadline 负责「目标不说话」。
func dial(ctx context.Context, host string, port int, deadline time.Time) (net.Conn, error) {
	address := net.JoinHostPort(host, strconv.Itoa(port))

	dialer := &net.Dialer{
		// 单次拨号给 200ms，配合外层重试让取消请求能在一个轮询周期内生效。
		Timeout: 200 * time.Millisecond,
	}

	lastError := error(&RTSPError{Message: "RTSP 连接超时"})

	for {
		select {
		case <-ctx.Done():
			return nil, &RTSPError{Message: "RTSP 探测已取消", Err: ctx.Err()}
		default:
		}

		if time.Now().After(deadline) {
			return nil, lastError
		}

		connection, err := dialer.DialContext(ctx, "tcp", address)
		if err == nil {
			return connection, nil
		}

		lastError = err

		if errors.Is(err, context.Canceled) {
			return nil, &RTSPError{Message: "RTSP 探测已取消", Err: err}
		}

		// 连接被拒绝是确定性结果，重试没有意义，直接返回。
		var netError net.Error
		if errors.As(err, &netError) && !netError.Timeout() {
			return nil, err
		}

		select {
		case <-ctx.Done():
			return nil, &RTSPError{Message: "RTSP 探测已取消", Err: ctx.Err()}
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// readResponse 读取完整应答：先读到空行为止的头部，再按
// Content-Length 补 body。轮询读超时是为了让取消能插进阻塞读。
func readResponse(ctx context.Context, connection net.Conn, deadline time.Time) (*Response, error) {
	reader := bufio.NewReader(connection)

	statusLine, err := readLineWithDeadline(ctx, reader, connection, deadline)
	if err != nil {
		return nil, err
	}

	statusLine = strings.TrimRight(statusLine, "\r\n")
	fields := strings.Fields(statusLine)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "RTSP/") {
		return nil, &RTSPError{Message: "非法的 RTSP 状态行: " + statusLine}
	}

	statusCode, parseError := strconv.Atoi(fields[1])
	if parseError != nil {
		return nil, &RTSPError{Message: "非法的 RTSP 状态码: " + fields[1]}
	}

	response := &Response{
		StatusCode: statusCode,
		Reason:     strings.Join(fields[2:], " "),
		Headers:    make(map[string]string),
	}

	for {
		line, lineError := readLineWithDeadline(ctx, reader, connection, deadline)
		if lineError != nil {
			return nil, lineError
		}

		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}

		colon := strings.Index(line, ":")
		if colon < 0 {
			continue
		}

		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		response.Headers[key] = strings.TrimSpace(line[colon+1:])
	}

	contentLength := 0
	if raw, ok := response.Headers["content-length"]; ok {
		if parsed, parseError := strconv.Atoi(raw); parseError == nil && parsed > 0 {
			// 防止恶意或异常固件返回超大 Content-Length 拖垮内存（尤其在 Termux 手机端）。
			if parsed > 256<<10 {
				parsed = 256 << 10
			}
			contentLength = parsed
		}
	}

	if contentLength > 0 {
		body := make([]byte, 0, contentLength)
		buffer := make([]byte, contentLength)

		for len(body) < contentLength {
			_ = connection.SetReadDeadline(deadline)

			read, readError := reader.Read(buffer[:contentLength-len(body)])
			if read > 0 {
				body = append(body, buffer[:read]...)
			}

			if readError != nil {
				break
			}
		}

		response.Body = string(body)
	}

	return response, nil
}

// readLineWithDeadline 用短读超时轮询，把 context 取消与总 deadline
// 叠加到单次 ReadString 上。
func readLineWithDeadline(ctx context.Context, reader *bufio.Reader, connection net.Conn, deadline time.Time) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "", &RTSPError{Message: "RTSP 探测已取消", Err: ctx.Err()}
		default:
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			return "", &RTSPError{Message: "RTSP 读取超时"}
		}

		step := 200 * time.Millisecond
		if remaining < step {
			step = remaining
		}

		_ = connection.SetReadDeadline(time.Now().Add(step))

		line, err := reader.ReadString('\n')
		if err == nil {
			return line, nil
		}

		if errors.Is(err, io.EOF) && line != "" {
			return line, nil
		}

		var netError net.Error
		if errors.As(err, &netError) && netError.Timeout() {
			continue
		}

		if errors.Is(err, io.EOF) {
			return "", &RTSPError{Message: "RTSP 连接被对端关闭"}
		}

		return "", &RTSPError{Message: "RTSP 读取失败", Err: err}
	}
}

// buildRequest 组装一条 RTSP 请求。User-Agent 固定为工具名，
// 便于目标侧日志归因——这是攻击工具的常规礼仪，不是伪装。
func buildRequest(method string, url string, headers map[string]string) []byte {
	var builder strings.Builder

	builder.WriteString(method + " " + url + " RTSP/1.0\r\n")
	builder.WriteString("CSeq: 1\r\n")
	builder.WriteString("User-Agent: pwncamera\r\n")

	// map 遍历顺序随机，排序保证同一输入生成同一报文，便于比对与测试。
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sortStrings(keys)

	for _, key := range keys {
		builder.WriteString(key + ": " + headers[key] + "\r\n")
	}

	builder.WriteString("\r\n")

	return []byte(builder.String())
}

// Send 发送一条 RTSP 请求并返回应答。
func Send(ctx context.Context, host string, port int, method string, url string, timeout time.Duration, headers map[string]string) (*Response, error) {
	if waitErr := common.WaitGlobalRateLimit(ctx); waitErr != nil {
		return nil, &RTSPError{Message: "RTSP 探测已取消", Err: waitErr}
	}

	deadline := time.Now().Add(timeout)

	connection, err := dial(ctx, host, port, deadline)
	if err != nil {
		return nil, err
	}
	defer func() { _ = connection.Close() }()

	_ = connection.SetWriteDeadline(deadline)

	if _, err := connection.Write(buildRequest(method, url, headers)); err != nil {
		return nil, &RTSPError{Message: "RTSP 请求写入失败", Err: err}
	}

	return readResponse(ctx, connection, deadline)
}

// hashMD5 返回小写十六进制 MD5，Digest 计算复用。
func hashMD5(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

// BasicAuthorization 构造 Basic 认证头。
func BasicAuthorization(username string, password string) string {
	token := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	return "Basic " + token
}

// DigestResponse 计算 Digest 认证的 response 摘要，返回小写十六进制。
//
// 参与计算的字段全部来自挑战与请求本身：realm/nonce/algorithm/qop 来自
// WWW-Authenticate，nc/cnonce 在 qop=auth 时必须由调用方给出——在线构造
// 时自己生成，离线破解时取自抓到的 Authorization 头（缺了就算不出）。
// 不支持的算法或 qop 返回空串，调用方据此放弃该组合。
//
// 导出给 `crack digest` 复用：在线认证与离线破解必须共用同一份哈希
// 逻辑，两边各写一遍迟早会算出不同的结果。
func DigestResponse(username string, password string, method string, uri string, params map[string]string) string {
	realm, hasRealm := params["realm"]
	nonce, hasNonce := params["nonce"]
	if !hasRealm || !hasNonce {
		return ""
	}

	algorithm := strings.ToUpper(params["algorithm"])
	if algorithm != "" && algorithm != "MD5" {
		return ""
	}

	ha1 := hashMD5(username + ":" + realm + ":" + password)
	ha2 := hashMD5(method + ":" + uri)

	qop := params["qop"]
	if qop == "" {
		return hashMD5(ha1 + ":" + nonce + ":" + ha2)
	}

	qopToken := strings.TrimSpace(strings.Split(qop, ",")[0])
	if qopToken != "auth" {
		return ""
	}

	nc := params["nc"]
	cnonce := params["cnonce"]
	if nc == "" || cnonce == "" {
		return ""
	}

	return hashMD5(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":" + qopToken + ":" + ha2)
}

// DigestAuthorization 构造 Digest 认证头。仅支持 MD5 与 qop=auth：
// 摄像头固件几乎不实现 SHA-256/ auth-int，为不存在的场景写代码只会
// 增加出错面。不支持的挑战返回空串，上层据此放弃该组合。
func DigestAuthorization(username string, password string, method string, uri string, params map[string]string) string {
	realm, hasRealm := params["realm"]
	nonce, hasNonce := params["nonce"]
	if !hasRealm || !hasNonce {
		return ""
	}

	algorithm := strings.ToUpper(params["algorithm"])
	if algorithm != "" && algorithm != "MD5" {
		return ""
	}

	parts := []string{
		`username="` + username + `"`,
		`realm="` + realm + `"`,
		`nonce="` + nonce + `"`,
		`uri="` + uri + `"`,
		`algorithm="MD5"`,
	}

	// 计算用的参数副本：qop/nc/cnonce 是本次请求新生成的，不能回写到
	// 调用方的挑战参数里——同一个挑战会被多对凭据复用。
	compute := make(map[string]string, len(params)+3)
	for key, value := range params {
		compute[key] = value
	}

	qop := params["qop"]
	if qop != "" {
		qopToken := strings.TrimSpace(strings.Split(qop, ",")[0])
		if qopToken != "auth" {
			return ""
		}

		nonceBytes := make([]byte, 16)
		if _, err := rand.Read(nonceBytes); err != nil {
			return ""
		}

		cnonce := hex.EncodeToString(nonceBytes)[:16]
		count := "00000001"

		compute["qop"] = qopToken
		compute["nc"] = count
		compute["cnonce"] = cnonce

		response := DigestResponse(username, password, method, uri, compute)
		if response == "" {
			return ""
		}

		parts = append(parts,
			`response="`+response+`"`,
			`qop="`+qopToken+`"`,
			"nc="+count,
			`cnonce="`+cnonce+`"`,
		)
	} else {
		response := DigestResponse(username, password, method, uri, compute)
		if response == "" {
			return ""
		}

		parts = append(parts, `response="`+response+`"`)
	}

	if opaque, ok := params["opaque"]; ok && opaque != "" {
		parts = append(parts, `opaque="`+opaque+`"`)
	}

	return "Digest " + strings.Join(parts, ", ")
}

// ParseWWWAuthenticate 解析 WWW-Authenticate 头，返回认证方案与参数。
// 参数值可能带引号也可能裸写，两种都要吃下。
func ParseWWWAuthenticate(header string) (string, map[string]string) {
	params := make(map[string]string)

	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return "", params
	}

	scheme := ""
	if space := strings.Index(trimmed, " "); space >= 0 {
		scheme = strings.ToLower(trimmed[:space])
		trimmed = trimmed[space+1:]
	} else {
		scheme = strings.ToLower(trimmed)
		trimmed = ""
	}

	// 逐字符扫描 key=value 对，引号内的逗号不作分隔符——
	// realm="a,b" 这种取值在部分固件上真实存在。
	index := 0
	for index < len(trimmed) {
		for index < len(trimmed) && (trimmed[index] == ',' || trimmed[index] == ' ' || trimmed[index] == '\t') {
			index++
		}

		keyStart := index
		for index < len(trimmed) && trimmed[index] != '=' && trimmed[index] != ',' {
			index++
		}

		if index >= len(trimmed) || trimmed[index] != '=' {
			break
		}

		key := strings.ToLower(strings.TrimSpace(trimmed[keyStart:index]))
		index++

		value := ""
		if index < len(trimmed) && trimmed[index] == '"' {
			index++
			valueStart := index
			for index < len(trimmed) && trimmed[index] != '"' {
				index++
			}
			value = trimmed[valueStart:index]
			if index < len(trimmed) {
				index++
			}
		} else {
			valueStart := index
			for index < len(trimmed) && trimmed[index] != ',' {
				index++
			}
			value = strings.TrimSpace(trimmed[valueStart:index])
		}

		if key != "" {
			params[key] = value
		}
	}

	return scheme, params
}

// sortStrings 是 sort.Strings 的本地包装，避免在此文件引入 sort 依赖符号
// 与表格排序混淆（语义仍是最小字典序）。
func sortStrings(values []string) {
	for index := 1; index < len(values); index++ {
		for inner := index; inner > 0 && values[inner] < values[inner-1]; inner-- {
			values[inner], values[inner-1] = values[inner-1], values[inner]
		}
	}
}
