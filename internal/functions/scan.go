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
	"sync"
	"syscall"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/audit"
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

	action := scanAuditAction(options)
	destructive := isScanDestructive(options)

	if guardErr := GuardTarget("scan", action, options.Target, destructive); guardErr != nil {
		return guardErr
	}

	started := time.Now()
	runErr := runScan(options)
	RecordCommandAudit("scan", action, options.Target, destructive, started, runErr, "")

	return runErr
}

func scanAuditAction(options *model.ScanOptions) string {
	switch {
	case options.Reboot:
		return "reboot"
	case options.Reset:
		return "reset"
	case options.Deface != "":
		return "deface"
	case options.Undeface:
		return "undeface"
	case options.Shell:
		return "shell"
	case len(options.Move) > 0:
		return "move"
	default:
		return "assess"
	}
}

func isScanDestructive(options *model.ScanOptions) bool {
	return options.Reboot || options.Reset || options.Deface != "" || options.Undeface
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
	flagSet.BoolVar(&options.Audit, "audit", false, "扫描后执行被动安全态势评估与已知 CVE 指纹匹配")

	flagSet.BoolVar(&options.Reboot, "reboot", false, "重启设备")
	flagSet.BoolVar(&options.Reset, "reset", false, "恢复出厂")
	flagSet.StringVar(&options.Deface, "deface", "", "OSD 覆盖画面")
	flagSet.BoolVar(&options.Undeface, "undeface", false, "还原 OSD")
	flagSet.BoolVar(&options.Shell, "shell", false, "ONVIF 交互 shell")

	moves := moveList{}
	flagSet.Var(&moves, "move", "PTZ 移动（方向,秒）")

	flagSet.IntVar(&options.Threads, "threads", constants.DEFAULT_THREADS, "并发数")
	rateSpec := flagSet.String("rate", "", "请求限速（如 2/s、30/m）")
	gentle := flagSet.Bool("gentle", false, "温和模式：单并发、1.5/s 限速并开启设备防锁定熔断")
	lockoutLimit := flagSet.Int("lockout-limit", 0, "连续异常熔断阈值（0 表示关闭）")

	verbose := flagSet.Bool("verbose", false, "输出每一步的判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出每一步的判定依据（简写）")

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
		"--rate": true, "--lockout-limit": true,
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
	Target := positional[0]

	validated, validationError := ValidateTarget(Target)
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

	if err := applyRateLimitOptions(options, *rateSpec, *gentle, *lockoutLimit); err != nil {
		return options, true, err
	}

	// -v 必须在解析后立刻生效：后续步骤行里的 Note 依赖这个开关。
	utilities.SetVerbose(*verbose)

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

// scanStepTotal 是 scan 的固定步骤数。
//
// 编号刻意保持稳定：被跳过的阶段仍然占位（显示为 [~]），
// 用户看到的「第几步」不会因为参数变化而漂移。
const scanStepTotal = 10

// RtspScanResult 汇总 RTSP 阶段的产出，供收尾摘要使用。
type RtspScanResult struct {
	Ports    []int
	Vendor   string
	Attempt  *model.RtspAttempt
	Channels int
}

// runScan 执行扫描主流程：每一步都先说明要做什么，再给结果与耗时。
func runScan(options *model.ScanOptions) error {
	started := time.Now()

	ctx, stop := InterruptContext()
	defer stop()

	// 1. 目标解析
	targetStep := utilities.StepStart(1, scanStepTotal, "目标解析", options.Target)
	targetStep.Note("接受 IPv4 / FQDN / 短主机名；不做反向 DNS，避免产生额外流量")
	targetStep.Done(options.Target)

	// 2. 运行环境
	envStep := utilities.StepStart(2, scanStepTotal, "运行环境", "目录 · 外部依赖")
	environmentBrief, envError := initializeEnvironment(options)
	if envError != nil {
		envStep.Fail(envError.Error())
		return envError
	}
	envStep.Done(environmentBrief)
	envStep.Note("数据目录：%s；可用 PWNCAMERA_HOME 改位置", storage.Runtime().Root)

	// 3. 知识库
	knowledgeStep := utilities.StepStart(3, scanStepTotal, "知识库", "端口表 · 厂商库")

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

	knowledgeStep.Done(fmt.Sprintf("%d ONVIF 端口 · %d RTSP 厂商 · %d 通用路径",
		len(onvifKnowledge.Ports), len(rtspKnowledge.Vendors), len(rtspKnowledge.CommonPaths)))
	knowledgeStep.Note("ONVIF 端口按事实标准优先；RTSP 先试 554/8554，再扫知识库其余端口")

	if !options.SkipRtsp && options.Vendor != "" {
		if storage.FindVendorEntry(options.Vendor, rtspKnowledge) == nil {
			knowledgeStep.Warn(fmt.Sprintf("知识库中找不到厂商 %q，改用通用路径", options.Vendor))
			options.Vendor = ""
		}
	}

	// 4. 缓存
	cacheStep := utilities.StepStart(4, scanStepTotal, "缓存检查", storage.CachePath(options.Target))
	cacheDocument := loadTargetCache(options)
	cacheStep.Done(cacheSummary(options, cacheDocument))
	cacheStep.Note("缓存文件：%s（--fresh 忽略内容，--no-cache 完全不读写）", storage.CachePath(options.Target))

	// 5. 可达性
	reachStep := utilities.StepStart(5, scanStepTotal, "可达性", options.Target)
	reachable, reachDetail := checkReachability(options)
	if !reachable {
		reachStep.Fail("目标不可达，已中止")
		return errors.New("目标不可达，已中止")
	}
	if reachDetail == "skipped" {
		reachStep.Skip("已跳过 ICMP 探测")
	} else {
		reachStep.Done(reachDetail)
	}

	// 用户在前置交互里按了 CTRL-C：按「中止」而非「失败」上报。
	if ctx.Err() != nil {
		return utilities.ErrInterrupted
	}

	onvifResult := OnvifScanResult{}

	// 6. ONVIF 认证
	authStep := utilities.StepStart(6, scanStepTotal, "ONVIF 认证", "端口 × 账号 × 口令")

	if options.SkipOnvif {
		authStep.Skip("按 --skip-onvif 跳过")
	} else {
		onvifPorts := ResolveOnvifPorts(options, onvifKnowledge)
		usernames, passwords := ResolveOnvifCredentials(options, onvifKnowledge)

		authStep.Note("端口：%s", joinInts(onvifPorts))
		authStep.Note("凭据来源：%s", onvifCredentialSource(options))
		authStep.Note("组合数：%d 端口 × %d 账号 × %d 口令，单次超时 3.5s",
			len(onvifPorts), len(usernames), len(passwords))

		session := AuthenticateOnvif(ctx, options, onvifKnowledge, cacheDocument)

		if session == nil || session.Client == nil {
			authStep.Fail("未找到可用 ONVIF 凭据")
		} else {
			onvifResult.Session = session
			authStep.Done(fmt.Sprintf("%s:%s @ %d", session.Username, session.Password, session.Port))

			// 7. ONVIF 枚举
			enumStep := utilities.StepStart(7, scanStepTotal, "ONVIF 枚举", "设备信息 · 账号 · 网络 · 流")
			enumStep.Note("读取设备信息 / 账号 / 网络 / 配置档 / 流地址 / 快照")

			onvifResult = EnumerateOnvif(ctx, options, session, cacheDocument)

			if options.HasOnvifAction() {
				if onvifResult.PostActionDone {
					enumStep.Done("动作已执行")
				} else {
					enumStep.Fail("动作未完成")
					return errors.New("ONVIF 动作未完成")
				}

				// 动作模式到此结束，不再跑 RTSP。
				printScanSummary(options, onvifResult, RtspScanResult{}, started)

				return nil
			}

			enumStep.Done(enumerationBrief(onvifResult))
		}
	}

	if ctx.Err() != nil {
		return utilities.ErrInterrupted
	}

	if options.SkipRtsp {
		skipRtspSteps(options)
		if options.Audit {
			runPostScanAudit(ctx, options, onvifResult, RtspScanResult{}, cacheDocument)
		}
		printScanSummary(options, onvifResult, RtspScanResult{}, started)

		return nil
	}

	// 8-10. RTSP 链路
	rtspResult, rtspFlowError := runRtspFlow(ctx, options, rtspKnowledge, onvifResult, cacheDocument)
	if rtspFlowError != nil {
		if ctx.Err() != nil {
			return utilities.ErrInterrupted
		}

		if options.Audit {
			runPostScanAudit(ctx, options, onvifResult, rtspResult, cacheDocument)
		}

		return rtspFlowError
	}

	if options.Audit {
		runPostScanAudit(ctx, options, onvifResult, rtspResult, cacheDocument)
	}

	printScanSummary(options, onvifResult, rtspResult, started)

	return nil
}

// runPostScanAudit 在 scan 末尾复用已采集的 ONVIF / RTSP 线索，补充被动 HTTP/TLS 与 CVE 评估。
func runPostScanAudit(ctx context.Context, options *model.ScanOptions, onvifResult OnvifScanResult, rtspResult RtspScanResult, cacheDocument *model.CacheDocument) {
	input := audit.Input{
		Target:       options.Target,
		Manufacturer: onvifResult.Manufacturer,
		OnvifUsers:   onvifResult.Users,
		RtspAttempt:  rtspResult.Attempt,
	}

	if onvifResult.DeviceInfo != nil {
		input.Manufacturer = onvifResult.DeviceInfo.Manufacturer
		input.Model = onvifResult.DeviceInfo.Model
		input.Firmware = onvifResult.DeviceInfo.Firmware
	}

	if onvifResult.Session != nil {
		input.OnvifPort = onvifResult.Session.Port
		input.OnvifAuth = &model.OnvifAuth{
			Host:     options.Target,
			Port:     onvifResult.Session.Port,
			Username: onvifResult.Session.Username,
			Password: onvifResult.Session.Password,
		}
	}

	if rtspResult.Attempt != nil {
		input.RtspPort = rtspResult.Attempt.Port
		if rtspResult.Attempt.Username == "" && rtspResult.Attempt.Password == "" {
			input.RtspAnonymous = true
		}
	} else if len(rtspResult.Ports) > 0 {
		input.RtspPort = rtspResult.Ports[0]
	}

	if cacheDocument != nil {
		if banner := storage.CachedRtspBanner(cacheDocument); banner != nil {
			input.RtspBanner = banner.Value
		}
		if input.Manufacturer == "" {
			input.Manufacturer = storage.CachedOnvifManufacturer(cacheDocument)
		}
	}

	if input.Manufacturer == "" && rtspResult.Vendor != "" {
		input.Manufacturer = rtspResult.Vendor
	}

	probeTimeout := 2 * time.Second
	input.HTTPProbes, input.TLSChecks = runPassiveHTTPAndTLSChecks(ctx, options.Target, defaultAuditHTTPPorts, probeTimeout)

	report := audit.Evaluate(input)
	PrintPostureReport(report)
}

// skipRtspSteps 在 --skip-rtsp 时把剩余步骤标记为跳过，保持编号完整。
func skipRtspSteps(options *model.ScanOptions) {
	for index := 8; index <= scanStepTotal; index++ {
		utilities.StepStart(index, scanStepTotal, "RTSP", "").Skip("按 --skip-rtsp 跳过")
	}

	if options.SkipOnvif {
		utilities.StepStart(6, scanStepTotal, "ONVIF", "").Skip("按 --skip-onvif 跳过")
	}
}

// runRtspFlow 是 RTSP 侧主流程（步骤 8-10）。
func runRtspFlow(ctx context.Context, options *model.ScanOptions, kb model.RtspKnowledgeBase, onvifResult OnvifScanResult, cacheDocument *model.CacheDocument) (RtspScanResult, error) {
	result := RtspScanResult{}

	timeout := time.Duration(options.Timeout) * time.Second
	portTimeout := time.Duration(constants.RTSP_PORT_TIMEOUT) * time.Second

	// 8. 端口
	portStep := utilities.StepStart(8, scanStepTotal, "RTSP 端口", options.Target)
	portStep.Note("顺序：用户指定端口 → ONVIF 流地址里的端口 → 知识库端口表")

	ports := ResolveRtspPorts(ctx, options.Target, kb, options.RtspPort, onvifResult.Streams, portTimeout)
	if len(ports) == 0 {
		portStep.Fail("没有端口回应 RTSP")
		return result, errors.New("未发现可用的 RTSP 服务")
	}

	result.Ports = ports
	portStep.Done(joinInts(ports))

	if options.Banner {
		bannerError := printRtspBanner(ctx, options, cacheDocument, ports, portTimeout)

		utilities.StepStart(9, scanStepTotal, "RTSP 凭据", "厂商路径 × 凭据池").Skip("--banner 模式只取横幅")
		utilities.StepStart(10, scanStepTotal, "通道与拉流", "").Skip("--banner 模式只取横幅")

		return result, bannerError
	}

	// 9. 凭据
	authStep := utilities.StepStart(9, scanStepTotal, "RTSP 凭据", "厂商路径 × 凭据池")

	// 缓存里的成功组合先验一次：命中就省掉整轮爆破。
	if attempt := tryCachedRtspAuth(ctx, options, cacheDocument, timeout); attempt != nil {
		result.Attempt = attempt
		authStep.Done("缓存组合有效: " + attempt.URL)

		return finishRtspStream(ctx, options, result)
	}

	vendor := resolveVendor(ctx, options, kb, ports, onvifResult.Manufacturer, cacheDocument)
	vendorEntry := storage.FindVendorEntry(vendor, kb)
	result.Vendor = vendor

	usernames, passwords := resolveRtspCredentials(options, kb, vendorEntry, onvifResult)
	paths := BuildRtspPaths(options, kb, vendorEntry, onvifResult.Streams, false)

	authStep.Note("厂商：%s", vendorOrGeneric(vendor))
	authStep.Note("路径来源：%s（%d 条）", rtspPathSource(options, vendorEntry, onvifResult), len(paths))
	authStep.Note("凭据池：%d 账号 × %d 口令，协议 %s，并发 %d",
		len(usernames), len(passwords), options.Protocol, defaultThreads(options.Threads))

	attempts := BuildRtspAttempts(options.Target, ports, paths, usernames, passwords, options.Protocol)
	attempts = PrioritizeOnvifAttempts(attempts, onvifSessionAuth(onvifResult))

	if len(attempts) == 0 {
		authStep.Fail("无法生成任何 RTSP 组合")
		return result, errors.New("无法生成任何 RTSP 组合")
	}

	printAttemptPlan(options, len(attempts), len(ports), len(paths))

	// 设备保护熔断：--lockout-limit / --gentle 开启，nil 表示禁用。
	// 两轮爆破共用一个 guard——第一轮已经把设备打到限流时，
	// 第二轮穷举只会让情况更糟。
	guard := common.NewLockoutGuard(options.LockoutThreshold)

	bruteForce := RunRtspBruteforce(ctx, attempts, timeout, options.Threads, true, guard)

	// 第一轮全败时，若厂商未知且用户确认，再做一次全厂商路径穷举。
	if bruteForce.Match == nil && bruteForce.LockoutReason == "" && vendor == "" && len(ResolveConnectionStrings(options.ConnectionString)) == 0 {
		exhaustive := BuildRtspPaths(options, kb, nil, onvifResult.Streams, true)
		exhaustiveAttempts := BuildRtspAttempts(options.Target, ports, exhaustive, usernames, passwords, options.Protocol)

		if len(exhaustiveAttempts) > len(attempts) {
			utilities.Warn("按通用路径未能找到可用流，可尝试穷举全部 %d 条厂商路径", len(exhaustive))

			confirmed, confirmError := utilities.Confirm("执行穷举扫描?", false)
			if confirmError == nil && confirmed {
				utilities.Note("穷举 %d 条路径 × %d 个凭据组合", len(exhaustive), len(usernames)*len(passwords))

				bruteForce = RunRtspBruteforce(ctx, exhaustiveAttempts, timeout, options.Threads, true, guard)
			}
		}
	}

	if bruteForce.Match == nil {
		if bruteForce.LockoutReason != "" {
			authStep.Fail("设备保护熔断，已中止爆破")
			return result, fmt.Errorf("RTSP 爆破被设备保护中止:\n%s", bruteForce.LockoutReason)
		}

		authStep.Fail("未找到可用组合")
		return result, fmt.Errorf("未能识别可用的 RTSP 流\n%s", rtspFailureHint(options))
	}

	match := bruteForce.Match
	result.Attempt = match

	authStep.Done(fmt.Sprintf("%s:%s @ %s", match.Username, match.Password, match.Path))

	if !options.NoCache {
		storage.UpsertRtspSuccess(options.Target, *match)
	}

	return finishRtspStream(ctx, options, result)
}

// finishRtspStream 执行步骤 10：通道枚举与拉流。
func finishRtspStream(ctx context.Context, options *model.ScanOptions, result RtspScanResult) (RtspScanResult, error) {
	streamStep := utilities.StepStart(10, scanStepTotal, "通道与拉流", "")
	streamStep.Note("通道模板检测：先用 1337/31337/65535 哨兵验证设备是否真的区分通道号")

	if result.Attempt == nil {
		streamStep.Skip("没有可用流")
		return result, nil
	}

	channels, streamError := HandleRtspStream(ctx, options, *result.Attempt)
	result.Channels = channels

	if streamError != nil {
		streamStep.Fail(streamError.Error())
		return result, streamError
	}

	if channels > 1 {
		streamStep.Done(fmt.Sprintf("%d 个通道", channels))
	} else {
		streamStep.Done("流可用")
	}

	return result, nil
}

// printScanSummary 输出收尾摘要与下一步建议。
//
// 渗透现场的最后一屏决定「接下来做什么」，因此这里同时给出：
// 拿到的凭据/URL、落盘位置、可以直接复制的后续命令。
func printScanSummary(options *model.ScanOptions, onvifResult OnvifScanResult, rtspResult RtspScanResult, started time.Time) {
	pairs := []utilities.KeyValue{
		{Key: "目标", Value: options.Target},
		{Key: "耗时", Value: utilities.FormatDuration(time.Since(started))},
	}

	if onvifResult.Session != nil && onvifResult.Session.Client != nil {
		session := onvifResult.Session
		pairs = append(pairs, utilities.KeyValue{
			Key:   "ONVIF",
			Value: fmt.Sprintf("%s:%s @ %d", session.Username, session.Password, session.Port),
		})
	}

	if rtspResult.Attempt != nil {
		pairs = append(pairs, utilities.KeyValue{Key: "RTSP", Value: rtspResult.Attempt.URL})

		if rtspResult.Vendor != "" {
			pairs = append(pairs, utilities.KeyValue{Key: "厂商", Value: rtspResult.Vendor})
		}
	}

	if rtspResult.Channels > 1 {
		pairs = append(pairs, utilities.KeyValue{Key: "通道", Value: fmt.Sprintf("%d 个", rtspResult.Channels)})
	}

	if !options.NoCache {
		pairs = append(pairs, utilities.KeyValue{Key: "缓存", Value: storage.CachePath(options.Target)})
	}

	utilities.Heading("结果", "")

	if len(pairs) <= 2 {
		utilities.Warn("未取得可用凭据或流地址")
	}

	utilities.Block(pairs, 2)

	next := make([]string, 0, 3)

	if rtspResult.Attempt != nil {
		next = append(next,
			fmt.Sprintf("%s rtsp record %s --out auto", constants.TOOL_NAME, options.Target),
			fmt.Sprintf("%s rtsp channels %s --multi-channel", constants.TOOL_NAME, options.Target),
		)
	}

	if onvifResult.Session != nil && onvifResult.Session.Client != nil {
		next = append(next, fmt.Sprintf("%s onvif info %s", constants.TOOL_NAME, options.Target))
	}

	if len(next) > 0 {
		utilities.Heading("下一步", "")

		for _, command := range next {
			utilities.Printf("  %s %s\n", utilities.Cyan("$"), command)
		}
	}
}

// enumerationBrief 生成 ONVIF 枚举结果的一行摘要。
func enumerationBrief(result OnvifScanResult) string {
	parts := make([]string, 0, 3)

	if result.Manufacturer != "" {
		parts = append(parts, result.Manufacturer)
	}

	if len(result.Streams) > 0 {
		parts = append(parts, fmt.Sprintf("%d 条流", len(result.Streams)))
	}

	if len(parts) == 0 {
		return "已完成"
	}

	return strings.Join(parts, " · ")
}

// onvifCredentialSource 说明 ONVIF 凭据来自哪里，verbose 模式下用于解释行为。
func onvifCredentialSource(options *model.ScanOptions) string {
	switch {
	case options.OnvifUsername != "" && options.OnvifPassword != "":
		return "用户指定（用户名 + 口令）"
	case options.OnvifUsername != "":
		return "用户指定用户名 + 知识库口令表"
	case options.OnvifPassword != "":
		return "知识库用户名表 + 用户指定口令"
	default:
		return "知识库弱口令表"
	}
}

// vendorOrGeneric 把空厂商渲染成可读文本。
func vendorOrGeneric(vendor string) string {
	if vendor == "" {
		return "未知（使用通用路径）"
	}

	return vendor
}

// rtspPathSource 说明 RTSP 路径集合的来源。
func rtspPathSource(options *model.ScanOptions, vendor *model.RtspVendor, onvifResult OnvifScanResult) string {
	switch {
	case len(ResolveConnectionStrings(options.ConnectionString)) > 0:
		return "用户提供的连接串"
	case len(onvifResult.Streams) > 0:
		return "ONVIF 提取的流地址"
	case vendor != nil:
		return "厂商知识库"
	default:
		return "通用路径表"
	}
}

// initializeEnvironment 做运行期目录初始化与外部依赖检查，返回一行摘要。
func initializeEnvironment(options *model.ScanOptions) (string, error) {
	created, err := storage.EnsureRuntimeDirs()
	if err != nil {
		return "", fmt.Errorf("创建运行期目录失败: %w", err)
	}

	// 依赖按需检查：只做 ONVIF 动作的运行不需要 ffmpeg 系列。
	dependencies := make([]string, 0, 3)

	if !options.SkipRtsp && !options.HasOnvifAction() {
		dependencies = append(dependencies, "ffprobe")

		if options.Record != "" || options.Snapshot != "" || (!options.NoVideo && !options.Legacy) {
			dependencies = append(dependencies, "ffmpeg")
		}

		// ffplay 只在 --legacy 预览时需要；录像与抓拍都走 ffmpeg。
		if options.Legacy && !options.NoVideo {
			dependencies = append(dependencies, "ffplay")
		}
	}

	dependencyBrief := "无需外部依赖"
	if len(dependencies) > 0 {
		ok, missing := common.CheckDependencies(dependencies)
		if !ok {
			hint := ""
			for _, dependency := range missing {
				switch dependency {
				case "ffmpeg", "ffprobe", "ffplay":
					hint = "（安装：brew install ffmpeg / apt install ffmpeg / pkg install ffmpeg）"
				}
			}

			return "", fmt.Errorf("缺少外部依赖: %s%s", strings.Join(missing, ", "), hint)
		}

		dependencyBrief = "依赖就绪: " + strings.Join(dependencies, ", ")
	}

	if len(created) > 0 {
		return fmt.Sprintf("初始化 %d 个目录 · %s", len(created), dependencyBrief), nil
	}

	return fmt.Sprintf("目录就绪 · %s", dependencyBrief), nil
}

// loadTargetCache 按开关决定是否读取缓存。
func loadTargetCache(options *model.ScanOptions) *model.CacheDocument {
	if options.NoCache {
		return nil
	}

	if options.Fresh {
		return nil
	}

	return storage.LoadTarget(options.Target)
}

// cacheSummary 生成缓存检查的一行结论。
func cacheSummary(options *model.ScanOptions, document *model.CacheDocument) string {
	switch {
	case options.NoCache:
		return "已禁用（--no-cache）"
	case options.Fresh:
		return "忽略旧内容（--fresh），命中结果仍会写入"
	case document == nil:
		return "无缓存记录"
	}

	protocols := make([]string, 0, 2)

	if !options.SkipOnvif && storage.CachedOnvifAuth(document) != nil {
		protocols = append(protocols, "ONVIF")
	}

	if !options.SkipRtsp && storage.CachedRtspAuth(document) != nil {
		protocols = append(protocols, "RTSP")
	}

	if len(protocols) == 0 {
		return "有缓存文件，无可用凭据"
	}

	return "命中 " + strings.Join(protocols, "/") + " 凭据"
}

// checkReachability 做可达性探测。返回 (是否继续, 说明)；
// 说明为 "skipped" 时上层显示为跳过。
func checkReachability(options *model.ScanOptions) (bool, string) {
	if options.SkipReachability {
		return true, "skipped"
	}

	// 没有 ping 命令（Termux 精简镜像、最小容器）时直接继续：
	// 「探测不了」和「不可达」是两件事，不该拦着用户。
	if !common.PingAvailable() {
		return true, "skipped"
	}

	// 摄像头普遍丢弃 ICMP：这里的结果只用于提示，不直接判死。
	if common.IsHostReachable(options.Target, 2*time.Second, 2) {
		return true, "ICMP 可达"
	}

	utilities.Warn("%s 未回应 ICMP，可能是防火墙过滤或主机离线", options.Target)

	confirmed, err := utilities.Confirm("是否仍然继续?", true)
	if err != nil {
		return false, "用户中止"
	}

	return confirmed, "不可达但用户要求继续"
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

	utilities.Note("验证缓存中的 RTSP 组合：%s", cached.URL)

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

var (
	executionCtxMu sync.RWMutex
	executionCtx   context.Context
)

// WithExecutionContext 在 fn 运行期间绑定父级 context，使移动端终端等调用方
// 可以通过 context 取消正在执行的 CLI 子命令，而不依赖 OS 信号。
func WithExecutionContext(ctx context.Context, fn func() error) error {
	executionCtxMu.Lock()
	previous := executionCtx
	executionCtx = ctx
	executionCtxMu.Unlock()

	defer func() {
		executionCtxMu.Lock()
		executionCtx = previous
		executionCtxMu.Unlock()
	}()

	return fn()
}

// interruptContext 返回在 CTRL-C 或外部父 context 取消时中止的 context。
//
// 用 context 而非 signal.Notify 直接退出：爆破与拉流都需要先清理
// （停 ffmpeg、关连接），硬退出会留下写了一半的 mp4。
func InterruptContext() (context.Context, context.CancelFunc) {
	executionCtxMu.RLock()
	parent := executionCtx
	executionCtxMu.RUnlock()

	if parent == nil {
		parent = context.Background()
	}

	ctx, cancel := context.WithCancel(parent)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)

	done := make(chan struct{})
	var stopOnce sync.Once

	go func() {
		select {
		case <-signals:
			utilities.StopProgress()
			utilities.Warn("CTRL-C 已捕获，正在清理...")
			cancel()
		case <-done:
		}
	}()

	return ctx, func() {
		stopOnce.Do(func() {
			signal.Stop(signals)
			cancel()
			close(done)
		})
	}
}
