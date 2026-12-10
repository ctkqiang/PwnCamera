// update_internal_test.go 覆盖升级流程里的纯逻辑：资产名推导、
// 版本比较、资产匹配。
//
// 这些函数不碰网络与文件系统，正是最该被单测钉住的部分——发布命名
// 规则一旦和 CI 不一致，用户端 update 会「找不到资产」，而这类错误
// 只有真正发版时才会暴露。
package tests

import (
	. "github.com/ctkqiang/pwncamera/internal/functions"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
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
		got := AssetNameFor(testCase.goos, testCase.goarch, testCase.version)
		if got != testCase.want {
			t.Errorf("assetNameFor(%s,%s,%s) = %q，期望 %q",
				testCase.goos, testCase.goarch, testCase.version, got, testCase.want)
		}
	}
}

func TestFindAssetAndPlatformFallback(t *testing.T) {
	Info := &Release{TagName: "v0.2.0"}
	Info.Assets = []ReleaseAsset{
		{Name: "pwncamera_0.2.0_linux_amd64.tar.gz", URL: "https://example.invalid/linux"},
		{Name: "pwncamera_0.2.0_windows_amd64.zip", URL: "https://example.invalid/win"},
		{Name: "pwncamera_0.2.0_checksums.txt", URL: "https://example.invalid/sums"},
	}

	if _, ok := FindAsset(Info, "pwncamera_0.2.0_linux_amd64.tar.gz"); !ok {
		t.Error("精确匹配应命中 linux 资产")
	}

	if _, ok := FindAsset(Info, "pwncamera_9.9.9_linux_amd64.tar.gz"); ok {
		t.Error("不存在的资产不应命中")
	}

	// 平台兜底匹配：名字里同时含 _os_ 与 _arch.
	asset, ok := FindAssetByPlatform(Info, "linux", "amd64")
	if !ok || asset.URL != "https://example.invalid/linux" {
		t.Errorf("平台兜底匹配失败: %#v", asset)
	}

	if _, ok := FindAssetByPlatform(Info, "darwin", "arm64"); ok {
		t.Error("不存在的平台不应命中")
	}
}

// TestCurrentPlatformAssetMatches 保证当前运行平台的资产名可推导，
// 避免本地验证成功但发布侧命名对不上。
func TestCurrentPlatformAssetMatches(t *testing.T) {
	name := AssetNameFor(runtime.GOOS, runtime.GOARCH, "0.2.0")

	if name == "" || name == "pwncamera_0.2.0__" {
		t.Fatalf("当前平台资产名异常: %q", name)
	}

	t.Logf("当前平台资产: %s", name)
}

func TestParseUpdateOptions(t *testing.T) {
	options, _, err := ParseUpdateOptions(nil)
	if err != nil {
		t.Fatalf("默认参数报错: %v", err)
	}

	if options.CheckOnly || options.Force || options.JSON || options.TargetVersion != "" {
		t.Errorf("默认值异常: %+v", options)
	}

	options, _, err = ParseUpdateOptions([]string{"--check", "--json", "--force", "--version", "0.2.0"})
	if err != nil {
		t.Fatalf("合法参数报错: %v", err)
	}

	if !options.CheckOnly || !options.JSON || !options.Force {
		t.Errorf("布尔开关未生效: %+v", options)
	}

	// 不带 v 的版本号应自动补 v：GitHub tag 统一带 v。
	if options.TargetVersion != "v0.2.0" {
		t.Errorf("目标版本 = %q，期望 v0.2.0", options.TargetVersion)
	}

	if _, _, err := ParseUpdateOptions([]string{"--version"}); err == nil {
		t.Error("--version 缺少值应报错")
	}
}

func TestReleaseAPIBaseOverride(t *testing.T) {
	t.Setenv("PWNCAMERA_RELEASE_API", "http://127.0.0.1:9/custom/")

	if got := ReleaseAPIBase(); got != "http://127.0.0.1:9/custom" {
		t.Errorf("releaseAPIBase() = %q", got)
	}

	t.Setenv("PWNCAMERA_RELEASE_API", "")
	if got := ReleaseAPIBase(); got != DefaultReleaseAPI {
		t.Errorf("默认值 = %q，期望 %q", got, DefaultReleaseAPI)
	}
}

