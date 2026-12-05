// PwnCamera mobile：在已授权 Wi-Fi 网段发现摄像头服务。
//
// 这是一个 Fyne 移动应用（Android / iOS），复用仓库
// internal/network/* 的 ONVIF / RTSP / HTTP / miIO 发现逻辑。
package main

import (
	_ "embed"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
)

const (
	// applicationID 必须与 FyneApp.toml 的 Details.ID 保持一致。
	applicationID = "xin.ctkqiang.pwncamera"
	appVersion    = "1.0.0"
	projectRepo   = "https://github.com/ctkqiang/PwnCamera"
	authorGitHub  = "https://github.com/ctkqiang"
	authorEmail   = "johnmelodymel@qq.com"
)

//go:embed Icon.png
var iconBytes []byte

// appIcon 同时用作窗口图标与界面 Logo，来源是仓库 assets/logo.png。
var appIcon = fyne.NewStaticResource("Icon.png", iconBytes)

func main() {
	fyneApp := app.NewWithID(applicationID)
	fyneApp.SetIcon(appIcon)

	state := newAppState(fyneApp)
	applyThemePreference(fyneApp, state.themePref)

	window := fyneApp.NewWindow(state.tr("app.title"))
	state.window = window
	window.SetIcon(appIcon)

	if !fyne.CurrentDevice().IsMobile() {
		window.Resize(fyne.NewSize(430, 820))
	}

	window.SetContent(state.buildContent())
	window.ShowAndRun()
}
