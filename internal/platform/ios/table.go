//go:build ios

package ios

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// core.SystemList's view (driver.TableComponent): an inset grouped UITableView, which is a scroll view to the rest of the backend, with its insets, refresh control, keyboard and header. Its data source is UIKit's diffable one, whose items are the rows' IDs: UIKit works out what comes, goes and moves, animates it and keeps the place, and a row whose content alone changed has its cell configured again where it is, so a swipe that is open or a field being edited in it stays. The cells are UIKit's own, drawn by UIListContentConfiguration. A view a row holds is the core's, laid out as a child of the table and shown inside the row's cell while the table has one.

// The values of UIKit's enums the table uses.
const (
	tableStyleInsetGrouped = 2

	cellAccessoryNone       = 0
	cellAccessoryDisclosure = 1
	cellAccessoryCheckmark  = 3

	cellSelectionNone    = 0
	cellSelectionDefault = 3

	actionStyleNormal      = 0
	actionStyleDestructive = 1

	scrollPositionNone   = 0
	scrollPositionTop    = 1
	scrollPositionMiddle = 2
	scrollPositionBottom = 3
)

const (
	// tableIconPoints is the side of an icon without a tile, about an SF Symbol's in the body's type, tableTilePoints that of the rounded tile of the icons in Settings, and tableTileGlyph the most its glyph takes.
	tableIconPoints = 24
	tableTilePoints = 30
	tableTileGlyph  = 20
	// tableAccessoryGap is between what a row's end holds.
	tableAccessoryGap = 8
	// tableSettle is how long a row that opened a page stays selected when no page covered the table, and how long the row of a destructive action waits for the app to remove it.
	tableSettle = 600 * time.Millisecond
)

// tableView is what a view with driver.TableComponent keeps.
type tableView struct {
	v      *view
	s      *surface
	source objc.ID // the diffable data source
	// want is the table of the batch being applied, moved whether a view in it came.
	want  *driver.Table
	moved bool
	shown *driver.Table
	rows  map[driver.NodeID]tableRow
	// contents are the rows that show a view alone, by that view.
	contents map[driver.NodeID]*driver.TableRow
	// slots are the reuse identifiers of the rows that show a view alone, one each, so that the view stays in one cell and keeps the focus: the identifiers of rows that went serve new ones.
	slots     map[driver.NodeID]int
	freeSlots []int
	slotCount int
	// kind is the reuse identifier of the cells of the other rows. redirect gives both new ones.
	kind string
	rtl  bool
	// ends run once a row of a destructive action is removed, or tableSettle later.
	ends map[driver.NodeID]objc.ID
	// content, left, right, margin and places are what the core knows of the layout.
	rev         uint32
	content     driver.Size
	left, right driver.Points
	margin      driver.Points
	places      map[driver.NodeID]driver.Point
	// to is the row to scroll to at the end of the batch.
	to     *driver.TableReveal
	closed bool
}

// tableRow is a row and the section it is in.
type tableRow struct {
	*driver.TableRow
	section *driver.TableSection
}

// tableCell is what a cell shows.
type tableCell struct {
	t         *tableView
	row       tableRow
	displayed bool
	// hosted is the view of the row's in the cell, holder what it is in, and accessory the view at the cell's end.
	hosted    *view
	holder    objc.ID
	accessory accessoryLook
}

// accessoryLook is what a cell's accessory view was made of.
type accessoryLook struct {
	value       string
	valueColor  driver.Color
	digits      bool
	external    bool
	disclosure  bool
	check       bool
	checkColor  driver.Color
	control     driver.NodeID
	controlSize driver.Size
	room        float64
}

var (
	classTable, classTableCell, classTableSource objc.Class
	// tableCells are the cells of every table, until UIKit frees them.
	tableCells = map[objc.ID]*tableCell{}
	// tableSources are the data sources of the tables, which keep them no longer than themselves.
	tableSources = map[objc.ID]objc.ID{}
)

// registerTable registers the table's classes, once an app has native components.
func registerTable() {
	if classTable != 0 {
		return
	}
	// The scroll view's, but UIKit answers for the table's elements and focus itself.
	var methods []objc.MethodDef
	for _, m := range slices.Concat(scrollMethods(), behaviorMethods()) {
		if m.Cmd != sel("accessibilityElements") && m.Cmd != selCanBecomeFocused && m.Cmd != sel("didUpdateFocusInContext:withAnimationCoordinator:") {
			methods = append(methods, m)
		}
	}
	classTable = register("NsgoTableView", apple.Class("UITableView"), []*objc.Protocol{objc.GetProtocol("UITableViewDelegate")}, append(methods,
		objc.MethodDef{Cmd: sel("scrollViewDidScroll:"), Fn: scrolled},
		objc.MethodDef{Cmd: sel("dealloc"), Fn: func(self objc.ID, cmd objc.SEL) {
			source := tableSources[self]
			delete(tableSources, self)
			apple.Super(self, cmd)
			source.Send(selRelease)
		}},
		objc.MethodDef{Cmd: sel("layoutSubviews"), Fn: tableLayout},
		objc.MethodDef{Cmd: sel("didMoveToWindow"), Fn: tableMovedToWindow},
		objc.MethodDef{Cmd: sel("traitCollectionDidChange:"), Fn: tableTraitsChanged},
		objc.MethodDef{Cmd: sel("tableView:heightForRowAtIndexPath:"), Fn: tableRowHeight},
		objc.MethodDef{Cmd: sel("tableView:viewForHeaderInSection:"), Fn: tableHeader},
		objc.MethodDef{Cmd: sel("tableView:viewForFooterInSection:"), Fn: tableFooter},
		objc.MethodDef{Cmd: sel("tableView:willDisplayCell:forRowAtIndexPath:"), Fn: tableWillDisplay},
		objc.MethodDef{Cmd: sel("tableView:didEndDisplayingCell:forRowAtIndexPath:"), Fn: tableEndDisplay},
		objc.MethodDef{Cmd: sel("tableView:shouldHighlightRowAtIndexPath:"), Fn: tableHighlights},
		objc.MethodDef{Cmd: sel("tableView:didSelectRowAtIndexPath:"), Fn: tableSelected},
		objc.MethodDef{Cmd: sel("tableView:leadingSwipeActionsConfigurationForRowAtIndexPath:"), Fn: func(self objc.ID, _ objc.SEL, _, at objc.ID) objc.ID {
			return tableSwipe(self, at, true)
		}},
		objc.MethodDef{Cmd: sel("tableView:trailingSwipeActionsConfigurationForRowAtIndexPath:"), Fn: func(self objc.ID, _ objc.SEL, _, at objc.ID) objc.ID {
			return tableSwipe(self, at, false)
		}},
		objc.MethodDef{Cmd: sel("tableView:contextMenuConfigurationForRowAtIndexPath:point:"), Fn: tableContextMenu},
		objc.MethodDef{Cmd: sel("tableView:willDisplayContextMenuWithConfiguration:animator:"), Fn: tableMenuShows},
		objc.MethodDef{Cmd: sel("tableView:willEndContextMenuInteractionWithConfiguration:animator:"), Fn: tableMenuEnds},
	))
	classTableCell = register("NsgoTableCell", apple.Class("UITableViewCell"), nil, []objc.MethodDef{
		{Cmd: sel("dealloc"), Fn: func(self objc.ID, cmd objc.SEL) {
			delete(tableCells, self)
			apple.Super(self, cmd)
		}},
		{Cmd: sel("accessibilityTraits"), Fn: cellTraits},
		{Cmd: sel("accessibilityValue"), Fn: cellValue},
		{Cmd: sel("accessibilityActivate"), Fn: cellActivate},
		{Cmd: sel("accessibilityActivationPoint"), Fn: cellActivationPoint},
	})
	classTableSource = register("NsgoTableSource", apple.Class("UITableViewDiffableDataSource"), nil, []objc.MethodDef{
		// UIKit swipes only what it may edit.
		{Cmd: sel("tableView:canEditRowAtIndexPath:"), Fn: func(_ objc.ID, _ objc.SEL, table, at objc.ID) bool {
			t := tableOf(table)
			if t == nil {
				return false
			}
			r := t.rowAt(at)
			return r.TableRow != nil && len(r.Leading)+len(r.Trailing) > 0
		}},
	})
}

