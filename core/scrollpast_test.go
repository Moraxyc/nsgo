package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The platform stops a scroll past either end there, so the rows to have made are those at the end, whether or not it has said so yet.
func TestScrollPastTheEndsKeepsTheContentThere(t *testing.T) {
	h := culledRows(t, 1000)
	h.commit()
	h.paced()
	scroll := h.find("scroll")
	for _, c := range []struct {
		what     string
		to, at   Points
		row, far string
	}{
		{"past the end", 100000, 29700, "row 999", "row 0"},
		{"past the end again", 100000, 29700, "row 999", "row 0"},
		{"past the start", -100000, 0, "row 0", "row 999"},
		{"past the start again", -100000, 0, "row 0", "row 999"},
	} {
		h.tree.scrollTo(scroll, Point{Y: c.to}, false)
		h.commit()
		h.paced()
		if !h.find(c.row).created || h.find(c.far).created {
			t.Errorf("a scroll %s: %s made %v, %s made %v; want only the first", c.what, c.row, h.find(c.row).created, c.far, h.find(c.far).created)
		}
		h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scroll.id, Point: Point{Y: c.at}, Count: scroll.scroll.Issued()})
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemCreate || it.Kind == driver.ItemDelete {
				t.Errorf("a scroll %s: the platform's answer made or released views", c.what)
				break
			}
		}
	}
}
