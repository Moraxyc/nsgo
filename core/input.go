package core

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/layout"
	"github.com/nsgo-dev/nsgo/internal/mdlist"
)

// EditAction is an editing action of an input's edit menus (Ref.OpenEditMenu, Input.OnEditAction), and a set of them (Ref.EditActions).
type EditAction = driver.EditAction

const (
	// EditCut cuts the selection.
	EditCut = driver.EditCut
	// EditCopy copies the selection.
	EditCopy = driver.EditCopy
	// EditPaste pastes from the clipboard through the input's own paste.
	EditPaste = driver.EditPaste
	// EditSelectAll selects the whole document or field.
	EditSelectAll = driver.EditSelectAll
	// EditUndo undoes the field's last edit.
	EditUndo = driver.EditUndo
	// EditRedo redoes the edit EditUndo undid.
	EditRedo = driver.EditRedo
)

// inputContextMenuKey is the context menu ProvideInputContextMenu gives the inputs below it.
var inputContextMenuKey = NewKey[func(ContextMenuEvent)]("input context menu", nil)

// ProvideInputContextMenu gives every Input rendered below cx without an OnContextMenu of its own fn as one, as base.ContextMenu does for its trigger, so their context menus open the app's menu instead of the platform's.
func ProvideInputContextMenu(cx *Scope, fn func(ContextMenuEvent)) {
	inputContextMenuKey.Provide(cx, fn)
}

// InputContextMenu returns the context menu ProvideInputContextMenu gives the inputs below cx, or nil: a view that edits text of its own, such as base/richeditor's editor, opens it in place of its own menu.
func InputContextMenu(cx *Scope) func(ContextMenuEvent) {
	return inputContextMenuKey.Use(cx)
}

// inputContextMenuAnchor returns the vertical band at page.X that an input's
// context menu should open beside so it does not occlude the selected text (or
// the input itself when no selection bounds were reported).
func inputContextMenuAnchor(field Bounds, page Point, sel Bounds) Bounds {
	top, bottom := field.Origin.Y, field.Origin.Y+field.Size.Height
	if sel.Size.Height > 0 {
		sTop, sBottom := sel.Origin.Y, sel.Origin.Y+sel.Size.Height
		if field.Size.Height > 0 {
			sTop = min(max(sTop, top), bottom)
			sBottom = min(max(sBottom, top), bottom)
		}
		if sBottom > sTop {
			top, bottom = sTop, sBottom
		}
	}
	if bottom <= top {
		return Bounds{}
	}
	return Bounds{
		Origin: Point{X: page.X, Y: top},
		Size:   Size{Height: bottom - top},
	}
}

// Composition is an input method's composition in a text field.
type Composition struct {
	// Composing is false once the composition ended.
	Composing bool
	// Text is what is being composed; empty once it ended.
	Text string
	// Selection is the caret or selected range inside Text, in UTF-16
	// units; Start equals End for a caret. Valid when HasSelection is true;
	// otherwise the platform did not report an inner selection and views
	// place the caret at the end of Text.
	Selection TextRange
	// HasSelection reports whether the input method reported Selection.
	HasSelection bool
	// Replacement is the nonempty UTF-16 range explicitly replaced by
	// macOS at composition start, in the field's text before composition.
	// It stays the same on updates. A stale or missing range and the end
	// event leave it nil.
	Replacement *TextRange
	// Clauses are how the input method styles Text, for a view that
	// draws the composition itself, such as a terminal or rich editor: nil
	// where the platform does not say, which draws a solid line under the
	// whole text. macOS, Windows, Linux and Android report them.
	Clauses []CompositionClause
}

const (
	KeyboardAppearanceDefault = driver.KeyboardAppearanceDefault
	KeyboardAppearanceLight   = driver.KeyboardAppearanceLight
	KeyboardAppearanceDark    = driver.KeyboardAppearanceDark
)

// SetSelection selects start to end, in UTF-16 units, in the element, a
// text field; equal offsets place the caret. While an input method composes, the
// last one set waits for the composition's end, as a Value does, and is dropped
// if the text is edited before.
func (r *Ref) SetSelection(start, end int) {
	if r.n == nil || r.n.deleted || r.n.input == nil {
		return
	}
	r.t.selectText(r.n, TextRange{Start: start, End: end})
	r.t.changed = true
}