// newTable makes v's native view a table.
func newTable(v *view) {
	registerTable()
	v.native = objc.ID(classTable).Send(selAlloc).Send(sel("initWithFrame:style:"), apple.CGRect{}, tableStyleInsetGrouped)
	newScroll(v)
	t := &tableView{v: v, s: v.surface, rows: map[driver.NodeID]tableRow{},
		slots: map[driver.NodeID]int{}, ends: map[driver.NodeID]objc.ID{}, places: map[driver.NodeID]driver.Point{}, left: -1}
	v.table = t
	t.newKind()
	v.native.Send(sel("registerClass:forHeaderFooterViewReuseIdentifier:"), apple.Class("UITableViewHeaderFooterView"), apple.NSString("text"))
	provider := objcblock.New(func(_ objc.Block, _, at, item objc.ID) objc.ID { return t.cell(at, nodeOf(item)) })
	t.source = objc.ID(classTableSource).Send(selAlloc).Send(sel("initWithTableView:cellProvider:"), v.native, provider)
	provider.Release()
	tableSources[v.native] = t.source
	t.paint()
}

// newKind has the cells made from now on be apart from those UIKit keeps.
func (t *tableView) newKind() {
	t.rtl, t.kind = t.s.rtl, "row"+strconv.Itoa(t.slotCount)
	t.slotCount++
	t.v.native.Send(sel("registerClass:forCellReuseIdentifier:"), classTableCell, apple.NSString(t.kind))
	clear(t.slots)
	t.freeSlots = nil
}

// redirect makes the cells anew once the app turned to a language of the other direction, as UIKit leaves the accessories of those it made on the side they were on.
func (t *tableView) redirect() {
	if t.closed || t.rtl == t.s.rtl {
		return
	}
	t.newKind()
	t.v.native.Send(sel("reloadData"))
}

// tableOf is the table whose native view is self, or nil once it is gone.
func tableOf(self objc.ID) *tableView {
	if v := views[self]; v != nil && v.native == self {
		return v.table
	}
	return nil
}

func nodeOf(number objc.ID) driver.NodeID {
	if number == 0 {
		return 0
	}
	return driver.NodeID(objc.Send[uint32](number, sel("unsignedIntValue")))
}

// numbers are ids as an NSArray of NSNumbers.
func numbers[T any](items []T, id func(T) driver.NodeID) objc.ID {
	class, number := objc.ID(apple.Class("NSNumber")), sel("numberWithUnsignedInt:")
	out := objc.ID(apple.Class("NSMutableArray")).Send(sel("arrayWithCapacity:"), uint(len(items)))
	add := sel("addObject:")
	for _, it := range items {
		apple.Msg(out, add, apple.Msg(class, number, uintptr(id(it))))
	}
	return out
}

func rowID(r *driver.TableRow) driver.NodeID { return r.ID }

// rowAt is the row at an index path, empty when there is none.
func (t *tableView) rowAt(at objc.ID) tableRow {
	return t.rows[nodeOf(t.source.Send(sel("itemIdentifierForIndexPath:"), at))]
}

// pathOf is the index path of row id, 0 when it is not in the table.
func (t *tableView) pathOf(id driver.NodeID) objc.ID {
	return t.source.Send(sel("indexPathForItemIdentifier:"), objc.ID(apple.Class("NSNumber")).Send(sel("numberWithUnsignedInt:"), uint32(id)))
}

// paint gives a table without a background of its own the system's.
func (t *tableView) paint() {
	if t.v.viewStyle().Background == 0 {
		t.v.native.Send(sel("setBackgroundColor:"), objc.ID(apple.Class("UIColor")).Send(sel("systemGroupedBackgroundColor")))
	}
}

// configure takes the table's new content, which settle shows at the end of the batch.
func (t *tableView) configure(c *driver.NativeConfig) {
	if want, ok := c.Props["table"].(*driver.Table); ok {
		t.want = want
		t.s.touchTable(t)
	}
}

func (s *surface) touchTable(t *tableView) {
	if !slices.Contains(s.tables, t) {
		s.tables = append(s.tables, t)
	}
}

// settleTables shows what the batch changed of its tables, now that their views have their frames.
func (s *surface) settleTables() {
	tables := s.tables
	s.tables = nil
	for _, t := range tables {
		if !t.closed {
			t.settle()
		}
	}
}

// settle shows the table the last batch gave.
func (t *tableView) settle() {
	table := t.want
	t.want = nil
	moved := t.moved
	t.moved = false
	heights, structural := false, false
	if table != nil {
		was := t.shown
		structural = was == nil || !sameTable(was, table)
		t.index(table)
		if structural {
			t.estimate(table)
		}
		heights = t.refreshCells()
		if t.refreshTexts(was) {
			heights = true
		}
	} else if moved {
		t.refreshCells()
	}
	switch {
	case structural:
		t.apply(table)
	case heights:
		// UIKit asks for the heights again, without closing a swipe or ending an edit.
		apple.WithoutAnimation(func() {
			objc.ID(apple.Class("UIView")).Send(sel("performWithoutAnimation:"), t.remeasure())
		})
	}
	t.v.native.Send(sel("layoutIfNeeded"))
	if to := t.to; to != nil {
		t.to = nil
		t.reveal(*to)
	}
	t.report()
}

// remeasure is a block, autoreleased, that has UIKit ask for the heights of the table's rows again.
func (t *tableView) remeasure() objc.ID {
	native := t.v.native
	block := objcblock.New(func(objc.Block) {
		native.Send(sel("beginUpdates"))
		native.Send(sel("endUpdates"))
	})
	return objc.ID(block).Send(sel("autorelease"))
}

