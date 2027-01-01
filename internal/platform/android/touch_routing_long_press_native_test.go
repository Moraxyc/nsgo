//go:build android && nsgotest

package android

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/dragdrop"
	"github.com/nsgo-dev/nsgo/base/editor"
	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// longPressPage is a page of a vertical scroll view whose content is taller than any screen, and how far it scrolled.
type longPressPage struct {
	*nsgotest.App
	t       *testing.T
	ref     core.Ref
	scrolls chan core.Points
}

func openLongPressPage(t *testing.T, children ...core.Node) *longPressPage {
	p := &longPressPage{t: t, scrolls: make(chan core.Points, 1024)}
	p.App = nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{Ref: &p.ref, TestID: "page", HideIndicator: true, Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			OnScroll: func(e core.ScrollEvent) { p.scrolls <- e.Offset.Y },
			Children: append(children, core.View{Style: core.Style{Height: core.Pt(3000)}})}
	})
	return p
}

// scrolled returns whether the page moved since the last call, as of the last step, which settled.
func (p *longPressPage) scrolled() bool {
	moved := false
	for {
		select {
		case y := <-p.scrolls:
			moved = moved || y > 1
		default:
			return moved
		}
	}
}

// motion sends the platform a step of a finger at at, after the last by its own clock, without waiting for what it sets off as a Finger does: a case settles once before the finger lifts and once after, not at each step.
func (p *longPressPage) motion(action int, at core.Point, after time.Duration) {
	p.t.Helper()
	op := map[string]any{"op": "motion", "action": action, "pointers": []pointer{{0, at.X, at.Y}}}
	if action != actionDown {
		op["after"] = after.Milliseconds()
	}
	if err := testhost.Current().(*host).live.do(op); err != nil {
		p.t.Fatal(err)
	}
}

// drag puts a finger down at at in id, moves it by tremble at once, rests it for hold, then moves it by each of by, and returns where it is.
func (p *longPressPage) drag(id string, at, tremble core.Point, hold time.Duration, by ...core.Point) core.Point {
	p.t.Helper()
	b := p.Find("id:" + id).Bounds()
	at.X, at.Y = at.X+b.Origin.X, at.Y+b.Origin.Y
	p.motion(actionDown, at, 0)
	if tremble != (core.Point{}) {
		at.X, at.Y = at.X+tremble.X, at.Y+tremble.Y
		p.motion(actionMove, at, 16*time.Millisecond)
	}
	if hold > 0 {
		time.Sleep(hold) // the platform's time
		p.Advance(hold)  // and the app's
	}
	for _, d := range by {
		at.X, at.Y = at.X+d.X, at.Y+d.Y
		p.motion(actionMove, at, 16*time.Millisecond)
	}
	// Rested there, it lifts from a scroll without a glide.
	p.motion(actionMove, at, 100*time.Millisecond)
	p.Settle()
	return at
}

func (p *longPressPage) lift(at core.Point) {
	p.motion(actionUp, at, 16*time.Millisecond)
	p.Settle()
}

// top puts the page and the scroll views of refs back at their start.
func (p *longPressPage) top(refs ...*core.Ref) {
	p.Post(func() {
		for _, ref := range append(refs, &p.ref) {
			ref.ScrollTo(core.Point{}, false)
		}
	})
	p.Settle()
	p.scrolled()
}

const (
	// longPressHold is past the platform's own delay.
	longPressHold = 600 * time.Millisecond
	// shortDelay is the DelayLongPress of what the tests hold, and shortHold past it. What they swipe keeps the platform's delay, which no slow emulator reaches between a finger's down and its first move.
	shortDelay = 150 * time.Millisecond
	shortHold  = 250 * time.Millisecond
)

