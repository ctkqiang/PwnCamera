package tests

import (
	"strings"
	"testing"
	"time"

	. "github.com/ctkqiang/pwncamera/internal/functions"
)

// TestParseSystemProfilerWifi 用真实 macOS 输出形态钉住解析：
// SSID 块头是 12 空格缩进、以冒号结尾的行，信号行是 `Signal / Noise:`。
// 未开定位权限时 SSID 被系统写成 <redacted>，解析仍要返回网络。
func TestParseSystemProfilerWifi(t *testing.T) {
	const fixture = `Wi-Fi:

    Software Versions:
        CoreWLAN: 16.0
    Interfaces:
      en0:
        Status: Connected
    Other Local Wi-Fi Networks:
            <redacted>:
                PHY Mode: 802.11a/n/ac/ax
                Channel: 120 (5GHz, 160MHz)
                Signal / Noise: -78 dBm / -91 dBm
            HomeCam:
                PHY Mode: 802.11b/g/n/ax
                Signal / Noise: -60 dBm / -82 dBm
`

	networks := ParseSystemProfilerWifi(fixture)

	if len(networks) != 2 {
		t.Fatalf("应解析出 2 个网络，实际 %d：%+v", len(networks), networks)
	}

	if networks[0].SSID != "<redacted>" {
		t.Errorf("第一个网络应为 <redacted>，实际 %q", networks[0].SSID)
	}

	if networks[1].SSID != "HomeCam" {
		t.Errorf("第二个网络应为 HomeCam，实际 %q", networks[1].SSID)
	}

	// -78 dBm → 2*(-78+100) = 44；-60 dBm → 80。
	if networks[0].Signal != 44 || networks[1].Signal != 80 {
		t.Errorf("dBm 换算错误：%d / %d，应为 44 / 80", networks[0].Signal, networks[1].Signal)
	}
}

// TestParseNmcliWifi 覆盖 nmcli terse 的两种现实形态：
// BSSID 冒号未转义（8 段）与被转义（3 段），以及 SSID 里被转义的冒号。
func TestParseNmcliWifi(t *testing.T) {
	const fixture = `HomeCam:aa:bb:cc:dd:ee:ff:72
Cafe WiFi:aa\:bb\:cc\:dd\:ee\:ff:55
My\:Cam:11:22:33:44:55:66:30
`

	networks := ParseNmcliWifi(fixture)

	if len(networks) != 3 {
		t.Fatalf("应解析出 3 个网络，实际 %d：%+v", len(networks), networks)
	}

	if networks[0].SSID != "HomeCam" || networks[0].BSSID != "aa:bb:cc:dd:ee:ff" || networks[0].Signal != 72 {
		t.Errorf("8 段形态解析错误：%+v", networks[0])
	}

	if networks[1].SSID != "Cafe WiFi" || networks[1].BSSID != "aa:bb:cc:dd:ee:ff" || networks[1].Signal != 55 {
		t.Errorf("转义 BSSID 解析错误：%+v", networks[1])
	}

	if networks[2].SSID != "My:Cam" || networks[2].BSSID != "11:22:33:44:55:66" || networks[2].Signal != 30 {
		t.Errorf("转义 SSID 冒号解析错误：%+v", networks[2])
	}
}

// TestParseNetshWifi 覆盖英文与简中 netsh：信号标签随系统语言变化，
// 标签匹配不上时用「行尾百分比」兜底。
func TestParseNetshWifi(t *testing.T) {
	const english = `Interface name : Wi-Fi
SSID 1 : HomeCam
    BSSID 1 : aa-bb-cc-dd-ee-ff
        Network type            : Infrastructure
        Signal                  : 88%
SSID 2 : Other
    BSSID 1 : 11-22-33-44-55-66
        Quality : 42%
`

	networks := ParseNetshWifi(english)

	if len(networks) != 2 {
		t.Fatalf("应解析出 2 个网络，实际 %d：%+v", len(networks), networks)
	}

	if networks[0].SSID != "HomeCam" || networks[0].BSSID != "aa:bb:cc:dd:ee:ff" || networks[0].Signal != 88 {
		t.Errorf("英文 netsh 解析错误：%+v", networks[0])
	}

	if networks[1].SSID != "Other" || networks[1].Signal != 42 {
		t.Errorf("百分比兜底解析错误：%+v", networks[1])
	}

	const chinese = `SSID 1 : 摄像头
    BSSID 1 : aa-bb-cc-dd-ee-ff
        信号 : 76%
`

	locales := ParseNetshWifi(chinese)

	if len(locales) != 1 || locales[0].Signal != 76 || locales[0].SSID != "摄像头" {
		t.Errorf("简中 netsh 解析错误：%+v", locales)
	}
}

