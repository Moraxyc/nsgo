package macos

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// continuousSpellCheckingEnabled reports whether AppKit's field editor should
// draw continuous spell-check underlines. Invisible HideCaret input sinks
// never display their native text, so spell-check underlines there can only
// bleed stray pixels onto the host editor.
func continuousSpellCheckingEnabled(c driver.InputConfig) bool {
	return !c.NoAutoCorrect && !c.HideCaret
}

const (
	spellingCorrection = "SpellingCorrection"
	quoteSubstitution  = "QuoteSubstitution"
	dashSubstitution   = "DashSubstitution"
	textReplacement    = "TextReplacement"
)

// substitutions are what AppKit changes in typed text, as NSTextView's and NSSpellChecker's properties name them.
var substitutions = [...]string{spellingCorrection, quoteSubstitution, dashSubstitution, textReplacement}

// substitutionEnabled reports whether a field makes the named substitution, given the user's system setting for it. As in AppKit's own fields, a single line has no smart quotes and dashes.
func substitutionEnabled(c driver.InputConfig, name string, user bool) bool {
	if c.NoAutoCorrect || !user {
		return false
	}
	return c.Multiline || name != quoteSubstitution && name != dashSubstitution
}

// shouldFallbackCaretRect reports whether firstRectForCharacterRange:actualRange:
// should fall back from AppKit's returned rect to the editor's visible bounds.
// Degenerate zero-height rects (including non-zero-origin TextKit 2 rects) and
// point-wide keyboard sinks use the fallback only when the queried UTF-16 range
// lies within the editor's current text length.
func shouldFallbackCaretRect(rectHeight float64, rLoc, rLen, textLen uint, pointWide bool) bool {
	if !pointWide && rectHeight != 0 {
		return false
	}
	if rLoc > textLen || rLen > textLen-rLoc {
		return false
	}
	return true
}

// placeholderLines is how many lines of a multiline input's placeholder fit in
// its content box height, each lineHeight tall: at least one, so a box shorter
// than a line still shows the first, ellipsized.
func placeholderLines(height, lineHeight float64) int {
	if lineHeight <= 0 {
		return 1
	}
	// A box sized to whole lines in fractional points still holds them all.
	return max(1, int((height+0.5)/lineHeight))
}

// isIdleKeyboardSink reports whether an edited input is a caretless multiline
// keyboard sink (as used by base/editor, base/richeditor and base/terminal)
// with no active IME composition. While idle it draws no caret and rides an
// enclosing scroll view's layer transform instead of forcing live bounds updates.
func isIdleKeyboardSink(multiline, hideCaret, hasMarkedText bool) bool {
	return multiline && hideCaret && !hasMarkedText
}

// unionViewportBounds combines AppKit's TextKit 2 viewport rect with the text
// area's own scroll view documentVisibleRect so lines revealed mid-scroll under
// a layer transform still lay out and draw.
func unionViewportBounds(ownValid bool, ownX, ownY, ownW, ownH float64, shownValid bool, shownX, shownY, shownW, shownH float64) (x, y, w, h float64, ok bool) {
	ownEmpty := !ownValid || ownW <= 0 || ownH <= 0
	shownEmpty := !shownValid || shownW <= 0 || shownH <= 0
	switch {
	case !ownEmpty && !shownEmpty:
		x0 := min(ownX, shownX)
		y0 := min(ownY, shownY)
		x1 := max(ownX+ownW, shownX+shownW)
		y1 := max(ownY+ownH, shownY+shownH)
		return x0, y0, x1 - x0, y1 - y0, true
	case !ownEmpty:
		return ownX, ownY, ownW, ownH, true
	case !shownEmpty:
		return shownX, shownY, shownW, shownH, true
	case ownValid:
		return ownX, ownY, ownW, ownH, true
	default:
		return 0, 0, 0, 0, false
	}
}