// InsertText replaces the current selection in the element, a text field, with
// text, or inserts text at a collapsed caret, as one edit. It follows the
// field's single-line, MaxLength, Readonly and Disabled rules, places the caret
// after the inserted text, reports one OnChange when the text changes, and
// does not trigger OnPaste.
func (r *Ref) InsertText(text string) {
	if r == nil || r.n == nil || r.n.deleted || r.n.input == nil {
		return
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemInsertText, ID: r.n.id, Value: text, On: r.n.input.config.Masked})
	r.t.changed = true
}

// CommitComposition asks the text field to commit the input method's
// composition. It returns before the field reports the result. To send a
// draft while composing, wait for OnCompositionChange with Composing false
// before reading or clearing it: the final OnChange comes first. Setting
// Value earlier can replace the composed text. Without a composition there
// is no event and the draft can be sent immediately.
func (r *Ref) CommitComposition() {
	if r == nil || r.n == nil || r.n.deleted || r.n.input == nil {
		return
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemCommitComposition, ID: r.n.id})
	r.t.changed = true
}

// Cut cuts the selection of the element, a text input, as the platform's own edit menu would. Like Copy, Paste, SelectAll, Undo and Redo, it is for an app's own context menu (Input.OnContextMenu), and does nothing when the input cannot take it (Ref.EditActions).
func (r *Ref) Cut() { r.edit(EditCut) }

// Copy copies the selection of the element, a text input.
func (r *Ref) Copy() { r.edit(EditCopy) }

// Paste pastes the clipboard into the element, a text input, through the input's own paste, so OnPaste and PasteBehavior apply.
func (r *Ref) Paste() { r.edit(EditPaste) }

// SelectAll selects all the text of the element, a text input.
func (r *Ref) SelectAll() { r.edit(EditSelectAll) }

// Undo undoes the last edit in the element, a text input, from the input's own history.
func (r *Ref) Undo() { r.edit(EditUndo) }

// Redo redoes the edit Undo undid in the element, a text input.
func (r *Ref) Redo() { r.edit(EditRedo) }

func (r *Ref) edit(a EditAction) {
	if r == nil || r.n == nil || r.n.deleted || r.n.input == nil {
		return
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemEditCommand, ID: r.n.id, Count: uint32(a)})
	r.t.changed = true
}

// EditActions is the set of edit actions the element, a text input, could take as it last asked for its context menu (Input.OnContextMenu): EditCut and EditCopy with a selection, EditPaste with text on the clipboard, EditUndo and EditRedo as its history has them, and EditSelectAll with text, none on a readonly input's Cut, Paste, Undo and Redo. It is 0 before the first.
func (r *Ref) EditActions() EditAction {
	if r == nil || r.n == nil || r.n.deleted || r.n.input == nil {
		return 0
	}
	return r.n.input.edits
}

// OpenEditMenu opens the platform's touch edit menu on the element, a focused text input, anchored clear of bounds in the surface's points and offering actions (a bitmask of EditCut, EditCopy, EditPaste and EditSelectAll). On iOS and Android, choosing Cut, Copy or Select All runs Input.OnEditAction, and choosing Paste runs Input.OnPaste. Passing 0 closes any edit menu open on the input.
func (r *Ref) OpenEditMenu(bounds Bounds, actions EditAction) {
	if !r.placed() || r.n.input == nil {
		return
	}
	r.t.commands = slices.DeleteFunc(r.t.commands, func(it driver.MountItem) bool {
		return it.Kind == driver.ItemEditMenu && it.ID == r.n.id
	})
	r.t.commands = append(r.t.commands, driver.MountItem{
		Kind:  driver.ItemEditMenu,
		ID:    r.n.id,
		Frame: bounds,
		Count: uint32(actions),
	})
	r.t.changed = true
}

// CloseEditMenu closes any edit menu Ref.OpenEditMenu opened on the input.
func (r *Ref) CloseEditMenu() {
	r.OpenEditMenu(Bounds{}, 0)
}

// ShowTextLoupe shows or updates the platform's native text selection
// magnifier (UITextLoupeSession on iOS 17+, Magnifier on Android) for the element, with point the
// touch center and caret the active caret or handle box, both in the surface's
// points. Passing a zero-height caret tracks point directly. It is a no-op
// where the platform has none.
func (r *Ref) ShowTextLoupe(point Point, caret Bounds) {
	if !r.placed() {
		return
	}
	r.t.commands = slices.DeleteFunc(r.t.commands, func(it driver.MountItem) bool {
		return it.Kind == driver.ItemTextLoupe && it.ID == r.n.id
	})
	r.t.commands = append(r.t.commands, driver.MountItem{
		Kind:  driver.ItemTextLoupe,
		ID:    r.n.id,
		Point: point,
		Frame: caret,
		On:    true,
	})
	r.t.changed = true
}

