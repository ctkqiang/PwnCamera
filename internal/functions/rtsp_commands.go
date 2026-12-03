// rtsp_commands.go 实现 `pwncamera rtsp <动作>` 子命令族。
//
// 这些动作的公共前奏是「先确定一条可用的 RTSP 组合」：或来自缓存、
// 或来自一次缩小范围的爆破。抽成 resolveWorkingAttempt 后，
// banner/probe/record/snapshot/play/channels 只写各自的动作部分。
package functions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Rtsp 是 rtsp 子命令的实现。
func Rtsp(arguments []string) error {
	if len(arguments) == 0 {
		utilities.Println(rtspUsage)
		return nil
	}

	action := strings.ToLower(arguments[0])

	if action == "-h" || action == "--help" || action == "help" {
		utilities.Println(rtspUsage)
		return nil
	}

	// 与 onvif 子命令一致：先校验动作名，避免拼错时白跑一次端口探测。
	if !isKnownRtspAction(action) {
		return fmt.Errorf("未知的 RTSP 动作: %s\n\n%s", action, rtspUsage)
	}

	options, positional, url, output, done, err := parseRtspOptions(arguments[1:])
	if err != nil {
		return err
	}

	// 帮助已打印：不要再用空参数报「缺少目标」。
	if done {
		return nil
	}

	// probe 的目标可以从 --url 里推出来：让使用者少写一次 IP，
	// 也避免「URL 与位置参数不一致」这种自相矛盾的输入。
	if len(positional) == 0 {
		if action != "probe" || url == "" {
			return errors.New("缺少目标。\n\n" + rtspUsage)
		}

		derived := rtsp.ParseURL(url).Host
		if derived == "" {
			return errors.New("无法从 --url 推导目标主机")
		}

		positional = []string{derived}
	}

	target, targetError := ValidateTarget(positional[0])
	if targetError != nil {
		return targetError
	}

	options.Target = target

	if guardErr := GuardTarget("rtsp", action, target, false); guardErr != nil {
		return guardErr
	}

	started := time.Now()
	runErr := runRtspAction(action, options, url, output)
	RecordCommandAudit("rtsp", action, target, false, started, runErr, "")

	return runErr
}

func runRtspAction(action string, options *model.ScanOptions, url string, output string) error {
	target := options.Target

	ctx, stop := interruptContext()
	defer stop()

	timeout := time.Duration(options.Timeout) * time.Second

	switch action {
	case "banner":
		return rtspBannerOnly(ctx, options, timeout)

	case "probe":
		return rtspProbeURL(ctx, url, timeout)

	case "brute":
		attempt, bruteError := resolveWorkingAttempt(ctx, options, timeout)
		if bruteError != nil {
			return bruteError
		}

		utilities.Block([]utilities.KeyValue{
			{Key: "URL", Value: attempt.URL},
			{Key: "用户名", Value: attempt.Username},
			{Key: "口令", Value: attempt.Password},
			{Key: "协议", Value: attempt.Protocol},
		}, 3)

		return nil

	case "channels":
		attempt, bruteError := resolveWorkingAttempt(ctx, options, timeout)
		if bruteError != nil {
			return bruteError
		}

		channels := DiscoverChannels(ctx, *attempt, timeout)
		if len(channels) == 0 {
			return errors.New("未发现可用通道")
		}

		utilities.Success("发现 %d 个可用通道", len(channels))

		rows := make([][]string, 0, len(channels))
		for _, channel := range channels {
			rows = append(rows, []string{
				fmt.Sprintf("%d", channel.Channel),
				channel.Attempt.Path,
				channel.Attempt.URL,
			})
		}

		utilities.Table("通道", []string{"#", "路径", "URL"}, rows)

		if !options.NoCache {
			cached := make([]model.CacheChannel, 0, len(channels))
			for _, channel := range channels {
				cached = append(cached, model.CacheChannel{
					Channel:  channel.Channel,
					Port:     channel.Attempt.Port,
					Path:     channel.Attempt.Path,
					Protocol: channel.Attempt.Protocol,
					URL:      channel.Attempt.URL,
				})
			}

			storage.UpsertRtspChannels(target, cached)
			utilities.Info2("已把通道枚举结果写入缓存")
		}

		return nil

	case "record":
		attempt, bruteError := resolveWorkingAttempt(ctx, options, timeout)
		if bruteError != nil {
			return bruteError
		}

		if output == "" {
			output = "auto"
		}

		path, automatic := storage.ResolveRecordingPath(target, normalizeRecordName(output))
		if automatic {
			utilities.Info("未指定文件名，自动生成: %s", path)
		}

		return RecordStream(ctx, *attempt, path)

	case "snapshot":
		attempt, bruteError := resolveWorkingAttempt(ctx, options, timeout)
		if bruteError != nil {
			return bruteError
		}

		if output == "" {
			output = "auto"
		}

		path, automatic := storage.ResolveSnapshotPath(target, output)
		if automatic {
			utilities.Info("未指定文件名，自动生成: %s", path)
		}

		return SnapshotStream(ctx, *attempt, path)

	case "play":
		attempt, bruteError := resolveWorkingAttempt(ctx, options, timeout)
		if bruteError != nil {
			return bruteError
		}

		return PreviewStream(ctx, *attempt)

	default:
		return fmt.Errorf("未知的 RTSP 动作: %s\n\n%s", action, rtspUsage)
	}
}

