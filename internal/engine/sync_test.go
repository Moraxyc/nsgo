package engine

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

type gatedMount struct {
	recorder
	entered chan struct{}
	release chan struct{}
}

func (p *gatedMount) Mount(b *driver.MountBatch) {
	for _, it := range b.Items {
		if it.Kind == driver.ItemText && it.Text.Text == "changed" {
			close(p.entered)
			<-p.release
			break
		}
	}
	p.recorder.Mount(b)
}

func TestSyncWaitsForTheCommitToReachThePlatform(t *testing.T) {
	p := &gatedMount{entered: make(chan struct{}), release: make(chan struct{})}
	var text *core.Signal[string]
	e := Start(p, func(cx *core.Scope) core.Node {
		text = core.NewSignal(cx, "before")
		return core.Text{ContentFunc: text.Get}
	}, Options{Size: driver.Size{Width: 100, Height: 100}})
	t.Cleanup(e.Close)
	var once sync.Once
	release := func() { once.Do(func() { close(p.release) }) }
	t.Cleanup(release)
	e.Sync()
	// Queue the change without waking the engine. Sync's marker wakes that same pass, whose platform mount remains blocked below.
	e.enqueue(message{fn: func() { text.Set("changed") }})
	done := make(chan struct{})
	go func() { e.Sync(); close(done) }()
	select {
	case <-p.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the changed commit did not reach the platform")
	}
	select {
	case <-done:
		t.Fatal("Sync returned before the platform received the commit")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Sync did not return after the commit")
	}
	found := false
	for _, s := range p.texts() {
		found = found || s == "changed"
	}
	if !found {
		t.Fatal("the platform did not receive the changed text before Sync returned")
	}
}

func TestSyncReturnsAfterTheEngineExited(t *testing.T) {
	e := Start(&recorder{}, func(*core.Scope) core.Node { return core.Text{Content: "Hello"} }, Options{})
	e.Close()
	done := make(chan struct{})
	go func() { e.Sync(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Sync waited on an engine that already exited")
	}
}

// TestDispatchKeyDownAnswersWhetherTheViewConsumedTheKey holds the platform's wait for a key down to end with the handler's answer, and with false for a surface the engine does not have and once the engine has exited, so a platform's main thread never waits on nothing (#287).
func TestDispatchKeyDownAnswersWhetherTheViewConsumedTheKey(t *testing.T) {
	p := &recorder{}
	var keys []string
	e := Start(p, func(cx *core.Scope) core.Node {
		return core.View{Focusable: func() bool { return true }, OnKeyDown: func(k core.KeyEvent) bool {
			keys = append(keys, k.Key)
			return k.Key == "k"
		}}
	}, Options{Size: driver.Size{Width: 100, Height: 100}})
	t.Cleanup(e.Close)
	e.Sync()
	var id driver.NodeID
	p.mu.Lock()
	for _, b := range p.batches {
		for _, it := range b.Items {
			if it.Kind == driver.ItemEvents && it.Events.Has(driver.EventKeyDown) {
				id = it.ID
			}
		}
	}
	p.mu.Unlock()
	if id == 0 {
		t.Fatal("no view hears key downs")
	}
	answer := func(e *Engine, key string) bool {
		t.Helper()
		done := make(chan bool, 1)
		go func() { done <- e.DispatchKeyDown(driver.Event{Kind: driver.EventKeyDown, ID: id, Text: key}) }()
		select {
		case consumed := <-done:
			return consumed
		case <-time.After(5 * time.Second):
			t.Fatalf("DispatchKeyDown(%q) did not answer", key)
			return false
		}
	}
	if !answer(e, "k") || answer(e, "j") {
		t.Fatal("the answers are not the handler's")
	}
	if answer(&Engine{runner: e.runner, surface: 99}, "k") {
		t.Fatal("a surface the engine does not have consumed a key")
	}
	e.Close()
	if answer(e, "k") {
		t.Fatal("an exited engine consumed a key")
	}
	if len(keys) != 2 || keys[0] != "k" || keys[1] != "j" {
		t.Fatalf("the handler heard %v, want [k j]", keys)
	}
}

// TestAKeyUpFollowsItsSynchronousDown holds an asynchronous EventKeyUp dispatched after a key down the platform waited on to reach the view after it, as the platform's down and up arrive in that order (#1046).
func TestAKeyUpFollowsItsSynchronousDown(t *testing.T) {
	p := &recorder{}
	var mu sync.Mutex
	var heard []string
	e := Start(p, func(cx *core.Scope) core.Node {
		return core.View{Focusable: func() bool { return true },
			OnKeyDown: func(k core.KeyEvent) bool {
				mu.Lock()
				heard = append(heard, "down "+k.Key)
				mu.Unlock()
				return true
			},
			OnKeyUp: func(k core.KeyEvent) {
				mu.Lock()
				heard = append(heard, "up "+k.Key)
				mu.Unlock()
			}}
	}, Options{Size: driver.Size{Width: 100, Height: 100}})
	t.Cleanup(e.Close)
	e.Sync()
	var id driver.NodeID
	p.mu.Lock()
	for _, b := range p.batches {
		for _, it := range b.Items {
			if it.Kind == driver.ItemEvents && it.Events.Has(driver.EventKeyDown) {
				id = it.ID
			}
		}
	}
	p.mu.Unlock()
	if id == 0 {
		t.Fatal("no view hears keys")
	}
	for _, key := range []string{"a", "b"} {
		if !e.DispatchKeyDown(driver.Event{Kind: driver.EventKeyDown, ID: id, Text: key}) {
			t.Fatalf("the view did not consume %s", key)
		}
		e.Dispatch(driver.Event{Kind: driver.EventKeyUp, ID: id, Text: key})
	}
	e.Sync()
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"down a", "up a", "down b", "up b"}; !slices.Equal(heard, want) {
		t.Fatalf("the view heard %v, want %v", heard, want)
	}
}

