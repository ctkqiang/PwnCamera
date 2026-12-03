// cache_cmd.go 实现 `pwncamera cache`：查看与清理 ~/.pwncamera/cache。
//
// 缓存里存的是设备凭据，属于敏感数据。因此清理前必须确认，
// 且列出条目时不打印口令——只给主机名与已发现协议。
package functions

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// placeholderDash 是表格里的空值占位，与 utilities 内部保持一致。
const placeholderDash = "—"

// Cache 是 cache 子命令的实现。
func Cache(arguments []string) error {
	if len(arguments) == 0 {
		utilities.Println(cacheUsage)
		return nil
	}

	action := strings.ToLower(arguments[0])

	switch action {
	case "-h", "--help", "help":
		utilities.Println(cacheUsage)
		return nil

	case "path":
		utilities.Info("%s", storage.Runtime().Cache)
		return nil

	case "list":
		return cacheList()

	case "show":
		if len(arguments) < 2 {
			return fmt.Errorf("用法: pwncamera cache show <目标>")
		}

		return cacheShow(arguments[1])

	case "clear":
		return cacheClear()

	case "status":
		return cacheStatus()

	case "lock":
		return cacheLock()

	case "unlock":
		return cacheUnlock()

	default:
		return fmt.Errorf("未知的 cache 动作: %s\n\n%s", action, cacheUsage)
	}
}

// cacheList 用表格列出缓存条目：主机 / ONVIF / RTSP / 厂商。
func cacheList() error {
	directory := storage.Runtime().Cache

	entries, err := os.ReadDir(directory)
	if err != nil {
		utilities.Info("缓存目录不存在或为空: %s", directory)
		return nil
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		names = append(names, strings.TrimSuffix(entry.Name(), ".yaml"))
	}

	if len(names) == 0 {
		utilities.Info("缓存为空")
		return nil
	}

	sort.Strings(names)

	rows := make([][]string, 0, len(names))
	for _, name := range names {
		rows = append(rows, summarizeCache(name))
	}

	utilities.Table(fmt.Sprintf("缓存 %d 条", len(names)),
		[]string{"主机", "ONVIF", "RTSP", "厂商"}, rows)

	utilities.Info("目录 %s", utilities.Dim(directory))

	return nil
}

// summarizeCache 读取缓存文件并整理成一行表格数据（不含口令）。
func summarizeCache(host string) []string {
	document, err := storage.LoadTargetDetailed(host)
	if err != nil {
		if err == storage.ErrVaultKeyRequired || err == storage.ErrVaultDecryptFailed {
			return []string{host, "已加密", "已加密", "需 PWNCAMERA_VAULT_KEY"}
		}
		return []string{host, "?", "?", "?"}
	}

	onvif := placeholderDash
	if document.Onvif.Supported {
		onvif = fmt.Sprintf("%d", document.Onvif.Port)
	}

	rtsp := placeholderDash
	if document.Rtsp.Supported {
		rtsp = fmt.Sprintf("%d", document.Rtsp.Port)
	}

	manufacturer := document.Onvif.Manufacturer
	if manufacturer == "" {
		manufacturer = placeholderDash
	}

	return []string{host, onvif, rtsp, manufacturer}
}

// cacheShow 展示单目标缓存，口令遮蔽。
func cacheShow(host string) error {
	path := storage.CachePath(host)

	document, err := storage.LoadTargetDetailed(host)
	if err != nil {
		return fmt.Errorf("读取缓存失败: %w", err)
	}

	utilities.Heading("缓存文件", path)
	utilities.Block([]utilities.KeyValue{
		{Key: "目标", Value: document.Target.Host},
		{Key: "首次记录", Value: document.Target.FirstSeen},
		{Key: "最近记录", Value: document.Target.LastSeen},
	}, 2)

	if document.Onvif.Auth != nil {
		utilities.Heading("ONVIF", "")
		utilities.Block([]utilities.KeyValue{
			{Key: "ONVIF 端口", Value: fmt.Sprintf("%d", document.Onvif.Port)},
			{Key: "ONVIF 用户", Value: document.Onvif.Auth.Username},
			{Key: "ONVIF 口令", Value: maskSecret(document.Onvif.Auth.Password)},
		}, 3)
	}

	if document.Rtsp.Auth != nil {
		utilities.Heading("RTSP", "")
		utilities.Block([]utilities.KeyValue{
			{Key: "RTSP 端口", Value: fmt.Sprintf("%d", document.Rtsp.Port)},
			{Key: "RTSP 用户", Value: document.Rtsp.Auth.Username},
			{Key: "RTSP 口令", Value: maskSecret(document.Rtsp.Auth.Password)},
			{Key: "RTSP 路径", Value: document.Rtsp.Path},
			{Key: "RTSP 协议", Value: document.Rtsp.Protocol},
		}, 3)
	}

	return nil
}

