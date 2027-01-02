package terminal

import (
	"bytes"
	"encoding/base64"
	"errors"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
)

// Mirror frames what a terminal shows for another terminal to show, as a
// server that keeps a session's terminal sends its clients: Frame returns
// the VT sequences that bring a terminal showing the frames before to what
// this one shows now. The other terminal, as one whose Conn reads the
// frames, then shows this one's screen and scrollback cell for cell, with
// its cursor and the modes that change what it sends (the cursor keys',
// the keyboard protocols', the mouse's, bracketed paste), and never lays
// out a program's output itself: it cannot come to show something else,
// as a terminal fed the program's output from a snapshot can.
//
// Frames draw rows where they are, and rows that scroll off pass through
// the other terminal's screen in order, so that its scrollback is this
// one's: rows this one's limit lets go of stay there, under its own
// limit. Soft wraps stay soft. The first frame, and a frame after the
// screen took another size, start the other terminal over. A frame does
// not come while a program holds a synchronized update (mode 2026), for up
// to a second, as the view's frames do not: Frame then reports that one
// is due.
//
// Programs' writes to the clipboard (OSC 52) go on to the other terminal
// of each Mirror.
//
// Frames read the terminal as its view does, which takes the terminal's
// record of what changed since it last read it: a terminal a view shows
// too would not repaint all that changed. A Mirror is for a terminal no
// view shows, as a server's; many Mirrors of one terminal are fine.
type Mirror struct {
	t      *Terminal
	closed bool
	// started tells that a frame went; cols and rows are the size it
	// drew, alt that it showed the alternate screen.
	started    bool
	cols, rows int
	alt        bool
	// ids are the identities of the rows the last frame showed, which
	// rows keep as they scroll; sent is how each was drawn, and main the
	// main screen's while the alternate screen shows.
	ids, nextIDs []vt.RowID
	sent, main   []sentLine
	// scrollback is how many rows the main screen's scrollback held at the
	// last frame that showed the main screen.
	scrollback int
	// modes, colors, cursor and title are what the last frame set of them.
	modes, colors, cursor, title []byte
	// shiftSet tells that the last frame said whether the program takes Shift with the mouse, which only a full reset unsays.
	shiftSet bool
	// imgs are the images sent of the main and the alternate screens, and
	// placement the last id of a placement made.
	imgs      [2]mirroredImages
	placement uint32
	// clipOut is what programs copied since the last frame, which each
	// Mirror passes on.
	clipOut []string
	// Reusable per-frame scratch buffers (guarded by t.mu).
	reader     lineReader
	screen     []line
	scrollBuf  []line
	modesBuf   []byte
	colorsBuf  []byte
	titleBuf   []byte
	seenImages map[imageKey]bool
	placeBuf   []imageKey
}

// sentLine is the last row state sent to the mirrored terminal.
type sentLine struct {
	valid bool
	wrap  bool
	vt    []byte
}

func (s *sentLine) set(l line) {
	s.valid = true
	s.wrap = l.wrap
	s.vt = append(s.vt[:0], l.vt...)
}

func (s *sentLine) matches(l line) bool {
	return s.valid && s.wrap == l.wrap && bytes.Equal(s.vt, l.vt)
}

func resetSent(s []sentLine, rows int) []sentLine {
	if cap(s) < rows {
		return make([]sentLine, rows)
	}
	s = s[:rows]
	for i := range s {
		s[i].valid = false
		s[i].wrap = false
		s[i].vt = s[i].vt[:0]
	}
	return s
}

// NewMirror returns a Mirror of the terminal, whose first frame starts the
// other terminal over. Close frees it.
func (t *Terminal) NewMirror() (*Mirror, error) {
	if !vt.Loaded() {
		return nil, errors.New("terminal: libghostty-vt is not loaded")
	}
	m := &Mirror{t: t}
	t.mu.Lock()
	t.mirrors = append(t.mirrors, m)
	t.mu.Unlock()
	return m, nil
}

// Close frees the mirror.
func (m *Mirror) Close() {
	t := m.t
	t.mu.Lock()
	defer t.mu.Unlock()
	m.closed = true
	m.clipOut = nil
	m.ids, m.nextIDs = nil, nil
	m.sent, m.main = nil, nil
	m.screen, m.scrollBuf = nil, nil
	m.reader = lineReader{}
	m.modesBuf, m.colorsBuf, m.titleBuf = nil, nil, nil
	m.seenImages, m.placeBuf = nil, nil
	t.mirrors = slices.DeleteFunc(t.mirrors, func(o *Mirror) bool { return o == m })
}

