//go:build ios && !tvos && nsgotest

package ios_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// tableApp drives a page whose ui.FormList has the test ID "list".
type tableApp struct {
	*nsgotest.App
	t *testing.T
}

// startTable shows build, a page of the app, with the system's controls.
func startTable(t *testing.T, build func(cx *core.Scope) core.Node) *tableApp {
	t.Helper()
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use inset grouped UITableView for FormList")
	}
	return &tableApp{nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ui.SetAdapt(cx, ui.Adapt{System: ui.SystemAuto, Touch: ui.TouchAuto})
		return core.View{Style: core.Style{FlexGrow: 1, Background: core.ColorBackground}, Children: []core.Node{build(cx)}}
	}), t}
}

// titledPage is build's list below a large title.
func titledPage(title string, list func(cx *core.Scope, scroll *core.Ref) core.Node) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		return base.NewNav(cx, "Home").Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, _ string, _ func() int) base.NavPage {
			scroll := &core.Ref{}
			return ui.NavPage(cx, base.NavPage{Title: title, HeaderLargeTitle: true, Children: []core.Node{list(cx, scroll)}}, ui.NavHeader{Scroll: scroll})
		})
	}
}

func (a *tableApp) do(change func()) {
	a.Post(change)
	a.Settle()
}

// read runs get on the app's goroutine and returns what it says.
func read[T any](a *tableApp, get func() T) T {
	var out T
	a.do(func() { out = get() })
	return out
}

func (a *tableApp) table() ios.Table {
	a.t.Helper()
	out, ok := ios.TableForTest("list")
	if !ok {
		a.t.Fatal("no table shows")
	}
	return out
}

// wait waits for the table to be as ok says.
func (a *tableApp) wait(what string, ok func(ios.Table) bool) ios.Table {
	a.t.Helper()
	var last ios.Table
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if last = a.table(); ok(last) {
			return last
		}
	}
	a.t.Fatalf("%s: %+v", what, last)
	return last
}

func cell(t ios.Table, id string) ios.TableCell {
	for _, c := range t.Cells {
		if c.ID == id || c.Title == id {
			return c
		}
	}
	return ios.TableCell{}
}

// settingsList is a page of settings: icons on tiles, values, a switch, a select, a choice, and rows with menus and swipe actions.
type settingsList struct {
	wifi, extra *core.Signal[bool]
	theme       *core.Signal[string]
	log         []string
}

