//go:build darwin && !ios

package macos

import (
	"math"
	"slices"
	"structs"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// Anchored overlays shown past the edges of their window
// (driver.ViewProps.BeyondWindow), each in a borderless panel of its own,
// a child window of the window it belongs to, as the system's menus show
// over the screen.
//
// Each surface gives its root view the visible area of its window's screen
// (EventOverlayArea), where the core places those overlays, in the root
// view's coordinates. The overlay's NSView moves into its panel's host,
// whose bounds start at the panel's place in the root view's coordinates,
// so the overlay keeps the core's frame, and its logical parent (view.up)
// stays the root view. Core Animation draws it there with its own shadows
// on a clear, shadowless panel, which a child window moves with its parent.
//
// Every point of the backend's input is in its surface's window
// (eventLocation turns one of a panel into it), and fromWindow takes it
// into a view in either. AppKit gives no first responder to a view of
// another window, so a view of the overlay that takes the keyboard focus
// is its panel's first responder and makes the panel key (sharing its
// owner's key appearance via _sharesParentKeyState), so AppKit and
// VoiceOver report its focused element and focus changes natively; when
// the panel is not key (such as in a background test), the surface hands
// that view the keys it has (focusWindow). A panel lets the pointer
// through where it shows only the overlay's shadow, and a press
// elsewhere than the window's root view or its panels (another window,
// another app) is a press outside each overlay of the surface.

// panelMotionRoom is room around an overlay's frame for what its children
// draw past it in motion, beyond its own shadows.
const panelMotionRoom = 12

var (
	classOverlayPanel, classOverlayHost objc.Class
	// overlayPanels are the open overlayPanels of every surface, oldest first.
	overlayPanels []*overlayPanel
	// A waiting overlay needs other apps' presses before it has a panel.
	waitingOutside     = map[*surface]bool{}
	overlayMonitors    []objc.ID
	overlayMonitorMask uint64
)

// overlayPanel is an overlay shown in a panel of its own.
type overlayPanel struct {
	s *surface
	v *view
	// owner is the window the panel is a child window of.
	owner, panel, host objc.ID
	// focused says the panel's first responder has the surface's keyboard
	// focus.
	focused bool
	// ordering suppresses AppKit's automatic initial key-view selection while
	// the panel is being attached or ordered on screen.
	ordering bool
	// detached says the panel shows over every app's windows while its own
	// app is inactive (detach), rather than as owner's child window.
	detached bool
	// axHidden mirrors whether panel is hidden from assistive technology.
	axHidden bool
	// menuPress is the surface's menuPress as the panel opened.
	menuPress uint
}

// accessHidden reports whether p's overlay is hidden from assistive technology,
// as a tooltip's is: its panel stays out of the accessibility tree and does not
// post AXWindowCreated as an empty AXSystemDialog window.
func (p *overlayPanel) accessHidden() bool {
	return p != nil && p.v != nil && (p.v.viewProps().ElementsHidden || p.v.axCovered)
}

// syncAccessibility keeps p's panel hidden from assistive technology while its
// overlay is hidden. Calling it before attach/detach suppresses AXWindowCreated
// and keeps isAccessibilityElement false through close's orderOut:.
func (p *overlayPanel) syncAccessibility() {
	if p.panel == 0 {
		return
	}
	hidden := p.accessHidden()
	if hidden == p.axHidden {
		return
	}
	p.axHidden = hidden
	apple.Msg(p.panel, selSetAccessibilityElement, boolArg(!hidden))
}

// registerOverlayPanels registers the panel's and its host's classes.
func registerOverlayPanels() {
	if classOverlayPanel != 0 {
		return
	}
	yes := func(objc.ID, objc.SEL) bool { return true }
	panelSuper := apple.Class("NSPanel")
	classOverlayPanel = register("NsgoOverlayPanel", panelSuper, nil, []objc.MethodDef{
		{Cmd: sel("canBecomeKeyWindow"), Fn: yes},
		{Cmd: sel("canBecomeMainWindow"), Fn: func(objc.ID, objc.SEL) bool { return false }},
		// Keep the owner window's key appearance (colored title-bar buttons)
		// while this child panel is key, matching AppKit's own _NSPopoverWindow.
		// AppKit queries this private method; NSGo only overrides it and never
		// sends it.
		{Cmd: sel("_sharesParentKeyState"), Fn: yes},
		// Ordering a panel whose firstResponder is still itself makes AppKit
		// walk the key view loop and focus the first focusable child. Suppress
		// that implicit focus so only explicit focus requests, AutoFocus,
		// clicks or keyboard traversal move focus into the panel.
		{Cmd: sel("orderWindow:relativeTo:"), Fn: func(self objc.ID, cmd objc.SEL, place int, other int) {
			if p := overlayPanelOfWindow(self); p != nil && place != 0 {
				prev := p.ordering
				p.ordering = true
				defer func() { p.ordering = prev }()
			}
			apple.Super(self, cmd, place, other)
		}},
		{Cmd: sel("makeFirstResponder:"), Fn: func(self objc.ID, cmd objc.SEL, responder objc.ID) bool {
			if p := overlayPanelOfWindow(self); p != nil && p.ordering && responder != 0 && responder != self {
				return false
			}
			return apple.SendSuper[bool](self, cmd, responder)
		}},
		{Cmd: sel("isAccessibilityElement"), Fn: func(self objc.ID, cmd objc.SEL) bool {
			return accessOnMain(func() bool {
				if overlayPanelOfWindow(self).accessHidden() {
					return false
				}
				return apple.SendSuper[bool](self, cmd)
			})
		}},
		{Cmd: sel("accessibilityIsIgnored"), Fn: func(self objc.ID, cmd objc.SEL) bool {
			return accessOnMain(func() bool {
				if overlayPanelOfWindow(self).accessHidden() {
					return true
				}
				return !apple.SendSuper[bool](self, sel("isAccessibilityElement"))
			})
		}},
		{Cmd: selAccessibilityChildren, Fn: func(self objc.ID, cmd objc.SEL) objc.ID {
			return accessOnMainID(func() objc.ID {
				if overlayPanelOfWindow(self).accessHidden() {
					return nsArray(nil)
				}
				return apple.SendSuper[objc.ID](self, cmd)
			})
		}},
		{Cmd: selAccessibilityChildrenInNavigationOrder, Fn: func(self objc.ID, cmd objc.SEL) objc.ID {
			return accessOnMainID(func() objc.ID {
				if overlayPanelOfWindow(self).accessHidden() {
					return nsArray(nil)
				}
				return windowNavigationChildren(self, cmd)
			})
		}},
		{Cmd: selAccessibilityAttributeValue, Fn: func(self objc.ID, cmd objc.SEL, name objc.ID) objc.ID {
			return accessOnMainID(func() objc.ID {
				if overlayPanelOfWindow(self).accessHidden() {
					switch apple.GoString(name) {
					case axAttrChildren, axAttrChildrenInNavigationOrder:
						return nsArray(nil)
					}
				}
				return apple.SendSuper[objc.ID](self, cmd, name)
			})
		}},
		{Cmd: sel("accessibilityHitTest:"), Fn: func(self objc.ID, cmd objc.SEL, pt apple.CGPoint) objc.ID {
			return accessOnMainID(func() objc.ID {
				if overlayPanelOfWindow(self).accessHidden() {
					return 0
				}
				return apple.SendSuperPoint(self, cmd, pt)
			})
		}},
		{Cmd: sel("forwardInvocation:"), Fn: unconstrainedFrameForward},
	})
	installUnconstrainedFrame(classOverlayPanel, panelSuper)
	classOverlayHost = register("NsgoOverlayHost", apple.Class("NSView"), nil, []objc.MethodDef{
		{Cmd: sel("isFlipped"), Fn: yes},
		{Cmd: sel("hitTest:"), Fn: overlayHostHitTest},
		{Cmd: sel("acceptsFirstMouse:"), Fn: func(objc.ID, objc.SEL, objc.ID) bool { return true }},
		{Cmd: sel("mouseDownCanMoveWindow"), Fn: func(objc.ID, objc.SEL) bool { return false }},
	})
}

// syncOverlayPanels runs after each batch and as the window moves or changes
// screen: the root view gets the visible area of its window's screen, the
// overlays marked past the window get a panel, those no longer marked lose
// theirs, and each panel goes over its overlay.
func (s *surface) syncOverlayPanels() {
	if s.closed {
		return
	}
	s.overlayDirty = false
	root := s.rootView()
	s.tellOverlayArea(root)
	if s.beyondCount == 0 && len(overlayPanels) == 0 && !waitingOutside[s] {
		return
	}
	for _, p := range slices.Clone(overlayPanels) {
		if p.s == s && !p.keeps(root) {
			p.close()
		}
	}
	delete(waitingOutside, s)
	if root != nil && s.window != 0 && s.beyondCount > 0 {
		subs := root.childHost().Send(selSubviews)
		for i := range apple.Msg(subs, selCount) {
			v := views[subs.Send(selObjectAtIndex, i)]
			if v != nil && v.surface == s && v.up == root && showsBeyond(v) && overlayPanelOf(v) == nil {
				s.openOverlayPanel(root, v)
			}
		}
	}
	for _, p := range overlayPanels {
		if p.s == s {
			p.place()
			if p.detached && s.canOrderOverlay() {
				p.attach()
			}
		}
	}
	followOverlayPanels()
}

// rootView is the surface's root view, nil before its first batch.
func (s *surface) rootView() *view {
	if int(s.root) < len(s.views) && s.root != 0 {
		return s.views[s.root]
	}
	return nil
}

// showsBeyond reports whether the core placed v for a panel of its own.
func showsBeyond(v *view) bool { return v.viewProps().BeyondWindow && !v.viewStyle().Hidden }

// keeps reports whether p still shows its overlay.
func (p *overlayPanel) keeps(root *view) bool {
	v := p.v
	return root != nil && views[v.native] == v && v.up == root && p.s.window == p.owner &&
		v.native.Send(selSuperview) == p.host && showsBeyond(v) && (!p.detached || p.s.onScreen())
}

type nsEdgeInsets struct {
	_                        structs.HostLayout
	Top, Left, Bottom, Right float64
}

// tellOverlayArea gives the root view the part of its window's screen that
// nothing of the system's covers at the window's level (overlayAreaRect), in
// its coordinates, or none while it has no screen.
func (s *surface) tellOverlayArea(root *view) {
	var area driver.Bounds
	ok := false
	if root != nil && s.window != 0 && s.kind != driver.SurfaceTrayIcon && !s.closed {
		if screen := s.window.Send(sel("screen")); screen != 0 {
			frame := objc.Send[apple.CGRect](screen, sel("frame"))
			visible := objc.Send[apple.CGRect](screen, sel("visibleFrame"))
			var safe edgeInsetsBox
			if objc.Send[bool](screen, sel("respondsToSelector:"), sel("safeAreaInsets")) {
				ins := objc.Send[nsEdgeInsets](screen, sel("safeAreaInsets"))
				safe = edgeInsetsBox{Top: ins.Top, Left: ins.Left, Bottom: ins.Bottom, Right: ins.Right}
			}
			level := objc.Send[int](s.window, sel("level"))
			oa := overlayAreaRect(
				rectBox{X: frame.Origin.X, Y: frame.Origin.Y, W: frame.Size.Width, H: frame.Size.Height},
				rectBox{X: visible.Origin.X, Y: visible.Origin.Y, W: visible.Size.Width, H: visible.Size.Height},
				safe,
				level,
			)
			screenRect := apple.Rect(oa.X, oa.Y, oa.W, oa.H)
			in := objc.Send[apple.CGRect](s.window, sel("convertRectFromScreen:"), screenRect)
			r := objc.Send[apple.CGRect](root.native, sel("convertRect:fromView:"), in, objc.ID(0))
			area, ok = cgBounds(r), true
		}
	}
	if ok == s.overlayAreaSent && area == s.overlayArea || s.engine == nil {
		return
	}
	s.overlayArea, s.overlayAreaSent = area, ok
	ev := driver.Event{Kind: driver.EventOverlayArea}
	if ok {
		ev.Index, ev.Point, ev.Size = driver.OverlayArea, area.Origin, area.Size
	}
	s.engine.Dispatch(ev)
}

// cgBounds is r as driver's.
func cgBounds(r apple.CGRect) driver.Bounds {
	return driver.Bounds{Origin: driver.Point{X: driver.Points(r.Origin.X), Y: driver.Points(r.Origin.Y)},
		Size: driver.Size{Width: driver.Points(r.Size.Width), Height: driver.Points(r.Size.Height)}}
}

// Ordering a child panel can raise its parent too. Check AppKit at the
// point of ordering: a batch queued while active may arrive before the
// resign notification updates s.env.
func (s *surface) canOrderOverlay() bool {
	return !s.tracksAppActivation() || s.env.Lifecycle == driver.LifecycleActive && objc.Send[bool](nsApp(), sel("isActive"))
}

// askedForMenu notes a secondary click that asks for a context menu. It
// leaves an inactive app inactive, as AppKit's own menus do, so the menu
// opens in a detached panel instead of waiting for activation.
func (s *surface) askedForMenu() {
	if s.canOrderOverlay() {
		return
	}
	s.menuPresses++
	s.menuPress = s.menuPresses
}

// onScreen reports whether the window shows on the space in front. A
// detached panel does not follow its window off screen by itself.
func (s *surface) onScreen() bool {
	return s.window != 0 && objc.Send[bool](s.window, sel("isVisible")) && objc.Send[bool](s.window, sel("isOnActiveSpace"))
}

// attach makes p's panel a child window of its owner, which stays above it
// and moves with it.
func (p *overlayPanel) attach() {
	const above = 1
	prev := p.ordering
	p.ordering = true
	if p.detached {
		p.detached = false
		p.panel.Send(sel("setLevel:"), objc.Send[int](p.owner, sel("level")))
	}
	// AppKit shows the child above its owner. Ordering it to the front
	// as well would raise the owner over other windows on hover.
	p.owner.Send(sel("addChildWindow:ordered:"), p.panel, above)
	p.ordering = prev
}

// detach shows p's panel at the level of the system's menus, over the
// active app's windows too. It is no child window yet, since ordering one
// would raise its owner.
func (p *overlayPanel) detach() {
	const popUpMenuLevel = 101
	prev := p.ordering
	p.ordering, p.detached = true, true
	p.panel.Send(sel("setLevel:"), max(popUpMenuLevel, objc.Send[int](p.owner, sel("level"))))
	p.panel.Send(sel("orderFrontRegardless"))
	p.ordering = prev
}

// openOverlayPanel moves overlay v of root into a panel of its own.
func (s *surface) openOverlayPanel(root, v *view) {
	active := s.canOrderOverlay()
	if !active && (s.menuPress == 0 || !s.onScreen()) {
		if v.events.Has(driver.EventPressOutside) {
			waitingOutside[s] = true
		}
		return
	}
	registerOverlayPanels()
	const borderless, nonactivating, buffered = 0, 1 << 7, 2
	panel := objc.ID(classOverlayPanel).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(0, 0, 1, 1), uint(borderless|nonactivating), uint(buffered), false)
	panel.Send(sel("setReleasedWhenClosed:"), false)
	panel.Send(sel("setOpaque:"), false)
	panel.Send(sel("setBackgroundColor:"), objc.ID(apple.Class("NSColor")).Send(sel("clearColor")))
	// The overlay draws its own shadow, as on every other platform; the
	// window's would outline the whole clear panel.
	panel.Send(sel("setHasShadow:"), false)
	panel.Send(sel("setHidesOnDeactivate:"), false)
	panel.Send(sel("setBecomesKeyOnlyIfNeeded:"), true)
	panel.Send(sel("setAcceptsMouseMovedEvents:"), true)
	const transient, ignoresCycle, fullScreenAuxiliary = 1 << 3, 1 << 6, 1 << 8
	panel.Send(sel("setCollectionBehavior:"), uint(transient|ignoresCycle|fullScreenAuxiliary))
	if s.embedded {
		panel.Send(selSetAppearance, s.native.Send(sel("appearance")))
	}
	host := objc.ID(classOverlayHost).Send(selAlloc).Send(sel("initWithFrame:"), apple.Rect(0, 0, 1, 1))
	panel.Send(sel("setContentView:"), host)
	host.Send(selRelease)
	p := &overlayPanel{s: s, v: v, owner: s.window, panel: panel, host: host, menuPress: s.menuPress}
	// A view of the overlay that has the focus already, focused as it
	// opened, keeps it in the panel (along with its selection for inputs).
	focused := s.firstResponder()
	if objc.Send[bool](focused, sel("isKindOfClass:"), apple.Class("NSTextView")) &&
		objc.Send[bool](focused, sel("isFieldEditor")) {
		focused = focused.Send(sel("delegate"))
	}
	if !isViewIn(focused, v.native) {
		focused = 0
	}
	var savedSel driver.TextRange
	hasSavedSel := false
	if fv := views[focused]; fv != nil && fv.input != nil {
		savedSel, hasSavedSel = fv.input.selection()
	}
	overlayPanels = append(overlayPanels, p)
	p.syncAccessibility()
	p.place()
	v.reblendSubtree()
	if active {
		p.attach()
	} else {
		p.detach()
	}
	if focused != 0 {
		prev := s.focusRequest
		s.focusRequest = true
		s.makeFirstResponder(focused)
		s.focusRequest = prev
		if fv := views[focused]; fv != nil && fv.input != nil && !fv.input.multiline {
			if e := fv.input.editor(); e != 0 {
				prevApplying := fv.input.applying
				fv.input.applying = true
				if hasSavedSel {
					fv.input.selectRange(savedSel)
					fv.input.fs.SetSelection(savedSel)
				} else if fv.input.pendingSelection == nil {
					caretToEnd(e)
					n := int(objc.Send[uint](e.Send(selString), selLength))
					fv.input.fs.SetSelection(driver.TextRange{Start: n, End: n})
				}
				fv.input.applying = prevApplying
			}
		}
	}
}

