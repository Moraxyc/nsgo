package richeditor

import (
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base/internal/editsink"
	"github.com/nsgo-dev/nsgo/core"
)

var nextCompositionID atomic.Uint64

const (
	edgeTick         = 16 * time.Millisecond
	edgeZone         = 16.0
	edgeMin, edgeMax = 12.0, 64.0
	edgeRamp         = 80.0
)

// pressState is a drag's: where it started and by what unit, 0 while no
// press selects, such as one a plugin took.
type pressState struct {
	dragging bool
	unit     int
	anchor   int
	// from and to are what the press selected, for a drag by words or
	// blocks.
	from, to int
	// node says the press selected the node from from to to, which stays
	// selected until the pointer gets past it.
	node bool
	last core.Point
	// mod held, a drag across blocks covers them whole on release.
	mod bool
}

// sinkView is the invisible input at the caret that takes typing and input
// methods, as the code Editor's.
func (v *rv) sinkView() core.Node {
	clear := core.RGBA(0xffffff, 0)
	field := core.Input{Ref: v.sinkRef, Label: v.p.Label, AutoFocus: v.p.AutoFocus, AutoCapitalize: v.p.AutoCapitalize, NoAutoCorrect: v.p.NoAutoCorrect, InputAccessoryViewID: v.p.InputAccessoryViewID, ReturnKeyType: v.p.ReturnKeyType, ReturnKeyTypeFunc: v.p.ReturnKeyTypeFunc, Value: v.sink.Get, HideCaret: true,
		PasteBehavior: core.PasteReport, SubmitBehavior: core.SubmitBehaviorSubmit,
		IOS:          core.IOSInputProps{HistoryActions: v.historyActions},
		ReadonlyFunc: func() bool { v.rev.Get(); return !v.s.Editable() },
		OnPaste:      v.pasted, OnEditAction: v.editAction, OnTextCommand: v.textCommand, OnChange: v.sinkChanged,
		OnSubmit: func(string) {
			v.s.HandleKey("Enter")
		},
		// A Backspace at the sink's start deletes nothing there: the
		// document takes it, joining or lifting the block.
		OnKeyPress: func(key string) {
			if editsink.ShouldForwardBackspace(key, v.composing.GetUntracked(), v.sinkSel) {
				v.s.HandleKey("Backspace")
			}
		},
		OnSelectionChange: v.sinkMoved,
		OnCaretDrag:       v.caretDragged,
		OnCompositionChange: func(c core.Composition) {
			v.resettingComposition = false
			if c.Composing && c.Text != "" {
				if v.composing.GetUntracked() == "" && c.Replacement != nil {
					v.compReplacement = v.markedReplacement(*c.Replacement)
				}
				v.setComposition(c.Text, c.Selection, c.HasSelection, c.Clauses)
				v.notifyCurrentComposition()
				return
			}
			if v.composing.GetUntracked() == "" {
				return
			}
			replacement := v.compReplacement
			v.setComposition("", core.TextRange{}, false, nil)
			v.flushSink(true, replacement)
			v.notifyCompositionEnded()
		},
		OnFocus: func() {
			v.focused.Set(true)
			v.syncSink()
			if v.p.OnFocus != nil {
				v.p.OnFocus()
			}
		},
		OnBlur: func() {
			v.focused.Set(false)
			v.closeEditMenu()
			v.notifyCompositionEnded()
			v.clearSink()
			if v.p.OnBlur != nil {
				v.p.OnBlur()
			}
		},
		StyleFunc: func() core.Style {
			v.rev.Get()
			v.geo.Get()
			v.composing.Get()
			v.compRev.Get()
			st := v.s.State()
			r, ok := v.caretAt(st.Selection.Head())
			if !ok {
				if pos, found := nonTextHead(st.Doc, st.Selection, 1, false); found {
					r, _ = v.caretAt(pos)
				}
			}
			y := core.Points(r.Y) - v.scrollY.Get()
			caretStyle := v.looks.Get().Caret
			caret := caretStyle.Background
			if caret.IsDeferred() || caret&0xff == 0 {
				caret = 0
			}
			return core.Style{Position: core.Absolute, Left: core.Pt(core.Points(r.X)), Top: core.Pt(max(y, 0)), Width: core.Pt(1), Height: core.Pt(core.Points(max(r.Height, 1))),
				PhysicalEdges: core.PhysicalEdges{Inset: core.SideLeft | core.SideRight},
				Overflow:      core.Hidden,
				Color:         clear, Background: clear, SelectionColor: clear, CaretColor: caret, Padding: core.Edges{}, BorderWidth: 0}
		}}
	if v.access != nil {
		field.AccessibilityDocument = v.accessibleDocument
		if field.Label == "" {
			field.Label = v.p.Placeholder
			field.LabelFunc = v.p.PlaceholderFunc
		}
	}
	return field
}

func (v *rv) historyActions() core.EditAction {
	v.rev.Get()
	var actions core.EditAction
	if v.s.Can(Undo) {
		actions |= core.EditUndo
	}
	if v.s.Can(Redo) {
		actions |= core.EditRedo
	}
	return actions
}

func (v *rv) pasted(p core.PasteEvent) {
	if v.p.OnPaste != nil && v.p.OnPaste(p) {
		return
	}
	if len(p.Files) > 0 || len(p.URIs) > 0 {
		if v.p.OnPasteFiles != nil {
			paths := slices.Clone(p.URIs)
			for _, f := range p.Files {
				paths = append(paths, f.Name)
			}
			v.p.OnPasteFiles(paths)
		}
		return
	}
	if v.s.Editable() && (p.Text != "" || p.HTML != "") {
		v.s.Paste(p.Text, p.HTML)
	}
}

func (v *rv) setComposing(text string) {
	v.setComposition(text, core.TextRange{}, false, nil)
}

