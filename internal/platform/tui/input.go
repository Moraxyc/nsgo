package tui

import (
	"slices"
	"strings"
	"time"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func chordNames(name string, mods driver.Modifiers) []string {
	var prefix string
	if mods.Control {
		prefix += "ctrl+"
	}
	if mods.Alt {
		prefix += "alt+"
	}
	if mods.Shift {
		prefix += "shift+"
	}
	if mods.Platform {
		prefix += "meta+"
	}
	names := []string{driver.NormalizeKey(prefix + name)}
	// Control is mod on a terminal, including terminals hosted on a Mac:
	// Command is normally reserved by the terminal application itself.
	if mods.Control {
		names = append(names, driver.NormalizeKey("mod+"+strings.TrimPrefix(prefix, "ctrl+")+name))
	}
	return names
}

func (t *tree) tabScope(cur *view) (modalHost, scope *view) {
	root := t.views[t.root]
	if root == nil {
		return nil, nil
	}
	modalHost = root
	var findModal func(*view)
	findModal = func(v *view) {
		if !visible(v) {
			return
		}
		if v.kind == driver.KindModal {
			modalHost = v
		}
		for _, c := range v.children {
			findModal(c)
		}
	}
	findModal(root)

	scope = modalHost
	in := cur
	if in == nil {
		in = t.views[t.focusStartIn]
	}
	if in != nil {
		var found *view
		for p := in; p != nil; p = p.parent {
			if !visible(p) {
				found = nil
				break
			}
			if found == nil && p.viewProps().FocusScope {
				found = p
			}
			if p == modalHost {
				if found != nil {
					scope = found
				}
				break
			}
		}
	}
	return modalHost, scope
}

func (t *tree) tab(back bool) {
	_, scope := t.tabScope(t.focus)
	if scope == nil {
		return
	}
	// Without a focus, Tab goes on from where a view that had it was.
	var start *view
	if t.focus == nil {
		start = t.views[t.focusStart]
	}

	var stops []*view
	from := -1 // the stops before start's place
	var visit func(*view)
	visit = func(v *view) {
		if !visible(v) || (v != scope && v.kind == driver.KindModal) {
			return
		}
		if focusable(v) {
			stops = append(stops, v)
		}
		if v == start {
			from = len(stops)
		}
		for _, c := range t.treeChildren(v) {
			visit(c)
		}
	}
	visit(scope)
	if len(stops) == 0 {
		return
	}
	i := slices.Index(stops, t.focus)
	if i < 0 && from >= 0 {
		i = from // back goes to the stop before it, forward to the one there
		if !back {
			i--
		}
	}
	if back {
		if i <= 0 {
			i = len(stops)
		}
		i--
	} else {
		i = (i + 1) % len(stops)
	}
	dir := driver.NativeFocusForward
	if back {
		dir = driver.NativeFocusBackward
	}
	t.setFocusDir(stops[i], dir)
}

func isBareCtrlC(name string, mods driver.Modifiers) bool {
	return name == "c" && mods.Control && !mods.Alt && !mods.Shift && !mods.Platform
}

func (t *tree) copyFieldSelection(v *view) {
	if v.inputConfig().Masked {
		return
	}
	from, to := driver.UTF16Offset(v.value, min(v.selection.Start, v.selection.End)), driver.UTF16Offset(v.value, max(v.selection.Start, v.selection.End))
	t.copyText(v.value[from:to])
}

func (t *tree) key(name, text string, mods driver.Modifiers, repeat bool) bool {
	if t.overlay() {
		if name != "escape" || !repeat {
			t.overlayKey(name, text, mods)
		}
		return true
	}
	v := t.focus
	use := driver.KeyUse(0)
	if v != nil && enabled(v) {
		use = driver.FocusKeyUse(v.kind, v.viewProps().Role, v.events.Has(driver.EventPress))
	} else {
		v = nil
	}
	now := time.Now()
	// Bare Ctrl+C copies a non-empty field selection before app shortcuts
	// (such as interrupt bindings), unless completing a multi-stroke chord.
	if v != nil && v.kind == driver.KindInput && v.selection.Start != v.selection.End && isBareCtrlC(name, mods) && !t.keyMatcher.Pending(now) {
		t.copyFieldSelection(v)
		return true
	}
	if id, taken := t.keyMatcher.Match(chordNames(name, mods), use, repeat, now); taken {
		if id != 0 {
			t.emit(driver.Event{Kind: driver.EventKey, Count: id})
		}
		return true
	}
	if name == "tab" && !mods.Control && !mods.Alt && !mods.Platform {
		t.tab(mods.Shift)
		return true
	}
	// Text of an input method comes as several characters at once.
	if t.focus == nil && !repeat && text != "" && name != "space" && !mods.HoldsShortcut(false) {
		if f := t.views[t.typing]; f != nil && focusable(f) {
			t.setFocus(f)
			v = f
		}
	}
	if v != nil && v.kind == driver.KindInput {
		if t.editKey(v, name, text, mods) {
			return true
		}
	} else if v != nil && v.events.Has(driver.EventPress) && (name == "space" || name == "enter") && !mods.Control && !mods.Alt && !mods.Platform {
		t.emit(driver.Event{Kind: driver.EventPressDown, ID: v.id, Modifiers: mods, Count: 1})
		t.emit(driver.Event{Kind: driver.EventPressUp, ID: v.id, Modifiers: mods, Count: 1})
		t.emit(driver.Event{Kind: driver.EventPress, ID: v.id, Modifiers: mods, Count: 1})
		return true
	}
	if v != nil && name == "f10" && mods == (driver.Modifiers{Shift: true}) {
		if !repeat {
			ev := driver.Event{Kind: driver.EventContextMenu, ID: v.id, Modifiers: mods, Keyboard: true}
			if v.kind == driver.KindInput {
				// Under the caret, as a click there.
				ev.Page, ev.Point = t.caret, t.local(v, t.caret)
			}
			t.emit(ev)
		}
		return true
	}
	if name == "escape" {
		if !repeat { // one press closes one layer
			t.emit(driver.Event{Kind: driver.EventBack, Text: "escape"})
		}
		return true
	}
	return false
}

// report sends an event of field v, unless v is an alert's, which the
// engine does not know and hears of as the alert is answered.
func (t *tree) report(v *view, ev driver.Event) {
	if v.id != 0 {
		t.emit(ev)
	}
}

func (t *tree) selection(v *view, from, to int) {
	v.selection = driver.TextRange{Start: from, End: to}
	shown := v.value
	t.report(v, driver.Event{Kind: driver.EventSelectionChange, ID: v.id, Index: from, Count: uint32(to), Shown: &shown})
}

func (t *tree) replace(v *view, text string) {
	if v.inputConfig().Readonly || v.inputConfig().Disabled || v.viewProps().Disabled {
		return
	}
	if !v.inputConfig().Multiline {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", " "), "\n", " ")
		text = strings.ReplaceAll(text, "\r", " ")
	}
	start, end := min(v.selection.Start, v.selection.End), max(v.selection.Start, v.selection.End)
	insert, ok := driver.LimitEdit(v.value, end-start, text, v.inputConfig().MaxLength)
	if !ok {
		return
	}
	from, to := driver.UTF16Offset(v.value, start), driver.UTF16Offset(v.value, end)
	shown := v.value
	v.value = v.value[:from] + insert + v.value[to:]
	v.edits++
	t.report(v, driver.Event{Kind: driver.EventChangeText, ID: v.id, Text: v.value, Count: v.edits, Shown: &shown})
	t.selection(v, start+driver.UTF16Len(insert), start+driver.UTF16Len(insert))
}

// adjacent moves by grapheme, keeping combining characters and joined emoji
// together. Selections and events still count UTF-16 as every backend does.
func adjacent(text string, at int, back bool) int {
	it := graphemes.FromString(text)
	units, previous := 0, 0
	for it.Next() {
		end := units + driver.UTF16Len(it.Value())
		if back && at <= end && at > units {
			return units
		}
		if !back && at < end {
			return end
		}
		previous, units = units, end
	}
	if back {
		return previous
	}
	return units
}

func (t *tree) editKey(v *view, name, text string, mods driver.Modifiers) bool {
	length := driver.UTF16Len(v.value)
	if mods.Control && !mods.Alt && !mods.Platform {
		switch name {
		case "a":
			t.selection(v, 0, length)
			return true
		case "c":
			if v.selection.Start == v.selection.End {
				return false
			}
			t.copyFieldSelection(v)
			return true
		case "x":
			if v.selection.Start == v.selection.End {
				return true
			}
			t.copyFieldSelection(v)
			if !v.inputConfig().Masked {
				t.replace(v, "")
			}
			return true
		case "v":
			t.pasteFromClipboard(v)
			return true
		}
	}
	if mods.Control || mods.Platform || mods.Alt {
		return false
	}
	switch name {
	case "up", "down":
		if !v.inputConfig().Multiline {
			return false
		}
		l := (textEngine{}).Prepare(&driver.AttributedText{Text: v.value, Style: v.inputConfig().Style}).Layout(v.inputConfig().Content.Size).(*textLayout)
		if box, ok := l.CaretRect(driver.Caret{Offset: v.selection.End}); ok {
			delta := box.Size.Height
			if name == "up" {
				delta = -delta
			}
			at := l.HitTest(driver.Point{X: box.Origin.X, Y: box.Origin.Y + delta + box.Size.Height/2}).Offset
			if mods.Shift {
				t.selection(v, v.selection.Start, at)
			} else {
				t.selection(v, at, at)
			}
		}
		return true
	case "left", "right", "home", "end":
		at := v.selection.End
		if name == "home" {
			at = 0
		} else if name == "end" {
			at = length
		} else {
			at = adjacent(v.value, at, name == "left")
		}
		if mods.Shift {
			t.selection(v, v.selection.Start, at)
		} else {
			t.selection(v, at, at)
		}
		return true
	case "backspace", "delete":
		if !v.inputConfig().Readonly {
			t.report(v, driver.Event{Kind: driver.EventKeyPress, ID: v.id, Text: "Backspace"})
		}
		if v.inputConfig().Readonly {
			return true
		}
		if v.selection.Start == v.selection.End {
			at := adjacent(v.value, v.selection.End, name == "backspace")
			v.selection.Start = at
		}
		t.replace(v, "")
		return true
	case "enter":
		if !v.inputConfig().Readonly {
			t.report(v, driver.Event{Kind: driver.EventKeyPress, ID: v.id, Text: "Enter"})
		}
		if v.inputConfig().Submit() == driver.SubmitBehaviorNewline || v.inputConfig().Multiline && mods.Shift {
			t.replace(v, "\n")
		} else {
			t.report(v, driver.Event{Kind: driver.EventSubmitEditing, ID: v.id, Text: v.value})
			if v.inputConfig().Submit() == driver.SubmitBehaviorBlurAndSubmit {
				t.setFocus(nil)
			}
		}
		return true
	default:
		if text != "" {
			if !v.inputConfig().Readonly {
				t.report(v, driver.Event{Kind: driver.EventKeyPress, ID: v.id, Text: driver.KeyOf(text)})
			}
			t.replace(v, text)
			return true
		}
	}
	return false
}

func (t *tree) local(v *view, p driver.Point) driver.Point {
	var chain []*view
	for n := v; n != nil; n = n.parent {
		chain = append(chain, n)
	}
	for _, n := range slices.Backward(chain) {
		q, ok := driver.IntoView(n.frame, n.viewStyle().Matrix(n.frame.Size), p)
		if !ok {
			return driver.Point{}
		}
		p = q
		if n != v {
			p.X += n.offset.X
			p.Y += n.offset.Y
		}
	}
	return p
}

// placeCaret puts field v's caret where a press at p in the screen is.
func (t *tree) placeCaret(v *view, p driver.Point) {
	local := t.local(v, p)
	local.X -= v.inputConfig().Content.Origin.X
	local.Y -= v.inputConfig().Content.Origin.Y
	layout := v.editLayout(v.value, v.inputConfig().Style)
	local.X += v.inputShift
	at := driver.HitTest(layout, local).Offset
	t.selection(v, at, at)
}

func (t *tree) mouseDown(p driver.Point, mods driver.Modifiers) {
	t.keyMatcher.Reset()
	t.streak.Press(p, driver.PointerMouse, time.Now(), 0)
	if t.overlay() {
		t.overlayPointer(p, true, false)
		return
	}
	v := t.hit(p, func(v *view) bool {
		return enabled(v) && (v.kind == driver.KindInput || v.events.Has(driver.EventPress) || v.events.Has(driver.EventPressDown) || v.events.Has(driver.EventPressUp))
	})
	t.pressed = v
	if v == nil {
		return
	}
	if v.kind == driver.KindInput {
		t.setFocus(v)
	} else if t.focus != nil && t.focus.kind != driver.KindInput {
		t.setFocus(nil)
	}
	if v.kind == driver.KindInput {
		t.placeCaret(v, p)
	}
	t.emit(driver.Event{Kind: driver.EventPressDown, ID: v.id, Page: p, Point: t.local(v, p), Modifiers: mods, Count: 1, Pointer: driver.PointerMouse})
}

// auxDown follows btn going down at p toward an aux click when a view
// around the innermost one there hears them, unless an alert or a menu
// is up or the secondary button opens a context menu there.
func (t *tree) auxDown(btn driver.MouseButton, p driver.Point) {
	hit := t.hit(p, func(*view) bool { return true })
	hears := false
	for v := hit; v != nil && !t.overlay(); v = v.parent {
		if btn == driver.MouseButtonRight && enabled(v) && v.events.Has(driver.EventContextMenu) {
			hears = false
			break
		}
		hears = hears || v.events.Has(driver.EventAuxClick)
	}
	if !hears {
		t.aux.CancelButton(btn, 0)
		return
	}
	t.aux.Press(btn, 0, p, hit.id)
}

// auxUp reports btn coming up at p as an aux click when its press is still
// followed and no alert or menu has come up since.
func (t *tree) auxUp(btn driver.MouseButton, p driver.Point, mods driver.Modifiers) {
	if !t.aux.Active() {
		return
	}
	hit := t.hit(p, func(*view) bool { return true })
	if hit == nil || t.overlay() {
		t.aux.CancelButton(btn, 0)
		return
	}
	if ev, ok := t.aux.Release(btn, 0, p, hit.id, mods); ok {
		t.emit(ev)
	}
}

func (t *tree) mouseUp(p driver.Point, mods driver.Modifiers) {
	if t.overlay() {
		t.pressed = nil
		t.overlayPointer(p, false, true)
		return
	}
	v := t.pressed
	t.pressed = nil
	if v == nil || !enabled(v) {
		return
	}
	t.emit(driver.Event{Kind: driver.EventPressUp, ID: v.id, Page: p, Point: t.local(v, p), Modifiers: mods, Count: 1, Pointer: driver.PointerMouse})
	if hit := t.hit(p, func(n *view) bool { return n == v }); hit != nil {
		t.emit(driver.Event{Kind: driver.EventPress, ID: v.id, Page: p, Point: t.local(v, p), Modifiers: mods, Count: 1, Pointer: driver.PointerMouse})
	}
}

func (t *tree) hover(p driver.Point, mods driver.Modifiers) {
	if t.overlay() {
		t.overlayPointer(p, false, false)
		return
	}
	v := t.hit(p, func(v *view) bool {
		return v.events.Has(driver.EventMouseEnter) || v.events.Has(driver.EventMouseLeave) || v.events.Has(driver.EventMouseMove)
	})
	if v != t.hovered {
		if t.hovered != nil {
			t.emit(driver.Event{Kind: driver.EventMouseLeave, ID: t.hovered.id, Page: p, Point: t.local(t.hovered, p), Modifiers: mods})
		}
		t.hovered = v
		if v != nil {
			t.emit(driver.Event{Kind: driver.EventMouseEnter, ID: v.id, Page: p, Point: t.local(v, p), Modifiers: mods})
		}
	}
	if v != nil {
		t.emit(driver.Event{Kind: driver.EventMouseMove, ID: v.id, Page: p, Point: t.local(v, p), Modifiers: mods})
	}
}

func (t *tree) wheelAnswer(ev driver.Event) bool {
	if t.dispatchWheel != nil {
		return t.dispatchWheel(ev)
	}
	t.emit(ev)
	return true
}

func clampScroll(v *view, p driver.Point) driver.Point {
	inset := v.scrollConfig().Behavior.ContentInset
	p.X = min(max(p.X, -inset.Left), max(-inset.Left, v.content.Width-v.frame.Size.Width+inset.Right))
	p.Y = min(max(p.Y, -inset.Top), max(-inset.Top, v.content.Height-v.frame.Size.Height+inset.Bottom))
	return p
}

// wheel dispatches a mouse wheel turn at page point p with scroll-offset delta
// (positive scrolling right/down) and modifiers mods. It walks the hit path
// within the active modal from innermost out: enabled EventWheel listeners see
// the original unswapped delta (negated as content movement) and modifiers
// first, stopping when one consumes the event, and otherwise falling through
// to outer listeners and native scroll views (where Shift turns vertical
// notches sideways and Control does not scroll regular scroll views).
func (t *tree) wheel(p, delta driver.Point, mods driver.Modifiers) bool {
	if t.overlay() {
		return false
	}
	top := t.topModal()
	var visit func(*view, driver.Point) bool
	visit = func(v *view, at driver.Point) bool {
		if !visible(v) {
			return false
		}
		st := t.styleOf(v)
		if st.Opacity < .03 {
			return false
		}
		local, ok := driver.IntoView(v.frame, st.Matrix(v.frame.Size), at)
		if !ok {
			return false
		}
		self, children := driver.ReachView(v.frame.Size, v.viewProps(), v.overflow, v.transformed, st.ClipPath(), local)
		if (st.Clip || v.kind == driver.KindScroll) && !(driver.Bounds{Size: v.frame.Size}).Contains(local) {
			children = false
		}
		if children {
			for _, child := range slices.Backward(v.children) {
				if visit(child, driver.Point{X: local.X + v.offset.X, Y: local.Y + v.offset.Y}) {
					return true
				}
			}
		}
		if !self || (top != nil && !within(v, top)) {
			return false
		}
		if enabled(v) && driver.TakesWheel(v.events, v.viewProps(), false) &&
			v.viewProps().WheelActivation.Matches(false, float64(-delta.X), float64(-delta.Y)) {
			ev := driver.Event{
				Kind:      driver.EventWheel,
				ID:        v.id,
				Point:     local,
				Page:      p,
				Delta:     driver.Point{X: -delta.X, Y: -delta.Y},
				Phase:     driver.GestureChanged,
				Modifiers: mods,
			}
			if t.wheelAnswer(ev) {
				return true
			}
		}
		if !mods.Control && v.kind == driver.KindScroll && !v.scrollConfig().Behavior.NoScroll {
			sd := delta
			if mods.Shift && sd.X == 0 && sd.Y != 0 {
				sd.X, sd.Y = sd.Y, 0
			}
			target := clampScroll(v, snapStep(v, sd))
			if target != v.offset {
				t.scrollTo(v, target)
				t.emit(driver.Event{Kind: driver.EventScrollEnd, ID: v.id, Point: v.offset, Count: v.scrollCount, Value: 1})
				return true
			}
		}
		return false
	}
	return visit(t.views[t.root], p)
}

func (t *tree) contextMenu(p driver.Point, mods driver.Modifiers) {
	if t.overlay() {
		t.overlayPointer(p, true, false)
		return
	}
	idx := 0
	v := t.hit(p, func(v *view) bool {
		if !enabled(v) || !v.events.Has(driver.EventContextMenu) {
			return false
		}
		if v.kind == driver.KindText && v.text != nil {
			i := -1
			if l, ok := v.text.Layout.(*textLayout); ok {
				local := t.local(v, p)
				i = l.indexAt(driver.Point{X: local.X - v.text.Content.Origin.X, Y: local.Y - v.text.Content.Origin.Y})
			}
			if !driver.ContextMenuAt(v.text.Spans, i) {
				return false
			}
			idx = i
		}
		return true
	})
	if v != nil {
		ev := driver.Event{Kind: driver.EventContextMenu, ID: v.id, Page: p, Point: t.local(v, p), Modifiers: mods, Pointer: driver.PointerMouse}
		if v.kind == driver.KindText {
			ev.Index = idx
		}
		t.emit(ev)
	}
}

// editLayout retains the original UTF-16 ranges behind password bullets;
// replacing the source with bullets would corrupt selections of emoji.
func (v *view) editLayout(value string, style driver.TextStyle) *textLayout {
	p := (textEngine{}).Prepare(&driver.AttributedText{Text: value, Style: style}).(*preparedText)
	if v.inputConfig().Masked && v.value != "" {
		for i := range p.glyphs {
			if p.glyphs[i].text != "\n" {
				p.glyphs[i].text = "•"
				p.glyphs[i].width = 1
			}
		}
	}
	size := v.inputConfig().Content.Size
	if !v.inputConfig().Multiline {
		size.Width = driver.Auto
	}
	return p.Layout(size).(*textLayout)
}

func (t *tree) pasteText(v *view, text string) {
	if !enabled(v) || v.inputConfig().Readonly {
		return
	}
	if v.events.Has(driver.EventPaste) {
		t.report(v, driver.Event{Kind: driver.EventPaste, ID: v.id, Data: &driver.PasteEvent{Text: text}})
	}
	if v.inputConfig().PasteBehavior != driver.PasteReport {
		t.replace(v, text)
	}
}

// snapStep is where a wheel's notch of delta takes scroll view v: delta
// on, or the next snap point or page that way when it snaps. A terminal
// reports notches alone, with no gesture to glide on after, so nothing
// moves with inertia.
func snapStep(v *view, delta driver.Point) driver.Point {
	to := driver.Point{X: v.offset.X + delta.X, Y: v.offset.Y + delta.Y}
	b := &v.scrollConfig().Behavior
	if !b.Snaps() {
		return to
	}
	axis := func(offset, d, viewport, content driver.Points) driver.Points {
		if d == 0 {
			return offset
		}
		velocity := float32(1)
		if d < 0 {
			velocity = -1
		}
		if at, ok := b.SnapTarget(offset, offset+d, velocity, viewport, content); ok {
			return at
		}
		return offset + d
	}
	inset := b.ContentInset
	to.X = axis(v.offset.X, delta.X, v.frame.Size.Width, v.content.Width+inset.Left+inset.Right)
	to.Y = axis(v.offset.Y, delta.Y, v.frame.Size.Height, v.content.Height+inset.Top+inset.Bottom)
	return to
}