// isViewIn reports whether responder n is a view in view in.
func isViewIn(n, in objc.ID) bool {
	return n != 0 && objc.Send[bool](n, sel("isKindOfClass:"), apple.Class("NSView")) &&
		objc.Send[bool](n, sel("isDescendantOf:"), in)
}

// close puts p's overlay back in its root view while it stays there, and
// takes its panel away.
func (p *overlayPanel) close() {
	panel := p.panel
	if panel == 0 {
		return
	}
	p.syncAccessibility()
	p.panel = 0
	s := p.s
	focused := p.focused
	p.focused = false
	// Detach from overlayPanels before AppKit calls (makeKeyWindow, orderOut:)
	// that synchronously post window notifications and re-enter syncOverlayPanels.
	overlayPanels = slices.DeleteFunc(overlayPanels, func(q *overlayPanel) bool { return q == p })
	// The menu's last panel ends what its click allowed, unless another
	// click has asked for a menu since.
	if p.menuPress == s.menuPress && !slices.ContainsFunc(overlayPanels, func(q *overlayPanel) bool { return q.s == s }) {
		s.menuPress = 0
	}
	prevSuppress := s.suppressImplicitFocus
	s.suppressImplicitFocus = true
	defer func() { s.suppressImplicitFocus = prevSuppress }()
	isKey := objc.Send[bool](panel, sel("isKeyWindow"))
	if focused || isKey {
		// The keyboard focus in it goes back to the window.
		panel.Send(selMakeFirstResponer, objc.ID(0))
		if isKey && !s.closed && s.window == p.owner && s.window != 0 && s.canOrderOverlay() {
			s.window.Send(sel("makeKeyWindow"))
		}
	}
	if p.v != nil && views[p.v.native] == p.v && p.v.native.Send(selSuperview) == p.host {
		apple.Msg(p.v.native, selRemoveFromSuperview)
		if !s.closed {
			if root := s.rootView(); root != nil && p.v.up == root {
				apple.Msg(root.childHost(), selAddSubview, uintptr(p.v.native))
				p.v.reblendSubtree()
			}
		}
	}
	if p.owner != 0 && !p.detached {
		p.owner.Send(sel("removeChildWindow:"), panel)
	}
	s.notePanelClosed(objc.Send[int](panel, sel("windowNumber")))
	panel.Send(sel("orderOut:"), objc.ID(0))
	panel.Send(selRelease)
	followOverlayPanels()
}

