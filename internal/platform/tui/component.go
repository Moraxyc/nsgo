package tui

import (
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// component is a mounted KindNative view's component instance.
type component struct {
	comp     driver.NativeComponent // nil for an unknown name
	renderer driver.TerminalRenderer
	closed   bool
}

var (
	unknownComponents sync.Map
	badViewComponents sync.Map
)

// isReservedComponent reports whether name is under NSGo's reserved "nsgo/"
// namespace, which apps cannot register into.
func isReservedComponent(name string) bool {
	return strings.HasPrefix(name, "nsgo/")
}

// setComponents copies app-registered component factories onto t, rejecting
// names under "nsgo/".
func (t *tree) setComponents(components driver.NativeComponents) {
	if len(components) == 0 {
		t.components = nil
		return
	}
	filtered := make(driver.NativeComponents, len(components))
	for name, factory := range components {
		if isReservedComponent(name) {
			logging.Warnf("nsgo: native component %q is not registered: names under \"nsgo/\" are reserved", name)
			continue
		}
		if factory != nil {
			filtered[name] = factory
		}
	}
	t.components = filtered
}

// configureNative makes v's component on its first ItemNative, binds animated
// props when requested, and applies changed props in sorted name order.
func (t *tree) configureNative(v *view, c *driver.NativeConfig) {
	if c == nil {
		return
	}
	if c.Bind {
		t.animator.BindNative(v.id, c.Bindings)
	}
	if v.native == nil {
		t.makeComponent(v, c.Component)
	}
	if v.native == nil || v.native.comp == nil {
		return
	}
	if len(c.Props) > 0 {
		names := make([]string, 0, len(c.Props))
		for name := range c.Props {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			v.native.comp.SetProp(name, c.Props[name])
		}
	}
	if t.focus == v && t.nativeFocus != v {
		t.focusNative(v, driver.NativeFocusProgrammatic)
	}
}

func (t *tree) makeComponent(v *view, name string) {
	nc := &component{}
	v.native = nc
	factory := t.components[name]
	if factory == nil {
		if _, warned := unknownComponents.LoadOrStore(name, true); !warned {
			logging.Warnf("nsgo: no native component %q is registered; its views stay empty", name)
		}
		return
	}
	dispatch := func(fn func()) {
		if t.post != nil {
			t.post(fn)
		} else {
			fn()
		}
	}
	alive := func() bool { return !nc.closed && t.views[v.id] == v && v.native == nc }
	ctx := driver.NewNativeContext(func(event string, data any) {
		dispatch(func() {
			if alive() {
				t.emit(driver.Event{Kind: driver.EventNative, ID: v.id, Text: event, Data: data})
			}
		})
	}, func(s driver.Size) {
		dispatch(func() {
			if alive() {
				t.emit(driver.Event{Kind: driver.EventNativeSize, ID: v.id, Size: s})
			}
		})
	})
	driver.SetNativeFocusBeside(ctx, func(back bool) {
		dispatch(func() {
			if alive() {
				t.focusBeside(v, back)
			}
		})
	})
	nc.comp = factory(ctx)
	if nc.comp == nil {
		return
	}
	viewObj := nc.comp.View()
	if r, ok := viewObj.(driver.TerminalRenderer); ok && r != nil {
		nc.renderer = r
	} else if r, ok := nc.comp.(driver.TerminalRenderer); ok {
		nc.renderer = r
	} else if viewObj != nil {
		if _, warned := badViewComponents.LoadOrStore(name, true); !warned {
			logging.Warnf("nsgo: native component %q: View returned %T, want core.TerminalRenderer", name, viewObj)
		}
	}
}

func (t *tree) commandNative(v *view, name string, args any) {
	if v.native != nil && v.native.comp != nil {
		v.native.comp.Command(name, args)
	}
}

func (t *tree) closeNative(v *view) {
	if v.native == nil {
		return
	}
	t.nativeGone(v)
	nc := v.native
	nc.closed = true
	v.native = nil
	if nc.comp != nil {
		nc.comp.Close()
	}
}

// drawNative renders v's registered TerminalRenderer into its clipped cell area.
func drawNative(g *grid, v *view, matrix driver.Matrix3D, clips []clip) {
	cols := int(math.Floor(float64(v.frame.Size.Width / cellWidth)))
	rows := int(math.Floor(float64(v.frame.Size.Height / cellHeight)))
	if cols <= 0 || rows <= 0 {
		return
	}
	box := driver.Bounds{Size: v.frame.Size}
	putCell := func(x, y int, c driver.TerminalCell) {
		if x < 0 || y < 0 || x >= cols || y >= rows {
			return
		}
		text := " "
		if c.Text != "" {
			it := graphemes.FromString(c.Text)
			if it.Next() {
				val := it.Value()
				if strings.ContainsFunc(val, isControlRune) {
					text = " "
				} else {
					text = val
				}
			}
		}
		w := max(cellWidthOf(text), 1)
		if x+w > cols {
			return
		}
		sx, sy := matrix.Apply((float64(x)+0.5)*float64(cellWidth), (float64(y)+0.5)*float64(cellHeight))
		cx, cy := int(math.Floor(sx/float64(cellWidth))), int(math.Floor(sy/float64(cellHeight)))
		if cx < 0 || cx+w > g.width || cy < 0 || cy >= g.height {
			return
		}
		for k := range w {
			p := driver.Point{X: (driver.Points(cx+k) + 0.5) * cellWidth, Y: (driver.Points(cy) + 0.5) * cellHeight}
			q, ok := matrix.Unproject(p)
			if !ok || !box.Contains(q) || !inside(clips, p) {
				return
			}
		}
		ts := driver.TextStyle{Color: c.Foreground}
		if c.Bold {
			ts.Font.Weight = driver.FontWeightBold
		}
		ts.Font.Italic = c.Italic
		if c.Underline {
			ts.Decoration |= driver.TextDecorationUnderline
		}
		if c.Strike {
			ts.Decoration |= driver.TextDecorationLineThrough
		}
		g.put(cx, cy, text, w, ts)
		for k := range w {
			if dst := g.at(cx+k, cy); dst != nil {
				dst.reverse, dst.dim = c.Reverse, c.Dim
				if c.Background&255 != 0 {
					dst.bg = c.Background.Over(dst.bg)
				}
			}
		}
	}
	writeText := func(x, y int, text string, style driver.TerminalCell) int {
		if y < 0 || y >= rows {
			return x
		}
		it := graphemes.FromString(safeLine(text))
		for it.Next() {
			gr := it.Value()
			w := max(cellWidthOf(gr), 1)
			if x+w > cols {
				break
			}
			if x >= 0 {
				cell := style
				cell.Text = gr
				putCell(x, y, cell)
			}
			x += w
		}
		return x
	}
	v.native.renderer.Render(driver.NewTerminalGrid(cols, rows, putCell, writeText))
}
