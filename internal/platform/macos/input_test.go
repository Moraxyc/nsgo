//go:build darwin && !ios

package macos

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestInputLayoutAfterUnmount lays out an input's native view, single-line and multiline, after the backend has removed it, as AppKit can for a view an outgoing transition still holds.
func TestInputLayoutAfterUnmount(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		for _, multiline := range []bool{false, true} {
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.configure(&driver.InputConfig{Multiline: multiline, Content: driver.Bounds{Size: driver.Size{Width: 200, Height: 60}}})
			native := v.native.Send(sel("retain"))
			s.delete(v, false)
			if views[native] != nil {
				t.Error("the removed input is still registered")
			}
			native.Send(sel("layout"))
			native.Send(selRelease)
		}
	})
}

// TestMultilineEditorScrollsUnderPadding checks that a multiline input's
// scroll view fills the padding box and its text keeps the padding, uneven
// sides included (#701).
func TestMultilineEditorScrollsUnderPadding(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 200))
		pad := driver.Edges{Top: 18, Right: 20, Bottom: 20, Left: 12}
		v.configure(&driver.InputConfig{Multiline: true, Padding: pad,
			Content: driver.Bounds{Origin: driver.Point{X: 13, Y: 19}, Size: driver.Size{Width: 266, Height: 160}}})
		v.native.Send(sel("layout"))
		in := v.input
		if got, want := objc.Send[apple.CGRect](in.host, sel("frame")), apple.Rect(1, 1, 298, 198); got != want {
			t.Errorf("scroll view at %v, want the padding box %v", got, want)
		}
		if got := objc.Send[apple.CGPoint](in.field, sel("textContainerOrigin")); got != (apple.CGPoint{X: 12, Y: 18}) {
			t.Errorf("text starts at %v, want after the top and left padding", got)
		}
		in.host.Send(sel("tile"))
		visible := objc.Send[apple.CGSize](in.host, sel("contentSize")).Width
		wraps := objc.Send[apple.CGSize](in.field.Send(sel("textContainer")), sel("size")).Width
		if wraps != visible-32 {
			t.Errorf("text wraps at %v pt in a %v pt viewport, want the left and right padding off", wraps, visible)
		}
		s.delete(v, false)
	})
}

// TestMultilineEditorWrapsInItsViewport checks a multiline input's text
// view, its container and the text it lays out against the width the
// scroll view shows, as the input narrows and widens, with overlay and
// legacy scrollers (#42).
func TestMultilineEditorWrapsInItsViewport(t *testing.T) {
	onMain(func() { multilineEditorWraps(t) })
}

func multilineEditorWraps(t *testing.T) {
	loadAppKit()
	text := strings.Repeat("多行输入在可见区域内换行。", 20) + " https://example.com/" + strings.Repeat("a", 300)
	for _, style := range []int{1, 0} { // overlay, legacy
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 500, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		scroll, tv := newMultilineEditor()
		window.Send(sel("contentView")).Send(selAddSubview, scroll)
		scroll.Send(sel("setScrollerStyle:"), style)
		tv.Send(sel("setString:"), apple.NSString(text))
		container := tv.Send(sel("textContainer"))
		layout := tv.Send(sel("layoutManager"))
		for _, width := range []float64{320, 185, 445, 60} {
			scroll.Send(sel("setFrame:"), apple.Rect(0, 0, width, 90))
			scroll.Send(sel("tile"))
			layout.Send(sel("ensureLayoutForTextContainer:"), container)
			visible := objc.Send[apple.CGSize](scroll, sel("contentSize")).Width
			editor := objc.Send[apple.CGRect](tv, sel("frame")).Size.Width
			wraps := objc.Send[apple.CGSize](container, sel("size")).Width
			used := objc.Send[apple.CGRect](layout, sel("usedRectForTextContainer:"), container)
			if editor != visible || wraps != visible || used.Origin.X+used.Size.Width > visible {
				t.Errorf("scroller style %d, %v pt wide: shows %v pt, editor %v pt, container %v pt, text to %v pt",
					style, width, visible, editor, wraps, used.Origin.X+used.Size.Width)
			}
		}
		scroll.Send(selRelease)
		window.Send(selRelease)
	}
}

// TestMultilineInputTakesTheLineHeight checks that a multiline input draws its lines at the style's line height, their baselines where a core.Text with the same style puts them, for a value set before and after the style and for its placeholder; that what is typed next takes it; and that dropping the line height keeps the alignment (#310).
func TestMultilineInputTakesTheLineHeight(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		defer s.delete(v, false)
		v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 200))
		in := v.input
		const text = "HHHH\nHHHH\nHHHH"
		paragraph := textAttrs().paragraph
		lineHeights := func(id objc.ID) (lo, hi float64, align int) {
			if id == 0 {
				return 0, 0, -1
			}
			spacing := objc.Send[float64](id, sel("lineSpacing"))
			return objc.Send[float64](id, sel("minimumLineHeight")) + spacing,
				objc.Send[float64](id, sel("maximumLineHeight")) + spacing, objc.Send[int](id, sel("alignment"))
		}
		at := func(i int) objc.ID {
			return in.field.Send(selTextStorage).Send(sel("attribute:atIndex:effectiveRange:"), paragraph, uint(i), uintptr(0))
		}
		for _, lineHeight := range []driver.Points{25.5, 40, 15} {
			style := driver.TextStyle{Font: driver.Font{Size: 16, Weight: 400}, Color: driver.RGB(0), LineHeight: lineHeight, Align: driver.TextAlignCenter}
			config := driver.InputConfig{Multiline: true, Style: style, Placeholder: "HHHH", PlaceholderColor: driver.RGB(0),
				Content: driver.Bounds{Size: driver.Size{Width: 300, Height: 200}}}
			// Where core.Text puts the baselines of the same lines, from its top.
			p := apple.TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: style})
			l := p.Layout(p.Measure(300)).(*apple.Layout)
			var want []float64
			for _, line := range l.TextLines() {
				b := line.Bounds
				want = append(want, float64(b.Origin.Y+line.Ascender+(b.Size.Height-line.Ascender-line.Descender)/2))
			}
			l.Release()
			p.Release()
			check := func(when string, lines int) {
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				got := baselines(v.native, 300, 200)
				if len(got) != lines {
					t.Errorf("%v pt lines, %s: baselines %v, want %d lines", lineHeight, when, got, lines)
					return
				}
				for k, b := range got {
					if math.Abs(b-want[k]) > 1 {
						t.Errorf("%v pt lines, %s: baselines %v, want core.Text's %v", lineHeight, when, got, want[:lines])
						break
					}
				}
			}
			in.replaceText(text)
			v.configure(&config)
			check("styled after the value", 3)
			in.replaceText("")
			check("the placeholder", 1)
			in.replaceText(text)
			check("value set after the style", 3)
			for _, i := range []int{0, 5, 10} {
				if lo, hi, align := lineHeights(at(i)); lo != float64(lineHeight) || hi != float64(lineHeight) || align != nsAlignCenter {
					t.Errorf("character %d's lines are %v to %v pt, aligned %d; want %v and %d", i, lo, hi, align, lineHeight, nsAlignCenter)
				}
			}
			if lo, hi, _ := lineHeights(in.field.Send(sel("typingAttributes")).Send(sel("objectForKey:"), paragraph)); lo != float64(lineHeight) || hi != float64(lineHeight) {
				t.Errorf("typed text gets lines %v to %v pt, want %v", lo, hi, lineHeight)
			}
			config.Style.LineHeight = 0
			v.configure(&config)
			if lo, _, align := lineHeights(at(0)); lo != 0 || align != nsAlignCenter {
				t.Errorf("without a line height the text's lines are at least %v pt, aligned %d; want 0 and centered", lo, align)
			}
			if in.lift != 0 {
				t.Errorf("without a line height the lines are lifted %v pt", in.lift)
			}
		}
	})
}

var multilineGeometryWindow = sync.OnceValue(func() objc.Class {
	return register("NsgoMultilineGeometryWindow", apple.Class("NSWindow"), nil, []objc.MethodDef{
		{Cmd: sel("isKeyWindow"), Fn: func(objc.ID, objc.SEL) bool { return true }},
	})
})

// TestMultilineInputPlaceholderFitsTheBoxLines checks that a multiline input's placeholder wraps over only the lines that fit in its content box and ends the last in an ellipsis, rather than spilling a partial line past the box's whole lines (#6094).
func TestMultilineInputPlaceholderFitsTheBoxLines(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		defer s.delete(v, false)
		const lineHeight = 25
		style := driver.TextStyle{Font: driver.Font{Size: 16, Weight: 400}, Color: driver.RGB(0), LineHeight: lineHeight}
		long := strings.Repeat("placeholder text wraps over many lines ", 4)
		for _, tc := range []struct {
			name   string
			height float64
			lines  int
		}{
			{"two whole lines and part of a third", 60, 2},
			{"less than one line", 20, 1},
			{"taller box", 110, 4},
		} {
			t.Run(tc.name, func(t *testing.T) {
				v.native.Send(selSetFrame, apple.Rect(0, 0, 140, tc.height))
				cfg := driver.InputConfig{Multiline: true, Style: style, Placeholder: long,
					PlaceholderColor: driver.RGB(0),
					Content:          driver.Bounds{Size: driver.Size{Width: 140, Height: driver.Points(tc.height)}}}
				v.configure(&cfg)
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				if got := objc.Send[int](v.input.label.Send(sel("textContainer")), sel("maximumNumberOfLines")); got != tc.lines {
					t.Fatalf("maximumNumberOfLines = %d, want %d", got, tc.lines)
				}
				// The placeholder draws no ink past the last whole line, where a partial line would peek into the box's remainder.
				if inkBelow(v.native, 140, tc.height, float64(tc.lines*lineHeight)) {
					t.Errorf("placeholder ink below y=%d, want none", tc.lines*lineHeight)
				}
				if got := baselines(v.native, 140, tc.height); len(got) != tc.lines {
					t.Errorf("placeholder baselines = %v, want %d lines", got, tc.lines)
				}
				// The last line ends in an ellipsis, which reaches further right than its words alone.
				if lines := inkLines(v.native, 140, tc.height); len(lines) == tc.lines {
					v.configure(&driver.InputConfig{Multiline: true, Style: style, Placeholder: long, PlaceholderColor: driver.RGB(0),
						Content: driver.Bounds{Size: driver.Size{Width: 140, Height: lineHeight * driver.Points(tc.lines+1)}}})
					v.native.Send(selSetFrame, apple.Rect(0, 0, 140, float64(lineHeight*(tc.lines+1))))
					v.native.Send(sel("layoutSubtreeIfNeeded"))
					whole := inkLines(v.native, 140, float64(lineHeight*(tc.lines+1)))
					if len(whole) != tc.lines+1 || whole[tc.lines-1].Size.Width == lines[tc.lines-1].Size.Width {
						t.Errorf("last line drawn at %v, and at %v with a line below it; want an ellipsis", lines, whole)
					}
				}
			})
		}
	})
}

