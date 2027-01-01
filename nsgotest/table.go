package nsgotest

import (
	"slices"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// tableModel is the platform's own list of a core.SystemList (driver.TableComponent) as the model shows it: a view for each section, and in it one for each row, which reads as the row's cell does to a user, with its texts and the views it holds inside. Headless, the rows are about as tall as UIKit's; on a target they are where the platform has them.
type tableModel struct {
	table *driver.Table
	rows  map[driver.NodeID]*View
	// places are the frames, in the table's content, of the rows a target shows.
	places   map[driver.NodeID]driver.Bounds
	reported driver.TableLayout
	at       map[driver.NodeID]driver.Point
	dirty    bool
}

// About UIKit's measures, in points.
const (
	tableMargin       = 16
	tableRowHeight    = 52
	tableTallHeight   = 64
	tableHeaderHeight = 44
	tableFooterHeight = 34
	tableGap          = 35
	tableLetter       = 9
	tableLine         = 22
)

// tableOf is the table view v is or is a row's view of, or nil.
func (v *View) tableOf() *View {
	if v != nil {
		if v.table != nil {
			return v
		}
		if v.row != nil {
			return v.rowTable
		}
	}
	return nil
}

// touchTable has the rows laid out again at the end of the batch where v is a table or a view a row holds.
func (v *View) touchTable() {
	if t := v.tableOf(); t != nil {
		t.table.dirty = true
	} else if t := v.Parent.tableOf(); t != nil {
		t.table.dirty = true
	}
}

// settleTables shows the rows of the tables a batch changed.
func (a *App) settleTables() {
	for _, v := range a.views {
		if v.table != nil && v.table.dirty {
			a.showTable(v)
		}
	}
}

// showTable gives table view v a view for each of its rows, and headless reports their layout as the platform does.
func (a *App) showTable(v *View) {
	m := v.table
	m.dirty = false
	if m.table == nil {
		return
	}
	width := max(v.Frame.Size.Width-2*tableMargin, 0)
	rows := make(map[driver.NodeID]*View, len(m.rows))
	held := map[driver.NodeID]driver.Point{}
	var y driver.Points
	// A target's rows that do not show are about where they follow from the nearest that do.
	shift, shifted := a.tableShift(v)
	v.Children = v.Children[:0]
	for _, sec := range m.table.Sections {
		s := &View{Kind: KindView, Style: viewStyle(driver.DefaultViewStyle), Parent: v, Props: ViewProps{TestID: sec.TestID}}
		s.Frame.Origin.Y = y
		at := driver.Points(tableGap)
		if sec.Header != "" {
			at = tableHeaderHeight
			s.add(tableText(sec.Header, driver.Point{X: 2 * tableMargin, Y: at - tableLine - 6}, width))
		}
		for _, r := range sec.Rows {
			c := m.rows[r.ID]
			if c == nil {
				c = &View{ID: r.ID, Kind: KindView, Style: viewStyle(driver.DefaultViewStyle), rowTable: v}
			}
			rows[r.ID] = c
			size := driver.Size{Width: width, Height: tableRowSize(r)}
			c.Frame = driver.Bounds{Origin: driver.Point{X: tableMargin, Y: at}, Size: size}
			if real, ok := m.places[r.ID]; ok {
				c.Frame = driver.Bounds{Origin: driver.Point{X: real.Origin.X, Y: real.Origin.Y - y}, Size: real.Size}
				shift, shifted = real.Origin.Y-(y+at), true
				size = real.Size
			} else if shifted {
				c.Frame.Origin.Y += shift
			}
			c.ShownFrame = c.Frame
			a.showRow(v, s, c, r)
			for _, k := range c.Children {
				if k.ID != 0 {
					held[k.ID] = driver.Point{X: c.Frame.Origin.X + k.Frame.Origin.X, Y: y + c.Frame.Origin.Y + k.Frame.Origin.Y}
				}
			}
			at += tableRowSize(r)
			if real, ok := m.places[r.ID]; ok {
				at += real.Size.Height - tableRowSize(r)
			}
		}
		if sec.Footer != "" {
			s.add(tableText(sec.Footer, driver.Point{X: 2 * tableMargin, Y: at + 6}, width))
			at += tableFooterHeight
		}
		s.Frame.Size = driver.Size{Width: v.Frame.Size.Width, Height: at}
		s.ShownFrame = s.Frame
		v.add(s)
		y += at
	}
	m.rows = rows
	y += tableGap
	if a.target != nil {
		return
	}
	v.Content = driver.Size{Width: v.Frame.Size.Width, Height: y}
	if v.Frame.Size.Width <= 0 {
		return
	}
	next := driver.TableLayout{Rev: m.table.Rev, Content: v.Content, Left: tableMargin, Right: tableMargin, Margin: tableMargin}
	for id, at := range held {
		if was, ok := m.at[id]; !ok || was != at {
			next.Places = append(next.Places, driver.TablePlace{View: id, At: at})
		}
	}
	if next.Rev == m.reported.Rev && len(next.Places) == 0 && next.Content == m.reported.Content && next.Left == m.reported.Left {
		return
	}
	m.at, m.reported = held, driver.TableLayout{Rev: next.Rev, Content: next.Content, Left: next.Left}
	a.post(driver.Event{Kind: driver.EventNative, ID: v.ID, Text: "layout", Data: &next})
}

// tableShift is how far below its estimated place the first row a target shows is, for the rows above it.
func (a *App) tableShift(v *View) (driver.Points, bool) {
	var y driver.Points
	for _, sec := range v.table.table.Sections {
		y += tableGap
		if sec.Header != "" {
			y += tableHeaderHeight - tableGap
		}
		for _, r := range sec.Rows {
			if real, ok := v.table.places[r.ID]; ok {
				return real.Origin.Y - y, true
			}
			y += tableRowSize(r)
		}
		if sec.Footer != "" {
			y += tableFooterHeight
		}
	}
	return 0, false
}

func tableRowSize(r *driver.TableRow) driver.Points {
	switch {
	case r.Content != 0:
		return r.ContentSize.Height + r.ContentInset.Top + r.ContentInset.Bottom
	case r.Subtitle != "":
		return max(tableTallHeight, r.ControlSize.Height+tableLine)
	}
	return max(tableRowHeight, r.ControlSize.Height+tableLine)
}

func (v *View) add(c *View) {
	c.Parent = v
	v.Children = append(v.Children, c)
}

// tableText is a text the platform draws in a table.
func tableText(text string, at driver.Point, most driver.Points) *View {
	size := driver.Size{Width: min(driver.Points(tableLetter*utf8.RuneCountInString(text)), most), Height: tableLine}
	v := &View{Kind: KindText, Text: text, Style: viewStyle(driver.DefaultViewStyle), Frame: driver.Bounds{Origin: at, Size: size}}
	v.ShownFrame = v.Frame
	return v
}

// showRow has c, in section view s of table v, show r.
func (a *App) showRow(v, s, c *View, r *driver.TableRow) {
	c.row = r
	c.Children = c.Children[:0]
	c.Props = ViewProps{Role: r.Role, Label: r.Label, TestID: r.TestID, Disabled: r.Disabled}
	if r.Role == driver.RoleRadio || r.Role == driver.RoleCheckbox || r.Role == driver.RoleSwitch {
		c.Props.Checked = r.Checked
	} else {
		c.Props.Selected = r.Checked
	}
	c.Events = 0
	if r.Pressable {
		c.Events = 1 << driver.EventPress
		if r.Role == driver.RoleNone {
			c.Props.Role = driver.RoleButton
			if r.Mark == driver.TableMarkExternal {
				c.Props.Role = driver.RoleLink
			}
		}
	}
	c.contextMenu, c.ContextMenu = r.Menu, menuItems(r.Menu)
	var actions []driver.AccessibilityAction
	for _, act := range slices.Concat(r.Leading, r.Trailing) {
		if !act.Disabled {
			actions = append(actions, driver.AccessibilityAction{Name: act.Label, Label: act.Label})
		}
	}
	if len(actions) > 0 {
		c.Props.Actions = &actions
	}
	s.add(c)
	size := c.Frame.Size
	hold := func(id driver.NodeID, at driver.Point) {
		if k := a.views[id]; k != nil {
			k.Parent = c
			k.Frame.Origin, k.ShownFrame.Origin = at, at
			c.Children = append(c.Children, k)
		}
	}
	if r.Content != 0 {
		hold(r.Content, driver.Point{X: r.ContentInset.Left, Y: r.ContentInset.Top})
		return
	}
	x := driver.Points(tableMargin)
	if r.IconSlot || r.Symbol != "" || !r.Icon.Empty() {
		x += 40
	}
	room := size.Width - x - tableMargin
	if r.Title != "" {
		at := driver.Point{X: x, Y: (size.Height - tableLine) / 2}
		if r.Subtitle != "" {
			at.Y = size.Height/2 - tableLine
		}
		c.add(tableText(r.Title, at, room))
	}
	if r.Subtitle != "" {
		c.add(tableText(r.Subtitle, driver.Point{X: x, Y: size.Height / 2}, room))
	}
	end := size.Width - tableMargin
	if r.Mark != driver.TableMarkNone {
		end -= 20
	}
	if r.Control != 0 {
		end -= r.ControlSize.Width
		hold(r.Control, driver.Point{X: end, Y: (size.Height - r.ControlSize.Height) / 2})
		end -= 8
	}
	if r.Value != "" {
		t := tableText(r.Value, driver.Point{}, room/2)
		t.Frame.Origin = driver.Point{X: end - t.Frame.Size.Width, Y: (size.Height - tableLine) / 2}
		t.ShownFrame = t.Frame
		c.add(t)
	}
}

// tableEvent sends what the platform reports of table row v.
func (a *App) tableEvent(v *View) {
	a.dispatch(driver.Event{Kind: driver.EventNative, ID: v.rowTable.ID, Text: "press", Data: v.ID})
}

// rowAction is the swipe action of row v named name, by its label or test ID, or nil, and whether it is a leading one.
func (v *View) rowAction(name string) (act *driver.TableAction, leading bool) {
	if v.row == nil {
		return nil, false
	}
	for _, side := range []struct {
		actions []driver.TableAction
		leading bool
	}{{v.row.Leading, true}, {v.row.Trailing, false}} {
		for i := range side.actions {
			if c := &side.actions[i]; c.Label == name || c.TestID != "" && c.TestID == name {
				return c, side.leading
			}
		}
	}
	return nil, false
}

// swipeRow runs act of row v: headless as the platform reports it, and on a target by swiping the row open and pressing the action's button.
func (a *App) swipeRow(v *View, act *driver.TableAction, leading bool) {
	a.t.Helper()
	if act.Disabled {
		a.t.Fatalf("nsgotest: the swipe action %q is disabled", act.Label)
	}
	if a.target == nil {
		a.dispatch(driver.Event{Kind: driver.EventMenu, Count: act.ID})
		a.done()
		return
	}
	s, ok := a.target.surface.(testhost.TableSurface)
	if !ok {
		a.t.Fatalf("nsgotest: this target cannot swipe a system list's rows")
	}
	from := a.target.reveal(v)
	if s.RunTableAction(v.rowTable.ID, v.ID, act.Label) {
		a.done()
		return
	}
	by := -v.Frame.Size.Width / 3
	if leading != (a.env != nil && a.env.RTL) {
		by = -by
	}
	a.target.drag(from, []driver.Point{{X: from.X + by, Y: from.Y}})
	a.target.settle()
	at, shown := s.TableButton(v.rowTable.ID, act.Label)
	if !shown {
		a.failWithDumpf("nsgotest: the row shows no button for its swipe action %q", act.Label)
	}
	a.target.press(at, 0, driver.Modifiers{})
	// The row takes no other touch until it has closed.
	for deadline := time.Now().Add(2 * time.Second); shown && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		a.target.settle()
		_, shown = s.TableButton(v.rowTable.ID, act.Label)
	}
	a.done()
}

