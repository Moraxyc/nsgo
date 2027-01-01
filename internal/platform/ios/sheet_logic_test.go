package ios

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type fakeVC struct {
	id             int
	isSheet        bool
	nodeID         driver.NodeID
	retained       int
	presenting     int
	presented      int
	beingPresented bool
	beingDismissed bool
	coordinator    int
	liveSheet      bool
	shownReported  bool
	detachedView   bool
}

type fakeTransition struct {
	kind        string // "present", "dismiss", "swipe"
	from        int
	ctrl        int
	coordinator int
	finish      func(cancelled bool)
}

type fakeSheetHarness struct {
	t              *testing.T
	nextID         int
	root           int
	closed         bool
	gen            uint64
	syncUnanimated bool
	// keepsPresenter: as on iOS 18, a sheet that leaves with the one under it keeps its presentingViewController.
	keepsPresenter  bool
	rejectNextCount int

	vcs         map[int]*fakeVC
	coCallbacks map[int][]func()
	nextTurns   []func()
	transitions []fakeTransition
	q           sheetQueue[int]
	sheetOrder  []driver.NodeID
	nodeCtrl    map[driver.NodeID]int
	events      []string
	rejections  []string
}

func newFakeSheetHarness(t *testing.T) *fakeSheetHarness {
	t.Helper()
	h := &fakeSheetHarness{
		t:           t,
		nextID:      1,
		gen:         1,
		vcs:         map[int]*fakeVC{},
		coCallbacks: map[int][]func(){},
		nodeCtrl:    map[driver.NodeID]int{},
	}
	rootID := h.allocID()
	h.root = rootID
	h.vcs[rootID] = &fakeVC{id: rootID, retained: 1}
	return h
}

func (h *fakeSheetHarness) allocID() int {
	id := h.nextID
	h.nextID++
	return id
}

func (h *fakeSheetHarness) newSheetController(nodeID driver.NodeID, wasShown bool) int {
	id := h.allocID()
	h.vcs[id] = &fakeVC{
		id:            id,
		isSheet:       true,
		nodeID:        nodeID,
		retained:      1,
		liveSheet:     true,
		shownReported: wasShown,
	}
	return id
}

func (h *fakeSheetHarness) isDismissing(id int) bool {
	vc := h.vcs[id]
	if vc == nil {
		return false
	}
	if vc.beingDismissed {
		return true
	}
	if vc.isSheet {
		return !vc.liveSheet
	}
	return false
}

func (h *fakeSheetHarness) isTransitionActive(id int) bool {
	vc := h.vcs[id]
	if vc == nil {
		return false
	}
	if vc.beingPresented || vc.beingDismissed {
		return true
	}
	if vc.isSheet && !vc.liveSheet && !h.q.hasPendingDismiss(id) {
		return true
	}
	return false
}

func (h *fakeSheetHarness) presentedBy(id int) int {
	if vc := h.vcs[id]; vc != nil {
		return vc.presented
	}
	return 0
}

func (h *fakeSheetHarness) topController() int {
	return walkTopController(
		h.root,
		h.presentedBy,
		h.isDismissing,
	)
}