func TestMultilineInputEditingGeometryFitsTheFont(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(multilineGeometryWindow()).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 300, 120), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		defer s.delete(v, false)
		v.configure(&driver.InputConfig{Multiline: true})
		editor := v.input.field
		manager := sel("textLayoutManager")
		if !objc.Send[bool](editor, sel("respondsToSelector:"), manager) || editor.Send(manager) == 0 {
			t.Skip("requires a TextKit 2 editor")
		}
		window.Send(sel("contentView")).Send(selAddSubview, v.native)
		v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 120))
		indicator := apple.Class("NSTextInsertionIndicator") // macOS 14
		for _, height := range []driver.Points{0, 22, 40} {
			v.configure(&driver.InputConfig{
				Multiline: true,
				Style:     driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, LineHeight: height, Color: driver.RGB(0)},
				Padding:   driver.Edges{Top: 8},
				Content:   driver.Bounds{Origin: driver.Point{Y: 8}, Size: driver.Size{Width: 300, Height: 112}},
			})
			v.input.replaceText("HHHH\nHHHH\nHHHH")
			window.Send(sel("makeFirstResponder:"), editor)
			font := editor.Send(sel("font"))
			want := objc.Send[float64](font, sel("ascender")) - objc.Send[float64](font, sel("descender"))
			check := func(kind string, i uint, got float64) {
				t.Helper()
				if math.Abs(got-want) > 1 {
					t.Errorf("%v pt lines at character %d: %s is %.2f pt tall, want the font's %.2f pt", height, i, kind, got, want)
				}
			}
			for _, i := range []uint{1, 6, 11} {
				editor.Send(selSetSelRange, apple.NSRange{Location: i})
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				ime := objc.Send[apple.CGRect](editor, sel("firstRectForCharacterRange:actualRange:"), apple.NSRange{Location: i, Length: 1}, uintptr(0))
				check("candidate anchor", i, ime.Size.Height)
				if indicator == 0 {
					continue
				}
				found := false
				for _, sub := range apple.Subviews(editor) {
					if objc.Send[bool](sub, sel("isKindOfClass:"), indicator) {
						check("insertion indicator", i, objc.Send[apple.CGRect](sub, sel("frame")).Size.Height)
						found = true
						break
					}
				}
				if !found {
					t.Errorf("no insertion indicator at character %d", i)
				}
			}
		}
	})
}

// TestMultilineInputStaysOnTextKit2 checks that measuring, scrolling and placing an input method's window over a multiline input leave its text view on TextKit 2: asking it for its layoutManager would turn it to TextKit 1 under setLineStyle's TextKit 2 line style, which grows its caret to the line box and moves where a press below the text lands.
func TestMultilineInputStaysOnTextKit2(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(multilineGeometryWindow()).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 300, 60), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		defer s.delete(v, false)
		config := driver.InputConfig{
			Multiline: true,
			Style:     driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, LineHeight: 22, Color: driver.RGB(0)},
			Padding:   driver.Edges{Top: 5, Right: 10, Bottom: 5, Left: 10},
			Content:   driver.Bounds{Origin: driver.Point{X: 10, Y: 5}, Size: driver.Size{Width: 280, Height: 44}},
		}
		v.configure(&config)
		editor := v.input.field
		if textKit2(editor) == 0 {
			t.Skip("requires a TextKit 2 editor")
		}
		window.Send(sel("contentView")).Send(selAddSubview, v.native)
		v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 54))
		v.input.replaceText("HHHH\n")
		window.Send(sel("makeFirstResponder:"), editor)
		v.input.reportScroll(true)
		v.scrollInputTo(driver.Point{}, false)
		fallbackCaretScreenRect(editor, v.input, window)
		v.configure(&config)
		if textKit2(editor) == 0 {
			t.Fatal("the editor turned to TextKit 1")
		}
		editor.Send(selSetSelRange, apple.NSRange{Location: 0})
		v.native.Send(sel("layoutSubtreeIfNeeded"))
		font := editor.Send(sel("font"))
		natural := objc.Send[float64](font, sel("ascender")) - objc.Send[float64](font, sel("descender"))
		for _, sub := range apple.Subviews(editor) {
			if objc.Send[bool](sub, sel("isKindOfClass:"), apple.Class("NSTextInsertionIndicator")) {
				if h := objc.Send[apple.CGRect](sub, sel("frame")).Size.Height; math.Abs(h-natural) > 1 {
					t.Errorf("the caret is %.2f pt tall, want the font's %.2f pt", h, natural)
				}
			}
		}
	})
}

// TestInputKeepsItsBaselineOnFocus checks that a single-line input's text, placeholder and masked text stay on one baseline as the field takes the focus, is typed in and loses it, with and without a line height, for fonts with and without leading: a field editor that counts Hiragino Sans's leading, half its size, raises the line the field's cell draws without it. Boxes of both heights put the centered line between two pixels, one on a 1x display and one on a 2x one, where AppKit moves the editor of any field but the first the process edits, so another field is edited before each.
func TestInputKeepsItsBaselineOnFocus(t *testing.T) {
	for _, family := range []string{"", "Hiragino Sans", "PingFang SC"} {
		for _, box := range []struct {
			name       string
			less       float64 // device pixels the box is lower than 40 points
			lineHeight driver.Points
		}{{"40", 0, 0}, {"40", 0, 28}, {"40-1px", 1, 0}, {"40-1px", 1, 28}} {
			for _, tc := range []struct {
				name              string
				text, placeholder string
				masked            bool
			}{
				{name: "text", text: "HHHH"},
				{name: "placeholder", placeholder: "HHHH"},
				{name: "masked", text: "HHHH", masked: true},
			} {
				t.Run(fmt.Sprintf("%s/%s/%v/%s", cmp.Or(family, "system"), box.name, box.lineHeight, tc.name), func(t *testing.T) {
					onMain(func() {
						loadAppKit()
						window, before, done := baselineField(driver.TextStyle{Font: driver.Font{Family: "Hiragino Sans", Size: 14, Weight: 400}, Color: driver.RGB(0)}, 40, false, "HHHH", "")
						before.input.focus()
						pixel := 1 / objc.Send[float64](window, sel("backingScaleFactor"))
						done()
						const w = 300
						// The core gives a view whole device pixels, so one pixel less puts the middle of the box between two at any scale.
						h := 40 - box.less*pixel
						window, v, done := baselineField(driver.TextStyle{Font: driver.Font{Family: family, Size: 14, Weight: 400}, LineHeight: box.lineHeight, Color: driver.RGB(0)}, h, tc.masked, tc.text, tc.placeholder)
						defer done()
						baseline := func(when string) float64 {
							t.Helper()
							v.native.Send(sel("layoutSubtreeIfNeeded"))
							got := baselines(v.native, w, h)
							if len(got) != 1 {
								t.Fatalf("%s: baselines %v, want one line", when, got)
							}
							return got[0]
						}
						want := baseline("at rest")
						check := func(when string) {
							t.Helper()
							// The cell's line and the editor's may round to pixels apart.
							if got := baseline(when); math.Abs(got-want) > pixel {
								t.Errorf("%s the baseline is at %v pt, want %v as at rest", when, got, want)
							}
						}
						v.input.focus()
						editor := v.input.editor()
						if editor == 0 {
							t.Fatal("the field has no editor while focused")
						}
						check("focused")
						if tc.text != "" {
							editor.Send(sel("insertText:"), apple.NSString("HH"))
							check("typed in")
						}
						if !objc.Send[bool](window, selMakeFirstResponer, objc.ID(0)) || v.input.editor() != 0 {
							t.Fatal("the field did not end editing")
						}
						check("after the focus")
					})
				})
			}
		}
	}
}

// baselineField puts a focusable single-line input of a 300 by h box, with text or a placeholder in style, in a window of its own, which done ends.
func baselineField(style driver.TextStyle, h float64, masked bool, text, placeholder string) (window objc.ID, v *view, done func()) {
	const w = 300
	window = objc.ID(multilineGeometryWindow()).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(0, 0, w, h), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
	v = s.create(driver.KindInput, 1)
	s.views[v.id] = v
	v.input.fs.Dispatch = func(driver.Event) {}
	window.Send(sel("contentView")).Send(selAddSubview, v.native)
	v.native.Send(selSetFrame, apple.Rect(0, 0, w, h))
	v.configure(&driver.InputConfig{
		Style: style, Masked: masked,
		Placeholder: placeholder, PlaceholderColor: driver.RGB(0),
		HideCaret: true, // the caret is ink too
		Content:   driver.Bounds{Size: driver.Size{Width: w, Height: driver.Points(h)}},
	})
	v.input.replaceText(text)
	return window, v, func() {
		s.delete(v, false)
		window.Send(selRelease)
	}
}