// TestTouchRoutingLongPressKeepsAQuickMove moves a finger at once far past the touch slop after a long press, in a page's scroll view and in a horizontal one inside it: a responder that claims there keeps the finger, while a quick swipe, and a long press of what claims nothing, still scroll.
func TestTouchRoutingLongPressKeepsAQuickMove(t *testing.T) {
	heard := make(chan string, 64)
	held := false
	pad := func(id string, width core.Points, delay time.Duration) core.Node {
		return core.View{TestID: id, DelayLongPress: delay, Style: core.Style{Width: core.Pt(width), Height: core.Pt(120)},
			OnPressDown: func(core.PressEvent) { held = false },
			OnLongPress: func(core.PressEvent) { held = true },
			Responder: &core.Responder{Claims: []core.TouchClaim{{OnMove: true, Ask: func(core.ResponderEvent) bool { return held }}},
				OnGrant: func(core.ResponderEvent) { heard <- "grant" }, OnMove: func(core.ResponderEvent) { heard <- "move" },
				OnRelease: func(core.ResponderEvent) { heard <- "release" }, OnTerminate: func(core.ResponderEvent) { heard <- "terminate" }}}
	}
	across := make(chan core.Points, 1024)
	var sideways core.Ref
	p := openLongPressPage(t, pad("upright", 300, 0),
		core.Scroll{Ref: &sideways, Horizontal: true, Style: core.Style{Height: core.Pt(120)}, OnScroll: func(e core.ScrollEvent) { across <- e.Offset.X },
			Children: []core.Node{pad("nested", 180, shortDelay), pad("nested slow", 1500, 0)}},
		core.View{TestID: "plain", DelayLongPress: shortDelay, Style: core.Style{Width: core.Pt(300), Height: core.Pt(120)}, OnLongPress: func(core.PressEvent) {}})
	said := func() string {
		var out []string
		for {
			select {
			case s := <-heard:
				if s != "move" || len(out) == 0 || out[len(out)-1] != "move" {
					out = append(out, s)
				}
			default:
				return strings.Join(out, " ")
			}
		}
	}
	up, left := core.Point{Y: -40}, core.Point{X: -40}
	const kept = "grant move release"
	for _, c := range []struct {
		name, id     string
		hold         time.Duration
		by           core.Point
		want         string
		page, inside bool
	}{
		{"held then up", "upright", longPressHold, up, kept, false, false},
		{"held then up, nested", "nested", shortHold, up, kept, false, false},
		{"held then left, nested", "nested", shortHold, left, kept, false, false},
		{"held plain view then up", "plain", shortHold, up, "", true, false},
		{"swiped up", "upright", 0, up, "", true, false},
		{"swiped up, nested", "nested slow", 0, up, "", true, false},
		{"swiped left, nested", "nested slow", 0, left, "", false, true},
	} {
		p.lift(p.drag(c.id, core.Point{X: 150, Y: 100}, core.Point{}, c.hold, c.by, c.by))
		page := p.scrolled()
		inside := false
		for more := true; more; {
			select {
			case x := <-across:
				inside = inside || x > 1
			default:
				more = false
			}
		}
		if got := said(); got != c.want || page != c.page || inside != c.inside {
			t.Errorf("%s: heard %q, page scrolled %v, nested scrolled %v; want %q, %v, %v", c.name, got, page, inside, c.want, c.page, c.inside)
		}
		if !page && !inside {
			continue
		}
		p.top(&sideways)
		for len(across) > 0 {
			<-across
		}
	}
}

// sweepLine is a line of the texts the tests below sweep, of the same words so that a point finds them in each.
const sweepLine = "alpha beta gamma delta\n"

var (
	sweepText  = strings.TrimSuffix(strings.Repeat(sweepLine, 4), "\n")
	sweepStyle = core.Style{Height: core.Pt(150), FontSize: 20}
)

// sweepUp holds a finger on a word of id's third line and moves it up at once far past the touch slop: the selection grows over the lines, and neither the text nor the page scrolls.
func (p *longPressPage) sweepUp(id string, selected chan string) {
	p.t.Helper()
	p.scrolled()
	for len(selected) > 0 {
		<-selected
	}
	p.lift(p.drag(id, core.Point{X: 20, Y: 70}, core.Point{}, longPressHold, core.Point{Y: -30}, core.Point{Y: -30}))
	moved, last := p.scrolled(), ""
	for len(selected) > 0 {
		last = <-selected
	}
	p.t.Logf("%s: selected %q, page scrolled %v", id, last, moved)
	// The first move alone passes one line's end.
	if strings.Count(last, "\n") < 2 || moved {
		p.t.Errorf("%s: selected %q, page scrolled %v; want what both moves passed and a still page", id, last, moved)
	}
}

