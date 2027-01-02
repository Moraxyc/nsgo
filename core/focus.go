package core

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// FocusDirection is the direction MoveFocus moves keyboard focus in: the core's part of package gamepad's focus navigation (gamepad.EnableFocusNavigation).
type FocusDirection uint8

const (
	FocusDirNone FocusDirection = iota
	FocusDirUp
	FocusDirDown
	FocusDirLeft
	FocusDirRight
	FocusDirNext
	FocusDirPrev
)

type focusStop struct {
	n    *node
	rect Bounds
}

// MoveFocus moves keyboard focus across the active focus stops in cx's tree — the same enabled, visible text inputs, pressable views and Focusable views Tab reaches, scoped to the topmost modal and what is above it when one shows and to the innermost enclosing FocusScope view when focus is inside one — in dir.
//
// Directional moves (Up, Down, Left, Right) pick the nearest stop in that direction by layout geometry; when no stop has been laid out yet they fall back to Tab order. When wrap is true and no stop lies further in dir, focus wraps in Tab order.
//
// While nothing has the focus, it goes on from where the view that had it was, once that view has left the tree, as Tab does in browsers; a view that takes the focus since or a press of the pointer ends that. Otherwise it starts at the first stop, or at the last for FocusDirPrev, FocusDirUp and FocusDirLeft.
//
// MoveFocus is the core's part of package gamepad's focus navigation (gamepad.EnableFocusNavigation). It reports whether focus moved.
func MoveFocus(cx *Scope, dir FocusDirection, wrap bool) bool {
	if cx == nil || dir == FocusDirNone {
		return false
	}
	t := cx.tree()
	if t == nil || t.view == nil || !t.mayMoveFocus(cx.current()) {
		return false
	}
	modalHost := t.activeModalHost()
	above := t.overlaysAbove()
	focused, bound := t.effectiveFocus(), modalHost
	if slices.ContainsFunc(above, func(o *node) bool { return nodeVisibleInHost(focused, o) }) {
		bound = t.view
	}
	if focused == nil {
		_, focused = t.focusStart.before()
	}
	host := enclosingFocusScope(focused, bound)
	if nodeVisibleInHost(modalHost, host) {
		// A scope around the modal confines nothing.
		return t.moveFocusIn(modalHost, above, dir, wrap)
	}
	return t.moveFocusIn(host, nil, dir, wrap)
}

// MoveFocusWithin moves keyboard focus across the enabled, visible focus stops under ref in dir, wrapping within ref's stops when wrap is true. It returns false when ref is unmounted, hidden or covered by a modal, when focus movement is disallowed, or when focus did not move.
func MoveFocusWithin(cx *Scope, ref *Ref, dir FocusDirection, wrap bool) bool {
	if cx == nil || ref == nil || !ref.placed() || dir == FocusDirNone {
		return false
	}
	t := cx.tree()
	if t == nil || t.view == nil || ref.t != t || !t.mayMoveFocus(cx.current()) {
		return false
	}
	return t.focusReaches(ref.n) && t.moveFocusIn(ref.n, nil, dir, wrap)
}

// focusReaches reports whether n shows where the focus may go: in the topmost modal, or above it.
func (t *Tree) focusReaches(n *node) bool {
	return nodeVisibleInHost(n, t.activeModalHost()) || slices.ContainsFunc(t.overlaysAbove(), func(o *node) bool { return nodeVisibleInHost(n, o) })
}

func (t *Tree) moveFocusIn(host *node, above []*node, dir FocusDirection, wrap bool) bool {
	entries := t.focusEntriesFrom(host, above...)
	stops := focusStopsOf(entries)
	if len(stops) == 0 {
		return false
	}
	focused := t.effectiveFocus()
	cur := -1
	for i, s := range stops {
		if s.n == focused {
			cur = i
			break
		}
	}
	var target *node
	if at := t.focusStartAt(entries); focused == nil && at >= 0 {
		target = t.focusFromStart(host, stops, at, dir, wrap)
	} else if cur < 0 {
		switch dir {
		case FocusDirPrev, FocusDirUp, FocusDirLeft:
			target = stops[len(stops)-1].n
		default:
			target = stops[0].n
		}
	} else {
		switch dir {
		case FocusDirNext:
			if wrap || cur+1 < len(stops) {
				target = stops[(cur+1)%len(stops)].n
			}
		case FocusDirPrev:
			if wrap || cur > 0 {
				target = stops[(cur+len(stops)-1)%len(stops)].n
			}
		case FocusDirUp, FocusDirDown, FocusDirLeft, FocusDirRight:
			target = pickDirectionalStop(stops, stops[cur].rect, cur-1, cur+1, dir, wrap)
		}
	}
	if target == nil || target == focused {
		return false
	}
	t.focusStopNode(target)
	return true
}

