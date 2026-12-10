// hunt_report.go 负责 hunt 的输出：现场可读的块、汇总表、下一步命令，
// 以及脚本用的 JSON。
package functions

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// huntReport 是 --json 的输出结构：字段稳定，不随展示文案变化。
type huntReport struct {
	Target            string        `json:"target"`
	CandidateHosts    int           `json:"candidate_hosts,omitempty"`
	ScannedHosts      int           `json:"scanned_hosts"`
	OpenHosts         int           `json:"open_hosts"`
	NeighborDiscovery string        `json:"neighbor_discovery,omitempty"`
	ElapsedSeconds    float64       `json:"elapsed_seconds"`
	ReportPath        string        `json:"report_path,omitempty"`
	Hosts             []HuntHost    `json:"hosts,omitempty"`
	Services          []HuntService `json:"services"`
}

// huntReportData 是文本 / JSON 报告共用的运行结果。
type HuntReportData struct {
	Services       []HuntService
	Inventory      []HuntHost
	CandidateHosts int
	ScannedHosts   int
	OpenPorts      map[string][]int
	Elapsed        time.Duration
	Label          string
	Neighbor       string
	ReportPath     string
}

// printHuntService 输出一条现场可读的命中块。
func printHuntService(service HuntService) {
	utilities.Success("%s:%d  %s", service.Host, service.Port, HuntHeadline(service))

	pairs := []utilities.KeyValue{
		{Key: "协议", Value: HuntProtocolLabel(service)},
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

	if service.Snapshot != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "快照", Value: service.Snapshot})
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
func HuntHeadline(service HuntService) string {
	switch service.Protocol {
	case "onvif":
		return "ONVIF 设备"
	case "rtsp":
		return "RTSP 服务"
	case "dvrip":
		return "雄迈 / XMEye DVRIP 服务"
	case "dhip":
		return "大华 DHIP 私有服务"
	case "mdns":
		if service.App != "" {
			return service.App
		}
		return "mDNS 摄像头服务"
	case "ssdp":
		if service.App != "" {
			return service.App
		}
		return "SSDP / UPnP 摄像头"
	case "miio":
		if service.App != "" {
			return service.App
		}
		return "Xiaomi miIO 设备（可能是摄像头/网关）"
	case "tcp":
		return "摄像头应用端口"
	}

	if service.App != "" {
		return service.App
	}

	switch {
	case ContainsKind(service.Kinds, httpcam.KindWebRTC):
		return "WebRTC 网关/端点"
	case ContainsKind(service.Kinds, httpcam.KindMJPEG),
		ContainsKind(service.Kinds, httpcam.KindSnapshot):
		return "摄像头媒体服务"
	case ContainsKind(service.Kinds, httpcam.KindPanel) && service.Auth != "":
		return "HTTP 面板（需认证）"
	case ContainsKind(service.Kinds, httpcam.KindPanel):
		return "HTTP 面板"
	}

	return "摄像头候选"
}

