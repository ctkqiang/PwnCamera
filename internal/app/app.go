// Package app 组装命令注册表并启动 CLI。
//
// 抽成独立包的原因：同一个仓库需要同时支持两条安装路径——
//
//	go install github.com/ctkqiang/pwncamera@latest            → 二进制名 pwncamera
//	go install github.com/ctkqiang/pwncamera/cmd/pwncamera@latest
//
// 两份 main 只是薄壳，注册与启动逻辑集中在这里，避免两条安装路径
// 的命令集逐渐走偏。
package app

import (
	"fmt"
	"os"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/mcp"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// commandHandlers 是唯一的命令注册表：新增子命令只改这一处，
// 同时记得在 functions.helpGroups 里补一行帮助。
var commandHandlers = map[string]utilities.CommandFunction{
	"scan":     functions.Scan,
	"audit":    functions.Audit,
	"hunt":     functions.Hunt,
	"locate":   functions.Locate,
	"discover": functions.Discover,
	"feeds":    functions.Feeds,
	"tui":      functions.TUI,
	"web":      functions.Web,
	"onvif":    functions.Onvif,
	"rtsp":     functions.Rtsp,
	"crack":    functions.Crack,
	"vendors":  functions.Vendors,
	"diff":     functions.Diff,
	"scope":    functions.Scope,
	"cache":    functions.Cache,
	"update":   functions.Update,
	"man":      functions.Man,
	"mcp":      mcp.Run,
	"version":  functions.Version,
	"help":     functions.Help,
}

// commandName 返回用户输入的子命令名（不含参数），裸跑时为空。
func commandName(args []string) string {
	if len(args) == 0 {
		return ""
	}

	return args[0]
}

// extractGuardFlags 从参数列表任意位置提取全局 --scope 与 --audit-log 开关，
// 其余参数原样保留给对应子命令解析。
func extractGuardFlags(args []string) (scopeSpec string, auditLog string, remaining []string, err error) {
	remaining = make([]string, 0, len(args))

	for index := 0; index < len(args); index++ {
		arg := args[index]

		switch {
		case arg == "--scope":
			if index+1 >= len(args) {
				return "", "", nil, fmt.Errorf("--scope 需要指定授权范围（如 192.168.1.0/24）")
			}

			index++
			scopeSpec = args[index]

		case strings.HasPrefix(arg, "--scope="):
			scopeSpec = strings.TrimPrefix(arg, "--scope=")

		case arg == "--audit-log":
			if index+1 >= len(args) {
				return "", "", nil, fmt.Errorf("--audit-log 需要指定日志路径（或 auto）")
			}

			index++
			auditLog = args[index]

		case strings.HasPrefix(arg, "--audit-log="):
			auditLog = strings.TrimPrefix(arg, "--audit-log=")

		default:
			remaining = append(remaining, arg)
		}
	}

	return scopeSpec, auditLog, remaining, nil
}

func init() {
	for name, handler := range commandHandlers {
		utilities.RegisterCommand(name, handler)
	}
}

// Run 是进程入口：初始化日志 → 处理全局开关 → 加载边界与审计 → 打 banner → 新版本提醒 → 分发。
func Run() {
	utilities.Init(constants.LevelInfo)

	scopeSpec, auditLog, args, guardErr := extractGuardFlags(os.Args[1:])
	if guardErr != nil {
		utilities.Printf("执行错误: %v\n", guardErr)
		os.Exit(1)
	}

	command := commandName(args)

	// 全局 --version / -V：不打印 banner，直接给出版本（脚本友好）。
	if command == "--version" || command == "-V" {
		if err := functions.Version(nil); err != nil {
			utilities.Error("%v", err)
			os.Exit(1)
		}

		return
	}

	// 初始化授权边界与审计日志：scope clear 在配置文件损坏时仍需可用，
	// 其余命令在边界配置非法时立即拒绝执行。
	policy, scopeErr := storage.ResolveActiveScope(scopeSpec)
	if scopeErr != nil && command != "scope" {
		utilities.Printf("执行错误: %v\n", scopeErr)
		os.Exit(1)
	}

	storage.SetActiveScope(policy)
	storage.SetActiveAuditLogPath(storage.ResolveAuditLogPath(auditLog))
	storage.SetAuditSource("cli")

	// mcp 模式下 stdout 是 JSON-RPC 协议通道：绝不打 banner 或更新提示。
	if command != "mcp" {
		// 交互终端先清屏，banner 从干净页面开始；管道 / 重定向 / 捕获模式
		// 由 ClearScreen 内部跳过，不会把 ANSI 写进日志或协议通道。
		utilities.ClearScreen()

		// banner 只在交互终端打印：被管道/脚本调用时不污染机器可读输出。
		// 注意判定用的是 InteractiveOutput 而不是 ColorEnabled——NO_COLOR 只是
		// 要求不上色，TTY 上仍应显示纯文本 banner。
		if utilities.InteractiveOutput() {
			functions.PrintBanner()
		}

		// 新版本提醒：只读本地缓存、必要时后台刷新，不阻塞当前命令。
		functions.MaybeNotifyUpdate(command)
	}

	// 这里刻意不注册 SIGINT/SIGTERM 处理器。
	//
	// 本项目有「优雅收尾」的硬需求：录像必须把 SIGINT 转发给 ffmpeg，
	// 才会写入完整的 moov atom。信号由各子命令的 interruptContext 统一
	// 接管（转发 + 取消 + 清理）；main 若也抢一份就会在清理前退出，
	// 留下无法播放的 mp4。
	utilities.ArgumentsHandlerWithArgs(args)
}
