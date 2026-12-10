// hunt_score.go 给每台在线主机打分，并给出「像不像摄像头」的判定。
//
// 为什么需要分数：hunt 的输出是「发现了什么」，但现场真正要回答的是
// 「先爬哪面墙」。单条证据都容易误判——HTTP 面板可能是路由器、摄像头
// 模组 OUI 可能是智能灯泡——把协议应答、端口与 MAC 厂商这三条互相
// 独立的证据加权求和，再按阈值分档，得到的就是可排序的优先级。
//
// 分值口径对齐同类工具 camwho，便于交叉验证：
//   - 应答 ONVIF 发现 +3：设备自己承认是网络摄像机；
//   - RTSP 端口 554 / 8554 +3，其他摄像头私有端口（8000/37777/34567）+2；
//   - 摄像头整机厂商 OUI +3，廉价 Wi-Fi 模组 OUI +1；
//   - ≥3 疑似摄像头，1-2 需要人工确认，0 正常。
//
// PwnCamera 比 camwho 多出的协议证据（miIO / mDNS / SSDP / MJPEG /
// WebRTC / 私有协议）按 +2 计：它们同样是「设备自述为摄像头」的证据，
// 但没有 ONVIF 那样标准，所以不给满分。
package functions

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

// 判定分档。文案直接进 JSON（本仓库的 JSON 里既有英文枚举也有中文
// 结论，例如 neighbor_discovery），脚本按字符串匹配即可。
const (
	// HuntVerdictCamera 是「疑似摄像头」判定（score >= 3）。
	HuntVerdictCamera = "疑似摄像头"
	// HuntVerdictCheck 是「需要人工确认」判定（1 <= score < 3）。
	HuntVerdictCheck = "需要人工确认"
	// HuntVerdictOK 是「正常」判定（score == 0）。
	HuntVerdictOK = "正常"
)

const (
	// huntVerdictCameraScore 是进入「疑似摄像头」的分值线。
	huntVerdictCameraScore = 3
	// huntVerdictCheckScore 是进入「需要人工确认」的分值线。
	huntVerdictCheckScore = 1
)

// OUI 强弱分类：strong = 摄像头整机厂商，weak = 廉价 Wi-Fi 芯片/模组。
const (
	// HuntOUIStrong 表示摄像头整机厂商前缀，命中即高分。
	HuntOUIStrong = "strong"
	// HuntOUIWeak 表示通用模组前缀：它也用在灯泡、插座等非摄像设备上。
	HuntOUIWeak = "weak"
)

// huntPortScores 是「摄像头端口 → 分值与理由」。
//
// 只收录能单独作为证据的端口：80 / 443 这类谁都在跑的端口不计分，
// 否则每台联网设备都得 2 分，判定表就失去排序意义。
var huntPortScores = map[int]struct {
	Score  int
	Reason string
}{
	554:   {3, "开放 RTSP 端口 554"},
	8554:  {3, "开放 RTSP 端口 8554"},
	8000:  {2, "开放海康 SDK 端口 8000"},
	37777: {2, "开放大华 DHIP 端口 37777"},
	34567: {2, "开放雄迈 XMEye 端口 34567"},
}

// HuntScore 是一台主机的评分结果。
type HuntScore struct {
	Score   int      `json:"score"`
	Verdict string   `json:"verdict"`
	Reasons []string `json:"reasons,omitempty"`
}

// HuntVerdictFor 把分值映射到判定文案。
func HuntVerdictFor(score int) string {
	switch {
	case score >= huntVerdictCameraScore:
		return HuntVerdictCamera
	case score >= huntVerdictCheckScore:
		return HuntVerdictCheck
	default:
		return HuntVerdictOK
	}
}

// HuntOUIStrength 返回 OUI 命中的强弱。
//
// 强弱由 camera_oui.yaml 的 category 推导而不是另维护一张表：
// 「摄像头模组」是焊进各类小设备的通用模组，命中它只说明「可能是个
// 带摄像功能的小设备」，所以只值 1 分；其余分类都是整机厂商。
func HuntOUIStrength(entry storage.OuiEntry) string {
	if strings.Contains(entry.Category, "模组") {
		return HuntOUIWeak
	}

	return HuntOUIStrong
}

