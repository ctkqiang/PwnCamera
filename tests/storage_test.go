package tests

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

// TestRtspKnowledgeBaseLoads 是所有功能的前置契约：内建 YAML 必须能解析。
// 上游数据曾出现重复键（PyYAML 容忍、yaml.v3 报错），因此这里显式
// 断言厂商数量足够、关键字段完整，避免坏数据静默变成「零厂商」。
func TestRtspKnowledgeBaseLoads(t *testing.T) {
	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		t.Fatalf("RTSP 知识库解析失败: %v", err)
	}

	if len(knowledge.Vendors) < 400 {
		t.Fatalf("厂商档案数量异常: %d（期望 400+）", len(knowledge.Vendors))
	}

	if len(knowledge.Ports) == 0 {
		t.Fatal("端口表为空")
	}

	if len(knowledge.CommonPaths) == 0 {
		t.Fatal("通用路径为空")
	}

	if len(knowledge.CommonCreds.Usernames) == 0 || len(knowledge.CommonCreds.Passwords) == 0 {
		t.Fatal("通用凭据为空")
	}

	for _, vendor := range knowledge.Vendors {
		if strings.TrimSpace(vendor.Name) == "" {
			t.Fatal("存在空名称的厂商条目")
		}

		if vendor.Paths.TCP == nil || vendor.Paths.UDP == nil {
			t.Fatalf("厂商 %s 的 paths 未归一化", vendor.Name)
		}

		if vendor.Creds.Usernames == nil || vendor.Creds.Passwords == nil {
			t.Fatalf("厂商 %s 的 creds 未归一化", vendor.Name)
		}
	}

	// 554 是事实标准端口，必须在内建端口表里。
	found := false
	for _, port := range knowledge.Ports {
		if port == 554 {
			found = true
			break
		}
	}

	if !found {
		t.Error("端口表缺少 554")
	}
}

func TestFindVendorEntry(t *testing.T) {
	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		t.Fatalf("RTSP 知识库解析失败: %v", err)
	}

	// 精确匹配（大小写不敏感）。
	entry := storage.FindVendorEntry("Hikvision", knowledge)
	if entry == nil {
		t.Fatal("应能匹配 Hikvision")
	}

	entry = storage.FindVendorEntry("hikvision", knowledge)
	if entry == nil {
		t.Fatal("应能忽略大小写匹配 hikvision")
	}

	// 归一化匹配：忽略空格与连字符。
	entry = storage.FindVendorEntry("2n  helios", knowledge)
	if entry == nil {
		t.Fatal("应能归一化匹配 '2n  helios'")
	}

	// 不存在的厂商返回 nil。
	if entry := storage.FindVendorEntry("definitely-not-a-vendor", knowledge); entry != nil {
		t.Errorf("不应匹配不存在的厂商，得到 %s", entry.Name)
	}

	if entry := storage.FindVendorEntry("", knowledge); entry != nil {
		t.Error("空厂商名不应匹配")
	}
}

func TestIdentifyVendorFromBanner(t *testing.T) {
	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		t.Fatalf("RTSP 知识库解析失败: %v", err)
	}

	// 用知识库里真实注册的标记做端到端断言。
	// 注意：部分厂商（含 Hikvision）的 banners 表是空的——它们的设备
	// 不回 Server 头，或回的是通用串，因此这里选 Hipcam 这个有标记的厂商。
	vendor := storage.IdentifyVendorFromBanner("Hipcam RealServer/V1.0", knowledge)
	if vendor != "Hipcam" {
		t.Fatalf("应能从横幅识别 Hipcam，得到 %q", vendor)
	}

	// 大小写不敏感。
	if vendor := storage.IdentifyVendorFromBanner("hipcam realserver", knowledge); vendor != "Hipcam" {
		t.Errorf("应忽略大小写，得到 %q", vendor)
	}

	// 无关横幅不应误报。
	if vendor := storage.IdentifyVendorFromBanner("nginx/1.24.0", knowledge); vendor != "" {
		t.Errorf("nginx 横幅不应识别为摄像头厂商，得到 %s", vendor)
	}

	if vendor := storage.IdentifyVendorFromBanner("", knowledge); vendor != "" {
		t.Error("空横幅不应识别厂商")
	}
}

