package core

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// labelRelations keeps declared refs separate from their projection. In particular, removing an association must restore the label's own states.
type labelRelations struct {
	forRef            *Ref
	by                []*Ref
	describedBy       []*Ref
	activeDescendant  *Ref
	activeCell        *node
	activeCellGen     uint64
	controls          []*Ref
	target            *node
	name              string
	description       string
	ids               *[]NodeID
	activeID          NodeID
	controlIDs        *[]NodeID
	disabled, invalid bool
	registered        bool
}

func (t *Tree) setLabels(n *node, target *Ref, by []*Ref) {
	if n.labels == nil {
		if target == nil && len(by) == 0 {
			return
		}
		n.ownExtra().labels = new(labelRelations)
	}
	l := n.labels
	l.forRef, l.by = target, slices.Clone(by)
	t.registerLabels(n)
}

// setDescribedBy describes n by the visible elements of refs, as setLabels names it.
func (t *Tree) setDescribedBy(n *node, refs []*Ref) {
	if n.labels == nil {
		if len(refs) == 0 {
			return
		}
		n.ownExtra().labels = new(labelRelations)
	}
	n.labels.describedBy = slices.Clone(refs)
	t.registerLabels(n)
}

func (t *Tree) bindActiveDescendant(cx *Scope, n *node, ref *Ref, fn func() *Ref) {
	switch {
	case fn == nil:
		t.setActiveDescendant(n, ref)
	case cx == nil:
		t.setActiveDescendant(n, fn())
	default:
		cx.renderEffect(func() {
			t.setActiveDescendant(n, fn())
		})
	}
}

func (t *Tree) setActiveDescendant(n *node, ref *Ref) {
	if n.labels == nil {
		if ref == nil {
			return
		}
		n.ownExtra().labels = new(labelRelations)
	}
	l := n.labels
	if l.activeDescendant == ref {
		return
	}
	l.activeDescendant = ref
	l.activeCell = nil
	l.activeCellGen = 0
	if ref != nil && ref.t == t && ref.n != nil && !ref.n.deleted {
		l.activeCell, l.activeCellGen = listCellOf(ref.n)
	}
	t.registerLabels(n)
	t.touch(n)
}

func (t *Tree) bindControls(cx *Scope, n *node, refs []*Ref, fn func() []*Ref) {
	switch {
	case fn == nil:
		t.setControls(n, refs)
	case cx == nil:
		t.setControls(n, fn())
	default:
		cx.renderEffect(func() {
			t.setControls(n, fn())
		})
	}
}

func (t *Tree) setControls(n *node, refs []*Ref) {
	if n.labels == nil {
		if len(refs) == 0 {
			return
		}
		n.ownExtra().labels = new(labelRelations)
	}
	if slices.Equal(n.labels.controls, refs) {
		return
	}
	n.labels.controls = slices.Clone(refs)
	t.registerLabels(n)
	t.touch(n)
}

// listCellOf returns the nearest enclosing core.List cell wrapper node and its
// current recycle generation, or (nil, 0) when n is not inside a list cell.
func listCellOf(n *node) (*node, uint64) {
	for p := n; p != nil; p = p.parent {
		if p.nodeExtra != &zeroExtra && p.cellRecycle != 0 {
			return p, p.cellRecycle
		}
	}
	return nil, 0
}

func (t *Tree) registerLabels(n *node) {
	if l := n.labels; !l.registered {
		l.registered = true
		t.labels = append(t.labels, n)
	}
}

// labelRef accepts only live, visible refs in the same surface and confinement. Naming must not expose a sandbox's surrounding views either.
func (t *Tree) labelRef(source *node, r *Ref) *node {
	if r == nil || r.t != t || !t.labelMounted(r.n) || !t.labelMounted(source) || r.n == source || confinement(source.owner) != confinement(r.n.owner) {
		return nil
	}
	if !labelVisible(source) || !labelVisible(r.n) {
		return nil
	}
	return r.n
}