func (h *fakeSheetHarness) host() sheetHost[int] {
	return sheetHost[int]{
		closed: func() bool { return h.closed },
		inspectChain: func() (int, bool, int) {
			return inspectControllerChain(
				h.root,
				func(id int) int {
					if vc := h.vcs[id]; vc != nil {
						return vc.presented
					}
					return 0
				},
				h.isDismissing,
				h.isTransitionActive,
				func(id int) int {
					if vc := h.vcs[id]; vc != nil {
						return vc.coordinator
					}
					return 0
				},
			)
		},
		presentingOf: func(id int) int { return presenterOf(h.root, id, h.presentedBy) },
		controllerBusy: func(id int) (bool, int) {
			vc := h.vcs[id]
			if vc == nil {
				return false, 0
			}
			return vc.coordinator != 0 || h.isTransitionActive(id), vc.coordinator
		},
		waitCoordinator: func(co int, resume func()) bool {
			if co == 0 {
				return false
			}
			// Coordinator is active only while attached to an active transition.
			active := slices.ContainsFunc(h.transitions, func(tr fakeTransition) bool {
				return tr.coordinator == co
			})
			if !active {
				return false
			}
			h.coCallbacks[co] = append(h.coCallbacks[co], resume)
			return true
		},
		waitNextTurn: func(resume func()) {
			h.nextTurns = append(h.nextTurns, resume)
		},
		present: func(top, ctrl int, animated bool, done func()) bool {
			if h.rejectNextCount > 0 {
				h.rejectNextCount--
				return false
			}
			topVC := h.vcs[top]
			ctrlVC := h.vcs[ctrl]
			if topVC == nil || ctrlVC == nil {
				return false
			}
			if !ctrlVC.liveSheet {
				done()
				return true
			}
			// UIKit rejects presenting when top already presents something or any
			// controller on the chain has an in-flight presentation/dismissal.
			if topVC.presented != 0 || topVC.beingPresented || topVC.beingDismissed || topVC.coordinator != 0 {
				h.rejections = append(h.rejections, fmt.Sprintf("present %d on busy %d", ctrl, top))
				return false
			}
			topVC.presented = ctrl
			ctrlVC.presenting = top
			ctrlVC.retained++ // UIKit presenter retains presentedVC
			if !animated && h.syncUnanimated {
				done()
				return true
			}
			co := h.allocID()
			topVC.coordinator = co
			ctrlVC.coordinator = co
			ctrlVC.beingPresented = true
			h.transitions = append(h.transitions, fakeTransition{
				kind:        "present",
				from:        top,
				ctrl:        ctrl,
				coordinator: co,
				finish: func(bool) {
					topVC.coordinator = 0
					ctrlVC.coordinator = 0
					ctrlVC.beingPresented = false
					cbs := h.coCallbacks[co]
					delete(h.coCallbacks, co)
					done()
					for _, cb := range cbs {
						cb()
					}
				},
			})
			return true
		},
		dismiss: func(from int, _ []sheetOp[int], animated bool, done func()) bool {
			fromVC := h.vcs[from]
			if fromVC == nil || fromVC.presented == 0 {
				return false
			}
			first := h.vcs[fromVC.presented]
			if fromVC.beingPresented || fromVC.beingDismissed || fromVC.coordinator != 0 ||
				first.beingPresented || first.beingDismissed || first.coordinator != 0 {
				h.rejections = append(h.rejections, fmt.Sprintf("dismiss from busy %d", from))
				return false
			}
			// Collect the entire stack above from.
			var stack []*fakeVC
			for c := fromVC.presented; c != 0; {
				vc := h.vcs[c]
				stack = append(stack, vc)
				c = vc.presented
			}
			teardown := func() {
				fromVC.presented = 0
				fromVC.coordinator = 0
				for i, vc := range stack {
					if i == 0 || !h.keepsPresenter {
						vc.presenting = 0
					}
					vc.presented = 0
					vc.beingDismissed = false
					vc.coordinator = 0
					vc.retained-- // UIKit releases dismissed VCs
				}
			}
			if !animated && h.syncUnanimated {
				teardown()
				done()
				return true
			}
			co := h.allocID()
			fromVC.coordinator = co
			for _, vc := range stack {
				vc.beingDismissed = true
				vc.coordinator = co
			}
			h.transitions = append(h.transitions, fakeTransition{
				kind:        "dismiss",
				from:        from,
				ctrl:        first.id,
				coordinator: co,
				finish: func(bool) {
					teardown()
					cbs := h.coCallbacks[co]
					delete(h.coCallbacks, co)
					done()
					for _, cb := range cbs {
						cb()
					}
				},
			})
			return true
		},
		releaseCtrl: func(ctrl int) {
			if vc := h.vcs[ctrl]; vc != nil {
				vc.retained--
			}
		},
		cancelPresent: func(op sheetOp[int]) {
			if vc := h.vcs[op.ctrl]; vc != nil {
				vc.liveSheet = false
				vc.detachedView = true
				vc.retained--
			}
			if h.nodeCtrl[op.nodeID] == op.ctrl {
				delete(h.nodeCtrl, op.nodeID)
			}
		},
		requeueOrphaned: func() {
			if h.closed || h.root == 0 {
				return
			}
			var orphaned []sheetOp[int]
			for _, nodeID := range h.sheetOrder {
				ctrl := h.nodeCtrl[nodeID]
				vc := h.vcs[ctrl]
				if vc == nil || !vc.liveSheet {
					continue
				}
				if h.q.hasPendingPresent(ctrl) || h.q.hasPendingDismiss(ctrl) {
					continue
				}
				if presenterOf(h.root, ctrl, h.presentedBy) != 0 || vc.beingPresented {
					continue
				}
				vc.liveSheet = false
				vc.retained--
				next := h.newSheetController(nodeID, vc.shownReported)
				h.nodeCtrl[nodeID] = next
				orphaned = append(orphaned, sheetOp[int]{
					kind:     sheetOpPresent,
					ctrl:     next,
					nodeID:   nodeID,
					animated: true,
					gen:      h.gen,
				})
			}
			h.q.prependPresents(orphaned)
		},
		onShown: func(op sheetOp[int]) {
			vc := h.vcs[op.ctrl]
			if h.gen != op.gen || vc == nil || !vc.liveSheet || vc.shownReported || h.nodeCtrl[op.nodeID] != op.ctrl {
				return
			}
			vc.shownReported = true
			h.events = append(h.events, fmt.Sprintf("shown:%d", op.nodeID))
		},
		onDismissed: func(op sheetOp[int]) {
			if h.gen == op.gen {
				h.events = append(h.events, fmt.Sprintf("dismissed:%d", op.nodeID))
			}
		},
	}
}

