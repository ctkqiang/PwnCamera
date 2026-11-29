// scan.go 是 `pwncamera scan <目标>` 的主流程：
//
//	校验 → 初始化运行期目录 → 检查外部依赖 → 加载知识库
//	     → 复用缓存 → 目标可达性 → ONVIF 链路 → RTSP 链路
//
// 顺序有讲究：先做无网络副作用的自检，任何一步失败都能立刻退出而
// 不产生「半截扫描」；可达性检查放在缓存加载之后，因为即便 ICMP
// 被过滤，已有缓存仍可让用户选择继续。
package functions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// moveList 实现可重复的 --move 参数。
type moveList []string

func (m *moveList) String() string { return strings.Join(*m, ";") }

func (m *moveList) Set(value string) error {
	*m = append(*m, value)
	return nil
}

// scanUsage 是 scan 子命令的帮助文本。

// Scan 是 scan 子命令的实现。
func Scan(arguments []string) error {
	options, done, err := parseScanOptions(arguments)
	if err != nil {
		return err
	}

	if done {
		return nil
	}

	return runScan(options)
}

// parseScanOptions 解析并校验 scan 的参数。
func parseScanOptions(arguments []string) (*model.ScanOptions, bool, error) {
	options := &model.ScanOptions{
		Protocol: "tcp",
		Threads:  constants.DEFAULT_THREADS,
	}

	flagSet := NewFlagSet("scan")

	flagSet.IntVar(&options.OnvifPort, "onvif-port", 0, "ONVIF 端口")
	flagSet.IntVar(&options.OnvifPort, "oP", 0, "ONVIF 端口（简写）")
	flagSet.StringVar(&options.OnvifUsername, "onvif-username", "", "ONVIF 用户名或字典")
	flagSet.StringVar(&options.OnvifUsername, "ou", "", "ONVIF 用户名（简写）")
	flagSet.StringVar(&options.OnvifPassword, "onvif-password", "", "ONVIF 口令或字典")
	flagSet.StringVar(&options.OnvifPassword, "op", "", "ONVIF 口令（简写）")
	flagSet.BoolVar(&options.SkipOnvif, "skip-onvif", false, "跳过 ONVIF")
	flagSet.BoolVar(&options.SkipOnvif, "so", false, "跳过 ONVIF（简写）")

	flagSet.IntVar(&options.RtspPort, "rtsp-port", 0, "RTSP 端口")
	flagSet.IntVar(&options.RtspPort, "P", 0, "RTSP 端口（简写）")
	flagSet.StringVar(&options.Username, "username", "", "RTSP 用户名或字典")
	flagSet.StringVar(&options.Username, "u", "", "RTSP 用户名（简写）")
	flagSet.StringVar(&options.Password, "password", "", "RTSP 口令或字典")
	flagSet.StringVar(&options.Password, "p", "", "RTSP 口令（简写）")
	flagSet.StringVar(&options.ConnectionString, "connection-string", "", "RTSP 连接串或字典")
	flagSet.StringVar(&options.ConnectionString, "cn", "", "RTSP 连接串（简写）")
	flagSet.BoolVar(&options.SkipRtsp, "skip-rtsp", false, "跳过 RTSP")
	flagSet.BoolVar(&options.SkipRtsp, "sr", false, "跳过 RTSP（简写）")

	flagSet.StringVar(&options.Protocol, "protocol", "tcp", "RTSP 传输协议")
	flagSet.IntVar(&options.Timeout, "timeout", constants.RTSP_STREAM_TIMEOUT, "流探测超时（秒）")
	flagSet.StringVar(&options.Vendor, "vendor", "", "手工指定厂商")
	flagSet.BoolVar(&options.Banner, "banner", false, "只抓横幅")
	flagSet.BoolVar(&options.MultiChannel, "multi-channel", false, "优先多通道路径")
	flagSet.BoolVar(&options.Legacy, "legacy", false, "使用 ffplay 预览")
	flagSet.StringVar(&options.Record, "record", "", "录像文件名（auto 自动命名）")
	flagSet.StringVar(&options.Snapshot, "snapshot", "", "抓拍文件名（auto 自动命名）")
	flagSet.BoolVar(&options.NoVideo, "no-video", false, "不拉流")

	flagSet.BoolVar(&options.NoCache, "no-cache", false, "禁用缓存")
	flagSet.BoolVar(&options.Fresh, "fresh", false, "忽略缓存但写入新结果")
	flagSet.BoolVar(&options.SkipReachability, "skip-reachability", false, "跳过可达性检查")
	flagSet.BoolVar(&options.SkipReachability, "srt", false, "跳过可达性检查（简写）")

	flagSet.BoolVar(&options.Reboot, "reboot", false, "重启设备")
	flagSet.BoolVar(&options.Reset, "reset", false, "恢复出厂")
	flagSet.StringVar(&options.Deface, "deface", "", "OSD 覆盖画面")
	flagSet.BoolVar(&options.Undeface, "undeface", false, "还原 OSD")
	flagSet.BoolVar(&options.Shell, "shell", false, "ONVIF 交互 shell")

	moves := moveList{}
	flagSet.Var(&moves, "move", "PTZ 移动（方向,秒）")

	flagSet.IntVar(&options.Threads, "threads", constants.DEFAULT_THREADS, "并发数")

	valueFlags := map[string]bool{
		"--onvif-port": true, "-oP": true,
		"--onvif-username": true, "-ou": true,
		"--onvif-password": true, "-op": true,
		"--rtsp-port": true, "-P": true,
		"--username": true, "-u": true,
		"--password": true, "-p": true,
		"--connection-string": true, "-cn": true,
		"--protocol": true, "--timeout": true, "--vendor": true,
		"--record": true, "--snapshot": true, "--threads": true,
		"--deface": true, "--move": true,
	}

	flags, positional := SplitArguments(arguments, valueFlags)

	done, err := ParseFlagSet(flagSet, flags, scanUsage)
	if done {
		if err != nil {
			return options, true, err
		}

		return options, true, nil
	}

	if err != nil {
		return options, true, err
	}

	if len(positional) == 0 {
		return options, true, errors.New("缺少目标。\n\n" + scanUsage)
	}

	// 位置参数是目标。
	target := positional[0]

	validated, validationError := ValidateTarget(target)
	if validationError != nil {
		return options, true, validationError
	}

	options.Target = validated

	for _, raw := range moves {
		move, moveError := ParsePtzMove(raw)
		if moveError != nil {
			return options, true, moveError
		}

		options.Move = append(options.Move, move)
	}

	if err := validateScanOptions(options); err != nil {
		return options, true, err
	}

	return options, false, nil
}

