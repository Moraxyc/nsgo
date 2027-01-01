package core

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Importance is importantForAccessibility, Android's name for Accessible
// and AccessibilityElementsHidden in one prop.
type Importance uint8

const (
	// ImportantAuto leaves it to the view's other props.
	ImportantAuto Importance = iota
	// ImportantYes is Accessible.
	ImportantYes
	// ImportantNo makes the view no element; its descendants still are.
	ImportantNo
	// ImportantNoHideDescendants hides the view and its subtree.
	ImportantNoHideDescendants
)

// SetAccessibilityFocus moves the screen reader's focus to the element, as after a change the user should hear about first. The web and desktops move the keyboard focus with it, to a field at least, so under a confined owner it does only as Scope.Confine allows.
func (r *Ref) SetAccessibilityFocus() {
	if r.placed() && r.t.coveredPage(r.n) == nil && r.t.mayMoveFocus(r.n.owner) {
		r.t.command(driver.ItemAccessibilityFocus, r.n)
	}
}

// SetAccessibilityFocusNode moves the screen reader's focus to the CanvasNode
// with the given ID (or TestID when ID is empty) inside the referenced Canvas.
// Under a confined owner it does only as Scope.Confine allows.
func (r *Ref) SetAccessibilityFocusNode(id string) {
	if id != "" && r.placed() && r.t.coveredPage(r.n) == nil && r.t.mayMoveFocus(r.n.owner) {
		r.t.commands = append(r.t.commands, driver.MountItem{
			Kind:  driver.ItemAccessibilityFocus,
			ID:    r.n.id,
			Value: id,
		})
		r.t.changed = true
	}
}

// a11y is what an element's accessibility props are bound from.
type a11y struct {
	labelFunc       func() string
	hintFunc        func() string
	descriptionFunc func() string
	value           func() AccessibilityValue
	expanded        func() bool
	expandable      func() bool
	hidden          func() bool
	actions         []AccessibilityAction
	actionsFunc     func() []AccessibilityAction
	accessible      bool
	important       Importance
}

// bindAccessibility sets n's accessibility props from a and binds those
// that change.
func (t *Tree) bindAccessibility(cx *Scope, n *node, a a11y) {
	if a.important == ImportantAuto && !a.accessible && len(a.actions) == 0 && a.actionsFunc == nil &&
		a.labelFunc == nil && a.hintFunc == nil && a.descriptionFunc == nil &&
		a.value == nil && a.expanded == nil && a.hidden == nil && n.props.Actions == nil && !n.props.ElementsHidden {
		return
	}
	p := n.ownProps()
	switch {
	case a.important == ImportantNo || a.important == ImportantNoHideDescendants:
		p.Accessible = driver.AccessibleNo
	case a.accessible || a.important == ImportantYes:
		p.Accessible = AccessibleYes
		t.hasGroups = true
	}
	switch {
	case a.actionsFunc == nil:
		t.updateAccessibilityActions(n, a.actions)
	case cx == nil:
		t.updateAccessibilityActions(n, a.actionsFunc())
	default:
		cx.renderEffect(func() {
			t.updateAccessibilityActions(n, a.actionsFunc())
		})
	}
	t.bindAccessibilityText(cx, n, &p.Label, a.labelFunc)
	t.bindAccessibilityText(cx, n, &p.Hint, a.hintFunc)
	t.bindAccessibilityText(cx, n, &p.Description, a.descriptionFunc)
	if a.value != nil {
		cx.renderEffect(func() {
			p.Value = a.value()
			t.touch(n)
		})
	}
	if a.expanded != nil {
		p.Expandable = true
		cx.renderEffect(func() {
			if a.expandable != nil {
				p.Expandable = a.expandable()
			}
			p.Expanded = a.expanded()
			t.touch(n)
			t.restyleExpanded(n)
		})
	}
	always := a.important == ImportantNoHideDescendants
	p.ElementsHidden = always
	if a.hidden != nil && !always {
		cx.renderEffect(func() {
			p.ElementsHidden = a.hidden()
			t.touch(n)
		})
	}
}

// updateAccessibilityActions publishes a stable snapshot for the backend.
func (t *Tree) updateAccessibilityActions(n *node, actions []AccessibilityAction) {
	if slices.Equal(n.props.ActionList(), actions) {
		return
	}
	p := n.ownProps()
	p.Actions = nil
	if len(actions) > 0 {
		snapshot := slices.Clone(actions)
		p.Actions = &snapshot
	}
	t.touch(n)
}