func (s *settingsList) build(cx *core.Scope, scroll *core.Ref) core.Node {
	s.wifi, s.extra, s.theme = core.NewSignal(cx, true), core.NewSignal(cx, false), core.NewSignal(cx, "Automatic")
	branch := core.NewSignal(cx, "main")
	say := func(what string) func() { return func() { s.log = append(s.log, what) } }
	choice := func(v string) core.Node {
		return ui.FormRow{Title: v, TestID: v, Role: core.RoleRadio, Accessory: ui.FormRowAccessoryCheck, Checked: func() bool { return s.theme.Get() == v }, OnPress: func() { s.theme.Set(v) }}
	}
	text := func(s string) func() string { return func() string { return s } }
	return ui.FormList{Ref: scroll, TestID: "list", Children: []core.Node{
		ui.FormSection{Children: []core.Node{
			ui.FormRow{Symbol: "airplane", Icon: lucide.Plane, TileColor: core.RGB(0xff9500), Title: "Airplane Mode", TestID: "airplane", Control: ui.Switch{Label: "Airplane Mode", TestID: "airplane-switch", Checked: func() bool { return !s.wifi.Get() }, OnChange: func(on bool) { s.wifi.Set(!on) }}},
			ui.FormRow{Symbol: "wifi", Icon: lucide.Wifi, TileColor: core.RGB(0x007aff), Title: "Wi-Fi", TestID: "wifi", Value: func() string {
				if s.wifi.Get() {
					return "Home"
				}
				return "Off"
			}, OnPress: say("wifi")},
			ui.FormRow{Symbol: "antenna.radiowaves.left.and.right", Icon: lucide.Wifi, TileColor: core.RGB(0x34c759), Title: "Cellular", Value: text("Off"), OnPress: say("cellular")},
			core.Show{When: s.extra.Get, Then: func(*core.Scope) core.Node {
				return ui.FormRow{Symbol: "personalhotspot", Icon: lucide.Wifi, TileColor: core.RGB(0x34c759), Title: "Hotspot", TestID: "hotspot", OnPress: say("hotspot")}
			}},
		}},
		ui.FormSection{Title: "Appearance", Footer: "Automatic follows the system.", Children: []core.Node{choice("Automatic"), choice("Light"), choice("Dark")}},
		ui.FormSection{Title: "Builds", Children: []core.Node{
			ui.FormRow{Symbol: "checkmark.circle.fill", Icon: lucide.CircleCheck, IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess, Title: "Fix the login page", Detail: "main · 3 minutes ago", Value: text("4:12"),
				ValueStyle: core.Style{FontVariant: core.FontTabularNums}, TestID: "build", OnPress: say("build"),
				Menu:          []core.Node{ui.MenuItem{Text: "Copy Link", Symbol: "link", OnSelect: say("copy")}, ui.MenuItem{Text: "Cancel", Symbol: "xmark", Variant: ui.MenuItemDanger, OnSelect: say("cancel")}},
				SwipeTrailing: []ui.SwipeAction{{Name: "delete", Label: "Delete", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: say("delete")}, {Name: "retry", Label: "Retry", Symbol: "arrow.clockwise", OnPress: say("retry")}}},
			ui.FormRow{Title: "Branch", TestID: "branch", Control: ui.Select[string]{TestID: "branch-select", Label: "Branch", Value: branch.Get, OnChange: branch.Set, Options: []ui.Option[string]{{Value: "main", Label: "main"}, {Value: "next", Label: "next"}}}},
			ui.FormRow{Title: "Documentation", TestID: "docs", Accessory: ui.FormRowAccessoryExternal, OnPress: say("docs")},
		}},
		ui.FormSection{Children: []core.Node{ui.FormRow{Title: "Sign Out", TestID: "out", Variant: ui.FormRowDanger, OnPress: say("out")}}},
	}}
}