// Reset has the next frame start the other terminal over, as when another
// terminal shows the frames from now.
func (m *Mirror) Reset() {
	m.t.mu.Lock()
	m.started = false
	m.t.mu.Unlock()
}

// Frame returns what brings the other terminal to what this one shows,
// nil when it shows it already; due reports that a frame is due later,
// as one a synchronized update holds back.
func (m *Mirror) Frame() (frame []byte, due bool) {
	t := m.t
	t.rsMu.Lock()
	defer t.rsMu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.term == nil || t.rs == nil || m.closed {
		return nil, false
	}
	if t.held && t.term.Mode(vt.ModeSyncOutput) && time.Since(t.heldSince) < time.Second {
		return nil, true
	}
	var out bytes.Buffer
	m.frame(&out, t.rs)
	return out.Bytes(), false
}

func (m *Mirror) trimScratch() {
	m.reader.trim()
	if cap(m.scrollBuf) > 4096 {
		m.scrollBuf = nil
	} else {
		clear(m.scrollBuf)
		m.scrollBuf = m.scrollBuf[:0]
	}
	clear(m.screen)
	m.screen = m.screen[:0]
}

func (m *Mirror) frame(out *bytes.Buffer, rs *vt.RenderState) {
	t := m.t
	term := t.term
	cols, rows := term.Size()
	alt := term.AltScreen()
	scrollback := term.ScrollbackRows()
	if _, set := term.MouseShiftCapture(); m.shiftSet && !set {
		// The program reset the terminal, and no other sequence takes back what it said.
		out.WriteString("\x1bc")
		m.started, m.shiftSet = false, false
		m.modes, m.colors, m.cursor, m.title = m.modes[:0], m.colors[:0], m.cursor[:0], m.title[:0]
	}
	if !term.AtBottom() {
		term.ScrollToBottom()
	}
	// Reuse the terminal's shared RenderState (under t.rsMu -> t.mu): every
	// Mirror and View updates the same snapshot, so dirty marks consumed by
	// one Mirror are already reflected in rs for the next Mirror. Mirror
	// never calls rs.Clean(), preserving dirty bits for any attached View.
	rs.Update(term)
	cursor := rs.Cursor()

	m.reader.resetFrame()
	defer m.trimScratch()

	ids := m.nextIDs[:0]
	screen := m.screen[:0]
	rs.Rows()
	for y := 0; rs.NextRow(); y++ {
		ids = append(ids, rs.RowID())
		screen = append(screen, m.reader.readLine(term, rs, y))
	}
	m.screen = screen

	top := scrollback // the screen's first row, from the top of the scrollback
	if alt {
		top = 0
	}
	switch {
	case !m.started || cols != m.cols || rows != m.rows:
		m.restart(out, rs, cols, screen, alt, top)
	case alt != m.alt && !alt && scrollback != m.scrollback:
		// Rows went to the main screen's scrollback before its program
		// took the alternate screen, which hid them: start over.
		m.restart(out, rs, cols, screen, alt, top)
	case alt != m.alt:
		if alt {
			out.WriteString("\x1b[?1049h")
			m.main, m.sent = m.sent, resetSent(m.main, rows)
		} else {
			out.WriteString("\x1b[?1049l")
			m.sent, m.main = m.main, nil
		}
		m.redraw(out, cols, screen)
	default:
		scrolled := 0
		if !alt {
			scrolled = m.scrolled(rs, ids, scrollback)
		}
		switch {
		case scrolled < 0: // lost track: start over
			m.restart(out, rs, cols, screen, alt, top)
		case scrolled > 0:
			// Rows went to the scrollback: they pass through the other
			// screen's top in order, the screen's rows after them. A
			// scrollback that holds fewer rows was cleared when none of
			// those before them are left: one at its limit lets go of its
			// oldest rows instead, which the other terminal keeps, its own
			// limit taking them.
			if scrollback < m.scrollback && scrollback <= scrolled {
				out.WriteString("\x1b[3J")
			}
			m.scrollBuf = readLines(term, rs, &m.reader, m.scrollBuf[:0], top-scrolled, top)
			m.scrollBuf = append(m.scrollBuf, screen...)
			m.write(out, cols, m.scrollBuf)
		default:
			if scrollback < m.scrollback {
				out.WriteString("\x1b[3J") // the scrollback was cleared
			}
			m.redraw(out, cols, screen)
		}
	}
	m.started, m.cols, m.rows, m.alt = true, cols, rows, alt
	m.ids, m.nextIDs = ids, m.ids
	if !alt {
		m.scrollback = scrollback
	}
	m.images(out, term, rs, alt, top, rows)
	m.state(out, cursor)
}