// TestTouchRoutingLongPressSweepsTextQuickly sweeps on quickly from a long press in a page's code editor, rich editor and selectable text.
func TestTouchRoutingLongPressSweepsTextQuickly(t *testing.T) {
	session, err := richeditor.NewSession(richeditor.SessionConfig{
		Extensions: richeditor.StarterKit(richeditor.StarterOptions{}), Markdown: strings.ReplaceAll(sweepText, "\n", "  \n")})
	if err != nil {
		t.Fatal(err)
	}
	selected := make(chan string, 256)
	at := func(p editor.Position) int { return min(p.Line*len(sweepLine)+p.Column, len(sweepText)) }
	p := openLongPressPage(t,
		editor.Editor{DefaultValue: sweepText, Style: sweepStyle, OnSelectionChange: func(s []editor.Selection) {
			from, to := at(s[0].Anchor), at(s[0].Head)
			selected <- sweepText[min(from, to):max(from, to)]
		}},
		core.View{Style: sweepStyle, Children: []core.Node{richeditor.View{Editor: session, OnSelectionChange: func(s richeditor.Selection) {
			selected <- session.State().Doc.TextBetween(s.From(), s.To(), "\n", "\n")
		}}}},
		core.View{TestID: "area", Selectable: true, OnTextSelection: func(e core.TextSelection) { selected <- e.Text },
			Children: []core.Node{core.Text{Content: sweepText, Style: sweepStyle}}})
	for _, id := range []string{"editor-text", "rich-editor-content", "area"} {
		p.sweepUp(id, selected)
	}
}

// TestTouchRoutingLongPressSweepsAnInputQuickly does the same in a multiline Input, whose platform view selects itself.
func TestTouchRoutingLongPressSweepsAnInputQuickly(t *testing.T) {
	selected := make(chan string, 256)
	p := openLongPressPage(t, core.Input{TestID: "input", Multiline: true, DefaultValue: sweepText, Style: sweepStyle,
		OnSelectionChange: func(r core.TextRange) { selected <- sweepText[min(r.Start, r.End):max(r.Start, r.End)] }})
	p.sweepUp("input", selected)
}

