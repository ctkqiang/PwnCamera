// hunt_report.go 负责 hunt 的输出：现场可读的块、汇总表、下一步命令，
// 以及脚本用的 JSON。
package functions

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// huntReport 是 --json 的输出结构：字段稳定，不随展示文案变化。
type huntReport struct {
	Target         string        `json:"target"`
	ScannedHosts   int           `json:"scanned_hosts"`
	OpenHosts      int           `json:"open_hosts"`
	ElapsedSeconds float64       `json:"elapsed_seconds"`
	Services       []huntService `json:"services"`
}

// printHuntService 输出一条现场可读的命中块。
func printHuntService(service huntService) {
	utilities.Success("%s:%d  %s", service.Host, service.Port, huntHeadline(service))

	pairs := []utilities.KeyValue{
		{Key: "协议", Value: huntProtocolLabel(service)},
		{Key: "类型", Value: strings.Join(service.Kinds, " · ")},
	}

	if service.App != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "识别", Value: service.App})
	}

	if service.Title != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "面板", Value: service.Title})
	}

	if service.Server != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "服务端", Value: service.Server})
	}

	if len(service.Media) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "媒体", Value: strings.Join(service.Media, " · ")})
	}

	if len(service.Streams) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "流", Value: strings.Join(service.Streams, ", ")})
	}

	if len(service.WebRTC) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "WebRTC", Value: strings.Join(service.WebRTC, " · ")})
	}

	if len(service.Evidence) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "证据", Value: strings.Join(service.Evidence, "；")})
	}

	utilities.Block(pairs, 3)
}

// huntHeadline 给一条结果取一句人话标题。
//
// 协议优先于 HTTP 面板标签：一台 ONVIF 设备的网页标题往往只是
// 「Network Camera」这类通用词，写「ONVIF 设备」比「通用面板」有用。
func huntHeadline(service huntService) string {
	switch service.Protocol {
	case "onvif":
		return "ONVIF 设备"
	case "rtsp":
		return "RTSP 服务"
	case "tcp":
		return "摄像头应用端口"
	}

	if service.App != "" {
		return service.App
	}

	switch {
	case containsKind(service.Kinds, httpcam.KindWebRTC):
		return "WebRTC 网关/端点"
	case containsKind(service.Kinds, httpcam.KindMJPEG),
		containsKind(service.Kinds, httpcam.KindSnapshot):
		return "摄像头媒体服务"
	case containsKind(service.Kinds, httpcam.KindPanel):
		return "HTTP 面板"
	}

	return "摄像头候选"
}

// huntProtocolLabel 把协议渲染成展示文本。
func huntProtocolLabel(service huntService) string {
	switch service.Protocol {
	case "onvif":
		return "ONVIF"
	case "rtsp":
		return "RTSP"
	case "http":
		if service.Scheme != "" {
			return strings.ToUpper(service.Scheme)
		}

		return "HTTP(S)"
	case "tcp":
		return "TCP"
	}

	return "未知"
}

// reportHuntServices 输出收尾：JSON、空结果建议或汇总表 + 下一步。
func reportHuntServices(
	services []huntService,
	hosts int,
	openHosts int,
	elapsed time.Duration,
	label string,
	options huntOptions,
) error {
	if options.JSON {
		report := huntReport{
			Target:         label,
			ScannedHosts:   hosts,
			OpenHosts:      openHosts,
			ElapsedSeconds: mathRound(elapsed.Seconds()),
			Services:       services,
		}

		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}

		utilities.Println(string(encoded))

		return nil
	}

	utilities.Heading("结果", label)

	if len(services) == 0 {
		utilities.Warn("没有发现像摄像头的服务（扫描 %d 台主机，用时 %s）",
			hosts, utilities.FormatDuration(elapsed))
		utilities.Info("先确认网段对不对：%s", label)
		utilities.Info("可以再试：%s（并入 RTSP / ONVIF 知识库端口）", utilities.Bold("pwncamera hunt --deep"))
		utilities.Info("已知设备可直接评估：%s", utilities.Bold("pwncamera scan <IP>"))

		return nil
	}

	rows := make([][]string, 0, len(services))

	for _, service := range services {
		evidence := ""
		if len(service.Evidence) > 0 {
			evidence = utilities.Ellipsis(service.Evidence[0], 48)
		}

		identify := huntHeadline(service)

		rows = append(rows, []string{
			service.Host,
			fmt.Sprintf("%d", service.Port),
			strings.Join(service.Kinds, "/"),
			identify,
			evidence,
		})
	}

	utilities.Table("发现", []string{"主机", "端口", "类型", "识别", "依据"}, rows)

	utilities.Block([]utilities.KeyValue{
		{Key: "相机/网关", Value: fmt.Sprintf("%d 个服务（%d 台主机）", len(services), uniqueHostCount(services))},
		{Key: "扫描规模", Value: fmt.Sprintf("%d 台主机，其中 %d 台有开放端口", hosts, openHosts)},
		{Key: "用时", Value: utilities.FormatDuration(elapsed)},
	}, 2)

	printHuntNextSteps(services)

	return nil
}

// printHuntNextSteps 给每条结果一句可执行的下一步命令。
func printHuntNextSteps(services []huntService) {
	const maxSuggestions = 8

	commands := make([]string, 0, maxSuggestions)

	for _, service := range services {
		if len(commands) >= maxSuggestions {
			break
		}

		if command := huntNextCommand(service); command != "" {
			commands = append(commands, command)
		}
	}

	if len(commands) == 0 {
		return
	}

	utilities.Heading("下一步", "")

	for _, command := range commands {
		utilities.Info("%s", command)
	}

	if len(services) > len(commands) {
		utilities.Note("（只列出前 %d 条；完整的用 --json 取）", maxSuggestions)
	}
}

// huntNextCommand 按服务类型给出最自然的后续动作。
func huntNextCommand(service huntService) string {
	switch {
	case service.Protocol == "onvif" || containsKind(service.Kinds, httpcam.KindONVIF):
		return fmt.Sprintf("pwncamera scan %s   # ONVIF + RTSP 完整评估", service.Host)
	case service.Protocol == "rtsp" || containsKind(service.Kinds, "rtsp"):
		return fmt.Sprintf("pwncamera rtsp banner %s   # 读 RTSP 横幅", service.Host)
	case containsKind(service.Kinds, "droidcam"):
		return fmt.Sprintf("手机端 DroidCam（%s:4747）：在 App 里输入本机地址即可取流", service.Host)
	case len(service.Media) > 0:
		return fmt.Sprintf("媒体端点：%s", service.Media[0])
	case len(service.WebRTC) > 0:
		return fmt.Sprintf("WebRTC 入口：%s", service.WebRTC[0])
	}

	if service.App != "" {
		return fmt.Sprintf("%s: %s", service.App, huntServiceURL(service))
	}

	return ""
}

// huntServiceURL 拼出该服务的根地址。
func huntServiceURL(service huntService) string {
	scheme := service.Scheme
	if scheme == "" {
		scheme = "http"
	}

	return fmt.Sprintf("%s://%s:%d/", scheme, service.Host, service.Port)
}

// uniqueHostCount 统计结果里不同主机的数量。
func uniqueHostCount(services []huntService) int {
	seen := make(map[string]bool, len(services))

	for _, service := range services {
		seen[service.Host] = true
	}

	return len(seen)
}

// containsKind 判断类型是否在列表里。
func containsKind(kinds []string, want string) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}

	return false
}

// mathRound 保留两位小数，让 JSON 里的耗时稳定。
func mathRound(value float64) float64 {
	return float64(int(value*100+0.5)) / 100
}
