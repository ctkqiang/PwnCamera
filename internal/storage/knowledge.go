// knowledge.go 负责解析编进二进制的知识库。go:embed + 一次性解析缓存：
// 知识库在进程生命周期内不可变，重复解析 466 个厂商档案纯属浪费。
package storage

import (
	"math/rand"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/ctkqiang/pwncamera/internal/data"
	"github.com/ctkqiang/pwncamera/internal/model"
)

var (
	onvifKBBundle struct {
		once sync.Once
		kb   model.OnvifKnowledgeBase
		err  error
	}

	rtspKBBundle struct {
		once sync.Once
		kb   model.RtspKnowledgeBase
		err  error
	}

	motdBundle struct {
		once     sync.Once
		messages []string
		err      error
	}
)

// LoadOnvifKnowledgeBase 解析 ONVIF 通用凭据表。
func LoadOnvifKnowledgeBase() (model.OnvifKnowledgeBase, error) {
	onvifKBBundle.once.Do(func() {
		var parsed model.OnvifKnowledgeBase
		if err := yaml.Unmarshal(data.OnvifCommonYAML, &parsed); err != nil {
			onvifKBBundle.err = err
			return
		}

		onvifKBBundle.kb = parsed
	})

	return onvifKBBundle.kb, onvifKBBundle.err
}

// LoadRtspKnowledgeBase 解析 RTSP 知识库，并对厂商字段做防御性归一化：
// 空 name 的档案没有匹配价值，直接丢弃；paths/creds 缺失时补空切片，
// 调用方就不必到处判 nil。
func LoadRtspKnowledgeBase() (model.RtspKnowledgeBase, error) {
	rtspKBBundle.once.Do(func() {
		var raw struct {
			Ports       []int               `yaml:"ports"`
			CommonPaths []string            `yaml:"common_paths"`
			CommonCreds model.CredentialSet `yaml:"common_creds"`
			Vendors     []model.RtspVendor  `yaml:"vendors"`
		}

		if err := yaml.Unmarshal(data.RtspYAML, &raw); err != nil {
			rtspKBBundle.err = err
			return
		}

		vendors := make([]model.RtspVendor, 0, len(raw.Vendors))
		for _, vendor := range raw.Vendors {
			if strings.TrimSpace(vendor.Name) == "" {
				continue
			}

			if vendor.Banners == nil {
				vendor.Banners = []string{}
			}
			if vendor.Paths.TCP == nil {
				vendor.Paths.TCP = []string{}
			}
			if vendor.Paths.UDP == nil {
				vendor.Paths.UDP = []string{}
			}
			if vendor.Creds.Usernames == nil {
				vendor.Creds.Usernames = []string{}
			}
			if vendor.Creds.Passwords == nil {
				vendor.Creds.Passwords = []string{}
			}

			vendors = append(vendors, vendor)
		}

		rtspKBBundle.kb = model.RtspKnowledgeBase{
			Ports:       raw.Ports,
			CommonPaths: raw.CommonPaths,
			CommonCreds: raw.CommonCreds,
			Vendors:     vendors,
		}
	})

	return rtspKBBundle.kb, rtspKBBundle.err
}

// LoadMotd 返回启动标语。缺失或解析失败不算致命错误，
// 调用方只会少打一行字。
func LoadMotd() ([]string, error) {
	motdBundle.once.Do(func() {
		var parsed struct {
			Messages []string `yaml:"messages"`
		}

		if err := yaml.Unmarshal(data.MotdYAML, &parsed); err != nil {
			motdBundle.err = err
			return
		}

		messages := make([]string, 0, len(parsed.Messages))
		for _, message := range parsed.Messages {
			trimmed := strings.TrimSpace(message)
			if trimmed != "" {
				messages = append(messages, trimmed)
			}
		}

		motdBundle.messages = messages
	})

	return motdBundle.messages, motdBundle.err
}

// RandomMotd 随机取一条标语；没有标语时返回空串。
func RandomMotd() string {
	messages, err := LoadMotd()
	if err != nil || len(messages) == 0 {
		return ""
	}

	return messages[rand.Intn(len(messages))]
}

// normalizeVendorName 把厂商名压成只剩字母数字，用于宽松匹配：
// 知识库里既有 "2n Helios" 也有 "Hikvision"，用户输入 "hik-vision"
// 或 "HIKVISION" 都应命中。
func normalizeVendorName(value string) string {
	var builder strings.Builder
	for _, char := range strings.ToLower(value) {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') {
			builder.WriteRune(char)
		}
	}

	return builder.String()
}

// FindVendorEntry 按厂商名查档案：先精确匹配，再归一化匹配。
// 找不到返回 nil，调用方据此回退到通用路径集。
func FindVendorEntry(vendor string, kb model.RtspKnowledgeBase) *model.RtspVendor {
	trimmed := strings.TrimSpace(vendor)
	if trimmed == "" {
		return nil
	}

	lower := strings.ToLower(trimmed)
	normalized := normalizeVendorName(trimmed)

	var normalizedMatch *model.RtspVendor

	for index := range kb.Vendors {
		entry := &kb.Vendors[index]
		if strings.ToLower(entry.Name) == lower {
			return entry
		}

		if normalizedMatch == nil && normalizeVendorName(entry.Name) == normalized {
			normalizedMatch = entry
		}
	}

	return normalizedMatch
}

// IdentifyVendorFromBanner 用 Server 头反推厂商：知识库的 banners
// 是该厂商固件常见的子串（如 "Hikvision"、"TP-LINK"）。
func IdentifyVendorFromBanner(banner string, kb model.RtspKnowledgeBase) string {
	if strings.TrimSpace(banner) == "" {
		return ""
	}

	lowered := strings.ToLower(banner)

	for _, entry := range kb.Vendors {
		for _, marker := range entry.Banners {
			if marker == "" {
				continue
			}

			if strings.Contains(lowered, strings.ToLower(marker)) {
				return entry.Name
			}
		}
	}

	return ""
}

// AllVendors 返回去重排序后的厂商名清单。
func AllVendors(kb model.RtspKnowledgeBase) []string {
	seen := make(map[string]bool, len(kb.Vendors))
	names := make([]string, 0, len(kb.Vendors))

	for _, entry := range kb.Vendors {
		if entry.Name == "" || seen[entry.Name] {
			continue
		}

		seen[entry.Name] = true
		names = append(names, entry.Name)
	}

	sort.Strings(names)
	return names
}

// AllPaths 返回通用路径与全部厂商路径的并集，按协议过滤。
// 仅在「厂商未知且用户要求穷举」时使用——组合数会非常大。
func AllPaths(kb model.RtspKnowledgeBase, protocol string) []string {
	paths := append([]string(nil), kb.CommonPaths...)

	for _, entry := range kb.Vendors {
		if protocol == "udp" {
			paths = append(paths, entry.Paths.UDP...)
			continue
		}

		paths = append(paths, entry.Paths.TCP...)
	}

	return paths
}

// VendorPaths 返回指定厂商在该协议下的路径；厂商未知时返回 nil。
func VendorPaths(vendor *model.RtspVendor, protocol string) []string {
	if vendor == nil {
		return nil
	}

	if protocol == "udp" {
		return vendor.Paths.UDP
	}

	return vendor.Paths.TCP
}
