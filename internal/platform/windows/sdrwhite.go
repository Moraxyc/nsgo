//go:build windows

package windows

import (
	"maps"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Windows tells a Win32 window of a display that came, went or switched HDR (WM_DISPLAYCHANGE), and a window knows when it moves to another, but no message follows the SDR content brightness slider: only DisplayInformation's AdvancedColorInfoChanged does, which needs Windows 11 or the Windows App SDK and a DispatcherQueue. So a window reads the level again every second, and only while it shows a view in extended linear sRGB, whose scale hangs on it.
const (
	sdrWhiteTimer  = 12
	sdrWhiteMillis = 1000
)

// scRGBWhiteNits is the luminance of 1.0 in DXGI_COLOR_SPACE_RGB_FULL_G10_NONE_P709 on a display in HDR mode, and the SDR white level displays() reports when Windows does not tell it.
const scRGBWhiteNits = 80

var (
	// queryDisplayColor reads the displays' HDR state and SDR white level, nil when Windows does not tell them; tests replace it.
	queryDisplayColor = func() map[string]displayHDRInfo {
		out := map[string]displayHDRInfo{}
		if !queryDisplayConfigHDR(out) {
			return nil
		}
		return out
	}
	// displayColorSeen is what the last check read, on the main thread; nil while no window watches.
	displayColorSeen map[string]displayHDRInfo
	// displayColorReading is whether a check's query runs, so that slow ones do not pile up.
	displayColorReading atomic.Bool
)

// sdrWhiteScale returns the value SDR white has in an scRGB swapchain on the display of id. In HDR mode DWM takes scRGB as luminance, 80 nits a unit; on any other display 1.0 is the display's own white, whatever level Windows reports for it. Unknown displays and levels give 1.
func sdrWhiteScale(displays []driver.DisplayInfo, id string) float32 {
	for _, d := range displays {
		if d.ID == id && d.HDR && d.SDRWhiteLevel > 0 {
			return d.SDRWhiteLevel / scRGBWhiteNits
		}
	}
	return 1
}

// sdrWhiteScale returns the scale of the display w is on, from the last check if one knows that display, as w.env may not have followed the slider.
func (w *window) sdrWhiteScale() float32 {
	if d, ok := displayColorSeen[w.env.DisplayID]; ok {
		return sdrWhiteScale([]driver.DisplayInfo{{HDR: d.hdr, SDRWhiteLevel: d.sdrWhiteLevel}}, "")
	}
	return sdrWhiteScale(w.env.Displays, w.env.DisplayID)
}

// updateSDRWhite gives w's GPU views the SDR white scale of the display w is on.
func (w *window) updateSDRWhite() {
	scale := w.sdrWhiteScale()
	for _, v := range w.gpuViews {
		if v != nil && !v.deleted && v.gpuView != nil && v.gpuView.wgl == nil && v.gpuView.ctrl != nil {
			v.gpuView.ctrl.SetSDRWhiteScale(scale)
		}
	}
}

// watchSDRWhite runs sdrWhiteTimer while w has a view whose swapchain is in extended linear sRGB, and checks at once as it starts, as the level may have changed since w.env was read.
func (w *window) watchSDRWhite() {
	need := false
	for _, v := range w.gpuViews {
		if v != nil && !v.deleted && v.gpuView != nil && v.gpuView.ctrl != nil && v.gpuView.ctrl.swapColorSpace() == driver.GPUColorSpaceExtendedLinearSRGB {
			need = true
			break
		}
	}
	if need == w.watchingSDRWhite || w.hwnd == 0 {
		return
	}
	w.watchingSDRWhite = need
	if need {
		setTimerFn(w.hwnd, sdrWhiteTimer, sdrWhiteMillis)
		w.post(w.checkSDRWhite)
		return
	}
	killTimerFn(w.hwnd, sdrWhiteTimer)
	for _, other := range windows {
		if other.watchingSDRWhite {
			return
		}
	}
	displayColorSeen = nil
}

// checkSDRWhite reads the displays' HDR states and SDR white levels on a goroutine, as the query can take many milliseconds, and comes back to the main thread only when one is not what the last check read. A failed read, as while the displays change, leaves the scale be.
func (w *window) checkSDRWhite() {
	if !w.watchingSDRWhite || w.minimized() {
		return
	}
	w.updateSDRWhite() // w may have moved to another display since
	if !displayColorReading.CompareAndSwap(false, true) {
		return
	}
	seen := displayColorSeen
	go func() {
		defer displayColorReading.Store(false)
		if now := queryDisplayColor(); now != nil && (seen == nil || !maps.Equal(now, seen)) {
			w.post(func() { w.displayColorChanged(now) })
		}
	}()
}

// displayColorChanged gives every window's views the scale of now, and has the windows read their environment again, as WM_DISPLAYCHANGE does. The scale comes from now rather than through the environment, so nothing that keeps an environment back holds it up.
func (w *window) displayColorChanged(now map[string]displayHDRInfo) {
	if !w.watchingSDRWhite {
		return
	}
	displayColorSeen = now
	w.updateSDRWhite()
	for _, other := range windows {
		if other.engine != nil {
			other.updateEnvironment()
			other.updateSDRWhite()
		}
	}
}
