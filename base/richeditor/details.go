package richeditor

import (
	"bytes"
	"html"
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	nethtml "golang.org/x/net/html"

	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// detailsPriority puts the fold's types after a kit's, whose paragraph stays
// the default block, and its keys after a suggestion list's.
const detailsPriority = 50

// Details is a block that folds away behind a summary line, by Tiptap's
// names: a details holds a detailsSummary, inline content edited in place,
// then a detailsContent, the blocks it hides. Add it beside StarterKit.
//
// The details' open attribute, true unless given, is the state a view first
// draws it in. The fold is the view's from then on: a press on the marker
// toggles it, in a read-only editor too, which is no edit and no undo step.
func Details() Extension {
	role := func(r string) map[string]any { return map[string]any{"detailsRole": r} }
	return Extension{Name: "details", Priority: detailsPriority,
		Nodes: []NodeSpec{
			{Name: "details", Content: "detailsSummary detailsContent", Group: "block", Defining: true, Isolating: true,
				Attrs: []AttrSpec{{Name: "open", Default: true, HasDefault: true}}, Extra: role("details")},
			{Name: "detailsSummary", Content: "inline*", Defining: true, NoSelect: true, Extra: role("summary")},
			{Name: "detailsContent", Content: "block+", Defining: true, NoSelect: true, Extra: role("content")},
		},
		Plugins: func(*Schema) []*Plugin {
			return []*Plugin{{Key: "details", HandleKeyDown: func(v *Session, key string) bool {
				switch key {
				case "Enter":
					return v.enterSummary()
				case "Backspace", "Shift-Backspace", "Mod-Backspace", "Alt-Backspace":
					// The rule that just ran is Backspace's to undo first.
					return !v.Can(UndoInputRule) && v.Run(deleteEmptyDetails)
				}
				return false
			}}}
		}}
}

// detailsRole is what a type is to a fold, by its spec's
// Extra["detailsRole"]: "details", "summary", "content" or "".
func detailsRole(t *NodeType) string {
	r, _ := t.Spec.Extra["detailsRole"].(string)
	return r
}

func detailsOpen(n *Node) bool {
	open, ok := n.Attrs["open"].(bool)
	return open || !ok
}

// inSummary says r is in a fold's summary line.
func inSummary(r *ResolvedPos) bool { return detailsRole(r.Parent().Type) == "summary" }

// crossesFold says a and b are not in the same part of a fold, or one is
// outside it: a key that deletes text from one to the other does nothing, as
// it would join the parts, or take what a closed fold hides.
func crossesFold(doc *Node, a, b int) bool {
	part := func(pos int) int {
		r := doc.Resolve(pos)
		for d := r.Depth; d > 0; d-- {
			if role := detailsRole(r.Node(d).Type); role == "summary" || role == "content" {
				return r.Start(d)
			}
		}
		return -1
	}
	return part(a) != part(b)
}

// holdsNothing says n has no text and no leaf, only empty textblocks.
func holdsNothing(n *Node) bool {
	empty := true
	n.Descendants(func(c *Node, _ int, _ *Node, _ int) bool {
		empty = empty && !c.IsText() && !c.IsAtom()
		return empty
	})
	return empty
}

// deleteEmptyDetails deletes the fold around a cursor when it holds nothing,
// as its parts can neither stand alone nor join what is before. The cursor
// goes to the end of the textblock before it, else a paragraph takes the
// fold's place. In a list or a quote inside the fold it leaves the key to
// those, which lift their block out first.
func deleteEmptyDetails(s *State, dispatch func(*Transaction)) bool {
	r := cursorAtStart(s)
	if r == nil {
		return false
	}
	d := r.Depth
	for d > 0 && detailsRole(r.Node(d).Type) != "details" {
		if d < r.Depth && detailsRole(r.Node(d).Type) != "content" {
			return false
		}
		d--
	}
	if d == 0 || !holdsNothing(r.Node(d)) {
		return false
	}
	if dispatch == nil {
		return true
	}
	parent, index, at := r.Node(d-1), r.Index(d-1), r.Before(d)
	tr := s.Tr()
	if index > 0 && textblockAt(parent.Child(index-1), true, false) {
		tr.Delete(at, r.After(d))
		tr.SetSelection(SelectionFindFromOrNear(tr.Doc.Resolve(at), -1))
	} else {
		t := defaultBlockAt(parent.contentMatchAt(index))
		if t == nil {
			return false
		}
		tr.ReplaceWith(at, r.After(d), t.CreateAndFill(nil, nil, nil))
		tr.SetSelection(SelectionNear(tr.Doc.Resolve(at+1), 1))
	}
	dispatch(tr.ScrollIntoView())
	return true
}

// enterSummary is Enter in a summary line, which cannot split in two: the
// text after the cursor goes to a new paragraph, the first of the content,
// or after the fold while that is closed. An empty first paragraph is there
// already, and takes them.
func (v *Session) enterSummary() bool {
	st := v.state
	if _, ok := st.Selection.(*TextSelection); !ok || !inSummary(st.Selection.FromPos()) {
		return false
	}
	tr := st.Tr()
	if !st.Selection.Empty() {
		tr.DeleteSelection()
	}
	r := tr.Selection().FromPos()
	if tr.Err != nil || !inSummary(r) {
		return false
	}
	tail := r.Parent().Content.Cut(r.ParentOffset, r.Parent().Content.Size)
	holder, index, at := r.Node(-2), r.IndexAfter(-2), r.After(-1)
	if !v.detailsClosed(st.Selection.FromPos().Before(-1)) {
		holder, index, at = r.Node(-1).Child(r.Index(-1)+1), 0, r.After(r.Depth)+1
	}
	t := defaultBlockAt(holder.contentMatchAt(index))
	if t == nil || !t.ValidContent(tail) || !holder.CanReplaceWith(index, index, t, nil) {
		return false
	}
	if first := holder.MaybeChild(index); index > 0 || first == nil || first.Type != t || first.Content.Size > 0 {
		tr.Insert(at, t.Create(nil, tail, nil))
	} else if tail.Size > 0 {
		tr.Insert(at+1, tail.Content...)
	}
	tr.Delete(r.Pos, r.End(r.Depth))
	tr.SetSelection(NewTextSelection(tr.Doc.Resolve(at-tail.Size+1), nil))
	tr.Origin = OriginInput
	v.Dispatch(tr.ScrollIntoView())
	return true
}

// afterSummary is where a block put in the summary line at pos goes: after
// the fold, as a line of text holds no block and a fold cannot split. It is
// -1 where pos is in no summary, or nothing around the fold takes typ.
func afterSummary(doc *Node, pos int, typ *NodeType) int {
	r := doc.Resolve(pos)
	if !inSummary(r) {
		return -1
	}
	return InsertPoint(doc, r.After(-1), typ)
}

// replaceInSummary replaces from to to, from in a summary line, with a slice
// of blocks: the text of a first block open at its start joins the line, and
// the blocks go after the fold. It says whether the slice was one for it.
func (t *Transform) replaceInSummary(from, to int, slice *Slice) bool {
	content := slice.Content
	first := content.FirstChild()
	if first == nil || !first.IsBlock() || !inSummary(t.Doc.Resolve(from)) {
		return false
	}
	line, open := emptyFragment, slice.OpenStart
	if first.IsTextblock() && open > 0 {
		line, open = first.Content, 0
		content = content.CutByIndex(1, content.ChildCount())
	}
	if content.ChildCount() > 0 && afterSummary(t.Doc, from, content.Child(0).Type) < 0 {
		return false
	}
	if from < to {
		mapped := len(t.Mapping.Maps)
		t.DeleteRange(from, to)
		from = t.Mapping.Slice(mapped, len(t.Mapping.Maps)).Map(from, -1)
		if t.Err != nil || !inSummary(t.Doc.Resolve(from)) {
			// The deletion took the fold too.
			t.ReplaceRange(from, from, slice)
			return true
		}
	}
	if line.Size > 0 {
		t.Replace(from, from, NewSlice(line, 0, 0))
	}
	if content.ChildCount() > 0 && t.Err == nil {
		at := afterSummary(t.Doc, from, content.Child(0).Type)
		t.Replace(at, at, NewSlice(closeFragment(content, 0, open, 0, nil), 0, slice.OpenEnd))
	}
	return true
}

// hiddenRange is what a closed fold does not draw: its content, from to to
// around it, and the end of its summary line, where a caret in there goes.
type hiddenRange struct{ from, to, summary int }

// hiddenRanges are closed folds' in document order, one inside another left
// out.
type hiddenRanges []hiddenRange

// at is the range pos is in.
func (h hiddenRanges) at(pos int) (hiddenRange, bool) {
	i := sort.Search(len(h), func(i int) bool { return h[i].to > pos })
	if i < len(h) && h[i].from < pos {
		return h[i], true
	}
	return hiddenRange{}, false
}

// shown is pos, or the end of the summary line hiding it.
func (h hiddenRanges) shown(pos int) int {
	if r, ok := h.at(pos); ok {
		return r.summary
	}
	return pos
}

// selection is sel with the ends that are hidden at the end of their summary
// line, and whether any was.
func (h hiddenRanges) selection(doc *Node, sel Selection) (Selection, bool) {
	if _, ok := sel.(*TextSelection); ok {
		anchor, head := h.shown(sel.Anchor()), h.shown(sel.Head())
		if anchor == sel.Anchor() && head == sel.Head() {
			return sel, false
		}
		return TextSelectionAt(doc, anchor, head), true
	}
	for _, pos := range []int{sel.From(), sel.To()} {
		if r, ok := h.at(pos); ok {
			return TextSelectionAt(doc, r.summary, r.summary), true
		}
	}
	return sel, false
}

// hidden is what the last view mounted hides, as Geometry is that view's.
func (v *Session) hidden() hiddenRanges {
	if h := v.view(); h != nil {
		return h.hidden()
	}
	return nil
}

// detailsClosed says the fold at pos is closed: in the view, else as its
// attribute says.
func (v *Session) detailsClosed(pos int) bool {
	n := v.state.Doc.NodeAt(pos)
	if v.view() == nil {
		return !detailsOpen(n)
	}
	_, closed := v.hidden().at(pos + 1 + n.Child(0).NodeSize() + 1)
	return closed
}

// showSelection keeps the selection where it is drawn after a change left it
// in a closed fold: a search's match opens the folds around it, and anything
// else goes to the end of the summary line.
func (v *Session) showSelection() {
	h := v.view()
	if h == nil || v.showing {
		return
	}
	hidden := h.hidden()
	sel, moved := hidden.selection(v.state.Doc, v.state.Selection)
	if !moved {
		return
	}
	if st := SearchStateOf(v.state); st != nil && selectedMatchIndex(v.state, st) >= 0 {
		h.unfold(v.state.Selection.From(), v.state.Selection.To())
		return
	}
	// A plugin that puts the selection back is not asked twice.
	v.showing = true
	defer func() { v.showing = false }()
	v.Dispatch(v.state.Tr().SetSelection(sel))
}

// nextTextPos is SelectionPosNext past what closed folds hide: back into one
// is the end of its summary line, forward the textblock after it.
func (v *Session) nextTextPos(r *ResolvedPos, dir int) int {
	hidden := v.hidden()
	pos := SelectionPosNext(r, dir)
	for {
		h, ok := hidden.at(pos)
		switch {
		case !ok:
			return pos
		case dir < 0:
			return h.summary
		}
		next := SelectionFindFrom(v.state.Doc.Resolve(h.to), 1, true)
		if next == nil {
			return r.Pos
		}
		pos = next.Head()
	}
}

// hiddenRanges are what the view's closed folds hide.
func (v *rv) hiddenRanges() hiddenRanges {
	var out hiddenRanges
	for _, b := range v.details {
		if b.open.GetUntracked() || len(out) > 0 && b.pos < out[len(out)-1].to || b.nowNode.ChildCount() < 2 {
			continue
		}
		from := b.pos + 1 + b.nowNode.Child(0).NodeSize()
		out = append(out, hiddenRange{from: from, to: from + b.nowNode.Child(1).NodeSize(), summary: from - 1})
	}
	return out
}

// firstFold is the state a new block for n is drawn in: what a block of the
// same node had, as one moved to another parent, else the document's.
func (v *rv) firstFold(n *Node) bool {
	if open, ok := v.foldsWere[n]; ok {
		return open
	}
	return detailsOpen(n)
}

// noteFolds keeps the folds' states for the blocks trs move, and drops them
// after the sync the returned function ends.
func (v *rv) noteFolds(trs []*Transaction) func() {
	if len(v.details) == 0 {
		return func() {}
	}
	v.foldsWere = make(map[*Node]bool, len(v.details))
	for _, b := range v.details {
		v.foldsWere[b.nowNode] = b.open.GetUntracked()
	}
	v.syncing = trs
	return func() { v.foldsWere, v.syncing = nil, nil }
}

// refold draws a fold's block anew when n came in the place of its node, as
// another document set in the editor, rather than from editing it.
func (v *rv) refold(b *block, n *Node) {
	pos := b.pos
	for _, tr := range v.syncing {
		r := tr.Mapping.MapResult(pos, 1)
		if r.Deleted() {
			b.open.Set(v.firstFold(n))
			return
		}
		pos = r.Pos
	}
}

// toggleFold opens or closes b, a caret in what closes going to the end of
// the summary line.
func (v *rv) toggleFold(b *block) {
	open := !b.open.GetUntracked()
	if !open {
		if head := v.s.State().Selection.Head(); head > b.pos+b.nowNode.Child(0).NodeSize() && head < b.pos+b.nowNode.NodeSize() {
			v.finishComposition()
		}
	}
	b.open.Set(open)
	st := v.s.State()
	if sel, moved := v.hiddenRanges().selection(st.Doc, st.Selection); moved {
		v.s.Dispatch(st.Tr().SetSelection(sel))
	}
	v.foldsChanged()
}

// unfold opens the closed folds hiding from or to.
func (v *rv) unfold(from, to int) {
	opened := false
	for _, b := range v.details {
		if b.open.GetUntracked() || b.nowNode.ChildCount() < 2 {
			continue
		}
		start, end := b.pos+1+b.nowNode.Child(0).NodeSize(), b.pos+b.nowNode.NodeSize()-1
		if start < from && from < end || start < to && to < end {
			b.open.Set(true)
			opened = true
		}
	}
	if opened {
		v.foldsChanged()
	}
}

// foldsChanged gives the sink and screen readers the text now shown.
func (v *rv) foldsChanged() {
	v.sinkDoc, v.sinkCenter = nil, -1
	v.syncSink()
	v.rev.Update(func(n int) int { return n + 1 })
}

// finishComposition types what an input method composes where it is, before
// the caret leaves it, and drops the platform's own commit.
func (v *rv) finishComposition() {
	if text := v.composing.GetUntracked(); text != "" {
		v.endCompositionForApp()
		v.s.TypeText(text, v.compID)
	}
}

// detailsView draws a fold: its marker beside the summary line, then the
// content while it is open.
func (v *rv) detailsView(b *block, look func() core.Style, class func() string, bump func(core.Bounds)) core.Node {
	part := func(role string) core.Node {
		return core.Each(func() []*block {
			var out []*block
			for _, k := range b.kids.Get() {
				if detailsRole(k.typ) == role {
					out = append(out, k)
				}
			}
			return out
		}, func(k *block) int { return k.id }, func(cx *core.Scope, k func() *block, _ func() int) core.Node {
			return v.blockView(cx, k())
		})
	}
	line := core.Style{Direction: core.Row, AlignItems: core.AlignStart}
	summary := core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
	return core.View{Ref: b.ref, StyleFunc: look, ClassFunc: class, OnLayout: bump, Children: []core.Node{
		core.View{Style: line, OnLayout: bump, Children: []core.Node{
			v.detailsMarker(b),
			core.View{Style: summary, OnLayout: bump, Children: []core.Node{part("summary")}},
		}},
		core.Show{When: b.open.Get, Then: func(*core.Scope) core.Node { return part("content") }},
	}}
}

// detailsMarker is the button before a summary line that opens and closes
// the fold: it is not in the document and takes no positions.
func (v *rv) detailsMarker(b *block) core.Node {
	button := v.detailsButton(b)
	button.Ref, button.TestID, button.Class = b.marker, "rich-editor-details-marker", v.p.Classes.DetailsMarker
	button.OnLayout = func(core.Bounds) { v.geo.Update(func(i int) int { return i + 1 }) }
	button.StyleFunc = func() core.Style {
		return core.Style{Width: core.Pt(20), FlexShrink: core.NoShrink, Cursor: core.CursorDefault}.Merge(v.looks.Get().DetailsMarker)
	}
	if v.p.DetailsMarker != nil {
		button.Children = []core.Node{core.Dynamic(func(cx *core.Scope) core.Node { return v.p.DetailsMarker(cx, b.open.Get) })}
		return button
	}
	button.Children = []core.Node{core.Text{ContentFunc: func() string {
		switch {
		case b.open.Get():
			return "▾"
		case v.cx.Env().RTL():
			return "◂"
		}
		return "▸"
	}}}
	return button
}

// detailsButton is what a fold's marker is to screen readers: a button named
// by the summary line, which says whether it is expanded.
func (v *rv) detailsButton(b *block) core.View {
	return core.View{Role: core.RoleButton, NoFocus: true, Expanded: b.open.Get,
		LabelFunc: func() string {
			text, _ := inlineText(b.node.Get().Child(0), spokenInline)
			if strings.TrimSpace(text) == "" {
				return locales.For(v.cx).RichEditorDetails()
			}
			return text
		},
		OnPress: func(core.PressEvent) { v.toggleFold(b) }}
}

// detailsButtons are the markers for screen readers where they read the
// document from the sink, the blocks being hidden from them: a button over
// each marker drawn, which takes no pointer.
func (v *rv) detailsButtons() core.Node {
	if v.access == nil {
		return core.Group{}
	}
	drawn := func() []*block {
		v.rev.Get()
		if len(v.details) == 0 {
			return nil
		}
		hidden := v.hiddenRanges()
		return slices.DeleteFunc(slices.Clone(v.details), func(b *block) bool {
			_, in := hidden.at(b.pos)
			return in
		})
	}
	return core.Each(drawn, func(b *block) int { return b.id }, func(_ *core.Scope, b func() *block, _ func() int) core.Node {
		button := v.detailsButton(b())
		button.PointerEvents, button.TestID = core.PointerEventsNone, "rich-editor-details-button"
		button.StyleFunc = func() core.Style {
			v.geo.Get()
			r, _ := v.refBox(b().marker)
			return core.Style{Position: core.Absolute, Left: core.Pt(core.Points(r.X)), Top: core.Pt(core.Points(r.Y)),
				Width: core.Pt(core.Points(r.Width)), Height: core.Pt(core.Points(r.Height)),
				PhysicalEdges: core.PhysicalEdges{Inset: core.SideLeft | core.SideRight}}
		}
		return button
	})
}

// writeHTMLDetails writes a fold as HTML's own. Half of one, as a selection
// inside it copies, is the text it holds, not a fold.
func writeHTMLDetails(b *strings.Builder, n *Node) {
	if n.ChildCount() < 2 {
		if n.ChildCount() == 1 {
			half := n.Child(0)
			if half.IsTextblock() {
				b.WriteString("<p>")
				writeHTMLNodes(b, half.Content)
				b.WriteString("</p>")
				return
			}
			writeHTMLNodes(b, half.Content)
		}
		return
	}
	b.WriteString(detailsTag(n) + "<summary>")
	writeHTMLNodes(b, n.Child(0).Content)
	b.WriteString(`</summary><div data-type="detailsContent">`)
	writeHTMLNodes(b, n.Child(1).Content)
	b.WriteString("</div></details>")
}

func writeHTMLNodes(b *strings.Builder, f *Fragment) {
	for _, c := range f.Content {
		writeHTMLNode(b, c)
	}
}

func detailsTag(n *Node) string {
	if detailsOpen(n) {
		return "<details open>"
	}
	return "<details>"
}

// details reads a <details>: its first own <summary>, an empty line without
// one, and what is around that as the content.
func (h *htmlReader) details(n *nethtml.Node, marks []*Mark) *Node {
	var line []*Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == nethtml.ElementNode && c.Data == "summary" {
			line = h.inline(c, marks)
			n.RemoveChild(c)
			break
		}
	}
	return newDetails(h.s, slices.ContainsFunc(n.Attr, func(a nethtml.Attribute) bool { return a.Key == "open" }), line, h.blocks(n, marks))
}

