//go:build windows

package windows

import (
	"math"
	"slices"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

var (
	setTimer  = user32.NewProc("SetTimer")
	killTimer = user32.NewProc("KillTimer")
	dwmFlush  = dwmapi.NewProc("DwmFlush")
)

const (
	wmTimer = 0x0113
	// wmTick is a frame of the frame clock.
	wmTick            = 0x8000 + 7
	animDeadlineTimer = 8

	allProperties = driver.TransitionDrawn
)

// transition is a view's style animating from one ViewStyle to the next.
type transition struct {
	from, to   driver.ViewStyle
	created    time.Time
	start      time.Time // after the delay
	firstFrame bool
	duration   time.Duration
	curve      driver.Curve
	props      driver.TransitionProperty
	shown      driver.ViewStyle // at the last frame
}

// moving is a view's frame animating to the one it was given, as a
// LayoutAnimation's Update moves it.
type moving struct {
	motion driver.LayoutMotion
}

// fading is a view appearing or going, as a LayoutAnimation's Create and
// Delete show it: shown multiplies its opacity, or scales it about its
// center, by the transition's property.
type fading struct {
	phase driver.LayoutPhase
	out   bool
	from  float64 // what showed when it started going
	shown float64 // at the last frame: 0 none of it, 1 all
}

// leaving is a child of a view that a LayoutAnimation's Delete keeps
// drawn while it goes: at is where it was among the children.
type leaving struct {
	v  *view
	at int
}

// clockAt returns t relative to w's epoch, initializing epoch if zero (tests).
func (w *window) clockAt(t time.Time) time.Duration {
	if w.epoch.IsZero() {
		w.epoch = t
	}
	return t.Sub(w.epoch)
}

// frameOf returns the frame v is drawn in now: mid animation, or its own.
func frameOf(v *view) driver.Bounds {
	if v.moving != nil {
		return v.moving.motion.Shown()
	}
	return v.frame
}

// setFrame gives v the item's frame at now, which the item's transition animates to from the one v shows, and an item that continues a motion turns it toward.
func (w *window) setFrame(v *view, it *driver.MountItem, now time.Duration) {
	old := frameOf(v)
	target := v.frame
	if v.moving != nil {
		target = v.moving.motion.Target()
	}
	f := it.Frame
	v.laid = f
	f.Origin.X += v.shift.X
	f.Origin.Y += v.shift.Y
	v.frame = f
	if v.kind == driver.KindModal {
		// It comes in on its own: laid out again meanwhile, it goes on from where its slide is.
		if v.moving != nil {
			w.slideModal(v)
			v.moving.motion.Step(now)
		}
		return
	}
	tr := it.Transition()
	if tr == nil && it.Continues() && v.moving != nil {
		v.moving.motion.Redirect(f)
		return
	}
	if tr == nil || old == (driver.Bounds{}) {
		v.moving = nil
		return
	}
	if v.moving != nil && f == target {
		return
	}
	if v.moving != nil {
		v.moving.motion.Retarget(f, *tr, now)
		if v.moving.motion.Done() {
			v.moving = nil
			return
		}
		w.animate(v)
		return
	}
	if old == f {
		return
	}
	v.moving = &moving{motion: driver.StartLayoutMotion(old, f, *tr, now)}
	w.animate(v)
}

// appear fades or scales in v, the top of a subtree a batch added, on tr.
func (w *window) appear(v *view, tr *driver.LayoutTransition, now time.Duration) {
	if tr == nil {
		return
	}
	v.fading = &fading{phase: driver.StartLayoutPhase(*tr, now)}
	w.animate(v)
}

// Modals come in as on the other platforms: sliding up from below the window over 300 ms or fading in over 200 ms, easing out. What slides fades under reduced motion.
var (
	modalSlide = driver.LayoutTransition{Curve: driver.LayoutEaseOut, Duration: 300 * time.Millisecond}
	modalFade  = driver.LayoutTransition{Curve: driver.LayoutEaseOut, Property: driver.LayoutOpacity, Duration: 200 * time.Millisecond}
)

// present brings modal v in and reports EventModalShown once it is, at once without an entrance.
func (w *window) present(v *view) {
	anim := v.modal
	if anim == driver.ModalSlide && w.motionReduced() {
		anim = driver.ModalFade
	}
	now := time.Now()
	switch anim {
	case driver.ModalSlide:
		v.entering = now
		w.slideModal(v)
	case driver.ModalFade:
		v.entering = now
		v.fading = &fading{phase: driver.StartLayoutPhase(modalFade, w.clockAt(now))}
	default:
		w.modalShown(v)
		return
	}
	w.redrawView(v)
	w.animate(v)
}

// slideModal slides modal v in to its frame since its entrance began.
func (w *window) slideModal(v *view) {
	from := v.frame
	from.Origin.Y += max(v.frame.Size.Height, 1)
	v.moving = &moving{motion: driver.StartLayoutMotion(from, v.frame, modalSlide, w.clockAt(v.entering))}
}

func (w *window) modalShown(v *view) {
	v.entering = time.Time{}
	if w.engine != nil {
		w.engine.Dispatch(driver.Event{Kind: driver.EventModalShown, ID: v.id})
	}
}

// shownAt returns where v shows in the window: its frame mid animation
// carried through its parents' frames and scroll offsets.
func shownAt(v *view) driver.Bounds {
	b := frameOf(v)
	for p := v.parent; p != nil; p = p.parent {
		o := frameOf(p).Origin
		b.Origin.X += o.X - p.offset.X
		b.Origin.Y += o.Y - p.offset.Y
	}
	return b
}

// match moves v, which the batch created, from where old, which it
// deletes, shows, on tr rather than appearing, and hides old at once
// (driver.ItemMatch).
func (w *window) match(v, old *view, tr *driver.LayoutTransition, now time.Duration) {
	if tr == nil || old == nil || v.parent == nil || !w.shown(old) {
		return
	}
	was, in := shownAt(old), shownAt(v.parent)
	in.Origin.X -= v.parent.offset.X
	in.Origin.Y -= v.parent.offset.Y
	from := driver.Bounds{Origin: driver.Point{X: was.Origin.X - in.Origin.X, Y: was.Origin.Y - in.Origin.Y}, Size: was.Size}
	v.fading = nil
	w.redrawView(old)
	old.ownStyle().Hidden = true
	v.moving = &moving{motion: driver.StartLayoutMotion(from, v.frame, *tr, now)}
	w.animate(v)
}

// leave keeps v, which a batch deletes, drawn as tr fades or shrinks it
// out, and reports whether it does: v is the top of the subtree going, or
// in one. Its ID is free at once, for the batch to use
// again.
func (w *window) leave(v *view, tr *driver.LayoutTransition, now time.Duration) bool {
	p := v.parent
	if p != nil && p.retired {
		// Goes with the subtree it is in.
		w.retire(v)
		return true
	}
	if tr == nil || p == nil || p.deleted || !w.shown(v) || v.frame.Size == (driver.Size{}) {
		return false
	}
	from := 1.0
	if fd := v.fading; fd != nil {
		from = fd.shown
	}
	at := slices.Index(p.children, v)
	v.detach()
	p.leaving = append(p.leaving, leaving{v: v, at: at})
	slices.SortStableFunc(p.leaving, func(a, b leaving) int { return a.at - b.at })
	v.leftFrom = p
	w.retire(v)
	v.fading = &fading{phase: driver.StartLayoutPhase(*tr, now), out: true, from: from, shown: from}
	w.animate(v)
	return true
}

// finishLeaving destroys v, done going, and its subtree.
func (w *window) finishLeaving(v *view) {
	w.redrawView(v)
	w.destroy(v)
}

// baseStyle returns v's style before animated values: mid transition, or
// its own.
func (w *window) baseStyle(v *view) *driver.ViewStyle {
	if v.transition != nil {
		return &v.transition.shown
	}
	return v.viewStyle()
}

// styleOf returns the style v shows now: mid transition, or its own,
// with the animated values bound to it over it.
func (w *window) styleOf(v *view) *driver.ViewStyle { return v.shownStyle() }

func (v *view) shownStyle() *driver.ViewStyle {
	s := v.viewStyle()
	if v.transition != nil {
		s = &v.transition.shown
	}
	if v.animated.Set == 0 {
		return s
	}
	if v.drawn == nil {
		v.drawn = new(driver.ViewStyle)
	}
	*v.drawn = v.animated.Apply(*s)
	return v.drawn
}

// applyAnimations applies a batch's changes to the animation graph.
func (w *window) applyAnimations(ops []driver.AnimationOp) {
	w.animator.Apply(ops)
	w.updateClock()
}

// animatedChanged gives the views whose bound values changed their new
// ones, to draw in the next frame.
func (w *window) animatedChanged() {
	w.animator.Changed(func(id driver.NodeID, vals driver.AnimatedValues) {
		if v := w.view(id); v != nil {
			w.redrawView(v)
			v.animated = vals
		}
	})
	if ch := canvases.Load(); ch != nil {
		ch.changedCanvases(w)
	}
	if nh := natives.Load(); nh != nil {
		nh.changedNatives(w)
	}
	if sh := shaders.Load(); sh != nil {
		sh.changedShaders(w)
	}
	w.repinBound()
}

// gestured moves the values bound to a pan, pinch or rotation before
// it is reported, for the next frame to draw them there, and reports it.
func (w *window) gestured(ev driver.Event) {
	if w.animator.Gesture(&ev) {
		w.animatedChanged()
	}
	w.engine.Dispatch(ev)
}

// setStyle applies v's new style, animating to it when it has a
// transition. Windows turns its own animations off when the user turns
// off animation effects, so these snap then.
func (w *window) setStyle(v *view, s *driver.ViewStyle) {
	from := *w.baseStyle(v)
	// The first style shows at once, unless the view was created by an
	// earlier batch: then it changes from the default style.
	styled := v.styled || v.born != w.batch
	restart := false
	if !s.Animation.Equal(v.viewStyle().Animation) || !styled {
		v.keyframeStart, restart = time.Now(), true
		w.resetKeyframePacer(v, s.Animation)
	}
	v.style, v.styled, v.transition = s, true, nil
	if restart {
		w.startKeyframes(v)
		w.redrawView(v)
	}
	t := s.Transition
	if !styled || t.Duration <= 0 || w.motionReduced() {
		return
	}
	props := t.Properties
	if props == 0 {
		props = allProperties
	}
	first, last := driver.MixStyles(from, *s, 0, props), driver.MixStyles(from, *s, 1, props)
	if first == last {
		return
	}
	now := time.Now()
	v.transition = &transition{from: from, to: *s, created: now, start: now.Add(t.Delay), firstFrame: true, duration: t.Duration,
		curve: t.Easing, props: props, shown: first}
	w.animate(v)
}

// startKeyframes ticks v's keyframes, or parks endless ones while v is out of view.
func (w *window) startKeyframes(v *view) {
	a := v.viewStyle().Animation
	switch {
	case !a.Active() || w.motionReduced():
		delete(w.hiddenKeyframes, v)
		delete(w.keyframePacers, v)
	case a.Iterations <= 0 && !w.viewVisible(v.id):
		w.parkHiddenKeyframe(v)
	default:
		delete(w.hiddenKeyframes, v)
		w.animate(v)
	}
}

// reviseKeyframes stops or resumes the views' keyframes after reduced motion changed.
func (w *window) reviseKeyframes() {
	reduced := w.motionReduced()
	for _, v := range w.views {
		if v != nil && !v.deleted && v.viewStyle().Animation.Active() {
			if !reduced {
				w.wakeKeyframePacer(v)
			}
			w.startKeyframes(v)
			w.redrawView(v)
		}
	}
}

func (w *window) keyframePacer(v *view) *driver.KeyframePacer {
	if w.keyframePacers == nil {
		w.keyframePacers = map[*view]*driver.KeyframePacer{}
	}
	p := w.keyframePacers[v]
	if p == nil {
		p = &driver.KeyframePacer{}
		w.keyframePacers[v] = p
	}
	return p
}

func (w *window) resetKeyframePacer(v *view, a driver.KeyframeAnimation) {
	if driver.KeyframeRate(a) > 0 {
		w.keyframePacer(v).Reset()
	} else {
		delete(w.keyframePacers, v)
	}
}

func (w *window) wakeKeyframePacer(v *view) {
	if driver.KeyframeRate(v.viewStyle().Animation) > 0 {
		w.keyframePacer(v).Wake(time.Since(v.keyframeStart))
	} else {
		delete(w.keyframePacers, v)
	}
}

func (w *window) stepKeyframe(v *view, a driver.KeyframeAnimation, elapsed time.Duration) (due, running bool) {
	if driver.KeyframeRate(a) > 0 {
		return w.keyframePacer(v).Step(a, elapsed)
	}
	delete(w.keyframePacers, v)
	_, running = a.At(elapsed)
	return true, running
}

// scrollAnimated scrolls v to offset over a moment, or at once when the
// user turned animation effects off.
func (w *window) scrollAnimated(v *view, offset driver.Point) {
	if w.motionReduced() {
		w.jumpTo(v, offset)
		return
	}
	// Within the content, as an offset past it, such as an end the app does not know, would end the way there in a frame or two.
	v.scrolling = &scrollbar.OffsetAnimation{From: v.offset, To: v.clampOffset(offset, false), Start: time.Now()}
	w.animate(v)
}

// animate ticks v's animations each frame until they end.
func (w *window) animate(v *view) {
	if !slices.Contains(w.animating, v) {
		w.animating = append(w.animating, v)
	}
	w.updateClock()
}

// onFrame calls fn once a frame, with the frame's time, until it reports
// false: videos copy their frames from it, animated images change theirs.
func (w *window) onFrame(fn func(now time.Time) bool) {
	w.frames = append(w.frames, fn)
	w.startClock()
}

func (w *window) cancelPanelFrame() {
	if w.kind == driver.SurfacePanel {
		w.panelFrameSerial++
		w.panelMotion.Stop()
	}
}

func (w *window) panelFrameVisible() bool {
	if w.hwnd == 0 || !w.visible || w.destroying || isIconicWindow(w.hwnd) || !w.parentVisible() {
		return false
	}
	shown, _, _ := isWindowVisible.Call(w.hwnd)
	return shown != 0
}

func panelFrameBounds(r rect) driver.Bounds {
	return driver.Bounds{
		Origin: driver.Point{X: driver.Points(r.Left), Y: driver.Points(r.Top)},
		Size:   driver.Size{Width: driver.Points(r.Right - r.Left), Height: driver.Points(r.Bottom - r.Top)},
	}
}

// setPanelFrame takes the native pixels chosen by the placement, including
// the destination monitor's scale, and animates only a panel already shown.
func (w *window) setPanelFrame(current, target rect, animated bool) {
	if animated && w.panelFrameVisible() && !w.motionReduced() {
		if w.panelMotion.Start(panelFrameBounds(current), panelFrameBounds(target), time.Now()) {
			monitor, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&target)), monitorDefaultNear)
			scale := driver.Points(w.monitorScale(monitor))
			w.panelMotionSize = driver.Size{Width: driver.Points(target.Right-target.Left) / scale, Height: driver.Points(target.Bottom-target.Top) / scale}
			w.startClock()
		}
		return
	}
	w.panelMotion.Stop()
	if current != target {
		w.movePanel(target.Left, target.Top, target.Right-target.Left, target.Bottom-target.Top)
	}
}

