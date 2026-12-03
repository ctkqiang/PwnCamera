// probe.go 把一次 RTSP 探测的结论翻译成四个布尔位（凭据对不对、
// 路径存不存在、流能不能播），供爆破循环与单次交互共用。
package rtsp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
)

// Probe 对一条 RTSP URL 做 DESCRIBE 探测，并在收到 401 时按
// Basic/Digest 挑战带凭据重试一次。
//
// 用 DESCRIBE 而不是 OPTIONS：OPTIONS 在多数固件上不需要认证，
// 无法区分口令对错；DESCRIBE 的 200/401 才能给出认证结论。
func Probe(ctx context.Context, rawURL string, timeout time.Duration) model.RtspProbeResult {
	result := model.RtspProbeResult{URL: rawURL}

	parts := ParseURL(rawURL)
	if parts.Host == "" {
		result.Error = "缺少 RTSP 主机"
		result.Reason = "目标非法"
		return result
	}

	response, err := Send(ctx, parts.Host, parts.Port, "DESCRIBE", rawURL, timeout, map[string]string{
		"Accept": "application/sdp",
	})
	if err != nil {
		result.Error = err.Error()
		result.Reason = "连接失败"
		return result
	}

	return interpretResponse(ctx, parts, rawURL, timeout, response)
}

// interpretResponse 是状态码到语义的映射表。把它独立成函数，
// 是为了让「认证通过但路径不存在」（404/454）这类中间态只写一次。
func interpretResponse(ctx context.Context, parts URLParts, rawURL string, timeout time.Duration, response *Response) model.RtspProbeResult {
	result := model.RtspProbeResult{
		URL:        rawURL,
		StatusCode: response.StatusCode,
		Reason:     response.Reason,
	}

	switch response.StatusCode {
	case 200:
		result.CredentialsValid = true
		result.PathValid = true
		result.StreamAvailable = true
		return result

	case 403:
		// 403 多数固件表示「凭据已通过但该路径无权限」：凭据算有效、
		// 路径不可播。不发第二次认证——重发不会改变授权结论。
		result.CredentialsValid = true
		result.PathValid = false
		return result

	case 401:
		scheme, params := ParseWWWAuthenticate(response.Headers["www-authenticate"])
		result.AuthScheme = scheme

		if parts.Username == "" && parts.Password == "" {
			return result
		}

		authorization := ""
		switch scheme {
		case "basic":
			authorization = BasicAuthorization(parts.Username, parts.Password)
		case "digest":
			authorization = DigestAuthorization(parts.Username, parts.Password, "DESCRIBE", rawURL, params)
		case "":
			result.Error = "缺少 WWW-Authenticate 挑战"
			return result
		default:
			result.Error = "不支持的认证方案: " + scheme
			return result
		}

		if authorization == "" {
			result.Error = "无法构造认证头"
			return result
		}

		authenticated, authError := Send(ctx, parts.Host, parts.Port, "DESCRIBE", rawURL, timeout, map[string]string{
			"Accept":        "application/sdp",
			"Authorization": authorization,
		})
		if authError != nil {
			result.Error = authError.Error()
			result.Reason = "连接失败"
			return result
		}

		return interpretAuthenticated(parts, rawURL, scheme, authenticated)

	default:
		// 其余状态码（404/454 会话不存在、500、503）都说明「连得上但不通」。
		result.CredentialsValid = true
		result.PathValid = response.StatusCode != 404 && response.StatusCode != 454
		return result
	}
}

// interpretAuthenticated 处理带凭据重发后的结果。
func interpretAuthenticated(parts URLParts, rawURL string, scheme string, response *Response) model.RtspProbeResult {
	result := model.RtspProbeResult{
		URL:        rawURL,
		StatusCode: response.StatusCode,
		Reason:     response.Reason,
		AuthScheme: scheme,
	}

	switch response.StatusCode {
	case 200:
		result.CredentialsValid = true
		result.PathValid = true
		result.StreamAvailable = true

	case 404, 454:
		// 关键区分：路径错不等于口令错。继续用这对凭据换路径
		// 才有意义，直接判死会漏掉「口令对、路径不对」的目标。
		result.CredentialsValid = true
		result.PathValid = false

	default:
		result.CredentialsValid = false
		result.PathValid = false
	}

	return result
}

