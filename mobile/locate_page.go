// locate_page.go 是「信号定位」页：边走边看的 Wi-Fi 信号冷热表。
//
// 读取与判定全部复用 internal/functions/locate.go（ReadWifiNetworks /
// BuildLocateReading / SelectLocateNetworks），移动端只负责展示与交互，
// 不另写一套扫描逻辑——桌面 CLI 调什么，这里就调什么。
package main

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ctkqiang/pwncamera/internal/functions"
)

const (
	// locateDefaultIntervalSeconds 与 CLI 的默认读数间隔保持一致。
	locateDefaultIntervalSeconds = 2
	// locateDisplayLimit 是列表上限：手机屏幕再长也不该渲染几百行。
	locateDisplayLimit = 20
	// locatePeakRows 是收尾峰值表行数。
	locatePeakRows = 5
	// locateLabelWidth 是峰值表里网络名的定宽（ASCII 场景够用）。
	locateLabelWidth = 18
)

// locateIntervalChoices 是读数间隔候选（秒）；移动端只给三档，避免选择过载。
var locateIntervalChoices = []string{"1", "2", "5"}

// locateStatus 是一条可重新本地化的状态行：语言切换后按 key + args 重算。
type locateStatus struct {
	key  string
	args []any
	err  string
}

// locateState 是跨页面重建保留的定位状态（切换语言会重建整个界面）。
type locateState struct {
	scanning bool
	cancel   context.CancelFunc

	reading  functions.LocateReading
	previous map[string]int
	peaks    map[string]functions.LocatePeak
	readings int
	interval time.Duration

	status  locateStatus
	warning string
	view    *locateView
}

// locateView 持有信号定位页的控件引用，供后台读数回调更新。
type locateView struct {
	state *appState

	statusLabel  *widget.Label
	timeLabel    *widget.Label
	signalsValue *widget.Label
	cameraValue  *widget.Label
	button       *widget.Button
	intervalPick *widget.Select
	rows         *fyne.Container
	scroll       *container.Scroll
	empty        *fyne.Container
	emptyLabel   *widget.Label
	warnLabel    *widget.Label
	peakBox      fyne.CanvasObject
	peakBody     *widget.Label
}

// initLocateState 在应用启动时为定位页写入默认值。
func (state *appState) initLocateState() {
	state.locate.interval = locateDefaultIntervalSeconds * time.Second
	state.locate.previous = make(map[string]int)
	state.locate.peaks = make(map[string]functions.LocatePeak)
	state.locate.status = locateStatus{key: "locate.ready"}
}

