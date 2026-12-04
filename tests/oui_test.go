package tests

import (
	"testing"

	"github.com/ctkqiang/pwncamera/internal/storage"
)

func TestCameraOUILoadAndLookup(t *testing.T) {
	entries, err := storage.LoadCameraOUI()
	if err != nil {
		t.Fatalf("加载离线摄像头 OUI 表失败: %v", err)
	}
	if len(entries) < 40 {
		t.Fatalf("OUI 条目过少: %d", len(entries))
	}

	// 多种常见 MAC/OUI 写法均应正确归一化。
	formats := []struct {
		raw        string
		wantVendor string
	}{
		{"ac:cc:8e:11:22:33", "Axis"},
		{"AC-CC-8E-11-22-33", "Axis"},
		{"accc.8e11.2233", "Axis"},
		{"accc8e", "Axis"},
		{"44:19:B6:AA:BB:CC", "Hikvision"},
		{"3C:EF:8C:01:02:03", "Dahua"},
		{"24:0A:C4:55:66:77", "Espressif"},
		{"EC:71:DB:99:88:77", "Reolink"},
		{"34:CE:00:11:22:33", "Xiaomi"},
		{"78:11:DC:AA:BB:CC", "Xiaomi"},
	}

	for _, tc := range formats {
		entry, ok := storage.LookupOUI(tc.raw)
		if !ok {
			t.Errorf("MAC %q 应命中 OUI 表", tc.raw)
			continue
		}
		if entry.Vendor != tc.wantVendor {
			t.Errorf("MAC %q 命中厂商 %q，期望 %q", tc.raw, entry.Vendor, tc.wantVendor)
		}
	}

	// 未知前缀返回 false，不误报。
	if entry, ok := storage.LookupOUI("02:00:00:11:22:33"); ok {
		t.Errorf("本地管理 MAC 不应命中，实际 %+v", entry)
	}

	// 非法格式必须拒绝。
	for _, invalid := range []string{"", "not-a-mac", "AA:BB", "ZZ:ZZ:ZZ:11:22:33"} {
		if _, ok := storage.NormalizeMACPrefix(invalid); ok {
			t.Errorf("非法 MAC %q 不应归一化成功", invalid)
		}
	}
}
