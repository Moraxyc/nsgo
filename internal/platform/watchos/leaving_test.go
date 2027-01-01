package watchos

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type decodedOp struct {
	op        byte
	id        driver.NodeID
	parent    driver.NodeID
	before    driver.NodeID
	kind      byte
	frame     driver.Bounds
	opacity   float64
	hidden    bool
	clips     bool
	transform [6]float64
	clipPath  bool
	pathRect  driver.Bounds
	pathRadii [4]float64
	blur      float64
	flag      bool
}

// decodeOps parses the binary op stream written by writer, matching Host.swift's Reader.
func decodeOps(t *testing.T, buf []byte) []decodedOp {
	t.Helper()
	var ops []decodedOp
	at := 0
	u8 := func() byte {
		if at >= len(buf) {
			t.Fatalf("truncated u8 at %d", at)
		}
		v := buf[at]
		at++
		return v
	}
	u32 := func() uint32 {
		if at+4 > len(buf) {
			t.Fatalf("truncated u32 at %d", at)
		}
		v := binary.LittleEndian.Uint32(buf[at : at+4])
		at += 4
		return v
	}
	f64 := func() float64 {
		if at+8 > len(buf) {
			t.Fatalf("truncated f64 at %d", at)
		}
		v := math.Float64frombits(binary.LittleEndian.Uint64(buf[at : at+8]))
		at += 8
		return v
	}
	for at < len(buf) {
		op := u8()
		var d decodedOp
		d.op = op
		switch op {
		case opCreate:
			d.id = driver.NodeID(u32())
			d.kind = u8()
		case opInsert:
			d.id = driver.NodeID(u32())
			d.parent = driver.NodeID(u32())
			d.before = driver.NodeID(u32())
		case opRemove, opDelete, opRedraw, opFocus, opBlur, opRoot, opDismiss, opRetire:
			d.id = driver.NodeID(u32())
		case opFrame:
			d.id = driver.NodeID(u32())
			d.frame = driver.Bounds{
				Origin: driver.Point{X: driver.Points(f64()), Y: driver.Points(f64())},
				Size:   driver.Size{Width: driver.Points(f64()), Height: driver.Points(f64())},
			}
		case opLook:
			d.id = driver.NodeID(u32())
			d.opacity = f64()
			d.hidden = u8() != 0
			d.clips = u8() != 0
			for range 8 { // 4 radii + 4 insets
				_ = f64()
			}
			for i := range 6 {
				d.transform[i] = f64()
			}
			d.clipPath = u8() != 0
			d.pathRect = driver.Bounds{
				Origin: driver.Point{X: driver.Points(f64()), Y: driver.Points(f64())},
				Size:   driver.Size{Width: driver.Points(f64()), Height: driver.Points(f64())},
			}
			for i := range 4 {
				d.pathRadii[i] = f64()
			}
			d.blur = f64()
		case opCull, opLock:
			d.id = driver.NodeID(u32())
			d.flag = u8() != 0
		default:
			t.Fatalf("unexpected op %d at offset %d", op, at-1)
		}
		ops = append(ops, d)
	}
	return ops
}

func takeOps(t *testing.T, tr *watchTree) []decodedOp {
	t.Helper()
	ops := decodeOps(t, tr.w.buf)
	tr.w.buf = tr.w.buf[:0]
	return ops
}

func hasOp(ops []decodedOp, op byte, id driver.NodeID) bool {
	for _, o := range ops {
		if o.op == op && o.id == id {
			return true
		}
	}
	return false
}

func lastLookOp(ops []decodedOp, id driver.NodeID) (decodedOp, bool) {
	for _, op := range slices.Backward(ops) {
		if op.op == opLook && op.id == id {
			return op, true
		}
	}
	return decodedOp{}, false
}

func rectBounds(x, y, w, h driver.Points) driver.Bounds {
	return driver.Bounds{Origin: driver.Point{X: x, Y: y}, Size: driver.Size{Width: w, Height: h}}
}

func nearFloat(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestLeavingGhostFadesOutAndEmitsDelayedDelete(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)

	tr.batch = 1
	root := tr.createNode(driver.KindView, 1)
	card := tr.createNode(driver.KindView, 2)
	child := tr.createNode(driver.KindText, 3)
	tr.insertNode(card, root, nil, nil, t0)
	tr.insertNode(child, card, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(card, rectBounds(10, 20, 100, 80), nil, t0)
	tr.setNodeFrame(child, rectBounds(5, 5, 40, 20), nil, t0)
	st := driver.DefaultViewStyle
	st.Opacity = 0.8
	tr.setNodeStyle(card, &st, t0, false)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)

	cardHost, childHost := card.hostID, child.hostID

	// Delete card and its child during a 400ms linear opacity layout animation.
	tr.batch = 2
	delStart := t0.Add(time.Second)
	leave := &driver.LayoutTransition{Curve: driver.LayoutLinear, Property: driver.LayoutOpacity, Duration: 400 * time.Millisecond}

	var retired, destroyed []driver.NodeID
	onRetire := func(n *watchNode) { retired = append(retired, n.hostID) }
	onDestroy := func(n *watchNode) { destroyed = append(destroyed, n.hostID) }

	if !tr.deleteNode(card, leave, delStart, onRetire, onDestroy) {
		t.Fatal("expected card to be retained as a leaving ghost")
	}
	if !tr.deleteNode(child, nil, delStart, onRetire, onDestroy) {
		t.Fatal("expected child inside leaving card to retire with it")
	}
	tr.flushNodeLooks(delStart)
	ops := takeOps(t, &tr)

	if hasOp(ops, opDelete, cardHost) || hasOp(ops, opDelete, childHost) {
		t.Fatalf("emitted immediate opDelete during leaving animation: %+v", ops)
	}
	if !hasOp(ops, opRetire, cardHost) || !hasOp(ops, opRetire, childHost) {
		t.Fatalf("expected opRetire for card (%d) and child (%d), got %+v", cardHost, childHost, ops)
	}
	if tr.node(2) != nil || tr.node(3) != nil {
		t.Fatal("logical IDs were not freed immediately upon retirement")
	}
	if tr.hostNode(cardHost) != card || tr.hostNode(childHost) != child {
		t.Fatal("hostNode lookup lost retired ghost or its child")
	}
	if len(root.children) != 0 || len(root.leaving) != 1 || root.leaving[0] != card {
		t.Fatalf("root children=%d leaving=%d, want 0 and 1", len(root.children), len(root.leaving))
	}
	if len(card.children) != 1 || card.children[0] != child {
		t.Fatalf("leaving card lost retired child: %+v", card.children)
	}
	if len(tr.motions) != 1 || !tr.motions[card] {
		t.Fatalf("motions = %v, want only leaving card", tr.motions)
	}
	if len(destroyed) != 0 {
		t.Fatalf("onDestroy ran before exit finished: %v", destroyed)
	}

	// Step to 25% (100ms): opacity should be 0.8 * 0.75 = 0.6, no opDelete.
	t100 := delStart.Add(100 * time.Millisecond)
	tr.stepNodes(t100, onDestroy)
	tr.flushNodeLooks(t100)
	ops = takeOps(t, &tr)
	if hasOp(ops, opDelete, cardHost) || hasOp(ops, opDelete, childHost) {
		t.Fatalf("premature opDelete at 100ms: %+v", ops)
	}
	lk, ok := lastLookOp(ops, cardHost)
	if !ok || !nearFloat(lk.opacity, 0.6, 1e-4) {
		t.Fatalf("at 100ms look = (%+v, %v), want opacity 0.6", lk, ok)
	}
	if hasOp(ops, opFrame, cardHost) {
		t.Fatalf("leaving ghost unnecessarily re-emitted unchanged opFrame: %+v", ops)
	}

	// Step to 50% (200ms): opacity should be 0.8 * 0.5 = 0.4.
	t200 := delStart.Add(200 * time.Millisecond)
	tr.stepNodes(t200, onDestroy)
	tr.flushNodeLooks(t200)
	ops = takeOps(t, &tr)
	lk, ok = lastLookOp(ops, cardHost)
	if !ok || !nearFloat(lk.opacity, 0.4, 1e-4) {
		t.Fatalf("at 200ms look = (%+v, %v), want opacity 0.4", lk, ok)
	}

	// Step to completion (400ms): emits opDelete for both child and card, frees host IDs.
	t400 := delStart.Add(400 * time.Millisecond)
	tr.stepNodes(t400, onDestroy)
	tr.flushNodeLooks(t400)
	ops = takeOps(t, &tr)
	if !hasOp(ops, opDelete, childHost) || !hasOp(ops, opDelete, cardHost) {
		t.Fatalf("at 400ms expected opDelete for child (%d) and card (%d), got %+v", childHost, cardHost, ops)
	}
	if tr.hostNode(cardHost) != nil || tr.hostNode(childHost) != nil {
		t.Fatal("hostNode still retains completed ghost")
	}
	if len(tr.leaving) != 0 || len(root.leaving) != 0 || len(tr.motions) != 0 {
		t.Fatalf("leftover state: leaving=%d root.leaving=%d motions=%d", len(tr.leaving), len(root.leaving), len(tr.motions))
	}
	if tr.ids.live() != 1 {
		t.Fatalf("live host IDs = %d, want 1 (root only)", tr.ids.live())
	}
	if !slices.Equal(retired, []driver.NodeID{cardHost, childHost}) {
		t.Fatalf("onRetire called with %v, want [%d %d]", retired, cardHost, childHost)
	}
	if !slices.Equal(destroyed, []driver.NodeID{childHost, cardHost}) {
		t.Fatalf("onDestroy called with %v, want [%d %d]", destroyed, childHost, cardHost)
	}
}