// revealTableRow scrolls table v headless as its "reveal" command asks.
func (a *App) revealTableRow(v *View, to driver.TableReveal) {
	if a.target != nil || v.table == nil {
		return
	}
	if v.table.dirty {
		a.showTable(v)
	}
	row := v.table.rows[to.Row]
	if row == nil {
		return
	}
	in := v.Scroll.Behavior.ContentInset
	top := row.Parent.Frame.Origin.Y + row.Frame.Origin.Y
	start, end := top-in.Top, top+row.Frame.Size.Height-v.Frame.Size.Height+in.Bottom
	y := v.Offset.Y
	switch to.Align {
	case "start":
		y = start
	case "end":
		y = end
	case "center":
		y = (start + end) / 2
	default:
		y = min(max(y, end), start)
	}
	prev := v.Offset
	v.Offset = v.clamp(core.Point{X: v.Offset.X, Y: y})
	if v.Offset == prev {
		return
	}
	a.anim.Scroll(v.ID, v.Offset)
	a.post(driver.Event{Kind: driver.EventScroll, ID: v.ID, Point: v.Offset, Count: v.Applied})
	if v.Events.Has(driver.EventScrollEnd) {
		a.post(driver.Event{Kind: driver.EventScrollEnd, ID: v.ID, Point: v.Offset, Count: v.Applied})
	}
}

// placeTables reads where the platform has the rows of the tables it shows.
func (t *target) placeTables() {
	s, ok := t.surface.(testhost.TableSurface)
	if !ok {
		return
	}
	for id, v := range t.a.views {
		if v.table == nil {
			continue
		}
		if places, content, shown := s.TableRows(id); shown {
			v.table.places, v.Content = places, content
			t.a.showTable(v)
		}
	}
}