func (t *Tree) labelMounted(n *node) bool {
	if n == nil || n.deleted {
		return false
	}
	for p := n; p != nil; p = p.parent {
		if p == t.view {
			return true
		}
	}
	return false
}

func labelVisible(n *node) bool {
	for p := n; p != nil; p = p.parent {
		if p.deleted || p.style.Display == DisplayNone || p.style.Visibility == VisibilityHidden || p.props.ElementsHidden || p.hoist != nil && p.hoist.dismissed {
			return false
		}
	}
	return true
}

func (n *node) labelTarget() *node {
	if l := n.labels; l != nil {
		return l.target
	}
	return nil
}

// isDisabled reports whether n is disabled without copying driver.ViewProps.
func (n *node) isDisabled() bool {
	if n.props.Disabled {
		return true
	}
	if n.nodeExtra != &zeroExtra {
		if n.input != nil && n.input.config.Disabled {
			return true
		}
		if n.native != nil && n.labelProps().Disabled {
			return true
		}
		if l := n.labels; l != nil && l.disabled {
			return true
		}
	}
	return false
}

// labelProps applies state projection without changing the element's props.
func (n *node) labelProps() driver.ViewProps {
	p := *n.props
	if n.nodeExtra != &zeroExtra {
		if n.input != nil && n.input.config.Disabled {
			p.Disabled = true
		}
		if nn := n.native; nn != nil && driver.IsSystemControl(nn.component) {
			disabled, _ := nn.props["disabled"].(bool)
			p.Disabled = p.Disabled || disabled
		}
		if l := n.labels; l != nil {
			p.Disabled = p.Disabled || l.disabled
			p.Invalid = p.Invalid || l.invalid
		}
	}
	return p
}

// labelScratch holds reusable temporary maps and slice buffers for Tree.updateLabels
// so steady-state commits with mounted labelled controls avoid per-commit allocations.
// All *node and string entries are cleared before updateLabels returns.
type labelScratch struct {
	by         map[*node][]*node
	targets    map[*node]*node
	described  map[*node][]*node
	controlled map[*node][]*node
	involved   map[*node]struct{}
	tabs       map[*node][]*node
	acyclic    map[*node][]*node
	seen       map[*node]struct{}

	slicePool  [][]*node
	ids        []NodeID
	controlIDs []NodeID
	parts      []string
	notes      []string
	pathA      []int
	pathB      []int
}

func (s *labelScratch) popSlice() []*node {
	if n := len(s.slicePool); n > 0 {
		list := s.slicePool[n-1]
		s.slicePool[n-1] = nil
		s.slicePool = s.slicePool[:n-1]
		return list
	}
	return nil
}

func (s *labelScratch) appendUnique(m *map[*node][]*node, k, v *node) {
	if *m == nil {
		*m = make(map[*node][]*node)
	}
	list := (*m)[k]
	if slices.Contains(list, v) {
		return
	}
	if list == nil {
		list = s.popSlice()
	}
	(*m)[k] = append(list, v)
}

func (s *labelScratch) appendNode(m *map[*node][]*node, k, v *node) {
	if *m == nil {
		*m = make(map[*node][]*node)
	}
	list := (*m)[k]
	if list == nil {
		list = s.popSlice()
	}
	(*m)[k] = append(list, v)
}

func (s *labelScratch) recycleMap(m map[*node][]*node) {
	if len(m) == 0 {
		return
	}
	for _, list := range m {
		clear(list)
		if cap(list) > 0 && cap(list) <= 64 && len(s.slicePool) < 1024 {
			s.slicePool = append(s.slicePool, list[:0])
		}
	}
	clear(m)
}

func (s *labelScratch) reset() {
	s.recycleMap(s.by)
	s.recycleMap(s.described)
	s.recycleMap(s.controlled)
	s.recycleMap(s.tabs)
	s.recycleMap(s.acyclic)
	clear(s.targets)
	clear(s.involved)
	clear(s.seen)
	clear(s.parts)
	s.parts = s.parts[:0]
	clear(s.notes)
	s.notes = s.notes[:0]
	s.ids = s.ids[:0]
	s.controlIDs = s.controlIDs[:0]
	s.pathA = s.pathA[:0]
	s.pathB = s.pathB[:0]
}

