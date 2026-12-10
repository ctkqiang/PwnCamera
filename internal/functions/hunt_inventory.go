// hunt_inventory.go 把「扫描到的主机、邻居表、开放端口、协议指纹」
// 合并成一张局域网设备清单。
//
// 为什么单独做清单：商场里 500 台摄像头并不一定都跑 ONVIF / RTSP。
// 只输出「像摄像头的服务」时，用户看到的是 0 结果；而清单至少能回答
// 「这个网段里到底有哪些设备、各自是谁」，再结合 MAC 厂商与协议证据
// 判断哪些是摄像头。
package functions

import (
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/network/discovery"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

// huntHost 是设备清单里的一台主机。
//
// Score / Verdict / Reasons 是 camwho 式的主机评分（见 hunt_score.go）：
// 三条独立证据（协议、端口、MAC 厂商）合成一个可排序的判定，让
// 「先看哪台」直接出现在清单与 JSON 里，而不是留给用户自己拼。
type HuntHost struct {
	Host     string   `json:"host"`
	MAC      string   `json:"mac,omitempty"`
	Vendor   string   `json:"vendor,omitempty"`
	Ports    []int    `json:"ports,omitempty"`
	Services []string `json:"services,omitempty"`
	Score    int      `json:"score"`
	Verdict  string   `json:"verdict"`
	Reasons  []string `json:"reasons,omitempty"`
}

// buildHuntInventory 合并扫描与发现结果，按地址排序。
func BuildHuntInventory(
	hosts []string,
	neighbors []discovery.Neighbor,
	openPorts map[string][]int,
	Services []HuntService,
) []HuntHost {
	index := make(map[string]*HuntHost, len(hosts)+len(neighbors))

	ensure := func(host string) *HuntHost {
		if existing, ok := index[host]; ok {
			return existing
		}

		created := &HuntHost{Host: host}
		index[host] = created

		return created
	}

	for _, host := range hosts {
		ensure(host)
	}

	// 邻居表提供 MAC 与厂商；incomplete 条目不写入，避免把失败解析
	// 当成「已识别」。
	for _, neighbor := range neighbors {
		if !neighbor.Complete || neighbor.MAC == "" {
			continue
		}

		entry := ensure(neighbor.IP)
		// 邻居表解析层已归一化；这里再兜一层小写，避免不同平台/测试
		// 直接调用时把大写 MAC 写进报告。
		entry.MAC = strings.ToLower(neighbor.MAC)

		if oui, ok := storage.LookupOUI(neighbor.MAC); ok {
			entry.Vendor = oui.Display
			if entry.Vendor == "" {
				entry.Vendor = oui.Vendor
			}
		}
	}

	for host, ports := range openPorts {
		entry := ensure(host)
		entry.Ports = appendUniqueInts(entry.Ports, ports...)
	}

	for _, service := range Services {
		if service.Host == "" {
			continue
		}

		entry := ensure(service.Host)

		if entry.Vendor == "" && service.Vendor != "" {
			entry.Vendor = service.Vendor
		}

		if service.Port > 0 {
			entry.Ports = appendUniqueInts(entry.Ports, service.Port)
		}

		entry.Services = appendUniqueStrings(entry.Services, HuntHeadline(service))
	}

	// 评分在数据齐全之后统一做：端口、协议与 MAC 厂商三条证据都已
	// 合并进 entry，ScoreHuntHost 才能一次算出可排序的判定。
	for _, entry := range index {
		score := ScoreHuntHost(*entry, Services)

		entry.Score = score.Score
		entry.Verdict = score.Verdict
		entry.Reasons = score.Reasons
	}

	inventory := make([]HuntHost, 0, len(index))

	for _, entry := range index {
		sort.Ints(entry.Ports)
		sort.Strings(entry.Services)
		inventory = append(inventory, *entry)
	}

	sort.Slice(inventory, func(left, right int) bool {
		return HostLess(inventory[left].Host, inventory[right].Host)
	})

	return inventory
}

// appendUniqueInts 追加去重后的整数。
func appendUniqueInts(existing []int, extra ...int) []int {
	for _, value := range extra {
		if value <= 0 {
			continue
		}

		duplicate := false
		for _, current := range existing {
			if current == value {
				duplicate = true
				break
			}
		}

		if !duplicate {
			existing = append(existing, value)
		}
	}

	return existing
}

// huntVendorCandidates 返回「MAC 厂商命中、但没有协议指纹」的设备。
//
// 米家摄像头即使不回应 miIO 握手（已配对 / 广播被过滤），只要在同一
// 广播域，ARP 邻居表就能拿到 MAC；OUI 厂商命中足以让用户知道
// 「这台设备存在」，但仍标注为未验证，不把它算成已确认的摄像头。
func HuntVendorCandidates(inventory []HuntHost) []HuntHost {
	candidates := make([]HuntHost, 0, len(inventory))

	for _, host := range inventory {
		if host.Vendor == "" || len(host.Services) > 0 {
			continue
		}

		candidates = append(candidates, host)
	}

	return candidates
}

// inventoryServiceCount 统计清单里被识别出服务的设备数。
func inventoryServiceCount(inventory []HuntHost) int {
	count := 0

	for _, host := range inventory {
		if len(host.Services) > 0 || len(host.Ports) > 0 {
			count++
		}
	}

	return count
}
