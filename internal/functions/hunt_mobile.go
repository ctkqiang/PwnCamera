// hunt_mobile.go 处理「手机作为摄像头」的两类后续动作：
//
//   - 抓帧：对 hunt 发现的 HTTP(S) MJPEG / 抓拍端点各取一帧落盘，
//     用来确认手机端 IP Webcam / Iriun / Camo 等应用真的在出画面；
//   - 预览：把第一条可播放的 HTTP 媒体流交给 ffplay 打开实时画面。
//
// 另外提供手机摄像头结果的汇总展示。注意：这些动作都只针对「应用已经
// 在网络上供流」的设备，不会远程打开手机摄像头，也不会绕过系统权限。
package functions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const (
	// huntGrabLimit 是一次 hunt 最多抓取的服务数：商场 500 台摄像头
	// 不该因为 --grab 变成 500 次媒体下载。
	huntGrabLimit = 32
	// huntGrabTimeout 是单次抓帧的整次请求超时（含读取 MJPEG 首帧）。
	huntGrabTimeout = 5 * time.Second
)

// mobileCameraMarkers 是「手机摄像头应用」的特征词。只匹配具体应用名，
// 不用泛化的 camera / webcam，避免把普通摄像头面板误标成手机端。
var mobileCameraMarkers = []string{
	"ip webcam",
	"droidcam",
	"iriun",
	"epoccam",
	"reincubate",
	"camo studio",
	"camerafi",
	"usb camera",
	"android 摄像头",
	"手机摄像头",
}

// isPhoneCameraService 判断一条结果是否来自手机端摄像头应用。
func isPhoneCameraService(service huntService) bool {
	if containsKind(service.Kinds, "droidcam") {
		return true
	}

	haystack := strings.ToLower(strings.Join([]string{
		service.App,
		service.Title,
		service.Server,
		strings.Join(service.Kinds, " "),
	}, " "))

	for _, marker := range mobileCameraMarkers {
		if strings.Contains(haystack, marker) {
			return true
		}
	}

	return false
}

// huntPhoneServices 过滤出手机端摄像头结果。
func huntPhoneServices(services []huntService) []huntService {
	phones := make([]huntService, 0, len(services))

	for _, service := range services {
		if isPhoneCameraService(service) {
			phones = append(phones, service)
		}
	}

	return phones
}

// serviceMediaURL 返回一条结果里第一个可抓取/可播放的 HTTP(S) 地址。
func serviceMediaURL(service huntService) string {
	for _, media := range service.Media {
		if strings.HasPrefix(media, "http://") || strings.HasPrefix(media, "https://") {
			return media
		}
	}

	return ""
}

// firstHuntPlayableURL 选出实时预览地址：优先手机摄像头，其次任意
// HTTP 媒体流。candidate 为空表示没有可播放的流。
func firstHuntPlayableURL(services []huntService) string {
	// 第一轮只找手机端媒体，保证 --play 不会先打开普通摄像头。
	for _, service := range huntPhoneServices(services) {
		if url := serviceMediaURL(service); url != "" {
			return url
		}
	}

	for _, service := range services {
		if url := serviceMediaURL(service); url != "" {
			return url
		}
	}

	return ""
}

// httpMediaURLs 收集一条结果里的 HTTP(S) 媒体地址（去重、限量）。
func httpMediaURLs(service huntService) []string {
	urls := make([]string, 0, len(service.Media))
	seen := make(map[string]bool, len(service.Media))

	for _, media := range service.Media {
		if !strings.HasPrefix(media, "http://") && !strings.HasPrefix(media, "https://") {
			continue
		}

		if seen[media] {
			continue
		}

		seen[media] = true
		urls = append(urls, media)

		if len(urls) >= 4 {
			break
		}
	}

	return urls
}