// baselines returns the baselines of the lines of dark ink v draws in a w by h box, from its top: the bottom of each band of rows with ink, which is where capitals stand.
func baselines(v objc.ID, w, h float64) []float64 {
	rep := v.Send(sel("bitmapImageRepForCachingDisplayInRect:"), apple.Rect(0, 0, w, h))
	v.Send(sel("cacheDisplayInRect:toBitmapImageRep:"), apple.Rect(0, 0, w, h), rep)
	pw, ph := objc.Send[int](rep, sel("pixelsWide")), objc.Send[int](rep, sel("pixelsHigh"))
	bpr, spp := objc.Send[int](rep, sel("bytesPerRow")), objc.Send[int](rep, sel("samplesPerPixel"))
	data := unsafe.Slice(objc.Send[*byte](rep, sel("bitmapData")), bpr*ph)
	inked := func(y int) bool {
		for x := range pw {
			if p := data[y*bpr+x*spp:]; p[3] > 128 && p[0] < 100 {
				return true
			}
		}
		return false
	}
	var out []float64
	for y := range ph {
		if inked(y) && (y+1 == ph || !inked(y+1)) {
			out = append(out, float64(y+1)*h/float64(ph))
		}
	}
	return out
}

// inkBelow reports whether v draws any dark ink below y in a w by h box, where baselines finds the bottom of each band of ink.
func inkBelow(v objc.ID, w, h, y float64) bool {
	rep := v.Send(sel("bitmapImageRepForCachingDisplayInRect:"), apple.Rect(0, 0, w, h))
	v.Send(sel("cacheDisplayInRect:toBitmapImageRep:"), apple.Rect(0, 0, w, h), rep)
	pw, ph := objc.Send[int](rep, sel("pixelsWide")), objc.Send[int](rep, sel("pixelsHigh"))
	bpr, spp := objc.Send[int](rep, sel("bytesPerRow")), objc.Send[int](rep, sel("samplesPerPixel"))
	data := unsafe.Slice(objc.Send[*byte](rep, sel("bitmapData")), bpr*ph)
	for row := int(y * float64(ph) / h); row < ph; row++ {
		for x := range pw {
			if p := data[row*bpr+x*spp:]; p[3] > 128 && p[0] < 100 {
				return true
			}
		}
	}
	return false
}

// inkLines returns the bounds of each line of dark ink v draws in a w by h box, to half a point: a band of rows with ink.
func inkLines(v objc.ID, w, h float64) []apple.CGRect {
	const scale = 2
	pw, ph := int(w*scale), int(h*scale)
	rep := objc.ID(apple.Class("NSBitmapImageRep")).Send(selAlloc).Send(
		sel("initWithBitmapDataPlanes:pixelsWide:pixelsHigh:bitsPerSample:samplesPerPixel:hasAlpha:isPlanar:colorSpaceName:bytesPerRow:bitsPerPixel:"),
		uintptr(0), pw, ph, 8, 4, true, false, apple.NSString("NSDeviceRGBColorSpace"), 0, 0)
	defer rep.Send(selRelease)
	rep.Send(sel("setSize:"), apple.CGSize{Width: w, Height: h})
	v.Send(sel("cacheDisplayInRect:toBitmapImageRep:"), apple.Rect(0, 0, w, h), rep)
	bpr := objc.Send[int](rep, sel("bytesPerRow"))
	data := unsafe.Slice(objc.Send[*byte](rep, sel("bitmapData")), bpr*ph)
	var out []apple.CGRect
	top, left, right := -1, pw, 0
	for y := range ph + 1 {
		inked := false
		for x := range pw {
			if y < ph && data[y*bpr+x*4+3] > 128 && data[y*bpr+x*4] < 100 {
				inked, left, right = true, min(left, x), max(right, x+1)
			}
		}
		if inked && top < 0 {
			top = y
		}
		if !inked && top >= 0 {
			out = append(out, apple.Rect(float64(left)/scale, float64(top)/scale, float64(right-left)/scale, float64(y-top)/scale))
			top, left, right = -1, pw, 0
		}
	}
	return out
}

// TestInputPlaceholderStandsWhereItsTextWould checks that a multiline input draws its placeholder where it draws the same words as its text, wrapped at the same places, whatever the direction, alignment, font size, line height, width and padding.
func TestInputPlaceholderStandsWhereItsTextWould(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		defer s.delete(v, false)
		const w, h = 200, 220
		v.native.Send(selSetFrame, apple.Rect(0, 0, w, h))
		padding := driver.Edges{Top: 9, Right: 21, Bottom: 5, Left: 12}
		for _, dir := range []struct {
			name, text string
			rtl        bool
		}{
			{"LTR", "HEN HH HIDE HILL HH HEM", false},
			{"RTL", "אבחה חח האת חהאת אח חהא", true},
		} {
			for _, align := range []driver.TextAlign{0, driver.TextAlignStart, driver.TextAlignCenter, driver.TextAlignEnd, driver.TextAlignJustify} {
				for _, metrics := range [][2]driver.Points{{13, 0}, {16, 0}, {15, 24}, {16, 28}, {20, 21}} {
					size, lineHeight := metrics[0], metrics[1]
					for width := driver.Points(90); width <= 130; width += 2 {
						style := driver.TextStyle{Font: driver.Font{Size: size, Weight: 400}, Color: driver.RGB(0), LineHeight: lineHeight, Align: align, RTL: dir.rtl}
						content := driver.Bounds{Origin: driver.Point{X: 12, Y: 9}, Size: driver.Size{Width: width, Height: 200}}
						draw := func(text string) []apple.CGRect {
							v.configure(&driver.InputConfig{Multiline: true, Style: style, Placeholder: dir.text, PlaceholderColor: driver.RGB(0), Padding: padding, Content: content})
							v.input.replaceText(text)
							v.native.Send(sel("setNeedsLayout:"), true)
							v.native.Send(sel("layoutSubtreeIfNeeded"))
							return inkLines(v.native, w, h)
						}
						text, placeholder := draw(dir.text), draw("")
						if len(text) < 2 || !slices.Equal(text, placeholder) {
							t.Errorf("%s, align %v, %v pt in %v pt lines, %v wide: placeholder drawn at %v, its text at %v", dir.name, align, size, lineHeight, width, placeholder, text)
						}
					}
				}
			}
		}
	})
}

// TestReadonlyInputSelects checks that an input turning read-only while it is edited stops taking edits at once, its field editor included, and that its text still selects, single-line and multiline.
func TestReadonlyInputSelects(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 100), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		for _, multiline := range []bool{false, true} {
			s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			window.Send(sel("contentView")).Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 60))
			c := driver.InputConfig{Multiline: multiline, Content: driver.Bounds{Size: driver.Size{Width: 300, Height: 60}}}
			v.configure(&c)
			v.input.focus()
			if v.input.editor() == 0 {
				t.Fatalf("multiline %v: no editor while focused", multiline)
			}
			c.Readonly = true
			v.configure(&c)
			e := v.input.editor()
			if objc.Send[bool](e, sel("isEditable")) || objc.Send[bool](v.input.field, sel("isEditable")) {
				t.Errorf("multiline %v: the input being edited still edits once read-only", multiline)
			}
			if !objc.Send[bool](e, sel("isSelectable")) || !objc.Send[bool](v.input.field, sel("isSelectable")) {
				t.Errorf("multiline %v: a read-only input's text does not select", multiline)
			}
			c.Readonly = false
			v.configure(&c)
			if e := v.input.editor(); e != 0 && !objc.Send[bool](e, sel("isEditable")) {
				t.Errorf("multiline %v: the input does not edit again once no longer read-only", multiline)
			}
			window.Send(sel("makeFirstResponder:"), objc.ID(0))
			s.delete(v, false)
		}
	})
}

// TestNoAutoCorrectKeepsWhatIsTyped has a field with NoAutoCorrect correct no spelling and replace neither quotes, dashes nor shortcuts, and one without it follow the user's settings, also in the editor the two share.
func TestNoAutoCorrectKeepsWhatIsTyped(t *testing.T) {
	onMain(func() {
		loadAppKit()
		checker := objc.ID(apple.Class("NSSpellChecker"))
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 100), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		for _, multiline := range []bool{false, true} {
			s := &surface{views: make([]*view, 3), animator: driver.NewAnimator(func(driver.Event) {})}
			plain, code := s.create(driver.KindInput, 1), s.create(driver.KindInput, 2)
			for _, v := range []*view{plain, code} {
				s.views[v.id] = v
				window.Send(sel("contentView")).Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 60))
				v.configure(&driver.InputConfig{Multiline: multiline, NoAutoCorrect: v == code, Content: driver.Bounds{Size: driver.Size{Width: 300, Height: 60}}})
			}
			check := func(v *view, when string) {
				v.input.focus()
				e := v.input.editor()
				if e == 0 {
					t.Fatalf("multiline %v, %s: no editor while focused", multiline, when)
				}
				for _, name := range substitutions {
					want := v == plain && (multiline || name == spellingCorrection || name == textReplacement) && objc.Send[bool](checker, sel("isAutomatic"+name+"Enabled"))
					if got := objc.Send[bool](e, sel("isAutomatic"+name+"Enabled")); got != want {
						t.Errorf("multiline %v, %s: %s = %v, want %v", multiline, when, name, got, want)
					}
				}
			}
			check(plain, "without NoAutoCorrect")
			check(code, "with NoAutoCorrect")
			check(plain, "without it again")
			window.Send(sel("makeFirstResponder:"), objc.ID(0))
			s.delete(plain, false)
			s.delete(code, false)
		}
	})
}

