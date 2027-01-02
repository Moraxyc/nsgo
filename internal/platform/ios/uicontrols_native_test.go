//go:build ios && !tvos && nsgotest

package ios_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSystemButtonIsUIKits checks that a core.SystemButton is a UIButton that measures to its own size, follows its props and reports a tap, and that one with a menu opens UIKit's, whose choice comes back.
func TestSystemButtonIsUIKits(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use iOS UIKit system controls")
	}
	var busy, off *core.Signal[bool]
	var title *core.Signal[string]
	presses, chosen := 0, ""
	pick := func(s string) core.MenuItem { return core.MenuItem{Label: s, OnSelect: func() { chosen = s }} }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		busy, off, title = core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, "Go")
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(80), Gap: 20, AlignItems: core.AlignStart}, Children: []core.Node{
			core.SystemButton{TestID: "go", TextFunc: title.Get, Variant: core.SystemButtonProminent, Busy: busy.Get, Disabled: off.Get, OnPress: func() { presses++ }},
			core.SystemButton{TestID: "sort", Text: "Name", PopUp: true, Menu: func() []core.MenuItem { return []core.MenuItem{pick("Name"), pick("Date")} }},
		}}
	})
	get := func(id string) ios.SystemControl {
		t.Helper()
		c, ok := ios.SystemControlForTest(id)
		if !ok {
			t.Fatalf("%s shows no system control", id)
		}
		return c
	}
	fits := func(c ios.SystemControl) bool {
		return c.FitWidth > 0 && c.Width >= c.FitWidth-1 && c.Width <= c.FitWidth+1 && c.Height >= c.FitHeight-1 && c.Height <= c.FitHeight+1
	}
	app.WaitUntil(5*time.Second, func() bool { return fits(get("go")) && fits(get("sort")) })
	short := get("go")
	if short.Class != "UIButton" || short.Title != "Go" || short.Label != "Go" || !short.Enabled || short.Primary {
		t.Fatalf("button = %+v", short)
	}
	app.Press("id:go")
	if presses != 1 {
		t.Fatalf("a tap made %d presses", presses)
	}
	app.Post(func() { title.Set("Start another build") })
	app.WaitUntil(5*time.Second, func() bool { return get("go").Title == "Start another build" && fits(get("go")) })
	if long := get("go"); long.Width <= short.Width {
		t.Fatalf("a longer title left the button %v wide", long.Width)
	}
	app.Post(func() { busy.Set(true) })
	app.Settle()
	app.Press("id:go")
	if presses != 1 {
		t.Fatal("a busy button took a tap")
	}
	app.Post(func() { busy.Set(false); off.Set(true) })
	app.WaitUntil(5*time.Second, func() bool { return !get("go").Enabled })

	if sort := get("sort"); !sort.Primary || !slices.Equal(sort.Menu, []string{"Name", "Date"}) {
		t.Fatalf("pop-up button = %+v", sort)
	}
	app.Press("id:sort")
	app.WaitUntil(10*time.Second, func() bool { return slices.Contains(ios.ShownMenuLabelsForTest(), "Date") })
	if chosen != "" {
		t.Fatalf("opening the menu chose %q", chosen)
	}
	app.ChoosePopup("Date")
	app.WaitUntil(10*time.Second, func() bool { return len(ios.ShownMenuLabelsForTest()) == 0 })
	if chosen != "Date" {
		t.Fatalf("choosing Date from the menu chose %q", chosen)
	}
}

