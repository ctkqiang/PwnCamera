// onvif_commands.go 实现 `pwncamera onvif <动作>` 子命令族。
//
// 与 scan 的 ONVIF 动作开关（--reboot/--move/...）是同一批能力的两条
// 入口：scan 面向「一次完整的设备评估」，onvif 面向「我只想动这一下」。
// 两者都走 Authenticate → 动作 的同一条实现，避免行为分叉。
package functions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Onvif 是 onvif 子命令的实现。
func Onvif(arguments []string) error {
	if len(arguments) == 0 {
		utilities.Println(onvifUsage)
		return nil
	}

	action := strings.ToLower(arguments[0])

	if action == "-h" || action == "--help" || action == "help" {
		utilities.Println(onvifUsage)
		return nil
	}

	// 先校验动作名再认证：拼错的子命令不该对目标发起任何请求，
	// 否则「敲错一个字母」也会在设备日志里留下一次认证尝试。
	if !isKnownOnvifAction(action) {
		return fmt.Errorf("未知的 ONVIF 动作: %s\n\n%s", action, onvifUsage)
	}

	rest := arguments[1:]

	options, positional, done, err := parseOnvifOptions(rest)
	if err != nil {
		return err
	}

	// 帮助已打印：不要再用空参数报「缺少目标」。
	if done {
		return nil
	}

	if len(positional) == 0 {
		return errors.New("缺少目标。\n\n" + onvifUsage)
	}

	Target, targetError := ValidateTarget(positional[0])
	if targetError != nil {
		return targetError
	}

	options.Target = Target

	destructive := action == "reboot" || action == "reset" || action == "deface" || action == "undeface"
	if guardErr := GuardTarget("onvif", action, Target, destructive); guardErr != nil {
		return guardErr
	}

	started := time.Now()
	runErr := runOnvifAction(action, options, positional[1:])
	RecordCommandAudit("onvif", action, Target, destructive, started, runErr, "")

	return runErr
}

func runOnvifAction(action string, options *model.ScanOptions, extra []string) error {
	Target := options.Target

	ctx, stop := InterruptContext()
	defer stop()

	client, auth, err := connectOnvif(ctx, options)
	if err != nil {
		return err
	}

	utilities.Success("ONVIF 已连接: %s（缓存可复用该凭据）", client.String())

	if !options.NoCache {
		storage.UpsertOnvifSuccess(Target, *auth, "", nil)
	}

	switch action {
	case "info":
		return onvifInfo(ctx, client)

	case "users":
		return onvifUsers(ctx, client)

	case "network":
		return onvifNetwork(ctx, client)

	case "profiles":
		return onvifProfiles(ctx, client)

	case "streams":
		return onvifStreams(ctx, client)

	case "snapshots":
		return onvifSnapshots(ctx, client)

	case "osd":
		return onvifOSD(ctx, client)

	case "logs":
		return onvifLogs(ctx, client)

	case "ptz":
		return onvifPtzStatus(ctx, client)

	case "reboot":
		confirmed, confirmError := utilities.Confirm("确认重启目标?", false)
		if confirmError != nil || !confirmed {
			utilities.Info("已取消")
			return nil
		}

		if err := client.SystemReboot(ctx); err != nil {
			return fmt.Errorf("重启失败: %w", err)
		}

		utilities.Success("重启请求已被受理")
		return nil

	case "reset":
		confirmed, confirmError := utilities.Confirm("确认恢复出厂设置?", false)
		if confirmError != nil || !confirmed {
			utilities.Info("已取消")
			return nil
		}

		if err := client.FactoryReset(ctx, "Hard"); err != nil {
			return fmt.Errorf("恢复出厂失败: %w", err)
		}

		utilities.Success("恢复出厂请求已被受理")
		return nil

	case "move":
		if len(extra) == 0 {
			return errors.New("用法: pwncamera onvif move <目标> <方向,秒>")
		}

		move, moveError := ParsePtzMove(extra[0])
		if moveError != nil {
			return moveError
		}

		options.Move = append(options.Move, move)

		if !RunPtzMoves(ctx, options, client) {
			return errors.New("PTZ 移动失败")
		}

		return nil

	case "deface":
		message := ""
		if len(extra) > 0 {
			message = extra[0]
		}

		options.Deface = message
		if options.Deface == "" {
			options.Deface = "PWNED"
		}

		if !RunDeface(ctx, options, client) {
			return errors.New("deface 失败")
		}

		return nil

	case "undeface":
		options.Undeface = true

		if !RunUndeface(ctx, options, client) {
			return errors.New("undeface 失败")
		}

		return nil

	case "shell":
		options.Shell = true
		RunOnvifShell(ctx, options, client)
		return nil

	default:
		return fmt.Errorf("未知的 ONVIF 动作: %s\n\n%s", action, onvifUsage)
	}
}

