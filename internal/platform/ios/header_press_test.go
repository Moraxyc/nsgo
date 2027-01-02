//go:build ios && !tvos && nsgotest

package ios_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// A press on a button in the navigation bar leaves the page where it is: UIKit takes a tap on the bar outside a UIControl as one on the status bar and scrolled the page to its top.
func TestHeaderPressKeepsThePageInPlace(t *testing.T) {
	if nsgotest.Target() != "ios_simulator" {
		t.Skip("requires UIKit with simulator touch input")
	}
	var scroll core.Ref
	presses := 0
	na := startNav(t, func(cx *core.Scope, _ string, p *base.NavPage) {
		p.Children = []core.Node{core.Scroll{Ref: &scroll, TestID: "page", Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(3000)}},
		}}}
		*p = ui.NavPage(cx, *p, ui.NavHeader{Title: "Home", Scroll: &scroll, Trailing: []core.Node{
			ui.Button{Text: "Save", TestID: "save", OnPress: func() { presses++ }},
		}})
	})
	for i := range 3 {
		na.do(func() { scroll.ScrollTo(core.Point{Y: 400}, false) })
		at := na.FindMounted("id:page").Offset.Y
		if at < 300 {
			t.Fatalf("the page scrolled to %v, want about 400", at)
		}
		na.Press("id:save")
		if presses != i+1 {
			t.Fatalf("press %d: the button heard %d presses", i+1, presses)
		}
		// UIKit waits for a second tap before it takes the first for one, then animates the scroll.
		for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); na.Settle() {
			if y := na.FindMounted("id:page").Offset.Y; y != at {
				t.Fatalf("press %d scrolled the page from %v to %v", i+1, at, y)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// Held presses (0.2 s, 0.5 s, 1.2 s) on custom views in HeaderLeft, HeaderRight,
// and ui.NavPage Trailing must fire OnPress even when UIKit's navigation bar has
// its 0.15 s accessibility HUD long-press recognizer active, without breaking
// quick taps, OnLongPress, or HeaderRightSymbols (#6436).
func TestHeaderHeldPressInAccessibilityTextSizes(t *testing.T) {
	if nsgotest.Target() != "ios_simulator" {
		t.Skip("requires UIKit with simulator touch input")
	}

	center := func(b core.Bounds) driver.Point {
		return driver.Point{
			X: driver.Points(b.Origin.X + b.Size.Width/2),
			Y: driver.Points(b.Origin.Y + b.Size.Height/2),
		}
	}

	holdPress := func(na *navApp, at driver.Point, hold time.Duration) {
		t.Helper()
		if err := ios.NativePressWindowForTest(at, hold); err != nil {
			t.Fatalf("NativePressWindowForTest(%v, %v): %v", at, hold, err)
		}
		na.Settle()
	}

	var leftTaps, rightTaps, bodyTaps int
	var longTaps, longPresses int
	var symLeftTaps, symbolTaps int
	var trailingTaps int

	btn := func(id string, onPress func()) core.Node {
		return base.Button{
			TestID:  id,
			Label:   id,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Width:          core.Pt(36),
				Height:         core.Pt(36),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			Children: []core.Node{core.Text{Content: "X", NoFontScaling: true}},
		}
	}

	na := startNav(t, func(cx *core.Scope, route string, p *base.NavPage) {
		switch route {
		case "Home":
			p.HeaderLeft = btn("left", func() { leftTaps++ })
			p.HeaderRight = btn("right", func() { rightTaps++ })
			p.Children = []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
					Children: []core.Node{
						btn("body", func() { bodyTaps++ }),
					},
				},
			}
		case "LongPress":
			p.HeaderRight = core.View{
				TestID:      "long",
				Label:       "long",
				Role:        core.RoleButton,
				OnPress:     func(core.PressEvent) { longTaps++ },
				OnLongPress: func(core.PressEvent) { longPresses++ },
				Style: core.Style{
					Width:          core.Pt(36),
					Height:         core.Pt(36),
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				Children: []core.Node{core.Text{Content: "L", NoFontScaling: true}},
			}
		case "Symbols":
			p.HeaderLeft = btn("sym-left", func() { symLeftTaps++ })
			p.HeaderRight = base.Button{
				TestID:  "sym",
				Label:   "sym",
				OnPress: func(core.PressEvent) { symbolTaps++ },
			}
			p.IOS = core.IOSScreenProps{
				HeaderRightSymbols: func() []core.HeaderSymbol {
					return []core.HeaderSymbol{{Name: "plus", Label: "sym"}}
				},
			}
		case "Trailing":
			*p = ui.NavPage(cx, *p, ui.NavHeader{
				Title: "Trailing",
				Trailing: []core.Node{
					ui.Button{Text: "Save", TestID: "save", OnPress: func() { trailingTaps++ }},
				},
			})
		}
	})

	nativeHUD, restore := ios.EnableAccessibilityHeaderLongPressForTest()
	defer restore()
	t.Logf("navigation bar native HUD recognizer present: %v", nativeHUD)

	// 1. Custom HeaderLeft, HeaderRight and page body: quick taps and held presses (0.2 s, 0.5 s, 1.2 s).
	leftPt := center(na.Find("id:left").Bounds())
	rightPt := center(na.Find("id:right").Bounds())
	bodyPt := center(na.Find("id:body").Bounds())

	na.Press("id:left")
	na.Press("id:right")
	if leftTaps != 1 || rightTaps != 1 {
		t.Fatalf("quick tap: left=%d right=%d, want 1/1", leftTaps, rightTaps)
	}
	for i, hold := range []time.Duration{200 * time.Millisecond, 500 * time.Millisecond, 1200 * time.Millisecond} {
		holdPress(na, leftPt, hold)
		holdPress(na, rightPt, hold)
		holdPress(na, bodyPt, hold)
		wantHeader, wantBody := i+2, i+1
		if leftTaps != wantHeader || rightTaps != wantHeader || bodyTaps != wantBody {
			t.Fatalf("hold %v: left=%d right=%d (want %d), body=%d (want %d)", hold, leftTaps, rightTaps, wantHeader, bodyTaps, wantBody)
		}
	}

	// 2. Custom HeaderRight with OnLongPress: quick tap and 200 ms hold fire OnPress; 650 ms hold fires OnLongPress.
	na.do(func() { na.nav.Push("LongPress") })
	na.rest(t, "Home", "LongPress")
	longPt := center(na.Find("id:long").Bounds())
	na.Press("id:long")
	if longTaps != 1 || longPresses != 0 {
		t.Fatalf("quick tap on OnLongPress button: press=%d long=%d, want 1/0", longTaps, longPresses)
	}
	holdPress(na, longPt, 200*time.Millisecond)
	if longTaps != 2 || longPresses != 0 {
		t.Fatalf("200ms hold on OnLongPress button: press=%d long=%d, want 2/0", longTaps, longPresses)
	}
	holdPress(na, longPt, 650*time.Millisecond)
	if longTaps != 2 || longPresses != 1 {
		t.Fatalf("650ms hold on OnLongPress button: press=%d long=%d, want 2/1", longTaps, longPresses)
	}

	// 3. HeaderRightSymbols keeps working alongside custom HeaderLeft.
	na.do(func() { na.nav.Push("Symbols") })
	na.rest(t, "Home", "LongPress", "Symbols")
	symLeftPt := center(na.Find("id:sym-left").Bounds())
	symPt := rightPt
	for i, hold := range []time.Duration{200 * time.Millisecond, 500 * time.Millisecond} {
		holdPress(na, symLeftPt, hold)
		if symLeftTaps != i+1 {
			t.Fatalf("hold %v on HeaderLeft beside HeaderRightSymbols: taps=%d, want %d", hold, symLeftTaps, i+1)
		}
		if nativeHUD {
			holdPress(na, symPt, hold)
			if symbolTaps != i+1 {
				t.Fatalf("hold %v on HeaderRightSymbols: taps=%d, want %d", hold, symbolTaps, i+1)
			}
			// Wait for UIKit's accessibility HUD overlay shown for the system
			// symbol button to finish dismissing before sending the next touch.
			time.Sleep(500 * time.Millisecond)
		}
	}
	if !nativeHUD {
		holdPress(na, symPt, 50*time.Millisecond)
		if symbolTaps != 1 {
			t.Fatalf("tap on HeaderRightSymbols: taps=%d, want 1", symbolTaps)
		}
	}

	// 4. ui.NavPage Trailing (HeaderRightItems / NsgoHeaderRun).
	na.do(func() { na.nav.Push("Trailing") })
	na.rest(t, "Home", "LongPress", "Symbols", "Trailing")
	savePt := center(na.Find("id:save").Bounds())
	for i, hold := range []time.Duration{200 * time.Millisecond, 500 * time.Millisecond, 1200 * time.Millisecond} {
		holdPress(na, savePt, hold)
		if trailingTaps != i+1 {
			t.Fatalf("hold %v on Trailing button: taps=%d, want %d", hold, trailingTaps, i+1)
		}
	}
}