func TestLeavingGhostScaleDelaySpringAndMidEntrance(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)

	tr.batch = 1
	root := tr.createNode(driver.KindView, 1)
	scaled := tr.createNode(driver.KindView, 2)
	delayed := tr.createNode(driver.KindView, 3)
	spring := tr.createNode(driver.KindView, 4)
	tr.insertNode(scaled, root, nil, nil, t0)
	tr.insertNode(delayed, root, nil, nil, t0)
	tr.insertNode(spring, root, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(scaled, rectBounds(0, 0, 100, 60), nil, t0)
	tr.setNodeFrame(delayed, rectBounds(0, 60, 80, 40), nil, t0)
	tr.setNodeFrame(spring, rectBounds(0, 100, 80, 40), nil, t0)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)

	// 1. Scale exit: shrinks around center (50, 30) while keeping opacity 1.
	t1 := t0.Add(time.Second)
	scale := &driver.LayoutTransition{Curve: driver.LayoutLinear, Property: driver.LayoutScale, Duration: 200 * time.Millisecond}
	if !tr.deleteNode(scaled, scale, t1, nil, nil) {
		t.Fatal("scaled view did not leave")
	}
	tr.flushNodeLooks(t1)
	_ = takeOps(t, &tr)

	tHalf := t1.Add(100 * time.Millisecond)
	tr.stepNodes(tHalf, nil)
	tr.flushNodeLooks(tHalf)
	ops := takeOps(t, &tr)
	lk, ok := lastLookOp(ops, scaled.hostID)
	if !ok || !nearFloat(lk.opacity, 1, 1e-4) {
		t.Fatalf("scale exit changed opacity: %+v (ok=%v)", lk, ok)
	}
	// Scale 0.5 about center (50, 30) => a=0.5, d=0.5, tx=25, ty=15.
	if !nearFloat(lk.transform[0], 0.5, 1e-3) || !nearFloat(lk.transform[3], 0.5, 1e-3) ||
		!nearFloat(lk.transform[4], 25, 1e-2) || !nearFloat(lk.transform[5], 15, 1e-2) {
		t.Fatalf("scale exit transform = %v, want [0.5 0 0 0.5 25 15]", lk.transform)
	}
	tr.stepNodes(t1.Add(200*time.Millisecond), nil)
	ops = takeOps(t, &tr)
	if !hasOp(ops, opDelete, scaled.hostID) {
		t.Fatalf("scale exit did not emit opDelete at end: %+v", ops)
	}

	// 2. Delayed exit: holds full opacity during delay, fades after delay, deletes at delay+duration.
	t2 := t1.Add(time.Second)
	late := &driver.LayoutTransition{Curve: driver.LayoutLinear, Property: driver.LayoutOpacity, Delay: 100 * time.Millisecond, Duration: 200 * time.Millisecond}
	if !tr.deleteNode(delayed, late, t2, nil, nil) {
		t.Fatal("delayed view did not leave")
	}
	tr.flushNodeLooks(t2)
	_ = takeOps(t, &tr)

	tr.stepNodes(t2.Add(50*time.Millisecond), nil)
	tr.flushNodeLooks(t2.Add(50 * time.Millisecond))
	ops = takeOps(t, &tr)
	if hasOp(ops, opDelete, delayed.hostID) {
		t.Fatal("delayed ghost deleted during delay")
	}
	if op, found := lastLookOp(ops, delayed.hostID); found && !nearFloat(op.opacity, 1, 1e-4) {
		t.Fatalf("delayed ghost faded during delay: opacity=%v", op.opacity)
	}
	tr.stepNodes(t2.Add(200*time.Millisecond), nil)
	tr.flushNodeLooks(t2.Add(200 * time.Millisecond))
	ops = takeOps(t, &tr)
	lk, ok = lastLookOp(ops, delayed.hostID)
	if !ok || !nearFloat(lk.opacity, 0.5, 1e-4) {
		t.Fatalf("delayed ghost at midpoint = (%+v, %v), want opacity 0.5", lk, ok)
	}
	tr.stepNodes(t2.Add(300*time.Millisecond), nil)
	ops = takeOps(t, &tr)
	if !hasOp(ops, opDelete, delayed.hostID) {
		t.Fatal("delayed ghost did not emit opDelete at delay+duration")
	}

	// 3. Spring exit: runs until settled, clamps opacity in [0, 1], then emits opDelete.
	t3 := t2.Add(time.Second)
	springTr := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.5, Property: driver.LayoutOpacity}
	if !tr.deleteNode(spring, &springTr, t3, nil, nil) {
		t.Fatal("spring view did not leave")
	}
	tr.flushNodeLooks(t3)
	_ = takeOps(t, &tr)

	for step := 1; step <= 20; step++ {
		at := t3.Add(time.Duration(step) * 20 * time.Millisecond)
		tr.stepNodes(at, nil)
		tr.flushNodeLooks(at)
		for _, o := range takeOps(t, &tr) {
			if o.op == opLook && o.id == spring.hostID && (o.opacity < 0 || o.opacity > 1) {
				t.Fatalf("spring exit opacity out of [0,1]: %v", o.opacity)
			}
		}
	}
	end := t3.Add(springTr.End() + time.Second)
	tr.stepNodes(end, nil)
	ops = takeOps(t, &tr)
	if !hasOp(ops, opDelete, spring.hostID) && tr.hostNode(spring.hostID) != nil {
		t.Fatalf("spring exit did not finish and delete by %v", springTr.End())
	}

	// 4. Mid-entrance deletion: starts leaving smoothly from current appear progress (0.4), not 1.0.
	t4 := end.Add(time.Second)
	in := &driver.LayoutTransition{Curve: driver.LayoutLinear, Property: driver.LayoutOpacity, Duration: 500 * time.Millisecond}
	entering := tr.createNode(driver.KindView, 5)
	tr.insertNode(entering, root, nil, in, t4)
	tr.setNodeFrame(entering, rectBounds(0, 0, 50, 50), nil, t4)
	tr.flushNodeLooks(t4)
	_ = takeOps(t, &tr)

	tMidIn := t4.Add(200 * time.Millisecond) // part = 0.4
	tr.stepNodes(tMidIn, nil)
	tr.flushNodeLooks(tMidIn)
	_ = takeOps(t, &tr)

	out := &driver.LayoutTransition{Curve: driver.LayoutLinear, Property: driver.LayoutOpacity, Duration: 200 * time.Millisecond}
	if !tr.deleteNode(entering, out, tMidIn, nil, nil) {
		t.Fatal("entering view did not leave")
	}
	tr.stepNodes(tMidIn.Add(100*time.Millisecond), nil) // halfway out from 0.4 => 0.2
	tr.flushNodeLooks(tMidIn.Add(100 * time.Millisecond))
	ops = takeOps(t, &tr)
	lk, ok = lastLookOp(ops, entering.hostID)
	if !ok || !nearFloat(lk.opacity, 0.2, 1e-4) {
		t.Fatalf("mid-entrance leave opacity = (%+v, %v), want 0.2", lk, ok)
	}
}