// TestFormListIsUIKitsTable checks that a page of settings is an inset grouped UITableView whose cells say what its rows do, and that touches, a swipe, a menu, a switch in a row and VoiceOver's actions reach the app.
func TestFormListIsUIKitsTable(t *testing.T) {
	var s settingsList
	purple := core.RGB(0x7c3aed)
	theme := *core.DefaultTheme()
	theme.Light.Accent, theme.Dark.Accent = purple, purple
	app := startTable(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(&theme)
		return titledPage("Settings", s.build)(cx)
	})
	got := app.wait("the rows did not show", func(t ios.Table) bool { return len(t.Cells) >= 8 && cell(t, "airplane").Hosted })
	app.Screenshot("settings-light")
	if !got.InsetGrouped {
		t.Error("the table is not an inset grouped UITableView")
	}
	if c := cell(got, "wifi"); c.Title != "Wi-Fi" || c.Secondary != "Home" || !c.Image || c.Accessory != 1 || !c.Element || !c.Button || c.Label != "Wi-Fi" || c.Value != "Home" || c.Height < 44 {
		t.Errorf("Wi-Fi: %+v", c)
	}
	if c := cell(got, "build"); c.Secondary != "main · 3 minutes ago" || !c.AccessoryView || c.Height < cell(got, "wifi").Height {
		t.Errorf("build: %+v", c)
	}
	if on, off := cell(got, "Automatic"), cell(got, "Dark"); on.Accessory != 3 || on.Tint != purple || !on.Selected || off.Accessory != 0 || off.Selected {
		t.Errorf("choice: %+v, %+v", on, off)
	}
	if want := []string{"Appearance", "Builds"}; !slices.Equal(got.Headers[:min(2, len(got.Headers))], want) || !slices.Contains(got.Footers, "Automatic follows the system.") {
		t.Errorf("headers %q, footers %q", got.Headers, got.Footers)
	}

	app.Press("id:wifi")
	app.Press("id:Dark")
	app.wait("the choice did not move", func(t ios.Table) bool { return cell(t, "Dark").Accessory == 3 && cell(t, "Automatic").Accessory == 0 })
	app.Press("id:airplane-switch")
	app.wait("the value did not follow the switch", func(t ios.Table) bool { return cell(t, "wifi").Secondary == "Off" })
	if read(app, s.wifi.Get) {
		t.Error("the switch did not turn on")
	}
	app.SwipeAction("id:build", "Retry")
	app.LongPress("id:build")
	app.WaitUntil(10*time.Second, func() bool { return slices.Contains(ios.ShownMenuLabelsForTest(), "Copy Link") })
	app.Screenshot("settings-menu")
	app.ChoosePopup("Copy Link")
	app.WaitUntil(10*time.Second, func() bool { return len(ios.ShownMenuLabelsForTest()) == 0 })
	if want := []string{"wifi", "retry", "copy"}; !slices.Equal(s.log, want) {
		t.Errorf("ran %q, want %q", s.log, want)
	}
	// On a device a long press asks for the menu instead.
	if ios.OpenRowMenuForTest("list", "Wi-Fi") || !ios.OpenRowMenuForTest("list", cell(app.table(), "build").Title) {
		t.Error("a long press on a device opens the wrong menu")
	}
	app.WaitUntil(10*time.Second, func() bool { return slices.Contains(ios.ShownMenuLabelsForTest(), "Copy Link") })
	ios.DismissRowMenuForTest("list")
	app.WaitUntil(10*time.Second, func() bool { return len(ios.ShownMenuLabelsForTest()) == 0 })

	s.log = nil
	if !ios.ActivateTableRowForTest("list", "docs", "") {
		t.Error("VoiceOver's double tap did nothing")
	}
	// VoiceOver touches a control that a touch alone works.
	for _, id := range []string{"airplane", "branch"} {
		if c := cell(app.table(), id); c.TouchX < c.Width-80 || c.TouchX > c.Width-20 {
			t.Errorf("VoiceOver touches %s at %v of %v", id, c.TouchX, c.Width)
		}
	}
	ios.SetAccessibilityOnForTest(true)
	t.Cleanup(func() { ios.SetAccessibilityOnForTest(false) })
	app.WaitUntil(5*time.Second, func() bool { return slices.Contains(cell(app.table(), "build").Actions, "Retry") })
	if !ios.ActivateTableRowForTest("list", "build", "Retry") {
		t.Error("VoiceOver's action did nothing")
	}
	app.Settle()
	if want := []string{"docs", "retry"}; !slices.Equal(s.log, want) {
		t.Errorf("VoiceOver ran %q, want %q", s.log, want)
	}

	before := app.table()
	app.do(func() { s.extra.Set(true) })
	after := app.wait("the row that came does not show", func(t ios.Table) bool { return cell(t, "hotspot").Title == "Hotspot" })
	if a, b := cell(before, "wifi"), cell(after, "wifi"); a.Cell != b.Cell || a.Row != b.Row {
		t.Error("a row that stayed changed its cell")
	}
}

