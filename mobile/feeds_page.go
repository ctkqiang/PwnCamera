// feeds_page.go 是「公共源」页：接入全球 5 个公开交通/气象摄像头数据源与
// OpenStreetMap Overpass 监控点位注册表，复用 internal/network/pubcam 核心层。
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
)

const feedsMobileDisplayLimit = 60

// feedsStatus 是可重新本地化的状态行（语言切换后按 key + args 重算）。
type feedsStatus struct {
	key  string
	args []any
	err  string
}

// feedsState 跨语言重建保留公共源页状态。
type feedsState struct {
	providerID string
	query      string
	bbox       string
	apiKey     string
	loading    bool
	cancel     context.CancelFunc

	results map[string]*pubcam.FetchResult
	status  feedsStatus
	view    *feedsView
}

// feedsView 持有公共源页控件引用。
type feedsView struct {
	state *appState

	providerPick *widget.Select
	providerMeta *widget.Label
	queryEntry   *widget.Entry
	presetPick   *widget.Select
	bboxEntry    *widget.Entry
	bboxRow      *fyne.Container
	apiKeyEntry  *widget.Entry
	apiKeyRow    *fyne.Container
	fetchButton  *widget.Button
	progress     *widget.ProgressBarInfinite
	statusLabel  *widget.Label
	totalValue   *widget.Label
	shownValue   *widget.Label
	mediaValue   *widget.Label
	rows         *fyne.Container
	scroll       *container.Scroll
	empty        *fyne.Container
	emptyLabel   *widget.Label

	suspendControls bool
}

// initFeedsState 初始化公共源页默认状态。
func (state *appState) initFeedsState() {
	state.feeds.providerID = pubcam.ProviderSingapore
	state.feeds.bbox = pubcam.DefaultOSMBBox
	state.feeds.results = make(map[string]*pubcam.FetchResult, 5)
	state.feeds.status = feedsStatus{key: "feeds.ready"}
}

