package tests

import (
	"testing"

	. "github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

// TestHuntVerdictFor 钉住三档阈值：≥3 疑似摄像头、1-2 需要人工确认、0 正常。
func TestHuntVerdictFor(t *testing.T) {
	cases := map[int]string{
		0:  HuntVerdictOK,
		1:  HuntVerdictCheck,
		2:  HuntVerdictCheck,
		3:  HuntVerdictCamera,
		9:  HuntVerdictCamera,
		-1: HuntVerdictOK,
	}

	for score, want := range cases {
		if got := HuntVerdictFor(score); got != want {
			t.Errorf("HuntVerdictFor(%d) = %q，应为 %q", score, got, want)
		}
	}
}

// TestHuntOUIStrength 钉住强弱分类规则：category 含「模组」= 廉价 Wi-Fi
// 模组（+1），其余分类 = 摄像头整机厂商（+3）。规则来自 camera_oui.yaml
// 的 category 字段，不另维护第二份表。
func TestHuntOUIStrength(t *testing.T) {
	cases := []struct {
		category string
		want     string
	}{
		{"摄像头模组", HuntOUIWeak},
		{"摄像头模组/DVR", HuntOUIWeak},
		{"网络摄像头", HuntOUIStrong},
		{"网络摄像头/NVR", HuntOUIStrong},
		{"消费级摄像头", HuntOUIStrong},
	}

	for _, item := range cases {
		got := HuntOUIStrength(storage.OuiEntry{Category: item.category})
		if got != item.want {
			t.Errorf("HuntOUIStrength(%q) = %q，应为 %q", item.category, got, item.want)
		}
	}
}

// TestHuntIsPrivateMAC 钉住本地管理地址判定（首字节 bit1 置位）：
// 随机化 MAC 隐藏厂商，只记依据不加分。
func TestHuntIsPrivateMAC(t *testing.T) {
	if !HuntIsPrivateMAC("02:11:22:33:44:55") {
		t.Error("02: 开头的 MAC 应判为本地管理")
	}

	if HuntIsPrivateMAC("00:40:8C:11:22:33") {
		t.Error("00: 开头的 MAC 不应判为本地管理")
	}

	if HuntIsPrivateMAC("not-a-mac") {
		t.Error("非法 MAC 不应判为本地管理")
	}
}

// TestScoreHuntHost 是评分规则的表驱动验收：每条用例给出一份证据，
// 断言分值与判定。
func TestScoreHuntHost(t *testing.T) {
	cases := []struct {
		name     string
		host     HuntHost
		services []HuntService
		want     int
		verdict  string
	}{
		{
			name:    "空证据 = 正常",
			host:    HuntHost{Host: "192.168.1.2"},
			verdict: HuntVerdictOK,
		},
		{
			name:     "应答 ONVIF = +3",
			host:     HuntHost{Host: "192.168.1.3"},
			services: []HuntService{{Host: "192.168.1.3", Port: 80, Protocol: "onvif"}},
			want:     3,
			verdict:  HuntVerdictCamera,
		},
		{
			name:    "RTSP 端口 554 = +3",
			host:    HuntHost{Host: "192.168.1.4", Ports: []int{554}},
			want:    3,
			verdict: HuntVerdictCamera,
		},
		{
			name:    "海康 SDK 端口 8000 = +2",
			host:    HuntHost{Host: "192.168.1.5", Ports: []int{8000}},
			want:    2,
			verdict: HuntVerdictCheck,
		},
		{
			name:     "同一端口的协议层不重复加分",
			host:     HuntHost{Host: "192.168.1.6", Ports: []int{554}},
			services: []HuntService{{Host: "192.168.1.6", Port: 554, Protocol: "rtsp"}},
			want:     3,
			verdict:  HuntVerdictCamera,
		},
		{
			name:     "HTTP 面板不计分（路由器也在跑）",
			host:     HuntHost{Host: "192.168.1.7", Ports: []int{80}},
			services: []HuntService{{Host: "192.168.1.7", Port: 80, Protocol: "http"}},
			verdict:  HuntVerdictOK,
		},
		{
			name: "MJPEG 端点 = +2",
			host: HuntHost{Host: "192.168.1.8"},
			services: []HuntService{{Host: "192.168.1.8", Port: 8080, Protocol: "http",
				Kinds: []string{httpcam.KindMJPEG}}},
			want:    2,
			verdict: HuntVerdictCheck,
		},
		{
			name:     "mDNS 摄像头服务 = +2",
			host:     HuntHost{Host: "192.168.1.9"},
			services: []HuntService{{Host: "192.168.1.9", Port: 554, Protocol: "mdns"}},
			want:     2,
			verdict:  HuntVerdictCheck,
		},
		{
			name:    "摄像头整机厂商 MAC = +3",
			host:    HuntHost{Host: "192.168.1.10", MAC: "00:40:8C:11:22:33"},
			want:    3,
			verdict: HuntVerdictCamera,
		},
		{
			name:    "廉价模组 MAC = +1",
			host:    HuntHost{Host: "192.168.1.11", MAC: "24:0A:C4:11:22:33"},
			want:    1,
			verdict: HuntVerdictCheck,
		},
		{
			name:    "本地管理 MAC 不加分",
			host:    HuntHost{Host: "192.168.1.12", MAC: "02:11:22:33:44:55"},
			verdict: HuntVerdictOK,
		},
		{
			name: "三条证据叠加",
			host: HuntHost{Host: "192.168.1.13", MAC: "00:40:8C:11:22:33",
				Ports: []int{554}},
			services: []HuntService{{Host: "192.168.1.13", Port: 80, Protocol: "onvif"}},
			want:     9, // 端口 554 (+3) + ONVIF (+3) + 厂商 MAC (+3)
			verdict:  HuntVerdictCamera,
		},
		{
			name:     "别的主机的证据不串台",
			host:     HuntHost{Host: "192.168.1.14"},
			services: []HuntService{{Host: "192.168.1.99", Port: 80, Protocol: "onvif"}},
			verdict:  HuntVerdictOK,
		},
	}

	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			score := ScoreHuntHost(item.host, item.services)

			if score.Score != item.want {
				t.Errorf("得分 = %d，应为 %d（依据 %v）", score.Score, item.want, score.Reasons)
			}

			if score.Verdict != item.verdict {
				t.Errorf("判定 = %q，应为 %q", score.Verdict, item.verdict)
			}

			// 分值与判定必须自洽，否则 JSON 里会出现互相矛盾的两个字段。
			if score.Verdict != HuntVerdictFor(score.Score) {
				t.Errorf("判定 %q 与分值 %d 不自洽", score.Verdict, score.Score)
			}
		})
	}
}

