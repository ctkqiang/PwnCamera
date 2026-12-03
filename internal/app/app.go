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
	"os"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/mcp"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// commandHandlers 是唯一的命令注册表：新增子命令只改这一处，
// 同时记得在 functions.helpGroups 里补一行帮助。
var commandHandlers = map[string]utilities.CommandFunction{
	"scan":     functions.Scan,
	"audit":    functions.Audit,
	"hunt":     functions.Hunt,
	"discover": functions.Discover,
	"onvif":    functions.Onvif,
	"rtsp":     functions.Rtsp,
	"crack":    functions.Crack,
	"vendors":  functions.Vendors,
	"diff":     functions.Diff,
	"cache":    functions.Cache,
	"update":   functions.Update,
	"man":      functions.Man,
	"mcp":      mcp.Run,
	"version":  functions.Version,
	"help":     functions.Help,
}

// commandName 返回用户输入的子命令名（不含参数），裸跑时为空。
func commandName() string {
	if len(os.Args) < 2 {
		return ""
	}

	return os.Args[1]
}

func init() {
	for name, handler := range commandHandlers {
		utilities.RegisterCommand(name, handler)
	}
}

// Run 是进程入口：初始化日志 → 处理全局开关 → 打 banner → 新版本提醒 → 分发。
func Run() {
	utilities.Init(constants.LevelInfo)

	command := commandName()

	// 全局 --version / -V：不打印 banner，直接给出版本（脚本友好）。
	if command == "--version" || command == "-V" {
		if err := functions.Version(nil); err != nil {
			utilities.Error("%v", err)
			os.Exit(1)
		}

		return
	}

	// mcp 模式下 stdout 是 JSON-RPC 协议通道：绝不打 banner 或更新提示。
	if command != "mcp" {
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
	utilities.ArgumentsHandler()
}