// TestSystemButtonDetails checks that UIKit's button shows the SF Symbol asked for and the icon in place of one the system does not know, that a large prominent one's title is semibold, and that a flush one ends where it does.
func TestSystemButtonDetails(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use iOS UIKit system controls")
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		menu := func() []core.MenuItem { return []core.MenuItem{{Label: "main", OnSelect: func() {}}} }
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(80), Gap: 20, AlignItems: core.AlignStart}, Children: []core.Node{
			core.SystemButton{TestID: "symbol", Text: "Share", Icon: lucide.Share, Symbol: "square.and.arrow.up"},
			core.SystemButton{TestID: "unknown", Text: "Share", Icon: lucide.Share, Symbol: "nsgo.no.such.symbol"},
			core.SystemButton{TestID: "large", Text: "Build", Symbol: "hammer.fill", Size: "large", Variant: core.SystemButtonProminent},
			core.SystemButton{TestID: "regular", Text: "Build", Variant: core.SystemButtonProminent},
			core.SystemButton{TestID: "roomy", Text: "main", Variant: core.SystemButtonPlain, PopUp: true, Menu: menu},
			core.SystemButton{TestID: "flush", Text: "main", Variant: core.SystemButtonPlain, PopUp: true, Menu: menu, FlushEnd: true},
		}}
	})
	get := func(id string) ios.SystemControl {
		c, _ := ios.SystemControlForTest(id)
		return c
	}
	app.WaitUntil(5*time.Second, func() bool {
		for _, id := range []string{"symbol", "unknown", "large", "regular", "roomy", "flush"} {
			if c := get(id); c.FitWidth <= 0 || c.Width < c.FitWidth-1 || c.Width > c.FitWidth+1 {
				return false
			}
		}
		return true
	})
	for id, symbol := range map[string]bool{"symbol": true, "unknown": false, "large": true} {
		if c := get(id); !c.Image || c.Symbol != symbol {
			t.Errorf("%s: image %v, an SF Symbol %v, want %v", id, c.Image, c.Symbol, symbol)
		}
	}
	if large, regular := get("large"), get("regular"); !large.Bold || large.Title != "Build" || regular.Bold {
		t.Errorf("titles: large %q semibold %v, regular semibold %v", large.Title, large.Bold, regular.Bold)
	}
	small, plain := get("large").FontSize, get("regular").FontSize
	ios.SetTextSizeForTest("UIContentSizeCategoryExtraExtraExtraLarge")
	defer ios.SetTextSizeForTest("")
	app.WaitUntil(5*time.Second, func() bool { return get("regular").FontSize > plain })
	if large := get("large"); large.FontSize <= small || !large.Bold {
		t.Errorf("with larger text the large title is %v points, semibold %v, from %v", large.FontSize, large.Bold, small)
	}
	ios.SetTextSizeForTest("")
	app.WaitUntil(5*time.Second, func() bool { return get("regular").FontSize == plain })
	roomy, flush := get("roomy"), get("flush")
	if flush.InsetEnd != 0 || roomy.InsetEnd <= 0 || flush.InsetStart != roomy.InsetStart {
		t.Errorf("insets: %v and %v flush, %v and %v else", flush.InsetStart, flush.InsetEnd, roomy.InsetStart, roomy.InsetEnd)
	}
	if got := roomy.Width - flush.Width; got < roomy.InsetEnd-1 || got > roomy.InsetEnd+1 {
		t.Errorf("a flush button is %v narrower, want the %v of its inset", got, roomy.InsetEnd)
	}
}

// TestSystemSegmentedAndProgressAreUIKits checks that core.SystemSegmented and core.SystemProgress are UIKit's controls and follow what the app says.
func TestSystemSegmentedAndProgressAreUIKits(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use iOS UIKit system controls")
	}
	var at *core.Signal[int]
	var short *core.Signal[bool]
	var done *core.Signal[float64]
	told := -1
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		at, short, done = core.NewSignal(cx, 1), core.NewSignal(cx, false), core.NewSignal(cx, 0.25)
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.Symmetric(80, 20), Gap: 20}, Children: []core.Node{
			core.SystemSegmented{TestID: "filter", Label: "Filter", Selected: at.Get, OnChange: func(i int) { told = i; at.Set(i) }, Segments: func() []core.SystemSegment {
				if short.Get() {
					return []core.SystemSegment{{Label: "All"}, {Label: "Running"}}
				}
				return []core.SystemSegment{{Label: "All"}, {Label: "Mine"}, {Label: "Failed"}}
			}},
			core.SystemProgress{TestID: "done", Value: done.Get},
		}}
	})
	get := func(id string) ios.SystemControl {
		c, _ := ios.SystemControlForTest(id)
		return c
	}
	app.WaitUntil(5*time.Second, func() bool { return get("filter").Height > 0 && get("done").Height > 0 })
	if c := get("filter"); c.Class != "UISegmentedControl" || c.Selected != 1 || !slices.Equal(c.Segments, []string{"All", "Mine", "Failed"}) || c.Height < c.FitHeight-1 {
		t.Fatalf("segmented control = %+v", c)
	}
	app.SelectTab("id:filter", 2)
	if told != 2 || get("filter").Selected != 2 {
		t.Fatalf("choosing the third segment told the app %d", told)
	}
	app.Post(func() { short.Set(true); at.Set(0); done.Set(0.5) })
	app.WaitUntil(5*time.Second, func() bool {
		c := get("filter")
		return c.Selected == 0 && slices.Equal(c.Segments, []string{"All", "Running"}) && get("done").Progress == 0.5
	})
}

