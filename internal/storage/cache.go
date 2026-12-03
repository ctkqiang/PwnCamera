// cache.go 读写 ~/.pwncamera/cache/<host>.yaml。缓存是「第二次扫同一台
// 设备不必重跑口令字典」的唯一依据，因此写入必须是原子的：半截 YAML
// 会让后续解析失败，进而被误判成「没有缓存」重新爆破。
package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/ctkqiang/pwncamera/internal/model"
)

// utcNow 返回秒级 ISO-8601 时间戳（UTC），保证跨机器可比较。
func utcNow() string {
	return time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
}

// LoadTarget 读取目标缓存；文件不存在、未解密或损坏时返回 nil。
// 损坏的缓存静默忽略：缓存只是加速手段，不该阻断扫描。
func LoadTarget(host string) *model.CacheDocument {
	document, err := LoadTargetDetailed(host)
	if err != nil {
		return nil
	}

	return document
}

// LoadTargetDetailed 读取目标缓存并返回明确错误（区分文件不存在、缺少密钥与格式损坏）。
func LoadTargetDetailed(host string) (*model.CacheDocument, error) {
	path := CachePath(host)

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	if IsEncryptedPayload(raw) {
		decrypted, decErr := DecryptCachePayload(raw, VaultPassphrase())
		if decErr != nil {
			return nil, decErr
		}
		raw = decrypted
	}

	var document model.CacheDocument
	if err := yaml.Unmarshal(raw, &document); err != nil {
		return nil, err
	}

	if document.Target.Host == "" {
		document.Target.Host = host
	}
	if document.Target.FirstSeen == "" {
		document.Target.FirstSeen = utcNow()
	}
	document.Target.LastSeen = utcNow()

	return &document, nil
}

// SaveTarget 以「写临时文件再 rename」的方式落盘，保证读到的是
// 完整文档；当设置了 PWNCAMERA_VAULT_KEY 时自动以 AES-256-GCM 加密写入。
func SaveTarget(host string, document *model.CacheDocument) error {
	if document == nil {
		document = &model.CacheDocument{}
	}

	if document.Target.Host == "" {
		document.Target.Host = host
	}
	if document.Target.FirstSeen == "" {
		document.Target.FirstSeen = utcNow()
	}
	document.Target.LastSeen = utcNow()

	path := CachePath(host)
	encoded, err := yaml.Marshal(document)
	if err != nil {
		return err
	}

	if passphrase := VaultPassphrase(); passphrase != "" {
		sealed, encErr := EncryptCachePayload(encoded, passphrase)
		if encErr != nil {
			return encErr
		}
		encoded = sealed
	}

	return writeFileAtomically(path, encoded)
}

// CountEntries 统计缓存文件数，供 `pwncamera cache clear` 展示。
func CountEntries() int {
	runtime := Runtime()

	entries, err := os.ReadDir(runtime.Cache)
	if err != nil {
		return 0
	}

	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".yaml") {
			count++
		}
	}

	return count
}

// ClearAll 删除全部缓存文件并返回删除数量。
func ClearAll() int {
	runtime := Runtime()

	entries, err := os.ReadDir(runtime.Cache)
	if err != nil {
		return 0
	}

	deleted := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		if err := os.Remove(filepath.Join(runtime.Cache, entry.Name())); err == nil {
			deleted++
		}
	}

	return deleted
}

// UpdateTarget 是 upsert 的通用实现：读改写一次完成。
// 回调里返回错误则放弃写入，避免把半成品状态固化到磁盘。
func UpdateTarget(host string, mutate func(document *model.CacheDocument)) {
	document := LoadTarget(host)
	if document == nil {
		document = &model.CacheDocument{Target: model.CacheTarget{Host: host}}
	}

	mutate(document)

	_ = SaveTarget(host, document)
}

// Diff 比较两个字符串切片是否完全一致（顺序敏感），
// 用于判断通道枚举结果是否值得重写缓存。
func Diff(left []string, right []string) bool {
	if len(left) != len(right) {
		return true
	}

	for index := range left {
		if left[index] != right[index] {
			return true
		}
	}

	return false
}

// CachedOnvifAuth 返回缓存里的 ONVIF 认证，缺失关键字段时返回 nil。
func CachedOnvifAuth(document *model.CacheDocument) *model.OnvifAuth {
	if document == nil || document.Onvif.Auth == nil {
		return nil
	}

	if document.Onvif.Port == 0 {
		return nil
	}

	return &model.OnvifAuth{
		Host:     document.Target.Host,
		Port:     document.Onvif.Port,
		Username: document.Onvif.Auth.Username,
		Password: document.Onvif.Auth.Password,
	}
}