// HideTextLoupe dismisses any text selection magnifier Ref.ShowTextLoupe
// opened on the element.
func (r *Ref) HideTextLoupe() {
	if !r.placed() {
		return
	}
	r.t.commands = slices.DeleteFunc(r.t.commands, func(it driver.MountItem) bool {
		return it.Kind == driver.ItemTextLoupe && it.ID == r.n.id
	})
	r.t.commands = append(r.t.commands, driver.MountItem{
		Kind: driver.ItemTextLoupe,
		ID:   r.n.id,
	})
	r.t.changed = true
}

// defaultInputWidth is a field's width when its style sets none.
const defaultInputWidth Points = 160

// set prepares at, by editor when it is not nil, and reports whether that changed what p measures.
func (p *preparedInput) set(t *Tree, editor driver.InputTextEngine, at driver.AttributedText) bool {
	if p.prepared != nil && at.Equal(&p.text) && p.editor == editor && (editor == nil || p.ratio == t.ratio) {
		return false
	}
	p.release()
	p.text, p.editor, p.ratio = at, editor, t.ratio
	if editor != nil {
		p.prepared = editor.PrepareInput(&p.text, p.ratio)
	} else {
		p.prepared = t.text.Prepare(&p.text)
	}
	return true
}

// setValue has p measure a multiline field's value as its editor lays it out, or its placeholder, which is drawn as a text, while it is empty.
func (p *preparedInput) setValue(t *Tree, in *inputNode) bool {
	if in.value == "" {
		return p.set(t, nil, inputText(in.config.Placeholder, &in.config))
	}
	return p.set(t, t.inputText, inputText(in.value, &in.config))
}

// height returns how tall the text is wrapped at width.
func (p *preparedInput) height(width Points) Points {
	if in, ok := p.prepared.(driver.PreparedInput); ok {
		return in.Height(width)
	}
	return p.prepared.Measure(width).Height
}

func (p *preparedInput) release() {
	if p.prepared != nil {
		p.prepared.Release()
		p.prepared = nil
	}
}

// inputContentAffectsLayout reports whether a multiline input's text can
// change the size its parent lays out. A fixed height or a zero flex basis
// with growth leaves the parent in charge of the field's height, so the
// text engine can stay out of the edit path until scroll content is asked for.
func inputContentAffectsLayout(n *node) bool {
	if n.input.contentSize != nil {
		return true
	}
	if _, fixed := n.style.Height.Points(); fixed {
		return false
	}
	parent := n.nativeParent()
	if parent != nil && !parent.style.Direction.row() && !parent.style.RowByDefault {
		if basis, fixed := n.style.FlexBasis.Points(); fixed && basis == 0 && n.style.FlexGrow > 0 {
			return false
		}
	}
	return true
}

// inputText is s as field c lays it out. A multiline field's trailing
// line break still takes a line.
func inputText(s string, c *driver.InputConfig) driver.AttributedText {
	at := driver.AttributedText{Text: s, Style: c.Style, MaxLines: 1}
	if c.Multiline {
		at.MaxLines = 0
		if strings.HasSuffix(s, "\n") {
			at.Text += "\u200b"
		}
	}
	return at
}

// prepareInput prepares what measures field n: a multiline field's value
// or placeholder, and the value whose size OnContentSizeChange reports.
func (t *Tree) prepareInput(n *node) {
	in := n.input
	c := &in.config
	if c.Multiline {
		if !inputContentAffectsLayout(n) {
			in.measured.release()
			in.measuredDirty = true
			in.measuredOK, in.fitValid = false, false
		} else {
			if in.measured.setValue(t, in) {
				in.measuredOK = false
				in.platformScroll = Size{}
				t.markLayout(n)
			}
			if !in.inGrowing {
				in.inGrowing = true
				t.growingInputs = append(t.growingInputs, n)
			}
			in.measuredDirty = false
		}
	} else if in.measured.prepared != nil {
		in.measured.release()
		in.measuredDirty = false
		in.measuredOK, in.fitValid = false, false
		in.platformScroll = Size{}
		t.markLayout(n)
	}
	if in.contentSize != nil && in.value != "" {
		editor := t.inputText
		if !c.Multiline {
			editor = nil
		}
		in.sized.set(t, editor, inputText(in.value, c))
	} else {
		in.sized.release()
	}
}

