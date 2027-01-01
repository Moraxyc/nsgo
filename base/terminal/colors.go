package terminal

import (
	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// Colors are the colors a View draws its terminal with: its theme's with what
// programs changed, for an app that draws content of the terminal's own, such
// as the rows of Terminal.CommandRows. View.MinimumContrast may move the text's
// away from them, cell by cell.
type Colors struct {
	Foreground, Background core.Color
	// Cursor is the color the cursor is drawn in, so the foreground where
	// neither the theme nor a program sets one.
	Cursor core.Color
	// Palette holds the 256 colors a CellColor.Index is of: the 16 a Theme
	// has, then xterm's color cube and grays, which only programs change.
	Palette [256]core.Color
}

// Colors returns the colors of the mounted view as it last drew them: those of
// its theme and what programs set over them (OSC 4, 10, 11 and 12), on the
// alternate screen as well. It is a signal, so what reads it is drawn again as
// the theme or a program changes one; it is the zero Colors before the first
// drawing and without a terminal. What reads it follows only if the view was
// mounted by then, so put it after the View in the tree.
func (r *Ref) Colors() Colors {
	if r.v == nil {
		return Colors{}
	}
	r.v.gone.Get()
	return r.v.colors.Get()
}

// colorsOf resolves a frame's colors.
func colorsOf(c *vt.Colors) Colors {
	out := Colors{Foreground: color(c.Foreground), Background: color(c.Background), Cursor: color(c.Foreground)}
	if c.HasCursor {
		out.Cursor = color(c.Cursor)
	}
	for i, p := range c.Palette {
		out.Palette[i] = color(p)
	}
	return out
}
