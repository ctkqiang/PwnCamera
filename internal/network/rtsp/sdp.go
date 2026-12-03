// sdp.go 实现纯 Go 的 RTSP SDP（RFC 4566）深度解析与隐藏音频轨检测。
//
// 为什么值得在纯 Go 里解析 SDP：
//   - 不依赖 ffmpeg / ffprobe，在 Termux、Windows 与精简容器里开箱即用；
//   - 单次 DESCRIBE 就能拿到视频编码（H.264/H.265/MJPEG）、分辨率、帧率与控制轨道；
//   - 能直接发现摄像头是否开启实时音频轨（PCMU/PCMA/AAC/G.726），在安全评估中
//     「未授权或默认开启麦克风录音」属于高影响隐私风险。
package rtsp

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"unicode"
)

// SDPTrack 描述 SDP 中的单条媒体轨道（视频 / 音频 / 元数据）。
type SDPTrack struct {
	Media      string `json:"media"`
	Protocol   string `json:"protocol,omitempty"`
	Payload    string `json:"payload,omitempty"`
	Codec      string `json:"codec,omitempty"`
	ClockRate  int    `json:"clock_rate,omitempty"`
	Channels   string `json:"channels,omitempty"`
	Resolution string `json:"resolution,omitempty"`
	Framerate  string `json:"framerate,omitempty"`
	Control    string `json:"control,omitempty"`
	Direction  string `json:"direction,omitempty"`
}

// SDPInfo 汇总一次 RTSP DESCRIBE 返回的 SDP 深度画像。
type SDPInfo struct {
	SessionName  string     `json:"session_name,omitempty"`
	SessionInfo  string     `json:"session_info,omitempty"`
	ContentBase  string     `json:"content_base,omitempty"`
	Tracks       []SDPTrack `json:"tracks"`
	HasVideo     bool       `json:"has_video"`
	HasAudio     bool       `json:"has_audio"`
	AudioWarning string     `json:"audio_warning,omitempty"`
}

// Inspect 执行 DESCRIBE（含 Basic/Digest 401 重试）并解析返回的 SDP 媒体轨道。
func Inspect(ctx context.Context, rawURL string, timeout time.Duration) (model.RtspProbeResult, SDPInfo) {
	result := model.RtspProbeResult{URL: rawURL}
	info := SDPInfo{Tracks: []SDPTrack{}}

	parts := ParseURL(rawURL)
	if parts.Host == "" {
		result.Error = "缺少 RTSP 主机"
		result.Reason = "目标非法"
		return result, info
	}

	response, err := Send(ctx, parts.Host, parts.Port, "DESCRIBE", rawURL, timeout, map[string]string{
		"Accept": "application/sdp",
	})
	if err != nil {
		result.Error = err.Error()
		result.Reason = "连接失败"
		return result, info
	}

	if response.StatusCode == 200 {
		result.StatusCode = 200
		result.Reason = response.Reason
		result.CredentialsValid = true
		result.PathValid = true
		result.StreamAvailable = true
		return result, ParseSDP(response.Body, response.Headers["content-base"])
	}

	if response.StatusCode != 401 {
		return interpretResponse(ctx, parts, rawURL, timeout, response), info
	}

	scheme, params := ParseWWWAuthenticate(response.Headers["www-authenticate"])
	result.StatusCode = 401
	result.Reason = response.Reason
	result.AuthScheme = scheme

	if parts.Username == "" && parts.Password == "" {
		return result, info
	}

	authorization := ""
	switch scheme {
	case "basic":
		authorization = BasicAuthorization(parts.Username, parts.Password)
	case "digest":
		authorization = DigestAuthorization(parts.Username, parts.Password, "DESCRIBE", rawURL, params)
	case "":
		result.Error = "缺少 WWW-Authenticate 挑战"
		return result, info
	default:
		result.Error = "不支持的认证方案: " + scheme
		return result, info
	}

	if authorization == "" {
		result.Error = "无法构造认证头"
		return result, info
	}

	authenticated, authErr := Send(ctx, parts.Host, parts.Port, "DESCRIBE", rawURL, timeout, map[string]string{
		"Accept":        "application/sdp",
		"Authorization": authorization,
	})
	if authErr != nil {
		result.Error = authErr.Error()
		result.Reason = "连接失败"
		return result, info
	}

	finalResult := interpretAuthenticated(parts, rawURL, scheme, authenticated)
	if finalResult.StreamAvailable {
		info = ParseSDP(authenticated.Body, authenticated.Headers["content-base"])
	}

	return finalResult, info
}

// ParseSDP 解析 RFC 4566 SDP 正文，提取视频/音频编码、分辨率、帧率与控制轨道。
func ParseSDP(raw string, contentBase string) SDPInfo {
	info := SDPInfo{
		ContentBase: sanitizeSDPField(contentBase, 128),
		Tracks:      make([]SDPTrack, 0, 2),
	}

	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	current := -1

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) < 2 || trimmed[1] != '=' {
			continue
		}

		key := trimmed[0]
		value := strings.TrimSpace(trimmed[2:])

		switch key {
		case 's':
			if current < 0 && value != "" && value != "-" {
				info.SessionName = sanitizeSDPField(value, 80)
			}

		case 'i':
			if current < 0 && value != "" {
				info.SessionInfo = sanitizeSDPField(value, 120)
			}

		case 'm':
			fields := strings.Fields(value)
			if len(fields) < 4 {
				continue
			}

			media := strings.ToLower(fields[0])
			protocol := sanitizeSDPField(fields[2], 32)
			payload := sanitizeSDPField(fields[3], 16)

			track := SDPTrack{
				Media:    media,
				Protocol: protocol,
				Payload:  payload,
			}

			// 先按 RFC 3551 静态负载号兜底编码（如 0=PCMU, 8=PCMA, 26=JPEG）。
			applyStaticPayloadType(&track, payload)

			info.Tracks = append(info.Tracks, track)
			current = len(info.Tracks) - 1

		case 'a':
			if current < 0 {
				continue
			}

			applyTrackAttribute(&info.Tracks[current], value)
		}
	}

	for _, track := range info.Tracks {
		switch track.Media {
		case "video":
			info.HasVideo = true
		case "audio":
			if !strings.EqualFold(track.Direction, "inactive") {
				info.HasAudio = true
			}
		}
	}

	if info.HasAudio {
		info.AudioWarning = "检测到活跃音频轨道（麦克风/环境音频可能随 RTSP 流一并暴露）"
	}

	return info
}

