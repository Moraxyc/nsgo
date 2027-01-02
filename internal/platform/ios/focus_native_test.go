//go:build ios && nsgotest

package ios

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// The simulator's HID events pass through UIKit's actual pressesBegan and
// pressesEnded. Posting the release needs the main thread, not the engine.
func TestUIKitKeyDownWait(t *testing.T) {
	if !runningOnSimulator() {
		t.Skip("hardware keyboard injection requires a simulator")
	}
	var ref core.Ref
	entered, release := make(chan struct{}), make(chan struct{})
	up := make(chan core.KeyEvent, 1)
	shortcuts := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.OnKeyWith("space", core.KeyOptions{When: core.KeyAlways}, func() { shortcuts++ })
		return core.View{
			TestID: "listener", Ref: &ref, Focusable: func() bool { return true },
			Style: core.Style{Width: core.Pt(180), Height: core.Pt(50)},
			OnKeyDown: func(core.KeyEvent) bool {
				close(entered)
				select {
				case <-release:
				case <-time.After(2500 * time.Millisecond):
					t.Error("UIKit waited past the two-second budget for the handler")
				}
				return true
			},
			OnKeyUp: func(k core.KeyEvent) { up <- k },
		}
	})
	app.Post(ref.Focus)
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:listener").Focused })
	var window objc.ID
	onMainSync(func() { window = runner.window })
	hidKey(window, usages["space"], true)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		hidKey(window, usages["space"], false)
		t.Fatal("hardware key did not reach the focused view")
	}
	hidKey(window, usages["space"], false)
	close(release)
	select {
	case k := <-up:
		if k.Key != "space" || shortcuts != 1 {
			t.Fatalf("up = %q, shortcuts = %d, want space and one fallback", k.Key, shortcuts)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the claimed hardware down lost its release")
	}
}

// remoteSelect is the set of presses UIKit sends for the remote's select button.
var remoteSelect = sync.OnceValue(func() (presses objc.ID) {
	onMainSync(func() {
		class := register("NsgoRemoteSelectTestPress", apple.Class("NSObject"), nil, []objc.MethodDef{
			{Cmd: sel("type"), Fn: func(objc.ID, objc.SEL) int { return pressSelect }},
			{Cmd: sel("key"), Fn: func(objc.ID, objc.SEL) objc.ID { return 0 }},
		})
		presses = objc.ID(apple.Class("NSSet")).Send(sel("setWithObject:"), objc.ID(class).Send(selNew)).Send(sel("retain"))
	})
	return presses
})

// The remote has no UIKey. Exercise the mounted view's native press responders separately from the keyboard HID regression, including its long-press timer.
func TestTVRemoteSelectKeepsItsPressLifecycle(t *testing.T) {
	if !OnTVForTest() {
		t.Skip("Apple TV remote")
	}
	var ref core.Ref
	var phases []string
	var got []core.PressEvent
	shortcuts := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.OnKeyWith("enter", core.KeyOptions{When: core.KeyAlways}, func() { shortcuts++ })
		record := func(phase string) func(core.PressEvent) {
			return func(e core.PressEvent) { phases = append(phases, phase); got = append(got, e) }
		}
		return core.View{Ref: &ref, TestID: "remote", Style: core.Style{Width: core.Pt(180), Height: core.Pt(50)},
			DelayLongPress: 30 * time.Millisecond,
			OnPressDown:    record("down"), OnPressUp: record("up"), OnPress: record("press"), OnLongPress: record("long")}
	})
	app.Post(ref.Focus)
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:remote").Focused })
	id := app.Find("id:remote").ID
	presses := remoteSelect()
	send := func(selector string) {
		onMainSync(func() { runner.views[id].native.Send(sel(selector), presses, objc.ID(0)) })
		app.Settle()
	}
	onMainSync(func() {
		runner.views[id].native.Send(sel("pressesBegan:withEvent:"), presses, objc.ID(0))
		runner.views[id].native.Send(sel("pressesEnded:withEvent:"), presses, objc.ID(0))
	})
	app.Settle()
	if len(phases) != 3 || phases[0] != "down" || phases[1] != "up" || phases[2] != "press" {
		t.Fatalf("remote tap phases=%v", phases)
	}
	send("pressesBegan:withEvent:")
	app.WaitUntil(5*time.Second, func() bool { return len(phases) == 5 })
	send("pressesEnded:withEvent:")
	if len(phases) != 6 || phases[3] != "down" || phases[4] != "long" || phases[5] != "up" || shortcuts != 0 {
		t.Fatalf("remote hold phases=%v, shortcuts=%d", phases, shortcuts)
	}
	for _, e := range got {
		if e.Modifiers != (core.Modifiers{}) || e.Position != (core.Point{}) || e.Clicks != 1 {
			t.Fatalf("remote press=%+v, want unmodified at the origin with one click", e)
		}
	}
}