// grabHuntMedia 对发现的服务抓取首帧并写入目录，返回带 Snapshot 路径的结果。
func grabHuntMedia(ctx context.Context, services []huntService, options huntOptions) []huntService {
	if !options.Grab {
		return services
	}

	results := append([]huntService(nil), services...)

	directory := strings.TrimSpace(options.GrabDir)
	if directory == "" {
		directory = storage.Runtime().Snapshots
	}

	if err := os.MkdirAll(directory, 0o750); err != nil {
		if !options.JSON {
			utilities.Warn("抓帧目录创建失败: %v", err)
		}

		return results
	}

	if !options.JSON {
		utilities.Info("抓取媒体首帧（最多 %d 个服务，目录 %s）", huntGrabLimit, directory)
	}

	grabbed := 0
	failed := 0

	for index := range results {
		if ctx.Err() != nil {
			break
		}

		if grabbed >= huntGrabLimit {
			if !options.JSON {
				utilities.Note("已达到单次抓帧上限 %d，其余服务请单独抓取", huntGrabLimit)
			}

			break
		}

		urls := httpMediaURLs(results[index])
		if len(urls) == 0 {
			continue
		}

		for _, mediaURL := range urls {
			result, err := httpcam.GrabFrame(ctx, mediaURL, huntGrabTimeout)
			if err != nil {
				failed++

				if !options.JSON && utilities.VerboseEnabled() {
					utilities.Verbose("%s:%d 抓帧失败: %v", results[index].Host, results[index].Port, err)
				}

				continue
			}

			path := huntGrabPath(directory, results[index].Host, results[index].Port, result.Extension)
			if err := os.WriteFile(path, result.Data, 0o640); err != nil {
				failed++

				if !options.JSON {
					utilities.Warn("快照写入失败: %v", err)
				}

				continue
			}

			results[index].Snapshot = path
			grabbed++

			if !options.JSON {
				utilities.Success("已保存快照: %s (%d 字节)", path, len(result.Data))
			}

			break
		}
	}

	if !options.JSON && grabbed == 0 && failed > 0 {
		utilities.Warn("未能从 %d 个媒体地址抓到图片帧（可能需认证或不是 MJPEG/抓拍端点）", failed)
	}

	return results
}

// huntGrabPath 生成安全的快照路径：主机名只保留字母数字与 . _ -，
// 避免设备自报主机名把路径带出目标目录。
func huntGrabPath(directory string, host string, port int, extension string) string {
	if extension != "jpg" && extension != "png" {
		extension = "jpg"
	}

	name := sanitizeGrabName(host) + "-" + strconv.Itoa(port) + "-" + time.Now().Format("20060102-150405") + "." + extension

	return filepath.Join(directory, name)
}

// sanitizeGrabName 把设备地址压成安全文件名片段。
func sanitizeGrabName(value string) string {
	var builder strings.Builder

	for _, character := range value {
		switch {
		case character >= 'a' && character <= 'z',
			character >= 'A' && character <= 'Z',
			character >= '0' && character <= '9',
			character == '.', character == '_', character == '-':
			builder.WriteRune(character)
		default:
			builder.WriteRune('_')
		}
	}

	cleaned := strings.Trim(builder.String(), "._-")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "device"
	}

	if len(cleaned) > 80 {
		cleaned = cleaned[:80]
	}

	return cleaned
}

// playHuntMedia 用 ffplay 打开实时预览；需要用户安装 ffmpeg 套件。
func playHuntMedia(ctx context.Context, services []huntService) error {
	url := firstHuntPlayableURL(services)
	if url == "" {
		return errors.New("没有可播放的 HTTP 媒体流；可先用 --grab 抓帧，或按结果里的「媒体」地址手动打开")
	}

	if _, err := exec.LookPath("ffplay"); err != nil {
		return errors.New("未找到 ffplay，请先安装 ffmpeg 套件（brew install ffmpeg / apt install ffmpeg）")
	}

	utilities.Info("打开实时预览: %s", url)
	utilities.Note("关闭播放器窗口或按 CTRL-C 结束")

	command := exec.CommandContext(ctx, "ffplay", "-window_title", "pwncamera hunt preview", url)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr

	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil
		}

		return fmt.Errorf("ffplay 退出: %w", err)
	}

	return nil
}

// printHuntPhoneServices 输手机端摄像头汇总与接入方式。
func printHuntPhoneServices(services []huntService) {
	phones := huntPhoneServices(services)
	if len(phones) == 0 {
		return
	}

	rows := make([][]string, 0, len(phones))

	for _, service := range phones {
		access := serviceMediaURL(service)
		if access == "" && containsKind(service.Kinds, "droidcam") {
			access = fmt.Sprintf("DroidCam 客户端连接 %s:%d", service.Host, service.Port)
		}

		if access == "" {
			access = "—"
		}

		app := service.App
		if app == "" {
			app = service.Title
		}

		if app == "" {
			app = "手机摄像头应用"
		}

		snapshot := service.Snapshot
		if snapshot == "" {
			snapshot = "—"
		}

		rows = append(rows, []string{service.Host, strconv.Itoa(service.Port), app, access, snapshot})
	}

	utilities.Heading("手机摄像头", "")
	utilities.Table("移动端摄像头服务", []string{"主机", "端口", "应用", "实时流 / 接入方式", "快照"}, rows)
	utilities.Note("HTTP MJPEG 可用 ffplay <URL> 预览；pwncamera hunt <IP> --grab 可保存首帧")
}
