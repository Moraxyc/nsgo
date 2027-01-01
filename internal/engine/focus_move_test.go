package engine

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A blur waits in the queue for the focus a move reports after it, and what came after it waits with it, so one pass handles both. A fence and the end of the wait let it go alone.
func TestBlurWaitsForItsFocus(t *testing.T) {
	const from, to driver.NodeID = 1, 2
	// The age of a message does not depend on how fast the test runs.
	young := func(ev driver.Event) message { return message{event: ev, enqueuedAt: time.Now().Add(time.Hour)} }
	queue := func(ms ...message) *Engine {
		e := &Engine{runner: &runner{wake: make(chan struct{}, 1)}}
		for _, m := range ms {
			e.enqueue(m)
		}
		return e
	}
	blur, focus := driver.Event{Kind: driver.EventBlur, ID: from}, driver.Event{Kind: driver.EventFocus, ID: to}
	press := driver.Event{Kind: driver.EventPress, ID: from}

	e := queue(young(press), young(blur), young(press))
	if got, more := e.takeBatch(nil); len(got) != 1 || got[0].event.Kind != driver.EventPress || more {
		t.Fatalf("took %d messages, more %v; want the press before the blur alone", len(got), more)
	}
	if got, more := e.takeBatch(nil); len(got) != 0 || more {
		t.Fatalf("took %d messages, more %v; want none while the blur waits", len(got), more)
	}
	e.enqueue(young(focus))
	if got, _ := e.takeBatch(nil); len(got) != 3 || got[0].event.Kind != driver.EventBlur || got[2].event.Kind != driver.EventFocus {
		t.Fatalf("took %d messages, want the blur, the press and the focus", len(got))
	}

	e = queue(young(focus), young(blur), message{synced: make(chan struct{})})
	if got, _ := e.takeBatch(nil); len(got) != 3 {
		t.Fatalf("took %d messages, want all of them for the fence", len(got))
	}

	e = queue(message{event: blur, enqueuedAt: time.Now().Add(-time.Second)})
	if got, _ := e.takeBatch(nil); len(got) != 1 {
		t.Fatalf("took %d messages, want the blur no focus followed", len(got))
	}
}

// A blur that no focus follows reaches the app without anything else waking the engine.
func TestBlurAloneReachesTheApp(t *testing.T) {
	p := &recorder{mounted: make(chan struct{}, 1)}
	var outs atomic.Int32
	e := Start(p, func(*core.Scope) core.Node {
		return core.View{OnFocusOut: func() { outs.Add(1) }, Children: []core.Node{
			core.View{TestID: "stop", OnPress: func(core.PressEvent) {}},
		}}
	}, Options{Size: driver.Size{Width: 100, Height: 100}})
	defer e.Close()
	e.Sync()
	var stop driver.NodeID
	p.mu.Lock()
	for _, b := range p.batches {
		for _, it := range b.Items {
			if it.Kind == driver.ItemViewProps && it.ViewProps.TestID == "stop" {
				stop = it.ID
			}
		}
	}
	p.mu.Unlock()
	e.Dispatch(driver.Event{Kind: driver.EventFocus, ID: stop})
	e.Sync()
	e.Dispatch(driver.Event{Kind: driver.EventBlur, ID: stop})
	for deadline := time.Now().Add(10 * time.Second); outs.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the app never heard that the focus left")
		}
	}
	if n := outs.Load(); n != 1 {
		t.Fatalf("OnFocusOut ran %d times", n)
	}
}

// A surface reports a press after another when the app moved the focus as the keyboard does between them (core.MoveFocus), or the press would count as the keyboard's.
func TestPressAfterMoveFocusIsReported(t *testing.T) {
	var scope *core.Scope
	var byKey []bool
	p := &recorder{mounted: make(chan struct{}, 1)}
	e := Start(p, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{TestID: "stop", OnPress: func(ev core.PressEvent) { byKey = append(byKey, ev.Keyboard) }}
	}, Options{Size: driver.Size{Width: 100, Height: 100}})
	defer e.Close()
	e.SetEnvironment(driver.Environment{OS: driver.OSLinux, Idiom: driver.IdiomDesktop})
	e.Sync()
	var stop driver.NodeID
	p.mu.Lock()
	for _, b := range p.batches {
		for _, it := range b.Items {
			if it.Kind == driver.ItemViewProps && it.ViewProps.TestID == "stop" {
				stop = it.ID
			}
		}
	}
	p.mu.Unlock()
	press := func() {
		e.InputModality(driver.ModalityPointer)
		e.Dispatch(driver.Event{Kind: driver.EventPress, ID: stop})
		e.Sync()
	}
	press()
	scope.Post(func() {
		if !core.MoveFocus(scope, core.FocusDirNext, true) {
			t.Error("MoveFocus moved nothing")
		}
	})
	e.Sync()
	press()
	if len(byKey) != 2 || byKey[0] || byKey[1] {
		t.Fatalf("the presses were the keyboard's: %v, want two false", byKey)
	}
}