func TestImmediateIDReuseDoesNotCollideWithLeavingGhost(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)

	tr.batch = 1
	root := tr.createNode(driver.KindView, 1)
	oldCard := tr.createNode(driver.KindView, 2)
	oldChild := tr.createNode(driver.KindText, 3)
	sibling := tr.createNode(driver.KindView, 4)
	tr.insertNode(oldCard, root, nil, nil, t0)
	tr.insertNode(oldChild, oldCard, nil, nil, t0)
	tr.insertNode(sibling, root, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(oldCard, rectBounds(0, 0, 100, 100), nil, t0)
	tr.setNodeFrame(oldChild, rectBounds(10, 10, 30, 20), nil, t0)
	tr.setNodeFrame(sibling, rectBounds(0, 100, 50, 50), nil, t0)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)

	oldCardHost, oldChildHost, siblingHost := oldCard.hostID, oldChild.hostID, sibling.hostID

	// Same-batch ID reuse: delete 2 & 3 with LayoutAnimation, then immediately recreate ID 2 before sibling 4.
	tr.batch = 2
	t1 := t0.Add(time.Second)
	dur := 400 * time.Millisecond
	lt := &driver.LayoutTransition{Curve: driver.LayoutLinear, Property: driver.LayoutOpacity, Duration: dur}

	retireCalls := map[*watchNode]int{}
	destroyCalls := map[*watchNode]int{}
	onRetire := func(n *watchNode) { retireCalls[n]++ }
	onDestroy := func(n *watchNode) { destroyCalls[n]++ }

	if !tr.deleteNode(oldCard, lt, t1, onRetire, onDestroy) {
		t.Fatal("oldCard was not retained as leaving ghost")
	}
	if !tr.deleteNode(oldChild, nil, t1, onRetire, onDestroy) {
		t.Fatal("oldChild did not retire with oldCard")
	}

	freshCard := tr.createNode(driver.KindView, 2)
	tr.insertNode(freshCard, root, sibling, lt, t1)
	tr.setNodeFrame(freshCard, rectBounds(0, 0, 100, 40), nil, t1)
	tr.setNodeFrame(sibling, rectBounds(0, 40, 50, 50), lt, t1)
	tr.flushNodeLooks(t1)
	ops := takeOps(t, &tr)

	if freshCard.hostID == oldCardHost || freshCard.hostID == oldChildHost {
		t.Fatalf("freshCard hostID %d collided with leaving ghost (%d, %d)", freshCard.hostID, oldCardHost, oldChildHost)
	}
	if tr.node(2) != freshCard || tr.hostNode(freshCard.hostID) != freshCard {
		t.Fatal("views[2] or byHost does not point to freshCard")
	}
	if tr.hostNode(oldCardHost) != oldCard || tr.hostNode(oldChildHost) != oldChild {
		t.Fatal("leaving ghost host entries were clobbered by ID reuse")
	}
	// Verify opInsert used freshCard.hostID and siblingHost (never oldCardHost).
	insertedFresh := false
	for _, o := range ops {
		if o.op == opInsert && o.id == freshCard.hostID && o.parent == root.hostID && o.before == siblingHost {
			insertedFresh = true
		}
	}
	if !insertedFresh {
		t.Fatalf("missing opInsert for freshCard(%d) before sibling(%d): %+v", freshCard.hostID, siblingHost, ops)
	}

	// Next-batch ID reuse while oldCard is STILL animating out: delete sibling 4, then recreate ID 4 in next batch.
	tMid := t1.Add(200 * time.Millisecond)
	tr.stepNodes(tMid, onDestroy)
	tr.flushNodeLooks(tMid)
	ops = takeOps(t, &tr)
	if lk, ok := lastLookOp(ops, oldCardHost); !ok || !nearFloat(lk.opacity, 0.5, 1e-4) {
		t.Fatalf("oldCard mid opacity = (%+v, %v), want 0.5", lk, ok)
	}
	if lk, ok := lastLookOp(ops, freshCard.hostID); !ok || !nearFloat(lk.opacity, 0.5, 1e-4) {
		t.Fatalf("freshCard mid opacity = (%+v, %v), want 0.5", lk, ok)
	}

	tr.batch = 3
	if !tr.deleteNode(sibling, lt, tMid, onRetire, onDestroy) {
		t.Fatal("sibling did not leave")
	}
	tr.batch = 4
	fresh4 := tr.createNode(driver.KindView, 4)
	tr.insertNode(fresh4, root, nil, nil, t0)
	tr.setNodeFrame(fresh4, rectBounds(0, 60, 50, 50), nil, tMid)
	if fresh4.hostID == siblingHost || fresh4.hostID == oldCardHost {
		t.Fatalf("next-batch fresh4 hostID %d collided with active ghosts (%d, %d)", fresh4.hostID, siblingHost, oldCardHost)
	}
	tr.flushNodeLooks(tMid)
	_ = takeOps(t, &tr)

	// Finish oldCard (at t1 + 400ms): must delete ONLY oldCard & oldChild, leaving freshCard & fresh4 intact.
	tEnd1 := t1.Add(dur)
	tr.stepNodes(tEnd1, onDestroy)
	tr.flushNodeLooks(tEnd1)
	ops = takeOps(t, &tr)
	if !hasOp(ops, opDelete, oldCardHost) || !hasOp(ops, opDelete, oldChildHost) {
		t.Fatalf("oldCard/oldChild not deleted at end: %+v", ops)
	}
	if hasOp(ops, opDelete, freshCard.hostID) || hasOp(ops, opDelete, fresh4.hostID) || hasOp(ops, opDelete, siblingHost) {
		t.Fatalf("deleted wrong host IDs: %+v", ops)
	}
	if tr.node(2) != freshCard || tr.hostNode(freshCard.hostID) != freshCard {
		t.Fatal("finishing oldCard corrupted freshCard")
	}
	// onRetire must have run exactly once per retired view (never again on bury, so animator.Forget never touches freshCard).
	if retireCalls[oldCard] != 1 || retireCalls[oldChild] != 1 || destroyCalls[oldCard] != 1 || destroyCalls[oldChild] != 1 {
		t.Fatalf("callback counts mismatch: retire=%v destroy=%v", retireCalls, destroyCalls)
	}

	// Finish sibling (at tMid + 400ms).
	tr.stepNodes(tMid.Add(dur), onDestroy)
	ops = takeOps(t, &tr)
	if !hasOp(ops, opDelete, siblingHost) || hasOp(ops, opDelete, fresh4.hostID) {
		t.Fatalf("sibling finish ops = %+v", ops)
	}
	if tr.node(4) != fresh4 || tr.hostNode(fresh4.hostID) != fresh4 {
		t.Fatal("finishing sibling corrupted fresh4")
	}
}