func (h *fakeSheetHarness) presentSheet(nodeID driver.NodeID, animated bool) int {
	ctrl := h.newSheetController(nodeID, false)
	h.nodeCtrl[nodeID] = ctrl
	if !slices.Contains(h.sheetOrder, nodeID) {
		h.sheetOrder = append(h.sheetOrder, nodeID)
	}
	h.q.enqueuePresent(ctrl, nodeID, animated, h.gen)
	return ctrl
}

func (h *fakeSheetHarness) dismissSheet(nodeID driver.NodeID, animated bool) {
	ctrl, ok := h.nodeCtrl[nodeID]
	if !ok {
		return
	}
	delete(h.nodeCtrl, nodeID)
	h.sheetOrder = slices.DeleteFunc(h.sheetOrder, func(id driver.NodeID) bool { return id == nodeID })
	vc := h.vcs[ctrl]
	if !vc.liveSheet {
		// Already swiped away by user.
		vc.retained--
		return
	}
	vc.liveSheet = false
	if h.q.enqueueOrCancelDismiss(ctrl, nodeID, !h.closed && animated, h.gen) {
		vc.detachedView = true
		vc.retained--
		if !h.closed {
			h.events = append(h.events, fmt.Sprintf("dismissed:%d", nodeID))
		}
	}
}

func (h *fakeSheetHarness) startInteractiveSwipe(nodeID driver.NodeID) {
	ctrl := h.nodeCtrl[nodeID]
	vc := h.vcs[ctrl]
	fromVC := h.vcs[vc.presenting]
	co := h.allocID()
	vc.beingDismissed = true
	vc.coordinator = co
	fromVC.coordinator = co
	h.transitions = append(h.transitions, fakeTransition{
		kind:        "swipe",
		from:        fromVC.id,
		ctrl:        ctrl,
		coordinator: co,
		finish: func(cancelled bool) {
			vc.beingDismissed = false
			vc.coordinator = 0
			fromVC.coordinator = 0
			cbs := h.coCallbacks[co]
			delete(h.coCallbacks, co)
			if !cancelled {
				fromVC.presented = 0
				vc.presenting = 0
				vc.retained-- // UIKit drops presented VC
				if vc.liveSheet {
					vc.liveSheet = false
					h.sheetOrder = slices.DeleteFunc(h.sheetOrder, func(id driver.NodeID) bool { return id == nodeID })
					h.events = append(h.events, fmt.Sprintf("swipeClose:%d", nodeID))
					h.events = append(h.events, fmt.Sprintf("dismissed:%d", nodeID))
				}
			}
			for _, cb := range cbs {
				cb()
			}
			if !cancelled {
				h.step()
			}
		},
	})
}

func (h *fakeSheetHarness) step() {
	h.q.step(h.host())
}

