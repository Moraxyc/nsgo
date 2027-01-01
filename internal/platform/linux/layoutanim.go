//go:build linux && !android

package linux

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// layoutAnim is a view's part of a commit's layout animations, as NSH's
// transition.rs runs it: the frame moving from where the view showed to
// the one the commit gave it, and the view appearing or leaving. Moving
// changes only where the view is drawn (shownFrame); appearing and
// leaving multiply its opacity or scale it about its center, over its
// style.
type layoutAnim struct {
	move      *driver.LayoutMotion // nil while the frame stands
	moveStart time.Time

	fade       *driver.LayoutPhase // nil once the view is in
	out        bool                // leaving: the view is dying
	presenting bool                // modal entrance: reports EventModalShown when finished
	shownPart  float64             // how much of the view shows, 0 to 1
	from       float64             // how much showed as it started leaving
}

// shownFrame is the frame v is drawn at: mid animation, or its own.
func (v *view) shownFrame() driver.Bounds {
	if l := v.layout; l != nil && l.move != nil {
		return l.move.Shown()
	}
	return v.frame
}

// layoutOpacity is what appearing or leaving multiplies v's opacity by.
func (v *view) layoutOpacity() float32 {
	if l := v.layout; l != nil && l.fade != nil && l.fade.Transition().Property == driver.LayoutOpacity {
		return float32(min(max(l.shownPart, 0), 1))
	}
	return 1
}

// layoutScale is how much appearing or leaving scales v.
func (v *view) layoutScale() float32 {
	if l := v.layout; l != nil && l.fade != nil && l.fade.Transition().Property == driver.LayoutScale {
		// GSK cannot invert a zero scale, which picking needs.
		return float32(max(l.shownPart, 1e-3))
	}
	return 1
}

// Modals come in as on the web and macOS: sliding up from below the
// surface over 300 ms or fading in over 200 ms, easing out; with reduced
// motion what slides fades.
var (
	modalSlide = driver.LayoutTransition{Curve: driver.LayoutEaseOut, Duration: 300 * time.Millisecond}
	modalFade  = driver.LayoutTransition{Curve: driver.LayoutEaseOut, Property: driver.LayoutOpacity, Duration: 200 * time.Millisecond}
)

// present brings modal v in and reports EventModalShown once its entrance finishes (or immediately when there is no animation).
func (w *window) present(v *view) {
	anim := v.modal
	if w.navigating(w.view(w.root)) {
		if w.engine != nil {
			w.engine.Dispatch(driver.Event{Kind: driver.EventModalShown, ID: v.id})
		}
		return // the dialog's shader draws its coming
	}
	if anim == driver.ModalSlide && w.motionReduced() {
		anim = driver.ModalFade
	}
	now := time.Now()
	switch anim {
	case driver.ModalSlide:
		l := w.layoutOf(v)
		l.moveStart, l.presenting = now, true
		w.slideModal(v)
	case driver.ModalFade:
		l := w.layoutOf(v)
		ph := driver.StartLayoutPhase(modalFade, w.monotonic(now))
		l.fade, l.out, l.shownPart, l.presenting = &ph, false, 0, true
	default:
		if w.engine != nil {
			w.engine.Dispatch(driver.Event{Kind: driver.EventModalShown, ID: v.id})
		}
		return
	}
	w.moved(v)
	w.redrawCanvasesUnder(v)
}

// slideModal slides modal v in to its frame since its entrance began: a modal laid out again meanwhile goes on from where the slide is.
func (w *window) slideModal(v *view) {
	from := v.frame
	from.Origin.Y += max(v.frame.Size.Height, 1)
	lm := driver.StartLayoutMotion(from, v.frame, modalSlide, w.monotonic(v.layout.moveStart))
	v.layout.move = &lm
}

