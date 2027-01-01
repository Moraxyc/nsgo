package driver

// TableComponent is core.SystemList's: a scroll view (ItemCreate of KindScroll with this name as its Value) whose content the platform lays out as a list of its own, a UITableView on iOS. ItemNative gives it the "table" prop, a *Table, whose sections and rows are immutable: one that did not change is the pointer sent before. It emits "press" with the NodeID of the row pressed and "layout" with a *TableLayout; the items of a row's menu and its swipe actions report as EventMenu. ItemNativeCommand "reveal" takes a TableReveal.
const TableComponent = "nsgo/table"

// Table is what a TableComponent shows.
type Table struct {
	Sections []*TableSection
	// Rev is another with each Table a component gets. TableLayout says which it is of.
	Rev uint32
}

// TableSection is a section of a Table.
type TableSection struct {
	// ID is unique among the table's sections and stays the section's as it changes.
	ID             NodeID
	Header, Footer string
	TestID         string
	// Bare has its rows stand on the page's background rather than on a card.
	Bare bool
	// Fill is the card's color, the system's when 0.
	Fill Color
	Rows []*TableRow
}

// TableMark is what ends a TableRow.
type TableMark uint8

const (
	TableMarkNone TableMark = iota
	// TableMarkDisclosure is a chevron.
	TableMarkDisclosure
	// TableMarkExternal is an arrow up and out.
	TableMarkExternal
	TableMarkCheck
)

// TableRow is a row of a TableSection: a cell of the platform's own, or the view Content names.
type TableRow struct {
	// ID is unique among the table's rows and stays the row's as it changes. It names no view.
	ID NodeID
	// Content, when set, is the view the row shows alone, ContentSize its size and ContentInset the room around it.
	Content      NodeID
	ContentSize  Size
	ContentInset Edges

	Title, Subtitle, Value string
	// TitleColor, SubtitleColor and ValueColor are the system's when 0.
	TitleColor, SubtitleColor, ValueColor Color
	// TitleWeight is the system's when 0. TitleLines and SubtitleLines limit the lines of the title and the subtitle when set, and Digits gives the value's digits one width.
	TitleWeight               FontWeight
	TitleLines, SubtitleLines int
	Digits                    bool

	// Symbol names the SF Symbol that leads the row, Icon the picture where the system does not know it. IconColor is the accent when 0, and TileColor, when set, the rounded tile it is on.
	Symbol               string
	Icon                 MenuIcon
	IconColor, TileColor Color
	// IconSlot keeps the icon's room while Symbol and Icon are empty.
	IconSlot bool

	Mark TableMark
	// CheckColor is a TableMarkCheck's, the system's when 0.
	CheckColor Color
	// Control is the view at the row's end, of ControlSize.
	Control     NodeID
	ControlSize Size

	Pressable, Disabled, Checked bool
	Role                         Role
	Label, TestID                string

	// Menu is the row's context menu, and Leading and Trailing the actions a swipe from either side reveals, the first nearest the edge.
	Menu              []MenuEntry
	Leading, Trailing []TableAction
}

// TableAction is a swipe action of a TableRow, whose ID EventMenu reports.
type TableAction struct {
	MenuEntry
	// Tint fills it, gray when 0, or red when it is Destructive.
	Tint   Color
	TestID string
}

// Hosted returns the view the row holds, its Content or its Control, and the view's size, or 0.
func (r *TableRow) Hosted() (NodeID, Size) {
	if r.Content != 0 {
		return r.Content, r.ContentSize
	}
	return r.Control, r.ControlSize
}

// TableLayout is where a TableComponent has put its content: the content's size, the room its cards leave at the sides, negative until a row showed, the margin its cells leave beside their texts, and the places in its content of the views its rows hold, those that changed since the last one. A component sends one after each Table, and whenever its layout changes.
type TableLayout struct {
	Rev         uint32
	Content     Size
	Left, Right Points
	Margin      Points
	Places      []TablePlace
}

// TablePlace is where a view a row holds is in the table's content.
type TablePlace struct {
	View NodeID
	At   Point
}

// TableReveal scrolls the table until Row shows, where Align says: "start", "center", "end" or "nearest".
type TableReveal struct {
	Row      NodeID
	Align    string
	Animated bool
}
