// web.go 实现 `pwncamera web`：用 Gin 起一个浏览器实时看板，
// 展示公开交通/气象摄像头（SG / HK / FI / UK / OSM）的自动刷新页面。
//
// 与 `pwncamera tui` 的关系：同一套 pubcam 数据源，TUI 在终端里画，
// web 把同一份清单交给浏览器——刷新、过滤、快照代理都在服务端完成。
package functions

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
	"github.com/ctkqiang/pwncamera/internal/utilities"
	"github.com/ctkqiang/pwncamera/internal/webui"
)

const (
	webMinRefreshSec = 1
	webMaxRefreshSec = 300
)

// WebOptions 是 `pwncamera web` 解析后的参数。
type WebOptions struct {
	Provider      string
	Query         string
	Limit         int
	LimitExplicit bool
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
	Addr          string
	Refresh       time.Duration
	Verbose       bool
}

// Web 是 `pwncamera web` 子命令入口。
func Web(arguments []string) error {
	opts, done, err := ParseWebOptions(arguments)
	if err != nil {
		return err
	}
	if done {
		return nil
	}

	started := time.Now()
	ctx, cancel := InterruptContext()
	defer cancel()

	target := opts.Provider
	if target == "" {
		target = "all"
	}

	server, err := webui.New(webui.Options{
		Provider:      target,
		Query:         opts.Query,
		Limit:         opts.Limit,
		AvailableOnly: opts.AvailableOnly,
		HasVideoOnly:  opts.HasVideoOnly,
		APIKey:        opts.APIKey,
		Format:        opts.Format,
		BBox:          opts.BBox,
		Lat:           opts.Lat,
		Lon:           opts.Lon,
		HasCenter:     opts.HasCenter,
		RadiusMeters:  opts.RadiusMeters,
		Endpoint:      opts.Endpoint,
		Timeout:       opts.Timeout,
		Addr:          opts.Addr,
		Refresh:       opts.Refresh,
		Verbose:       opts.Verbose,
	})
	if err != nil {
		RecordCommandAudit("web", "dashboard", target, false, started, err, "")
		return err
	}

	listener, err := server.Listen()
	if err != nil {
		RecordCommandAudit("web", "dashboard", target, false, started, err, "")
		return err
	}

	utilities.Heading("pwncamera web", "公开摄像头实时看板 · "+webProviderLabel(target))
	utilities.Info("打开浏览器: %s", webDisplayURL(listener.Addr()))
	utilities.Info("数据源: %s · 每 %s 刷新 · 快照经本机代理拉取 · Ctrl-C 停止",
		webProviderLabel(target), opts.Refresh)

	if warning := webBindWarning(opts.Addr); warning != "" {
		utilities.Warn("%s", warning)
	}

	runErr := server.Serve(ctx, listener)
	RecordCommandAudit("web", "dashboard", target, false, started, runErr, "")
	return runErr
}

