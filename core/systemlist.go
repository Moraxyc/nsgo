package core

import (
	"maps"
	"reflect"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// SystemList is the platform's own list of sections of rows: an inset grouped UITableView on iOS, a component the backend registers; ui.FormList shows it there under ui.Adapt.System. Elsewhere it shows nothing, and SystemListAvailable says whether it shows. It fills its box and scrolls itself, reusing its cells and keeping its place as rows come, go and change.
//
// Its Children are SystemListSections, SystemListRows, which without a section around them make one, and any other views, each a row of its own: on the section's card, or outside sections on the page's background. The regions among them, such as Each, Show and Dynamic, add, remove and move rows, which keep their identity as the region's views do.
type SystemList struct {
	Ref      *Ref
	Children []Node
	// Style sizes and colors the list. The top and bottom of its padding are room its content scrolls through, as Behavior.ContentInset's; the system leaves its own at the sides.
	Style     Style
	StyleFunc func() Style
	// Behavior is how it scrolls, of which a list takes the insets, the bounces and the keyboard's.
	Behavior ScrollBehavior
	// OnRefresh, Refreshing, OnLoadMore, LoadingMore and OnScroll are Scroll's.
	OnRefresh   func()
	Refreshing  func() bool
	OnLoadMore  func()
	LoadingMore func() bool
	OnScroll    func(ScrollEvent)
	Label       string
	LabelFunc   func() string
	TestID      string
}

// SystemListSection is a section of a SystemList: rows on a card under Header and over Footer.
type SystemListSection struct {
	Header, Footer func() string
	// Fill is the card's color, the system's when it is nil or returns 0.
	Fill     func() Color
	Children []Node
	TestID   string
	// Else is what shows where no SystemList is right around it, nothing when nil.
	Else func(*Scope) Node
}

// SystemListMark is what ends a SystemListRow.
type SystemListMark uint8

const (
	SystemListMarkNone SystemListMark = iota
	// SystemListMarkDisclosure is a chevron, for a row that opens a page.
	SystemListMarkDisclosure
	// SystemListMarkExternal is an arrow up and out, for a row that leaves the app.
	SystemListMarkExternal
	// SystemListMarkCheck is a checkmark in the accent, for the row chosen.
	SystemListMarkCheck
)

// SystemListCell is what a SystemListRow shows. Colors are the system's when zero.
type SystemListCell struct {
	Title, Subtitle, Value                string
	TitleColor, SubtitleColor, ValueColor Color
	TitleWeight                           FontWeight
	// TitleMaxLines and SubtitleMaxLines limit the lines of the title and the subtitle when set, and TabularValue gives the value's digits one width.
	TitleMaxLines, SubtitleMaxLines int
	TabularValue                    bool
	// Symbol names the SF Symbol that leads the row, and Icon what shows where the system does not know it. IconColor is the accent when zero; TileColor, when set, puts the icon on a rounded tile, as in Settings.
	Symbol               string
	Icon                 *SVG
	IconColor, TileColor Color
	// IconSlot keeps the icon's room while Symbol and Icon are empty.
	IconSlot bool
	Mark     SystemListMark
	// Checked is what assistive technology reads of a row chosen among others.
	Checked, Disabled bool
	// Label is what assistive technology reads in place of the texts.
	Label string
}

// SystemListAction is an action a swipe on a SystemListRow reveals: a MenuItem, on Tint, which is gray when zero and red for a Destructive one, whose full swipe runs it when it is the first of its side.
type SystemListAction struct {
	MenuItem
	Tint   Color
	TestID string
}

// SystemListRow is a row of a SystemList: a cell of the platform's own that shows Cell, with Control at its end, or Content alone, any views, which fill the cell and give it its height.
type SystemListRow struct {
	// Cell is tracked, so the row follows what it reads.
	Cell    func() SystemListCell
	Control Node
	Content Node
	OnPress func()
	Role    Role
	// Menu, Leading and Trailing are the row's context menu and its swipe actions, the first nearest the edge, tracked.
	Menu              func() []MenuItem
	Leading, Trailing func() []SystemListAction
	TestID            string
	// Else is SystemListSection's.
	Else func(*Scope) Node
}

// SystemListAvailable reports whether the platform has a SystemList: iOS, not a watch or a TV.
func SystemListAvailable(cx *Scope) bool { return systemControlsOn(cx) }

// Render implements Node.
func (l SystemList) Render(cx *Scope) Node {
	return systemOrNothing(cx, l.TestID, func(cx *Scope) Node {
		// The platform makes cells of the rows that show, from what every row says.
		ProvideEagerRows(cx, func() bool { return true })
		margin := NewSignal(cx, Points(0))
		systemListMarginKey.Provide(cx, margin)
		return mountedTable{l, margin}
	})
}

var systemListMarginKey = NewKey[*Signal[Points]]("system list margin", nil)

// SystemListMargin returns the room the platform's cells leave at the sides of their texts in the SystemList around cx, for a view in one of its rows to start and end where they do. It is 0 outside a SystemList and until the platform has shown a row.
func SystemListMargin(cx *Scope) func() Points {
	if margin := systemListMarginKey.Use(cx); margin != nil {
		return margin.Get
	}
	return func() Points { return 0 }
}

// tableNode is what a SystemList's scroll view keeps.
type tableNode struct {
	// content, left and right are what the platform last reported of its content (driver.TableLayout), and at the places of the views its rows hold.
	content     Size
	left, right Points
	margin      *Signal[Points] // SystemListMargin's
	at          map[NodeID]Point
	// pad is what the view's padding adds to the content's insets (padTable).
	pad Edges
	// sent are the sections the platform has; own are the rows and sections of views outside SystemListRows, by their view.
	sent  []*driver.TableSection
	named bool
	// rev is the last driver.Table's sent, and laid the one the platform last reported the layout of.
	rev, laid uint32
	own       map[NodeID]*ownRow
	round     uint64
}

// tableMargin is the room beside a list's cards until the platform reports it, iOS's on a phone.
const tableMargin Points = 16

type ownRow struct {
	row     *driver.TableRow
	section *driver.TableSection
	round   uint64
}

// tablePart marks a region as a section or a row of the SystemList around it.
type tablePart struct {
	id driver.NodeID
	// Of a section.
	section        bool
	header, footer string
	fill           Color
	testID         string
	sentSection    *driver.TableSection
	// Of a row: data is what its Cell says, and sent the row the platform has, nil once data changed.
	data             driver.TableRow
	sent             *driver.TableRow
	control, content *Ref
	press            func()
	owner            *Scope
}

// mountedTable is a SystemList where the platform has one.
type mountedTable struct {
	SystemList
	margin *Signal[Points]
}

func (l mountedTable) Render(*Scope) Node { return l }

func (l mountedTable) mountIn(t *Tree, cx *Scope, parent *node) {
	t.enableNative()
	n := t.newNode(driver.KindScroll, parent, cx)
	n.ownExtra().table = &tableNode{left: tableMargin, right: tableMargin, margin: l.margin, at: map[NodeID]Point{}, own: map[NodeID]*ownRow{}}
	sc := &scrollNode{}
	sc.Epoch = &t.pageEpoch
	n.scroll = sc
	style := l.Style
	t.bindStylePtr(cx, n, &style, l.StyleFunc)
	h := handlers{}
	if on := l.OnScroll; on != nil {
		h.scroll = func(p Point) { on(n.scrollEvent(p)) }
	}
	n.setHandlers(h)
	n.setProps(driver.ViewProps{Label: l.Label, TestID: l.TestID})
	if l.LabelFunc != nil {
		t.bindAccessibilityText(cx, n, &n.ownProps().Label, l.LabelFunc)
	}
	t.setRef(n, l.Ref)
	t.scrolls = append(t.scrolls, n)
	t.bindScrollSpec(cx, n, scrollSpec{behavior: l.Behavior, refreshing: l.Refreshing, onRefresh: l.OnRefresh, onScroll: l.OnScroll,
		onLoadMore: l.OnLoadMore, loadingMore: l.LoadingMore})
	n.table.pad = Edges{}
	n.padTable()
	for _, c := range l.Children {
		t.mount(cx, n, c)
	}
}

// padTable has the content's insets follow the padding of n, a SystemList's view, and reports whether they changed.
func (n *node) padTable() bool {
	pad := Edges{Top: n.style.Padding.Top, Bottom: n.style.Padding.Bottom}
	if pad == n.table.pad {
		return false
	}
	in := &n.scroll.config.Behavior.ContentInset
	in.Top += pad.Top - n.table.pad.Top
	in.Bottom += pad.Bottom - n.table.pad.Bottom
	n.table.pad = pad
	return true
}

// Render implements Node.
func (s SystemListSection) Render(*Scope) Node { return s }

func (s SystemListSection) mountIn(t *Tree, cx *Scope, parent *node) {
	if parent.tableAbove() == nil {
		if s.Else != nil {
			t.mount(cx, parent, s.Else(cx))
		}
		return
	}
	region := t.newRegion(parent, cx)
	p := t.newTablePart(region)
	p.section, p.testID = true, s.TestID
	cx.renderEffect(func() {
		var header, footer string
		var fill Color
		if s.Header != nil {
			header = s.Header()
		}
		if s.Footer != nil {
			footer = s.Footer()
		}
		if s.Fill != nil {
			fill = cx.ResolveColor(s.Fill())
		}
		if header != p.header || footer != p.footer || fill != p.fill {
			p.header, p.footer, p.fill = header, footer, fill
			t.mark(region)
		}
	})
	for _, c := range s.Children {
		t.mount(cx, region, c)
	}
}

// Render implements Node.
func (r SystemListRow) Render(*Scope) Node { return r }

func (r SystemListRow) mountIn(t *Tree, cx *Scope, parent *node) {
	if parent.tableAbove() == nil {
		if r.Else != nil {
			t.mount(cx, parent, r.Else(cx))
		}
		return
	}
	region := t.newRegion(parent, cx)
	p := t.newTablePart(region)
	p.press, p.owner = r.OnPress, cx
	if t.tableRows == nil {
		t.tableRows = map[NodeID]*tablePart{}
	}
	t.tableRows[p.id] = p
	cx.Cleanup(func() {
		delete(t.tableRows, p.id)
		t.forgetRowMenus(&p.data)
	})
	cx.renderEffect(func() {
		var c SystemListCell
		if r.Cell != nil {
			c = r.Cell()
		}
		d := driver.TableRow{ID: p.id, Title: c.Title, Subtitle: c.Subtitle, Value: c.Value, TitleColor: cx.ResolveColor(c.TitleColor), SubtitleColor: cx.ResolveColor(c.SubtitleColor), ValueColor: cx.ResolveColor(c.ValueColor),
			TitleWeight: c.TitleWeight, TitleLines: c.TitleMaxLines, SubtitleLines: c.SubtitleMaxLines, Digits: c.TabularValue, Symbol: c.Symbol, Icon: driver.MenuIcon{SVG: c.Icon}, IconColor: cx.ResolveColor(c.IconColor), TileColor: cx.ResolveColor(c.TileColor), IconSlot: c.IconSlot,
			Mark: driver.TableMark(c.Mark), Pressable: r.OnPress != nil, Disabled: c.Disabled, Checked: c.Checked, Role: r.Role, Label: c.Label, TestID: r.TestID}
		if c.Mark == SystemListMarkCheck {
			d.CheckColor = cx.ResolveColor(ColorAccent)
		}
		if confinement(region.owner) == nil {
			if r.Menu != nil {
				d.Menu = t.cellMenu(region.owner, r.Menu(), p.data.Menu)
			}
			if r.Leading != nil {
				d.Leading = t.cellActions(cx, r.Leading(), p.data.Leading)
			}
			if r.Trailing != nil {
				d.Trailing = t.cellActions(cx, r.Trailing(), p.data.Trailing)
			}
		}
		if reflect.DeepEqual(d, p.data) {
			return
		}
		p.data, p.sent = d, nil
		t.mark(region)
	})
	switch {
	case r.Content != nil:
		p.content = &Ref{}
		t.mount(cx, region, View{Ref: p.content, Children: []Node{r.Content}})
	case r.Control != nil:
		p.control = &Ref{}
		t.mount(cx, region, View{Ref: p.control, Style: Style{AlignSelf: AlignEnd, FlexShrink: NoShrink}, Children: []Node{r.Control}})
	}
}

// tableAbove is the SystemList n or a region around it is right in.
func (n *node) tableAbove() *tableNode {
	for n != nil && n.kind == 0 {
		if n.tablePart != nil && !n.tablePart.section {
			return nil
		}
		n = n.parent
	}
	if n == nil {
		return nil
	}
	return n.table
}

// tableRowBase keeps the IDs of a table's rows and sections apart from the views'.
const tableRowBase NodeID = 1 << 31

func (t *Tree) newTablePart(region *node) *tablePart {
	t.tableIDs++
	p := &tablePart{id: tableRowBase | t.tableIDs}
	region.ownExtra().tablePart = p
	return p
}

// cellMenu is items as owner's row sends them: had, the entries sent before, where they read the same, so that a menu that shows goes on running what is chosen from it.
func (t *Tree) cellMenu(owner *Scope, items []MenuItem, had []driver.MenuEntry) []driver.MenuEntry {
	actions := map[uint32]menuAction{}
	entries := t.viewMenuEntries(items, owner, actions)
	if t.viewMenuActions == nil && len(actions) > 0 {
		t.viewMenuActions = map[uint32]menuAction{}
	}
	if len(entries) > 0 && sameMenu(had, entries) {
		moveMenuActions(had, entries, actions, t.viewMenuActions)
		return had
	}
	t.forgetMenuEntries(had)
	maps.Copy(t.viewMenuActions, actions)
	if len(entries) == 0 {
		return nil
	}
	return entries
}

func (t *Tree) forgetMenuEntries(entries []driver.MenuEntry) {
	for _, id := range menuActionIDs(entries, nil) {
		delete(t.viewMenuActions, id)
	}
}

func (t *Tree) forgetRowMenus(d *driver.TableRow) {
	t.forgetMenuEntries(d.Menu)
	for _, side := range [][]driver.TableAction{d.Leading, d.Trailing} {
		for _, a := range side {
			delete(t.viewMenuActions, a.ID)
		}
	}
}

func (t *Tree) cellActions(cx *Scope, actions []SystemListAction, had []driver.TableAction) []driver.TableAction {
	items := make([]MenuItem, len(actions))
	for i, a := range actions {
		items[i] = a.MenuItem
	}
	before := make([]driver.MenuEntry, len(had))
	for i, a := range had {
		before[i] = a.MenuEntry
	}
	entries := t.cellMenu(cx, items, before)
	if len(entries) == 0 {
		return nil
	}
	out := make([]driver.TableAction, len(entries))
	for i, e := range entries {
		out[i] = driver.TableAction{MenuEntry: e, Tint: cx.ResolveColor(actions[i].Tint), TestID: actions[i].TestID}
	}
	return out
}

// payload is the row as the platform gets it, the one it has where nothing changed.
func (p *tablePart) payload() *driver.TableRow {
	var content, control NodeID
	var contentSize, controlSize Size
	if n := p.content.live(); n != nil {
		content, contentSize = n.id, n.frame.Size
	}
	if n := p.control.live(); n != nil && n.frame.Size.Width > 0 && n.frame.Size.Height > 0 {
		control, controlSize = n.id, n.frame.Size
	}
	if s := p.sent; s != nil && s.Content == content && s.ContentSize == contentSize && s.Control == control && s.ControlSize == controlSize {
		return s
	}
	d := p.data
	d.Content, d.ContentSize, d.Control, d.ControlSize = content, contentSize, control, controlSize
	p.sent = &d
	return &d
}

func (r *Ref) live() *node {
	if r == nil || r.n == nil || r.n.deleted {
		return nil
	}
	return r.n
}

// tableSections are the sections n, a SystemList's view, shows, those the platform has where nothing changed.
func (n *node) tableSections() []*driver.TableSection {
	tb := n.table
	tb.round++
	var out []*driver.TableSection
	keep := func(old *driver.TableSection, s driver.TableSection) *driver.TableSection {
		if old != nil && old.ID == s.ID && old.Header == s.Header && old.Footer == s.Footer && old.TestID == s.TestID && old.Bare == s.Bare && old.Fill == s.Fill && slices.Equal(old.Rows, s.Rows) {
			return old
		}
		return &s
	}
	own := func(c *node) *ownRow {
		o := tb.own[c.id]
		if o == nil {
			o = &ownRow{}
			tb.own[c.id] = o
		}
		o.round = tb.round
		m := c.roundedLayout().Margin
		inset := Edges{Top: Points(m.Top), Bottom: Points(m.Bottom)}
		if o.row == nil || o.row.ContentSize != c.frame.Size || o.row.ContentInset != inset {
			o.row = &driver.TableRow{ID: c.id, Content: c.id, ContentSize: c.frame.Size, ContentInset: inset}
		}
		return o
	}
	// loose are the rows since the last section that have none.
	var loose []*driver.TableRow
	flush := func() {
		if len(loose) == 0 {
			return
		}
		s := driver.TableSection{ID: loose[0].ID, Rows: loose}
		var old *driver.TableSection
		if i := slices.IndexFunc(tb.sent, func(o *driver.TableSection) bool { return o.ID == s.ID }); i >= 0 {
			old = tb.sent[i]
		}
		out = append(out, keep(old, s))
		loose = nil
	}
	var walk func(children []*node, in *driver.TableSection)
	walk = func(children []*node, in *driver.TableSection) {
		for _, c := range children {
			p := c.tablePart
			switch {
			case c.kind == 0 && p == nil:
				walk(c.children, in)
			case c.kind == 0 && p.section:
				if in != nil {
					// A section in a section adds its rows to it.
					walk(c.children, in)
					continue
				}
				flush()
				s := driver.TableSection{ID: p.id, Header: p.header, Footer: p.footer, TestID: p.testID, Fill: p.fill}
				walk(c.children, &s)
				if len(s.Rows) == 0 && s.Header == "" && s.Footer == "" {
					continue
				}
				p.sentSection = keep(p.sentSection, s)
				out = append(out, p.sentSection)
			case c.kind == 0:
				if in != nil {
					in.Rows = append(in.Rows, p.payload())
				} else {
					loose = append(loose, p.payload())
				}
			case !c.inFlow() || c.hidden || c.style.Position == Absolute:
			case in != nil:
				in.Rows = append(in.Rows, own(c).row)
			default:
				flush()
				o := own(c)
				o.section = keep(o.section, driver.TableSection{ID: c.id, Bare: true, Rows: []*driver.TableRow{o.row}})
				out = append(out, o.section)
			}
		}
	}
	walk(n.children, nil)
	flush()
	for id, o := range tb.own {
		if o.round != tb.round {
			delete(tb.own, id)
		}
	}
	return out
}

// emitTable sends the table n shows where it differs from the platform's.
func (t *Tree) emitTable(n *node, first bool) {
	tb := n.table
	sections := n.tableSections()
	if !first && tb.named && slices.Equal(sections, tb.sent) {
		return
	}
	tb.sent, tb.named = sections, true
	tb.rev++
	t.items = append(t.items, driver.MountItem{Kind: driver.ItemNative, ID: n.id,
		Payload: &driver.NativeConfig{Component: driver.TableComponent, Props: map[string]any{"table": &driver.Table{Sections: sections, Rev: tb.rev}}}})
}

// dispatchTable handles what SystemList view n's platform reports.
func (t *Tree) dispatchTable(n *node, ev driver.Event) {
	tb := n.table
	switch data := ev.Data.(type) {
	case NodeID:
		p := t.tableRows[data]
		if ev.Text != "press" || p == nil || p.press == nil || p.data.Disabled {
			return
		}
		t.activated = p.owner
		t.within(p.owner, p.press)
	case *driver.TableLayout:
		if data.Rev != tb.laid {
			tb.laid = data.Rev
			// The commit looks at how near the end the rows that came are.
			t.mark(n)
		}
		if data.Margin > 0 {
			tb.margin.Set(data.Margin)
		}
		moved := data.Content != tb.content
		tb.content = data.Content
		for _, pl := range data.Places {
			if at, ok := tb.at[pl.View]; !ok || at != pl.At {
				tb.at[pl.View] = pl.At
				moved = true
			}
		}
		if data.Left >= 0 && (data.Left != tb.left || data.Right != tb.right) {
			// The views in the rows are as wide as its cards.
			tb.left, tb.right = data.Left, data.Right
			n.lstyle = nil
			moved = true
		}
		if moved {
			t.markLayout(n)
			t.mark(n)
		}
	}
}

// tableFrame is f, the frame layout gave child c of SystemList view n, where the platform has it.
func (tb *tableNode) tableFrame(c *node, f Bounds) Bounds {
	if at, ok := tb.at[c.id]; ok {
		f.Origin = at
	}
	return f
}

// revealRow has the platform scroll SystemList view n to the row of node to, one of its rows or in one.
func (t *Tree) revealRow(n, to *node, opts RevealOptions) {
	var id NodeID
	var find func(c *node) bool
	find = func(c *node) bool {
		if c.kind != 0 {
			id = c.id
			return true
		}
		if p := c.tablePart; p != nil && !p.section {
			id = p.id
			return true
		}
		return slices.ContainsFunc(c.children, find)
	}
	for c := to.parent; c != nil && c != n; c = c.parent {
		if c.tablePart != nil && !c.tablePart.section {
			to = c
		}
	}
	if !find(to) {
		return
	}
	align := "start"
	switch opts.Vertical {
	case ScrollAlignCenter:
		align = "center"
	case ScrollAlignEnd:
		align = "end"
	case ScrollAlignNearest:
		align = "nearest"
	}
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemNativeCommand, ID: n.id, Value: "reveal", Payload: driver.TableReveal{Row: id, Align: align, Animated: opts.Animated}})
	t.changed = true
}