// scrolled returns how many rows scrolled off the screen since the last
// frame, which ids are the rows of now, or -1 when it cannot tell.
func (m *Mirror) scrolled(rs *vt.RenderState, ids []vt.RowID, scrollback int) int {
	if len(ids) == 0 || len(m.ids) == 0 {
		return -1
	}
	k := -1
	for i, id := range m.ids {
		if id == ids[0] {
			k = i
			break
		}
	}
	grew := scrollback - m.scrollback
	switch {
	case k == 0 && grew > 0:
		// The screen's rows kept their places, the scrollback grew under
		// a full screen's worth of rows: more than a screen scrolled.
		return grew
	case k >= 0:
		return k
	}
	// More than a screen scrolled: as many rows as are below the last
	// frame's first row, now in the scrollback. The scrollback's growth
	// tells it too, but for one at its limit, which lets go of rows as it
	// takes others.
	if n := scrolledPast(m.t.term, rs, m.ids[0], scrollback); n > 0 {
		return n
	}
	if grew > 0 {
		return grew
	}
	return -1
}

// scrolledPast returns how many rows of the scrollback, which holds
// scrollback rows, are below the row id, from the bottom up, a screen's
// worth at a time, or -1 when it holds no such row. It leaves the viewport
// at the bottom.
func scrolledPast(term *vt.Terminal, rs *vt.RenderState, id vt.RowID, scrollback int) int {
	_, rows := term.Size()
	defer term.ScrollToBottom()
	for y := scrollback; y > 0; {
		y = max(y-rows, 0)
		term.ScrollToRow(y)
		rs.Update(term)
		off := int(term.Scrollbar().Offset)
		found := -1
		rs.Rows()
		for i := 0; rs.NextRow(); i++ {
			if r := off + i; r < scrollback && rs.RowID() == id {
				found = scrollback - r
				break
			}
		}
		if found >= 0 {
			return found
		}
		y = min(y, off)
	}
	return -1
}

// restart starts the other terminal over: its scrollback and screen, then
// this one's, row by row.
func (m *Mirror) restart(out *bytes.Buffer, rs *vt.RenderState, cols int, screen []line, alt bool, top int) {
	// Both screens' images go too, which frames send again: those sent by
	// their ids, as deleting the placements that show (d=A) leaves those
	// of the scrollback, which the other terminal keeps over its screen
	// once the scrollback is cleared under them.
	const noImages = "\x1b_Ga=d,d=A,q=2\x1b\\"
	out.WriteString("\x1b[?1049h" + noImages)
	m.deleteImages(out, &m.imgs[1])
	out.WriteString("\x1b[?1049l" + noImages)
	m.deleteImages(out, &m.imgs[0])
	out.WriteString("\x1b[0m\x1b[H\x1b[2J\x1b[3J")
	m.modes = m.modes[:0]
	m.cursor = m.cursor[:0]
	m.imgs = [2]mirroredImages{}
	m.sent = resetSent(m.sent, len(screen))
	m.main = nil
	if alt {
		// The main screen of a full-screen program's terminal is not to be
		// read: the other one's shows from when the program ends, which
		// starts over again, as the other's main screen and scrollback are
		// empty now.
		m.scrollback = -1
		out.WriteString("\x1b[?1049h")
		m.redraw(out, cols, screen)
		return
	}
	m.scrollBuf = readLines(m.t.term, rs, &m.reader, m.scrollBuf[:0], 0, top)
	m.scrollBuf = append(m.scrollBuf, screen...)
	m.write(out, cols, m.scrollBuf)
}

// readLines reads rows from up to to, counted from the top of the
// scrollback, a screen's worth at a time, through the viewport, which it
// leaves at the bottom, with rs updated to it: what is read of rs next is of the screen.
func readLines(term *vt.Terminal, rs *vt.RenderState, reader *lineReader, dst []line, from, to int) []line {
	out := dst
	if to <= from {
		return out
	}
	if need := to - from; cap(out)-len(out) < need {
		out = slices.Grow(out, need)
	}
	base := len(out)
	_, rows := term.Size()
	for y := from; y < to; {
		term.ScrollToRow(y)
		rs.Update(term)
		off := int(term.Scrollbar().Offset)
		rs.Rows()
		for i := 0; rs.NextRow(); i++ {
			r := off + i
			if r >= to {
				break
			}
			if r == from+(len(out)-base) {
				out = append(out, reader.readLine(term, rs, i))
			}
		}
		next := off + rows
		if next <= y {
			break
		}
		y = next
	}
	term.ScrollToBottom()
	rs.Update(term)
	for len(out)-base < to-from {
		out = append(out, line{}) // not to be read: drawn empty
	}
	return out
}