// rtspActions 是支持的动作名集合。
var rtspActions = map[string]bool{
	"banner": true, "probe": true, "brute": true,
	"channels": true, "record": true, "snapshot": true, "play": true,
}

// isKnownRtspAction 判断动作名是否受支持。
func isKnownRtspAction(action string) bool {
	return rtspActions[strings.ToLower(strings.TrimSpace(action))]
}

// parseRtspOptions 解析 rtsp 子命令参数，分离位置参数与专用开关。
func parseRtspOptions(arguments []string) (*model.ScanOptions, []string, string, string, bool, error) {
	options := &model.ScanOptions{
		Protocol: "tcp",
		Threads:  1,
		Timeout:  constants.RTSP_STREAM_TIMEOUT,
	}

	flagSet := NewFlagSet("rtsp")

	flagSet.IntVar(&options.RtspPort, "rtsp-port", 0, "RTSP 端口")
	flagSet.IntVar(&options.RtspPort, "P", 0, "RTSP 端口（简写）")
	flagSet.StringVar(&options.Username, "username", "", "RTSP 用户名或字典")
	flagSet.StringVar(&options.Username, "u", "", "RTSP 用户名（简写）")
	flagSet.StringVar(&options.Password, "password", "", "RTSP 口令或字典")
	flagSet.StringVar(&options.Password, "p", "", "RTSP 口令（简写）")
	flagSet.StringVar(&options.ConnectionString, "connection-string", "", "连接串或字典")
	flagSet.StringVar(&options.ConnectionString, "cn", "", "连接串（简写）")
	flagSet.StringVar(&options.Vendor, "vendor", "", "厂商")
	flagSet.StringVar(&options.Protocol, "protocol", "tcp", "传输协议")
	flagSet.IntVar(&options.Threads, "threads", 1, "并发数")
	flagSet.IntVar(&options.Timeout, "timeout", constants.RTSP_STREAM_TIMEOUT, "流探测超时（秒）")
	flagSet.BoolVar(&options.MultiChannel, "multi-channel", false, "优先多通道路径")
	flagSet.BoolVar(&options.NoCache, "no-cache", false, "禁用缓存")

	verbose := flagSet.Bool("verbose", false, "输出判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出判定依据（简写）")

	url := ""
	output := ""

	flagSet.StringVar(&url, "url", "", "待探测的 RTSP URL")
	flagSet.StringVar(&output, "out", "", "输出文件路径")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"-P": true, "--rtsp-port": true,
		"-u": true, "--username": true,
		"-p": true, "--password": true,
		"-cn": true, "--connection-string": true,
		"--vendor": true, "--protocol": true,
		"--threads": true, "--timeout": true,
		"--url": true, "--out": true,
	})

	done, err := ParseFlagSet(flagSet, flags, rtspUsage)
	if done {
		return options, nil, "", "", true, err
	}

	if err != nil {
		return options, nil, "", "", true, err
	}

	if options.Timeout <= 0 {
		return options, nil, "", "", false, errors.New("--timeout 必须大于 0")
	}

	utilities.SetVerbose(*verbose)

	return options, positional, url, output, false, nil
}

