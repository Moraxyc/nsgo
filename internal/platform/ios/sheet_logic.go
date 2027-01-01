package ios

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// walkTopController walks presented(c) starting from root, stopping before zero
// or any controller for which skip(p) reports that it is being dismissed.
func walkTopController[ID comparable](root ID, presented func(ID) ID, skip func(ID) bool) ID {
	var zero ID
	if root == zero {
		return zero
	}
	top := root
	for p, steps := presented(top), 0; p != zero && steps < 64 && !skip(p); p, steps = presented(top), steps+1 {
		top = p
	}
	return top
}

// inspectControllerChain walks the presentedViewController chain starting from
// root and returns:
//   - top: the topmost controller before any controller skipped by skipAsTop
//   - busy: whether any controller on the chain currently has an active UIKit
//     transition (a non-zero transitionCoordinator or transitionActive)
//   - coordinator: the first non-zero transitionCoordinator on the chain
func inspectControllerChain[ID comparable](
	root ID,
	presented func(ID) ID,
	skipAsTop func(ID) bool,
	transitionActive func(ID) bool,
	coordinatorOf func(ID) ID,
) (top ID, busy bool, coordinator ID) {
	var zero ID
	if root == zero {
		return zero, false, zero
	}
	top = root
	topLocked := false
	for c, steps := root, 0; c != zero && steps < 64; c, steps = presented(c), steps+1 {
		if c != root {
			if skipAsTop(c) {
				topLocked = true
			} else if !topLocked {
				top = c
			}
		}
		if co := coordinatorOf(c); co != zero {
			busy = true
			if coordinator == zero {
				coordinator = co
			}
		}
		if transitionActive(c) {
			busy = true
		}
	}
	return top, busy, coordinator
}

// presenterOf is the controller that presents ctrl on the chain presented from root, or zero when ctrl is not on it. A controller's own presentingViewController does not say so: on iOS 18 a sheet that left with the one under it keeps it.
func presenterOf[ID comparable](root, ctrl ID, presented func(ID) ID) ID {
	var zero ID
	if root == zero || ctrl == zero {
		return zero
	}
	for c, steps := root, 0; c != zero && steps < 64; c, steps = presented(c), steps+1 {
		if presented(c) == ctrl {
			return c
		}
	}
	return zero
}

// isPresentedWithin reports whether ctrl is presented directly or transitively
// by ancestor along presenting(c).
func isPresentedWithin[ID comparable](ctrl, ancestor ID, presenting func(ID) ID) bool {
	var zero ID
	if ctrl == zero || ancestor == zero {
		return false
	}
	for p, steps := presenting(ctrl), 0; p != zero && steps < 64; p, steps = presenting(p), steps+1 {
		if p == ancestor {
			return true
		}
	}
	return false
}

type sheetOpKind uint8

const (
	sheetOpPresent sheetOpKind = iota + 1
	sheetOpDismiss
)

type sheetOp[ID comparable] struct {
	kind     sheetOpKind
	ctrl     ID
	nodeID   driver.NodeID
	animated bool
	gen      uint64
}

type sheetHost[ID comparable] struct {
	closed          func() bool
	inspectChain    func() (top ID, busy bool, coordinator ID)
	presentingOf    func(ctrl ID) ID
	controllerBusy  func(ctrl ID) (busy bool, coordinator ID)
	waitCoordinator func(coordinator ID, resume func()) bool
	waitNextTurn    func(resume func())
	present         func(top, ctrl ID, animated bool, done func()) (accepted bool)
	dismiss         func(from ID, batch []sheetOp[ID], animated bool, done func()) (accepted bool)
	releaseCtrl     func(ctrl ID)
	cancelPresent   func(op sheetOp[ID])
	requeueOrphaned func()
	onShown         func(op sheetOp[ID])
	onDismissed     func(op sheetOp[ID])
}

const maxCoordinatorlessSpins = 8

