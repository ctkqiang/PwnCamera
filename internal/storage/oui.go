// oui.go 提供离线摄像头 MAC-OUI 厂商识别能力。
//
// 专门面向协议层（ONVIF GetNetworkInterfaces、WS-Discovery scopes、mDNS TXT）
// 返回的 MAC 地址做离线查表，绝不读取 /proc/net/arp 或使用原始套接字，
// 因此在 Android 10+ / Termux、macOS、Windows 等非特权环境下均 100% 可用。
package storage

import (
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/ctkqiang/pwncamera/internal/data"
)

// OuiEntry 是一条离线 MAC-OUI 厂商记录。
type OuiEntry struct {
	Prefix   string `yaml:"prefix"`
	Vendor   string `yaml:"vendor"`
	Display  string `yaml:"display"`
	Category string `yaml:"category"`
}

var ouiBundle struct {
	once    sync.Once
	byOUI   map[string]OuiEntry
	entries []OuiEntry
	err     error
}

// LoadCameraOUI 解析内嵌的摄像头 MAC-OUI 离线表。
func LoadCameraOUI() ([]OuiEntry, error) {
	ouiBundle.once.Do(func() {
		var raw struct {
			Entries []OuiEntry `yaml:"entries"`
		}

		if err := yaml.Unmarshal(data.CameraOuiYAML, &raw); err != nil {
			ouiBundle.err = err
			return
		}

		table := make(map[string]OuiEntry, len(raw.Entries))
		list := make([]OuiEntry, 0, len(raw.Entries))

		for _, entry := range raw.Entries {
			prefix, ok := NormalizeMACPrefix(entry.Prefix)
			if !ok || strings.TrimSpace(entry.Vendor) == "" {
				continue
			}

			entry.Prefix = prefix
			if entry.Display == "" {
				entry.Display = entry.Vendor
			}
			table[prefix] = entry
			list = append(list, entry)
		}

		ouiBundle.byOUI = table
		ouiBundle.entries = list
	})

	return ouiBundle.entries, ouiBundle.err
}

// NormalizeMACPrefix 将多种 MAC / OUI 写法（: / - / . / 无分隔符）归一化为 "AA:BB:CC"。
func NormalizeMACPrefix(raw string) (string, bool) {
	hexDigits := make([]byte, 0, 12)

	for index := 0; index < len(raw); index++ {
		char := raw[index]
		switch {
		case char >= '0' && char <= '9':
			hexDigits = append(hexDigits, char)
		case char >= 'a' && char <= 'f':
			hexDigits = append(hexDigits, char-'a'+'A')
		case char >= 'A' && char <= 'F':
			hexDigits = append(hexDigits, char)
		case char == ':', char == '-', char == '.', char == ' ', char == '\t':
			continue
		default:
			return "", false
		}
	}

	if len(hexDigits) != 6 && len(hexDigits) != 12 {
		return "", false
	}

	return string([]byte{
		hexDigits[0], hexDigits[1], ':',
		hexDigits[2], hexDigits[3], ':',
		hexDigits[4], hexDigits[5],
	}), true
}

// LookupOUI 按 MAC 地址或前 3 字节 OUI 离线反推摄像头厂商。
func LookupOUI(mac string) (*OuiEntry, bool) {
	prefix, ok := NormalizeMACPrefix(mac)
	if !ok {
		return nil, false
	}

	if _, err := LoadCameraOUI(); err != nil {
		return nil, false
	}

	entry, exists := ouiBundle.byOUI[prefix]
	if !exists {
		return nil, false
	}

	copyEntry := entry
	return &copyEntry, true
}
