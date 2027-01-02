package ui

import (
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// SidebarItem is a destination of a Sidebar.
type SidebarItem struct {
	// ID is what Selected and OnSelect name the item by, and the key that
	// keeps the row across SectionsFunc updates and reorders.
	ID string
	// Text labels it, shown after Icon unless Content replaces the body.
	// TextFunc replaces Text and may change while the sidebar shows.
	Text     string
	TextFunc func() string
	// Label is what assistive technology reads for the row, its text when empty: the row is one element there, so say here what Trailing, Subtitle or Content shows. LabelFunc replaces Label and may change while the sidebar shows.
	Label     string
	LabelFunc func() string
	Icon      func() *core.SVG
	// Leading replaces Icon with a custom node on line 1. LeadingWidth
	// sets the shared leading column width for two-line or custom-leading
	// items (16 points for Icon, 18 points for Leading when zero).
	Leading      core.Node
	LeadingWidth core.Points
	// IconTint colors Icon, the accent color when nil.
	IconTint func() core.Color
	// Trailing ends line 1 without shrinking.
	Trailing core.Node
	// Subtitle shows a single-line truncated secondary line below Text.
	// SubtitleFunc replaces Subtitle and updates in place.
	Subtitle     string
	SubtitleFunc func() string
	// SubtitleIcon draws a small glyph centered under line 1's leading
	// slot. SubtitleLeading replaces SubtitleIcon with a custom node.
	SubtitleIcon     func() *core.SVG
	SubtitleLeading  core.Node
	SubtitleIconTint func() core.Color
	// SubtitleTrailing ends line 2 without shrinking.
	SubtitleTrailing core.Node
	// Content replaces the default item body (Icon/Leading, Text,
	// Trailing and subtitle line).
	Content core.Node
	// Expanded marks an item disclosing nested items, which the app lists
	// after it while it returns true.
	Expanded func() bool
	// Menu is its context menu's items.
	Menu []core.Node
	// Dimmed fades the item's content while it returns true, for a done
	// or turned-off destination; it can still be selected.
	Dimmed func() bool
	TestID string
}

// isRich reports whether the item uses two-line, custom-leading or trailing
// slots rather than the default single-line icon-and-text row.
func (it SidebarItem) isRich() bool {
	return it.Leading != nil || it.Trailing != nil || it.Subtitle != "" || it.SubtitleFunc != nil ||
		it.SubtitleIcon != nil || it.SubtitleLeading != nil || it.SubtitleTrailing != nil
}

// SidebarSection is a group of a Sidebar's items under an optional
// title.
type SidebarSection struct {
	Title string
	Items []SidebarItem
	// Trailing ends the title, such as a count of the items; a collapsible
	// title's arrow takes its place while the pointer or the focus is on
	// it. Actions end the title's row, after the title. Note follows the
	// items, for a section that has none yet.
	Trailing core.Node
	Actions  core.Node
	Note     core.Node
	// Collapsible makes a titled section's title a button that folds its
	// items and Note away; Actions stay. Open makes that the app's, set
	// from OnOpenChange, with its own state otherwise, open unless
	// DefaultClosed.
	Collapsible   bool
	Open          func() bool
	OnOpenChange  func(open bool)
	DefaultClosed bool
	TestID        string
}

// Sidebar is grouped navigation: the sections' items, the Selected one on
// a faint fill of the text's color, icons in the accent.
// It scrolls and leaves its background to the shell.
//
// It is one stop of Tab, as a macOS source list is: while it has the
// keyboard focus, the selected item is ringed, or while that does not
// show the one the keys go to. While it has the focus, or
// after a press in it until the focus goes elsewhere, Up and Down select
// the item before and after, Home and End the first and the last, scrolled
// into view, passing over collapsed sections' items. A collapsible
// section's title is a stop of its own.
type Sidebar struct {
	Sections []SidebarSection
	// SectionsFunc replaces Sections with ones that change: sections and
	// items are kept by key as they update or reorder, keeping the scroll
	// position, row views, keys and the sections' own open state.
	SectionsFunc func() []SidebarSection
	Selected     func() string
	OnSelect     func(id string)
	// Label names the sidebar for assistive technology; LabelFunc replaces
	// Label and follows the signals it reads.
	Label     string
	LabelFunc func() string
	TestID    string
	// RowStyle merges over each item's row, as List's does. Its Selected restyles the chosen row, whose text takes a FontWeight or a Color set there, and its Hover gives rows a look under the pointer, which they have none of by default. Hover merges over Selected and AriaSelected over both, so a fill the chosen row keeps under the pointer goes in AriaSelected.
	RowStyle core.Style
}

// Render implements core.Node.
func (s Sidebar) Render(cx *core.Scope) core.Node {
	const height core.Points = 32
	selected := func() string {
		if s.Selected == nil {
			return ""
		}
		return s.Selected()
	}
	choose := func(id string) {
		if s.OnSelect != nil {
			s.OnSelect(id)
		}
	}
	// focused is the keyboard focus on the sidebar; taking counts the
	// times it took the keys, 0 while it holds none, so taking them again
	// binds them anew, above a list's.
	focused, taking := core.NewSignal(cx, false), core.NewSignal(cx, 0)
	take := func() { taking.Update(func(n int) int { return n + 1 }) }
	list := s.SectionsFunc
	if list == nil {
		list = func() []SidebarSection { return s.Sections }
	}
	// sections are the sections, each under its key.
	sections := core.NewMemoFunc(cx, func() []keyedSection {
		all := list()
		seen, keyed := make(map[string]int, len(all)), make([]keyedSection, len(all))
		for i, sec := range all {
			keyed[i] = keyedSection{numberedKey(seen, sec.key(i)), sec}
		}
		return keyed
	}, func(a, b []keyedSection) bool { return false })
	// opens is whether each section's items show, by its key, and refs is where each item is, to scroll it into view.
	opens := map[string]func() bool{}
	refs := map[string]*core.Ref{}
	// stops are the items in order, which the keys move through.
	stops := func() (all []sidebarStop) {
		for _, k := range sections.Get() {
			open := opens[k.key]
			if open == nil {
				open = k.sec.startsOpen // It has not rendered yet.
			}
			shows := open()
			for _, it := range k.sec.Items {
				all = append(all, sidebarStop{it.ID, shows})
			}
		}
		return all
	}
	rowStyle := func(padding core.Edges) core.Style {
		return mergeStyle(core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, MinHeight: core.Pt(height),
			Padding: padding, CornerRadius: 8, Cursor: core.CursorDefault, FontWeight: Regular, Color: core.ColorText,
			Selected: &listSelectedStyle, FocusVisible: FocusRing(-2)}, s.RowStyle)
	}
	plainStyle, richStyle := rowStyle(core.Symmetric(0, 8)), rowStyle(core.Symmetric(6, 8))
	scroll, content := &core.Ref{}, &core.Ref{}
	var offset core.Points
	reveal := func(id string) {
		r, ok := refs[id].Bounds()
		c, ok2 := content.Bounds()
		view, ok3 := scroll.Bounds()
		if !ok || !ok2 || !ok3 {
			return
		}
		top := r.Origin.Y - c.Origin.Y
		bottom := top + r.Size.Height
		switch {
		case top < offset:
			scroll.ScrollTo(core.Point{Y: top}, true)
		case bottom > offset+view.Size.Height:
			scroll.ScrollTo(core.Point{Y: bottom - view.Size.Height}, true)
		}
	}
	// walk selects the first of all showing from at by step.
	walk := func(all []sidebarStop, at, step int) {
		if i := nextStop(all, at, step); i >= 0 {
			choose(all[i].id)
			reveal(all[i].id)
		}
	}
	// move walks from the selected item, or the first when none is.
	move := func(step int) func() {
		return func() {
			all := core.Untracked(cx, stops)
			at := stopIndex(all, core.Untracked(cx, selected))
			if at < 0 {
				walk(all, 0, 1)
				return
			}
			walk(all, at+step, step)
		}
	}
	// ringed is the item with the ring while the sidebar has the focus: the selected one, or the next that shows, else the one before.
	ringed := core.NewMemo(cx, func() sidebarStop {
		if !focused.Get() {
			return sidebarStop{}
		}
		all := stops()
		at := max(stopIndex(all, selected()), 0)
		i := nextStop(all, at, 1)
		if i < 0 {
			i = nextStop(all, at, -1)
		}
		if i < 0 {
			return sidebarStop{}
		}
		return all[i]
	})
	dynamic := s.SectionsFunc != nil
	item := func(cx *core.Scope, at func() keyedSidebarItem) core.Node {
		first := core.Untracked(cx, at).item
		now := func() SidebarItem { return at().item }
		id := first.ID
		ref := &core.Ref{}
		refs[id] = ref
		cx.Cleanup(func() {
			if refs[id] == ref {
				delete(refs, id)
			}
		})
		on := func() bool { return selected() == id }
		labelText, labelFunc := textPair(first.Text, first.TextFunc)
		if dynamic {
			labelText = ""
			labelFunc = func() string {
				it := now()
				return textValue(it.Text, it.TextFunc)
			}
		}
		spoken, spokenFunc := labelText, labelFunc
		if first.Label != "" || first.LabelFunc != nil {
			spoken, spokenFunc = textPair(first.Label, first.LabelFunc)
		}
		if dynamic {
			spoken = ""
			spokenFunc = func() string {
				it := now()
				if label := textValue(it.Label, it.LabelFunc); label != "" {
					return label
				}
				return textValue(it.Text, it.TextFunc)
			}
		}
		expanded := first.Expanded
		if expanded != nil && dynamic {
			expanded = func() bool {
				e := now().Expanded
				return e != nil && e()
			}
		}
		dimmedFn := first.Dimmed
		if dynamic {
			dimmedFn = func() bool {
				d := now().Dimmed
				return d != nil && d()
			}
		}
		style := plainStyle
		children := []core.Node{first.Content}
		if first.Content == nil {
			if !first.isRich() {
				tint := first.IconTint
				if dynamic {
					tint = func() core.Color {
						if t := now().IconTint; t != nil {
							return t()
						}
						return core.ColorAccent
					}
				}
				icon := core.Icon{Style: core.Style{Width: core.Pt(iconSize), Height: core.Pt(iconSize)}}
				switch {
				case dynamic:
					icon.SVGFunc = func() *core.SVG {
						if ic := now().Icon; ic != nil {
							return ic()
						}
						return nil
					}
				case first.Icon != nil:
					icon.SVGFunc = first.Icon
				}
				if dynamic || first.IconTint != nil {
					icon.StyleFunc = func() core.Style { return core.Style{Color: tint()} }
				} else {
					icon.Style.Color = core.ColorAccent
				}
				// The row gives it its weight and color, so that they follow the row's states.
				label := textLine(labelText, labelFunc, core.Style{FontSize: 13, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, 1)
				children = dimmed(dimmedFn, icon, label)
			} else {
				style = richStyle
				leadW := first.LeadingWidth
				if leadW == 0 && first.Leading == nil && first.Icon != nil {
					leadW = iconSize
				}
				iconFn := first.Icon
				subIconFn := first.SubtitleIcon
				iconTint := first.IconTint
				subIconTint := first.SubtitleIconTint
				subText, subFunc := textPair(first.Subtitle, first.SubtitleFunc)
				if dynamic {
					if first.Icon != nil {
						iconFn = func() *core.SVG {
							if ic := now().Icon; ic != nil {
								return ic()
							}
							return nil
						}
					}
					if first.SubtitleIcon != nil {
						subIconFn = func() *core.SVG {
							if ic := now().SubtitleIcon; ic != nil {
								return ic()
							}
							return nil
						}
					}
					iconTint = func() core.Color {
						if t := now().IconTint; t != nil {
							return t()
						}
						return core.ColorAccent
					}
					subIconTint = func() core.Color {
						if t := now().SubtitleIconTint; t != nil {
							return t()
						}
						return core.ColorTextMuted
					}
					subText = ""
					subFunc = func() string {
						it := now()
						return textValue(it.Subtitle, it.SubtitleFunc)
					}
				}
				children = []core.Node{ListRow{
					Icon:             iconFn,
					Leading:          first.Leading,
					LeadingWidth:     leadW,
					IconTint:         iconTint,
					Title:            labelText,
					TitleFunc:        labelFunc,
					Trailing:         first.Trailing,
					SubtitleIcon:     subIconFn,
					SubtitleLeading:  first.SubtitleLeading,
					SubtitleIconTint: subIconTint,
					Subtitle:         subText,
					SubtitleFunc:     subFunc,
					SubtitleTrailing: first.SubtitleTrailing,
					Dimmed:           dimmedFn,
					inheritsColor:    true,
				}}
			}
		}
		row := core.View{Ref: ref, Role: core.RoleButton, Label: spoken, LabelFunc: spokenFunc, Selected: on, Expanded: expanded, NoFocus: true, TestID: first.TestID,
			OnPress: func(core.PressEvent) {
				take()
				choose(id)
			},
			Style:      style,
			PartStates: func() core.PartStates { return core.PartStates{Focused: ringed.Get() == sidebarStop{id, true}} },
			Children:   children}
		if first.Menu == nil {
			return row
		}
		return ContextMenu{Trigger: row, Children: first.Menu}
	}
	// section is a section kept by its key while the sections change: its
	// title, arrow and open state stay, and its items (kept by ID),
	// Trailing, Actions and Note follow.
	section := func(cx *core.Scope, at func() keyedSection) core.Node {
		first := core.Untracked(cx, at)
		key, sec := first.key, first.sec
		now := func() SidebarSection { return at().sec }
		open, toggle := sec.opener(cx, func() SidebarSection { return core.Untracked(cx, at).sec })
		opens[key] = open
		cx.Cleanup(func() { delete(opens, key) })
		held, hold := sidebarHeld(cx)
		follow := func(part func(SidebarSection) core.Node) core.Node {
			return core.Dynamic(func(cx *core.Scope) core.Node { return part(now()) })
		}
		trailing := follow(func(sec SidebarSection) core.Node { return sec.Trailing })
		var heading core.Node
		if sec.Title != "" {
			title := core.Text{
				Content:  sec.Title,
				MaxLines: 1,
				Role:     core.RoleHeader,
				Style:    core.Style{FontSize: 11, FontWeight: Bold, Padding: core.Symmetric(3, 8), FlexGrow: 1, FlexShrink: core.Shrink(1), Color: core.ColorTextMuted},
			}
			heading = core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{title, sidebarTrailing(cx, trailing, nil)}}
			if sec.Collapsible {
				title.Role = core.RoleNone
				title.Style.Padding.Right = 4
				heading = base.Button{Label: sec.Title, Expanded: open, OnPress: func(core.PressEvent) { take(); hold(); toggle() },
					Style:    core.Style{Group: sidebarTitle, Direction: core.Row, AlignItems: core.AlignCenter, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), CornerRadius: 8, Cursor: core.CursorDefault, FocusVisible: FocusRing(-2)},
					Children: []core.Node{title, sidebarTrailing(cx, trailing, held), sidebarArrow(cx, open, held)}}
			}
			heading = core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter},
				StyleFunc: func() core.Style {
					if now().Actions == nil {
						return core.Style{}
					}
					return core.Style{Padding: core.Edges{Right: 4}}
				},
				Children: []core.Node{heading, follow(func(sec SidebarSection) core.Node { return sec.Actions })}}
		}
		items := core.Each(func() []keyedSidebarItem {
			sec := now()
			seen := make(map[string]int, len(sec.Items))
			out := make([]keyedSidebarItem, 0, len(sec.Items))
			for i, it := range sec.Items {
				baseKey := it.ID
				if baseKey == "" {
					baseKey = "#" + strconv.Itoa(i)
				}
				k := numberedKey(seen, baseKey)
				out = append(out, keyedSidebarItem{key: k, item: it})
			}
			return out
		}, func(k keyedSidebarItem) string { return k.key }, func(cx *core.Scope, at func() keyedSidebarItem, _ func() int) core.Node {
			return item(cx, at)
		})
		var note core.Node
		if dynamic {
			note = follow(func(sec SidebarSection) core.Node {
				if sec.Note == nil {
					return nil
				}
				return core.View{Style: core.Style{Padding: core.Symmetric(4, 8)}, Children: []core.Node{sec.Note}}
			})
		} else if sec.Note != nil {
			note = core.View{Style: core.Style{Padding: core.Symmetric(4, 8)}, Children: []core.Node{sec.Note}}
		}
		if sec.Title != "" && sec.Collapsible {
			contentNodes := []core.Node{items}
			if note != nil {
				contentNodes = append(contentNodes, note)
			}
			return base.Collapsible{Open: open, Reveal: func() bool { return true }, TestID: sec.TestID, Children: []core.Node{heading},
				Content: core.View{Style: core.Style{Padding: core.Edges{Top: 2}, Gap: 2}, Children: contentNodes}}
		}
		nodes := make([]core.Node, 0, 3)
		if heading != nil {
			nodes = append(nodes, heading)
		}
		nodes = append(nodes, items)
		if note != nil {
			nodes = append(nodes, note)
		}
		return core.View{TestID: sec.TestID, Style: core.Style{Gap: 2}, Children: nodes}
	}
	body := core.Each(sections.Get, func(k keyedSection) string { return k.key }, func(cx *core.Scope, at func() keyedSection, _ func() int) core.Node { return section(cx, at) })
	bindings := core.Show{When: func() bool { return taking.Get() > 0 }, Then: func(cx *core.Scope) core.Node {
		repeat := core.KeyOptions{When: core.KeyNotEditing, Repeat: true}
		cx.OnKeyWith("up", repeat, move(-1))
		cx.OnKeyWith("down", repeat, move(1))
		cx.OnKeyWith("home", repeat, func() { walk(core.Untracked(cx, stops), 0, 1) })
		cx.OnKeyWith("end", repeat, func() {
			all := core.Untracked(cx, stops)
			walk(all, len(all)-1, -1)
		})
		return nil
	}}
	label, labelFunc := textPair(s.Label, s.LabelFunc)
	return core.Scroll{Ref: scroll, TestID: s.TestID, Style: FillRest, OnScroll: func(e core.ScrollEvent) { offset = e.Offset.Y },
		// The press that takes the keys makes the list pressable, which platforms would expose as one button holding every row: it is a group of the rows' buttons.
		Children: []core.Node{core.View{Ref: content, Role: core.RoleGroup, Label: label, LabelFunc: labelFunc, OnPress: func(core.PressEvent) { take() },
			OnFocus: func() { focused.Set(true); take() }, OnBlur: func() { focused.Set(false); taking.Set(0) },
			Style: core.Style{Padding: core.Edges{Right: 10, Bottom: 12, Left: 10}, Gap: 10}, Children: []core.Node{body, bindings}}}}
}

