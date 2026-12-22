// feeds.go 实现 `pwncamera feeds` 与 `pwncamera tui` 子命令：
// 公开交通/气象摄像头数据源与 OpenStreetMap 监控点位注册表的 CLI 与 TUI 入口。
package functions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/tui"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const (
	feedsDefaultTableLimit = 50
	feedsMinTimeoutSec     = 1
	feedsMaxTimeoutSec     = 120
)

// FeedsOptions 描述 `pwncamera feeds` 解析后的动作与参数。
type FeedsOptions struct {
	Action        string // sources | list | show | grab | tui
	Provider      string
	CameraID      string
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
	OutPath       string
	Direct        bool
	JSON          bool
	GeoJSON       bool
	Verbose       bool
}

// Feeds 是 `pwncamera feeds` 子命令入口。
func Feeds(arguments []string) error {
	opts, done, err := ParseFeedsOptions(arguments)
	if err != nil {
		return err
	}
	if done {
		return nil
	}

	started := time.Now()
	target := opts.Provider
	if target == "" {
		target = "catalog"
	}

	ctx, cancel := InterruptContext()
	defer cancel()

	var runErr error
	switch opts.Action {
	case "sources":
		runErr = runFeedsSources(opts)
	case "list":
		runErr = runFeedsList(ctx, opts)
	case "show":
		runErr = runFeedsShow(ctx, opts)
	case "grab":
		runErr = runFeedsGrab(ctx, opts)
	case "tui":
		runErr = tui.Run(ctx, tui.Options{
			InitialProvider: opts.Provider,
			InitialQuery:    opts.Query,
			OSMBBox:         opts.BBox,
			APIKey:          opts.APIKey,
			Endpoint:        opts.Endpoint,
			Timeout:         opts.Timeout,
		})
	default:
		runErr = fmt.Errorf("未知的 feeds 动作 %q（可用：sources / list / show / grab / tui）", opts.Action)
	}

	RecordCommandAudit("feeds", opts.Action, target, false, started, runErr, "")
	return runErr
}

// TUI 是 `pwncamera tui` 顶级子命令入口：直接启动公开摄像头交互式终端界面。
func TUI(arguments []string) error {
	for _, arg := range arguments {
		if arg == "-h" || arg == "--help" || arg == "help" {
			printUsage(tuiUsage)
			return nil
		}
	}

	return Feeds(append([]string{"tui"}, arguments...))
}

