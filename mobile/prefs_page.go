// prefs_page.go 是「设置」页：主题、语言、开发者与应用信息。
package main

import (
	"fmt"
	"net/url"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// buildPreferencesPage 构建偏好设置页。
func (state *appState) buildPreferencesPage() fyne.CanvasObject {
	header := canvas.NewImageFromResource(appIcon)
	header.FillMode = canvas.ImageFillContain
	header.SetMinSize(fyne.NewSize(56, 56))

	title := widget.NewLabelWithStyle(state.tr("prefs.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	tagline := widget.NewLabel(state.tr("app.tagline"))
	tagline.Wrapping = fyne.TextWrapWord

	titleRow := container.NewHBox(header, title)
	pageHeader := container.NewVBox(titleRow, tagline)

	themeSelect := widget.NewSelect(
		[]string{state.tr("theme.system"), state.tr("theme.light"), state.tr("theme.dark")},
		func(value string) {
			if state.suspendPreferences {
				return
			}

			state.setThemePreference(preferenceFromThemeLabel(value))
		},
	)

	languageSelect := widget.NewSelect(
		[]string{state.tr("language.system"), state.tr("language.english"), state.tr("language.chinese")},
		func(value string) {
			if state.suspendPreferences {
				return
			}

			state.setLanguagePreference(preferenceFromLanguageLabel(value))
		},
	)

	state.suspendPreferences = true
	themeSelect.SetSelected(state.themeLabel(state.themePref))
	languageSelect.SetSelected(state.languageLabel(state.langPref))
	state.suspendPreferences = false

	appearanceCard := widget.NewCard(
		state.tr("prefs.appearance"),
		"",
		widget.NewForm(
			widget.NewFormItem(state.tr("prefs.theme"), themeSelect),
			widget.NewFormItem(state.tr("prefs.language"), languageSelect),
		),
	)

	authorCard := state.buildAuthorCard()
	aboutCard := state.buildAboutCard()
	legalCard := state.buildLegalCard()

	content := container.NewVBox(
		pageHeader,
		widget.NewSeparator(),
		appearanceCard,
		authorCard,
		aboutCard,
		legalCard,
	)

	return container.NewVScroll(container.NewPadded(content))
}

// buildAuthorCard 展示开发者信息与联系方式。
func (state *appState) buildAuthorCard() fyne.CanvasObject {
	avatar := canvas.NewImageFromResource(appIcon)
	avatar.FillMode = canvas.ImageFillContain
	avatar.SetMinSize(fyne.NewSize(52, 52))

	name := widget.NewLabelWithStyle(state.tr("author.name"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	role := widget.NewLabel(state.tr("author.role"))
	role.Wrapping = fyne.TextWrapWord

	emailURL, _ := url.Parse("mailto:" + authorEmail)
	email := widget.NewHyperlink(state.tr("author.email")+": "+authorEmail, emailURL)

	githubURL, _ := url.Parse(authorGitHub)
	github := widget.NewHyperlink(state.tr("author.github")+": github.com/ctkqiang", githubURL)

	links := container.NewVBox(email, github)
	profile := container.NewVBox(name, role, links)

	return widget.NewCard(
		state.tr("prefs.author"),
		"",
		container.NewBorder(nil, nil, avatar, nil, container.NewPadded(profile)),
	)
}

// buildAboutCard 展示应用说明、版本与包名。
func (state *appState) buildAboutCard() fyne.CanvasObject {
	body := widget.NewLabel(state.tr("prefs.aboutBody"))
	body.Wrapping = fyne.TextWrapWord

	version := widget.NewLabel(fmt.Sprintf("%s: %s", state.tr("prefs.version"), appVersion))
	version.Selectable = true

	bundle := widget.NewLabel(fmt.Sprintf("%s: %s", state.tr("prefs.bundle"), applicationID))
	bundle.Selectable = true

	repoURL, _ := url.Parse(projectRepo)
	repo := widget.NewHyperlink(state.tr("prefs.repo")+": github.com/ctkqiang/PwnCamera", repoURL)

	content := container.NewVBox(container.NewPadded(body), version, bundle, repo)

	return widget.NewCard(state.tr("prefs.about"), "", content)
}

// buildLegalCard 提示授权边界。
func (state *appState) buildLegalCard() fyne.CanvasObject {
	title := widget.NewLabelWithStyle(state.tr("prefs.legal"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.Importance = widget.WarningImportance

	body := widget.NewLabel(state.tr("prefs.legalBody"))
	body.Wrapping = fyne.TextWrapWord

	note := widget.NewLabelWithStyle("GPL-3.0", fyne.TextAlignTrailing, fyne.TextStyle{Italic: true})

	return widget.NewCard("", "", container.NewVBox(title, body, note))
}