// AppKit's function key characters of the keys core.NormalizeKey names.
var keyEquivalents = map[string]rune{
	"enter": '\r', "escape": 0x1b, "tab": '\t', "space": ' ',
	// AppKit's physical Backspace/Delete key sends NSDeleteCharacter (0x7F), not ASCII BS.
	"backspace": 0x7f, "delete": 0xF728,
	"up": 0xF700, "down": 0xF701, "left": 0xF702, "right": 0xF703,
	"home": 0xF729, "end": 0xF72B, "pageup": 0xF72C, "pagedown": 0xF72D, "printscreen": 0xF738,
	"insert": 0xF746, // NSHelpFunctionKey, which AppKit reports for a PC keyboard's Insert
	"plus":   '=', "minus": '-',
}

// keyEquivalent returns a normalized shortcut's key equivalent and its
// modifier mask; mod is Command.
func keyEquivalent(shortcut string) (string, uint) {
	if shortcut == "" {
		return "", 0
	}
	modifiers, name := driver.SplitKeyStroke(shortcut)
	const shift, control, option, command = 1 << 17, 1 << 18, 1 << 19, 1 << 20
	var mods uint
	for _, m := range modifiers {
		switch m {
		case "mod", "meta":
			mods |= command
		case "ctrl":
			mods |= control
		case "alt":
			mods |= option
		case "shift":
			mods |= shift
		}
	}
	key := name
	if r, ok := keyEquivalents[name]; ok {
		key = string(r)
	} else if len(name) > 1 && name[0] == 'f' {
		n := 0
		for _, c := range name[1:] {
			if c < '0' || c > '9' {
				n = -1
				break
			}
			n = n*10 + int(c-'0')
		}
		if n >= 1 && n <= 35 {
			key = string(rune(0xF704 + n - 1))
		}
	}
	return key, mods
}

// editActions are the Edit menu's unshifted Command actions by their key.
var editActions = map[string]string{
	"a": "selectAll:", "c": "copy:", "v": "paste:", "x": "cut:", "z": "undo:",
}

// editAction returns the Edit menu selector that Command shortcut name with
// modifier flags sends down the responder chain, or "" for none.
func editAction(name string, flags uint) string {
	const shift, control, option, command = 1 << 17, 1 << 18, 1 << 19, 1 << 20
	switch flags & (command | control | option | shift) {
	case command:
		return editActions[name]
	case command | shift:
		if name == "z" {
			return "redo:"
		}
	case command | option | shift:
		if name == "v" {
			return "pasteAsPlainText:"
		}
	}
	return ""
}

// testEventChars adjusts a scripted key event's characters and
// charactersIgnoringModifiers for Shift, matching real AppKit NSEvents:
// Shift+Tab sends a back-tab (0x19), and Shift on an ASCII letter uppercases
// both fields so NSMenu key equivalents distinguish Undo ("z") from Redo ("Z")
// and editors receive uppercase text.
func testEventChars(code uint16, flags uint, chars, ignoring string) (string, string) {
	const shift = 1 << 17
	if flags&shift == 0 {
		return chars, ignoring
	}
	if code == 48 {
		return "\x19", "\x19"
	}
	upperASCII := func(s string) string {
		if len(s) == 1 && s[0] >= 'a' && s[0] <= 'z' {
			return string(s[0] - 'a' + 'A')
		}
		return s
	}
	return upperASCII(chars), upperASCII(ignoring)
}

// AppKit NSUnderlineStyle bitmasks (NSAttributedString.h).
const (
	nsUnderlineStyleNone   = 0x00
	nsUnderlineStyleSingle = 0x01
	nsUnderlineStyleThick  = 0x02
	nsUnderlineStyleDouble = 0x09

	nsUnderlineStyleMask   = 0x00FF
	nsUnderlinePatternMask = 0x0F00

	nsUnderlinePatternSolid      = 0x0000
	nsUnderlinePatternDot        = 0x0100
	nsUnderlinePatternDash       = 0x0200
	nsUnderlinePatternDashDot    = 0x0300
	nsUnderlinePatternDashDotDot = 0x0400
)

