package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
	"github.com/ctkqiang/pwncamera/internal/webui"
)

// webTestCameras 是测试用的两条摄像头：一条可抓拍、一条离线元数据。
func webTestCameras() []pubcam.Camera {
	return []pubcam.Camera{
		{
			ID:          "2701",
			ProviderID:  "sg",
			Region:      "Singapore",
			Provider:    "LTA / Data.gov.sg",
			Name:        "LTA Camera 2701",
			Latitude:    1.44702,
			Longitude:   103.77165,
			HasCoords:   true,
			SnapshotURL: "https://images.example/2701.jpg",
			Available:   true,
		},
		{
			ID:           "9999",
			ProviderID:   "sg",
			Region:       "Singapore",
			Provider:     "LTA / Data.gov.sg",
			Name:         "Offline Camera",
			Available:    false,
			MetadataOnly: true,
		},
	}
}

func webTestOptions(fetchCalls *int32, snapCalls *int32) webui.Options {
	return webui.Options{
		Provider: "sg",
		Addr:     "127.0.0.1:0",
		Refresh:  2 * time.Second,
		Fetch: func(_ context.Context, opts pubcam.FetchOptions) (*pubcam.FetchResult, error) {
			if fetchCalls != nil {
				atomic.AddInt32(fetchCalls, 1)
			}
			info, _ := pubcam.LookupProvider("sg")
			return &pubcam.FetchResult{
				Provider:   info,
				Cameras:    webTestCameras(),
				TotalCount: 2,
				Warnings:   []string{"demo warning"},
			}, nil
		},
		Snapshot: func(_ context.Context, cam pubcam.Camera, _ time.Duration) (*pubcam.Snapshot, error) {
			if snapCalls != nil {
				atomic.AddInt32(snapCalls, 1)
			}
			return &pubcam.Snapshot{
				CameraID:    cam.ID,
				ProviderID:  cam.ProviderID,
				ContentType: "image/jpeg",
				Data:        []byte("FAKE-JPEG-DATA"),
			}, nil
		},
	}
}

// TestWebDashboardIndex 首页应返回内联的单页看板，且模板变量已替换。
func TestWebDashboardIndex(t *testing.T) {
	server, err := webui.New(webTestOptions(nil, nil))
	if err != nil {
		t.Fatalf("webui.New 失败: %v", err)
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("首页状态码 = %d", recorder.Code)
	}

	body := recorder.Body.String()
	for _, fragment := range []string{"pwncamera", "实时看板", "refreshMs:", "provider: \"sg\"", `/api/cameras`} {
		if !strings.Contains(body, fragment) {
			t.Errorf("首页缺少 %q", fragment)
		}
	}

	// 不能引用任何外部 CDN / 脚本，离线也要能开。
	if strings.Contains(body, "https://cdn") || strings.Contains(body, "http://cdn") {
		t.Errorf("首页不应引用外部 CDN")
	}
}

// TestWebCamerasAPIAndFilters 校验清单接口、快照路径与查询过滤。
func TestWebCamerasAPIAndFilters(t *testing.T) {
	server, err := webui.New(webTestOptions(nil, nil))
	if err != nil {
		t.Fatalf("webui.New 失败: %v", err)
	}

	get := func(target string) webuiCamerasJSON {
		t.Helper()

		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))

		if recorder.Code != http.StatusOK {
			t.Fatalf("%s 状态码 = %d: %s", target, recorder.Code, recorder.Body.String())
		}

		var payload webuiCamerasJSON
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("%s 响应不是合法 JSON: %v", target, err)
		}

		return payload
	}

	all := get("/api/cameras?provider=sg")
	if len(all.Providers) != 1 || len(all.Providers[0].Cameras) != 2 {
		t.Fatalf("应返回 1 个源 2 条摄像头: %+v", all.Providers)
	}
	if all.Providers[0].LiveImageCnt != 1 {
		t.Errorf("live_image_count = %d，期望 1", all.Providers[0].LiveImageCnt)
	}
	if all.Providers[0].Cameras[0].SnapshotPath != "/api/snapshot/sg/2701" {
		t.Errorf("snapshot_path = %q", all.Providers[0].Cameras[0].SnapshotPath)
	}
	if all.Providers[0].Cameras[1].SnapshotPath != "" {
		t.Errorf("元数据点位不应有 snapshot_path: %q", all.Providers[0].Cameras[1].SnapshotPath)
	}
	if len(all.Providers[0].Warnings) != 1 {
		t.Errorf("warnings 应透传: %+v", all.Providers[0].Warnings)
	}

	filtered := get("/api/cameras?provider=sg&q=offline")
	if len(filtered.Providers[0].Cameras) != 1 || filtered.Providers[0].Cameras[0].ID != "9999" {
		t.Errorf("q=offline 应只剩 9999: %+v", filtered.Providers[0].Cameras)
	}

	available := get("/api/cameras?provider=sg&available=1")
	if len(available.Providers[0].Cameras) != 1 || available.Providers[0].Cameras[0].ID != "2701" {
		t.Errorf("available=1 应只剩 2701: %+v", available.Providers[0].Cameras)
	}

	limited := get("/api/cameras?provider=sg&limit=1")
	if len(limited.Providers[0].Cameras) != 1 {
		t.Errorf("limit=1 应只返回 1 条")
	}

	// 未知数据源是 400，而不是悄悄返回空列表。
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/cameras?provider=nope", nil))
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("未知数据源状态码 = %d，期望 400", recorder.Code)
	}
}