// TestTVRemoteSelectOpensTheMenuButtonsMenu checks that the remote's select button on a focused base.MenuButton opens its UIMenu, with the view, not the button over it, as the focus engine's item, that a choice made with a hardware keyboard reports before OnClose and a dismissal reports OnClose once, and that the view has its focus back and no press left each time.
func TestTVRemoteSelectOpensTheMenuButtonsMenu(t *testing.T) {
	if !OnTVForTest() {
		t.Skip("Apple TV remote")
	}
	var (
		ref core.Ref
		mu  sync.Mutex
		log []string
	)
	record := func(s string) { mu.Lock(); log = append(log, s); mu.Unlock() }
	logged := func(want ...string) bool { mu.Lock(); defer mu.Unlock(); return slices.Equal(log, want) }
	item := func(label string) core.MenuItem {
		return core.MenuItem{Label: label, OnSelect: func() { record(label) }}
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(80)}, Children: []core.Node{
			base.MenuButton{
				Ref: &ref, TestID: "sort", Label: "Sort",
				Style:    core.Style{Width: core.Pt(300), Height: core.Pt(80), Background: core.RGB(0xdddddd)},
				Items:    func() []core.MenuItem { return []core.MenuItem{item("Name"), item("Date")} },
				OnClose:  func() { record("closed") },
				Children: []core.Node{core.Text{Content: "Sort"}},
			},
		}}
	})
	app.Post(ref.Focus)
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:sort").Focused })
	id := app.Find("id:sort").ID
	presses := remoteSelect()
	var can, focusable bool
	onMainSync(func() {
		b := runner.views[id].menuButton
		can = b != 0 && objc.Send[bool](b, selRespondsTo, sel("performPrimaryAction"))
		focusable = b != 0 && objc.Send[bool](b, sel("canBecomeFocused"))
	})
	if !can {
		t.Fatal("the view has no menu button that opens its menu")
	}
	if focusable {
		t.Error("the button over the view takes the focus from it")
	}
	shown := func() (shows bool) {
		onMainSync(func() { shows = runner.shownContextMenu != nil })
		return shows
	}
	open := func() {
		t.Helper()
		onMainSync(func() {
			runner.views[id].native.Send(sel("pressesBegan:withEvent:"), presses, objc.ID(0))
			runner.views[id].native.Send(sel("pressesEnded:withEvent:"), presses, objc.ID(0))
		})
		app.WaitUntil(10*time.Second, shown)
	}
	rests := func() {
		t.Helper()
		app.WaitUntil(10*time.Second, func() bool { return !shown() && app.Find("id:sort").Focused })
		if onMainSync(func() { can = runner.views[id].pressing.Load() }); can {
			t.Error("the view is still pressed after its menu closed")
		}
	}

	open()
	if !logged() {
		t.Fatalf("with the menu open, log = %q, want empty", log)
	}
	// UIKit gives the menu the focus, which the arrow moves from Name to Date for Return to choose.
	var window objc.ID
	onMainSync(func() { window = runner.window })
	for _, key := range []string{"down", "enter"} {
		time.Sleep(time.Second) // for the menu's animation, during which UIKit takes no keys
		hidKey(window, usages[key], true)
		hidKey(window, usages[key], false)
	}
	app.WaitUntil(10*time.Second, func() bool { return logged("Date", "closed") })
	rests()

	open()
	app.ClosePopup()
	app.WaitUntil(10*time.Second, func() bool { return logged("Date", "closed", "closed") })
	rests()

	// A hardware keyboard's Return opens it too.
	hidKey(window, usages["enter"], true)
	hidKey(window, usages["enter"], false)
	app.WaitUntil(10*time.Second, shown)
	app.ClosePopup()
	app.WaitUntil(10*time.Second, func() bool { return logged("Date", "closed", "closed", "closed") })
	rests()
}