func (w *window) stepPanelFrame(now time.Time) {
	if w.panelStepping || !w.panelMotion.Active() {
		return
	}
	if !w.panelFrameVisible() {
		w.cancelPanelFrame()
		return
	}
	frame, _ := w.panelMotion.Step(now, w.motionReduced())
	// Round edges, rather than origin and size separately, so a docked
	// panel keeps its outer edge even on half-pixel frames.
	r := rect{
		Left:   int32(math.Round(float64(frame.Origin.X))),
		Top:    int32(math.Round(float64(frame.Origin.Y))),
		Right:  int32(math.Round(float64(frame.Origin.X) + float64(frame.Size.Width))),
		Bottom: int32(math.Round(float64(frame.Origin.Y) + float64(frame.Size.Height))),
	}
	var current rect
	if ok, _, _ := getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&current))); ok == 0 || r == current {
		return
	}
	// WM_SIZE can apply newer frame commands synchronously. Publish the step
	// before entering it; on return only re-pick against the frame now shown.
	w.panelStepping = true
	w.setWindowPosAt(r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top)
	w.panelStepping = false
	w.panelHoverLayout = w.panelHoverLayout || w.resized != nil
	w.repickPanelHover()
}

// startClock brings work that needs display frames to the compositor's
// rate, even if a capped animation already has the clock running.
func (w *window) startClock() {
	if !w.fullRate.Load() {
		w.setClockPace(frameDisplay)
	}
}

