// Package tui 提供零外部依赖的纯 Go 交互式终端界面（TUI），
// 用于浏览、搜索、抓拍与导出公开摄像头数据源（SG / HK / FI / UK / OSM）。
package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// InputMode 表示当前 TUI 的键盘输入状态。
type InputMode int

const (
	ModeNormal InputMode = iota
	ModeSearch
	ModeBBox
	ModeHelp
)

// KeyType 表示解析后的终端按键类型。
type KeyType int

const (
	KeyRune KeyType = iota
	KeyEnter
	KeyEsc
	KeyBackspace
	KeyTab
	KeyShiftTab
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyPageUp
	KeyPageDown
	KeyHome
	KeyEnd
	KeyCtrlC
)

// Key 封装一次终端按键事件。
type Key struct {
	Type KeyType
	Rune rune
}

// ActionType 表示状态机请求运行器执行的异步/外部副作用。
type ActionType int

const (
	ActionNone ActionType = iota
	ActionQuit
	ActionFetch
	ActionPreview
	ActionGrab
	ActionExport
)

// Action 是 HandleKey 返回给主循环的指令。
type Action struct {
	Type       ActionType
	ProviderID string
	Camera     pubcam.Camera
}

// Model 保存 TUI 的全部可测状态，与底层终端 IO 完全解耦。
type Model struct {
	Providers       []pubcam.ProviderInfo
	ActiveProvider  int
	Results         map[string]*pubcam.FetchResult
	Errors          map[string]string
	Loading         bool
	LoadingNote     string
	SelectedIdx     int
	ScrollOffset    int
	FilterQuery     string
	Mode            InputMode
	InputBuffer     string
	OSMBBox         string
	OSMPresetIdx    int
	APIKeys         map[string]string
	CustomEndpoints map[string]string
	Timeout         time.Duration

	PreviewCameraID string
	PreviewLines    []string
	PreviewMeta     string
	PreviewErr      string

	StatusMessage string
	StatusIsError bool
	DetailFocused bool
}

// Options 配置 TUI 启动参数。
type Options struct {
	InitialProvider string
	InitialQuery    string
	OSMBBox         string
	APIKey          string
	Endpoint        string
	Timeout         time.Duration
}

// NewModel 初始化公开摄像头 TUI 状态机。
func NewModel(opts Options) *Model {
	providers := pubcam.Providers()
	activeIdx := 0

	if opts.InitialProvider != "" {
		if info, ok := pubcam.LookupProvider(opts.InitialProvider); ok {
			for i, p := range providers {
				if p.ID == info.ID {
					activeIdx = i
					break
				}
			}
		}
	}

	bbox := strings.TrimSpace(opts.OSMBBox)
	if bbox == "" {
		bbox = pubcam.DefaultOSMBBox
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = pubcam.DefaultTimeout
	}

	m := &Model{
		Providers:       providers,
		ActiveProvider:  activeIdx,
		Results:         make(map[string]*pubcam.FetchResult, len(providers)),
		Errors:          make(map[string]string, len(providers)),
		FilterQuery:     strings.TrimSpace(opts.InitialQuery),
		OSMBBox:         bbox,
		APIKeys:         make(map[string]string),
		CustomEndpoints: make(map[string]string),
		Timeout:         timeout,
		StatusMessage:   "按 1-5/Tab 切源 · / 搜索 · p 预览快照 · g 保存 · e 导出 · ? 帮助 · q 退出",
	}

	if opts.APIKey != "" {
		m.APIKeys[m.CurrentProvider().ID] = opts.APIKey
	}
	if opts.Endpoint != "" {
		m.CustomEndpoints[m.CurrentProvider().ID] = opts.Endpoint
	}

	return m
}

// CurrentProvider 返回当前选中的公开数据源。
func (m *Model) CurrentProvider() pubcam.ProviderInfo {
	if len(m.Providers) == 0 {
		return pubcam.ProviderInfo{}
	}
	if m.ActiveProvider < 0 || m.ActiveProvider >= len(m.Providers) {
		return m.Providers[0]
	}

	return m.Providers[m.ActiveProvider]
}

