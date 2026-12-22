// Package webui 实现 `pwncamera web` 的 Gin 实时看板：
// 把公开交通/气象摄像头（SG / HK / FI / UK / OSM）渲染成浏览器里
// 自动刷新的页面——每个刷新周期重新拉取清单、重新代理快照，
// 相当于把 `pwncamera feeds` 的终端表搬进浏览器。
//
// 安全边界：
//   - 默认只监听 127.0.0.1，避免把看板无意间暴露到局域网；
//   - 快照只按「数据源 ID + 摄像头 ID」从已注册的数据源里取，
//     不接受任意 URL，天然挡掉 SSRF；
//   - 页面只引用内联样式/脚本，不拉任何外部 CDN 资源。
package webui

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
)

// 默认监听与刷新参数。
const (
	DefaultAddr    = "127.0.0.1:8080"
	DefaultRefresh = 5 * time.Second
	// maxSnapshotCacheEntries 限制内存里缓存的快照张数，避免长时间开着
	// 看板把内存吃满（每张上限 pubcam.MaxSnapshotBytes）。
	maxSnapshotCacheEntries = 128
	// defaultWebLimit 是每个数据源默认展示的条数上限；OSM 在某些区域
	// 会返回上千个点位，全塞进 DOM 会把浏览器拖死。
	defaultWebLimit = 60
)

// pageTemplate 是内嵌的单页看板（样式与脚本全部内联，离线可用）。
var pageTemplate = template.Must(template.New("page").Parse(pageHTML))

// Options 控制看板的数据源、过滤条件与监听参数。
type Options struct {
	// Provider 是初始数据源 ID；空或 "all" 表示全部数据源。
	Provider      string
	Query         string
	Limit         int
	AvailableOnly bool
	HasVideoOnly  bool
	APIKey        string
	Format        string
	BBox          string
	Lat           float64
	Lon           float64
	HasCenter     bool
	RadiusMeters  int
	Endpoint      string
	Timeout       time.Duration

	// Addr 是监听地址；默认 127.0.0.1:8080（含端口 0 时由系统分配）。
	Addr string
	// Refresh 既是浏览器轮询间隔，也是服务端缓存 TTL 的基准。
	Refresh time.Duration
	// FetchDeadline 是单次 /api/cameras 里等待慢数据源（典型是 OSM Overpass）
	// 的软截止时间：到点还没回来的源先返回 pending，后台继续拉，下一轮补齐。
	// 缺省取 Refresh（上限 5 秒）。
	FetchDeadline time.Duration
	Verbose       bool

	// Fetch / Snapshot 仅供测试注入；nil 时调用真实的 pubcam 实现。
	Fetch    func(ctx context.Context, opts pubcam.FetchOptions) (*pubcam.FetchResult, error)
	Snapshot func(ctx context.Context, cam pubcam.Camera, timeout time.Duration) (*pubcam.Snapshot, error)
}

// Normalize 补齐默认值并校验参数。
func (o *Options) Normalize() error {
	if strings.TrimSpace(o.Addr) == "" {
		o.Addr = DefaultAddr
	}
	if o.Refresh <= 0 {
		o.Refresh = DefaultRefresh
	}
	if o.Refresh > 5*time.Minute {
		return fmt.Errorf("刷新间隔不能超过 5 分钟（收到 %s）", o.Refresh)
	}
	if o.Timeout <= 0 {
		o.Timeout = pubcam.DefaultTimeout
	}
	if o.FetchDeadline <= 0 {
		o.FetchDeadline = o.Refresh
		if o.FetchDeadline > 5*time.Second {
			o.FetchDeadline = 5 * time.Second
		}
		if o.FetchDeadline < time.Second {
			o.FetchDeadline = time.Second
		}
	}
	if strings.TrimSpace(o.Format) == "" {
		o.Format = "auto"
	}
	// <0 表示未指定 → 默认每个源最多 60 条；0 表示不限（--limit 0）。
	if o.Limit < 0 {
		o.Limit = defaultWebLimit
	}
	if o.RadiusMeters <= 0 {
		o.RadiusMeters = pubcam.DefaultOSMRadiusMeters
	}

	provider := strings.ToLower(strings.TrimSpace(o.Provider))
	if provider == "" || provider == "all" || provider == "*" {
		o.Provider = "all"
		return nil
	}

	info, ok := pubcam.LookupProvider(provider)
	if !ok {
		return fmt.Errorf("未知的公开数据源 %q（可用：all, %s）", o.Provider, strings.Join(pubcam.ProviderIDs(), ", "))
	}

	o.Provider = info.ID
	return nil
}