func newDetails(s *Schema, open bool, line, blocks []*Node) *Node {
	content := s.Nodes["detailsContent"].CreateAndFill(nil, FragmentFrom(blocks...), nil)
	if content == nil {
		content = s.Nodes["detailsContent"].CreateAndFill(nil, nil, nil)
	}
	return s.Nodes["details"].Create(Attrs{"open": open}, FragmentFrom(s.Nodes["detailsSummary"].Create(nil, FragmentFrom(line...), nil), content), nil)
}

// detailsMarkdownWith is a fold as GitHub's Markdown takes it: HTML's tags on
// lines of their own around the content's Markdown.
func detailsMarkdownWith(st *mdWriteState, n *Node, in mdNesting) string {
	blocks := n.Child(1).Content.Content
	body := string(st.appendBlocks(nil, blocks, in))
	for len(blocks) > 0 && isEmptyParagraph(blocks[len(blocks)-1]) {
		blocks = blocks[:len(blocks)-1]
	}
	if in != mdOutside && len(blocks) > 0 && endsInEmptyItem(blocks[len(blocks)-1]) {
		// As between blocks: the blank line would end the outer lists.
		body += " <!-- -->"
	}
	if body != "" {
		body += "\n\n"
	}
	return detailsTag(n) + "\n<summary>" + summaryHTML(n.Child(0)) + "</summary>\n\n" + body + "</details>"
}

