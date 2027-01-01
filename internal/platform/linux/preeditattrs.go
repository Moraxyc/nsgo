//go:build linux && !android

package linux

import (
	"unicode/utf8"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// preeditDetail returns the caret and the clauses the input method of editor gives with its preedit, which GTK's preedit-changed signal leaves out. GTK has the context answer it again as often as it draws. It returns nothing when the editor's context cannot be reached or composes another text than the signal's, never a guess.
func preeditDetail(editor uintptr, text string) (*driver.TextRange, []driver.CompositionClause) {
	im := inputMethodOf(editor)
	if im == 0 {
		return nil, nil
	}
	var str, attrs uintptr
	var cursor int32
	gtkIMContextGetPreeditString(im, &str, &attrs, &cursor)
	composed := goString(str)
	gFree(str)
	if attrs != 0 {
		defer pangoAttrListUnref(attrs)
	}
	if composed != text {
		return nil, nil
	}
	caret := preeditCaret(text, int(cursor))
	return &caret, preeditClauses(text, preeditRuns(attrs))
}

// Pango's attribute types an input method styles its preedit with (PangoAttrType).
const (
	pangoAttrWeight          = 4
	pangoAttrForeground      = 9
	pangoAttrBackground      = 10
	pangoAttrUnderline       = 11
	pangoAttrUnderlineColor  = 18
	pangoAttrForegroundAlpha = 24
	pangoAttrBackgroundAlpha = 25
)

// preeditRuns reads what a PangoAttrList says of each part of a preedit, in order.
func preeditRuns(attrs uintptr) []preeditRun {
	if attrs == 0 {
		return nil
	}
	it := pangoAttrListGetIterator(attrs)
	defer pangoAttrIteratorDestroy(it)
	var runs []preeditRun
	for {
		var start, end int32
		pangoAttrIteratorRange(it, &start, &end)
		run := preeditRun{start: int(start), end: int(end)}
		// PangoAttrInt and PangoAttrColor hold their value after the attribute's class and byte range.
		number := func(kind int32) (int32, bool) {
			a := pangoAttrIteratorGet(it, kind)
			if a == 0 {
				return 0, false
			}
			return *(*int32)(unsafe.Add(cPointer(a), 16)), true
		}
		color := func(kind, alphaKind int32) driver.Color {
			a := pangoAttrIteratorGet(it, kind)
			if a == 0 {
				return 0
			}
			alpha := driver.Color(0xff)
			if n, ok := number(alphaKind); alphaKind != 0 && ok {
				alpha = driver.Color(n>>8) & 0xff
			}
			c := *(*[3]uint16)(unsafe.Add(cPointer(a), 16))
			return driver.Color(c[0]>>8)<<24 | driver.Color(c[1]>>8)<<16 | driver.Color(c[2]>>8)<<8 | alpha
		}
		run.underline, run.hasUnderline = number(pangoAttrUnderline)
		weight, _ := number(pangoAttrWeight)
		run.bold = weight >= 600
		run.color = color(pangoAttrForeground, pangoAttrForegroundAlpha)
		run.background = color(pangoAttrBackground, pangoAttrBackgroundAlpha)
		run.lineColor = color(pangoAttrUnderlineColor, 0)
		runs = append(runs, run)
		if pangoAttrIteratorNext(it) == 0 {
			return runs
		}
	}
}

// preeditRun is a part of a preedit in UTF-8 bytes and how its attributes style it, the colors 0 for none.
type preeditRun struct {
	start, end                   int
	underline                    int32 // PangoUnderline
	hasUnderline, bold           bool
	color, background, lineColor driver.Color
}

// PangoUnderline's lines other than single ones.
const (
	pangoUnderlineNone       = 0
	pangoUnderlineDouble     = 2
	pangoUnderlineError      = 4
	pangoUnderlineDoubleLine = 6
	pangoUnderlineErrorLine  = 7
)

// preeditCaret is the caret cursor characters into text, clamped as GTK's editors draw it.
func preeditCaret(text string, cursor int) driver.TextRange {
	at := unitsOf(text, min(max(cursor, 0), utf8.RuneCountInString(text)))
	return driver.TextRange{Start: at, End: at}
}

// preeditClauses are the clauses runs style text with, those that look the same joined, or nil when no run styles it. A clause has no weight or double line: bold text, which marks the part Wayland's input methods highlight in GTK before 4.24, and a double line are a thick line.
func preeditClauses(text string, runs []preeditRun) []driver.CompositionClause {
	var clauses []driver.CompositionClause
	styled := false
	for _, r := range runs {
		c := driver.CompositionClause{
			Range:      driver.TextRange{Start: driver.UTF16Units(text, min(max(r.start, 0), len(text))), End: driver.UTF16Units(text, min(max(r.end, 0), len(text)))},
			Underline:  driver.CompositionUnderlineNone,
			Thick:      r.bold,
			Color:      r.color,
			Background: r.background,
			LineColor:  r.lineColor,
		}
		if c.Range.Start >= c.Range.End {
			continue
		}
		styled = styled || r.hasUnderline || r.bold || r.color|r.background|r.lineColor != 0
		if r.hasUnderline && r.underline != pangoUnderlineNone || r.bold {
			c.Underline = driver.CompositionUnderlineSolid
		}
		switch r.underline {
		case pangoUnderlineDouble, pangoUnderlineDoubleLine:
			c.Thick = true
		case pangoUnderlineError, pangoUnderlineErrorLine:
			c.Underline = driver.CompositionUnderlineWavy
		}
		if n := len(clauses); n > 0 {
			last := clauses[n-1]
			last.Range = c.Range
			if clauses[n-1].Range.End == c.Range.Start && last == c {
				clauses[n-1].Range.End = c.Range.End
				continue
			}
		}
		clauses = append(clauses, c)
	}
	if !styled {
		return nil
	}
	return clauses
}