// cachedResult 是某个数据源的整表缓存（未过滤，过滤在请求时做）。
type cachedResult struct {
	result *pubcam.FetchResult
	err    error
	at     time.Time
}

// cachedSnapshot 是最近下载的一帧快照。
type cachedSnapshot struct {
	snapshot *pubcam.Snapshot
	at       time.Time
}

// Server 是看板的运行时：Gin 路由 + 两个内存缓存。
type Server struct {
	opts          Options
	engine        *gin.Engine
	fetchFn       func(ctx context.Context, opts pubcam.FetchOptions) (*pubcam.FetchResult, error)
	snapshotFn    func(ctx context.Context, cam pubcam.Camera, timeout time.Duration) (*pubcam.Snapshot, error)
	providerIDs   []string
	cacheTTL      time.Duration
	snapshotTTL   time.Duration
	mu            sync.Mutex
	providerLocks map[string]*sync.Mutex
	results       map[string]cachedResult
	snapshots     map[string]cachedSnapshot
	snapshotOrder []string
}

// New 构建看板服务并完成路由注册。
func New(opts Options) (*Server, error) {
	if err := opts.Normalize(); err != nil {
		return nil, err
	}

	// gin 的调试输出走 stdout 会污染脚本管道，统一改到 stderr。
	gin.DefaultWriter = os.Stderr
	gin.DefaultErrorWriter = os.Stderr
	if opts.Verbose {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}

	server := &Server{
		opts:          opts,
		fetchFn:       pubcam.Fetch,
		snapshotFn:    pubcam.DownloadSnapshot,
		providerLocks: make(map[string]*sync.Mutex),
		results:       make(map[string]cachedResult),
		snapshots:     make(map[string]cachedSnapshot),
		// 缓存 TTL 取刷新间隔的一半：浏览器每个周期来一次都能拿到新数据，
		// 多个标签页并发时又能合并成一次上游请求。
		cacheTTL:    maxDuration(opts.Refresh/2, 500*time.Millisecond),
		snapshotTTL: maxDuration(opts.Refresh/2, 500*time.Millisecond),
	}

	if opts.Fetch != nil {
		server.fetchFn = opts.Fetch
	}
	if opts.Snapshot != nil {
		server.snapshotFn = opts.Snapshot
	}

	if opts.Provider == "all" {
		server.providerIDs = pubcam.ProviderIDs()
	} else {
		server.providerIDs = []string{opts.Provider}
	}

	for _, id := range server.providerIDs {
		server.providerLocks[id] = &sync.Mutex{}
	}

	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.GET("/", server.handleIndex)
	engine.GET("/healthz", server.handleHealth)
	engine.GET("/api/sources", server.handleSources)
	engine.GET("/api/cameras", server.handleCameras)
	engine.GET("/api/snapshot/:provider/:id", server.handleSnapshot)
	engine.NoRoute(server.handleNotFound)

	server.engine = engine

	return server, nil
}

// Handler 返回 HTTP 处理器（测试里直接交给 httptest）。
func (s *Server) Handler() http.Handler {
	return s.engine
}

// Listen 绑定监听地址并返回 listener（端口 0 时由系统分配）。
func (s *Server) Listen() (net.Listener, error) {
	listener, err := net.Listen("tcp", s.opts.Addr)
	if err != nil {
		return nil, fmt.Errorf("监听 %s 失败: %w", s.opts.Addr, err)
	}

	return listener, nil
}

// Serve 在已绑定的 listener 上提供服务，ctx 取消时优雅关闭。
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	httpServer := &http.Server{Handler: s.engine}

	go func() {
		<-ctx.Done()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		_ = httpServer.Shutdown(shutdownCtx)
	}()

	err := httpServer.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return err
}