func (v *rv) setComposition(text string, sel core.TextRange, hasSel bool, clauses []core.CompositionClause) {
	starts := v.composing.GetUntracked() == "" && text != ""
	// Not for clauses alone, which move no caret the user scrolled away from.
	moves := text != v.composing.GetUntracked() || hasSel != v.compHasSel || sel != v.compSel
	// Composing first: the sink keeps what the input method composes in
	// through the selection deletion or the block a gap cursor opens.
	replacement := v.compReplacement
	v.composing.Set(text)
	if text == "" {
		v.compSel, v.compHasSel, v.compClauses = core.TextRange{}, false, nil
		v.compReplacement = compositionReplacement{}
	} else {
		v.compSel = sel
		v.compHasSel = hasSel
		v.compClauses = slices.Clone(clauses)
	}
	v.compRev.Update(func(n int) int { return n + 1 })
	if starts {
		v.compID = nextCompositionID.Add(1)
		v.prepareComposition()
	}
	at := v.s.State().Selection.From()
	if replacement.to != 0 {
		at = replacement.from
	}
	if b := v.textblockAt(at); b != nil {
		v.buildText(b)
	}
	if moves {
		// What is composed is in no transaction to ask for it.
		v.scheduleReveal(revealReq{kind: revealHead, align: core.ScrollAlignNearest})
	}
}

func (v *rv) prepareComposition() {
	v.startingComposition = true
	defer func() { v.startingComposition = false }()
	if st := v.s.State(); v.s.Editable() && !st.Selection.Empty() {
		tr := CloseHistory(st.Tr().DeleteSelection().ScrollIntoView())
		tr.Origin = OriginInput
		tr.SetMeta(compositionID, v.compID)
		v.s.Dispatch(tr)
	}
	v.s.OpenGap()
}

func (v *rv) endCompositionForApp() {
	if v.composing.GetUntracked() == "" {
		return
	}
	v.resettingComposition = true
	v.composing.Set("")
	v.compSel, v.compHasSel, v.compClauses = core.TextRange{}, false, nil
	v.compReplacement = compositionReplacement{}
	v.compRev.Update(func(n int) int { return n + 1 })
	// Record what the platform currently holds so syncSink replaces it with the new document's window even if v.typed already matched the new text.
	v.typed = v.sink.GetUntracked()
	v.sinkRef.CommitComposition()
	v.notifyCompositionEnded()
}

func (v *rv) notifyCurrentComposition() {
	text := v.composing.GetUntracked()
	if text == "" {
		v.notifyCompositionEnded()
		return
	}
	v.compNotified = true
	if v.p.OnCompositionChange == nil {
		return
	}
	var replacement *core.TextRange
	if r := v.compReplacement.field; r.End > r.Start {
		replacement = &r
	}
	v.p.OnCompositionChange(core.Composition{
		Replacement:  replacement,
		Composing:    true,
		Text:         text,
		Selection:    v.compSel,
		HasSelection: v.compHasSel,
		Clauses:      slices.Clone(v.compClauses),
	})
}

func (v *rv) notifyCompositionEnded() {
	if !v.compNotified {
		return
	}
	v.compNotified = false
	if v.p.OnCompositionChange != nil {
		v.p.OnCompositionChange(core.Composition{})
	}
}

// sameCaretText reports whether the text around the caret in newDoc/newSel
// preserves what oldDoc/oldSel had (so an external edit elsewhere leaves an
// active composition alone, while clearing or replacing the text at the caret
// ends it).
func sameCaretText(oldDoc *Node, oldSel Selection, newDoc *Node, newSel Selection) bool {
	around := func(doc *Node, sel Selection) (before, after string, ok bool) {
		if doc == nil || sel == nil {
			return "", "", false
		}
		r := doc.Resolve(sel.Head())
		parent := r.Parent()
		if !parent.InlineContent() {
			return "", "", false
		}
		return parent.TextBetween(0, r.ParentOffset, "", "\ufffc"),
			parent.TextBetween(r.ParentOffset, parent.Content.Size, "", "\ufffc"),
			true
	}
	oldBefore, oldAfter, ok1 := around(oldDoc, oldSel)
	newBefore, newAfter, ok2 := around(newDoc, newSel)
	if !ok1 || !ok2 {
		return false
	}
	if oldBefore == "" && oldAfter == "" {
		return newBefore == "" && newAfter == ""
	}
	return strings.HasSuffix(newBefore, oldBefore) && strings.HasPrefix(newAfter, oldAfter)
}

func (v *rv) sinkChanged(text string) {
	if v.resettingComposition {
		return
	}
	v.sink.Set(text)
	if v.composing.GetUntracked() == "" {
		v.flushSink(false, compositionReplacement{})
	}
}

type compositionReplacement struct {
	field    core.TextRange
	from, to int
}

// A replacement belongs to the window the field held before it marked
// text. Neither endpoint may divide a surrogate pair or an inline object.
func (v *rv) markedReplacement(r core.TextRange) compositionReplacement {
	if !v.held || v.s.State().Doc != v.sinkDoc || v.typed != v.sinkText {
		return compositionReplacement{}
	}
	for _, at := range []int{r.Start, r.End} {
		if utf16Len(v.typed[:byteAt(v.typed, at)]) != at || v.sinkAt(v.sinkPos(at, false)) != at {
			return compositionReplacement{}
		}
	}
	from, to := v.sinkPos(r.Start, false), v.sinkPos(r.End, true)
	pos := v.s.State().Selection.FromPos()
	if from < pos.Start(pos.Depth) || to > pos.End(pos.Depth) {
		return compositionReplacement{}
	}
	return compositionReplacement{field: r, from: from, to: to}
}

// flushSink turns how the sink's text differs from what it held into
// typing: the commit of a composition is one transaction, tagged for the
// history. The change is the span between the texts' common start, which
// goes no further than the caret was, and their common end.
// Avoid resetting the sink mid-stream: programmatic replacement on a focused
// native input (e.g. UIKit inputDelegate textWillChange:/replaceRange:) aborts
// active iOS/iPadOS voice dictation and drops predictive-text revision context.
// The sink is set again only when the document stops matching it: the caret
// moving to another textblock, or a change that leaves the block's text
// other than the sink's.
func (v *rv) flushSink(composed bool, replacement compositionReplacement) {
	v.flushing, v.dirty = true, false
	text, held := v.sink.GetUntracked(), v.typed
	at, replaced := v.commitReplacement(replacement, held, text)
	if !replaced {
		at = v.applySinkDiff(held, text, composed)
	}
	caret := core.TextRange{Start: at, End: at}
	// A selection the editor sent says nothing of where the field is.
	reported := v.fieldSel == caret && !v.fieldSent
	v.typed, v.sinkSel = text, caret
	v.edits++
	v.flushing = false
	if v.dirty || composed {
		v.syncSink()
	}
	// Typing over a selection replaces the empty sink with a window of the
	// document. Unless the field already reported the edit's caret (e.g.
	// during composition), its next report may still be in the old text.
	if !reported {
		v.fieldSel, v.fieldSent = caret, false
	}
}