// measure is a field's content size: a line at the default width, or a
// multiline field's text wrapped at its width.
func (in *inputNode) measure(known layout.Size[layout.Opt], available layout.Size[layout.AvailableSpace]) Size {
	m := Size{Width: defaultInputWidth, Height: ceil(in.lineH, in.ratio)}
	if in.measured.prepared == nil {
		in.measuredOK = false
		return m
	}
	width := defaultInputWidth
	if available.Width.Kind == layout.SpaceDefinite {
		width = Points(available.Width.Value)
	} else if known.Width.Valid {
		width = Points(known.Width.Value)
	}
	width = max(width, 0)
	at := roundPixel(width, in.ratio)
	if in.fitValid && in.fitRatio == in.ratio && in.fitFor == width {
		at = in.fitWidth
	}
	m.Height = max(m.Height, ceil(in.measured.height(at), in.ratio))
	in.measureWidth, in.measuredAt, in.measuredH, in.measuredOK = width, at, m.Height, true
	return m
}

// refitInputs re-lays out growing multiline inputs whose rounded content width
// differs from the width they were measured at, so a fractional width or
// position neither hides a line nor leaves an empty one.
func (t *Tree) refitInputs() {
	var refitCount map[*node]int
	for range 3 {
		changed := false
		w := 0
		for _, n := range t.growingInputs {
			in := n.input
			if n.deleted || in == nil || in.measured.prepared == nil {
				if in != nil {
					in.inGrowing = false
				}
				continue
			}
			t.growingInputs[w] = n
			w++
			if n.hidden {
				continue
			}
			if _, fixed := n.style.Height.Points(); fixed {
				continue
			}
			width := roundPixel(in.config.Content.Size.Width, t.ratio)
			if in.measuredOK && in.measuredAt == width {
				continue
			}
			h := max(ceil(in.lineH, t.ratio), ceil(in.measured.height(width), t.ratio))
			if (in.measuredOK && h == in.measuredH) || h == roundPixel(in.config.Content.Size.Height, t.ratio) {
				in.measuredAt, in.measuredH, in.measuredOK = width, h, true
				if !in.fitValid || in.fitRatio != t.ratio {
					in.fitFor, in.fitWidth, in.fitRatio, in.fitValid = in.measureWidth, width, t.ratio, true
				} else if in.fitFor == in.measureWidth {
					in.fitWidth = width
				}
				continue
			}
			in.fitFor, in.fitWidth, in.fitRatio, in.fitValid = in.measureWidth, width, t.ratio, true
			if refitCount == nil {
				refitCount = make(map[*node]int)
			}
			if refitCount[n] >= 2 && in.measuredOK && h < in.measuredH {
				// Keep the taller height if a cyclic layout oscillates width with height.
				in.fitWidth = in.measuredAt
				continue
			}
			refitCount[n]++
			t.markLayout(n)
			changed = true
		}
		clear(t.growingInputs[w:])
		t.growingInputs = t.growingInputs[:w]
		if !changed {
			return
		}
		t.layout()
	}
}

// reportContentSize queues OnContentSizeChange when the size of field n's
// value changed: wrapped at its content width when multiline, one empty
// line's when it is empty.
func (t *Tree) reportContentSize(n *node) {
	in := n.input
	if in.contentSize == nil {
		return
	}
	size := Size{Width: 0, Height: ceil(in.lineH, t.ratio)}
	if in.sized.prepared != nil {
		width := Auto
		if in.config.Multiline {
			width = in.config.Content.Size.Width
		}
		m := in.sized.prepared.Measure(width)
		size = Size{Width: ceil(m.Width, t.ratio), Height: ceil(m.Height, t.ratio)}
	}
	if in.reportedOK && size == in.reported && (in.composing || !in.composedSize) {
		return
	}
	in.reported, in.reportedOK = size, true
	in.composedSize = in.composing
	fn := in.contentSize
	t.after(n, func() { fn(size) })
}

// The caret and pastes of text inputs, as NSH's onCaretMove and onPaste
// report them.

