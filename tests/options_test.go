package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/functions"
)

func TestValidateTarget(t *testing.T) {
	valid := []string{
		"192.168.1.10",
		"10.0.0.1",
		"camera.local",
		"cam-01.office.example.com",
		"host1",
	}

	for _, candidate := range valid {
		if _, err := functions.ValidateTarget(candidate); err != nil {
			t.Errorf("期望 %q 合法，却报错: %v", candidate, err)
		}
	}

	invalid := []string{
		"",
		"192.168.1.256",
		"camera.local.",
		"bad..host",
		"-leading-dash.com",
		"space in host",
	}

	for _, candidate := range invalid {
		if _, err := functions.ValidateTarget(candidate); err == nil {
			t.Errorf("期望 %q 非法，却通过了校验", candidate)
		}
	}
}

func TestValidatePort(t *testing.T) {
	if port, err := functions.ValidatePort("554"); err != nil || port != 554 {
		t.Fatalf("554 应合法，得到 %d / %v", port, err)
	}

	for _, candidate := range []string{"0", "65536", "-1", "abc", ""} {
		if _, err := functions.ValidatePort(candidate); err == nil {
			t.Errorf("端口 %q 应被拒绝", candidate)
		}
	}
}

func TestResolveCredentialValues(t *testing.T) {
	// 空串代表一条匿名凭据：出厂允许匿名访问的设备真实存在。
	values := functions.ResolveCredentialValues("")
	if len(values) != 1 || values[0] != "" {
		t.Fatalf("空串应解析为一条空凭据，得到 %#v", values)
	}

	// 字面值原样返回。
	values = functions.ResolveCredentialValues("admin")
	if len(values) != 1 || values[0] != "admin" {
		t.Fatalf("字面值解析错误: %#v", values)
	}

	// 文件逐行读取，跳过空行。
	directory := t.TempDir()
	dictionary := filepath.Join(directory, "users.txt")

	content := "\ufeffadmin\r\nroot\n\nservice\n"
	if err := os.WriteFile(dictionary, []byte(content), 0o600); err != nil {
		t.Fatalf("写入字典失败: %v", err)
	}

	values = functions.ResolveCredentialValues(dictionary)
	expected := []string{"admin", "root", "service"}

	if len(values) != len(expected) {
		t.Fatalf("期望 %d 条，得到 %d: %#v", len(expected), len(values), values)
	}

	for index, want := range expected {
		if values[index] != want {
			t.Errorf("第 %d 条期望 %q，得到 %q", index, want, values[index])
		}
	}
}

func TestNormalizeConnectionString(t *testing.T) {
	cases := map[string]string{
		"/live":                              "/live",
		"live":                               "/live",
		"rtsp://admin:admin@1.2.3.4:554/a/b": "/a/b",
		"rtsp://1.2.3.4:554":                 "/",
		"  /Streaming/Channels/101  ":        "/Streaming/Channels/101",
	}

	for input, want := range cases {
		if got := functions.NormalizeConnectionString(input); got != want {
			t.Errorf("NormalizeConnectionString(%q) = %q，期望 %q", input, got, want)
		}
	}
}

func TestParsePtzMove(t *testing.T) {
	move, err := functions.ParsePtzMove("right,2")
	if err != nil {
		t.Fatalf("right,2 应合法: %v", err)
	}

	if move.Direction != "right" || move.Duration != 2 {
		t.Fatalf("解析结果错误: %+v", move)
	}

	// 单字母别名归一化。
	move, err = functions.ParsePtzMove("l,0.5")
	if err != nil || move.Direction != "left" {
		t.Fatalf("l 应归一化为 left: %+v / %v", move, err)
	}

	invalid := []string{"sideways,2", "right", "right,abc", "right,0", "right,-1", ",2", "right,"}
	for _, candidate := range invalid {
		if _, err := functions.ParsePtzMove(candidate); err == nil {
			t.Errorf("%q 应被拒绝", candidate)
		}
	}
}

func TestPtzVelocity(t *testing.T) {
	cases := map[string][2]float64{
		"left":  {-0.5, 0},
		"right": {0.5, 0},
		"up":    {0, 0.5},
		"down":  {0, -0.5},
	}

	for direction, want := range cases {
		pan, tilt := functions.PtzVelocity(direction)

		if pan != want[0] || tilt != want[1] {
			t.Errorf("%s 期望 (%v,%v)，得到 (%v,%v)", direction, want[0], want[1], pan, tilt)
		}
	}
}

func TestPortList(t *testing.T) {
	ports, err := functions.PortList("554,8554")
	if err != nil {
		t.Fatalf("合法规格报错: %v", err)
	}

	if len(ports) != 2 || ports[0] != 554 || ports[1] != 8554 {
		t.Fatalf("解析结果错误: %#v", ports)
	}

	ports, err = functions.PortList("5540-5542")
	if err != nil {
		t.Fatalf("区间规格报错: %v", err)
	}

	if len(ports) != 3 {
		t.Fatalf("区间应展开 3 个端口，得到 %#v", ports)
	}

	// 去重。
	ports, err = functions.PortList("554,554")
	if err != nil || len(ports) != 1 {
		t.Fatalf("重复端口应去重: %#v / %v", ports, err)
	}

	if _, err := functions.PortList("8000-9000-9999"); err == nil {
		t.Error("非法区间应报错")
	}
}

func TestExpandPath(t *testing.T) {
	// 无模板原样返回。
	expanded := functions.ExpandPath("/live")
	if len(expanded) != 1 || expanded[0] != "/live" {
		t.Fatalf("无模板路径不应展开: %#v", expanded)
	}

	// 模板展开成 4 个候选通道。
	expanded = functions.ExpandPath("/cam/realmonitor?channel={channel}&subtype=1")
	if len(expanded) != 4 {
		t.Fatalf("期望 4 个候选，得到 %d", len(expanded))
	}

	for _, path := range expanded {
		if strings.Contains(path, "{channel}") {
			t.Errorf("展开后仍残留模板: %s", path)
		}
	}

	if expanded[0] != "/cam/realmonitor?channel=1&subtype=1" {
		t.Errorf("首项应为通道 1，得到 %s", expanded[0])
	}
}

func TestIsMultiChannelPath(t *testing.T) {
	multi := []string{
		"/cam/realmonitor?channel={channel}&subtype=1",
		"/cam/realmonitor?channel=1&subtype=0",
		"/live?chID=3",
		"/path?camera=2",
		"/track?trackID=1",
	}

	for _, path := range multi {
		if !functions.IsMultiChannelPath(path) {
			t.Errorf("%q 应识别为通道路径", path)
		}
	}

	single := []string{"/live", "/stream1", "/h264_stream"}
	for _, path := range single {
		if functions.IsMultiChannelPath(path) {
			t.Errorf("%q 不应识别为通道路径", path)
		}
	}
}

func TestExtractChannelTemplate(t *testing.T) {
	template, channel, ok := functions.ExtractChannelTemplate("/cam/realmonitor?channel=1&subtype=0")
	if !ok {
		t.Fatal("应识别出通道模板")
	}

	if channel != 1 {
		t.Errorf("期望通道 1，得到 %d", channel)
	}

	if !strings.Contains(template, "{channel}") {
		t.Errorf("模板应含占位符: %s", template)
	}

	// 无通道标识的路径不应产生模板。
	if _, _, ok := functions.ExtractChannelTemplate("/live"); ok {
		t.Error("/live 不应识别出通道模板")
	}
}