// A diff can place a replacement in the wrong run of repeated characters.
// Use the original span when the rest of the field is still intact.
func (v *rv) commitReplacement(replacement compositionReplacement, held, text string) (int, bool) {
	r, from, to := replacement.field, replacement.from, replacement.to
	if to == 0 || !v.s.Editable() {
		return 0, false
	}
	start, end := byteAt(held, r.Start), byteAt(held, r.End)
	stop := len(text) - (len(held) - end)
	if stop < start || text[:start] != held[:start] || text[stop:] != held[end:] {
		return 0, false
	}
	added := text[start:stop]
	st := v.s.State()
	if text == held {
		if !st.Selection.Empty() || st.Selection.Head() != to {
			v.s.Dispatch(st.Tr().SetSelection(TextSelectionAt(st.Doc, to, to)))
		}
	} else {
		tr := CloseHistory(st.Tr().SetSelection(TextSelectionAt(st.Doc, from, to)))
		tr.InsertText(added, -1, -1).SetMeta(compositionID, v.compID)
		tr.Origin = OriginInput
		v.s.Dispatch(tr.ScrollIntoView())
	}
	return r.Start + utf16Len(added), true
}

func (v *rv) compositionRange() (int, int) {
	if r := v.compReplacement; r.to != 0 {
		return r.from, r.to
	}
	head := v.s.State().Selection.From()
	return head, head
}

// Only document edits move an explicit replacement. The selection can
// move independently while the native field still holds marked text.
func (v *rv) mapComposition(st *State, trs []*Transaction) bool {
	r := &v.compReplacement
	if r.to == 0 {
		return sameCaretText(v.lastDoc, v.lastSel, st.Doc, st.Selection)
	}
	old := v.lastDoc.Resolve(r.from)
	from, to := r.from, r.to
	if len(trs) == 0 {
		// A paste can share one paragraph across cells. Editing the
		// original may leave just the other cell in the new document.
		if _, ok := uniqueTextblockStart(v.lastDoc, old.Parent()); !ok {
			return false
		}
		start, ok := uniqueTextblockStart(st.Doc, old.Parent())
		if !ok {
			return false
		}
		from = start + old.ParentOffset
		to = from + (r.to - r.from)
	} else {
		for _, tr := range trs {
			a, b := tr.Mapping.MapResult(from, 1), tr.Mapping.MapResult(to, -1)
			if a.Deleted() || b.Deleted() {
				return false
			}
			from, to = a.Pos, b.Pos
		}
		next := st.Doc.Resolve(from)
		if to-from != r.to-r.from || to > next.End(next.Depth) ||
			!sameCaretText(v.lastDoc, NewTextSelection(old, nil), st.Doc, NewTextSelection(next, nil)) {
			return false
		}
	}
	r.from, r.to = from, to
	return true
}

func uniqueTextblockStart(doc, block *Node) (int, bool) {
	var start, matches int
	doc.Descendants(func(n *Node, pos int, _ *Node, _ int) bool {
		if n == block {
			start = pos + 1
			matches++
		}
		return !n.IsTextblock()
	})
	return start, matches == 1
}

func (v *rv) applySinkDiff(held, text string, composed bool) int {
	diff := editsink.Diff(held, text, v.sinkSel.Start)
	start, end, removed, added := diff.Start, diff.End, diff.Removed, diff.Added
	st := v.s.State()
	sel := st.Selection
	mapped := v.held && st.Doc == v.sinkDoc && held == v.sinkText
	from, to, found := sel.From(), sel.To(), true
	if mapped {
		// An edit of an inline object's text, such as a mention's, takes
		// the whole object.
		from, to = v.sinkPos(utf16Len(held[:start]), false), v.sinkPos(utf16Len(held[:len(held)-end]), true)
	} else if removed != "" {
		from, found = v.beforeCaret(removed)
	}
	switch {
	// The document never held what the sink lost, such as text it refused:
	// a deletion is the user's Backspace all the same.
	case !found:
		if added == "" {
			v.backspace()
		}
	case !mapped && removed == "":
	// A Backspace of one character is the keymap's first, which may undo
	// an input rule.
	case added == "" && utf8.RuneCountInString(removed) == 1 && sel.Empty() && sel.Head() == to && v.s.HandleKey("Backspace"):
	case added == "" && crossesFold(st.Doc, from, to):
		// The sink takes back the line break it lost.
		v.dirty = true
	default:
		if sel.From() != from || sel.To() != to {
			v.s.Dispatch(st.Tr().SetSelection(TextSelectionAt(st.Doc, from, to)))
		}
		if added == "" {
			v.s.Run(DeleteSelection)
		}
	}
	if added != "" && v.s.Editable() {
		var comp any
		if composed {
			comp = v.compID
		}
		v.s.TypeText(added, comp)
	}
	return diff.Caret
}

// beforeCaret is where removed, which the sink lost, starts in the document
// when it is what stands before the caret there.
func (v *rv) beforeCaret(removed string) (int, bool) {
	sel, ok := v.s.State().Selection.(*TextSelection)
	if !ok || sel.Cursor() == nil {
		return 0, false
	}
	r := sel.Cursor()
	text, atoms := inlineText(r.Parent(), spokenInline)
	text = editsink.Sanitize(text, v.cx.Env().OS())
	at := atoms.textOffset(r.ParentOffset)
	if !strings.HasSuffix(text[:byteAt(text, at)], removed) {
		return 0, false
	}
	return r.Start(r.Depth) + atoms.docOffset(at-utf16Len(removed)), true
}

// sinkBlock places a textblock in the sink's text: the UTF-16 offset of
// its text there, and the document position of its content.
type sinkBlock struct {
	at, pos int
	atoms   wordAtoms
}

const sinkBreak, sinkAtom = editsink.Break, editsink.Atom

// firstTextblock returns the first descendant of n (or n itself) with inline
// content, along with the document position of its content start.
func firstTextblock(n *Node, nodePos int) (*Node, int, bool) {
	if n.InlineContent() {
		return n, nodePos + 1, true
	}
	if n.IsLeaf() {
		return nil, 0, false
	}
	pos := nodePos + 1
	for _, c := range n.Content.Content {
		if tb, at, ok := firstTextblock(c, pos); ok {
			return tb, at, true
		}
		pos += c.NodeSize()
	}
	return nil, 0, false
}