func TestDeleteWithoutLayoutAnimationAndNonEligibleViewsEmitImmediateDelete(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)

	tr.batch = 1
	root := tr.createNode(driver.KindView, 1)
	plain := tr.createNode(driver.KindView, 2)
	hidden := tr.createNode(driver.KindView, 3)
	culled := tr.createNode(driver.KindView, 4)
	zero := tr.createNode(driver.KindView, 5)
	matchedOld := tr.createNode(driver.KindView, 7)
	instant := tr.createNode(driver.KindView, 9)

	for _, n := range []*watchNode{plain, hidden, culled, zero, matchedOld, instant} {
		tr.insertNode(n, root, nil, nil, t0)
		tr.setNodeFrame(n, rectBounds(0, 0, 40, 40), nil, t0)
	}
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	hidden.ownStyle().Hidden = true
	culled.culled = true
	tr.setNodeFrame(zero, rectBounds(0, 0, 0, 0), nil, t0)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)

	t1 := t0.Add(time.Second)

	// 1. No transition -> immediate opDelete.
	if tr.deleteNode(plain, nil, t1, nil, nil) {
		t.Fatal("plain delete without a transition retained a ghost")
	}
	if ops := takeOps(t, &tr); !hasOp(ops, opDelete, plain.hostID) || hasOp(ops, opRetire, plain.hostID) {
		t.Fatalf("plain delete ops = %+v, want immediate opDelete only", ops)
	}

	lt := &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 300 * time.Millisecond}
	// 2. Hidden, culled, zero-size and matched old views -> immediate opDelete.
	matchedNew := tr.createNode(driver.KindView, 10)
	tr.insertNode(matchedNew, root, nil, lt, t1)
	tr.setNodeFrame(matchedNew, rectBounds(50, 50, 40, 40), nil, t1)
	tr.matchNode(matchedNew, matchedOld, lt, t1)
	_ = takeOps(t, &tr)

	for name, n := range map[string]*watchNode{
		"hidden":     hidden,
		"culled":     culled,
		"zero":       zero,
		"matchedOld": matchedOld,
	} {
		if tr.deleteNode(n, lt, t1, nil, nil) {
			t.Fatalf("%s view unexpectedly retained a leaving ghost", name)
		}
		if ops := takeOps(t, &tr); !hasOp(ops, opDelete, n.hostID) || hasOp(ops, opRetire, n.hostID) {
			t.Fatalf("%s delete ops = %+v, want immediate opDelete", name, ops)
		}
	}

	// 3. Zero-duration, zero-delay Delete transition -> immediate opDelete.
	if tr.deleteNode(instant, &driver.LayoutTransition{Curve: driver.LayoutLinear}, t1, nil, nil) {
		t.Fatal("zero-duration Delete retained a ghost")
	}
	if ops := takeOps(t, &tr); !hasOp(ops, opDelete, instant.hostID) {
		t.Fatalf("instant delete ops = %+v, want immediate opDelete", ops)
	}
	if len(tr.leaving) != 0 {
		t.Fatalf("leaving = %d, want 0", len(tr.leaving))
	}
}