// VisibleCameras 返回当前数据源经过关键词过滤后的摄像头切片。
func (m *Model) VisibleCameras() []pubcam.Camera {
	res := m.Results[m.CurrentProvider().ID]
	if res == nil {
		return nil
	}
	if strings.TrimSpace(m.FilterQuery) == "" {
		return res.Cameras
	}

	return pubcam.FilterCameras(res.Cameras, pubcam.FetchOptions{Query: m.FilterQuery})
}

// SelectedCamera 返回当前光标所在的摄像头。
func (m *Model) SelectedCamera() (pubcam.Camera, bool) {
	cams := m.VisibleCameras()
	if len(cams) == 0 {
		return pubcam.Camera{}, false
	}
	idx := m.SelectedIdx
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cams) {
		idx = len(cams) - 1
	}

	return cams[idx], true
}

// ApplyFetchResult 写入一次数据源拉取结果并修正光标边界。
func (m *Model) ApplyFetchResult(providerID string, res *pubcam.FetchResult, err error) {
	m.Loading = false
	m.LoadingNote = ""

	if err != nil {
		m.Errors[providerID] = err.Error()
		m.SetStatus(fmt.Sprintf("拉取 %s 失败: %v", strings.ToUpper(providerID), err), true)
		return
	}

	delete(m.Errors, providerID)
	m.Results[providerID] = res
	m.SelectedIdx = 0
	m.ScrollOffset = 0
	m.clearPreview()

	note := fmt.Sprintf("已加载 %s（%s）：%d 条记录 · %dms",
		res.Provider.Region, res.Provider.Provider, len(res.Cameras), res.ElapsedMillis)
	if len(res.Warnings) > 0 {
		note += " · " + res.Warnings[0]
	}
	m.SetStatus(note, false)
}

// ApplyPreview 更新当前摄像头的内联图像预览。
func (m *Model) ApplyPreview(cameraID string, lines []string, width int, height int, err error) {
	m.Loading = false
	m.LoadingNote = ""
	m.PreviewCameraID = cameraID

	if err != nil {
		m.PreviewLines = nil
		m.PreviewMeta = ""
		m.PreviewErr = err.Error()
		m.SetStatus(fmt.Sprintf("预览失败 (%s): %v", cameraID, err), true)
		return
	}

	m.PreviewLines = lines
	m.PreviewMeta = fmt.Sprintf("%dx%d", width, height)
	m.PreviewErr = ""
	m.SetStatus(fmt.Sprintf("已加载快照预览 %s (%dx%d)", cameraID, width, height), false)
}

// SetStatus 设置底部状态栏提示。
func (m *Model) SetStatus(message string, isError bool) {
	m.StatusMessage = message
	m.StatusIsError = isError
}

func (m *Model) clearPreview() {
	m.PreviewCameraID = ""
	m.PreviewLines = nil
	m.PreviewMeta = ""
	m.PreviewErr = ""
}