func (h *fakeSheetHarness) drainNextTurns() {
	for len(h.nextTurns) > 0 {
		fn := h.nextTurns[0]
		h.nextTurns = h.nextTurns[1:]
		fn()
	}
}

func (h *fakeSheetHarness) stepTransition(cancelled bool) bool {
	if len(h.transitions) == 0 {
		return false
	}
	tr := h.transitions[0]
	h.transitions = h.transitions[1:]
	tr.finish(cancelled)
	h.drainNextTurns()
	return true
}

func (h *fakeSheetHarness) drainAll() {
	for range 64 {
		progressed := h.stepTransition(false)
		if len(h.nextTurns) > 0 {
			h.drainNextTurns()
			progressed = true
		}
		if !progressed {
			break
		}
	}
}

func (h *fakeSheetHarness) closeSurface() {
	h.closed = true
	for _, id := range slices.Clone(h.sheetOrder) {
		h.dismissSheet(id, true)
	}
	for _, op := range h.q.cancelPendingPresents() {
		if vc := h.vcs[op.ctrl]; vc != nil {
			vc.liveSheet = false
			vc.detachedView = true
			vc.retained--
		}
		delete(h.nodeCtrl, op.nodeID)
	}
	h.sheetOrder = nil
	h.step()
}

func (h *fakeSheetHarness) assertClean(wantPresented []driver.NodeID) {
	h.t.Helper()
	if len(h.rejections) > 0 {
		h.t.Fatalf("unexpected UIKit transition rejections: %v", h.rejections)
	}
	var gotPresented []driver.NodeID
	for c := h.vcs[h.root].presented; c != 0; c = h.vcs[c].presented {
		gotPresented = append(gotPresented, h.vcs[c].nodeID)
	}
	if !slices.Equal(gotPresented, wantPresented) {
		h.t.Fatalf("presented sheet stack = %v, want %v", gotPresented, wantPresented)
	}
	for id, vc := range h.vcs {
		if id == h.root {
			continue
		}
		wantRetain := 0
		if slices.Contains(gotPresented, vc.nodeID) && h.nodeCtrl[vc.nodeID] == id {
			wantRetain = 2 // +1 Go sheet, +1 UIKit presenter
		}
		if vc.retained != wantRetain {
			h.t.Fatalf("controller %d (node %d) retain count = %d, want %d", id, vc.nodeID, vc.retained, wantRetain)
		}
	}
}

func TestWalkTopControllerSkipsDismissingControllers(t *testing.T) {
	h := newFakeSheetHarness(t)
	if got := h.topController(); got != h.root {
		t.Fatalf("idle topController = %d, want root %d", got, h.root)
	}

	ctrlA := h.presentSheet(10, true)
	h.step()
	h.drainAll()
	ctrlB := h.presentSheet(20, true)
	h.step()
	h.drainAll()

	if got := h.topController(); got != ctrlB {
		t.Fatalf("nested topController = %d, want ctrlB %d", got, ctrlB)
	}

	// While B is dismissing, topController stops at A.
	h.vcs[ctrlB].beingDismissed = true
	if got := h.topController(); got != ctrlA {
		t.Fatalf("topController while B dismissing = %d, want ctrlA %d", got, ctrlA)
	}

	// While A is dismissing, topController stops at root even with B above A.
	h.vcs[ctrlA].beingDismissed = true
	if got := h.topController(); got != h.root {
		t.Fatalf("topController while A dismissing = %d, want root %d", got, h.root)
	}
	h.vcs[ctrlA].beingDismissed = false
	h.vcs[ctrlB].beingDismissed = false

	// Windowless surface returns 0.
	savedRoot := h.root
	h.root = 0
	if got := h.topController(); got != 0 {
		t.Fatalf("windowless topController = %d, want 0", got)
	}
	h.root = savedRoot
}