// closedPanel is the window number of an overlay's panel and when it closed.
type closedPanel struct {
	number int
	at     time.Duration
}

// notePanelClosed keeps number while the WindowServer's hit test may still find
// the panel, which it does for some milliseconds after orderOut:.
func (s *surface) notePanelClosed(number int) {
	now := mediaTime()
	s.closedPanels = append(slices.DeleteFunc(s.closedPanels, func(c closedPanel) bool {
		return now-c.at > panelHitGrace
	}), closedPanel{number, now})
}

// place moves p's panel over its overlay's frame and what it draws around
// it, the overlay's view into it.
func (p *overlayPanel) place() {
	root := p.s.rootView()
	if root == nil {
		return
	}
	f := p.v.nativeFrame()
	mx, my := overlayMargin(p.v)
	area := apple.Rect(float64(f.Origin.X)-mx, float64(f.Origin.Y)-my, float64(f.Size.Width)+2*mx, float64(f.Size.Height)+2*my)
	in := objc.Send[apple.CGRect](root.native, sel("convertRect:toView:"), area, objc.ID(0))
	on := objc.Send[apple.CGRect](p.owner, sel("convertRectToScreen:"), in)
	if objc.Send[apple.CGRect](p.panel, selFrame) != on {
		p.panel.Send(sel("setFrame:display:"), on, true)
	}
	// Read back the actual screen frame (AppKit may round fractional origins)
	// so the host's bounds stay aligned with the owner window's coordinates.
	actual := objc.Send[apple.CGRect](p.panel, selFrame)
	actualIn := objc.Send[apple.CGRect](p.owner, sel("convertRectFromScreen:"), actual)
	actualArea := objc.Send[apple.CGRect](root.native, sel("convertRect:fromView:"), actualIn, objc.ID(0))
	// The host's coordinates are the root view's over the panel: the
	// overlay keeps its frame.
	p.host.Send(sel("setFrame:"), apple.Rect(0, 0, actual.Size.Width, actual.Size.Height))
	p.host.Send(sel("setBoundsOrigin:"), actualArea.Origin)
	if p.v.native.Send(selSuperview) != p.host {
		apple.Msg(p.host, selAddSubview, uintptr(p.v.native))
	}
}