// ParseFeedsOptions 解析 `pwncamera feeds` 的全部动作与开关。
func ParseFeedsOptions(arguments []string) (FeedsOptions, bool, error) {
	opts := FeedsOptions{
		Action:       "sources",
		Format:       "auto",
		Timeout:      pubcam.DefaultTimeout,
		RadiusMeters: pubcam.DefaultOSMRadiusMeters,
	}

	flagSet := NewFlagSet("feeds")

	query := flagSet.String("query", "", "按关键词过滤（ID / 名称 / 道路 / 标签）")
	flagSet.StringVar(query, "q", "", "关键词过滤（简写）")
	limit := flagSet.Int("limit", -1, "最多返回条数（0 表示不限）")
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
	outPath := flagSet.String("out", "", "保存路径（grab 为图片路径或 auto；list 为 JSON/GeoJSON 路径）")
	direct := flagSet.Bool("direct", false, "grab 模式下直接按香港摄像头 Key 拼接快照 URL（如 BC101F）")
	jsonOut := flagSet.Bool("json", false, "以 JSON 输出")
	geoJSONOut := flagSet.Bool("geojson", false, "以 RFC 7946 GeoJSON FeatureCollection 输出")
	verbose := flagSet.Bool("verbose", false, "输出详细请求依据")
	flagSet.BoolVar(verbose, "v", false, "输出详细请求依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--query": true, "-q": true,
		"--limit": true, "--api-key": true, "--format": true,
		"--bbox": true, "--lat": true, "--lon": true, "--radius": true,
		"--endpoint": true, "--timeout": true, "--out": true,
	})

	done, err := ParseFlagSet(flagSet, flags, feedsUsage)
	if done || err != nil {
		return opts, true, err
	}

	if *timeoutSec < feedsMinTimeoutSec || *timeoutSec > feedsMaxTimeoutSec {
		return opts, false, fmt.Errorf("--timeout 必须在 %d 到 %d 秒之间", feedsMinTimeoutSec, feedsMaxTimeoutSec)
	}
	if *jsonOut && *geoJSONOut {
		return opts, false, errors.New("--json 与 --geojson 不能同时使用")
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
		parsedLat, latErr := strconv.ParseFloat(strings.TrimSpace(*lat), 64)
		if latErr != nil {
			return opts, false, fmt.Errorf("--lat 不是合法数字: %w", latErr)
		}
		parsedLon, lonErr := strconv.ParseFloat(strings.TrimSpace(*lon), 64)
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
	opts.OutPath = strings.TrimSpace(*outPath)
	opts.Direct = *direct
	opts.JSON = *jsonOut
	opts.GeoJSON = *geoJSONOut
	opts.Verbose = *verbose

	utilities.SetVerbose(opts.Verbose)

	// 路由位置参数：
	//   feeds                              -> sources
	//   feeds sources                      -> sources
	//   feeds <provider>                   -> list <provider>（快捷写法）
	//   feeds list <provider>              -> list <provider>
	//   feeds show <provider> <camera-id>  -> show
	//   feeds grab <provider> <camera-id>  -> grab
	//   feeds tui [provider]               -> tui
	if len(positional) == 0 {
		opts.Action = "sources"
		return opts, false, nil
	}

	first := strings.ToLower(strings.TrimSpace(positional[0]))
	switch first {
	case "help":
		printUsage(feedsUsage)
		return opts, true, nil
	case "sources", "providers", "catalog":
		opts.Action = "sources"
	case "list", "ls":
		opts.Action = "list"
		if len(positional) < 2 {
			return opts, false, fmt.Errorf("缺少数据源 ID（可用：%s）", strings.Join(pubcam.ProviderIDs(), ", "))
		}
		info, ok := pubcam.LookupProvider(positional[1])
		if !ok {
			return opts, false, fmt.Errorf("未知的公开数据源 %q（可用：%s）", positional[1], strings.Join(pubcam.ProviderIDs(), ", "))
		}
		opts.Provider = info.ID
	case "show", "info":
		opts.Action = "show"
		if len(positional) < 3 {
			return opts, false, errors.New("用法: pwncamera feeds show <provider> <camera-id>")
		}
		info, ok := pubcam.LookupProvider(positional[1])
		if !ok {
			return opts, false, fmt.Errorf("未知的公开数据源 %q（可用：%s）", positional[1], strings.Join(pubcam.ProviderIDs(), ", "))
		}
		opts.Provider = info.ID
		opts.CameraID = strings.TrimSpace(positional[2])
	case "grab", "snapshot":
		opts.Action = "grab"
		if len(positional) < 3 {
			return opts, false, errors.New("用法: pwncamera feeds grab <provider> <camera-id> [--out auto|<文件>]")
		}
		info, ok := pubcam.LookupProvider(positional[1])
		if !ok {
			return opts, false, fmt.Errorf("未知的公开数据源 %q（可用：%s）", positional[1], strings.Join(pubcam.ProviderIDs(), ", "))
		}
		opts.Provider = info.ID
		opts.CameraID = strings.TrimSpace(positional[2])
	case "tui":
		opts.Action = "tui"
		if len(positional) >= 2 {
			info, ok := pubcam.LookupProvider(positional[1])
			if !ok {
				return opts, false, fmt.Errorf("未知的公开数据源 %q（可用：%s）", positional[1], strings.Join(pubcam.ProviderIDs(), ", "))
			}
			opts.Provider = info.ID
		}
	default:
		// 快捷模式：pwncamera feeds sg / hk / fi / uk / osm
		if info, ok := pubcam.LookupProvider(first); ok {
			opts.Action = "list"
			opts.Provider = info.ID
			return opts, false, nil
		}
		return opts, false, fmt.Errorf("未知的 feeds 动作或数据源 %q（可用动作：sources/list/show/grab/tui；可用数据源：%s）",
			positional[0], strings.Join(pubcam.ProviderIDs(), ", "))
	}

	return opts, false, nil
}

func runFeedsSources(opts FeedsOptions) error {
	providers := pubcam.Providers()

	if opts.JSON {
		encoded, err := json.MarshalIndent(providers, "", "  ")
		if err != nil {
			return err
		}
		utilities.Println(string(encoded))
		return nil
	}

	rows := make([][]string, 0, len(providers))
	for _, p := range providers {
		rows = append(rows, []string{
			p.ID,
			p.Region,
			p.Provider,
			p.Category,
			p.Format,
			p.Reference,
		})
	}

	utilities.Table(
		"公开摄像头数据源与监控点位注册表",
		[]string{"ID", "地区 / 范围", "数据源 / 提供方", "分类", "格式 / 协议", "端点 / 说明"},
		rows,
	)

	utilities.Info("拉取列表: pwncamera feeds list sg | hk | fi | uk | osm")
	utilities.Info("交互浏览: pwncamera tui [sg|hk|fi|uk|osm] 或 pwncamera feeds tui")
	return nil
}