// CaretEvent is where an input's caret is: Frame in the input's view, as
// wide as the platform draws the caret and as tall as its line, and Page the
// same in the surface, which an Overlay's AnchorBounds takes. An empty Frame
// means the platform could not place it yet.
type CaretEvent struct {
	Frame Bounds
	Page  Bounds
}

// CaretDrag is a keyboard's caret control moving the caret of an input:
// Phase as it begins, moves and ends, and Offset, in the input's points,
// from where it began.
type CaretDrag struct {
	Phase  GesturePhase
	Offset Point
}

// inputScrollContent returns the scrollable content size of multiline input n relative to its frame: frame.Size plus any vertical text overflow beyond its content box. Empty text never overflows.
func (t *Tree) inputScrollContent(n *node) Size {
	in := n.input
	if in == nil || !in.config.Multiline {
		return n.frame.Size
	}
	if in.measuredDirty {
		in.measured.setValue(t, in)
		in.measuredDirty = false
	}
	size := n.frame.Size
	if in.value == "" || in.measured.prepared == nil {
		return size
	}
	w := max(in.config.Content.Size.Width, 0)
	textH := ceil(in.measured.height(w), t.ratio)
	overflow := max(textH-in.config.Content.Size.Height, 0)
	return Size{Width: size.Width, Height: size.Height + overflow}
}

// inputScrollEvent is where multiline input n's text scroll is at offset p.
func (t *Tree) inputScrollEvent(n *node, p Point) ScrollEvent {
	in := n.input
	content := t.inputScrollContent(n)
	if in.value != "" && in.platformScroll.Height > 0 {
		content = in.platformScroll
	}
	return ScrollEvent{
		Offset:      p,
		ContentSize: content,
		Size:        n.frame.Size,
		ZoomScale:   1,
		Stale:       !in.scroll.Settled(),
	}
}

// scrollInputTo sends multiline input n to offset p, counting the scroll.
func (t *Tree) scrollInputTo(n *node, p Point, animated bool) {
	n.input.scroll.Issue(true, animated, p)
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemScrollTo, ID: n.id, Point: p, Animated: animated})
	t.changed = true
}

// setContinueLists turns ContinueLists on or off. It finds the line break by the selection, which the platform then reports.
func (in *inputNode) setContinueLists(on bool) {
	in.continueLists = on
	if on && in.selection == nil {
		in.selection = func(TextRange) {}
	}
}

// selected takes the selection the platform reports. After a line break that a list went on from it is where the value sent for it puts the caret.
func (in *inputNode) selected(r TextRange) TextRange {
	if in.typedCaret != in.listCaret && r == (TextRange{Start: in.typedCaret, End: in.typedCaret}) {
		r = TextRange{Start: in.listCaret, End: in.listCaret}
	}
	in.typedCaret, in.listCaret = 0, 0
	in.at = r
	return r
}

// continued is text, the field's after an edit of the user's, with the Markdown list gone on with where the edit is a line break in an item of one and ContinueLists asks for it.
func (in *inputNode) continued(text string) string {
	in.typedCaret, in.listCaret = 0, 0
	if !in.continueLists || !in.config.Multiline || in.composing {
		return text
	}
	old := in.shown
	start, end, ok := lineBreak(old, text, in.at)
	if !ok {
		return text
	}
	from, to, insert, ok := mdlist.Break(old, start, end)
	if !ok {
		return text
	}
	next := old[:from] + insert + old[to:]
	if limit := in.config.MaxLength; limit > 0 && driver.UTF16Len(next) > limit {
		return text
	}
	in.typedCaret, in.listCaret = driver.UTF16Len(old[:start])+1, driver.UTF16Len(old[:from]+insert)
	return next
}

// lineBreak is what of old one line break replaced to make text, in bytes, or not ok when the edit was another. at is the selection from before the edit, which tells breaks beside each other apart.
func lineBreak(old, text string, at TextRange) (start, end int, ok bool) {
	replaced := func() bool {
		return start <= end && start < len(text) && text[start] == '\n' && len(text) == len(old)-(end-start)+1 && text[:start] == old[:start] && text[start+1:] == old[end:]
	}
	start, end = driver.UTF16Offset(old, at.Start), driver.UTF16Offset(old, at.End)
	if replaced() {
		return start, end, true
	}
	for start = 0; start < len(old) && start < len(text) && old[start] == text[start]; start++ {
	}
	end = start
	return start, end, replaced()
}