// sameTable reports whether b has a's sections and rows in their order, whatever they say.
func sameTable(a, b *driver.Table) bool {
	return slices.EqualFunc(a.Sections, b.Sections, func(a, b *driver.TableSection) bool {
		return a == b || a.ID == b.ID && slices.EqualFunc(a.Rows, b.Rows, func(a, b *driver.TableRow) bool { return a.ID == b.ID })
	})
}

// index has the table's callbacks answer from table.
func (t *tableView) index(table *driver.Table) {
	rows := make(map[driver.NodeID]tableRow, len(t.rows))
	contents := map[driver.NodeID]*driver.TableRow{}
	for _, sec := range table.Sections {
		for _, r := range sec.Rows {
			rows[r.ID] = tableRow{r, sec}
			if r.Content != 0 {
				contents[r.Content] = r
			}
		}
	}
	for id, slot := range t.slots {
		if rows[id].TableRow == nil {
			delete(t.slots, id)
			t.freeSlots = append(t.freeSlots, slot)
		}
	}
	t.shown, t.rows, t.contents = table, rows, contents
}

// estimate tells UIKit about how tall the rows it has not measured are, which places the scroll bar and the rows far away.
func (t *tableView) estimate(table *driver.Table) {
	total, tall := 0, 0
	for _, sec := range table.Sections {
		total += len(sec.Rows)
		for _, r := range sec.Rows {
			if r.Subtitle != "" {
				tall++
			}
		}
	}
	height := 52.0
	switch {
	case !hasGlass():
		// Before iOS 26 a detail fits in the height of a row without one.
		height = 44.5
	case tall*2 > total:
		height = 64
	}
	height = math.Round(t.scaled(height)*2) / 2
	if objc.Send[float64](t.v.native, sel("estimatedRowHeight")) != height {
		t.v.native.Send(sel("setEstimatedRowHeight:"), height)
	}
}

// scaled is points at the table's text size.
func (t *tableView) scaled(points float64) float64 {
	return objc.Send[float64](objc.ID(apple.Class("UIFontMetrics")).Send(sel("defaultMetrics")), sel("scaledValueForValue:compatibleWithTraitCollection:"), points, t.v.native.Send(sel("traitCollection")))
}

// apply gives UIKit the sections and rows of table by their IDs, animating what changes on screen.
func (t *tableView) apply(table *driver.Table) {
	snapshot := objc.ID(apple.Class("NSDiffableDataSourceSnapshot")).Send(selNew)
	defer snapshot.Send(selRelease)
	snapshot.Send(sel("appendSectionsWithIdentifiers:"), numbers(table.Sections, func(s *driver.TableSection) driver.NodeID { return s.ID }))
	number := objc.ID(apple.Class("NSNumber"))
	for _, sec := range table.Sections {
		if len(sec.Rows) > 0 {
			snapshot.Send(sel("appendItemsWithIdentifiers:intoSectionWithIdentifier:"), numbers(sec.Rows, rowID), number.Send(sel("numberWithUnsignedInt:"), uint32(sec.ID)))
		}
	}
	animated := t.placedOnce() && t.v.native.Send(sel("window")) != 0 && !t.s.motionReduced()
	t.source.Send(sel("applySnapshot:animatingDifferences:"), snapshot, animated)
	for id := range t.ends {
		if t.rows[id].TableRow == nil {
			t.end(id, true)
		}
	}
}

// frameOf is the frame of a view in the table in the table's content. UIKit may keep the cells in views of its own.
func (t *tableView) frameOf(view objc.ID) apple.CGRect {
	return objc.Send[apple.CGRect](t.v.native, sel("convertRect:fromView:"), objc.Send[apple.CGRect](view, selBounds), view)
}

// placedOnce reports whether the table has shown rows before.
func (t *tableView) placedOnce() bool { return t.left >= 0 }

// refreshCells configures the cells whose rows changed, and reports whether that may change their heights.
func (t *tableView) refreshCells() bool {
	resized := false
	sizes := objc.Send[bool](t.v.native, sel("respondsToSelector:"), sel("selfSizingInvalidation"))
	for cell, c := range tableCells {
		if c.t != t || c.row.TableRow == nil {
			continue
		}
		now := t.rows[c.row.ID]
		if now.TableRow == nil {
			continue
		}
		if !t.stale(cell, c, now) {
			continue
		}
		if !c.displayed {
			// Its row is configured again as it comes to show.
			c.row.TableRow = nil
			continue
		}
		was, accessory := c.row, c.accessory
		t.show(cell, now)
		// UIKit does not size a cell again for a view at its end that took another width, which leaves its texts less or more room.
		resized = resized || accessory.controlSize != c.accessory.controlSize || accessory.value != c.accessory.value || was.ContentSize.Height != now.ContentSize.Height || was.ContentInset != now.ContentInset ||
			// Before iOS 16 a cell does not size itself again.
			!sizes && (was.Title != now.Title || was.Subtitle != now.Subtitle || was.Value != now.Value || was.TitleLines != now.TitleLines || was.SubtitleLines != now.SubtitleLines)
	}
	return resized
}

// stale reports whether cell c no longer shows now, its row, with the view it holds.
func (t *tableView) stale(cell objc.ID, c *tableCell, now tableRow) bool {
	if c.row.TableRow != now.TableRow || c.row.section.Fill != now.section.Fill || c.row.section.Bare != now.section.Bare {
		return true
	}
	id, _ := now.Hosted()
	if id == 0 {
		return c.hosted != nil
	}
	v := t.s.viewOf(id)
	return v != c.hosted || v != nil && v.native.Send(selSuperview) != c.holder
}

// refreshTexts gives the headers and footers that show their new texts, and reports whether one changed. UIKit still counts the sections as in was.
func (t *tableView) refreshTexts(was *driver.Table) bool {
	if was == nil {
		return false
	}
	now := make(map[driver.NodeID]*driver.TableSection, len(t.shown.Sections))
	for _, sec := range t.shown.Sections {
		now[sec.ID] = sec
	}
	changed := false
	for i, old := range was.Sections {
		sec := now[old.ID]
		if sec == nil || old.Header == sec.Header && old.Footer == sec.Footer {
			continue
		}
		changed = true
		if h := t.v.native.Send(sel("headerViewForSection:"), i); h != 0 && sec.Header != "" {
			setTableText(h, sec.Header, false)
		}
		if f := t.v.native.Send(sel("footerViewForSection:"), i); f != 0 && sec.Footer != "" {
			setTableText(f, sec.Footer, true)
		}
	}
	return changed
}

