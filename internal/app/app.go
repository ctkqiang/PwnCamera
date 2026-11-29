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
	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// commandHandlers 是唯一的命令注册表：新增子命令只改这一处，
// 同时记得在 functions.helpGroups 里补一行帮助。
var commandHandlers = map[string]utilities.CommandFunction{
	"scan":     functions.Scan,
	"discover": functions.Discover,
	"onvif":    functions.Onvif,
	"rtsp":     functions.Rtsp,
	"vendors":  functions.Vendors,
	"cache":    functions.Cache,
	"update":   functions.Update,
	"man":      functions.Man,
	"version":  functions.Version,
	"help":     functions.Help,
}

func init() {
	for name, handler := range commandHandlers {
		utilities.RegisterCommand(name, handler)
	}
}

// Run 是进程入口：初始化日志 → 打 banner → 分发子命令。
func Run() {
	utilities.Init(constants.LevelInfo)

	// banner 只在交互终端打印：被管道/脚本调用时不污染机器可读输出。
	// 注意判定用的是 InteractiveOutput 而不是 ColorEnabled——NO_COLOR 只是
	// 要求不上色，TTY 上仍应显示纯文本 banner。
	if utilities.InteractiveOutput() {
		functions.PrintBanner()
	}

	// 这里刻意不注册 SIGINT/SIGTERM 处理器。
	//
	// 本项目有「优雅收尾」的硬需求：录像必须把 SIGINT 转发给 ffmpeg，
	// 才会写入完整的 moov atom。信号由各子命令的 interruptContext 统一
	// 接管（转发 + 取消 + 清理）；main 若也抢一份就会在清理前退出，
	// 留下无法播放的 mp4。
	utilities.ArgumentsHandler()
}
