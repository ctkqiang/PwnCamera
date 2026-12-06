// scan_page.go 是「发现」页：扫描本机 Wi-Fi 网段并展示结果。
package main

import (
	"context"
	"errors"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ctkqiang/pwncamera/internal/lanscan"
)

// scanView 持有发现页的控件引用，供后台扫描回调更新。
type scanView struct {
	state *appState

	page          fyne.CanvasObject
	targetLabel   *widget.Label
	statusLabel   *widget.Label
	scannedValue  *widget.Label
	servicesValue *widget.Label
	devicesValue  *widget.Label
	progress      *widget.ProgressBarInfinite
	progressText  *widget.Label
	button        *widget.Button
	rows          *fyne.Container
	scroll        *container.Scroll
	empty         *fyne.Container
	emptyLabel    *widget.Label

	services  []lanscan.Service
	lastStage string
}

// buildScanPage 构建发现页。
func (state *appState) buildScanPage() fyne.CanvasObject {
	view := &scanView{state: state}
	state.scanView = view

	view.targetLabel = widget.NewLabel("")
	view.targetLabel.Truncation = fyne.TextTruncateEllipsis

	view.statusLabel = widget.NewLabel("")
	view.statusLabel.Truncation = fyne.TextTruncateEllipsis

	view.scannedValue = statLabel()
	view.servicesValue = statLabel()
	view.devicesValue = statLabel()

	stats := container.NewGridWithColumns(3,
		statBlock(view.scannedValue, state.tr("discover.scanned")),
		statBlock(view.servicesValue, state.tr("discover.services")),
		statBlock(view.devicesValue, state.tr("discover.hosts")),
	)

	statusCard := widget.NewCard("", "", container.NewVBox(view.targetLabel, view.statusLabel, stats))

	view.progress = widget.NewProgressBarInfinite()
	view.progress.Hide()

	view.progressText = widget.NewLabel("")
	view.progressText.Hide()

	view.button = widget.NewButtonWithIcon(state.tr("discover.scan"), theme.SearchIcon(), view.toggleScan)
	view.button.Importance = widget.HighImportance

	header := view.buildHeader()
	top := container.NewVBox(header, widget.NewSeparator(), statusCard, view.button, view.progress, view.progressText)

	view.rows = container.NewVBox()
	view.scroll = container.NewVScroll(container.NewPadded(view.rows))

	view.emptyLabel = widget.NewLabel(state.tr("discover.emptyList"))
	view.emptyLabel.Alignment = fyne.TextAlignCenter
	view.emptyLabel.Wrapping = fyne.TextWrapWord
	view.empty = container.NewCenter(container.NewPadded(view.emptyLabel))

	listStack := container.NewStack(view.empty, view.scroll)

	content := container.NewBorder(container.NewPadded(top), nil, nil, nil, listStack)
	view.page = content

	state.mergeResultIntoView(view)

	return content
}