// TestReadonlySingleLineInputFocus checks that a single-line input that is
// already read-only still takes keyboard focus, including the empty 1pt-wide
// sink an editor places at its caret. Its field editor stays non-editable and
// selectable, accessibility reports AXValue as read-only, blurring reports
// EventBlur, and normal focus places the caret at the end without reporting
// a whole-text selection. A selection set before focus is kept.
func TestReadonlySingleLineInputFocus(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width float64
		text  string
	}{
		{"text", 240, "read only"},
		{"empty-sink", 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			onMain(func() {
				loadAppKit()
				window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
					apple.Rect(0, 0, 400, 120), uint(0), uint(2), false)
				window.Send(sel("setReleasedWhenClosed:"), false)
				defer window.Send(selRelease)
				// controlTextDidEndEditing: can arrive while the field editor is
				// still resigning; let the run loop deliver the deferred blur.
				pumpMain := func(done func() bool) {
					for deadline := time.Now().Add(time.Second); !done() && time.Now().Before(deadline); {
						until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
						objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(sel("runUntilDate:"), until)
					}
				}
				var events []driver.Event
				eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
					if e.Kind == driver.EventFocus || e.Kind == driver.EventBlur || e.Kind == driver.EventSelectionChange {
						events = append(events, e)
					}
				}})
				defer eng.Close()
				s := &surface{window: window, engine: eng, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
				v := s.create(driver.KindInput, 1)
				s.views[v.id] = v
				mask := driver.EventMask(1<<driver.EventFocus | 1<<driver.EventBlur | 1<<driver.EventSelectionChange)
				v.events = mask
				v.input.fs.Events = mask
				window.Send(sel("contentView")).Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(10, 10, tc.width, 30))
				cfg := driver.InputConfig{
					Readonly: true,
					Style:    driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
					Content:  driver.Bounds{Size: driver.Size{Width: driver.Points(tc.width), Height: 20}},
				}
				v.configure(&cfg)
				if tc.text != "" {
					v.input.value(tc.text, 1)
				}
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				v.input.focus()
				if !v.input.focused {
					t.Fatal("read-only single-line input did not become focused")
				}
				if len(events) == 0 || events[0].Kind != driver.EventFocus || events[0].ID != v.id {
					t.Fatalf("focus events = %+v, want EventFocus for input %d", events, v.id)
				}
				selections := func() []driver.Event {
					var out []driver.Event
					for _, ev := range events {
						if ev.Kind == driver.EventSelectionChange {
							out = append(out, ev)
						}
					}
					return out
				}
				kindSequence := func(kind driver.EventKind) []driver.Event {
					var out []driver.Event
					for _, ev := range events {
						if ev.Kind == kind {
							out = append(out, ev)
						}
					}
					return out
				}
				if got := selections(); tc.text != "" {
					end := driver.UTF16Len(tc.text)
					if len(got) != 1 || got[0].Index != end || got[0].Count != uint32(end) {
						t.Errorf("focus selection events = %+v, want only the caret at %d", got, end)
					}
				} else if len(got) != 0 {
					t.Errorf("empty input reported selection events = %+v, want none", got)
				}
				e := v.input.editor()
				if e == 0 {
					t.Fatal("read-only single-line input has no field editor while focused")
				}
				if !v.input.stillEditing() {
					t.Fatal("the read-only field editor does not hold keyboard focus")
				}
				if objc.Send[bool](e, sel("isEditable")) || objc.Send[bool](v.input.field, sel("isEditable")) {
					t.Error("the read-only field or its editor is editable")
				}
				if !objc.Send[bool](e, sel("isSelectable")) || !objc.Send[bool](v.input.field, sel("isSelectable")) {
					t.Error("the read-only field or its editor is not selectable")
				}
				cell := v.input.field.Send(sel("cell"))
				if objc.Send[bool](v.input.field, sel("accessibilityIsAttributeSettable:"), apple.NSString("AXValue")) {
					t.Error("accessibility AXValue is settable on the read-only field")
				}
				if objc.Send[bool](cell, sel("accessibilityIsAttributeSettable:"), apple.NSString("AXValue")) {
					t.Error("accessibility AXValue is settable on the read-only field cell")
				}
				if objc.Send[bool](e, sel("accessibilityIsAttributeSettable:"), apple.NSString("AXValue")) {
					t.Error("accessibility AXValue is settable on the read-only field editor")
				}
				if tc.text != "" {
					if got, want := objc.Send[apple.NSRange](e, selSelectedRange), (apple.NSRange{Location: uint(driver.UTF16Len(tc.text))}); got != want {
						t.Errorf("focused selection = %+v, want caret at end %+v", got, want)
					}
				}

				window.Send(selMakeFirstResponer, objc.ID(0))
				pumpMain(func() bool {
					return !v.input.focused && v.input.editor() == 0 && len(kindSequence(driver.EventBlur)) == 1
				})
				if v.input.focused {
					t.Error("unfocusing left the input focused")
				}
				if v.input.editor() != 0 {
					t.Error("unfocusing left the field editor attached")
				}
				if got := kindSequence(driver.EventBlur); len(got) != 1 || got[0].ID != v.id {
					t.Errorf("after unfocusing blur events = %+v, want one EventBlur for input %d", got, v.id)
				}

				if tc.text != "" {
					before := len(selections())
					v.input.setSelection(driver.TextRange{Start: 1, End: 4})
					v.input.focus()
					if !v.input.focused {
						t.Fatal("read-only input did not refocus with a pending selection")
					}
					if got, want := objc.Send[apple.NSRange](v.input.editor(), selSelectedRange), (apple.NSRange{Location: 1, Length: 3}); got != want {
						t.Errorf("pending selection = %+v, want %+v", got, want)
					}
					if got := selections(); len(got) != before {
						t.Errorf("pending selection reported events = %+v, want none", got[before:])
					}
					v.input.unfocus()
					pumpMain(func() bool {
						return !v.input.focused && v.input.editor() == 0 && len(kindSequence(driver.EventBlur)) == 2
					})
					if v.input.focused {
						t.Error("programmatic blur left the input focused")
					}
					var order []driver.EventKind
					for _, ev := range events {
						if ev.Kind != driver.EventSelectionChange {
							order = append(order, ev.Kind)
						}
					}
					want := []driver.EventKind{driver.EventFocus, driver.EventBlur, driver.EventFocus, driver.EventBlur}
					if !slices.Equal(order, want) {
						t.Errorf("focus/blur sequence = %v, want %v", order, want)
					}
				}
				s.delete(v, false)
			})
		})
	}
}

// TestReadonlySingleLineInputFocusInOverlayPanel checks that a read-only
// single-line input in an overlay's panel takes keyboard focus in that panel.
func TestReadonlySingleLineInputFocusInOverlayPanel(t *testing.T) {
	onMain(func() {
		loadAppKit()
		owner := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 120), uint(0), uint(2), false)
		owner.Send(sel("setReleasedWhenClosed:"), false)
		defer owner.Send(selRelease)
		panel := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 120), uint(0), uint(2), false)
		panel.Send(sel("setReleasedWhenClosed:"), false)
		defer panel.Send(selRelease)
		host := objc.ID(apple.Class("NSView")).Send(selAlloc).Send(sel("initWithFrame:"), apple.Rect(0, 0, 400, 120))
		panel.Send(sel("setContentView:"), host)
		host.Send(selRelease)

		var events []driver.Event
		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventFocus || e.Kind == driver.EventBlur {
				events = append(events, e)
			}
		}})
		defer eng.Close()
		s := &surface{window: owner, engine: eng, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		p := &overlayPanel{s: s, owner: owner, panel: panel, host: host}
		prevPanels := overlayPanels
		overlayPanels = append(overlayPanels, p)
		defer func() { overlayPanels = prevPanels }()

		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		v.events = driver.EventMask(1<<driver.EventFocus | 1<<driver.EventBlur)
		host.Send(selAddSubview, v.native)
		v.native.Send(selSetFrame, apple.Rect(10, 10, 240, 24))
		v.configure(&driver.InputConfig{
			Readonly: true,
			Content:  driver.Bounds{Size: driver.Size{Width: 240, Height: 24}},
		})
		v.native.Send(sel("layoutSubtreeIfNeeded"))
		v.input.focus()
		if !v.input.focused || !v.input.stillEditing() {
			t.Fatalf("read-only overlay input did not focus: focused=%v stillEditing=%v", v.input.focused, v.input.stillEditing())
		}
		if !p.focused {
			t.Error("the overlay panel did not take the keyboard focus")
		}
		if got, want := panel.Send(selFirstResponder), v.input.editor(); got == 0 || got != want {
			t.Errorf("overlay panel first responder = %#x, want field editor %#x", got, want)
		}
		v.input.unfocus()
		if v.input.focused {
			t.Error("unfocusing the read-only overlay input left it focused")
		}
		if len(events) != 2 || events[0].Kind != driver.EventFocus || events[1].Kind != driver.EventBlur {
			t.Errorf("overlay focus events = %+v, want EventFocus then EventBlur", events)
		}
		s.delete(v, false)
	})
}

// Replacing an editor after clipping was installed keeps both the editor and a multiline placeholder inside the holder.
func TestInputReplacementKeepsItsClipHolder(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		defer s.delete(v, false)
		v.native.Send(selSetFrame, apple.Rect(0, 0, 160, 80))
		v.style = &driver.ViewStyle{Clip: true, CornerRadius: 24, ShadowColor: driver.RGB(0xff0000)}
		v.styleLayer(v.style, 0)
		holder := v.content
		if holder == v.native {
			t.Fatal("decorated input has no clip holder")
		}
		for _, mode := range [][2]bool{{true, false}, {false, false}, {false, true}, {true, false}} {
			v.setEditor(mode[0], mode[1])
			if got := v.input.host.Send(sel("superview")); got != holder {
				t.Errorf("editor multiline=%v masked=%v has parent %v, want holder %v", mode[0], mode[1], got, holder)
			}
			if label := v.input.label; label != 0 && label.Send(sel("superview")) != holder {
				t.Errorf("multiline placeholder escaped its clip holder")
			}
		}
	})
}