// lastTextblock returns the last descendant of n (or n itself) with inline
// content, along with the document position of its content start.
func lastTextblock(n *Node, nodePos int) (*Node, int, bool) {
	if n.InlineContent() {
		return n, nodePos + 1, true
	}
	if n.IsLeaf() {
		return nil, 0, false
	}
	pos := nodePos + 1 + n.Content.Size
	for _, c := range slices.Backward(n.Content.Content) {
		pos -= c.NodeSize()
		if tb, at, ok := lastTextblock(c, pos); ok {
			return tb, at, true
		}
	}
	return nil, 0, false
}

// prevTextblock finds the textblock immediately preceding r.Parent() in the
// document without walking the entire tree.
func prevTextblock(r *ResolvedPos) (*Node, int, bool) {
	for d := r.Depth - 1; d >= 0; d-- {
		anc := r.Node(d)
		idx := r.Index(d)
		pos := r.Before(d + 1)
		for i := idx - 1; i >= 0; i-- {
			c := anc.Child(i)
			pos -= c.NodeSize()
			if tb, at, ok := lastTextblock(c, pos); ok {
				return tb, at, true
			}
		}
	}
	return nil, 0, false
}

// nextTextblock finds the textblock immediately following r.Parent() in the
// document without walking the entire tree.
func nextTextblock(r *ResolvedPos) (*Node, int, bool) {
	for d := r.Depth - 1; d >= 0; d-- {
		anc := r.Node(d)
		idx := r.Index(d)
		pos := r.After(d + 1)
		for i := idx + 1; i < anc.ChildCount(); i++ {
			c := anc.Child(i)
			if tb, at, ok := firstTextblock(c, pos); ok {
				return tb, at, true
			}
			pos += c.NodeSize()
		}
	}
	return nil, 0, false
}

// sinkWindowOf joins a local window of textblocks around r.Parent() (immediate
// previous textblock, active textblock, and immediate next textblock) and
// preserves UTF-16 offsets within each one. It stops at what a closed fold
// hides, which no line after stands for.
func sinkWindowOf(r *ResolvedPos, hidden hiddenRanges, os core.OS) (string, []sinkBlock) {
	separator, replacer := editsink.Replacer(os)
	type windowBlock struct {
		node *Node
		pos  int
	}
	var items [3]windowBlock
	n := 0
	cur := r.Start(r.Depth)
	if prev, pos, ok := prevTextblock(r); ok && hidden.shown(pos) == pos && !spokenBetween(r.Doc(), pos+prev.Content.Size, cur) {
		items[n] = windowBlock{prev, pos}
		n++
	}
	items[n] = windowBlock{r.Parent(), cur}
	n++
	if next, pos, ok := nextTextblock(r); ok && hidden.shown(pos) == pos && !spokenBetween(r.Doc(), cur+r.Parent().Content.Size, pos) {
		items[n] = windowBlock{next, pos}
		n++
	}
	var text strings.Builder
	blocks := make([]sinkBlock, 0, n)
	at := 0
	for i := range n {
		if i > 0 {
			text.WriteString(separator)
			at++
		}
		t, atoms := inlineText(items[i].node, spokenInline)
		t = replacer.Replace(t)
		blocks = append(blocks, sinkBlock{at: at, pos: items[i].pos, atoms: atoms})
		text.WriteString(t)
		at += utf16Len(t)
	}
	return text.String(), blocks
}

// spokenBetween reports whether a block object the spoken document reads as a
// line of its own, such as an image with alt text, stands between positions
// from and to, so the sink's window, whose lines must follow each other there
// (AccessibilityDocument.Value), stops before it.
func spokenBetween(doc *Node, from, to int) bool {
	found := false
	doc.NodesBetween(from, to, func(n *Node, _ int, _ *Node, _ int) bool {
		if found || n.IsTextblock() {
			return false
		}
		if n.IsLeaf() && n.IsBlock() && spokenLeaf(n) != "" {
			found = true
		}
		return !found
	}, 0)
	return found
}

// sinkPos is the document position at UTF-16 offset at of the sink's
// text; a line's end is its textblock's. An offset within an inline
// object's text is the object's start, or its end when up.
func (v *rv) sinkPos(at int, up bool) int {
	i := sort.Search(len(v.sinkBlocks), func(i int) bool { return v.sinkBlocks[i].at > at }) - 1
	b := v.sinkBlocks[i]
	return b.pos + b.atoms.docOffsetBy(at-b.at, up)
}

// sinkAt is the UTF-16 offset in the sink's text of pos, in a textblock.
func (v *rv) sinkAt(pos int) int {
	i := sort.Search(len(v.sinkBlocks), func(i int) bool { return v.sinkBlocks[i].pos > pos }) - 1
	b := v.sinkBlocks[i]
	return b.at + b.atoms.textOffset(pos-b.pos)
}

// sinkMoved follows the input method moving the sink's selection, as iOS's
// space bar trackpad and Android keyboards' cursor swipes do. A move that
// comes with an edit, which Android reports before the text, is the edit's.
func (v *rv) sinkMoved(r core.TextRange) {
	r = editsink.NormalizeRange(r)
	if r.Start < 0 {
		return
	}
	echo := r == v.fieldSel
	v.fieldSel, v.fieldSent = r, false
	edits, doc, center := v.edits, v.sinkDoc, v.sinkCenter
	v.cx.Post(func() {
		st := v.s.State()
		if !v.held || edits != v.edits || doc != v.sinkDoc || center != v.sinkCenter || st.Doc != v.sinkDoc || v.typed != v.sinkText || r != v.fieldSel || r == v.sinkSel || v.composing.GetUntracked() != "" {
			return
		}
		if echo {
			// Restore the caret in the new window, not the document position
			// that happens to have the old offset in it.
			v.fieldSel, v.fieldSent = v.sinkSel, true
			v.sinkRef.SetSelection(v.sinkSel.Start, v.sinkSel.End)
			return
		}
		if r.End > utf16Len(v.typed) {
			return
		}
		// A caret moved into an inline object's text goes past it the way
		// it moved.
		from, to := v.sinkPos(r.Start, false), v.sinkPos(r.End, true)
		if r.Start == r.End {
			from = v.sinkPos(r.Start, r.Start > v.sinkSel.End)
			to = from
		}
		v.sinkSel = r
		if sel := TextSelectionAt(st.Doc, from, to); !sel.Eq(st.Selection) {
			v.s.Dispatch(st.Tr().SetSelection(sel))
		}
	})
}

