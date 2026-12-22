package pubcam

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// defaultUserAgent 是对外访问公开开放数据 API 的标识（含 Digitraffic 推荐格式）。
const defaultUserAgent = "PwnCamera/1.0 (+https://github.com/ctkqiang/PwnCamera)"

// Fetch 从指定公开数据源拉取并归一化摄像头列表，同时应用过滤与条数限制。
func Fetch(ctx context.Context, opts FetchOptions) (*FetchResult, error) {
	info, ok := LookupProvider(opts.Provider)
	if !ok {
		return nil, fmt.Errorf("未知的公开数据源 %q（可用：%s）", opts.Provider, strings.Join(ProviderIDs(), ", "))
	}

	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if strings.TrimSpace(opts.UserAgent) == "" {
		opts.UserAgent = defaultUserAgent
	}

	started := time.Now()
	client := &http.Client{Timeout: opts.Timeout}

	var (
		cameras  []Camera
		format   string
		bboxUsed string
		warnings []string
		err      error
	)

	switch info.ID {
	case ProviderSingapore:
		cameras, format, warnings, err = fetchSingapore(ctx, client, info, opts)
	case ProviderHongKong:
		cameras, format, warnings, err = fetchHongKong(ctx, client, info, opts)
	case ProviderFinland:
		cameras, format, warnings, err = fetchFinland(ctx, client, info, opts)
	case ProviderUK:
		cameras, format, warnings, err = fetchUK(ctx, client, info, opts)
	case ProviderOSM:
		cameras, format, bboxUsed, warnings, err = fetchOSM(ctx, client, info, opts)
	default:
		return nil, fmt.Errorf("数据源 %q 尚未实现", info.ID)
	}

	if err != nil {
		return nil, err
	}

	total := len(cameras)
	filtered := FilterCameras(cameras, opts)

	liveImg := 0
	liveVid := 0
	for _, cam := range filtered {
		if cam.SnapshotURL != "" {
			liveImg++
		}
		if cam.VideoURL != "" {
			liveVid++
		}
	}

	return &FetchResult{
		Provider:      info,
		Cameras:       filtered,
		TotalCount:    total,
		FilteredCount: len(filtered),
		LiveImageCnt:  liveImg,
		LiveVideoCnt:  liveVid,
		FetchedAt:     time.Now().UTC(),
		ElapsedMillis: time.Since(started).Milliseconds(),
		Format:        format,
		BBox:          bboxUsed,
		Warnings:      warnings,
	}, nil
}

// FilterCameras 按关键词、可用性、视频流与条数上限过滤摄像头列表。
func FilterCameras(cameras []Camera, opts FetchOptions) []Camera {
	needle := strings.ToLower(strings.TrimSpace(opts.Query))
	out := make([]Camera, 0, len(cameras))

	for _, cam := range cameras {
		if opts.AvailableOnly && !cam.Available {
			continue
		}
		if opts.HasVideoOnly && strings.TrimSpace(cam.VideoURL) == "" {
			continue
		}
		if needle != "" && !cameraMatches(cam, needle) {
			continue
		}

		out = append(out, cam)
		if opts.Limit > 0 && len(out) >= opts.Limit {
			break
		}
	}

	return out
}

func cameraMatches(cam Camera, needle string) bool {
	fields := []string{
		cam.ID,
		cam.Name,
		cam.District,
		cam.Road,
		cam.Direction,
		cam.Region,
		cam.Provider,
		cam.Category,
	}

	for _, field := range fields {
		if field != "" && strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}

	for k, v := range cam.Tags {
		if strings.Contains(strings.ToLower(k), needle) || strings.Contains(strings.ToLower(v), needle) {
			return true
		}
	}

	return false
}

// FindCameraByID 在结果列表中按精确 ID（大小写不敏感）查找摄像头。
func FindCameraByID(cameras []Camera, id string) (Camera, bool) {
	needle := strings.ToLower(strings.TrimSpace(id))
	if needle == "" {
		return Camera{}, false
	}

	for _, cam := range cameras {
		if strings.ToLower(strings.TrimSpace(cam.ID)) == needle {
			return cam, true
		}
	}

	return Camera{}, false
}