// overlayMargin is the room around overlay v's frame its panel has on each
// axis: what it and its views draw past that frame, their shadows and
// outlines, and room for motion.
func overlayMargin(v *view) (float64, float64) {
	f := v.nativeFrame()
	l, t, r, b := drawnBox(v)
	x := max(-l, r-float64(f.Size.Width), 0)
	y := max(-t, b-float64(f.Size.Height), 0)
	return math.Ceil(x + panelMotionRoom), math.Ceil(y + panelMotionRoom)
}

// drawnBox is what v and its shown views draw, in v's coordinates: their
// frames, out by their shadows and outlines.
func drawnBox(v *view) (l, t, r, b float64) {
	f := v.nativeFrame()
	w, h := float64(f.Size.Width), float64(f.Size.Height)
	r, b = w, h
	grow := func(x0, y0, x1, y1 float64) {
		l, t, r, b = min(l, x0), min(t, y0), max(r, x1), max(b, y1)
	}
	st := v.viewStyle()
	if st.Outline.Visible() {
		o := max(float64(st.Outline.Offset+st.Outline.Width), 0)
		grow(-o, -o, w+o, h+o)
	}
	if st.ShadowColor&0xff != 0 {
		reach := 1.5 * float64(st.ShadowRadius)
		dx, dy := float64(st.ShadowOffset.X), float64(st.ShadowOffset.Y)
		grow(dx-reach, dy-reach, w+dx+reach, h+dy+reach)
	}
	if e := st.Effects; e != nil {
		for _, s := range e.Shadows {
			if s.Inset || s.Color&0xff == 0 {
				continue
			}
			reach := float64(s.Spread) + 1.5*max(float64(s.Blur), 0)
			dx, dy := float64(s.Offset.X), float64(s.Offset.Y)
			grow(dx-reach, dy-reach, w+dx+reach, h+dy+reach)
		}
	}
	if st.Clip {
		return
	}
	subs := v.childHost().Send(selSubviews)
	for i := range apple.Msg(subs, selCount) {
		c := views[subs.Send(selObjectAtIndex, i)]
		if c == nil || c.viewStyle().Hidden || c.native.Send(selSuperview) != v.childHost() {
			continue
		}
		cf := c.nativeFrame()
		x, y := float64(cf.Origin.X), float64(cf.Origin.Y)
		cl, ct, cr, cb := drawnBox(c)
		grow(x+cl, y+ct, x+cr, y+cb)
	}
	return
}

