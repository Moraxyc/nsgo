package ui

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

var intTreeKeyIDs [1024]string

func init() {
	var buf [16]byte
	for i := range intTreeKeyIDs {
		b := append(buf[:0], "int:"...)
		intTreeKeyIDs[i] = string(strconv.AppendInt(b, int64(i), 10))
	}
}

func treeKeyID(key any) string {
	switch k := key.(type) {
	case string:
		return "string:" + k
	case int:
		if uint(k) < uint(len(intTreeKeyIDs)) {
			return intTreeKeyIDs[k]
		}
		var buf [32]byte
		b := append(buf[:0], "int:"...)
		return string(strconv.AppendInt(b, int64(k), 10))
	case int64:
		var buf [32]byte
		b := append(buf[:0], "int64:"...)
		return string(strconv.AppendInt(b, k, 10))
	case int32:
		var buf [32]byte
		b := append(buf[:0], "int32:"...)
		return string(strconv.AppendInt(b, int64(k), 10))
	case uint:
		var buf [32]byte
		b := append(buf[:0], "uint:"...)
		return string(strconv.AppendUint(b, uint64(k), 10))
	case uint64:
		var buf [32]byte
		b := append(buf[:0], "uint64:"...)
		return string(strconv.AppendUint(b, k, 10))
	case uint32:
		var buf [32]byte
		b := append(buf[:0], "uint32:"...)
		return string(strconv.AppendUint(b, uint64(k), 10))
	default:
		return fmt.Sprintf("%T:%v", key, key)
	}
}

// Tree is base.Tree in ui's look: the app's nested items in rows
// indented by depth, each branch with a chevron that expands it, as a
// double press does. It keeps no state: the app says which keys are
// expanded and sets them from OnExpand, and only the children of what is
// expanded are read. A press only selects, the rows a multiple Selection
// holds by Shift and Mod as in a List, which assistive technology hears
// for the cursor's row alone.
type Tree struct {
	// Roots returns the top items' keys, comparable values such as IDs.
	Roots func() []any
	// Children returns an item's children, none for a leaf.
	Children func(key any) []any
	Expanded func(key any) bool
	OnExpand func(key any, expanded bool)
	// Row builds an item's content after its chevron; read it as
	// signals, since a cell shows other items as it scrolls.
	Row        func(cx *core.Scope, item TreeItem) core.Node
	Selection  *Selection
	OnActivate func(key any)
	// RowLabel is what assistive technology reads for an item, its text
	// when nil.
	RowLabel func(key any) string
	// ToggleLabel names the chevron for assistive technology, such as
	// "Expand".
	ToggleLabel     string
	ToggleLabelFunc func() string
	EstimatedSize   core.Points
	Empty           core.Node
	Label           string
	LabelFunc       func() string
	Ref             *core.Ref
	TestID          string
	Style           core.Style
	RowStyle        core.Style
	// RowStyleFunc is List's.
	RowStyleFunc func() core.Style
}

// TreeItem is the item a Tree's cell shows, as signals.
type TreeItem struct {
	Row core.ListRow
	// Key, Depth (0 for a root) and Branch, whether it has children.
	Key      func() any
	Depth    func() int
	Branch   func() bool
	Expanded func() bool
}