// TestInputCommitsMarkedTextOnFocusLoss checks that marked text an input method still composes (such as a whole message under live conversion) is unmarked, kept and reported before composition end when the input loses focus, hands off the shared field editor to another field, turns read-only or disabled, or its window resigns key, without firing spurious key presses (#1562).
func TestInputCommitsMarkedTextOnFocusLoss(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(120, 140, 500, 240), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		const message = "今日はいい天気"
		markLen := uint(driver.UTF16Len(message))

		for _, multiline := range []bool{false, true} {
			for _, loss := range []string{"blur", "focus-other-input", "readonly", "disabled", "resign-key"} {
				s := &surface{window: window, views: make([]*view, 3), animator: driver.NewAnimator(func(driver.Event) {})}
				v1 := s.create(driver.KindInput, 1)
				s.views[v1.id] = v1
				v2 := s.create(driver.KindInput, 2)
				s.views[v2.id] = v2
				var evs []driver.Event
				v1.input.fs.Dispatch = func(ev driver.Event) { evs = append(evs, ev) }
				v1.input.fs.Events = driver.EventMask(^uint64(0))
				v2.input.fs.Dispatch = func(driver.Event) {}
				window.Send(sel("contentView")).Send(selAddSubview, v1.native)
				window.Send(sel("contentView")).Send(selAddSubview, v2.native)
				v1.native.Send(selSetFrame, apple.Rect(10, 10, 260, 40))
				v2.native.Send(selSetFrame, apple.Rect(10, 70, 260, 40))
				cfg := driver.InputConfig{Multiline: multiline, Content: driver.Bounds{Size: driver.Size{Width: 260, Height: 40}}}
				v1.configure(&cfg)
				v2.configure(&driver.InputConfig{Content: driver.Bounds{Size: driver.Size{Width: 260, Height: 40}}})
				v1.native.Send(sel("layoutSubtreeIfNeeded"))
				v2.native.Send(sel("layoutSubtreeIfNeeded"))
				v1.input.focus()
				e := v1.input.editor()
				if e == 0 {
					t.Fatalf("multiline=%v %s: no editor while focused", multiline, loss)
				}

				// Mark a full message with a mid-clause selection, as live conversion does.
				e.Send(sel("setMarkedText:selectedRange:replacementRange:"),
					apple.NSString(message), apple.NSRange{Location: 0, Length: 3}, apple.NSRange{Location: nsNotFound})
				if !objc.Send[bool](e, selHasMarkedText) {
					t.Fatalf("multiline=%v %s: editor has no marked text after setMarkedText", multiline, loss)
				}
				// Reset events and simulate a stale engine value so commitMarked must dispatch the final committed EventChangeText before ending composition.
				v1.input.fs.Value("きょう", v1.input.fs.Count)
				v1.input.fs.Edited("きょう")
				evs = nil

				switch loss {
				case "blur":
					window.Send(sel("makeFirstResponder:"), objc.ID(0))
				case "focus-other-input":
					v2.input.focus()
				case "readonly":
					cfg.Readonly = true
					v1.configure(&cfg)
				case "disabled":
					cfg.Disabled = true
					v1.configure(&cfg)
				case "resign-key":
					s.commitMarked()
				}

				if got := v1.input.text(); got != message {
					t.Errorf("multiline=%v %s: text = %q, want %q", multiline, loss, got, message)
				}
				if !multiline {
					if got := apple.GoString(v1.input.field.Send(selStringValue)); got != message {
						t.Errorf("multiline=%v %s: field stringValue = %q, want %q", multiline, loss, got, message)
					}
				}
				if cur := v1.input.editor(); cur != 0 && objc.Send[bool](cur, selHasMarkedText) {
					t.Errorf("multiline=%v %s: marked text was not cleared", multiline, loss)
				}
				if loss == "resign-key" || loss == "readonly" {
					if got := objc.Send[apple.NSRange](e, selSelectedRange); got != (apple.NSRange{Location: markLen}) {
						t.Errorf("multiline=%v %s: selection after commit = %+v, want caret at end %d", multiline, loss, got, markLen)
					}
				}

				changeIdx, endIdx := -1, -1
				for i, ev := range evs {
					switch ev.Kind {
					case driver.EventChangeText:
						if ev.Text == message {
							changeIdx = i
						}
					case driver.EventCompositionChange:
						if ev.Finished {
							endIdx = i
						}
					case driver.EventKeyPress:
						t.Errorf("multiline=%v %s: spurious key press %q during commit", multiline, loss, ev.Text)
					}
				}
				if changeIdx < 0 {
					t.Errorf("multiline=%v %s: committed text %q was not reported (events: %+v)", multiline, loss, message, evs)
				}
				if endIdx < 0 {
					t.Errorf("multiline=%v %s: composition end was not reported (events: %+v)", multiline, loss, evs)
				}
				if changeIdx >= 0 && endIdx >= 0 && changeIdx >= endIdx {
					t.Errorf("multiline=%v %s: EventChangeText (%d) did not precede composition end (%d)", multiline, loss, changeIdx, endIdx)
				}

				window.Send(sel("makeFirstResponder:"), objc.ID(0))
				s.delete(v2, false)
				s.delete(v1, false)
			}
		}
	})
}

// TestPointWideSinkCandidateRect checks that firstRectForCharacterRange:actualRange: places macOS input-method candidates beside the caret of a point-wide editor sink (1pt or 0pt wide, as code, rich text and terminal editors use), including after scrolling or moving the sink, instead of returning (0, 0) at the screen's corner, while normal wide inputs keep tracking character positions (#1562).
func TestPointWideSinkCandidateRect(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(220, 310, 600, 400), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		// Mount inside a flipped root view, as NSGo surfaces do.
		root := objc.ID(classView).Send(selAlloc).Send(sel("initWithFrame:"), apple.Rect(0, 0, 600, 400))
		window.Send(sel("setContentView:"), root)
		defer root.Send(selRelease)

		for _, tc := range []struct {
			name      string
			multiline bool
			width     driver.Points
		}{
			{"single-1pt", false, 1},
			{"single-0pt", false, 0},
			{"multi-1pt", true, 1},
			{"multi-0pt", true, 0},
		} {
			s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(110, 90, float64(tc.width), 20))
			cfg := driver.InputConfig{
				Multiline: tc.multiline,
				Style:     driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content:   driver.Bounds{Size: driver.Size{Width: tc.width, Height: 20}},
			}
			v.configure(&cfg)
			v.native.Send(sel("layoutSubtreeIfNeeded"))
			v.input.focus()
			e := v.input.editor()
			if e == 0 {
				t.Fatalf("%s: no editor while focused", tc.name)
			}

			e.Send(sel("setMarkedText:selectedRange:replacementRange:"),
				apple.NSString("今日はいい天気ですね"), apple.NSRange{Location: 10, Length: 0}, apple.NSRange{Location: nsNotFound})
			e.Send(sel("scrollRangeToVisible:"), apple.NSRange{Location: 10, Length: 0})

			checkAt := func(when string, caretX, caretY float64) {
				v.native.Send(selSetFrame, apple.Rect(caretX, caretY, float64(tc.width), 20))
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				winBox := objc.Send[apple.CGRect](v.native, sel("convertRect:toView:"),
					objc.Send[apple.CGRect](v.native, selBounds), objc.ID(0))
				wantScreen := objc.Send[apple.CGRect](window, sel("convertRectToScreen:"), winBox)
				for _, r := range []apple.NSRange{
					{Location: 0, Length: 0},
					{Location: 0, Length: 10},
					{Location: 5, Length: 5},
					{Location: 10, Length: 0},
				} {
					var actual apple.NSRange
					got := objc.Send[apple.CGRect](e, selFirstRectForRange, r, unsafe.Pointer(&actual))
					if got.Size.Height <= 0 {
						t.Errorf("%s %s range %+v: empty screen rect %+v (candidates would open at screen corner)", tc.name, when, r, got)
						continue
					}
					if math.Abs(got.Origin.X-wantScreen.Origin.X) > 4 || math.Abs(got.Origin.Y-wantScreen.Origin.Y) > 6 {
						t.Errorf("%s %s range %+v: screen rect %+v, want beside sink %+v", tc.name, when, r, got, wantScreen)
					}
					// Also verify nil actualRange works safely.
					gotNil := objc.Send[apple.CGRect](e, selFirstRectForRange, r, unsafe.Pointer(nil))
					if gotNil != got {
						t.Errorf("%s %s range %+v: nil actualRange gave %+v, want %+v", tc.name, when, r, gotNil, got)
					}
				}
			}

			checkAt("initial caret", 110, 90)
			checkAt("moved caret", 280, 210)

			window.Send(sel("makeFirstResponder:"), objc.ID(0))
			s.delete(v, false)
		}

		// Normal wide inputs keep tracking character positions across the line.
		for _, multiline := range []bool{false, true} {
			s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(40, 40, 260, 40))
			v.configure(&driver.InputConfig{
				Multiline: multiline,
				Style:     driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content:   driver.Bounds{Size: driver.Size{Width: 260, Height: 40}},
			})
			v.native.Send(sel("layoutSubtreeIfNeeded"))
			v.input.focus()
			e := v.input.editor()
			e.Send(sel("setMarkedText:selectedRange:replacementRange:"),
				apple.NSString("今日はいい天気"), apple.NSRange{Location: 7, Length: 0}, apple.NSRange{Location: nsNotFound})
			start := objc.Send[apple.CGRect](e, selFirstRectForRange, apple.NSRange{Location: 0, Length: 0}, unsafe.Pointer(nil))
			end := objc.Send[apple.CGRect](e, selFirstRectForRange, apple.NSRange{Location: 7, Length: 0}, unsafe.Pointer(nil))
			if start.Size.Height <= 0 || end.Size.Height <= 0 || end.Origin.X <= start.Origin.X+40 {
				t.Errorf("wide multiline=%v: start=%+v end=%+v, want end.Origin.X well past start.Origin.X", multiline, start, end)
			}
			window.Send(sel("makeFirstResponder:"), objc.ID(0))
			s.delete(v, false)
		}
	})
}