// ActivateFocused activates the currently focused view in cx's tree as Return or Space does (press down, up and press on a pressable view; submit on a text input). It is the core's part of package gamepad's focus navigation (gamepad.EnableFocusNavigation) and reports whether a focused view was activated.
func ActivateFocused(cx *Scope) bool {
	if cx == nil {
		return false
	}
	t := cx.tree()
	if t == nil || !t.mayMoveFocus(cx.current()) {
		return false
	}
	n := t.effectiveFocus()
	if n == nil || n.deleted {
		return false
	}
	t.actAsKeyboard()
	if n.labelProps().Disabled {
		return false
	}
	if n.kind == driver.KindInput {
		if n.h.submit != nil {
			t.Dispatch(driver.Event{Kind: driver.EventSubmitEditing, ID: n.id})
			if t.submittedBlur == n {
				t.submittedBlur = nil
			}
			return true
		}
		return false
	}
	if !n.takesPresses() && !n.events().Pressable() {
		return false
	}
	id := n.id
	for _, kind := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress} {
		if n.deleted {
			break
		}
		t.Dispatch(driver.Event{Kind: kind, ID: id})
	}
	return true
}

// AdjustFocused steps the focused slider or spin button in dir as a press of the arrow key for dir does, when the view with the keyboard focus takes the adjusting keys (a RoleAdjustable or RoleSpinButton view, as for the keyboard) and dir runs along its axis: Left and Right for a horizontal one, Up and Down for a vertical one, by its AccessibilityOrientation, a spin button without one being vertical and any other view horizontal. It runs the key binding that arrow's press would, so the view steps as it does for the keyboard, mirrored in a right-to-left layout and along an inverted track.
//
// AdjustFocused is the core's part of package gamepad's focus navigation (gamepad.EnableFocusNavigation), which moves the focus (MoveFocus) when it reports false: dir runs across the focused view, or no binding of the arrow took the press.
func AdjustFocused(cx *Scope, dir FocusDirection) bool {
	if cx == nil {
		return false
	}
	t := cx.tree()
	if t == nil || !t.mayMoveFocus(cx.current()) {
		return false
	}
	n := t.effectiveFocus()
	if n == nil || n.deleted {
		return false
	}
	p := n.labelProps()
	use := driver.FocusKeyUse(n.kind, p.Role, n.takesPresses() || n.events().Pressable())
	if use&driver.KeyUseAdjust == 0 {
		return false
	}
	vertical := p.Orientation == AccessibilityVertical || p.Orientation == AccessibilityOrientationNone && p.Role == RoleSpinButton
	var key string
	switch dir {
	case FocusDirLeft, FocusDirRight:
		if vertical {
			return false
		}
		key = "left"
		if dir == FocusDirRight {
			key = "right"
		}
	case FocusDirUp, FocusDirDown:
		if !vertical {
			return false
		}
		key = "up"
		if dir == FocusDirDown {
			key = "down"
		}
	default:
		return false
	}
	id, _ := driver.FindKey(t.keymap(), []string{key}, use, false)
	if id == 0 {
		return false
	}
	t.actAsKeyboard()
	return t.pressKey(id)
}

// TriggerBack dispatches Back in cx's tree through the same chain Escape, Android's back button and tvOS's Menu button use (overlays, modals, Scope.OnBackPress handlers and navigation stacks). It is the core's part of package gamepad's focus navigation (gamepad.EnableFocusNavigation).
func TriggerBack(cx *Scope) {
	if cx == nil {
		return
	}
	t := cx.tree()
	if t == nil || t.view == nil || !t.mayMoveFocus(cx.current()) {
		return
	}
	id := t.view.id
	if f := t.effectiveFocus(); f != nil && !f.deleted {
		id = f.id
	}
	t.Dispatch(driver.Event{Kind: driver.EventBack, ID: id})
}

