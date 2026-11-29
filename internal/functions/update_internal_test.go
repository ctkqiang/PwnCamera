// update_internal_test.go 覆盖升级流程里的纯逻辑：资产名推导、
// 版本比较、资产匹配。
//
// 这些函数不碰网络与文件系统，正是最该被单测钉住的部分——发布命名
// 规则一旦和 CI 不一致，用户端 update 会「找不到资产」，而这类错误
// 只有真正发版时才会暴露。
package functions

import (
	"runtime"
	"testing"
)

func TestAssetNameFor(t *testing.T) {
	cases := []struct {
		goos    string
		goarch  string
		version string
		want    string
	}{
		{"darwin", "arm64", "0.1.2", "pwncamera_0.1.2_darwin_arm64.tar.gz"},
		{"linux", "amd64", "1.0.0", "pwncamera_1.0.0_linux_amd64.tar.gz"},
		{"windows", "amd64", "1.0.0", "pwncamera_1.0.0_windows_amd64.zip"},
		{"android", "arm64", "0.3.0", "pwncamera_0.3.0_android_arm64.tar.gz"},
		// GOARCH=arm 在发布侧统一打成 armv7
		{"linux", "arm", "0.3.0", "pwncamera_0.3.0_linux_armv7.tar.gz"},
	}

	for _, testCase := range cases {
		got := assetNameFor(testCase.goos, testCase.goarch, testCase.version)
		if got != testCase.want {
			t.Errorf("assetNameFor(%s,%s,%s) = %q，期望 %q",
				testCase.goos, testCase.goarch, testCase.version, got, testCase.want)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		left  string
		right string
		want  int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.1", -1},
		{"2.0.0", "1.9.9", 1},
		{"v0.2.0", "0.1.9", 1},
		{"0.10.0", "0.9.0", 1}, // 逐段数字比较，不是字符串比较
		{"1.2", "1.2.0", 0},
	}

	for _, testCase := range cases {
		if got := compareVersions(testCase.left, testCase.right); got != testCase.want {
			t.Errorf("compareVersions(%q,%q) = %d，期望 %d",
				testCase.left, testCase.right, got, testCase.want)
		}
	}
}

func TestAtoiSafe(t *testing.T) {
	cases := map[string]int{
		"123":       123,
		"":          0,
		"abc":       0,
		"12beta":    12,
		"0":         0,
		"999999999": 999999999,
	}

	for input, want := range cases {
		if got := atoiSafe(input); got != want {
			t.Errorf("atoiSafe(%q) = %d，期望 %d", input, got, want)
		}
	}
}

func TestFindAssetAndPlatformFallback(t *testing.T) {
	info := &release{TagName: "v0.2.0"}
	info.Assets = []releaseAsset{
		{Name: "pwncamera_0.2.0_linux_amd64.tar.gz", URL: "https://example.invalid/linux"},
		{Name: "pwncamera_0.2.0_windows_amd64.zip", URL: "https://example.invalid/win"},
		{Name: "pwncamera_0.2.0_checksums.txt", URL: "https://example.invalid/sums"},
	}

	if _, ok := findAsset(info, "pwncamera_0.2.0_linux_amd64.tar.gz"); !ok {
		t.Error("精确匹配应命中 linux 资产")
	}

	if _, ok := findAsset(info, "pwncamera_9.9.9_linux_amd64.tar.gz"); ok {
		t.Error("不存在的资产不应命中")
	}

	// 平台兜底匹配：名字里同时含 _os_ 与 _arch.
	asset, ok := findAssetByPlatform(info, "linux", "amd64")
	if !ok || asset.URL != "https://example.invalid/linux" {
		t.Errorf("平台兜底匹配失败: %#v", asset)
	}

	if _, ok := findAssetByPlatform(info, "darwin", "arm64"); ok {
		t.Error("不存在的平台不应命中")
	}
}

// TestCurrentPlatformAssetMatches 保证当前运行平台的资产名可推导，
// 避免本地验证成功但发布侧命名对不上。
func TestCurrentPlatformAssetMatches(t *testing.T) {
	name := assetNameFor(runtime.GOOS, runtime.GOARCH, "0.2.0")

	if name == "" || name == "pwncamera_0.2.0__" {
		t.Fatalf("当前平台资产名异常: %q", name)
	}

	t.Logf("当前平台资产: %s", name)
}
