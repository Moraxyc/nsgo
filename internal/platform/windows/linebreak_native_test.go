//go:build windows

package windows

import (
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

func TestLineBreaks(t *testing.T) {
	linebreaktest.Check(t, new(window), driver.Font{Size: 14, Weight: 400})
}

func TestLineBreaksKeepWords(t *testing.T) {
	// The space a cut line hangs keeps its own box, where DirectWrite by itself gives it the ellipsis's.
	linebreaktest.CheckWords(t, new(window), driver.Font{Size: 14, Weight: 400}, "tabs cut")
}

func TestLineBreaksFillColumns(t *testing.T) {
	linebreaktest.CheckColumns(t, new(window), driver.Font{Size: 14, Weight: 400})
}

// TestLineBreaksAfterTabsMeasureAgain measures one text at several widths: the objects that end its lines for one must not stay for the next.
func TestLineBreaksAfterTabsMeasureAgain(t *testing.T) {
	text := driver.AttributedText{Text: "a\tb cc\t\tdd ee \tff gg\thh", Style: driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: 0x000000ff, LineBreak: driver.LineBreakSpaces}}
	w := new(window)
	again := w.prepareAlone(&text)
	defer again.Release()
	for _, width := range []driver.Points{72, 200, 40, driver.Auto, 72, 90} {
		fresh := w.prepareAlone(&text)
		if got, want := again.Measure(width), fresh.Measure(width); got != want {
			t.Errorf("in %v points: measured %v, a new text %v", width, got, want)
		}
		fresh.Release()
	}
}

// TestLineBreaksKeepTheTabTheyHang holds the tab a line ends with to where DirectWrite puts it in a line it breaks there by itself.
func TestLineBreaksKeepTheTabTheyHang(t *testing.T) {
	var want hitTestMetrics
	for i, b := range []driver.LineBreak{0, driver.LineBreakSpaces} {
		p := new(window).prepareAlone(&driver.AttributedText{Text: "aaa bbb\tcccc dd", Style: driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: 0x000000ff, LineBreak: b}})
		l := p.Layout(driver.Size{Width: 72, Height: p.Measure(72).Height}).(*textLayout)
		var x, y float32
		var m hitTestMetrics
		l.layout.call(layoutHitTestTextPosition, 7, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)), uintptr(unsafe.Pointer(&m)))
		m.left, m.width = l.unforce(m)
		if i == 0 {
			want = m
		} else if m.left != want.left || m.width != want.width || m.width == 0 {
			t.Errorf("the tab is %v wide at %v, by itself %v at %v", m.width, m.left, want.width, want.left)
		}
		if got := l.TextLines(); len(got) != 2 || got[0].End != 8 {
			t.Errorf("line break %d: lines %+v", b, got)
		}
		l.Release()
		p.Release()
	}
}
