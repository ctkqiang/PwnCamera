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

// terminalPalette 是终端视图专用的深色控制台配色，在浅色 / 深色全局主题下
// 都保持一致的技术终端可读性。
var (
	terminalBgColor     = color.NRGBA{R: 0x0D, G: 0x11, B: 0x17, A: 0xFF}
	terminalBorderColor = color.NRGBA{R: 0x26, G: 0x2F, B: 0x3B, A: 0xFF}
	terminalFgColor     = color.NRGBA{R: 0xE6, G: 0xED, B: 0xF3, A: 0xFF}
	terminalInfoColor   = color.NRGBA{R: 0x58, G: 0xA6, B: 0xFF, A: 0xFF}
	terminalOkColor     = color.NRGBA{R: 0x3F, G: 0xB9, B: 0x50, A: 0xFF}
	terminalWarnColor   = color.NRGBA{R: 0xD2, G: 0x99, B: 0x22, A: 0xFF}
	terminalErrColor    = color.NRGBA{R: 0xF8, G: 0x51, B: 0x49, A: 0xFF}
	terminalCmdColor    = color.NRGBA{R: 0x79, G: 0xC0, B: 0xFF, A: 0xFF}
	terminalMutedColor  = color.NRGBA{R: 0x8B, G: 0x94, B: 0x9E, A: 0xFF}
	terminalScrollColor = color.NRGBA{R: 0x48, G: 0x4F, B: 0x58, A: 0xCC}
)

// terminalTheme 为终端容器提供深色等宽配色与更紧凑的字号，让表格和 JSON
// 在手机竖屏上尽量少折行。
type terminalTheme struct {
	base fyne.Theme
}

func newTerminalTheme() fyne.Theme {
	return &terminalTheme{base: theme.DefaultTheme()}
}

func (t *terminalTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return terminalBgColor
	case theme.ColorNameForeground:
		return terminalFgColor
	case theme.ColorNamePrimary:
		return terminalInfoColor
	case theme.ColorNameSuccess:
		return terminalOkColor
	case theme.ColorNameWarning:
		return terminalWarnColor
	case theme.ColorNameError:
		return terminalErrColor
	case theme.ColorNameHyperlink:
		return terminalCmdColor
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
		return terminalMutedColor
	case theme.ColorNameScrollBar:
		return terminalScrollColor
	default:
		return t.base.Color(name, theme.VariantDark)
	}
}

func (t *terminalTheme) Font(style fyne.TextStyle) fyne.Resource {
	if style.Monospace {
		if font := t.base.Font(fyne.TextStyle{Monospace: true}); font != nil {
			return font
		}
	}

	if font := t.base.Font(style); font != nil {
		return font
	}

	return t.base.Font(fyne.TextStyle{})
}

func (t *terminalTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t *terminalTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameText:
		return 12
	case theme.SizeNameInlineIcon:
		return 16
	case theme.SizeNameInnerPadding:
		return 4
	case theme.SizeNameLineSpacing:
		return 2
	default:
		return t.base.Size(name)
	}
}
