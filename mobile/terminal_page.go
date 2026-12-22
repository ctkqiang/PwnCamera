// terminal_page.go 是「终端」页：面向技术用户的实时日志与内置 PwnCamera CLI 控制台。
package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ctkqiang/pwncamera/internal/lanscan"
)

const terminalRenderThrottle = 45 * time.Millisecond

// terminalView 持有终端页控件引用与节流刷新状态。
type terminalView struct {
	state *appState

	page         fyne.CanvasObject
	statusLabel  *widget.Label
	progress     *widget.ProgressBarInfinite
	verboseCheck *widget.Check
	output       *widget.RichText
	scroll       *container.Scroll
	themeWrap    *container.ThemeOverride
	input        *widget.Entry
	runButton    *widget.Button
	prevButton   *widget.Button
	nextButton   *widget.Button

	renderMu      sync.Mutex
	renderPending bool
	historyCursor int
}

// buildTerminalPage 构建面向技术用户的终端视图页。
func (state *appState) buildTerminalPage() fyne.CanvasObject {
	view := &terminalView{
		state:         state,
		historyCursor: len(state.terminalHistory),
	}
	state.terminalView = view

	title := widget.NewLabelWithStyle(state.tr("terminal.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})

	view.verboseCheck = widget.NewCheck(state.tr("terminal.verbose"), func(checked bool) {
		state.terminalVerbose = checked
	})
	view.verboseCheck.Checked = state.terminalVerbose

	copyButton := widget.NewButtonWithIcon("", theme.ContentCopyIcon(), view.copyOutput)
	copyButton.Importance = widget.LowImportance

	clearButton := widget.NewButtonWithIcon("", theme.DeleteIcon(), view.clearOutput)
	clearButton.Importance = widget.LowImportance

	headerRow := container.NewBorder(
		nil,
		nil,
		title,
		container.NewHBox(view.verboseCheck, copyButton, clearButton),
	)

	view.statusLabel = widget.NewLabel("")
	view.statusLabel.Truncation = fyne.TextTruncateEllipsis
	view.statusLabel.SizeName = theme.SizeNameCaptionText

	view.progress = widget.NewProgressBarInfinite()
	view.progress.Hide()

	quickBar := view.buildQuickCommandsBar()

	top := container.NewVBox(
		headerRow,
		view.statusLabel,
		view.progress,
		quickBar,
		widget.NewSeparator(),
	)

	// 深色等宽控制台视口。
	view.output = widget.NewRichText()
	view.output.Wrapping = fyne.TextWrapBreak
	view.output.Scroll = container.ScrollNone

	view.scroll = container.NewVScroll(container.NewPadded(view.output))
	view.themeWrap = container.NewThemeOverride(view.scroll, newTerminalTheme())

	borderRect := canvas.NewRectangle(terminalBorderColor)
	bgRect := canvas.NewRectangle(terminalBgColor)
	innerConsole := container.NewStack(bgRect, view.themeWrap)
	consoleFrame := container.NewStack(borderRect, container.New(layout.NewCustomPaddedLayout(1, 1, 1, 1), innerConsole))

	// 底部命令输入栏：历史翻阅 + 输入框 + 运行/停止按钮。
	view.prevButton = widget.NewButtonWithIcon("", theme.MoveUpIcon(), view.historyPrev)
	view.prevButton.Importance = widget.LowImportance

	view.nextButton = widget.NewButtonWithIcon("", theme.MoveDownIcon(), view.historyNext)
	view.nextButton.Importance = widget.LowImportance

	view.input = widget.NewEntry()
	view.input.SetPlaceHolder(state.tr("terminal.placeholder"))
	view.input.SetText(state.terminalInput)
	view.input.OnChanged = func(value string) {
		state.terminalInput = value
	}
	view.input.OnSubmitted = func(_ string) {
		view.submitOrStop()
	}

	view.runButton = widget.NewButtonWithIcon(state.tr("terminal.run"), theme.MediaPlayIcon(), view.submitOrStop)
	view.runButton.Importance = widget.HighImportance

	inputBar := container.NewBorder(
		nil,
		nil,
		container.NewHBox(view.prevButton, view.nextButton),
		view.runButton,
		view.input,
	)

	page := container.NewBorder(
		container.NewPadded(top),
		container.NewPadded(inputBar),
		nil,
		nil,
		container.NewPadded(consoleFrame),
	)
	view.page = page

	view.syncRunningState()
	view.renderNow()

	return page
}

type quickCommandSpec struct {
	labelKey string
	autoRun  bool
	build    func(state *appState) string
}

// buildQuickCommandsBar 构建横向可滚动的快捷命令栏，方便移动端单手点选常用技术命令。
func (view *terminalView) buildQuickCommandsBar() fyne.CanvasObject {
	specs := []quickCommandSpec{
		{labelKey: "terminal.quick.help", autoRun: true, build: func(_ *appState) string { return "help" }},
		{labelKey: "terminal.quick.net", autoRun: true, build: func(_ *appState) string { return "net" }},
		{labelKey: "terminal.quick.last", autoRun: true, build: func(_ *appState) string { return "last" }},
		{
			labelKey: "terminal.quick.audit",
			autoRun:  false,
			build: func(s *appState) string {
				if target := s.preferredTargetHost(); target != "" {
					return "audit " + target
				}
				return "audit --offline --vendor hikvision"
			},
		},
		{
			labelKey: "terminal.quick.onvif",
			autoRun:  false,
			build: func(s *appState) string {
				return "onvif info " + s.targetOrPlaceholder()
			},
		},
		{
			labelKey: "terminal.quick.rtsp",
			autoRun:  false,
			build: func(s *appState) string {
				return "rtsp inspect " + s.targetOrPlaceholder()
			},
		},
		{
			labelKey: "terminal.quick.banner",
			autoRun:  false,
			build: func(s *appState) string {
				return "rtsp banner " + s.targetOrPlaceholder()
			},
		},
		{
			labelKey: "terminal.quick.hunt",
			autoRun:  false,
			build: func(_ *appState) string {
				if _, subnet, _, err := lanscan.LocalNetwork(); err == nil && subnet != "" {
					return "hunt " + subnet
				}
				return "hunt"
			},
		},
		{
			labelKey: "terminal.quick.locate",
			autoRun:  true,
			build:    func(_ *appState) string { return "locate --once --all" },
		},
		{
			labelKey: "terminal.quick.feeds",
			autoRun:  true,
			build:    func(_ *appState) string { return "feeds sources" },
		},
		{labelKey: "terminal.quick.vendors", autoRun: false, build: func(_ *appState) string { return "vendors hikvision" }},
		{labelKey: "terminal.quick.scope", autoRun: true, build: func(_ *appState) string { return "scope show" }},
		{labelKey: "terminal.quick.cache", autoRun: true, build: func(_ *appState) string { return "cache list" }},
		{labelKey: "terminal.quick.version", autoRun: true, build: func(_ *appState) string { return "version" }},
	}

	buttons := make([]fyne.CanvasObject, 0, len(specs))
	for _, spec := range specs {
		current := spec
		button := widget.NewButton(view.state.tr(current.labelKey), func() {
			command := current.build(view.state)
			if current.autoRun {
				view.executeCommand(command)
				return
			}

			view.setInputCommand(command)
		})
		button.Importance = widget.LowImportance
		buttons = append(buttons, button)
	}

	row := container.NewHBox(buttons...)
	return container.NewHScroll(row)
}

// setInputCommand 将命令填入输入框并聚焦，方便技术用户微调参数后执行。
func (view *terminalView) setInputCommand(command string) {
	view.state.terminalInput = command
	view.input.SetText(command)
	view.input.CursorColumn = len([]rune(command))

	if view.state.window != nil && view.state.window.Canvas() != nil {
		view.state.window.Canvas().Focus(view.input)
	}
}

// submitOrStop 在空闲时执行输入框命令，运行中时中止当前命令。
func (view *terminalView) submitOrStop() {
	if view.state.terminalRunning {
		if view.state.terminalCancel != nil {
			view.state.terminalCancel()
		}
		return
	}

	command := strings.TrimSpace(view.input.Text)
	if command == "" {
		return
	}

	view.input.SetText("")
	view.state.terminalInput = ""
	view.executeCommand(command)
}

// executeCommand 异步执行一条终端命令并实时流式渲染输出。
func (view *terminalView) executeCommand(command string) {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" || view.state.terminalRunning {
		return
	}

	view.state.recordTerminalHistory(trimmed)
	view.historyCursor = len(view.state.terminalHistory)

	view.state.terminalBuffer.appendLine(lineCommand, "$ "+trimmed)
	view.renderNow()

	ctx, cancel := context.WithCancel(context.Background())
	view.state.terminalCancel = cancel
	view.state.terminalRunning = true
	view.state.terminalCommand = trimmed
	view.syncRunningState()

	writer := &terminalStreamWriter{
		buffer: view.state.terminalBuffer,
		onChange: func() {
			if current := view.state.terminalView; current != nil {
				current.scheduleRender()
			}
		},
	}

	go func() {
		result := runTerminalCommand(ctx, view.state, trimmed, writer)
		view.state.terminalBuffer.flushPartial()

		fyne.Do(func() {
			view.state.terminalRunning = false
			view.state.terminalCancel = nil
			view.state.terminalCommand = ""

			if result.cleared {
				view.state.terminalBuffer.clear()
			} else if result.canceled {
				view.state.terminalBuffer.appendLine(lineWarn, fmt.Sprintf("[!] %s (%s)", view.state.tr("terminal.stopped"), formatMillis(result.elapsed)))
			} else if result.err != nil {
				view.state.terminalBuffer.appendLine(lineError, fmt.Sprintf("[-] %v (%s)", result.err, formatMillis(result.elapsed)))
			} else {
				view.state.terminalBuffer.appendLine(lineDebug, fmt.Sprintf("[.] done (%s)", formatMillis(result.elapsed)))
			}

			if current := view.state.terminalView; current != nil {
				current.syncRunningState()
				current.renderNow()
			}
		})
	}()
}

// scheduleRender 以节流方式安排终端渲染，避免高频流式写入阻塞 UI 主线程。
func (view *terminalView) scheduleRender() {
	view.renderMu.Lock()
	if view.renderPending {
		view.renderMu.Unlock()
		return
	}
	view.renderPending = true
	view.renderMu.Unlock()

	time.AfterFunc(terminalRenderThrottle, func() {
		view.renderMu.Lock()
		view.renderPending = false
		view.renderMu.Unlock()

		fyne.Do(func() {
			if current := view.state.terminalView; current != nil {
				current.renderNow()
			}
		})
	})
}

// renderNow 在 UI 主线程刷新 RichText 分段并滚动到底部。
func (view *terminalView) renderNow() {
	if view.output == nil {
		return
	}

	view.output.Segments = view.state.terminalBuffer.segments()
	view.output.Refresh()

	if view.themeWrap != nil {
		view.themeWrap.Refresh()
	}

	if view.scroll != nil {
		view.scroll.ScrollToBottom()
	}

	view.updateStatusLine()
}

// syncRunningState 同步运行/停止按钮、进度条和状态行。
func (view *terminalView) syncRunningState() {
	if view.runButton == nil {
		return
	}

	if view.verboseCheck != nil && view.verboseCheck.Checked != view.state.terminalVerbose {
		view.verboseCheck.SetChecked(view.state.terminalVerbose)
	}

	if view.state.terminalRunning {
		view.runButton.SetText(view.state.tr("terminal.stop"))
		view.runButton.SetIcon(theme.MediaStopIcon())
		view.runButton.Importance = widget.DangerImportance
		view.runButton.Refresh()
		view.progress.Show()
	} else {
		view.runButton.SetText(view.state.tr("terminal.run"))
		view.runButton.SetIcon(theme.MediaPlayIcon())
		view.runButton.Importance = widget.HighImportance
		view.runButton.Refresh()
		view.progress.Hide()
	}

	view.updateStatusLine()
}

func (view *terminalView) updateStatusLine() {
	if view.statusLabel == nil {
		return
	}

	lines := view.state.terminalBuffer.lineCount()
	if view.state.terminalRunning {
		view.statusLabel.SetText(fmt.Sprintf(view.state.tr("terminal.running"), view.state.terminalCommand))
		return
	}

	parts := []string{view.state.tr("terminal.ready")}
	if target := view.state.preferredTargetHost(); target != "" {
		parts = append(parts, target)
	} else if _, subnet, _, err := lanscan.LocalNetwork(); err == nil && subnet != "" {
		parts = append(parts, subnet)
	}
	parts = append(parts, fmt.Sprintf("%dL", lines))

	view.statusLabel.SetText(strings.Join(parts, " · "))
}

func (view *terminalView) copyOutput() {
	content := strings.TrimSpace(view.state.terminalBuffer.plainText())
	if content == "" {
		view.state.showInfo(view.state.tr("common.info"), view.state.tr("terminal.emptyCopy"))
		return
	}

	view.state.app.Clipboard().SetContent(content)
	view.state.showInfo(view.state.tr("common.info"), view.state.tr("terminal.copied"))
}

func (view *terminalView) clearOutput() {
	view.state.terminalBuffer.clear()
	view.renderNow()
}

func (view *terminalView) historyPrev() {
	history := view.state.terminalHistory
	if len(history) == 0 {
		return
	}

	if view.historyCursor > len(history) {
		view.historyCursor = len(history)
	}
	if view.historyCursor > 0 {
		view.historyCursor--
	}

	view.setInputCommand(history[view.historyCursor])
}

func (view *terminalView) historyNext() {
	history := view.state.terminalHistory
	if len(history) == 0 {
		return
	}

	if view.historyCursor < len(history)-1 {
		view.historyCursor++
		view.setInputCommand(history[view.historyCursor])
		return
	}

	view.historyCursor = len(history)
	view.setInputCommand("")
}

// initTerminalBanner 在应用启动时向终端写入环境与用法欢迎行。
func (state *appState) initTerminalBanner() {
	if state.terminalBuffer.lineCount() > 0 {
		return
	}

	state.terminalBuffer.appendLine(lineHeading, fmt.Sprintf("── %s v%s (%s/%s) ──",
		state.tr("terminal.welcomeTitle"), appVersion, runtime.GOOS, runtime.GOARCH))

	if ifaceName, subnet, localIP, err := lanscan.LocalNetwork(); err == nil {
		state.terminalBuffer.appendLine(lineInfo, fmt.Sprintf("[*] wifi=%s ip=%s subnet=%s", ifaceName, localIP, subnet))
	} else {
		state.terminalBuffer.appendLine(lineWarn, fmt.Sprintf("[!] %v", err))
	}

	state.terminalBuffer.appendLine(lineDebug, "[.] "+state.tr("terminal.welcomeHint"))
}

// formatMillis 把耗时格式化成紧凑的毫秒 / 秒显示。
func formatMillis(duration time.Duration) string {
	if duration < time.Second {
		return fmt.Sprintf("%dms", duration.Milliseconds())
	}

	return fmt.Sprintf("%.2fs", duration.Seconds())
}

// suggestedTerminalCommand 为设备详情中的单条服务生成最匹配的终端排查命令。
func suggestedTerminalCommand(service lanscan.Service) string {
	switch service.Protocol {
	case "onvif":
		if service.Port > 0 && service.Port != 80 {
			return fmt.Sprintf("onvif info %s -oP %d", service.Host, service.Port)
		}
		return fmt.Sprintf("onvif info %s", service.Host)
	case "rtsp":
		if service.Port > 0 && service.Port != 554 {
			return fmt.Sprintf("rtsp inspect %s -P %d", service.Host, service.Port)
		}
		return fmt.Sprintf("rtsp inspect %s", service.Host)
	default:
		return fmt.Sprintf("audit %s", service.Host)
	}
}