// onvifActions 是支持的动作名集合，供参数校验与帮助共用。
var onvifActions = map[string]bool{
	"info": true, "users": true, "network": true, "profiles": true,
	"streams": true, "snapshots": true, "osd": true, "logs": true,
	"ptz": true, "reboot": true, "reset": true, "move": true,
	"deface": true, "undeface": true, "shell": true,
}

// isKnownOnvifAction 判断动作名是否受支持。
func isKnownOnvifAction(action string) bool {
	return onvifActions[strings.ToLower(strings.TrimSpace(action))]
}

// parseOnvifOptions 解析 onvif 子命令的通用开关，返回选项与位置参数。
func parseOnvifOptions(arguments []string) (*model.ScanOptions, []string, bool, error) {
	options := &model.ScanOptions{
		Protocol: "tcp",
		Threads:  1,
	}

	flagSet := NewFlagSet("onvif")

	flagSet.IntVar(&options.OnvifPort, "onvif-port", 0, "ONVIF 端口")
	flagSet.IntVar(&options.OnvifPort, "oP", 0, "ONVIF 端口（简写）")
	flagSet.StringVar(&options.OnvifUsername, "onvif-username", "", "ONVIF 用户名或字典")
	flagSet.StringVar(&options.OnvifUsername, "ou", "", "ONVIF 用户名（简写）")
	flagSet.StringVar(&options.OnvifPassword, "onvif-password", "", "ONVIF 口令或字典")
	flagSet.StringVar(&options.OnvifPassword, "op", "", "ONVIF 口令（简写）")
	flagSet.IntVar(&options.Threads, "threads", 1, "并发数")
	rateSpec := flagSet.String("rate", "", "请求限速（如 2/s、30/m）")
	gentle := flagSet.Bool("gentle", false, "温和模式：单并发、1.5/s 限速并开启设备防锁定熔断")
	lockoutLimit := flagSet.Int("lockout-limit", 0, "连续连接异常熔断阈值（0 表示关闭）")
	flagSet.BoolVar(&options.NoCache, "no-cache", false, "禁用缓存")

	verbose := flagSet.Bool("verbose", false, "输出判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出判定依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"-oP": true, "--onvif-port": true,
		"-ou": true, "--onvif-username": true,
		"-op": true, "--onvif-password": true,
		"--threads": true, "--rate": true, "--lockout-limit": true,
	})

	done, err := ParseFlagSet(flagSet, flags, onvifUsage)
	if done {
		return options, nil, true, err
	}

	if err != nil {
		return options, nil, true, err
	}

	if err := applyRateLimitOptions(options, *rateSpec, *gentle, *lockoutLimit); err != nil {
		return options, nil, false, err
	}

	utilities.SetVerbose(*verbose)

	return options, positional, false, nil
}