// validateScanOptions 做参数互斥校验。
//
// 这些组合之所以要显式拒绝，是因为它们语义上矛盾：例如
// 「--reboot 且 --skip-onvif」等于要求用一条被关掉的信道执行动作。
func validateScanOptions(options *model.ScanOptions) error {
	actions := []struct {
		enabled bool
		name    string
	}{
		{options.Reboot, "--reboot"},
		{options.Reset, "--reset"},
		{options.Deface != "", "--deface"},
		{options.Undeface, "--undeface"},
		{options.Shell, "--shell"},
		{len(options.Move) > 0, "--move"},
	}

	if options.SkipOnvif {
		for _, action := range actions {
			if action.enabled {
				return fmt.Errorf("%s 不能与 --skip-onvif 同时使用", action.name)
			}
		}
	}

	// 动作两两互斥：同一时刻只允许一个状态变更指令。
	enabled := make([]string, 0, len(actions))
	for _, action := range actions {
		if action.enabled {
			enabled = append(enabled, action.name)
		}
	}

	if len(enabled) > 1 {
		return fmt.Errorf("%s 不能同时使用，一次只允许一个 ONVIF 动作", strings.Join(enabled, "、"))
	}

	if options.Record != "" && options.Snapshot != "" {
		return errors.New("--record 与 --snapshot 不能同时使用")
	}

	if options.Timeout <= 0 {
		return errors.New("--timeout 必须大于 0")
	}

	if options.Protocol != "tcp" && options.Protocol != "udp" {
		return fmt.Errorf("--protocol 只支持 tcp 或 udp，收到: %s", options.Protocol)
	}

	return nil
}

