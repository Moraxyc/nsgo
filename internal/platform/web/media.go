//go:build js && wasm

package web

import (
	"fmt"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// The animation graph runs in Go on the page's main thread, stepped by
// requestAnimationFrame while it runs; bound values are written into the
// views' inline styles. Layout animations are Web Animations, which play
// over those styles without replacing them, as NSH's web runtime does.

// startTicking asks for animation frames until nothing animates.
func (s *surface) startTicking() {
	if s.closed {
		return
	}
	// Something needs the frame now, so the one pending runs the whole tick even when only the monitor asked for it.
	s.perfOnly = false
	if s.ticking {
		return
	}
	s.ticking = true
	if s.frame.IsUndefined() {
		s.frame = js.FuncOf(func(_ js.Value, args []js.Value) any {
			var stamp time.Duration
			if len(args) > 0 && args[0].Type() == js.TypeNumber {
				stamp = time.Duration(args[0].Float() * float64(time.Millisecond))
			}
			s.tick(stamp)
			return nil
		})
	}
	s.frameID = js.Global().Call("requestAnimationFrame", s.frame)
}

func (s *surface) stopTicking() {
	if s.frameID.Truthy() && js.Global().Get("cancelAnimationFrame").Type() == js.TypeFunction {
		js.Global().Call("cancelAnimationFrame", s.frameID)
	}
	s.frameID = js.Undefined()
	s.ticking = false
	s.perfOnly = false
}

// perfFrame asks for the next animation frame for the performance monitor alone, when nothing else wants one: it closes the monitor's frame and does none of the tick's work, so the monitor does not add work to the frames it measures.
func (s *surface) perfFrame() {
	if s.ticking || s.closed || s.perf == nil {
		return
	}
	s.startTicking()
	s.perfOnly = true
}

func (s *surface) wantsTicking() bool {
	return !s.closed && (s.perf != nil || s.animating())
}

func (s *surface) viewVisible(id driver.NodeID) bool {
	v := s.view(id)
	if v == nil {
		return false
	}
	for steps := 0; v != nil && steps < 4096; steps++ {
		if v.viewStyle().Hidden {
			return false
		}
		if v == s.root {
			return true
		}
		v = v.parent
	}
	return false
}

func (s *surface) animatorWantsFrames() bool {
	return s.animator.WantsFrames(s.viewVisible)
}

func (s *surface) stopDeadline() {
	if s.deadlineID.Truthy() && js.Global().Get("clearTimeout").Type() == js.TypeFunction {
		js.Global().Call("clearTimeout", s.deadlineID)
	}
	s.deadlineID = js.Undefined()
	s.deadlineAt = 0
}

func (s *surface) syncDeadline() {
	if s.closed || s.ticking || !s.animator.Running() || s.animatorWantsFrames() {
		s.stopDeadline()
		return
	}
	now := s.clock()
	at, ok := s.animator.Deadline(now)
	if !ok {
		s.stopDeadline()
		return
	}
	if s.deadlineID.Truthy() && at >= s.deadlineAt && at-s.deadlineAt < 2*time.Millisecond {
		return
	}
	s.stopDeadline()
	if s.deadlineFn.IsUndefined() {
		s.deadlineFn = js.FuncOf(func(js.Value, []js.Value) any {
			s.deadlineID = js.Undefined()
			s.deadlineAt = 0
			if s.closed {
				return nil
			}
			if s.animator.Running() {
				s.animator.Step(s.clock())
				s.applyAnimated()
			}
			if s.animatorWantsFrames() {
				s.startTicking()
			}
			s.syncDeadline()
			return nil
		})
	}
	ms := max(int((at-now)/time.Millisecond), 1)
	s.deadlineAt = at
	s.deadlineID = js.Global().Call("setTimeout", s.deadlineFn, ms)
}

// animating reports whether something other than the performance monitor needs the next animation frame.
func (s *surface) animating() bool {
	return s.animatorWantsFrames() || len(s.transitions) > 0 || len(s.layoutMotions) > 0 || s.frameWanted || s.geometryAnimating()
}

func (s *surface) tick(stamp time.Duration) {
	s.ticking = false
	s.frameID = js.Undefined()
	if s.perfOnly {
		s.perfOnly = false
		if !s.closed && s.perf != nil {
			s.vsync(stamp)
			s.perfFrame()
			return
		}
	}
	defer s.reportGeometry()
	if s.closed {
		return
	}
	var workStart time.Time
	var dirty bool
	if s.perf != nil {
		workStart = time.Now()
		dirty = s.animatorWantsFrames() || len(s.transitions) > 0 || len(s.layoutMotions) > 0 || len(s.shading) > 0 || s.hasStaleEffects()
	}
	s.animator.StepFrame(stamp)
	if s.applyAnimatedAt(stamp) {
		dirty = true
	}
	s.stepTransitions(stamp, true)
	s.stepLayoutMotions(stamp, true)
	if s.animatorWantsFrames() || len(s.transitions) > 0 || len(s.layoutMotions) > 0 {
		if sh := shaders.Load(); sh != nil {
			sh.staleEffects(s)
		}
		s.requestGlassPaint()
	}
	if s.canvasRecoveryPending {
		s.canvasRecoveryPending = false
		if s.doc.Get("visibilityState").String() == "visible" {
			s.restoreCanvases()
			dirty = true
		}
	}
	if sh := shaders.Load(); sh != nil {
		sh.changedShaders(s)
		if len(s.shading) > 0 || s.hasStaleEffects() {
			dirty = true
		}
		sh.drawShaders(s)
	}
	if s.frameWanted {
		s.frameWanted = false
		if s.engine != nil {
			// The animation frame's timestamp is when the frame began, on performance.now's clock.
			s.engine.FrameAt(driver.DisplayTime(stamp, time.Duration(now()*float64(time.Millisecond))))
		}
	}
	if s.perf != nil {
		s.perf.RecordWork(time.Since(workStart), dirty)
		s.vsync(stamp)
	}
	if s.animating() {
		s.startTicking()
	} else {
		s.syncDeadline()
		s.perfFrame()
	}
}

func (s *surface) clock() time.Duration { return time.Duration(now() * float64(time.Millisecond)) }

// compositeTransitionProps returns the composite CSS property groups that overlap bound and therefore cannot rely on CSS transition alongside inline animated values.
func compositeTransitionProps(bound uint16) driver.TransitionProperty {
	var props driver.TransitionProperty
	if bound&driver.AnimatedTransformMask != 0 {
		props |= driver.TransitionTransform
	}
	if bound&driver.AnimatedShadowMask != 0 {
		props |= driver.TransitionShadow
	}
	return props
}

// updateStyleTransition starts, keeps or clears v's frame-stepped transition for composite CSS properties (transform, box-shadow) where some sub-properties are bound by v.animated while others change with Transition.
func (s *surface) updateStyleTransition(v *view, prev driver.ViewStyle) {
	styled := v.styled || v.born != s.batch
	props := compositeTransitionProps(v.animated.Set)
	if !styled || props == 0 || s.motionReduced() {
		v.styleTr = nil
		delete(s.transitions, v)
		return
	}
	v.styleTr = driver.StartStyleTransition(v.styleTr, prev, *v.viewStyle(), s.clock(), props, v.animated)
	if v.styleTr != nil {
		if s.transitions == nil {
			s.transitions = map[*view]bool{}
		}
		s.transitions[v] = true
	} else {
		delete(s.transitions, v)
	}
}

func (s *surface) stepTransitions(stamp time.Duration, displayFrame bool) {
	for v := range s.transitions {
		if s.view(v.id) != v || v.styleTr == nil {
			delete(s.transitions, v)
			continue
		}
		s.writeAnimatedStyle(v, stamp, displayFrame)
	}
}

func (s *surface) writeAnimatedStyle(v *view, at time.Duration, displayFrame bool) {
	base := *v.viewStyle()
	if v.styleTr != nil {
		var done bool
		if displayFrame {
			base, done = v.styleTr.StepFrame(at)
		} else {
			base, done = v.styleTr.At(at)
		}
		if done {
			v.styleTr = nil
			delete(s.transitions, v)
		}
	}
	inline := webstyle.AnimatedInline(base, v.animated)
	if (v.glassActive || (base.Effects != nil && base.Effects.BackgroundClipText && v.kind != driver.KindText)) && inline["background-color"] != "" {
		// The glass shader renders the animated background tint, and
		// BackgroundClipText paints no box fill on non-Text views.
		inline["background-color"] = "transparent"
	}
	v.css().set(inline)
	op := base.Opacity
	if v.animated.Has(driver.PropOpacity) {
		op = v.animated.Opacity
	}
	s.setZeroOpacityPointer(v, op <= 0)
}

func (s *surface) stepLayoutMotions(stamp time.Duration, displayFrame bool) {
	for v := range s.layoutMotions {
		if v.layoutMotion == nil {
			delete(s.layoutMotions, v)
			continue
		}
		var shown driver.Bounds
		var done bool
		if displayFrame {
			shown, done = v.layoutMotion.StepFrame(stamp)
		} else {
			shown, done = v.layoutMotion.Step(stamp)
		}
		v.place(shown)
		if done {
			v.layoutMotion = nil
			delete(s.layoutMotions, v)
		}
	}
}

// applyAnimated writes the animated values that changed.
func (s *surface) applyAnimated() { s.applyAnimatedAt(s.clock()) }

func (s *surface) applyAnimatedAt(at time.Duration) bool {
	changed := false
	s.animator.Changed(func(id driver.NodeID, vals driver.AnimatedValues) {
		changed = true
		v := s.view(id)
		if v == nil {
			return
		}
		v.animated = vals
		if v.styleTr != nil && compositeTransitionProps(vals.Set)&v.styleTr.Props() == 0 {
			v.styleTr = nil
			delete(s.transitions, v)
		}
		s.writeAnimatedStyle(v, at, false)
		s.followTransform(v, true)
	})
	if ch := canvases.Load(); ch != nil {
		ch.changedCanvases(s)
	}
	if nh := natives.Load(); nh != nil {
		nh.changedNatives(s)
	}
	s.replaceBound()
	if len(s.slicedCanvases) > 0 {
		s.checkSlicedCanvases()
	}
	return changed
}

// timing returns the Web Animations timing of a layout transition: its
// curve, a spring sampled into CSS's linear() easing.
func timing(tr *driver.LayoutTransition) map[string]any {
	easing := "linear"
	switch tr.Curve {
	case driver.LayoutEaseIn:
		easing = "ease-in"
	case driver.LayoutEaseOut:
		easing = "ease-out"
	case driver.LayoutEaseInEaseOut, driver.LayoutKeyboard:
		easing = "ease-in-out"
	case driver.LayoutBezier:
		if c := tr.Bezier; c != (driver.Curve{}) {
			easing = fmt.Sprintf("cubic-bezier(%g, %g, %g, %g)", c.X1, c.Y1, c.X2, c.Y2)
		}
	case driver.LayoutSpring:
		dur := tr.End() - tr.Delay
		if dur <= 0 {
			dur = time.Millisecond
		}
		curve := *tr
		curve.Delay = 0
		const steps = 60
		pts := make([]string, 0, steps+1)
		for i := range steps + 1 {
			p, _ := curve.At(time.Duration(float64(dur) * float64(i) / steps))
			pts = append(pts, fmt.Sprintf("%.4f", p))
		}
		easing = "linear(" + strings.Join(pts, ", ") + ")"
		return map[string]any{"duration": float64(dur) / 1e6, "delay": float64(tr.Delay) / 1e6,
			"easing": easing, "fill": "backwards"}
	}
	return map[string]any{"duration": float64(tr.Duration) / 1e6, "delay": float64(tr.Delay) / 1e6,
		"easing": easing, "fill": "backwards"}
}

func (s *surface) computedBounds(v *view) driver.Bounds {
	cs := js.Global().Call("getComputedStyle", v.el)
	parse := func(prop string) driver.Points {
		return driver.Points(js.Global().Call("parseFloat", cs.Get(prop)).Float())
	}
	return driver.Bounds{
		Origin: driver.Point{X: parse("left"), Y: parse("top")},
		Size:   driver.Size{Width: max(parse("width"), 0), Height: max(parse("height"), 0)},
	}
}

// moveFrame animates v from where it shows to the item's frame on the item's transition, or turns the motion it is in toward it. It reports whether it placed v's frame itself (for physics springs driven on rAF).
func (s *surface) moveFrame(v *view, it *driver.MountItem) bool {
	tr := it.Transition()
	if tr == nil && it.Continues() {
		if m := v.layoutMotion; m != nil {
			m.Redirect(it.Frame)
			v.place(m.Shown())
			return true
		}
		if v.layoutAnim.Truthy() && s.redirectAnimation(v, it.Frame) {
			return false // the frame is where it ends
		}
	}
	if tr == nil || !v.framed {
		if v.layoutMotion != nil {
			delete(s.layoutMotions, v)
			v.layoutMotion = nil
		}
		if v.layoutAnim.Truthy() {
			v.layoutAnim.Call("cancel")
			v.layoutAnim = js.Undefined()
		}
		return false
	}
	f := it.Frame
	if tr.Curve == driver.LayoutSpring {
		if v.layoutAnim.Truthy() {
			v.layoutAnim.Call("cancel")
			v.layoutAnim = js.Undefined()
		}
		stamp := time.Duration(now() * float64(time.Millisecond))
		if v.layoutMotion != nil {
			if f == v.layoutMotion.Target() {
				return true
			}
			v.layoutMotion.Retarget(f, *tr, stamp)
		} else {
			from := s.computedBounds(v)
			if from == f {
				return false
			}
			lm := driver.StartLayoutMotion(from, f, *tr, stamp)
			v.layoutMotion = &lm
		}
		v.place(v.layoutMotion.Shown())
		if v.layoutMotion.Done() {
			delete(s.layoutMotions, v)
			v.layoutMotion = nil
			return true
		}
		if s.layoutMotions == nil {
			s.layoutMotions = map[*view]bool{}
		}
		s.layoutMotions[v] = true
		s.startTicking()
		return true
	}
	if v.layoutMotion != nil {
		delete(s.layoutMotions, v)
		v.layoutMotion = nil
	}
	// Where it shows: mid animation, the computed style's.
	cs := js.Global().Call("getComputedStyle", v.el)
	from := map[string]any{"left": cs.Get("left").String(), "top": cs.Get("top").String(),
		"width": cs.Get("width").String(), "height": cs.Get("height").String()}
	if v.layoutAnim.Truthy() {
		v.layoutAnim.Call("cancel")
	}
	to := map[string]any{"left": webstyle.Px(f.Origin.X), "top": webstyle.Px(f.Origin.Y), "width": webstyle.Px(f.Size.Width), "height": webstyle.Px(f.Size.Height)}
	v.layoutAnim, v.layoutOvershoots = v.el.Call("animate", []any{from, to}, timing(tr)), tr.Overshoots()
	return false
}

// redirectAnimation turns the Web Animation moving v's frame toward f on its own clock, as driver.LayoutMotion.Redirect does a motion, and reports whether it is still running.
func (s *surface) redirectAnimation(v *view, f driver.Bounds) bool {
	effect := v.layoutAnim.Get("effect")
	progress := effect.Call("getComputedTiming").Get("progress")
	if progress.IsNull() {
		return false
	}
	p := progress.Float()
	box := func(b driver.Bounds, offset float64) map[string]any {
		return map[string]any{"offset": offset, "left": webstyle.Px(b.Origin.X), "top": webstyle.Px(b.Origin.Y), "width": webstyle.Px(b.Size.Width), "height": webstyle.Px(b.Size.Height)}
	}
	if p < 1-driver.RedirectRest && !v.layoutOvershoots {
		// Keyframes are placed in the progress its easing gives, so the rest of the curve runs from here to f.
		shown := s.computedBounds(v)
		effect.Call("setKeyframes", []any{box(shown, 0), box(shown, max(p, 0)), box(f, 1)})
		return true
	}
	// The change lands at once and the rest of the motion goes on.
	was := effect.Call("getKeyframes")
	n := was.Length()
	number := func(k js.Value, prop string) driver.Points {
		return driver.Points(js.Global().Call("parseFloat", k.Get(prop)).Float())
	}
	bounds := func(k js.Value) driver.Bounds {
		return driver.Bounds{Origin: driver.Point{X: number(k, "left"), Y: number(k, "top")}, Size: driver.Size{Width: number(k, "width"), Height: number(k, "height")}}
	}
	end := bounds(was.Index(n - 1))
	moved := make([]any, n)
	for i := range n {
		b := bounds(was.Index(i))
		b.Origin.X += f.Origin.X - end.Origin.X
		b.Origin.Y += f.Origin.Y - end.Origin.Y
		b.Size.Width = max(b.Size.Width+f.Size.Width-end.Size.Width, 0)
		b.Size.Height = max(b.Size.Height+f.Size.Height-end.Size.Height, 0)
		moved[i] = box(b, was.Index(i).Get("computedOffset").Float())
	}
	effect.Call("setKeyframes", moved)
	return true
}

// appear animates v, the top of a subtree the batch added, into view on tr.
func (s *surface) appear(v *view, tr *driver.LayoutTransition) {
	if tr == nil {
		return
	}
	from := map[string]any{"opacity": 0}
	if tr.Property == driver.LayoutScale {
		from = map[string]any{"scale": "0"}
	}
	v.appearAnim = v.el.Call("animate", []any{from, map[string]any{}}, timing(tr))
}

// match moves v, which the batch created, from where old, which it deletes, shows, on tr rather than appearing, and hides old at once (driver.ItemMatch). Both rectangles are the page's, so the difference between them carries v's frame to where old shows.
func (s *surface) match(v, old *view, tr *driver.LayoutTransition) {
	if tr == nil || old == nil || !v.framed || !old.el.Get("isConnected").Bool() ||
		!v.el.Get("isConnected").Bool() {
		return
	}
	if v.appearAnim.Truthy() {
		v.appearAnim.Call("cancel")
		v.appearAnim = js.Undefined()
	}
	was, cur := old.el.Call("getBoundingClientRect"), v.el.Call("getBoundingClientRect")
	f := v.frame
	dx := driver.Points(was.Get("left").Float() - cur.Get("left").Float())
	dy := driver.Points(was.Get("top").Float() - cur.Get("top").Float())
	from := map[string]any{"left": webstyle.Px(f.Origin.X + dx), "top": webstyle.Px(f.Origin.Y + dy),
		"width": webstyle.Px(driver.Points(was.Get("width").Float())), "height": webstyle.Px(driver.Points(was.Get("height").Float()))}
	to := map[string]any{"left": webstyle.Px(f.Origin.X), "top": webstyle.Px(f.Origin.Y), "width": webstyle.Px(f.Size.Width), "height": webstyle.Px(f.Size.Height)}
	setStyle(old.el, map[string]string{"visibility": "hidden"})
	if v.layoutAnim.Truthy() {
		v.layoutAnim.Call("cancel")
		v.layoutAnim = js.Undefined()
	}
	if tr.Curve == driver.LayoutSpring {
		fromBounds := driver.Bounds{
			Origin: driver.Point{X: f.Origin.X + dx, Y: f.Origin.Y + dy},
			Size:   driver.Size{Width: driver.Points(was.Get("width").Float()), Height: driver.Points(was.Get("height").Float())},
		}
		stamp := time.Duration(now() * float64(time.Millisecond))
		lm := driver.StartLayoutMotion(fromBounds, f, *tr, stamp)
		v.layoutMotion = &lm
		v.place(fromBounds)
		if !v.layoutMotion.Done() {
			if s.layoutMotions == nil {
				s.layoutMotions = map[*view]bool{}
			}
			s.layoutMotions[v] = true
			s.startTicking()
		} else {
			v.layoutMotion = nil
		}
		return
	}
	v.layoutAnim, v.layoutOvershoots = v.el.Call("animate", []any{from, to}, timing(tr)), tr.Overshoots()
}

// vanish keeps a deleted view's element where it is while it fades or
// shrinks away on tr or goes with a view the batch deleted around it, and
// its classes until it is gone. It reports whether it kept it.
func (s *surface) vanish(v *view, tr *driver.LayoutTransition) bool {
	if tr == nil && len(s.ghosts) == 0 || v.kind == driver.KindModal || !v.el.Get("parentElement").Truthy() {
		return false
	}
	if g := v.el.Call("closest", "[data-nsgo-ghost]"); g.Truthy() {
		// It goes with its ancestor.
		id := g.Get("dataset").Get("nsgoGhost").String()
		s.ghosts[id] = append(s.ghosts[id], v)
		return true
	}
	if tr == nil {
		return false
	}
	s.ghostID++
	id := strconv.Itoa(s.ghostID)
	if s.ghosts == nil {
		s.ghosts = map[string][]*view{}
	}
	s.ghosts[id] = []*view{v}
	el := v.el
	el.Get("dataset").Set("nsgoGhost", id)
	el.Set("nsgoID", js.Undefined())
	setStyle(el, map[string]string{"pointer-events": "none"})
	to := map[string]any{"opacity": 0}
	if tr.Property == driver.LayoutScale {
		to = map[string]any{"scale": "0"}
	}
	t := timing(tr)
	t["fill"] = "forwards"
	anim := el.Call("animate", []any{map[string]any{}, to}, t)
	var done js.Func
	done = js.FuncOf(func(js.Value, []js.Value) any {
		el.Call("remove")
		for _, v := range s.ghosts[id] {
			s.freeClasses(v)
		}
		delete(s.ghosts, id)
		done.Release()
		return nil
	})
	anim.Set("onfinish", done)
	return true
}

// Native components fill their view with a DOM element the app makes.

func (s *surface) configureNative(v *view, c *driver.NativeConfig) {
	if c.Bind {
		s.animator.BindNative(v.id, c.Bindings)
	}
	if v.component == nil && !v.componentTried {
		v.componentTried = true
		factory := s.components[c.Component]
		if factory == nil {
			if !s.unknown[c.Component] {
				s.unknown[c.Component] = true
				logging.Warnf("nsgo: no native component %q is registered", c.Component)
			}
			return
		}
		e := s.engine
		id := v.id
		ctx := driver.NewNativeContext(
			func(name string, data any) {
				e.Dispatch(driver.Event{Kind: driver.EventNative, ID: id, Text: name, Data: data})
			},
			func(size driver.Size) { e.Dispatch(driver.Event{Kind: driver.EventNativeSize, ID: id, Size: size}) },
		)
		s.setNativeFocusBeside(ctx, id)
		v.component = factory(ctx)
		if v.component == nil {
			return
		}
		if el, ok := v.component.View().(js.Value); ok && el.Truthy() {
			setStyle(el, map[string]string{"position": "absolute", "left": "0", "top": "0", "width": "100%",
				"height": "100%", "box-sizing": "border-box", "margin": "0"})
			v.el.Call("appendChild", el)
		}
	}
	if v.component == nil {
		return
	}
	for name, value := range c.Props {
		v.component.SetProp(name, value)
	}
}

// File drops: files dragged from the desktop onto a view that listens. Browsers hide files' paths, so each file arrives as a blob: URL with the file's name as its fragment, which core.FileFromURL opens.

func (s *surface) listenFiles(ls *listeners) {
	over := func(e js.Value) {
		if !s.carriesFiles(e) {
			return
		}
		v := s.dropView(e.Get("target"))
		s.enterDrag(v)
		if v != nil {
			e.Call("preventDefault")
			e.Get("dataTransfer").Set("dropEffect", "copy")
		} else {
			e.Get("dataTransfer").Set("dropEffect", "none")
		}
	}
	ls.on(s.host, "dragenter", over)
	ls.on(s.host, "dragover", over)
	ls.on(s.host, "dragleave", func(e js.Value) {
		// Leaving for a child is entering it; only leaving the host ends.
		if rel := e.Get("relatedTarget"); !rel.Truthy() || !s.host.Call("contains", rel).Bool() {
			s.enterDrag(nil)
		}
	})
	ls.on(s.host, "drop", func(e js.Value) {
		v := s.dropView(e.Get("target"))
		s.drag = nil
		if v == nil || !s.carriesFiles(e) {
			return
		}
		e.Call("preventDefault")
		files := e.Get("dataTransfer").Get("files")
		var uris []string
		if s.fileDrag != nil {
			uris = append(uris, s.fileDrag.blobs...)
		}
		for i := range files.Length() {
			uris = append(uris, droppedURL(files.Index(i)))
		}
		if len(uris) > 0 {
			s.send(v, driver.Event{Kind: driver.EventFileDrop, URIs: uris})
		}
	})
}

// Only the source surface can receive the value. DataTransfer holds a marker for browsers that require an item and the core draws the preview.
func (s *surface) listenViewDrags(ls *listeners) {
	var source *view
	report := func(e js.Value, phase driver.GesturePhase) {
		at := s.hostPagePoint(e.Get("clientX").Float(), e.Get("clientY").Float())
		s.send(source, driver.Event{Kind: driver.EventViewDrag, Point: at, Phase: phase})
	}
	ls.on(s.host, "dragstart", func(e js.Value) {
		for el := e.Get("target"); el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
			v := s.viewOf(el)
			if v == nil || v.disabled {
				continue
			}
			value, files := v.events.Has(driver.EventViewDrag), v.dragsFiles()
			if !value && !files {
				continue
			}
			dt := e.Get("dataTransfer")
			if !dt.Truthy() {
				return
			}
			dt.Call("clearData")
			if files {
				s.beginFileDrag(v, dt)
				dt.Set("effectAllowed", "copy")
			}
			if !value {
				return
			}
			dt.Call("setData", "application/x-nsgo-view", "1")
			dt.Set("effectAllowed", map[bool]string{false: "move", true: "copyMove"}[files])
			blank := s.doc.Call("createElement", "canvas")
			blank.Set("width", 1)
			blank.Set("height", 1)
			dt.Call("setDragImage", blank, 0, 0)
			source = v
			report(e, driver.GestureBegan)
			return
		}
		// A disabled view's element stays draggable.
		if v := s.viewOf(e.Get("target")); v != nil && v.draggable() || s.followsDrag(e.Get("target")) {
			e.Call("preventDefault")
		}
	})
	ls.on(s.host, "dragover", func(e js.Value) {
		if source == nil {
			return
		}
		e.Call("preventDefault")
		e.Get("dataTransfer").Set("dropEffect", "move")
		report(e, driver.GestureChanged)
	})
	ls.on(s.host, "dragleave", func(e js.Value) {
		if source == nil {
			return
		}
		if rel := e.Get("relatedTarget"); !rel.Truthy() || !s.host.Call("contains", rel).Bool() {
			s.send(source, driver.Event{Kind: driver.EventViewDrag, Phase: driver.GestureChanged, Index: driver.ViewDragExit})
		}
	})
	ls.on(s.host, "drop", func(e js.Value) {
		if source == nil {
			return
		}
		e.Call("preventDefault")
		report(e, driver.GestureEnded)
		source = nil
	})
	ls.on(s.host, "dragend", func(e js.Value) {
		if s.fileDrag != nil {
			s.endFileDrag(e.Get("dataTransfer").Get("dropEffect").String())
		}
		if source != nil {
			report(e, driver.GestureCancelled)
			source = nil
		}
	})
}

func hasFiles(e js.Value) bool {
	dt := e.Get("dataTransfer")
	if !dt.Truthy() {
		return false
	}
	types := dt.Get("types")
	for i := range types.Length() {
		if types.Index(i).String() == "Files" {
			return true
		}
	}
	return false
}

// dropView returns the innermost view holding el that takes files.
func (s *surface) dropView(el js.Value) *view {
	for ; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		v := s.viewOf(el)
		if v == nil {
			continue
		}
		if v.events.Has(driver.EventFileDrop) {
			if v.disabled {
				return nil
			}
			return v
		}
		if v.kind == driver.KindModal {
			return nil
		}
	}
	return nil
}

func (s *surface) enterDrag(v *view) {
	if s.drag == v {
		return
	}
	if old := s.drag; old != nil {
		s.send(old, driver.Event{Kind: driver.EventFileDragLeave})
	}
	s.drag = v
	if v != nil {
		s.send(v, driver.Event{Kind: driver.EventFileDragEnter})
	}
}
