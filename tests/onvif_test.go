package tests

import (
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
)

func TestParseScopes(t *testing.T) {
	scopes := []string{
		"onvif://www.onvif.org/type/video_encoder",
		"onvif://www.onvif.org/type/ptz",
		"onvif://www.onvif.org/type/NetworkVideoTransmitter",
		"onvif://www.onvif.org/Profile/Streaming",
		"onvif://www.onvif.org/name/HIKVISION-IPC",
		"onvif://www.onvif.org/hardware/DS-2CD2143G0-I",
		"onvif://www.onvif.org/manufacturer/HIKVISION",
		"onvif://www.onvif.org/location/country/china",
		"onvif://www.onvif.org/mac/44:19:b6:00:11:22",
	}

	info := onvif.ParseScopes(scopes)

	if info.Manufacturer != "HIKVISION" {
		t.Errorf("厂商 = %q", info.Manufacturer)
	}

	if info.Name != "HIKVISION-IPC" {
		t.Errorf("名称 = %q", info.Name)
	}

	if info.Hardware != "DS-2CD2143G0-I" {
		t.Errorf("硬件 = %q", info.Hardware)
	}

	if info.Country != "china" {
		t.Errorf("国家 = %q", info.Country)
	}

	if info.MAC != "44:19:b6:00:11:22" {
		t.Errorf("MAC = %q", info.MAC)
	}

	// profile 与 type 是集合，应合并到同一字段。
	if !strings.Contains(info.Profiles, "Streaming") {
		t.Errorf("Profiles = %q", info.Profiles)
	}

	if !strings.Contains(info.Capabilities, "video_encoder") {
		t.Errorf("Capabilities = %q", info.Capabilities)
	}

	// 空切片应返回零值而不是 panic。
	if empty := onvif.ParseScopes(nil); empty.Manufacturer != "" || empty.Name != "" {
		t.Errorf("空 scopes 应返回零值: %+v", empty)
	}
}

func TestFormatTypes(t *testing.T) {
	types := []string{
		"dn:NetworkVideoTransmitter",
		"tds:Device",
		"dn:NetworkVideoTransmitter", // 重复项应去重
	}

	formatted := onvif.FormatTypes(types)

	if formatted != "NetworkVideoTransmitter, Device" {
		t.Errorf("类型格式化错误: %q", formatted)
	}

	if empty := onvif.FormatTypes(nil); empty != "" {
		t.Errorf("空类型应返回空串，得到 %q", empty)
	}
}

func TestSplitArguments(t *testing.T) {
	valueFlags := map[string]bool{
		"--record":  true,
		"-u":        true,
		"--threads": true,
	}

	// 目标在前、开关在后（现场最常见写法）。
	flags, positional := functions.SplitArguments(
		[]string{"192.168.1.10", "--record", "auto", "-u", "admin", "--fresh"},
		valueFlags,
	)

	if len(positional) != 1 || positional[0] != "192.168.1.10" {
		t.Fatalf("位置参数错误: %#v", positional)
	}

	want := []string{"--record", "auto", "-u", "admin", "--fresh"}
	if len(flags) != len(want) {
		t.Fatalf("开关数量 = %d，期望 %d: %#v", len(flags), len(want), flags)
	}

	for index := range want {
		if flags[index] != want[index] {
			t.Errorf("第 %d 个开关 = %q，期望 %q", index, flags[index], want[index])
		}
	}

	// 带 "=" 的写法不应吃掉下一个 token。
	flags, positional = functions.SplitArguments(
		[]string{"--record=auto", "host1"},
		valueFlags,
	)

	if len(flags) != 1 || flags[0] != "--record=auto" {
		t.Errorf("= 写法解析错误: %#v", flags)
	}

	if len(positional) != 1 || positional[0] != "host1" {
		t.Errorf("位置参数错误: %#v", positional)
	}

	// 单独的 "-" 视为位置参数（stdin 约定）。
	_, positional = functions.SplitArguments([]string{"-"}, valueFlags)
	if len(positional) != 1 {
		t.Errorf("单独的 - 应作为位置参数: %#v", positional)
	}
}

func TestResolveConnectionStrings(t *testing.T) {
	paths := functions.ResolveConnectionStrings("/live")

	if len(paths) != 1 || paths[0] != "/live" {
		t.Fatalf("单连接串解析错误: %#v", paths)
	}

	// 空输入返回 nil，调用方据此判断「用户没给连接串」。
	if paths := functions.ResolveConnectionStrings(""); paths != nil {
		t.Errorf("空输入应返回 nil，得到 %#v", paths)
	}

	// 完整 URL 归一化为路径。
	paths = functions.ResolveConnectionStrings("rtsp://admin:admin@1.2.3.4:554/cam/realmonitor?channel=1")
	if len(paths) != 1 || paths[0] != "/cam/realmonitor?channel=1" {
		t.Fatalf("URL 归一化错误: %#v", paths)
	}
}

func TestBuildRtspAttempts(t *testing.T) {
	attempts := functions.BuildRtspAttempts(
		"192.168.1.10",
		[]int{554},
		[]string{"/live"},
		[]string{"admin"},
		[]string{"admin"},
		"tcp",
	)

	if len(attempts) != 1 {
		t.Fatalf("期望 1 个组合，得到 %d", len(attempts))
	}

	attempt := attempts[0]

	if attempt.URL != "rtsp://admin:admin@192.168.1.10:554/live" {
		t.Errorf("URL = %q", attempt.URL)
	}

	if attempt.Protocol != "tcp" {
		t.Errorf("协议 = %q", attempt.Protocol)
	}

	// 通道路径应展开成 4 个候选。
	attempts = functions.BuildRtspAttempts(
		"192.168.1.10",
		[]int{554},
		[]string{"/cam?channel={channel}"},
		[]string{""},
		[]string{""},
		"tcp",
	)

	if len(attempts) != 4 {
		t.Fatalf("通道路径应展开为 4 个组合，得到 %d", len(attempts))
	}

	// 匿名组合不应带 userinfo。
	if attempts[0].URL != "rtsp://192.168.1.10:554/cam?channel=1" {
		t.Errorf("匿名 URL = %q", attempts[0].URL)
	}
}

func TestPrioritizeOnvifAttempts(t *testing.T) {
	attempts := []model.RtspAttempt{
		{Host: "1.2.3.4", Port: 554, Path: "/live", Username: "admin", Password: "12345"},
		{Host: "1.2.3.4", Port: 554, Path: "/live", Username: "admin", Password: "admin"},
		{Host: "1.2.3.4", Port: 554, Path: "/live", Username: "root", Password: "root"},
	}

	// ONVIF 验证过的 admin/admin 应被提到最前：同一设备的账号体系通常共用。
	auth := &model.OnvifAuth{Username: "admin", Password: "admin"}

	reordered := functions.PrioritizeOnvifAttempts(attempts, auth)

	if len(reordered) != len(attempts) {
		t.Fatalf("重排改变了数量: %d", len(reordered))
	}

	if reordered[0].Username != "admin" || reordered[0].Password != "admin" {
		t.Errorf("首个组合应为 admin/admin，得到 %s/%s", reordered[0].Username, reordered[0].Password)
	}

	// 无 ONVIF 上下文时顺序不变。
	unchanged := functions.PrioritizeOnvifAttempts(attempts, nil)
	if unchanged[0].Password != "12345" {
		t.Errorf("nil 上下文不应重排，首项 = %s", unchanged[0].Password)
	}
}