// TestFormListLooks shows the page of settings in dark mode, right to left and in large text.
func TestFormListLooks(t *testing.T) {
	var s settingsList
	var scope *core.Scope
	app := startTable(t, func(cx *core.Scope) core.Node {
		scope = cx
		return titledPage("Settings", s.build)(cx)
	})
	light := app.wait("the rows did not show", func(t ios.Table) bool { return len(t.Cells) >= 8 })
	app.do(func() { scope.SetAppearance(core.AppearanceDark) })
	app.wait("the cells are not dark", func(t ios.Table) bool { return cell(t, "wifi").Dark })
	app.Screenshot("settings-dark")
	app.do(func() { scope.SetAppearance(core.AppearanceSystem) })

	app.do(func() { scope.SetLocale("ar") })
	app.wait("the titles are not on the right", func(t ios.Table) bool { return cell(t, "wifi").TitleRight && !cell(light, "wifi").TitleRight })
	app.Screenshot("settings-rtl")
	app.do(func() { scope.SetLocale("en") })

	ios.SetTextSizeForTest("UIContentSizeCategoryAccessibilityLarge")
	t.Cleanup(func() { ios.SetTextSizeForTest("") })
	app.wait("the rows did not grow with the text", func(t ios.Table) bool {
		was, now := cell(light, "wifi"), cell(t, "wifi")
		return now.FontSize > was.FontSize*1.5 && now.Height > was.Height*1.2
	})
	app.Screenshot("settings-large-text")
}

type buildDay struct {
	name string
	rows []int
}

// days are n days of 20 builds, from build from on.
func days(from, n int) []buildDay {
	out := make([]buildDay, n)
	for d := range out {
		out[d].name = fmt.Sprintf("Day %d", from/20+d)
		for i := range 20 {
			out[d].rows = append(out[d].rows, from+d*20+i)
		}
	}
	return out
}

