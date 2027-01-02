package terminal

import (
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// cursorBlink runs on the platform's animation graph. Only the cursor's
// alpha is bound: the screen stays cached and the engine does no frame work.
func (v *view) cursorBlink() {
	v.cursorAlpha = core.NewAnimatedValue(v.cx, 1)
	v.cursor = core.NewSignal(v.cx, vt.Cursor{})
	v.cx.Effect(func() {
		cur := v.cursor.Get()
		v.cursorAlpha.Set(1)
		if !cur.Visible || !cur.InView || !cur.Blinking || !v.focused.Get() || v.composing.Get() != "" || v.cx.Env().ReduceMotion() {
			return
		}
		if v.p.SmoothBlink {
			// Fades out and back in, on every frame of the platform's animation graph.
			animation := core.ValueKeyframes(v.cursorAlpha, core.KeyframeTiming{Duration: time.Second, Iterations: core.Forever, Easing: core.BezierEasing(core.EaseInOut)}, core.StopAt(0, 1), core.StopAt(0.5, 0), core.StopAt(1, 1))
			run := v.cx.StartAnimation(animation, nil)
			v.cx.Cleanup(run.Stop)
			return
		}
		animation := core.ValueKeyframes(v.cursorAlpha, core.KeyframeTiming{Duration: time.Second, Iterations: core.Forever, Easing: core.StepsEasing(1, core.JumpEnd)}, core.StopAt(0, 1), core.StopAt(0.5, 0), core.StopAt(1, 1))
		run := v.cx.StartAnimation(core.AtFrameRate(animation, 2), nil)
		v.cx.Cleanup(run.Stop)
	})
}

// CursorPaint is the cursor a View would draw, given to View.CursorPainter
// to draw in its place. Positions are in the view's points with its first row
// at the top: what is drawn at them scrolls with the rows.
type CursorPaint struct {
	// Cell is the cursor's cell: both cells of a wide character.
	Cell core.Bounds
	// CellWidth is the width of one cell of the grid.
	CellWidth float32
	// Style is the cursor's shape; Hollow that it is drawn as an outline,
	// as programs may ask for.
	Style  CursorStyle
	Hollow bool
	// Focused reports that the view has the keyboard focus; Blinking that
	// the cursor blinks; Composing that an input method composes at it.
	Focused, Blinking, Composing bool
	// Color is the cursor's color, TextColor that of the text it covers.
	Color, TextColor core.Color
	// Text is the character under the cursor, empty for a blank cell.
	Text string

	view  *view
	fonts [2][2]core.Font
	run   *cursorCell
	base  float32
}

// DrawText draws the character under the cursor in TextColor with its cell's
// top left at x, y, as the view draws it over a block cursor. It draws box
// drawing and block characters as the grid does.
func (c CursorPaint) DrawText(d *core.Drawing, x, y float32) {
	if c.view == nil || c.run == nil || len(c.run.text) == 0 || c.run.text[0] == ' ' {
		return
	}
	v := c.view
	if len(c.run.text) == 1 && drawGraphics(d, c.run.text[0], x, y, v.cellW, v.cellH, v.ratio, c.TextColor) {
		return
	}
	d.SetFillColor(c.TextColor).FillText(string(c.run.text), x, y+c.base, fontFrom(c.fonts, c.run.bold, c.run.italic))
}

// Blink binds the drawing's alpha to the cursor's blink, so what d draws
// next blinks as the view's own cursor does without drawing again. It does
// nothing for a cursor that does not blink.
func (c CursorPaint) Blink(d *core.Drawing) {
	if c.view == nil || !c.Focused || !c.Blinking || c.Composing {
		return
	}
	d.SetAlpha(1).Bind(core.ArgA, c.view.cursorAlpha)
}

// paintCursor gives the cursor to the View's CursorPainter, which returns
// how soon to draw again.
func (v *view) paintCursor(d *core.Drawing, paint func(*core.Drawing, CursorPaint) time.Duration, cur vt.Cursor, run *cursorCell,
	x, y, w, base float32, color, text core.Color, fonts [2][2]core.Font, focused bool, composing string) time.Duration {
	style := CursorBlock
	switch cur.Style {
	case vt.CursorBar:
		style = CursorBar
	case vt.CursorUnderline:
		style = CursorUnderline
	}
	c := CursorPaint{
		Cell:      core.Bounds{Origin: core.Point{X: core.Points(x), Y: core.Points(y)}, Size: core.Size{Width: core.Points(w), Height: core.Points(v.cellH)}},
		CellWidth: v.cellW,
		Style:     style,
		Hollow:    cur.Style == vt.CursorBlockHollow,
		Focused:   focused,
		Blinking:  cur.Blinking,
		Composing: composing != "",
		Color:     color,
		TextColor: text,
		view:      v,
		fonts:     fonts,
		run:       run,
		base:      base,
	}
	if len(run.text) > 0 && run.text[0] != ' ' {
		c.Text = string(run.text)
	}
	d.Save()
	next := paint(d, c)
	d.Restore()
	return next
}

// paintCursorAndComposition draws the cursor and/or IME composition into d and
// returns any animation interval requested by View.CursorPainter.
func (v *view) paintCursorAndComposition(
	d *core.Drawing,
	cur vt.Cursor,
	cursorRun *cursorCell,
	colors vt.Colors,
	th *Theme,
	m core.TextMetrics,
	fonts [2][2]core.Font,
	focused bool,
	composing string,
	clauses []core.CompositionClause,
	at core.TextRange,
	drawCursor, drawIME bool,
) (caret core.Bounds, cursorNext time.Duration) {
	cw, ch := v.cellW, v.cellH
	ox, oy := v.padX, v.padY
	base := (ch-(m.Ascent+m.Descent))/2 + m.Ascent
	bg := color(colors.Background)
	cursorColor := color(colors.Foreground)
	if colors.HasCursor {
		cursorColor = color(colors.Cursor)
	}
	cursorText := th.CursorText
	if cursorText == 0 {
		cursorText = bg
	}
	cursorCol := cur.X
	cursorW := cw
	if cursorRun.width > 0 {
		cursorCol = cursorRun.col
		cursorW = cw * float32(cursorRun.width)
	}
	x, y := ox+float32(cursorCol)*cw, oy+float32(cur.Y)*ch
	if drawCursor {
		if paint := v.p.CursorPainter; paint != nil {
			cursorNext = v.paintCursor(d, paint, cur, cursorRun, x, y, cursorW, base, cursorColor, cursorText, fonts, focused, composing)
		} else {
			d.Save()
			if focused && cur.Blinking && composing == "" {
				d.SetAlpha(1).Bind(core.ArgA, v.cursorAlpha)
			}
			d.SetFillColor(cursorColor)
			switch {
			case !focused || cur.Style == vt.CursorBlockHollow:
				d.SetStrokeColor(cursorColor).SetLineWidth(1).StrokeRect(x+0.5, y+0.5, cursorW-1, ch-1)
			case cur.Style == vt.CursorBar:
				barX := ox + float32(cur.X)*cw
				d.FillRect(barX, y, max(1, cw/8), ch)
			case cur.Style == vt.CursorUnderline:
				d.FillRect(x, y+ch-2, cursorW, 2)
			default:
				d.FillRect(x, y, cursorW, ch)
				if len(cursorRun.text) > 0 && cursorRun.text[0] != ' ' {
					if len(cursorRun.text) != 1 || !drawGraphics(d, cursorRun.text[0], x, y, cw, ch, v.ratio, cursorText) {
						d.SetFillColor(cursorText).FillText(string(cursorRun.text), x, y+base, fontFrom(fonts, cursorRun.bold, cursorRun.italic))
					}
				}
			}
			d.Restore()
		}
	}
	caret = core.Bounds{
		Origin: core.Point{X: core.Points(x), Y: core.Points(y)},
		Size:   core.Size{Width: core.Points(cw), Height: core.Points(ch)},
	}
	if drawIME && composing != "" {
		font := fonts[0][0]
		w := d.MeasureText(composing, font)
		d.SetFillColor(bg).FillRect(x, y, w, ch)
		from := x + d.MeasureText(composing[:utf16Byte(composing, at.Start)], font)
		to := x + d.MeasureText(composing[:utf16Byte(composing, at.End)], font)
		if to > from {
			d.SetFillColor(v.selectionColor(th, colors)).FillRect(from, y, to-from, ch)
		}
		if len(clauses) == 0 {
			d.SetFillColor(cursorColor).FillText(composing, x, y+base, font)
			d.FillRect(x, y+ch-1, w, 1)
		} else {
			drawClauses(d, composing, clauses, x, y, ch, base, font, cursorColor)
		}
		if to <= from {
			d.SetFillColor(cursorColor).FillRect(from, y, max(1, cw/8), ch)
		}
	}
	return caret, cursorNext
}