// sidebarStop is an item the keys move through, and whether it shows.
type sidebarStop struct {
	id    string
	shows bool
}

// stopIndex is where id is in all, -1 when it is not there.
func stopIndex(all []sidebarStop, id string) int {
	return slices.IndexFunc(all, func(s sidebarStop) bool { return s.id == id })
}

// nextStop is the first of all showing from at by step, -1 when none does.
func nextStop(all []sidebarStop, at, step int) int {
	for i := at; i >= 0 && i < len(all); i += step {
		if all[i].shows {
			return i
		}
	}
	return -1
}

// keyedSection is a section under the key that keeps it while the
// sections change.
type keyedSection struct {
	key string
	sec SidebarSection
}

// keyedSidebarItem is a sidebar item under the key that keeps its row
// across SectionsFunc updates and reorders.
type keyedSidebarItem struct {
	key  string
	item SidebarItem
}

// numberedKey is baseKey, numbered with #n when it or that number came
// before in seen, and records it in seen.
func numberedKey(seen map[string]int, baseKey string) string {
	k := baseKey
	if n := seen[baseKey]; n > 0 {
		for {
			k = baseKey + "#" + strconv.Itoa(n)
			if seen[k] == 0 {
				break
			}
			n++
		}
	}
	seen[baseKey]++
	if k != baseKey {
		seen[k]++
	}
	return k
}