// DownloadSnapshot 从摄像头的 SnapshotURL 下载静态 JPEG/PNG 快照。
func DownloadSnapshot(ctx context.Context, cam Camera, timeout time.Duration) (*Snapshot, error) {
	target := strings.TrimSpace(cam.SnapshotURL)
	if target == "" {
		return nil, errors.New("该摄像头没有可用的快照 URL（可能为纯元数据点位）")
	}

	if err := validateHTTPURL(target); err != nil {
		return nil, err
	}

	if timeout <= 0 {
		timeout = DefaultSnapshotTimeout
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "image/jpeg,image/png,image/*;q=0.9,*/*;q=0.1")
	if cam.ProviderID == ProviderFinland || strings.Contains(strings.ToLower(target), "digitraffic.fi") {
		req.Header.Set("Digitraffic-User", defaultUserAgent)
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载快照失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("快照端点返回 HTTP %d", resp.StatusCode)
	}

	body, err := readBounded(resp.Body, MaxSnapshotBytes)
	if err != nil {
		return nil, fmt.Errorf("读取快照响应失败: %w", err)
	}

	if len(body) == 0 {
		return nil, errors.New("快照响应为空")
	}

	ext, contentType, ok := detectImageType(body, resp.Header.Get("Content-Type"))
	if !ok {
		return nil, fmt.Errorf("响应内容不是有效图片（Content-Type: %s）", resp.Header.Get("Content-Type"))
	}

	return &Snapshot{
		CameraID:    cam.ID,
		ProviderID:  cam.ProviderID,
		URL:         target,
		ContentType: contentType,
		Extension:   ext,
		Data:        body,
		FetchedAt:   time.Now().UTC(),
	}, nil
}

// httpGet 执行带上下文、gzip 解压与响应体上限保护的 GET 请求。
func httpGet(ctx context.Context, client *http.Client, endpoint string, headers map[string]string) ([]byte, string, error) {
	if err := validateHTTPURL(endpoint); err != nil {
		return nil, "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}

	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept-Encoding", "gzip")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	return consumeHTTPResponse(resp)
}

// httpPostForm 执行带上下文、gzip 解压与响应体上限保护的表单 POST 请求（Overpass 使用）。
func httpPostForm(ctx context.Context, client *http.Client, endpoint string, form url.Values, headers map[string]string) ([]byte, string, error) {
	if err := validateHTTPURL(endpoint); err != nil {
		return nil, "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, "", err
	}

	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept-Encoding", "gzip")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	return consumeHTTPResponse(resp)
}

func consumeHTTPResponse(resp *http.Response) ([]byte, string, error) {
	var reader io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, "", fmt.Errorf("解压 gzip 响应失败: %w", err)
		}
		defer gz.Close()
		reader = gz
	}

	body, err := readBounded(reader, MaxFeedBodyBytes)
	if err != nil {
		return nil, "", err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 180 {
			snippet = snippet[:180] + "..."
		}
		if snippet != "" {
			return nil, resp.Header.Get("Content-Type"), fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet)
		}
		return nil, resp.Header.Get("Content-Type"), fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	return body, resp.Header.Get("Content-Type"), nil
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	limited := io.LimitReader(r, limit+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("响应体超过上限 %d bytes", limit)
	}

	return data, nil
}

func validateHTTPURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("无效 URL %q: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("仅允许 http/https URL，收到 %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return fmt.Errorf("URL 缺少主机名: %q", raw)
	}

	return nil
}

func detectImageType(data []byte, headerCT string) (ext string, contentType string, ok bool) {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "jpg", "image/jpeg", true
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "png", "image/png", true
	case len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))):
		return "gif", "image/gif", true
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "webp", "image/webp", true
	}

	lower := strings.ToLower(strings.TrimSpace(headerCT))
	switch {
	case strings.Contains(lower, "image/jpeg"), strings.Contains(lower, "image/jpg"):
		return "jpg", "image/jpeg", true
	case strings.Contains(lower, "image/png"):
		return "png", "image/png", true
	default:
		return "", lower, false
	}
}

func resolveAPIKey(explicit string, envNames ...string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	for _, name := range envNames {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}

	return ""
}