// setDragFiles publishes a stable snapshot of the files a drag on n carries out of the app, nil for none.
func (t *Tree) setDragFiles(n *node, files []string) {
	if slices.Equal(n.props.DragFileList(), files) && (n.props.DragFiles == nil) == (len(files) == 0) {
		return
	}
	p := n.ownProps()
	p.DragFiles = nil
	if len(files) > 0 {
		snapshot := slices.Clone(files)
		p.DragFiles = &snapshot
	}
	t.touch(n)
}

// bindSelectionActions publishes a selection area's custom native menu actions, reactively when fn is set.
func (t *Tree) bindSelectionActions(cx *Scope, n *node, actions []SelectionAction, fn func() []SelectionAction) {
	switch {
	case fn == nil:
		t.updateSelectionActions(n, actions)
	case cx == nil:
		t.updateSelectionActions(n, fn())
	default:
		cx.renderEffect(func() {
			t.updateSelectionActions(n, fn())
		})
	}
}

func (t *Tree) updateSelectionActions(n *node, actions []SelectionAction) {
	if slices.Equal(n.props.SelectionActionList(), actions) {
		return
	}
	p := n.ownProps()
	p.SelectionActions = nil
	if len(actions) > 0 {
		snapshot := slices.Clone(actions)
		p.SelectionActions = &snapshot
	}
	t.touch(n)
}

// bindAccessibilityText updates a spoken name, hint or description on the same view.
func (t *Tree) bindAccessibilityText(cx *Scope, n *node, dst *string, text func() string) {
	if text != nil {
		cx.renderEffect(func() {
			if value := text(); value != *dst {
				*dst = value
				t.touch(n)
			}
		})
	}
}

// bindKeyShortcuts sets the shortcuts n tells assistive technology of, following keysFunc over keys, and which key "mod" is.
func (t *Tree) bindKeyShortcuts(cx *Scope, n *node, keys string, keysFunc func() string) {
	if keys == "" && keysFunc == nil && n.props.KeyShortcuts == "" {
		return
	}
	set := func() {
		shortcuts := driver.NormalizeKeyShortcuts(readText(keys, keysFunc), n.owner.Env().AppleKeys())
		if shortcuts != n.props.KeyShortcuts {
			n.ownProps().KeyShortcuts = shortcuts
			t.touch(n)
		}
	}
	if cx == nil {
		set()
		return
	}
	cx.renderEffect(set)
}

// bindIllustrationLabel makes a labeled icon, shader or GPU view an image and lets an unlabeled one remain decorative.
func (t *Tree) bindIllustrationLabel(cx *Scope, n *node, text func() string) {
	set := func(label string) {
		role := RoleNone
		if label != "" {
			role = RoleImage
		}
		if n.props.Label != label || n.props.Role != role {
			p := n.ownProps()
			p.Label, p.Role = label, role
		}
	}
	if text == nil {
		set(n.props.Label)
		return
	}
	cx.renderEffect(func() {
		set(text())
		t.touch(n)
	})
}

// sentProps returns the props n sends: a group without a label of its
// own reads the text inside it.
func (n *node) sentProps() driver.ViewProps {
	return n.sentPropsWith(true)
}

// sentPropsMatch reports whether n.sentPropsWith(hasTooltips) is guaranteed to
// equal *sent without copying the full ViewProps struct through labelProps and
// sentPropsWith when no override branch applies.
func (n *node) sentPropsMatch(sent *driver.ViewProps, hasTooltips bool) bool {
	np := n.props
	if n.appearance != np.Appearance {
		return false
	}
	if n.nodeExtra != &zeroExtra {
		if n.hoist != nil || n.input != nil || n.native != nil || n.labels != nil ||
			n.responder != nil || n.tip != nil ||
			(n.screen != nil && (n.screen.under || n.screen.leaving)) ||
			n.tooltipDescription != "" || n.yielded {
			return false
		}
	}
	if tn := n.text; tn != nil && np.Label == "" && tn.text.HasHidden() {
		return false
	}
	if np.Accessible == AccessibleYes && np.Label == "" && n.text == nil {
		return false
	}
	if hasTooltips && n.inTooltip() {
		return false
	}
	return np == sent || *np == *sent
}

