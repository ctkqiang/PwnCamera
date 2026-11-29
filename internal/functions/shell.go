// shell.go 提供 ONVIF 交互式 shell。
//
// 这里实现一个小型 REPL：命令集只保留「不离开本工具也能完成的常用
// 动作」，复杂操作仍走子命令。
package functions

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// shellHelp 是 ONVIF shell 的命令表。
var shellHelp = []struct {
	Command string
	Summary string
}{
	{"info", "读取设备信息（厂商/型号/固件/序列号）"},
	{"users", "枚举设备账号与权限"},
	{"network", "读取主机名/网关/DNS/NTP/协议端口"},
	{"ifaces", "读取网络接口"},
	{"profiles", "列出媒体配置档"},
	{"streams", "提取 RTSP 流地址"},
	{"snapshots", "提取快照地址"},
	{"osd", "读取 OSD 条目"},
	{"logs", "读取系统日志"},
	{"ptz", "读取当前 PTZ 位置"},
	{"move <方向> <秒>", "移动摄像头（left/right/up/down）"},
	{"reboot", "重启设备（需确认）"},
	{"reset", "恢复出厂设置（需确认）"},
	{"help", "显示本帮助"},
	{"exit / quit", "退出"},
}

// RunOnvifShell 进入交互式 ONVIF 会话。
func RunOnvifShell(ctx context.Context, options *model.ScanOptions, client *onvif.Client) bool {
	utilities.Success("已进入 ONVIF 交互式 shell")
	utilities.Info("输入 %s 查看命令，%s 退出", utilities.Bold("help"), utilities.Bold("exit"))

	for {
		line, err := utilities.ReadLine("onvif> ")
		if err != nil {
			utilities.Info("会话结束")
			return true
		}

		if line == "" {
			continue
		}

		fields := strings.Fields(line)
		command := strings.ToLower(fields[0])

		switch command {
		case "exit", "quit", "q":
			utilities.Info("离开 ONVIF shell")
			return true

		case "help", "?":
			renderShellHelp()

		case "info":
			if information, err := client.DeviceInformation(ctx); err == nil {
				utilities.Block([]utilities.KeyValue{
					{Key: "厂商", Value: information.Manufacturer},
					{Key: "型号", Value: information.Model},
					{Key: "固件", Value: information.Firmware},
					{Key: "序列号", Value: information.Serial},
					{Key: "硬件版本", Value: information.HardwareId},
				}, 3)
			} else {
				utilities.Error("%v", err)
			}

		case "users":
			if users, err := client.Users(ctx); err == nil {
				for _, user := range users {
					utilities.Block([]utilities.KeyValue{
						{Key: "用户名", Value: user.Username},
						{Key: "口令", Value: user.Password},
						{Key: "权限", Value: user.Level},
					}, 3)
				}
			} else {
				utilities.Error("%v", err)
			}

		case "network":
			settings := client.NetworkSettings(ctx)
			utilities.Block([]utilities.KeyValue{
				{Key: "主机名", Value: settings.Hostname},
				{Key: "网关", Value: settings.Gateway},
				{Key: "DNS", Value: settings.DNS},
				{Key: "NTP", Value: settings.NTP},
				{Key: "协议端口", Value: settings.Protocols},
			}, 3)

		case "ifaces":
			for _, entry := range client.NetworkInterfaces(ctx) {
				utilities.Block([]utilities.KeyValue{
					{Key: "网卡", Value: entry.Name},
					{Key: "类型", Value: entry.Type},
					{Key: "MAC", Value: entry.MAC},
					{Key: "IPv4", Value: entry.IPv4},
				}, 3)
			}

		case "profiles":
			if profiles, err := client.Profiles(ctx); err == nil {
				for _, profile := range profiles {
					utilities.Block([]utilities.KeyValue{
						{Key: "Token", Value: profile.Token},
						{Key: "名称", Value: profile.Name},
						{Key: "编码", Value: profile.Encoding},
						{Key: "分辨率", Value: profile.Resolution},
					}, 3)
				}
			} else {
				utilities.Error("%v", err)
			}

		case "streams":
			for _, stream := range client.StreamURIs(ctx) {
				utilities.Block([]utilities.KeyValue{{Key: "RTSP", Value: stream}}, 3)
			}

		case "snapshots":
			for _, snapshot := range client.SnapshotURIs(ctx) {
				utilities.Block([]utilities.KeyValue{
					{Key: "配置档", Value: snapshot.Profile},
					{Key: "URI", Value: snapshot.URI},
				}, 3)
			}

		case "osd":
			if entries, err := client.OSDs(ctx); err == nil {
				for _, entry := range entries {
					utilities.Block([]utilities.KeyValue{
						{Key: "Token", Value: entry.Token},
						{Key: "类型", Value: entry.Type},
						{Key: "文本", Value: entry.PlainText},
					}, 3)
				}
			} else {
				utilities.Error("%v", err)
			}

		case "logs":
			for logType, content := range client.SystemLogs(ctx) {
				utilities.Block([]utilities.KeyValue{{Key: logType, Value: truncateLog(content)}}, 3)
			}

		case "ptz":
			tokens := client.PtzProfiles(ctx)
			if len(tokens) == 0 {
				utilities.Warn("设备未暴露 PTZ 配置")
				continue
			}

			if position, err := client.PtzStatus(ctx, tokens[0]); err == nil {
				utilities.Block([]utilities.KeyValue{
					{Key: "Pan", Value: formatOptionalFloat(position.Pan)},
					{Key: "Tilt", Value: formatOptionalFloat(position.Tilt)},
				}, 3)
			} else {
				utilities.Error("%v", err)
			}

		case "move":
			if len(fields) < 3 {
				utilities.Warn("用法: move <方向> <秒>")
				continue
			}

			move, err := ParsePtzMove(fields[1] + "," + fields[2])
			if err != nil {
				utilities.Error("%v", err)
				continue
			}

			tokens := client.PtzProfiles(ctx)
			if len(tokens) == 0 {
				utilities.Warn("设备未暴露 PTZ 配置")
				continue
			}

			pan, tilt := PtzVelocity(move.Direction)

			if err := client.ContinuousMove(ctx, tokens[0], pan, tilt, secondsToDuration(move.Duration)); err != nil {
				utilities.Error("%v", err)
				continue
			}

			utilities.Success("移动完成: %s", move.Direction)

		case "reboot":
			confirmed, err := utilities.Confirm("确认重启目标?", false)
			if err != nil || !confirmed {
				utilities.Info("已取消")
				continue
			}

			if err := client.SystemReboot(ctx); err != nil {
				utilities.Error("%v", err)
				continue
			}

			utilities.Success("重启请求已受理")

		case "reset":
			confirmed, err := utilities.Confirm("确认恢复出厂设置?", false)
			if err != nil || !confirmed {
				utilities.Info("已取消")
				continue
			}

			if err := client.FactoryReset(ctx, "Hard"); err != nil {
				utilities.Error("%v", err)
				continue
			}

			utilities.Success("恢复出厂请求已受理")

		default:
			utilities.Warn("未知命令: %s（输入 help 查看可用命令）", command)
		}
	}
}

// renderShellHelp 输出 ONVIF shell 的命令表。
func renderShellHelp() {
	rows := make([][]string, 0, len(shellHelp))

	for _, entry := range shellHelp {
		rows = append(rows, []string{entry.Command, entry.Summary})
	}

	utilities.Table("命令", []string{"命令", "说明"}, rows)
}

// truncateLog 截断日志正文，避免把整份 syslog 糊到终端。
func truncateLog(content string) string {
	const limit = 2000

	if len(content) <= limit {
		return content
	}

	return content[:limit] + " ...(截断)"
}

// formatOptionalFloat 把可空浮点格式化成字符串。
func formatOptionalFloat(value *float64) string {
	if value == nil {
		return ""
	}

	return fmt.Sprintf("%.3f", *value)
}

// secondsToDuration 把秒（浮点）转成 time.Duration，供 PTZ 移动使用。
func secondsToDuration(seconds float64) time.Duration {
	return time.Duration(seconds * float64(time.Second))
}