// cell is the cell of row id at an index path, for the data source.
func (t *tableView) cell(at objc.ID, id driver.NodeID) objc.ID {
	r := t.rows[id]
	reuse := t.kind
	if r.TableRow != nil && r.Content != 0 {
		slot, ok := t.slots[id]
		if !ok {
			if n := len(t.freeSlots); n > 0 {
				slot, t.freeSlots = t.freeSlots[n-1], t.freeSlots[:n-1]
			} else {
				slot = t.slotCount
				t.slotCount++
				t.v.native.Send(sel("registerClass:forCellReuseIdentifier:"), classTableCell, apple.NSString("content"+strconv.Itoa(slot)))
			}
			t.slots[id] = slot
		}
		reuse = "content" + strconv.Itoa(slot)
	}
	cell := t.v.native.Send(sel("dequeueReusableCellWithIdentifier:forIndexPath:"), apple.NSString(reuse), at)
	if r.TableRow != nil {
		t.show(cell, r)
	}
	return cell
}

// show has cell show r.
func (t *tableView) show(cell objc.ID, r tableRow) {
	c := tableCells[cell]
	if c == nil {
		c = &tableCell{}
		tableCells[cell] = c
	}
	c.t, c.row = t, r
	id, size := r.Hosted()
	var hosted *view
	if id != 0 {
		hosted = t.s.viewOf(id)
	}
	if c.hosted != nil && c.hosted != hosted {
		// A cell used again gives back the view of the row it had, unless another cell has it.
		if t.s.viewOf(c.hosted.id) == c.hosted && c.hosted.native.Send(selSuperview) == c.holder {
			c.hosted.native.Send(selRemoveFromSuperview)
		}
		c.hosted, c.holder = nil, 0
	}
	apple.WithoutAnimation(func() {
		t.showBackground(cell, r)
		if r.Content != 0 {
			cell.Send(sel("setContentConfiguration:"), objc.ID(0))
			cell.Send(sel("setAccessoryView:"), objc.ID(0))
			cell.Send(sel("setAccessoryType:"), cellAccessoryNone)
			c.accessory = accessoryLook{}
			if hosted != nil {
				t.host(c, hosted, cell.Send(sel("contentView")))
			}
		} else {
			cell.Send(sel("setContentConfiguration:"), t.contentOf(r))
			t.showAccessory(cell, c, r, hosted, size)
		}
	})
	t.describe(cell, c, r)
}

// host shows view v, a row's, in holder.
func (t *tableView) host(c *tableCell, v *view, holder objc.ID) {
	c.hosted, c.holder = v, holder
	if v.native.Send(selSuperview) != holder {
		holder.Send(selAddSubview, v.native)
	}
	if v.framed {
		v.place(v.frame)
	}
}

// forgetRowView has no cell point to v once it is deleted. The cell of a row that goes shows on while UIKit animates it away and lays the table out, and one kept for another row holds what it showed last.
func forgetRowView(v *view) {
	for _, c := range tableCells {
		if c.hosted == v {
			c.hosted, c.holder = nil, 0
		}
	}
	for native := range tableSources {
		if t := tableOf(native); t != nil && t.s == v.surface {
			delete(t.places, v.id)
		}
	}
}

// localOrigin is where a view the table's rows hold is in its cell, whose frame in the table UIKit decides.
func (t *tableView) localOrigin(v *view) driver.Point {
	if r := t.contents[v.id]; r != nil {
		return driver.Point{X: r.ContentInset.Left, Y: r.ContentInset.Top}
	}
	return driver.Point{}
}

// showBackground gives cell its section's card: UIKit's, one of the section's Fill, or none.
func (t *tableView) showBackground(cell objc.ID, r tableRow) {
	switch {
	case r.section.Bare:
		cell.Send(sel("setBackgroundConfiguration:"), objc.ID(apple.Class("UIBackgroundConfiguration")).Send(sel("clearConfiguration")))
		cell.Send(sel("setAutomaticallyUpdatesBackgroundConfiguration:"), false)
	case r.section.Fill != 0:
		cell.Send(sel("setAutomaticallyUpdatesBackgroundConfiguration:"), false)
		cell.Send(sel("setBackgroundConfiguration:"), objc.ID(0))
		cell.Send(sel("setBackgroundColor:"), uiColor(r.section.Fill))
	default:
		cell.Send(sel("setBackgroundConfiguration:"), objc.ID(apple.Class("UIBackgroundConfiguration")).Send(sel("listGroupedCellConfiguration")))
		cell.Send(sel("setAutomaticallyUpdatesBackgroundConfiguration:"), true)
	}
	selection := cellSelectionNone
	if r.Pressable && !r.Disabled {
		selection = cellSelectionDefault
	}
	cell.Send(sel("setSelectionStyle:"), selection)
}

// contentOf is the UIListContentConfiguration of r.
func (t *tableView) contentOf(r tableRow) objc.ID {
	kind := "cellConfiguration"
	switch {
	case r.Subtitle != "":
		kind = "subtitleCellConfiguration"
	case r.Value != "":
		kind = "valueCellConfiguration"
	}
	config := objc.ID(apple.Class("UIListContentConfiguration")).Send(sel(kind))
	config.Send(sel("setText:"), nsOrNil(r.Title))
	text := config.Send(sel("textProperties"))
	switch {
	case r.Disabled:
		text.Send(sel("setColor:"), systemColor("tertiaryLabelColor"))
	case r.TitleColor != 0:
		text.Send(sel("setColor:"), uiColor(r.TitleColor))
	}
	if r.TitleWeight != 0 {
		text.Send(sel("setFont:"), t.bodyFont(fontWeight(r.TitleWeight), false))
	}
	if r.TitleLines > 0 {
		text.Send(sel("setNumberOfLines:"), r.TitleLines)
	}
	second, color := r.Subtitle, r.SubtitleColor
	if second == "" {
		second, color = r.Value, r.ValueColor
	}
	if second != "" {
		config.Send(sel("setSecondaryText:"), apple.NSString(second))
		properties := config.Send(sel("secondaryTextProperties"))
		if r.Disabled {
			properties.Send(sel("setColor:"), systemColor("tertiaryLabelColor"))
		} else if color != 0 {
			properties.Send(sel("setColor:"), uiColor(color))
		} else if r.Subtitle != "" {
			// Before iOS 26 UIKit's own is as dark as the title.
			properties.Send(sel("setColor:"), systemColor("secondaryLabelColor"))
		}
		if r.Subtitle != "" && r.SubtitleLines > 0 {
			properties.Send(sel("setNumberOfLines:"), r.SubtitleLines)
		}
		if r.Subtitle == "" && r.Digits {
			properties.Send(sel("setFont:"), t.bodyFont(0, true))
		}
	}
	if img, tile := t.image(r); img != 0 {
		config.Send(sel("setImage:"), img)
		properties := config.Send(sel("imageProperties"))
		if !tile {
			color := systemColor("tertiaryLabelColor")
			if !r.Disabled {
				color = uiColor(r.IconColor)
			}
			properties.Send(sel("setTintColor:"), color)
		} else {
			properties.Send(sel("setCornerRadius:"), 0.0)
			if r.Subtitle == "" {
				// A tile, taller than the text, leaves the row its height, as in Settings.
				const more = (tableTilePoints - 22) / 2
				in := objc.Send[edgeInsets](config, sel("directionalLayoutMargins"))
				in.Top, in.Bottom = max(in.Top-more, 0), max(in.Bottom-more, 0)
				config.Send(sel("setDirectionalLayoutMargins:"), in)
			}
		}
	}
	return config
}