// focusStopNode moves focus to target with keyboard modality, using native ItemFocus on platforms that focus views (and always for text inputs) and engine-side focus state on platforms where ordinary views cannot hold native focus.
func (t *Tree) focusStopNode(target *node) {
	t.actAsKeyboard()
	env := t.root.Env()
	focusesViews := (&driver.Environment{
		OS:    env.os.GetUntracked(),
		Idiom: env.idiom.GetUntracked(),
	}).FocusesViews()
	if focusesViews || target.kind == driver.KindInput {
		t.focusNoReveal = nil
		t.command(driver.ItemFocus, target)
		return
	}
	// A platform that focuses no ordinary views (driver.Environment.FocusesViews false) holds no native focus for them, so update the tree's focus state directly while blurring any previously focused native text field.
	old := t.focus
	if old != nil && old != target && !old.deleted {
		if old.kind == driver.KindInput {
			t.command(driver.ItemBlur, old)
		}
		t.setState(old, stateFocused, false)
		t.focusReported(old, false)
		if old.h.blur != nil {
			t.within(old.owner, old.h.blur)
		}
	}
	t.setState(target, stateFocused, true)
	t.focusReported(target, true)
	if target.h.focus != nil {
		t.within(target.owner, target.h.focus)
	}
}

// activeModalHost returns the topmost visible modal in t, or t.view when none shows.
func (t *Tree) activeModalHost() *node {
	host := t.view
	for top := topModal(host); top != nil; top = topModal(host) {
		host = top
	}
	return host
}

// overlaysAbove returns the overlays above the topmost modal shown, which the focus may go to as well: those above it in its host, then those above the modals around it.
func (t *Tree) overlaysAbove() []*node {
	var out []*node
	for m := topModal(t.view); m != nil; m = topModal(m) {
		var above []*node
		for _, n := range m.hoist.host.hosted {
			if aboveModal(n, m) {
				above = append(above, n)
			}
		}
		out = append(above, out...)
	}
	return out
}

func nodeHiddenForFocus(n *node) bool {
	return n == nil || n.deleted || n.hidden || n.style.Display == DisplayNone || n.style.Visibility == VisibilityHidden ||
		(n.hoist != nil && n.hoist.dismissed) || (n.screen != nil && (n.screen.under || n.screen.leaving || n.screen.popped))
}

// nodeVisibleInHost reports whether n lies inside host (or is host) with every node on the path up to host visible.
func nodeVisibleInHost(n, host *node) bool {
	if n == nil || host == nil {
		return false
	}
	for p := n; p != nil; p = p.nativeParent() {
		if nodeHiddenForFocus(p) {
			return false
		}
		if p == host {
			return true
		}
	}
	return false
}

// enclosingFocusScope returns the innermost visible FocusScope ancestor of focused within modalHost, or modalHost itself when focused is nil, outside modalHost, or not inside any FocusScope under modalHost.
func enclosingFocusScope(focused, modalHost *node) *node {
	if focused == nil || focused.deleted || modalHost == nil {
		return modalHost
	}
	var scope *node
	for p := focused; p != nil; p = p.nativeParent() {
		if nodeHiddenForFocus(p) {
			return modalHost
		}
		if scope == nil && p.props.FocusScope {
			scope = p
		}
		if p == modalHost {
			if scope != nil {
				return scope
			}
			return modalHost
		}
	}
	return modalHost
}

// focusStops collects the active, visible, enabled focus stops in Tab order within the topmost modal and what is above it (or the root view) together with their surface-space bounding boxes.
func (t *Tree) focusStops() []focusStop {
	return t.focusStopsFrom(t.activeModalHost(), t.overlaysAbove()...)
}

// focusStopsFrom collects the active, visible, enabled focus stops in Tab order within host, then within the overlays above it, together with their bounding boxes relative to host, which fills the window when overlays are given.
func (t *Tree) focusStopsFrom(host *node, above ...*node) []focusStop {
	return focusStopsOf(t.focusEntriesFrom(host, above...))
}