// TestLocateSignalFromDBM 钉住换算口径：-100 → 0，-50 → 100，越界钳制。
func TestLocateSignalFromDBM(t *testing.T) {
	cases := map[int]int{
		-100: 0,
		-78:  44,
		-60:  80,
		-50:  100,
		-30:  100, // 上界钳制
		-120: 0,   // 下界钳制
	}

	for dbm, want := range cases {
		if got := LocateSignalFromDBM(dbm); got != want {
			t.Errorf("LocateSignalFromDBM(%d) = %d，应为 %d", dbm, got, want)
		}
	}
}

// TestNormalizeWifiBSSID 覆盖三种分隔符、大小写与非法输入。
func TestNormalizeWifiBSSID(t *testing.T) {
	cases := map[string]string{
		"AA-BB-CC-DD-EE-FF": "aa:bb:cc:dd:ee:ff",
		"aa.bb.cc.dd.ee.ff": "aa:bb:cc:dd:ee:ff",
		"aa:bb:cc:dd:ee:ff": "aa:bb:cc:dd:ee:ff",
		"not-a-mac":         "",
		"aa:bb:cc":          "",
	}

	for raw, want := range cases {
		if got := NormalizeWifiBSSID(raw); got != want {
			t.Errorf("NormalizeWifiBSSID(%q) = %q，应为 %q", raw, got, want)
		}
	}
}

// TestLocateCameraLike 覆盖两条线索与 --ssid 焦点模式。
func TestLocateCameraLike(t *testing.T) {
	if !LocateCameraLike("HDWIFICAM-1234", "", "") {
		t.Error("SSID 含 HDWIFICAM 应判为像摄像头")
	}

	if !LocateCameraLike("My IPCAM", "", "") {
		t.Error("SSID 含 IPCAM 应判为像摄像头")
	}

	if LocateCameraLike("Home Router", "", "") {
		t.Error("普通 SSID 不应判为像摄像头")
	}

	// Axis OUI（00:40:8C）在离线表里；SSID 完全普通也应命中。
	if !LocateCameraLike("Home Router", "00:40:8C:11:22:33", "") {
		t.Error("命中摄像头 OUI 应判为像摄像头")
	}

	// --ssid 焦点：只回答「是不是我要跟的那个」。
	if !LocateCameraLike("HomeCam", "aa:bb:cc:dd:ee:ff", "homecam") {
		t.Error("焦点子串匹配应命中")
	}

	if LocateCameraLike("Other", "aa:bb:cc:dd:ee:ff", "homecam") {
		t.Error("焦点模式下不匹配的网络不应命中")
	}

	if !LocateCameraLike("Other", "00:40:8C:11:22:33", "00:40:8c:11:22:33") {
		t.Error("焦点给 BSSID 时应按归一化比较")
	}
}

// TestLocateTrend 钉住 ±3 抖动阈值：RSSI 本身抖动 ±3，低于阈值不算冷热。
func TestLocateTrend(t *testing.T) {
	cases := []struct {
		previous int
		current  int
		want     string
	}{
		{50, 60, "warmer"},
		{50, 54, "warmer"}, // +4 已超过阈值
		{50, 53, "same"},   // +3 恰好等于阈值，不算变热
		{50, 47, "same"},   // -3 恰好等于阈值
		{50, 40, "colder"},
		{50, 50, "same"},
	}

	for _, item := range cases {
		if got := LocateTrend(item.previous, item.current); got != item.want {
			t.Errorf("trend(%d→%d) = %q，应为 %q",
				item.previous, item.current, got, item.want)
		}
	}
}

// TestLocateBar 钉住条形图宽度与边界钳制。
func TestLocateBar(t *testing.T) {
	if bar := LocateBar(0); len(bar) != LocateBarWidth+2 {
		t.Errorf("0%% 的条形长度应为 %d，实际 %d", LocateBarWidth+2, len(bar))
	}

	if bar := LocateBar(100); !strings.Contains(bar, "########################") {
		t.Errorf("100%% 应全满：%q", bar)
	}

	if bar := LocateBar(50); !strings.Contains(bar, "----") {
		t.Errorf("50%% 应有一半空位：%q", bar)
	}
}