// sheetQueue serializes UIKit sheet presentations and dismissals on a surface
// so consecutive sheet transitions wait for in-flight presentations, dismissals,
// and interactive swipe transitions instead of dropping incoming sheets.
type sheetQueue[ID comparable] struct {
	ops                []sheetOp[ID]
	inFlight           bool
	waitingCoordinator bool
	spins              int
	rejectSpins        int
}

func (q *sheetQueue[ID]) enqueuePresent(ctrl ID, nodeID driver.NodeID, animated bool, gen uint64) {
	q.ops = append(q.ops, sheetOp[ID]{
		kind:     sheetOpPresent,
		ctrl:     ctrl,
		nodeID:   nodeID,
		animated: animated,
		gen:      gen,
	})
}

func (q *sheetQueue[ID]) prependPresents(ops []sheetOp[ID]) {
	if len(ops) == 0 {
		return
	}
	q.ops = slices.Concat(ops, q.ops)
}

// enqueueOrCancelDismiss removes ctrl from the queue and returns true when ctrl
// is still waiting to be presented, so it never flashes on screen. Otherwise it
// enqueues a serialized dismissal for ctrl and returns false.
func (q *sheetQueue[ID]) enqueueOrCancelDismiss(ctrl ID, nodeID driver.NodeID, animated bool, gen uint64) bool {
	if i := slices.IndexFunc(q.ops, func(op sheetOp[ID]) bool {
		return op.kind == sheetOpPresent && op.ctrl == ctrl
	}); i >= 0 {
		q.ops = slices.Delete(q.ops, i, i+1)
		return true
	}
	q.ops = append(q.ops, sheetOp[ID]{
		kind:     sheetOpDismiss,
		ctrl:     ctrl,
		nodeID:   nodeID,
		animated: animated,
		gen:      gen,
	})
	return false
}

func (q *sheetQueue[ID]) hasPendingPresent(ctrl ID) bool {
	return slices.ContainsFunc(q.ops, func(op sheetOp[ID]) bool {
		return op.kind == sheetOpPresent && op.ctrl == ctrl
	})
}

func (q *sheetQueue[ID]) hasPendingDismiss(ctrl ID) bool {
	return slices.ContainsFunc(q.ops, func(op sheetOp[ID]) bool {
		return op.kind == sheetOpDismiss && op.ctrl == ctrl
	})
}

func (q *sheetQueue[ID]) busy() bool {
	return q.inFlight || q.waitingCoordinator || len(q.ops) > 0
}

// cancelPendingPresents removes and returns all unstarted presentations and
// forces remaining queued dismissals to run without animation on teardown.
func (q *sheetQueue[ID]) cancelPendingPresents() []sheetOp[ID] {
	var cancelled []sheetOp[ID]
	kept := q.ops[:0]
	for _, op := range q.ops {
		if op.kind == sheetOpPresent {
			cancelled = append(cancelled, op)
			continue
		}
		op.animated = false
		kept = append(kept, op)
	}
	clear(q.ops[len(kept):])
	q.ops = kept
	return cancelled
}

func (q *sheetQueue[ID]) popPresent() (sheetOp[ID], bool) {
	if len(q.ops) == 0 || q.ops[0].kind != sheetOpPresent {
		var zero sheetOp[ID]
		return zero, false
	}
	op := q.ops[0]
	copy(q.ops, q.ops[1:])
	q.ops[len(q.ops)-1] = sheetOp[ID]{}
	q.ops = q.ops[:len(q.ops)-1]
	return op, true
}