func TestSheetQueueConsecutiveDismissAndPresentInOneBatch(t *testing.T) {
	h := newFakeSheetHarness(t)

	// Open Sheet A and let its presentation settle.
	h.presentSheet(10, true)
	h.step()
	h.drainAll()
	if !slices.Equal(h.events, []string{"shown:10"}) {
		t.Fatalf("after open A: events = %v, want [shown:10]", h.events)
	}

	// Close Sheet A and open Sheet B in the same commit (#5466).
	h.dismissSheet(10, true)
	ctrlB := h.presentSheet(20, true)
	h.step()

	// While Sheet A's dismissal is still in flight, Sheet B must stay queued
	// rather than calling presentViewController and being rejected by UIKit.
	if h.vcs[ctrlB].presenting != 0 || h.vcs[ctrlB].beingPresented {
		t.Fatal("Sheet B presented while Sheet A dismissal was still in flight")
	}
	if !h.q.busy() {
		t.Fatal("queue should report busy while Sheet A is dismissing and Sheet B is queued")
	}

	// Complete Sheet A's dismissal -> Sheet B immediately starts presenting.
	h.stepTransition(false)
	if h.vcs[ctrlB].presenting != h.root || !h.vcs[ctrlB].beingPresented {
		t.Fatalf("Sheet B did not start presenting once Sheet A finished dismissing: presenting=%d beingPresented=%v",
			h.vcs[ctrlB].presenting, h.vcs[ctrlB].beingPresented)
	}

	// Complete Sheet B's presentation -> EventModalShown fires for B.
	h.stepTransition(false)
	want := []string{"shown:10", "dismissed:10", "shown:20"}
	if !slices.Equal(h.events, want) {
		t.Fatalf("events = %v, want %v", h.events, want)
	}
	h.assertClean([]driver.NodeID{20})
}

func TestSheetQueuePresentDuringInFlightDismissal(t *testing.T) {
	h := newFakeSheetHarness(t)
	h.presentSheet(10, true)
	h.step()
	h.drainAll()

	// Commit 1 starts dismissing Sheet A.
	h.dismissSheet(10, true)
	h.step()

	// Commit 2 arrives mid-dismissal and opens Sheet B.
	ctrlB := h.presentSheet(20, true)
	h.step()
	if h.vcs[ctrlB].presenting != 0 {
		t.Fatal("Sheet B should remain queued while Sheet A is mid-dismissal")
	}

	h.drainAll()
	want := []string{"shown:10", "dismissed:10", "shown:20"}
	if !slices.Equal(h.events, want) {
		t.Fatalf("events = %v, want %v", h.events, want)
	}
	h.assertClean([]driver.NodeID{20})
}

func TestSheetQueueRapidCancelAndChainBeforePresentation(t *testing.T) {
	t.Run("cancel queued sheet B before A finishes dismissing", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.presentSheet(10, true)
		h.step()
		h.drainAll()

		// Batch 1: openA(false) + openB(true)
		h.dismissSheet(10, true)
		ctrlB := h.presentSheet(20, true)
		h.step()

		// Batch 2 (before A finishes dismissing): openB(false)
		h.dismissSheet(20, true)
		h.step()

		if !h.vcs[ctrlB].detachedView {
			t.Fatal("cancelled unpresented Sheet B did not detach its native view")
		}
		if h.vcs[ctrlB].retained != 0 {
			t.Fatalf("cancelled Sheet B retain count = %d, want 0", h.vcs[ctrlB].retained)
		}

		h.drainAll()
		// Sheet B never flashed on screen and never fired shown:20.
		want := []string{"shown:10", "dismissed:20", "dismissed:10"}
		if !slices.Equal(h.events, want) {
			t.Fatalf("events = %v, want %v", h.events, want)
		}
		h.assertClean(nil)
	})

	t.Run("chain A -> B -> cancel B + open C during dismissal", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.presentSheet(10, true)
		h.step()
		h.drainAll()

		// Batch 1: openA(false) + openB(true)
		h.dismissSheet(10, true)
		ctrlB := h.presentSheet(20, true)
		h.step()

		// Batch 2 (while A is still dismissing): openB(false) + openC(true)
		h.dismissSheet(20, true)
		h.presentSheet(30, true)
		h.step()

		if h.vcs[ctrlB].presenting != 0 || h.vcs[ctrlB].retained != 0 {
			t.Fatalf("Sheet B was not cleanly cancelled: presenting=%d retained=%d",
				h.vcs[ctrlB].presenting, h.vcs[ctrlB].retained)
		}

		h.drainAll()
		want := []string{"shown:10", "dismissed:20", "dismissed:10", "shown:30"}
		if !slices.Equal(h.events, want) {
			t.Fatalf("events = %v, want %v", h.events, want)
		}
		h.assertClean([]driver.NodeID{30})
	})
}

