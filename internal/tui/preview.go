package tui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
)

// RenderImagePreview 将 JPEG/PNG/GIF 字节流缩放并渲染为终端内联预览行。
// color=true 时用 Unicode 半块字符（▀）+ 24-bit ANSI 真彩色；
// color=false（如 NO_COLOR=1）时降级为纯 ASCII 灰度字符画。
func RenderImagePreview(data []byte, maxCols int, maxRows int, color bool) ([]string, int, int, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("解码图片失败: %w", err)
	}

	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, 0, 0, fmt.Errorf("图片尺寸为空")
	}

	if maxCols < 8 {
		maxCols = 8
	}
	if maxRows < 4 {
		maxRows = 4
	}

	// 保持纵横比：颜色模式下每行终端字符代表上下 2 个像素；ASCII 模式下每字符约 2:1 纵横比。
	if color {
		pixelH := maxRows * 2
		targetW, targetH := fitAspect(srcW, srcH, maxCols, pixelH)
		if targetH%2 != 0 {
			targetH++
		}
		if targetH > pixelH {
			targetH = pixelH
		}

		rows := make([]string, 0, targetH/2)
		for y := 0; y < targetH; y += 2 {
			var line strings.Builder
			for x := 0; x < targetW; x++ {
				sx := bounds.Min.X + x*srcW/targetW
				syTop := bounds.Min.Y + y*srcH/targetH
				syBot := bounds.Min.Y + minInt(y+1, targetH-1)*srcH/targetH

				tr, tg, tb := sampleRGB(img, sx, syTop)
				br, bg, bb := sampleRGB(img, sx, syBot)
				fmt.Fprintf(&line, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", tr, tg, tb, br, bg, bb)
			}
			line.WriteString("\x1b[0m")
			rows = append(rows, line.String())
		}

		return rows, srcW, srcH, nil
	}

	// ASCII 灰度模式：每字符高约等于 2 倍宽，因此虚拟高度取 maxRows*2 再除以 2。
	targetW, virtualH := fitAspect(srcW, srcH, maxCols, maxRows*2)
	targetRows := virtualH / 2
	if targetRows < 1 {
		targetRows = 1
	}

	const ramp = " .:-=+*#%@"
	rows := make([]string, 0, targetRows)
	for row := 0; row < targetRows; row++ {
		var line strings.Builder
		sy := bounds.Min.Y + row*srcH/targetRows
		for col := 0; col < targetW; col++ {
			sx := bounds.Min.X + col*srcW/targetW
			r, g, b := sampleRGB(img, sx, sy)
			luma := (299*int(r) + 587*int(g) + 114*int(b)) / 1000
			idx := luma * (len(ramp) - 1) / 255
			line.WriteByte(ramp[idx])
		}
		rows = append(rows, line.String())
	}

	return rows, srcW, srcH, nil
}

func sampleRGB(img image.Image, x int, y int) (uint8, uint8, uint8) {
	r, g, b, _ := img.At(x, y).RGBA()
	return uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)
}

func fitAspect(srcW int, srcH int, maxW int, maxH int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return maxW, maxH
	}

	w := maxW
	h := srcH * w / srcW
	if h > maxH {
		h = maxH
		w = srcW * h / srcH
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}

	return w, h
}

func minInt(a int, b int) int {
	if a < b {
		return a
	}
	return b
}