// HandleKey 处理一次按键输入，更新模型状态并返回需要执行的副作用动作。
func (m *Model) HandleKey(k Key) Action {
	if k.Type == KeyCtrlC {
		return Action{Type: ActionQuit}
	}

	switch m.Mode {
	case ModeSearch:
		return m.handleSearchKey(k)
	case ModeBBox:
		return m.handleBBoxKey(k)
	case ModeHelp:
		if k.Type == KeyEsc || k.Type == KeyEnter || (k.Type == KeyRune && (k.Rune == '?' || k.Rune == 'q' || k.Rune == 'Q')) {
			m.Mode = ModeNormal
		}
		return Action{Type: ActionNone}
	}

	switch k.Type {
	case KeyTab:
		return m.switchProvider((m.ActiveProvider + 1) % len(m.Providers))
	case KeyShiftTab:
		return m.switchProvider((m.ActiveProvider - 1 + len(m.Providers)) % len(m.Providers))
	case KeyUp:
		m.moveCursor(-1)
		return Action{Type: ActionNone}
	case KeyDown:
		m.moveCursor(1)
		return Action{Type: ActionNone}
	case KeyPageUp:
		m.moveCursor(-10)
		return Action{Type: ActionNone}
	case KeyPageDown:
		m.moveCursor(10)
		return Action{Type: ActionNone}
	case KeyHome:
		m.SelectedIdx = 0
		m.ScrollOffset = 0
		return Action{Type: ActionNone}
	case KeyEnd:
		if n := len(m.VisibleCameras()); n > 0 {
			m.SelectedIdx = n - 1
		}
		return Action{Type: ActionNone}
	case KeyEnter:
		m.DetailFocused = !m.DetailFocused
		return Action{Type: ActionNone}
	case KeyEsc:
		if m.DetailFocused {
			m.DetailFocused = false
			return Action{Type: ActionNone}
		}
		if m.FilterQuery != "" {
			m.FilterQuery = ""
			m.SelectedIdx = 0
			m.ScrollOffset = 0
			m.SetStatus("已清空搜索过滤", false)
		}
		return Action{Type: ActionNone}
	case KeyRune:
		switch k.Rune {
		case 'q', 'Q':
			return Action{Type: ActionQuit}
		case 'j':
			m.moveCursor(1)
		case 'k':
			m.moveCursor(-1)
		case '1', '2', '3', '4', '5':
			idx := int(k.Rune - '1')
			if idx >= 0 && idx < len(m.Providers) {
				return m.switchProvider(idx)
			}
		case '/':
			m.Mode = ModeSearch
			m.InputBuffer = m.FilterQuery
		case 'c', 'C':
			if m.FilterQuery != "" {
				m.FilterQuery = ""
				m.SelectedIdx = 0
				m.ScrollOffset = 0
				m.SetStatus("已清空搜索过滤", false)
			}
		case 'b', 'B':
			m.Mode = ModeBBox
			m.InputBuffer = m.OSMBBox
		case 'n', 'N':
			// 快捷切换 OSM 城市预设并立即刷新。
			if m.CurrentProvider().ID == pubcam.ProviderOSM && len(pubcam.OSMCityPresets) > 0 {
				m.OSMPresetIdx = (m.OSMPresetIdx + 1) % len(pubcam.OSMCityPresets)
				preset := pubcam.OSMCityPresets[m.OSMPresetIdx]
				m.OSMBBox = preset.BBox
				m.SetStatus(fmt.Sprintf("OSM 区域已切换到 %s (%s)", preset.Name, preset.BBox), false)
				return Action{Type: ActionFetch, ProviderID: pubcam.ProviderOSM}
			}
		case 'r', 'R':
			return Action{Type: ActionFetch, ProviderID: m.CurrentProvider().ID}
		case 'p', 'P':
			if cam, ok := m.SelectedCamera(); ok {
				if cam.SnapshotURL == "" {
					m.SetStatus("当前点位无快照 URL（OSM 纯元数据或离线）", true)
					return Action{Type: ActionNone}
				}
				return Action{Type: ActionPreview, ProviderID: m.CurrentProvider().ID, Camera: cam}
			}
		case 'g', 'G':
			if cam, ok := m.SelectedCamera(); ok {
				if cam.SnapshotURL == "" {
					m.SetStatus("当前点位无快照 URL，无法保存图片", true)
					return Action{Type: ActionNone}
				}
				return Action{Type: ActionGrab, ProviderID: m.CurrentProvider().ID, Camera: cam}
			}
		case 'e', 'E':
			if m.Results[m.CurrentProvider().ID] == nil {
				m.SetStatus("暂无数据可导出，请先按 r 拉取", true)
				return Action{Type: ActionNone}
			}
			return Action{Type: ActionExport, ProviderID: m.CurrentProvider().ID}
		case 'i', 'I':
			m.DetailFocused = !m.DetailFocused
		case '?':
			m.Mode = ModeHelp
		}
	}

	return Action{Type: ActionNone}
}

func (m *Model) switchProvider(idx int) Action {
	if idx < 0 || idx >= len(m.Providers) {
		return Action{Type: ActionNone}
	}
	m.ActiveProvider = idx
	m.SelectedIdx = 0
	m.ScrollOffset = 0
	m.DetailFocused = false
	m.clearPreview()

	pid := m.Providers[idx].ID
	if m.Results[pid] == nil {
		return Action{Type: ActionFetch, ProviderID: pid}
	}

	m.SetStatus(fmt.Sprintf("已切换到 %s · %s（%d 条记录）",
		m.Providers[idx].Region, m.Providers[idx].Provider, len(m.VisibleCameras())), false)
	return Action{Type: ActionNone}
}