// buildHeader 构建 Logo + 标题。
func (view *scanView) buildHeader() fyne.CanvasObject {
	logo := canvas.NewImageFromResource(appIcon)
	logo.FillMode = canvas.ImageFillContain
	logo.SetMinSize(fyne.NewSize(58, 58))

	title := widget.NewLabelWithStyle(view.state.tr("app.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	tagline := widget.NewLabel(view.state.tr("discover.subtitle"))
	tagline.Wrapping = fyne.TextWrapWord

	titleRow := container.NewHBox(logo, title)
	header := container.NewVBox(titleRow, tagline)

	return container.NewPadded(header)
}

// newServiceCard 构建一条结果卡片，详情按钮是明确的操作入口。
func (view *scanView) newServiceCard(service lanscan.Service) fyne.CanvasObject {
	headline := widget.NewLabelWithStyle(view.serviceHeadline(service), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	headline.Wrapping = fyne.TextWrapWord

	badges := widget.NewLabel(view.serviceBadges(service))
	badges.Wrapping = fyne.TextWrapWord

	details := widget.NewButtonWithIcon(view.state.tr("service.tap"), theme.InfoIcon(), func() {
		view.state.showServiceDetails(service)
	})
	details.Importance = widget.LowImportance

	content := container.NewVBox(headline, badges, details)
	card := widget.NewCard(
		fmt.Sprintf("%s:%d", service.Host, service.Port),
		view.serviceSubtitle(service),
		content,
	)

	return card
}

// serviceHeadline 生成卡片主标题。
func (view *scanView) serviceHeadline(service lanscan.Service) string {
	switch {
	case service.Phone:
		if service.App != "" {
			return service.App
		}

		return view.state.tr("service.phone")
	case service.App != "":
		return service.App
	case service.Protocol == "onvif":
		return view.state.tr("service.camera")
	default:
		return view.state.tr("service.unknown")
	}
}

// serviceSubtitle 生成卡片副标题。
func (view *scanView) serviceSubtitle(service lanscan.Service) string {
	protocol := service.Protocol
	if protocol == "" {
		protocol = "tcp"
	}

	if service.Vendor != "" {
		return fmt.Sprintf("%s · %s", protocol, service.Vendor)
	}

	return protocol
}

// serviceBadges 生成手机 / 认证等标签。
func (view *scanView) serviceBadges(service lanscan.Service) string {
	badges := make([]string, 0, 2)

	if service.Phone {
		badges = append(badges, view.state.tr("service.phone"))
	}

	if service.Auth != "" {
		badges = append(badges, view.state.tr("service.auth"))
	}

	if len(badges) == 0 {
		return view.state.tr("service.tap")
	}

	return joinNonEmpty(badges, " · ")
}

// mergeResultIntoView 把已有结果恢复到新构建的页面（语言切换后）。
func (state *appState) mergeResultIntoView(view *scanView) {
	view.updateTarget()
	view.setScanningUI(state.scanning)

	view.refreshRows()

	if state.result != nil {
		view.applyResult(state.result)
	}
}

// toggleScan 启动或停止扫描。
func (view *scanView) toggleScan() {
	if view.state.scanning {
		if view.state.cancel != nil {
			view.state.cancel()
		}

		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	view.state.cancel = cancel
	view.state.scanning = true
	view.lastStage = ""
	view.setScanningUI(true)
	view.statusLabel.SetText(view.state.tr("discover.scanning"))

	if ifaceName, subnet, localIP, netErr := lanscan.LocalNetwork(); netErr == nil {
		view.state.logTerminal(lineInfo, "[*] [discover] scanning %s (%s · %s)", subnet, ifaceName, localIP)
	} else {
		view.state.logTerminal(lineInfo, "[*] [discover] scan started")
	}

	go func() {
		result, err := lanscan.Scan(ctx, lanscan.Options{
			OnProgress: func(progress lanscan.Progress) {
				fyne.Do(func() {
					if current := view.state.scanView; current != nil {
						current.updateProgress(progress)
					}
				})
			},
		})

		fyne.Do(func() {
			if current := view.state.scanView; current != nil {
				current.finish(result, err)
			}
		})
	}()
}

// setScanningUI 切换按钮 / 进度条状态。
func (view *scanView) setScanningUI(scanning bool) {
	if scanning {
		view.button.SetText(view.state.tr("discover.stop"))
		view.button.SetIcon(theme.CancelIcon())
		view.progress.Show()
		view.progressText.Show()
		return
	}

	view.button.SetText(view.state.tr("discover.scan"))
	view.button.SetIcon(theme.SearchIcon())
	view.progress.Hide()
	view.progressText.Hide()
}

// updateProgress 更新扫描阶段与进度。
func (view *scanView) updateProgress(progress lanscan.Progress) {
	if progress.Stage != "" && progress.Stage != view.lastStage {
		view.lastStage = progress.Stage
		if progress.Total > 0 {
			view.state.logTerminal(lineDebug, "[>] [discover] stage=%s total=%d", progress.Stage, progress.Total)
		} else {
			view.state.logTerminal(lineDebug, "[>] [discover] stage=%s", progress.Stage)
		}
	}

	stage := view.state.tr("discover.stage." + progress.Stage)
	if progress.Total <= 0 {
		view.progressText.SetText(stage)
		return
	}

	view.progressText.SetText(fmt.Sprintf("%s %d/%d", stage, progress.Done, progress.Total))
}

// finish 处理扫描结束。
func (view *scanView) finish(result *lanscan.Result, err error) {
	view.state.scanning = false
	view.state.cancel = nil
	view.setScanningUI(false)
	view.progressText.SetText("")

	if result != nil {
		view.state.result = result
		view.applyResult(result)
		view.logResultToTerminal(result)
	}

	switch {
	case errors.Is(err, context.Canceled):
		view.statusLabel.SetText(view.state.tr("discover.cancelled"))
		view.state.logTerminal(lineWarn, "[!] [discover] scan stopped by user")
	case err != nil:
		view.statusLabel.SetText(view.state.tr("discover.failed"))
		view.state.logTerminal(lineError, "[-] [discover] scan failed: %v", err)
		view.state.showError(view.state.tr("discover.failed"), err)
	case result == nil:
		view.statusLabel.SetText(view.state.tr("discover.done"))
	}
}

// logResultToTerminal 将发现页扫描结果同步写入技术终端，方便进一步排查。
func (view *scanView) logResultToTerminal(result *lanscan.Result) {
	view.state.logTerminal(
		lineSuccess,
		"[+] [discover] done in %dms: subnet=%s candidates=%d live=%d scanned=%d services=%d hosts=%d",
		result.ElapsedMillis,
		result.Subnet,
		result.Candidates,
		result.Live,
		result.Scanned,
		len(result.Services),
		len(result.Hosts),
	)

	for _, bErr := range result.BroadcastErr {
		view.state.logTerminal(lineWarn, "[!] [discover] broadcast: %s", bErr)
	}

	for _, svc := range result.Services {
		entry := fmt.Sprintf("[+] [service] %s:%d [%s]", svc.Host, svc.Port, svc.Protocol)
		if svc.App != "" {
			entry += " app=" + svc.App
		}
		if svc.Vendor != "" {
			entry += " vendor=" + svc.Vendor
		}
		if svc.Auth != "" {
			entry += " auth=" + svc.Auth
		}
		view.state.logTerminal(lineSuccess, "%s", entry)
	}
}

// applyResult 把结果写入列表与摘要。
func (view *scanView) applyResult(result *lanscan.Result) {
	view.services = append([]lanscan.Service(nil), result.Services...)
	view.refreshRows()

	target := fmt.Sprintf("%s: %s", view.state.tr("discover.target"), result.Subnet)
	if result.LocalIP != "" {
		target += " · " + result.LocalIP
	}

	view.targetLabel.SetText(target)
	view.statusLabel.SetText(view.state.tr("discover.done"))
	view.scannedValue.SetText(fmt.Sprintf("%d", result.Scanned))
	view.servicesValue.SetText(fmt.Sprintf("%d", len(result.Services)))
	view.devicesValue.SetText(fmt.Sprintf("%d", len(result.Hosts)))

	if len(result.Services) == 0 {
		view.emptyLabel.SetText(view.state.tr("discover.noResults") + "\n\n" + view.state.tr("discover.noResultsHint"))
		view.empty.Show()
		view.scroll.Hide()
		return
	}

	view.empty.Hide()
	view.scroll.Show()
}

// refreshRows 根据 services 重建卡片列表。
func (view *scanView) refreshRows() {
	view.rows.RemoveAll()

	for _, service := range view.services {
		view.rows.Add(view.newServiceCard(service))
	}

	view.rows.Refresh()

	if len(view.services) == 0 {
		view.empty.Show()
		view.scroll.Hide()
		return
	}

	view.empty.Hide()
	view.scroll.Show()
}

// updateTarget 在扫描前显示当前 Wi-Fi 网段。
func (view *scanView) updateTarget() {
	_, subnet, localIP, err := lanscan.LocalNetwork()
	if err != nil {
		view.targetLabel.SetText(view.state.tr("discover.targetUnknown"))
		view.statusLabel.SetText(view.state.tr("discover.noWifi"))
		return
	}

	view.targetLabel.SetText(fmt.Sprintf("%s: %s · %s", view.state.tr("discover.target"), subnet, localIP))
	view.statusLabel.SetText(view.state.tr("discover.ready"))
	view.scannedValue.SetText("0")
	view.servicesValue.SetText("0")
	view.devicesValue.SetText("0")
}

// joinNonEmpty 用分隔符连接非空字符串。
func joinNonEmpty(values []string, separator string) string {
	result := ""
	for _, value := range values {
		if value == "" {
			continue
		}

		if result != "" {
			result += separator
		}

		result += value
	}

	return result
}

// statLabel 创建统计数字标签。
func statLabel() *widget.Label {
	label := widget.NewLabelWithStyle("0", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	label.SizeName = theme.SizeNameSubHeadingText
	return label
}

// statBlock 创建「数字 + 说明」统计块。
func statBlock(value *widget.Label, caption string) fyne.CanvasObject {
	text := widget.NewLabel(caption)
	text.Alignment = fyne.TextAlignCenter
	text.SizeName = theme.SizeNameCaptionText

	return container.NewVBox(value, text)
}