// huntProtocolLabel 把协议渲染成展示文本。
func HuntProtocolLabel(service HuntService) string {
	switch service.Protocol {
	case "onvif":
		return "ONVIF"
	case "rtsp":
		return "RTSP"
	case "dvrip":
		return "DVRIP"
	case "dhip":
		return "DHIP"
	case "mdns":
		return "mDNS"
	case "ssdp":
		return "SSDP"
	case "miio":
		return "miIO"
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

// reportHuntServices 输出收尾：JSON、零结果诊断或汇总表 + 下一步。
func reportHuntServices(data HuntReportData, options HuntOptions) error {
	if options.JSON {
		report := huntReport{
			Target:            data.Label,
			CandidateHosts:    data.CandidateHosts,
			ScannedHosts:      data.ScannedHosts,
			OpenHosts:         len(data.OpenPorts),
			NeighborDiscovery: data.Neighbor,
			ElapsedSeconds:    mathRound(data.Elapsed.Seconds()),
			ReportPath:        data.ReportPath,
			Hosts:             data.Inventory,
			Services:          data.Services,
		}

		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}

		utilities.Println(string(encoded))

		return nil
	}

	utilities.Heading("结果", data.Label)

	if len(data.Services) == 0 {
		printHuntVerdicts(data.Inventory)
		reportHuntZeroResults(data, options)

		if options.Inventory {
			printHuntInventory(data.Inventory)
		} else if len(data.Inventory) > 0 {
			utilities.Info("共发现 %d 台在线主机；加 --inventory 查看完整设备清单", len(data.Inventory))
		}

		if data.ReportPath != "" {
			utilities.Success("HTML 报告: %s", data.ReportPath)
		}

		return nil
	}

	rows := make([][]string, 0, len(data.Services))

	for _, service := range data.Services {
		evidence := ""
		if len(service.Evidence) > 0 {
			evidence = utilities.Ellipsis(service.Evidence[0], 48)
		}

		rows = append(rows, []string{
			service.Host,
			fmt.Sprintf("%d", service.Port),
			strings.Join(service.Kinds, "/"),
			HuntHeadline(service),
			evidence,
		})
	}

	utilities.Table("发现", []string{"主机", "端口", "类型", "识别", "依据"}, rows)

	cameras := make([]HuntService, 0, len(data.Services))
	candidates := make([]HuntService, 0, len(data.Services))

	for _, service := range data.Services {
		if HuntIsCamera(service) {
			cameras = append(cameras, service)
		} else {
			candidates = append(candidates, service)
		}
	}

	scanScale := fmt.Sprintf("%d 台主机，其中 %d 台有开放端口", data.ScannedHosts, len(data.OpenPorts))
	if data.CandidateHosts > data.ScannedHosts {
		scanScale = fmt.Sprintf("%d 台候选 → 实际扫描 %d 台，其中 %d 台有开放端口",
			data.CandidateHosts, data.ScannedHosts, len(data.OpenPorts))
	}

	pairs := []utilities.KeyValue{
		{Key: "相机/网关", Value: fmt.Sprintf("%d 个服务（%d 台主机）", len(cameras), uniqueHostCount(cameras))},
		{Key: "在线设备", Value: fmt.Sprintf("%d 台（%d 台有端口/服务指纹）", len(data.Inventory), inventoryServiceCount(data.Inventory))},
		{Key: "扫描规模", Value: scanScale},
		{Key: "用时", Value: utilities.FormatDuration(data.Elapsed)},
	}

	if data.Neighbor != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "邻居发现", Value: data.Neighbor})
	}

	if len(candidates) > 0 {
		pairs = append(pairs, utilities.KeyValue{
			Key:   "需认证面板",
			Value: fmt.Sprintf("%d 个（摄像头 Web UI 常要求登录；用 pwncamera scan <IP> 深挖）", len(candidates)),
		})
	}

	if vendorCandidates := HuntVendorCandidates(data.Inventory); len(vendorCandidates) > 0 {
		pairs = append(pairs, utilities.KeyValue{
			Key:   "MAC 厂商候选",
			Value: fmt.Sprintf("%d 台（仅厂商匹配，端口/协议未验证）", len(vendorCandidates)),
		})
	}

	if cameras, checks := HuntVerdictCounts(data.Inventory); cameras+checks > 0 {
		pairs = append(pairs, utilities.KeyValue{
			Key:   "主机判定",
			Value: fmt.Sprintf("疑似摄像头 %d 台 · 需要确认 %d 台（依据见下表）", cameras, checks),
		})
	}

	utilities.Block(pairs, 2)

	printHuntVerdicts(data.Inventory)
	printHuntPhoneServices(data.Services)

	if options.Inventory {
		printHuntInventory(data.Inventory)
	}

	printHuntNextSteps(data.Services)

	if data.ReportPath != "" {
		utilities.Success("HTML 报告: %s", data.ReportPath)
	}

	return nil
}