// TestInputLetterSpacing checks that single-line and multiline inputs space their text, what is typed and their placeholders by Style.LetterSpacing, as a text is, and that a field keeps the spacing once editing ends.
func TestInputLetterSpacing(t *testing.T) {
	onMain(func() {
		loadAppKit()
		kernKey := apple.NSString("NSKern")
		kernAt := func(str objc.ID) float64 {
			if objc.Send[uint](str, selLength) == 0 {
				return 0
			}
			return objc.Send[float64](str.Send(sel("attribute:atIndex:effectiveRange:"), kernKey, uint(0), uintptr(0)), sel("doubleValue"))
		}
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		s := &surface{views: make([]*view, 3), animator: driver.NewAnimator(func(driver.Event) {})}
		style := driver.TextStyle{Font: driver.Font{Size: 22, Weight: 500}, Color: driver.RGB(0), LetterSpacing: 10}

		single := s.create(driver.KindInput, 1)
		s.views[single.id] = single
		defer s.delete(single, false)
		single.input.fs.Dispatch = func(driver.Event) {}
		window.Send(sel("contentView")).Send(selAddSubview, single.native)
		single.native.Send(selSetFrame, apple.Rect(0, 0, 300, 46))
		single.configure(&driver.InputConfig{Placeholder: "000000", Style: style, Content: driver.Bounds{Size: driver.Size{Width: 300, Height: 46}}})
		if got := kernAt(single.input.field.Send(sel("placeholderAttributedString"))); got != 10 {
			t.Errorf("single-line placeholder kern = %v, want 10", got)
		}
		single.input.replaceText("12")
		if got := kernAt(single.input.field.Send(sel("attributedStringValue"))); got != 10 {
			t.Errorf("single-line unfocused value kern = %v, want 10", got)
		}
		single.input.focus()
		e := single.input.editor()
		if e == 0 {
			t.Fatal("the field has no editor while focused")
		}
		if got := objc.Send[float64](e.Send(sel("typingAttributes")).Send(sel("objectForKey:"), kernKey), sel("doubleValue")); got != 10 {
			t.Errorf("single-line field editor typing kern = %v, want 10", got)
		}
		e.Send(sel("insertText:"), apple.NSString("3"))
		if !objc.Send[bool](window, selMakeFirstResponer, objc.ID(0)) || single.input.editor() != 0 {
			t.Fatal("the field did not end editing")
		}
		if got := apple.GoString(single.input.field.Send(selStringValue)); got != "123" {
			t.Fatalf("single-line value after editing = %q, want 123", got)
		}
		if got := kernAt(single.input.field.Send(sel("attributedStringValue"))); got != 10 {
			t.Errorf("single-line value kern after editing = %v, want 10", got)
		}

		multi := s.create(driver.KindInput, 2)
		s.views[multi.id] = multi
		defer s.delete(multi, false)
		window.Send(sel("contentView")).Send(selAddSubview, multi.native)
		multi.native.Send(selSetFrame, apple.Rect(0, 50, 300, 100))
		mc := driver.InputConfig{Multiline: true, Placeholder: "000000", Style: style, Content: driver.Bounds{Size: driver.Size{Width: 300, Height: 100}}}
		multi.configure(&mc)
		if got := kernAt(multi.input.label.Send(selTextStorage)); got != 10 {
			t.Errorf("multiline placeholder kern = %v, want 10", got)
		}
		multi.input.replaceText("12")
		tv := multi.input.field
		if got := objc.Send[float64](tv.Send(sel("typingAttributes")).Send(sel("objectForKey:"), kernKey), sel("doubleValue")); got != 10 {
			t.Errorf("multiline typing kern = %v, want 10", got)
		}
		if got := kernAt(tv.Send(selTextStorage)); got != 10 {
			t.Errorf("multiline text kern = %v, want 10", got)
		}
		mc.Style.LetterSpacing = 0
		multi.configure(&mc)
		if got := kernAt(tv.Send(selTextStorage)); got != 0 {
			t.Errorf("multiline text kern without letter spacing = %v, want none", got)
		}
	})
}

// TestInputLanguageAndKoreanLineBreaking checks that single-line and multiline inputs carry Style.Language on their text, typing attributes and placeholders, and that Korean multiline inputs set NSLineBreakStrategyHangulWordPriority and break between words.
func TestInputLanguageAndKoreanLineBreaking(t *testing.T) {
	onMain(func() {
		loadAppKit()
		a := textAttrs()
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)

		s := &surface{views: make([]*view, 3), animator: driver.NewAnimator(func(driver.Event) {})}

		// Single-line field carries kCTLanguageAttributeName on its text, placeholder and field editor.
		single := s.create(driver.KindInput, 1)
		s.views[single.id] = single
		defer s.delete(single, false)
		window.Send(sel("contentView")).Send(selAddSubview, single.native)
		single.native.Send(selSetFrame, apple.Rect(0, 0, 200, 40))
		sc := driver.InputConfig{
			Placeholder: "直",
			Style:       driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400, Language: "ja"}, Color: driver.RGB(0)},
			Content:     driver.Bounds{Size: driver.Size{Width: 200, Height: 40}},
		}
		single.configure(&sc)
		single.input.replaceText("直")
		phLang := single.input.field.Send(sel("placeholderAttributedString")).Send(sel("attribute:atIndex:effectiveRange:"), a.language, uint(0), uintptr(0))
		if got := apple.GoString(phLang); got != "ja" {
			t.Errorf("single-line placeholder language = %q, want ja", got)
		}
		valLang := single.input.field.Send(sel("attributedStringValue")).Send(sel("attribute:atIndex:effectiveRange:"), a.language, uint(0), uintptr(0))
		if got := apple.GoString(valLang); got != "ja" {
			t.Errorf("single-line unfocused value language = %q, want ja", got)
		}
		single.input.focus()
		if e := single.input.editor(); e != 0 {
			edLang := e.Send(sel("typingAttributes")).Send(sel("objectForKey:"), a.language)
			if got := apple.GoString(edLang); got != "ja" {
				t.Errorf("single-line field editor typing language = %q, want ja", got)
			}
		}
		window.Send(sel("makeFirstResponder:"), objc.ID(0))

		// Multiline Korean input sets HangulWordPriority and ko-u-lw-keepall, breaking lines between words.
		multi := s.create(driver.KindInput, 2)
		s.views[multi.id] = multi
		defer s.delete(multi, false)
		window.Send(sel("contentView")).Send(selAddSubview, multi.native)
		multi.native.Send(selSetFrame, apple.Rect(0, 0, 100, 160))
		ko := "안녕하세요 반갑습니다 세계입니다"
		mc := driver.InputConfig{
			Multiline:   true,
			Placeholder: ko,
			Style:       driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400, Language: "ko-KR"}, Color: driver.RGB(0)},
			Content:     driver.Bounds{Size: driver.Size{Width: 100, Height: 160}},
		}
		multi.configure(&mc)
		multi.input.replaceText(ko)
		multi.native.Send(sel("layoutSubtreeIfNeeded"))
		tv := multi.input.field
		typingLang := tv.Send(sel("typingAttributes")).Send(sel("objectForKey:"), a.language)
		if got := apple.GoString(typingLang); got != "ko-KR-u-lw-keepall" {
			t.Errorf("multiline Korean typing language = %q, want ko-KR-u-lw-keepall", got)
		}
		para := tv.Send(selTextStorage).Send(sel("attribute:atIndex:effectiveRange:"), a.paragraph, uint(0), uintptr(0))
		if strat := objc.Send[uint](para, sel("lineBreakStrategy")); strat != nsLineBreakStrategyHangulWordPriority {
			t.Errorf("multiline Korean lineBreakStrategy = %#x, want %#x", strat, nsLineBreakStrategyHangulWordPriority)
		}
		multi.input.host.Send(sel("tile"))
		lm := tv.Send(sel("layoutManager"))
		tc := tv.Send(sel("textContainer"))
		lm.Send(sel("ensureLayoutForTextContainer:"), tc)
		glyphCount := objc.Send[uint](lm, sel("numberOfGlyphs"))
		var lines []string
		str := tv.Send(selString)
		for g := uint(0); g < glyphCount; {
			var eff apple.NSRange
			objc.Send[apple.CGRect](lm, sel("lineFragmentRectForGlyphAtIndex:effectiveRange:"), g, uintptr(unsafe.Pointer(&eff)))
			cr := objc.Send[apple.NSRange](lm, sel("characterRangeForGlyphRange:actualGlyphRange:"), eff, uintptr(0))
			lines = append(lines, apple.GoString(str.Send(sel("substringWithRange:"), cr)))
			g = eff.Location + eff.Length
		}
		if got := strings.Join(lines, "|"); got != "안녕하세요 |반갑습니다 |세계입니다" {
			t.Errorf("multiline Korean editor lines = %q, want word-based breaks", got)
		}
		// Clearing language clears the attribute and HangulWordPriority.
		mc.Style.Font.Language = ""
		multi.configure(&mc)
		if cleared := tv.Send(selTextStorage).Send(sel("attribute:atIndex:effectiveRange:"), a.language, uint(0), uintptr(0)); cleared != 0 {
			t.Errorf("language attribute remained %q after clearing", apple.GoString(cleared))
		}
		para = tv.Send(selTextStorage).Send(sel("attribute:atIndex:effectiveRange:"), a.paragraph, uint(0), uintptr(0))
		if strat := objc.Send[uint](para, sel("lineBreakStrategy")); strat != 0 {
			t.Errorf("lineBreakStrategy = %#x after clearing language, want 0", strat)
		}
	})
}

