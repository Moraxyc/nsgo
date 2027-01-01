package core

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// tooltipDelay is how long the pointer rests on a view before its
// tooltip shows, as NSH's and GPUI's.
const tooltipDelay = 500 * time.Millisecond

// mountTooltip shows tip in a hint overlay above n while the pointer
// rests on it, on desktops, or the focus the keyboard moved is on it, at
// once, until it leaves or Escape is pressed.
func (t *Tree) mountTooltip(cx *Scope, n *node, tip Node) {
	if n.ref == nil {
		t.setRef(n, &Ref{})
	}
	anchor := n.ref
	// The synthetic root separates the trigger's text and accessibility from its tooltip, including elements a renderer moves into it.
	content := t.newNode(0, n, cx)
	content.ownExtra().tooltipOwner = n
	content.ownProps().ElementsHidden = true
	t.tooltips = append(t.tooltips, n)
	t.markTooltipAncestors(n)
	if h, ok := tip.(HintTooltip); ok {
		hint, change := h.Hint(cx, anchor)
		n.ownExtra().tip = &tooltipHooks{content: content, textDirty: true, show: func() { change(HintHover) }, hide: func() { change(HintLeave) },
			focus: func(on bool) {
				if on {
					change(HintFocus)
				} else {
					change(HintBlur)
				}
			}}
		t.queueDirtyTooltip(n)
		t.mount(cx, content, hint)
		return
	}
	hovered, focused := NewSignal(cx, false), NewSignal(cx, false)
	var stop func() bool
	hide := func() {
		if stop != nil {
			stop()
			stop = nil
		}
		hovered.Set(false)
	}
	n.ownExtra().tip = &tooltipHooks{content: content, textDirty: true, show: func() {
		if cx.Env().Desktop() && stop == nil {
			stop = cx.AfterFunc(tooltipDelay, func() { stop = nil; hovered.Set(true) })
		}
	}, hide: hide, focus: focused.Set}
	t.queueDirtyTooltip(n)
	t.mount(cx, content, Group{
		Overlay{Anchor: anchor, Placement: PlaceTop, Offset: 4, Margin: 4, PointerEvents: PointerEventsNone,
			StyleFunc: func() Style {
				if !hovered.Get() && !focused.Get() {
					return Style{Display: DisplayNone}
				}
				return Style{}
			}, Children: []Node{tip}},
		// Escape hides what the focus shows, while it does.
		Show{When: focused.Get, Then: func(cx *Scope) Node {
			cx.OnKey("escape", func() { hide(); focused.Set(false) })
			return nil
		}},
	})
}

// hoverTip notes the mouse coming onto (on) or leaving view n, which has
// a tooltip, and shows only the tooltip of the innermost such view the
// mouse is over: a view inside another with a tooltip, as a pill in a
// row, hides the outer one's while the mouse is on it, and the outer one's
// shows again, after the delay, as the mouse leaves it for the outer view.
func (t *Tree) hoverTip(n *node, on bool) {
	prev := t.innermostTip()
	live := t.tipHovered[:0]
	for _, h := range t.tipHovered {
		if h != n && h.alive() && h.tip != nil {
			live = append(live, h)
		}
	}
	clear(t.tipHovered[len(live):])
	t.tipHovered = live
	if on {
		t.tipHovered = append(t.tipHovered, n)
	} else {
		t.within(n.owner, n.tip.hide)
	}
	next := t.innermostTip()
	if next == prev && !(on && next == n) {
		return
	}
	if prev != nil && prev != n && prev != next && prev.alive() && prev.tip != nil {
		t.within(prev.owner, prev.tip.hide)
	}
	if next != nil {
		t.within(next.owner, next.tip.show)
	}
}

// removeTooltip takes n's tooltip away for good, and shows the one of the
// view around it when the mouse is on both.
func (t *Tree) removeTooltip(n *node) {
	inner := t.innermostTip() == n
	t.clearTooltip(n)
	t.tipHovered = slices.DeleteFunc(t.tipHovered, func(h *node) bool { return h == n })
	if !inner {
		return
	}
	if next := t.innermostTip(); next != nil {
		t.within(next.owner, next.tip.show)
	}
}

// innermostTip returns the hovered view with a tooltip that no other
// hovered one is inside, nil with none.
func (t *Tree) innermostTip() *node {
	var in *node
	for _, h := range t.tipHovered {
		if !h.alive() || h.tip == nil {
			continue
		}
		if in == nil || isAncestorOf(in, h) {
			in = h
		}
	}
	return in
}