// framed applies the item's frame to v, from the frame it shows at now to
// it on the item's transition, else on the motion it is in when the item
// continues it, else at once.
func (w *window) framed(v *view, it *driver.MountItem, now time.Time) {
	old := v.shownFrame()
	target := v.frame
	if v.layout != nil && v.layout.move != nil {
		target = v.layout.move.Target()
	}
	frame := it.Frame
	v.laid = frame
	frame.Origin.X += v.shift.X
	frame.Origin.Y += v.shift.Y
	v.frame = frame
	tr := it.Transition()
	if tr == nil && it.Continues() && v.layout != nil && v.layout.move != nil {
		v.layout.move.Redirect(frame)
		return
	}
	if tr == nil {
		if v.layout != nil && v.layout.move != nil {
			if v.layout.presenting {
				w.slideModal(v)
				v.layout.move.Step(w.monotonic(now))
				return
			}
			v.layout.move = nil
			w.dropLayout(v)
		}
		return
	}
	if v.layout != nil && v.layout.move != nil {
		if frame == target {
			return
		}
		v.layout.move.Retarget(frame, *tr, w.monotonic(now))
		if v.layout.move.Done() {
			v.layout.move = nil
			w.dropLayout(v)
		}
		return
	}
	if old == frame {
		return
	}
	l := w.layoutOf(v)
	lm := driver.StartLayoutMotion(old, frame, *tr, w.monotonic(now))
	l.move, l.moveStart = &lm, now
}

// inserted starts v, the top of a subtree the commit added, appearing on tr.
func (w *window) inserted(v *view, tr *driver.LayoutTransition, now time.Time) {
	if tr == nil {
		return
	}
	l := w.layoutOf(v)
	ph := driver.StartLayoutPhase(*tr, w.monotonic(now))
	l.fade, l.out, l.shownPart = &ph, false, 0
	w.moved(v)
	w.redrawCanvasesUnder(v)
}

// contentAt returns where v's content shows in the window: its frame mid
// animation, carried through its parents', less the scroll offsets.
func contentAt(v *view) driver.Point {
	var at driver.Point
	for p := v; p != nil; p = p.parent {
		o := p.shownFrame().Origin
		at.X += o.X - p.offset.X
		at.Y += o.Y - p.offset.Y
	}
	return at
}

// match moves v, which the commit made, from where old, which it
// deletes, shows, on tr rather than appearing, and hides old at once
// (driver.ItemMatch).
func (w *window) match(v, old *view, tr *driver.LayoutTransition, now time.Time) {
	if tr == nil || old == nil || v.parent == nil || old.parent == nil || old.viewStyle().Hidden {
		return
	}
	was, in := contentAt(old.parent), contentAt(v.parent)
	o := old.shownFrame()
	from := driver.Bounds{Origin: driver.Point{X: was.X + o.Origin.X - in.X, Y: was.Y + o.Origin.Y - in.Y}, Size: o.Size}
	if l := v.layout; l != nil && l.fade != nil && !l.out {
		l.fade, l.shownPart = nil, 1
	}
	old.ownStyle().Hidden = true
	w.showWidget(old)
	w.moved(old)
	l := w.layoutOf(v)
	lm := driver.StartLayoutMotion(from, v.frame, *tr, w.monotonic(now))
	l.move = &lm
	if v.widget != 0 {
		w.queueAllocate(v.widget)
	}
	w.moved(v)
	w.redrawCanvasesUnder(v)
}

// retiring reports whether v, deleted by the commit, leaves animated on
// tr: it is still shown in a live parent.
func (w *window) retiring(v *view, tr *driver.LayoutTransition) bool {
	if tr == nil {
		return false
	}
	p := v.parent
	return p != nil && !p.deleted && v.widget != 0 && p.widget != 0 && p.ownsChildWidget(v.widget)
}

// retire deletes v but leaves its widget where it is, fading or shrinking
// out on tr; the subtree's own deletions keep their views in
// it (retireInner). The ID is free at once: the outgoing drawing belongs
// to the view, not to the ID.
func (w *window) retire(v *view, tr *driver.LayoutTransition, now time.Time) {
	if p := v.parent; p != nil {
		p.dyingChildren++
		v.dyingParent = p
	}
	v.detach()
	w.retireInner(v)
	gtkWidgetSetCanTarget(v.widget, 0)
	l := w.layoutOf(v)
	ph := driver.StartLayoutPhase(*tr, w.monotonic(now))
	l.fade, l.out, l.from = &ph, true, l.shownPart
}