// image is what leads r, and whether that is an icon on a tile, whose colors are in it.
func (t *tableView) image(r tableRow) (img objc.ID, tile bool) {
	points := float64(tableIconPoints)
	if r.TileColor != 0 {
		points = tableTileGlyph
	}
	if r.Symbol != "" {
		img = systemImage(r.Symbol)
	}
	if img == 0 {
		img = templateImage(t.s, r.Icon, points)
	}
	if img == 0 && !r.IconSlot {
		return 0, false
	}
	if r.TileColor == 0 {
		if img == 0 {
			img = drawnImage(math.Round(t.scaled(tableIconPoints)), func() {})
		}
		return img, false
	}
	return tileImage(img, r.Symbol != "", r.TileColor, r.IconColor, t.scaled(100)/100), true
}

func systemImage(name string) objc.ID {
	return objc.ID(apple.Class("UIImage")).Send(sel("systemImageNamed:"), apple.NSString(name))
}

func systemColor(name string) objc.ID { return objc.ID(apple.Class("UIColor")).Send(sel(name)) }

// checkColor is a checkmark's tint, nil when c is 0 for the one around it.
func checkColor(c driver.Color) objc.ID {
	if c == 0 {
		return 0
	}
	return uiColor(c)
}

// tileImage is glyph, when there is one, in ink on a rounded tile, as the icons in Settings, scaled as the text is.
func tileImage(glyph objc.ID, symbol bool, tile, ink driver.Color, scale float64) objc.ID {
	side := math.Round(tableTilePoints * scale)
	paint := func() {
		uiColor(tile).Send(sel("setFill"))
		objc.ID(apple.Class("UIBezierPath")).Send(sel("bezierPathWithRoundedRect:cornerRadius:"), apple.Rect(0, 0, side, side), side*0.235).Send(sel("fill"))
	}
	if glyph == 0 {
		return drawnImage(side, paint)
	}
	if symbol {
		const symbolMedium = 5
		config := objc.ID(apple.Class("UIImageSymbolConfiguration")).Send(sel("configurationWithPointSize:weight:"), 16.5*scale, symbolMedium)
		glyph = glyph.Send(sel("imageWithConfiguration:"), config)
	}
	glyph = glyph.Send(sel("imageWithTintColor:renderingMode:"), uiColor(ink), uiImageRenderingModeAlwaysOriginal)
	size := objc.Send[apple.CGSize](glyph, sel("size"))
	if most := tableTileGlyph * scale; !symbol || size.Width > most+4*scale || size.Height > most+4*scale {
		fit := most / max(size.Width, size.Height, 1)
		size.Width, size.Height = size.Width*fit, size.Height*fit
	}
	return drawnImage(side, func() {
		paint()
		glyph.Send(sel("drawInRect:"), apple.Rect((side-size.Width)/2, (side-size.Height)/2, size.Width, size.Height))
	})
}

// drawnImage is what draw paints in a square of side points, in its own colors.
func drawnImage(side float64, draw func()) objc.ID {
	renderer := objc.ID(apple.Class("UIGraphicsImageRenderer")).Send(selAlloc).Send(sel("initWithSize:"), apple.CGSize{Width: side, Height: side})
	block := objcblock.New(func(objc.Block, objc.ID) { draw() })
	img := renderer.Send(sel("imageWithActions:"), block)
	block.Release()
	renderer.Send(selRelease)
	return img.Send(sel("imageWithRenderingMode:"), uiImageRenderingModeAlwaysOriginal)
}

// UIFont's weights.
const (
	weightRegular  = 0
	weightMedium   = 0.23
	weightSemibold = 0.3
	weightBold     = 0.4
)

// fontWeight is w as UIFont has it.
func fontWeight(w driver.FontWeight) float64 {
	switch {
	case w >= 700:
		return weightBold
	case w >= 600:
		return weightSemibold
	case w >= 500:
		return weightMedium
	}
	return weightRegular
}

// bodyFont is the system's body font in weight, or with digits of one width, at the text size of the moment and following it.
func (t *tableView) bodyFont(weight float64, digits bool) objc.ID {
	method := "systemFontOfSize:weight:"
	if digits {
		method = "monospacedDigitSystemFontOfSize:weight:"
	}
	const body = 17
	font := objc.ID(apple.Class("UIFont")).Send(sel(method), float64(body), weight)
	return objc.ID(apple.Class("UIFontMetrics")).Send(sel("defaultMetrics")).Send(sel("scaledFontForFont:compatibleWithTraitCollection:"), font, t.v.native.Send(sel("traitCollection")))
}

// showAccessory puts what ends r in cell: UIKit's own accessory where it has one, or a view of the value of a row that has a subtitle as well, the row's control and its mark.
func (t *tableView) showAccessory(cell objc.ID, c *tableCell, r tableRow, control *view, size driver.Size) {
	look := accessoryLook{external: r.Mark == driver.TableMarkExternal}
	if r.Subtitle != "" && r.Value != "" {
		look.value, look.valueColor, look.digits = r.Value, r.ValueColor, r.Digits
		if r.Disabled {
			look.valueColor = 0
		}
	}
	if control != nil {
		look.control, look.controlSize = control.id, size
	}
	if look == (accessoryLook{}) {
		c.accessory = look
		kind := cellAccessoryNone
		switch r.Mark {
		case driver.TableMarkDisclosure:
			kind = cellAccessoryDisclosure
		case driver.TableMarkCheck:
			kind = cellAccessoryCheckmark
			cell.Send(sel("setTintColor:"), checkColor(r.CheckColor))
		}
		cell.Send(sel("setAccessoryView:"), objc.ID(0))
		cell.Send(sel("setAccessoryType:"), kind)
		return
	}
	look.disclosure, look.check = r.Mark == driver.TableMarkDisclosure, r.Mark == driver.TableMarkCheck
	look.checkColor = r.CheckColor
	look.room = objc.Send[apple.CGRect](t.v.native, selBounds).Size.Width
	if look == c.accessory && (control == nil || control.native.Send(selSuperview) == c.holder) {
		return
	}
	c.accessory = look
	view := objc.ID(apple.Class("UIView")).Send(selNew).Send(sel("autorelease"))
	var parts []objc.ID
	if look.value != "" {
		label := objc.ID(apple.Class("UILabel")).Send(selNew).Send(sel("autorelease"))
		label.Send(sel("setText:"), apple.NSString(look.value))
		label.Send(sel("setFont:"), t.bodyFont(0, look.digits))
		color := systemColor("secondaryLabelColor")
		if look.valueColor != 0 {
			color = uiColor(look.valueColor)
		}
		label.Send(sel("setTextColor:"), color)
		label.Send(sel("sizeToFit"))
		b := objc.Send[apple.CGRect](label, selBounds)
		b.Size.Width = min(math.Ceil(b.Size.Width), look.room*0.4)
		label.Send(sel("setBounds:"), b)
		parts = append(parts, label)
	}
	if control != nil {
		holder := objc.ID(apple.Class("UIView")).Send(selNew).Send(sel("autorelease"))
		holder.Send(sel("setBounds:"), apple.Rect(0, 0, float64(size.Width), float64(size.Height)))
		parts = append(parts, holder)
		t.host(c, control, holder)
	}
	if name, color := accessoryMark(look); name != "" {
		const scaleSmall = 1
		body := objc.ID(apple.Class("UIImageSymbolConfiguration")).Send(sel("configurationWithFont:scale:"), t.bodyFont(weightSemibold, false), scaleSmall)
		mark := objc.ID(apple.Class("UIImageView")).Send(selAlloc).Send(sel("initWithImage:"), systemImage(name).Send(sel("imageWithConfiguration:"), body)).Send(sel("autorelease"))
		if look.check {
			mark.Send(sel("setTintColor:"), checkColor(look.checkColor))
		} else {
			mark.Send(sel("setTintColor:"), systemColor(color))
		}
		mark.Send(sel("sizeToFit"))
		parts = append(parts, mark)
	}
	if t.s.rtl {
		slices.Reverse(parts)
	}
	width, height := 0.0, 0.0
	for _, p := range parts {
		b := objc.Send[apple.CGRect](p, selBounds).Size
		width, height = width+b.Width+tableAccessoryGap, max(height, b.Height)
	}
	width -= tableAccessoryGap
	x := 0.0
	for _, p := range parts {
		b := objc.Send[apple.CGRect](p, selBounds).Size
		p.Send(selSetFrame, apple.Rect(x, (height-b.Height)/2, b.Width, b.Height))
		view.Send(selAddSubview, p)
		x += b.Width + tableAccessoryGap
	}
	view.Send(selSetFrame, apple.Rect(0, 0, width, height))
	cell.Send(sel("setAccessoryType:"), cellAccessoryNone)
	cell.Send(sel("setAccessoryView:"), view)
}