func (m *Model) moveCursor(delta int) {
	cams := m.VisibleCameras()
	if len(cams) == 0 {
		m.SelectedIdx = 0
		return
	}

	next := m.SelectedIdx + delta
	if next < 0 {
		next = 0
	}
	if next >= len(cams) {
		next = len(cams) - 1
	}

	if next != m.SelectedIdx {
		m.SelectedIdx = next
		if cam, ok := m.SelectedCamera(); ok && cam.ID != m.PreviewCameraID {
			m.clearPreview()
		}
	}
}

func (m *Model) handleSearchKey(k Key) Action {
	switch k.Type {
	case KeyEsc:
		m.Mode = ModeNormal
		m.InputBuffer = ""
	case KeyEnter:
		m.FilterQuery = strings.TrimSpace(m.InputBuffer)
		m.Mode = ModeNormal
		m.SelectedIdx = 0
		m.ScrollOffset = 0
		m.clearPreview()
		m.SetStatus(fmt.Sprintf("过滤 %q → %d 条匹配", m.FilterQuery, len(m.VisibleCameras())), false)
	case KeyBackspace:
		m.InputBuffer = trimLastRune(m.InputBuffer)
	case KeyRune:
		m.InputBuffer += string(k.Rune)
	}

	return Action{Type: ActionNone}
}

func (m *Model) handleBBoxKey(k Key) Action {
	switch k.Type {
	case KeyEsc:
		m.Mode = ModeNormal
		m.InputBuffer = ""
	case KeyEnter:
		candidate := strings.TrimSpace(m.InputBuffer)
		if _, err := pubcam.ParseBBox(candidate); err != nil {
			m.SetStatus(err.Error(), true)
			m.Mode = ModeNormal
			return Action{Type: ActionNone}
		}
		m.OSMBBox = candidate
		m.Mode = ModeNormal
		m.SetStatus("OSM 边界框已更新: "+candidate, false)
		if m.CurrentProvider().ID == pubcam.ProviderOSM {
			return Action{Type: ActionFetch, ProviderID: pubcam.ProviderOSM}
		}
	case KeyBackspace:
		m.InputBuffer = trimLastRune(m.InputBuffer)
	case KeyRune:
		m.InputBuffer += string(k.Rune)
	}

	return Action{Type: ActionNone}
}

