// vendors.go 列出内建 RTSP 厂商知识库。
//
// 输出用表格而不是竖排清单：使用者真正关心的是「这个厂商在不在库里、
// 它有多少条路径和凭据」，表格能一眼给出这三个维度。
package functions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Vendors 是 vendors 子命令的实现。
func Vendors(arguments []string) error {
	flagSet := NewFlagSet("vendors")
	mac := flagSet.String("mac", "", "按 MAC 地址或 6 位 OUI 前缀离线反推监控厂商")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--mac": true,
	})

	done, err := ParseFlagSet(flagSet, flags, vendorsUsage)
	if done {
		return err
	}
	if err != nil {
		return err
	}

	if strings.TrimSpace(*mac) != "" {
		return lookupVendorByMAC(*mac)
	}

	keyword := ""
	if len(positional) > 0 {
		keyword = positional[0]
	}

	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		return fmt.Errorf("RTSP 知识库加载失败: %w", err)
	}

	vendors := storage.AllVendors(knowledge)

	if len(vendors) == 0 {
		return fmt.Errorf("知识库中没有任何厂商条目")
	}

	matched := make([]string, 0, len(vendors))

	for _, vendor := range vendors {
		if keyword == "" || strings.Contains(strings.ToLower(vendor), strings.ToLower(keyword)) {
			matched = append(matched, vendor)
		}
	}

	if len(matched) == 0 {
		utilities.Warn("没有匹配 %q 的厂商", keyword)
		utilities.Info("去掉关键词可查看全部 %d 个厂商", len(vendors))

		return nil
	}

	utilities.Success("知识库 %d 个厂商，匹配 %d 个", len(vendors), len(matched))

	rows := make([][]string, 0, len(matched))

	for _, vendor := range matched {
		entry := storage.FindVendorEntry(vendor, knowledge)
		if entry == nil {
			continue
		}

		rows = append(rows, []string{
			entry.Name,
			fmt.Sprintf("%d", len(entry.Paths.TCP)+len(entry.Paths.UDP)),
			fmt.Sprintf("%d", len(entry.Creds.Usernames)),
			fmt.Sprintf("%d", len(entry.Banners)),
		})
	}

	// 关键词为空时可能一次列出 466 行：按「路径数」降序能让信息量大的
	// 厂商浮到前面，也是「这家厂商支持得好不好」的快速判断。
	sort.SliceStable(rows, func(left int, right int) bool {
		return rows[left][1] > rows[right][1]
	})

	utilities.Table("厂商", []string{"名称", "路径", "账号", "横幅"}, rows)

	if keyword == "" {
		utilities.Info("用关键词过滤：%s", utilities.Dim("pwncamera vendors hik"))
		utilities.Info("按 MAC 反推厂商：%s", utilities.Dim("pwncamera vendors --mac AC:CC:8E:11:22:33"))
	}

	return nil
}

// lookupVendorByMAC 离线根据 MAC/OUI 前缀识别监控设备真实 OEM 厂商。
func lookupVendorByMAC(rawMAC string) error {
	prefix, ok := storage.NormalizeMACPrefix(rawMAC)
	if !ok {
		return fmt.Errorf("非法的 MAC 或 OUI 格式: %q（示例：AC:CC:8E:11:22:33 或 ACCC8E）", rawMAC)
	}

	entry, matched := storage.LookupOUI(prefix)
	if !matched {
		utilities.Warn("离线摄像头 OUI 库未命中前缀 %s（可能为通用网卡、虚拟 MAC 或未收录厂商）", prefix)
		return nil
	}

	utilities.Success("MAC-OUI 命中：%s → %s", prefix, entry.Display)

	pairs := []utilities.KeyValue{
		{Key: "OUI 前缀", Value: entry.Prefix},
		{Key: "推断厂商", Value: entry.Display},
		{Key: "设备分类", Value: entry.Category},
	}

	if kb, err := storage.LoadRtspKnowledgeBase(); err == nil {
		if rtspVendor := storage.FindVendorEntry(entry.Vendor, kb); rtspVendor != nil {
			pairs = append(pairs, utilities.KeyValue{
				Key:   "RTSP 知识库",
				Value: fmt.Sprintf("已收录（%d 条路径 · 建议参数 --vendor %s）", len(rtspVendor.Paths.TCP)+len(rtspVendor.Paths.UDP), rtspVendor.Name),
			})
		}
	}

	utilities.Block(pairs, 2)
	return nil
}
