package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ctkqiang/pwncamera/internal/network/pubcam"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Run 启动交互式终端 TUI，进入备选屏幕缓冲并在退出时无损还原终端状态。
func Run(ctx context.Context, opts Options) error {
	if !utilities.InteractiveOutput() {
		return errors.New("TUI 需要交互式终端（TTY）；脚本或管道场景请使用 `pwncamera feeds list <provider> --json`")
	}

	rawState, err := enableRawMode()
	if err != nil {
		return fmt.Errorf("无法进入终端原始模式: %w", err)
	}
	defer restoreTerminal(rawState)

	// 进入备选屏幕并隐藏光标，退出时恢复主屏幕与光标。
	fmt.Fprint(os.Stdout, "\x1b[?1049h\x1b[?25l")
	defer fmt.Fprint(os.Stdout, "\x1b[?25h\x1b[?1049l")

	model := NewModel(opts)
	color := utilities.ColorEnabled()

	draw := func() {
		w, h := terminalSize()
		frame := model.Render(w, h, color)
		fmt.Fprint(os.Stdout, "\x1b[H\x1b[2J"+frame)
	}

	// 启动时自动拉取默认数据源。
	runFetch := func(providerID string) {
		info, _ := pubcam.LookupProvider(providerID)
		model.Loading = true
		model.LoadingNote = fmt.Sprintf("正在拉取 %s (%s)...", info.Region, info.Provider)
		draw()

		fetchOpts := pubcam.FetchOptions{
			Provider: providerID,
			APIKey:   model.APIKeys[providerID],
			Endpoint: model.CustomEndpoints[providerID],
			BBox:     model.OSMBBox,
			Timeout:  model.Timeout,
		}
		res, fetchErr := pubcam.Fetch(ctx, fetchOpts)
		model.ApplyFetchResult(providerID, res, fetchErr)
		draw()
	}

	runPreview := func(cam pubcam.Camera) {
		model.Loading = true
		model.LoadingNote = fmt.Sprintf("正在下载快照预览 %s...", cam.ID)
		draw()

		snap, snapErr := pubcam.DownloadSnapshot(ctx, cam, model.Timeout)
		if snapErr != nil {
			model.ApplyPreview(cam.ID, nil, 0, 0, snapErr)
			draw()
			return
		}

		w, h := terminalSize()
		previewCols := w - (w * 44 / 100) - 5
		if w < 88 || model.DetailFocused {
			previewCols = w - 2
		}
		previewRows := h - 22
		if previewRows < 6 {
			previewRows = 6
		}
		if previewRows > 18 {
			previewRows = 18
		}

		lines, iw, ih, renderErr := RenderImagePreview(snap.Data, previewCols, previewRows, color)
		model.ApplyPreview(cam.ID, lines, iw, ih, renderErr)
		draw()
	}

	runGrab := func(cam pubcam.Camera) {
		model.Loading = true
		model.LoadingNote = fmt.Sprintf("正在保存快照 %s...", cam.ID)
		draw()

		snap, snapErr := pubcam.DownloadSnapshot(ctx, cam, model.Timeout)
		model.Loading = false
		model.LoadingNote = ""
		if snapErr != nil {
			model.SetStatus(fmt.Sprintf("保存快照失败: %v", snapErr), true)
			draw()
			return
		}

		if _, dirErr := storage.EnsureRuntimeDirs(); dirErr != nil {
			model.SetStatus(fmt.Sprintf("创建快照目录失败: %v", dirErr), true)
			draw()
			return
		}

		outPath, _ := storage.ResolveSnapshotPath(fmt.Sprintf("feed-%s-%s", cam.ProviderID, cam.ID), "auto")
		if snap.Extension != "" && snap.Extension != "jpg" {
			outPath = strings.TrimSuffix(outPath, ".jpg") + "." + snap.Extension
		}
		if writeErr := os.WriteFile(outPath, snap.Data, 0o600); writeErr != nil {
			model.SetStatus(fmt.Sprintf("写入快照失败: %v", writeErr), true)
			draw()
			return
		}

		model.SetStatus(fmt.Sprintf("快照已保存: %s (%d bytes)", outPath, len(snap.Data)), false)
		draw()
	}

	runExport := func(providerID string) {
		res := model.Results[providerID]
		if res == nil {
			model.SetStatus("暂无数据可导出", true)
			draw()
			return
		}

		if _, dirErr := storage.EnsureRuntimeDirs(); dirErr != nil {
			model.SetStatus(fmt.Sprintf("创建报告目录失败: %v", dirErr), true)
			draw()
			return
		}

		exportResult := *res
		exportResult.Cameras = model.VisibleCameras()
		exportResult.FilteredCount = len(exportResult.Cameras)

		stamp := time.Now().Format("20060102-150405")
		var (
			payload []byte
			ext     string
			encErr  error
		)
		if providerID == pubcam.ProviderOSM {
			ext = "geojson"
			payload, encErr = json.MarshalIndent(pubcam.ToGeoJSON(&exportResult), "", "  ")
		} else {
			ext = "json"
			payload, encErr = json.MarshalIndent(&exportResult, "", "  ")
		}
		if encErr != nil {
			model.SetStatus(fmt.Sprintf("编码导出文件失败: %v", encErr), true)
			draw()
			return
		}

		outPath := filepath.Join(storage.Runtime().Reports, fmt.Sprintf("feeds-%s-%s.%s", providerID, stamp, ext))
		if writeErr := os.WriteFile(outPath, payload, 0o600); writeErr != nil {
			model.SetStatus(fmt.Sprintf("写入导出文件失败: %v", writeErr), true)
			draw()
			return
		}

		model.SetStatus(fmt.Sprintf("已导出 %d 条记录 → %s", len(exportResult.Cameras), outPath), false)
		draw()
	}

	draw()
	runFetch(model.CurrentProvider().ID)

	for {
		if ctx.Err() != nil {
			return nil
		}

		key, readErr := ReadKey(os.Stdin)
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}

		action := model.HandleKey(key)
		switch action.Type {
		case ActionQuit:
			return nil
		case ActionFetch:
			runFetch(action.ProviderID)
		case ActionPreview:
			runPreview(action.Camera)
		case ActionGrab:
			runGrab(action.Camera)
		case ActionExport:
			runExport(action.ProviderID)
		default:
			draw()
		}
	}
}