// TestFormListReusesCells checks a list of a thousand rows grouped by day: UIKit makes a screen of cells, a key far down is scrolled to, more is loaded at the end, and rows that come, go and change while the user scrolls neither move the list nor lose what they say.
func TestFormListReusesCells(t *testing.T) {
	var ref *core.Ref
	var scope *core.Scope
	var list *core.Signal[[]buildDay]
	var state *core.Signal[string]
	var loading, refreshing *core.Signal[bool]
	loads, refreshes := 0, 0
	app := startTable(t, titledPage("Builds", func(cx *core.Scope, scroll *core.Ref) core.Node {
		scope, ref, list, state, loading, refreshing = cx, scroll, core.NewSignalFunc(cx, days(0, 50), nil), core.NewSignal(cx, "running"), core.NewSignal(cx, false), core.NewSignal(cx, false)
		return ui.FormList{Ref: scroll, TestID: "list", OnRefresh: func() { refreshes++; refreshing.Set(true) }, Refreshing: refreshing.Get, OnLoadMore: func() { loads++; loading.Set(true) }, LoadingMore: loading.Get, Children: []core.Node{
			core.Each(list.Get, func(d buildDay) string { return d.name }, func(_ *core.Scope, d func() buildDay, _ func() int) core.Node {
				return ui.FormSection{TitleFunc: func() string { return d().name }, Children: []core.Node{
					core.Each(func() []int { return d().rows }, func(i int) int { return i }, func(_ *core.Scope, i func() int, _ func() int) core.Node {
						return ui.FormRow{TitleFunc: func() string { return fmt.Sprint("Build ", i()) }, DetailFunc: state.Get, Symbol: "checkmark.circle.fill", Icon: lucide.CircleCheck, IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess,
							Value: func() string { return "1:02" }, ValueStyle: core.Style{FontVariant: core.FontTabularNums}, OnPress: func() {}}
					}),
				}}
			}),
		}}
	}))
	top := app.wait("the rows did not show", func(t ios.Table) bool { return len(t.Cells) > 5 })
	app.Screenshot("builds")
	if top.Made > 40 || loads != 0 {
		t.Errorf("%d cells made, loaded more %d times at the start", top.Made, loads)
	}
	app.do(func() { ref.RevealKey(610, core.RevealOptions{Vertical: core.ScrollAlignCenter}) })
	there := app.wait("the row did not show", func(t ios.Table) bool { return cell(t, "Build 610").Title != "" })
	if c := cell(there, "Build 610"); c.Y+c.Height/2-there.OffsetY < there.Height*0.3 || c.Y+c.Height/2-there.OffsetY > there.Height*0.8 {
		t.Errorf("the row shows %v below the top of %v", c.Y-there.OffsetY, there.Height)
	}
	if there.Made > 60 {
		t.Errorf("%d cells made for a screen of %d", there.Made, len(there.Cells))
	}

	// The rows change, and others come above and below, as the finger scrolls.
	var said string
	var ran atomic.Int32
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(60 * time.Millisecond):
			}
			scope.Post(func() {
				ran.Add(1)
				said = fmt.Sprint("running ", i)
				state.Set(said)
				more := days(0, 50)
				more[49].rows = append(more[49].rows, 2000+i)
				list.Set(more)
			})
		}
	}()
	var during int32
	for range 4 {
		was := ran.Load()
		app.Drag("id:list", core.Point{Y: -60}, core.Point{Y: -120}, core.Point{Y: -180}, core.Point{Y: -240})
		during += ran.Load() - was
	}
	if during < 4 {
		t.Errorf("the rows changed %d times as the finger scrolled", during)
	}
	close(stop)
	<-stopped
	app.Settle()
	now := app.wait("a cell kept what its row said before", func(t ios.Table) bool {
		return !slices.ContainsFunc(t.Cells, func(c ios.TableCell) bool { return c.Secondary != said })
	})
	if now.OffsetY < there.OffsetY+500 {
		t.Errorf("four drags took the list from %v to %v", there.OffsetY, now.OffsetY)
	}

	// Rows that come far above leave those that show where they are.
	var first ios.TableCell
	for _, c := range now.Cells {
		if c.Y > now.OffsetY+now.InsetTop && first.Title == "" {
			first = c
		}
	}
	app.do(func() {
		more := days(0, 50)
		more[0].rows = append([]int{5001, 5002, 5003}, more[0].rows...)
		list.Set(more)
	})
	after := app.wait("the row left", func(t ios.Table) bool { return cell(t, first.Title).Title != "" })
	if was, is := first.Y-now.OffsetY, cell(after, first.Title).Y-after.OffsetY; is < was-2 || is > was+2 {
		t.Errorf("rows that came above moved %s from %v to %v", first.Title, was, is)
	}

	if loads != 0 {
		t.Errorf("loaded more %d times in the middle", loads)
	}
	app.do(func() { ref.RevealKey(999, core.RevealOptions{Vertical: core.ScrollAlignEnd}) })
	app.WaitUntil(5*time.Second, func() bool { return loads == 1 })
	app.do(func() { list.Set(days(0, 100)); loading.Set(false) })
	app.wait("the next page does not show", func(t ios.Table) bool { return t.ContentHeight > now.ContentHeight*1.5 })
	if loads != 1 {
		t.Errorf("loaded more %d times", loads)
	}

	// A page is loading, so the jump does not load another, whose spinner would come below it.
	app.do(func() { loading.Set(true) })
	app.do(func() { ref.ScrollToEnd(false) })
	if end := app.table(); end.OffsetY < end.ContentHeight+end.InsetBottom-end.Height-1 {
		t.Errorf("a jump to the end stopped at %v of %v", end.OffsetY, end.ContentHeight+end.InsetBottom-end.Height)
	}
	app.do(func() { ref.ScrollTo(core.Point{Y: -1000}, false) })
	// The inset is a third of a point under a bar that ends at one, as before iOS 26, which a float32 rounds.
	if top := app.table(); math.Abs(top.OffsetY+top.InsetTop) > 0.01 {
		t.Errorf("a jump to the top stopped at %v below %v", top.OffsetY, top.InsetTop)
	}
	if nsgotest.Target() == "ios_simulator" {
		app.Drag("id:list", core.Point{Y: 150}, core.Point{Y: 350})
	} else {
		// A physical iPhone's scripted touches do not pull a list past its edge.
		ios.PullTableForTest("list")
	}
	app.wait("the refresh control does not spin", func(t ios.Table) bool { return t.Refreshing })
	app.do(func() { refreshing.Set(false) })
	app.wait("the refresh control spins on", func(t ios.Table) bool { return !t.Refreshing })
	if refreshes != 1 {
		t.Errorf("refreshed %d times", refreshes)
	}
}