func TestAllVendorsSorted(t *testing.T) {
	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		t.Fatalf("RTSP 知识库解析失败: %v", err)
	}

	vendors := storage.AllVendors(knowledge)
	if len(vendors) == 0 {
		t.Fatal("厂商清单为空")
	}

	for index := 1; index < len(vendors); index++ {
		if vendors[index] < vendors[index-1] {
			t.Fatalf("厂商清单未排序: %q 在 %q 之后", vendors[index], vendors[index-1])
		}

		if vendors[index] == vendors[index-1] {
			t.Fatalf("厂商清单有重复: %q", vendors[index])
		}
	}
}

func TestAllPathsForProtocol(t *testing.T) {
	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		t.Fatalf("RTSP 知识库解析失败: %v", err)
	}

	tcpPaths := storage.AllPaths(knowledge, "tcp")
	udpPaths := storage.AllPaths(knowledge, "udp")

	if len(tcpPaths) <= len(knowledge.CommonPaths) {
		t.Error("TCP 路径应包含厂商路径，数量应大于通用路径")
	}

	// UDP 路径通常远少于 TCP，这是固件现实，不是 bug。
	if len(udpPaths) >= len(tcpPaths) {
		t.Logf("提示：UDP 路径数 %d 不小于 TCP %d，检查知识库是否异常", len(udpPaths), len(tcpPaths))
	}
}

func TestOnvifKnowledgeBaseLoads(t *testing.T) {
	knowledge, err := storage.LoadOnvifKnowledgeBase()
	if err != nil {
		t.Fatalf("ONVIF 知识库解析失败: %v", err)
	}

	if len(knowledge.Ports) == 0 {
		t.Fatal("ONVIF 端口表为空")
	}

	if len(knowledge.Usernames) == 0 || len(knowledge.Passwords) == 0 {
		t.Fatal("ONVIF 凭据表为空")
	}

	// 出厂弱口令 admin/admin 必须在表里，否则说明数据被截断。
	found := false
	for _, username := range knowledge.Usernames {
		if username == "admin" {
			found = true
			break
		}
	}

	if !found {
		t.Error("用户名表缺少 admin")
	}
}

func TestMotdLoads(t *testing.T) {
	messages, err := storage.LoadMotd()
	if err != nil {
		t.Fatalf("MOTD 解析失败: %v", err)
	}

	if len(messages) == 0 {
		t.Fatal("MOTD 为空")
	}

	for _, message := range messages {
		if strings.TrimSpace(message) == "" {
			t.Error("MOTD 含空行")
		}
	}

	if storage.RandomMotd() == "" {
		t.Error("RandomMotd 不应返回空串")
	}
}

func TestCacheRoundTrip(t *testing.T) {
	// 用临时 HOME 隔离测试，绝不碰真实 ~/.pwncamera。
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)

	if !storage.IsFirstRun() {
		t.Fatal("临时目录应被视为首次运行")
	}

	if _, err := storage.EnsureRuntimeDirs(); err != nil {
		t.Fatalf("创建运行期目录失败: %v", err)
	}

	if storage.IsFirstRun() {
		t.Fatal("目录已创建，不应再是首次运行")
	}

	host := "192.168.1.10"

	storage.UpsertOnvifSuccess(host, model.OnvifAuth{
		Host:     host,
		Port:     8000,
		Username: "admin",
		Password: "admin123",
	}, "Hikvision", []string{"rtsp://admin:admin123@192.168.1.10:554/Streaming/Channels/101"})

	document := storage.LoadTarget(host)
	if document == nil {
		t.Fatal("缓存应能读回")
	}

	if !document.Onvif.Supported {
		t.Error("ONVIF supported 未置位")
	}

	if document.Onvif.Port != 8000 {
		t.Errorf("ONVIF 端口 = %d，期望 8000", document.Onvif.Port)
	}

	if document.Onvif.Manufacturer != "Hikvision" {
		t.Errorf("厂商 = %q，期望 Hikvision", document.Onvif.Manufacturer)
	}

	if document.Onvif.Auth == nil || document.Onvif.Auth.Username != "admin" {
		t.Error("ONVIF 凭据未正确落盘")
	}

	auth := storage.CachedOnvifAuth(document)
	if auth == nil || auth.Port != 8000 {
		t.Fatalf("CachedOnvifAuth 解析错误: %#v", auth)
	}

	// RTSP 成功条目。
	storage.UpsertRtspSuccess(host, model.RtspAttempt{
		Host:     host,
		Port:     554,
		Path:     "/Streaming/Channels/101",
		Username: "admin",
		Password: "admin123",
		Protocol: "tcp",
		URL:      "rtsp://admin:admin123@192.168.1.10:554/Streaming/Channels/101",
	})

	document = storage.LoadTarget(host)
	rtspAuth := storage.CachedRtspAuth(document)

	if rtspAuth == nil {
		t.Fatal("CachedRtspAuth 应返回条目")
	}

	if rtspAuth.Path != "/Streaming/Channels/101" {
		t.Errorf("路径 = %q", rtspAuth.Path)
	}

	// 通道缓存。
	storage.UpsertRtspChannels(host, []model.CacheChannel{
		{Channel: 101, Port: 554, Path: "/Streaming/Channels/101", Protocol: "tcp", URL: "rtsp://x/101"},
		{Channel: 101, Port: 554, Path: "/dup", Protocol: "tcp", URL: "rtsp://dup"},
		{Channel: 102, Port: 554, Path: "/Streaming/Channels/102", Protocol: "tcp", URL: "rtsp://x/102"},
	})

	channels := storage.CachedRtspChannels(storage.LoadTarget(host))
	if len(channels) != 2 {
		t.Fatalf("通道应去重为 2 条，得到 %d", len(channels))
	}

	// 缓存文件权限应为 0600：里面是设备口令。
	// Windows 的权限模型与 POSIX 不同（os.Chmod 只影响只读位），跳过断言。
	if runtime.GOOS != "windows" {
		info, err := os.Stat(storage.CachePath(host))
		if err != nil {
			t.Fatalf("缓存文件不存在: %v", err)
		}

		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("缓存文件权限 = %o，期望 600", mode)
		}
	}

	// 计数与清理。
	if count := storage.CountEntries(); count != 1 {
		t.Errorf("缓存条目数 = %d，期望 1", count)
	}

	if deleted := storage.ClearAll(); deleted != 1 {
		t.Errorf("删除数 = %d，期望 1", deleted)
	}

	if count := storage.CountEntries(); count != 0 {
		t.Errorf("清理后仍有 %d 条缓存", count)
	}
}