// overlayPanelOf returns the popup showing overlay v, nil when it shows in its
// window.
func overlayPanelOf(v *view) *overlayPanel {
	for _, p := range overlayPanels {
		if p.v == v {
			return p
		}
	}
	return nil
}

// overlayPanelOfWindow returns the popup whose panel is window w, nil for none.
func overlayPanelOfWindow(w objc.ID) *overlayPanel {
	if w == 0 {
		return nil
	}
	for _, p := range overlayPanels {
		if p.panel == w {
			return p
		}
	}
	return nil
}

// owns reports whether window w is the surface's or one of its overlayPanels'.
func (s *surface) owns(w objc.ID) bool {
	if w != 0 && w == s.window {
		return true
	}
	p := overlayPanelOfWindow(w)
	return p != nil && p.s == s
}

// eventLocation is event's location in its surface's window, where every
// point of the backend's input is: one in an overlay's panel is taken
// into the window the panel belongs to.
func eventLocation(event objc.ID) apple.CGPoint {
	loc := objc.Send[apple.CGPoint](event, selLocationInWindow)
	if len(overlayPanels) == 0 {
		return loc
	}
	w := event.Send(selWindow)
	if p := overlayPanelOfWindow(w); p != nil && p.owner != 0 {
		return windowToWindow(w, p.owner, loc)
	}
	return loc
}

