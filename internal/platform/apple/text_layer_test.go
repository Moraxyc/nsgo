//go:build darwin && !ios

package apple

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestAntialiasedTextInALayer draws a text in a layer's backing store, as
// a text view's content layer does: Core Animation's context smooths
// fonts, which an antialiased text leaves out, so it inks less.
func TestAntialiasedTextInALayer(t *testing.T) {
	const text = "Hamburgefonstiv"
	base := driver.TextStyle{Font: driver.Font{Size: 20, Weight: driver.FontWeightNormal}, Color: 0x000000ff, Align: driver.TextAlignStart}
	layerInk := func(draw func(ctx uintptr)) int {
		const w, h = 300, 40
		ctx, img := bitmap(w, h)
		defer Release(ctx)
		if layerDrawer == 0 {
			layerDrawer = objc.ID(RegisterClass("NsgoTestDrawer", objc.GetClass("NSObject"), nil, []objc.MethodDef{{
				Cmd: sel("drawLayer:inContext:"),
				Fn:  func(_ objc.ID, _ objc.SEL, _ objc.ID, ctx uintptr) { layerDraw(ctx) },
			}})).Send(selNew)
		}
		layer := objc.ID(objc.GetClass("CALayer")).Send(selNew)
		defer layer.Send(selRelease)
		layer.Send(sel("setBounds:"), Rect(0, 0, w, h))
		layer.Send(sel("setContentsScale:"), 2.0)
		layer.Send(sel("setDelegate:"), layerDrawer)
		layerDraw = draw
		layer.Send(sel("display"))
		layer.Send(sel("renderInContext:"), ctx)
		n := 0
		for i := 0; i < len(img.Pix); i += 4 {
			n += 255 - int(img.Pix[i])
		}
		return n
	}
	systemInk := func(plain bool) int {
		return layerInk(func(lctx uintptr) {
			str := attributed(&driver.AttributedText{Text: text, Style: base}, text, nil, nil)
			defer Release(str)
			line := ctLineCreateWithAttrString(str)
			defer Release(line)
			if plain {
				cgContextSetShouldSmoothFonts(lctx, false)
			}
			cgContextSetTextPosition(lctx, 0, 24)
			ctLineDraw(line, lctx)
		})
	}
	if smoothed, plain := systemInk(false), systemInk(true); plain >= smoothed {
		t.Skipf("the system does not smooth text in a layer context: plain inks %d, smoothed inks %d", plain, smoothed)
	}
	ink := func(plain bool) int {
		st := base
		st.Antialiased = plain
		const w, h = 300, 40
		p := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: st})
		defer p.Release()
		l := p.Layout(driver.Size{Width: w, Height: h}).(*Layout)
		return layerInk(func(lctx uintptr) { l.Draw(lctx, h, Rect(0, 0, w, h), true) })
	}
	if smoothed, plain := ink(false), ink(true); plain >= smoothed {
		t.Fatalf("antialiased text inks %d, want less than the smoothed %d", plain, smoothed)
	}
}