func (w *window) setClockPace(pace time.Duration) {
	if pace != frameDisplay {
		w.fullRate.Store(false)
		// A request that saw the old full rate did not post wmFrame.
		if w.frameWanted.Load() {
			pace = frameDisplay
		}
	}
	if pace != frameStopped && !w.ticking && w.clock == nil {
		hwnd := w.hwnd
		w.clock = newFrameClock(func() bool {
			hr, _, _ := dwmFlush.Call()
			return int32(hr) >= 0
		}, func() bool {
			ok, _, _ := postMessageW.Call(hwnd, wmTick, 0, 0)
			return ok != 0
		})
	}
	if w.clock != nil {
		w.clock.setPace(pace)
	}
	w.ticking = pace != frameStopped
	if pace == frameDisplay {
		w.fullRate.Store(true)
	}
}

func (w *window) viewVisible(id driver.NodeID) bool {
	v := w.view(id)
	if v == nil || v.deleted {
		return false
	}
	for steps := 0; v != nil && steps < 4096; steps++ {
		if v.viewStyle().Hidden {
			return false
		}
		if v.id == w.root {
			return true
		}
		v = v.parent
	}
	return false
}

func (w *window) animatorWantsFrames() bool {
	return w.animator.WantsFrames(w.viewVisible)
}