func TestHitTestIgnoresLeavingGhosts(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)

	root := tr.createNode(driver.KindView, 1)
	under := tr.createNode(driver.KindView, 2)
	overlay := tr.createNode(driver.KindView, 3)
	badge := tr.createNode(driver.KindView, 4)
	under.events = 1 << driver.EventPress
	overlay.events = 1 << driver.EventPress
	badge.events = 1 << driver.EventPress

	tr.insertNode(under, root, nil, nil, t0)
	tr.insertNode(overlay, root, nil, nil, t0)
	tr.insertNode(badge, overlay, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(under, rectBounds(0, 0, 100, 100), nil, t0)
	tr.setNodeFrame(overlay, rectBounds(0, 0, 100, 100), nil, t0)
	tr.setNodeFrame(badge, rectBounds(10, 10, 40, 40), nil, t0)

	pressMatch := func(n *watchNode) bool { return n.events.Has(driver.EventPress) }
	if got := tr.hitNode(root, driver.Point{X: 25, Y: 25}, t0, pressMatch); got != badge {
		t.Fatalf("before delete hit = %v, want badge", got)
	}

	// Delete overlay + badge with an active layout animation.
	t1 := t0.Add(time.Second)
	lt := &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 500 * time.Millisecond}
	if !tr.deleteNode(overlay, lt, t1, nil, nil) || !tr.deleteNode(badge, nil, t1, nil, nil) {
		t.Fatal("overlay/badge did not retire as leaving ghost")
	}

	// Hit-testing must immediately ignore the leaving ghost and its retired child, reaching under.
	if got := tr.hitNode(root, driver.Point{X: 25, Y: 25}, t1, pressMatch); got != under {
		t.Fatalf("after delete hit = %v, want under (%v)", got, under)
	}
	if got := tr.hitNode(overlay, driver.Point{X: 25, Y: 25}, t1, pressMatch); got != nil {
		t.Fatalf("direct hitNode on retired ghost returned %v, want nil", got)
	}

	// Reusing ID 3 elsewhere still hit-tests only the new view, never the ghost.
	fresh := tr.createNode(driver.KindView, 3)
	fresh.events = 1 << driver.EventPress
	tr.insertNode(fresh, root, nil, nil, t0)
	tr.setNodeFrame(fresh, rectBounds(120, 120, 50, 50), nil, t1)
	if got := tr.hitNode(root, driver.Point{X: 130, Y: 130}, t1, pressMatch); got != fresh {
		t.Fatalf("hit on reused ID = %v, want fresh", got)
	}
	if got := tr.hitNode(root, driver.Point{X: 25, Y: 25}, t1, pressMatch); got != under {
		t.Fatalf("hit under leaving ghost after ID reuse = %v, want under", got)
	}
}

func TestAncestorDeletionAndSurfaceTeardownReapGhosts(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)

	root := tr.createNode(driver.KindView, 1)
	section := tr.createNode(driver.KindView, 2)
	item := tr.createNode(driver.KindView, 3)
	badge := tr.createNode(driver.KindText, 4)
	other := tr.createNode(driver.KindView, 5)
	otherChild := tr.createNode(driver.KindText, 6)
	tr.insertNode(section, root, nil, nil, t0)
	tr.insertNode(item, section, nil, nil, t0)
	tr.insertNode(badge, item, nil, nil, t0)
	tr.insertNode(other, root, nil, nil, t0)
	tr.insertNode(otherChild, other, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(section, rectBounds(0, 0, 100, 100), nil, t0)
	tr.setNodeFrame(item, rectBounds(0, 0, 80, 40), nil, t0)
	tr.setNodeFrame(badge, rectBounds(5, 5, 20, 10), nil, t0)
	tr.setNodeFrame(other, rectBounds(0, 100, 80, 40), nil, t0)
	tr.setNodeFrame(otherChild, rectBounds(5, 5, 20, 10), nil, t0)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)

	t1 := t0.Add(time.Second)
	lt := &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 500 * time.Millisecond}
	if !tr.deleteNode(item, lt, t1, nil, nil) || !tr.deleteNode(badge, nil, t1, nil, nil) {
		t.Fatal("item/badge did not retire")
	}
	if !tr.deleteNode(other, lt, t1, nil, nil) || !tr.deleteNode(otherChild, nil, t1, nil, nil) {
		t.Fatal("other/otherChild did not retire")
	}
	_ = takeOps(t, &tr)

	// Deleting ancestor section without layout animation must reap item & badge ghosts too.
	var destroyed []driver.NodeID
	onDestroy := func(n *watchNode) { destroyed = append(destroyed, n.hostID) }
	if tr.deleteNode(section, nil, t1, nil, onDestroy) {
		t.Fatal("section deleted without animation should not leave")
	}
	ops := takeOps(t, &tr)
	for _, id := range []driver.NodeID{badge.hostID, item.hostID, section.hostID} {
		if !hasOp(ops, opDelete, id) {
			t.Fatalf("ancestor delete missed opDelete for hostID %d: %+v", id, ops)
		}
		if tr.hostNode(id) != nil {
			t.Fatalf("hostID %d still in byHost after ancestor delete", id)
		}
	}
	if len(tr.leaving) != 1 || tr.leaving[0] != other {
		t.Fatalf("remaining leaving ghosts = %v, want [other]", tr.leaving)
	}

	// Surface teardown must reap every remaining leaving ghost and retired descendant.
	destroyed = nil
	tr.closeLeaving(onDestroy)
	ops = takeOps(t, &tr)
	if !hasOp(ops, opDelete, otherChild.hostID) || !hasOp(ops, opDelete, other.hostID) {
		t.Fatalf("closeLeaving missed opDelete for remaining ghosts: %+v", ops)
	}
	if len(tr.leaving) != 0 || len(root.leaving) != 0 || len(tr.motions) != 0 {
		t.Fatalf("leftover state after teardown: leaving=%d root.leaving=%d motions=%d",
			len(tr.leaving), len(root.leaving), len(tr.motions))
	}
	if tr.ids.live() != 1 || tr.hostNode(other.hostID) != nil || tr.hostNode(otherChild.hostID) != nil {
		t.Fatalf("leaked host IDs after teardown: live=%d", tr.ids.live())
	}
	if !slices.Equal(destroyed, []driver.NodeID{otherChild.hostID, other.hostID}) {
		t.Fatalf("teardown onDestroy = %v, want [%d %d]", destroyed, otherChild.hostID, other.hostID)
	}
}

func TestCustomKeyframesAndReduceMotion(t *testing.T) {
	t0 := time.Unix(100, 0)
	var tr watchTree
	tr.epoch = t0
	root := tr.createNode(driver.KindView, 1)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 100, 40), nil, t0)

	pulse := driver.ViewStyle{
		Opacity: 1,
		Animation: driver.KeyframeAnimation{
			Keyframes: driver.CustomKeyframes(
				driver.KeyframeStep{Offset: 0, Opacity: driver.Alpha(1)},
				driver.KeyframeStep{Offset: 0.5, Opacity: driver.Alpha(0.35)},
				driver.KeyframeStep{Offset: 1, Opacity: driver.Alpha(1)},
			),
			Duration: 1200 * time.Millisecond,
		},
	}
	tr.setNodeStyle(root, &pulse, t0, false)
	if k, ok := root.keyframeAt(t0.Add(600 * time.Millisecond)); !ok || k.Opacity < 0.349 || k.Opacity > 0.351 {
		t.Fatalf("keyframeAt(600ms) = (%+v, %v), want opacity 0.35", k, ok)
	}

	// Under reduced motion, keyframes do not start.
	root2 := tr.createNode(driver.KindView, 2)
	tr.setNodeStyle(root2, &pulse, t0, true)
	if _, ok := root2.keyframeAt(t0.Add(600 * time.Millisecond)); ok {
		t.Fatal("custom keyframe animation started under reduced motion")
	}
}