func (s *labelScratch) reaches(n, goal *node) bool {
	if n == goal {
		return true
	}
	if s.seen == nil {
		s.seen = make(map[*node]struct{})
	}
	if _, ok := s.seen[n]; ok {
		return false
	}
	s.seen[n] = struct{}{}
	for _, src := range s.by[n] {
		if s.reaches(src, goal) {
			return true
		}
	}
	return false
}

func (s *labelScratch) hasName(n *node) bool {
	if _, ok := s.seen[n]; ok {
		return false
	}
	if sources := s.by[n]; len(sources) > 0 {
		if s.seen == nil {
			s.seen = make(map[*node]struct{})
		}
		s.seen[n] = struct{}{}
		found := slices.ContainsFunc(sources, s.hasName)
		delete(s.seen, n)
		if found {
			return true
		}
	}
	if n.props.Label != "" {
		return strings.TrimSpace(n.props.Label) != ""
	}
	if tn := n.text; tn != nil {
		return strings.TrimSpace(driver.ShownText(tn.text.Text, tn.text.Spans, tn.attachmentLabels())) != ""
	}
	if len(n.children) == 0 {
		return false
	}
	if s.seen == nil {
		s.seen = make(map[*node]struct{})
	}
	s.seen[n] = struct{}{}
	found := false
	for _, c := range n.children {
		if labelVisible(c) && s.hasName(c) {
			found = true
			break
		}
	}
	delete(s.seen, n)
	return found
}

func (s *labelScratch) nodeName(n *node, prev string) string {
	if _, ok := s.seen[n]; ok {
		return ""
	}
	if sources := s.by[n]; len(sources) > 0 {
		if s.seen == nil {
			s.seen = make(map[*node]struct{})
		}
		s.seen[n] = struct{}{}
		res := s.joinNodeNames(sources, prev, false)
		delete(s.seen, n)
		if res != "" {
			return res
		}
	}
	if n.props.Label != "" {
		return strings.TrimSpace(n.props.Label)
	}
	if tn := n.text; tn != nil {
		return strings.TrimSpace(driver.ShownText(tn.text.Text, tn.text.Spans, tn.attachmentLabels()))
	}
	if len(n.children) == 0 {
		return ""
	}
	if s.seen == nil {
		s.seen = make(map[*node]struct{})
	}
	s.seen[n] = struct{}{}
	res := s.joinNodeNames(n.children, prev, true)
	delete(s.seen, n)
	return res
}

func (s *labelScratch) joinNodeNames(nodes []*node, prev string, checkVisible bool) string {
	if len(nodes) == 1 {
		child := nodes[0]
		if checkVisible && !labelVisible(child) {
			return ""
		}
		return s.nodeName(child, prev)
	}
	base := len(s.parts)
	var first string
	count := 0
	for _, child := range nodes {
		if checkVisible && !labelVisible(child) {
			continue
		}
		text := s.nodeName(child, "")
		if text == "" {
			continue
		}
		if count == 0 {
			first = text
		} else {
			if count == 1 {
				s.parts = append(s.parts, first)
			}
			s.parts = append(s.parts, text)
		}
		count++
	}
	if count == 0 {
		return ""
	}
	if count == 1 {
		return first
	}
	parts := s.parts[base:]
	var res string
	if prev != "" && equalJoined(prev, parts) {
		res = prev
	} else {
		res = strings.Join(parts, " ")
	}
	clear(parts)
	s.parts = s.parts[:base]
	return res
}

func equalJoined(want string, parts []string) bool {
	if len(parts) == 0 {
		return want == ""
	}
	if len(parts) == 1 {
		return want == parts[0]
	}
	n := len(parts) - 1
	for _, p := range parts {
		n += len(p)
	}
	if len(want) != n {
		return false
	}
	off := 0
	for i, p := range parts {
		if i > 0 {
			if want[off] != ' ' {
				return false
			}
			off++
		}
		if want[off:off+len(p)] != p {
			return false
		}
		off += len(p)
	}
	return true
}