// reportHuntZeroResults 在「0 命中」时给出可执行的排查方向。
//
// 这是 Termux + 真实 Wi-Fi 现场最容易卡住的地方：结果为空时如果只打印
// 「没发现」，用户无法区分「网段不对 / 走的是蜂窝 / AP 隔离 / 需登录」。
func reportHuntZeroResults(data HuntReportData, options HuntOptions) {
	scale := fmt.Sprintf("扫描 %d 台主机", data.ScannedHosts)
	if data.CandidateHosts > data.ScannedHosts {
		scale = fmt.Sprintf("候选 %d 台 → 扫描 %d 台", data.CandidateHosts, data.ScannedHosts)
	}

	utilities.Warn("没有命中摄像头指纹（%s，其中 %d 台有开放端口，用时 %s）",
		scale, len(data.OpenPorts), utilities.FormatDuration(data.Elapsed))

	if data.Neighbor != "" {
		utilities.Note("邻居发现：%s", data.Neighbor)
	}

	if len(data.OpenPorts) > 0 {
		printHuntOpenPorts(data.OpenPorts)

		utilities.Heading("下一步", "")
		utilities.Block([]utilities.KeyValue{
			{Key: "1", Value: "pwncamera hunt <该主机> --all-http -v   # 看网页面板与判定证据"},
			{Key: "2", Value: "pwncamera hunt <该主机> --deep           # 扩大端口（RTSP/ONVIF 知识库）"},
			{Key: "3", Value: "pwncamera scan <该主机>                  # ONVIF/RTSP 深挖"},
			{Key: "4", Value: "pwncamera hunt <CIDR> --inventory         # 看全部在线设备与厂商"},
			{Key: "5", Value: "摄像头 Web UI 要求登录时，会以「需认证面板」形式出现"},
		}, 2)

		return
	}

	utilities.Heading("为什么是 0", "")

	utilities.Block([]utilities.KeyValue{
		{Key: "1", Value: "手机走的是移动数据（rmnet / ccmni）而不是 Wi-Fi：pwncamera hunt wlan0"},
		{Key: "2", Value: "Wi-Fi 开了 AP 隔离 / 访客网络：手机访问不到摄像头，换主网络或关闭隔离"},
		{Key: "3", Value: "摄像头在更大的网段：pwncamera hunt <CIDR> --wide（例如 10.0.0.0/16）"},
		{Key: "4", Value: "米家 / 云端摄像头不开放 TCP 端口：需与手机同一 Wi-Fi，hunt 会发 miIO UDP 54321 握手"},
		{Key: "5", Value: "VPN / 代理接管路由：断开后重试"},
		{Key: "6", Value: "Termux：确认已连 Wi-Fi 并授予网络权限，再试 pwncamera hunt --target <CIDR> -v"},
	}, 2)

	if options.Inventory && len(data.Inventory) > 0 {
		utilities.Note("已发现 %d 台在线主机，清单见下", len(data.Inventory))
	}

	utilities.Info("当前目标：%s", data.Label)
}

// printHuntVerdicts 输出「先看哪台」的判定表：按分值降序列出值得
// 人工确认的主机与依据。
//
// 这张表取代了旧的「MAC 厂商候选」清单——评分把「只有厂商匹配」
// 与「协议/端口有证据」放在同一把尺子上排序，用户不必在两张表之间
// 自己换算谁更可疑。判定为「正常」的主机不占版面（清单里有）。
func printHuntVerdicts(inventory []HuntHost) {
	flagged := make([]HuntHost, 0, len(inventory))

	for _, host := range inventory {
		if host.Score >= huntVerdictCheckScore {
			flagged = append(flagged, host)
		}
	}

	if len(flagged) == 0 {
		return
	}

	sort.Slice(flagged, func(left, right int) bool {
		if flagged[left].Score != flagged[right].Score {
			return flagged[left].Score > flagged[right].Score
		}

		return HostLess(flagged[left].Host, flagged[right].Host)
	})

	const maxShown = 15

	rows := make([][]string, 0, maxShown)

	for _, host := range flagged {
		if len(rows) >= maxShown {
			break
		}

		reason := utilities.Ellipsis(strings.Join(host.Reasons, "；"), 64)
		if reason == "" {
			reason = "—"
		}

		rows = append(rows, []string{
			host.Host,
			fmt.Sprintf("%d", host.Score),
			host.Verdict,
			reason,
		})
	}

	utilities.Table("主机判定", []string{"主机", "得分", "判定", "依据"}, rows)

	if len(flagged) > maxShown {
		utilities.Note("（只列出前 %d 台；完整的用 --inventory 或 --json）", maxShown)
	}
}

// printHuntInventory 输出局域网设备清单。
func printHuntInventory(inventory []HuntHost) {
	if len(inventory) == 0 {
		utilities.Info("没有可列出的在线主机")
		return
	}

	rows := make([][]string, 0, len(inventory))

	for _, host := range inventory {
		identity := host.MAC
		if host.Vendor != "" {
			if identity != "" {
				identity = host.Vendor + " (" + identity + ")"
			} else {
				identity = host.Vendor
			}
		}

		if identity == "" {
			identity = "—"
		}

		ports := joinInts(host.Ports)
		if ports == "" {
			ports = "—"
		}

		Services := strings.Join(host.Services, " · ")
		if Services == "" {
			Services = "—"
		}

		rows = append(rows, []string{host.Host, identity, ports, Services, huntVerdictCell(host)})
	}

	utilities.Table("局域网设备清单", []string{"主机", "MAC / 厂商", "开放端口", "服务", "判定"}, rows)
}

// huntVerdictCell 拼清单里的判定单元格（得分 + 判定）。
func huntVerdictCell(host HuntHost) string {
	if host.Verdict == "" {
		return "—"
	}

	return fmt.Sprintf("%d · %s", host.Score, host.Verdict)
}