func (w *window) parkHiddenKeyframe(v *view) {
	if w.hiddenKeyframes == nil {
		w.hiddenKeyframes = map[*view]bool{}
	}
	w.hiddenKeyframes[v] = true
}

func (w *window) wakeHiddenKeyframes() {
	for v := range w.hiddenKeyframes {
		if v.deleted || !v.viewStyle().Animation.Active() || v.viewStyle().Animation.Iterations > 0 || w.motionReduced() {
			delete(w.hiddenKeyframes, v)
			continue
		}
		if w.viewVisible(v.id) {
			delete(w.hiddenKeyframes, v)
			w.wakeKeyframePacer(v)
			w.animate(v)
		}
	}
}

func (w *window) stopAnimDeadline() {
	if w.animDeadlineOn {
		w.animDeadlineOn = false
		w.animDeadlineAt = 0
		if w.hwnd != 0 {
			killTimerFn(w.hwnd, animDeadlineTimer)
		}
	}
}

func (w *window) syncAnimDeadline() {
	if w.hwnd == 0 || w.destroying || w.ticking || !w.animator.Running() || w.animatorWantsFrames() {
		w.stopAnimDeadline()
		return
	}
	now := w.clockAt(time.Now())
	at, ok := w.animator.Deadline(now)
	if !ok {
		w.stopAnimDeadline()
		return
	}
	if w.animDeadlineOn && at >= w.animDeadlineAt && at-w.animDeadlineAt < 2*time.Millisecond {
		return
	}
	ms := max(int64((at-now)/time.Millisecond), 1)
	if setTimerFn(w.hwnd, animDeadlineTimer, uintptr(ms)) != 0 {
		w.animDeadlineOn = true
		w.animDeadlineAt = at
	}
}