// runScan 执行扫描主流程。
func runScan(options *model.ScanOptions) error {
	ctx, stop := interruptContext()
	defer stop()

	if err := initializeEnvironment(options); err != nil {
		return err
	}

	onvifKnowledge, onvifError := storage.LoadOnvifKnowledgeBase()
	if onvifError != nil {
		utilities.Warn("ONVIF 知识库加载失败，ONVIF 链路将被跳过: %v", onvifError)
		options.SkipOnvif = true
	}

	rtspKnowledge, rtspError := storage.LoadRtspKnowledgeBase()
	if rtspError != nil {
		utilities.Warn("RTSP 知识库加载失败，RTSP 链路将被跳过: %v", rtspError)
		options.SkipRtsp = true
	}

	if !options.SkipRtsp && options.Vendor != "" {
		if storage.FindVendorEntry(options.Vendor, rtspKnowledge) == nil {
			utilities.Warn("知识库中找不到厂商: %s", options.Vendor)
			utilities.Info("用 `pwncamera vendors` 查看支持的厂商")
			options.Vendor = ""
		}
	}

	cacheDocument := loadTargetCache(options)

	if !checkReachability(options) {
		return errors.New("目标不可达，已中止")
	}

	// 用户在前置交互里按了 CTRL-C：按「中止」而非「失败」上报。
	if ctx.Err() != nil {
		return utilities.ErrInterrupted
	}

	result := OnvifScanResult{}

	if !options.SkipOnvif {
		utilities.Heading("ONVIF", options.Target)
		result = RunOnvifScan(ctx, options, onvifKnowledge, cacheDocument)

		// 动作模式到此结束：动作已执行（或失败），不再跑 RTSP。
		if options.HasOnvifAction() {
			if !result.PostActionDone {
				return errors.New("ONVIF 动作未完成")
			}

			return nil
		}
	} else {
		utilities.Warn("按用户要求跳过 ONVIF")
	}

	if options.SkipRtsp {
		utilities.Warn("按用户要求跳过 RTSP")
		return nil
	}

	if err := runRtspFlow(ctx, options, rtspKnowledge, result, cacheDocument); err != nil {
		if ctx.Err() != nil {
			return utilities.ErrInterrupted
		}

		return err
	}

	return nil
}

// runRtspFlow 是 RTSP 侧主流程。
func runRtspFlow(ctx context.Context, options *model.ScanOptions, kb model.RtspKnowledgeBase, onvifResult OnvifScanResult, cacheDocument *model.CacheDocument) error {
	utilities.Heading("RTSP", options.Target)

	timeout := time.Duration(options.Timeout) * time.Second
	portTimeout := time.Duration(constants.RTSP_PORT_TIMEOUT) * time.Second

	if options.Banner {
		ports := ResolveRtspPorts(ctx, options.Target, kb, options.RtspPort, onvifResult.Streams, portTimeout)
		return printRtspBanner(ctx, options, cacheDocument, ports, portTimeout)
	}

	// 缓存里的成功组合先验一次：命中就省掉整轮爆破。
	if attempt := tryCachedRtspAuth(ctx, options, cacheDocument, timeout); attempt != nil {
		utilities.Success("缓存中的 RTSP 组合仍然有效")
		utilities.Block([]utilities.KeyValue{
			{Key: "URL", Value: attempt.URL},
			{Key: "协议", Value: attempt.Protocol},
		}, 3)

		return HandleRtspStream(ctx, options, *attempt)
	}

	ports := ResolveRtspPorts(ctx, options.Target, kb, options.RtspPort, onvifResult.Streams, portTimeout)
	if len(ports) == 0 {
		return errors.New("未发现可用的 RTSP 服务")
	}

	vendor := resolveVendor(ctx, options, kb, ports, onvifResult.Manufacturer, cacheDocument)
	vendorEntry := storage.FindVendorEntry(vendor, kb)

	usernames, passwords := resolveRtspCredentials(options, kb, vendorEntry, onvifResult)
	paths := BuildRtspPaths(options, kb, vendorEntry, onvifResult.Streams, false)

	attempts := BuildRtspAttempts(options.Target, ports, paths, usernames, passwords, options.Protocol)
	attempts = PrioritizeOnvifAttempts(attempts, onvifSessionAuth(onvifResult))

	if len(attempts) == 0 {
		return errors.New("无法生成任何 RTSP 组合")
	}

	printAttemptPlan(options, len(attempts), len(ports), len(paths))

	bruteForce := RunRtspBruteforce(ctx, attempts, timeout, options.Threads, true)

	// 第一轮全败时，若厂商未知且用户确认，再做一次全厂商路径穷举。
	if bruteForce.Match == nil && vendor == "" && len(ResolveConnectionStrings(options.ConnectionString)) == 0 {
		exhaustive := BuildRtspPaths(options, kb, nil, onvifResult.Streams, true)
		exhaustiveAttempts := BuildRtspAttempts(options.Target, ports, exhaustive, usernames, passwords, options.Protocol)

		if len(exhaustiveAttempts) > len(attempts) {
			utilities.Warn("按通用路径未能找到可用流，可尝试穷举全部 %d 条厂商路径", len(exhaustive))

			confirmed, confirmError := utilities.Confirm("执行穷举扫描?", false)
			if confirmError == nil && confirmed {
				utilities.Info("穷举 %d 条路径 × %d 个凭据组合", len(exhaustive), len(usernames)*len(passwords))

				bruteForce = RunRtspBruteforce(ctx, exhaustiveAttempts, timeout, options.Threads, true)
			}
		}
	}

	if bruteForce.Match == nil {
		return fmt.Errorf("未能识别可用的 RTSP 流\n%s", rtspFailureHint(options))
	}

	match := bruteForce.Match

	utilities.Success("发现可用的 RTSP 流")
	utilities.Block([]utilities.KeyValue{
		{Key: "URL", Value: match.URL},
		{Key: "协议", Value: match.Protocol},
		{Key: "用户名", Value: match.Username},
		{Key: "口令", Value: match.Password},
	}, 3)

	if !options.NoCache {
		storage.UpsertRtspSuccess(options.Target, *match)
		utilities.Info2("已把 RTSP 组合写入缓存")
	}

	return HandleRtspStream(ctx, options, *match)
}

