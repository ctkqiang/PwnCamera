// state.go 保存应用级状态与页面切换。
package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"

	"github.com/ctkqiang/pwncamera/internal/lanscan"
)

const (
	preferenceLanguage = "pref.language"
	preferenceTheme    = "pref.theme"

	tabIndexDiscover    = 0
	tabIndexLocate      = 1
	tabIndexFeeds       = 2
	tabIndexTerminal    = 3
	tabIndexPreferences = 4

	maxTerminalHistory = 100
)

// appState 是移动应用共享状态。
type appState struct {
	app    fyne.App
	window fyne.Window
	tabs   *container.AppTabs

	langPref  string
	language  string
	themePref string

	result   *lanscan.Result
	scanning bool
	cancel   context.CancelFunc
	scanView *scanView
	tabIndex int

	// locate 是「信号定位」页的跨重建状态（语言切换会重建界面）。
	locate locateState

	// feeds 是「公共源」页的跨重建状态。
	feeds feedsState

	terminalBuffer  *terminalBuffer
	terminalView    *terminalView
	terminalHistory []string
	terminalRunning bool
	terminalCancel  context.CancelFunc
	terminalCommand string
	terminalVerbose bool
	terminalInput   string
	activeTarget    string

	// suspendPreferences 防止 SetSelected 在初始化时触发 OnChanged 回写。
	suspendPreferences bool
}

// newAppState 从 Fyne 偏好读取语言与主题，并初始化移动端存储根目录与终端缓冲。
func newAppState(fyneApp fyne.App) *appState {
	ensureMobileHomeEnv(fyneApp)

	preferences := fyneApp.Preferences()

	state := &appState{
		app:            fyneApp,
		langPref:       preferences.StringWithFallback(preferenceLanguage, langSystem),
		themePref:      preferences.StringWithFallback(preferenceTheme, themeSystem),
		terminalBuffer: newTerminalBuffer(defaultMaxTerminalLines),
	}

	state.language = resolveLanguage(state.langPref, systemLanguage())
	state.initTerminalBanner()
	state.initLocateState()
	state.initFeedsState()

	return state
}

// ensureMobileHomeEnv 在 Android / iOS 沙盒里把 PWNCAMERA_HOME 指向应用可写存储目录，
// 确保缓存、scope 与审计日志命令在移动端不会因 HOME 只读而失败。
func ensureMobileHomeEnv(fyneApp fyne.App) {
	if fyneApp == nil || os.Getenv("PWNCAMERA_HOME") != "" {
		return
	}

	storage := fyneApp.Storage()
	if storage == nil || storage.RootURI() == nil {
		return
	}

	rootPath := strings.TrimSpace(storage.RootURI().Path())
	if rootPath != "" {
		_ = os.Setenv("PWNCAMERA_HOME", rootPath)
	}
}

// tr 返回当前语言下 key 的文案。
func (state *appState) tr(key string) string {
	return translate(state.language, key)
}

// buildContent 构建底部导航（移动端）或顶部导航（桌面调试）。
func (state *appState) buildContent() fyne.CanvasObject {
	tabs := container.NewAppTabs(
		container.NewTabItemWithIcon(state.tr("tab.discover"), theme.SearchIcon(), state.buildScanPage()),
		container.NewTabItemWithIcon(state.tr("tab.locate"), theme.VisibilityIcon(), state.buildLocatePage()),
		container.NewTabItemWithIcon(state.tr("tab.feeds"), theme.MediaPhotoIcon(), state.buildFeedsPage()),
		container.NewTabItemWithIcon(state.tr("tab.terminal"), theme.ComputerIcon(), state.buildTerminalPage()),
		container.NewTabItemWithIcon(state.tr("tab.preferences"), theme.SettingsIcon(), state.buildPreferencesPage()),
	)
	state.tabs = tabs

	// 这是移动端应用：标准 Material 底部导航。
	tabs.SetTabLocation(container.TabLocationBottom)
	tabs.OnSelected = func(selected *container.TabItem) {
		for index, item := range tabs.Items {
			if item == selected {
				state.tabIndex = index
				if index == tabIndexTerminal && state.terminalView != nil {
					state.terminalView.renderNow()
				}
				break
			}
		}
	}

	if state.tabIndex >= 0 && state.tabIndex < len(tabs.Items) {
		tabs.SelectIndex(state.tabIndex)
	}

	return tabs
}

// refreshContent 在语言切换后重建界面。
func (state *appState) refreshContent() {
	if state.window == nil {
		return
	}

	state.window.SetTitle(state.tr("app.title"))
	state.window.SetContent(state.buildContent())
}

// setLanguagePreference 保存并立即应用语言。
func (state *appState) setLanguagePreference(preference string) {
	if preference == state.langPref {
		return
	}

	state.langPref = preference
	state.language = resolveLanguage(preference, systemLanguage())
	state.app.Preferences().SetString(preferenceLanguage, preference)
	state.refreshContent()
}

// setThemePreference 保存并立即应用主题。
func (state *appState) setThemePreference(preference string) {
	if preference == state.themePref {
		return
	}

	state.themePref = preference
	state.app.Preferences().SetString(preferenceTheme, preference)
	applyThemePreference(state.app, preference)
}