// TestMultilineInputScrollsAndReportsOffset verifies that a multiline input hides its NSScroller when HideIndicator is set, keeps overlay children (such as a Scrollbar host) above the NSScrollView even across editor switches, accepts ItemScrollTo, and reports offset and scrollable size on EventScroll (#1596).
func TestMultilineInputScrollsAndReportsOffset(t *testing.T) {
	onMain(func() {
		loadAppKit()
		var reported []driver.Event
		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventScroll {
				reported = append(reported, e)
			}
		}})
		defer eng.Close()

		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 300, 120), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)

		s := &surface{engine: eng, views: make([]*view, 3), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		v.events = 1 << driver.EventScroll
		window.Send(sel("contentView")).Send(selAddSubview, v.native)
		v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 80))

		// Mount an overlay child (as core does for barHost) before switching to multiline.
		overlay := s.create(driver.KindView, 2)
		s.views[overlay.id] = overlay
		v.native.Send(selAddSubview, overlay.native)

		cfg := driver.InputConfig{
			Multiline:     true,
			HideIndicator: true,
			Style:         driver.TextStyle{Font: driver.Font{Size: 16, Weight: 400}, Color: driver.RGB(0), LineHeight: 20},
			Content:       driver.Bounds{Size: driver.Size{Width: 240, Height: 80}},
		}
		v.configure(&cfg)
		if objc.Send[bool](v.input.host, sel("hasVerticalScroller")) {
			t.Fatal("HideIndicator=true left NSScrollView vertical scroller enabled")
		}
		subs := v.native.Send(sel("subviews"))
		lastSub := subs.Send(sel("objectAtIndex:"), objc.Send[int](subs, sel("count"))-1)
		if lastSub != overlay.native {
			t.Fatal("overlay child (barHost) is not above the multiline NSScrollView")
		}

		v.input.replaceText(strings.Repeat("line of text\n", 30))
		v.native.Send(sel("layoutSubtreeIfNeeded"))

		reported = nil
		v.scrollInputTo(driver.Point{Y: 60}, false)
		if len(reported) == 0 {
			t.Fatal("scrollInputTo did not report EventScroll")
		}
		last := reported[len(reported)-1]
		if math.Abs(float64(last.Point.Y)-60) > 1 {
			t.Fatalf("reported offset Y = %v, want ~60", last.Point.Y)
		}
		if last.Size.Height <= 80 {
			t.Fatalf("reported scrollable height = %v, want > 80", last.Size.Height)
		}
		if last.Count != 1 {
			t.Fatalf("reported applied count = %d, want 1", last.Count)
		}

		// An animated scroll leaves the report to the bounds change AppKit makes
		// as it eases the content there, rather than reporting the offset it
		// left now. The animation itself needs a window session no test has.
		reported = nil
		v.scrollInputTo(driver.Point{Y: 30}, true)
		if len(reported) != 0 {
			t.Fatalf("animated scrollInputTo reported %+v before the content moved", reported)
		}

		// User-driven clip scroll triggers NSViewBoundsDidChangeNotification and reports the new offset.
		reported = nil
		clip := v.input.host.Send(sel("contentView"))
		clip.Send(sel("scrollToPoint:"), apple.CGPoint{X: 0, Y: 120})
		v.input.host.Send(sel("reflectScrolledClipView:"), clip)
		if len(reported) == 0 || math.Abs(float64(reported[len(reported)-1].Point.Y)-120) > 1 {
			t.Fatalf("bounds change did not report offset ~120: %+v", reported)
		}

		// Clearing HideIndicator re-enables the native scroller.
		cfg.HideIndicator = false
		v.configure(&cfg)
		if !objc.Send[bool](v.input.host, sel("hasVerticalScroller")) {
			t.Fatal("HideIndicator=false did not re-enable NSScrollView vertical scroller")
		}

		s.delete(overlay, false)
		s.delete(v, false)
	})
}

// TestFocusedInputConfigureKeepsFocus verifies that reconfiguring a focused
// single-line NSTextField or NSSecureTextField (notably changing RTL writing
// direction or text alignment) keeps its active field editor and applies the
// deferred control alignment/direction once editing ends, while disabling a
// focused single-line or multiline input blurs it cleanly (#4264).
func TestFocusedInputConfigureKeepsFocus(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*driver.InputConfig)
	}{
		{"rtl", func(c *driver.InputConfig) { c.Style.RTL = true }},
		{"align-center", func(c *driver.InputConfig) { c.Style.Align = driver.TextAlignCenter }},
		{"align-end", func(c *driver.InputConfig) { c.Style.Align = driver.TextAlignEnd }},
		{"font-size", func(c *driver.InputConfig) { c.Style.Font.Size = 20 }},
		{"color", func(c *driver.InputConfig) { c.Style.Color = driver.RGB(0x224466) }},
		{"placeholder", func(c *driver.InputConfig) { c.Placeholder = "Search" }},
		{"readonly", func(c *driver.InputConfig) { c.Readonly = true }},
		{"autocomplete", func(c *driver.InputConfig) { c.AutoComplete = driver.AutoCompleteEmail }},
		{"language", func(c *driver.InputConfig) { c.Style.Font.Language = "ar" }},
		{"letter-spacing", func(c *driver.InputConfig) { c.Style.LetterSpacing = 2 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			onMain(func() {
				loadAppKit()
				window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
					apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
				window.Send(sel("setReleasedWhenClosed:"), false)
				defer window.Send(selRelease)
				root := window.Send(sel("contentView"))

				s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
				v := s.create(driver.KindInput, 1)
				s.views[v.id] = v
				v.input.fs.Dispatch = func(driver.Event) {}
				root.Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
				cfg := driver.InputConfig{
					Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
					Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
				}
				v.configure(&cfg)
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				v.input.focus()
				if !v.input.stillEditing() || !v.input.focused {
					t.Fatalf("did not start focused: stillEditing=%v focused=%v", v.input.stillEditing(), v.input.focused)
				}
				v.input.replaceText("abc")

				tc.mutate(&cfg)
				v.configure(&cfg)
				if !v.input.stillEditing() || !v.input.focused {
					t.Fatalf("configure(%s) lost focus: stillEditing=%v focused=%v editor=%#x fr=%#x",
						tc.name, v.input.stillEditing(), v.input.focused, v.input.editor(), window.Send(selFirstResponder))
				}
				wantAlign := nsTextAlignment(cfg.Style.Align, cfg.Style.RTL)
				if got := objc.Send[int](v.input.editor(), sel("alignment")); got != wantAlign {
					t.Errorf("configure(%s) editor alignment = %d, want %d", tc.name, got, wantAlign)
				}
				wantWriting := nsWritingDirection(cfg.Style.RTL)
				if para := v.input.editor().Send(selTextStorage).Send(sel("attribute:atIndex:effectiveRange:"), textAttrs().paragraph, uint(0), uintptr(0)); para == 0 {
					t.Errorf("configure(%s) editor textStorage missing paragraph style", tc.name)
				} else if got := objc.Send[int](para, sel("baseWritingDirection")); got != wantWriting {
					t.Errorf("configure(%s) editor textStorage baseWritingDirection = %d, want %d", tc.name, got, wantWriting)
				}

				window.Send(selMakeFirstResponer, objc.ID(0))
				if got := objc.Send[int](v.input.field, sel("alignment")); got != wantAlign {
					t.Errorf("configure(%s) field alignment after blur = %d, want %d", tc.name, got, wantAlign)
				}
				if got := objc.Send[int](v.input.field.Send(sel("cell")), sel("baseWritingDirection")); got != wantWriting {
					t.Errorf("configure(%s) cell baseWritingDirection after blur = %d, want %d", tc.name, got, wantWriting)
				}
				s.delete(v, false)
			})
		})
	}

	t.Run("disabled-blurs", func(t *testing.T) {
		onMain(func() {
			loadAppKit()
			window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			defer window.Send(selRelease)
			root := window.Send(sel("contentView"))

			s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
			cfg := driver.InputConfig{
				Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
			}
			v.configure(&cfg)
			v.native.Send(sel("layoutSubtreeIfNeeded"))
			v.input.focus()
			if !v.input.stillEditing() || !v.input.focused {
				t.Fatalf("did not start focused")
			}
			cfg.Disabled = true
			v.configure(&cfg)
			if v.input.stillEditing() || v.input.focused {
				t.Errorf("configure(Disabled=true): stillEditing=%v focused=%v (want both false)", v.input.stillEditing(), v.input.focused)
			}
			window.Send(selMakeFirstResponer, objc.ID(0))
			s.delete(v, false)
		})
	})

	t.Run("directTree-rtl", func(t *testing.T) {
		onMain(func() {
			loadAppKit()
			window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			defer window.Send(selRelease)
			root := window.Send(sel("contentView"))

			s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
			cfg := driver.InputConfig{
				Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
			}
			v.configure(&cfg)
			v.native.Send(sel("layoutSubtreeIfNeeded"))
			v.input.focus()
			if !v.input.stillEditing() || !v.input.focused {
				t.Fatalf("did not start focused")
			}
			s.rtl, s.directed = true, true
			s.directTree(s.native)
			if !v.input.stillEditing() || !v.input.focused {
				t.Errorf("directTree(RTL) lost focus: stillEditing=%v focused=%v editor=%#x fr=%#x",
					v.input.stillEditing(), v.input.focused, v.input.editor(), window.Send(selFirstResponder))
			}
			window.Send(selMakeFirstResponer, objc.ID(0))
			s.delete(v, false)
		})
	})

	t.Run("masked-rtl", func(t *testing.T) {
		onMain(func() {
			loadAppKit()
			window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			defer window.Send(selRelease)
			root := window.Send(sel("contentView"))

			s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
			cfg := driver.InputConfig{
				Masked:  true,
				Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
			}
			v.configure(&cfg)
			v.native.Send(sel("layoutSubtreeIfNeeded"))
			v.input.focus()
			if !v.input.stillEditing() || !v.input.focused {
				t.Fatalf("did not start focused")
			}
			cfg.Style.RTL = true
			v.configure(&cfg)
			if !v.input.stillEditing() || !v.input.focused {
				t.Fatalf("masked configure(rtl) lost focus: stillEditing=%v focused=%v editor=%#x fr=%#x",
					v.input.stillEditing(), v.input.focused, v.input.editor(), window.Send(selFirstResponder))
			}
			window.Send(selMakeFirstResponer, objc.ID(0))
			if got := objc.Send[int](v.input.field, sel("alignment")); got != nsAlignRight {
				t.Errorf("masked field alignment after blur = %d, want %d", got, nsAlignRight)
			}
			if got := objc.Send[int](v.input.field.Send(sel("cell")), sel("baseWritingDirection")); got != writingRTL {
				t.Errorf("masked cell baseWritingDirection after blur = %d, want %d", got, writingRTL)
			}
			s.delete(v, false)
		})
	})

	t.Run("multiline-disabled-blurs", func(t *testing.T) {
		onMain(func() {
			loadAppKit()
			window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			defer window.Send(selRelease)
			root := window.Send(sel("contentView"))

			s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 80))
			cfg := driver.InputConfig{
				Multiline: true,
				Style:     driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content:   driver.Bounds{Size: driver.Size{Width: 240, Height: 80}},
			}
			v.configure(&cfg)
			v.native.Send(sel("layoutSubtreeIfNeeded"))
			v.input.focus()
			if !v.input.stillEditing() || !v.input.focused {
				t.Fatalf("did not start focused")
			}
			cfg.Disabled = true
			v.configure(&cfg)
			if v.input.stillEditing() || v.input.focused {
				t.Errorf("multiline configure(Disabled=true): stillEditing=%v focused=%v (want both false)", v.input.stillEditing(), v.input.focused)
			}
			window.Send(selMakeFirstResponer, objc.ID(0))
			s.delete(v, false)
		})
	})

	t.Run("focus-recovers-stale-flag", func(t *testing.T) {
		onMain(func() {
			loadAppKit()
			window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			defer window.Send(selRelease)
			root := window.Send(sel("contentView"))

			s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
			v := s.create(driver.KindInput, 1)
			s.views[v.id] = v
			v.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, v.native)
			v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
			cfg := driver.InputConfig{
				Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
			}
			v.configure(&cfg)
			v.native.Send(sel("layoutSubtreeIfNeeded"))
			// Simulate a stale focused flag when AppKit has already dropped first responder.
			v.input.focused = true
			v.input.focus()
			if !v.input.stillEditing() || !v.input.focused {
				t.Errorf("focus() did not recover from stale focused flag: stillEditing=%v focused=%v", v.input.stillEditing(), v.input.focused)
			}
			window.Send(selMakeFirstResponer, objc.ID(0))
			s.delete(v, false)
		})
	})

	t.Run("unfocus-stale-keeps-other-responder", func(t *testing.T) {
		onMain(func() {
			loadAppKit()
			window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			defer window.Send(selRelease)
			root := window.Send(sel("contentView"))

			s := &surface{window: window, native: root, views: make([]*view, 3), animator: driver.NewAnimator(func(driver.Event) {})}
			a := s.create(driver.KindInput, 1)
			b := s.create(driver.KindInput, 2)
			s.views[a.id], s.views[b.id] = a, b
			a.input.fs.Dispatch = func(driver.Event) {}
			b.input.fs.Dispatch = func(driver.Event) {}
			root.Send(selAddSubview, a.native)
			root.Send(selAddSubview, b.native)
			a.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
			b.native.Send(selSetFrame, apple.Rect(0, 44, 240, 36))
			cfgA := driver.InputConfig{
				Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
			}
			cfgB := cfgA
			a.configure(&cfgA)
			b.configure(&cfgB)
			a.native.Send(sel("layoutSubtreeIfNeeded"))
			b.native.Send(sel("layoutSubtreeIfNeeded"))

			b.input.focus()
			if !b.input.stillEditing() || !b.input.focused {
				t.Fatalf("second input did not start focused")
			}
			// Simulate a stale focused flag on input A (for instance while its deferred controlTextDidEndEditing: blur is still queued).
			a.input.focused = true
			cfgA.Disabled = true
			a.configure(&cfgA)
			if a.input.focused {
				t.Errorf("disabled input A still marked focused")
			}
			if !b.input.stillEditing() || !b.input.focused {
				t.Errorf("disabling stale input A stole focus from input B: stillEditing=%v focused=%v", b.input.stillEditing(), b.input.focused)
			}
			window.Send(selMakeFirstResponer, objc.ID(0))
			s.delete(a, false)
			s.delete(b, false)
		})
	})
}