// Render 按给定终端尺寸渲染整屏 TUI 内容（纯函数，便于单测）。
func (m *Model) Render(width int, height int, color bool) string {
	if width < 40 {
		width = 40
	}
	if height < 14 {
		height = 14
	}

	paint := func(code string, text string) string {
		if !color {
			return text
		}
		return code + text + "\x1b[0m"
	}

	var out strings.Builder

	// 1. 顶部标题栏
	prov := m.CurrentProvider()
	headerLeft := " PwnCamera TUI · 公开摄像头数据源"
	headerRight := fmt.Sprintf("%s · %s ", prov.Region, prov.Category)
	headerLine := alignLeftRight(headerLeft, headerRight, width)
	out.WriteString(paint("\x1b[1;36m", headerLine) + "\n")

	// 2. 数据源切换标签栏
	tabs := make([]string, 0, len(m.Providers))
	for i, p := range m.Providers {
		label := fmt.Sprintf("[%d] %s", i+1, strings.ToUpper(p.ID))
		if width >= 92 {
			label = fmt.Sprintf("[%d] %s (%s)", i+1, strings.ToUpper(p.ID), p.Region)
		}
		if i == m.ActiveProvider {
			tabs = append(tabs, paint("\x1b[1;30;46m", " "+label+" "))
		} else {
			tabs = append(tabs, paint("\x1b[90m", " "+label+" "))
		}
	}
	out.WriteString(strings.Join(tabs, " ") + "\n")

	// 3. 数据源元信息摘要行
	metaParts := []string{
		prov.Provider,
		prov.Format,
		prov.Reference,
	}
	if prov.ID == pubcam.ProviderOSM {
		metaParts = append(metaParts, "bbox="+m.OSMBBox)
	}
	if m.FilterQuery != "" {
		metaParts = append(metaParts, "filter="+m.FilterQuery)
	}
	metaLine := utilities.Ellipsis("  "+strings.Join(metaParts, "  |  "), width)
	out.WriteString(paint("\x1b[90m", metaLine) + "\n")
	out.WriteString(paint("\x1b[90m", strings.Repeat("─", width)) + "\n")

	// 4. 主体区域高度（扣除顶 4 行 + 底 3 行）
	bodyHeight := height - 7
	if bodyHeight < 6 {
		bodyHeight = 6
	}

	if m.Mode == ModeHelp {
		for _, line := range m.renderHelpOverlay(width, bodyHeight) {
			out.WriteString(line + "\n")
		}
	} else if width >= 88 && !m.DetailFocused {
		leftW := width * 44 / 100
		if leftW < 34 {
			leftW = 34
		}
		rightW := width - leftW - 3
		leftLines := m.renderListPane(leftW, bodyHeight, color)
		rightLines := m.renderDetailPane(rightW, bodyHeight, color)

		sep := paint("\x1b[90m", " │ ")
		for i := 0; i < bodyHeight; i++ {
			l := padDisplay(leftLines[i], leftW)
			r := rightLines[i]
			out.WriteString(l + sep + r + "\n")
		}
	} else if m.DetailFocused {
		for _, line := range m.renderDetailPane(width, bodyHeight, color) {
			out.WriteString(line + "\n")
		}
	} else {
		for _, line := range m.renderListPane(width, bodyHeight, color) {
			out.WriteString(line + "\n")
		}
	}

	// 5. 底部状态与快捷键栏
	out.WriteString(paint("\x1b[90m", strings.Repeat("─", width)) + "\n")

	status := m.StatusMessage
	switch m.Mode {
	case ModeSearch:
		status = fmt.Sprintf("搜索关键词 (Enter 确认 / Esc 取消): %s_", m.InputBuffer)
	case ModeBBox:
		status = fmt.Sprintf("OSM BBox south,west,north,east (Enter 确认 / Esc 取消): %s_", m.InputBuffer)
	default:
		if m.Loading && m.LoadingNote != "" {
			status = "[*] " + m.LoadingNote
		}
	}
	statusLine := utilities.Ellipsis("  "+status, width)
	if m.StatusIsError && m.Mode == ModeNormal && !m.Loading {
		out.WriteString(paint("\x1b[31m", statusLine) + "\n")
	} else if m.Mode == ModeSearch || m.Mode == ModeBBox {
		out.WriteString(paint("\x1b[33m", statusLine) + "\n")
	} else {
		out.WriteString(paint("\x1b[32m", statusLine) + "\n")
	}

	hints := " 1-5/Tab:切源  j/k:移动  /:搜索  r:刷新  p:预览  g:抓拍  e:导出  Enter:详情  ?:帮助  q:退出"
	if prov.ID == pubcam.ProviderOSM {
		hints = " 1-5/Tab:切源  j/k:移动  /:搜索  b:边界框  n:切城市  r:刷新  e:导出GeoJSON  ?:帮助  q:退出"
	}
	out.WriteString(paint("\x1b[90m", utilities.Ellipsis(hints, width)))

	return out.String()
}