// write draws lines one after the other from the other screen's top, so
// that those before the screen's, its last rows, go to its scrollback, as
// they went to this one's.
func (m *Mirror) write(out *bytes.Buffer, cols int, lines []line) {
	rows := len(m.sent)
	screen := len(lines) - rows
	need := 16
	for _, l := range lines {
		need += len(l.vt) + 20
	}
	out.Grow(need)
	out.WriteString("\x1b[H")
	for i, l := range lines {
		last := i == len(lines)-1
		var next *line
		if !last {
			next = &lines[i+1]
		}
		m.row(out, cols, l, next, i > 0 && lines[i-1].wrap)
		if i >= screen {
			m.sent[i-screen].set(l)
		}
		if !last && !l.wrap {
			out.WriteString("\r\n")
		}
	}
}

// redraw draws again the rows of the screen that changed, and those of the
// soft-wrapped lines they are in, from their lines' first rows.
func (m *Mirror) redraw(out *bytes.Buffer, cols int, screen []line) {
	rows := len(screen)
	if len(m.sent) != rows {
		m.sent = resetSent(m.sent, rows)
	}
	var numBuf [20]byte
	for y := 0; y < rows; y++ {
		if m.sent[y].matches(screen[y]) {
			continue
		}
		// From the first row of its line, which a soft wrap continues.
		s := y
		for s > 0 && screen[s-1].wrap {
			s--
		}
		out.WriteString("\x1b[")
		out.Write(strconv.AppendInt(numBuf[:0], int64(s+1), 10))
		out.WriteByte('H')
		for first := s; s < rows; s++ {
			var next *line
			if s+1 < rows && screen[s].wrap {
				next = &screen[s+1]
			}
			m.row(out, cols, screen[s], next, s > first)
			m.sent[s].set(screen[s])
			if next == nil {
				break
			}
		}
		y = s
	}
}

var spaceChunk = bytes.Repeat([]byte{' '}, 256)

func writeSpaces(out *bytes.Buffer, n int) {
	for n > 0 {
		k := min(n, len(spaceChunk))
		out.Write(spaceChunk[:k])
		n -= k
	}
}

// row draws a line from the cursor's column 0: in full, clearing what was
// after it, or, soft wrapped into next, out to its last column for the
// other terminal to wrap it too. A row is cleared before it is drawn, but
// for one a soft wrap continues, cont, which starts with the cursor still
// at the end of the row before, waiting to wrap, which a clear would clear
// instead; with nothing on it, a blank wraps there first, and the clear
// after takes it.
func (m *Mirror) row(out *bytes.Buffer, cols int, l line, next *line, cont bool) {
	if cols <= 0 {
		cols = m.t.size.cols
	}
	out.WriteString("\x1b[0m")
	switch {
	case !cont:
		// Cleared whole, which also undoes a wrap it had.
		out.WriteString("\x1b[2K")
	case len(l.vt) == 0:
		// The blank wraps the row before into this one, then goes.
		out.WriteString(" \r")
	}
	out.Write(l.vt)
	out.WriteString("\x1b[0m")
	if l.wrap && next != nil {
		// Out to the last column, which the next character wraps from;
		// short of it when a wide character did not fit there, for the
		// other terminal to wrap it too.
		to := cols
		if l.spacerHead && next.startsWide {
			to--
		}
		if l.end < to {
			writeSpaces(out, to-l.end)
		}
	} else if l.end < cols {
		out.WriteString("\x1b[K")
	}
}

// line is a row of a terminal as a Mirror draws it.
type line struct {
	// vt is its cells, from the first to the last that holds something,
	// as VT sequences, each cell in its own style: an empty cell in none.
	vt []byte
	// end is how many columns hold something: text, the second half of a
	// wide character, a style or a background.
	end int
	// wrap tells that it soft-wraps into the next row; spacerHead that a
	// wide character that did not fit at its end went on to the next row;
	// startsWide that it starts with a wide character.
	wrap, spacerHead, startsWide bool
}

const sgrReset = "\x1b[0m"

var sgrResetBytes = []byte(sgrReset)

type sgrSpan struct {
	off uint32
	len uint32
}

type styleCacheEntry struct {
	id  uint16
	off uint32
	len uint32
}

// lineReader holds reusable scratch buffers for encoding terminal rows into
// VT sequences without per-row buffer or map allocations.
type lineReader struct {
	vtBuf    []byte
	sgrBuf   []byte
	runeBuf  []rune
	small    [8]styleCacheEntry
	smallLen int
	overflow map[uint16]sgrSpan
}