// syncSink gives the sink, while the editor has the focus and no input
// method composes, a local window around the active textblock (with its
// immediate neighbors) and the caret in it, keeping its text when theirs is
// the same: input methods move the caret from one line to the next without
// serializing the entire document. Any other selection leaves it empty, so
// typing replaces the selection.
func (v *rv) syncSink() {
	if !v.focused.GetUntracked() || v.composing.GetUntracked() != "" {
		return
	}
	st := v.s.State()
	text, sel := "", core.TextRange{}
	_, isText := st.Selection.(*TextSelection)
	r := st.Selection.HeadPos()
	if r.Doc() != st.Doc {
		r = st.Doc.Resolve(st.Selection.Head())
	}
	v.held = isText && st.Selection.Empty() && r.Parent().InlineContent()
	if v.held {
		center := r.Start(r.Depth)
		if st.Doc != v.sinkDoc || center != v.sinkCenter {
			v.sinkDoc = st.Doc
			v.sinkCenter = center
			v.sinkText, v.sinkBlocks = sinkWindowOf(r, v.hiddenRanges(), v.cx.Env().OS())
		}
		text = v.sinkText
		at := v.sinkAt(st.Selection.Head())
		sel = core.TextRange{Start: at, End: at}
	} else {
		v.sinkDoc = nil
		v.sinkCenter = -1
	}
	v.fieldSel = sel
	if text != v.typed {
		v.typed = text
		v.sink.Set(text)
	} else if sel == v.sinkSel {
		return
	}
	v.sinkSel, v.fieldSent = sel, true
	v.sinkRef.SetSelection(sel.Start, sel.End)
}

// caretDragged moves the caret as a keyboard's caret control drags it,
// through the editor's own lines: to where the caret was as the drag
// began, moved by the drag's offset.
func (v *rv) caretDragged(d core.CaretDrag) {
	st := v.s.State()
	switch d.Phase {
	case core.GestureBegan:
		r, ok := v.caretAt(st.Selection.Head())
		v.dragging, v.dragX, v.dragY = ok, r.X, r.Y+r.Height/2
	case core.GestureChanged:
		if !v.dragging {
			return
		}
		pos, ok := v.PosAtCoords(v.dragX+float64(d.Offset.X), v.dragY+float64(d.Offset.Y))
		if head := st.Selection.Head(); ok && (pos != head || !st.Selection.Empty()) {
			dir := 1
			if pos < head {
				dir = -1
			}
			v.s.setHead(pos, false, dir)
		}
	default:
		v.dragging = false
	}
}

func (v *rv) clearSink() {
	if v.composing.GetUntracked() == "" {
		v.typed, v.held, v.sinkSel = "", false, core.TextRange{}
		v.sinkDoc, v.sinkCenter = nil, -1
		v.sink.Set("")
	}
}

// keyChars are what the modifiers combine with.
const keyChars = "abcdefghijklmnopqrstuvwxyz0123456789,./;'[]\\-=`"

// keys binds, while it has the keyboard, every key a keymap could use, each
// offered to the session first.
func (v *rv) keys(cx *core.Scope) {
	apple := core.Untracked(cx, cx.Env().AppleKeys)
	bind := func(key, name string, def func()) {
		cx.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways, Repeat: true}, func() {
			if !v.s.HandleKey(name) && def != nil {
				def()
			}
		})
	}
	bindIf := func(key, name string) {
		if v.s.bindsKey(name) {
			bind(key, name, nil)
		}
	}
	for _, c := range keyChars {
		ch := string(c)
		switch ch {
		case "c", "x", "v":
			bindIf("mod+shift+"+ch, "Mod-Shift-"+ch)
			bindIf("mod+alt+"+ch, "Alt-Mod-"+ch)
			continue
		}
		bindIf("mod+"+ch, "Mod-"+ch)
		bindIf("mod+shift+"+ch, "Mod-Shift-"+ch)
		bindIf("mod+alt+"+ch, "Alt-Mod-"+ch)
	}
	cx.OnKeyWith("mod+c", core.KeyOptions{When: core.KeyAlways}, v.copy)
	cx.OnKeyWith("mod+x", core.KeyOptions{When: core.KeyAlways}, v.cut)
	word := "ctrl"
	wordName := "Mod"
	if apple {
		word, wordName = "alt", "Alt"
	}
	move := func(dir int, extend bool) func() { return func() { v.s.MoveChar(dir, extend) } }
	bind("left", "ArrowLeft", move(-1, false))
	bind("right", "ArrowRight", move(1, false))
	bind("shift+left", "Shift-ArrowLeft", move(-1, true))
	bind("shift+right", "Shift-ArrowRight", move(1, true))
	bind(word+"+left", wordName+"-ArrowLeft", func() { v.s.MoveWord(-1, false) })
	bind(word+"+right", wordName+"-ArrowRight", func() { v.s.MoveWord(1, false) })
	bind(word+"+shift+left", wordName+"-Shift-ArrowLeft", func() { v.s.MoveWord(-1, true) })
	bind(word+"+shift+right", wordName+"-Shift-ArrowRight", func() { v.s.MoveWord(1, true) })
	line := func(dir int, extend bool) func() { return func() { v.moveLine(dir, extend) } }
	bind("up", "ArrowUp", line(-1, false))
	bind("down", "ArrowDown", line(1, false))
	bind("shift+up", "Shift-ArrowUp", line(-1, true))
	bind("shift+down", "Shift-ArrowDown", line(1, true))
	ends := func(dir int, extend bool) func() { return func() { v.lineEnd(dir, extend) } }
	bind("home", "Home", ends(-1, false))
	bind("end", "End", ends(1, false))
	bind("shift+home", "Shift-Home", ends(-1, true))
	bind("shift+end", "Shift-End", ends(1, true))
	if apple {
		bind("mod+left", "Mod-ArrowLeft", ends(-1, false))
		bind("mod+right", "Mod-ArrowRight", ends(1, false))
		bind("mod+shift+left", "Mod-Shift-ArrowLeft", ends(-1, true))
		bind("mod+shift+right", "Mod-Shift-ArrowRight", ends(1, true))
	}
	doc := func(dir int, extend bool) func() { return func() { v.docEnd(dir, extend) } }
	first, last := "mod+up", "mod+down"
	bind(first, "Mod-ArrowUp", doc(-1, false))
	bind(last, "Mod-ArrowDown", doc(1, false))
	bind("mod+shift+up", "Mod-Shift-ArrowUp", doc(-1, true))
	bind("mod+shift+down", "Mod-Shift-ArrowDown", doc(1, true))
	page := func(dir int, extend bool) func() { return func() { v.movePage(dir, extend) } }
	bind("pageup", "PageUp", page(-1, false))
	bind("pagedown", "PageDown", page(1, false))
	bind("shift+pageup", "Shift-PageUp", page(-1, true))
	bind("shift+pagedown", "Shift-PageDown", page(1, true))
	bind("enter", "Enter", nil)
	bind("shift+enter", "Shift-Enter", nil)
	bind("mod+enter", "Mod-Enter", nil)
	// A key binding consumes the key even when no command handles it.
	// Fall back to one grapheme, as for a native text command.
	erase := func(dir int) func() {
		return func() {
			if v.s.Editable() && v.composing.GetUntracked() == "" {
				v.deleteChar(dir)
			}
		}
	}
	bind("backspace", "Backspace", erase(-1))
	bind("shift+backspace", "Shift-Backspace", erase(-1))
	bind("delete", "Delete", erase(1))
	bind(word+"+backspace", wordName+"-Backspace", func() { v.deleteWord(-1) })
	bind(word+"+delete", wordName+"-Delete", func() { v.deleteWord(1) })
	if apple {
		bind("mod+backspace", "Mod-Backspace", func() { v.deleteToLineStart() })
	}
	bind("tab", "Tab", nil)
	bind("shift+tab", "Shift-Tab", nil)
}