// summaryHTML is a summary's content on one line.
func summaryHTML(n *Node) string {
	var b strings.Builder
	for _, c := range n.Content.Content {
		writeHTMLInline(&b, c, summaryText)
	}
	// What line breaks are left stand in attributes.
	return strings.NewReplacer("\n", reference('\n'), "\r", reference('\r')).Replace(b.String())
}

// summaryText is a summary's text as HTML, the white space HTML would
// collapse as references.
func summaryText(text string) string {
	var b strings.Builder
	blank, spaced := strings.TrimSpace(text) == "", false
	for _, r := range text {
		spaced = r == ' ' && !blank && !spaced
		if unicode.IsSpace(r) && !spaced {
			b.WriteString(reference(r))
		} else {
			b.WriteString(html.EscapeString(string(r)))
		}
	}
	return b.String()
}

// escapeReferences escapes the character references in the text of HTML, not
// in its tags, so that parsing leaves them to unescapeReferences.
func escapeReferences(source string) string {
	if !strings.Contains(source, "&") {
		return source
	}
	var b strings.Builder
	z := nethtml.NewTokenizer(strings.NewReader(source))
	for {
		kind := z.Next()
		raw := string(z.Raw())
		if kind == nethtml.TextToken {
			raw = strings.ReplaceAll(raw, "&", "&amp;")
		}
		b.WriteString(raw)
		if kind == nethtml.ErrorToken {
			return b.String()
		}
	}
}