// TestFormListHoldsViews checks the views in a list's rows: a field keeps the focus and its text as the rows around it come, go and change, a view that grows makes its row taller, and it is as wide as the card.
func TestFormListHoldsViews(t *testing.T) {
	var text, note *core.Signal[string]
	var lines *core.Signal[int]
	var more *core.Signal[bool]
	var ref *core.Ref
	pressed, blurs := 0, 0
	app := startTable(t, titledPage("Start a build", func(cx *core.Scope, scroll *core.Ref) core.Node {
		text, note, lines, more = core.NewSignal(cx, ""), core.NewSignal(cx, "none"), core.NewSignal(cx, 3), core.NewSignal(cx, false)
		ref = scroll
		return ui.FormList{Ref: scroll, TestID: "list", Children: []core.Node{
			ui.FormSection{Title: "Log", Children: []core.Node{
				core.Func(func(cx *core.Scope) core.Node {
					margin := ui.FormRowMargin(cx)
					return core.View{TestID: "log", StyleFunc: func() core.Style { return core.Style{Padding: core.Symmetric(12, margin())} }, Children: []core.Node{core.Text{TestID: "log-text", Style: core.Style{FontFamily: core.FontMonospace, FontSize: 13, Color: core.ColorText},
						ContentFunc: func() string { return strings.TrimSpace(strings.Repeat("ld: symbol not found\n", lines.Get())) }}}}
				}),
				ui.FormRow{Title: "Whole log", OnPress: func() {}},
			}},
			ui.FormSection{Title: "Build", Children: []core.Node{
				ui.FormRow{Title: "Note", Value: note.Get, TestID: "note"},
				core.Show{When: more.Get, Then: func(*core.Scope) core.Node { return ui.FormRow{Title: "Came", TestID: "came"} }},
				ui.FormField{Title: "Branch", Input: base.Input{TestID: "field", AutoCapitalize: core.AutoCapitalizeNone, NoAutoCorrect: true, Value: text.Get, OnBlur: func() { blurs++ }, OnChange: func(v string) { text.Set(v); note.Set(v) }}},
			}},
			ui.Button{Text: "Start", TestID: "start", Variant: ui.ButtonPrimary, Size: ui.SizeLarge, OnPress: func() { pressed++ }},
			ui.Spinner{TestID: "spinner", Label: "Loading"},
		}}
	}))
	got := app.wait("the rows did not show", func(t ios.Table) bool { return cell(t, "note").Title != "" && t.Cells[0].Hosted })
	// The field's title and the log start where the cells' titles do, whatever this iPhone's margin.
	want := cell(got, "note").X + cell(got, "note").TitleX
	for _, text := range []string{"text:Branch", "id:log-text"} {
		app.WaitUntil(5*time.Second, func() bool { return math.Abs(float64(app.Find(text).Bounds().Origin.X)-want) < 1 })
	}
	app.Screenshot("form")
	card := got.Cells[0]
	if log := app.Find("id:log").Bounds(); float64(log.Size.Width) < card.Width-1 || float64(log.Size.Width) > card.Width+1 || float64(log.Size.Height) < card.Height-1 {
		t.Errorf("the log is %v in a card of %v by %v", log.Size, card.Width, card.Height)
	}
	app.do(func() { lines.Set(8) })
	app.wait("the row did not grow with its view", func(t ios.Table) bool { return t.Cells[0].Height > card.Height+50 })

	app.Focus("id:field")
	app.Type("id:field", "ma")
	app.do(func() { more.Set(true) })
	app.wait("the row does not show", func(t ios.Table) bool { return cell(t, "came").Title != "" })
	app.Type("id:field", "in")
	app.do(func() { more.Set(false) })
	typed := read(app, text.Get)
	if typed != "main" || blurs != 0 {
		t.Errorf("typed %q, and the field lost the focus %d times", typed, blurs)
	}
	app.wait("the value did not follow the field", func(t ios.Table) bool { return cell(t, "note").Secondary == typed })
	app.Screenshot("form-typed")
	// The software keyboard covers the button on a phone as tall as an iPhone 16, where the press would type a letter.
	app.do(func() { ref.ScrollToEnd(false) })
	app.Press("id:start")
	if pressed != 1 {
		t.Errorf("the button on the page's background ran %d times", pressed)
	}
	if spins, w, h := ios.SpinnerForTest("spinner"); !spins || w < 15 || h < 15 {
		t.Errorf("the spinner spins %v at %v by %v", spins, w, h)
	}
}