// relativeMarkedSelection returns the editor selection [selLoc, selLoc+selLen)
// expressed relative to the marked range [markedLoc, markedLoc+markedLen),
// clamped to [0, markedLen] in UTF-16 units.
func relativeMarkedSelection(markedLoc, markedLen, selLoc, selLen int) driver.TextRange {
	if markedLen <= 0 {
		return driver.TextRange{}
	}
	start := min(max(selLoc-markedLoc, 0), markedLen)
	end := min(max(selLoc+selLen-markedLoc, start), markedLen)
	return driver.TextRange{Start: start, End: end}
}

// markedClauseRun describes one attribute run read from an AppKit
// NSAttributedString passed to setMarkedText:selectedRange:replacementRange:.
type markedClauseRun struct {
	start, end   int
	underline    int
	hasUnderline bool
	segment      int
	hasSegment   bool
	color        driver.Color
	background   driver.Color
	lineColor    driver.Color
}

// packSRGBColor packs normalized sRGB components (0..1) into an RGBA
// driver.Color, returning 0 when fully transparent so unset/clear colors fall
// back to the field's own styling.
func packSRGBColor(r, g, b, a float64) driver.Color {
	part := func(v float64) uint32 {
		// Rounded before the add, so arm64 cannot fuse the two and the channel matches amd64's (#6079).
		return uint32(float64(max(min(v, 1), 0)*255) + 0.5)
	}
	alpha := part(a)
	if alpha == 0 {
		return 0
	}
	return driver.Color(part(r)<<24 | part(g)<<16 | part(b)<<8 | alpha)
}

// buildMarkedClauses converts AppKit marked-text attribute runs over a marked
// string of n UTF-16 units into normalized CompositionClauses covering [0, n)
// in order. Adjacent runs with identical styling and segment ID coalesce;
// distinct NSMarkedClauseSegment values stay separate. Returns nil when no run
// carries composition styling attributes.
func buildMarkedClauses(runs []markedClauseRun, n int) []driver.CompositionClause {
	if n <= 0 || len(runs) == 0 {
		return nil
	}
	type segmentKey struct {
		has bool
		id  int
	}
	var clauses []driver.CompositionClause
	var keys []segmentKey
	styled := false
	at := 0
	appendClause := func(c driver.CompositionClause, key segmentKey) {
		if k := len(clauses); k > 0 {
			prev := clauses[k-1]
			if prev.Range.End == c.Range.Start &&
				prev.Underline == c.Underline &&
				prev.Thick == c.Thick &&
				prev.Color == c.Color &&
				prev.Background == c.Background &&
				prev.LineColor == c.LineColor &&
				keys[k-1] == key {
				clauses[k-1].Range.End = c.Range.End
				return
			}
		}
		clauses = append(clauses, c)
		keys = append(keys, key)
	}
	for _, run := range runs {
		from := min(max(run.start, at), n)
		to := min(max(run.end, 0), n)
		if from >= to {
			continue
		}
		if from > at {
			appendClause(driver.CompositionClause{Range: driver.TextRange{Start: at, End: from}}, segmentKey{})
		}
		c := driver.CompositionClause{
			Range:      driver.TextRange{Start: from, End: to},
			Color:      run.color,
			Background: run.background,
			LineColor:  run.lineColor,
		}
		if run.hasUnderline {
			styled = true
			styleBits := run.underline & nsUnderlineStyleMask
			patternBits := run.underline & nsUnderlinePatternMask
			if styleBits == nsUnderlineStyleNone {
				c.Underline = driver.CompositionUnderlineNone
			} else {
				c.Thick = styleBits == nsUnderlineStyleThick || styleBits == nsUnderlineStyleDouble
				switch patternBits {
				case nsUnderlinePatternDot:
					c.Underline = driver.CompositionUnderlineDotted
				case nsUnderlinePatternDash, nsUnderlinePatternDashDot, nsUnderlinePatternDashDotDot:
					c.Underline = driver.CompositionUnderlineDashed
				default:
					c.Underline = driver.CompositionUnderlineSolid
				}
			}
		}
		if run.hasSegment || run.color != 0 || run.background != 0 || run.lineColor != 0 {
			styled = true
		}
		appendClause(c, segmentKey{has: run.hasSegment, id: run.segment})
		at = to
	}
	if !styled {
		return nil
	}
	if at < n {
		appendClause(driver.CompositionClause{Range: driver.TextRange{Start: at, End: n}}, segmentKey{})
	}
	return clauses
}