// CachedRtspAuth 返回缓存里的 RTSP 认证结论。
func CachedRtspAuth(document *model.CacheDocument) *model.RtspAttempt {
	if document == nil || document.Rtsp.Auth == nil {
		return nil
	}

	rtsp := document.Rtsp
	if rtsp.Port == 0 || rtsp.Path == "" || rtsp.Protocol == "" || rtsp.URL == "" {
		return nil
	}

	return &model.RtspAttempt{
		Host:     document.Target.Host,
		Port:     rtsp.Port,
		Path:     rtsp.Path,
		Username: rtsp.Auth.Username,
		Password: rtsp.Auth.Password,
		Protocol: rtsp.Protocol,
		URL:      rtsp.URL,
	}
}

// CachedRtspBanner 返回缓存的横幅。
func CachedRtspBanner(document *model.CacheDocument) *model.RtspBanner {
	if document == nil || document.Rtsp.Banner == nil {
		return nil
	}

	if document.Rtsp.Banner.Value == "" {
		return nil
	}

	return &model.RtspBanner{
		Port:  document.Rtsp.Banner.Port,
		Value: document.Rtsp.Banner.Value,
	}
}

// CachedOnvifManufacturer 返回缓存的厂商线索。
func CachedOnvifManufacturer(document *model.CacheDocument) string {
	if document == nil {
		return ""
	}

	return strings.TrimSpace(document.Onvif.Manufacturer)
}

// UpsertOnvifSuccess 记录成功的 ONVIF 认证与流地址。
func UpsertOnvifSuccess(host string, auth model.OnvifAuth, manufacturer string, streams []string) {
	UpdateTarget(host, func(document *model.CacheDocument) {
		document.Onvif.Supported = true
		document.Onvif.Port = auth.Port
		document.Onvif.Auth = &model.CacheAuth{Username: auth.Username, Password: auth.Password}

		if manufacturer != "" {
			document.Onvif.Manufacturer = manufacturer
		}

		if len(streams) > 0 {
			document.Onvif.Streams = uniqueStrings(streams)
		}
	})
}

// UpsertOnvifDiscovery 只记厂商：未认证的发现结果同样有价值，
// 能把后续 RTSP 路径集从「通用」收窄到「该厂商」。
func UpsertOnvifDiscovery(host string, manufacturer string) {
	if strings.TrimSpace(manufacturer) == "" {
		return
	}

	UpdateTarget(host, func(document *model.CacheDocument) {
		document.Onvif.Manufacturer = manufacturer
	})
}

// UpsertRtspBanner 记录横幅。
func UpsertRtspBanner(host string, banner model.RtspBanner) {
	if banner.Value == "" {
		return
	}

	UpdateTarget(host, func(document *model.CacheDocument) {
		document.Rtsp.Banner = &model.CacheBanner{Port: banner.Port, Value: banner.Value}
	})
}

// UpsertRtspSuccess 记录成功的 RTSP 组合。
func UpsertRtspSuccess(host string, attempt model.RtspAttempt) {
	UpdateTarget(host, func(document *model.CacheDocument) {
		document.Rtsp.Supported = true
		document.Rtsp.Port = attempt.Port
		document.Rtsp.Path = attempt.Path
		document.Rtsp.Protocol = attempt.Protocol
		document.Rtsp.URL = attempt.URL
		document.Rtsp.Auth = &model.CacheAuth{Username: attempt.Username, Password: attempt.Password}
	})
}

// UpsertRtspChannels 记录通道枚举结果。
func UpsertRtspChannels(host string, channels []model.CacheChannel) {
	if len(channels) == 0 {
		return
	}

	seen := make(map[int]bool, len(channels))
	normalized := make([]model.CacheChannel, 0, len(channels))

	for _, channel := range channels {
		if channel.URL == "" || seen[channel.Channel] {
			continue
		}

		seen[channel.Channel] = true
		normalized = append(normalized, channel)
	}

	if len(normalized) == 0 {
		return
	}

	UpdateTarget(host, func(document *model.CacheDocument) {
		document.Rtsp.Channels = normalized
	})
}

// CachedRtspChannels 返回缓存的通道清单。
func CachedRtspChannels(document *model.CacheDocument) []model.CacheChannel {
	if document == nil {
		return nil
	}

	channels := make([]model.CacheChannel, 0, len(document.Rtsp.Channels))
	for _, channel := range document.Rtsp.Channels {
		if channel.URL == "" {
			continue
		}

		channels = append(channels, channel)
	}

	return channels
}

// uniqueStrings 保序去重。
func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	output := make([]string, 0, len(values))

	for _, value := range values {
		if seen[value] {
			continue
		}

		seen[value] = true
		output = append(output, value)
	}

	return output
}

// ErrCacheDisabled 表示调用方显式关闭了缓存。
var ErrCacheDisabled = errors.New("缓存已被禁用")