func TestCacheSanitizesHostFilenames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)

	// 含非法文件名字符的主机名应被压平，且不逃出缓存目录。
	path := storage.CachePath("evil/../../etc/passwd")
	expectedDirectory := filepath.Join(home, ".pwncamera", "cache")

	if directory := filepath.Dir(path); directory != expectedDirectory {
		t.Errorf("缓存路径逃逸: %s（期望在 %s 下）", path, expectedDirectory)
	}

	// 分隔符被替换成下划线，名称里再没有任何路径分隔符。
	base := filepath.Base(path)
	if strings.ContainsAny(base, `\/`) {
		t.Errorf("文件名仍含路径分隔符: %s", base)
	}

	if !strings.HasSuffix(base, ".yaml") {
		t.Errorf("缓存文件名缺少扩展名: %s", base)
	}
}

func TestRuntimePathsAreScoped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)

	runtime := storage.Runtime()
	root := filepath.Join(home, ".pwncamera")

	if runtime.Root != root {
		t.Errorf("Root = %q，期望 %q", runtime.Root, root)
	}

	for _, path := range []string{runtime.Cache, runtime.Recordings, runtime.Snapshots, runtime.Reports} {
		if filepath.Dir(path) != root {
			t.Errorf("子目录 %q 不在 Root 下", path)
		}
	}

	// 自动命名应落在对应目录内。
	recording, automatic := storage.ResolveRecordingPath("cam.local", "")
	if !automatic {
		t.Error("空文件名应自动命名")
	}

	if filepath.Dir(recording) != runtime.Recordings {
		t.Errorf("录像路径 = %q，应在 %q 下", recording, runtime.Recordings)
	}

	if filepath.Ext(recording) != ".mp4" {
		t.Errorf("录像扩展名 = %q", filepath.Ext(recording))
	}

	snapshot, automatic := storage.ResolveSnapshotPath("cam.local", "auto")
	if !automatic || filepath.Dir(snapshot) != runtime.Snapshots {
		t.Errorf("快照路径异常: %q", snapshot)
	}

	// 绝对路径应被尊重。用 TempDir 拼出来，Windows 上才是真正的绝对路径
	// （"/tmp/x" 在 Windows 里没有盘符，filepath.IsAbs 返回 false）。
	absoluteOutput := filepath.Join(t.TempDir(), "out.mp4")

	absolute, _ := storage.ResolveRecordingPath("cam.local", absoluteOutput)
	if absolute != absoluteOutput {
		t.Errorf("绝对路径被改写: %q", absolute)
	}
}