// handleIndex 渲染单页看板。
func (s *Server) handleIndex(c *gin.Context) {
	c.Status(http.StatusOK)
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")

	// 初始数据源名用于页面标题：all 表示全部。
	title := "全部数据源"
	if s.opts.Provider != "all" {
		if info, ok := pubcam.LookupProvider(s.opts.Provider); ok {
			title = info.Region + " · " + info.Provider
		}
	}

	if err := pageTemplate.Execute(c.Writer, map[string]any{
		"RefreshMS": int64(s.opts.Refresh / time.Millisecond),
		"Provider":  s.opts.Provider,
		"Limit":     s.opts.Limit,
		"Title":     title,
	}); err != nil {
		_ = c.Error(err)
	}
}

// handleHealth 是最小存活探针。
func (s *Server) handleHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"ok": true, "refresh_ms": s.opts.Refresh.Milliseconds()})
}

// handleSources 返回可用数据源目录。
func (s *Server) handleSources(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"providers":  pubcam.Providers(),
		"default":    s.opts.Provider,
		"refresh_ms": s.opts.Refresh.Milliseconds(),
	})
}

// providerPayload 是单个数据源在 /api/cameras 里的结构。
type providerPayload struct {
	ID           string   `json:"id"`
	Region       string   `json:"region"`
	Provider     string   `json:"provider"`
	Category     string   `json:"category"`
	Endpoint     string   `json:"endpoint"`
	BBox         string   `json:"bbox,omitempty"`
	TotalCount   int      `json:"total_count"`
	LiveImageCnt int      `json:"live_image_count"`
	LiveVideoCnt int      `json:"live_video_count"`
	ElapsedMS    int64    `json:"elapsed_ms"`
	Warnings     []string `json:"warnings,omitempty"`
	Error        string   `json:"error,omitempty"`
	// Pending 为 true 表示软截止时间到了这个源还没返回，下一轮会补齐。
	Pending bool            `json:"pending,omitempty"`
	Cameras []cameraPayload `json:"cameras"`
}

// cameraPayload 在 pubcam.Camera 之上补一个浏览器可直接请求的快照路径。
type cameraPayload struct {
	pubcam.Camera
	SnapshotPath string `json:"snapshot_path,omitempty"`
}

// camerasResponse 是 /api/cameras 的整包响应。
type camerasResponse struct {
	At        time.Time         `json:"at"`
	ElapsedMS int64             `json:"elapsed_ms"`
	RefreshMS int64             `json:"refresh_ms"`
	Provider  string            `json:"provider"`
	Providers []providerPayload `json:"providers"`
}

// handleCameras 拉取（或命中缓存）各数据源列表，应用查询过滤后返回 JSON。
func (s *Server) handleCameras(c *gin.Context) {
	started := time.Now()

	providerParam := strings.ToLower(strings.TrimSpace(c.DefaultQuery("provider", s.opts.Provider)))
	providerIDs, err := s.resolveProviders(providerParam)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	filter := pubcam.FetchOptions{
		Query:         strings.TrimSpace(c.Query("q")),
		Limit:         s.opts.Limit,
		AvailableOnly: c.Query("available") == "1" || c.Query("available") == "true",
		HasVideoOnly:  c.Query("video") == "1" || c.Query("video") == "true",
	}
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, convErr := parsePositiveInt(rawLimit); convErr == nil {
			filter.Limit = parsed
		}
	}
	if filter.Query == "" {
		filter.Query = s.opts.Query
	}

	payloads := s.collectProviders(c.Request.Context(), providerIDs, filter)

	c.JSON(http.StatusOK, camerasResponse{
		At:        time.Now().UTC(),
		ElapsedMS: time.Since(started).Milliseconds(),
		RefreshMS: s.opts.Refresh.Milliseconds(),
		Provider:  providerParam,
		Providers: payloads,
	})
}

// resolveProviders 把请求里的 provider 参数解析成数据源 ID 列表。
func (s *Server) resolveProviders(param string) ([]string, error) {
	switch param {
	case "", "all", "*":
		return pubcam.ProviderIDs(), nil
	}

	info, ok := pubcam.LookupProvider(param)
	if !ok {
		return nil, fmt.Errorf("未知的公开数据源 %q（可用：all, %s）", param, strings.Join(pubcam.ProviderIDs(), ", "))
	}

	return []string{info.ID}, nil
}