// focusStopsOf returns the focus stops among entries.
func focusStopsOf(entries []focusEntry) []focusStop {
	stops := make([]focusStop, 0, len(entries))
	for _, e := range entries {
		if !e.disabled && isNodeFocusStop(e.n) {
			stops = append(stops, focusStop{n: e.n, rect: e.rect})
		}
	}
	return stops
}

// focusEntriesFrom collects the visible views focusStopsFrom picks the stops from, in Tab order.
func (t *Tree) focusEntriesFrom(host *node, above ...*node) []focusEntry {
	if host == nil {
		return nil
	}
	var raw []focusEntry
	var walk func(n *node, origin Point, disabled bool)
	walk = func(n *node, origin Point, disabled bool) {
		if nodeHiddenForFocus(n) {
			return
		}
		if n != host && n.kind == driver.KindModal {
			return
		}
		props := n.sentProps()
		dis := disabled || props.Disabled
		rect := Bounds{
			Origin: Point{X: origin.X + n.frame.Origin.X, Y: origin.Y + n.frame.Origin.Y},
			Size:   n.frame.Size,
		}
		if n == host {
			rect = Bounds{Origin: Point{}, Size: n.frame.Size}
		}
		raw = append(raw, focusEntry{n: n, rect: rect, tabAfter: props.TabAfter, disabled: dis})

		childOrigin := rect.Origin
		if n.kind == driver.KindScroll && n.scroll != nil {
			childOrigin.X -= n.scroll.Offset.X
			childOrigin.Y -= n.scroll.Offset.Y
		}
		// The tree's order, not the order a ZIndex stacks them in nor the one a list made its cells in.
		for _, c := range n.treeChildren() {
			nextOrigin := childOrigin
			if c.hoist != nil {
				// Hosted overlays are positioned in their host's coordinates.
				nextOrigin = rect.Origin
			}
			walk(c, nextOrigin, dis)
		}
	}
	walk(host, Point{}, false)
	for _, o := range above {
		walk(o, Point{}, false)
	}

	// Reorder entries honoring TabAfter overlays, matching nsgotest's tabOrder.
	return orderFocusEntries(raw)
}

type focusEntry struct {
	n        *node
	rect     Bounds
	tabAfter NodeID
	disabled bool
}

func orderFocusEntries(in []focusEntry) []focusEntry {
	hasTabAfter := false
	for _, e := range in {
		if e.tabAfter != 0 {
			hasTabAfter = true
			break
		}
	}
	if !hasTabAfter {
		return in
	}
	// Group nodes under any ancestor with TabAfter.
	overlayOf := func(n *node) *node {
		for p := n; p != nil; p = p.parent {
			if p.hoist != nil && p.hoist.tabAfter != 0 {
				return p
			}
		}
		return nil
	}
	inside := map[*node][]focusEntry{}
	var rest []focusEntry
	var overlays []*node
	for _, e := range in {
		if o := overlayOf(e.n); o != nil {
			if _, ok := inside[o]; !ok {
				overlays = append(overlays, o)
			}
			inside[o] = append(inside[o], e)
			continue
		}
		rest = append(rest, e)
	}
	placed := map[NodeID]bool{}
	for _, e := range rest {
		placed[e.n.id] = true
	}
	after := map[NodeID][]*node{}
	for _, o := range overlays {
		if placed[o.hoist.tabAfter] {
			after[o.hoist.tabAfter] = append(after[o.hoist.tabAfter], o)
		} else {
			rest = append(rest, inside[o]...)
		}
	}
	out := make([]focusEntry, 0, len(in))
	var emit func(e focusEntry)
	emit = func(e focusEntry) {
		out = append(out, e)
		for _, o := range after[e.n.id] {
			for _, w := range inside[o] {
				emit(w)
			}
		}
	}
	for _, e := range rest {
		emit(e)
	}
	return out
}

func isNodeFocusStop(n *node) bool {
	if n == nil || n.deleted || n.isRoot && (n.hoist == nil || n.hoist.overlay == nil) {
		return false
	}
	// Check ancestor disabled state as well as node's own props.
	if disabledInModal(n) {
		return false
	}
	props := n.sentProps()
	if props.Disabled || props.NoFocus {
		return false
	}
	if n.kind == driver.KindInput {
		return n.input == nil || !n.input.config.Disabled
	}
	return props.FocusStop(n.events())
}