// accessoryMark is the SF Symbol of look's mark and the name of its color, as UIKit's own accessories are.
func accessoryMark(look accessoryLook) (name, color string) {
	switch {
	case look.external:
		return "arrow.up.right", "tertiaryLabelColor"
	case look.disclosure:
		return "chevron.forward", "tertiaryLabelColor"
	case look.check:
		return "checkmark", "tintColor"
	}
	return "", ""
}

// describe tells assistive technology what cell is: one element with the row's texts, the button, radio or link it is, and its one control's value and action, or what the view it holds has inside.
func (t *tableView) describe(cell objc.ID, c *tableCell, r tableRow) {
	cell.Send(selSetAccessibilityIdentifier, nsOrNil(r.TestID))
	element := r.Content == 0 || r.Pressable
	cell.Send(selSetIsAccessibilityElement, element)
	label := r.Label
	if label == "" && element {
		texts := slices.DeleteFunc([]string{r.Title, r.Subtitle}, func(s string) bool { return s == "" })
		if len(texts) == 0 && c.hosted != nil {
			collectViewText(c.hosted, &texts)
		}
		label = strings.Join(texts, ", ")
	}
	cell.Send(sel("setAccessibilityLabel:"), nsOrNil(label))
}

// cellControl is the one accessible view in the control of the cell's row, which the cell speaks for, or 0.
func cellControl(self objc.ID) objc.ID {
	c := tableCells[self]
	if c == nil || c.hosted == nil || c.row.TableRow == nil || c.row.Control == 0 {
		return 0
	}
	return firstElement(c.hosted.native)
}

// firstElement is view or the first view in it that is an accessibility element, or 0.
func firstElement(view objc.ID) objc.ID {
	if objc.Send[bool](view, sel("isHidden")) || objc.Send[bool](view, sel("accessibilityElementsHidden")) {
		return 0
	}
	// UIKit makes its controls elements only once assistive technology runs.
	if objc.Send[bool](view, sel("isAccessibilityElement")) || objc.Send[bool](view, sel("isKindOfClass:"), apple.Class("UIControl")) {
		return view
	}
	for _, sub := range subviews(view) {
		if e := firstElement(sub); e != 0 {
			return e
		}
	}
	return 0
}

func cellTraits(self objc.ID, cmd objc.SEL) uint64 {
	c := tableCells[self]
	if c == nil || c.row.TableRow == nil {
		return apple.SendSuper[uint64](self, cmd)
	}
	var out uint64
	r := c.row
	if ctl := cellControl(self); ctl != 0 && !r.Pressable {
		out = objc.Send[uint64](ctl, cmd)
	}
	if r.Pressable {
		if r.Mark == driver.TableMarkExternal {
			out |= traits["Link"]
		} else {
			out |= traits["Button"]
		}
	}
	if r.Checked {
		out |= traits["Selected"]
	}
	if r.Disabled {
		out |= traits["NotEnabled"]
	}
	return out
}

func cellValue(self objc.ID, cmd objc.SEL) objc.ID {
	c := tableCells[self]
	if c == nil || c.row.TableRow == nil {
		return apple.SendSuper[objc.ID](self, cmd)
	}
	if ctl := cellControl(self); ctl != 0 {
		if value := ctl.Send(cmd); value != 0 {
			return value
		}
	}
	return nsOrNil(c.row.Value)
}

// cellActivate presses the row, or its control when the row itself has no press.
func cellActivate(self objc.ID, cmd objc.SEL) bool {
	c := tableCells[self]
	if c == nil || c.row.TableRow == nil || c.row.Disabled {
		return false
	}
	if !c.row.Pressable {
		ctl := cellControl(self)
		return ctl != 0 && objc.Send[bool](ctl, cmd)
	}
	c.t.press(c.row)
	return true
}

// cellActivationPoint is where, on the screen, VoiceOver touches the cell when it does not activate itself: its control, such as a UISwitch or a menu's button, which open to a touch alone.
func cellActivationPoint(self objc.ID, cmd objc.SEL) apple.CGPoint {
	if c := tableCells[self]; c != nil && c.row.TableRow != nil && !c.row.Pressable {
		if ctl := cellControl(self); ctl != 0 {
			r := objc.Send[apple.CGRect](ctl, selBounds)
			p := objc.Send[apple.CGPoint](ctl, sel("convertPoint:toView:"), apple.CGPoint{X: r.Size.Width / 2, Y: r.Size.Height / 2}, objc.ID(0))
			if w := ctl.Send(sel("window")); w != 0 {
				return objc.Send[apple.CGPoint](w, sel("convertPoint:toWindow:"), p, objc.ID(0))
			}
		}
	}
	return apple.SendSuper[apple.CGPoint](self, cmd)
}

func (t *tableView) press(r tableRow) {
	t.s.engine.Dispatch(driver.Event{Kind: driver.EventNative, ID: t.v.id, Text: "press", Data: r.ID})
}