// TestFormListRowsFitLongTexts checks that a row with a control is as tall as all lines of its title and the text below it, when it first shows and after its control grew.
func TestFormListRowsFitLongTexts(t *testing.T) {
	var wide *core.Signal[bool]
	const first = "packsmith-0.2.0-windows-x64-setup.exe"
	app := startTable(t, titledPage("Build", func(cx *core.Scope, scroll *core.Ref) core.Node {
		wide = core.NewSignal(cx, false)
		var rows []core.Node
		for i := range 12 {
			rows = append(rows, ui.FormRow{Icon: lucide.Package, Symbol: "shippingbox", IconVariant: ui.FormRowIconPlain, Title: first + strings.Repeat("x", i), TestID: fmt.Sprintf("row-%d", i), Detail: "20.8 MB",
				Control: core.Show{When: func() bool { return true }, Then: func(*core.Scope) core.Node {
					return ui.Button{TextFunc: func() string {
						if wide.Get() {
							return "Download"
						}
						return "Open"
					}, Variant: ui.ButtonTinted, Size: ui.SizeSmall}
				}}})
		}
		return ui.FormList{Ref: scroll, TestID: "list", Children: []core.Node{ui.FormSection{Title: "Packages", Children: rows}}}
	}))
	whole := func(t ios.Table) bool {
		return len(t.Cells) > 3 && !slices.ContainsFunc(t.Cells, func(c ios.TableCell) bool { return c.TextCut })
	}
	app.wait("a row cuts its texts", whole)
	app.Screenshot("long-texts")
	app.do(func() { wide.Set(true) })
	app.wait("a row cuts its texts beside a wider control", whole)
	app.Screenshot("long-texts-wider")
}

// TestFormListIsFreed checks that UIKit frees a list, its data source and its cells once the page leaves, whatever its blocks and delegates keep.
func TestFormListIsFreed(t *testing.T) {
	var shows *core.Signal[bool]
	app := startTable(t, func(cx *core.Scope) core.Node {
		shows = core.NewSignal(cx, true)
		return core.Show{When: shows.Get, Then: func(cx *core.Scope) core.Node {
			var s settingsList
			return s.build(cx, &core.Ref{})
		}}
	})
	for range 3 {
		app.wait("the rows did not show", func(t ios.Table) bool { return len(t.Cells) >= 8 && cell(t, "airplane").Hosted })
		app.SwipeAction("id:build", "Retry")
		app.do(func() { shows.Set(false) })
		app.WaitUntil(10*time.Second, func() bool { tables, cells := ios.LiveTablesForTest(); return tables == 0 && cells == 0 })
		app.do(func() { shows.Set(true) })
	}
}