// isAncestorOf reports whether a is a logical ancestor of n.
func isAncestorOf(a, n *node) bool {
	for p := n.parent; p != nil; p = p.parent {
		if p == a {
			return true
		}
	}
	return false
}

// spanTooltip shows the Tooltip of the span of a text the mouse rests
// on, above the line of the span under it, as mountTooltip shows a
// view's; one serves every span of the text.
type spanTooltip struct {
	cx  *Scope
	tip Node // the span's, which made builds again as it changes
	// made counts the tooltips shown, and anchor is the line's box in the
	// surface.
	made   *Signal[int]
	anchor *Signal[Bounds]
	shown  *Signal[bool]
	stop   func() bool
}

// mountSpanTooltip makes the tooltip host of text n's spans, inside n,
// beside its attachments.
func (t *Tree) mountSpanTooltip(cx *Scope, n *node) *spanTooltip {
	s := &Scope{}
	cx.adopt(s)
	st := &spanTooltip{cx: s, made: NewSignal(s, 0), anchor: NewSignal(s, Bounds{}), shown: NewSignal(s, false)}
	content := t.newNode(0, n, s)
	content.ownExtra().tooltipOwner = n
	content.ownProps().ElementsHidden = true
	t.within(s, func() {
		t.mount(s, content, Overlay{AnchorBounds: st.anchor.Get, Placement: PlaceTop, Offset: 4, Margin: 4, PointerEvents: PointerEventsNone,
			StyleFunc: func() Style {
				if !st.shown.Get() {
					return Style{Display: DisplayNone}
				}
				return Style{}
			},
			Children: []Node{Dynamic(func(*Scope) Node {
				st.made.Get()
				return st.tip
			})}})
	})
	return st
}

// show shows tip above line, a box in the surface, once the mouse has
// rested there for tooltipDelay on desktops.
func (st *spanTooltip) show(tip Node, line Bounds) {
	st.hide()
	st.tip = tip
	st.made.Set(st.made.GetUntracked() + 1)
	st.anchor.Set(line)
	if st.cx.Env().Desktop() {
		st.stop = st.cx.AfterFunc(tooltipDelay, func() { st.stop = nil; st.shown.Set(true) })
	}
}

func (st *spanTooltip) hide() {
	if st.stop != nil {
		st.stop()
		st.stop = nil
	}
	st.shown.Set(false)
}

// tooltipHooks are what a view's tooltip hears: show as the pointer
// comes onto the view, hide as it leaves or, where the view takes presses
// already, presses, and focus as the keyboard moves the focus onto the
// view or into it (true) and the focus leaves (false).
type tooltipHooks struct {
	cx          *Scope
	content     *node
	show, hide  func()
	focus       func(on bool)
	textDirty   bool
	dirty       bool
	cachedText  string
	cachedPlain bool
	targets     []*node
	targetBuf   [1]*node
}

type tooltipDesc struct {
	text  string
	plain bool
}

// clearTooltip removes n's mounted tooltip, disposing its scope if it owns one.
func (t *Tree) clearTooltip(n *node) {
	if n.nodeExtra == &zeroExtra || n.tip == nil {
		return
	}
	tip := n.tip
	if tip.hide != nil {
		tip.hide()
	}
	if t.focusHint == n {
		t.focusHint = nil
	}
	if tip.content != nil {
		t.detach(tip.content)
		t.discard(tip.content)
	}
	if tip.cx != nil {
		tip.cx.Dispose()
	}
	n.nodeExtra.tip = nil
	for i, a := range t.tooltips {
		if a == n {
			t.tooltips = append(t.tooltips[:i], t.tooltips[i+1:]...)
			break
		}
	}
	t.tooltipsDirty = true
	t.touch(n)
}

// inTooltip follows the current shadow ancestry: a renderer building Elements may move an already mounted element into or out of a tooltip.
func (n *node) inTooltip() bool {
	for p := n; p != nil; p = p.parent {
		if p.tooltipOwner != nil {
			return true
		}
	}
	return false
}

func tooltipWords(s string) string {
	if s == "" {
		return ""
	}
	prevSpace := true
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			switch b {
			case ' ':
				if prevSpace {
					return strings.Join(strings.Fields(s), " ")
				}
				prevSpace = true
			case '\t', '\n', '\v', '\f', '\r':
				return strings.Join(strings.Fields(s), " ")
			default:
				prevSpace = false
			}
			i++
		} else {
			r, size := utf8.DecodeRuneInString(s[i:])
			if unicode.IsSpace(r) {
				return strings.Join(strings.Fields(s), " ")
			}
			prevSpace = false
			i += size
		}
	}
	if prevSpace {
		return strings.Join(strings.Fields(s), " ")
	}
	return s
}