func (m *Model) renderListPane(width int, height int, color bool) []string {
	lines := make([]string, 0, height)
	prov := m.CurrentProvider()
	cams := m.VisibleCameras()
	total := 0
	if res := m.Results[prov.ID]; res != nil {
		total = len(res.Cameras)
	}

	title := fmt.Sprintf("摄像头列表 (%d/%d)", len(cams), total)
	if color {
		lines = append(lines, "\x1b[1m"+utilities.Ellipsis(title, width)+"\x1b[0m")
	} else {
		lines = append(lines, utilities.Ellipsis(title, width))
	}

	listRows := height - 1
	if listRows < 1 {
		return padLines(lines, height)
	}

	if m.Loading && len(cams) == 0 {
		lines = append(lines, utilities.Ellipsis("  [*] 正在拉取 "+prov.Provider+"...", width))
		return padLines(lines, height)
	}

	if errText := m.Errors[prov.ID]; errText != "" && len(cams) == 0 {
		lines = append(lines, utilities.Ellipsis("  [-] "+errText, width))
		lines = append(lines, utilities.Ellipsis("  按 r 重试，或按 1-5 切换其它数据源", width))
		return padLines(lines, height)
	}

	if len(cams) == 0 {
		if m.FilterQuery != "" {
			lines = append(lines, utilities.Ellipsis("  没有匹配 \""+m.FilterQuery+"\" 的点位（按 c 清空）", width))
		} else {
			lines = append(lines, utilities.Ellipsis("  暂无数据，按 r 立即拉取", width))
		}
		return padLines(lines, height)
	}

	if m.SelectedIdx >= len(cams) {
		m.SelectedIdx = len(cams) - 1
	}
	if m.SelectedIdx < 0 {
		m.SelectedIdx = 0
	}
	if m.SelectedIdx < m.ScrollOffset {
		m.ScrollOffset = m.SelectedIdx
	}
	if m.SelectedIdx >= m.ScrollOffset+listRows {
		m.ScrollOffset = m.SelectedIdx - listRows + 1
	}
	if m.ScrollOffset < 0 {
		m.ScrollOffset = 0
	}

	for row := 0; row < listRows; row++ {
		idx := m.ScrollOffset + row
		if idx >= len(cams) {
			break
		}
		cam := cams[idx]
		selected := idx == m.SelectedIdx

		marker := "  "
		if selected {
			marker = "▸ "
		}

		badge := statusGlyph(cam)
		raw := fmt.Sprintf("%s%s %-10s %s", marker, badge, utilities.Ellipsis(cam.ID, 10), cam.DisplayName())
		clipped := utilities.Ellipsis(raw, width)

		if selected && color {
			lines = append(lines, "\x1b[1;36m"+clipped+"\x1b[0m")
		} else {
			lines = append(lines, clipped)
		}
	}

	return padLines(lines, height)
}

