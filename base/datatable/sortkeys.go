package datatable

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// Sorting by keyboard. Where the arrow keys select columns, Enter and Space ask for the selected column's next sort. The sortable titles those keys do not reach, as where cells select or no column does, get one Tab stop of their own, after the grid's, which Left and Right move among them.

// sortsSelected is whether Enter and Space sort: the arrow keys reached a sortable column (tracked).
func (t *dataTable) sortsSelected() bool {
	s := t.selection()
	return s.kind == selColumn && t.columnKeys() && s.col < len(t.st.defs) && t.st.defs[s.col].Sortable
}

// columnKeys is whether the arrow keys select columns (tracked).
func (t *dataTable) columnKeys() bool {
	s := t.selectable()
	return s.columns && !s.cells
}

// bindSort binds Enter and Space while a sortable column is selected, so the keys stay the app's otherwise.
func (t *dataTable) bindSort() core.Node {
	if t.p.OnSortChange == nil {
		return nil
	}
	return core.Show{When: t.sortsSelected, Then: func(cx *core.Scope) core.Node {
		for _, key := range []string{"enter", "space"} {
			cx.OnKeyWith(key, core.KeyOptions{When: core.KeyNotEditing}, func() { t.sortNext(t.st.sel.col) })
		}
		return nil
	}}
}

// sortStops are the sortable columns in the order shown, none where the arrow keys reach every one of them (tracked).
func (t *dataTable) sortStops() []int {
	t.layoutRev.Get()
	var out []int
	missed := !t.columnKeys()
	for _, def := range t.st.columns.order {
		if d := t.st.defs[def]; d.Sortable && d.Key != "" {
			out = append(out, def)
			missed = missed || !t.colSelectable(def)
		}
	}
	if !missed {
		return nil
	}
	return out
}

// sortStop is the key of the column whose title is the Tab stop, empty for none: the one last focused, else the sorted one, else the first, of those w makes.
func (t *dataTable) sortStop(cx *core.Scope, w tableWindows) *core.Memo[string] {
	if t.p.OnSortChange == nil {
		return nil
	}
	last := ""
	return core.NewMemo(cx, func() string {
		stops := t.sortStops()
		made := slices.Concat(w.fixedCols.Get(), w.scrollCols.Get(), w.rightCols.Get())
		if w.colsRev.Get() != t.defsRev.Get() {
			return last
		}
		var keys []string
		for _, def := range stops {
			if slices.Contains(made, def) {
				keys = append(keys, t.st.defs[def].Key)
			}
		}
		last = ""
		if len(keys) > 0 {
			last = keys[0]
		}
		if t.p.Sort != nil {
			if key := t.p.Sort().Key; slices.Contains(keys, key) {
				last = key
			}
		}
		if at := t.sortAt.Get(); slices.Contains(keys, at) {
			last = at
		}
		return last
	})
}

// sortTitle makes v, the title of column def, the Tab stop while stop says. A title keeps its key while it is mounted, whatever its def (titleColumn).
func (t *dataTable) sortTitle(cx *core.Scope, def *core.Memo[int], stop *core.Memo[string], v core.View) core.Node {
	key := t.column(def.GetUntracked()).Key
	if stop == nil || key == "" {
		return v
	}
	ref, focused := new(core.Ref), core.NewSignal(cx, false)
	v.Ref = ref
	v.Focusable = func() bool { return stop.Get() == key }
	v.OnFocus = func() {
		focused.Set(true)
		t.sortAt.Set(key)
	}
	v.OnBlur = func() { focused.Set(false) }
	// The title a key moved to may be made only once its column is scrolled to.
	cx.Effect(func() {
		if t.sortTo.Get() == key {
			cx.Untrack(func() { t.sortTo.Set("") })
			cx.Post(ref.Focus)
		}
	})
	v.Children = append(v.Children, core.Show{When: focused.Get, Then: func(cx *core.Scope) core.Node {
		sort := func() { t.sortNext(def.GetUntracked()) }
		move := func(m tableMove) func() { return func() { t.sortMove(def.GetUntracked(), m) } }
		for _, k := range []struct {
			key    string
			repeat bool
			do     func()
		}{{"enter", false, sort}, {"space", false, sort}, {"left", true, move(moveLeft)}, {"right", true, move(moveRight)},
			{"home", false, move(moveFirst)}, {"end", false, move(moveLast)}, {"down", false, t.focusRef.Focus}} {
			cx.OnKeyWith(k.key, core.KeyOptions{When: core.KeyNotEditing, Repeat: k.repeat}, k.do)
		}
		return nil
	}})
	return v
}

// sortMove moves the focus from the title of column def to another sortable one.
func (t *dataTable) sortMove(def int, m tableMove) {
	stops := core.Untracked(t.cx, t.sortStops)
	at := slices.Index(stops, def)
	if at < 0 {
		return
	}
	switch t.sideways(m) {
	case moveLeft:
		at--
	case moveRight:
		at++
	case moveFirst:
		at = 0
	default:
		at = len(stops) - 1
	}
	if t.p.NoLoopSelection {
		at = min(max(at, 0), len(stops)-1)
	}
	to := stops[(at+len(stops))%len(stops)]
	if to == def {
		return
	}
	key := t.st.defs[to].Key
	t.sortAt.Set(key)
	t.revealColumn(to)
	t.sortTo.Set(key)
}
