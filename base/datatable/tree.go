package datatable

import (
	"github.com/nsgo-dev/nsgo/core"
)

// TreeState is a row's place in a tree table (DataTable.RowTree).
type TreeState struct {
	// Level is the row's depth, 1 for a root. A row's children are the rows after it that are one level deeper, up to the next row of its own level or above.
	Level int
	// Expandable is whether the row has children to show and Expanded whether they are among the table's rows now.
	Expandable, Expanded bool
}

// Disclosure is the part of a tree table's row that a press opens and closes, placed by the app in what RenderCell returns, with the app's chevron as its Children. A press on it calls OnRowToggle and gives the table the keyboard, and neither selects nor calls OnRowPress. The row it is for is its cell's. On a row that does not expand it keeps its place, unseen. It has no look of its own; its padding is part of what takes the press, and as its Expanded state shows to its children (View.ShowsExpanded), an icon turns with its own style.
type Disclosure struct {
	Class     string
	Style     core.Style
	StyleFunc func() core.Style
	Children  []core.Node
	// Label and LabelFunc name it for a screen reader, as "Show details of build"; without a name it is hidden from one, which then has the row's own expanded state and actions alone.
	Label     string
	LabelFunc func() string
	// TestIDFunc names it by its row as the row under it changes, in place of TestID.
	TestID     string
	TestIDFunc func() string
}

// treeCell is the cell a Disclosure is in.
type treeCell struct {
	t        *dataTable
	row, def *core.Memo[int]
	// ref is the disclosure's view, for the hit layer, which takes the pointer in its place.
	ref *core.Ref
}

var treeCellKey = core.NewKey[*treeCell]("datatable.treeCell", nil)

// Render implements core.Node.
func (d Disclosure) Render(cx *core.Scope) core.Node {
	in := treeCellKey.Use(cx)
	if in == nil {
		return core.View{Class: d.Class, Style: d.Style, StyleFunc: d.StyleFunc, Children: d.Children, TestID: d.TestID, TestIDFunc: d.TestIDFunc}
	}
	c, t := &treeCell{t: in.t, row: in.row, def: in.def, ref: new(core.Ref)}, in.t
	t.disclosures[c] = true
	cx.Cleanup(func() { delete(t.disclosures, c) })
	state := core.NewMemo(cx, func() TreeState { return t.treeState(c.row.Get()) })
	named := d.Label != "" || d.LabelFunc != nil
	return core.View{
		Ref: c.ref, Role: core.RoleButton, NoFocus: true, Label: d.Label, LabelFunc: d.LabelFunc, TestID: d.TestID, TestIDFunc: d.TestIDFunc,
		Class: d.Class, Style: d.Style, StyleFunc: func() core.Style {
			var s core.Style
			if d.StyleFunc != nil {
				s = d.StyleFunc()
			}
			if !state.Get().Expandable {
				s.Opacity = core.Alpha(0)
			}
			return s
		},
		Expandable: func() bool { return state.Get().Expandable }, Expanded: func() bool { return state.Get().Expanded }, ShowsExpanded: true,
		AccessibilityElementsHidden: func() bool { return !named || !state.Get().Expandable },
		// Assistive technology and tests press the view; a pointer reaches the hit layer.
		OnPress:  func(core.PressEvent) { t.pressDisclosure(c) },
		Children: d.Children,
	}
}

// role is the grid's role.
func (t *dataTable) role() core.Role {
	if t.p.RowTree != nil {
		return core.RoleTreeGrid
	}
	return core.RoleGrid
}

// treeState is row's state, the zero one for no row (tracked).
func (t *dataTable) treeState(row int) TreeState {
	if t.p.RowTree == nil || row < 0 || row >= t.rowCount() {
		return TreeState{}
	}
	return t.p.RowTree(row)
}

