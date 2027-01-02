package tui

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

func TestLineBreaks(t *testing.T) {
	// A word joiner takes a cell, as does an attachment.
	linebreaktest.Check(t, textEngine{}, driver.Font{}, "word joiner", "attachment", "padding before a span", "padding after a span")
}

func TestLineBreaksFillColumns(t *testing.T) {
	linebreaktest.CheckColumns(t, textEngine{}, driver.Font{Size: 14})
}