// initializeEnvironment 做运行期目录初始化和外部依赖检查。
func initializeEnvironment(options *model.ScanOptions) error {
	firstRun := storage.IsFirstRun()
	if firstRun {
		utilities.Info("检测到首次执行，初始化运行期目录...")
	}

	created, err := storage.EnsureRuntimeDirs()
	if err != nil {
		return fmt.Errorf("创建运行期目录失败: %w", err)
	}

	for _, path := range created {
		utilities.Info2("已创建目录: %s", path)
	}

	if firstRun {
		utilities.Success("pwncamera 初始化完成（%s）", storage.Runtime().Root)
	}

	// 依赖按需检查：只做 ONVIF 动作的运行不需要 ffmpeg 系列。
	dependencies := make([]string, 0, 3)

	if !options.SkipRtsp && !options.HasOnvifAction() {
		dependencies = append(dependencies, "ffprobe")

		if options.Record != "" || options.Snapshot != "" || (!options.NoVideo && !options.Legacy) {
			dependencies = append(dependencies, "ffmpeg")
		}

		// ffplay 只在 --legacy 预览时需要；录像走 ffmpeg，抓拍走 ffmpeg。
		if options.Legacy && !options.NoVideo {
			dependencies = append(dependencies, "ffplay")
		}
	}

	if len(dependencies) == 0 {
		return nil
	}

	ok, missing := common.CheckDependencies(dependencies)
	if ok {
		return nil
	}

	hint := ""
	for _, dependency := range missing {
		switch dependency {
		case "ffmpeg", "ffprobe", "ffplay":
			hint = "（安装方式：brew install ffmpeg / apt install ffmpeg）"
		}
	}

	return fmt.Errorf("缺少外部依赖: %s%s", strings.Join(missing, ", "), hint)
}

// loadTargetCache 按开关决定是否读取缓存。
func loadTargetCache(options *model.ScanOptions) *model.CacheDocument {
	if options.NoCache {
		return nil
	}

	if options.Fresh {
		utilities.Warn("按 --fresh 忽略缓存内容")
		return nil
	}

	document := storage.LoadTarget(options.Target)
	if document == nil {
		return nil
	}

	protocols := make([]string, 0, 2)

	if !options.SkipOnvif && storage.CachedOnvifAuth(document) != nil {
		protocols = append(protocols, "ONVIF")
	}

	if !options.SkipRtsp && storage.CachedRtspAuth(document) != nil {
		protocols = append(protocols, "RTSP")
	}

	if len(protocols) > 0 {
		utilities.Info("发现 %s 的缓存凭据（%s）", options.Target, strings.Join(protocols, "/"))
	}

	return document
}