func TestSheetQueueDismissWhilePresentationStillInFlight(t *testing.T) {
	h := newFakeSheetHarness(t)

	// Batch 1 starts presenting Sheet A.
	h.presentSheet(10, true)
	h.step()

	// Batch 2 arrives mid-entrance: close Sheet A and open Sheet B.
	h.dismissSheet(10, true)
	h.presentSheet(20, true)
	h.step()

	h.drainAll()
	// Closing Sheet A before its entrance finished suppresses shown:10,
	// dismisses A cleanly, and then presents B.
	want := []string{"dismissed:10", "shown:20"}
	if !slices.Equal(h.events, want) {
		t.Fatalf("events = %v, want %v", h.events, want)
	}
	h.assertClean([]driver.NodeID{20})
}

func TestSheetQueueNestedSheetsAndSiblingDismissal(t *testing.T) {
	t.Run("nested open A+B, replace B with C, coalesce close A+C", func(t *testing.T) {
		h := newFakeSheetHarness(t)

		// Open both A and B in the same batch: B waits for A's entrance, then stacks on A.
		h.presentSheet(10, true)
		h.presentSheet(20, true)
		h.step()
		h.drainAll()
		h.assertClean([]driver.NodeID{10, 20})
		if !slices.Equal(h.events, []string{"shown:10", "shown:20"}) {
			t.Fatalf("nested open events = %v", h.events)
		}

		// Close B and open C on top of A in one batch.
		h.dismissSheet(20, true)
		h.presentSheet(30, true)
		h.step()
		h.drainAll()
		h.assertClean([]driver.NodeID{10, 30})

		// Close both C and A and open D in one batch -> C and A coalesce into ONE UIKit dismissal.
		h.dismissSheet(30, true)
		h.dismissSheet(10, true)
		h.presentSheet(40, true)
		h.step()
		if len(h.transitions) != 1 || h.transitions[0].from != h.root {
			t.Fatalf("expected 1 coalesced dismissal from root %d, got %+v", h.root, h.transitions)
		}
		h.drainAll()
		h.assertClean([]driver.NodeID{40})
		want := []string{"shown:10", "shown:20", "dismissed:20", "shown:30", "dismissed:30", "dismissed:10", "shown:40"}
		if !slices.Equal(h.events, want) {
			t.Fatalf("events = %v, want %v", h.events, want)
		}
	})

	for _, keepsPresenter := range []bool{false, true} {
		t.Run(fmt.Sprintf("closing underlying sibling sheet A re-presents still-open sheet B, keeping its presenter %v", keepsPresenter), func(t *testing.T) {
			h := newFakeSheetHarness(t)
			h.keepsPresenter = keepsPresenter
			h.presentSheet(10, true)
			h.presentSheet(20, true)
			h.step()
			h.drainAll()

			// Close only underlying sheet A while sibling sheet B remains open.
			h.dismissSheet(10, true)
			h.step()
			h.drainAll()

			// Sheet B stays visible on root without duplicate EventModalShown.
			h.assertClean([]driver.NodeID{20})
			want := []string{"shown:10", "shown:20", "dismissed:10"}
			if !slices.Equal(h.events, want) {
				t.Fatalf("events = %v, want %v", h.events, want)
			}
		})
		t.Run(fmt.Sprintf("closing sheet B while underlying sheet A takes it along, keeping its presenter %v", keepsPresenter), func(t *testing.T) {
			h := newFakeSheetHarness(t)
			h.keepsPresenter = keepsPresenter
			h.presentSheet(10, true)
			h.presentSheet(20, true)
			h.step()
			h.drainAll()
			h.dismissSheet(10, true)
			h.step()
			h.dismissSheet(20, true)
			h.step()
			h.drainAll()
			h.assertClean(nil)
			want := []string{"shown:10", "shown:20", "dismissed:10", "dismissed:20"}
			if !slices.Equal(h.events, want) || h.q.busy() {
				t.Fatalf("events = %v, want %v, queue busy %v", h.events, want, h.q.busy())
			}
		})
	}
}