func runFeedsList(ctx context.Context, opts FeedsOptions) error {
	fetchOpts := toPubcamFetchOptions(opts)
	// 文本表格默认最多展示 50 条，防止成百上千条刷屏；JSON/GeoJSON 默认全量。
	if !opts.LimitExplicit && !opts.JSON && !opts.GeoJSON {
		fetchOpts.Limit = feedsDefaultTableLimit
	}

	if !opts.JSON && !opts.GeoJSON {
		info, _ := pubcam.LookupProvider(opts.Provider)
		utilities.Info("正在拉取 %s (%s)...", info.Region, info.Provider)
	}

	result, err := pubcam.Fetch(ctx, fetchOpts)
	if err != nil {
		return err
	}

	if opts.GeoJSON {
		return emitStructuredFeed(pubcam.ToGeoJSON(result), opts.OutPath)
	}
	if opts.JSON {
		return emitStructuredFeed(result, opts.OutPath)
	}

	for _, w := range result.Warnings {
		utilities.Warn("%s", w)
	}

	utilities.Heading(
		fmt.Sprintf("%s · %s", result.Provider.Region, result.Provider.Provider),
		fmt.Sprintf("%s · %s · %dms", result.Provider.Category, result.Provider.Format, result.ElapsedMillis),
	)

	summaryPairs := []utilities.KeyValue{
		{Key: "总数 / 展示", Value: fmt.Sprintf("%d / %d", result.TotalCount, len(result.Cameras))},
		{Key: "快照 / 视频", Value: fmt.Sprintf("%d / %d", result.LiveImageCnt, result.LiveVideoCnt)},
		{Key: "端点", Value: result.Provider.Endpoint},
	}
	if result.BBox != "" {
		summaryPairs = append(summaryPairs, utilities.KeyValue{Key: "查询区域", Value: result.BBox})
	}
	if opts.Query != "" {
		summaryPairs = append(summaryPairs, utilities.KeyValue{Key: "过滤词", Value: opts.Query})
	}
	utilities.Block(summaryPairs, 2)

	rows := make([][]string, 0, len(result.Cameras))
	for _, cam := range result.Cameras {
		status := "可用"
		if !cam.Available {
			status = "离线"
		} else if cam.MetadataOnly {
			status = "元数据"
		}

		coords := cam.CoordsText()
		if coords == "" {
			coords = "—"
		}

		media := cam.SnapshotURL
		if media == "" && cam.VideoURL != "" {
			media = cam.VideoURL
		}
		if media == "" {
			media = "（无实时流）"
		}

		rows = append(rows, []string{
			cam.ID,
			utilities.Ellipsis(cam.DisplayName(), 36),
			coords,
			cam.MediaSummary(),
			status,
			utilities.Ellipsis(media, 48),
		})
	}

	utilities.Table("摄像头清单", []string{"ID", "名称 / 位置", "坐标", "媒体", "状态", "地址"}, rows)

	if len(result.Cameras) < result.TotalCount && !opts.LimitExplicit && opts.Query == "" {
		utilities.Info("仅展示前 %d 条（共 %d 条）；加 --limit 0 显示全部，或 --query <关键词> 过滤",
			len(result.Cameras), result.TotalCount)
	}
	if len(result.Cameras) > 0 {
		first := result.Cameras[0]
		if first.SnapshotURL != "" {
			utilities.Info("抓拍首条示例: pwncamera feeds grab %s %s --out auto", result.Provider.ID, first.ID)
		}
		utilities.Info("交互式浏览器: pwncamera tui %s", result.Provider.ID)
		utilities.Info("浏览器实时看板: pwncamera web %s", result.Provider.ID)
	}

	return nil
}