// windowToWindow takes point at of window from into window to.
func windowToWindow(from, to objc.ID, at apple.CGPoint) apple.CGPoint {
	screen := objc.Send[apple.CGPoint](from, sel("convertPointToScreen:"), at)
	return objc.Send[apple.CGPoint](to, sel("convertPointFromScreen:"), screen)
}

// fromWindow takes loc, a point of the window view n's surface is in, into
// n's coordinates, n in that window or in an overlay's panel of it.
func fromWindow(n objc.ID, loc apple.CGPoint) apple.CGPoint {
	if len(overlayPanels) != 0 {
		w := n.Send(selWindow)
		if p := overlayPanelOfWindow(w); p != nil && p.owner != 0 {
			loc = windowToWindow(p.owner, w, loc)
		}
	}
	return objc.Send[apple.CGPoint](n, selConvertPoint, loc, objc.ID(0))
}

// toWindow is fromWindow's inverse.
func toWindow(n objc.ID, at apple.CGPoint) apple.CGPoint {
	loc := objc.Send[apple.CGPoint](n, sel("convertPoint:toView:"), at, objc.ID(0))
	if len(overlayPanels) != 0 {
		w := n.Send(selWindow)
		if p := overlayPanelOfWindow(w); p != nil && p.owner != 0 {
			loc = windowToWindow(w, p.owner, loc)
		}
	}
	return loc
}

// adopted reports whether v's view is in a popup's panel, where it is the
// top of what shows.
func adopted(v *view) bool {
	if len(overlayPanels) == 0 {
		return false
	}
	for _, p := range overlayPanels {
		if p.v == v {
			return true
		}
	}
	return false
}

// overlayPanelAt returns the surface's newest popup taking the pointer at loc, a
// point of its window, over its overlay's frame.
func (s *surface) overlayPanelAt(loc apple.CGPoint) *overlayPanel {
	for _, p := range slices.Backward(overlayPanels) {
		if p.s == s && p.takesPointer(loc) {
			return p
		}
	}
	return nil
}

// takesPointer reports whether p's panel takes the pointer at loc, a point
// of its window: over its overlay's frame, not its shadow, unless the
// overlay lets the pointer through there, as a tooltip does.
func (p *overlayPanel) takesPointer(loc apple.CGPoint) bool {
	at := fromWindow(p.host, loc)
	f := p.v.nativeFrame()
	over := driver.Points(at.X) >= f.Origin.X && driver.Points(at.Y) >= f.Origin.Y &&
		driver.Points(at.X) < f.Origin.X+f.Size.Width && driver.Points(at.Y) < f.Origin.Y+f.Size.Height
	switch {
	case !over || p.v.viewProps().PointerEvents == driver.PointerEventsNone:
		return false
	case p.v.viewProps().PointerEvents == driver.PointerEventsBoxNone:
		return hitView(p.v, p.v.native, at, false) != 0
	}
	return true
}

// focusWindow is the window whose first responder has the surface's
// keyboard focus: a popup's panel holding it, else the surface's window.
func (s *surface) focusWindow() objc.ID {
	if len(overlayPanels) == 0 {
		return s.window
	}
	// A text field clicked in a panel made it key itself.
	for _, p := range overlayPanels {
		if p.s == s && !p.focused && objc.Send[bool](p.panel, sel("isKeyWindow")) {
			for _, q := range overlayPanels {
				if q.s == s {
					q.focused = q == p
				}
			}
		}
	}
	// A view of the window took the focus itself, as a click focuses one.
	if s.window != 0 && objc.Send[bool](s.window, sel("isKeyWindow")) {
		if first := s.window.Send(sel("firstResponder")); first != 0 && first != s.window {
			for _, p := range overlayPanels {
				if p.s == s {
					p.focused = false
				}
			}
			return s.window
		}
	}
	for _, p := range overlayPanels {
		if p.s == s && p.focused {
			return p.panel
		}
	}
	return s.window
}

// firstResponder is the first responder of the surface's focus window.
func (s *surface) firstResponder() objc.ID {
	w := s.focusWindow()
	if w == 0 {
		return 0
	}
	return w.Send(sel("firstResponder"))
}

// holds reports whether responder n is a view of the surface: in its view,
// or in a panel of its overlayPanels.
func (s *surface) holds(n objc.ID) bool {
	if n == 0 || !objc.Send[bool](n, sel("isKindOfClass:"), apple.Class("NSView")) {
		return false
	}
	if objc.Send[bool](n, sel("isDescendantOf:"), s.native) {
		return true
	}
	for _, p := range overlayPanels {
		if p.s == s && objc.Send[bool](n, sel("isDescendantOf:"), p.host) {
			return true
		}
	}
	return false
}