func TestBulkDetachPreservesOrder(t *testing.T) {
	t0 := time.Unix(200, 0)
	var tr watchTree
	tr.epoch = t0

	root := tr.createNode(driver.KindView, 1)
	tr.setRootNode(1)
	for id := driver.NodeID(2); id <= 8; id++ {
		n := tr.createNode(driver.KindView, id)
		tr.insertNode(n, root, nil, nil, t0)
	}
	subParent := tr.createNode(driver.KindView, 9)
	tr.insertNode(subParent, root, nil, nil, t0)
	subChild1 := tr.createNode(driver.KindView, 10)
	subChild2 := tr.createNode(driver.KindView, 11)
	tr.insertNode(subChild1, subParent, nil, nil, t0)
	tr.insertNode(subChild2, subParent, nil, nil, t0)
	extra := tr.createNode(driver.KindView, 12)
	takeOps(t, &tr)

	// Bulk remove/delete without layout delete animation, including child-before-parent
	// deletion, followed by flush before insertNode.
	var detached driver.DetachBatch[watchNode]
	tr.removeNodeBatched(tr.node(2), &detached)
	tr.deleteNodeBatched(tr.node(3), nil, t0, &detached, nil, nil)
	tr.deleteNodeBatched(tr.node(5), nil, t0, &detached, nil, nil)
	tr.removeNodeBatched(tr.node(6), &detached)
	tr.deleteNodeBatched(subChild1, nil, t0, &detached, nil, nil)
	tr.deleteNodeBatched(subChild2, nil, t0, &detached, nil, nil)
	tr.deleteNodeBatched(subParent, nil, t0, &detached, nil, nil)
	tr.flushDetaches(&detached)
	tr.insertNode(extra, root, tr.node(8), nil, t0)

	wantIDs := []driver.NodeID{4, 7, 12, 8}
	gotIDs := make([]driver.NodeID, len(root.children))
	for i, c := range root.children {
		gotIDs[i] = c.id
		if c.parent != root {
			t.Errorf("child %d parent = %v, want root", c.id, c.parent)
		}
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("root.children = %v, want %v", gotIDs, wantIDs)
	}
	for _, id := range []driver.NodeID{2, 6} {
		n := tr.node(id)
		if n == nil || n.parent != nil || n.deleted {
			t.Errorf("removed node %d: n=%v parent=%v deleted=%v", id, n, n.parent, n.deleted)
		}
	}
	for _, id := range []driver.NodeID{3, 5, 9, 10, 11} {
		if tr.node(id) != nil {
			t.Errorf("deleted node %d still in tr.views", id)
		}
	}

	// Trailing bulk delete with exit animation flushes pending detaches before retiring.
	tr.setNodeFrame(root, rectBounds(0, 0, 100, 100), nil, t0)
	tr.setNodeFrame(tr.node(4), rectBounds(0, 0, 40, 20), nil, t0)
	tr.setNodeFrame(tr.node(7), rectBounds(0, 20, 40, 20), nil, t0)
	lt := &driver.LayoutTransition{Duration: 200 * time.Millisecond}
	tr.removeNodeBatched(tr.node(12), &detached)
	if !tr.deleteNodeBatched(tr.node(4), lt, t0, &detached, nil, nil) {
		t.Fatal("expected node 4 to retire as leaving ghost under Delete layout animation")
	}
	tr.flushDetaches(&detached)

	wantAfter := []driver.NodeID{7, 8}
	gotAfter := make([]driver.NodeID, len(root.children))
	for i, c := range root.children {
		gotAfter[i] = c.id
	}
	if !slices.Equal(gotAfter, wantAfter) {
		t.Fatalf("root.children after leaving delete = %v, want %v", gotAfter, wantAfter)
	}
	if len(root.leaving) != 1 || root.leaving[0].id != 4 {
		t.Fatalf("root.leaving = %v, want [4]", root.leaving)
	}
}

// TestFrameTransitionMovesView checks that a frame's transition moves the view and ends at the frame.
func TestFrameTransitionMovesView(t *testing.T) {
	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)
	root := tr.createNode(driver.KindView, 1)
	box := tr.createNode(driver.KindView, 2)
	tr.insertNode(box, root, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(box, rectBounds(0, 0, 40, 40), nil, t0)

	tr.setNodeFrame(box, rectBounds(100, 0, 40, 40), &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 400 * time.Millisecond}, t0)
	tr.stepNodes(t0.Add(100*time.Millisecond), nil)
	if got := box.shownFrame().Origin.X; !nearFloat(float64(got), 25, 1e-3) {
		t.Fatalf("shown x = %v after 100 ms, want 25", got)
	}
	tr.stepNodes(t0.Add(time.Second), nil)
	if got := box.shownFrame(); got != rectBounds(100, 0, 40, 40) {
		t.Fatalf("shown %v at the end", got)
	}
}

// TestRedirectNodeKeepsMoving checks that a moving node turns toward a new frame on its transition, and that one at rest is left to be placed.
func TestRedirectNodeKeepsMoving(t *testing.T) {
	t0 := time.Unix(1000, 0)
	tr := watchTree{epoch: t0}
	n := tr.createNode(driver.KindView, 1)
	tr.setNodeFrame(n, rectBounds(0, 0, 100, 40), nil, t0)
	if tr.redirectNode(n, rectBounds(0, 50, 100, 40)) {
		t.Fatal("a node at rest was redirected")
	}
	tr.setNodeFrame(n, rectBounds(100, 0, 100, 40), &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 400 * time.Millisecond}, t0)
	if !tr.redirectNode(n, rectBounds(200, 0, 100, 40)) || n.frame != rectBounds(200, 0, 100, 40) {
		t.Fatal("a moving node was not redirected")
	}
	if shown, _ := n.moving.move.Step(200 * time.Millisecond); shown != rectBounds(100, 0, 100, 40) {
		t.Errorf("halfway it shows at %v", shown)
	}
}