func (r *lineReader) resetFrame() {
	r.vtBuf = r.vtBuf[:0]
}

func (r *lineReader) trim() {
	if cap(r.vtBuf) > 256<<10 {
		r.vtBuf = nil
	}
	if cap(r.sgrBuf) > 16<<10 {
		r.sgrBuf = nil
	}
	if len(r.overflow) > 64 {
		r.overflow = nil
	}
}

func (r *lineReader) lookupStyle(rs *vt.RenderState, x int, styleID uint16) []byte {
	for i := range r.smallLen {
		if r.small[i].id == styleID {
			e := r.small[i]
			return r.sgrBuf[e.off : e.off+e.len]
		}
	}
	if r.smallLen == len(r.small) && r.overflow != nil {
		if sp, ok := r.overflow[styleID]; ok {
			return r.sgrBuf[sp.off : sp.off+sp.len]
		}
	}
	off := uint32(len(r.sgrBuf))
	r.sgrBuf = rs.CellStyle(x).AppendSGR(r.sgrBuf)
	n := uint32(len(r.sgrBuf)) - off
	if r.smallLen < len(r.small) {
		r.small[r.smallLen] = styleCacheEntry{id: styleID, off: off, len: n}
		r.smallLen++
	} else {
		if r.overflow == nil {
			r.overflow = make(map[uint16]sgrSpan, 16)
		}
		r.overflow[styleID] = sgrSpan{off: off, len: n}
	}
	return r.sgrBuf[off : off+n]
}

// readLine reads the row the render state's row iterator is on, row y of
// the viewport.
func (r *lineReader) readLine(term *vt.Terminal, rs *vt.RenderState, y int) line {
	cells := rs.RowCells()
	l := line{wrap: rs.RowWrapped()}
	for x, c := range cells {
		if c.Codepoint != 0 || c.Grapheme || c.HasBackground || c.Style != 0 || c.Wide == vt.SpacerTail {
			l.end = x + 1
		}
	}
	if n := len(cells); n > 0 {
		l.spacerHead = cells[n-1].Wide == vt.SpacerHead
		l.startsWide = cells[0].Wide == vt.WideChar
	}
	if l.end == 0 {
		return l
	}
	r.sgrBuf = r.sgrBuf[:0]
	r.smallLen = 0
	if len(r.overflow) > 0 {
		clear(r.overflow)
	}
	start := len(r.vtBuf)
	vtBuf := r.vtBuf
	var sgrCurBuf [96]byte
	sgr := sgrResetBytes
	sgrIsReset := true
	var curStyleID uint16
	var bgBuf [32]byte
	link := ""
	for x := range l.end {
		c := cells[x]
		if c.Wide == vt.SpacerTail || c.Wide == vt.SpacerHead {
			continue
		}
		switch {
		case c.HasBackground && c.Codepoint == 0 && !c.Grapheme:
			// A cell without text that a program filled.
			bg := vt.Color{Kind: 2, RGB: c.Background}
			if c.Palette {
				bg = vt.Color{Kind: 1, Index: c.Background.R}
			}
			want := vt.Style{BG: bg}.AppendSGR(bgBuf[:0])
			if !bytes.Equal(want, sgr) {
				vtBuf = append(vtBuf, want...)
				sgr = append(sgrCurBuf[:0], want...)
				sgrIsReset = bytes.Equal(sgr, sgrResetBytes)
			}
			curStyleID = 0
		case c.Style != 0:
			if c.Style != curStyleID {
				want := r.lookupStyle(rs, x, c.Style)
				if !bytes.Equal(want, sgr) {
					vtBuf = append(vtBuf, want...)
					sgr = append(sgrCurBuf[:0], want...)
					sgrIsReset = bytes.Equal(sgr, sgrResetBytes)
				}
				curStyleID = c.Style
			}
		default:
			if !sgrIsReset {
				vtBuf = append(vtBuf, sgrReset...)
				sgr = sgrResetBytes
				sgrIsReset = true
			}
			curStyleID = 0
		}
		uri := ""
		if c.Hyperlink {
			if ref, ok := term.CellAt(x, y); ok {
				uri = term.Hyperlink(ref)
			}
		}
		if uri != link {
			vtBuf = append(vtBuf, "\x1b]8;;"...)
			vtBuf = append(vtBuf, uri...)
			vtBuf = append(vtBuf, "\x1b\\"...)
			link = uri
		}
		if c.Grapheme {
			r.runeBuf = rs.CellGraphemes(x, r.runeBuf[:0])
			if len(r.runeBuf) > 0 {
				for _, ch := range r.runeBuf {
					vtBuf = utf8.AppendRune(vtBuf, ch)
				}
				continue
			}
		}
		if c.Codepoint != 0 {
			if c.Codepoint < utf8.RuneSelf {
				vtBuf = append(vtBuf, byte(c.Codepoint))
			} else {
				vtBuf = utf8.AppendRune(vtBuf, c.Codepoint)
			}
		} else {
			vtBuf = append(vtBuf, ' ')
		}
	}
	if link != "" {
		vtBuf = append(vtBuf, "\x1b]8;;\x1b\\"...)
	}
	if !sgrIsReset {
		vtBuf = append(vtBuf, sgrReset...)
	}
	r.vtBuf = vtBuf
	l.vt = vtBuf[start:len(vtBuf):len(vtBuf)]
	return l
}