// key is what keeps the section at i while the sections change: its title
// and whether it folds, or its place for one with no title.
func (sec SidebarSection) key(i int) string {
	if sec.Title == "" {
		return "#" + strconv.Itoa(i)
	}
	return strconv.FormatBool(sec.Collapsible) + ":" + sec.Title
}

// sidebarTitle is the group of a collapsible section's title.
const sidebarTitle = "sidebar-title"

// sidebarLinger is how long a title's arrow stays after the pointer and
// the focus leave, before Trailing comes back.
const sidebarLinger = 150 * time.Millisecond

// sidebarHold is how long a title's arrow stays after a press, whatever
// the pointer: past the longest fold and the content leaving after it,
// whose many views coming and going can keep the platform from reporting
// the pointer still there.
const sidebarHold = 700 * time.Millisecond

// sidebarHeld is whether a title's arrow is held after a press, and what
// holds it anew.
func sidebarHeld(cx *core.Scope) (held func() bool, hold func()) {
	on := core.NewSignal(cx, false)
	var stop func() bool
	return on.Get, func() {
		if stop != nil {
			stop()
		}
		on.Set(true)
		stop = cx.AfterFunc(sidebarHold, func() { on.Set(false) })
	}
}

// sidebarFade fades a title's arrow or Trailing in or out after delay.
func sidebarFade(delay time.Duration) core.Transition {
	return core.Transition{Duration: quick.Duration, Delay: delay, Easing: core.EaseOut, Properties: core.TransitionOpacity}
}