// makeFirstResponder gives the keyboard focus to responder n, a view in
// the surface's window or in a panel of its overlayPanels, else 0 for none: the
// window the focus leaves gives its first responder up first, so the view
// that had it hears its blur, and a panel holding focus becomes key while
// sharing its owner's key appearance so AppKit and assistive technology
// follow its focused element.
func (s *surface) makeFirstResponder(n objc.ID) bool {
	if len(overlayPanels) == 0 || s.window == 0 {
		return s.window != 0 && objc.Send[bool](s.window, selMakeFirstResponer, n)
	}
	into := s.focusWindow()
	if n != 0 && objc.Send[bool](n, sel("isKindOfClass:"), apple.Class("NSView")) {
		into = n.Send(selWindow)
	}
	if !s.owns(into) {
		return objc.Send[bool](s.window, selMakeFirstResponer, n)
	}
	from := s.focusWindow()
	if from != into {
		from.Send(selMakeFirstResponer, objc.ID(0))
	}
	ok := objc.Send[bool](into, selMakeFirstResponer, n)
	first := into.Send(selFirstResponder)
	panelFocused := into != s.window && first != 0 && first != into
	for _, p := range overlayPanels {
		if p.s == s {
			p.focused = panelFocused && p.panel == into
		}
	}
	key := objc.Send[bool](s.window, sel("isKeyWindow")) || overlayPanelKey(s)
	switch {
	case !key || !s.canOrderOverlay():
	case panelFocused:
		if !objc.Send[bool](into, sel("isKeyWindow")) {
			s.makeOverlayPanelKey(into)
		}
	default:
		s.restoreOwnerKey()
	}
	return ok
}

// makeOverlayPanelKey makes an overlay panel key while telling owner resign-key
// observers that keyboard focus stayed within the surface.
func (s *surface) makeOverlayPanelKey(panel objc.ID) {
	prev := s.keyingPanel
	s.keyingPanel = true
	panel.Send(sel("makeKeyWindow"))
	s.keyingPanel = prev
}

// restoreOwnerKey returns key status from an overlay panel to the surface's
// owner window without triggering AppKit's implicit initial key-view focus.
func (s *surface) restoreOwnerKey() {
	if s.closed || s.window == 0 || !s.canOrderOverlay() || objc.Send[bool](s.window, sel("isKeyWindow")) {
		return
	}
	prev := s.suppressImplicitFocus
	s.suppressImplicitFocus = true
	s.window.Send(sel("makeKeyWindow"))
	s.suppressImplicitFocus = prev
}

// overlayPanelKey reports whether a panel of the surface's overlayPanels is the key
// window: the surface has the keyboard.
func overlayPanelKey(s *surface) bool {
	for _, p := range overlayPanels {
		if p.s == s && objc.Send[bool](p.panel, sel("isKeyWindow")) {
			return true
		}
	}
	return false
}

// keyToPanel reports whether the keyboard goes from the surface's window
// to a panel of its overlays, which keeps it the surface's: the panel is
// key, or the press making it key is in it.
func (s *surface) keyToPanel() bool {
	if len(overlayPanels) == 0 {
		return false
	}
	if s.keyingPanel || overlayPanelKey(s) {
		return true
	}
	e := nsApp().Send(sel("currentEvent"))
	if e == 0 {
		return false
	}
	p := overlayPanelOfWindow(e.Send(selWindow))
	return p != nil && p.s == s
}

// windowEditingIn reports whether window w's first responder edits text.
func windowEditingIn(w objc.ID) bool {
	first := w.Send(sel("firstResponder"))
	return objc.Send[bool](first, sel("isKindOfClass:"), apple.Class("NSText"))
}

// keyToOverlayPanel hands key event event, which the surface's window got, to the
// view of a popup that has the keyboard focus while its panel is not key,
// and reports whether it did. An editor knows an Edit menu shortcut by its
// action, not as a key, and the menu would send it to the key window's.
func (s *surface) keyToOverlayPanel(event objc.ID) bool {
	w := s.focusWindow()
	if w == s.window || objc.Send[bool](w, sel("isKeyWindow")) {
		return false
	}
	first := w.Send(sel("firstResponder"))
	if first == 0 || first == w {
		return false
	}
	const keyDown = 10
	if objc.Send[uint](event, sel("type")) == keyDown {
		if windowEditingIn(w) {
			if action := editAction(keyName(event), objc.Send[uint](event, sel("modifierFlags"))); action != "" {
				first.Send(sel("tryToPerform:with:"), sel(action), objc.ID(0))
				return true
			}
		}
		if !passContextMenuKey(first, event) {
			first.Send(sel("keyDown:"), event)
		}
	} else {
		first.Send(sel("keyUp:"), event)
	}
	return true
}