// escapeKey binds Escape only while a plugin has a use for it, so any other
// goes on to what is around the editor, such as a dialog.
func (v *rv) escapeKey() core.Node {
	return core.Show{When: func() bool {
		v.rev.Get()
		return v.focused.Get() && v.composing.Get() == "" && v.s.takesEscape()
	}, Then: func(cx *core.Scope) core.Node {
		cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAlways}, func() {
			// This may have been bound during a drag, over the preview's binding.
			if v.blockDrag.GetUntracked() != nil {
				v.cancelDrag()
			} else {
				v.s.HandleKey("Escape")
			}
		})
		return core.Group{}
	}}
}

func (v *rv) copy() {
	if v.s.State().Selection.Empty() {
		return
	}
	text, html := v.s.Copy()
	v.cx.SetClipboard(text, core.ClipboardOptions{HTML: html})
}

func (v *rv) cut() {
	if !v.s.Editable() {
		v.copy()
		return
	}
	text, html := v.s.Cut()
	if text != "" || html != "" {
		v.cx.SetClipboard(text, core.ClipboardOptions{HTML: html})
	}
}

func (v *rv) deleteWord(dir int) {
	before := v.s.State().Selection
	if !before.Empty() {
		v.s.Run(DeleteSelection)
		return
	}
	v.s.MoveWord(dir, true)
	if crossesFold(v.s.State().Doc, before.Head(), v.s.State().Selection.Head()) {
		v.s.Dispatch(v.s.State().Tr().SetSelection(before))
		return
	}
	v.s.Run(DeleteSelection)
}

func (v *rv) deleteToLineStart() {
	if !v.s.State().Selection.Empty() {
		v.s.Run(DeleteSelection)
		return
	}
	v.lineEnd(-1, true)
	v.s.Run(DeleteSelection)
}

// nonTextHead resolves a non-text selection (AllSelection, block NodeSelection,
// CellSelection, GapCursor) to the text position it moves from toward dir.
// AllSelection's edges lie outside the text so it searches inward; other
// selections search outward from their travel edge. Extending keeps Head.
func nonTextHead(doc *Node, sel Selection, dir int, extend bool) (int, bool) {
	var edge, bias int
	switch {
	case extend:
		edge, bias = sel.Head(), -dir
	case isAllSel(sel):
		if dir < 0 {
			edge, bias = sel.From(), 1
		} else {
			edge, bias = sel.To(), -1
		}
	case dir < 0:
		edge, bias = sel.From(), -1
	default:
		edge, bias = sel.To(), 1
	}
	r := doc.Resolve(edge)
	found := SelectionFindFrom(r, bias, true)
	if found == nil {
		found = SelectionFindFrom(r, -bias, true)
	}
	if found == nil {
		return 0, false
	}
	return found.Head(), true
}

// moveLine goes to the line above or below at the goal x.
func (v *rv) moveLine(dir int, extend bool) {
	st := v.s.State()
	sel := st.Selection
	_, isText := sel.(*TextSelection)
	if !extend {
		if _, cell := sel.(*CellSelection); cell || !sel.Empty() {
			at := sel.From()
			if dir > 0 {
				at = sel.To()
			}
			if !isText {
				if resolved, ok := nonTextHead(st.Doc, sel, dir, false); ok {
					at = resolved
				}
			}
			v.s.setHead(at, false, dir)
			return
		}
	}
	head := sel.Head()
	if !isText {
		var ok bool
		head, ok = nonTextHead(st.Doc, sel, dir, extend)
		if !ok {
			return
		}
	}
	r, ok := v.coordsAtPos(head, isText && head == sel.Head() && v.lineUpstream)
	if !ok {
		return
	}
	if !v.hasGoal {
		v.goalX, v.hasGoal = r.X, true
	}
	pos, upstream, ok := v.adjacentLine(v.textblockAt(head), r, v.goalX, dir)
	if !ok {
		v.docEnd(dir, extend)
		return
	}
	to := st.Doc.Resolve(pos)
	from := to
	if extend {
		from = sel.AnchorPos()
	}
	v.s.Dispatch(st.Tr().SetSelection(TextSelectionBetween(from, to, dir)).SetMeta(keepGoal, true).SetMeta(lineSide, upstream).ScrollIntoView())
}