// ProbeWithFFprobe 用 ffprobe 做兼容性兜底。部分固件的 RTSP 应答
// 不符合规范（缺 CSeq、状态行残缺），socket 解析会失败但仍可解码。
func ProbeWithFFprobe(ctx context.Context, rawURL string, protocol string, timeout time.Duration) model.RtspProbeResult {
	result := model.RtspProbeResult{URL: rawURL}

	if protocol == "" {
		protocol = "tcp"
	}

	commandContext, cancel := context.WithTimeout(ctx, timeout+time.Second)
	defer cancel()

	command := exec.CommandContext(commandContext, "ffprobe",
		"-v", "error",
		"-rtsp_transport", protocol,
		"-timeout", strconv.Itoa(int(timeout.Microseconds())),
		"-i", rawURL,
		"-show_entries", "stream=index",
	)

	output, err := command.CombinedOutput()
	stderr := strings.ToLower(string(output))

	if commandContext.Err() != nil {
		result.Error = "ffprobe 超时"
		result.Reason = "ffprobe 超时"
		return result
	}

	if err == nil {
		result.StatusCode = 200
		result.Reason = "OK"
		result.CredentialsValid = true
		result.PathValid = true
		result.StreamAvailable = true
		return result
	}

	switch {
	case strings.Contains(stderr, "401") && strings.Contains(stderr, "unauthorized"):
		result.StatusCode = 401
		result.Reason = "Unauthorized"

	case strings.Contains(stderr, "404"), strings.Contains(stderr, "454"), strings.Contains(stderr, "not found"):
		result.Reason = "路径不存在"
		result.CredentialsValid = true
		if strings.Contains(stderr, "404") {
			result.StatusCode = 404
		} else if strings.Contains(stderr, "454") {
			result.StatusCode = 454
		}

	default:
		result.Reason = "ffprobe 兜底失败"
		result.CredentialsValid = true
		result.Error = strings.TrimSpace(stderr)
	}

	return result
}

// IsPort 判断端口是否回应 RTSP。只读 8 字节状态前缀（"RTSP/1.0"），
// 不解析完整应答：端口发现阶段每多读一个字节都会乘以端口总数。
func IsPort(ctx context.Context, host string, port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)

	connection, err := dial(ctx, host, port, deadline)
	if err != nil {
		return false
	}
	defer func() { _ = connection.Close() }()

	request := fmt.Sprintf("OPTIONS rtsp://%s:%d/ RTSP/1.0\r\nCSeq: 1\r\n\r\n", common.BracketHost(host), port)

	_ = connection.SetWriteDeadline(deadline)

	if _, err := connection.Write([]byte(request)); err != nil {
		return false
	}

	prefix := make([]byte, 0, 8)
	buffer := make([]byte, 8)

	for len(prefix) < 8 {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}

		_ = connection.SetReadDeadline(time.Now().Add(remaining))

		read, readError := connection.Read(buffer[:8-len(prefix)])
		if read > 0 {
			prefix = append(prefix, buffer[:read]...)
		}

		if readError != nil {
			return false
		}
	}

	value := string(prefix)
	return value == "RTSP/1.0" || value == "RTSP/2.0"
}

// DetectBanner 发 OPTIONS 并取 Server 头。横幅是厂商识别的主线索，
// 例如 "Hikvision" / "TP-LINK IP Camera" / "Dahua Rtsp Server"。
func DetectBanner(ctx context.Context, host string, port int, timeout time.Duration) (string, error) {
	response, err := Send(ctx, host, port, "OPTIONS", fmt.Sprintf("rtsp://%s:%d/", common.BracketHost(host), port), timeout, nil)
	if err != nil {
		return "", err
	}

	server, ok := response.Headers["server"]
	if !ok {
		return "", nil
	}

	return strings.TrimSpace(server), nil
}

// CredentialsValid 是一个更宽松的判定：非 401 即认为凭据可用。
// 供老式固件使用（不返回标准 401，而是 500/454）。
func CredentialsValid(ctx context.Context, rawURL string, timeout time.Duration, retries int, retryDelay time.Duration) bool {
	for attempt := 0; attempt <= retries; attempt++ {
		result := Probe(ctx, rawURL, timeout)

		if result.StreamAvailable {
			return true
		}

		if result.StatusCode == 401 {
			return false
		}

		if result.CredentialsValid && !result.PathValid {
			return true
		}

		if result.Error == "" {
			return false
		}

		if attempt < retries {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(retryDelay):
			}
		}
	}

	return false
}

// ErrCancelled 是上下文取消的语义化封装，供上层 errors.Is 判断。
var ErrCancelled = errors.New("RTSP 探测已取消")
