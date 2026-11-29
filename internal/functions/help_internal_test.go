// help_internal_test.go 钉住帮助渲染的两个易错点：
//   - 两列行的拆分规则（标签 / 描述），它决定了 usage 文本如何对齐；
//   - 版本号归一化（v 前缀、+dirty 后缀），它决定了 banner 与 version
//     命令展示是否稳定。
package functions

import (
	"strings"
	"testing"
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
		label, description, ok := splitUsageItem(testCase.line)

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
	version := displayVersion()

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

	for _, group := range helpGroups {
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
		"scan", "discover", "onvif", "rtsp",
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
		usage, ok := topicUsage(topic)
		if !ok {
			t.Errorf("主题 %q 没有用法文本", topic)
			continue
		}

		if !strings.HasPrefix(strings.TrimSpace(usage), "用法:") {
			t.Errorf("主题 %q 的用法文本缺少「用法:」开头", topic)
		}
	}
}