// TestHeaderSymbolsStandForSystemButtons checks that a header's symbols press the system's buttons they stand for, open their menus and are disabled with them.
func TestHeaderSymbolsStandForSystemButtons(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use iOS UIKit system controls")
	}
	var wrap, off *core.Signal[bool]
	shares, choices := 0, 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		wrap, off = core.NewSignal(cx, false), core.NewSignal(cx, false)
		return core.Stack{Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.Screen{Title: "Log", TestID: "log",
			IOS: core.IOSScreenProps{HeaderRightSymbols: func() []core.HeaderSymbol {
				return []core.HeaderSymbol{{Name: "square.and.arrow.up", Label: "Share"}, {Name: "ellipsis", Label: "More"}}
			}},
			HeaderRight: core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{
				core.SystemButton{Text: "Share", TestID: "share", Disabled: off.Get, OnPress: func() { shares++ }},
				core.SystemButton{Text: "More", TestID: "more", Menu: func() []core.MenuItem {
					label := "Wrap"
					if wrap.Get() {
						label = "Unwrap"
					}
					return []core.MenuItem{{Label: label, OnSelect: func() { choices++ }}}
				}},
			}}}}}
	})
	shows := func(shareOn bool, menu string) func() bool {
		return func() bool {
			got := ios.HeaderSymbolsForTest("log")
			return len(got) == 2 && got[0].Acts && got[0].Menu == nil && got[0].Enabled == shareOn &&
				!got[1].Acts && got[1].Enabled && slices.Equal(got[1].Menu, []string{menu})
		}
	}
	app.WaitUntil(5*time.Second, shows(true, "Wrap"))
	ios.PressHeaderSymbolForTest("log", 0)
	app.WaitUntil(5*time.Second, func() bool { return shares == 1 })
	// A test presses the system's button by the app's it stands for.
	app.Press("id:share")
	app.WaitUntil(5*time.Second, func() bool { return shares == 2 })
	for want, choose := range []bool{false, true} {
		app.Press("id:more")
		app.WaitUntil(5*time.Second, func() bool { return slices.Contains(ios.ShownMenuLabelsForTest(), "Wrap") })
		if choose {
			app.ChoosePopup("Wrap")
		} else {
			app.ClosePopup()
		}
		app.WaitUntil(5*time.Second, func() bool { return len(ios.ShownMenuLabelsForTest()) == 0 })
		if choices != want {
			t.Fatalf("choosing = %v, got %d actions", choose, choices)
		}
	}
	app.Post(func() { wrap.Set(true); off.Set(true) })
	app.WaitUntil(5*time.Second, shows(false, "Unwrap"))
}

// TestHeaderButtonsStandAtTheMargin has the text of a system button at either edge of a header without glass leave no room before the bar's margin.
func TestHeaderButtonsStandAtTheMargin(t *testing.T) { testHeaderButtons(t, false) }

// TestHeaderButtonsKeepTheirRoomInGlass has them keep the room the bar's glass needs.
func TestHeaderButtonsKeepTheirRoomInGlass(t *testing.T) { testHeaderButtons(t, true) }

func testHeaderButtons(t *testing.T, glass bool) {
	t.Helper()
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use iOS UIKit system controls")
	}
	ios.SetBarGlassForTest(t, glass)
	var before *core.Signal[bool]
	na := startNav(t, func(cx *core.Scope, _ string, p *base.NavPage) {
		before = core.NewSignal(cx, false)
		button := func(id, text string) core.Node {
			return core.SystemButton{TestID: id, Text: text, Variant: core.SystemButtonPlain}
		}
		p.HeaderLeft = core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{
			core.Show{When: before.Get, Then: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Width: core.Pt(20), Height: core.Pt(20)}}
			}},
			button("start", "acme"),
		}}
		p.HeaderRight = core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{button("middle", "Sort"), button("end", "Edit")}}
	})
	insets := func(id string, start, end bool) {
		t.Helper()
		na.WaitUntil(5*time.Second, func() bool {
			c, ok := ios.SystemControlForTest(id)
			return ok && (c.InsetStart > 0) == start && (c.InsetEnd > 0) == end && c.Width > c.FitWidth-1 && c.Width < c.FitWidth+1
		})
	}
	insets("start", glass, true)
	insets("middle", true, true)
	insets("end", true, glass)
	na.do(func() { before.Set(true) })
	insets("start", true, true)
	na.do(func() { before.Set(false) })
	insets("start", glass, true)
}
