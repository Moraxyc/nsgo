//go:build windows && (amd64 || arm64)

package windows

import (
	"fmt"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

type fakeToast struct {
	vtbl             *[16]uintptr
	refs             int32
	activated        *comObject
	dismissed        *comObject
	failed           *comObject
	activatedTok     int64
	dismissedTok     int64
	failedTok        int64
	removedActivated bool
	removedDismissed bool
	removedFailed    bool
	badIID           bool
	notAgile         bool
}

var fakeToastVtbl = [16]uintptr{
	comQueryInterface:    syscall.NewCallback(func(*fakeToast, *guid, *unsafe.Pointer) uintptr { return eNoInterface }),
	comAddRef:            syscall.NewCallback(fakeToastAddRef),
	comRelease:           syscall.NewCallback(fakeToastRelease),
	toastAddDismissed:    syscall.NewCallback(fakeToastAddDismissed),
	toastRemoveDismissed: syscall.NewCallback(fakeToastRemoveDismissed),
	toastAddActivated:    syscall.NewCallback(fakeToastAddActivated),
	toastRemoveActivated: syscall.NewCallback(fakeToastRemoveActivated),
	toastAddFailed:       syscall.NewCallback(fakeToastAddFailed),
	toastRemoveFailed:    syscall.NewCallback(fakeToastRemoveFailed),
}

func newFakeToast() *fakeToast {
	return &fakeToast{vtbl: &fakeToastVtbl, refs: 1}
}

func (f *fakeToast) com() *comObject {
	return (*comObject)(unsafe.Pointer(f))
}

func fakeToastCheckHandler(f *fakeToast, h *comObject, wantIID *guid) {
	if h == nil {
		f.badIID = true
		return
	}
	if q := h.query(wantIID); q != nil {
		q.release()
	} else {
		f.badIID = true
	}
	if q := h.query(&iidAgileObject); q != nil {
		q.release()
	} else {
		f.notAgile = true
	}
}

func fakeToastAddRef(f *fakeToast) uintptr {
	f.refs++
	return uintptr(f.refs)
}

func fakeToastRelease(f *fakeToast) uintptr {
	f.refs--
	if f.refs == 0 {
		if f.activated != nil {
			f.activated.release()
			f.activated = nil
		}
		if f.dismissed != nil {
			f.dismissed.release()
			f.dismissed = nil
		}
		if f.failed != nil {
			f.failed.release()
			f.failed = nil
		}
	}
	return uintptr(f.refs)
}

func fakeToastAddDismissed(f *fakeToast, h *comObject, tok *eventToken) uintptr {
	fakeToastCheckHandler(f, h, &iidToastDismissed)
	if h != nil {
		h.addRef()
		f.dismissed = h
	}
	f.dismissedTok = 101
	if tok != nil {
		tok.value = f.dismissedTok
	}
	return sOK
}

func fakeToastRemoveDismissed(f *fakeToast, tok uintptr) uintptr {
	if int64(tok) == f.dismissedTok && f.dismissed != nil {
		f.removedDismissed = true
		f.dismissed.release()
		f.dismissed = nil
	}
	return sOK
}

func fakeToastAddActivated(f *fakeToast, h *comObject, tok *eventToken) uintptr {
	fakeToastCheckHandler(f, h, &iidToastActivated)
	if h != nil {
		h.addRef()
		f.activated = h
	}
	f.activatedTok = 202
	if tok != nil {
		tok.value = f.activatedTok
	}
	return sOK
}

func fakeToastRemoveActivated(f *fakeToast, tok uintptr) uintptr {
	if int64(tok) == f.activatedTok && f.activated != nil {
		f.removedActivated = true
		f.activated.release()
		f.activated = nil
	}
	return sOK
}

func fakeToastAddFailed(f *fakeToast, h *comObject, tok *eventToken) uintptr {
	fakeToastCheckHandler(f, h, &iidToastFailed)
	if h != nil {
		h.addRef()
		f.failed = h
	}
	f.failedTok = 303
	if tok != nil {
		tok.value = f.failedTok
	}
	return sOK
}

func fakeToastRemoveFailed(f *fakeToast, tok uintptr) uintptr {
	if int64(tok) == f.failedTok && f.failed != nil {
		f.removedFailed = true
		f.failed.release()
		f.failed = nil
	}
	return sOK
}

func liveHandlerCount() int {
	handlersMu.Lock()
	defer handlersMu.Unlock()
	return len(handlers)
}

func TestToastDismissedAndFailedReleaseAllDistinctIDs(t *testing.T) {
	prevShown := toasts.shown
	toasts.shown = shownToastMap{}
	defer func() {
		toasts.shown.remove("")
		toasts.shown = prevShown
	}()

	baselineHandlers := liveHandlerCount()
	var (
		mu    sync.Mutex
		queue []func()
	)
	post := func(fn func()) {
		mu.Lock()
		queue = append(queue, fn)
		mu.Unlock()
	}
	drain := func() {
		for {
			mu.Lock()
			if len(queue) == 0 {
				mu.Unlock()
				return
			}
			batch := queue
			queue = nil
			mu.Unlock()
			for _, fn := range batch {
				fn()
			}
		}
	}

	const count = 50
	fakes := make([]*fakeToast, count)
	w := &window{}
	for i := range count {
		ft := newFakeToast()
		fakes[i] = ft
		id := fmt.Sprintf("msg-%d", i)
		entry := w.attachToastHandlers(ft.com(), id, toastLaunch(id), post)
		toasts.shown.put(id, entry)
		if ft.badIID || ft.notAgile {
			t.Fatalf("toast %d handler query failed: badIID=%v notAgile=%v", i, ft.badIID, ft.notAgile)
		}
	}

	if got := toasts.shown.len(); got != count {
		t.Fatalf("toasts.shown.len() = %d, want %d", got, count)
	}
	if got := liveHandlerCount() - baselineHandlers; got != count*3 {
		t.Fatalf("live handlers delta = %d, want %d", got, count*3)
	}

	// Drive Dismissed for even toasts and Failed for odd toasts via COM Invoke (slot 3).
	for i, ft := range fakes {
		var h *comObject
		if i%2 == 0 {
			h = ft.dismissed
		} else {
			h = ft.failed
		}
		if h == nil {
			t.Fatalf("toast %d missing expected handler", i)
		}
		h.addRef()
		h.call(3, ft.com().ptr(), 0)
		h.release()
	}
	drain()

	if got := toasts.shown.len(); got != 0 {
		t.Fatalf("toasts.shown.len() after dismiss/fail = %d, want 0", got)
	}
	for i, ft := range fakes {
		if ft.refs != 0 {
			t.Fatalf("toast %d refs = %d, want 0", i, ft.refs)
		}
		if !ft.removedActivated || !ft.removedDismissed || !ft.removedFailed {
			t.Fatalf("toast %d unsubscriptions: activated=%v dismissed=%v failed=%v",
				i, ft.removedActivated, ft.removedDismissed, ft.removedFailed)
		}
	}
	if got := liveHandlerCount(); got != baselineHandlers {
		t.Fatalf("live handlers = %d after cleanup, want baseline %d", got, baselineHandlers)
	}
}

func TestToastOldDismissalDoesNotEvictReusedID(t *testing.T) {
	prevShown := toasts.shown
	toasts.shown = shownToastMap{}
	defer func() {
		toasts.shown.remove("")
		toasts.shown = prevShown
	}()

	baselineHandlers := liveHandlerCount()
	var queue []func()
	post := func(fn func()) { queue = append(queue, fn) }
	drain := func() {
		for len(queue) > 0 {
			batch := queue
			queue = nil
			for _, fn := range batch {
				fn()
			}
		}
	}

	w := &window{}
	first := newFakeToast()
	firstEntry := w.attachToastHandlers(first.com(), "chat-1", toastLaunch("chat-1"), post)
	toasts.shown.put("chat-1", firstEntry)

	// Hold COM refs to first's handlers to simulate in-flight callbacks racing with replacement.
	firstDismissed := first.dismissed
	firstFailed := first.failed
	firstActivated := first.activated
	firstDismissed.addRef()
	firstFailed.addRef()
	firstActivated.addRef()

	second := newFakeToast()
	secondEntry := w.attachToastHandlers(second.com(), "chat-1", toastLaunch("chat-1"), post)
	toasts.shown.put("chat-1", secondEntry)

	if first.refs != 0 {
		t.Fatalf("replaced toast refs = %d, want 0", first.refs)
	}
	if !toasts.shown.has("chat-1", secondEntry) {
		t.Fatal("second toast is not tracked after replacing first")
	}

	// Fire all three stale callbacks from the replaced toast.
	firstDismissed.call(3, first.com().ptr(), 0)
	firstFailed.call(3, first.com().ptr(), 0)
	firstActivated.call(3, first.com().ptr(), 0)
	firstDismissed.release()
	firstFailed.release()
	firstActivated.release()
	drain()

	if !toasts.shown.has("chat-1", secondEntry) || second.refs != 1 {
		t.Fatalf("stale callbacks evicted newer toast: has=%v refs=%d", toasts.shown.has("chat-1", secondEntry), second.refs)
	}
	if got := liveHandlerCount() - baselineHandlers; got != 3 {
		t.Fatalf("live handlers delta for surviving toast = %d, want 3", got)
	}

	// Dismissing the newer toast cleans it up completely.
	h := second.dismissed
	h.addRef()
	h.call(3, second.com().ptr(), 0)
	h.release()
	drain()

	if toasts.shown.len() != 0 || second.refs != 0 {
		t.Fatalf("after second dismiss: len=%d refs=%d, want 0 and 0", toasts.shown.len(), second.refs)
	}
	if got := liveHandlerCount(); got != baselineHandlers {
		t.Fatalf("live handlers = %d after cleanup, want baseline %d", got, baselineHandlers)
	}
}

// A toast shown from a child window dispatches its press and EventReopen to the root engine (surface 0) so closing the child window before pressing the toast does not drop the activation, and an action button does not dispatch EventReopen.
func TestAttachToastHandlersDispatchesToRootEngine(t *testing.T) {
	prevShown := toasts.shown
	toasts.shown = shownToastMap{}
	defer func() {
		toasts.shown.remove("")
		toasts.shown = prevShown
	}()

	type recorded struct {
		surface uint32
		ev      driver.Event
	}
	var (
		mu  sync.Mutex
		got []recorded
	)
	rootEng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(surface uint32, ev driver.Event) {
			if ev.Kind == driver.EventNotificationPress || ev.Kind == driver.EventReopen {
				mu.Lock()
				got = append(got, recorded{surface: surface, ev: ev})
				mu.Unlock()
			}
		},
	})
	defer rootEng.Close()
	childEng := rootEng.Attach(1, noopPlatform{})

	root := &window{primary: true, engine: rootEng}
	child := &window{hostWindow: root, engine: childEng}

	var queue []func()
	post := func(fn func()) { queue = append(queue, fn) }
	drain := func() {
		for len(queue) > 0 {
			batch := queue
			queue = nil
			for _, fn := range batch {
				fn()
			}
		}
	}

	pressToast := newFakeToast()
	pressEntry := child.attachToastHandlers(pressToast.com(), "chat-1", toastLaunch("chat-1"), post)
	toasts.shown.put("chat-1", pressEntry)
	h := pressToast.activated
	h.addRef()
	h.call(3, pressToast.com().ptr(), 0)
	h.release()
	drain()

	actionToast := newFakeToast()
	actionEntry := child.attachToastHandlers(actionToast.com(), "chat-2", toastActionLaunch(toastLaunch("chat-2"), "reply"), post)
	toasts.shown.put("chat-2", actionEntry)
	h = actionToast.activated
	h.addRef()
	h.call(3, actionToast.com().ptr(), 0)
	h.release()
	drain()

	mu.Lock()
	events := append([]recorded(nil), got...)
	mu.Unlock()

	if len(events) != 3 {
		t.Fatalf("dispatched %d events %+v, want 3", len(events), events)
	}
	for i, rec := range events {
		if rec.surface != 0 {
			t.Errorf("event %d dispatched to surface %d, want root surface 0", i, rec.surface)
		}
	}
	if events[0].ev.Kind != driver.EventNotificationPress || events[0].ev.Text != "chat-1" || events[1].ev.Kind != driver.EventReopen {
		t.Errorf("press events = %+v", events[:2])
	}
	if r, ok := events[2].ev.Data.(*driver.NotificationResponse); events[2].ev.Kind != driver.EventNotificationPress || events[2].ev.Text != "chat-2" || !ok || r.ActionID != "reply" {
		t.Errorf("action event = %+v", events[2])
	}
}
