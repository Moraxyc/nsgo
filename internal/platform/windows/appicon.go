//go:build windows

package windows

import (
	"bytes"
	"image"
	"image/png"

	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

var sendMessageW = user32.NewProc("SendMessageW")

const (
	wmSetIcon = 0x0080
	iconSmall = 0
	iconBig   = 1
	smCxIcon  = 11
)

// runningIcon is the icon the app set while it runs (ItemAppIcon), big and small, which every window it opens takes; zero leaves windows the class's, the executable's own icon.
var runningIcon struct{ big, small uintptr }

// setAppIcon makes the PNG data the icon of every window, which the taskbar button, Alt+Tab and the title bar show, and empty data the executable's again: a window without an icon of its own shows its class's. Windows has no icon for the app apart from its windows', so a window opened later takes it too (showRunningIcon). An image that does not decode leaves the icons as they were and reports false.
func setAppIcon(data []byte) bool {
	var big, small uintptr
	if len(data) > 0 {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || int64(cfg.Width)*int64(cfg.Height) > imagedecode.MaxBitmapPixels {
			return false
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Empty() {
			return false
		}
		img = exif.Upright(img, data)
		big, small = scaledIcon(img, smCxIcon, 32), scaledIcon(img, smCxSmIcon, 16)
		if big == 0 || small == 0 {
			destroyIcons(big, small)
			return false
		}
	}
	old := runningIcon
	runningIcon.big, runningIcon.small = big, small
	for hwnd, w := range windows {
		if !w.embedded {
			showRunningIcon(hwnd)
		}
	}
	destroyIcons(old.big, old.small)
	return true
}

// showRunningIcon gives window hwnd the icon the app set, or none of its own, so its class's shows.
func showRunningIcon(hwnd uintptr) {
	sendMessageW.Call(hwnd, wmSetIcon, iconBig, runningIcon.big)
	sendMessageW.Call(hwnd, wmSetIcon, iconSmall, runningIcon.small)
}

// scaledIcon returns img as an HICON of the size system metric names, at least least pixels.
func scaledIcon(img image.Image, metric uintptr, least int) uintptr {
	side, _, _ := getSystemMetrics.Call(metric)
	n := max(int(side), least)
	return iconFromPixels(iconPixels(img, n), n, n)
}

func destroyIcons(icons ...uintptr) {
	for _, icon := range icons {
		if icon != 0 {
			destroyIcon.Call(icon)
		}
	}
}

// iconPixels scales img to a side×side square of premultiplied BGRA pixels, as iconFromPixels takes them, averaging the source pixels each covers so a large icon stays smooth.
func iconPixels(img image.Image, side int) []byte {
	b := img.Bounds()
	pix := make([]byte, side*side*4)
	for y := range side {
		y0, y1 := b.Min.Y+y*b.Dy()/side, b.Min.Y+(y+1)*b.Dy()/side
		y1 = max(y1, y0+1)
		for x := range side {
			x0, x1 := b.Min.X+x*b.Dx()/side, b.Min.X+(x+1)*b.Dx()/side
			x1 = max(x1, x0+1)
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := img.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			i := (y*side + x) * 4
			pix[i] = byte(bl / n >> 8)
			pix[i+1] = byte(g / n >> 8)
			pix[i+2] = byte(r / n >> 8)
			pix[i+3] = byte(a / n >> 8)
		}
	}
	return pix
}