// treeRow is row of a tree table, -1 once the table has fewer rows. Closing a row takes others away at once, while the rows made follow in the effect that moves their window, and nothing may ask the app for one that went meanwhile.
func (t *dataTable) treeRow(cx *core.Scope, row *core.Memo[int]) *core.Memo[int] {
	if t.p.RowTree == nil {
		return row
	}
	return core.NewMemo(cx, func() int {
		if r := row.Get(); r < t.rowCount() {
			return r
		}
		return -1
	})
}

// inTree gives a body row's view its state and actions for assistive technology.
func (t *dataTable) inTree(cx *core.Scope, row *core.Memo[int], v core.View) core.Node {
	if t.p.RowTree == nil {
		return v
	}
	state := core.NewMemo(cx, func() TreeState { return t.treeState(row.Get()) })
	v.AccessibilityLevel = func() int { return state.Get().Level }
	v.Expandable = func() bool { return state.Get().Expandable }
	v.Expanded = func() bool { return state.Get().Expanded }
	if t.p.OnRowToggle == nil {
		return v
	}
	v.AccessibilityActionsFunc = func() []core.AccessibilityAction {
		switch s := state.Get(); {
		case !s.Expandable:
			return nil
		case s.Expanded:
			return []core.AccessibilityAction{{Name: core.ActionCollapse}}
		}
		return []core.AccessibilityAction{{Name: core.ActionExpand}}
	}
	v.OnAccessibilityAction = func(name string) {
		if r := row.GetUntracked(); r >= 0 && (name == core.ActionExpand || name == core.ActionCollapse) {
			t.p.OnRowToggle(r, name == core.ActionExpand)
		}
	}
	return v
}

// disclosureAt is the disclosure of the cell h that at, in the surface, is on, nil for none.
func (t *dataTable) disclosureAt(h tableHit, at core.Point) *treeCell {
	if h.row < 0 || h.col < 0 {
		return nil
	}
	for c := range t.disclosures {
		if c.row.GetUntracked() != h.row || c.def.GetUntracked() != h.col {
			continue
		}
		if b, ok := c.ref.Bounds(); ok && b.Contains(at) {
			return c
		}
	}
	return nil
}

// pressDisclosure toggles the row of c and takes the keyboard, as a press of the row does, reporting whether the row expands at all.
func (t *dataTable) pressDisclosure(c *treeCell) bool {
	row := c.row.GetUntracked()
	s := core.Untracked(t.cx, func() TreeState { return t.treeState(row) })
	if !s.Expandable || t.p.OnRowToggle == nil {
		return false
	}
	t.hideTip()
	t.focusRef.Focus()
	t.focused.Set(true)
	// The next press of the row is its first.
	t.hasLastPress = false
	if t.st.active {
		t.st.active = false
		t.bumpData()
	}
	t.p.OnRowToggle(row, !s.Expanded)
	return true
}

// keyTree is Left and Right on a selected row of a tree table, reporting whether they are its keys: Left closes the row or goes to its parent, Right opens it or goes to its first child.
func (t *dataTable) keyTree(m tableMove) bool {
	if t.p.RowTree == nil || m != moveLeft && m != moveRight || t.st.sel.kind != selRow || core.Untracked(t.cx, t.cellSelect) {
		return false
	}
	row := t.st.sel.row
	state := func(row int) TreeState { return core.Untracked(t.cx, func() TreeState { return t.treeState(row) }) }
	s := state(row)
	to := -1
	switch {
	case s.Expandable && s.Expanded == (m == moveLeft):
		if t.p.OnRowToggle != nil {
			t.p.OnRowToggle(row, !s.Expanded)
		}
	case m == moveRight:
		if s.Expandable && state(row+1).Level > s.Level {
			to = row + 1
		}
	case s.Level > 1:
		for to = row - 1; to >= 0 && state(to).Level >= s.Level; to-- {
		}
	}
	if to >= 0 {
		t.keyToRow(to)
	}
	return true
}