func (v *rv) movePage(dir int, extend bool) {
	st := v.s.State()
	sel := st.Selection
	_, isText := sel.(*TextSelection)
	collapse := !extend && !sel.Empty()
	if !extend {
		if _, cell := sel.(*CellSelection); cell {
			collapse = true
		}
	}
	head := sel.Head()
	switch {
	case !isText:
		var ok bool
		head, ok = nonTextHead(st.Doc, sel, dir, extend)
		if !ok {
			return
		}
	case collapse:
		if dir < 0 {
			head = sel.From()
		} else {
			head = sel.To()
		}
	}
	if collapse {
		v.hasGoal = false
	}
	r, ok := v.coordsAtPos(head, !collapse && isText && head == sel.Head() && v.lineUpstream)
	if !ok {
		if collapse {
			v.s.setHead(head, false, dir)
		}
		return
	}
	y := r.Y + float64(dir)*float64(v.viewport.GetUntracked().Height)
	if pos, ok := v.PosAtCoords(r.X, y); ok {
		v.s.setHead(pos, extend, dir)
		return
	}
	if collapse {
		v.s.setHead(head, false, dir)
	}
}

// lineEndPos returns the visual line's start or end position and upstream
// affinity for the current selection.
func (v *rv) lineEndPos(dir int, extend bool) (int, bool, bool) {
	st := v.s.State()
	sel := st.Selection
	head := sel.Head()
	_, isText := sel.(*TextSelection)
	if !isText {
		var ok bool
		head, ok = nonTextHead(st.Doc, sel, dir, extend)
		if !ok {
			return 0, false, false
		}
	}
	b := v.textblockAt(head)
	if b == nil {
		return 0, false, false
	}
	r, ok := v.coordsAtPos(head, isText && head == sel.Head() && v.lineUpstream)
	if !ok {
		return 0, false, false
	}
	frame, ok := v.boxOf(b)
	if !ok {
		return 0, false, false
	}
	localX := core.Points(-1)
	if dir > 0 {
		localX = core.Points(frame.Width + 1)
	}
	localY := core.Points(r.Y + r.Height/2 - frame.Y)
	t, upstream, ok := b.ref.TextCaretAt(core.Point{X: localX, Y: localY})
	if !ok {
		return b.pos + 1, false, true
	}
	return b.pos + 1 + b.docOf(t), upstream, true
}

func (v *rv) setHeadWithSide(pos int, extend bool, dir int, upstream bool) {
	st := v.s.State()
	doc := st.Doc
	var sel Selection
	if extend {
		sel = TextSelectionBetween(st.Selection.AnchorPos(), doc.Resolve(pos), dir)
	} else {
		r := doc.Resolve(pos)
		if !r.Parent().InlineContent() {
			sel = SelectionNear(r, dir)
		} else {
			sel = NewTextSelection(r, nil)
		}
	}
	v.s.Dispatch(st.Tr().SetSelection(sel).SetMeta(lineSide, upstream).ScrollIntoView())
}

// lineEnd goes to the visual line's start or end.
func (v *rv) lineEnd(dir int, extend bool) {
	if pos, upstream, ok := v.lineEndPos(dir, extend); ok {
		v.setHeadWithSide(pos, extend, dir, upstream)
	}
}

func (v *rv) docEnd(dir int, extend bool) {
	doc := v.s.State().Doc
	at := SelectionAtStart(doc).From()
	if dir > 0 {
		at = SelectionAtEnd(doc).To()
	}
	v.s.setHead(at, extend, dir)
}

// wordAt is the word under content point pt in its textblock, pos the caret
// PosAtCoords put there, by the platform's word breaker (Apple's dictionary
// tokenizer) or Unicode word boundaries. The nearest caret stands after the
// character a point is on when the point is on its trailing half, so the word
// is that character's, as a native double click takes it.
func (v *rv) wordAt(pt core.Point, pos int) (int, int) {
	r := v.s.State().Doc.Resolve(pos)
	text, atoms := wordText(r.Parent())
	at := atoms.textOffset(r.ParentOffset)
	start := r.Start(r.Depth)
	if at > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:byteAt(text, at)])
		if n := utf16.RuneLen(prev); v.onRange(pt, start+atoms.docOffset(at-n), pos) {
			at -= n
		}
	}
	a, z := v.cx.WordRange(text, at)
	return start + atoms.docOffset(a), start + atoms.docOffset(z)
}

// onRange reports whether content point pt is on the characters from from to
// to of one textblock.
func (v *rv) onRange(pt core.Point, from, to int) bool {
	b := v.textblockAt(to)
	if b == nil || from <= b.pos {
		return false
	}
	frame, ok := v.boxOf(b)
	if !ok {
		return false
	}
	p := core.Point{X: pt.X - core.Points(frame.X), Y: pt.Y - core.Points(frame.Y)}
	for _, box := range b.ref.TextRangeBoxes(b.textOf(from-b.pos-1), b.textOf(to-b.pos-1)) {
		if box.Contains(p) {
			return true
		}
	}
	return false
}

// dispatchPointerSelection sets sel from a pointer press or tap, keeping
// StoredMarks when a collapsed caret lands at the caret's current position.
func (v *rv) dispatchPointerSelection(st *State, sel Selection) {
	tr := st.Tr().SetSelection(sel)
	if st.StoredMarks != nil {
		cur, curOK := st.Selection.(*TextSelection)
		next, nextOK := sel.(*TextSelection)
		if curOK && nextOK && cur.Cursor() != nil && next.Cursor() != nil && cur.Head() == next.Head() {
			tr.SetStoredMarks(st.StoredMarks)
		}
	}
	v.s.Dispatch(tr)
}

func (v *rv) pressDown(pt core.Point, clicks int, mods core.Modifiers) {
	// Focus is applied after layout. Queue it during the press, while
	// the click still lets a confined editor take focus.
	defer v.sinkRef.Focus()
	v.press = pressState{}
	x, y := float64(pt.X), float64(pt.Y)
	pos, ok := v.PosAtCoords(x, y)
	if !ok {
		return
	}
	mod := mods.Control
	if core.Untracked(v.cx, v.cx.Env().AppleKeys) {
		mod = mods.Platform
	}
	// A press between blocks offers the plugins the gap's position.
	at := pos
	if gap, ok := v.gapAt(x, y); ok && !mods.Shift {
		at = gap
	}
	st := v.s.State()
	click := Click{Pos: at, Over: v.overAt(pt), Clicks: clicks, Mod: mod}
	for _, p := range st.Plugins {
		if p.HandleClick != nil && p.HandleClick(v.s, click) {
			return
		}
	}
	if l := v.leafAt(x, y); l != nil && isNodeSelectable(l.nowNode) {
		v.pressNode(l.pos, l.nowNode)
		return
	}
	r := st.Doc.Resolve(pos)
	v.press = pressState{unit: max(min(clicks, 3), 1), anchor: pos, from: pos, to: pos, last: pt, mod: mod}
	var sel Selection
	switch {
	case mods.Shift:
		v.press.anchor = st.Selection.Anchor()
		v.press.from, v.press.to = v.press.anchor, v.press.anchor
		sel = TextSelectionBetween(st.Selection.AnchorPos(), r, 0)
	case clicks == 2:
		a, z := v.wordAt(pt, pos)
		v.press.from, v.press.to = a, z
		sel = TextSelectionAt(st.Doc, a, z)
	case clicks >= 3:
		a, z := r.Start(r.Depth), r.End(r.Depth)
		v.press.from, v.press.to = a, z
		sel = TextSelectionAt(st.Doc, a, z)
	default:
		sel = NewTextSelection(r, nil)
	}
	v.dispatchPointerSelection(st, sel)
}