// printHuntOpenPorts 在零命中时列出开放端口，避免「有服务但全被过滤」的错觉。
func printHuntOpenPorts(openPorts map[string][]int) {
	hosts := make([]string, 0, len(openPorts))
	for host := range openPorts {
		hosts = append(hosts, host)
	}

	sort.Slice(hosts, func(left, right int) bool {
		return HostLess(hosts[left], hosts[right])
	})

	rows := make([][]string, 0, len(hosts))
	for _, host := range hosts {
		rows = append(rows, []string{host, joinInts(openPorts[host])})
	}

	utilities.Table("开放端口（未命中摄像头指纹）", []string{"主机", "开放端口"}, rows)
}

// printHuntNextSteps 给每条结果一句可执行的下一步命令。
func printHuntNextSteps(Services []HuntService) {
	const maxSuggestions = 8

	commands := make([]string, 0, maxSuggestions)

	for _, service := range Services {
		if len(commands) >= maxSuggestions {
			break
		}

		if command := HuntNextCommand(service); command != "" {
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

	if len(Services) > len(commands) {
		utilities.Note("（只列出前 %d 条；完整的用 --json 取）", maxSuggestions)
	}
}

// huntNextCommand 按服务类型给出最自然的后续动作。
func HuntNextCommand(service HuntService) string {
	switch {
	case service.Protocol == "onvif" || ContainsKind(service.Kinds, httpcam.KindONVIF):
		return fmt.Sprintf("pwncamera scan %s   # ONVIF + RTSP 完整评估", service.Host)
	case service.Protocol == "rtsp" || ContainsKind(service.Kinds, "rtsp"):
		return fmt.Sprintf("pwncamera rtsp banner %s   # 读 RTSP 横幅", service.Host)
	case service.Protocol == "dvrip" || ContainsKind(service.Kinds, "xmeye"):
		return fmt.Sprintf("pwncamera scan %s   # 雄迈设备（DVRIP %d）尝试 ONVIF/RTSP 评估", service.Host, service.Port)
	case service.Protocol == "dhip" || ContainsKind(service.Kinds, "dahua"):
		return fmt.Sprintf("pwncamera scan %s --vendor Dahua   # 大华设备（DHIP %d）评估", service.Host, service.Port)
	case ContainsKind(service.Kinds, "droidcam"):
		return fmt.Sprintf("手机端 DroidCam（%s:4747）：在 App 里输入本机地址即可取流", service.Host)
	case service.Protocol == "miio" || ContainsKind(service.Kinds, "miio"):
		return fmt.Sprintf("pwncamera hunt %s --all-http -v   # 米家设备：再确认是否还有 HTTP/RTSP 端点", service.Host)
	case len(service.Media) > 0:
		return fmt.Sprintf("媒体端点：%s", service.Media[0])
	case service.Auth != "" && !HuntIsCamera(service):
		scheme := service.Scheme
		if scheme == "" {
			scheme = "http"
		}

		return fmt.Sprintf("需认证面板：%s://%s:%d/（登录确认；若为摄像头用 pwncamera scan %s）",
			scheme, service.Host, service.Port, service.Host)
	case len(service.WebRTC) > 0:
		return fmt.Sprintf("WebRTC 入口：%s", service.WebRTC[0])
	}

	if service.App != "" {
		return fmt.Sprintf("%s: %s", service.App, huntServiceURL(service))
	}

	return ""
}

// huntServiceURL 拼出该服务的根地址。
func huntServiceURL(service HuntService) string {
	scheme := service.Scheme
	if scheme == "" {
		scheme = "http"
	}

	return fmt.Sprintf("%s://%s:%d/", scheme, service.Host, service.Port)
}

// huntIsCamera 判断一条结果是否算「相机/网关」，而不是仅有登录页的候选面板。
func HuntIsCamera(service HuntService) bool {
	switch service.Protocol {
	case "onvif", "rtsp", "tcp", "dvrip", "dhip", "mdns", "ssdp", "miio":
		return true
	}

	if service.App != "" {
		return true
	}

	for _, kind := range service.Kinds {
		if kind != httpcam.KindPanel {
			return true
		}
	}

	return false
}

// uniqueHostCount 统计结果里不同主机的数量。
func uniqueHostCount(Services []HuntService) int {
	seen := make(map[string]bool, len(Services))

	for _, service := range Services {
		seen[service.Host] = true
	}

	return len(seen)
}

// containsKind 判断类型是否在列表里。
func ContainsKind(kinds []string, want string) bool {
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
