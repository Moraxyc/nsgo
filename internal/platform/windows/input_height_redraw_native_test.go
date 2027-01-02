//go:build windows

package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// TestInputHeightAsksForNoRedraw checks that reading how tall a multiline input's text is does not have the view drawn again: drawing reads it, so a window showing one would never stop painting.
func TestInputHeightAsksForNoRedraw(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	hwnd := startApp(t, "nsgo-height-redraw", func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{core.Input{Multiline: true, AutoFocus: true, DefaultValue: "one\ntwo\nthree", Style: core.Style{Width: core.Pt(120)}}}}
	}, 200, 120)
	windows[hwnd].engine.Sync()
	onMain(t, hwnd, func(w *window) {
		w.applyBatches()
		var in *textInput
		for _, v := range w.views {
			if v != nil && v.field != nil {
				in = v.field
			}
		}
		if in == nil || in.ensureRichEdit() == nil {
			t.Error("the input has no RichEdit")
			return
		}
		redraws := 0
		old := invalidateRectFn
		invalidateRectFn = func(uintptr) { redraws++ }
		defer func() { invalidateRectFn = old }()
		in.re.vScrollMetrics()
		if redraws != 0 {
			t.Errorf("reading the height had the window drawn again %d times", redraws)
		}
	})
}