// checkReachability 做 ICMP 可达性探测，不可达时请求用户确认。
func checkReachability(options *model.ScanOptions) bool {
	if options.SkipReachability {
		utilities.Warn("按用户要求跳过可达性检查")
		return true
	}

	// 没有 ping 命令（Termux 精简镜像、最小容器）时直接继续：
	// 「探测不了」和「不可达」是两件事，不该拦着用户。
	if !common.PingAvailable() {
		utilities.Info("系统没有 ping 命令，跳过 ICMP 检查（不影响后续探测）")
		return true
	}

	utilities.Info("检查目标 %s 是否可达...", options.Target)

	// 摄像头普遍丢弃 ICMP：这里的结果只用于提示，不直接判死。
	if common.IsHostReachable(options.Target, 2*time.Second, 2) {
		utilities.Success("目标看起来可达")
		return true
	}

	utilities.Warn("%s 未回应 ICMP，可能是防火墙过滤或主机离线", options.Target)

	confirmed, err := utilities.Confirm("是否仍然继续?", true)
	if err != nil {
		return false
	}

	return confirmed
}

// tryCachedRtspAuth 用缓存里的 RTSP 组合做一次验证。
func tryCachedRtspAuth(ctx context.Context, options *model.ScanOptions, document *model.CacheDocument, timeout time.Duration) *model.RtspAttempt {
	if options.NoCache || options.Fresh {
		return nil
	}

	// 用户显式给了新凭据时，缓存结论已不适用。
	if options.Username != "" || options.Password != "" {
		utilities.Warn("已提供显式 RTSP 凭据，忽略缓存中的凭据")
		return nil
	}

	cached := storage.CachedRtspAuth(document)
	if cached == nil {
		return nil
	}

	utilities.Info("验证缓存中的 RTSP 组合: %s", cached.URL)

	probe := rtsp.Probe(ctx, cached.URL, timeout)
	if !probe.StreamAvailable {
		utilities.Warn("缓存中的 RTSP 组合已失效")
		return nil
	}

	return cached
}

// resolveVendor 决定本次使用的厂商：显式 > ONVIF > 缓存 > 横幅识别。
func resolveVendor(ctx context.Context, options *model.ScanOptions, kb model.RtspKnowledgeBase, ports []int, manufacturer string, document *model.CacheDocument) string {
	switch {
	case options.Vendor != "":
		utilities.Info2("使用指定的 RTSP 厂商: %s", options.Vendor)
		return options.Vendor

	case manufacturer != "":
		utilities.Info2("从 ONVIF 推断 RTSP 厂商: %s", manufacturer)
		return manufacturer
	}

	if !options.NoCache && !options.Fresh {
		if cached := storage.CachedOnvifManufacturer(document); cached != "" {
			utilities.Info2("从缓存读取 RTSP 厂商: %s", cached)
			return cached
		}
	}

	if len(ResolveConnectionStrings(options.ConnectionString)) > 0 {
		return ""
	}

	return detectVendorFromBanner(ctx, options, kb, ports)
}

// detectVendorFromBanner 用 Server 头识别厂商。
func detectVendorFromBanner(ctx context.Context, options *model.ScanOptions, kb model.RtspKnowledgeBase, ports []int) string {
	for _, port := range ports {
		banner, err := rtsp.DetectBanner(ctx, options.Target, port, 3*time.Second)
		if err != nil || banner == "" {
			continue
		}

		if !options.NoCache {
			storage.UpsertRtspBanner(options.Target, model.RtspBanner{Port: port, Value: banner})
		}

		utilities.Info("端口 %d 的 RTSP 横幅: %s", port, banner)

		if vendor := storage.IdentifyVendorFromBanner(banner, kb); vendor != "" {
			utilities.Success("由横幅识别出 RTSP 厂商: %s", vendor)
			return vendor
		}
	}

	return ""
}