// unescapeReferences reads character references, U+0085's own among them,
// which HTML takes for an ellipsis.
func unescapeReferences(text string) string {
	return html.UnescapeString(strings.ReplaceAll(text, reference('\u0085'), "\u0085"))
}

// htmlBlocks reads the HTML of a fold in Markdown, keeping the white space
// it holds as references.
func (m *mdReader) htmlBlocks(source string) []*Node {
	root, err := nethtml.Parse(strings.NewReader(escapeReferences(source)))
	if err != nil {
		return nil
	}
	h := &htmlReader{s: m.s, escaped: true}
	return h.blocks(root, nil)
}

// details reads the fold that starts at the HTML block c, with what its last
// block holds after it, and that block: its tags may stand on lines of their
// own around Markdown. One not closed before end holds what c does. It is nil
// where c starts none.
func (m *mdReader) details(c *ast.HTMLBlock, end ast.Node) ([]*Node, ast.Node) {
	source := m.htmlSource(c)
	if m.s.Nodes["details"] == nil || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(source)), "<details") {
		return nil, nil
	}
	out := m.htmlBlocks(source)
	if len(out) == 0 {
		return nil, nil
	}
	fold := out[len(out)-1]
	closing := m.closingOf(c)
	if closing.in == nil || closing.in == c || closing.in == end || detailsRole(fold.Type) != "details" {
		return out, c
	}
	var blocks []*Node
	if content := fold.Child(1); !holdsNothing(content) {
		blocks = slices.Clone(content.Content.Content)
	}
	last := m.htmlSource(closing.in)
	blocks = append(blocks, m.siblings(c.NextSibling(), closing.in)...)
	blocks = append(blocks, m.htmlBlocks(last[:closing.at])...)
	out[len(out)-1] = newDetails(m.s, detailsOpen(fold), fold.Child(0).Content.Content, blocks)
	if _, after, ok := strings.Cut(last[closing.at:], ">"); ok {
		out = append(out, m.htmlBlocks(after)...)
	}
	return out, closing.in
}