func (q *sheetQueue[ID]) popDismissBatch(presenting func(ID) ID) (from ID, batch []sheetOp[ID], ok bool) {
	var zero ID
	if len(q.ops) == 0 || q.ops[0].kind != sheetOpDismiss {
		return zero, nil, false
	}
	pop := func(n int) []sheetOp[ID] {
		out := slices.Clone(q.ops[:n])
		copy(q.ops, q.ops[n:])
		clear(q.ops[len(q.ops)-n:])
		q.ops = q.ops[:len(q.ops)-n]
		return out
	}
	firstFrom := presenting(q.ops[0].ctrl)
	if firstFrom == zero {
		return zero, pop(1), true
	}
	m := 1
	for m < len(q.ops) && q.ops[m].kind == sheetOpDismiss {
		m++
	}
	from = firstFrom
	for range 64 {
		inPrefix := slices.ContainsFunc(q.ops[:m], func(op sheetOp[ID]) bool {
			return op.ctrl == from
		})
		if !inPrefix {
			break
		}
		up := presenting(from)
		if up == zero {
			break
		}
		from = up
	}
	count := 1
	for count < m {
		c := q.ops[count].ctrl
		if presenting(c) != zero && !isPresentedWithin(c, from, presenting) {
			break
		}
		count++
	}
	return from, pop(count), true
}

func (q *sheetQueue[ID]) step(h sheetHost[ID]) {
	var zero ID
	for len(q.ops) > 0 && !q.inFlight && !q.waitingCoordinator {
		top, chainBusy, coordinator := h.inspectChain()
		if !chainBusy && q.ops[0].kind == sheetOpDismiss {
			if from := h.presentingOf(q.ops[0].ctrl); from != zero {
				if b, co := h.controllerBusy(from); b {
					chainBusy, coordinator = true, co
				} else if b, co := h.controllerBusy(q.ops[0].ctrl); b {
					chainBusy, coordinator = true, co
				}
			}
		}
		if chainBusy {
			if coordinator != zero {
				q.spins = 0
				q.waitingCoordinator = true
				resumed := false
				resume := func() {
					if resumed {
						return
					}
					resumed = true
					q.waitingCoordinator = false
					q.step(h)
				}
				if !h.waitCoordinator(coordinator, resume) && !resumed {
					h.waitNextTurn(resume)
				}
				return
			}
			if q.spins < maxCoordinatorlessSpins {
				q.spins++
				q.waitingCoordinator = true
				h.waitNextTurn(func() {
					q.waitingCoordinator = false
					q.step(h)
				})
				return
			}
		}
		q.spins = 0

		if q.ops[0].kind == sheetOpPresent {
			op, _ := q.popPresent()
			if h.closed() {
				h.cancelPresent(op)
				continue
			}
			if top == zero {
				q.rejectSpins = 0
				h.onShown(op)
				continue
			}
			q.inFlight = true
			finished := false
			done := func() {
				if finished {
					return
				}
				finished = true
				q.inFlight = false
				if !h.closed() {
					h.onShown(op)
				}
				q.step(h)
			}
			if !h.present(top, op.ctrl, op.animated, done) && !finished {
				finished = true
				q.inFlight = false
				if !h.closed() && q.rejectSpins < maxCoordinatorlessSpins {
					q.rejectSpins++
					q.prependPresents([]sheetOp[ID]{op})
					q.waitingCoordinator = true
					h.waitNextTurn(func() {
						q.waitingCoordinator = false
						q.step(h)
					})
					return
				}
				q.rejectSpins = 0
			} else {
				q.rejectSpins = 0
			}
			continue
		}

		from, batch, ok := q.popDismissBatch(h.presentingOf)
		if !ok {
			return
		}
		if from == zero {
			for _, d := range batch {
				h.releaseCtrl(d.ctrl)
				if !h.closed() {
					h.onDismissed(d)
				}
			}
			if !h.closed() {
				h.requeueOrphaned()
			}
			continue
		}
		animated := false
		if !h.closed() {
			for _, d := range batch {
				if d.animated {
					animated = true
					break
				}
			}
		}
		q.inFlight = true
		finished := false
		done := func() {
			if finished {
				return
			}
			finished = true
			q.inFlight = false
			if !h.closed() {
				for _, d := range batch {
					h.onDismissed(d)
				}
				h.requeueOrphaned()
			}
			q.step(h)
		}
		accepted := h.dismiss(from, batch, animated, done)
		for _, d := range batch {
			h.releaseCtrl(d.ctrl)
		}
		if !accepted && !finished {
			done()
		}
	}
}