// resolveWorkingAttempt 找到一条可用的 RTSP 组合：
// 缓存命中直接用；否则做一次范围受限的爆破。
func resolveWorkingAttempt(ctx context.Context, options *model.ScanOptions, timeout time.Duration) (*model.RtspAttempt, error) {
	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		return nil, fmt.Errorf("RTSP 知识库加载失败: %w", err)
	}

	if !options.NoCache {
		if document := storage.LoadTarget(options.Target); document != nil {
			if cached := storage.CachedRtspAuth(document); cached != nil && options.Username == "" && options.Password == "" {
				probe := rtsp.Probe(ctx, cached.URL, timeout)
				if probe.StreamAvailable {
					utilities.Info("复用缓存中的 RTSP 组合: %s", cached.URL)
					return cached, nil
				}

				utilities.Warn("缓存中的 RTSP 组合已失效")
			}
		}
	}

	ports := ResolveRtspPorts(ctx, options.Target, knowledge, options.RtspPort, nil, time.Duration(constants.RTSP_PORT_TIMEOUT)*time.Second)
	if len(ports) == 0 {
		return nil, errors.New("未发现可用的 RTSP 端口")
	}

	vendor := options.Vendor
	if vendor == "" {
		vendor = detectVendorFromBanner(ctx, options, knowledge, ports)
	}

	vendorEntry := storage.FindVendorEntry(vendor, knowledge)

	onvifResult := OnvifScanResult{}
	usernames, passwords := resolveRtspCredentials(options, knowledge, vendorEntry, onvifResult)
	paths := BuildRtspPaths(options, knowledge, vendorEntry, nil, false)

	attempts := BuildRtspAttempts(options.Target, ports, paths, usernames, passwords, options.Protocol)
	if len(attempts) == 0 {
		return nil, errors.New("无法生成 RTSP 组合")
	}

	printAttemptPlan(options, len(attempts), len(ports), len(paths))

	result := RunRtspBruteforce(ctx, attempts, timeout, options.Threads, true)
	if result.Match == nil {
		return nil, errors.New("未能找到可用的 RTSP 组合\n" + rtspFailureHint(options))
	}

	if !options.NoCache {
		storage.UpsertRtspSuccess(options.Target, *result.Match)
	}

	return result.Match, nil
}

// rtspBannerOnly 只取横幅。
func rtspBannerOnly(ctx context.Context, options *model.ScanOptions, timeout time.Duration) error {
	knowledge, err := storage.LoadRtspKnowledgeBase()
	if err != nil {
		return fmt.Errorf("RTSP 知识库加载失败: %w", err)
	}

	ports := ResolveRtspPorts(ctx, options.Target, knowledge, options.RtspPort, nil, time.Duration(constants.RTSP_PORT_TIMEOUT)*time.Second)
	if len(ports) == 0 {
		return errors.New("未发现可用的 RTSP 端口")
	}

	return printRtspBanner(ctx, options, nil, ports, timeout)
}

// rtspProbeURL 探测一条显式 URL。
func rtspProbeURL(ctx context.Context, url string, timeout time.Duration) error {
	if url == "" {
		return errors.New("probe 动作需要 --url rtsp://...")
	}

	result := rtsp.Probe(ctx, url, timeout)

	pairs := []utilities.KeyValue{
		{Key: "URL", Value: result.URL},
		{Key: "状态码", Value: fmt.Sprintf("%d", result.StatusCode)},
		{Key: "原因", Value: result.Reason},
		{Key: "认证方案", Value: result.AuthScheme},
		{Key: "凭据有效", Value: formatBool(result.CredentialsValid)},
		{Key: "路径有效", Value: formatBool(result.PathValid)},
		{Key: "可播", Value: formatBool(result.StreamAvailable)},
		{Key: "错误", Value: result.Error},
	}

	utilities.Block(pairs, 3)

	if result.StreamAvailable {
		utilities.Success("该 URL 可以播放")
		return nil
	}

	return errors.New("该 URL 不可播放")
}

// formatBool 把布尔值渲染成「是/否」，避免英文 true/false
// 与中文输出混排。
func formatBool(value bool) string {
	if value {
		return "是"
	}

	return "否"
}