// connectOnvif 完成「发现可用端口 → 认证」并返回客户端。
func connectOnvif(ctx context.Context, options *model.ScanOptions) (*onvif.Client, *model.OnvifAuth, error) {
	// 缓存优先：ONVIF 认证是设备侧有痕迹的动作，能复用就复用。
	if !options.NoCache {
		if document := storage.LoadTarget(options.Target); document != nil {
			if cached := storage.CachedOnvifAuth(document); cached != nil && options.OnvifUsername == "" && options.OnvifPassword == "" {
				client, err := onvif.Authenticate(ctx, cached.Host, cached.Port, cached.Username, cached.Password, onvifAttemptTimeout())
				if err == nil {
					utilities.Info("复用缓存中的 ONVIF 凭据")
					return client, cached, nil
				}

				utilities.Warn("缓存中的 ONVIF 凭据已失效")
			}
		}
	}

	knowledge, err := storage.LoadOnvifKnowledgeBase()
	if err != nil {
		return nil, nil, fmt.Errorf("ONVIF 知识库加载失败: %w", err)
	}

	ports := ResolveOnvifPorts(options, knowledge)
	usernames, passwords := ResolveOnvifCredentials(options, knowledge)

	utilities.Info("认证 %s（%d 个端口 × %d 用户 × %d 口令）",
		options.Target, len(ports), len(usernames), len(passwords))

	utilities.StartProgress("尝试 ONVIF 认证...")

	result := onvif.Detect(ctx, options.Target, onvif.DetectOptions{
		Ports:            ports,
		Usernames:        usernames,
		Passwords:        passwords,
		Threads:          defaultThreads(options.Threads),
		Timeout:          onvifAttemptTimeout(),
		RateLimit:        options.RateLimit,
		LockoutThreshold: options.LockoutThreshold,
		OnProgress: func(completed int, total int) {
			utilities.UpdateProgress(completed, total, "尝试 ONVIF 凭据组合")
		},
		OnLockout: func(reason string) {
			utilities.Warn("ONVIF 保护熔断：%s", reason)
		},
	})

	utilities.StopProgress()

	if result == nil || result.Client == nil {
		return nil, nil, errors.New("ONVIF 认证失败：没有命中可用的凭据组合")
	}

	auth := &model.OnvifAuth{
		Host:     options.Target,
		Port:     result.Port,
		Username: result.Username,
		Password: result.Password,
	}

	return result.Client, auth, nil
}

// onvifInfo 输出完整设备画像。
func onvifInfo(ctx context.Context, client *onvif.Client) error {
	utilities.Heading("设备信息", "")

	if information, err := client.DeviceInformation(ctx); err == nil {
		utilities.Block([]utilities.KeyValue{
			{Key: "厂商", Value: information.Manufacturer},
			{Key: "型号", Value: information.Model},
			{Key: "固件", Value: information.Firmware},
			{Key: "序列号", Value: information.Serial},
			{Key: "硬件版本", Value: information.HardwareId},
		}, 3)
	} else {
		utilities.Warn("读取设备信息失败: %v", err)
	}

	if err := onvifUsers(ctx, client); err != nil {
		return err
	}

	if err := onvifNetwork(ctx, client); err != nil {
		return err
	}

	if err := onvifProfiles(ctx, client); err != nil {
		return err
	}

	return onvifStreams(ctx, client)
}

func onvifUsers(ctx context.Context, client *onvif.Client) error {
	users, err := client.Users(ctx)
	if err != nil {
		return fmt.Errorf("枚举账号失败: %w", err)
	}

	if len(users) == 0 {
		utilities.Info("设备未返回账号列表（可能不支持 GetUsers）")
		return nil
	}

	utilities.Heading("账号", fmt.Sprintf("%d 个", len(users)))

	for _, user := range users {
		utilities.Block([]utilities.KeyValue{
			{Key: "用户名", Value: user.Username},
			{Key: "口令", Value: user.Password},
			{Key: "权限", Value: user.Level},
		}, 3)
	}

	return nil
}

func onvifNetwork(ctx context.Context, client *onvif.Client) error {
	utilities.Heading("网络", "")

	settings := client.NetworkSettings(ctx)

	utilities.Block([]utilities.KeyValue{
		{Key: "主机名", Value: settings.Hostname},
		{Key: "网关", Value: settings.Gateway},
		{Key: "DNS", Value: settings.DNS},
		{Key: "NTP", Value: settings.NTP},
		{Key: "协议端口", Value: settings.Protocols},
	}, 3)

	interfaces := client.NetworkInterfaces(ctx)
	if len(interfaces) > 0 {
		utilities.Heading("网卡", fmt.Sprintf("%d 块", len(interfaces)))
	}

	for _, entry := range interfaces {
		pairs := []utilities.KeyValue{
			{Key: "网卡", Value: entry.Name},
			{Key: "类型", Value: entry.Type},
			{Key: "MAC", Value: entry.MAC},
			{Key: "IPv4", Value: entry.IPv4},
		}
		if oui, ok := storage.LookupOUI(entry.MAC); ok {
			pairs = append(pairs, utilities.KeyValue{Key: "OUI 厂商", Value: oui.Display})
		}
		utilities.Block(pairs, 3)
	}

	return nil
}