// resolveRtspCredentials 按优先级合并凭据来源。
func resolveRtspCredentials(options *model.ScanOptions, kb model.RtspKnowledgeBase, vendor *model.RtspVendor, onvifResult OnvifScanResult) ([]string, []string) {
	providedUsernames := ResolveCredentialValues(options.Username)
	providedPasswords := ResolveCredentialValues(options.Password)

	fixed := options.Username != "" && options.Password != ""

	if fixed {
		utilities.Info("使用用户提供的 RTSP 用户名与口令")
		return uniqueStrings(providedUsernames), uniqueStrings(providedPasswords)
	}

	usernames := make([]string, 0, 32)
	passwords := make([]string, 0, 32)

	if options.Username != "" {
		utilities.Info("使用用户提供的 RTSP 用户名")
		usernames = append(usernames, providedUsernames...)
	} else {
		if auth := onvifSessionAuth(onvifResult); auth != nil {
			usernames = append(usernames, auth.Username)
		}

		// ONVIF 返回的流地址里可能自带 userinfo，那是最准的线索。
		for _, stream := range onvifResult.Streams {
			parts := rtsp.ParseURL(stream)
			if parts.Username != "" {
				usernames = append(usernames, parts.Username)
			}
		}

		if vendor != nil {
			usernames = append(usernames, vendor.Creds.Usernames...)
		}

		usernames = append(usernames, kb.CommonCreds.Usernames...)
	}

	if options.Password != "" {
		utilities.Info("使用用户提供的 RTSP 口令")
		passwords = append(passwords, providedPasswords...)
	} else {
		if auth := onvifSessionAuth(onvifResult); auth != nil {
			passwords = append(passwords, auth.Password)
		}

		for _, stream := range onvifResult.Streams {
			parts := rtsp.ParseURL(stream)
			if parts.Password != "" {
				passwords = append(passwords, parts.Password)
			}
		}

		if vendor != nil {
			passwords = append(passwords, vendor.Creds.Passwords...)
		}

		passwords = append(passwords, kb.CommonCreds.Passwords...)
	}

	return uniqueStrings(usernames), uniqueStrings(passwords)
}

// onvifSessionAuth 返回 ONVIF 成功的凭据，供 RTSP 复用。
func onvifSessionAuth(result OnvifScanResult) *model.OnvifAuth {
	if result.Session == nil || result.Session.Client == nil {
		return nil
	}

	return &result.Session.Client.Auth
}

// printAttemptPlan 在爆破前把规模摊开，让用户能中途叫停。
func printAttemptPlan(options *model.ScanOptions, attempts int, ports int, paths int) {
	utilities.Info("尝试 %d 个 RTSP 组合：%d 个端口 × %d 条路径，并发 %d",
		attempts, ports, paths, defaultThreads(options.Threads))

	if attempts > 5000 {
		utilities.Warn("组合数较大，建议用 --username 或 --connection-string 收窄范围")
	}
}

// printRtspBanner 只抓横幅并退出。
func printRtspBanner(ctx context.Context, options *model.ScanOptions, document *model.CacheDocument, ports []int, timeout time.Duration) error {
	if cached := storage.CachedRtspBanner(document); cached != nil {
		utilities.Success("使用缓存的 RTSP 横幅（端口 %d）: %s", cached.Port, cached.Value)
		return nil
	}

	for _, port := range ports {
		banner, err := rtsp.DetectBanner(ctx, options.Target, port, timeout)
		if err != nil || banner == "" {
			continue
		}

		if !options.NoCache {
			storage.UpsertRtspBanner(options.Target, model.RtspBanner{Port: port, Value: banner})
			utilities.Info2("已把 RTSP 横幅写入缓存")
		}

		utilities.Success("端口 %d 的 RTSP 横幅: %s", port, banner)
		return nil
	}

	return errors.New("无法从已发现的 RTSP 端口取到横幅")
}

// rtspFailureHint 在找不到流时给出可操作的下一步建议。
func rtspFailureHint(options *model.ScanOptions) string {
	hints := []string{
		"提示：加 --multi-channel 尝试通道型路径；",
		"提示：用 -cn 指定厂商连接串；",
		"提示：先跑 ONVIF（不要加 --skip-onvif）从设备侧拿流地址。",
	}

	if options.Username != "" && options.Password != "" {
		hints = append(hints, "提示：--username/--password 已固定，失败说明凭据错误或路径不符。")
	}

	return strings.Join(hints, "\n")
}

// interruptContext 返回在 CTRL-C 时取消的 context。
//
// 用 context 而非 signal.Notify 直接退出：爆破与拉流都需要先清理
// （停 ffmpeg、关连接），硬退出会留下写了一半的 mp4。
func interruptContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-signals
		utilities.StopProgress()
		utilities.Warn("CTRL-C 已捕获，正在清理...")
		cancel()
	}()

	return ctx, func() {
		signal.Stop(signals)
		cancel()
	}
}