func tableRowHeight(self objc.ID, _ objc.SEL, _, at objc.ID) webDouble {
	const automatic = -1
	t := tableOf(self)
	if t == nil {
		return webDouble{Value: automatic}
	}
	if r := t.rowAt(at); r.TableRow != nil && r.Content != 0 {
		return webDouble{Value: float64(r.ContentSize.Height + r.ContentInset.Top + r.ContentInset.Bottom)}
	}
	return webDouble{Value: automatic}
}

func (t *tableView) sectionAt(section int) *driver.TableSection {
	if t.shown == nil || section < 0 || section >= len(t.shown.Sections) {
		return nil
	}
	return t.shown.Sections[section]
}

func tableHeader(self objc.ID, _ objc.SEL, _ objc.ID, section int) objc.ID {
	return tableText(self, section, false)
}

func tableFooter(self objc.ID, _ objc.SEL, _ objc.ID, section int) objc.ID {
	return tableText(self, section, true)
}

// tableText is the header or footer view of a section, 0 without a text for it.
func tableText(self objc.ID, section int, footer bool) objc.ID {
	t := tableOf(self)
	if t == nil {
		return 0
	}
	sec := t.sectionAt(section)
	if sec == nil {
		return 0
	}
	text := sec.Header
	if footer {
		text = sec.Footer
	}
	if text == "" {
		return 0
	}
	view := self.Send(sel("dequeueReusableHeaderFooterViewWithIdentifier:"), apple.NSString("text"))
	setTableText(view, text, footer)
	return view
}

// setTableText shows text in a header or footer view as the system draws it in a grouped list.
func setTableText(view objc.ID, text string, footer bool) {
	class := objc.ID(apple.Class("UIListContentConfiguration"))
	// The newer ones follow the list around them, as iOS 26's look does.
	now, grouped := "headerConfiguration", "groupedHeaderConfiguration"
	if footer {
		now, grouped = "footerConfiguration", "groupedFooterConfiguration"
	}
	if !objc.Send[bool](class, sel("respondsToSelector:"), sel(now)) {
		now = grouped
	}
	config := class.Send(sel(now))
	config.Send(sel("setText:"), apple.NSString(text))
	view.Send(sel("setContentConfiguration:"), config)
}

func tableWillDisplay(self objc.ID, _ objc.SEL, _, cell, at objc.ID) {
	t, c := tableOf(self), tableCells[cell]
	if t == nil || c == nil {
		return
	}
	c.displayed = true
	if r := t.rowAt(at); r.TableRow != nil && (c.row.TableRow == nil || t.stale(cell, c, r)) {
		// UIKit made the cell ahead of the row showing, and the row changed since.
		t.show(cell, r)
	}
}

func tableEndDisplay(_ objc.ID, _ objc.SEL, _, cell, _ objc.ID) {
	if c := tableCells[cell]; c != nil {
		c.displayed = false
	}
}

func tableHighlights(self objc.ID, _ objc.SEL, _, at objc.ID) bool {
	t := tableOf(self)
	if t == nil {
		return false
	}
	r := t.rowAt(at)
	return r.TableRow != nil && r.Pressable && !r.Disabled
}

// tableSelected presses the row. One that opens a page stays selected until the page has gone, as in the system's apps, and the others at once no longer are.
func tableSelected(self objc.ID, _ objc.SEL, _, at objc.ID) {
	t := tableOf(self)
	if t == nil {
		return
	}
	r := t.rowAt(at)
	if r.TableRow == nil {
		return
	}
	t.s.touchesTaken()
	t.press(r)
	if r.Mark != driver.TableMarkDisclosure {
		self.Send(sel("deselectRowAtIndexPath:animated:"), at, true)
		return
	}
	time.AfterFunc(tableSettle, func() {
		apple.OnMain(func() {
			if !t.closed && t.v.native.Send(sel("window")) != 0 {
				t.deselect()
			}
		})
	})
}

func (t *tableView) deselect() {
	if at := t.v.native.Send(sel("indexPathForSelectedRow")); at != 0 {
		t.v.native.Send(sel("deselectRowAtIndexPath:animated:"), at, true)
	}
}

func tableMovedToWindow(self objc.ID, cmd objc.SEL) {
	apple.Super(self, cmd)
	if t := tableOf(self); t != nil && self.Send(sel("window")) != 0 {
		t.deselect()
	}
}

// tableTraitsChanged configures the cells again for a new text size, which their views at the end and tiles are made for.
func tableTraitsChanged(self objc.ID, cmd objc.SEL, was objc.ID) {
	apple.Super(self, cmd, was)
	t := tableOf(self)
	if t == nil || t.shown == nil || was == 0 {
		return
	}
	size := sel("preferredContentSizeCategory")
	if objc.Send[bool](self.Send(sel("traitCollection")).Send(size), sel("isEqual:"), was.Send(size)) {
		return
	}
	for cell, c := range tableCells {
		if c.t != t || c.row.TableRow == nil {
			continue
		}
		c.accessory = accessoryLook{}
		if c.displayed {
			t.show(cell, c.row)
		} else {
			c.row.TableRow = nil
		}
	}
	t.estimate(t.shown)
}

// tableLayout tells the core where the views in the rows are, once UIKit has laid the cells out.
func tableLayout(self objc.ID, cmd objc.SEL) {
	apple.Super(self, cmd)
	if t := tableOf(self); t != nil && t.shown != nil && len(t.s.tables) == 0 {
		t.report()
	}
}

// report tells the core of the layout where it changed.
func (t *tableView) report() {
	native := t.v.native
	bounds := objc.Send[apple.CGRect](native, selBounds)
	if t.shown == nil || bounds.Size.Width <= 0 {
		return
	}
	round := func(f float64) driver.Points { return driver.Points(math.Round(f*1000) / 1000) }
	size := objc.Send[apple.CGSize](native, sel("contentSize"))
	next := driver.TableLayout{Rev: t.shown.Rev, Content: driver.Size{Width: round(size.Width), Height: round(size.Height)}, Left: t.left, Right: t.right, Margin: t.margin}
	measured := false
	for cell, c := range tableCells {
		if c.t != t || !c.displayed || c.row.TableRow == nil {
			continue
		}
		if !measured {
			f := t.frameOf(cell)
			if f.Size.Width > 0 {
				measured = true
				next.Left, next.Right = round(f.Origin.X), round(bounds.Size.Width-f.Origin.X-f.Size.Width)
				next.Margin = round(objc.Send[edgeInsets](cell.Send(sel("contentView")), sel("directionalLayoutMargins")).Left)
			}
		}
		if c.hosted == nil {
			continue
		}
		r := t.frameOf(c.hosted.native)
		at := driver.Point{X: round(r.Origin.X), Y: round(r.Origin.Y)}
		if was, ok := t.places[c.hosted.id]; !ok || was != at {
			t.places[c.hosted.id] = at
			next.Places = append(next.Places, driver.TablePlace{View: c.hosted.id, At: at})
		}
	}
	if next.Rev == t.rev && len(next.Places) == 0 && next.Content == t.content && next.Left == t.left && next.Right == t.right && next.Margin == t.margin {
		return
	}
	t.rev, t.content, t.left, t.right, t.margin = next.Rev, next.Content, next.Left, next.Right, next.Margin
	t.v.sc.content = next.Content
	t.s.engine.Dispatch(driver.Event{Kind: driver.EventNative, ID: t.v.id, Text: "layout", Data: &next})
}

