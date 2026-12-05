// state.go 保存应用级状态与页面切换。
package main

import (
	"context"
	"fmt"
	"net/url"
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
)

// appState 是移动应用共享状态。
type appState struct {
	app    fyne.App
	window fyne.Window

	langPref  string
	language  string
	themePref string

	result   *lanscan.Result
	scanning bool
	cancel   context.CancelFunc
	scanView *scanView
	tabIndex int

	// suspendPreferences 防止 SetSelected 在初始化时触发 OnChanged 回写。
	suspendPreferences bool
}

// newAppState 从 Fyne 偏好读取语言与主题。
func newAppState(fyneApp fyne.App) *appState {
	preferences := fyneApp.Preferences()

	state := &appState{
		app:       fyneApp,
		langPref:  preferences.StringWithFallback(preferenceLanguage, langSystem),
		themePref: preferences.StringWithFallback(preferenceTheme, themeSystem),
	}

	state.language = resolveLanguage(state.langPref, systemLanguage())

	return state
}

// tr 返回当前语言下 key 的文案。
func (state *appState) tr(key string) string {
	return translate(state.language, key)
}

// buildContent 构建底部导航（移动端）或顶部导航（桌面调试）。
func (state *appState) buildContent() fyne.CanvasObject {
	tabs := container.NewAppTabs(
		container.NewTabItemWithIcon(state.tr("tab.discover"), theme.SearchIcon(), state.buildScanPage()),
		container.NewTabItemWithIcon(state.tr("tab.preferences"), theme.SettingsIcon(), state.buildPreferencesPage()),
	)

	// 这是移动端应用：标准 Material 底部导航。
	tabs.SetTabLocation(container.TabLocationBottom)
	tabs.OnSelected = func(selected *container.TabItem) {
		for index, item := range tabs.Items {
			if item == selected {
				state.tabIndex = index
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