// cacheClear 清空缓存并确认。
func cacheClear() error {
	count := storage.CountEntries()
	if count == 0 {
		utilities.Info("没有缓存条目")
		return nil
	}

	label := "条"
	confirmed, err := utilities.Confirm(fmt.Sprintf("确认删除全部 %d %s缓存（含设备口令）?", count, label), false)
	if err != nil || !confirmed {
		utilities.Info("已取消")
		return nil
	}

	deleted := storage.ClearAll()

	// 顺手清理 deface 存档：它们与设备状态绑定，缓存没了就无从还原。
	profilePattern := filepath.Join(storage.Runtime().Root, "deface-*.json")
	if matches, err := filepath.Glob(profilePattern); err == nil {
		for _, path := range matches {
			_ = os.Remove(path)
		}
	}

	utilities.Success("已删除 %d 条缓存", deleted)

	return nil
}

// maskSecret 遮蔽口令，只保留长度提示。
func maskSecret(secret string) string {
	if secret == "" {
		return "(空)"
	}

	if len(secret) <= 2 {
		return strings.Repeat("*", len(secret))
	}

	return secret[:1] + strings.Repeat("*", len(secret)-1)
}

// cacheStatus 展示本地缓存加密状态与密钥配置情况。
func cacheStatus() error {
	total, encrypted, plaintext := storage.CacheVaultStats()

	keyState := "未设置（新写入的缓存为明文 YAML）"
	if storage.VaultPassphrase() != "" {
		keyState = "已配置 PWNCAMERA_VAULT_KEY（新写入的缓存自动 AES-256-GCM 加密）"
	}

	utilities.Heading("缓存加密状态", storage.Runtime().Cache)
	utilities.Block([]utilities.KeyValue{
		{Key: "密钥环境", Value: keyState},
		{Key: "缓存总数", Value: fmt.Sprintf("%d 条", total)},
		{Key: "已加密", Value: fmt.Sprintf("%d 条（AES-256-GCM）", encrypted)},
		{Key: "明文条目", Value: fmt.Sprintf("%d 条", plaintext)},
	}, 2)

	if plaintext > 0 {
		utilities.Info("建议执行：PWNCAMERA_VAULT_KEY=<主口令> pwncamera cache lock")
	}

	return nil
}

// cacheLock 将全部明文缓存使用 PWNCAMERA_VAULT_KEY 就地原子加密。
func cacheLock() error {
	passphrase := storage.VaultPassphrase()
	if passphrase == "" {
		return storage.ErrVaultKeyRequired
	}

	encrypted, skipped, err := storage.LockAllCaches(passphrase)
	if err != nil {
		return fmt.Errorf("加密缓存失败: %w", err)
	}

	utilities.Success("缓存加密完成：新加密 %d 条，跳过已加密 %d 条", encrypted, skipped)
	return nil
}

// cacheUnlock 将全部加密缓存解密还原为明文 YAML（需确认）。
func cacheUnlock() error {
	passphrase := storage.VaultPassphrase()
	if passphrase == "" {
		return storage.ErrVaultKeyRequired
	}

	_, encrypted, _ := storage.CacheVaultStats()
	if encrypted == 0 {
		utilities.Info("没有需要解密的加密缓存条目")
		return nil
	}

	confirmed, err := utilities.Confirm(fmt.Sprintf("确认将 %d 条加密缓存还原为明文 YAML?", encrypted), false)
	if err != nil || !confirmed {
		utilities.Info("已取消")
		return nil
	}

	decrypted, skipped, err := storage.UnlockAllCaches(passphrase)
	if err != nil {
		return fmt.Errorf("解密缓存失败: %w", err)
	}

	utilities.Success("缓存解密完成：已还原 %d 条，跳过明文 %d 条", decrypted, skipped)
	return nil
}
