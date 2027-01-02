//go:build ios && nsgotest

package ios

import (
	"math"
	"slices"
	"strings"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TableCell is what UIKit shows of a row of a core.SystemList.
type TableCell struct {
	// Cell tells the UITableViewCells apart, and Row the rows.
	Cell             uintptr
	Row              uint32
	Title, Secondary string
	Image            bool
	Accessory        int
	AccessoryView    bool
	// Tint is the color of UIKit's own checkmark.
	Tint          driver.Color
	X, Y          float64
	Width, Height float64
	FontSize      float64
	// Hosted says a view of the core's shows in it.
	Hosted, Dark bool
	// TitleX is where the title starts, and TitleRight says it is on the right.
	TitleX     float64
	TitleRight bool
	// TextCut says the title or the text below it shows less than all of its lines.
	TextCut bool

	ID, Label, Value                   string
	Element, Button, Selected, Enabled bool
	Actions                            []string
	// TouchX is how far into the cell VoiceOver touches it.
	TouchX float64
}

// Table is what UIKit shows of a core.SystemList.
type Table struct {
	InsetGrouped     bool
	Cells            []TableCell
	Headers, Footers []string
	// InsetTop and InsetBottom are what cover the content's ends.
	OffsetY, InsetTop, InsetBottom, ContentHeight, Height float64
	Refreshing                                            bool
	SelectedRows                                          int
	// Made counts the cells UIKit made and keeps, those that do not show included.
	Made int
}

// TableForTest describes the system list testID names; ok is false without one.
func TableForTest(testID string) (out Table, ok bool) {
	onMainSync(func() {
		t := tableForTest(testID)
		if t == nil {
			return
		}
		n := t.v.native
		ok = true
		out.InsetGrouped = objc.Send[bool](n, sel("isKindOfClass:"), apple.Class("UITableView")) && objc.Send[int](n, sel("style")) == tableStyleInsetGrouped
		in := objc.Send[edgeInsets](n, sel("adjustedContentInset"))
		out.OffsetY, out.InsetTop, out.InsetBottom = objc.Send[apple.CGPoint](n, sel("contentOffset")).Y, in.Top, in.Bottom
		out.ContentHeight, out.Height = objc.Send[apple.CGSize](n, sel("contentSize")).Height, objc.Send[apple.CGRect](n, selBounds).Size.Height
		if r := n.Send(sel("refreshControl")); r != 0 {
			out.Refreshing = objc.Send[bool](r, sel("isRefreshing"))
		}
		out.SelectedRows = int(objc.Send[uint](n.Send(sel("indexPathsForSelectedRows")), sel("count")))
		for cell, c := range tableCells {
			if c.t != t {
				continue
			}
			out.Made++
			if c.displayed && c.row.TableRow != nil {
				out.Cells = append(out.Cells, cellForTest(t, cell, c))
			}
		}
		slices.SortFunc(out.Cells, func(a, b TableCell) int { return int(math.Copysign(1, a.Y-b.Y)) })
		if t.shown == nil {
			return
		}
		for i := range t.shown.Sections {
			for _, side := range []struct {
				get string
				out *[]string
			}{{"headerViewForSection:", &out.Headers}, {"footerViewForSection:", &out.Footers}} {
				if v := n.Send(sel(side.get), i); v != 0 {
					*side.out = append(*side.out, apple.GoString(v.Send(sel("contentConfiguration")).Send(sel("text"))))
				}
			}
		}
	})
	return
}

// LayTableOutForTest has UIKit lay out the system list testID names, as it does while it animates, and counts the cells that hold a view the core has deleted.
func LayTableOutForTest(testID string) (deleted int) {
	onMainSync(func() {
		t := tableForTest(testID)
		if t == nil {
			return
		}
		for _, c := range tableCells {
			if c.t == t && c.hosted != nil && t.s.viewOf(c.hosted.id) != c.hosted {
				deleted++
			}
		}
		if deleted > 0 {
			return
		}
		t.v.native.Send(sel("setNeedsLayout"))
		t.v.native.Send(sel("layoutIfNeeded"))
	})
	return
}

// LiveTablesForTest counts the tables and cells UIKit has not freed.
func LiveTablesForTest() (tables, cells int) {
	onMainSync(func() { tables, cells = len(tableSources), len(tableCells) })
	return
}

// PullTableForTest refreshes the system list testID names as its refresh control does once a finger pulled it far enough.
func PullTableForTest(testID string) {
	onMainSync(func() {
		const valueChanged = 1 << 12
		if t := tableForTest(testID); t != nil {
			r := t.v.native.Send(sel("refreshControl"))
			r.Send(sel("beginRefreshing"))
			r.Send(sel("sendActionsForControlEvents:"), valueChanged)
		}
	})
}

func tableForTest(testID string) *tableView {
	for _, v := range runner.views {
		if v != nil && v.table != nil && v.viewProps().TestID == testID {
			return v.table
		}
	}
	return nil
}

func cellForTest(t *tableView, cell objc.ID, c *tableCell) TableCell {
	f := t.frameOf(cell)
	const styleDark = 2
	out := TableCell{Cell: uintptr(cell), Row: uint32(c.row.ID), X: f.Origin.X, Y: f.Origin.Y, Width: f.Size.Width, Height: f.Size.Height,
		Accessory: objc.Send[int](cell, sel("accessoryType")), AccessoryView: cell.Send(sel("accessoryView")) != 0,
		Label: apple.GoString(cell.Send(sel("accessibilityLabel"))), Value: apple.GoString(cell.Send(sel("accessibilityValue"))), ID: apple.GoString(cell.Send(sel("accessibilityIdentifier"))),
		Element: objc.Send[bool](cell, sel("isAccessibilityElement")), Hosted: c.hosted != nil && c.hosted.native.Send(sel("window")) != 0 && objc.Send[bool](c.hosted.native, sel("isDescendantOfView:"), cell),
		Dark: objc.Send[int](cell.Send(sel("traitCollection")), sel("userInterfaceStyle")) == styleDark}
	if out.Accessory == cellAccessoryCheckmark {
		var r, g, b, a float64
		cell.Send(sel("tintColor")).Send(sel("getRed:green:blue:alpha:"), &r, &g, &b, &a)
		out.Tint = driver.RGB(uint32(math.Round(r*255))<<16 | uint32(math.Round(g*255))<<8 | uint32(math.Round(b*255)))
	}
	out.TouchX = objc.Send[apple.CGPoint](cell, sel("accessibilityActivationPoint")).X - f.Origin.X
	bits := objc.Send[uint64](cell, sel("accessibilityTraits"))
	out.Button, out.Selected, out.Enabled = bits&traits["Button"] != 0, bits&traits["Selected"] != 0, bits&traits["NotEnabled"] == 0
	apple.ForEach(rowActions(cell), func(a objc.ID) { out.Actions = append(out.Actions, apple.GoString(a.Send(sel("name")))) })
	if config := cell.Send(sel("contentConfiguration")); config != 0 {
		out.Title, out.Secondary = apple.GoString(config.Send(sel("text"))), apple.GoString(config.Send(sel("secondaryText")))
		out.Image = config.Send(sel("image")) != 0
		if label := labelForTest(cell, out.Title); label != 0 {
			r := objc.Send[apple.CGRect](label, sel("convertRect:toView:"), objc.Send[apple.CGRect](label, selBounds), cell)
			out.FontSize = objc.Send[float64](label.Send(sel("font")), sel("pointSize"))
			out.TitleX = r.Origin.X
			out.TitleRight = r.Origin.X+r.Size.Width/2 > f.Size.Width/2
		}
		for _, text := range []string{out.Title, out.Secondary} {
			if text == "" {
				continue
			}
			label := labelForTest(cell, text)
			if label == 0 {
				out.TextCut = true
				continue
			}
			size := objc.Send[apple.CGRect](label, selBounds).Size
			out.TextCut = out.TextCut || objc.Send[apple.CGSize](label, sel("sizeThatFits:"), apple.CGSize{Width: size.Width, Height: 10000}).Height > size.Height+1
		}
	}
	return out
}

// labelForTest is the UILabel in view that shows text, or 0.
func labelForTest(view objc.ID, text string) objc.ID {
	if objc.Send[bool](view, sel("isKindOfClass:"), apple.Class("UILabel")) && strings.TrimSpace(apple.GoString(view.Send(sel("text")))) == text {
		return view
	}
	for _, sub := range subviews(view) {
		if l := labelForTest(sub, text); l != 0 {
			return l
		}
	}
	return 0
}

// ActivateTableRowForTest has VoiceOver's double tap on a row whose identifier is id, or its custom action when it names one, and reports whether UIKit took it.
func ActivateTableRowForTest(testID, id, action string) (done bool) {
	onMainSync(func() {
		t := tableForTest(testID)
		for cell, c := range tableCells {
			if c.t != t || !c.displayed || c.row.TableRow == nil || c.row.TestID != id {
				continue
			}
			if action == "" {
				done = objc.Send[bool](cell, sel("accessibilityActivate"))
				return
			}
			done = runRowAction(cell, action)
			return
		}
	})
	return
}

// SpinnerForTest reports whether the system spinner testID names is a UIActivityIndicatorView that spins, and its size.
func SpinnerForTest(testID string) (spins bool, width, height float64) {
	onMainSync(func() {
		for _, v := range runner.views {
			if v == nil || v.viewProps().TestID != testID {
				continue
			}
			ctl, is := v.component.(uiControl)
			if !is {
				continue
			}
			n := ctl.control()
			f := objc.Send[apple.CGRect](n, sel("frame")).Size
			spins = objc.Send[bool](n, sel("isKindOfClass:"), apple.Class("UIActivityIndicatorView")) && objc.Send[bool](n, sel("isAnimating"))
			width, height = f.Width, f.Height
			return
		}
	})
	return
}

// SetAccessibilityOnForTest has UIKit answer assistive technology as it does while one runs.
func SetAccessibilityOnForTest(on bool) {
	onMainSync(func() {
		lib, err := purego.Dlopen("/usr/lib/libAccessibility.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		for _, name := range []string{"_AXSSetAutomationEnabled", "_AXSApplicationAccessibilitySetEnabled"} {
			var set func(bool)
			purego.RegisterLibFunc(&set, lib, name)
			set(on)
		}
	})
}

// OpenRowMenuForTest opens the menu of the row whose cell shows title as a long press does on a device, where no injected touch reaches UIKit's gesture.
func OpenRowMenuForTest(testID, title string) (opened bool) {
	onMainSync(func() {
		t := tableForTest(testID)
		if t == nil {
			return
		}
		for cell, c := range tableCells {
			if c.t != t || !c.displayed || c.row.TableRow == nil || c.row.Title != title {
				continue
			}
			w := cell.Send(sel("window"))
			b := objc.Send[apple.CGRect](cell, selBounds)
			at := objc.Send[apple.CGPoint](cell, sel("convertPoint:toView:"), apple.CGPoint{X: b.Size.Width / 2, Y: b.Size.Height / 2}, w)
			opened = openContextMenuAt(w.Send(sel("hitTest:withEvent:"), at, objc.ID(0)), w, at)
			return
		}
	})
	return opened
}

// DismissRowMenuForTest closes the menu OpenRowMenuForTest opened.
func DismissRowMenuForTest(testID string) {
	onMainSync(func() {
		if t := tableForTest(testID); t != nil {
			t.v.native.Send(sel("contextMenuInteraction")).Send(sel("dismissMenu"))
		}
	})
}