func (m *Model) renderDetailPane(width int, height int, color bool) []string {
	lines := make([]string, 0, height)
	cam, ok := m.SelectedCamera()
	if !ok {
		prov := m.CurrentProvider()
		lines = append(lines, utilities.Ellipsis("数据源说明 · "+prov.Region, width))
		lines = append(lines, "")
		lines = append(lines, utilities.Ellipsis("Provider : "+prov.Provider, width))
		lines = append(lines, utilities.Ellipsis("Category : "+prov.Category, width))
		lines = append(lines, utilities.Ellipsis("Format   : "+prov.Format, width))
		lines = append(lines, utilities.Ellipsis("Endpoint : "+prov.Endpoint, width))
		if prov.Notes != "" {
			lines = append(lines, "")
			for _, wrapped := range utilities.Wrap(prov.Notes, width) {
				lines = append(lines, wrapped)
			}
		}
		return padLines(lines, height)
	}

	title := fmt.Sprintf("详情 · %s (%s)", cam.ID, cam.MediaSummary())
	if color {
		lines = append(lines, "\x1b[1m"+utilities.Ellipsis(title, width)+"\x1b[0m")
	} else {
		lines = append(lines, utilities.Ellipsis(title, width))
	}

	addKV := func(k string, v string) {
		if strings.TrimSpace(v) == "" {
			return
		}
		lines = append(lines, utilities.Ellipsis(fmt.Sprintf("%-9s: %s", k, v), width))
	}

	addKV("名称", cam.DisplayName())
	addKV("地区/源", cam.Region+" · "+cam.Provider)
	addKV("分类", cam.Category)
	if cam.District != "" {
		addKV("区域", cam.District)
	}
	if cam.Direction != "" {
		addKV("朝向", cam.Direction)
	}
	if cam.HasCoords {
		addKV("坐标", cam.CoordsText())
	}
	if cam.UpdatedAt != "" {
		addKV("更新时间", cam.UpdatedAt)
	}
	if cam.Width > 0 && cam.Height > 0 {
		addKV("分辨率", fmt.Sprintf("%dx%d", cam.Width, cam.Height))
	}
	if cam.SnapshotURL != "" {
		addKV("快照 URL", cam.SnapshotURL)
	}
	if cam.VideoURL != "" {
		addKV("视频 URL", cam.VideoURL)
	}
	if cam.MetadataOnly {
		addKV("说明", "OSM 位置/密度元数据点位，无实时视频流")
	}

	if len(cam.Tags) > 0 && len(lines) < height-2 {
		keys := make([]string, 0, len(cam.Tags))
		for k := range cam.Tags {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pairs := make([]string, 0, minInt(len(keys), 6))
		for _, k := range keys {
			pairs = append(pairs, k+"="+cam.Tags[k])
			if len(pairs) >= 6 {
				break
			}
		}
		addKV("标签", strings.Join(pairs, ", "))
	}

	// 剩余高度用于内联快照预览
	remaining := height - len(lines) - 1
	if remaining >= 4 {
		lines = append(lines, "")
		switch {
		case m.PreviewCameraID == cam.ID && len(m.PreviewLines) > 0:
			lines = append(lines, utilities.Ellipsis("快照预览 ("+m.PreviewMeta+"):", width))
			for _, pl := range m.PreviewLines {
				if len(lines) >= height {
					break
				}
				lines = append(lines, pl)
			}
		case m.PreviewCameraID == cam.ID && m.PreviewErr != "":
			lines = append(lines, utilities.Ellipsis("预览失败: "+m.PreviewErr, width))
		case cam.SnapshotURL != "":
			lines = append(lines, utilities.Ellipsis("按 p 在终端内联预览实时快照，按 g 保存到 snapshots/", width))
		}
	}

	return padLines(lines, height)
}

func (m *Model) renderHelpOverlay(width int, height int) []string {
	lines := []string{
		"快捷键与数据源说明（按 Esc / ? / Enter 返回）",
		"",
		"  1..5 / Tab / Shift+Tab  在 5 个公开数据源间切换",
		"  ↑ ↓ / j k / PgUp PgDn   在摄像头列表中移动光标",
		"  /                       输入关键词过滤（ID / 名称 / 道路 / 标签）",
		"  c / Esc                 清空当前搜索过滤",
		"  r                       重新拉取当前数据源",
		"  p                       下载并在终端内联渲染当前摄像头快照预览",
		"  g                       将当前摄像头快照保存到 ~/.pwncamera/snapshots/",
		"  e                       将当前过滤结果导出为 JSON / GeoJSON",
		"  b / n                   编辑 OSM Overpass BBox / 循环切换城市预设",
		"  Enter / i               窄屏下切换列表/详情全屏视图",
		"  q / Ctrl+C              退出 TUI",
		"",
		"已内置公开数据源：",
	}

	for i, p := range m.Providers {
		row := fmt.Sprintf("  [%d] %-17s | %-28s | %s", i+1, p.Region, p.Provider, p.Format)
		lines = append(lines, utilities.Ellipsis(row, width))
	}

	return padLines(lines, height)
}

func statusGlyph(cam pubcam.Camera) string {
	switch {
	case cam.VideoURL != "":
		return "▶"
	case cam.SnapshotURL != "" && cam.Available:
		return "●"
	case cam.MetadataOnly:
		return "◎"
	default:
		return "○"
	}
}

func alignLeftRight(left string, right string, width int) string {
	lw := utilities.Width(left)
	rw := utilities.Width(right)
	if lw+rw >= width {
		return utilities.Ellipsis(left, width)
	}

	return left + strings.Repeat(" ", width-lw-rw) + right
}

func padDisplay(text string, width int) string {
	plain := stripANSI(text)
	w := utilities.Width(plain)
	if w >= width {
		return text
	}

	return text + strings.Repeat(" ", width-w)
}

func padLines(lines []string, height int) []string {
	if len(lines) > height {
		return lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}

	return lines
}

func stripANSI(text string) string {
	if !strings.Contains(text, "\x1b[") {
		return text
	}
	var b strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '[' {
			i += 2
			for i < len(runes) && !(runes[i] >= 'A' && runes[i] <= 'Z') && !(runes[i] >= 'a' && runes[i] <= 'z') {
				i++
			}
			continue
		}
		b.WriteRune(runes[i])
	}

	return b.String()
}

func trimLastRune(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	return string(runes[:len(runes)-1])
}