// nextTooltipWord returns the next whitespace-delimited word in s and the
// remaining suffix after it, matching strings.Fields word boundaries without
// allocating.
func nextTooltipWord(s string) (word, rest string) {
	i := 0
	for i < len(s) {
		if b := s[i]; b < utf8.RuneSelf {
			if b == ' ' || b == '\t' || b == '\n' || b == '\v' || b == '\f' || b == '\r' {
				i++
				continue
			}
			break
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		break
	}
	if i == len(s) {
		return "", ""
	}
	start := i
	for i < len(s) {
		if b := s[i]; b < utf8.RuneSelf {
			if b == ' ' || b == '\t' || b == '\n' || b == '\v' || b == '\f' || b == '\r' {
				return s[start:i], s[i:]
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			return s[start:i], s[i:]
		}
		i += size
	}
	return s[start:], ""
}

// hasTooltipWords reports whether s contains at least one non-space rune,
// equivalent to tooltipWords(s) != "" without allocating.
func hasTooltipWords(s string) bool {
	w, _ := nextTooltipWord(s)
	return w != ""
}

// tooltipWordsEqual reports whether tooltipWords(a) == tooltipWords(b) without
// allocating, regardless of leading, trailing, repeated, or Unicode whitespace.
func tooltipWordsEqual(a, b string) bool {
	if a == b {
		return true
	}
	m := tooltipWordMatcher{target: b}
	m.feed(a)
	return m.equal()
}

// tooltipWordMatcher incrementally compares whitespace-delimited words from one
// or more text pieces against target without allocating.
type tooltipWordMatcher struct {
	target   string
	hasWords bool
	mismatch bool
}

// feed consumes words from s and reports whether s contained at least one word.
func (m *tooltipWordMatcher) feed(s string) bool {
	if m.mismatch {
		return hasTooltipWords(s)
	}
	had := false
	for {
		w, rest := nextTooltipWord(s)
		if w == "" {
			return had
		}
		had = true
		m.hasWords = true
		tw, trest := nextTooltipWord(m.target)
		if w != tw {
			m.mismatch = true
			return true
		}
		m.target = trest
		s = rest
	}
}

func (m *tooltipWordMatcher) equal() bool {
	return !m.mismatch && !hasTooltipWords(m.target)
}

type tooltipTextReader struct {
	root  *node
	first string
	text  strings.Builder
}

func (r *tooltipTextReader) read(n *node, bubble bool) {
	if n.deleted || n != r.root && n.tooltipOwner != nil {
		return
	}
	if !bubble && (n.props.ElementsHidden || n.style.Display == DisplayNone || n.style.Visibility == VisibilityHidden) {
		return
	}
	if n.kind != 0 {
		var part string
		switch {
		case n.props.Label != "":
			part = n.props.Label
		case n.text != nil:
			part = driver.ShownText(n.text.text.Text, n.text.text.Spans, n.text.attachmentLabels())
		}
		if words := tooltipWords(part); words != "" {
			switch {
			case r.text.Len() > 0:
				r.text.WriteByte(' ')
				r.text.WriteString(words)
			case r.first != "":
				r.text.Grow(len(r.first) + 1 + len(words))
				r.text.WriteString(r.first)
				r.text.WriteByte(' ')
				r.text.WriteString(words)
			default:
				r.first = words
			}
			return
		}
	}
	for _, c := range n.children {
		r.read(c, bubble && n.kind == 0)
	}
}

// tooltipText reads the content of each bubble even while the bubble itself is hidden. Visibility and accessibility choices inside it still apply.
func tooltipText(root *node) string {
	r := tooltipTextReader{root: root}
	r.read(root, true)
	if r.text.Len() > 0 {
		return r.text.String()
	}
	return r.first
}

// plainTooltip reports whether the tooltip under root says all it shows in text: views and texts alone, without an image, a field or a view placed in a text.
func plainTooltip(root *node) bool {
	for _, c := range root.children {
		if c.deleted || c.kind != 0 && c.hoist == nil && (c.props.ElementsHidden || c.style.Display == DisplayNone || c.style.Visibility == VisibilityHidden) {
			continue
		}
		if c.kind != 0 && c.kind != driver.KindView && c.kind != driver.KindText || c.text != nil && c.text.attachments > 0 || !plainTooltip(c) {
			return false
		}
	}
	return true
}

func isTooltipTarget(n *node) bool {
	return n.kind != 0 && n.props.Accessible != driver.AccessibleNo &&
		(n.props.Accessible == AccessibleYes || n.props.Role != RoleNone || n.props.Label != "" || n.props.Focusable ||
			n.text != nil || n.input != nil || n.native != nil || n.h.press != nil || n.h.longPress != nil ||
			n.h.pressDown != nil || n.h.pressUp != nil)
}

func appendTooltipTargets(dst []*node, anchor, n *node) []*node {
	if n.deleted || n.tooltipOwner != nil || n.hoist != nil || n.props.ElementsHidden ||
		n.style.Display == DisplayNone || n.style.Visibility == VisibilityHidden || n != anchor && n.tip != nil {
		return dst
	}
	if isTooltipTarget(n) {
		return append(dst, n)
	}
	for _, c := range n.children {
		dst = appendTooltipTargets(dst, anchor, c)
	}
	return dst
}

func collectTooltipTargets(dst []*node, anchor *node) []*node {
	dst = appendTooltipTargets(dst[:0], anchor, anchor)
	if len(dst) == 0 && labelVisible(anchor) {
		dst = append(dst, anchor)
	}
	return dst
}

// tooltipTargets unwraps a trigger's decorative containers, so a tooltip around a button describes that button, rather than an anonymous wrapper.
func tooltipTargets(anchor *node) []*node {
	return collectTooltipTargets(nil, anchor)
}

// markTooltipAncestors marks n and its logical ancestors with flagHasTooltip
// so visibility or structural changes above a tooltip anchor invalidate
// tooltip descriptions.
func (t *Tree) markTooltipAncestors(n *node) {
	for p := n; p != nil && !p.hasFlag(flagHasTooltip); p = p.parent {
		p.flags |= flagHasTooltip
	}
}

func (t *Tree) queueDirtyTooltip(anchor *node) {
	if anchor == nil || anchor.tip == nil || t.tooltipsDirty || anchor.tip.dirty {
		return
	}
	anchor.tip.dirty = true
	t.dirtyTooltips = append(t.dirtyTooltips, anchor)
}

// noteTooltipChange marks tooltip descriptions dirty when a change to n may
// affect a tooltip's text, targets, visibility, or trigger label.
func (t *Tree) noteTooltipChange(n *node) {
	if n == nil || len(t.tooltips) == 0 {
		return
	}
	for p := n; p != nil; p = p.parent {
		if p.tooltipOwner != nil {
			if tip := p.tooltipOwner.tip; tip != nil {
				tip.textDirty = true
			}
			t.queueDirtyTooltip(p.tooltipOwner)
			return
		}
		if p.tip != nil {
			t.queueDirtyTooltip(p)
			return
		}
	}
	if !t.tooltipsDirty && n.hasFlag(flagHasTooltip) {
		if !n.created || n.hoist != nil || n.sent.props == nil || n.props.ElementsHidden != n.sent.props.ElementsHidden {
			t.tooltipsDirty = true
		}
	}
}

// updateTooltipDescriptions runs after text and visible labels resolve. Keep the app's description separate from this projection, so changes, removal and nested tooltips restore the control's own description.
func (t *Tree) updateTooltipDescriptions() {
	if len(t.tooltips) == 0 && len(t.described) == 0 && len(t.dirtyTooltips) == 0 {
		t.tooltipsDirty = false
		return
	}
	if !t.tooltipsDirty && !t.checking {
		if len(t.dirtyTooltips) == 0 {
			return
		}
		// Fast incremental path: only recompute anchors queued in dirtyTooltips.
		// If any dirty anchor is nested inside another tooltip anchor, fall back
		// to a full sweep so inner/outer target precedence stays exact.
		for _, anchor := range t.dirtyTooltips {
			for p := anchor.parent; p != nil; p = p.parent {
				if p.tip != nil {
					t.tooltipsDirty = true
					break
				}
			}
			if t.tooltipsDirty {
				break
			}
		}
		if !t.tooltipsDirty {
			var scratch [4]*node
			for _, anchor := range t.dirtyTooltips {
				tip := anchor.tip
				if tip == nil {
					continue
				}
				tip.dirty = false
				var newTargets []*node
				var text string
				if !anchor.deleted && t.labelMounted(anchor) && labelVisible(anchor) {
					if tip.textDirty {
						tip.cachedText = tooltipText(tip.content)
						tip.cachedPlain = plainTooltip(tip.content)
						tip.textDirty = false
					}
					text = tip.cachedText
					if text != "" {
						newTargets = collectTooltipTargets(scratch[:0], anchor)
					}
				}
				for _, old := range tip.targets {
					if old.deleted || old.tooltipDescription == "" {
						continue
					}
					if !slices.Contains(newTargets, old) {
						old.nodeExtra.tooltipDescription, old.nodeExtra.tooltipNames = "", false
						t.touch(old)
					}
				}
				if tip.targets == nil {
					tip.targets = tip.targetBuf[:0]
				}
				prevLen := len(tip.targets)
				tip.targets = append(tip.targets[:0], newTargets...)
				if len(tip.targets) < prevLen {
					clear(tip.targets[len(tip.targets):prevLen])
				}
				plain := len(newTargets) == 1 && tip.cachedPlain
				for _, n := range newTargets {
					wasEmpty := n.tooltipDescription == ""
					changed := text != n.tooltipDescription || plain != n.tooltipNames
					if changed {
						n.ownExtra().tooltipDescription, n.ownExtra().tooltipNames = text, plain
						if wasEmpty {
							t.described = append(t.described, n)
						}
						t.touch(n)
					}
					if changed || n.dirty {
						if p := n.sentProps(); p.Description != n.sent.props.Description || p.Label != n.sent.props.Label {
							t.touch(n)
						}
					}
				}
			}
			// The touches above queued their anchors again, for what is up to date now.
			for _, anchor := range t.dirtyTooltips {
				if anchor.tip != nil {
					anchor.tip.dirty = false
				}
			}
			clear(t.dirtyTooltips)
			t.dirtyTooltips = t.dirtyTooltips[:0]
			if len(t.tooltips) > 128 {
				live := t.tooltips[:0]
				for _, a := range t.tooltips {
					if !a.deleted {
						live = append(live, a)
					}
				}
				if len(live) < len(t.tooltips) {
					clear(t.tooltips[len(live):])
					t.tooltips = live
				}
			}
			return
		}
	}
	t.tooltipsDirty = false
	for _, anchor := range t.dirtyTooltips {
		if anchor.tip != nil {
			anchor.tip.dirty = false
		}
	}
	clear(t.dirtyTooltips)
	t.dirtyTooltips = t.dirtyTooltips[:0]
	live := t.tooltips[:0]
	next := t.tooltipNext
	if next == nil {
		next = make(map[*node]tooltipDesc, len(t.tooltips))
		t.tooltipNext = next
	} else {
		clear(next)
	}
	for _, anchor := range t.tooltips {
		if anchor.deleted || anchor.tip == nil {
			continue
		}
		live = append(live, anchor)
		tip := anchor.tip
		tip.dirty = false
		if tip.targets == nil {
			tip.targets = tip.targetBuf[:0]
		}
		if !t.labelMounted(anchor) || !labelVisible(anchor) {
			clear(tip.targets)
			tip.targets = tip.targets[:0]
			continue
		}
		if tip.textDirty || t.fullRound {
			tip.cachedText = tooltipText(tip.content)
			tip.cachedPlain = plainTooltip(tip.content)
			tip.textDirty = false
		}
		if text := tip.cachedText; text != "" {
			prevLen := len(tip.targets)
			targets := collectTooltipTargets(tip.targets, anchor)
			if len(targets) < prevLen {
				clear(targets[len(targets):prevLen])
			}
			tip.targets = targets
			// A tooltip around several controls names none of them.
			plain := len(targets) == 1 && tip.cachedPlain
			desc := tooltipDesc{text: text, plain: plain}
			for _, target := range targets {
				next[target] = desc
			}
		} else {
			clear(tip.targets)
			tip.targets = tip.targets[:0]
		}
	}
	clear(t.tooltips[len(live):])
	t.tooltips = live
	for _, n := range t.described {
		if !n.deleted && next[n].text == "" && n.tooltipDescription != "" {
			n.nodeExtra.tooltipDescription, n.nodeExtra.tooltipNames = "", false
			t.touch(n)
		}
	}
	clear(t.described)
	t.described = t.described[:0]
	for n, desc := range next {
		changed := desc.text != n.tooltipDescription || desc.plain != n.tooltipNames
		if changed {
			n.ownExtra().tooltipDescription, n.ownExtra().tooltipNames = desc.text, desc.plain
			t.touch(n)
		}
		// The tooltip can stay unchanged while the trigger's visible name changes to or from the same words.
		if changed || n.dirty || t.fullRound {
			if p := n.sentProps(); p.Description != n.sent.props.Description || p.Label != n.sent.props.Label {
				t.touch(n)
			}
		}
		t.described = append(t.described, n)
	}
	clear(next)
}