// pressNode selects the node n at pos, which a press landed on.
func (v *rv) pressNode(pos int, n *Node) {
	st := v.s.State()
	v.press = pressState{unit: 1, anchor: pos, from: pos, to: pos + n.NodeSize(), node: true}
	v.s.Dispatch(st.Tr().SetSelection(NodeSelectionAt(st.Doc, pos)))
}

// onPressedNode reports whether a drag at pt, by the caret pos, has not got
// past the node its press selected: a pointer that wobbles between a press
// and its release leaves the node selected.
func (v *rv) onPressedNode(pt core.Point, pos int) bool {
	if !v.press.node {
		return false
	}
	n := v.s.State().Doc.NodeAt(v.press.from)
	if n == nil || !isNodeSelectable(n) || n.NodeSize() != v.press.to-v.press.from {
		// An edit during the drag took it away.
		v.press.node = false
		return false
	}
	if n.IsInline() {
		return pos >= v.press.from && pos <= v.press.to
	}
	l := v.leafAt(float64(pt.X), float64(pt.Y))
	return l != nil && l.pos == v.press.from
}

func (v *rv) extendTo(pt core.Point) {
	pos, ok := v.PosAtCoords(float64(pt.X), float64(pt.Y))
	if !ok {
		return
	}
	st := v.s.State()
	if v.onPressedNode(pt, pos) {
		if sel := NodeSelectionAt(st.Doc, v.press.from); !sel.Eq(st.Selection) {
			v.s.Dispatch(st.Tr().SetSelection(sel))
		}
		return
	}
	r := st.Doc.Resolve(pos)
	from, to := v.press.from, v.press.to
	anchor, head := v.press.anchor, pos
	if v.press.node {
		// Text selected from the node covers it whichever way it goes.
		anchor, head = sweepSelection(from, to, pos, pos)
	}
	if v.press.unit > 1 && r.Parent().InlineContent() {
		a, z := r.Start(r.Depth), r.End(r.Depth)
		if v.press.unit == 2 {
			a, z = v.wordAt(pt, pos)
		}
		anchor, head = sweepSelection(from, to, a, z)
	}
	sel := TextSelectionBetween(st.Doc.Resolve(anchor), st.Doc.Resolve(head), 0)
	if !sel.Eq(st.Selection) {
		v.s.Dispatch(st.Tr().SetSelection(sel))
	}
}

// dragMove extends the selection to pt and, near or past the viewport's
// edges, scrolls on a timer and extends it again, faster the farther out.
func (v *rv) dragMove(pt core.Point) {
	if v.press.unit == 0 {
		return
	}
	v.press.dragging, v.press.last = true, pt
	v.extendTo(pt)
	if v.stop == nil && v.edgeSpeed() != 0 {
		v.stop = v.cx.AfterFunc(edgeTick, v.edgeTick)
	}
}

func (v *rv) edgeSpeed() float64 {
	y := float64(v.press.last.Y) - float64(v.scrollY.GetUntracked())
	height := float64(v.viewport.GetUntracked().Height)
	over := 0.0
	dir := 0.0
	switch {
	case y < edgeZone:
		over, dir = edgeZone-y, -1
	case y > height-edgeZone:
		over, dir = y-(height-edgeZone), 1
	default:
		return 0
	}
	return dir * (edgeMin + (edgeMax-edgeMin)*min(over/edgeRamp, 1))
}

func (v *rv) edgeTick() {
	v.stop = nil
	speed := v.edgeSpeed()
	if speed == 0 || !v.press.dragging {
		return
	}
	y := float64(v.scrollY.GetUntracked()) + speed
	if box, ok := v.content.Frame(); ok {
		y = min(y, float64(box.Size.Height)-float64(v.viewport.GetUntracked().Height))
	}
	y = max(y, 0)
	if core.Points(y) == v.scrollY.GetUntracked() {
		// At the document's end, or all of it shows: the next move starts it again.
		return
	}
	v.vs.ScrollTo(core.Point{Y: core.Points(y)}, false)
	v.press.last.Y += core.Points(y) - v.scrollY.GetUntracked()
	v.scrollY.Set(core.Points(y))
	v.extendTo(v.press.last)
	v.stop = v.cx.AfterFunc(edgeTick, v.edgeTick)
}

func (v *rv) stopEdge() {
	if v.stop != nil {
		v.stop()
		v.stop = nil
	}
}

func (v *rv) dragEnd() {
	if v.press.dragging && v.press.mod {
		v.coverBlocks()
	}
	v.press.dragging = false
	v.stopEdge()
}

// coverBlocks widens a text selection across blocks to the whole of them,
// Tiptap's NodeRange, ready for a handle to carry.
func (v *rv) coverBlocks() {
	st := v.s.State()
	sel, ok := st.Selection.(*TextSelection)
	if !ok || sel.FromPos().SameParent(sel.ToPos()) {
		return
	}
	rng := sel.FromPos().BlockRange(sel.ToPos(), nil)
	if rng == nil {
		return
	}
	a := SelectionFindFrom(st.Doc.Resolve(rng.Start()), 1, true)
	z := SelectionFindFrom(st.Doc.Resolve(rng.End()), -1, true)
	if a == nil || z == nil {
		return
	}
	anchor, head := a.From(), z.To()
	if sel.Head() < sel.Anchor() {
		anchor, head = head, anchor
	}
	if next := TextSelectionAt(st.Doc, anchor, head); !next.Eq(sel) {
		v.s.Dispatch(st.Tr().SetSelection(next))
	}
}