// HuntIsPrivateMAC 报告 MAC 是否为本地管理（随机化）地址：
// 首字节的 bit1 置位。这类地址隐藏了真实厂商，因此不参与 OUI 评分，
// 只在依据里留一句「厂商不可见」，避免把「查不到厂商」误读成「干净」。
func HuntIsPrivateMAC(mac string) bool {
	prefix, ok := storage.NormalizeMACPrefix(mac)
	if !ok {
		return false
	}

	first, err := strconv.ParseUint(prefix[0:2], 16, 8)
	if err != nil {
		return false
	}

	return first&0x02 == 0x02
}

// ScoreHuntHost 给单台主机打分：协议应答 → 端口 → MAC 厂商。
//
// services 传本次狩猎的全部结果即可，函数内部按 host 归属过滤；
// 同一条证据只算一次（已按端口计分的端口，协议层不再重复加分）。
func ScoreHuntHost(host HuntHost, services []HuntService) HuntScore {
	score := 0
	reasons := make([]string, 0, 4)
	seen := make(map[string]bool, 4)

	add := func(points int, reason string) {
		if seen[reason] {
			return
		}

		seen[reason] = true
		score += points
		reasons = append(reasons, reason)
	}

	// 已按「摄像头端口」计过分的端口：协议层看到同一端口时只认一次。
	scoredPorts := make(map[int]bool, len(host.Ports))

	for _, port := range host.Ports {
		if entry, ok := huntPortScores[port]; ok {
			scoredPorts[port] = true
			add(entry.Score, entry.Reason)
		}
	}

	onvifSeen := false

	for _, service := range services {
		if service.Host != host.Host {
			continue
		}

		alreadyScored := service.Port > 0 && scoredPorts[service.Port]

		switch service.Protocol {
		case "onvif":
			if !onvifSeen {
				onvifSeen = true
				add(3, "应答 ONVIF 发现（设备自述为网络摄像机）")
			}

		case "rtsp":
			if !alreadyScored {
				add(2, fmt.Sprintf("RTSP 服务（端口 %d）", service.Port))
			}

		case "dvrip", "dhip":
			if !alreadyScored {
				add(2, fmt.Sprintf("%s 私有协议（端口 %d）", HuntProtocolLabel(service), service.Port))
			}

		case "miio":
			add(2, "命中小米 miIO 握手（米家摄像头/网关）")

		case "mdns":
			add(2, "mDNS 发现摄像头服务")

		case "ssdp":
			add(2, "SSDP / UPnP 发现摄像头服务")

		case "http":
			switch {
			case ContainsKind(service.Kinds, httpcam.KindMJPEG),
				ContainsKind(service.Kinds, httpcam.KindSnapshot):
				if !alreadyScored {
					add(2, "提供 MJPEG / 抓拍媒体端点")
				}
			case ContainsKind(service.Kinds, httpcam.KindWebRTC):
				if !alreadyScored {
					add(2, "WebRTC 网关 / 端点")
				}
			}

		case "tcp":
			if !alreadyScored {
				add(2, fmt.Sprintf("命中摄像头应用端口知识库（端口 %d）", service.Port))
			}
		}
	}

	if host.MAC != "" {
		if entry, ok := storage.LookupOUI(host.MAC); ok {
			display := entry.Display
			if display == "" {
				display = entry.Vendor
			}

			if HuntOUIStrength(*entry) == HuntOUIWeak {
				add(1, fmt.Sprintf("廉价摄像模组芯片厂商：%s", display))
			} else {
				add(3, fmt.Sprintf("摄像头厂商 MAC：%s", display))
			}
		}

		if HuntIsPrivateMAC(host.MAC) {
			add(0, "本地管理 MAC（随机化），厂商不可见")
		}
	}

	return HuntScore{
		Score:   score,
		Verdict: HuntVerdictFor(score),
		Reasons: reasons,
	}
}

// HuntVerdictCounts 统计清单里的判定分档，供汇总块与脚本使用。
func HuntVerdictCounts(inventory []HuntHost) (cameras int, checks int) {
	for _, host := range inventory {
		switch host.Verdict {
		case HuntVerdictCamera:
			cameras++
		case HuntVerdictCheck:
			checks++
		}
	}

	return cameras, checks
}