// TestScoreHuntHostReasonsNonEmpty 保证「有分必有依据」：
// 没有依据的分数无法复核，等于让用户猜。
func TestScoreHuntHostReasonsNonEmpty(t *testing.T) {
	cases := []HuntHost{
		{Host: "192.168.1.20", Ports: []int{554}},
		{Host: "192.168.1.21", MAC: "00:40:8C:11:22:33"},
		{Host: "192.168.1.22", MAC: "24:0A:C4:11:22:33"},
		{Host: "192.168.1.23", MAC: "02:11:22:33:44:55"},
	}

	for _, host := range cases {
		score := ScoreHuntHost(host, nil)

		if score.Score > 0 && len(score.Reasons) == 0 {
			t.Errorf("%s 得 %d 分但没有依据", host.Host, score.Score)
		}
	}
}

// TestBuildHuntInventoryScores 保证评分真的进了清单——
// 文本与 JSON 两份输出都读这份数据，漏了就只有一边有判定。
func TestBuildHuntInventoryScores(t *testing.T) {
	services := []HuntService{
		{Host: "192.168.1.42", Port: 554, Protocol: "onvif"},
		{Host: "192.168.1.7", Port: 80, Protocol: "http"},
	}

	inventory := BuildHuntInventory(
		[]string{"192.168.1.42", "192.168.1.7", "192.168.1.99"},
		nil,
		map[string][]int{"192.168.1.42": {554}, "192.168.1.7": {80}},
		services,
	)

	byHost := make(map[string]HuntHost, len(inventory))
	for _, host := range inventory {
		byHost[host.Host] = host
	}

	camera := byHost["192.168.1.42"]
	if camera.Verdict != HuntVerdictCamera || camera.Score < 3 {
		t.Errorf("ONVIF + RTSP 主机应判为疑似摄像头，实际得分 %d 判定 %q（依据 %v）",
			camera.Score, camera.Verdict, camera.Reasons)
	}

	panel := byHost["192.168.1.7"]
	if panel.Verdict != HuntVerdictOK || panel.Score != 0 {
		t.Errorf("纯 HTTP 面板主机应判为正常，实际得分 %d 判定 %q",
			panel.Score, panel.Verdict)
	}

	quiet := byHost["192.168.1.99"]
	if quiet.Verdict != HuntVerdictOK || quiet.Score != 0 {
		t.Errorf("无证据主机应判为正常，实际得分 %d 判定 %q", quiet.Score, quiet.Verdict)
	}
}

// TestHuntVerdictCounts 针对汇总行：分档统计必须与清单一致。
func TestHuntVerdictCounts(t *testing.T) {
	inventory := []HuntHost{
		{Host: "a", Score: 5, Verdict: HuntVerdictCamera},
		{Host: "b", Score: 3, Verdict: HuntVerdictCamera},
		{Host: "c", Score: 1, Verdict: HuntVerdictCheck},
		{Host: "d", Score: 0, Verdict: HuntVerdictOK},
	}

	cameras, checks := HuntVerdictCounts(inventory)

	if cameras != 2 || checks != 1 {
		t.Errorf("分档统计 = %d / %d，应为 2 / 1", cameras, checks)
	}
}