// webuiCamerasJSON 是 /api/cameras 在测试侧的最小结构。
type webuiCamerasJSON struct {
	RefreshMS int64 `json:"refresh_ms"`
	Providers []struct {
		ID           string          `json:"id"`
		Error        string          `json:"error"`
		Pending      bool            `json:"pending"`
		Warnings     []string        `json:"warnings"`
		LiveImageCnt int             `json:"live_image_count"`
		Cameras      []webuiCameraJS `json:"cameras"`
	} `json:"providers"`
}

type webuiCameraJS struct {
	ID           string `json:"id"`
	SnapshotPath string `json:"snapshot_path"`
}

// TestWebSnapshotProxyAndCache 校验快照代理、缓存合并与未知目标。
func TestWebSnapshotProxyAndCache(t *testing.T) {
	var fetchCalls, snapCalls int32
	server, err := webui.New(webTestOptions(&fetchCalls, &snapCalls))
	if err != nil {
		t.Fatalf("webui.New 失败: %v", err)
	}

	fetch := func(target string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		return recorder
	}

	first := fetch("/api/snapshot/sg/2701")
	if first.Code != http.StatusOK {
		t.Fatalf("快照状态码 = %d: %s", first.Code, first.Body.String())
	}
	if first.Body.String() != "FAKE-JPEG-DATA" {
		t.Errorf("快照正文 = %q", first.Body.String())
	}
	if contentType := first.Header().Get("Content-Type"); contentType != "image/jpeg" {
		t.Errorf("Content-Type = %q", contentType)
	}

	// TTL 内第二次请求：快照与清单都命中缓存，不再回源。
	second := fetch("/api/snapshot/sg/2701")
	if second.Code != http.StatusOK {
		t.Fatalf("第二次快照状态码 = %d", second.Code)
	}
	if atomic.LoadInt32(&snapCalls) != 1 {
		t.Errorf("TTL 内应只下载一次快照，实际 %d 次", snapCalls)
	}
	if atomic.LoadInt32(&fetchCalls) != 1 {
		t.Errorf("TTL 内应只拉取一次清单，实际 %d 次", fetchCalls)
	}

	// 未知摄像头 / 未知数据源 / 伪造 URL 一律 404。
	for _, target := range []string{
		"/api/snapshot/sg/nope",
		"/api/snapshot/nope/2701",
		"/api/snapshot/http%3A%2F%2Fevil.example/2701",
	} {
		if recorder := fetch(target); recorder.Code != http.StatusNotFound {
			t.Errorf("%s 状态码 = %d，期望 404", target, recorder.Code)
		}
	}

	// 元数据点位没有快照 URL：代理应回 502（上游无图），而不是 500。
	noShot := fetch("/api/snapshot/sg/9999")
	if noShot.Code != http.StatusOK && noShot.Code != http.StatusBadGateway {
		t.Errorf("无快照点位状态码 = %d", noShot.Code)
	}
}

