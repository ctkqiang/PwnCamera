// detail.go 展示单条设备服务的详情与操作：复制地址、打开流、保存截图。
package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ctkqiang/pwncamera/internal/lanscan"
	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
)

// showServiceDetails 打开服务详情对话框。
func (state *appState) showServiceDetails(service lanscan.Service) {
	title := fmt.Sprintf("%s:%d", service.Host, service.Port)

	form := widget.NewForm()
	appendRow := func(label, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}

		valueLabel := widget.NewLabel(value)
		valueLabel.Wrapping = fyne.TextWrapWord
		valueLabel.Selectable = true

		form.Append(label, valueLabel)
	}

	appendRow(state.tr("service.protocol"), service.Protocol)
	appendRow(state.tr("service.app"), service.App)
	appendRow(state.tr("service.title"), service.Title)
	appendRow(state.tr("service.vendor"), service.Vendor)
	appendRow(state.tr("service.server"), service.Server)

	if service.Auth != "" {
		appendRow(state.tr("service.auth"), service.Auth)
	}

	content := container.NewVBox(form)

	if len(service.Evidence) > 0 {
		content.Add(widget.NewSeparator())
		content.Add(widget.NewLabelWithStyle(state.tr("service.evidence"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))

		for _, evidence := range service.Evidence {
			evidenceLabel := widget.NewLabel("• " + evidence)
			evidenceLabel.Wrapping = fyne.TextWrapWord
			evidenceLabel.Selectable = true
			content.Add(evidenceLabel)
		}
	}

	var mediaURL string
	for _, candidate := range service.Media {
		if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") {
			mediaURL = candidate
			break
		}
	}

	if len(service.Media) > 0 {
		content.Add(widget.NewSeparator())
		content.Add(widget.NewLabelWithStyle(state.tr("service.media"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))

		for _, candidate := range service.Media {
			parsed, err := url.Parse(candidate)
			if err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") {
				content.Add(widget.NewHyperlink(shortenURL(candidate, 54), parsed))
				continue
			}

			label := widget.NewLabel(candidate)
			label.Wrapping = fyne.TextWrapWord
			label.Selectable = true
			content.Add(label)
		}
	}

	address := fmt.Sprintf("%s:%d", service.Host, service.Port)

	copyAddress := widget.NewButtonWithIcon(state.tr("detail.copyAddress"), theme.ContentCopyIcon(), func() {
		state.copyText(address)
	})
	copyAddress.Importance = widget.MediumImportance

	copyStream := widget.NewButtonWithIcon(state.tr("detail.copyStream"), theme.ContentCopyIcon(), func() {
		state.copyText(mediaURL)
	})
	copyStream.Importance = widget.LowImportance
	if mediaURL == "" {
		copyStream.Disable()
	}

	openStream := widget.NewButtonWithIcon(state.tr("detail.openStream"), theme.MediaPlayIcon(), func() {
		state.openURL(mediaURL)
	})
	openStream.Importance = widget.LowImportance
	if mediaURL == "" {
		openStream.Disable()
	}

	var saveSnapshot *widget.Button
	saveSnapshot = widget.NewButtonWithIcon(state.tr("detail.saveSnapshot"), theme.DocumentSaveIcon(), func() {
		state.saveSnapshot(service, mediaURL, saveSnapshot)
	})
	saveSnapshot.Importance = widget.HighImportance
	if mediaURL == "" {
		saveSnapshot.Disable()
	}

	var detailDialog dialog.Dialog

	inspectInTerminal := widget.NewButtonWithIcon(state.tr("detail.openTerminal"), theme.ComputerIcon(), func() {
		if detailDialog != nil {
			detailDialog.Hide()
		}
		state.openTerminalWithCommand(service.Host, suggestedTerminalCommand(service))
	})
	inspectInTerminal.Importance = widget.MediumImportance

	actions := container.NewVBox(
		container.NewGridWithColumns(2, copyAddress, copyStream),
		container.NewGridWithColumns(2, openStream, saveSnapshot),
		inspectInTerminal,
	)

	scroll := container.NewVScroll(content)
	scroll.SetMinSize(fyne.NewSize(340, 380))
	layout := container.NewBorder(nil, container.NewPadded(actions), nil, nil, scroll)

	detailDialog = dialog.NewCustom(title, state.tr("detail.close"), layout, state.window)
	detailDialog.Show()
}

// saveSnapshot 从 HTTP 流抓取首帧保存到 Fyne 应用存储。
func (state *appState) saveSnapshot(service lanscan.Service, mediaURL string, button *widget.Button) {
	if mediaURL == "" {
		state.showInfo(state.tr("detail.noStream"), state.tr("detail.noStream"))
		return
	}

	button.Disable()
	button.SetText(state.tr("detail.saving"))
	state.logTerminal(lineInfo, "[*] [snapshot] grabbing %s", mediaURL)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()

		frame, err := httpcam.GrabFrame(ctx, mediaURL, 6*time.Second)
		if err != nil {
			fyne.Do(func() {
				button.Enable()
				button.SetText(state.tr("detail.saveSnapshot"))
				state.logTerminal(lineError, "[-] [snapshot] grab failed: %v", err)
				state.showError(state.tr("detail.saveFailed"), err)
			})

			return
		}

		name := snapshotFilename(service, frame.Extension)
		writer, err := state.app.Storage().Create(name)
		if err != nil {
			fyne.Do(func() {
				button.Enable()
				button.SetText(state.tr("detail.saveSnapshot"))
				state.logTerminal(lineError, "[-] [snapshot] file create failed: %v", err)
				state.showError(state.tr("error.file"), err)
			})

			return
		}

		_, writeErr := writer.Write(frame.Data)
		closeErr := writer.Close()

		fyne.Do(func() {
			button.Enable()
			button.SetText(state.tr("detail.saveSnapshot"))

			if writeErr != nil {
				state.logTerminal(lineError, "[-] [snapshot] write failed: %v", writeErr)
				state.showError(state.tr("detail.saveFailed"), writeErr)
				return
			}

			if closeErr != nil {
				state.logTerminal(lineError, "[-] [snapshot] close failed: %v", closeErr)
				state.showError(state.tr("detail.saveFailed"), closeErr)
				return
			}

			state.logTerminal(lineSuccess, "[+] [snapshot] saved %s (%d bytes)", writer.URI().String(), len(frame.Data))
			state.showInfo(state.tr("detail.saved"), writer.URI().String())
		})
	}()
}

// snapshotFilename 生成只含安全字符的文件名。
func snapshotFilename(service lanscan.Service, extension string) string {
	if extension != "jpg" && extension != "png" {
		extension = "jpg"
	}

	host := service.Host
	host = strings.NewReplacer(":", "_", "/", "_", "\\", "_", " ", "_").Replace(host)

	return fmt.Sprintf("pwncamera-%s-%d-%s.%s", host, service.Port, time.Now().Format("20060102-150405"), extension)
}

// shortenURL 截断过长的媒体地址，避免对话框横向溢出。
func shortenURL(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}

	if max <= 3 {
		return string(runes[:max])
	}

	return string(runes[:max-1]) + "…"
}