func (w *window) onAnimDeadline() {
	w.stopAnimDeadline()
	if w.animator.Running() {
		w.animator.Step(w.clockAt(time.Now()))
		w.animatedChanged()
	}
	w.updateClock()
}

func (w *window) refreshRate() float64 {
	for _, d := range w.env.Displays {
		if d.ID == w.env.DisplayID && d.RefreshRate > 0 {
			return d.RefreshRate
		}
	}
	return 60.0
}

func (w *window) clockPace(now time.Time) time.Duration {
	if len(w.frames) > 0 || w.panelMotion.Active() || w.hud != nil {
		return frameDisplay
	}
	var (
		rate        float64
		hasCapped   bool
		earliestEnd time.Duration
		hasEnd      bool
		reduced     = w.motionReduced()
	)
	noteEnd := func(rem time.Duration) {
		rem = max(rem, time.Millisecond)
		if !hasEnd || rem < earliestEnd {
			earliestEnd, hasEnd = rem, true
		}
	}
	for _, v := range w.animating {
		if v == nil || (v.deleted && !v.retired) {
			continue
		}
		if v.moving != nil || v.fading != nil || v.transition != nil || v.scrolling != nil || v.wheeling != nil || v.zooming != nil {
			return frameDisplay
		}
		a := v.viewStyle().Animation
		if !a.Active() || reduced {
			return frameDisplay
		}
		kfRate := driver.KeyframeRate(a)
		if kfRate == 0 {
			return frameDisplay
		}
		hasCapped = true
		rate = max(rate, kfRate)
		if total := a.TotalDuration(); total > 0 {
			noteEnd(total - now.Sub(v.keyframeStart))
		}
	}
	if w.animator != nil && w.animatorWantsFrames() {
		animRate := w.animator.FrameRate()
		if !(animRate > 0) || math.IsInf(animRate, 0) {
			return frameDisplay
		}
		hasCapped = true
		rate = max(rate, animRate)
		if at, ok := w.animator.Deadline(w.clockAt(now)); ok {
			noteEnd(at - w.clockAt(now))
		}
	}
	if !hasCapped {
		return frameStopped
	}
	return cappedFramePace(rate, w.refreshRate(), earliestEnd, hasEnd)
}