// ReadKey 从字节流读取并解析单个终端按键（含常见 ANSI ESC 序列与 UTF-8 字符）。
func ReadKey(r io.Reader) (Key, error) {
	var buf [16]byte
	n, err := r.Read(buf[:])
	if err != nil {
		return Key{}, err
	}
	if n == 0 {
		return Key{}, io.EOF
	}

	return ParseKeyBytes(buf[:n]), nil
}

// ParseKeyBytes 将原始输入字节序列转为 Key 事件（独立导出便于单测）。
func ParseKeyBytes(raw []byte) Key {
	if len(raw) == 0 {
		return Key{Type: KeyEsc}
	}

	switch raw[0] {
	case 0x03:
		return Key{Type: KeyCtrlC}
	case '\r', '\n':
		return Key{Type: KeyEnter}
	case '\t':
		return Key{Type: KeyTab}
	case 0x7f, 0x08:
		return Key{Type: KeyBackspace}
	case 0x1b:
		if len(raw) == 1 {
			return Key{Type: KeyEsc}
		}
		if raw[1] == '[' && len(raw) >= 3 {
			switch raw[2] {
			case 'A':
				return Key{Type: KeyUp}
			case 'B':
				return Key{Type: KeyDown}
			case 'C':
				return Key{Type: KeyRight}
			case 'D':
				return Key{Type: KeyLeft}
			case 'Z':
				return Key{Type: KeyShiftTab}
			case 'H':
				return Key{Type: KeyHome}
			case 'F':
				return Key{Type: KeyEnd}
			case '5':
				return Key{Type: KeyPageUp}
			case '6':
				return Key{Type: KeyPageDown}
			}
		}
		return Key{Type: KeyEsc}
	}

	ch, _ := utf8.DecodeRune(raw)
	return Key{Type: KeyRune, Rune: ch}
}