// mirroredModes are the modes the other terminal takes: those that change
// what it sends, as the keys and the mouse, and how it draws. Those off
// go first: the mouse's events and format are one setting each, which
// setting one of their modes picks and resetting any sets back to none or
// X10's, as Ghostty does. Host-reported modes such as ModeColorScheme (2031)
// and ModeInBandResize (2048) are intentionally omitted so a mirrored
// terminal never emits duplicate reports back to the program.
var mirroredModes = []vt.Mode{
	vt.ModeCursorKeys, 66, // DECCKM, DECNKM (the keypad's)
	67, 1035, 1036, 1039, // DECBKM (Backspace's), NumLock's keypad, Alt's ESC
	vt.ModeFocusEvent, vt.ModeAltScroll, vt.ModeBracketedPaste, vt.ModeGraphemes,
	9, 1000, 1002, 1003, 1005, 1006, 1015, 1016, // the mouse's
	5, // DECSCNM, the screen in reverse video
}

// mouseEvents and mouseFormats are the mouse's modes of each of its two
// settings.
var (
	mouseEvents  = []vt.Mode{9, 1000, 1002, 1003}
	mouseFormats = []vt.Mode{1005, 1006, 1015, 1016}
)

// mouseLast orders the modes on so that the mouse's in effect come last,
// for the other terminal to take the events and the format the terminal
// sends: the last of a setting's modes set picks it, and its others stay
// set, so that crossterm's 1015 then 1006, as herdr sets them, are SGR's
// and not URxvt's. off is a mode to reset after, when the modes on are
// none in effect: a reset of one picks none or X10's again, and leaves the
// others set. A mouse encoder tells which are in effect by what it sends.
func mouseLast(term *vt.Terminal, on []vt.Mode) (_ []vt.Mode, off vt.Mode) {
	var events, formats int
	for _, md := range on {
		if slices.Contains(mouseEvents, md) {
			events++
		} else if slices.Contains(mouseFormats, md) {
			formats++
		}
	}
	if events == 0 {
		return on, 0 // no events, of which the format is the format
	}
	e, err := vt.NewMouseEncoder()
	if err != nil {
		return on, 0
	}
	defer e.Free()
	// Cells of 10 by 10 pixels, 300 of them across: X10's coordinates go
	// up to 223, past which UTF-8's take two bytes.
	sends := func(pressed bool, action vt.MouseAction, button int, x float32) []byte {
		e.Sync(term, 3000, 100, 10, 10, 0, 0, pressed)
		return e.Encode(action, button, 0, x, 5)
	}
	var event vt.Mode
	switch {
	case len(sends(false, vt.MouseMotion, vt.ButtonNone, 5)) > 0:
		event = 1003
	case len(sends(true, vt.MouseMotion, vt.ButtonLeft, 15)) > 0:
		event = 1002
	case len(sends(false, vt.MouseRelease, vt.ButtonLeft, 5)) > 0:
		event = 1000
	case len(sends(false, vt.MousePress, vt.ButtonLeft, 5)) > 0:
		event = 9
	}
	on = moveLast(on, event, mouseEvents)
	if event == 0 {
		return on, mouseEventsOn(on)
	}
	if formats == 0 {
		return on, 0
	}
	var format vt.Mode
	switch b := sends(false, vt.MousePress, vt.ButtonLeft, 1505); {
	case bytes.HasPrefix(b, []byte("\x1b[<")):
		format = 1006
		if bytes.Contains(b, []byte(";1505;")) {
			format = 1016
		}
	case bytes.HasPrefix(b, []byte("\x1b[M")):
		if len(b) > 6 {
			format = 1005
		}
	case len(b) > 0:
		format = 1015
	}
	on = moveLast(on, format, mouseFormats)
	if format == 0 {
		for _, md := range on {
			if slices.Contains(mouseFormats, md) {
				off = md
			}
		}
	}
	return on, off
}