func onvifProfiles(ctx context.Context, client *onvif.Client) error {
	profiles, err := client.Profiles(ctx)
	if err != nil {
		return fmt.Errorf("读取配置档失败: %w", err)
	}

	if len(profiles) == 0 {
		utilities.Info("设备未返回媒体配置档")
		return nil
	}

	utilities.Heading("媒体配置档", fmt.Sprintf("%d 个", len(profiles)))

	for _, profile := range profiles {
		utilities.Block([]utilities.KeyValue{
			{Key: "Token", Value: profile.Token},
			{Key: "名称", Value: profile.Name},
			{Key: "编码", Value: profile.Encoding},
			{Key: "分辨率", Value: profile.Resolution},
		}, 3)
	}

	return nil
}

func onvifStreams(ctx context.Context, client *onvif.Client) error {
	streams := client.StreamURIs(ctx)
	if len(streams) == 0 {
		utilities.Info("设备未返回 RTSP 流地址")
		return nil
	}

	utilities.Heading("RTSP 流地址", fmt.Sprintf("%d 条", len(streams)))

	for _, stream := range streams {
		utilities.Block([]utilities.KeyValue{{Key: "URL", Value: stream}}, 3)
	}

	return nil
}

func onvifSnapshots(ctx context.Context, client *onvif.Client) error {
	snapshots := client.SnapshotURIs(ctx)
	if len(snapshots) == 0 {
		utilities.Info("设备未返回快照地址")
		return nil
	}

	utilities.Heading("快照地址", fmt.Sprintf("%d 条", len(snapshots)))

	for _, snapshot := range snapshots {
		utilities.Block([]utilities.KeyValue{
			{Key: "配置档", Value: snapshot.Profile},
			{Key: "URI", Value: snapshot.URI},
		}, 3)
	}

	return nil
}

func onvifOSD(ctx context.Context, client *onvif.Client) error {
	entries, err := client.OSDs(ctx)
	if err != nil {
		return fmt.Errorf("读取 OSD 失败: %w", err)
	}

	if len(entries) == 0 {
		utilities.Warn("设备未暴露 OSD 配置（deface 将不可用）")
		return nil
	}

	utilities.Heading("OSD", fmt.Sprintf("%d 条", len(entries)))

	for _, entry := range entries {
		utilities.Block([]utilities.KeyValue{
			{Key: "Token", Value: entry.Token},
			{Key: "类型", Value: entry.Type},
			{Key: "文本类型", Value: entry.TextString},
			{Key: "文本", Value: entry.PlainText},
			{Key: "位置", Value: fmt.Sprintf("%.3f, %.3f", entry.Position.X, entry.Position.Y)},
		}, 3)
	}

	return nil
}

func onvifLogs(ctx context.Context, client *onvif.Client) error {
	logs := client.SystemLogs(ctx)
	if len(logs) == 0 {
		utilities.Info("设备未返回系统日志")
		return nil
	}

	for logType, content := range logs {
		utilities.Block([]utilities.KeyValue{{Key: logType, Value: truncateLog(content)}}, 3)
	}

	return nil
}

func onvifPtzStatus(ctx context.Context, client *onvif.Client) error {
	tokens := client.PtzProfiles(ctx)
	if len(tokens) == 0 {
		utilities.Warn("设备未暴露 PTZ 配置")
		return nil
	}

	position, err := client.PtzStatus(ctx, tokens[0])
	if err != nil {
		return fmt.Errorf("读取 PTZ 位置失败: %w", err)
	}

	utilities.Heading("PTZ", tokens[0])
	utilities.Block([]utilities.KeyValue{
		{Key: "Pan", Value: formatOptionalFloat(position.Pan)},
		{Key: "Tilt", Value: formatOptionalFloat(position.Tilt)},
	}, 3)

	return nil
}
