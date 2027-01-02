package miniprogram

import (
	"testing"
	"unicode"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

// joined measures as approx, joiners and accents taking no room.
type joined struct{ approx }

func (j *joined) Width(font, text string) float64 {
	n := 0
	for _, r := range text {
		if unicode.In(r, unicode.Mn, unicode.Cf) {
			n++
		}
	}
	return j.approx.Width(font, text) - float64(n)*j.approx.Width(font, "0")
}

func TestLineBreaks(t *testing.T) {
	linebreaktest.Check(t, NewTextEngine(&joined{}), driver.Font{Size: 14})
}

func TestLineBreaksFillColumns(t *testing.T) {
	linebreaktest.CheckColumns(t, NewTextEngine(&joined{}), driver.Font{Size: 14})
}
