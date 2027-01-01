package textselect

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Plane is where a view drawn elsewhere than its layout puts it shows its texts: transformed, zoomed by the scroll view around it, or moving to its place. A selection is driven in the points the layout gives the window, where rows and reading order hold however the texts are drawn, so a point of the window goes through the plane of the text drawn there first.
type Plane struct {
	// Origin is where the layout puts the view's top left in the window.
	Origin driver.Point
	// Into maps a point of the window into the view as it is drawn, to infinity where it shows no point of it, and Out maps back.
	Into, Out func(driver.Point) driver.Point
}

// layout maps a point of the window to where the layout has what pl draws there. A nil plane draws what the layout does.
func (pl *Plane) layout(p driver.Point) driver.Point {
	if pl == nil {
		return p
	}
	p = pl.Into(p)
	return driver.Point{X: p.X + pl.Origin.X, Y: p.Y + pl.Origin.Y}
}

// drawn is layout's inverse.
func (pl *Plane) drawn(p driver.Point) driver.Point {
	if pl == nil {
		return p
	}
	return pl.Out(driver.Point{X: p.X - pl.Origin.X, Y: p.Y - pl.Origin.Y})
}

// at maps the window's point p to the layout through the text drawn nearest to it.
func (s *Selection) at(p driver.Point) driver.Point {
	return LayoutPoint(p, len(s.Texts), func(i int) (*Plane, driver.Bounds) { return s.Texts[i].Plane, s.Texts[i].Box })
}

// LayoutPoint maps the window's point p to the layout through whichever of n texts is drawn nearest to it, the frontmost where several are. text returns the plane text i is drawn in and its content box in the layout.
func LayoutPoint(p driver.Point, n int, text func(i int) (*Plane, driver.Bounds)) driver.Point {
	if n == 0 {
		return p
	}
	// Texts all drawn in one plane need no search.
	first, _ := text(0)
	one := true
	for i := 1; i < n && one; i++ {
		pl, _ := text(i)
		one = pl == first
	}
	if one {
		if q := first.layout(p); finite(q) {
			return q
		}
		return p
	}
	out, best2 := p, math.Inf(1)
	for i := range n {
		pl, box := text(i)
		q := pl.layout(p)
		if !finite(q) {
			continue
		}
		if box.Contains(q) {
			out, best2 = q, 0
			continue
		}
		near := pl.drawn(driver.Point{
			X: min(max(q.X, box.Origin.X), box.Origin.X+box.Size.Width),
			Y: min(max(q.Y, box.Origin.Y), box.Origin.Y+box.Size.Height),
		})
		dx, dy := float64(p.X-near.X), float64(p.Y-near.Y)
		d2 := dx*dx + dy*dy
		if d2 <= best2 {
			out, best2 = q, d2
		}
	}
	return out
}

// Follow extends the selection to p, a point of the window, by the press's granularity.
func (s *Selection) Follow(p driver.Point) bool { return s.Model.Drag(s, s.at(p)) }

// SelectWordAt selects the word drawn at p, a point of the window.
func (s *Selection) SelectWordAt(p driver.Point) bool { return s.Model.SelectWordAt(s, s.at(p)) }

// MoveHandle moves the selection's end h to p, a point of the window.
func (s *Selection) MoveHandle(h driver.SelectionHandle, p driver.Point) bool {
	return s.Model.MoveHandle(s, h, s.at(p))
}

// CaretBounds returns the box of the window a caret at pos is drawn in.
func (s *Selection) CaretBounds(pos driver.TextPosition) (driver.Bounds, bool) {
	if pos.Text < 0 || pos.Text >= len(s.Texts) || s.Texts[pos.Text].Layout == nil {
		return driver.Bounds{}, false
	}
	t := s.Texts[pos.Text]
	c, ok := t.Layout.CaretRect(driver.Caret{Offset: pos.Offset})
	if !ok {
		return driver.Bounds{}, false
	}
	c.Origin.X += t.Box.Origin.X
	c.Origin.Y += t.Box.Origin.Y
	if t.Plane == nil {
		return c, true
	}
	return mapBounds(c, t.Plane.drawn)
}

// mapBounds returns the box around b's corners as to maps them, and false when one shows nowhere.
func mapBounds(b driver.Bounds, to func(driver.Point) driver.Point) (driver.Bounds, bool) {
	x0, y0, x1, y1 := b.Origin.X, b.Origin.Y, b.Origin.X+b.Size.Width, b.Origin.Y+b.Size.Height
	return driver.PointBounds([4]driver.Point{to(driver.Point{X: x0, Y: y0}), to(driver.Point{X: x1, Y: y0}), to(driver.Point{X: x1, Y: y1}), to(driver.Point{X: x0, Y: y1})})
}

func finite(p driver.Point) bool {
	x, y := float64(p.X), float64(p.Y)
	return x-x == 0 && y-y == 0
}
