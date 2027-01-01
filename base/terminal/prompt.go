package terminal

import (
	"bytes"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// CommandMarkKind identifies an OSC 133 shell integration boundary.
type CommandMarkKind uint8

const (
	// CommandPromptStart marks the start of a shell prompt (OSC 133;A).
	CommandPromptStart CommandMarkKind = iota + 1
	// CommandInputStart marks the start of command input after the prompt (OSC 133;B).
	CommandInputStart
	// CommandOutputStart marks the start of command execution and output (OSC 133;C).
	CommandOutputStart
	// CommandEnd marks the end of a command, with its exit status when reported (OSC 133;D).
	CommandEnd
)

// CommandID identifies a command block of a Terminal: a prompt, the command
// entered at it and its output. The terminal never uses one again; 0 is none.
//
// It lasts while the row the prompt starts on is on the screen or in the
// scrollback, through scrolling, reflow and the alternate screen, and a prompt
// drawn again on its row keeps it. It ends when that row is trimmed, cleared,
// deleted or reset, or scrolls within left and right margins. A prompt that
// follows text on its line has no mark while a reflow keeps it on that text's
// row, and none after another prompt is drawn there.
type CommandID uint64

// CommandMark is an OSC 133 prompt or command boundary reported by the shell.
type CommandMark struct {
	// ID is the mark's command block, 0 when the shell reported no prompt
	// start before it, or none since the terminal was reset.
	ID CommandID
	// Kind is the OSC 133 boundary (prompt start, input start, output start, or command end).
	Kind CommandMarkKind
	// Command is the command text when available: from OSC 133;C's cmdline
	// parameter or captured from the marked input cells between B and C.
	// Populated on CommandOutputStart and carried to CommandEnd.
	Command string
	// ExitCode is the command's exit status from OSC 133;D when HasExitCode is true.
	ExitCode    int
	HasExitCode bool
	// Row is the 0-based row in the screen and scrollback where the mark sits.
	Row int
}

// refBlocks is how many command blocks, the newest, have a reference that
// follows their row. A reflow takes time by the rows times the references.
const refBlocks = 1024

// commandBlock is a prompt and the command entered at it.
type commandBlock struct {
	mark CommandMark
	// primary is false for a row another variant of OSC 133;A, such as a
	// right prompt's (k=r), made a prompt's, which is not a command's.
	primary bool
	ref     vt.TrackedRef // follows its first row, of a block in commandTracker.blocks

	// Of a block in commandTracker.past: how many rows it has down to the
	// next block's first, and how many of them start a prompt.
	rows, prompts int
}

// commandTracker tracks the command blocks of a Terminal; guarded by Terminal.mu.
type commandTracker struct {
	blocks []*commandBlock // the refBlocks lowest ones, from the top down
	// past are the blocks before them. Their rows are in the scrollback,
	// where rows only go from the top or are reflowed, so they are found by
	// how far above blocks[0] they are, counted again after a reflow.
	past     []*commandBlock
	pastRows int // from past[0] to blocks[0]
	pastCols int // the columns the rows of past are counted for

	lastID   CommandID
	active   *commandBlock // the newest primary one
	inputRow int
	hasInput bool

	rows []int // reused by moveRows
}

// untrack frees the reference of a block that is dropped.
func (t *Terminal) untrack(b *commandBlock) {
	t.term.UntrackRow(b.ref)
	b.ref = 0
}

// clearMarks drops every block, as the terminal is reset or freed, and what the
// shell reported of a command.
func (t *Terminal) clearMarks() {
	for _, b := range t.marks.blocks {
		t.untrack(b)
	}
	t.marks = commandTracker{lastID: t.marks.lastID}
}

// startBlock adds the block of the prompt that starts on row, unless it is the
// active one, redrawn; the primary screen is active and Terminal.mu is held.
func (t *Terminal) startBlock(row int, primary bool) *commandBlock {
	tr := &t.marks
	t.dropGone()
	screen := t.term.ScrollbackRows()
	at := len(tr.blocks) // before the blocks below row, when a program moved the cursor up
	var redrawn *commandBlock
	for n, b := range slices.Backward(tr.blocks) {
		y, ok := t.term.TrackedRow(b.ref)
		if ok && y < screen {
			break
		}
		if ok && y == row && (!primary || b == tr.active && b.mark.Kind <= CommandInputStart) {
			redrawn = b
			continue
		}
		// One on an erased row must not come back with what is drawn there,
		// nor may one a reflow joined to the row have the new prompt's place.
		if !ok || y == row || !t.startsPrompt(y) {
			t.untrack(b)
			tr.blocks = slices.Delete(tr.blocks, n, n+1)
			at--
		} else if y > row {
			at = n
		}
	}
	if redrawn != nil {
		if x, _, _ := t.term.TrackedCell(redrawn.ref); x > 0 && primary {
			t.untrack(redrawn)
			redrawn.ref = t.term.TrackRow(row)
		}
		return redrawn
	}
	if len(tr.blocks) == 0 {
		tr.past, tr.pastRows = nil, 0
	}
	b := &commandBlock{primary: primary, ref: t.term.TrackRow(row)}
	tr.blocks = slices.Insert(tr.blocks, at, b)
	for len(tr.blocks) > refBlocks && t.passBlock() {
	}
	return b
}

func (t *Terminal) startsPrompt(y int) bool {
	p, _ := t.term.ScreenRowInfo(y)
	return p == vt.PromptStart
}

// moveRows takes the blocks along as write, output, moves rows of the screen as
// m tells, which their references do not follow, and drops those whose rows are
// lost. Terminal.mu is held.
func (t *Terminal) moveRows(m vt.RowMove, write func()) {
	tr := &t.marks
	first, rows := len(tr.blocks), tr.rows[:0] // the blocks from m.Top down, and their rows on the screen
	for ; first > 0; first-- {
		ref := tr.blocks[first-1].ref
		x, y, ok := t.term.TrackedScreenCell(ref)
		if !ok {
			if _, scrolled := t.term.TrackedRow(ref); scrolled {
				break
			}
			y = -1 // gone
		} else if y < m.Top {
			break
		} else if x > 0 {
			tr.blocks[first-1].ref = 0 // joined to another's row, which is what moves
			tr.blocks[first-1] = &commandBlock{ref: ref}
		}
		rows = append(rows, y)
	}
	tr.rows = rows
	write()
	if len(rows) == 0 {
		return
	}
	slices.Reverse(rows)
	move := func(b *commandBlock, y int) {
		t.untrack(b)
		b.ref = t.term.TrackScreenRow(y)
	}
	if m.By == 0 && !m.Scrollback && !m.Partial {
		// The references follow, but for those of the rows that are lost,
		// which stay at the top or a row above it.
		lost := !t.startsPrompt(t.term.ScrollbackRows() + m.Top)
		next, before := -1, -1 // the row of the block after, now and before
		for i, b := range slices.Backward(tr.blocks[first:]) {
			y := rows[i]
			if y < m.Top || y > m.Bottom {
				continue
			}
			was := y
			_, y, _ = t.term.TrackedScreenCell(b.ref)
			// Another prompt that came to the top took this one's place.
			lost = lost || y == m.Top && next == y && before != was
			next, before = y, was
			if rows[i] = y; y < m.Top || y == m.Top && lost {
				rows[i] = -1
			}
		}
	}
	left := tr.blocks[:first]
	for i, b := range tr.blocks[first:] {
		y := rows[i]
		switch {
		case y < 0:
			t.untrack(b)
			continue
		case y > m.Bottom:
			if m.Scrollback {
				move(b, y)
			}
		case m.Partial:
			// Part of the prompt went, but its row is still marked.
			b = &commandBlock{ref: b.ref}
			tr.blocks[first+i].ref = 0
		case m.By != 0 && !m.Scrollback:
			if y += m.By; y < m.Top || y > m.Bottom {
				t.untrack(b)
				continue
			}
			move(b, y)
		}
		left = append(left, b)
	}
	clear(tr.blocks[len(left):])
	tr.blocks = left
}

// dropGone drops the oldest blocks, whose rows the terminal no longer has, and
// finds the rows of tr.past.
func (t *Terminal) dropGone() {
	tr := &t.marks
	first := -1
	for len(tr.blocks) > 0 {
		if y, ok := t.term.TrackedRow(tr.blocks[0].ref); ok {
			first = y
			break
		}
		t.untrack(tr.blocks[0])
		tr.blocks = tr.blocks[1:]
		tr.past, tr.pastRows = nil, 0
	}
	if first < 0 || len(tr.past) == 0 {
		tr.past, tr.pastRows = nil, 0
		return
	}
	if cols, _ := t.term.Size(); cols != tr.pastCols {
		tr.pastCols, tr.pastRows = cols, 0
		next, y := first, first
		for i, b := range slices.Backward(tr.past) {
			for left := b.prompts; left > 0; {
				if y--; y < 0 {
					tr.past = tr.past[i+1:]
					return
				}
				if t.startsPrompt(y) {
					left--
				}
			}
			b.rows = next - y
			tr.pastRows += b.rows
			next = y
		}
	}
	for len(tr.past) > 0 && tr.pastRows > first {
		tr.pastRows -= tr.past[0].rows
		tr.past = tr.past[1:]
	}
}

// passBlock moves the oldest of tr.blocks to tr.past, and reports whether it
// did: only the rows of the scrollback stay as they are. A prompt right after a
// soft-wrapped row, which a reflow joins, makes the rows that start a prompt
// uncertain, so that the blocks up to it are dropped instead.
func (t *Terminal) passBlock() bool {
	tr := &t.marks
	b := tr.blocks[0]
	y, _ := t.term.TrackedRow(b.ref)
	next, ok := t.term.TrackedRow(tr.blocks[1].ref)
	if !ok || next > t.term.ScrollbackRows() {
		return false
	}
	erased := !t.startsPrompt(y)
	b.rows, b.prompts = next-y, 0
	_, wraps := t.term.ScreenRowInfo(max(y-1, 0))
	joined := false
	for ; y < next; y++ {
		p, wrap := t.term.ScreenRowInfo(y)
		if p == vt.PromptStart {
			b.prompts++
			joined = joined || wraps
		}
		wraps = wrap
	}
	switch n := len(tr.past); {
	case joined || wraps:
		tr.past, tr.pastRows = nil, 0
	case !erased:
		if n == 0 {
			tr.pastCols, _ = t.term.Size()
		}
		tr.past = append(tr.past, b)
		tr.pastRows += b.rows
	case n > 0:
		tr.past[n-1].rows += b.rows
		tr.past[n-1].prompts += b.prompts
		tr.pastRows += b.rows
	}
	t.untrack(b)
	tr.blocks = tr.blocks[1:]
	return true
}

// commandBlocks calls f with each block the terminal still has and its first row,
// from the top down, until f returns false. Terminal.mu is held.
func (t *Terminal) commandBlocks(f func(b *commandBlock, row int) bool) {
	if t.term == nil || t.term.AltScreen() {
		return
	}
	tr := &t.marks
	t.dropGone()
	if len(tr.past) > 0 {
		first, _ := t.term.TrackedRow(tr.blocks[0].ref)
		y := first - tr.pastRows
		for _, b := range tr.past {
			if !f(b, y) {
				return
			}
			y += b.rows
		}
	}
	last := -1
	for _, b := range tr.blocks {
		// A reflow may join a prompt to the row above, which it does not start.
		x, y, ok := t.term.TrackedCell(b.ref)
		if ok && x == 0 && y != last && t.startsPrompt(y) {
			if last = y; !f(b, y) {
				return
			}
		}
	}
}

// handleSemanticPrompt records an OSC 133 boundary during vt.Terminal.Write; Terminal.mu is held.
func (t *Terminal) handleSemanticPrompt(sp vt.SemanticPrompt) {
	if t.term == nil || t.term.AltScreen() {
		return
	}
	_, y := t.term.Cursor()
	row := t.term.ScrollbackRows() + y
	tr := &t.marks
	var id CommandID
	if tr.active != nil {
		id = tr.active.mark.ID
	}
	switch sp.Kind {
	case vt.SemanticPromptStart:
		if sp.PromptKind != vt.SemanticPromptPrimary {
			if t.startsPrompt(row) {
				t.startBlock(row, false)
			}
			return
		}
		b := t.startBlock(row, true)
		if b.mark.ID == 0 {
			tr.lastID++
			b.mark.ID = tr.lastID
		}
		b.mark = CommandMark{ID: b.mark.ID, Kind: CommandPromptStart, Row: row}
		tr.active, tr.hasInput = b, false
		t.events.marks = append(t.events.marks, b.mark)
	case vt.SemanticInputStart:
		if !tr.hasInput {
			tr.inputRow = row
			tr.hasInput = true
		}
		if tr.active != nil {
			tr.active.mark.Kind = CommandInputStart
		}
		t.events.marks = append(t.events.marks, CommandMark{ID: id, Kind: CommandInputStart, Row: row})
	case vt.SemanticOutputStart:
		cmd := sp.Command
		if cmd == "" && tr.hasInput {
			if tr.active == nil {
				cmd = t.extractCommandInput(tr.inputRow, row)
			} else if start, ok := t.term.TrackedRow(tr.active.ref); ok {
				end := row
				for _, b := range slices.Backward(tr.blocks) {
					if b == tr.active {
						break
					}
					if y, ok := t.term.TrackedRow(b.ref); ok && b.primary {
						end = min(end, y-1) // an older prompt below
					}
				}
				cmd = t.extractCommandInput(start, end)
			}
		}
		tr.hasInput = false
		if tr.active != nil {
			tr.active.mark.Kind = CommandOutputStart
			tr.active.mark.Command = cmd
		}
		t.events.marks = append(t.events.marks, CommandMark{ID: id, Kind: CommandOutputStart, Command: cmd, Row: row})
	case vt.SemanticCommandEnd:
		cmd := sp.Command
		if cmd == "" && tr.active != nil {
			cmd = tr.active.mark.Command
		}
		tr.hasInput = false
		if tr.active != nil {
			m := &tr.active.mark
			m.Kind, m.Command, m.ExitCode, m.HasExitCode = CommandEnd, cmd, sp.ExitCode, sp.HasExitCode
		}
		t.events.marks = append(t.events.marks, CommandMark{
			ID:          id,
			Kind:        CommandEnd,
			Command:     cmd,
			ExitCode:    sp.ExitCode,
			HasExitCode: sp.HasExitCode,
			Row:         row,
		})
	}
}

// extractCommandInput reads cells marked as OSC 133 input across startRow..endRow,
// joining soft-wrapped rows and keeping explicit newlines; Terminal.mu is held.
func (t *Terminal) extractCommandInput(startRow, endRow int) string {
	if t.term == nil {
		return ""
	}
	_, rows := t.term.Size()
	total := t.term.ScrollbackRows() + rows
	if total == 0 {
		return ""
	}
	endRow = min(max(endRow, 0), total-1)
	if startRow < 0 || startRow > endRow {
		startRow = endRow
		for startRow > 0 && endRow-startRow < 64 {
			if p, _ := t.term.ScreenRowInfo(startRow); p == vt.PromptStart {
				break
			}
			startRow--
		}
	}
	var b strings.Builder
	var line strings.Builder
	prevWrap := false
	wroteAny := false
	for y := startRow; y <= endRow; y++ {
		_, wrap := t.term.ScreenRowInfo(y)
		text, cols := t.term.ScreenRowText(y)
		line.Reset()
		lastCol := -1
		lastInput := false
		for i, r := range text {
			col := cols[i]
			if col != lastCol {
				lastCol = col
				ref, ok := t.term.ScreenCellAt(col, y)
				lastInput = ok && t.term.CellIsInput(ref)
			}
			if lastInput {
				line.WriteRune(r)
			}
		}
		s := line.String()
		if !wrap {
			s = strings.TrimRight(s, " ")
		}
		if s != "" {
			if wroteAny && !prevWrap {
				b.WriteByte('\n')
			}
			b.WriteString(s)
			wroteAny = true
		}
		prevWrap = wrap
	}
	return strings.TrimRight(b.String(), " \n")
}

// commandMarks is CommandMarks with Terminal.mu held.
func (t *Terminal) commandMarks() []CommandMark {
	var marks []CommandMark
	t.commandBlocks(func(b *commandBlock, row int) bool {
		if b.primary {
			m := b.mark
			m.Row = row
			marks = append(marks, m)
		}
		return true
	})
	return marks
}

// hasAuxBlock reports whether a row that starts a prompt is not a command's.
func (tr *commandTracker) hasAuxBlock() bool {
	aux := func(b *commandBlock) bool { return !b.primary }
	return slices.ContainsFunc(tr.blocks, aux) || slices.ContainsFunc(tr.past, aux)
}

// CommandMarks returns the OSC 133 command marks currently present in the scrollback
// and screen, from the top down, with their live row positions, command text and exit
// status when available. It returns nil while the alternate screen is active.
func (t *Terminal) CommandMarks() []CommandMark {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.commandMarks()
}

// PreviousCommandMark scrolls the viewport up to the previous OSC 133 command
// prompt mark in the scrollback. It reports whether the viewport moved.
func (t *Terminal) PreviousCommandMark() bool {
	return t.jumpCommandMark(-1)
}

// NextCommandMark scrolls the viewport down to the next OSC 133 command
// prompt mark in the scrollback. It reports whether the viewport moved.
func (t *Terminal) NextCommandMark() bool {
	return t.jumpCommandMark(1)
}

func (t *Terminal) jumpCommandMark(dir int) bool {
	t.mu.Lock()
	if t.term == nil || t.term.AltScreen() {
		t.mu.Unlock()
		return false
	}
	sb := t.term.Scrollbar()
	total := int(sb.Total)
	offset := int(sb.Offset)
	maxOffset := max(total-int(sb.Len), 0)
	moved := false
	if t.marks.hasAuxBlock() {
		marks := t.commandMarks()
		if dir < 0 {
			for _, mark := range slices.Backward(marks) {
				if mark.Row < offset {
					t.term.ScrollToRow(mark.Row)
					moved = true
					break
				}
			}
		} else if offset < maxOffset {
			for _, m := range marks {
				if m.Row > offset {
					if m.Row >= maxOffset {
						t.term.ScrollToBottom()
					} else {
						t.term.ScrollToRow(m.Row)
					}
					moved = true
					break
				}
			}
		}
	} else if dir < 0 {
		for y := min(offset-1, total-1); y >= 0; y-- {
			if p, _ := t.term.ScreenRowInfo(y); p == vt.PromptStart {
				t.term.ScrollToRow(y)
				moved = true
				break
			}
		}
	} else if offset < maxOffset {
		for y := offset + 1; y < total; y++ {
			if p, _ := t.term.ScreenRowInfo(y); p == vt.PromptStart {
				if y >= maxOffset {
					t.term.ScrollToBottom()
				} else {
					t.term.ScrollToRow(y)
				}
				moved = true
				break
			}
		}
	}
	t.mu.Unlock()
	if moved {
		t.redraw()
	}
	return moved
}

// promptDistance counts editable graphemes in the current logical input line, ignoring prompt prefixes and the spacer cells of wide characters. The cursor may sit just after its last printed input cell. Terminal.mu is held.
func (t *Terminal) promptDistance(col, row int) (int, bool) {
	if t.term == nil || !t.term.AtBottom() || !t.term.CursorInInput() {
		return 0, false
	}
	if ref, ok := t.term.CellAt(col, row); ok && col > 0 && t.term.CellWide(ref) == vt.SpacerTail {
		col--
	}
	x, y := t.term.Cursor()
	_, rows := t.term.Size()
	first, last := y, y
	for first > 0 {
		kind, _ := t.term.Row(first)
		_, wrap := t.term.Row(first - 1)
		if kind != vt.PromptContinuation || !wrap {
			break
		}
		first--
	}
	for last+1 < rows {
		_, wrap := t.term.Row(last)
		kind, _ := t.term.Row(last + 1)
		if !wrap || kind != vt.PromptContinuation {
			break
		}
		last++
	}
	if row < first || row > last {
		return 0, false
	}
	var input []gridCell
	for line := first; line <= last; line++ {
		_, cols := t.term.RowText(line)
		previous := -1
		for _, cell := range cols {
			if cell == previous {
				continue
			}
			previous = cell
			ref, ok := t.term.CellAt(cell, line)
			if ok && t.term.CellIsInput(ref) {
				input = append(input, gridCell{cell, line})
			}
		}
	}
	before := func(a, b gridCell) bool { return a.y < b.y || a.y == b.y && a.x < b.x }
	index := func(at gridCell) int {
		i := 0
		for i < len(input) && before(input[i], at) {
			i++
		}
		return i
	}
	return index(gridCell{col, row}) - index(gridCell{x, y}), true
}

// movePrompt sends ordinary cursor keys, encoded in the program's active key modes, as one contiguous input. The release rechecks the prompt because output may have ended input or replaced the prompt since the press.
func (v *view) movePrompt(col, row int) {
	t := v.t
	if t == nil {
		return
	}
	var dropped bool
	defer func() {
		if dropped {
			t.notifyInputDropped()
		}
	}()
	t.mu.Lock()
	defer t.redraw()
	defer t.mu.Unlock()
	distance, ok := t.promptDistance(col, row)
	if !ok || distance == 0 {
		return
	}
	if v.keys == nil {
		var err error
		v.keys, err = vt.NewKeyEncoder()
		if err != nil {
			return
		}
	}
	key := vt.KeyArrowRight
	if distance < 0 {
		key = vt.KeyArrowLeft
		distance = -distance
	}
	v.keys.Sync(t.term, false)
	data := v.keys.Encode(vt.KeyEvent{Action: vt.KeyPress, Key: key})
	if len(data) > 0 {
		res := t.in.pushKind(bytes.Repeat(data, distance), inputNormal)
		if res == pushRefused {
			dropped = true
		} else if res == pushAccepted {
			t.term.SetSelection(nil)
		}
	}
}

// promptCell excludes padding and points beyond the viewport instead of clamping an outside release onto an edge cell.
func (v *view) promptCell(p core.Point) (col, row int, inside bool) {
	x, y := float32(p.X), float32(float64(p.Y)-v.scrollY)
	if x < v.padX || y < v.padY || x >= v.padX+float32(v.cols)*v.cellW || y >= v.padY+float32(v.rows)*v.cellH {
		return 0, 0, false
	}
	col, row, _, _ = v.cellAt(p)
	return col, row, true
}