func TestDispatchWheelAnswersWhetherOnWheelUsedTheEvent(t *testing.T) {
	p := &recorder{}
	var seen []core.Points
	e := Start(p, func(cx *core.Scope) core.Node {
		return core.View{OnWheel: func(w core.WheelEvent) bool {
			seen = append(seen, w.Delta.Y)
			return w.Delta.Y > 0
		}}
	}, Options{Size: driver.Size{Width: 100, Height: 100}})
	t.Cleanup(e.Close)
	e.Sync()
	var id driver.NodeID
	p.mu.Lock()
	for _, b := range p.batches {
		for _, it := range b.Items {
			if it.Kind == driver.ItemEvents && it.Events.Has(driver.EventWheel) {
				id = it.ID
			}
		}
	}
	p.mu.Unlock()
	if id == 0 {
		t.Fatal("no view takes the wheel")
	}
	wheel := func(dy core.Points) bool {
		return e.DispatchWheel(driver.Event{Kind: driver.EventWheel, ID: id, Phase: driver.GestureChanged, Delta: driver.Point{Y: dy}}, 5*time.Second)
	}
	if !wheel(40) {
		t.Fatal("a notch OnWheel used was declined")
	}
	if wheel(-40) {
		t.Fatal("a notch OnWheel declined was taken")
	}
	if e.DispatchWheel(driver.Event{Kind: driver.EventWheel, ID: id + 100, Delta: driver.Point{Y: 40}}, 5*time.Second) {
		t.Fatal("a view the tree does not have took a notch")
	}
	if len(seen) != 2 || seen[0] != 40 || seen[1] != -40 {
		t.Fatalf("OnWheel saw %v, want [40 -40]", seen)
	}
	e.Close()
	if wheel(40) {
		t.Fatal("an exited engine took a notch")
	}
}

