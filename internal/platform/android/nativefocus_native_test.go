//go:build android && nsgotest

package android

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type androidFocusBox struct {
	mu    sync.Mutex
	ctx   *driver.NativeContext
	heard []string
}

func (*androidFocusBox) View() any           { return "android.widget.EditText" }
func (*androidFocusBox) SetProp(string, any) {}
func (*androidFocusBox) Command(string, any) {}
func (b *androidFocusBox) Close() {
	b.mu.Lock()
	b.heard = append(b.heard, "close")
	b.mu.Unlock()
}
func (b *androidFocusBox) Focus(d driver.NativeFocusDirection) bool {
	b.mu.Lock()
	b.heard = append(b.heard, "focus "+d.String())
	b.mu.Unlock()
	return true
}
func (b *androidFocusBox) Blur() {
	b.mu.Lock()
	b.heard = append(b.heard, "blur")
	b.mu.Unlock()
}
func (b *androidFocusBox) snapshot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.heard)
}
func (b *androidFocusBox) clear() {
	b.mu.Lock()
	b.heard = nil
	b.mu.Unlock()
}

// TestHardwareKeysNativeFocusRouting verifies that a Go NativeFocuser component
// on Android receives Focus(direction) and Blur() over the pipe, keeps engine
// focus while its embedded view holds focus, moves focus with
// NativeContext.FocusNext / FocusPrevious, and blurs on Ref.Blur and unmount.
func TestHardwareKeysNativeFocusRouting(t *testing.T) {
	h := testhost.Current().(*host)
	var mu sync.Mutex
	var box *androidFocusBox
	h.s.cmu.Lock()
	if h.s.components == nil {
		h.s.components = driver.NativeComponents{}
	}
	h.s.components["focus-test.android-box"] = func(cx *driver.NativeContext) driver.NativeComponent {
		b := &androidFocusBox{ctx: cx}
		mu.Lock()
		box = b
		mu.Unlock()
		return b
	}
	h.s.cmu.Unlock()
	t.Cleanup(func() {
		h.s.cmu.Lock()
		delete(h.s.components, "focus-test.android-box")
		h.s.cmu.Unlock()
	})

	var ref, beforeRef, afterRef core.Ref
	var showBox, useStops *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		showBox = core.NewSignal(cx, true)
		useStops = core.NewSignal(cx, false)
		stop := func(id string, r *core.Ref) core.Node {
			return core.View{TestID: id, Ref: r, Focusable: func() bool { return true },
				Style: core.Style{Width: core.Pt(200), Height: core.Pt(36)}}
		}
		field := func(id string) core.Node {
			return core.Input{TestID: id, Style: core.Style{Width: core.Pt(200), Height: core.Pt(36)}}
		}
		return core.View{Style: core.Style{Padding: core.All(12), Gap: 6}, Children: []core.Node{
			core.Show{When: func() bool { return !useStops.Get() }, Then: func(*core.Scope) core.Node {
				return field("first")
			}},
			core.Show{When: useStops.Get, Then: func(*core.Scope) core.Node {
				return stop("before", &beforeRef)
			}},
			core.Show{When: showBox.Get, Then: func(*core.Scope) core.Node {
				return core.Native{
					Component: "focus-test.android-box",
					TestID:    "box",
					Ref:       &ref,
					Focusable: func() bool { return true },
					Style:     core.Style{Width: core.Pt(200), Height: core.Pt(36)},
				}
			}},
			core.Show{When: useStops.Get, Then: func(*core.Scope) core.Node {
				return stop("after", &afterRef)
			}},
			core.Show{When: func() bool { return !useStops.Get() }, Then: func(*core.Scope) core.Node {
				return field("last")
			}},
		}}
	})

	app.WaitUntil(5*time.Second, func() bool {
		mu.Lock()
		ready := box != nil
		mu.Unlock()
		return ready
	})
	mu.Lock()
	b := box
	mu.Unlock()

	waitStep := func(what string, act func(), focusedID string, wantHeard []string) {
		t.Helper()
		b.clear()
		act()
		deadline := time.Now().Add(5 * time.Second)
		for {
			app.Settle()
			got := b.snapshot()
			focusOK := focusedID == "" && !app.Find("id:box").Focused || focusedID != "" && app.Find("id:"+focusedID).Focused
			if focusOK && slices.Equal(got, wantHeard) {
				b.clear()
				return
			}
			if time.Now().After(deadline) {
				var targetFocused bool
				if focusedID != "" {
					targetFocused = app.Find("id:" + focusedID).Focused
				}
				t.Fatalf("%s: heard=%q want=%q; box.Focused=%v target(%q).Focused=%v",
					what, got, wantHeard, app.Find("id:box").Focused, focusedID, targetFocused)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// Programmatic focus -> FocusNext -> Programmatic focus -> FocusPrevious -> Ref.Blur (with Input neighbours).
	waitStep("Ref.Focus", func() { app.Post(ref.Focus) }, "box", []string{"focus programmatic"})
	waitStep("FocusNext", b.ctx.FocusNext, "last", []string{"blur"})
	waitStep("Ref.Focus again", func() { app.Post(ref.Focus) }, "box", []string{"focus programmatic"})
	waitStep("FocusPrevious", b.ctx.FocusPrevious, "first", []string{"blur"})
	waitStep("Ref.Focus before blur", func() { app.Post(ref.Focus) }, "box", []string{"focus programmatic"})
	waitStep("Ref.Blur", func() { app.Post(ref.Blur) }, "", []string{"blur"})

	// Switch to plain Focusable View neighbours to exercise Tab forward, Shift+Tab backward, FocusNext/FocusPrevious, and unmount.
	app.Post(func() { useStops.Set(true) })
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:before") && app.Exists("id:after") })

	app.Post(beforeRef.Focus)
	app.WaitUntil(3*time.Second, func() bool { return app.Find("id:before").Focused })
	waitStep("Tab forward", func() { app.Key("tab") }, "box", []string{"focus forward"})
	waitStep("FocusNext to stop", b.ctx.FocusNext, "after", []string{"blur"})

	waitStep("Shift+Tab backward", func() { app.Key("shift+tab") }, "box", []string{"focus backward"})
	waitStep("FocusPrevious to stop", b.ctx.FocusPrevious, "before", []string{"blur"})

	waitStep("Tab forward before unmount", func() { app.Key("tab") }, "box", []string{"focus forward"})

	// Unmounting while focused blurs before closing.
	b.clear()
	app.Post(func() { showBox.Set(false) })
	deadline := time.Now().Add(5 * time.Second)
	for {
		app.Settle()
		if !app.Exists("id:box") && slices.Equal(b.snapshot(), []string{"blur", "close"}) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("unmount while focused: exists=%v heard=%q want=[blur close]", app.Exists("id:box"), b.snapshot())
		}
		time.Sleep(20 * time.Millisecond)
	}
}