// updateClock runs only capped animations and keyframes on a timer. Everything
// else either starts the compositor clock or keeps it running.
func (w *window) updateClock() {
	pace := w.clockPace(time.Now())
	if pace == frameStopped {
		w.setClockPace(frameStopped)
		w.syncAnimDeadline()
		return
	}
	w.stopAnimDeadline()
	if pace == frameDisplay {
		w.startClock()
		return
	}
	w.setClockPace(pace)
}

// reportScroll reports a scroll view's offset. While the app waits for a
// display frame, the report rides with it: the engine handles both in one
// pass, where a report that woke it on its own cost a second pass and
// commit every frame of an app scrolling in its frames.
func (w *window) reportScroll(ev driver.Event) {
	scrollbar.Report(w.engine, ev, w.frameWanted.Load())
}

// ticked runs the frame the clock posted.
func (w *window) ticked() {
	if w.clock == nil {
		return
	}
	now := time.Now()
	frame, ok := w.clock.take(now)
	if !ok || !w.ticking {
		return
	}
	if frame.paced && (w.fullRate.Load() || w.frameWanted.Load()) {
		// Display work arrived after the timer posted. Let the
		// compositor, not this old timer tick, serve it.
		w.startClock()
		return
	}
	w.vsync()
	done := w.measuring(true)
	w.tick(now, frame)
	done()
}