func applyStaticPayloadType(track *SDPTrack, payload string) {
	switch payload {
	case "0":
		track.Codec = "PCMU (G.711u)"
		track.ClockRate = 8000
		track.Channels = "1"
	case "8":
		track.Codec = "PCMA (G.711a)"
		track.ClockRate = 8000
		track.Channels = "1"
	case "14":
		track.Codec = "MPA"
		track.ClockRate = 90000
	case "26":
		track.Codec = "MJPEG"
		track.ClockRate = 90000
	}
}

func applyTrackAttribute(track *SDPTrack, attr string) {
	lower := strings.ToLower(attr)

	switch {
	case strings.HasPrefix(lower, "rtpmap:"):
		// 形如 rtpmap:96 H264/90000 或 rtpmap:97 MPEG4-GENERIC/16000/1
		body := strings.TrimSpace(attr[len("rtpmap:"):])
		parts := strings.Fields(body)
		if len(parts) < 2 {
			return
		}

		if track.Payload != "" && parts[0] != track.Payload && track.Codec != "" {
			return
		}

		codecParts := strings.Split(parts[1], "/")
		if len(codecParts) >= 1 && codecParts[0] != "" {
			track.Codec = sanitizeSDPField(strings.ToUpper(codecParts[0]), 32)
		}
		if len(codecParts) >= 2 {
			if rate, err := strconv.Atoi(codecParts[1]); err == nil && rate > 0 {
				track.ClockRate = rate
			}
		}
		if len(codecParts) >= 3 && codecParts[2] != "" {
			track.Channels = sanitizeSDPField(codecParts[2], 16)
		}

	case strings.HasPrefix(lower, "control:"):
		track.Control = sanitizeSDPField(strings.TrimSpace(attr[len("control:"):]), 96)

	case strings.HasPrefix(lower, "framerate:"):
		track.Framerate = sanitizeSDPField(strings.TrimSpace(attr[len("framerate:"):]), 16)

	case strings.HasPrefix(lower, "x-dimensions:"):
		// 形如 x-dimensions:1920,1080
		dims := strings.ReplaceAll(strings.TrimSpace(attr[len("x-dimensions:"):]), ",", "x")
		track.Resolution = sanitizeSDPField(dims, 32)

	case strings.HasPrefix(lower, "framesize:"):
		// 形如 framesize:96 1920-1080
		fields := strings.Fields(strings.TrimSpace(attr[len("framesize:"):]))
		if len(fields) >= 2 {
			track.Resolution = sanitizeSDPField(strings.ReplaceAll(fields[1], "-", "x"), 32)
		}

	case lower == "sendonly" || lower == "recvonly" || lower == "sendrecv" || lower == "inactive":
		track.Direction = lower
	}
}

// SanitizeURLForDisplay 脱敏 RTSP URL 里的明文口令。
func SanitizeURLForDisplay(raw string) string {
	at := strings.Index(raw, "@")
	scheme := strings.Index(raw, "://")
	if scheme >= 0 && at > scheme+3 {
		return raw[:scheme+3] + "***@" + raw[at+1:]
	}

	return raw
}

// sanitizeSDPField 清洗来自远端设备的不可信 SDP 文本（去除控制字符并限制长度），
// 防止设备返回恶意字段触发终端转义污染或 MCP 提示词注入。
//
// 除 ASCII 控制字符外，还去掉 Unicode 控制符与格式符（Cf）：
// 零宽字符、双向覆盖（U+202E）等可以伪装字段内容或隐藏指令，终端里看不出来。
func sanitizeSDPField(raw string, maxRunes int) string {
	var builder strings.Builder
	builder.Grow(len(raw))

	for _, char := range raw {
		if char == '\u2028' || char == '\u2029' || unicode.IsControl(char) || unicode.In(char, unicode.Cf) {
			builder.WriteByte(' ')
			continue
		}

		builder.WriteRune(char)
	}

	cleaned := strings.Join(strings.Fields(builder.String()), " ")
	runes := []rune(cleaned)
	if maxRunes > 0 && len(runes) > maxRunes {
		cleaned = string(runes[:maxRunes]) + "…"
	}

	return cleaned
}

// FormatSDPTrackSummary 生成单条轨道的可读中文摘要。
func FormatSDPTrackSummary(track SDPTrack) string {
	codec := track.Codec
	if codec == "" {
		codec = "未知编码"
	}

	extras := make([]string, 0, 3)
	if track.ClockRate > 0 {
		extras = append(extras, fmt.Sprintf("%dHz", track.ClockRate))
	}
	if track.Resolution != "" {
		extras = append(extras, track.Resolution)
	}
	if track.Framerate != "" {
		extras = append(extras, track.Framerate+"fps")
	}
	if track.Channels != "" {
		extras = append(extras, track.Channels+" 声道")
	}

	if len(extras) == 0 {
		return codec
	}

	return codec + " (" + strings.Join(extras, ", ") + ")"
}
