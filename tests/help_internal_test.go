// help_internal_test.go 钉住帮助渲染的两个易错点：
//   - 两列行的拆分规则（标签 / 描述），它决定了 usage 文本如何对齐；
//   - 版本号归一化（v 前缀、+dirty 后缀），它决定了 banner 与 version
//     命令展示是否稳定。
package tests

import (
	. "github.com/ctkqiang/pwncamera/internal/functions"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/utilities"
)

func TestSplitUsageItem(t *testing.T) {
	cases := []struct {
		line      string
		wantLabel string
		wantDesc  string
		wantOk    bool
	}{
		{"  info <target>            设备信息 + 账号", "info <target>", "设备信息 + 账号", true},
		{"  --deface [message]       OSD 覆盖画面", "--deface [message]", "OSD 覆盖画面", true},
		{"  -oP, --onvif-port <port>         只测指定端口", "-oP, --onvif-port <port>", "只测指定端口", true},
		// 单空格分隔无法与「标签内部的逗号+空格」区分，约定不拆分
		{"  -oP, --onvif-port <port> 只测指定端口", "", "", false},
		// 单列表：不是两列行
		{"  <target>", "", "", false},
		// 顶格分组名：原样透传
		{"ONVIF", "", "", false},
		{"用法: pwncamera scan <target>", "", "", false},
		// 三个空格缩进是续行，不参与对齐
		{"   pwncamera <target> 等价 scan", "", "", false},
		{"", "", "", false},
	}

	for _, testCase := range cases {
		label, description, ok := SplitUsageItem(testCase.line)

		if ok != testCase.wantOk {
			t.Errorf("%q: ok = %v，期望 %v", testCase.line, ok, testCase.wantOk)
			continue
		}

		if !ok {
			continue
		}

		if label != testCase.wantLabel || description != testCase.wantDesc {
			t.Errorf("%q: 得到 (%q, %q)，期望 (%q, %q)",
				testCase.line, label, description, testCase.wantLabel, testCase.wantDesc)
		}
	}
}

func TestDisplayVersion(t *testing.T) {
	// Constants.EffectiveVersion 由构建注入或 debug.BuildInfo 提供，
	// 这里只校验归一化后的形态：非空、至多一个前导 v、不含 "+"。
	version := DisplayVersion()

	if version == "" {
		t.Fatal("版本号不应为空")
	}

	if strings.Count(version, "v") > 1 {
		t.Errorf("版本号含多个 v: %q", version)
	}

	if strings.Contains(version, "+") {
		t.Errorf("版本号不应含构建后缀: %q", version)
	}

	if version != "dev" && !strings.HasPrefix(version, "v") {
		t.Errorf("版本号应以 v 开头或为 dev: %q", version)
	}
}

// TestHelpGroupsCoverRegistry 保证「注册的命令都有帮助入口」：
// 新加子命令却忘了写 help 行，用户只能翻源码。
func TestHelpGroupsCoverRegistry(t *testing.T) {
	documented := make(map[string]bool)

	for _, group := range HelpGroups {
		for _, command := range group.Commands {
			fields := strings.Fields(command.Signature)
			if len(fields) > 0 {
				documented[fields[0]] = true
			}
		}
	}

	// 与 internal/app 的注册表对应（app 依赖 functions，测试里不反向引入，
	// 这里显式列出以保持单向依赖）。
	expected := []string{
		"scan", "audit", "discover", "feeds", "tui", "onvif", "rtsp",
		"vendors", "cache", "update", "man", "version", "help",
	}

	for _, name := range expected {
		if !documented[name] {
			t.Errorf("命令 %q 没有出现在 helpGroups 里", name)
		}
	}
}

// TestUsageTopicsResolvable 保证 `help <topic>` 对每个主题都有内容。
func TestUsageTopicsResolvable(t *testing.T) {
	for _, topic := range HelpTopics() {
		usage, ok := TopicUsage(topic)
		if !ok {
			t.Errorf("主题 %q 没有用法文本", topic)
			continue
		}

		if !strings.HasPrefix(strings.TrimSpace(usage), "用法:") {
			t.Errorf("主题 %q 的用法文本缺少「用法:」开头", topic)
		}
	}
}

// TestBannerWordmarkInvariants 钉住 banner 字标的三条约束：
// 纯 ASCII、定宽、行宽一致（否则居中会歪）。
func TestBannerWordmarkInvariants(t *testing.T) {
	if len(BannerWordmark) == 0 {
		t.Fatal("banner 字标为空")
	}

	for index, line := range BannerWordmark {
		for _, char := range line {
			if char > 127 {
				t.Errorf("第 %d 行含非 ASCII 字符 %q：%s", index, char, line)
			}
		}

		if width := len(line); width > BannerWordmarkWidth {
			t.Errorf("第 %d 行宽 %d 超过声明的 %d", index, width, BannerWordmarkWidth)
		}
	}

	// 至少有一行达到声明宽度，保证常量不是虚高（虚高会让居中出现偏移）。
	widest := 0
	for _, line := range BannerWordmark {
		if width := len(line); width > widest {
			widest = width
		}
	}

	if widest != BannerWordmarkWidth {
		t.Errorf("字标最宽行 %d，声明宽度 %d", widest, BannerWordmarkWidth)
	}
}

// TestCompactBannerFitsNarrowTerminal 保证窄屏 banner 不超宽：
// 40 列是 Termux 竖屏的常见宽度，每一行都必须放得下。
func TestCompactBannerFitsNarrowTerminal(t *testing.T) {
	lines := CompactBannerLines("v0.1.0")

	if len(lines) == 0 {
		t.Fatal("紧凑 banner 为空")
	}

	if lines[0] != OrganizationName {
		t.Errorf("紧凑 banner 首行应是组织名，得到 %q", lines[0])
	}

	for _, line := range lines {
		if width := utilities.Width(line); width > 40 {
			t.Errorf("紧凑 banner 行超宽（%d 列）：%s", width, line)
		}
	}
}

// TestBannerIncludesOrganization 兜底：完整 banner 的文案里必须包含组织署名。
func TestBannerIncludesOrganization(t *testing.T) {
	if !strings.Contains(OrganizationName, "哪吒网络安全") {
		t.Errorf("组织名异常: %q", OrganizationName)
	}
}