// moveLast moves md to the end of the modes on, when it's on, or else
// none of the setting's modes.
func moveLast(on []vt.Mode, md vt.Mode, setting []vt.Mode) []vt.Mode {
	if md == 0 {
		return on
	}
	idx := slices.Index(on, md)
	if idx < 0 {
		return on
	}
	copy(on[idx:], on[idx+1:])
	on[len(on)-1] = md
	return on
}

// mouseEventsOn returns a mouse's event mode among those on.
func mouseEventsOn(on []vt.Mode) vt.Mode {
	for _, md := range on {
		if slices.Contains(mouseEvents, md) {
			return md
		}
	}
	return 0
}

const hexDigits = "0123456789abcdef"

func appendRGBHex(dst []byte, c vt.RGB) []byte {
	return append(dst,
		hexDigits[c.R>>4], hexDigits[c.R&0xf], '/',
		hexDigits[c.G>>4], hexDigits[c.G&0xf], '/',
		hexDigits[c.B>>4], hexDigits[c.B&0xf],
	)
}

// appendProgramColors appends the sequences that set the colors programs set
// (OSC 4, 10, 11, 12) and reset the others, which the other terminal's
// own defaults then color.
func appendProgramColors(dst []byte, term *vt.Terminal) []byte {
	set, def := term.Colors(false), term.Colors(true)
	appendColor := func(code string, c, d vt.RGB, has, dhas bool) {
		if has && (!dhas || c != d) {
			dst = append(dst, "\x1b]"...)
			dst = append(dst, code...)
			dst = append(dst, ";rgb:"...)
			dst = appendRGBHex(dst, c)
			dst = append(dst, "\x1b\\"...)
		} else {
			dst = append(dst, "\x1b]1"...)
			dst = append(dst, code...)
			dst = append(dst, "\x1b\\"...)
		}
	}
	appendColor("10", set.Foreground, def.Foreground, set.HasForeground, def.HasForeground)
	appendColor("11", set.Background, def.Background, set.HasBackground, def.HasBackground)
	appendColor("12", set.Cursor, def.Cursor, set.HasCursor, def.HasCursor)
	dst = append(dst, "\x1b]104\x1b\\"...)
	for i := range set.Palette {
		if set.Palette[i] != def.Palette[i] {
			dst = append(dst, "\x1b]4;"...)
			dst = strconv.AppendInt(dst, int64(i), 10)
			dst = append(dst, ";rgb:"...)
			dst = appendRGBHex(dst, set.Palette[i])
			dst = append(dst, "\x1b\\"...)
		}
	}
	return dst
}