type inputWheelState uint8

const (
	inputWheelIdle inputWheelState = iota
	inputWheelOwned
	inputWheelPassed
)

// NSEventPhase bitmask values shared with macOS multiline wheel routing.
const (
	nsEventPhaseBegan     uint = 1
	nsEventPhaseChanged   uint = 4
	nsEventPhaseEnded     uint = 8
	nsEventPhaseCancelled uint = 16
	nsEventPhaseMayBegin  uint = 32
)

// inputCanScrollVertical reports whether a multiline input with current
// vertical offset offsetY and scrollable range maxY (> 0 when overflowing) can
// consume a wheel delta (dx, dy), where positive dy scrolls downward.
func inputCanScrollVertical(offsetY, maxY, dx, dy float64) bool {
	if maxY <= 0.5 {
		return false
	}
	if math.Abs(dx) > math.Abs(dy) {
		return false
	}
	if dy > 0 {
		return offsetY < maxY-0.5
	}
	if dy < 0 {
		return offsetY > 0.5
	}
	return false
}

// decideInputWheel decides whether a multiline input consumes a scroll wheel or
// trackpad event (returning true) or lets it bubble to an enclosing scroll view
// (returning false), updating state across a trackpad gesture and its momentum.
// outerLatched reports whether an enclosing scroll view currently holds a
// mouse-wheel latch for this stream.
func decideInputWheel(state *inputWheelState, offsetY, maxY, dx, dy float64, phase, momentum uint, outerLatched bool) bool {
	if momentum != 0 {
		owned := *state == inputWheelOwned
		if momentum&(nsEventPhaseEnded|nsEventPhaseCancelled) != 0 {
			*state = inputWheelIdle
		}
		return owned
	}
	if phase == 0 {
		*state = inputWheelIdle
		if outerLatched {
			return false
		}
		return inputCanScrollVertical(offsetY, maxY, dx, dy)
	}
	if phase&nsEventPhaseMayBegin != 0 {
		if *state == inputWheelOwned {
			*state = inputWheelIdle
			return true
		}
		if maxY <= 0.5 {
			*state = inputWheelPassed
		} else {
			*state = inputWheelIdle
		}
		return false
	}
	if phase&nsEventPhaseBegan != 0 {
		*state = inputWheelIdle
	}
	if phase&(nsEventPhaseBegan|nsEventPhaseChanged) != 0 {
		switch *state {
		case inputWheelOwned:
			return true
		case inputWheelPassed:
			return false
		}
		if maxY <= 0.5 {
			*state = inputWheelPassed
			return false
		}
		if dx == 0 && dy == 0 {
			return false
		}
		if inputCanScrollVertical(offsetY, maxY, dx, dy) {
			*state = inputWheelOwned
			return true
		}
		*state = inputWheelPassed
		return false
	}
	if phase&(nsEventPhaseEnded|nsEventPhaseCancelled) != 0 {
		owned := *state == inputWheelOwned
		if phase&nsEventPhaseCancelled != 0 || !owned {
			*state = inputWheelIdle
		}
		return owned
	}
	return false
}
