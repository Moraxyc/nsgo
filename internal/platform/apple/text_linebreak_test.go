//go:build darwin

package apple

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

func TestLineBreaks(t *testing.T) {
	linebreaktest.Check(t, TextEngine{}, driver.Font{Size: 14, Weight: 400})
}

// TestLineBreaksKeepWords checks that the lines a text sets itself are where a frame puts them.
func TestLineBreaksKeepWords(t *testing.T) {
	linebreaktest.CheckWords(t, TextEngine{}, driver.Font{Size: 14, Weight: 400})
}

func TestLineBreaksFillColumns(t *testing.T) {
	linebreaktest.CheckColumns(t, TextEngine{}, driver.Font{Size: 14, Weight: 400})
}