// state sets the cursor, the modes and the title, where they changed, and
// passes on programs' uses of the clipboard.
func (m *Mirror) state(out *bytes.Buffer, c vt.Cursor) {
	t := m.t
	term := t.term
	modes := m.modesBuf[:0]
	var onBuf [32]vt.Mode
	on := onBuf[:0]
	for _, md := range mirroredModes {
		if term.Mode(md) {
			on = append(on, md)
		} else {
			modes = append(modes, "\x1b[?"...)
			modes = strconv.AppendInt(modes, int64(md), 10)
			modes = append(modes, 'l')
		}
	}
	on, off := mouseLast(term, on)
	for _, md := range on {
		modes = append(modes, "\x1b[?"...)
		modes = strconv.AppendInt(modes, int64(md), 10)
		modes = append(modes, 'h')
	}
	if off != 0 {
		modes = append(modes, "\x1b[?"...)
		modes = strconv.AppendInt(modes, int64(off), 10)
		modes = append(modes, 'l')
	}
	mok := int64(1)
	if term.ModifyOtherKeys() {
		mok = 2
	}
	modes = append(modes, "\x1b[="...)
	modes = strconv.AppendInt(modes, int64(term.KittyKeyboardFlags()), 10)
	modes = append(modes, ";1u\x1b[>4;"...)
	modes = strconv.AppendInt(modes, mok, 10)
	modes = append(modes, 'm')
	if shape := term.MouseShape(); shape >= 0 && shape < len(shapeNames) {
		modes = append(modes, "\x1b]22;"...)
		modes = append(modes, shapeNames[shape]...)
		modes = append(modes, "\x1b\\"...)
	}
	if capture, set := term.MouseShiftCapture(); set {
		m.shiftSet = true
		if capture {
			modes = append(modes, "\x1b[>1s"...)
		} else {
			modes = append(modes, "\x1b[>0s"...)
		}
	}
	m.modesBuf = modes
	if !bytes.Equal(modes, m.modes) {
		out.Write(modes)
		m.modes = append(m.modes[:0], modes...)
	}
	m.colorsBuf = appendProgramColors(m.colorsBuf[:0], term)
	if !bytes.Equal(m.colorsBuf, m.colors) {
		out.Write(m.colorsBuf)
		m.colors = append(m.colors[:0], m.colorsBuf...)
	}
	m.titleBuf = term.AppendTitle(m.titleBuf[:0])
	if !bytes.Equal(m.titleBuf, m.title) {
		out.WriteString("\x1b]2;")
		out.Write(m.titleBuf)
		out.WriteString("\x1b\\")
		m.title = append(m.title[:0], m.titleBuf...)
	}
	for _, text := range m.clipOut {
		out.WriteString("\x1b]52;c;")
		out.WriteString(base64.StdEncoding.EncodeToString([]byte(text)))
		out.WriteString("\x1b\\")
	}
	m.clipOut = nil
	x, y := term.Cursor()
	// A cursor as this terminal's options make it, which programs left
	// alone or reset, is the default of the other terminal too (DECSCUSR
	// 0), which takes its own options': a client's Cursor shows.
	shape := 0
	if c.Style != vtCursor(t.opts.Cursor) || c.Blinking {
		switch c.Style {
		case vt.CursorUnderline:
			shape = 4
		case vt.CursorBar:
			shape = 6
		default:
			shape = 2
		}
		if c.Blinking {
			shape--
		}
	}
	visible := byte('l')
	if c.Visible {
		visible = 'h'
	}
	var curBuf [48]byte
	cur := curBuf[:0]
	cur = append(cur, "\x1b[0m\x1b["...)
	cur = strconv.AppendInt(cur, int64(y+1), 10)
	cur = append(cur, ';')
	cur = strconv.AppendInt(cur, int64(x+1), 10)
	cur = append(cur, "H\x1b[?25"...)
	cur = append(cur, visible)
	cur = append(cur, "\x1b["...)
	cur = strconv.AppendInt(cur, int64(shape), 10)
	cur = append(cur, " q"...)
	// After rows, the cursor goes back, though it did not move.
	if !bytes.Equal(cur, m.cursor) || out.Len() > 0 {
		out.Write(cur)
		m.cursor = append(m.cursor[:0], cur...)
	}
}

// shapeNames are the pointer shapes of OSC 22, in Ghostty's order.
var shapeNames = []string{"default", "context-menu", "help", "pointer", "progress", "wait", "cell", "crosshair",
	"text", "vertical-text", "alias", "copy", "move", "no-drop", "not-allowed", "grab", "grabbing", "all-scroll",
	"col-resize", "row-resize", "n-resize", "e-resize", "s-resize", "w-resize", "ne-resize", "nw-resize",
	"se-resize", "sw-resize", "ew-resize", "ns-resize", "nesw-resize", "nwse-resize", "zoom-in", "zoom-out"}

// History returns what the terminal shows as rows of VT sequences, for a
// terminal that takes the session over, as after the program that wrote
// them ended: the scrollback and the screen down to the cursor's row, or
// to the last row with something on it when that is above, without the
// cursor and the modes. Fed to a terminal of the same width, it leaves the
// cursor below what it shows, for the next program to start under it, not
// over it. A full-screen program's screen has no history: History returns
// nothing while the alternate screen shows.
func (t *Terminal) History() []byte {
	t.rsMu.Lock()
	defer t.rsMu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	term := t.term
	if term == nil || term.AltScreen() {
		return nil
	}
	rs := t.rs
	if rs == nil || t.held {
		var err error
		rs, err = vt.NewRenderState()
		if err != nil {
			return nil
		}
		defer rs.Free()
	}
	cols, rows := term.Size()
	sb := term.ScrollbackRows()
	var reader lineReader
	lines := readLines(term, rs, &reader, nil, 0, sb+rows)
	_, y := term.Cursor()
	end := min(sb+y, len(lines)-1) // the last line, down to the cursor's
	for end >= 0 && lines[end].end == 0 {
		end--
	}
	var out bytes.Buffer
	for i, l := range lines[:end+1] {
		out.Write(l.vt)
		out.WriteString("\x1b[0m")
		if l.wrap && i < end {
			// Soft wrapped: on to the last column, for the next row to wrap.
			to := cols
			if l.spacerHead && lines[i+1].startsWide {
				to--
			}
			if l.end < to {
				writeSpaces(&out, to-l.end)
			}
			continue
		}
		out.WriteString("\r\n")
	}
	return out.Bytes()
}