func (n *node) sentPropsWith(hasTooltips bool) driver.ViewProps {
	p := n.labelProps()
	p.Appearance = n.appearance
	if n.nodeExtra != &zeroExtra {
		if n.hoist != nil {
			p.TabAfter = n.hoist.tabAfter
			p.Topmost = n.hoist.topmost()
			n.hoist.beyondProps(&p)
		}
		if n.input != nil && n.input.config.Disabled {
			p.Disabled = true
		}
		// A responder takes the fingers it claims; a tooltip alone only watches for one that rests.
		p.TouchPassive = n.responder == nil && (p.TouchPassive || n.tip != nil && n.h.touch == nil && n.h.touchCapture == nil)
		if l := n.labels; l != nil {
			if l.name != "" {
				p.Label = l.name
			}
			if l.description != "" {
				p.Description = l.description
			}
			p.LabelledBy = l.ids
			p.ActiveDescendant = l.activeID
			p.Controls = l.controlIDs
			if target := n.labelTarget(); target != nil {
				p.LabelFor = target.id
				p.LabelPress = n.h.press == nil && n.h.longPress == nil && n.h.pressDown == nil && n.h.pressUp == nil
				if p.LabelPress && !p.Focusable {
					p.NoFocus = true
				}
			}
		}
	}
	if tn := n.text; tn != nil && p.Label == "" && tn.text.HasHidden() {
		// Screen readers leave hidden spans out.
		p.Label = driver.ShownText(tn.text.Text, tn.text.Spans, tn.attachmentLabels())
	}
	if p.Accessible == AccessibleYes && p.Label == "" && n.text == nil {
		var b strings.Builder
		n.appendText(&b)
		p.Label = b.String()
	}
	if n.screen != nil && (n.screen.under || n.screen.leaving) {
		p.Accessible, p.ElementsHidden = driver.AccessibleNo, true
		p.Role, p.LiveRegion = RoleNone, LiveRegionNone
	}
	if hasTooltips && n.inTooltip() {
		// A tooltip is a visual description of its trigger, never a second screen-reader element or a live announcement.
		p.Accessible, p.ElementsHidden = driver.AccessibleNo, true
		p.Role, p.LiveRegion = RoleNone, LiveRegionNone
	} else if n.tooltipDescription != "" && (p.Description == "" || n.tooltipNames) {
		m := tooltipWordMatcher{target: n.tooltipDescription}
		switch {
		case p.Label != "":
			m.feed(p.Label)
		case n.text != nil:
			m.feed(driver.ShownText(n.text.text.Text, n.text.text.Spans, n.text.attachmentLabels()))
		default:
			n.matchText(&m)
		}
		if !m.hasWords && n.input != nil {
			// Backends name a field without a label by its placeholder.
			m.feed(n.input.config.Placeholder)
		}
		if n.tooltipNames && !m.hasWords {
			// As HTML's title, a tooltip names what nothing else does, such as a button of an icon alone.
			p.Label = n.tooltipDescription
		} else if p.Description == "" && !m.equal() {
			p.Description = n.tooltipDescription
		}
	}
	if n.yielded {
		// AppKit and the web honor an explicit role even on a view that is no element.
		p.Role, p.Label, p.Description, p.Hint = RoleNone, "", "", ""
		p.Accessible, p.Focusable, p.NoFocus = driver.AccessibleNo, false, true
	}
	return p
}

// updateYielding decides for each view that yields to the controls inside it (View.YieldsToControls) whether one is accessible now, as what it holds may come and go after it mounts.
func (t *Tree) updateYielding() {
	live := t.yielding[:0]
	for _, n := range t.yielding {
		if n.deleted {
			continue
		}
		if n.yields {
			live = append(live, n)
		}
		if on := n.yields && n.holdsControl(); on != n.yielded {
			n.ownExtra().yielded = on
			t.touch(n)
		}
	}
	clear(t.yielding[len(live):])
	t.yielding = live
}

// isControl reports whether role is one the user acts on.
func isControl(role Role) bool {
	switch role {
	case RoleButton, RoleLink, RoleCheckbox, RoleSwitch, RoleRadio, RoleTab, RoleTextField, RoleSearchField, RoleMenuItem, RoleMenuItemCheckbox, RoleMenuItemRadio, RoleAdjustable, RoleSpinButton, RoleCombobox, RoleOption, RoleTreeItem:
		return true
	}
	return false
}