// themeLabel 返回主题偏好的本地化标签。
func (state *appState) themeLabel(preference string) string {
	switch preference {
	case themeLight:
		return state.tr("theme.light")
	case themeDark:
		return state.tr("theme.dark")
	default:
		return state.tr("theme.system")
	}
}

// languageLabel 返回语言偏好的本地化标签。
func (state *appState) languageLabel(preference string) string {
	switch preference {
	case langEnglish:
		return state.tr("language.english")
	case langChinese:
		return state.tr("language.chinese")
	default:
		return state.tr("language.system")
	}
}

// preferenceFromThemeLabel 把选择器文本映射回偏好值。
func preferenceFromThemeLabel(label string) string {
	switch label {
	case translate(langEnglish, "theme.light"), translate(langChinese, "theme.light"):
		return themeLight
	case translate(langEnglish, "theme.dark"), translate(langChinese, "theme.dark"):
		return themeDark
	default:
		return themeSystem
	}
}

// preferenceFromLanguageLabel 把选择器文本映射回偏好值。
func preferenceFromLanguageLabel(label string) string {
	switch label {
	case translate(langEnglish, "language.english"), translate(langChinese, "language.english"):
		return langEnglish
	case translate(langEnglish, "language.chinese"), translate(langChinese, "language.chinese"):
		return langChinese
	default:
		return langSystem
	}
}

// showError 弹出错误对话框。
func (state *appState) showError(title string, err error) {
	if state.window == nil || err == nil {
		return
	}

	dialog.ShowError(fmt.Errorf("%s: %w", title, err), state.window)
}

// showInfo 弹出信息对话框。
func (state *appState) showInfo(title, message string) {
	if state.window == nil {
		return
	}

	dialog.ShowInformation(title, message, state.window)
}

// copyText 把文本写入剪贴板并确认。
func (state *appState) copyText(value string) {
	state.app.Clipboard().SetContent(value)
	state.showInfo(state.tr("detail.copied"), value)
}

// openURL 用系统浏览器打开 HTTP(S) 链接。
func (state *appState) openURL(raw string) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		state.showError(state.tr("detail.openURLError"), err)
		return
	}

	if err := state.app.OpenURL(parsed); err != nil {
		state.showError(state.tr("detail.openURLError"), err)
	}
}

// logTerminal 向终端缓冲追加一行实时日志并在必要时刷新终端界面。
func (state *appState) logTerminal(kind terminalLineKind, format string, args ...any) {
	if state == nil || state.terminalBuffer == nil {
		return
	}

	state.terminalBuffer.appendLine(kind, fmt.Sprintf(format, args...))
	if view := state.terminalView; view != nil {
		view.scheduleRender()
	}
}

// recordTerminalHistory 记录一条命令历史（去重相邻重复项并限制条数）。
func (state *appState) recordTerminalHistory(command string) {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return
	}

	if n := len(state.terminalHistory); n > 0 && state.terminalHistory[n-1] == trimmed {
		return
	}

	state.terminalHistory = append(state.terminalHistory, trimmed)
	if len(state.terminalHistory) > maxTerminalHistory {
		state.terminalHistory = state.terminalHistory[len(state.terminalHistory)-maxTerminalHistory:]
	}
}

// setTerminalVerbose 切换终端详细日志模式，并同步界面复选框。
func (state *appState) setTerminalVerbose(enabled bool) {
	state.terminalVerbose = enabled

	if state.window == nil {
		return
	}

	fyne.Do(func() {
		if view := state.terminalView; view != nil && view.verboseCheck != nil {
			if view.verboseCheck.Checked != enabled {
				view.verboseCheck.SetChecked(enabled)
			}
		}
	})
}

// preferredTargetHost 返回当前最可能要排查的目标主机：显式 target → 最近扫描服务 → 最近扫描主机。
func (state *appState) preferredTargetHost() string {
	if state == nil {
		return ""
	}

	if target := strings.TrimSpace(state.activeTarget); target != "" {
		return target
	}

	if state.result != nil {
		if len(state.result.Services) > 0 && state.result.Services[0].Host != "" {
			return state.result.Services[0].Host
		}
		if len(state.result.Hosts) > 0 && state.result.Hosts[0].Host != "" {
			return state.result.Hosts[0].Host
		}
	}

	return ""
}

// targetOrPlaceholder 返回首选目标或示例 IP，供快捷命令预填。
func (state *appState) targetOrPlaceholder() string {
	if target := state.preferredTargetHost(); target != "" {
		return target
	}

	return "192.168.1.10"
}

// openTerminalWithCommand 切换到终端页并预填面向指定目标的排查命令。
func (state *appState) openTerminalWithCommand(target string, command string) {
	if target != "" {
		state.activeTarget = target
	}

	state.terminalInput = command
	state.tabIndex = tabIndexTerminal
	state.logTerminal(lineInfo, "[*] [target] selected %s -> %s", target, command)

	if state.tabs != nil && tabIndexTerminal < len(state.tabs.Items) {
		state.tabs.SelectIndex(tabIndexTerminal)
	}

	if view := state.terminalView; view != nil {
		view.setInputCommand(command)
		view.renderNow()
	}
}
