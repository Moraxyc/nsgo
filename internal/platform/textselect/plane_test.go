package textselect

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// scaled draws a view laid out at origin z times larger from there.
func scaled(origin driver.Point, z driver.Points) *Plane {
	return &Plane{
		Origin: origin,
		Into: func(p driver.Point) driver.Point {
			return driver.Point{X: (p.X - origin.X) / z, Y: (p.Y - origin.Y) / z}
		},
		Out: func(p driver.Point) driver.Point { return driver.Point{X: p.X*z + origin.X, Y: p.Y*z + origin.Y} },
	}
}

// line is a text of monospace at x, y.
func line(id driver.NodeID, content string, x, y driver.Points, pl *Plane) Text {
	return Text{ID: id, Content: content, Layout: monospace(len(content)), Plane: pl,
		Box: driver.Bounds{Origin: driver.Point{X: x, Y: y}, Size: driver.Size{Width: driver.Points(len(content) * 10), Height: 20}}}
}

// TestSelectionTakesTheTextDrawnThere presses and drags where texts are drawn three times their size, beside one that is not.
func TestSelectionTakesTheTextDrawnThere(t *testing.T) {
	pl := scaled(driver.Point{X: 100, Y: 40}, 3)
	s := &Selection{Area: 1, Texts: []Text{line(2, "plain", 0, 0, nil), line(3, "alpha beta", 100, 40, pl), line(4, "gamma", 100, 60, pl)}}
	// "beta" is drawn from 100+60*3 on, over nothing the layout has there.
	s.Press(driver.Point{X: 300, Y: 70}, 2, false, false)
	if got := s.Model.Text(s); got != "beta" {
		t.Errorf("a double click selected %q, want beta", got)
	}
	s.Release()
	s.Press(driver.Point{X: 101, Y: 70}, 1, false, false)
	s.Drag(driver.Point{X: 190, Y: 130})
	if got := s.Model.Text(s); got != "alpha beta\ngam" {
		t.Errorf("a drag over the second line selected %q", got)
	}
	s.Drag(driver.Point{X: 0, Y: 5})
	if got := s.Model.Text(s); got != "plain" {
		t.Errorf("a drag back to the plain text selected %q", got)
	}
	if b, ok := s.CaretBounds(driver.TextPosition{Text: 1, Offset: 6}); !ok || b != (driver.Bounds{Origin: driver.Point{X: 280, Y: 40}, Size: driver.Size{Height: 60}}) {
		t.Errorf("caret drawn at %v, %v", b, ok)
	}
	if !s.SelectWordAt(driver.Point{X: 150, Y: 130}) || s.Model.Text(s) != "gamma" {
		t.Errorf("a long press selected %q, want gamma", s.Model.Text(s))
	}
	s.MoveHandle(driver.HandleStart, driver.Point{X: 280, Y: 70})
	if got := s.Model.Text(s); got != "beta\ngamma" {
		t.Errorf("the start handle moved to %q", got)
	}
}

// TestPressSlopIsInTheWindow holds the slop to the distance the pointer moves, however large the pressed text is drawn.
func TestPressSlopIsInTheWindow(t *testing.T) {
	s := &Selection{Area: 1, Texts: []Text{line(2, "link here", 0, 0, scaled(driver.Point{}, 4))}}
	s.Press(driver.Point{X: 4, Y: 10}, 1, false, true)
	if selects, _ := s.Drag(driver.Point{X: 13, Y: 10}); selects {
		t.Error("9 points selected")
	}
	if selects, ends := s.Drag(driver.Point{X: 44, Y: 10}); !selects || !ends || s.Model.Text(s) != "l" {
		t.Errorf("40 points: %v, %v, %q", selects, ends, s.Model.Text(s))
	}
}

// TestTextsThatShowNowhereTakeNoPoint leaves out a text turned edge-on, which has no point under the pointer.
func TestTextsThatShowNowhereTakeNoPoint(t *testing.T) {
	inf := driver.Point{X: driver.Points(math.Inf(1)), Y: driver.Points(math.Inf(1))}
	away := &Plane{Into: func(driver.Point) driver.Point { return inf }, Out: func(driver.Point) driver.Point { return inf }}
	s := &Selection{Area: 1, Texts: []Text{line(2, "alpha beta", 0, 0, nil), line(3, "hidden", 0, 20, away)}}
	s.Press(driver.Point{X: 80, Y: 10}, 2, false, false)
	if got := s.Model.Text(s); got != "beta" {
		t.Errorf("selected %q, want beta", got)
	}
	if _, ok := s.CaretBounds(driver.TextPosition{Text: 1}); ok {
		t.Error("a caret that shows nowhere has bounds")
	}
}

func BenchmarkLayoutPointMultiPlane(b *testing.B) {
	pl := scaled(driver.Point{X: 100, Y: 40}, 2)
	texts := make([]Text, 50)
	for i := range texts {
		var p *Plane
		if i%2 == 1 {
			p = pl
		}
		texts[i] = line(driver.NodeID(i+1), "alpha beta gamma", 10, driver.Points(i*22), p)
	}
	s := &Selection{Area: 1, Texts: texts}
	pt := driver.Point{X: 180, Y: 420}
	b.ReportAllocs()
	for b.Loop() {
		_ = s.at(pt)
	}
}

func BenchmarkSelectionRanges(b *testing.B) {
	texts := make([]Text, 50)
	for i := range texts {
		texts[i] = line(driver.NodeID(i+1), "alpha beta gamma delta", 10, driver.Points(i*22), nil)
	}
	s := &Selection{Area: 1, Texts: texts}
	s.Model.Set(s, driver.TextPosition{Text: 0, Offset: 0}, driver.TextPosition{Text: 49, Offset: 10})
	b.ReportAllocs()
	for b.Loop() {
		_ = s.Ranges()
	}
}