// Render implements core.Node.
func (tr Tree) Render(cx *core.Scope) core.Node {
	expanded := func(key any) bool { return tr.Expanded != nil && tr.Expanded(key) }
	children := func(key any) []any {
		if tr.Children == nil {
			return nil
		}
		return tr.Children(key)
	}
	id := treeKeyID
	byID := map[string]any{}
	var ids []string
	var slab []base.TreeItem
	allocItems := func(n int) []base.TreeItem {
		if n == 0 {
			return nil
		}
		if cap(slab)-len(slab) < n {
			slab = make([]base.TreeItem, 0, max(n, 256))
		}
		start := len(slab)
		slab = slab[:start+n]
		return slab[start : start+n : start+n]
	}
	// standIn is a child no row shows: it makes a collapsed branch a
	// folder without reading its children's children.
	standIn := func(id string) []base.TreeItem {
		s := allocItems(1)
		s[0] = base.TreeItem{ID: id + "\x00"}
		return s
	}
	var items func(keys []any) []base.TreeItem
	items = func(keys []any) []base.TreeItem {
		out := allocItems(len(keys))
		for i, key := range keys {
			item := base.TreeItem{ID: id(key)}
			byID[item.ID] = key
			if tr.RowLabel != nil {
				item.Label = tr.RowLabel(key)
			}
			if kids := children(key); len(kids) > 0 {
				if expanded(key) {
					ids = append(ids, item.ID)
					item.Children = items(kids)
				} else {
					item.Children = standIn(item.ID)
				}
			}
			out[i] = item
		}
		return out
	}
	// One walk of what shows gives the items and what is expanded.
	walked := core.NewMemoFunc(cx, func() []base.TreeItem {
		ids = ids[:0]
		slab = nil
		if tr.Roots == nil {
			return nil
		}
		roots := tr.Roots()
		if len(byID) == 0 && len(roots) > 0 {
			byID = make(map[string]any, max(len(roots)*4, 64))
		}
		return items(roots)
	}, func(a, b []base.TreeItem) bool { return false })
	selection := tr.Selection
	if selection == nil {
		selection = NewSelection(cx, false)
	}
	// shownKeys are the rows' keys in order: what the walk holds is what
	// shows, but for the stand-ins.
	shownKeys := func() []any {
		var keys []any
		var push func(items []base.TreeItem)
		push = func(items []base.TreeItem) {
			for i := range items {
				if key, ok := byID[items[i].ID]; ok {
					keys = append(keys, key)
					push(items[i].Children)
				}
			}
		}
		push(walked.GetUntracked())
		return keys
	}
	desktop := cx.Env().Desktop
	// choose selects key as a press does: in a multiple Selection Shift
	// takes the rows from the anchor and Mod toggles it.
	choose := func(key any, e core.PressEvent) {
		if !selection.Multiple() {
			selection.Set(key)
			return
		}
		switch m := e.Modifiers; {
		case m.Shift && selection.Anchor() != nil:
			anchor := selection.Anchor()
			keys := shownKeys()
			from, to := slices.Index(keys, anchor), slices.Index(keys, key)
			if from < 0 {
				from = to
			}
			selection.SetRange(anchor, key, keys[min(from, to):max(from, to)+1]...)
		case m.Platform || m.Control || !core.Untracked(cx, desktop):
			selection.Toggle(key)
		default:
			selection.Set(key)
		}
	}
	const indent = iconSize + 4
	surface := mergeStyle(core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, MinHeight: core.Pt(RowHeight - 8), Padding: core.Symmetric(0, 4),
		CornerRadius: RadiusControl, MinWidth: core.Pt(0), Cursor: core.CursorDefault, Color: core.ColorText,
		Selected: &listSelectedStyle, Focus: &listRowFocusStyle}, tr.RowStyle)
	row := func(cx *core.Scope, r base.TreeRow) core.Node {
		key := func() any { return byID[r.Entry().ID] }
		item := TreeItem{Row: r.Row, Key: key, Depth: func() int { return r.Entry().Depth },
			Branch: func() bool { return r.Entry().Folder }, Expanded: r.Expanded}
		turn := !ReduceMotion(cx)
		var shown string
		var wasExpanded bool
		toggleLabel, toggleLabelFunc := textPair(tr.ToggleLabel, tr.ToggleLabelFunc)
		chevron := base.Button{Label: toggleLabel, LabelFunc: toggleLabelFunc, NoFocus: true, Expanded: item.Expanded,
			AccessibilityElementsHidden: func() bool { return !item.Branch() },
			OnPress:                     func(core.PressEvent) { r.Toggle() },
			Style: core.Style{Width: core.Pt(iconSize), Height: core.Pt(iconSize), FlexShrink: core.NoShrink, CornerRadius: RadiusSmall,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Color: core.ColorTextMuted},
			StyleFunc: func() core.Style {
				var s core.Style
				if !item.Branch() {
					s.Opacity, s.Cursor = core.Alpha(0), core.CursorDefault
				}
				expanded := item.Expanded()
				if expanded {
					s.Transform = core.Transform{Rotate: 90}
				}
				// Reusing a row or changing its colors must not start a turn.
				id := r.Entry().ID
				if turn && id == shown && expanded != wasExpanded {
					s.Transition = core.Transition{Duration: quick.Duration, Easing: core.EaseOut, Properties: core.TransitionTransform}
				}
				shown, wasExpanded = id, expanded
				return s
			},
			Children: []core.Node{core.Icon{SVGFunc: lucide.ChevronRight, Style: core.Style{Width: core.Pt(iconSize - 3), Height: core.Pt(iconSize - 3)}}}}
		content := []core.Node{chevron}
		if tr.Row != nil {
			content = append(content, tr.Row(cx, item))
		}
		// The surface fills the row and takes its presses, which would
		// expand a folder in base.Tree, and shows every row selected.
		return core.View{Style: surface, StyleFunc: tr.RowStyleFunc,
			Selected: func() bool { return selection.Has(key()) },
			OnPress: func(e core.PressEvent) {
				choose(key(), e)
				r.TakeKeys()
				if e.Clicks == 2 {
					r.Toggle()
					if tr.OnActivate != nil {
						tr.OnActivate(key())
					}
				}
			},
			Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, FlexGrow: 1, MinWidth: core.Pt(0)},
				StyleFunc: func() core.Style { return core.Style{Padding: core.Edges{Left: core.Points(item.Depth()) * indent}} },
				Children:  content}}}
	}
	var action func(string)
	if tr.OnActivate != nil {
		action = func(id string) { tr.OnActivate(byID[id]) }
	}
	onExpand := func(id string, open bool) {
		if tr.OnExpand != nil {
			tr.OnExpand(byID[id], open)
		}
	}
	size := tr.EstimatedSize
	if size == 0 {
		size = RowHeight
	}
	label, labelFunc := textPair(tr.Label, tr.LabelFunc)
	return base.Tree{Items: walked.Get,
		Expanded: func() []string {
			walked.Get()
			return ids
		},
		Selected: func() *string {
			if key := selection.Cursor(); key != nil {
				return new(id(key))
			}
			return nil
		},
		OnSelectedChange: func(id string) { selection.Set(byID[id]) },
		OnExpand:         func(id string) { onExpand(id, true) },
		OnCollapse:       func(id string) { onExpand(id, false) },
		OnAction:         action,
		Row:              row,
		EstimatedSize:    size, Empty: tr.Empty, Label: label, LabelFunc: labelFunc, ListRef: tr.Ref, TestID: tr.TestID,
		Style:     mergeStyle(core.Style{MinHeight: core.Pt(0), CornerRadius: RadiusControl, FocusVisible: FocusRing(2)}, tr.Style),
		ListStyle: core.Style{Padding: core.All(4)},
		ItemStyle: core.Style{CornerRadius: RadiusControl, MinWidth: core.Pt(0), FocusVisible: FocusRing(-2)}}
}