// buildFeedsPage 构建移动端「公共源」页面。
func (state *appState) buildFeedsPage() fyne.CanvasObject {
	view := &feedsView{state: state}
	state.feeds.view = view

	title := widget.NewLabelWithStyle(state.tr("feeds.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	subtitle := widget.NewLabel(state.tr("feeds.subtitle"))
	subtitle.Wrapping = fyne.TextWrapWord

	choices := feedProviderLabels()
	view.providerPick = widget.NewSelect(choices, func(choice string) {
		if view.suspendControls {
			return
		}
		if id := feedProviderIDFromLabel(choice); id != "" {
			state.feeds.providerID = id
			view.syncProviderControls()
			view.refreshStatsAndRows()
		}
	})

	view.providerMeta = widget.NewLabel("")
	view.providerMeta.Wrapping = fyne.TextWrapWord
	view.providerMeta.SizeName = theme.SizeNameCaptionText

	view.queryEntry = widget.NewEntry()
	view.queryEntry.SetPlaceHolder(state.tr("feeds.queryPlaceholder"))
	view.queryEntry.SetText(state.feeds.query)
	view.queryEntry.OnChanged = func(value string) {
		if view.suspendControls {
			return
		}
		state.feeds.query = value
		view.refreshStatsAndRows()
	}

	presetLabels := make([]string, 0, len(pubcam.OSMCityPresets))
	for _, p := range pubcam.OSMCityPresets {
		presetLabels = append(presetLabels, p.Name)
	}
	view.presetPick = widget.NewSelect(presetLabels, func(choice string) {
		if view.suspendControls {
			return
		}
		for _, p := range pubcam.OSMCityPresets {
			if p.Name == choice {
				state.feeds.bbox = p.BBox
				view.bboxEntry.SetText(p.BBox)
				break
			}
		}
	})

	view.bboxEntry = widget.NewEntry()
	view.bboxEntry.SetPlaceHolder(pubcam.DefaultOSMBBox)
	view.bboxEntry.SetText(state.feeds.bbox)
	view.bboxEntry.OnChanged = func(value string) {
		if view.suspendControls {
			return
		}
		state.feeds.bbox = strings.TrimSpace(value)
	}
	view.bboxRow = container.NewVBox(
		widget.NewLabel(state.tr("feeds.osmArea")),
		view.presetPick,
		view.bboxEntry,
	)

	view.apiKeyEntry = widget.NewPasswordEntry()
	view.apiKeyEntry.SetPlaceHolder(state.tr("feeds.apiKeyPlaceholder"))
	view.apiKeyEntry.SetText(state.feeds.apiKey)
	view.apiKeyEntry.OnChanged = func(value string) {
		if view.suspendControls {
			return
		}
		state.feeds.apiKey = strings.TrimSpace(value)
	}
	view.apiKeyRow = container.NewVBox(
		widget.NewLabel(state.tr("feeds.apiKey")),
		view.apiKeyEntry,
	)

	view.statusLabel = widget.NewLabel("")
	view.statusLabel.Truncation = fyne.TextTruncateEllipsis

	view.totalValue = statLabel()
	view.shownValue = statLabel()
	view.mediaValue = statLabel()

	stats := container.NewGridWithColumns(3,
		statBlock(view.totalValue, state.tr("feeds.total")),
		statBlock(view.shownValue, state.tr("feeds.shown")),
		statBlock(view.mediaValue, state.tr("feeds.liveMedia")),
	)

	statusCard := widget.NewCard("", "", container.NewVBox(view.providerMeta, view.statusLabel, stats))

	view.fetchButton = widget.NewButtonWithIcon(state.tr("feeds.fetch"), theme.DownloadIcon(), view.toggleFetch)
	view.fetchButton.Importance = widget.HighImportance

	view.progress = widget.NewProgressBarInfinite()
	view.progress.Hide()

	top := container.NewVBox(
		title,
		subtitle,
		widget.NewSeparator(),
		view.providerPick,
		view.queryEntry,
		view.bboxRow,
		view.apiKeyRow,
		statusCard,
		view.fetchButton,
		view.progress,
	)

	view.rows = container.NewVBox()
	view.scroll = container.NewVScroll(container.NewPadded(view.rows))

	view.emptyLabel = widget.NewLabel(state.tr("feeds.empty"))
	view.emptyLabel.Alignment = fyne.TextAlignCenter
	view.emptyLabel.Wrapping = fyne.TextWrapWord
	view.empty = container.NewCenter(container.NewPadded(view.emptyLabel))

	listStack := container.NewStack(view.empty, view.scroll)
	content := container.NewBorder(container.NewPadded(top), nil, nil, nil, listStack)

	state.mergeFeedsIntoView(view)
	return content
}

func (state *appState) mergeFeedsIntoView(view *feedsView) {
	view.suspendControls = true
	view.providerPick.SetSelected(feedLabelForProviderID(state.feeds.providerID))
	view.queryEntry.SetText(state.feeds.query)
	view.bboxEntry.SetText(state.feeds.bbox)
	view.apiKeyEntry.SetText(state.feeds.apiKey)
	view.suspendControls = false

	view.syncProviderControls()
	view.setLoadingUI(state.feeds.loading)
	view.refreshStatsAndRows()
}

func (view *feedsView) syncProviderControls() {
	info, ok := pubcam.LookupProvider(view.state.feeds.providerID)
	if !ok {
		return
	}

	view.providerMeta.SetText(fmt.Sprintf("%s · %s · %s\n%s",
		info.Provider, info.Category, info.Format, info.Reference))

	if info.ID == pubcam.ProviderOSM {
		view.bboxRow.Show()
	} else {
		view.bboxRow.Hide()
	}

	if info.EnvKeyHint != "" {
		view.apiKeyRow.Show()
	} else {
		view.apiKeyRow.Hide()
	}
}

func (view *feedsView) toggleFetch() {
	state := view.state
	if state.feeds.loading {
		if state.feeds.cancel != nil {
			state.feeds.cancel()
		}
		return
	}

	providerID := state.feeds.providerID
	info, _ := pubcam.LookupProvider(providerID)

	ctx, cancel := context.WithCancel(context.Background())
	state.feeds.cancel = cancel
	state.feeds.loading = true
	state.feeds.status = feedsStatus{key: "feeds.fetching", args: []any{info.Region}}

	view.setLoadingUI(true)
	view.statusLabel.SetText(state.feedsStatusText())
	state.logTerminal(lineInfo, "[*] [feeds] fetching %s (%s)", info.ID, info.Provider)

	fetchOpts := pubcam.FetchOptions{
		Provider: providerID,
		APIKey:   state.feeds.apiKey,
		BBox:     state.feeds.bbox,
		Timeout:  pubcam.DefaultTimeout,
	}

	go func() {
		defer cancel()
		result, err := pubcam.Fetch(ctx, fetchOpts)

		fyne.Do(func() {
			if current := state.feeds.view; current != nil {
				current.finishFetch(providerID, result, err)
			}
		})
	}()
}

func (view *feedsView) finishFetch(providerID string, result *pubcam.FetchResult, err error) {
	state := view.state
	state.feeds.loading = false
	state.feeds.cancel = nil
	view.setLoadingUI(false)

	switch {
	case errors.Is(err, context.Canceled):
		state.feeds.status = feedsStatus{key: "feeds.cancelled"}
		state.logTerminal(lineWarn, "[!] [feeds] fetch cancelled")
	case err != nil:
		state.feeds.status = feedsStatus{key: "feeds.failed", err: err.Error()}
		state.logTerminal(lineError, "[-] [feeds] %s failed: %v", providerID, err)
		state.showError(state.tr("feeds.failed"), err)
	case result != nil:
		state.feeds.results[providerID] = result
		state.feeds.status = feedsStatus{
			key:  "feeds.done",
			args: []any{result.Provider.Region, len(result.Cameras), result.ElapsedMillis},
		}
		state.logTerminal(lineSuccess, "[+] [feeds] %s loaded %d cameras in %dms",
			providerID, len(result.Cameras), result.ElapsedMillis)
	}

	view.refreshStatsAndRows()
}

func (view *feedsView) setLoadingUI(loading bool) {
	if loading {
		view.fetchButton.SetText(view.state.tr("feeds.stop"))
		view.fetchButton.SetIcon(theme.CancelIcon())
		view.progress.Show()
		return
	}

	view.fetchButton.SetText(view.state.tr("feeds.fetch"))
	view.fetchButton.SetIcon(theme.DownloadIcon())
	view.progress.Hide()
}

func (view *feedsView) refreshStatsAndRows() {
	state := view.state
	view.statusLabel.SetText(state.feedsStatusText())

	res := state.feeds.results[state.feeds.providerID]
	if res == nil {
		view.totalValue.SetText("0")
		view.shownValue.SetText("0")
		view.mediaValue.SetText("0")
		view.rows.RemoveAll()
		view.rows.Refresh()
		view.emptyLabel.SetText(state.tr("feeds.empty"))
		view.empty.Show()
		view.scroll.Hide()
		return
	}

	filtered := pubcam.FilterCameras(res.Cameras, pubcam.FetchOptions{Query: state.feeds.query})
	mediaCount := 0
	for _, cam := range filtered {
		if cam.SnapshotURL != "" || cam.VideoURL != "" {
			mediaCount++
		}
	}

	view.totalValue.SetText(strconv.Itoa(res.TotalCount))
	view.shownValue.SetText(strconv.Itoa(len(filtered)))
	view.mediaValue.SetText(strconv.Itoa(mediaCount))

	view.rows.RemoveAll()
	if len(filtered) == 0 {
		view.emptyLabel.SetText(state.tr("feeds.noMatch"))
		view.empty.Show()
		view.scroll.Hide()
		view.rows.Refresh()
		return
	}

	limit := len(filtered)
	if limit > feedsMobileDisplayLimit {
		limit = feedsMobileDisplayLimit
	}
	for i := 0; i < limit; i++ {
		view.rows.Add(view.newCameraCard(filtered[i]))
	}
	if len(filtered) > limit {
		more := widget.NewLabel(fmt.Sprintf(state.tr("feeds.truncatedHint"), limit, len(filtered)))
		more.Alignment = fyne.TextAlignCenter
		more.SizeName = theme.SizeNameCaptionText
		view.rows.Add(more)
	}

	view.rows.Refresh()
	view.empty.Hide()
	view.scroll.Show()
}

func (view *feedsView) newCameraCard(cam pubcam.Camera) fyne.CanvasObject {
	headline := widget.NewLabelWithStyle(cam.DisplayName(), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	headline.Wrapping = fyne.TextWrapWord

	metaParts := []string{cam.MediaSummary()}
	if cam.HasCoords {
		metaParts = append(metaParts, cam.CoordsText())
	}
	if cam.Direction != "" {
		metaParts = append(metaParts, cam.Direction)
	}
	if !cam.Available {
		metaParts = append(metaParts, view.state.tr("feeds.offline"))
	} else if cam.MetadataOnly {
		metaParts = append(metaParts, view.state.tr("feeds.metadataOnly"))
	}

	meta := widget.NewLabel(joinNonEmpty(metaParts, " · "))
	meta.Wrapping = fyne.TextWrapWord
	meta.SizeName = theme.SizeNameCaptionText

	btn := widget.NewButtonWithIcon(view.state.tr("service.tap"), theme.InfoIcon(), func() {
		view.state.showFeedCameraDetails(cam)
	})
	btn.Importance = widget.LowImportance

	return widget.NewCard(
		cam.ID,
		fmt.Sprintf("%s · %s", cam.Region, cam.Category),
		container.NewVBox(headline, meta, btn),
	)
}

// showFeedCameraDetails 打开单台公开摄像头的详情弹窗，支持实时图片预览、保存与浏览器打开。
func (state *appState) showFeedCameraDetails(cam pubcam.Camera) {
	form := widget.NewForm()
	addRow := func(label, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		v := widget.NewLabel(value)
		v.Wrapping = fyne.TextWrapWord
		v.Selectable = true
		form.Append(label, v)
	}

	addRow(state.tr("feeds.field.name"), cam.DisplayName())
	addRow(state.tr("feeds.field.region"), cam.Region+" · "+cam.Provider)
	addRow(state.tr("feeds.field.category"), cam.Category)
	addRow(state.tr("feeds.field.district"), cam.District)
	addRow(state.tr("feeds.field.direction"), cam.Direction)
	addRow(state.tr("feeds.field.coords"), cam.CoordsText())
	addRow(state.tr("feeds.field.media"), cam.MediaSummary())
	addRow(state.tr("feeds.field.updated"), cam.UpdatedAt)
	if cam.Width > 0 && cam.Height > 0 {
		addRow(state.tr("feeds.field.resolution"), fmt.Sprintf("%dx%d", cam.Width, cam.Height))
	}

	content := container.NewVBox()

	// 在线快照内联预览容器
	previewStatus := widget.NewLabel("")
	previewStatus.SizeName = theme.SizeNameCaptionText
	previewStatus.Wrapping = fyne.TextWrapWord
	previewBox := container.NewVBox(previewStatus)

	loadPreview := func() {
		if cam.SnapshotURL == "" {
			return
		}
		previewStatus.SetText(state.tr("feeds.loadingPreview"))
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), pubcam.DefaultSnapshotTimeout)
			defer cancel()

			snap, err := pubcam.DownloadSnapshot(ctx, cam, pubcam.DefaultSnapshotTimeout)
			if err != nil {
				fyne.Do(func() {
					previewStatus.SetText(fmt.Sprintf("%s: %v", state.tr("feeds.previewFailed"), err))
				})
				return
			}

			decoded, _, decErr := image.Decode(bytes.NewReader(snap.Data))
			if decErr != nil {
				fyne.Do(func() {
					previewStatus.SetText(fmt.Sprintf("%s: %v", state.tr("feeds.previewFailed"), decErr))
				})
				return
			}

			fyne.Do(func() {
				img := canvas.NewImageFromImage(decoded)
				img.FillMode = canvas.ImageFillContain
				img.SetMinSize(fyne.NewSize(300, 180))
				previewBox.Objects = []fyne.CanvasObject{img}
				previewBox.Refresh()
			})
		}()
	}

	if cam.SnapshotURL != "" {
		content.Add(previewBox)
		content.Add(widget.NewSeparator())
		loadPreview()
	}

	content.Add(form)

	if cam.SnapshotURL != "" || cam.VideoURL != "" {
		content.Add(widget.NewSeparator())
		content.Add(widget.NewLabelWithStyle(state.tr("service.media"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		for _, raw := range []string{cam.SnapshotURL, cam.VideoURL} {
			if raw == "" {
				continue
			}
			if parsed, err := url.Parse(raw); err == nil {
				content.Add(widget.NewHyperlink(shortenURL(raw, 52), parsed))
			}
		}
	}

	if len(cam.Tags) > 0 {
		content.Add(widget.NewSeparator())
		content.Add(widget.NewLabelWithStyle(state.tr("feeds.field.tags"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		keys := make([]string, 0, len(cam.Tags))
		for k := range cam.Tags {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			lbl := widget.NewLabel(fmt.Sprintf("• %s = %s", k, cam.Tags[k]))
			lbl.Wrapping = fyne.TextWrapWord
			lbl.Selectable = true
			content.Add(lbl)
		}
	}

	primaryURL := cam.SnapshotURL
	if primaryURL == "" {
		primaryURL = cam.VideoURL
	}

	copyBtn := widget.NewButtonWithIcon(state.tr("feeds.copyURL"), theme.ContentCopyIcon(), func() {
		state.copyText(primaryURL)
	})
	copyBtn.Importance = widget.LowImportance
	if primaryURL == "" {
		copyBtn.Disable()
	}

	openBtn := widget.NewButtonWithIcon(state.tr("detail.openStream"), theme.MediaPlayIcon(), func() {
		state.openURL(primaryURL)
	})
	openBtn.Importance = widget.LowImportance
	if primaryURL == "" {
		openBtn.Disable()
	}

	var saveBtn *widget.Button
	saveBtn = widget.NewButtonWithIcon(state.tr("detail.saveSnapshot"), theme.DocumentSaveIcon(), func() {
		state.saveFeedSnapshot(cam, saveBtn)
	})
	saveBtn.Importance = widget.HighImportance
	if cam.SnapshotURL == "" {
		saveBtn.Disable()
	}

	var detailDialog dialog.Dialog
	terminalBtn := widget.NewButtonWithIcon(state.tr("detail.openTerminal"), theme.ComputerIcon(), func() {
		if detailDialog != nil {
			detailDialog.Hide()
		}
		state.openTerminalWithCommand(cam.ID, fmt.Sprintf("feeds show %s %s", cam.ProviderID, cam.ID))
	})
	terminalBtn.Importance = widget.MediumImportance

	actions := container.NewVBox(
		container.NewGridWithColumns(2, copyBtn, openBtn),
		container.NewGridWithColumns(2, saveBtn, terminalBtn),
	)

	scroll := container.NewVScroll(content)
	scroll.SetMinSize(fyne.NewSize(340, 400))
	layout := container.NewBorder(nil, container.NewPadded(actions), nil, nil, scroll)

	detailDialog = dialog.NewCustom(cam.ID, state.tr("detail.close"), layout, state.window)
	detailDialog.Show()
}

func (state *appState) saveFeedSnapshot(cam pubcam.Camera, button *widget.Button) {
	if cam.SnapshotURL == "" {
		state.showInfo(state.tr("detail.noStream"), state.tr("detail.noStream"))
		return
	}

	button.Disable()
	button.SetText(state.tr("detail.saving"))
	state.logTerminal(lineInfo, "[*] [feeds] downloading snapshot %s (%s)", cam.ID, cam.SnapshotURL)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pubcam.DefaultSnapshotTimeout)
		defer cancel()

		snap, err := pubcam.DownloadSnapshot(ctx, cam, pubcam.DefaultSnapshotTimeout)
		if err != nil {
			fyne.Do(func() {
				button.Enable()
				button.SetText(state.tr("detail.saveSnapshot"))
				state.logTerminal(lineError, "[-] [feeds] snapshot failed: %v", err)
				state.showError(state.tr("detail.saveFailed"), err)
			})
			return
		}

		ext := snap.Extension
		if ext == "" {
			ext = "jpg"
		}
		safeID := strings.NewReplacer(":", "_", "/", "_", "\\", "_", " ", "_").Replace(cam.ID)
		name := fmt.Sprintf("pwncamera-feed-%s-%s-%s.%s", cam.ProviderID, safeID, time.Now().Format("20060102-150405"), ext)

		writer, createErr := state.app.Storage().Create(name)
		if createErr != nil {
			fyne.Do(func() {
				button.Enable()
				button.SetText(state.tr("detail.saveSnapshot"))
				state.showError(state.tr("error.file"), createErr)
			})
			return
		}

		_, writeErr := writer.Write(snap.Data)
		closeErr := writer.Close()

		fyne.Do(func() {
			button.Enable()
			button.SetText(state.tr("detail.saveSnapshot"))
			if writeErr != nil {
				state.showError(state.tr("detail.saveFailed"), writeErr)
				return
			}
			if closeErr != nil {
				state.showError(state.tr("detail.saveFailed"), closeErr)
				return
			}
			state.logTerminal(lineSuccess, "[+] [feeds] saved %s (%d bytes)", writer.URI().String(), len(snap.Data))
			state.showInfo(state.tr("detail.saved"), writer.URI().String())
		})
	}()
}

// feedsStatusText 按当前语言渲染公共源状态行。
func (state *appState) feedsStatusText() string {
	status := state.feeds.status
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

func feedProviderLabels() []string {
	providers := pubcam.Providers()
	labels := make([]string, 0, len(providers))
	for _, p := range providers {
		labels = append(labels, feedLabelForProvider(p))
	}
	return labels
}

func feedLabelForProvider(p pubcam.ProviderInfo) string {
	return fmt.Sprintf("%s · %s (%s)", strings.ToUpper(p.ID), p.Region, p.Provider)
}

func feedLabelForProviderID(id string) string {
	if p, ok := pubcam.LookupProvider(id); ok {
		return feedLabelForProvider(p)
	}
	providers := pubcam.Providers()
	if len(providers) > 0 {
		return feedLabelForProvider(providers[0])
	}
	return ""
}

func feedProviderIDFromLabel(label string) string {
	for _, p := range pubcam.Providers() {
		if feedLabelForProvider(p) == label {
			return p.ID
		}
	}
	return ""
}