// Only a panel needs pointer motion to let its shadow pass the pointer
// through. Until then, listen just for mouse downs in other apps.
func followOverlayPanels() {
	const leftDown, leftUp, rightDown, rightUp, moved, otherDown, otherUp = 1 << 1, 1 << 2, 1 << 3, 1 << 4, 1 << 5, 1 << 25, 1 << 26
	var mask uint64
	if len(overlayPanels) != 0 {
		mask = leftDown | leftUp | rightDown | rightUp | moved | otherDown | otherUp
	} else if len(waitingOutside) != 0 {
		mask = leftDown | rightDown | otherDown
	}
	if mask != overlayMonitorMask {
		nsEvent := objc.ID(apple.Class("NSEvent"))
		for _, m := range overlayMonitors {
			nsEvent.Send(sel("removeMonitor:"), m)
			m.Send(selRelease)
		}
		overlayMonitors = nil
		overlayMonitorMask = mask
	}
	if mask == 0 {
		return
	}
	if len(overlayMonitors) != 0 {
		if len(overlayPanels) != 0 {
			followPointer()
		}
		return
	}
	nsEvent := objc.ID(apple.Class("NSEvent"))
	if len(overlayPanels) != 0 {
		local := objcblock.New(func(_ objc.Block, event objc.ID) objc.ID {
			if isPress(event) {
				pressedBeyond(event.Send(selWindow))
			} else {
				followPointer()
			}
			return event
		})
		if m := nsEvent.Send(sel("addLocalMonitorForEventsMatchingMask:handler:"), mask, local); m != 0 {
			overlayMonitors = append(overlayMonitors, m.Send(sel("retain")))
		}
		local.Release()
		followPointer()
	}
	if testInputFilter != nil {
		// A test's overlays hear its own presses, not the user's in another app.
		return
	}
	var lastPress objc.ID
	var lastTime float64
	global := objcblock.New(func(_ objc.Block, event objc.ID) {
		if isPress(event) {
			// AppKit can send the same mouse down twice to one global
			// monitor. The address alone can be reused by a later press.
			at := objc.Send[float64](event, selTimestamp)
			if event == lastPress && at == lastTime {
				return
			}
			lastPress, lastTime = event, at
			pressedBeyond(0)
		} else {
			followPointer()
		}
	})
	if m := nsEvent.Send(sel("addGlobalMonitorForEventsMatchingMask:handler:"), mask, global); m != 0 {
		overlayMonitors = append(overlayMonitors, m.Send(sel("retain")))
	}
	global.Release()
}

// isPress reports whether event is a mouse button going down.
func isPress(event objc.ID) bool {
	const leftDown, rightDown, otherDown = 1, 3, 25
	switch objc.Send[uint](event, sel("type")) {
	case leftDown, rightDown, otherDown:
		return true
	}
	return false
}

// followPointer has each panel take the pointer only over its overlay's
// frame, its shadow letting it through, unless a button is held: the press
// stays with the window it went to.
func followPointer() {
	nsEvent := objc.ID(apple.Class("NSEvent"))
	if objc.Send[uint](nsEvent, sel("pressedMouseButtons")) != 0 {
		return
	}
	screen := objc.Send[apple.CGPoint](nsEvent, sel("mouseLocation"))
	for _, p := range overlayPanels {
		if p.owner == 0 {
			continue
		}
		at := screen
		if p.s.testPointer != nil {
			// A test's pointer, which its events carry.
			at = *p.s.testPointer
		}
		loc := objc.Send[apple.CGPoint](p.owner, sel("convertPointFromScreen:"), at)
		takes := p.takesPointer(loc)
		if objc.Send[bool](p.panel, sel("ignoresMouseEvents")) == takes {
			p.panel.Send(sel("setIgnoresMouseEvents:"), !takes)
		}
	}
}

// pressedBeyond reports a press in window w, 0 for another app's, as
// outside the overlays of each surface whose window and panels it is not
// in; a surface's own window reports its presses itself (pressOutside).
func pressedBeyond(w objc.ID) {
	var told []*surface
	for _, p := range slices.Clone(overlayPanels) {
		s := p.s
		if s.owns(w) || slices.Contains(told, s) || s.closed {
			continue
		}
		told = append(told, s)
		s.pressOutsideAll()
	}
	if w == 0 {
		for s := range waitingOutside {
			if !s.closed && !slices.Contains(told, s) {
				s.pressOutsideAll()
			}
		}
	}
}

// pressOutsideAll reports a press beyond the surface's window to each view
// listening for presses outside it, at a point past any of them.
func (s *surface) pressOutsideAll() {
	far := driver.Point{X: -1e6, Y: -1e6}
	for _, v := range s.views {
		if v != nil && v.events.Has(driver.EventPressOutside) && v.native.Send(selWindow) != 0 {
			s.engine.Dispatch(driver.Event{Kind: driver.EventPressOutside, ID: v.id, Point: far})
		}
	}
}

// closeOverlayPanels takes the surface's overlayPanels away as its window or view goes.
func (s *surface) closeOverlayPanels() {
	if waitingOutside[s] {
		delete(waitingOutside, s)
		followOverlayPanels()
	}
	for _, p := range slices.Clone(overlayPanels) {
		if p.s == s {
			p.close()
		}
	}
	s.overlayArea, s.overlayAreaSent = driver.Bounds{}, false
}

// windowAt returns the window a pointer at loc, a point of the surface's
// window, lands in, and the point there: the panel of its newest overlay
// that takes the pointer there, else its window.
func (s *surface) windowAt(loc apple.CGPoint) (objc.ID, apple.CGPoint) {
	if p := s.overlayPanelAt(loc); p != nil && p.owner != 0 {
		return p.panel, windowToWindow(p.owner, p.panel, loc)
	}
	return s.window, loc
}

// hitOverlayPanels returns the deepest view of the surface's overlayPanels at loc, a
// point of its window, that takes the pointer (as hitTest:, raw for the
// view AppKit's own hit test finds), and whether a popup takes the pointer
// there at all.
func (s *surface) hitOverlayPanels(loc apple.CGPoint, raw bool) (objc.ID, bool) {
	p := s.overlayPanelAt(loc)
	if p == nil {
		return 0, false
	}
	at := fromWindow(p.host, loc)
	return hitView(p.v, p.v.native, at, raw), true
}
