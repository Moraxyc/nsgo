package harmonyos

import (
	"encoding/json"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// menuEntrySpec is an item as PopupMenu.ets reads it. One without an ID draws disabled, and Sections are a submenu's items.
type menuEntrySpec struct {
	Label     string            `json:"l"`
	ID        uint32            `json:"i,omitempty"`
	Disabled  bool              `json:"d,omitempty"`
	Checkable bool              `json:"c,omitempty"`
	Checked   bool              `json:"k,omitempty"`
	Sections  [][]menuEntrySpec `json:"s,omitempty"`
}

// popupMenuSpec is an ItemPopupMenu as PopupMenu.ets reads it: the frame it opens from in the page's points, a point when it has no size.
type popupMenuSpec struct {
	ID       uint32            `json:"id"`
	X        float64           `json:"x"`
	Y        float64           `json:"y"`
	Width    float64           `json:"w"`
	Height   float64           `json:"h"`
	RTL      bool              `json:"rtl,omitempty"`
	Sections [][]menuEntrySpec `json:"s"`
}

// marshalPopupMenu encodes it's menu for the ArkTS host, and is empty when the menu has no items to show.
func marshalPopupMenu(it *driver.MountItem, rtl bool) string {
	sections := menuSpecSections(it.Menu())
	if len(sections) == 0 {
		return ""
	}
	frame := it.Frame
	if frame.Size.Height <= 0 {
		frame = driver.Bounds{Origin: it.Point}
	}
	data, err := json.Marshal(popupMenuSpec{ID: it.Count, RTL: rtl, Sections: sections,
		X: float64(frame.Origin.X), Y: float64(frame.Origin.Y), Width: float64(frame.Size.Width), Height: float64(frame.Size.Height)})
	if err != nil {
		return ""
	}
	return string(data)
}

// menuSpecSections splits entries at their separators, which ArkUI draws between groups, leaving out empty sections.
func menuSpecSections(entries []driver.MenuEntry) [][]menuEntrySpec {
	var out [][]menuEntrySpec
	var section []menuEntrySpec
	for i := range entries {
		e := &entries[i]
		if e.Separator {
			if len(section) > 0 {
				out, section = append(out, section), nil
			}
			continue
		}
		section = append(section, menuEntrySpec{Label: e.Label, ID: e.ID, Disabled: e.Disabled,
			Checkable: e.Checkable, Checked: e.Checked, Sections: menuSpecSections(e.Items)})
	}
	if len(section) > 0 {
		out = append(out, section)
	}
	return out
}