// tableSwipe is the actions a swipe from one side of a row reveals, or 0.
func tableSwipe(self, at objc.ID, leading bool) objc.ID {
	t := tableOf(self)
	if t == nil {
		return 0
	}
	r := t.rowAt(at)
	if r.TableRow == nil {
		return 0
	}
	actions := r.Trailing
	if leading {
		actions = r.Leading
	}
	out := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	full := false
	for i := range actions {
		a := &actions[i]
		if a.Disabled || a.ID == 0 {
			continue
		}
		if objc.Send[uint](out, sel("count")) == 0 {
			full = a.Destructive
		}
		out.Send(sel("addObject:"), t.swipeAction(r.ID, a))
	}
	// A side without actions has an empty configuration: nil would have UIKit offer its own Delete.
	config := objc.ID(apple.Class("UISwipeActionsConfiguration")).Send(sel("configurationWithActions:"), out)
	config.Send(sel("setPerformsFirstActionWithFullSwipe:"), full)
	return config
}

func (t *tableView) swipeAction(row driver.NodeID, a *driver.TableAction) objc.ID {
	style := actionStyleNormal
	if a.Destructive {
		style = actionStyleDestructive
	}
	id := a.ID
	handler := objcblock.New(func(_ objc.Block, _, _, done objc.ID) {
		if t.closed {
			apple.CallBlock(done, 0)
			return
		}
		t.s.engine.Dispatch(driver.Event{Kind: driver.EventMenu, Count: id})
		if style != actionStyleDestructive {
			apple.CallBlock(done, 1)
			return
		}
		// The row waits for the app to remove it, and closes when it asks first or keeps it.
		t.end(row, false)
		t.ends[row] = done.Send(sel("copy"))
		time.AfterFunc(tableSettle, func() { apple.OnMain(func() { t.end(row, false) }) })
	})
	action := objc.ID(apple.Class("UIContextualAction")).Send(sel("contextualActionWithStyle:title:handler:"), style, apple.NSString(a.Label), handler)
	handler.Release()
	if img := t.s.menuImage(&a.MenuEntry); img != 0 {
		action.Send(sel("setImage:"), img)
	}
	if a.Tint != 0 {
		action.Send(sel("setBackgroundColor:"), uiColor(a.Tint))
	}
	return action
}

// end tells UIKit that the destructive action of row id is over, and whether the row is gone.
func (t *tableView) end(id driver.NodeID, removed bool) {
	done := t.ends[id]
	if done == 0 {
		return
	}
	delete(t.ends, id)
	arg := uintptr(0)
	if removed {
		arg = 1
	}
	apple.CallBlock(done, arg)
	done.Send(selRelease)
}

func tableContextMenu(self objc.ID, _ objc.SEL, _, at objc.ID, _ apple.CGPoint) objc.ID {
	t := tableOf(self)
	if t == nil || t.s.closed {
		return 0
	}
	r := t.rowAt(at)
	if r.TableRow == nil || r.Disabled || len(r.Menu) == 0 {
		return 0
	}
	s, entries, v := t.s, r.Menu, t.v
	provider := objcblock.New(func(_ objc.Block, _ objc.ID) objc.ID {
		if s.closed {
			return 0
		}
		return s.menuOf(entries)
	})
	config := objc.ID(apple.Class("UIContextMenuConfiguration")).Send(sel("configurationWithIdentifier:previewProvider:actionProvider:"), objc.ID(0), objc.ID(0), provider)
	provider.Release()
	keepMenuOrder(config)
	for old, st := range contextMenuConfigs {
		if st.view == v && (s.shownContextMenu == nil || s.shownContextMenu.config != old) {
			delete(contextMenuConfigs, old)
		}
	}
	contextMenuConfigs[config] = contextMenuConfigState{view: v, entries: entries}
	return config
}

func tableMenuShows(self objc.ID, _ objc.SEL, _, config, animator objc.ID) {
	contextMenuWillDisplay(0, 0, self.Send(sel("contextMenuInteraction")), config, animator)
}

func tableMenuEnds(self objc.ID, _ objc.SEL, _, config, animator objc.ID) {
	contextMenuWillEnd(0, 0, self.Send(sel("contextMenuInteraction")), config, animator)
}

// command is a driver.ItemNativeCommand.
func (t *tableView) command(name string, data any) {
	to, ok := data.(driver.TableReveal)
	if name != "reveal" || !ok {
		return
	}
	// The rows of this batch come first.
	t.to = &to
	t.s.touchTable(t)
}

func (t *tableView) reveal(to driver.TableReveal) {
	at := t.pathOf(to.Row)
	if at == 0 {
		return
	}
	position := scrollPositionTop
	switch to.Align {
	case "center":
		position = scrollPositionMiddle
	case "end":
		position = scrollPositionBottom
	case "nearest":
		position = scrollPositionNone
	}
	scroll := func(animated bool) {
		t.v.native.Send(sel("scrollToRowAtIndexPath:atScrollPosition:animated:"), at, position, animated)
	}
	if to.Animated && !t.s.motionReduced() {
		scroll(true)
		return
	}
	// The rows on the way were not measured, so the first scroll comes about there and the second to the row.
	for range 2 {
		scroll(false)
		t.v.native.Send(sel("layoutIfNeeded"))
	}
}

// land keeps a jump to an offset, or to the content's end, there and returns it: UIKit measures the rows that come to show, and moves the content by what they differ from what it took them for.
func (t *tableView) land(to apple.CGPoint, end bool) apple.CGPoint {
	native := t.v.native
	for range 8 {
		native.Send(sel("layoutIfNeeded"))
		if end {
			_, last := scrollLimits(native)
			to.Y = last.Y
		}
		// UIKit keeps whole pixels.
		if math.Abs(objc.Send[apple.CGPoint](native, selContentOffset).Y-to.Y) < 1 {
			break
		}
		native.Send(sel("setContentOffset:animated:"), to, false)
	}
	return to
}

// close ends the table for the core. The native view may still show, leaving with its screen, so its cells and its data source stay with it.
func (t *tableView) close() {
	t.closed = true
	for id := range t.ends {
		t.end(id, false)
	}
	for cfg, st := range contextMenuConfigs {
		if st.view == t.v {
			delete(contextMenuConfigs, cfg)
		}
	}
	if shown := t.s.shownContextMenu; shown != nil && shown.interaction == t.v.native.Send(sel("contextMenuInteraction")) {
		t.s.shownContextMenu = nil
	}
}