// foldClosing is where the tag closing a fold starts: the HTML block that
// holds it, nil for none, and the offset in its source.
type foldClosing struct {
	in *ast.HTMLBlock
	at int
}

// closingOf is where the fold the HTML block c starts with closes. The first
// asked of matches the tags of all the siblings after it, once: looking from
// each fold would read what follows as often as folds are left open.
func (m *mdReader) closingOf(c *ast.HTMLBlock) foldClosing {
	if closing, ok := m.closings[c]; ok {
		return closing
	}
	if m.closings == nil {
		m.closings = map[*ast.HTMLBlock]foldClosing{}
	}
	// The folds open, each the block it is the first tag of, or nil.
	var open []*ast.HTMLBlock
	for n := ast.Node(c); n != nil; n = n.NextSibling() {
		b, ok := n.(*ast.HTMLBlock)
		if !ok {
			continue
		}
		m.closings[b] = foldClosing{}
		starts := b
		for start, at := range detailsTags(m.htmlSource(b)) {
			if start {
				open = append(open, starts)
			} else if last := len(open) - 1; last >= 0 {
				if open[last] != nil {
					m.closings[open[last]] = foldClosing{b, at}
				}
				open = open[:last]
			}
			starts = nil
		}
	}
	return m.closings[c]
}

// detailsTags are the <details> tags of HTML, whether each starts a fold,
// and its offset.
func detailsTags(source string) iter.Seq2[bool, int] {
	return func(yield func(bool, int) bool) {
		z := nethtml.NewTokenizer(strings.NewReader(source))
		for at := 0; ; {
			kind := z.Next()
			if kind == nethtml.ErrorToken {
				return
			}
			start := at
			at += len(z.Raw())
			// HTML ignores the slash of <details/>.
			starts := kind == nethtml.StartTagToken || kind == nethtml.SelfClosingTagToken
			if !starts && kind != nethtml.EndTagToken {
				continue
			}
			if name, _ := z.TagName(); string(name) == "details" && !yield(starts, start) {
				return
			}
		}
	}
}

// htmlSource is an HTML block's text.
func (m *mdReader) htmlSource(n *ast.HTMLBlock) string {
	var b bytes.Buffer
	for i := range n.Lines().Len() {
		l := n.Lines().At(i)
		b.Write(l.Value(m.src))
	}
	if n.HasClosure() {
		b.Write(n.ClosureLine.Value(m.src))
	}
	return b.String()
}