func TestFocusPrefilledFieldWithoutPriorLayoutKeepsCaretAtEnd(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer window.Send(selRelease)
		root := window.Send(sel("contentView"))

		s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[v.id] = v
		var selEvents []driver.TextRange
		v.input.fs.Events = 1 << driver.EventSelectionChange
		v.input.fs.Dispatch = func(ev driver.Event) {
			if ev.Kind == driver.EventSelectionChange {
				selEvents = append(selEvents, driver.TextRange{Start: ev.Index, End: int(ev.Count)})
			}
		}
		root.Send(selAddSubview, v.native)
		v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
		cfg := driver.InputConfig{
			Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
			Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
		}
		const prefix = "? room:#general "
		v.configure(&cfg)
		v.input.value(prefix, 0)
		// Focus directly without an explicit prior layoutSubtreeIfNeeded, matching s.apply().
		v.input.focus()
		v.native.Send(sel("layoutSubtreeIfNeeded"))

		if !v.input.stillEditing() || !v.input.focused {
			t.Fatalf("input did not stay focused: stillEditing=%v focused=%v", v.input.stillEditing(), v.input.focused)
		}
		wantEnd := driver.TextRange{Start: len(prefix), End: len(prefix)}
		if got, ok := v.input.selection(); !ok || got != wantEnd {
			t.Fatalf("selection after initial focus+layout = %+v (ok=%v), want %+v", got, ok, wantEnd)
		}
		for _, r := range selEvents {
			if r.Start == 0 && r.End == len(prefix) {
				t.Errorf("initial focus reported select-all %+v", r)
			}
		}

		// Resizing the field while focused keeps a mid-text caret intact
		// without emitting a transient select-all event or desyncing fs.Selection.
		mid := driver.TextRange{Start: 4, End: 4}
		v.input.setSelection(mid)
		selEvents = nil
		v.native.Send(selSetFrame, apple.Rect(0, 0, 320, 36))
		cfg.Content = driver.Bounds{Size: driver.Size{Width: 320, Height: 36}}
		v.configure(&cfg)
		v.native.Send(sel("layoutSubtreeIfNeeded"))
		if got, ok := v.input.selection(); !ok || got != mid {
			t.Fatalf("selection after resize = %+v (ok=%v), want %+v", got, ok, mid)
		}
		if got := v.input.fs.Selection(); got != mid {
			t.Errorf("fs.Selection after resize = %+v, want %+v", got, mid)
		}
		if len(selEvents) != 0 {
			t.Errorf("resize emitted unexpected selection events: %+v", selEvents)
		}

		// A non-empty selection range is also preserved across resize.
		span := driver.TextRange{Start: 2, End: 6}
		v.input.setSelection(span)
		selEvents = nil
		v.native.Send(selSetFrame, apple.Rect(0, 0, 280, 36))
		cfg.Content = driver.Bounds{Size: driver.Size{Width: 280, Height: 36}}
		v.configure(&cfg)
		v.native.Send(sel("layoutSubtreeIfNeeded"))
		if got, ok := v.input.selection(); !ok || got != span {
			t.Fatalf("selection range after resize = %+v (ok=%v), want %+v", got, ok, span)
		}
		if len(selEvents) != 0 {
			t.Errorf("range resize emitted unexpected selection events: %+v", selEvents)
		}

		window.Send(selMakeFirstResponer, objc.ID(0))
		s.delete(v, false)
	})

	t.Run("masked-and-empty", func(t *testing.T) {
		onMain(func() {
			loadAppKit()
			window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			defer window.Send(selRelease)
			root := window.Send(sel("contentView"))

			s := &surface{window: window, native: root, views: make([]*view, 3), animator: driver.NewAnimator(func(driver.Event) {})}
			for _, tc := range []struct {
				id     driver.NodeID
				masked bool
				text   string
			}{
				{1, true, "secret-token"},
				{2, false, ""},
			} {
				v := s.create(driver.KindInput, tc.id)
				s.views[v.id] = v
				v.input.fs.Dispatch = func(driver.Event) {}
				root.Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
				cfg := driver.InputConfig{
					Masked:  tc.masked,
					Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
					Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
				}
				v.configure(&cfg)
				v.input.value(tc.text, 0)
				v.input.focus()
				v.native.Send(sel("layoutSubtreeIfNeeded"))

				if !v.input.stillEditing() || !v.input.focused {
					t.Fatalf("masked=%v text=%q did not stay focused", tc.masked, tc.text)
				}
				wantEnd := driver.TextRange{Start: len(tc.text), End: len(tc.text)}
				if got, ok := v.input.selection(); !ok || got != wantEnd {
					t.Fatalf("masked=%v text=%q selection after focus = %+v (ok=%v), want %+v", tc.masked, tc.text, got, ok, wantEnd)
				}
				v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 36))
				cfg.Content = driver.Bounds{Size: driver.Size{Width: 300, Height: 36}}
				v.configure(&cfg)
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				if got, ok := v.input.selection(); !ok || got != wantEnd {
					t.Fatalf("masked=%v text=%q selection after resize = %+v (ok=%v), want %+v", tc.masked, tc.text, got, ok, wantEnd)
				}
				window.Send(selMakeFirstResponer, objc.ID(0))
				s.delete(v, false)
			}
		})
	})
}

// Escape in a field goes back and is not reported through OnKeyPress.
func TestInputCancelOperationReportsNoEscapeKey(t *testing.T) {
	for _, tc := range []struct {
		name      string
		multiline bool
	}{{"single-line", false}, {"multiline", true}} {
		t.Run(tc.name, func(t *testing.T) {
			onMain(func() {
				loadAppKit()
				window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
					apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
				window.Send(sel("setReleasedWhenClosed:"), false)
				defer window.Send(selRelease)
				root := window.Send(sel("contentView"))

				s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
				v := s.create(driver.KindInput, 1)
				s.views[v.id] = v
				defer func() {
					window.Send(selMakeFirstResponer, objc.ID(0))
					s.delete(v, false)
				}()

				root.Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(0, 0, 320, 120))
				cfg := driver.InputConfig{
					Multiline: tc.multiline,
					Style:     driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
					Content:   driver.Bounds{Size: driver.Size{Width: 320, Height: 120}},
				}
				v.configure(&cfg)
				v.native.Send(sel("layoutSubtreeIfNeeded"))

				var events []driver.Event
				v.input.fs.Events = driver.EventMask(^uint64(0))
				v.input.fs.Dispatch = func(ev driver.Event) { events = append(events, ev) }
				v.input.value("Hello", 0)
				v.input.focus()
				events = nil

				if !v.input.command(v.input.editor(), selCancelOperation) {
					t.Fatal("cancelOperation: was not handled")
				}
				var back, backEscape, keyPress bool
				for _, ev := range events {
					switch ev.Kind {
					case driver.EventBack:
						back = true
						backEscape = ev.Text == "escape"
					case driver.EventKeyPress:
						keyPress = true
					}
				}
				if keyPress {
					t.Fatalf("Escape was reported through OnKeyPress: %+v", events)
				}
				if !back || !backEscape {
					t.Fatalf("Escape did not dispatch EventBack with Text=\"escape\": %+v", events)
				}
			})
		})
	}
}
