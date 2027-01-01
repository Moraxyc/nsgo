//go:build darwin && !ios

package macos

import (
	"image"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestInputsFollowFontSmoothing composites text inputs of every kind, at rest and focused, with a text and with their placeholder. One in FontSmoothingAntialiased draws lighter glyphs than one without it, as a text does, and one switched while it shows draws as if it had started so (#5139).
func TestInputsFollowFontSmoothing(t *testing.T) {
	const words = "Hamburgefonstiv"
	const width, height = 300, 40
	// shots are the pictures of what node makes, drawn plain or not from the start, and after a switch to the other and back.
	shots := func(t *testing.T, focus, plain bool, node func(style func() core.Style) core.Node) (first, other, back image.Image) {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(200, 400, width, height), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()
		var scope *core.Scope
		var antialiased *core.Signal[bool]
		ev := NewView(func(cx *core.Scope) core.Node {
			scope, antialiased = cx, core.NewSignal(cx, plain)
			return core.View{Style: core.Style{Width: core.Pt(width), Height: core.Pt(height), Background: core.RGB(0xffffff)}, Children: []core.Node{
				node(func() core.Style {
					s := core.Style{Width: core.Pt(width), Height: core.Pt(height), FontSize: 20, Color: core.RGB(0), FontSmoothing: core.FontSmoothingAuto}
					if antialiased.Get() {
						s.FontSmoothing = core.FontSmoothingAntialiased
					}
					return s
				}),
			}}
		}, Options{Width: width, Height: height})
		defer ev.Close()
		window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
		window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
		pump := func(cond func() bool) bool {
			app, mode := nsApp(), apple.NSString("kCFRunLoopDefaultMode")
			for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
				if cond() {
					return true
				}
				until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
				if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
					app.Send(sel("sendEvent:"), e)
				}
			}
			return cond()
		}
		var in *input
		if !pump(func() bool {
			shown := false
			for _, v := range ev.s.views {
				if v != nil && v.framed && v.id != ev.s.root {
					shown = true
					if v.input != nil {
						in = v.input
					}
				}
			}
			return shown
		}) {
			t.Fatal("the view did not mount")
		}
		if focus {
			in.focus()
			if !pump(in.stillEditing) {
				t.Fatal("the input did not take the focus")
			}
			e := in.editor()
			e.Send(sel("setInsertionPointColor:"), objc.ID(apple.Class("NSColor")).Send(sel("clearColor")))
			caretToEnd(e)
		}
		shot := func() image.Image {
			var last image.Image
			var since time.Time
			black := false
			// The picture once it stayed the same for a while.
			pump(func() bool {
				img := captureView(ev.s.native)
				if img == nil {
					return false
				}
				// The window server once gave a black picture of this white window.
				if black = ink(img) == 255*img.Bounds().Dx()*img.Bounds().Dy(); black {
					return false
				}
				if last == nil || !samePixels(img, last) {
					last, since = img, time.Now()
				}
				return time.Since(since) > 400*time.Millisecond
			})
			if black {
				t.Fatal("the window stays black")
			}
			if last == nil {
				t.Skip("the window server gives no picture of the window")
			}
			return last
		}
		first = shot()
		scope.Post(func() { antialiased.Set(!plain) })
		pump(func() bool { return !samePixels(captureView(ev.s.native), first) })
		other = shot()
		scope.Post(func() { antialiased.Set(plain) })
		pump(func() bool { return !samePixels(captureView(ev.s.native), other) })
		return first, other, shot()
	}
	check := func(t *testing.T, focus bool, node func(style func() core.Style) core.Node) {
		smoothed, toPlain, backSmoothed := shots(t, focus, false, node)
		plain, toSmoothed, backPlain := shots(t, focus, true, node)
		if ink(plain) == 0 || ink(plain) >= ink(smoothed) {
			t.Errorf("antialiased glyphs ink %d, want less than the smoothed %d", ink(plain), ink(smoothed))
		}
		for _, c := range []struct {
			name      string
			got, want image.Image
		}{{"switched to antialiased", toPlain, plain}, {"switched to smoothed", toSmoothed, smoothed},
			{"switched back to smoothed", backSmoothed, smoothed}, {"switched back to antialiased", backPlain, plain}} {
			// A placeholder's half-transparent color rounds by a level when it draws again, in either style.
			if !nearPixels(c.got, c.want, 1) {
				t.Errorf("%s: inks %d, want %d as from the start", c.name, ink(c.got), ink(c.want))
			}
		}
	}

	text := func(style func() core.Style) core.Node { return core.Text{Content: words, StyleFunc: style} }
	onMain(func() {
		if a, b, _ := shots(t, false, false, text); ink(b) >= ink(a) {
			t.Skipf("the system smooths no fonts here: a text inks %d either way", ink(a))
		}
	})
	for _, kind := range []struct {
		name string
		in   core.Input
	}{{"single line", core.Input{}}, {"masked", core.Input{Masked: true}}, {"multiline", core.Input{Multiline: true}}} {
		for _, content := range []string{"text", "placeholder"} {
			for _, state := range []string{"at rest", "focused"} {
				t.Run(kind.name+"/"+content+"/"+state, func(t *testing.T) {
					onMain(func() {
						check(t, state == "focused", func(style func() core.Style) core.Node {
							in := kind.in
							in.StyleFunc = style
							if content == "text" {
								in.DefaultValue = words
							} else {
								in.Placeholder = words
							}
							return in
						})
					})
				})
			}
		}
	}
}

// ink is how much darker than white img is.
func ink(img image.Image) int {
	n := 0
	if img == nil {
		return n
	}
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			_, g, _, _ := img.At(x, y).RGBA()
			n += 255 - int(g>>8)
		}
	}
	return n
}

func samePixels(a, b image.Image) bool { return nearPixels(a, b, 0) }

// nearPixels reports whether no channel of a and b differs by more than levels of 255.
func nearPixels(a, b image.Image, levels int) bool {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return false
	}
	near := func(x, y uint32) bool { return max(x>>8, y>>8)-min(x>>8, y>>8) <= uint32(levels) }
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			ar, ag, ab, _ := a.At(x, y).RGBA()
			br, bg, bb, _ := b.At(x, y).RGBA()
			if !near(ar, br) || !near(ag, bg) || !near(ab, bb) {
				return false
			}
		}
	}
	return true
}