// tick moves every animation to now, runs the frame clients and repaints.
func (w *window) tick(now time.Time, frame frameTick) {
	defer w.reportGeometry()
	if w.panelMotion.Active() {
		at := frame.composed
		if at.IsZero() {
			at = now
		}
		w.stepPanelFrame(at)
		// Changing the frame can apply a batch that closes the panel.
		if w.clock == nil {
			return
		}
	}
	frames := w.frames
	w.frames = nil
	for _, fn := range frames {
		if fn(now) {
			w.frames = append(w.frames, fn)
		}
	}
	nowDur := w.clockAt(now)
	displayFrame := !frame.paced
	live := w.animating[:0]
	for _, v := range w.animating {
		// A view a layout animation keeps going is retired, not gone.
		if v.deleted && !v.retired {
			continue
		}
		hadOther := v.moving != nil || v.fading != nil || v.transition != nil ||
			(v.scrolling != nil && !v.deleted) || (v.wheeling != nil && !v.deleted) || (v.zooming != nil && !v.deleted)
		var keyframeDue, keyframed bool
		if a := v.viewStyle().Animation; a.Active() && !w.motionReduced() {
			if !hadOther && a.Iterations <= 0 && !w.viewVisible(v.id) {
				w.parkHiddenKeyframe(v)
				continue
			}
			keyframeDue, keyframed = w.stepKeyframe(v, a, now.Sub(v.keyframeStart))
		} else if w.keyframePacers[v] != nil {
			delete(w.keyframePacers, v)
			keyframeDue = true
		}
		if hadOther || keyframeDue {
			w.redrawView(v)
		}
		if mv := v.moving; mv != nil {
			var done bool
			if displayFrame {
				_, done = mv.motion.StepFrame(nowDur)
			} else {
				_, done = mv.motion.Step(nowDur)
			}
			if done {
				v.moving = nil
			}
		}
		if fd := v.fading; fd != nil {
			var p float64
			var done bool
			if displayFrame {
				p, done = fd.phase.StepFrame(nowDur)
			} else {
				p, done = fd.phase.Step(nowDur)
			}
			if fd.out {
				fd.shown = fd.from * (1 - p)
			} else {
				fd.shown = p
			}
			if done {
				v.fading = nil
				if fd.out {
					w.finishLeaving(v)
					continue
				}
			}
		}
		if !v.entering.IsZero() && v.moving == nil && v.fading == nil {
			w.modalShown(v)
		}
		if t := v.transition; t != nil {
			if t.firstFrame && now.After(t.created) {
				t.firstFrame = false
				if displayFrame {
					if shift, ok := driver.FirstFrameStall(0, now.Sub(t.created), 0); ok {
						t.start = t.start.Add(shift)
					}
				}
			}
			x := 0.0
			if now.After(t.start) {
				x = min(float64(now.Sub(t.start))/float64(t.duration), 1)
			}
			t.shown = driver.MixStyles(t.from, t.to, t.curve.At(x), t.props)
			if x >= 1 {
				v.transition = nil
			}
		}
		if sc := v.scrolling; sc != nil && !v.deleted {
			at, done := sc.At(now)
			w.scrollTo(v, at)
			if done {
				v.scrolling = nil
				if sc.Momentum {
					w.scrollEvent(v, driver.EventMomentumEnd)
				}
				w.restScroll(v)
			}
		}
		if sc := v.wheeling; sc != nil && !v.deleted {
			at, done := sc.At(now)
			if v.scrollConfig().Behavior.NoScroll {
				w.interruptScroll(v)
			} else {
				w.scrollTo(v, at)
				if done {
					v.wheeling = nil
				}
			}
		}
		if zm := v.zooming; zm != nil && !v.deleted {
			x := min(float64(now.Sub(zm.start))/float64(scrollbar.Animation), 1)
			at, z := zm.ease.Step(v.scrollConfig(), v.frame.Size, v.size, scrollbar.EaseOut(x))
			v.zoom = z
			w.moveOffset(v, at)
			if x >= 1 {
				v.zooming = nil
				w.restScroll(v)
			}
		}
		other := v.transition != nil || v.scrolling != nil || v.wheeling != nil || v.zooming != nil || v.moving != nil || v.fading != nil
		if !other && keyframed && v.viewStyle().Animation.Iterations <= 0 && !w.viewVisible(v.id) {
			w.parkHiddenKeyframe(v)
			continue
		}
		if other || keyframed {
			live = append(live, v)
		}
	}
	clear(w.animating[len(live):])
	w.animating = live
	// Animated values, on the same clock: monotonic time since the window
	// opened.
	if w.animator.Running() {
		if displayFrame {
			w.animator.StepFrame(nowDur)
		} else {
			w.animator.Step(nowDur)
		}
	}
	w.animatedChanged()
	if w.clock == nil {
		return
	}
	if !frame.paced && w.frameWanted.Swap(false) && w.engine != nil {
		w.engine.FrameAt(frame.composed)
	}
	w.updateClock()
}

// keyframe returns the step of v's keyframe animation now, and whether
// one runs.
func (v *view) keyframe() (driver.Keyframe, bool) {
	a := v.viewStyle().Animation
	w := v.window
	if !a.Active() || (w != nil && w.motionReduced()) {
		return driver.Keyframe{Opacity: 1, Scale: 1}, false
	}
	if w != nil {
		if p := w.keyframePacers[v]; p != nil {
			k, _ := p.At(a, v.keyframeStart)
			return k, true
		}
	}
	k, _ := a.At(time.Since(v.keyframeStart))
	return k, true
}