func TestKeyframeFrameRatePacesLooksAndSettles(t *testing.T) {
	steps := driver.CustomKeyframes(
		driver.KeyframeStep{Offset: 0, Opacity: driver.Alpha(0.5), TranslateX: 0.1},
		driver.KeyframeStep{Offset: 1, Opacity: driver.Alpha(0.25), TranslateX: 1},
	)

	for _, fill := range []driver.KeyframeFill{driver.FillNone, driver.FillForwards} {
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		var tr watchTree
		tr.initTree(t0)
		root := tr.createNode(driver.KindView, 1)
		box := tr.createNode(driver.KindView, 2)
		tr.insertNode(box, root, nil, nil, t0)
		tr.setRootNode(1)
		tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
		tr.setNodeFrame(box, rectBounds(0, 0, 100, 40), nil, t0)

		st := driver.DefaultViewStyle
		st.Animation = driver.KeyframeAnimation{
			Keyframes:  steps,
			Delay:      50 * time.Millisecond,
			Duration:   250 * time.Millisecond,
			Iterations: 1,
			FrameRate:  10, // 100 ms period
			Fill:       fill,
		}
		tr.setNodeStyle(box, &st, t0, false)

		// Initial flush before any host tick shows elapsed = 0 (rest during Delay),
		// even if the flush happens slightly after t0.
		tr.flushNodeLooks(t0.Add(10 * time.Millisecond))
		ops := takeOps(t, &tr)
		if look, ok := lastLookOp(ops, box.hostID); !ok || !nearFloat(look.opacity, 1, 1e-4) || !nearFloat(look.transform[4], 0, 1e-4) {
			t.Fatalf("fill %d initial look = (%+v, %v), want rest opacity=1 tx=0", fill, look, ok)
		}

		// First delay tick (10ms) records the delay period; second delay tick (30ms) skips.
		tr.stepNodes(t0.Add(10*time.Millisecond), nil)
		tr.flushNodeLooks(t0.Add(10 * time.Millisecond))
		_ = takeOps(t, &tr)

		tr.stepNodes(t0.Add(30*time.Millisecond), nil)
		if tr.dirty[box] {
			t.Fatalf("fill %d redundant delay tick dirtied box", fill)
		}
		tr.flushNodeLooks(t0.Add(30 * time.Millisecond))
		if hasOp(takeOps(t, &tr), opLook, box.hostID) {
			t.Fatalf("fill %d redundant delay tick emitted opLook", fill)
		}

		// Delay ends at 50ms: active start updates immediately to step 0 (opacity 0.5, tx 10).
		tr.stepNodes(t0.Add(50*time.Millisecond), nil)
		if !tr.dirty[box] {
			t.Fatalf("fill %d delay-end tick did not dirty box", fill)
		}
		tr.flushNodeLooks(t0.Add(50 * time.Millisecond))
		if look, ok := lastLookOp(takeOps(t, &tr), box.hostID); !ok || !nearFloat(look.opacity, 0.5, 1e-4) || !nearFloat(look.transform[4], 10, 1e-4) {
			t.Fatalf("fill %d active start look = (%+v, %v), want opacity=0.5 tx=10", fill, look, ok)
		}

		// Intermediate 60 Hz ticks inside period 0 neither dirty the node, emit opLook,
		// nor advance keyframeAt / pointerMatrixAt.
		for _, ms := range []time.Duration{66, 83, 100, 116, 133} {
			at := t0.Add(ms * time.Millisecond)
			tr.stepNodes(at, nil)
			if tr.dirty[box] {
				t.Fatalf("fill %d skipped tick at %dms dirtied box", fill, ms)
			}
			if !tr.motions[box] {
				t.Fatalf("fill %d dropped from motions early at %dms", fill, ms)
			}
			tr.flushNodeLooks(at)
			if hasOp(takeOps(t, &tr), opLook, box.hostID) {
				t.Fatalf("fill %d skipped tick at %dms emitted opLook", fill, ms)
			}
			if k, ok := box.keyframeAt(at); !ok || !nearFloat(float64(k.TranslateX), 0.1, 1e-5) {
				t.Fatalf("fill %d keyframeAt(%dms) = (%+v, %v), want held TranslateX=0.1", fill, ms, k, ok)
			}
			if m := box.pointerMatrixAt(at); !nearFloat(float64(m[12]), 10, 1e-4) {
				t.Fatalf("fill %d pointerMatrixAt(%dms) tx = %v, want held 10", fill, ms, m[12])
			}
		}

		// Period 1 (150ms = 40% of 250ms) and Period 2 (250ms = 80% of 250ms) each update once.
		for _, tc := range []struct {
			ms     time.Duration
			wantTX float64
		}{
			{150, 100 * (0.1 + 0.9*0.4)},
			{250, 100 * (0.1 + 0.9*0.8)},
		} {
			at := t0.Add(tc.ms * time.Millisecond)
			tr.stepNodes(at, nil)
			if !tr.dirty[box] {
				t.Fatalf("fill %d period tick at %dms did not dirty box", fill, tc.ms)
			}
			tr.flushNodeLooks(at)
			if look, ok := lastLookOp(takeOps(t, &tr), box.hostID); !ok || !nearFloat(look.transform[4], tc.wantTX, 1e-3) {
				t.Fatalf("fill %d look at %dms = (%+v, %v), want tx=%v", fill, tc.ms, look, ok, tc.wantTX)
			}
		}

		// 300ms ends mid-period 2: MUST dirty, emit final settled opLook, and leave motions.
		tEnd := t0.Add(300 * time.Millisecond)
		tr.stepNodes(tEnd, nil)
		if !tr.dirty[box] {
			t.Fatalf("fill %d settled tick did not dirty box", fill)
		}
		if tr.motions[box] {
			t.Fatalf("fill %d still in motions after settling", fill)
		}
		tr.flushNodeLooks(tEnd)
		wantOp, wantTX := 1.0, 0.0
		if fill == driver.FillForwards {
			wantOp, wantTX = 0.25, 100.0
		}
		if look, ok := lastLookOp(takeOps(t, &tr), box.hostID); !ok || !nearFloat(look.opacity, wantOp, 1e-4) || !nearFloat(look.transform[4], wantTX, 1e-4) {
			t.Fatalf("fill %d settled look = (%+v, %v), want opacity=%v tx=%v", fill, look, ok, wantOp, wantTX)
		}
		// Later reads remain at the settled keyframe.
		if k, ok := box.keyframeAt(t0.Add(500 * time.Millisecond)); !ok || !nearFloat(float64(k.Opacity), wantOp, 1e-4) || !nearFloat(float64(k.TranslateX)*100, wantTX, 1e-4) {
			t.Fatalf("fill %d post-settle keyframeAt = (%+v, %v), want opacity=%v tx=%v", fill, k, ok, wantOp, wantTX)
		}
	}
}