func nodePath(dst []int, n *node) ([]int, bool) {
	if n == nil || n.deleted || n.parent == nil {
		return dst[:0], false
	}
	for p := n; p.parent != nil; p = p.parent {
		dst = append(dst, slices.Index(p.parent.children, p))
	}
	slices.Reverse(dst)
	return dst, true
}

func (s *labelScratch) nodeBefore(a, b *node) bool {
	var okA bool
	s.pathA, okA = nodePath(s.pathA[:0], a)
	s.pathB, _ = nodePath(s.pathB[:0], b)
	for i := range min(len(s.pathA), len(s.pathB)) {
		if s.pathA[i] != s.pathB[i] {
			return s.pathA[i] < s.pathB[i]
		}
	}
	return len(s.pathA) < len(s.pathB) && okA
}

// updateLabels visits registered associations, not every view. It runs after text preparation, so names include the current visible spans and attachments. Refs may acquire or lose their node without a prop changing.
func (t *Tree) updateLabels() bool {
	if len(t.labels) == 0 && len(t.labelled) == 0 {
		return false
	}
	s := t.labelScratch
	if s == nil {
		s = new(labelScratch)
		t.labelScratch = s
	}
	if s.involved == nil {
		s.involved = make(map[*node]struct{})
	}
	live := t.labels[:0]
	for _, n := range t.labels {
		if n.deleted {
			continue
		}
		live = append(live, n)
		s.involved[n] = struct{}{}
		if !t.labelMounted(n) {
			continue
		}
		l := n.labels
		for _, r := range l.by {
			if source := t.labelRef(n, r); source != nil {
				s.appendUnique(&s.by, n, source)
			}
		}
		for _, r := range l.describedBy {
			if source := t.labelRef(n, r); source != nil {
				s.appendUnique(&s.described, n, source)
			}
		}
		for _, r := range l.controls {
			if target := t.labelRef(n, r); target != nil {
				s.appendUnique(&s.controlled, n, target)
			}
		}
		if target := t.labelRef(n, l.forRef); target != nil {
			if s.targets == nil {
				s.targets = make(map[*node]*node)
			}
			s.targets[n] = target
			s.involved[target] = struct{}{}
		}
	}
	clear(t.labels[len(live):])
	t.labels = live
	// Implicit labels follow document order even when a region moves or a later-mounted label is inserted before an existing one.
	for label, target := range s.targets {
		if target.props.Label == "" && (target.labels == nil || len(target.labels.by) == 0) {
			s.appendNode(&s.by, target, label)
		}
	}
	// A tab panel without a name of its own is named by the tab that controls it, as ARIA's tabs pattern labels each panel by its tab; a panel several tabs share takes the selected one's.
	for n, panels := range s.controlled {
		if n.props.Role != RoleTab {
			continue
		}
		for _, panel := range panels {
			// A LabelFor that targets the panel is a name of its own too, already in by.
			if panel.props.Role == RoleTabPanel && panel.props.Label == "" && (panel.labels == nil || len(panel.labels.by) == 0) && len(s.by[panel]) == 0 {
				s.appendNode(&s.tabs, panel, n)
			}
		}
	}
	for panel, sources := range s.tabs {
		if len(sources) > 1 {
			sources = slices.DeleteFunc(sources, func(tab *node) bool { return !tab.props.Selected })
		}
		if len(sources) > 0 {
			for _, src := range sources {
				s.appendNode(&s.by, panel, src)
			}
			s.involved[panel] = struct{}{}
		}
	}
	for n, sources := range s.by {
		if len(sources) > 1 && (n.labels == nil || len(n.labels.by) == 0) {
			slices.SortFunc(sources, func(a, b *node) int {
				if a == b {
					return 0
				}
				if s.nodeBefore(a, b) {
					return -1
				}
				return 1
			})
		}
	}
	// Drop every edge participating in a cycle, rather than making the result depend on map traversal order. A text's own label still works.
	hasCycle := false
	for n, sources := range s.by {
		for _, src := range sources {
			if src == n {
				hasCycle = true
				break
			}
			if len(s.by[src]) == 0 {
				continue
			}
			clear(s.seen)
			if s.reaches(src, n) {
				hasCycle = true
				break
			}
		}
		if hasCycle {
			break
		}
	}
	if hasCycle {
		for n, sources := range s.by {
			for _, src := range sources {
				if src == n {
					continue
				}
				if len(s.by[src]) > 0 {
					clear(s.seen)
					if s.reaches(src, n) {
						continue
					}
				}
				s.appendNode(&s.acyclic, n, src)
			}
		}
		s.by, s.acyclic = s.acyclic, s.by
		s.recycleMap(s.acyclic)
	}
	clear(s.seen)
	// The old targets also need a turn: their last label may have gone.
	for _, n := range t.labelled {
		if !n.deleted {
			s.involved[n] = struct{}{}
		}
	}
	clear(t.labelled)
	t.labelled = t.labelled[:0]
	changed := false
	for n := range s.involved {
		if n.labels == nil {
			n.ownExtra().labels = new(labelRelations)
		}
		l := n.labels
		s.ids = s.ids[:0]
		var text string
		if sources := s.by[n]; len(sources) > 0 {
			for _, src := range sources {
				if s.hasName(src) {
					s.ids = append(s.ids, src.id)
				}
			}
			if len(s.ids) > 0 {
				text = s.nodeName(n, l.name)
			}
		}
		target := s.targets[n]
		if text == "" && target != nil {
			text = s.nodeName(n, l.name)
		}
		var oldIDs []NodeID
		if l.ids != nil {
			oldIDs = *l.ids
		}
		idsChanged := !slices.Equal(s.ids, oldIDs)
		if idsChanged {
			l.ids = nil
			if len(s.ids) > 0 {
				cloned := slices.Clone(s.ids)
				l.ids = &cloned
			}
		}
		var description string
		if descSources := s.described[n]; len(descSources) > 0 {
			if s.seen == nil {
				s.seen = make(map[*node]struct{})
			}
			s.seen[n] = struct{}{}
			s.notes = s.notes[:0]
			for _, src := range descSources {
				if note := s.nodeName(src, ""); note != "" {
					s.notes = append(s.notes, note)
				}
			}
			delete(s.seen, n)
			if len(s.notes) == 1 {
				description = s.notes[0]
			} else if len(s.notes) > 1 {
				if equalJoined(l.description, s.notes) {
					description = l.description
				} else {
					description = strings.Join(s.notes, " ")
				}
			}
			clear(s.notes)
			s.notes = s.notes[:0]
		}
		disabled, invalid := false, false
		if target != nil {
			if s.targets[target] == nil {
				disabled = target.props.Disabled || target.input != nil && target.input.config.Disabled
				if nn := target.native; nn != nil && driver.IsSystemControl(nn.component) {
					off, _ := nn.props["disabled"].(bool)
					disabled = disabled || off
				}
				invalid = target.props.Invalid
			} else {
				if s.seen == nil {
					s.seen = make(map[*node]struct{})
				}
				s.seen[n] = struct{}{}
				for cur := target; cur != nil; cur = s.targets[cur] {
					if _, ok := s.seen[cur]; ok {
						break
					}
					s.seen[cur] = struct{}{}
					disabled = disabled || cur.props.Disabled || cur.input != nil && cur.input.config.Disabled
					if nn := cur.native; nn != nil && driver.IsSystemControl(nn.component) {
						off, _ := nn.props["disabled"].(bool)
						disabled = disabled || off
					}
					invalid = invalid || cur.props.Invalid
				}
				clear(s.seen)
			}
		}
		if l.activeCell != nil && l.activeCell.deleted {
			l.activeCell, l.activeCellGen = nil, 0
		}
		var activeID NodeID
		if l.activeDescendant != nil {
			if activeTarget := t.labelRef(n, l.activeDescendant); activeTarget != nil {
				cell, gen := listCellOf(activeTarget)
				switch {
				case cell == nil:
					l.activeCell, l.activeCellGen = nil, 0
					activeID = activeTarget.id
				case l.activeCell == nil:
					l.activeCell, l.activeCellGen = cell, gen
					activeID = activeTarget.id
				case l.activeCell == cell && l.activeCellGen == gen:
					activeID = activeTarget.id
				case l.activeCell == cell:
					// The list cell was spared or recycled to another row.
				default:
					// The ref was rebound to a freshly mounted cell.
					l.activeCell, l.activeCellGen = cell, gen
					activeID = activeTarget.id
				}
			}
		}
		activeChanged := l.activeID != activeID
		if activeChanged {
			l.activeID = activeID
		}
		s.controlIDs = s.controlIDs[:0]
		for _, ctrl := range s.controlled[n] {
			s.controlIDs = append(s.controlIDs, ctrl.id)
		}
		var oldControlIDs []NodeID
		if l.controlIDs != nil {
			oldControlIDs = *l.controlIDs
		}
		controlsChanged := !slices.Equal(s.controlIDs, oldControlIDs)
		if controlsChanged {
			l.controlIDs = nil
			if len(s.controlIDs) > 0 {
				cloned := slices.Clone(s.controlIDs)
				l.controlIDs = &cloned
			}
		}
		labelChanged := l.name != text || l.description != description || l.target != target || l.disabled != disabled || l.invalid != invalid || idsChanged
		if labelChanged {
			l.name, l.description, l.target, l.disabled, l.invalid = text, description, target, disabled, invalid
			if t.restyle(n) {
				t.markLayout(n)
			}
			t.restyleGroup(n)
			changed = true
		} else if activeChanged || controlsChanged {
			t.mark(n)
		}
		if l.target != nil || l.ids != nil || l.description != "" || l.activeID != 0 || l.controlIDs != nil {
			t.labelled = append(t.labelled, n)
		}
	}
	s.reset()
	return changed
}