func runFeedsShow(ctx context.Context, opts FeedsOptions) error {
	fetchOpts := toPubcamFetchOptions(opts)
	fetchOpts.Limit = 0

	result, err := pubcam.Fetch(ctx, fetchOpts)
	if err != nil {
		return err
	}

	cam, found := pubcam.FindCameraByID(result.Cameras, opts.CameraID)
	if !found {
		return fmt.Errorf("在 %s 数据源中未找到 ID 为 %q 的摄像头（共 %d 条）",
			strings.ToUpper(opts.Provider), opts.CameraID, result.TotalCount)
	}

	if opts.JSON {
		return emitStructuredFeed(cam, opts.OutPath)
	}

	utilities.Heading(fmt.Sprintf("摄像头详情 · %s", cam.ID), cam.Region+" · "+cam.Provider)
	pairs := []utilities.KeyValue{
		{Key: "ID", Value: cam.ID},
		{Key: "名称", Value: cam.DisplayName()},
		{Key: "地区 / 来源", Value: cam.Region + " · " + cam.Provider},
		{Key: "分类", Value: cam.Category},
		{Key: "区域 / 道路", Value: strings.TrimSpace(strings.Trim(cam.District+" / "+cam.Road, " /"))},
		{Key: "朝向", Value: cam.Direction},
		{Key: "坐标", Value: cam.CoordsText()},
		{Key: "媒体类型", Value: cam.MediaSummary()},
		{Key: "快照 URL", Value: cam.SnapshotURL},
		{Key: "视频 URL", Value: cam.VideoURL},
		{Key: "更新时间", Value: cam.UpdatedAt},
	}
	if cam.Width > 0 && cam.Height > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "分辨率", Value: fmt.Sprintf("%dx%d", cam.Width, cam.Height)})
	}
	utilities.Block(pairs, 2)

	if len(cam.Tags) > 0 {
		keys := make([]string, 0, len(cam.Tags))
		for k := range cam.Tags {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		tagPairs := make([]utilities.KeyValue, 0, len(keys))
		for _, k := range keys {
			tagPairs = append(tagPairs, utilities.KeyValue{Key: k, Value: cam.Tags[k]})
		}
		utilities.Heading("标签 / 扩展属性", "")
		utilities.Block(tagPairs, 2)
	}

	return nil
}

func runFeedsGrab(ctx context.Context, opts FeedsOptions) error {
	var cam pubcam.Camera
	if opts.Direct && opts.Provider == pubcam.ProviderHongKong {
		info, _ := pubcam.LookupProvider(pubcam.ProviderHongKong)
		cam = pubcam.Camera{
			ID:          strings.ToUpper(strings.TrimSuffix(strings.TrimSuffix(opts.CameraID, ".JPG"), ".jpg")),
			ProviderID:  info.ID,
			Region:      info.Region,
			Provider:    info.Provider,
			Category:    info.Category,
			Name:        opts.CameraID,
			SnapshotURL: pubcam.HongKongSnapshotURL(opts.CameraID),
			Available:   true,
		}
	} else {
		fetchOpts := toPubcamFetchOptions(opts)
		fetchOpts.Limit = 0

		result, err := pubcam.Fetch(ctx, fetchOpts)
		if err != nil {
			return err
		}

		foundCam, found := pubcam.FindCameraByID(result.Cameras, opts.CameraID)
		if !found {
			return fmt.Errorf("在 %s 数据源中未找到 ID 为 %q 的摄像头", strings.ToUpper(opts.Provider), opts.CameraID)
		}
		cam = foundCam
	}

	if cam.SnapshotURL == "" {
		return fmt.Errorf("摄像头 %s (%s) 没有可用的快照 URL", cam.ID, cam.Region)
	}

	snap, err := pubcam.DownloadSnapshot(ctx, cam, opts.Timeout)
	if err != nil {
		return err
	}

	if _, dirErr := storage.EnsureRuntimeDirs(); dirErr != nil {
		return fmt.Errorf("创建快照目录失败: %w", dirErr)
	}

	requested := opts.OutPath
	if requested == "" {
		requested = "auto"
	}
	outPath, _ := storage.ResolveSnapshotPath(fmt.Sprintf("feed-%s-%s", cam.ProviderID, cam.ID), requested)
	if requested == "auto" && snap.Extension != "" && snap.Extension != "jpg" {
		outPath = strings.TrimSuffix(outPath, ".jpg") + "." + snap.Extension
	}

	if writeErr := os.WriteFile(outPath, snap.Data, 0o600); writeErr != nil {
		return fmt.Errorf("写入快照失败: %w", writeErr)
	}

	if opts.JSON {
		return emitStructuredFeed(map[string]any{
			"provider_id":  cam.ProviderID,
			"camera_id":    cam.ID,
			"name":         cam.DisplayName(),
			"snapshot_url": snap.URL,
			"content_type": snap.ContentType,
			"bytes":        len(snap.Data),
			"output_path":  outPath,
		}, "")
	}

	utilities.Success("快照已保存: %s (%d bytes · %s)", outPath, len(snap.Data), snap.ContentType)
	utilities.Info("来源: %s · %s (%s)", cam.Region, cam.DisplayName(), snap.URL)
	return nil
}

func toPubcamFetchOptions(opts FeedsOptions) pubcam.FetchOptions {
	return pubcam.FetchOptions{
		Provider:      opts.Provider,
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
	}
}

func emitStructuredFeed(payload any, outPath string) error {
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}

	if strings.TrimSpace(outPath) != "" {
		if err := os.WriteFile(outPath, append(encoded, '\n'), 0o600); err != nil {
			return fmt.Errorf("写入输出文件失败: %w", err)
		}
		utilities.Success("已写入 %s (%d bytes)", outPath, len(encoded))
		return nil
	}

	utilities.Println(string(encoded))
	return nil
}