// buildLocatePage 构建信号定位页。
func (state *appState) buildLocatePage() fyne.CanvasObject {
	view := &locateView{state: state}
	state.locate.view = view

	view.timeLabel = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	view.timeLabel.SizeName = theme.SizeNameCaptionText

	view.statusLabel = widget.NewLabel("")
	view.statusLabel.Truncation = fyne.TextTruncateEllipsis

	view.signalsValue = statLabel()
	view.cameraValue = statLabel()

	stats := container.NewGridWithColumns(2,
		statBlock(view.signalsValue, state.tr("locate.signals")),
		statBlock(view.cameraValue, state.tr("locate.cameraLike")),
	)

	statusCard := widget.NewCard("", "", container.NewVBox(view.timeLabel, view.statusLabel, stats))

	view.intervalPick = widget.NewSelect(locateIntervalChoices, func(choice string) {
		state.applyLocateInterval(choice)
	})
	view.intervalPick.Selected = state.locateIntervalChoice()

	intervalCaption := widget.NewLabel(state.tr("locate.interval"))
	controls := container.NewBorder(nil, nil, intervalCaption, nil, view.intervalPick)

	view.button = widget.NewButtonWithIcon(state.tr("locate.start"), theme.VisibilityIcon(), view.toggleLocate)
	view.button.Importance = widget.HighImportance

	view.warnLabel = widget.NewLabel("")
	view.warnLabel.Wrapping = fyne.TextWrapWord
	view.warnLabel.SizeName = theme.SizeNameCaptionText
	view.warnLabel.Hide()

	top := container.NewVBox(
		view.buildHeader(),
		widget.NewSeparator(),
		statusCard,
		controls,
		view.button,
		view.warnLabel,
	)

	view.rows = container.NewVBox()
	view.scroll = container.NewVScroll(container.NewPadded(view.rows))

	view.emptyLabel = widget.NewLabel(state.tr("locate.empty"))
	view.emptyLabel.Alignment = fyne.TextAlignCenter
	view.emptyLabel.Wrapping = fyne.TextWrapWord
	view.empty = container.NewCenter(container.NewPadded(view.emptyLabel))

	peakTitle := widget.NewLabelWithStyle(state.tr("locate.peak"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	view.peakBody = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	view.peakBody.Wrapping = fyne.TextWrapWord
	view.peakBody.SizeName = theme.SizeNameCaptionText

	peakStack := container.NewVBox(widget.NewSeparator(), peakTitle, view.peakBody)
	view.peakBox = container.NewPadded(peakStack)
	view.peakBox.Hide()

	listStack := container.NewStack(view.empty, view.scroll)
	content := container.NewBorder(container.NewPadded(top), view.peakBox, nil, nil, listStack)

	state.mergeLocateIntoView(view)

	return content
}

// buildHeader 构建页头：标题 + 一句话说明。
func (view *locateView) buildHeader() fyne.CanvasObject {
	title := widget.NewLabelWithStyle(view.state.tr("locate.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})

	hint := widget.NewLabel(view.state.tr("locate.hint"))
	hint.Wrapping = fyne.TextWrapWord

	return container.NewVBox(title, hint)
}

// mergeLocateIntoView 把已有状态恢复到新构建的页面（语言切换后）。
func (state *appState) mergeLocateIntoView(view *locateView) {
	view.intervalPick.SetSelected(state.locateIntervalChoice())
	view.setScanningUI(state.locate.scanning)
	view.refreshStatus()
	view.renderRows()
	view.renderPeaks()
	view.renderWarning()
}

// toggleLocate 启动或停止读数循环。
func (view *locateView) toggleLocate() {
	state := view.state

	if state.locate.scanning {
		if state.locate.cancel != nil {
			state.locate.cancel()
		}

		return
	}

	// 先问一次平台支持：Android / iOS 没有 nmcli / system_profiler，
	// 让用户点下按钮就得到明确解释，而不是等一轮超时。
	if err := functions.LocateUnavailable(); err != nil {
		state.locate.status = locateStatus{key: "locate.unavailable", args: []any{runtime.GOOS}}
		view.refreshStatus()
		view.showPeakMessage(state.tr("locate.unavailableHint"))
		state.logTerminal(lineWarn, "[!] [locate] unavailable on %s: %v", runtime.GOOS, err)

		return
	}

	state.locate.scanning = true
	state.locate.previous = make(map[string]int)
	state.locate.peaks = make(map[string]functions.LocatePeak)
	state.locate.readings = 0
	state.locate.status = locateStatus{key: "locate.scanning"}
	state.locate.warning = ""

	interval := state.locate.interval
	ctx, cancel := context.WithCancel(context.Background())
	state.locate.cancel = cancel

	view.setScanningUI(true)
	view.refreshStatus()
	view.renderPeaks()
	state.logTerminal(lineInfo, "[*] [locate] reading Wi-Fi every %s (read-only, no packets sent)", interval)

	go func() {
		defer cancel()

		for {
			networks, readErr := functions.ReadWifiNetworks(ctx)

			if ctx.Err() != nil {
				fyne.Do(func() {
					if current := state.locate.view; current != nil {
						current.finish()
					}
				})

				return
			}

			fyne.Do(func() {
				if current := state.locate.view; current != nil {
					current.applyReading(networks, readErr)
				}
			})

			select {
			case <-ctx.Done():
				fyne.Do(func() {
					if current := state.locate.view; current != nil {
						current.finish()
					}
				})

				return
			case <-time.After(interval):
			}
		}
	}()
}

// applyReading 把一次读数写入界面。
func (view *locateView) applyReading(networks []functions.WifiNetwork, readErr error) {
	state := view.state

	if readErr != nil {
		state.locate.status = locateStatus{key: "locate.failed", err: readErr.Error()}
		view.refreshStatus()
		return
	}

	state.locate.readings++

	// All=true 与 CLI 的 --all 同口径：走动时要看的是附近全部网络，
	// 只列「像摄像头」的会在改名后一片空白。
	state.locate.reading = functions.BuildLocateReading(
		networks,
		functions.LocateOptions{All: true},
		state.locate.previous,
		state.locate.peaks,
	)

	// SSID 被系统藏起来时判定必然全落空，解释一次就够。
	if state.locate.warning == "" && functions.LocateAllRedacted(networks) {
		state.locate.warning = "redacted"
	}

	state.locate.status = locateStatus{key: "locate.scanning"}
	view.refreshStatus()
	view.renderRows()
	view.renderWarning()

	if state.locate.readings == 1 {
		state.logTerminal(lineSuccess, "[+] [locate] first reading: %d signals · %d camera-like",
			state.locate.reading.Total, state.locate.reading.CameraLike)
	}
}

// finish 收尾：停表、更新状态并展示峰值表。
func (view *locateView) finish() {
	state := view.state
	state.locate.scanning = false
	state.locate.cancel = nil

	if state.locate.readings > 0 {
		state.locate.status = locateStatus{key: "locate.stopped"}
	}

	view.setScanningUI(false)
	view.refreshStatus()
	view.renderPeaks()

	if state.locate.readings > 0 {
		state.logTerminal(lineInfo, "[*] [locate] stopped after %d readings: %d signals · %d camera-like",
			state.locate.readings, state.locate.reading.Total, state.locate.reading.CameraLike)
	}
}

// refreshStatus 刷新时间戳、状态文案与统计数字。
func (view *locateView) refreshStatus() {
	state := view.state

	if state.locate.reading.Time != "" {
		view.timeLabel.SetText(fmt.Sprintf("%s %s", state.tr("locate.updated"), state.locate.reading.Time))
	} else {
		view.timeLabel.SetText("")
	}

	view.statusLabel.SetText(state.locateStatusText())
	view.signalsValue.SetText(strconv.Itoa(state.locate.reading.Total))
	view.cameraValue.SetText(strconv.Itoa(state.locate.reading.CameraLike))
}

// locateStatusText 按当前语言渲染状态行。
func (state *appState) locateStatusText() string {
	status := state.locate.status

	text := ""
	if status.key != "" {
		text = state.tr(status.key)
		if len(status.args) > 0 {
			text = fmt.Sprintf(text, status.args...)
		}
	}

	if status.err != "" {
		if text != "" {
			return text + " · " + status.err
		}

		return status.err
	}

	return text
}

// renderRows 重建网络列表。
func (view *locateView) renderRows() {
	state := view.state
	view.rows.RemoveAll()

	shown := functions.SelectLocateNetworks(state.locate.reading.Networks, true, locateDisplayLimit)
	for _, network := range shown {
		view.rows.Add(view.newNetworkRow(network))
	}

	view.rows.Refresh()

	if len(shown) == 0 {
		view.emptyLabel.SetText(state.tr("locate.empty"))
		view.empty.Show()
		view.scroll.Hide()

		return
	}

	view.empty.Hide()
	view.scroll.Show()
}

// newNetworkRow 构建一行网络：名字 + 信号百分比 + ASCII 条 + 趋势/厂商。
func (view *locateView) newNetworkRow(network functions.WifiNetwork) fyne.CanvasObject {
	name := strings.TrimSpace(network.SSID)
	if name == "" {
		name = view.state.tr("locate.hidden")
	}

	headline := widget.NewLabelWithStyle(name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	headline.Truncation = fyne.TextTruncateEllipsis

	signal := widget.NewLabelWithStyle(fmt.Sprintf("%d%%", network.Signal), fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})

	head := container.NewBorder(nil, nil, nil, signal, headline)

	bar := widget.NewLabelWithStyle(functions.LocateBar(network.Signal), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})

	meta := widget.NewLabel(view.rowMeta(network))
	meta.Wrapping = fyne.TextWrapWord
	meta.SizeName = theme.SizeNameCaptionText

	return widget.NewCard("", "", container.NewVBox(head, bar, meta))
}

// rowMeta 生成趋势 / 判定 / 厂商 / BSSID 一行说明。
func (view *locateView) rowMeta(network functions.WifiNetwork) string {
	parts := make([]string, 0, 4)

	if trend := view.trendLabel(network.Trend); trend != "" {
		parts = append(parts, trend)
	}

	if network.Camera {
		parts = append(parts, view.state.tr("locate.cameraBadge"))
	}

	if network.Vendor != "" {
		parts = append(parts, network.Vendor)
	}

	if network.BSSID != "" {
		parts = append(parts, network.BSSID)
	}

	if len(parts) == 0 {
		return view.state.tr("locate.noMeta")
	}

	return joinNonEmpty(parts, " · ")
}

// trendLabel 把趋势令牌翻成当前语言的箭头文案。
func (view *locateView) trendLabel(trend string) string {
	switch trend {
	case "warmer":
		return view.state.tr("locate.trend.warmer")
	case "colder":
		return view.state.tr("locate.trend.colder")
	case "same":
		return view.state.tr("locate.trend.same")
	}

	return ""
}

// renderPeaks 渲染收尾峰值表；读数过程中隐藏，避免占掉列表高度。
func (view *locateView) renderPeaks() {
	state := view.state

	if state.locate.scanning || state.locate.readings == 0 {
		view.peakBox.Hide()
		return
	}

	peaks := make([]functions.LocatePeak, 0, len(state.locate.peaks))
	for _, peak := range state.locate.peaks {
		peaks = append(peaks, peak)
	}

	sort.Slice(peaks, func(left, right int) bool {
		if peaks[left].Signal != peaks[right].Signal {
			return peaks[left].Signal > peaks[right].Signal
		}

		if peaks[left].Index != peaks[right].Index {
			return peaks[left].Index < peaks[right].Index
		}

		return peaks[left].Label < peaks[right].Label
	})

	lines := make([]string, 0, locatePeakRows+2)

	for _, peak := range peaks {
		if len(lines) >= locatePeakRows {
			break
		}

		label := peak.Label
		if label == "" {
			label = peak.SSID
		}

		lines = append(lines, fmt.Sprintf("%s  %3d%%", padRunes(label, locateLabelWidth), peak.Signal))
	}

	if len(lines) == 0 {
		view.showPeakMessage(state.tr("locate.peakEmpty"))
		return
	}

	lines = append(lines, "", state.tr("locate.peakHint"))
	view.peakBody.SetText(strings.Join(lines, "\n"))
	view.peakBox.Show()
}

// showPeakMessage 在峰值区显示一条说明（无峰值 / 平台不支持等）。
func (view *locateView) showPeakMessage(message string) {
	view.peakBody.SetText(message)
	view.peakBox.Show()
}

// renderWarning 显示 SSID 被系统隐藏的提示。
func (view *locateView) renderWarning() {
	if view.state.locate.warning == "" {
		view.warnLabel.Hide()
		return
	}

	view.warnLabel.SetText("⚠ " + view.state.tr("locate.redacted"))
	view.warnLabel.Show()
}

// setScanningUI 切换按钮与间隔选择器状态。
func (view *locateView) setScanningUI(scanning bool) {
	if scanning {
		view.button.SetText(view.state.tr("locate.stop"))
		view.button.SetIcon(theme.CancelIcon())
		view.intervalPick.Disable()

		return
	}

	view.button.SetText(view.state.tr("locate.start"))
	view.button.SetIcon(theme.VisibilityIcon())
	view.intervalPick.Enable()
}

// applyLocateInterval 把下拉选择写回状态。
func (state *appState) applyLocateInterval(choice string) {
	seconds, err := strconv.Atoi(strings.TrimSpace(choice))
	if err != nil || seconds < 1 || seconds > 60 {
		return
	}

	state.locate.interval = time.Duration(seconds) * time.Second
}

// locateIntervalChoice 返回当前间隔对应的下拉选项。
func (state *appState) locateIntervalChoice() string {
	seconds := int(state.locate.interval / time.Second)
	if seconds <= 0 {
		seconds = locateDefaultIntervalSeconds
	}

	choice := strconv.Itoa(seconds)
	for _, candidate := range locateIntervalChoices {
		if candidate == choice {
			return candidate
		}
	}

	return strconv.Itoa(locateDefaultIntervalSeconds)
}

// padRunes 用空格把标签补到固定宽度（按 rune 计，够 ASCII 峰值表用）。
func padRunes(value string, width int) string {
	runes := []rune(value)
	if len(runes) >= width {
		return string(runes[:width])
	}

	return string(runes) + strings.Repeat(" ", width-len(runes))
}