// labelActive prevents a label in a modal from activating a control below it. The backend checks focus placement too, but the action runs here.
func (t *Tree) labelActive(n *node) bool {
	for _, host := range append([]*node{t.view}, t.frames...) {
		top := topModal(host)
		if top == nil {
			continue
		}
		modals := []*node{top}
		for next := topModal(top); next != nil; next = topModal(top) {
			top = next
			modals = append(modals, top)
		}
		insideHost, above := host == t.view, false
		for p := n; p != nil; p = p.parent {
			insideHost = insideHost || p == host
			above = above || p == top || slices.ContainsFunc(modals, func(m *node) bool { return aboveModal(p, m) })
		}
		if insideHost && !above {
			return false
		}
	}
	return true
}

func (t *Tree) pressLabel(n *node, ev driver.Event) {
	if n.labels == nil || n.deleted {
		return
	}
	target := t.labelRef(n, n.labels.forRef)
	if target == nil || n.labelProps().Disabled || target.labelProps().Disabled ||
		!t.labelActive(n) || !t.labelActive(target) || !t.mayMoveFocus(n.owner) || !t.mayMoveFocus(target.owner) {
		return
	}
	t.focusNoReveal = target
	t.command(driver.ItemFocus, target)
	if nn := target.native; nn != nil && driver.IsSystemControl(nn.component) {
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemNativeCommand, ID: target.id, Value: "activate"})
		return
	}
	if fn := target.h.press; fn != nil {
		e := pressOf(ev)
		e.Keyboard = t.modality == driver.ModalityKeyboard
		// Positions on the label are not coordinates inside the control.
		e.Position = Point{}
		t.within(target.owner, func() { fn(e) })
	} else if target.h.action != nil && target.props.HasAction(driver.ActionActivate) {
		t.within(target.owner, func() { target.h.action(driver.ActionActivate) })
	}
}
