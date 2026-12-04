// grab.go 从已发现的 HTTP(S) 媒体端点抓取一帧画面。
//
// 为什么需要它：手机端 IP Webcam、ESP32 摄像头、MJPEG 面板并不提供
// ONVIF/RTSP，`hunt` 只能给出媒体 URL。用户真正想确认的是「这条流有没有
// 画面」——直接把第一帧落盘，比只打印 URL 更接近现场需求。
//
// 安全边界：只发一次 GET，不提交凭据、不修改设备；读取上限与超时都
// 有硬限制，避免被恶意/异常的无限流拖死。
package httpcam

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// GrabMaxBytes 是单帧读取上限。4K JPEG 通常 < 2 MiB，8 MiB 足够覆盖
	// 绝大多数设备，又不会让一个异常端点把内存吃满。
	GrabMaxBytes = 8 << 20
	// grabDefaultTimeout 是整次抓取（含读取流）的超时。
	grabDefaultTimeout = 6 * time.Second
	// grabMaxParts 是 MJPEG 多部分流里最多尝试的分片数。
	grabMaxParts = 8
)

// GrabResult 是一帧抓取结果。
type GrabResult struct {
	Data        []byte
	Extension   string // jpg / png
	ContentType string
}

// GrabFrame 从 HTTP(S) 端点抓取一帧 JPEG/PNG。
//
// 支持三种常见形态：
//   - Content-Type: image/jpeg / image/png 的单帧抓拍端点；
//   - multipart/x-mixed-replace 的 MJPEG 流（读取第一个图片分片）；
//   - 内容类型标错、但正文里能找到 JPEG/PNG 魔数的设备。
func GrabFrame(ctx context.Context, endpoint string, timeout time.Duration) (*GrabResult, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("媒体地址无效: %s", endpoint)
	}

	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("只支持 http/https 媒体地址，收到 %s", parsed.Scheme)
	}

	if timeout <= 0 {
		timeout = grabDefaultTimeout
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("构造抓帧请求失败: %w", err)
	}

	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "image/jpeg, image/png, multipart/x-mixed-replace")

	response, err := newClient(timeout).Do(request)
	if err != nil {
		return nil, fmt.Errorf("抓帧请求失败: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("抓帧请求返回 HTTP %d", response.StatusCode)
	}

	contentType := strings.TrimSpace(response.Header.Get("Content-Type"))
	mediaType, parameters, _ := mime.ParseMediaType(contentType)

	// MJPEG：按 multipart 分片读取第一帧；没有 boundary 时退回魔数扫描。
	if strings.HasPrefix(mediaType, "multipart/") && parameters["boundary"] != "" {
		reader := multipart.NewReader(io.LimitReader(response.Body, GrabMaxBytes), parameters["boundary"])

		for partIndex := 0; partIndex < grabMaxParts; partIndex++ {
			part, partErr := reader.NextPart()
			if partErr != nil {
				break
			}

			data, readErr := readLimited(part, GrabMaxBytes)
			_ = part.Close()

			if readErr != nil {
				continue
			}

			if result := imageResult(data, contentType); result != nil {
				return result, nil
			}
		}

		return nil, errors.New("MJPEG 流里没有读到图片帧")
	}

	data, err := readLimited(response.Body, GrabMaxBytes)
	if err != nil {
		return nil, fmt.Errorf("读取媒体响应失败: %w", err)
	}

	if result := imageResult(data, contentType); result != nil {
		return result, nil
	}

	return nil, fmt.Errorf("端点没有返回可识别的 JPEG/PNG（Content-Type: %s）", fallbackContentType(contentType))
}

// imageResult 在字节里定位 JPEG/PNG 帧；定位失败返回 nil。
func imageResult(data []byte, contentType string) *GrabResult {
	if frame := extractJPEG(data); frame != nil {
		return &GrabResult{Data: frame, Extension: "jpg", ContentType: contentType}
	}

	if frame := extractPNG(data); frame != nil {
		return &GrabResult{Data: frame, Extension: "png", ContentType: contentType}
	}

	// Content-Type 声称是图片但帧不完整时，返回 nil 让调用方报错；
	// 不能把半截 JPEG 当成功保存。
	return nil
}

// extractJPEG 截取从 SOI（FF D8 FF）到 EOI（FF D9）的完整 JPEG。
func extractJPEG(data []byte) []byte {
	start := bytes.Index(data, []byte{0xFF, 0xD8, 0xFF})
	if start < 0 {
		return nil
	}

	// 只取第一帧：误标 Content-Type 的 MJPEG 正文里通常有多个 JPEG，
	// 用 LastIndex 会把多帧拼成一个损坏文件。
	offset := bytes.Index(data[start+2:], []byte{0xFF, 0xD9})
	if offset < 0 {
		return nil
	}

	end := start + 2 + offset

	return data[start : end+2]
}

// extractPNG 返回以 PNG 签名开头且含 IEND 的完整 PNG。
func extractPNG(data []byte) []byte {
	signature := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}
	start := bytes.Index(data, signature)
	if start < 0 {
		return nil
	}

	offset := bytes.Index(data[start:], []byte("IEND"))
	if offset < 0 {
		return nil
	}

	// IEND 数据块 = 4 字节长度 + "IEND" + 4 字节 CRC。
	end := start + offset + 8
	if end > len(data) {
		return nil
	}

	return data[start:end]
}

// readLimited 读取最多 limit 字节；超过上限时报错而不是静默截断。
func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}

	if int64(len(data)) > limit {
		return nil, fmt.Errorf("响应超过 %d 字节上限", limit)
	}

	return data, nil
}

// fallbackContentType 在 Content-Type 为空时给出可读占位。
func fallbackContentType(value string) string {
	if strings.TrimSpace(value) == "" {
		return "空"
	}

	return value
}