// TestTouchRoutingHeldSourceKeepsAQuickMove moves a finger at once far past the touch slop after it held a drag source, which hears no long press of the platform's: the source drags until the finger lifts, whatever scrolls around it or in it, and what it holds keeps its presses and responders. An app's own view with a hold does as the source, and a finger that stopped a glide holds nothing.
func TestTouchRoutingHeldSourceKeepsAQuickMove(t *testing.T) {
	heard := make(chan string, 64)
	across, within := make(chan core.Points, 1024), make(chan core.Points, 1024)
	size := func(w, h core.Points) core.Style { return core.Style{Width: core.Pt(w), Height: core.Pt(h)} }
	source := func(id string, st core.Style, delay time.Duration, children ...core.Node) core.Node {
		return dragdrop.Source{Activation: dragdrop.AfterLongPress, Data: func() any { return id }, View: core.View{TestID: id, DelayLongPress: delay, Style: st, Children: children},
			OnStart: func(any) { heard <- "start " + id }, OnEnd: func(dragdrop.Result) { heard <- "end" }}
	}
	var sideways, list, across2, zoomed, slowList core.Ref
	lists := func(e core.ScrollEvent) { within <- max(e.Offset.X, e.Offset.Y) }
	p := openLongPressPage(t, dragdrop.Area{Children: []core.Node{
		source("card", size(300, 120), shortDelay, core.View{TestID: "button", Style: size(300, 60), OnPress: func(core.PressEvent) { heard <- "press" }}),
		core.Scroll{Ref: &sideways, Horizontal: true, Style: core.Style{Height: core.Pt(120)}, OnScroll: func(e core.ScrollEvent) { across <- e.Offset.X },
			Children: []core.Node{source("tile", size(180, 120), shortDelay), source("slow tile", size(1500, 120), 0)}},
		source("slow card", size(300, 60), 0),
		source("outer", size(300, 120), shortDelay, source("inner", size(300, 60), shortDelay),
			core.Scroll{Ref: &list, TestID: "list", Style: size(300, 60), OnScroll: lists,
				Children: []core.Node{core.View{TestID: "row", Style: size(200, 600), OnPress: func(core.PressEvent) { heard <- "press" }}}}),
		source("lists", size(300, 120), shortDelay,
			core.Scroll{Ref: &across2, TestID: "sideways", Horizontal: true, Style: size(300, 60), OnScroll: lists, Children: []core.Node{core.View{Style: size(900, 60)}}},
			core.Scroll{Ref: &zoomed, TestID: "zoomed", MaxZoomScale: 3, Style: size(300, 60), OnScroll: lists, Children: []core.Node{core.View{Style: size(300, 600)}}}),
		source("slow lists", size(300, 60), 0,
			core.Scroll{Ref: &slowList, TestID: "slow list", Style: size(300, 60), OnScroll: lists, Children: []core.Node{core.View{Style: size(300, 600)}}}),
		source("holds a grip", size(300, 60), shortDelay, core.View{TestID: "grip", Style: size(300, 60), Responder: &core.Responder{Keep: true, Claims: []core.TouchClaim{{}},
			OnGrant: func(core.ResponderEvent) { heard <- "grip" }, OnRelease: func(core.ResponderEvent) { heard <- "let go" }}}),
		core.View{Style: size(300, 60), DelayLongPress: shortDelay,
			Responder: &core.Responder{Claims: []core.TouchClaim{{OnMove: true}},
				OnGrant: func(core.ResponderEvent) { heard <- "own" }, OnRelease: func(core.ResponderEvent) { heard <- "own ends" }},
			Children: []core.Node{core.Scroll{TestID: "own list", Style: size(300, 60), OnScroll: lists, Children: []core.Node{core.View{Style: size(300, 600)}}}}},
		source("below", size(300, 2000), 0),
	}})
	moved := func(offsets chan core.Points) bool {
		out := false
		for len(offsets) > 0 {
			out = <-offsets > 1 || out
		}
		return out
	}
	up, left := core.Point{Y: -40}, core.Point{X: -40}
	drags := func(id string) string { return "start " + id + " lift end" }
	for _, c := range []struct {
		name, id string
		y        core.Points
		tremble  core.Points
		hold     time.Duration
		by       core.Point
		want     string
		scrolls  string
	}{
		{"held then up", "card", 110, 0, shortHold, up, drags("card"), ""},
		{"held by its button then up", "button", 50, 0, shortHold, up, drags("card"), ""},
		{"its button held and let go", "button", 50, 0, shortHold, core.Point{}, "lift press", ""},
		{"trembled by 5", "card", 110, 5, shortHold, up, drags("card"), ""},
		{"trembled by 7", "card", 110, 7, shortHold, up, drags("card"), ""},
		{"moved by 12", "slow card", 50, 12, shortHold, up, "lift", "page"},
		{"swiped up", "slow card", 50, 0, 0, up, "lift", "page"},
		{"in a sideways list, held then up", "tile", 100, 0, shortHold, up, drags("tile"), ""},
		{"in a sideways list, held then left", "tile", 100, 0, shortHold, left, drags("tile"), ""},
		{"in a sideways list, swiped up", "slow tile", 100, 0, 0, up, "lift", "page"},
		{"source in a source, held then up", "inner", 50, 0, shortHold, up, drags("inner"), ""},
		{"list in a source, held then up", "list", 50, 0, shortHold, up, drags("outer"), ""},
		{"list in a source, held by a row then up", "row", 50, 0, shortHold, up, drags("outer"), ""},
		{"list in a source, its row held and let go", "row", 50, 0, shortHold, core.Point{}, "lift press", ""},
		{"list in a source, swiped up", "slow list", 50, 0, 0, up, "lift", "list"},
		{"sideways list in a source, held then left", "sideways", 50, 0, shortHold, left, drags("lists"), ""},
		{"zoomable view in a source, held then up", "zoomed", 50, 0, shortHold, up, drags("lists"), ""},
		{"responder in a source, held then up", "grip", 50, 0, shortHold, up, "grip lift let go", ""},
		{"list in the app's own view, held then up", "own list", 50, 0, shortHold, up, "own lift own ends", ""},
		{"in a sideways list, swiped left", "slow tile", 100, 0, 0, left, "lift", "across"},
	} {
		at := p.drag(c.id, core.Point{X: 150, Y: c.y}, core.Point{Y: -c.tremble}, c.hold, c.by, c.by)
		heard <- "lift"
		p.lift(at)
		var scrolls []string
		if p.scrolled() {
			scrolls = append(scrolls, "page")
		}
		if moved(across) {
			scrolls = append(scrolls, "across")
		}
		if moved(within) {
			scrolls = append(scrolls, "list")
		}
		var said []string
		for len(heard) > 0 {
			said = append(said, <-heard)
		}
		if got, s := strings.Join(said, " "), strings.Join(scrolls, " "); got != c.want || s != c.scrolls {
			t.Errorf("%s: heard %q, scrolled %q; want %q, %q", c.name, got, s, c.want, c.scrolls)
		}
		if len(scrolls) == 0 {
			continue
		}
		p.top(&sideways, &list, &across2, &zoomed, &slowList)
		moved(across)
		moved(within)
	}
	// A finger that brakes the page's glide is the page's, however long it rests: nothing drags on while it scrolls.
	// It glides over one tall source, so how far it got does not decide what the finger lands on.
	p.Post(func() { p.ref.ScrollTo(core.Point{Y: 900}, false) })
	p.Settle()
	finger := func(y core.Points) core.Point { return core.Point{X: 150, Y: y} }
	p.motion(actionDown, finger(400), 0)
	for y := core.Points(360); y >= 200; y -= 40 {
		p.motion(actionMove, finger(y), 16*time.Millisecond)
	}
	p.motion(actionUp, finger(200), 16*time.Millisecond)
	time.Sleep(60 * time.Millisecond)
	p.motion(actionDown, finger(300), 0)
	time.Sleep(longPressHold)
	p.Advance(longPressHold)
	p.scrolled()
	p.motion(actionMove, finger(260), 16*time.Millisecond)
	p.motion(actionMove, finger(220), 16*time.Millisecond)
	p.Settle()
	p.lift(finger(220))
	var said []string
	for len(heard) > 0 {
		said = append(said, <-heard)
	}
	if scrolled := p.scrolled(); len(said) != 0 || !scrolled {
		t.Errorf("a finger that braked the page: heard %q, page scrolled %v; want nothing and the page following it", said, scrolled)
	}
}