func TestSheetQueueWaitsForInteractiveSwipeCoordinator(t *testing.T) {
	t.Run("swipe finishes dismissing A then presents queued B", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.presentSheet(10, true)
		h.step()
		h.drainAll()

		// User begins interactive swipe-to-dismiss on A.
		h.startInteractiveSwipe(10)

		// While user's finger is mid-swipe, app opens Sheet B.
		ctrlB := h.presentSheet(20, true)
		h.step()
		if h.vcs[ctrlB].presenting != 0 {
			t.Fatal("Sheet B presented while interactive swipe coordinator was active")
		}

		// User completes swipe; engine cleanup deletes A; B presents on root.
		h.stepTransition(false)
		h.dismissSheet(10, true)
		h.drainAll()

		h.assertClean([]driver.NodeID{20})
		want := []string{"shown:10", "swipeClose:10", "dismissed:10", "shown:20"}
		if !slices.Equal(h.events, want) {
			t.Fatalf("events = %v, want %v", h.events, want)
		}
	})

	t.Run("cancelled interactive swipe snaps A back then presents B over A", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.presentSheet(10, true)
		h.step()
		h.drainAll()

		h.startInteractiveSwipe(10)
		h.presentSheet(20, true)
		h.step()

		// User cancels swipe so A stays open -> coordinator finishes -> B presents on top of A.
		h.stepTransition(true)
		h.drainAll()

		h.assertClean([]driver.NodeID{10, 20})
		want := []string{"shown:10", "shown:20"}
		if !slices.Equal(h.events, want) {
			t.Fatalf("events = %v, want %v", h.events, want)
		}
	})
}

func TestSheetQueueSurfaceCloseAndEngineGeneration(t *testing.T) {
	t.Run("close surface while A is dismissing and B is queued", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.presentSheet(10, true)
		h.step()
		h.drainAll()

		h.dismissSheet(10, true)
		ctrlB := h.presentSheet(20, true)
		h.step()

		h.closeSurface()
		if h.vcs[ctrlB].presenting != 0 || h.vcs[ctrlB].retained != 0 {
			t.Fatalf("queued Sheet B was not immediately released on close: presenting=%d retained=%d",
				h.vcs[ctrlB].presenting, h.vcs[ctrlB].retained)
		}
		h.drainAll()
		h.assertClean(nil)
		// Stale events must not fire after surface close.
		if !slices.Equal(h.events, []string{"shown:10"}) {
			t.Fatalf("events = %v, want [shown:10]", h.events)
		}
	})

	t.Run("close surface while A is mid-presentation dismisses A cleanly once entrance settles", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.syncUnanimated = true
		h.presentSheet(10, true)
		h.step()

		// Surface closes mid-presentation of A.
		h.closeSurface()
		h.drainAll()
		h.assertClean(nil)
		if len(h.events) != 0 {
			t.Fatalf("events after close mid-presentation = %v, want empty", h.events)
		}
	})

	t.Run("engine generation change suppresses stale events while keeping queue moving", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.presentSheet(10, true)
		h.step()
		h.drainAll()

		// Old engine closes Sheet A, then a new engine starts on the reused surface
		// and opens Sheet B with overlapping NodeID 10.
		h.dismissSheet(10, true)
		h.step()
		h.gen++
		h.presentSheet(10, true)
		h.step()
		h.drainAll()

		// Old engine's dismissed:10 is suppressed for the new engine, while new engine's shown:10 fires.
		want := []string{"shown:10", "shown:10"}
		if !slices.Equal(h.events, want) {
			t.Fatalf("events = %v, want %v", h.events, want)
		}
		h.assertClean([]driver.NodeID{10})
	})

	t.Run("transient presentation rejection retries on next turn instead of dropping sheet", func(t *testing.T) {
		h := newFakeSheetHarness(t)
		h.rejectNextCount = 1
		h.presentSheet(10, true)
		h.step()
		if !h.q.busy() {
			t.Fatal("queue should remain busy waiting for retry turn")
		}
		h.drainAll()
		h.assertClean([]driver.NodeID{10})
		if !slices.Equal(h.events, []string{"shown:10"}) {
			t.Fatalf("events = %v, want [shown:10]", h.events)
		}
	})
}
