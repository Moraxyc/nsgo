package widget

import (
	"fmt"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// encodeSVG encodes a symbol's SVG for the runtime that draws it, and is nil but on Android.
var encodeSVG func(*core.SVG) ([]byte, error)

// symbolGlyphs are the names Android shows as a character without an SVG, those of WidgetSymbol.java.
var symbolGlyphs = []string{
	"number", "plus", "minus", "checkmark", "xmark", "star", "star.fill", "heart", "heart.fill", "circle", "circle.fill",
	"square", "square.fill", "chevron.left", "chevron.right", "arrow.left", "arrow.right", "arrow.up", "arrow.down",
}

// warnedSymbols are the symbols a warning named, once each.
var warnedSymbols sync.Map

func warnSymbol(name, format string) {
	if _, warned := warnedSymbols.LoadOrStore(name, true); !warned {
		logging.Warnf(format, name)
	}
}

// drawing returns the file of the symbol's SVG, or "" without one, warning of a symbol that then shows nothing.
func (e *encoder) drawing(v Symbol) (string, error) {
	if v.SVG == nil {
		if !slices.Contains(symbolGlyphs, v.Name) {
			warnSymbol(v.Name, "widget: Android has no artwork for the symbol %q and draws nothing; set Symbol.SVG")
		}
		return "", nil
	}
	if name, ok := e.drawings[v.SVG]; ok {
		return name, nil
	}
	if v.SVG.HasText() {
		warnSymbol(v.Name, "widget: Android does not draw the text in the SVG of the symbol %q; convert it to paths")
	}
	data, err := encodeSVG(v.SVG)
	if err != nil {
		return "", fmt.Errorf("symbol %q: %w", v.Name, err)
	}
	var name string
	if len(data) > 0 {
		if name, err = e.image(data, ""); err != nil {
			return "", err
		}
	}
	if e.drawings == nil {
		e.drawings = map[*core.SVG]string{}
	}
	e.drawings[v.SVG] = name
	return name, nil
}