var (
	sidebarArrowShownStyle    = core.Style{Opacity: core.Alpha(1), Transition: sidebarFade(0)}
	sidebarArrowGroupStyle    = core.GroupStyle{Name: sidebarTitle, Hover: &sidebarArrowShownStyle, Focus: &sidebarArrowShownStyle}
	sidebarTrailingHideStyle  = core.Style{Opacity: core.Alpha(0), Transition: sidebarFade(0)}
	sidebarTrailingGroupStyle = core.GroupStyle{Name: sidebarTitle, Hover: &sidebarTrailingHideStyle, Focus: &sidebarTrailingHideStyle}
)

// sidebarArrow is a collapsible title's arrow, over the title's end so it
// takes no room, showing while the pointer or the focus is on the title or
// it is held when a fine pointer is present, and always otherwise.
func sidebarArrow(cx *core.Scope, open, held func() bool) core.Node {
	// The title's padding sits it a point low.
	s := core.Style{Position: core.Absolute, Top: core.Pt(2), Bottom: core.Pt(0), Right: core.Pt(8), JustifyContent: core.JustifyCenter, PointerEvents: core.PointerEventsNone}
	if finePointer(cx) {
		s.Opacity = core.Alpha(0)
		s.Transition = sidebarFade(sidebarLinger)
		s.GroupStyle = &sidebarArrowGroupStyle
	}
	return core.View{Style: s, StyleFunc: heldStyle(held, core.Alpha(1)), Children: []core.Node{disclosureArrow(cx, open)}}
}