// TestFetchReleaseAgainstServer 用本地 HTTP 服务器验证 release JSON 的解析，
// 同时覆盖「latest」与「指定 tag」两个 endpoint。
func TestFetchReleaseAgainstServer(t *testing.T) {
	var requestedPaths []string

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestedPaths = append(requestedPaths, request.URL.Path)

		if request.URL.Path == "/releases/tags/v9.9.9" || request.URL.Path == "/releases/latest" {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{
				"tag_name": "v9.9.9",
				"html_url": "https://example.invalid/releases/v9.9.9",
				"assets": [
					{"name": "pwncamera_9.9.9_linux_amd64.tar.gz", "browser_download_url": "https://example.invalid/bin", "size": 123},
					{"name": "pwncamera_9.9.9_checksums.txt", "browser_download_url": "https://example.invalid/sums", "size": 80}
				]
			}`))
			return
		}

		http.NotFound(writer, request)
	}))
	defer server.Close()

	t.Setenv("PWNCAMERA_RELEASE_API", server.URL)

	Info, err := FetchRelease("")
	if err != nil {
		t.Fatalf("fetchRelease(latest) 报错: %v", err)
	}

	if Info.TagName != "v9.9.9" || len(Info.Assets) != 2 {
		t.Fatalf("解析结果异常: %+v", Info)
	}

	if _, err := FetchRelease("v9.9.9"); err != nil {
		t.Fatalf("fetchRelease(tag) 报错: %v", err)
	}

	if _, err := FetchRelease("v0.0.1"); err == nil {
		t.Error("不存在的 tag 应报错")
	}

	joined := strings.Join(requestedPaths, ",")
	for _, fragment := range []string{"/releases/latest", "/releases/tags/v9.9.9", "/releases/tags/v0.0.1"} {
		if !strings.Contains(joined, fragment) {
			t.Errorf("没有请求 %q，实际: %s", fragment, joined)
		}
	}
}

func TestUpdateCheckCacheRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)

	// 没有缓存时读取应返回 false，而不是报错。
	if _, ok := ReadUpdateCheck(); ok {
		t.Fatal("初始状态不应有缓存")
	}

	State := UpdateCheckState{
		CheckedAt: time.Now().UTC().Truncate(time.Second),
		Latest:    "v9.9.9",
		Current:   "v0.1.0",
	}

	WriteUpdateCheck(State)

	loaded, ok := ReadUpdateCheck()
	if !ok {
		t.Fatal("缓存写入后应能读回")
	}

	if loaded.Latest != State.Latest || loaded.Current != State.Current {
		t.Errorf("缓存内容不一致: %+v vs %+v", loaded, State)
	}

	if !loaded.CheckedAt.Equal(State.CheckedAt) {
		t.Errorf("时间不一致: %v vs %v", loaded.CheckedAt, State.CheckedAt)
	}

	// 缓存文件必须落在 PWNCAMERA_HOME 下，且权限为 0600。
	path := UpdateCheckPath()
	if !strings.HasPrefix(path, home) {
		t.Errorf("缓存路径不在 HOME 下: %s", path)
	}

	if runtime.GOOS != "windows" {
		Info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("缓存文件不存在: %v", err)
		}

		if mode := Info.Mode().Perm(); mode != 0o600 {
			t.Errorf("缓存权限 = %o，期望 600", mode)
		}
	}
}

// TestRefreshUpdateCheck 验证后台检查会把最新 tag 写进缓存。
func TestRefreshUpdateCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"tag_name":"v1.2.3","html_url":"https://example.invalid","assets":[]}`))
	}))
	defer server.Close()

	t.Setenv("PWNCAMERA_RELEASE_API", server.URL)

	RefreshUpdateCheck("v1.0.0")

	State, ok := ReadUpdateCheck()
	if !ok {
		t.Fatal("刷新后应写入缓存")
	}

	if State.Latest != "v1.2.3" || State.Current != "v1.0.0" {
		t.Errorf("缓存内容异常: %+v", State)
	}

	if time.Since(State.CheckedAt) > time.Minute {
		t.Errorf("检查时间异常: %v", State.CheckedAt)
	}
}

func TestGoInstallSpec(t *testing.T) {
	cases := map[string]string{
		"":         "github.com/ctkqiang/pwncamera@latest",
		"v0.2.0":   "github.com/ctkqiang/pwncamera@v0.2.0",
		"0.2.0":    "github.com/ctkqiang/pwncamera@v0.2.0",
		"v0.2.0\n": "github.com/ctkqiang/pwncamera@v0.2.0",
	}

	for input, want := range cases {
		if got := GoInstallSpec(input); got != want {
			t.Errorf("goInstallSpec(%q) = %q，期望 %q", input, got, want)
		}
	}
}

func TestParseUpdateOptionsViaGo(t *testing.T) {
	options, _, err := ParseUpdateOptions([]string{"--via-go"})
	if err != nil {
		t.Fatalf("--via-go 解析失败: %v", err)
	}

	if !options.ViaGo {
		t.Error("--via-go 未生效")
	}

	options, _, err = ParseUpdateOptions([]string{"--via-go", "--version", "0.2.0"})
	if err != nil {
		t.Fatalf("组合参数解析失败: %v", err)
	}

	if !options.ViaGo || options.TargetVersion != "v0.2.0" {
		t.Errorf("组合参数异常: %+v", options)
	}
}

// TestParseUpdateOptionsHelpStops 回归测试：`update --help` 只能打印帮助，
// 不能让 Update 继续执行——否则它会真的下载并替换正在运行的二进制。
func TestParseUpdateOptionsHelpStops(t *testing.T) {
	_, done, err := ParseUpdateOptions([]string{"--help"})
	if err != nil {
		t.Fatalf("--help 不应报错: %v", err)
	}

	if !done {
		t.Fatal("--help 应返回 done=true，避免继续执行更新")
	}
}