func TestKeyframeFrameRateShowsFirstFrameWithoutDelay(t *testing.T) {
	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)
	root := tr.createNode(driver.KindView, 1)
	box := tr.createNode(driver.KindView, 2)
	tr.insertNode(box, root, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(box, rectBounds(0, 0, 100, 40), nil, t0)

	st := driver.DefaultViewStyle
	st.Animation = driver.KeyframeAnimation{
		Keyframes: driver.CustomKeyframes(
			driver.KeyframeStep{Offset: 0, Opacity: driver.Alpha(0.4), TranslateX: 0.2},
			driver.KeyframeStep{Offset: 1, Opacity: driver.Alpha(1), TranslateX: 1},
		),
		Duration:   200 * time.Millisecond,
		Iterations: 1,
		FrameRate:  5, // 200 ms period: only period 0 runs before settling
		Fill:       driver.FillForwards,
	}
	tr.setNodeStyle(box, &st, t0, false)
	tr.flushNodeLooks(t0)
	if look, ok := lastLookOp(takeOps(t, &tr), box.hostID); !ok || !nearFloat(look.opacity, 0.4, 1e-4) || !nearFloat(look.transform[4], 20, 1e-4) {
		t.Fatalf("first frame look = (%+v, %v), want opacity=0.4 tx=20", look, ok)
	}

	// Host tick at 0ms starts period 0 (already sent); intermediate ticks skip.
	tr.stepNodes(t0, nil)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)
	for _, ms := range []time.Duration{50, 100, 150} {
		at := t0.Add(ms * time.Millisecond)
		tr.stepNodes(at, nil)
		if tr.dirty[box] {
			t.Fatalf("tick at %dms dirtied box during 200ms period", ms)
		}
		tr.flushNodeLooks(at)
		if hasOp(takeOps(t, &tr), opLook, box.hostID) {
			t.Fatalf("tick at %dms emitted opLook", ms)
		}
	}

	// Settled frame at 200ms shows the final step.
	tr.stepNodes(t0.Add(200*time.Millisecond), nil)
	tr.flushNodeLooks(t0.Add(200 * time.Millisecond))
	if look, ok := lastLookOp(takeOps(t, &tr), box.hostID); !ok || !nearFloat(look.opacity, 1, 1e-4) || !nearFloat(look.transform[4], 100, 1e-4) {
		t.Fatalf("settled frame look = (%+v, %v), want opacity=1 tx=100", look, ok)
	}
}

func TestKeyframeFrameRateAlongsideUncappedAnimations(t *testing.T) {
	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	var tr watchTree
	tr.initTree(t0)
	tr.batch = 1
	root := tr.createNode(driver.KindView, 1)
	capped := tr.createNode(driver.KindView, 2)
	uncapped := tr.createNode(driver.KindView, 3)
	mixed := tr.createNode(driver.KindView, 4)
	tr.insertNode(capped, root, nil, nil, t0)
	tr.insertNode(uncapped, root, nil, nil, t0)
	tr.insertNode(mixed, root, nil, nil, t0)
	tr.setRootNode(1)
	tr.setNodeFrame(root, rectBounds(0, 0, 200, 200), nil, t0)
	tr.setNodeFrame(capped, rectBounds(0, 0, 100, 40), nil, t0)
	tr.setNodeFrame(uncapped, rectBounds(0, 50, 100, 40), nil, t0)
	tr.setNodeFrame(mixed, rectBounds(0, 100, 100, 40), nil, t0)

	// Give mixed an initial style in batch 1 so batch 2 starts a style transition on it.
	base := driver.DefaultViewStyle
	base.Opacity = 1
	tr.setNodeStyle(mixed, &base, t0, false)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)

	tr.batch = 2
	slide := driver.CustomKeyframes(
		driver.KeyframeStep{Offset: 0, TranslateX: 0},
		driver.KeyframeStep{Offset: 1, TranslateX: 1},
	)
	cappedStyle := driver.DefaultViewStyle
	cappedStyle.Animation = driver.KeyframeAnimation{Keyframes: slide, Duration: time.Second, FrameRate: 10}
	uncappedStyle := driver.DefaultViewStyle
	uncappedStyle.Animation = driver.KeyframeAnimation{Keyframes: slide, Duration: time.Second}
	mixedStyle := driver.DefaultViewStyle
	mixedStyle.Opacity = 0.2
	mixedStyle.Transition = driver.Transition{Duration: time.Second, Properties: driver.TransitionOpacity}
	mixedStyle.Animation = driver.KeyframeAnimation{Keyframes: slide, Duration: time.Second, FrameRate: 10}

	tr.setNodeStyle(capped, &cappedStyle, t0, false)
	tr.setNodeStyle(uncapped, &uncappedStyle, t0, false)
	tr.setNodeStyle(mixed, &mixedStyle, t0, false)
	tr.flushNodeLooks(t0)
	_ = takeOps(t, &tr)

	// Step 60 Hz frames across 1 second (skipping 0ms which was already flushed).
	cappedLooks, uncappedLooks, mixedLooks := 0, 0, 0
	var mixedTXAt16, mixedTXAt50, mixedOpAt16, mixedOpAt50 float64
	for f := 1; f < 60; f++ {
		at := t0.Add(time.Duration(math.Round(float64(f) * float64(time.Second) / 60)))
		tr.stepNodes(at, nil)
		tr.flushNodeLooks(at)
		ops := takeOps(t, &tr)
		if hasOp(ops, opLook, capped.hostID) {
			cappedLooks++
		}
		if hasOp(ops, opLook, uncapped.hostID) {
			uncappedLooks++
		}
		if look, ok := lastLookOp(ops, mixed.hostID); ok {
			mixedLooks++
			if f == 1 {
				mixedTXAt16, mixedOpAt16 = look.transform[4], look.opacity
			}
			if f == 3 {
				mixedTXAt50, mixedOpAt50 = look.transform[4], look.opacity
			}
		}
	}

	if uncappedLooks != 59 {
		t.Errorf("uncapped sibling emitted %d opLook updates over 59 frames, want 59", uncappedLooks)
	}
	if cappedLooks < 9 || cappedLooks > 10 {
		t.Errorf("capped 10 Hz sibling emitted %d opLook updates in 1s, want 9..10", cappedLooks)
	}
	if mixedLooks != 59 {
		t.Errorf("mixed node with full-rate transition emitted %d opLook updates, want 59", mixedLooks)
	}
	// Between 16ms (f=1) and 50ms (f=3), both in period 0, mixed's opacity keeps moving
	// while its capped keyframe X translation stays held at period 0's value.
	if !(mixedOpAt50 < mixedOpAt16-0.01) {
		t.Errorf("mixed node transition did not advance: opacity@16ms=%v opacity@50ms=%v", mixedOpAt16, mixedOpAt50)
	}
	if !nearFloat(mixedTXAt16, mixedTXAt50, 1e-6) {
		t.Errorf("mixed node capped keyframe leaked unpaced tx: tx@16ms=%v tx@50ms=%v", mixedTXAt16, mixedTXAt50)
	}

	// Switching from capped to uncapped (or invalid/extreme rates) clears pacing and updates every frame.
	for _, rate := range []float64{0, -10, math.NaN(), math.Inf(1), 1e7} {
		t1 := t0.Add(2 * time.Second)
		st := driver.DefaultViewStyle
		st.Animation = driver.KeyframeAnimation{Keyframes: slide, Duration: time.Second, FrameRate: rate}
		tr.setNodeStyle(capped, &st, t1, false)
		tr.flushNodeLooks(t1)
		_ = takeOps(t, &tr)
		for _, ms := range []time.Duration{16, 33, 50} {
			at := t1.Add(ms * time.Millisecond)
			tr.stepNodes(at, nil)
			tr.flushNodeLooks(at)
			if !hasOp(takeOps(t, &tr), opLook, capped.hostID) {
				t.Fatalf("rate %v skipped opLook at %dms", rate, ms)
			}
		}
	}
}