// sidebarTrailing is a title's Trailing, at its end. Under a collapsible
// title's arrow, held being its, it is at least as wide and fades as the
// arrow shows when a fine pointer is present, or stands before it where
// the arrow always shows.
func sidebarTrailing(cx *core.Scope, node core.Node, held func() bool) core.Node {
	s := core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd, FlexShrink: core.NoShrink, Padding: core.Edges{Top: 2, Right: 8}, PointerEvents: core.PointerEventsNone}
	var style func() core.Style
	if held != nil {
		s.MinWidth = core.Pt(8 + iconSize)
		if !finePointer(cx) {
			s.Padding.Right = 8 + iconSize + 4
		} else {
			s.Transition = sidebarFade(sidebarLinger)
			s.GroupStyle = &sidebarTrailingGroupStyle
			style = heldStyle(held, core.Alpha(0))
		}
	}
	return core.View{Style: s, StyleFunc: style, Children: []core.Node{node}}
}

// heldStyle shows opacity while held, as the pointer on the title does.
func heldStyle(held func() bool, opacity core.Opacity) func() core.Style {
	return func() core.Style {
		if !held() {
			return core.Style{}
		}
		return core.Style{Opacity: opacity, Transition: sidebarFade(0)}
	}
}

// startsOpen is whether the section's items show as it first renders.
func (sec SidebarSection) startsOpen() bool {
	switch {
	case !sec.Collapsible || sec.Title == "":
		return true
	case sec.Open != nil:
		return sec.Open()
	default:
		return !sec.DefaultClosed
	}
}

// opener is whether the section's items show, and what flips that: the
// app's Open while now, the section as it is now, has one, its own state
// otherwise.
func (sec SidebarSection) opener(cx *core.Scope, now func() SidebarSection) (open func() bool, toggle func()) {
	if !sec.Collapsible || sec.Title == "" {
		return func() bool { return true }, func() {}
	}
	own := core.NewSignal(cx, !sec.DefaultClosed)
	open = func() bool {
		if o := now().Open; o != nil {
			return o()
		}
		return own.Get()
	}
	return open, func() {
		next := !core.Untracked(cx, open)
		own.Set(next)
		if on := now().OnOpenChange; on != nil {
			on(next)
		}
	}
}