func TestDispatchViewDragProposal(t *testing.T) {
	p := &recorder{}
	var scope *core.Scope
	var drops int
	hold, release := make(chan struct{}), make(chan struct{})
	e := Start(p, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(40)}, DragValue: "film"},
			core.View{Style: core.Style{Height: core.Pt(40)},
				CanDrop: func(v any) bool { return v == "film" },
				OnDrop:  func(core.DragEvent) { drops++ }},
			core.View{Style: core.Style{Height: core.Pt(40)},
				CanDrop: func(any) bool { return false },
				OnDrop:  func(core.DragEvent) { t.Error("refusing view took drop") }},
			core.View{Style: core.Style{Height: core.Pt(80)}},
		}}
	}, Options{Size: driver.Size{Width: 200, Height: 200}})
	t.Cleanup(e.Close)
	e.Sync()
	var id driver.NodeID
	p.mu.Lock()
	for _, b := range p.batches {
		for _, it := range b.Items {
			if it.Kind == driver.ItemEvents && it.Events.Has(driver.EventViewDrag) {
				id = it.ID
			}
		}
	}
	p.mu.Unlock()
	if id == 0 {
		t.Fatal("no view drag source mounted")
	}
	e.Dispatch(driver.Event{Kind: driver.EventViewDrag, ID: id, Phase: driver.GestureBegan, Point: driver.Point{X: 20, Y: 20}})
	ask := func(phase driver.GesturePhase, y driver.Points) (driver.ViewDragProposal, bool) {
		return e.DispatchViewDrag(driver.Event{Kind: driver.EventViewDrag, ID: id, Phase: phase, Point: driver.Point{X: 20, Y: y}}, 5*time.Second)
	}
	if got, ok := ask(driver.GestureChanged, 60); !ok || got != driver.ViewDragAccept {
		t.Fatalf("over accepting view: got (%v, %t), want (accept, true)", got, ok)
	}
	if got, ok := ask(driver.GestureChanged, 100); !ok || got != driver.ViewDragForbidden {
		t.Fatalf("over refusing view: got (%v, %t), want (forbidden, true)", got, ok)
	}
	if got, ok := ask(driver.GestureChanged, 160); !ok || got != driver.ViewDragCancel {
		t.Fatalf("over blank view: got (%v, %t), want (cancel, true)", got, ok)
	}
	if got := <-e.DispatchViewDragAsync(driver.Event{Kind: driver.EventViewDrag, ID: id, Phase: driver.GestureChanged, Point: driver.Point{X: 20, Y: 60}}); got != driver.ViewDragAccept {
		t.Fatalf("async over accepting view: got %v, want accept", got)
	}

	// Timeout returns (ViewDragCancel, false) without dropping the queued move.
	scope.Post(func() {
		close(hold)
		<-release
	})
	<-hold
	if got, ok := e.DispatchViewDrag(driver.Event{Kind: driver.EventViewDrag, ID: id, Phase: driver.GestureChanged, Point: driver.Point{X: 20, Y: 100}}, 10*time.Millisecond); ok || got != driver.ViewDragCancel {
		close(release)
		t.Fatalf("timed out query: got (%v, %t), want (cancel, false)", got, ok)
	}
	close(release)
	if got, ok := ask(driver.GestureEnded, 60); !ok || got != driver.ViewDragAccept {
		t.Fatalf("drop over accepting view: got (%v, %t), want (accept, true)", got, ok)
	}
	e.Sync()
	if drops != 1 {
		t.Fatalf("drops = %d, want 1", drops)
	}

	e.Close()
	if got, ok := ask(driver.GestureChanged, 60); ok || got != driver.ViewDragCancel {
		t.Fatalf("closed engine: got (%v, %t), want (cancel, false)", got, ok)
	}
	if got := <-e.DispatchViewDragAsync(driver.Event{Kind: driver.EventViewDrag, ID: id, Phase: driver.GestureChanged, Point: driver.Point{X: 20, Y: 60}}); got != driver.ViewDragCancel {
		t.Fatalf("async on closed engine: got %v, want cancel", got)
	}
}