// TestParseLocateOptions 校验参数：默认间隔、区间、位置参数拒绝。
func TestParseLocateOptions(t *testing.T) {
	options, done, err := ParseLocateOptions(nil)
	if err != nil {
		t.Fatalf("默认参数不应报错: %v", err)
	}

	if done {
		t.Fatal("默认参数不应触发帮助")
	}

	if options.Interval != 2*time.Second {
		t.Errorf("默认间隔应为 2s，实际 %s", options.Interval)
	}

	if options.All || options.Once || options.JSON || options.Focus != "" {
		t.Errorf("默认应全关：%+v", options)
	}

	if _, _, err := ParseLocateOptions([]string{"--interval", "99"}); err == nil {
		t.Error("超出上限的 --interval 应报错")
	}

	if _, _, err := ParseLocateOptions([]string{"--interval", "-1"}); err == nil {
		t.Error("负数 --interval 应报错")
	}

	if _, _, err := ParseLocateOptions([]string{"some-network"}); err == nil {
		t.Error("位置参数应被拒绝")
	}

	if _, done, err := ParseLocateOptions([]string{"--help"}); err != nil || !done {
		t.Errorf("--help 应打印帮助并返回 done，实际 done=%v err=%v", done, err)
	}
}

// TestLocateHelpMentionsPlatforms 保证帮助里讲清平台限制——
// macOS 拿不到 BSSID 与 <redacted> 是现场最容易被当成 bug 的点。
func TestLocateHelpMentionsPlatforms(t *testing.T) {
	usage, ok := TopicUsage("locate")
	if !ok {
		t.Fatal("locate 没有用法文本")
	}

	for _, keyword := range []string{"system_profiler", "nmcli", "netsh", "<redacted>"} {
		if !strings.Contains(usage, keyword) {
			t.Errorf("locate 用法缺少平台说明 %q", keyword)
		}
	}
}

// TestLocateAllRedacted 钉住「SSID 全被系统藏起来」的判定：
// 这时 SSID 正则和厂商 MAC 都判不出摄像头，必须触发定位服务提示。
func TestLocateAllRedacted(t *testing.T) {
	cases := []struct {
		name     string
		networks []WifiNetwork
		want     bool
	}{
		{"空读数不算", nil, false},
		{"全部占位", []WifiNetwork{
			{SSID: "<redacted>", Signal: 60},
			{SSID: "  <redacted>  ", Signal: 40},
		}, true},
		{"有一个真实 SSID 就不算", []WifiNetwork{
			{SSID: "<redacted>", Signal: 60},
			{SSID: "HomeWiFi", Signal: 40},
		}, false},
		{"全空名字（隐藏 SSID）不算", []WifiNetwork{{SSID: "", Signal: 30}}, false},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := LocateAllRedacted(testCase.networks); got != testCase.want {
				t.Errorf("LocateAllRedacted() = %v，应为 %v", got, testCase.want)
			}
		})
	}
}

// TestLocatePeakLabel 保证收尾表里每行都能对回实时表：
// macOS 拿不到 BSSID、SSID 又全是 <redacted>，不补序号就是一列重复行。
func TestLocatePeakLabel(t *testing.T) {
	cases := []struct {
		name    string
		network WifiNetwork
		index   int
		want    string
	}{
		{"真实 SSID 原样", WifiNetwork{SSID: "HomeCam"}, 4, "HomeCam"},
		{"占位 SSID 补序号", WifiNetwork{SSID: "<redacted>"}, 4, "<redacted>#4"},
		{"占位但有 BSSID 不补", WifiNetwork{SSID: "<redacted>", BSSID: "aa:bb:cc:dd:ee:ff"}, 4, "<redacted>"},
		{"空 SSID 标成隐藏", WifiNetwork{SSID: ""}, 2, "(隐藏 SSID)#2"},
		{"两端空白去掉", WifiNetwork{SSID: "  HomeCam  "}, 0, "HomeCam"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := LocatePeakLabel(testCase.network, testCase.index); got != testCase.want {
				t.Errorf("LocatePeakLabel() = %q，应为 %q", got, testCase.want)
			}
		})
	}
}
