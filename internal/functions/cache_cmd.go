// cache_cmd.go 实现 `pwncamera cache`：查看与清理 ~/.pwncamera/cache。
//
// 缓存里存的是设备凭据，属于敏感数据。因此清理前必须确认，
// 且列出条目时不打印口令——只给主机名与已发现协议。
package functions

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/model"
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
	document := storage.LoadTarget(host)

	if document == nil {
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

	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取缓存失败: %w", err)
	}

	var document model.CacheDocument
	if err := yaml.Unmarshal(raw, &document); err != nil {
		return fmt.Errorf("解析缓存失败: %w", err)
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