// collectProviders 并发拉取各数据源，最多等 FetchDeadline。
//
// 到点仍未返回的源标记成 pending 先回给浏览器——它的拉取在后台继续
// （fetchProvider 用 WithoutCancel，不随请求结束而中断），下一轮轮询即可命中缓存。
// 这样慢源（OSM Overpass 常见 10-25 秒）不会把整个看板拖到白屏。
func (s *Server) collectProviders(ctx context.Context, providerIDs []string, filter pubcam.FetchOptions) []providerPayload {
	type slotResult struct {
		index   int
		payload providerPayload
	}

	results := make(chan slotResult, len(providerIDs))

	for index, id := range providerIDs {
		go func(slot int, providerID string) {
			results <- slotResult{index: slot, payload: s.buildProviderPayload(ctx, providerID, filter)}
		}(index, id)
	}

	payloads := make([]providerPayload, len(providerIDs))
	filled := make([]bool, len(providerIDs))
	remaining := len(providerIDs)

	deadline := time.NewTimer(s.opts.FetchDeadline)
	defer deadline.Stop()

	for remaining > 0 {
		select {
		case result := <-results:
			payloads[result.index] = result.payload
			filled[result.index] = true
			remaining--

		case <-deadline.C:
			for index, id := range providerIDs {
				if !filled[index] {
					payloads[index] = pendingProviderPayload(id)
				}
			}

			return payloads
		}
	}

	return payloads
}

// pendingProviderPayload 是慢数据源的占位结果。
func pendingProviderPayload(providerID string) providerPayload {
	info, _ := pubcam.LookupProvider(providerID)

	return providerPayload{
		ID:       providerID,
		Region:   info.Region,
		Provider: info.Provider,
		Category: info.Category,
		Endpoint: info.Endpoint,
		Pending:  true,
		Cameras:  []cameraPayload{},
	}
}

// buildProviderPayload 汇总单个数据源的清单；出错时把错误放在 error 字段里，
// 让页面能按数据源分别提示，而不是整页失败。
func (s *Server) buildProviderPayload(ctx context.Context, providerID string, filter pubcam.FetchOptions) providerPayload {
	info, _ := pubcam.LookupProvider(providerID)

	payload := providerPayload{
		ID:       providerID,
		Region:   info.Region,
		Provider: info.Provider,
		Category: info.Category,
		Endpoint: info.Endpoint,
		Cameras:  []cameraPayload{},
	}

	result, err := s.fetchProvider(ctx, providerID)
	if err != nil {
		payload.Error = err.Error()
		return payload
	}

	cameras := pubcam.FilterCameras(result.Cameras, filter)
	payload.TotalCount = len(result.Cameras)
	payload.BBox = result.BBox
	payload.Warnings = result.Warnings
	payload.ElapsedMS = result.ElapsedMillis
	payload.Cameras = make([]cameraPayload, 0, len(cameras))

	for _, cam := range cameras {
		if cam.ProviderID == "" {
			cam.ProviderID = providerID
		}

		item := cameraPayload{Camera: cam}
		if cam.SnapshotURL != "" && !cam.MetadataOnly {
			item.SnapshotPath = "/api/snapshot/" + cam.ProviderID + "/" + cam.ID
		}

		if cam.SnapshotURL != "" {
			payload.LiveImageCnt++
		}
		if cam.VideoURL != "" {
			payload.LiveVideoCnt++
		}

		payload.Cameras = append(payload.Cameras, item)
	}

	return payload
}