// TestWebSourcesAndHealth 校验目录与存活探针。
func TestWebSourcesAndHealth(t *testing.T) {
	server, err := webui.New(webTestOptions(nil, nil))
	if err != nil {
		t.Fatalf("webui.New 失败: %v", err)
	}

	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/sources", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"providers"`) {
		t.Errorf("/api/sources 响应异常: %d %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"ok":true`) {
		t.Errorf("/healthz 响应异常: %d %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/no/such/path", nil))
	if recorder.Code != http.StatusNotFound {
		t.Errorf("未知路径应 404，实际 %d", recorder.Code)
	}
}

// TestParseWebOptions 覆盖 `pwncamera web` 的参数解析与校验。
func TestParseWebOptions(t *testing.T) {
	options, done, err := functions.ParseWebOptions(nil)
	if err != nil || done {
		t.Fatalf("默认参数不应报错: done=%v err=%v", done, err)
	}
	if options.Addr != webui.DefaultAddr {
		t.Errorf("默认监听地址 = %q，期望 %q", options.Addr, webui.DefaultAddr)
	}
	if options.Refresh != webui.DefaultRefresh {
		t.Errorf("默认刷新间隔 = %s", options.Refresh)
	}
	if options.Provider != "" {
		t.Errorf("默认数据源应为空（全部），实际 %q", options.Provider)
	}

	options, _, err = functions.ParseWebOptions([]string{"sg", "--refresh", "3", "--addr", "0.0.0.0:9000"})
	if err != nil {
		t.Fatalf("合法参数报错: %v", err)
	}
	if options.Provider != "sg" || options.Refresh != 3*time.Second || options.Addr != "0.0.0.0:9000" {
		t.Errorf("解析结果不符: %+v", options)
	}

	if _, _, err := functions.ParseWebOptions([]string{"all"}); err != nil {
		t.Errorf("all 应被接受: %v", err)
	}

	for _, bad := range [][]string{
		{"nosuchsource"},
		{"--refresh", "0"},
		{"--refresh", "301"},
		{"--limit", "-5"},
		{"--lat", "1.0"},
		{"--bbox", "bad-bbox"},
		{"sg", "hk"},
		{"--timeout", "0"},
	} {
		if _, _, err := functions.ParseWebOptions(bad); err == nil {
			t.Errorf("%v 应报错", bad)
		}
	}

	if _, done, err := functions.ParseWebOptions([]string{"--help"}); err != nil || !done {
		t.Errorf("--help 应打印帮助并返回 done，实际 done=%v err=%v", done, err)
	}
}

// TestWebSlowProviderReturnsPending 校验慢数据源的软截止：
// 超时的源先返回 pending，后台拉完后下一轮补齐，不让整页被 OSM 拖住。
func TestWebSlowProviderReturnsPending(t *testing.T) {
	release := make(chan struct{})

	server, err := webui.New(webui.Options{
		Provider:      "sg",
		Refresh:       2 * time.Second,
		FetchDeadline: 50 * time.Millisecond,
		Fetch: func(_ context.Context, _ pubcam.FetchOptions) (*pubcam.FetchResult, error) {
			<-release
			info, _ := pubcam.LookupProvider("sg")
			return &pubcam.FetchResult{Provider: info, Cameras: webTestCameras(), TotalCount: 2}, nil
		},
		Snapshot: func(_ context.Context, cam pubcam.Camera, _ time.Duration) (*pubcam.Snapshot, error) {
			return &pubcam.Snapshot{CameraID: cam.ID, ContentType: "image/jpeg", Data: []byte("X")}, nil
		},
	})
	if err != nil {
		t.Fatalf("webui.New 失败: %v", err)
	}

	get := func() webuiCamerasJSON {
		t.Helper()
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/cameras?provider=sg", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("状态码 = %d", recorder.Code)
		}
		var payload webuiCamerasJSON
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("响应不是合法 JSON: %v", err)
		}
		return payload
	}

	first := get()
	if len(first.Providers) != 1 || !first.Providers[0].Pending {
		t.Fatalf("慢源应返回 pending=true: %+v", first.Providers)
	}
	if len(first.Providers[0].Cameras) != 0 {
		t.Errorf("pending 时不应带摄像头: %+v", first.Providers[0].Cameras)
	}

	// 放行后台拉取，下一轮应补齐。
	close(release)

	deadline := time.Now().Add(3 * time.Second)
	for {
		second := get()
		if len(second.Providers) == 1 && !second.Providers[0].Pending && len(second.Providers[0].Cameras) == 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("后台拉取完成后未补齐: %+v", second.Providers)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