// ParseWebOptions 解析 `pwncamera web [provider|all] [选项]`。
func ParseWebOptions(arguments []string) (WebOptions, bool, error) {
	opts := WebOptions{
		Format:       "auto",
		Timeout:      pubcam.DefaultTimeout,
		RadiusMeters: pubcam.DefaultOSMRadiusMeters,
		Addr:         webui.DefaultAddr,
		Refresh:      webui.DefaultRefresh,
	}

	flagSet := NewFlagSet("web")

	query := flagSet.String("query", "", "按关键词过滤（ID / 名称 / 道路 / 标签）")
	flagSet.StringVar(query, "q", "", "关键词过滤（简写）")
	limit := flagSet.Int("limit", -1, "每个数据源最多展示条数（0 表示不限）")
	availOnly := flagSet.Bool("available-only", false, "仅显示在线/可用摄像头")
	hasVideo := flagSet.Bool("has-video", false, "仅显示包含视频流（如 MP4）的摄像头")
	apiKey := flagSet.String("api-key", "", "可选 API Key（新加坡 x-api-key / 伦敦 TfL app_key）")
	format := flagSet.String("format", "auto", "注册表格式（香港源支持 auto/xml/csv）")
	bbox := flagSet.String("bbox", "", "OSM Overpass 地理边界框 south,west,north,east")
	lat := flagSet.String("lat", "", "OSM Overpass 中心点纬度")
	lon := flagSet.String("lon", "", "OSM Overpass 中心点经度")
	radius := flagSet.Int("radius", pubcam.DefaultOSMRadiusMeters, "OSM Overpass 半径（米，配合 --lat/--lon）")
	endpoint := flagSet.String("endpoint", "", "自定义端点 URL（镜像或测试用）")
	timeoutSec := flagSet.Int("timeout", int(pubcam.DefaultTimeout.Seconds()), "HTTP 请求超时（秒）")
	addr := flagSet.String("addr", webui.DefaultAddr, "监听地址（默认只监听本机 127.0.0.1）")
	refreshSec := flagSet.Int("refresh", int(webui.DefaultRefresh.Seconds()), "浏览器刷新间隔（秒）")
	verbose := flagSet.Bool("verbose", false, "输出详细请求依据")
	flagSet.BoolVar(verbose, "v", false, "输出详细请求依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--query": true, "-q": true,
		"--limit": true, "--api-key": true, "--format": true,
		"--bbox": true, "--lat": true, "--lon": true, "--radius": true,
		"--endpoint": true, "--timeout": true,
		"--addr": true, "--refresh": true,
	})

	done, err := ParseFlagSet(flagSet, flags, webUsage)
	if done || err != nil {
		return opts, true, err
	}

	if *timeoutSec < feedsMinTimeoutSec || *timeoutSec > feedsMaxTimeoutSec {
		return opts, false, fmt.Errorf("--timeout 必须在 %d 到 %d 秒之间", feedsMinTimeoutSec, feedsMaxTimeoutSec)
	}
	if *refreshSec < webMinRefreshSec || *refreshSec > webMaxRefreshSec {
		return opts, false, fmt.Errorf("--refresh 必须在 %d 到 %d 秒之间", webMinRefreshSec, webMaxRefreshSec)
	}
	if *limit < -1 {
		return opts, false, errors.New("--limit 不能为负数（0 表示不限）")
	}

	normalizedFormat := strings.ToLower(strings.TrimSpace(*format))
	switch normalizedFormat {
	case "", "auto", "xml", "csv":
		if normalizedFormat == "" {
			normalizedFormat = "auto"
		}
	default:
		return opts, false, fmt.Errorf("--format 仅支持 auto / xml / csv，收到 %q", *format)
	}

	if strings.TrimSpace(*lat) != "" || strings.TrimSpace(*lon) != "" {
		if strings.TrimSpace(*lat) == "" || strings.TrimSpace(*lon) == "" {
			return opts, false, errors.New("--lat 与 --lon 必须成对提供")
		}

		parsedLat, latErr := parseWebFloat(*lat)
		if latErr != nil {
			return opts, false, fmt.Errorf("--lat 不是合法数字: %w", latErr)
		}
		parsedLon, lonErr := parseWebFloat(*lon)
		if lonErr != nil {
			return opts, false, fmt.Errorf("--lon 不是合法数字: %w", lonErr)
		}

		opts.Lat = parsedLat
		opts.Lon = parsedLon
		opts.HasCenter = true
	}

	if strings.TrimSpace(*bbox) != "" {
		if _, bboxErr := pubcam.ParseBBox(*bbox); bboxErr != nil {
			return opts, false, bboxErr
		}
	}

	if *radius <= 0 || *radius > 25000 {
		return opts, false, errors.New("--radius 必须在 1 到 25000 米之间")
	}

	opts.Query = strings.TrimSpace(*query)
	// -1 表示「未指定」→ 交给 webui 用默认上限；0 是明确的「不限」。
	opts.Limit = -1
	if *limit >= 0 {
		opts.Limit = *limit
		opts.LimitExplicit = true
	}
	opts.AvailableOnly = *availOnly
	opts.HasVideoOnly = *hasVideo
	opts.APIKey = strings.TrimSpace(*apiKey)
	opts.Format = normalizedFormat
	opts.BBox = strings.TrimSpace(*bbox)
	opts.RadiusMeters = *radius
	opts.Endpoint = strings.TrimSpace(*endpoint)
	opts.Timeout = time.Duration(*timeoutSec) * time.Second
	opts.Addr = strings.TrimSpace(*addr)
	if opts.Addr == "" {
		opts.Addr = webui.DefaultAddr
	}
	opts.Refresh = time.Duration(*refreshSec) * time.Second
	opts.Verbose = *verbose

	utilities.SetVerbose(opts.Verbose)

	if len(positional) > 1 {
		return opts, false, fmt.Errorf("web 只接受一个可选数据源参数（收到 %d 个：%s）；其余用开关指定",
			len(positional), strings.Join(positional, " "))
	}

	if len(positional) == 1 {
		wanted := strings.ToLower(strings.TrimSpace(positional[0]))
		switch wanted {
		case "", "all", "*":
			opts.Provider = "all"
		default:
			info, ok := pubcam.LookupProvider(wanted)
			if !ok {
				return opts, false, fmt.Errorf("未知的公开数据源 %q（可用：all, %s）", positional[0], strings.Join(pubcam.ProviderIDs(), ", "))
			}
			opts.Provider = info.ID
		}
	}

	return opts, false, nil
}

// webProviderLabel 把数据源 ID 渲染成给人看的名字。
func webProviderLabel(provider string) string {
	if provider == "" || provider == "all" || provider == "*" {
		return "全部数据源"
	}

	if info, ok := pubcam.LookupProvider(provider); ok {
		return fmt.Sprintf("%s · %s（%s）", info.Region, info.Provider, info.ID)
	}

	return provider
}

// webDisplayURL 把监听地址渲染成浏览器可点的 URL：
// 监听 0.0.0.0 / :: 时浏览器该访问 127.0.0.1，而不是字面的 0.0.0.0。
func webDisplayURL(addr net.Addr) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "http://" + addr.String()
	}

	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}

	return "http://" + net.JoinHostPort(host, port)
}

// webBindWarning 在监听所有网卡时给出提醒：看板会暴露给局域网里的任何人。
func webBindWarning(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}

	switch host {
	case "", "0.0.0.0", "::":
		return "正在监听所有网卡：局域网内任何主机都能打开这个看板，请仅在已授权环境使用"
	}

	return ""
}

// parseWebFloat 解析经纬度（与 feeds 的 --lat/--lon 校验一致）。
func parseWebFloat(raw string) (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(raw), 64)
}