// retireInner deletes v, a view leaving or inside one, keeping what it
// draws until the view leaving goes.
func (w *window) retireInner(v *view) {
	if !v.deleted && v.kind == driver.KindModal {
		w.modalCount--
	}
	w.forgetDestination(v)
	w.hovered.Forget(v.id)
	if w.caret.v == v {
		w.stopCaretBlink()
	}
	v.dying, v.deleted = true, true
	if w.views[v.id] == v {
		w.views[v.id] = nil
	}
	if w.focus == v {
		w.focus = nil
		if top := w.toplevel(); top != 0 {
			gtkWindowSetFocus(top, 0)
		}
	}
	if w.controlFocus == v {
		w.setControlFocus(nil)
		if top := w.toplevel(); top != 0 {
			gtkWindowSetFocus(top, 0)
		}
	}
	w.setViewFocusable(v, false)
	w.setEditorFocusable(v, false)
	if vh := videos.Load(); vh != nil {
		vh.stopProgress(w, v)
	}
}

// bury destroys a view that finished leaving, with the views inside it.
func (w *window) bury(v *view) {
	if p := v.dyingParent; p != nil {
		p.dyingChildren--
		v.dyingParent = nil
	}
	for _, c := range append([]*view(nil), v.children...) {
		if c.dying {
			w.bury(c)
		}
	}
	w.delete(v)
}

// layoutOf returns v's layout animation, made and ticking.
func (w *window) layoutOf(v *view) *layoutAnim {
	if v.layout == nil {
		v.layout = &layoutAnim{shownPart: 1}
		w.layouts = append(w.layouts, v)
		w.startClock()
	}
	return v.layout
}

// dropLayout forgets v's layout animation once nothing of it runs.
func (w *window) dropLayout(v *view) {
	if l := v.layout; l != nil && l.move == nil && l.fade == nil {
		v.layout = nil
	}
}

// stepLayout moves the layout animations to now, and reports whether any
// still runs.
func (w *window) stepLayout(now time.Time, displayFrame bool) bool {
	nowDur := w.monotonic(now)
	live := w.layouts[:0]
	for _, v := range w.layouts {
		l := v.layout
		if l == nil {
			continue
		}
		inv := invalidateNone
		if l.move != nil {
			old := l.move.Shown()
			var done bool
			if displayFrame {
				_, done = l.move.StepFrame(nowDur)
			} else {
				_, done = l.move.Step(nowDur)
			}
			if done {
				l.move = nil
			}
			cur := v.shownFrame()
			inv = classifyFrameInvalidation(old, cur)
			if cur.Size != old.Size && v.widget != 0 {
				w.queueAllocate(v.widget)
			}
		}
		if l.fade != nil {
			prop := l.fade.Transition().Property
			var p float64
			var done bool
			if displayFrame {
				p, done = l.fade.StepFrame(nowDur)
			} else {
				p, done = l.fade.Step(nowDur)
			}
			if l.out {
				l.shownPart = l.from * (1 - p)
				if done {
					w.bury(v)
					continue
				}
			} else {
				l.shownPart = p
				if done {
					l.fade = nil
				}
			}
			if prop == driver.LayoutOpacity {
				if inv == invalidateReposition {
					inv = invalidateBoth
				} else if inv == invalidateNone {
					inv = invalidateDraw
				}
			} else {
				if inv == invalidateDraw {
					inv = invalidateBoth
				} else if inv == invalidateNone {
					inv = invalidateReposition
				}
			}
		}
		w.invalidate(v, inv)
		if l.move == nil && l.fade == nil {
			presenting := l.presenting
			v.layout = nil
			if presenting && !v.deleted && w.view(v.id) == v && w.engine != nil {
				w.engine.Dispatch(driver.Event{Kind: driver.EventModalShown, ID: v.id})
			}
			continue
		}
		live = append(live, v)
	}
	clear(w.layouts[len(live):])
	w.layouts = live
	w.flushHeapDestroy()
	return len(live) > 0
}