// TestFormListIconFollowsState checks that a cell's icon comes and changes with SymbolFunc and IconColorFunc without moving the title, and that DetailMaxLines keeps a long detail to its lines.
func TestFormListIconFollowsState(t *testing.T) {
	var symbol *core.Signal[string]
	var color *core.Signal[core.Color]
	app := startTable(t, titledPage("Builds", func(cx *core.Scope, scroll *core.Ref) core.Node {
		symbol, color = core.NewSignal(cx, ""), core.NewSignal(cx, core.Color(0))
		row := func(id string, tile core.Color, lines int) core.Node {
			r := ui.FormRow{Title: "Build", TestID: id, Detail: strings.Repeat("feature/", 32), DetailMaxLines: lines, SymbolFunc: symbol.Get, IconColorFunc: color.Get, TileColor: tile, OnPress: func() {}}
			if tile == 0 {
				r.IconVariant = ui.FormRowIconPlain
			}
			return r
		}
		return ui.FormList{Ref: scroll, TestID: "list", Children: []core.Node{ui.FormSection{Children: []core.Node{row("plain", 0, 1), row("tile", core.RGB(0x007aff), 1), row("whole", 0, 0)}}}}
	}))
	got := app.wait("the rows did not show", func(t ios.Table) bool { return len(t.Cells) == 3 })
	if whole := cell(got, "whole").Height; cell(got, "plain").Height > 80 || whole < 2*cell(got, "plain").Height {
		t.Errorf("a detail of one line makes a row %v tall, and the whole one %v", cell(got, "plain").Height, whole)
	}
	for _, id := range []string{"plain", "tile"} {
		if !cell(got, id).Image {
			t.Errorf("%s keeps no room for its icon", id)
		}
	}
	app.do(func() { symbol.Set("xmark.circle.fill"); color.Set(core.RGB(0xff3b30)) })
	app.Screenshot("icon-state")
	if now := cell(app.table(), "plain"); now.Height != cell(got, "plain").Height || now.TitleX < cell(got, "plain").TitleX-4 || now.TitleX > cell(got, "plain").TitleX+4 {
		t.Errorf("the icon moved the title from %v to %v", cell(got, "plain").TitleX, now.TitleX)
	}
}

// TestFormListRowsWithViewsLeave replaces rows that show views, a view of their own and a control, with others as data loads, and checks that the table lays out while UIKit animates their cells away, whose views the core has deleted by then.
func TestFormListRowsWithViewsLeave(t *testing.T) {
	var page *core.Signal[int]
	app := startTable(t, titledPage("Builds", func(cx *core.Scope, scroll *core.Ref) core.Node {
		page = core.NewSignal(cx, 0)
		return ui.FormList{Ref: scroll, TestID: "list", Children: []core.Node{ui.FormSection{Children: []core.Node{
			core.Dynamic(func(*core.Scope) core.Node {
				var out core.Group
				n := page.Get()
				for i := range 3 + n%2 {
					id := fmt.Sprint(n, "-", i)
					out = append(out, core.View{TestID: "log" + id, Style: core.Style{Padding: core.Symmetric(12, 16)}, Children: []core.Node{core.Text{Content: "Log " + id}}},
						ui.FormRow{Title: "Row " + id, Control: ui.Switch{Label: id, Checked: func() bool { return true }, OnChange: func(bool) {}}})
				}
				return out
			}),
			ui.FormRow{Title: "Whole log"},
		}}}}
	}))
	app.wait("the rows did not show", func(t ios.Table) bool { return cell(t, "Row 0-1").Hosted })
	stop, stopped := make(chan struct{}), make(chan int)
	go func() {
		most := 0
		for {
			select {
			case <-stop:
				stopped <- most
				return
			case <-time.After(5 * time.Millisecond):
				most = max(most, ios.LayTableOutForTest("list"))
			}
		}
	}()
	for n := range 6 {
		app.do(func() { page.Set(n + 1) })
		time.Sleep(100 * time.Millisecond)
	}
	close(stop)
	if most := <-stopped; most > 0 {
		t.Errorf("%d cells held views the core had deleted", most)
	}
	app.wait("the last rows do not show", func(t ios.Table) bool { return cell(t, "Row 6-1").Hosted && len(t.Cells) == 7 })
}