// pickDirectionalStop returns the nearest stop in dir from a view at from, whose neighbours in Tab order are the stops prev and next, past either end of stops for none; those are where wrap and stops without geometry go. A stop at from itself is not ahead of it in any direction.
func pickDirectionalStop(stops []focusStop, from Bounds, prev, next int, dir FocusDirection, wrap bool) *node {
	hasGeometry := false
	for _, s := range stops {
		if s.rect.Size.Width > 0 || s.rect.Size.Height > 0 {
			hasGeometry = true
			break
		}
	}
	if !hasGeometry {
		switch dir {
		case FocusDirDown, FocusDirRight:
			if wrap || next < len(stops) {
				return stops[next%len(stops)].n
			}
		case FocusDirUp, FocusDirLeft:
			if wrap || prev >= 0 {
				return stops[(prev+len(stops))%len(stops)].n
			}
		}
		return nil
	}

	fromCX := float64(from.Origin.X + from.Size.Width/2)
	fromCY := float64(from.Origin.Y + from.Size.Height/2)
	fromX0, fromX1 := float64(from.Origin.X), float64(from.Origin.X+from.Size.Width)
	fromY0, fromY1 := float64(from.Origin.Y), float64(from.Origin.Y+from.Size.Height)

	bestIdx := -1
	bestScore := math.MaxFloat64

	for i, cand := range stops {
		r := cand.rect
		cx := float64(r.Origin.X + r.Size.Width/2)
		cy := float64(r.Origin.Y + r.Size.Height/2)
		x0, x1 := float64(r.Origin.X), float64(r.Origin.X+r.Size.Width)
		y0, y1 := float64(r.Origin.Y), float64(r.Origin.Y+r.Size.Height)

		var primaryCenter, primaryGap, crossGap, crossCenter float64
		var edgeSeparated bool

		switch dir {
		case FocusDirDown:
			primaryCenter = cy - fromCY
			edgeSeparated = y0 >= fromY1-1
			primaryGap = math.Max(0, y0-fromY1)
			crossGap = spanGap(fromX0, fromX1, x0, x1)
			crossCenter = math.Abs(cx - fromCX)
		case FocusDirUp:
			primaryCenter = fromCY - cy
			edgeSeparated = y1 <= fromY0+1
			primaryGap = math.Max(0, fromY0-y1)
			crossGap = spanGap(fromX0, fromX1, x0, x1)
			crossCenter = math.Abs(cx - fromCX)
		case FocusDirRight:
			primaryCenter = cx - fromCX
			edgeSeparated = x0 >= fromX1-1
			primaryGap = math.Max(0, x0-fromX1)
			crossGap = spanGap(fromY0, fromY1, y0, y1)
			crossCenter = math.Abs(cy - fromCY)
		case FocusDirLeft:
			primaryCenter = fromCX - cx
			edgeSeparated = x1 <= fromX0+1
			primaryGap = math.Max(0, fromX0-x1)
			crossGap = spanGap(fromY0, fromY1, y0, y1)
			crossCenter = math.Abs(cy - fromCY)
		}

		// Candidate must be strictly ahead in the chosen direction, and either clear of the current view's edge or within a generous cone so slightly misaligned horizontal siblings are not picked on Up/Down.
		if primaryCenter <= 1 {
			continue
		}
		if !edgeSeparated && primaryCenter < crossCenter*0.25 {
			continue
		}

		primaryDist := primaryGap
		if !edgeSeparated {
			primaryDist = primaryCenter
		}
		score := primaryDist + crossGap*3.0 + crossCenter*0.25 + primaryCenter*0.05
		if score < bestScore {
			bestScore = score
			bestIdx = i
		}
	}

	if bestIdx >= 0 {
		return stops[bestIdx].n
	}
	if wrap {
		switch dir {
		case FocusDirDown, FocusDirRight:
			return stops[next%len(stops)].n
		case FocusDirUp, FocusDirLeft:
			return stops[(prev+len(stops))%len(stops)].n
		}
	}
	return nil
}

func spanGap(a0, a1, b0, b1 float64) float64 {
	if b0 > a1 {
		return b0 - a1
	}
	if a0 > b1 {
		return a0 - b1
	}
	return 0
}