// fetchProvider 取整表（不应用查询过滤），并按 cacheTTL 缓存。
func (s *Server) fetchProvider(ctx context.Context, providerID string) (*pubcam.FetchResult, error) {
	s.mu.Lock()
	lock, ok := s.providerLocks[providerID]
	if !ok {
		lock = &sync.Mutex{}
		s.providerLocks[providerID] = lock
	}
	s.mu.Unlock()

	// 每个数据源一把锁：并发请求同一个源时只打一次上游，其余等缓存。
	lock.Lock()
	defer lock.Unlock()

	s.mu.Lock()
	if entry, exists := s.results[providerID]; exists && time.Since(entry.at) < s.cacheTTL {
		result, err := entry.result, entry.err
		s.mu.Unlock()
		return result, err
	}
	s.mu.Unlock()

	fetchOpts := pubcam.FetchOptions{
		Provider:     providerID,
		Limit:        0, // 整表缓存，过滤留给请求时做
		APIKey:       s.opts.APIKey,
		Format:       s.opts.Format,
		BBox:         s.opts.BBox,
		Lat:          s.opts.Lat,
		Lon:          s.opts.Lon,
		HasCenter:    s.opts.HasCenter,
		RadiusMeters: s.opts.RadiusMeters,
		Endpoint:     s.opts.Endpoint,
		Timeout:      s.opts.Timeout,
	}

	requestCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.opts.Timeout)
	defer cancel()

	result, err := s.fetchFn(requestCtx, fetchOpts)

	s.mu.Lock()
	s.results[providerID] = cachedResult{result: result, err: err, at: time.Now()}
	s.mu.Unlock()

	if err != nil {
		return nil, err
	}

	return result, nil
}

// handleSnapshot 代理下载单张快照：浏览器只认「数据源 + 摄像头 ID」，
// 真实 URL 由服务端从已注册数据源里查，避免变成任意 URL 的代理。
func (s *Server) handleSnapshot(c *gin.Context) {
	providerID := strings.ToLower(strings.TrimSpace(c.Param("provider")))
	cameraID := strings.TrimSpace(c.Param("id"))

	if _, ok := pubcam.LookupProvider(providerID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown provider"})
		return
	}

	result, err := s.fetchProvider(c.Request.Context(), providerID)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	cam, found := pubcam.FindCameraByID(result.Cameras, cameraID)
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown camera"})
		return
	}

	snapshot, err := s.snapshotFor(cam)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, snapshot.ContentType, snapshot.Data)
}

// snapshotFor 带缓存地下载快照；同一张图在 TTL 内只回源一次。
func (s *Server) snapshotFor(cam pubcam.Camera) (*pubcam.Snapshot, error) {
	key := cam.ProviderID + "/" + cam.ID

	s.mu.Lock()
	if entry, ok := s.snapshots[key]; ok && time.Since(entry.at) < s.snapshotTTL {
		snapshot := entry.snapshot
		s.mu.Unlock()
		return snapshot, nil
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), s.opts.Timeout)
	defer cancel()

	snapshot, err := s.snapshotFn(ctx, cam, s.opts.Timeout)
	if err != nil {
		return nil, err
	}

	if snapshot.ContentType == "" {
		snapshot.ContentType = "image/jpeg"
	}

	s.mu.Lock()
	if _, exists := s.snapshots[key]; !exists {
		s.snapshotOrder = append(s.snapshotOrder, key)
	}
	s.snapshots[key] = cachedSnapshot{snapshot: snapshot, at: time.Now()}

	// 简单的 FIFO 淘汰：超过上限就丢最旧的。
	for len(s.snapshotOrder) > maxSnapshotCacheEntries {
		oldest := s.snapshotOrder[0]
		s.snapshotOrder = s.snapshotOrder[1:]
		delete(s.snapshots, oldest)
	}
	s.mu.Unlock()

	return snapshot, nil
}

// handleNotFound 给未知路径一个 JSON 404（而不是 Gin 的默认纯文本）。
func (s *Server) handleNotFound(c *gin.Context) {
	c.JSON(http.StatusNotFound, gin.H{"error": "not found", "path": c.Request.URL.Path})
}

// parsePositiveInt 解析正整数查询参数。
func parsePositiveInt(raw string) (int, error) {
	value := 0
	for _, char := range strings.TrimSpace(raw) {
		if char < '0' || char > '9' {
			return 0, fmt.Errorf("不是正整数: %q", raw)
		}
		value = value*10 + int(char-'0')
		if value > 100000 {
			return 100000, nil
		}
	}

	if value <= 0 {
		return 0, fmt.Errorf("不是正整数: %q", raw)
	}

	return value, nil
}

// maxDuration 返回两个时长里较大的一个。
func maxDuration(left, right time.Duration) time.Duration {
	if left > right {
		return left
	}

	return right
}

// ProviderIDsSorted 返回排序后的数据源 ID（供帮助文本与测试使用）。
func ProviderIDsSorted() []string {
	ids := append([]string(nil), pubcam.ProviderIDs()...)
	sort.Strings(ids)
	return ids
}
