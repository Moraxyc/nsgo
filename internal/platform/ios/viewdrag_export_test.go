//go:build ios && !tvos && nsgotest

package ios

import (
	"sync"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// UIDropOperation values exposed for native simulator tests.
const (
	DropOperationCancel    = dropOperationCancel
	DropOperationForbidden = dropOperationForbidden
	DropOperationCopy      = dropOperationCopy
	DropOperationMove      = dropOperationMove
)

type testDragSessionState struct {
	localContext objc.ID
	location     apple.CGPoint
}

var (
	testDragSessionOnce  sync.Once
	testDragSessionClass objc.Class
	testDragSessionsMu   sync.Mutex
	testDragSessions     = map[objc.ID]*testDragSessionState{}
)

func ensureTestDragSessionClass() objc.Class {
	testDragSessionOnce.Do(func() {
		testDragSessionClass = register("NsgoTestViewDragSession", apple.Class("NSObject"), nil, []objc.MethodDef{
			{Cmd: sel("localContext"), Fn: func(self objc.ID, _ objc.SEL) objc.ID {
				testDragSessionsMu.Lock()
				defer testDragSessionsMu.Unlock()
				if st := testDragSessions[self]; st != nil {
					return st.localContext
				}
				return 0
			}},
			{Cmd: sel("setLocalContext:"), Fn: func(self objc.ID, _ objc.SEL, ctx objc.ID) {
				testDragSessionsMu.Lock()
				defer testDragSessionsMu.Unlock()
				if st := testDragSessions[self]; st != nil {
					st.localContext = ctx
				}
			}},
			{Cmd: sel("localDragSession"), Fn: func(self objc.ID, _ objc.SEL) objc.ID {
				return self
			}},
			{Cmd: sel("locationInView:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) apple.CGPoint {
				testDragSessionsMu.Lock()
				defer testDragSessionsMu.Unlock()
				if st := testDragSessions[self]; st != nil {
					return st.location
				}
				return apple.CGPoint{}
			}},
		})
	})
	return testDragSessionClass
}

// ViewDragForTest drives the mounted surface's real UIDragInteraction /
// UIDropInteraction delegate methods on the main thread with a stub UIKit session.
type ViewDragForTest struct {
	delegate  objc.ID
	drag      objc.ID
	drop      objc.ID
	session   objc.ID
	CanHandle bool
	Items     int
}

// BeginViewDragForTest starts a UIKit view-drag session on mounted view id at at.
func BeginViewDragForTest(id driver.NodeID, at driver.Point) (d *ViewDragForTest, ok bool) {
	onMainSync(func() {
		if runner == nil || int(id) >= len(runner.views) || runner.views[id] == nil || runner.views[id].viewDrag == 0 {
			return
		}
		v := runner.views[id]
		var drop objc.ID
		dropClass := apple.Class("UIDropInteraction")
		apple.ForEach(v.surface.native.Send(sel("interactions")), func(it objc.ID) {
			if drop == 0 && objc.Send[bool](it, selIsKindOf, dropClass) {
				drop = it
			}
		})
		if drop == 0 {
			return
		}
		session := objc.ID(ensureTestDragSessionClass()).Send(selNew)
		testDragSessionsMu.Lock()
		testDragSessions[session] = &testDragSessionState{location: apple.CGPoint{X: float64(at.X), Y: float64(at.Y)}}
		testDragSessionsMu.Unlock()
		delegate := v.viewDrag.Send(sel("delegate"))
		items := delegate.Send(sel("dragInteraction:itemsForBeginningSession:"), v.viewDrag, session)
		count := int(objc.Send[uint](items, sel("count")))
		delegate.Send(sel("dragInteraction:sessionWillBegin:"), v.viewDrag, session)
		canHandle := objc.Send[bool](delegate, sel("dropInteraction:canHandleSession:"), drop, session)
		d = &ViewDragForTest{
			delegate:  delegate,
			drag:      v.viewDrag,
			drop:      drop,
			session:   session,
			CanHandle: canHandle,
			Items:     count,
		}
		ok = true
	})
	return d, ok
}

// Update moves the session to at and returns the UIDropOperation proposed by
// dropInteraction:sessionDidUpdate:.
func (d *ViewDragForTest) Update(at driver.Point) (op int) {
	onMainSync(func() {
		testDragSessionsMu.Lock()
		if st := testDragSessions[d.session]; st != nil {
			st.location = apple.CGPoint{X: float64(at.X), Y: float64(at.Y)}
		}
		testDragSessionsMu.Unlock()
		proposal := d.delegate.Send(sel("dropInteraction:sessionDidUpdate:"), d.drop, d.session)
		if proposal != 0 {
			op = objc.Send[int](proposal, sel("operation"))
		}
	})
	return op
}

// Exit reports dropInteraction:sessionDidExit:.
func (d *ViewDragForTest) Exit() {
	onMainSync(func() {
		d.delegate.Send(sel("dropInteraction:sessionDidExit:"), d.drop, d.session)
	})
}

// Release ends the session at at following UIKit's contract: when the proposal at
// at is Move or Copy, UIKit invokes dropInteraction:performDrop: before ending;
// when it is Cancel or Forbidden, UIKit skips performDrop: and ends with Cancel.
func (d *ViewDragForTest) Release(at driver.Point) (op int) {
	op = d.Update(at)
	onMainSync(func() {
		endOp := dropOperationCancel
		if op == dropOperationMove || op == dropOperationCopy {
			d.delegate.Send(sel("dropInteraction:performDrop:"), d.drop, d.session)
			endOp = op
		}
		d.delegate.Send(sel("dropInteraction:sessionDidEnd:"), d.drop, d.session)
		d.delegate.Send(sel("dragInteraction:session:didEndWithOperation:"), d.drag, d.session, endOp)
		testDragSessionsMu.Lock()
		delete(testDragSessions, d.session)
		testDragSessionsMu.Unlock()
		d.session.Send(selRelease)
		d.session = 0
	})
	return op
}

// Close releases the stub session if Release was not called.
func (d *ViewDragForTest) Close() {
	onMainSync(func() {
		if d.session == 0 {
			return
		}
		d.delegate.Send(sel("dragInteraction:session:didEndWithOperation:"), d.drag, d.session, dropOperationCancel)
		testDragSessionsMu.Lock()
		delete(testDragSessions, d.session)
		testDragSessionsMu.Unlock()
		d.session.Send(selRelease)
		d.session = 0
	})
}
