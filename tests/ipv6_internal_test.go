// ipv6_internal_test.go 覆盖 IPv6 支持的三条关键链路：
//   - 目标校验：裸地址与方括号写法都要接受，返回统一为裸地址；
//   - 网段展开：紧凑 CIDR 可扫、过宽网段必须带提示地拒绝；
//   - 排序：v4 → v6 → 主机名的分族顺序，混排时输出不跳动。
package tests

import (
	. "github.com/ctkqiang/pwncamera/internal/functions"
	"strings"
	"testing"
)

// TestValidateTargetIPv6 校验 IPv6 的两种书写形式与拒绝路径。
func TestValidateTargetIPv6(t *testing.T) {
	cases := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{"2001:db8::1", "2001:db8::1", false},
		{"[2001:db8::1]", "2001:db8::1", false}, // 方括号剥掉，返回裸地址
		{"::1", "::1", false},
		{"fe80::1%en0", "", true},               // zone 后缀拒绝（扫描拿不到 zone）
		{"2001:db8:::1", "", true},              // 三个冒号是笔误
		{"2001:db8::1.", "", true},              // 尾点拒绝
		{"192.168.1.10", "192.168.1.10", false}, // IPv4 行为不变
		{"cam-301", "cam-301", false},           // 主机名行为不变
		{"", "", true},
	}

	for _, testCase := range cases {
		got, err := ValidateTarget(testCase.input)

		if testCase.wantErr {
			if err == nil {
				t.Errorf("ValidateTarget(%q) 应报错，得到 %q", testCase.input, got)
			}
			continue
		}

		if err != nil {
			t.Errorf("ValidateTarget(%q) 报错: %v", testCase.input, err)
			continue
		}

		if got != testCase.want {
			t.Errorf("ValidateTarget(%q) = %q，期望 %q", testCase.input, got, testCase.want)
		}
	}
}

// TestSweepHostsIPv6Tight 紧凑 IPv6 网段应展开主机位，
// 跳过子网路由器任播地址（偏移 0），末位地址可用（v6 无广播）。
func TestSweepHostsIPv6Tight(t *testing.T) {
	hosts, label, err := SweepHosts("2001:db8::/126", "")
	if err != nil {
		t.Fatalf("紧凑 v6 网段不应报错: %v", err)
	}

	if label != "2001:db8::/126" {
		t.Errorf("标签错误: %q", label)
	}

	// /126 = 4 个地址：跳过 ::0（任播），剩下 3 个。
	want := []string{"2001:db8::1", "2001:db8::2", "2001:db8::3"}
	if len(hosts) != len(want) {
		t.Fatalf("应有 %d 台主机，实际 %d: %v", len(want), len(hosts), hosts)
	}

	for index, host := range want {
		if hosts[index] != host {
			t.Errorf("第 %d 个地址 = %q，期望 %q", index, hosts[index], host)
		}
	}
}

// TestSweepHostsIPv6Single 单个 v6 地址只扫这一台。
func TestSweepHostsIPv6Single(t *testing.T) {
	hosts, label, err := SweepHosts("2001:db8::10", "")
	if err != nil {
		t.Fatalf("单 v6 地址不应报错: %v", err)
	}

	if len(hosts) != 1 || hosts[0] != "2001:db8::10" {
		t.Errorf("单地址应只返回自身: %v", hosts)
	}

	if label != "2001:db8::10" {
		t.Errorf("标签错误: %q", label)
	}
}

// TestSweepHostsIPv6TooWide 过宽的 v6 网段必须拒绝，
// 且错误信息要给出可执行的下一步（收紧到 /118）。
func TestSweepHostsIPv6TooWide(t *testing.T) {
	_, _, err := SweepHosts("2001:db8:1::/64", "")
	if err == nil {
		t.Fatal("/64 无法枚举，应报错")
	}

	if !strings.Contains(err.Error(), "/118") {
		t.Errorf("错误信息应提示 /118 收紧方案，实际: %v", err)
	}
}

// TestSortHostsFamilyOrder 分族排序：v4 在前、v6 居中、主机名最后，
// 同族内按字节比较（不是字典序）。
func TestSortHostsFamilyOrder(t *testing.T) {
	hosts := []string{
		"cam-a",         // 主机名最后
		"2001:db8::2",   // v6
		"192.168.1.100", // v4
		"2001:db8::1",
		"192.168.1.9", // 字典序会排在 .100 前面，字节序不会
		"fe80::1",     // v6 内部按字节排
	}

	SortHosts(hosts)

	want := []string{
		"192.168.1.9",
		"192.168.1.100",
		"2001:db8::1",
		"2001:db8::2",
		"fe80::1", // 字节序：0x20(2001) < 0xfe(fe80)
		"cam-a",
	}

	if strings.Join(hosts, ",") != strings.Join(want, ",") {
		t.Errorf("排序错误:\n得到 %v\n期望 %v", hosts, want)
	}
}

// TestHostLessMixedFamilies 主机名与 IP 混排时不得 panic，
// 且任何 IP 都排在主机名之前。
func TestHostLessMixedFamilies(t *testing.T) {
	if HostLess("zzz-host", "10.0.0.1") {
		t.Error("主机名不应排在 IP 之前")
	}

	if HostLess("10.0.0.1", "2001:db8::1") != true {
		t.Error("IPv4 应排在 IPv6 之前")
	}
}

// TestCrackUsageRegistered crack 必须出现在帮助主题与用法映射里，
// 否则 `pwncamera help crack` 会落空。
func TestCrackUsageRegistered(t *testing.T) {
	usage, ok := TopicUsage("crack")
	if !ok || !strings.HasPrefix(strings.TrimSpace(usage), "用法:") {
		t.Fatalf("crack 缺少用法文本: ok=%v", ok)
	}

	if !strings.Contains(strings.Join(helpCommandSignatures(), " "), "crack") {
		t.Error("crack 未出现在 helpGroups 中")
	}
}

// helpCommandSignatures 汇总所有分组里的命令签名。
func helpCommandSignatures() []string {
	signatures := make([]string, 0, 32)

	for _, group := range HelpGroups {
		for _, command := range group.Commands {
			signatures = append(signatures, command.Signature)
		}
	}

	return signatures
}