// TestTouchRoutingBrakingFingerPullsToRefresh and TestTouchRoutingBrakingFingerMovesTheSheet land a finger on rows that glide: they hear it cancelled at once and are not pressed, while past the list's top it pulls to refresh, or moves the sheet around the list.
func TestTouchRoutingBrakingFingerPullsToRefresh(t *testing.T) { brakingFinger(t, false) }

func TestTouchRoutingBrakingFingerMovesTheSheet(t *testing.T) { brakingFinger(t, true) }

func brakingFinger(t *testing.T, sheet bool) {
	heard := make(chan string, 256)
	var ref core.Ref
	var app *nsgotest.App
	motion := func(action int, y core.Points, after time.Duration) {
		(&longPressPage{App: app, t: t}).motion(action, core.Point{X: 150, Y: y}, after)
	}
	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rows := make([]core.Node, 40)
		for i := range rows {
			rows[i] = core.View{Style: core.Style{Height: core.Pt(100)}, OnPress: func(core.PressEvent) { heard <- "press" },
				OnTouch: func(e core.TouchEvent) {
					if e.Phase != core.TouchMove {
						heard <- map[core.TouchPhase]string{core.TouchStart: "start", core.TouchEnd: "end", core.TouchCancel: "cancel"}[e.Phase]
					}
				}}
		}
		list := core.Scroll{Ref: &ref, TestID: "list", Style: core.Style{FlexGrow: 1}, Children: rows}
		if !sheet {
			list.OnRefresh = func() { heard <- "refresh" }
			return list
		}
		return core.View{Style: core.Style{FlexGrow: 1}, PanActivation: core.PanActivation{ActiveOffsetY: 8}, PanScrollHandoff: true, Children: []core.Node{list},
			OnPan: func(e core.PanEvent) {
				if e.Phase == core.GestureEnded && e.Translation.Y > 0 {
					heard <- "sheet"
				}
			}}
	})
	said := func() string {
		app.Settle()
		var out []string
		for len(heard) > 0 {
			out = append(out, <-heard)
		}
		return strings.Join(out, " ")
	}
	// brake flings the list towards its top and lands on it as it glides.
	brake := func() {
		app.Post(func() { ref.ScrollTo(core.Point{Y: 500}, false) })
		said()
		motion(actionDown, 200, 0)
		for y := core.Points(220); y <= 300; y += 20 {
			motion(actionMove, y, 16*time.Millisecond)
		}
		motion(actionUp, 300, 16*time.Millisecond)
		time.Sleep(60 * time.Millisecond)
		for len(heard) > 0 {
			<-heard
		}
		motion(actionDown, 150, 0)
	}
	brake()
	motion(actionUp, 150, 50*time.Millisecond)
	if got := said(); got != "start cancel" {
		t.Errorf("a tap that stopped a glide: heard %q, want its cancel and no press", got)
	}
	motion(actionDown, 150, 0)
	motion(actionUp, 150, 50*time.Millisecond)
	if got := said(); got != "start end press" {
		t.Errorf("the tap after it: heard %q", got)
	}
	brake()
	for y := core.Points(170); y <= 690; y += 20 {
		motion(actionMove, y, 16*time.Millisecond)
	}
	motion(actionUp, 690, 100*time.Millisecond)
	want := "start cancel refresh"
	if sheet {
		want = "start cancel sheet"
	}
	if got := said(); got != want {
		t.Errorf("a drag past the top that stopped a glide: heard %q, want %q", got, want)
	}
}