// holdsControl reports whether assistive technology would offer a control inside n.
func (n *node) holdsControl() bool {
	for _, c := range n.children {
		if c.deleted || c.hoist != nil || c.tooltipOwner != nil || c.props.ElementsHidden || c.style.Display == DisplayNone || c.style.Visibility == VisibilityHidden {
			continue
		}
		if c.kind != 0 && c.props.Accessible != driver.AccessibleNo &&
			(c.input != nil || c.takesPresses() || c.props.Focusable || isControl(c.props.Role) || c.props.Actions != nil && len(*c.props.Actions) > 0) || c.holdsControl() {
			return true
		}
	}
	return false
}

// matchText feeds the assistive text inside n into m in the same order as
// appendText, stopping early once m has already seen a mismatching word.
func (n *node) matchText(m *tooltipWordMatcher) {
	for _, c := range n.children {
		if m.mismatch {
			return
		}
		if c.deleted || c.style.Display == DisplayNone || c.props.ElementsHidden {
			continue
		}
		var s string
		switch {
		case c.props.Label != "":
			s = c.props.Label
		case c.text != nil:
			s = driver.ShownText(c.text.text.Text, c.text.text.Spans, c.text.attachmentLabels())
		}
		if s != "" && m.feed(s) {
			continue
		}
		c.matchText(m)
	}
}

// appendText appends the text of the texts inside n that assistive
// technology would read, separated by spaces.
func (n *node) appendText(b *strings.Builder) {
	for _, c := range n.children {
		if c.deleted || c.style.Display == DisplayNone || c.props.ElementsHidden {
			continue
		}
		var s string
		switch {
		case c.props.Label != "":
			s = c.props.Label
		case c.text != nil:
			s = driver.ShownText(c.text.text.Text, c.text.text.Spans, c.text.attachmentLabels())
		}
		if s = strings.TrimSpace(s); s != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(s)
			continue
		}
		c.appendText(b)
	}
}

// attachmentLabels are what assistive technology reads for each of the text's attachments, in order: the view's label, else the labels and texts inside it.
func (tn *textNode) attachmentLabels() []string {
	if tn.attachments == 0 {
		return nil
	}
	var labels []string
	for _, sp := range tn.spans {
		w := sp.attach
		if w == nil {
			continue
		}
		label := w.props.Label
		if label == "" {
			var b strings.Builder
			w.appendText(&b)
			label = b.String()
		}
		for next := nextViewAttachment(tn.text.Attachments, len(labels)); len(labels) < next; {
			labels = append(labels, "")
		}
		labels = append(labels, label)
	}
	return labels
}

// AccessibilityDocument is a custom editor's displayed document, which its hidden Input reports to screen readers (Input.AccessibilityDocument): its Text, the Selection in UTF-16 units of it, and Runs saying which elements show which parts, so a screen reader finds any range on screen. Value is the part of Text the Input's own value stands for: the value is those units one for one when it is as long, as a window of lines around the caret is, and else replaces them, as an empty value replaces a selection. A backend that shows the document in the field itself, as the web does, maps edits there back to the value through it.
type AccessibilityDocument struct {
	Text      string
	Selection TextRange
	Value     TextRange
	Runs      []AccessibilityRun
}

// AccessibilityRun is the part of a document's Text from UTF-16 unit Start to End, shown by Ref's element. When it is a Text, the run is its UTF-16 units From to To, one for one when both are as long (typed text) and else as a whole (a mention drawn as a chip); any other element shows the run as a whole.
type AccessibilityRun struct {
	Start, End int
	Ref        *Ref
	From, To   int
}

// native is d as the platforms read it, with each run on its element's node. Runs whose element is not mounted are left out.
func (d AccessibilityDocument) native() driver.AccessibilityDocument {
	out := driver.AccessibilityDocument{Text: d.Text, Selection: d.Selection, Value: d.Value}
	for _, r := range d.Runs {
		if r.Ref == nil || r.Ref.n == nil || r.Ref.n.deleted {
			continue
		}
		n := r.Ref.n
		from, to := r.From, r.To
		if tn := n.text; tn != nil {
			from, to = tn.paddingOffset(from, true, false), tn.paddingOffset(to, true, true)
		}
		out.Runs = append(out.Runs, driver.AccessibilityRun{Start: r.Start, End: r.End, View: n.id, From: from, To: to})
	}
	return out
}
