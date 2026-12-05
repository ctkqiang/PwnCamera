// theme.go 应用主题偏好：system / light / dark。
package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

const (
	themeSystem = "system"
	themeLight  = "light"
	themeDark   = "dark"
)

// variantTheme 在默认主题之上强制浅色 / 深色，同时保留 Fyne 的字体、
// 图标与尺寸；比已弃用的 theme.LightTheme()/DarkTheme() 更稳妥。
type variantTheme struct {
	base    fyne.Theme
	variant fyne.ThemeVariant
}

func (t *variantTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return t.base.Color(name, t.variant)
}

func (t *variantTheme) Font(style fyne.TextStyle) fyne.Resource {
	return t.base.Font(style)
}

func (t *variantTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t *variantTheme) Size(name fyne.ThemeSizeName) float32 {
	return t.base.Size(name)
}

// applyThemePreference 立即应用主题设置。
func applyThemePreference(app fyne.App, preference string) {
	switch preference {
	case themeLight:
		app.Settings().SetTheme(&variantTheme{base: theme.DefaultTheme(), variant: theme.VariantLight})
	case themeDark:
		app.Settings().SetTheme(&variantTheme{base: theme.DefaultTheme(), variant: theme.VariantDark})
	default:
		app.Settings().SetTheme(theme.DefaultTheme())
	}
}
