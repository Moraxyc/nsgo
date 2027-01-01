package textview

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/textview/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// TextView shows a document: Markdown or HTML, parsed once per change, else the app's own Document. Its blocks are rows keyed by position and kind, so a document that grows at its end (a reply streaming in) changes only its last block, whose texts follow their content in place while its frame stays: paragraphs, headings, tables, code and live custom blocks, in quotes, lists and custom containers, keep their views, the inline images, formulas and caret in them included.
type TextView struct {
	// Markdown is the document, read by Parse with Extensions.
	Markdown     string
	MarkdownFunc func() string
	// HTML is the document as HTML, read by ParseHTML with Extensions,
	// when no Markdown is given.
	HTML     string
	HTMLFunc func() string
	// Document is the document as blocks the app made, when neither
	// Markdown nor HTML is given.
	Document     Document
	DocumentFunc func() Document
	// Plugins extend the view before those Provide gives the views below
	// it, and Extensions after both.
	Plugins    []Plugin
	Extensions []Extension
	// Options say what the Markdown reads, Streaming among them.
	Options Options
	// StreamingCaret, as a document streams in, follows its end: inline
	// after the last text of the last block (into quotes, lists and
	// custom nodes' content, after a code block's code, in a table's last
	// cell), else on a line of its own after it.
	StreamingCaret core.Node
	// FadeIn fades in the characters the document gains after the view
	// shows, each over FadeIn, one after another 14 ms apart and at most
	// 160 ms behind its arrival, so a reply arriving in bursts shows
	// smoothly; under reduced motion, each burst together over at most
	// 200 ms. Images, formulas and other attachments show at once. 0
	// shows them at once. A hidden view shows new characters at once, and
	// a fade in flight ends when the view hides.
	FadeIn time.Duration

	// Styles style the parts; StyleOf's result for a part goes under
	// them, again when what it reads changes, and Classes under both.
	Classes Classes
	Styles  Styles
	StyleOf func(Part) core.Style
	// Selectable makes the view a selectable view: one selection runs
	// across its blocks, and on into the texts around inside an outer
	// selectable view.
	Selectable bool
	// OnTextSelection, with Selectable, receives the selection as the user moves it: plain text, Markdown, HTML, bounds and per-text ranges, as core.View.OnTextSelection does.
	OnTextSelection func(core.TextSelection)
	// Ref refers to the root view, as core.View.Ref does.
	Ref *core.Ref
	// Highlighter colors code blocks; without one their code is plain.
	Highlighter Highlighter
	// Search is the search the view joins, else the one ProvideSearch gives the views below it: the view finds its query in the texts it shows, which PartSearch and PartSearchSelected style, and reveals the selected match.
	Search *Search
	// Headings, from NewHeadings, are given the document's headings: what an outline lists, and where a link to "#<anchor>" leads.
	Headings *Headings

	// OnLinkPress receives a pressed link's URL: a heading's anchor is
	// "#<anchor>", whose view Headings finds to scroll to, a footnote
	// reference "#footnote-<label>". Nothing opens
	// a URL unless OpenLinks; the app decides.
	OnLinkPress func(LinkPressEvent)
	// OpenLinks also opens a pressed link outside the app with Scope.OpenURL,
	// after OnLinkPress, when its URL passes core.CheckLinkURL: http, https,
	// mailto, tel, the app's nsgo.yaml url_schemes, and any LinkSchemes.
	// Relative links, anchors, and other schemes are only reported to
	// OnLinkPress.
	OpenLinks bool
	// LinkSchemes are additional URL schemes OpenLinks opens beyond http,
	// https, mailto, tel, and the app's url_schemes.
	LinkSchemes []string
	// OnImagePress receives an image pressed that is in no link, for the
	// app to show it larger.
	OnImagePress func(image Image)
	// RenderCustom shows a custom node: a block, or an inline node as an
	// attachment in its text unless CustomSpan shows it. Without either, a
	// node shows its content.
	RenderCustom func(cx *core.Scope, node Custom) core.Node
	// RenderCustomLive shows a custom block that follows its own changes in
	// place as the document streams: name is the node's Name, and live gives
	// the current Custom node without remounting the returned tree. Any
	// matching plugin's Render runs first; when all return nil,
	// RenderCustomLive is tried, and returning nil falls back to
	// RenderCustom (which remounts when the node changes) or the default
	// rendering.
	RenderCustomLive func(cx *core.Scope, name string, live func() Custom) core.Node
	// CustomSpan shows a custom node in text as a span.
	CustomSpan func(node Custom) core.Span
	// SpoilerTooltip, when set, is the tooltip of a hidden spoiler that
	// gives a reason.
	SpoilerTooltip func(reason string) core.Node
	// LinkHint, when set, draws the hint of where a link goes that shows
	// while the pointer rests on the link or an image in it, none for a
	// link it returns nil for.
	LinkHint func(base.LinkHint) core.Node
	// TaskCheckbox, when set, draws what a task item's box (PartTaskMarker)
	// shows in place of a check mark, following checked.
	TaskCheckbox func(cx *core.Scope, checked func() bool) core.Node
	// LinkMenu makes the menu a secondary click on a link, or on an image
	// in one, opens (or a long press on iOS): given the link's URL and the
	// built-in items, Open Link (when a press on the link does something) and
	// Copy Link, in the language the app shows, it returns the menu, nil
	// leaving the click to the platform. Without it the menu is the built-in
	// items. A link to a blank URL has none. The menu shows on macOS, Windows,
	// Linux, iOS, Android and the web; elsewhere the click is the platform's.
	LinkMenu func(url string, items []core.MenuItem) []core.MenuItem
	// RenderCodeBlock shows a code block in place of the default: the code
	// in a horizontal scroll view.
	RenderCodeBlock func(cx *core.Scope, code CodeBlock) core.Node
	// CodeBlockActions are buttons over each code block's top right
	// corner, in PartCodeBlockHeader, each a PartCodeBlockAction showing
	// RenderCodeBlockAction (its label, else its ID, as text without it).
	// CopyAction copies the code, and reports itself done for 1.6
	// seconds; a press on any reports OnCodeBlockAction.
	CodeBlockActions      []CodeAction
	RenderCodeBlockAction func(cx *core.Scope, action CodeBlockAction) core.Node
	OnCodeBlockAction     func(CodeActionEvent)
	// CodeBlockMaxLines, when above 0, caps each code block at that many
	// lines, scrolling the rest vertically. The cap is the line height
	// StyleOf and Styles give the code (LineHeight, or LineHeightEm or
	// LineHeightMultiple with a FontSize), scaled by Env.FontScale, from
	// PartRoot down to PartCodeBlockCode, plus the vertical padding,
	// borders and margins of PartCodeBlockScroll and PartCodeBlockCode;
	// without a line height there, blocks are not capped.
	CodeBlockMaxLines int
	// MaxLines, when above 0, caps paragraph and heading texts at that many
	// lines, ellipsizing any overflow.
	MaxLines int
	// RenderTableActions shows content above each table, in
	// PartTableActions.
	RenderTableActions func(cx *core.Scope, table Table) core.Node
	// NoTableScroll lets a table shrink past its columns' floors rather than scroll; NoTableScrollbar, NoCodeBlockScrollbar and NoDrawingScrollbar hide the scroll bars of tables, code blocks and what plugins draw in blocks.
	NoTableScroll, NoTableScrollbar, NoCodeBlockScrollbar, NoDrawingScrollbar bool
	// RenderImage shows an image in place of the default: alone in a
	// paragraph, a block; in a line of text, an attachment.
	RenderImage func(cx *core.Scope, image Image) core.Node
	TestID      string
	// OnLayout and Tooltip are its view's, as a core.View's.
	OnLayout func(core.Bounds)
	Tooltip  core.Node
}

// Highlighter colors code: byte ranges of the code with their styles, in order and apart. Ranges out of order, overlapping or off a character boundary are skipped. It runs as the code's text is made, and again, recoloring it in place, as the code or the signals it reads (the appearance) change.
type Highlighter func(code CodeBlock) []Highlight

// Highlight styles the bytes from Start to End of a code block's code,
// Class under Style.
type Highlight struct {
	Start, End int
	Class      string
	Style      core.Style
}

// row is a block with its position, the key of its row.
type row struct {
	index int
	block Block
}

// sharedRow is a top-level block with its position, sharing the immutable
// *sharedBlock allocation across streaming updates so settled rows compare
// in O(1) by pointer.
type sharedRow struct {
	index int
	block *sharedBlock
}

type rowKey struct {
	index int
	kind  string
}

// Plugin extends text views: syntax they read and what shows it. A
// package that draws what a document holds, such as
// github.com/nsgo-dev/nsgo-rich (or its formula and diagram subpackages),
// gives plugins for TextView.Plugins or Provide. A view asks its own
// plugins first, then those Provide gives, outermost first.
type Plugin struct {
	// Extension is syntax the plugin reads into Custom nodes named its
	// Name, which Render shows before the view's RenderCustom; a node
	// Render returns nil for goes on to the next.
	Extension Extension
	Render    func(cx *core.Scope, node Custom) core.Node
	// RenderCode draws each code block whose language is CodeLanguage, in
	// any case ("mermaid"), in place of its code. By default TextView
	// places the drawing as an attachment that a copy takes as the block's
	// source between fences, centered in PartDrawing around a sideways
	// PartDrawingScroll, whose width BlockWidth gives. With
	// SelectableDrawing set, TextView mounts the drawing directly inside
	// PartDrawingScroll without the attachment wrapper so selectable texts
	// inside it join a selectable TextView's selection natively. A block
	// still streaming behind the caret shows as code until it is complete.
	CodeLanguage      string
	RenderCode        func(cx *core.Scope, code CodeBlock) core.Node
	SelectableDrawing bool
	// RenderMath typesets formulas, which TextView places as attachments
	// that a copy takes as their TeX between dollars: in their text, or,
	// when Display is set ($$…$$ on lines of their own), centered in
	// PartDrawing around a sideways PartDrawingScroll, whose width
	// BlockWidth gives. Without a plugin's, a formula shows its TeX in
	// PartMath or PartMathBlock.
	RenderMath func(cx *core.Scope, math Math) core.Node
}

var pluginsKey = core.NewKey[[]Plugin]("textview plugins", nil)

// Provide gives every TextView below cx's owner plugins, after those of
// the views around it.
func Provide(cx *core.Scope, plugins ...Plugin) {
	pluginsKey.Provide(cx, append(slices.Clip(pluginsKey.Use(cx)), plugins...))
}

// Render implements core.Node.
func (tv TextView) Render(cx *core.Scope) core.Node {
	plugins := append(slices.Clip(tv.Plugins), pluginsKey.Use(cx)...)
	var ext []Extension
	for _, p := range plugins {
		if p.Extension != (Extension{}) {
			ext = append(ext, p.Extension)
		}
	}
	if len(ext) > 0 {
		tv.Extensions = append(ext, tv.Extensions...)
	}
	r := &renderer{tv: tv, plugins: plugins, cx: cx}
	if tv.StreamingCaret != nil {
		r.caret = &pinnedNode{tv.StreamingCaret}
	}
	search := tv.Search
	if search == nil {
		search = searchKey.Use(cx)
	}
	root := tv.Ref
	if search != nil || tv.Headings != nil {
		// A match, or the heading to scroll to, can be in a block, list item or table row that has never entered the viewport.
		core.ProvideEagerRows(cx, core.NewMemo(cx, func() bool {
			return search != nil && search.finder.Get() != nil || tv.Headings != nil && tv.Headings.building.Get()
		}).Get)
	}
	if search != nil {
		r.search = search.join(cx, root)
		root = r.search.root
	}
	if root == nil && tv.Headings != nil {
		root = new(core.Ref)
	}
	if tv.FadeIn > 0 {
		if root == nil {
			root = new(core.Ref)
		}
		r.fade = newFader(cx, tv.FadeIn, root)
	}
	// What the sources read may change more often than they do.
	if tv.MarkdownFunc != nil {
		tv.MarkdownFunc = core.NewMemo(cx, tv.MarkdownFunc).Get
	}
	if tv.HTMLFunc != nil {
		tv.HTMLFunc = core.NewMemo(cx, tv.HTMLFunc).Get
	}
	if tv.DocumentFunc != nil {
		tv.DocumentFunc = core.NewMemoFunc(cx, tv.DocumentFunc, equal[Document]).Get
	}
	var inc incrementalParser
	doc := core.NewMemoFunc(cx, func() parsedDoc { return tv.parsed(&inc) }, nil)
	if tv.Headings != nil {
		tv.Headings.follow(cx, doc.Get, root)
	}
	var caret func() bool
	if r.caret != nil {
		caret = func() bool { return true }
	}
	notes := core.NewMemoFunc(cx, func() []Footnote { return doc.Get().footnotes }, equal[[]Footnote])
	blocks := r.liveSharedBlocks(cx, func() []*sharedBlock { return doc.Get().blocks }, 0, caret, TextRef{Footnote: -1})
	return core.View{
		Class:           r.class(PartRoot),
		StyleFunc:       r.partStyleFunc(PartRoot),
		Selectable:      tv.Selectable,
		OnTextSelection: tv.OnTextSelection,
		Ref:             root,
		TestID:          tv.TestID, OnLayout: tv.OnLayout, Tooltip: tv.Tooltip,
		Children: append(blocks, core.Dynamic(func(cx *core.Scope) core.Node { return r.footnotes(cx, notes.Get()) })),
	}
}

func (tv TextView) parsed(inc *incrementalParser) parsedDoc {
	switch {
	case tv.MarkdownFunc != nil:
		return inc.parse(tv.MarkdownFunc(), tv.Options, tv.Extensions)
	case tv.Markdown != "":
		return inc.parse(tv.Markdown, tv.Options, tv.Extensions)
	case tv.HTMLFunc != nil:
		return parsedFromDocument(ParseHTML(tv.HTMLFunc(), tv.Extensions...))
	case tv.HTML != "":
		return parsedFromDocument(ParseHTML(tv.HTML, tv.Extensions...))
	case tv.DocumentFunc != nil:
		return parsedFromDocument(tv.DocumentFunc())
	}
	return parsedFromDocument(tv.Document)
}

// CopyAction is the ID of the code block action that copies the code.
const CopyAction = "copy"

// CodeAction is an action of the code blocks: its ID, CopyAction or the
// app's, and what screen readers say for it, its ID when empty.
type CodeAction struct{ ID, Label string }

// CodeActionEvent is a press on a code block's action.
type CodeActionEvent struct {
	ID   string
	Code CodeBlock
}

// LinkPressEvent is a press on a link: its URL, "#<anchor>" for a
// heading of the document, "#footnote-<label>" for a footnote.
type LinkPressEvent struct {
	URL string
	// Modifiers are the modifier keys held as the press began: none from
	// the keyboard or assistive technology.
	Modifiers core.Modifiers
}

// copiedFor is how long the copy action reports itself done.
const copiedFor = 1600 * time.Millisecond

// CodeBlockAction is what RenderCodeBlockAction gets about an action.
type CodeBlockAction struct {
	ID, Label string
	Code      CodeBlock
	// Done reports, tracked, that the action just ran: the copy action's
	// check, for 1.6 seconds.
	Done func() bool
}

func equal[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

// renderer builds a TextView's blocks with the primitives.
type renderer struct {
	tv      TextView
	plugins []Plugin
	// cx opens the links that leave the document.
	cx *core.Scope
	// search is the view in its search, if any.
	search *searchView
	// caret is the StreamingCaret behind a pointer, made once, so the texts that follow their content keep its view.
	caret core.Node
	// fade, if set, fades in the characters the texts gain.
	fade *fader
	// partStyleFn caches single-part StyleFunc closures so streaming span
	// rebuilds do not allocate a fresh closure per formatted span.
	partStyleFn      [PartSearchSelected + 1]func() core.Style
	searchSelStyleFn func() core.Style
}

// style1 returns the merged style of a single part without variadic or
// redundant Style.Merge overhead.
func (r *renderer) style1(p Part) core.Style {
	if r.tv.StyleOf == nil {
		return r.tv.Styles[p]
	}
	s := r.tv.StyleOf(p)
	if len(r.tv.Styles) > 0 {
		if ov, ok := r.tv.Styles[p]; ok {
			s = s.Merge(ov)
		}
	}
	return s
}

func (r *renderer) partStyleFunc(p Part) func() core.Style {
	if int(p) < len(r.partStyleFn) {
		if fn := r.partStyleFn[p]; fn != nil {
			return fn
		}
		fn := func() core.Style { return r.style1(p) }
		r.partStyleFn[p] = fn
		return fn
	}
	return func() core.Style { return r.style1(p) }
}

func (r *renderer) searchSelectedStyleFunc() func() core.Style {
	if r.searchSelStyleFn == nil {
		r.searchSelStyleFn = func() core.Style { return r.style(searchPartsSelected...) }
	}
	return r.searchSelStyleFn
}

// style merges the parts' styles: StyleOf's for each, then Styles'.
func (r *renderer) style(parts ...Part) core.Style {
	if len(parts) == 1 {
		return r.style1(parts[0])
	}
	var s core.Style
	has := false
	if r.tv.StyleOf != nil {
		for _, p := range parts {
			ps := r.tv.StyleOf(p)
			if !has {
				s, has = ps, true
			} else {
				s = s.Merge(ps)
			}
		}
	}
	if len(r.tv.Styles) > 0 {
		for _, p := range parts {
			if ps, ok := r.tv.Styles[p]; ok {
				if !has {
					s, has = ps, true
				} else {
					s = s.Merge(ps)
				}
			}
		}
	}
	return s
}

// class joins the parts' classes, later parts winning.
func (r *renderer) class(parts ...Part) string {
	var out string
	for _, p := range parts {
		if c := r.tv.Classes[p]; c != "" {
			out = joinClasses(out, c)
		}
	}
	return out
}

func joinClasses(a, b string) string {
	if a == "" {
		return b
	}
	return a + " " + b
}

func (r *renderer) blocks(cx *core.Scope, blocks []Block, depth int, in TextRef) []core.Node {
	return r.blocksWithTask(cx, blocks, depth, in, false)
}

func (r *renderer) blocksWithTask(cx *core.Scope, blocks []Block, depth int, in TextRef, taskDone bool) []core.Node {
	out := make([]core.Node, len(blocks))
	for i, b := range blocks {
		n := r.block(cx, b, i == 0, depth, in.child(i))
		if taskDone {
			if _, isList := b.(List); !isList {
				n = core.View{
					Class:     r.class(PartTaskDone),
					StyleFunc: r.partStyleFunc(PartTaskDone),
					Children:  []core.Node{n},
				}
			}
		}
		out[i] = n
	}
	return out
}

func (r *renderer) blocksAt(cx *core.Scope, blocks []Block, live func() []Block, depth int, caret func() bool, in TextRef) []core.Node {
	if live == nil {
		return r.blocks(cx, blocks, depth, in)
	}
	return r.liveBlocks(cx, live, depth, caret, in, nil, nil)
}

func sameSharedRow(a, b sharedRow) bool {
	return a.index == b.index && a.block == b.block
}

func sameBlockFrame(a, b Block) bool {
	switch a := a.(type) {
	case Paragraph:
		b, ok := b.(Paragraph)
		if !ok {
			return false
		}
		if len(a.Content) == 0 && len(b.Content) == 0 {
			return true
		}
		return reflect.DeepEqual(a, b)
	case Heading:
		b, ok := b.(Heading)
		return ok && a.Level == b.Level && a.Anchor == b.Anchor && len(a.Content) == 0 && len(b.Content) == 0
	case List:
		b, ok := b.(List)
		return ok && a.Ordered == b.Ordered && a.Start == b.Start && a.Loose == b.Loose && len(a.Items) == 0 && len(b.Items) == 0
	case Table:
		b, ok := b.(Table)
		return ok && len(a.Head) == 0 && len(b.Head) == 0 && len(a.Rows) == 0 && len(b.Rows) == 0 && len(a.Align) == 0 && len(b.Align) == 0
	case CodeBlock:
		b, ok := b.(CodeBlock)
		return ok && a == b
	case Rule:
		_, ok := b.(Rule)
		return ok
	case Math:
		b, ok := b.(Math)
		return ok && a == b
	}
	return reflect.DeepEqual(a, b)
}

// liveSharedBlocks is liveBlocks for top-level blocks backed by *sharedBlock,
// comparing settled blocks by pointer before falling back to reflect.DeepEqual.
func (r *renderer) liveSharedBlocks(cx *core.Scope, live func() []*sharedBlock, depth int, caret func() bool, in TextRef) []core.Node {
	rows := func() []sharedRow {
		blocks := live()
		out := make([]sharedRow, len(blocks))
		for i, b := range blocks {
			out[i] = sharedRow{i, b}
		}
		return out
	}
	count := core.NewMemo(cx, func() int { return len(live()) })
	blocks := []core.Node{core.EachFunc(rows, func(r sharedRow) rowKey { return rowKey{r.index, r.block.block.Kind()} },
		sameSharedRow,
		func(cx *core.Scope, item func() sharedRow, index func() int) core.Node {
			shared := core.NewMemoFunc(cx, func() *sharedBlock { return item().block }, func(a, b *sharedBlock) bool { return a.equal(b) })
			block := func() Block { return shared.Get().block }
			frame := core.NewMemoFunc(cx, func() Block { return r.frame(block()) }, sameBlockFrame)
			last := tailCaret(cx, caret, index, count.Get)
			return core.Dynamic(func(cx *core.Scope) core.Node {
				frame.Get()
				return r.blockAt(cx, shared.GetUntracked().block, block, index() == 0, depth, last, in.child(index()))
			})
		})}
	if caret != nil {
		blocks = append(blocks, core.Show{When: func() bool { return count.Get() == 0 && caret() },
			Then: func(*core.Scope) core.Node { return r.caret }})
	}
	return blocks
}

// liveBlocks gives each block its own frame, so a change of shape only makes that block again.
// When task and done are set (inside a list item), non-List blocks are wrapped in a reactive
// PartTaskDone view while task() is true so toggling done updates styling in place without
// cascading into nested lists.
func (r *renderer) liveBlocks(cx *core.Scope, live func() []Block, depth int, caret func() bool, in TextRef, task, done func() bool) []core.Node {
	rows := func() []row {
		blocks := live()
		out := make([]row, len(blocks))
		for i, b := range blocks {
			out[i] = row{i, b}
		}
		return out
	}
	count := core.NewMemo(cx, func() int { return len(live()) })
	blocks := []core.Node{core.Each(rows, func(r row) rowKey { return rowKey{r.index, r.block.Kind()} },
		func(cx *core.Scope, item func() row, index func() int) core.Node {
			block := core.NewMemoFunc(cx, func() Block { return item().block }, equal[Block])
			frame := core.NewMemoFunc(cx, func() Block { return r.frame(block.Get()) }, equal[Block])
			last := tailCaret(cx, caret, index, count.Get)
			return core.Dynamic(func(cx *core.Scope) core.Node {
				frame.Get()
				b := block.GetUntracked()
				n := r.blockAt(cx, b, block.Get, index() == 0, depth, last, in.child(index()))
				if _, isList := b.(List); !isList && task != nil && task() {
					return r.taskDoneView(done, n)
				}
				return n
			})
		})}
	if caret != nil {
		blocks = append(blocks, core.Show{When: func() bool { return count.Get() == 0 && caret() },
			Then: func(*core.Scope) core.Node { return r.caret }})
	}
	return blocks
}

func (r *renderer) taskDoneView(done func() bool, child core.Node) core.Node {
	return core.View{
		ClassFunc: func() string {
			if done() {
				return r.class(PartTaskDone)
			}
			return ""
		},
		StyleFunc: func() core.Style {
			if done() {
				return r.style(PartTaskDone)
			}
			return core.Style{}
		},
		Children: []core.Node{child},
	}
}

func tailCaret(cx *core.Scope, caret func() bool, index, count func() int) func() bool {
	if caret == nil {
		return nil
	}
	return core.NewMemo(cx, func() bool { return index() == count()-1 && caret() }).Get
}

func hasCaret(caret func() bool) bool {
	return caret != nil && caret()
}

func (r *renderer) block(cx *core.Scope, b Block, first bool, depth int, at TextRef) core.Node {
	return r.blockAt(cx, b, nil, first, depth, nil, at)
}

// caretSpans appends the streaming caret to spans, inline, when caret.
func (r *renderer) caretSpans(spans []core.Span, caret bool) []core.Span {
	if !caret {
		return spans
	}
	return append(spans, core.Span{Attachment: r.caret})
}

// frame is b without the content its mounted views follow in place. Lists, tables and live custom blocks follow their own content.
func (r *renderer) frame(b Block) Block {
	switch b := b.(type) {
	case Paragraph:
		if _, ok := onlyImages(b.Content); !ok {
			return Paragraph{}
		}
	case Heading:
		return Heading{Level: b.Level}
	case Blockquote:
		return Blockquote{Alert: b.Alert, Children: r.frames(b.Children)}
	case List:
		return List{Ordered: b.Ordered, Start: b.Start}
	case CodeBlock:
		if _, ok := r.codePlugin(b); !ok && r.tv.RenderCodeBlock == nil {
			b.Code = ""
		}
		return b
	case Table:
		return Table{}
	case Custom:
		if r.tv.RenderCustomLive != nil {
			return Custom{Name: b.Name}
		}
		if r.tv.RenderCustom == nil && !r.renders(b.Name) && len(b.Children) > 0 {
			b.Children = r.frames(b.Children)
		}
		return b
	}
	return b
}

func (r *renderer) frames(blocks []Block) []Block {
	out := make([]Block, len(blocks))
	for i, b := range blocks {
		out[i] = r.frame(b)
	}
	return out
}

// grown is what live gives in b's place: a block of b's kind, else b, while its row waits to be made again.
func grown[T Block](live func() Block, b T) T {
	if g, ok := live().(T); ok {
		return g
	}
	return b
}

// inlineText is t at at showing content, the caret after it when caret. With live, which gives the content as it grows, t follows it in place, and its attachments keep their views while they stay. blk describes the text's semantic block for Markdown/HTML selection serialization.
func (r *renderer) inlineText(cx *core.Scope, at TextRef, content []Inline, live func() []Inline, caret func() bool, blk core.SelectionBlock, t core.Text) core.Text {
	if r.tv.MaxLines > 0 && t.MaxLines == 0 {
		t.MaxLines = r.tv.MaxLines
	}
	// A spoiler's spans change as it is revealed, so its text follows them.
	if live == nil && caret == nil && !hasSpoiler(content) {
		n := countInlineSpans(content)
		var out []core.Span
		if n > 0 {
			out = make([]core.Span, 0, n)
		}
		t.Spans = r.spans(out, content, inlineContext{}, nil)
		b := blk
		b.Inlines = r.selectionInlines(content, false)
		t.SelectionBlock = &b
		return r.searched(cx, at, t)
	}
	if live == nil {
		live = func() []Inline { return content }
	}
	keep, spoilers := new(keeper), newSpoilers(cx)
	t.SpansFunc = func() []core.Span {
		keep.run()
		spoilers.next = 0
		cur := live()
		withCaret := hasCaret(caret)
		capN := countInlineSpans(cur)
		if withCaret {
			capN++
		}
		var out []core.Span
		if capN > 0 {
			out = make([]core.Span, 0, capN)
		}
		c := inlineContext{spoilers: spoilers}
		return r.caretSpans(r.spans(out, cur, c, keep), withCaret)
	}
	t.SelectionBlockFunc = func() *core.SelectionBlock {
		b := blk
		b.Inlines = r.selectionInlines(live(), hasCaret(caret))
		return &b
	}
	return r.searched(cx, at, t)
}

// countInlineSpans returns the exact number of core.Span elements r.spans will
// append for content, so callers allocate the backing slice once without
// repeated 1.6 KB-per-element slice doublings.
func countInlineSpans(content []Inline) int {
	n := 0
	for _, in := range content {
		switch in := in.(type) {
		case Text, Code, Keyboard, Math, Image, Break, FootnoteReference, Custom:
			n++
		case Strong:
			n += countInlineSpans(in.Content)
		case Emphasis:
			n += countInlineSpans(in.Content)
		case Strikethrough:
			n += countInlineSpans(in.Content)
		case Underline:
			n += countInlineSpans(in.Content)
		case Mark:
			n += countInlineSpans(in.Content)
		case Span:
			n += countInlineSpans(in.Content)
		case Spoiler:
			n += countInlineSpans(in.Content)
		case Superscript:
			n += countInlineSpans(in.Content)
		case Subscript:
			n += countInlineSpans(in.Content)
		case Small:
			n += countInlineSpans(in.Content)
		case Link:
			n += countInlineSpans(in.Content)
		}
	}
	return n
}

// blockAt builds b. live, when set, gives b as it grows, which the texts whose content its frame leaves out follow; first drops a heading's top margin; depth is how many lists b is in; caret puts the streaming caret at its end; at is its place, which a search names its texts by.
func (r *renderer) blockAt(cx *core.Scope, b Block, live func() Block, first bool, depth int, caret func() bool, at TextRef) core.Node {
	// Blocks with no text of their own to end take the caret on a line
	// after them.
	after := func(n core.Node) core.Node {
		if caret == nil {
			return n
		}
		return core.Group{n, core.Show{When: caret, Then: func(*core.Scope) core.Node { return r.caret }}}
	}
	switch b := b.(type) {
	case Paragraph:
		if images, ok := onlyImages(b.Content); ok {
			nodes := make([]core.Node, len(images))
			for i, im := range images {
				nodes[i] = r.image(cx, im.image, im.url, im.title)
			}
			return after(core.Group(nodes))
		}
		var content func() []Inline
		if live != nil {
			content = func() []Inline { return grown(live, b).Content }
		}
		return r.inlineText(cx, at, b.Content, content, caret, core.SelectionBlock{Kind: core.SelectionBlockParagraph},
			core.Text{Class: r.class(PartParagraph), StyleFunc: r.partStyleFunc(PartParagraph)})
	case Heading:
		level := min(max(b.Level, 1), 6)
		heading := func() core.Style {
			s := r.style(PartHeading, PartHeading1+Part(level-1))
			if first {
				s.Margin.Top = 0
			}
			return s
		}
		var content func() []Inline
		if live != nil {
			content = func() []Inline { return grown(live, b).Content }
		}
		text := r.inlineText(cx, at, b.Content, content, caret, core.SelectionBlock{Kind: core.SelectionBlockHeading, Level: level},
			core.Text{Class: r.class(PartHeading, PartHeading1+Part(level-1)), StyleFunc: heading, Role: core.RoleHeader, AccessibilityLevel: func() int { return level }})
		if r.tv.Headings != nil {
			// A search has a ref of its own on the text.
			if text.Ref == nil {
				text.Ref = new(core.Ref)
			}
			r.tv.Headings.shows(cx, func() string {
				if live != nil {
					return grown(live, b).Anchor
				}
				return b.Anchor
			}, text.Ref)
		}
		return text
	case Blockquote:
		var quoted func() []Block
		if live != nil {
			quoted = func() []Block { return grown(live, b).Children }
		}
		children := r.blocksAt(cx, b.Children, quoted, depth, caret, at)
		if b.Alert == AlertNone {
			return core.View{Class: r.class(PartBlockquote), StyleFunc: r.partStyleFunc(PartBlockquote),
				SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockQuote}, Children: children}
		}
		alert := []Part{PartBlockquote, PartAlert, PartAlertNote + Part(b.Alert-AlertNote)}
		kind := selectionAlertName(b.Alert)
		a := b.Alert
		return core.View{Class: r.class(alert...), StyleFunc: func() core.Style { return r.style(alert...) },
			SelectionBlockFunc: func() *core.SelectionBlock {
				return &core.SelectionBlock{Kind: core.SelectionBlockQuote, Alert: kind, Title: alertTitle(cx, a)}
			},
			Children: []core.Node{
				r.selectable(core.Text{ContentFunc: func() string { return alertTitle(cx, b.Alert) }, Class: r.class(PartAlertTitle), StyleFunc: r.partStyleFunc(PartAlertTitle), SelectionBlock: selectionIgnore}),
				core.View{Class: r.class(PartAlertContent), StyleFunc: r.partStyleFunc(PartAlertContent), Children: children},
			}}
	case List:
		var liveList func() List
		if live != nil {
			liveList = func() List { return grown(live, b) }
		}
		return r.list(cx, b, liveList, depth, caret, at)
	case CodeBlock:
		if p, ok := r.codePlugin(b); ok && !hasCaret(caret) {
			if p.SelectableDrawing {
				return after(r.selectableDrawing(func(cx *core.Scope) core.Node { return p.RenderCode(cx, b) }))
			}
			return after(r.drawing(core.SelectionBlock{Kind: core.SelectionBlockCode, Language: b.Language, Meta: b.Meta,
				Inlines: []core.SelectionInline{{Kind: core.SelectionInlineText, Text: b.Code, UTF16Len: 1}}},
				"```"+b.Language+"\n"+b.Code+"\n```", func(cx *core.Scope) core.Node { return p.RenderCode(cx, b) }))
		}
		if r.tv.RenderCodeBlock != nil {
			return after(r.tv.RenderCodeBlock(cx, b))
		}
		var code func() CodeBlock
		if live != nil {
			code = func() CodeBlock { return grown(live, b) }
		}
		return r.code(cx, b, code, caret, at)
	case Table:
		var table func() Table
		if live != nil {
			table = func() Table { return grown(live, b) }
		}
		return r.table(cx, b, table, caret, at)
	case Rule:
		return after(core.View{Class: r.class(PartRule), StyleFunc: r.partStyleFunc(PartRule),
			SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockRule}})
	case Details:
		return after(r.details(cx, b, depth, at))
	case Math:
		if render := r.math(); render != nil {
			b.Display = true
			return after(r.drawing(core.SelectionBlock{Kind: core.SelectionBlockMath, TeX: b.TeX,
				Inlines: []core.SelectionInline{{Kind: core.SelectionInlineMath, Text: b.TeX, UTF16Len: 1}}},
				"$$\n"+b.TeX+"\n$$", func(cx *core.Scope) core.Node { return render(cx, b) }))
		}
		mathInlines := []core.SelectionInline{{Kind: core.SelectionInlineMath, Text: b.TeX}}
		if hasCaret(caret) {
			mathInlines = append(mathInlines, core.SelectionInline{Kind: core.SelectionInlineSkip, UTF16Len: 1})
			return r.searched(cx, at, core.Text{Spans: r.caretSpans([]core.Span{{Content: b.TeX}}, true), Class: r.class(PartMathBlock), StyleFunc: r.partStyleFunc(PartMathBlock),
				SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockMath, TeX: b.TeX, Inlines: mathInlines}})
		}
		return r.searched(cx, at, core.Text{Content: b.TeX, Class: r.class(PartMathBlock), StyleFunc: r.partStyleFunc(PartMathBlock),
			SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockMath, TeX: b.TeX, Inlines: mathInlines}})
	case Custom:
		if r.tv.RenderCustomLive != nil {
			liveCustom := func() Custom { return b }
			if live != nil {
				liveCustom = func() Custom {
					if g, ok := live().(Custom); ok && g.Name == b.Name {
						return g
					}
					return b
				}
			}
			if r.renders(b.Name) {
				if live == nil {
					if n := r.pluginCustom(cx, b); n != nil {
						return after(n)
					}
					if n := core.Untracked(cx, func() core.Node { return r.tv.RenderCustomLive(cx, b.Name, liveCustom) }); n != nil {
						return after(n)
					}
					return r.staticCustom(cx, b, nil, depth, caret, at, after, false)
				}
				pluginActive := core.NewSignal(cx, false)
				pluginSlot := core.Dynamic(func(cx *core.Scope) core.Node {
					cur := liveCustom()
					n := r.pluginCustom(cx, cur)
					pluginActive.Set(n != nil)
					if n != nil {
						return after(n)
					}
					return nil
				})
				fallbackSlot := core.Show{
					When: func() bool { return !pluginActive.Get() },
					Then: func(cx *core.Scope) core.Node {
						cur := core.Untracked(cx, liveCustom)
						if n := core.Untracked(cx, func() core.Node { return r.tv.RenderCustomLive(cx, cur.Name, liveCustom) }); n != nil {
							return after(n)
						}
						return r.liveStaticCustom(cx, liveCustom, live, depth, caret, at, after)
					},
				}
				return core.Group{pluginSlot, fallbackSlot}
			}
			if n := core.Untracked(cx, func() core.Node { return r.tv.RenderCustomLive(cx, b.Name, liveCustom) }); n != nil {
				return after(n)
			}
			if live != nil {
				return r.liveStaticCustom(cx, liveCustom, live, depth, caret, at, after)
			}
			return r.staticCustom(cx, b, nil, depth, caret, at, after, false)
		}
		return r.staticCustom(cx, b, live, depth, caret, at, after, true)
	}
	return nil
}

func (r *renderer) liveStaticCustom(cx *core.Scope, liveCustom func() Custom, live func() Block, depth int, caret func() bool, at TextRef, after func(core.Node) core.Node) core.Node {
	staticFrame := core.NewMemoFunc(cx, func() Custom {
		cur := liveCustom()
		if r.tv.RenderCustom == nil && !r.renders(cur.Name) && len(cur.Children) > 0 {
			cur.Children = r.frames(cur.Children)
		}
		return cur
	}, equal[Custom])
	return core.Dynamic(func(cx *core.Scope) core.Node {
		staticFrame.Get()
		return r.staticCustom(cx, core.Untracked(cx, liveCustom), live, depth, caret, at, after, false)
	})
}

func (r *renderer) staticCustom(cx *core.Scope, b Custom, live func() Block, depth int, caret func() bool, at TextRef, after func(core.Node) core.Node, tryPlugins bool) core.Node {
	if tryPlugins {
		if n := r.pluginCustom(cx, b); n != nil {
			return after(n)
		}
	}
	if r.tv.RenderCustom != nil {
		if n := r.tv.RenderCustom(cx, b); n != nil {
			return after(n)
		}
	}
	switch {
	case len(b.Children) > 0:
		var children func() []Block
		if live != nil {
			children = func() []Block { return grown(live, b).Children }
		}
		return core.View{Class: r.class(PartCustom), StyleFunc: func() core.Style { return r.style(PartCustom) }, Children: r.blocksAt(cx, b.Children, children, depth, caret, at)}
	case len(b.Content) > 0:
		return r.inlineText(cx, at, b.Content, nil, caret, core.SelectionBlock{Kind: core.SelectionBlockParagraph},
			core.Text{Class: r.class(PartCustom), StyleFunc: func() core.Style { return r.style(PartCustom) }})
	}
	customInlines := []core.SelectionInline{{Kind: core.SelectionInlineText, Text: b.Text}}
	if hasCaret(caret) {
		customInlines = append(customInlines, core.SelectionInline{Kind: core.SelectionInlineSkip, UTF16Len: 1})
		return r.searched(cx, at, core.Text{Spans: r.caretSpans([]core.Span{{Content: b.Text}}, true), Class: r.class(PartCustom), StyleFunc: func() core.Style { return r.style(PartCustom) },
			SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockParagraph, Inlines: customInlines}})
	}
	return r.searched(cx, at, core.Text{Content: b.Text, Class: r.class(PartCustom), StyleFunc: func() core.Style { return r.style(PartCustom) },
		SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockParagraph, Inlines: customInlines}})
}

// codePlugin is the first plugin whose RenderCode draws b's language.
func (r *renderer) codePlugin(b CodeBlock) (Plugin, bool) {
	for _, p := range r.plugins {
		if p.RenderCode != nil && p.CodeLanguage != "" && strings.EqualFold(p.CodeLanguage, b.Language) {
			return p, true
		}
	}
	return Plugin{}, false
}

// math is the plugins' first RenderMath, nil when none typesets formulas.
func (r *renderer) math() func(*core.Scope, Math) core.Node {
	for _, p := range r.plugins {
		if p.RenderMath != nil {
			return p.RenderMath
		}
	}
	return nil
}

// renders reports whether a plugin renders custom nodes named name.
func (r *renderer) renders(name string) bool {
	for _, p := range r.plugins {
		if p.Render != nil && p.Extension.Name == name {
			return true
		}
	}
	return false
}

// pluginCustom shows a custom node through the plugins' renderers; nil when none shows it.
func (r *renderer) pluginCustom(cx *core.Scope, b Custom) core.Node {
	for _, p := range r.plugins {
		if p.Render != nil && p.Extension.Name == b.Name {
			if n := p.Render(cx, b); n != nil {
				return n
			}
		}
	}
	return nil
}

// custom shows a custom node through the plugins' renderers, then
// RenderCustom; nil when neither shows it.
func (r *renderer) custom(cx *core.Scope, b Custom) core.Node {
	if n := r.pluginCustom(cx, b); n != nil {
		return n
	}
	if r.tv.RenderCustom != nil {
		return r.tv.RenderCustom(cx, b)
	}
	return nil
}

// details shows a disclosure: its summary, which a press opens and closes, and its blocks, made each time it opens, so a search finds them only while it is open.
func (r *renderer) details(cx *core.Scope, d Details, depth int, at TextRef) core.Node {
	open := core.NewSignal(cx, d.Open)
	return core.View{Class: r.class(PartDetails), StyleFunc: func() core.Style { return r.style(PartDetails) },
		SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockDetails},
		Children: []core.Node{
			core.View{Class: r.class(PartSummary), StyleFunc: func() core.Style { return r.style(PartSummary) }, Role: core.RoleButton, OnPress: func(core.PressEvent) { open.Set(!open.Get()) },
				Children: []core.Node{
					r.selectable(core.Text{ContentFunc: func() string {
						if open.Get() {
							return "▾"
						}
						return "▸"
					}, Class: r.class(PartSummaryMarker), StyleFunc: func() core.Style { return r.style(PartSummaryMarker) }, SelectionBlock: selectionIgnore}),
					r.inlineText(cx, at.child(-1), d.Summary, nil, nil, core.SelectionBlock{Kind: core.SelectionBlockSummary}, core.Text{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)}}),
				}},
			core.Show{When: open.Get, Then: func(cx *core.Scope) core.Node {
				return core.Group(r.blocks(cx, d.Children, depth, at))
			}},
		}}
}

var bullets = [...]string{"•", "◦", "▪"}

// list builds l; live, when set, gives the list as its items and looseness grow.
func (r *renderer) list(cx *core.Scope, l List, live func() List, depth int, caret func() bool, at TextRef) core.Node {
	kind := PartUnorderedList
	if l.Ordered {
		kind = PartOrderedList
	}
	var items []core.Node
	loose := func() bool { return l.Loose }
	if live == nil {
		items = make([]core.Node, len(l.Items))
		for i, item := range l.Items {
			items[i] = r.listItem(cx, l, item, nil, i, depth, nil, at.child(i))
		}
	} else {
		loose = core.NewMemo(cx, func() bool { return live().Loose }).Get
		type itemRow struct {
			index int
			item  ListItem
		}
		rows := func() []itemRow {
			source := live().Items
			out := make([]itemRow, len(source))
			for i, item := range source {
				out[i] = itemRow{i, item}
			}
			return out
		}
		count := core.NewMemo(cx, func() int { return len(live().Items) })
		items = []core.Node{core.Each(rows, func(row itemRow) int { return row.index },
			func(cx *core.Scope, row func() itemRow, index func() int) core.Node {
				item := core.NewMemoFunc(cx, func() ListItem { return row().item }, equal[ListItem])
				i := index()
				return r.listItem(cx, l, item.Get(), item.Get, i, depth, tailCaret(cx, caret, index, count.Get), at.child(i))
			})}
	}
	view := core.View{Class: r.class(PartList, kind), StyleFunc: func() core.Style { return r.style(PartList, kind) },
		Children: items}
	if live == nil {
		view.SelectionBlock = &core.SelectionBlock{Kind: core.SelectionBlockList, Ordered: l.Ordered, Start: l.Start, Loose: l.Loose}
	} else {
		view.SelectionBlockFunc = func() *core.SelectionBlock {
			return &core.SelectionBlock{Kind: core.SelectionBlockList, Ordered: l.Ordered, Start: l.Start, Loose: loose()}
		}
	}
	return view
}

func (r *renderer) listItem(cx *core.Scope, l List, item ListItem, live func() ListItem, index, depth int, caret func() bool, at TextRef) core.Node {
	type taskState struct{ task, done bool }
	state := func() taskState { return taskState{item.Task, item.Done} }
	var children func() []Block
	if live != nil {
		state = core.NewMemo(cx, func() taskState {
			item := live()
			return taskState{item.Task, item.Done}
		}).Get
		children = func() []Block { return live().Children }
	}
	makeMarker := func(cx *core.Scope) core.Node {
		task := state()
		if task.task {
			parts := []Part{PartTaskMarker}
			check := ""
			if task.done {
				parts = append(parts, PartTaskMarkerChecked)
				check = "✓"
			}
			checked := func() bool { return task.done }
			var mark core.Node
			if r.tv.TaskCheckbox != nil {
				mark = r.tv.TaskCheckbox(cx, checked)
			} else {
				mark = r.selectable(core.Text{Content: check, SelectionBlock: selectionIgnore})
			}
			return core.View{Class: r.class(parts...), StyleFunc: func() core.Style { return r.style(parts...) },
				Role: core.RoleCheckbox, Checked: checked, SelectionBlock: selectionIgnore, Children: []core.Node{mark}}
		}
		marker := bullets[depth%len(bullets)]
		if l.Ordered {
			marker = strconv.Itoa(l.Start+index) + "."
		}
		return r.selectable(core.Text{Content: marker, Class: r.class(PartListMarker),
			StyleFunc: r.partStyleFunc(PartListMarker), SelectionBlock: selectionIgnore})
	}
	var marker core.Node = core.Dynamic(makeMarker)
	if live == nil {
		marker = makeMarker(cx)
	}
	var body []core.Node
	if live == nil {
		body = r.blocksWithTask(cx, item.Children, depth+1, at, item.Task && item.Done)
	} else {
		task := core.NewMemo(cx, func() bool { return state().task }).Get
		done := core.NewMemo(cx, func() bool {
			t := state()
			return t.task && t.done
		}).Get
		body = r.liveBlocks(cx, children, depth+1, caret, at, task, done)
	}
	return core.View{Class: r.class(PartListItem), StyleFunc: r.partStyleFunc(PartListItem),
		SelectionBlockFunc: func() *core.SelectionBlock {
			task := state()
			return &core.SelectionBlock{Kind: core.SelectionBlockListItem, Index: index, Task: task.task, Done: task.done}
		},
		Children: []core.Node{
			marker,
			core.View{Class: r.class(PartListItemContent),
				StyleFunc: r.partStyleFunc(PartListItemContent),
				Children:  body},
		}}
}

// code builds c; live, when set, gives it as it grows.
func (r *renderer) code(cx *core.Scope, c CodeBlock, live func() CodeBlock, caret func() bool, at TextRef) core.Node {
	current := func() CodeBlock { return c }
	if live != nil {
		current = live
	}
	var parts codeParts
	// The code recolors in place as the highlighter's colors change (the appearance, a lexer done) and grows in place as it streams in, the caret, made once, kept at its end. A search's parts go over the highlighter's colors.
	spans := func() []core.Span {
		c := current()
		var highlights []Highlight
		if r.tv.Highlighter != nil {
			highlights = r.tv.Highlighter(c)
		}
		return r.caretSpans(parts.spans(c.Code, highlights), hasCaret(caret))
	}
	// Code reads left to right in every language, as a browser shows <pre>
	// in an RTL page with dir="ltr": unpinned, the bidi algorithm moves a
	// line's trailing punctuation to its other end.
	code := r.searched(cx, at, core.Text{SpansFunc: spans, Class: r.class(PartCodeBlockCode),
		StyleFunc: func() core.Style {
			return core.Style{WritingDirection: core.WritingLTR}.Merge(r.style(PartCodeBlockCode))
		},
		SelectionBlockFunc: func() *core.SelectionBlock {
			cur := current()
			var inlines []core.SelectionInline
			if cur.Code != "" {
				inlines = append(inlines, core.SelectionInline{Kind: core.SelectionInlineText, Text: cur.Code})
			}
			if hasCaret(caret) {
				inlines = append(inlines, core.SelectionInline{Kind: core.SelectionInlineSkip, UTF16Len: 1})
			}
			return &core.SelectionBlock{Kind: core.SelectionBlockCode, Language: cur.Language, Meta: cur.Meta, Inlines: inlines}
		}})
	var scroll core.Node = core.Scroll{Horizontal: true, HideIndicator: r.tv.NoCodeBlockScrollbar,
		Class: r.class(PartCodeBlockScroll), StyleFunc: r.partStyleFunc(PartCodeBlockScroll), Children: []core.Node{code}}
	if r.tv.CodeBlockMaxLines > 0 {
		inner := scroll
		scroll = core.Scroll{NoShrink: true, HideIndicator: r.tv.NoCodeBlockScrollbar, StyleFunc: func() core.Style {
			if h := r.codeBlockMaxHeight(); h > 0 {
				return core.Style{MaxHeight: core.Pt(h)}
			}
			return core.Style{}
		}, Children: []core.Node{inner}}
	}
	children := []core.Node{scroll}
	if len(r.tv.CodeBlockActions) > 0 {
		// Build the actions once and read the latest code on press so a
		// streaming code block keeps its action buttons (and copy feedback)
		// mounted across updates.
		latest := func() CodeBlock { return core.Untracked(cx, current) }
		actions := make([]core.Node, len(r.tv.CodeBlockActions))
		for i, a := range r.tv.CodeBlockActions {
			actions[i] = r.codeAction(cx, a, latest)
		}
		children = append(children, core.View{
			Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Direction: core.Row},
			Class: r.class(PartCodeBlockHeader), StyleFunc: func() core.Style { return r.style(PartCodeBlockHeader) },
			SelectionBlock: selectionIgnore,
			Children:       actions,
		})
	}
	return core.View{Class: r.class(PartCodeBlock), StyleFunc: func() core.Style {
		s := core.Style{LayoutDirection: core.DirectionLTR}
		if r.tv.CodeBlockMaxLines > 0 {
			s.FlexShrink = core.NoShrink
		}
		return s.Merge(r.style(PartCodeBlock))
	}, Children: children}
}

// codeBlockMaxHeight is the height of CodeBlockMaxLines lines of code
// with PartCodeBlockScroll's and PartCodeBlockCode's vertical chrome, or 0
// when the parts give the code no line height.
func (r *renderer) codeBlockMaxHeight() core.Points {
	var size, lineHeight, multiple core.Points
	for _, p := range []Part{PartRoot, PartCodeBlock, PartCodeBlockScroll, PartCodeBlockCode} {
		s := r.style(p)
		if s.FontSize != 0 {
			size = s.FontSize
		}
		if s.LineHeight != 0 || s.LineHeightEm != 0 || s.LineHeightMultiple != 0 {
			lineHeight, multiple = 0, 0
			switch {
			case s.LineHeightMultiple > 0:
				multiple = core.Points(s.LineHeightMultiple)
			case s.LineHeightEm != 0:
				if size != 0 {
					lineHeight = core.Points(s.LineHeightEm) * size
				}
			case s.LineHeight != 0:
				lineHeight = s.LineHeight
			}
		}
	}
	if multiple != 0 {
		lineHeight = multiple * size
	}
	if lineHeight <= 0 {
		return 0
	}
	if scale := core.Points(r.cx.Env().FontScale()); scale > 0 && scale != 1 {
		lineHeight *= scale
	}
	scrollStyle := r.style(PartCodeBlockScroll)
	codeStyle := r.style(PartCodeBlockCode)
	extra := scrollStyle.Padding.Top + scrollStyle.Padding.Bottom + verticalBorders(scrollStyle) +
		scrollStyle.Margin.Top + scrollStyle.Margin.Bottom +
		codeStyle.Padding.Top + codeStyle.Padding.Bottom + verticalBorders(codeStyle) +
		codeStyle.Margin.Top + codeStyle.Margin.Bottom
	return core.Points(r.tv.CodeBlockMaxLines)*lineHeight + extra
}

func verticalBorders(s core.Style) core.Points {
	if s.BorderStyle == core.BorderNone || s.BorderStyle == core.BorderHidden {
		return 0
	}
	if s.Borders != (core.Edges{}) {
		return s.Borders.Top + s.Borders.Bottom
	}
	return 2 * s.BorderWidth
}

// codeAction is a code block's action button.
func (r *renderer) codeAction(cx *core.Scope, action CodeAction, latest func() CodeBlock) core.Node {
	done := core.NewSignal(cx, false)
	var stop func() bool
	name := action.ID
	label := cmp.Or(action.Label, name)
	a := CodeBlockAction{ID: name, Label: action.Label, Code: latest(), Done: done.Get}
	var content core.Node = r.selectable(core.Text{Content: label})
	if r.tv.RenderCodeBlockAction != nil {
		content = r.tv.RenderCodeBlockAction(cx, a)
	}
	return core.View{
		Class:     r.class(PartCodeBlockAction),
		StyleFunc: func() core.Style { return r.style(PartCodeBlockAction) },
		// Reach the accessibility press floor around small code block actions
		// (44 pt on coarse/touch pointers, 28 pt on fine pointers) without
		// changing the drawn frame; hit slop never takes a press from a
		// neighbor whose own bounds hold the point.
		HitSlopFunc: func() core.Edges {
			if cx.Env().Pointer() == core.PointerCoarse {
				return core.All(10)
			}
			return core.All(2)
		},
		Role:  core.RoleButton,
		Label: label,
		OnPress: func(core.PressEvent) {
			c := latest()
			if name == CopyAction {
				cx.SetClipboard(c.Code)
				if stop != nil {
					stop()
				}
				done.Set(true)
				stop = cx.AfterFunc(copiedFor, func() { done.Set(false) })
			}
			if r.tv.OnCodeBlockAction != nil {
				r.tv.OnCodeBlockAction(CodeActionEvent{ID: name, Code: c})
			}
		},
		Children: []core.Node{content}}
}

// codePartLines are the line multiples at which a streaming code block splits
// its spans into settled chunks: whole 256-line runs, whole 16-line runs, and
// the active tail.
var codePartLines = [2]int{256, 16}

type codePart struct {
	start, end int
	text       string
	highlights []Highlight
	spans      []core.Span
}

// codeParts caches highlighted spans for settled line chunks of a growing code
// block so streaming tokens rebuild only the active tail's spans.
type codeParts struct {
	lastCode  string
	lastLines int
	lastEnds  [2]int
	parts     [3]codePart
}

func (cp *codeParts) ends(code string) [2]int {
	at := 0
	line := 0
	var ends [2]int
	if cp.lastCode != "" && strings.HasPrefix(code, cp.lastCode) {
		at = len(cp.lastCode)
		line = cp.lastLines
		ends = cp.lastEnds
	}
	for at < len(code) {
		nl := strings.IndexByte(code[at:], '\n')
		if nl < 0 {
			break
		}
		at += nl + 1
		line++
		if line%codePartLines[0] == 0 {
			ends[0] = at
		}
		if line%codePartLines[1] == 0 {
			ends[1] = at
		}
	}
	cp.lastCode = code
	cp.lastLines = line
	cp.lastEnds = ends
	return ends
}

func (cp *codeParts) spans(code string, highlights []Highlight) []core.Span {
	if code == "" {
		cp.lastCode = ""
		cp.lastLines = 0
		cp.lastEnds = [2]int{}
		cp.parts = [3]codePart{}
		return []core.Span{{Content: ""}}
	}
	ends := cp.ends(code)
	if ends[1] == 0 {
		// Short block (< 16 lines): single part.
		cp.parts[0] = codePart{}
		cp.parts[1] = codePart{}
		if cp.parts[2].start == 0 && cp.parts[2].end == len(code) && cp.parts[2].text == code && sameHighlights(cp.parts[2].highlights, highlights) {
			return cp.parts[2].spans
		}
		sp := slices.Clip(codeSpans(code, highlights))
		cp.parts[2] = codePart{start: 0, end: len(code), text: code, highlights: highlights, spans: sp}
		return sp
	}
	ranges := [3][2]int{{0, ends[0]}, {ends[0], ends[1]}, {ends[1], len(code)}}
	total := 0
	for i, rg := range ranges {
		start, end := rg[0], rg[1]
		if start == end {
			cp.parts[i] = codePart{}
			continue
		}
		sub := highlightsInRange(highlights, start, end)
		partText := code[start:end]
		if cp.parts[i].start == start && cp.parts[i].end == end && cp.parts[i].text == partText && sameHighlights(cp.parts[i].highlights, sub) {
			total += len(cp.parts[i].spans)
			continue
		}
		sp := codeRangeSpans(code, start, end, sub)
		cp.parts[i] = codePart{start: start, end: end, text: partText, highlights: sub, spans: sp}
		total += len(sp)
	}
	out := make([]core.Span, 0, total)
	for i := range cp.parts {
		out = append(out, cp.parts[i].spans...)
	}
	if len(out) == 0 {
		return []core.Span{{Content: ""}}
	}
	return out
}

func highlightsInRange(highlights []Highlight, start, end int) []Highlight {
	if len(highlights) == 0 {
		return nil
	}
	from := 0
	// Binary search for the first highlight with End > start.
	lo, hi := 0, len(highlights)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if highlights[mid].End <= start {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	from = lo
	to := from
	for to < len(highlights) && highlights[to].Start < end {
		to++
	}
	if from >= to {
		return nil
	}
	return highlights[from:to]
}

func sameHighlights(a, b []Highlight) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] {
		return true
	}
	for i := range a {
		if a[i].Start != b[i].Start ||
			a[i].End != b[i].End ||
			a[i].Class != b[i].Class ||
			!sameHighlightStyle(&a[i].Style, &b[i].Style) {
			return false
		}
	}
	return true
}

func sameHighlightStyle(a, b *core.Style) bool {
	return a.Color == b.Color &&
		a.Background == b.Background &&
		a.FontWeight == b.FontWeight &&
		a.FontStyle == b.FontStyle &&
		a.TextDecoration == b.TextDecoration &&
		a.TextDecorationColor == b.TextDecorationColor &&
		a.Opacity == b.Opacity &&
		a.CornerRadius == b.CornerRadius &&
		a.FontSize == b.FontSize &&
		a.FontFamily == b.FontFamily
}

func codeRangeSpans(code string, start, end int, highlights []Highlight) []core.Span {
	boundary := func(i int) bool { return i == len(code) || utf8.RuneStart(code[i]) }
	spanCount := 0
	at := start
	for _, h := range highlights {
		hs, he := max(h.Start, start), min(h.End, end)
		if hs < at || he <= hs || he > end || !boundary(hs) || !boundary(he) {
			continue
		}
		if hs > at {
			spanCount++
		}
		spanCount++
		at = he
	}
	if at < end {
		spanCount++
	}
	if spanCount == 0 {
		return nil
	}
	out := make([]core.Span, 0, spanCount)
	at = start
	for _, h := range highlights {
		hs, he := max(h.Start, start), min(h.End, end)
		if hs < at || he <= hs || he > end || !boundary(hs) || !boundary(he) {
			continue
		}
		if hs > at {
			out = append(out, core.Span{Content: code[at:hs]})
		}
		out = append(out, core.Span{Content: code[hs:he], Class: h.Class, Style: h.Style})
		at = he
	}
	if at < end {
		out = append(out, core.Span{Content: code[at:end]})
	}
	return out
}

// codeSpans splits code into spans at the highlights that are in order,
// apart and on character boundaries.
func codeSpans(code string, highlights []Highlight) []core.Span {
	out := codeRangeSpans(code, 0, len(code), highlights)
	if len(out) == 0 {
		return []core.Span{{Content: ""}}
	}
	return out
}

// tableGridChunk is the number of rows placed in each grid block of a
// streaming table, keeping layout updates bounded to the active block.
const tableGridChunk = 32

type tableTracks struct {
	tracks string
	shrink string
	total  core.Points
}

func (t tableTracks) columns(noScroll bool) string {
	if noScroll {
		return t.shrink
	}
	return t.tracks
}

// columnFloorEm is a column's minimum width in ems from its widest line's
// estimated width: narrow columns stay whole, medium ones wrap at 8 em,
// and wide ones cap at 14 em.
func columnFloorEm(content float64) float64 {
	return min(content+2, min(max(content/2, 8), 14))
}

// columnShareEm is a column's estimated unwrapped width in ems (widest line
// plus 2 em padding), at least its floor and 1, used as its fr track weight.
func columnShareEm(content, floorEm float64) float64 {
	return max(content+2, floorEm, 1)
}

// formatTableTracks builds grid-template-columns tracks and their total floor
// width. Each column is minmax(floor, share fr), sharing spare width in
// proportion to estimated content rather than measured auto max-content so
// growing cells and re-measured rows never shift columns on every update.
// shrink drops each column's floor to 0px for NoTableScroll tables.
func formatTableTracks(content []float64, em core.Points) tableTracks {
	var tracks, shrink strings.Builder
	tracks.Grow(len(content) * 28)
	shrink.Grow(len(content) * 22)
	var numBuf [32]byte
	var total float64
	for i, c := range content {
		floorEm := columnFloorEm(c)
		floorPx := floorEm * float64(em)
		share := columnShareEm(c, floorEm)
		total += floorPx
		if i > 0 {
			tracks.WriteByte(' ')
			shrink.WriteByte(' ')
		}
		tracks.WriteString("minmax(")
		tracks.Write(strconv.AppendFloat(numBuf[:0], floorPx, 'f', 2, 64))
		tracks.WriteString("px, ")
		shareBytes := strconv.AppendFloat(numBuf[:0], share, 'f', 2, 64)
		tracks.Write(shareBytes)
		tracks.WriteString("fr)")
		shrink.WriteString("minmax(0px, ")
		shrink.Write(shareBytes)
		shrink.WriteString("fr)")
	}
	return tableTracks{tracks: tracks.String(), shrink: shrink.String(), total: core.Points(total)}
}

func tableGridTracks(t Table, em core.Points) tableTracks {
	cols := t.Columns()
	content := make([]float64, cols)
	rows := append([][]TableCell{t.Head}, t.Rows...)
	for _, row := range rows {
		col := 0
		for _, c := range row {
			if c.span() == 1 && col < cols {
				content[col] = max(content[col], textWidth(PlainText(c.Content)))
			}
			col += c.span()
		}
	}
	return formatTableTracks(content, em)
}

type tableRowEntry struct {
	cells   []TableCell
	content []float64 // running max textWidth per column through this row
}

// tableRowCache maintains running per-column estimated widths across streaming
// table updates so appending or editing the tail row does not rescan settled
// rows, and shrinking or replacing the tail restores prior maxima directly.
type tableRowCache struct {
	cols int
	rows []tableRowEntry
}

func sameTableRow(a, b []TableCell) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func (c *tableRowCache) update(t Table) []float64 {
	cols := t.Columns()
	if cols == 0 {
		c.cols = 0
		c.rows = nil
		return nil
	}
	if c.cols != cols {
		c.cols = cols
		c.rows = c.rows[:0]
	}
	totalRows := 1 + len(t.Rows)
	rowAt := func(i int) []TableCell {
		if i == 0 {
			return t.Head
		}
		return t.Rows[i-1]
	}
	same := 0
	for same < len(c.rows) && same < totalRows && sameTableRow(c.rows[same].cells, rowAt(same)) {
		same++
	}
	c.rows = c.rows[:same]
	for i := same; i < totalRows; i++ {
		row := rowAt(i)
		widths := make([]float64, cols)
		if i > 0 {
			copy(widths, c.rows[i-1].content)
		}
		col := 0
		for _, cell := range row {
			if cell.span() == 1 && col < cols {
				if w := textWidth(PlainText(cell.Content)); w > widths[col] {
					widths[col] = w
				}
			}
			col += cell.span()
		}
		c.rows = append(c.rows, tableRowEntry{cells: row, content: widths})
	}
	if len(c.rows) == 0 {
		return nil
	}
	return c.rows[len(c.rows)-1].content
}

// table lays the cells out on shared column tracks, so columns line up across
// rows: each column takes a share of width proportional to its estimated
// content, wraps down to a floor when narrower, and below the floors the table
// scrolls. live, when set, lays rows out in fixed-size grid blocks and updates
// rows and cells in place as the table grows.
func (r *renderer) table(cx *core.Scope, t Table, live func() Table, caret func() bool, at TextRef) core.Node {
	// The floors are estimates, made with the font size at hand.
	cellEm := func() core.Points {
		if em := r.style(PartTableCell).FontSize; em != 0 {
			return em
		}
		return core.DefaultFontSize
	}
	if live == nil {
		return r.staticTable(cx, t, core.Untracked(cx, cellEm), caret, at)
	}
	var rowCache tableRowCache
	tracks := core.NewMemo(cx, func() tableTracks { return formatTableTracks(rowCache.update(live()), cellEm()) })
	cols := core.NewMemo(cx, func() int { return live().Columns() })
	align := core.NewMemoFunc(cx, func() []ColumnAlign { return live().Align }, slices.Equal)
	rowCount := core.NewMemo(cx, func() int { return 1 + len(live().Rows) })
	chunkCount := core.NewMemo(cx, func() int { return (rowCount.Get() + tableGridChunk - 1) / tableGridChunk })
	chunkIndices := func() []int {
		n := chunkCount.Get()
		out := make([]int, n)
		for i := range n {
			out[i] = i
		}
		return out
	}
	type cellEntry struct {
		col  int
		cell TableCell
	}
	type cellPos struct {
		col, span int
	}
	// Rows sit in fixed-size grid blocks sharing the same column tracks: a
	// streamed update dirties only the active block while settled blocks stay
	// cached in layout.
	chunks := []core.Node{core.Each(chunkIndices, func(c int) int { return c },
		func(cx *core.Scope, chunkIdx func() int, _ func() int) core.Node {
			ci := chunkIdx()
			start := ci * tableGridChunk
			end := core.NewMemo(cx, func() int { return min(start+tableGridChunk, rowCount.Get()) })
			rowIndices := func() []int {
				e := end.Get()
				if e <= start {
					return nil
				}
				out := make([]int, e-start)
				for i := range out {
					out[i] = start + i
				}
				return out
			}
			chunkRows := core.Each(rowIndices, func(i int) int { return i },
				func(cx *core.Scope, rowIdx func() int, _ func() int) core.Node {
					i := rowIdx()
					line := core.GridLines{Start: core.GridLine(i%tableGridChunk + 1)}
					rowParts, cellParts := []Part{PartTableRow}, []Part{PartTableCell}
					if i == 0 {
						rowParts, cellParts = append(rowParts, PartTableHead), append(cellParts, PartTableHeaderCell)
					}
					rowBg := core.View{Class: r.class(rowParts...), StyleFunc: func() core.Style {
						return r.style(rowParts...).Merge(core.Style{GridRow: line, GridColumn: core.GridLines{Start: core.GridLine(1), End: core.GridLine(-1)}})
					}}
					rowCells := core.NewMemoFunc(cx, func() []TableCell {
						cur := live()
						if i == 0 {
							return cur.Head
						}
						if i-1 < len(cur.Rows) {
							return cur.Rows[i-1]
						}
						return nil
					}, sameTableRow)
					cellCount := core.NewMemo(cx, func() int { return len(rowCells.Get()) })
					cellIndices := func() []int {
						n := cellCount.Get()
						out := make([]int, n)
						for k := range n {
							out[k] = k
						}
						return out
					}
					cells := core.Each(cellIndices, func(k int) int { return k },
						func(cx *core.Scope, colIdx func() int, _ func() int) core.Node {
							k := colIdx()
							place := at.child(i, k)
							entry := core.NewMemoFunc(cx, func() cellEntry {
								row := rowCells.Get()
								if k >= len(row) {
									return cellEntry{}
								}
								col := 0
								for j := range k {
									col += row[j].span()
								}
								return cellEntry{col: col, cell: row[k]}
							}, equal[cellEntry])
							pos := core.NewMemo(cx, func() cellPos {
								e := entry.Get()
								return cellPos{col: e.col, span: e.cell.span()}
							})
							s := func() core.Style {
								s := r.style(cellParts...)
								p := pos.Get()
								al := align.Get()
								if p.col < len(al) {
									s.TextAlign = [...]core.TextAlign{AlignNone: s.TextAlign, AlignLeft: core.TextAlignStart,
										AlignCenter: core.TextAlignCenter, AlignRight: core.TextAlignEnd}[al[p.col]]
								}
								s.GridRow = line
								s.GridColumn = core.GridLines{Start: core.GridLine(p.col + 1), End: core.GridSpan(p.span)}
								return s
							}
							var lastCell func() bool
							if caret != nil {
								lastCell = core.NewMemo(cx, func() bool {
									p := pos.Get()
									return caret() && i == rowCount.Get()-1 && p.col+p.span >= cols.Get()
								}).Get
							}
							initEntry := entry.GetUntracked()
							initPos := pos.GetUntracked()
							content := func() []Inline { return entry.Get().cell.Content }
							txt := r.inlineText(cx, place, initEntry.cell.Content, content, lastCell,
								core.SelectionBlock{Kind: core.SelectionBlockTableCell, Header: i == 0, Row: i, Col: initPos.col, ColSpan: initPos.span},
								core.Text{Class: r.class(cellParts...), StyleFunc: s})
							if prevSel := txt.SelectionBlockFunc; prevSel != nil {
								txt.SelectionBlockFunc = func() *core.SelectionBlock {
									b := prevSel()
									p := pos.Get()
									b.Col, b.ColSpan = p.col, p.span
									return b
								}
							}
							return txt
						})
					return core.Group{rowBg, cells}
				})
			return core.View{
				StyleFunc: func() core.Style {
					return core.Style{
						Display:             core.DisplayGrid,
						GridTemplateColumns: core.GridTracks(tracks.Get().columns(r.tv.NoTableScroll)),
						Width:               core.Pct(100),
					}
				},
				Children: []core.Node{chunkRows},
			}
		})}
	frameStyle := func() core.Style {
		s := core.Style{Width: core.Pct(100)}
		if !r.tv.NoTableScroll {
			s.MinWidth = core.Pt(tracks.Get().total)
		}
		return s
	}
	var body core.Node
	if r.tv.NoTableScroll {
		body = core.View{StyleFunc: frameStyle, Children: chunks}
	} else {
		body = core.Scroll{Horizontal: true, HideIndicator: r.tv.NoTableScrollbar, Class: r.class(PartTableScroll), StyleFunc: func() core.Style { return r.style(PartTableScroll) },
			Children: []core.Node{core.View{StyleFunc: frameStyle, Children: chunks}}}
	}
	nodes := []core.Node{body}
	if r.tv.RenderTableActions != nil {
		nodes = []core.Node{
			core.View{Class: r.class(PartTableActions), StyleFunc: func() core.Style { return r.style(PartTableActions) }, SelectionBlock: selectionIgnore,
				Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node { return r.tv.RenderTableActions(cx, live()) })}},
			body,
		}
	}
	return core.View{Class: r.class(PartTable), StyleFunc: r.partStyleFunc(PartTable),
		SelectionBlockFunc: func() *core.SelectionBlock {
			return &core.SelectionBlock{Kind: core.SelectionBlockTable, Align: selectionAligns(align.Get())}
		},
		Children: nodes}
}

func (r *renderer) staticTable(cx *core.Scope, t Table, em core.Points, caret func() bool, at TextRef) core.Node {
	cols := t.Columns()
	tr := tableGridTracks(t, em)
	rows := append([][]TableCell{t.Head}, t.Rows...)
	var children []core.Node
	for i, row := range rows {
		line := core.GridLines{Start: core.GridLine(i + 1)}
		rowParts, cellParts := []Part{PartTableRow}, []Part{PartTableCell}
		if i == 0 {
			rowParts, cellParts = append(rowParts, PartTableHead), append(cellParts, PartTableHeaderCell)
		}
		children = append(children, core.View{Class: r.class(rowParts...), StyleFunc: func() core.Style {
			return r.style(rowParts...).Merge(core.Style{GridRow: line, GridColumn: core.GridLines{Start: core.GridLine(1), End: core.GridLine(-1)}})
		}})
		col := 0
		for k, c := range row {
			place := at.child(i, k)
			at, span := col, c.span()
			s := func() core.Style {
				s := r.style(cellParts...)
				if at < len(t.Align) {
					s.TextAlign = [...]core.TextAlign{AlignNone: s.TextAlign, AlignLeft: core.TextAlignStart,
						AlignCenter: core.TextAlignCenter, AlignRight: core.TextAlignEnd}[t.Align[at]]
				}
				s.GridRow = line
				s.GridColumn = core.GridLines{Start: core.GridLine(at + 1), End: core.GridSpan(span)}
				return s
			}
			var lastCell func() bool
			if i == len(rows)-1 && col+c.span() >= cols {
				lastCell = caret
			}
			children = append(children, r.inlineText(cx, place, c.Content, nil, lastCell,
				core.SelectionBlock{Kind: core.SelectionBlockTableCell, Header: i == 0, Row: i, Col: at, ColSpan: span},
				core.Text{Class: r.class(cellParts...), StyleFunc: s}))
			col += c.span()
		}
	}
	grid := core.Style{Display: core.DisplayGrid, GridTemplateColumns: core.GridTracks(tr.columns(r.tv.NoTableScroll)), Width: core.Pct(100)}
	var body core.Node
	if r.tv.NoTableScroll {
		body = core.View{Style: grid, Children: children}
	} else {
		grid.MinWidth = core.Pt(tr.total)
		body = core.Scroll{Horizontal: true, HideIndicator: r.tv.NoTableScrollbar, Class: r.class(PartTableScroll), StyleFunc: func() core.Style { return r.style(PartTableScroll) },
			Children: []core.Node{core.View{Style: grid, Children: children}}}
	}
	nodes := []core.Node{body}
	if r.tv.RenderTableActions != nil {
		nodes = []core.Node{core.View{Class: r.class(PartTableActions), StyleFunc: func() core.Style { return r.style(PartTableActions) }, SelectionBlock: selectionIgnore, Children: []core.Node{r.tv.RenderTableActions(cx, t)}}, body}
	}
	return core.View{Class: r.class(PartTable), StyleFunc: func() core.Style { return r.style(PartTable) },
		SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockTable, Align: selectionAligns(t.Align)},
		Children:       nodes}
}

// textWidth estimates the width of text's widest line in ems: wide (East
// Asian) characters an em, spaces a third, the rest a little over half.
func textWidth(text string) float64 {
	var widest float64
	var w float64
	for i := 0; i < len(text); {
		b := text[i]
		if b < utf8.RuneSelf {
			switch b {
			case '\n':
				widest = max(widest, w)
				w = 0
			case ' ':
				w += 0.3
			default:
				w += 0.6
			}
			i++
			continue
		}
		c, sz := utf8.DecodeRuneInString(text[i:])
		switch {
		case c >= 0x1100 && c <= 0x115f, c >= 0x2e80 && c <= 0xa4cf, c >= 0xac00 && c <= 0xd7a3,
			c >= 0xf900 && c <= 0xfaff, c >= 0xfe30 && c <= 0xfe4f, c >= 0xff00 && c <= 0xff60,
			c >= 0xffe0 && c <= 0xffe6, c >= 0x1f300 && c <= 0x1faff, c >= 0x20000 && c <= 0x3fffd:
			w++
		default:
			w += 0.6
		}
		i += sz
	}
	return max(widest, w)
}

func (r *renderer) footnotes(cx *core.Scope, notes []Footnote) core.Node {
	if len(notes) == 0 {
		return nil
	}
	rows := make([]core.Node, len(notes))
	for i, f := range notes {
		in := TextRef{Footnote: i}
		rows[i] = core.View{Class: r.class(PartFootnote), StyleFunc: func() core.Style { return r.style(PartFootnote) },
			SelectionBlock: &core.SelectionBlock{Kind: core.SelectionBlockFootnote, Label: f.Label, Index: f.Index},
			Children: []core.Node{
				r.selectable(core.Text{Content: strconv.Itoa(f.Index) + ".", Class: r.class(PartFootnoteLabel), StyleFunc: func() core.Style { return r.style(PartFootnoteLabel) }, SelectionBlock: selectionIgnore}),
				core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)}, Children: r.blocks(cx, f.Children, 0, in)},
			}}
	}
	return core.View{Class: r.class(PartFootnotes), StyleFunc: func() core.Style { return r.style(PartFootnotes) }, Children: rows}
}

// inlineContext is what inline content takes from the inline parts around it: their style and classes, the press of the link around it, if any, trail, which names the parts and the link for a keeper, and the text's spoilers.
type inlineContext struct {
	style    func() core.Style
	class    string
	link     func(core.PressEvent)
	menu     func(core.ContextMenuEvent) // the link's menu
	iosMenu  func() []core.MenuItem      // the link's menu on iOS
	tip      core.Node                   // the link's hint
	trail    string
	spoilers *spoilers
}

// in is c inside part p, its style over c's.
func (c inlineContext) in(r *renderer, p Part) inlineContext {
	if c.style == nil {
		c.style = r.partStyleFunc(p)
	} else {
		style := c.style
		c.style = func() core.Style { return style().Merge(r.style1(p)) }
	}
	c.class = joinClasses(c.class, r.class(p))
	c.trail += "/" + strconv.Itoa(int(p))
	return c
}

// spoilers are which of a text's spoilers are revealed, by their order and
// identity in it; next counts them through a run of its spans.
type spoilers struct {
	revealed *core.Signal[map[int]revealedSpoiler]
	next     int
}

type revealedSpoiler struct {
	reason string
	body   string
}

type hiddenAttachmentKey struct {
	spoiler int
	slot    int
	key     revealedSpoiler
}

func (hiddenAttachmentKey) inline() {}

func newSpoilers(cx *core.Scope) *spoilers {
	return &spoilers{revealed: core.NewSignalFunc(cx, map[int]revealedSpoiler(nil), maps.Equal[map[int]revealedSpoiler])}
}

func (s *spoilers) isRevealed(i int, key revealedSpoiler) bool {
	prev, ok := s.revealed.Get()[i]
	return ok && prev.reason == key.reason && (key.body == prev.body || (prev.body != "" && strings.HasPrefix(key.body, prev.body)))
}

func (s *spoilers) reveal(i int, key revealedSpoiler) {
	s.revealed.Update(func(m map[int]revealedSpoiler) map[int]revealedSpoiler {
		m = maps.Clone(m)
		if m == nil {
			m = map[int]revealedSpoiler{}
		}
		m[i] = key
		return m
	})
}

func spoilerKey(s Spoiler) revealedSpoiler {
	var b strings.Builder
	writeSpoilerIdentity(&b, s.Content)
	return revealedSpoiler{reason: s.Reason, body: b.String()}
}

func writeSpoilerIdentity(b *strings.Builder, content []Inline) {
	for _, in := range content {
		switch in := in.(type) {
		case Text:
			b.WriteString(in.Text)
		case Code:
			b.WriteString(in.Code)
		case Keyboard:
			b.WriteString(in.Text)
		case Math:
			b.WriteString(in.TeX)
		case Image:
			b.WriteByte(1)
			b.WriteString(in.Src)
			b.WriteByte(2)
			b.WriteString(in.Alt)
		case Break:
			b.WriteByte('\n')
		case FootnoteReference:
			b.WriteByte('[')
			b.WriteString(strconv.Itoa(in.Index))
			b.WriteByte(']')
		case Strong:
			writeSpoilerIdentity(b, in.Content)
		case Emphasis:
			writeSpoilerIdentity(b, in.Content)
		case Strikethrough:
			writeSpoilerIdentity(b, in.Content)
		case Underline:
			writeSpoilerIdentity(b, in.Content)
		case Mark:
			writeSpoilerIdentity(b, in.Content)
		case Span:
			writeSpoilerIdentity(b, in.Content)
		case Spoiler:
			writeSpoilerIdentity(b, in.Content)
		case Superscript:
			writeSpoilerIdentity(b, in.Content)
		case Subscript:
			writeSpoilerIdentity(b, in.Content)
		case Small:
			writeSpoilerIdentity(b, in.Content)
		case Link:
			writeSpoilerIdentity(b, in.Content)
		case Custom:
			b.WriteByte(3)
			b.WriteString(in.Name)
			b.WriteByte(4)
			in.write(b)
		}
	}
}

// hasSpoiler reports whether content holds a spoiler.
func hasSpoiler(content []Inline) bool {
	for _, in := range content {
		var inner []Inline
		switch in := in.(type) {
		case Spoiler:
			return true
		case Strong:
			inner = in.Content
		case Emphasis:
			inner = in.Content
		case Strikethrough:
			inner = in.Content
		case Underline:
			inner = in.Content
		case Mark:
			inner = in.Content
		case Span:
			inner = in.Content
		case Superscript:
			inner = in.Content
		case Subscript:
			inner = in.Content
		case Small:
			inner = in.Content
		case Link:
			inner = in.Content
		}
		if hasSpoiler(inner) {
			return true
		}
	}
	return false
}

// keeper keeps the attachments of a text that follows its content in place: each run of its spans gives an attachment the node the run before gave the one in its place, when it was made of the same inline in the same parts, so core keeps its view.
type keeper struct{ last, next []kept }

type kept struct {
	key  keptKey
	node core.Node
}

type keptKey struct {
	trail  string
	inline Inline
}

// run starts a run of the spans.
func (k *keeper) run() { k.last, k.next = k.next, nil }

// node is the attachment showing inline in parts trail, which build makes; a nil keeper builds it each time.
func (k *keeper) node(trail string, inline Inline, build func() core.Node) core.Node {
	if k == nil {
		return build()
	}
	key := keptKey{trail, inline}
	i := len(k.next)
	var n core.Node
	if i < len(k.last) && reflect.DeepEqual(k.last[i].key, key) {
		n = k.last[i].node
	} else {
		n = &pinnedNode{build()}
	}
	k.next = append(k.next, kept{key, n})
	return n
}

// spans appends content's spans to out, each styled over c's style and classes, the inline parts around it, and pressing c's link, if any; keep, if set, keeps their attachments.
func (r *renderer) spans(out []core.Span, content []Inline, c inlineContext, keep *keeper) []core.Span {
	style, class, link, menu, iosMenu := c.style, c.class, c.link, c.menu, c.iosMenu
	iosProps := core.IOSSpanProps{ContextMenu: iosMenu}
	for _, in := range content {
		switch in := in.(type) {
		case Text:
			out = append(out, core.Span{Content: in.Text, Class: class, StyleFunc: style, OnPress: link, OnContextMenu: menu, IOS: iosProps, Tooltip: c.tip})
		case Strong:
			out = r.spans(out, in.Content, c.in(r, PartStrong), keep)
		case Emphasis:
			out = r.spans(out, in.Content, c.in(r, PartEmphasis), keep)
		case Strikethrough:
			out = r.spans(out, in.Content, c.in(r, PartStrikethrough), keep)
		case Underline:
			out = r.spans(out, in.Content, c.in(r, PartUnderline), keep)
		case Mark:
			mark := c.in(r, PartMark)
			if in.Color != 0 {
				under := mark.style
				bg := in.Color
				mark.style = func() core.Style {
					var s core.Style
					if under != nil {
						s = under()
					}
					s.Background = bg
					return s
				}
				mark.trail += "#" + strconv.FormatUint(uint64(in.Color), 16)
			}
			out = r.spans(out, in.Content, mark, keep)
		case Span:
			span := c
			if in.Color != 0 || in.Background != 0 {
				under := span.style
				fg, bg := in.Color, in.Background
				span.style = func() core.Style {
					var s core.Style
					if under != nil {
						s = under()
					}
					if fg != 0 {
						s.Color = fg
					}
					if bg != 0 {
						s.Background = bg
					}
					return s
				}
				span.trail += "#" + strconv.FormatUint(uint64(in.Color), 16) + "/" + strconv.FormatUint(uint64(in.Background), 16)
			}
			out = r.spans(out, in.Content, span, keep)
		case Spoiler:
			out = r.spoiler(out, in, c, keep)
		case Superscript:
			out = r.spans(out, in.Content, c.in(r, PartSuperscript), keep)
		case Subscript:
			out = r.spans(out, in.Content, c.in(r, PartSubscript), keep)
		case Small:
			out = r.spans(out, in.Content, c.in(r, PartSmall), keep)
		case Code:
			code := c.in(r, PartCode)
			out = append(out, core.Span{Content: in.Code, Class: code.class, StyleFunc: code.style, OnPress: link, OnContextMenu: menu, IOS: iosProps, Tooltip: c.tip})
		case Keyboard:
			kbd := c.in(r, PartKeyboard)
			out = append(out, core.Span{Content: in.Text, Class: kbd.class, StyleFunc: kbd.style, OnPress: link, OnContextMenu: menu, IOS: iosProps, Tooltip: c.tip})
		case Math:
			if render := r.math(); render != nil {
				out = append(out, core.Span{Content: "$" + in.TeX + "$", Attachment: keep.node(c.trail, in, func() core.Node {
					return core.Func(func(cx *core.Scope) core.Node { return render(cx, in) })
				})})
			} else {
				math := c.in(r, PartMath)
				out = append(out, core.Span{Content: in.TeX, Class: math.class, StyleFunc: math.style, OnPress: link, OnContextMenu: menu, IOS: iosProps, Tooltip: c.tip})
			}
		case Link:
			linked := c.in(r, PartLink)
			linked.link = r.press(in.URL)
			linked.menu, linked.iosMenu = r.linkMenus(in.URL)
			linked.tip = r.linkHint(in.URL, in.Title)
			linked.trail += "\x00" + in.URL + "\x00"
			out = r.spans(out, in.Content, linked, keep)
		case Image:
			out = append(out, core.Span{Style: fitLine, Attachment: keep.node(c.trail, in, func() core.Node { return r.inlineImage(in, style, link, menu, iosMenu, c.tip) })})
		case Break:
			out = append(out, core.Span{Content: "\n", Class: class, StyleFunc: style})
		case FootnoteReference:
			ref := c.in(r, PartFootnoteReference)
			out = append(out, core.Span{Content: "[" + strconv.Itoa(in.Index) + "]", Class: ref.class,
				StyleFunc: ref.style, OnPress: r.press("#footnote-" + in.Label)})
		case Custom:
			if r.tv.CustomSpan != nil {
				s := r.tv.CustomSpan(in)
				own, ownFunc := s.Style, s.StyleFunc
				s.Class = joinClasses(class, s.Class)
				s.Style, s.StyleFunc = core.Style{}, func() core.Style {
					st := own
					if style != nil {
						st = style().Merge(own)
					}
					if ownFunc != nil {
						st = st.Merge(ownFunc())
					}
					return st
				}
				if s.Attachment != nil {
					attachment := s.Attachment
					s.Attachment = keep.node(c.trail, in, func() core.Node { return attachment })
				}
				out = append(out, s)
			} else if r.tv.RenderCustom != nil || r.renders(in.Name) {
				out = append(out, core.Span{Attachment: keep.node(c.trail, in, func() core.Node {
					return core.Func(func(cx *core.Scope) core.Node { return r.custom(cx, in) })
				})})
			} else {
				var b strings.Builder
				in.write(&b)
				custom := c.in(r, PartCustom)
				out = append(out, core.Span{Content: b.String(), Class: custom.class, StyleFunc: custom.style, OnPress: link, OnContextMenu: menu, IOS: iosProps, Tooltip: c.tip})
			}
		}
	}
	return out
}

// spoiler appends s's spans to out. Revealed, they are its content's. Hidden,
// they are in PartSpoiler with their text and decorations hidden over its
// background, their attachments unseen behind the bar and taking no presses of
// their own, the reason's tooltip over them, and any press reveals s.
func (r *renderer) spoiler(out []core.Span, s Spoiler, c inlineContext, keep *keeper) []core.Span {
	var reveal func(core.PressEvent)
	idx := -1
	key := spoilerKey(s)
	if sp := c.spoilers; sp != nil {
		idx = sp.next
		sp.next++
		if sp.isRevealed(idx, key) {
			return r.spans(out, s.Content, c, keep)
		}
		i := idx
		reveal = func(core.PressEvent) { sp.reveal(i, key) }
	}
	hidden := c.in(r, PartSpoiler)
	hidden.link, hidden.menu, hidden.iosMenu = reveal, nil, nil
	partClass := r.class(PartSpoiler)
	bar := func() core.Color {
		if ps := r.style1(PartSpoiler); ps.Background != 0 {
			return ps.Background
		} else if ps.Color != 0 {
			return ps.Color
		}
		if c.style != nil {
			return c.style().Color
		}
		return 0
	}
	var tip core.Node
	if s.Reason != "" && r.tv.SpoilerTooltip != nil {
		tip = r.tv.SpoilerTooltip(s.Reason)
	}
	from := len(out)
	out = r.spans(out, s.Content, hidden, keep)
	// The bar goes over what the content's own parts ask for, as a color,
	// decoration or mark inside the spoiler would otherwise show through.
	for i := from; i < len(out); i++ {
		sp := &out[i]
		sp.OnPress, sp.OnLongPress, sp.OnContextMenu, sp.IOS.ContextMenu, sp.Tooltip = reveal, nil, nil, nil, tip
		if sp.Attachment != nil {
			att := sp.Attachment
			slot := i - from
			sp.Attachment = keep.node(hidden.trail+"/att", hiddenAttachmentKey{spoiler: idx, slot: slot, key: key}, func() core.Node {
				return core.View{
					Class:   partClass,
					OnPress: reveal,
					Tooltip: tip,
					StyleFunc: func() core.Style {
						var st core.Style
						st.CornerRadius = hidden.style().CornerRadius
						if b := bar(); b != 0 {
							st.Background = b
						} else if partClass == "" {
							st.Background = core.CurrentColor
						}
						return st
					},
					Children: []core.Node{
						core.View{
							Style:    core.Style{Opacity: core.Alpha(0), PointerEvents: core.PointerEventsNone},
							Children: []core.Node{att},
						},
					},
				}
			})
			continue
		}
		style, styleFunc := sp.Style, sp.StyleFunc
		sp.Style, sp.StyleFunc = core.Style{}, func() core.Style {
			st := style
			if styleFunc != nil {
				st = st.Merge(styleFunc())
			}
			st.TextDecoration, st.TextDecorationColor = core.TextDecorationNone, 0
			if b := bar(); b != 0 {
				st.Color, st.Background = core.SetColor(b.Faded(0)), b
			} else if partClass != "" {
				st.Color, st.Background = core.Transparent, 0
			} else {
				st.Color, st.Background = 0, core.CurrentColor
			}
			return st
		}
	}
	return out
}

// press returns what a press on a link to url does, if anything: report
// it, then with OpenLinks open a URL allowed by core.CheckLinkURL.
func (r *renderer) press(link string) func(core.PressEvent) {
	open := r.tv.OpenLinks && core.CheckLinkURL(link, r.tv.LinkSchemes...) == nil
	if r.tv.OnLinkPress == nil && !open {
		return nil
	}
	return func(e core.PressEvent) {
		if r.tv.OnLinkPress != nil {
			r.tv.OnLinkPress(LinkPressEvent{URL: link, Modifiers: e.Modifiers})
		}
		if open {
			r.cx.OpenURL(link, nil)
		}
	}
}

// linkMenus returns what a secondary click (or long press on iOS) on a link to
// url does, if anything: show its menu (LinkMenu), where the platform has one.
// A blank URL has none.
func (r *renderer) linkMenus(url string) (func(core.ContextMenuEvent), func() []core.MenuItem) {
	if strings.TrimSpace(url) == "" {
		return nil, nil
	}
	ios := iosLinkMenus(r.cx)
	if !ios && !popupMenus(r.cx) {
		return nil, nil
	}
	cx := r.cx
	press := r.press(url)
	linkMenu := r.tv.LinkMenu
	build := func() []core.MenuItem {
		m := locales.For(cx)
		var items []core.MenuItem
		if press != nil {
			items = append(items, core.MenuItem{Label: m.OpenLink(), OnSelect: func() { press(core.PressEvent{}) }})
		}
		items = append(items, core.MenuItem{Label: m.CopyLink(), OnSelect: func() { cx.SetClipboard(url) }})
		if linkMenu != nil {
			items = linkMenu(url, items)
		}
		return items
	}
	if len(core.Untracked(cx, build)) == 0 {
		return nil, nil
	}
	if ios {
		return nil, build
	}
	return func(e core.ContextMenuEvent) {
		if items := core.Untracked(cx, build); len(items) > 0 {
			cx.PopupMenu(items, e.PagePosition, nil)
		}
	}, nil
}

// popupMenus reports whether the platform shows cx.PopupMenu's menus.
func popupMenus(cx *core.Scope) bool {
	env := cx.Env()
	if env.Simulated() {
		return true
	}
	switch core.Untracked(cx, env.OS) {
	case core.OSMacOS, core.OSWindows, core.OSLinux, core.OSAndroid, core.OSWeb:
		return true
	}
	return false
}

// iosLinkMenus reports whether the platform offers UIContextMenuInteraction link menus.
func iosLinkMenus(cx *core.Scope) bool {
	env := cx.Env()
	return !env.Simulated() && core.Untracked(cx, env.OS) == core.OSIOS && core.Untracked(cx, env.Idiom) != core.IdiomTV
}

// imagePress returns what a press on an image in no link does: report it
// with OnImagePress.
func (r *renderer) imagePress(im Image) func(core.PressEvent) {
	if r.tv.OnImagePress == nil {
		return nil
	}
	return func(core.PressEvent) { r.tv.OnImagePress(im) }
}

type linkedImage struct {
	image      Image
	url, title string
}

// onlyImages returns a paragraph's images when it holds nothing else
// (links around them aside): they show as blocks.
func onlyImages(content []Inline) ([]linkedImage, bool) {
	var out []linkedImage
	for _, in := range content {
		switch in := in.(type) {
		case Image:
			out = append(out, linkedImage{image: in})
		case Link:
			if len(in.Content) != 1 {
				return nil, false
			}
			im, ok := in.Content[0].(Image)
			if !ok {
				return nil, false
			}
			out = append(out, linkedImage{image: im, url: in.URL, title: in.Title})
		default:
			return nil, false
		}
	}
	return out, len(out) > 0
}

// fitLine is the style of each view around an image in a line of text: as wide as the image, at most as wide as the text. FitContent settles that width before the content is laid out, so a percentage inside is of it.
var fitLine = core.Style{Width: core.FitContent, MaxWidth: core.Pct(100)}

// inlineImage shows an image in a line of text styled style: the size it
// asks for, else three quarters of a line tall at its natural aspect, at most as wide as the text.
func (r *renderer) inlineImage(im Image, style func() core.Style, link func(core.PressEvent), menu func(core.ContextMenuEvent), iosMenu func() []core.MenuItem, tip core.Node) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		press := link
		if press == nil {
			press = r.imagePress(im)
		}
		if r.tv.RenderImage != nil {
			return r.renderedImage(cx, im, press, menu, iosMenu, tip, true, link != nil || menu != nil || iosMenu != nil)
		}
		natural := core.NewSignal(cx, core.Size{})
		return around(tip, menu, iosMenu, fitLine, core.Image{
			Source:  core.Src(im.Src),
			Label:   im.Alt,
			OnLoad:  natural.Set,
			OnPress: press,
			StyleFunc: func() core.Style {
				text := r.style(PartRoot, PartParagraph)
				if style != nil {
					text = text.Merge(style())
				}
				line := text.LineHeight
				if size := text.FontSize; line == 0 && size > 0 {
					line = size * 1.2
				} else if line == 0 {
					line = core.DefaultFontSize * 1.2
				}
				s := core.Style{MaxWidth: core.Pct(100), Width: im.Width, Height: im.Height}
				if s.Width.IsAuto() && s.Height.IsAuto() {
					s.Height = core.Pt(line * 0.75)
				}
				if n := natural.Get(); n.Width > 0 && n.Height > 0 {
					s.AspectRatio = float32(n.Width / n.Height)
				} else if s.Width.IsAuto() {
					s.Width = s.Height
				}
				return s
			},
		})
	})
}

// image shows an image as a block: the size it asks for, else its
// natural size once loaded, at most the text's width.
func (r *renderer) image(cx *core.Scope, im Image, url, title string) core.Node {
	press := r.imagePress(im)
	var tip core.Node
	var menu func(core.ContextMenuEvent)
	var iosMenu func() []core.MenuItem
	if url != "" {
		press = r.press(url)
		menu, iosMenu = r.linkMenus(url)
		tip = r.linkHint(url, title)
	}
	if r.tv.RenderImage != nil {
		return r.renderedImage(cx, im, press, menu, iosMenu, tip, false, url != "")
	}
	natural := core.NewSignal(cx, core.Size{})
	return around(tip, menu, iosMenu, core.Style{AlignSelf: core.AlignStart, MaxWidth: core.Pct(100)}, core.Image{
		Source: core.Src(im.Src),
		Label:  im.Alt,
		OnLoad: natural.Set,
		StyleFunc: func() core.Style {
			s := core.Style{MaxWidth: core.Pct(100), AlignSelf: core.AlignStart, Width: im.Width, Height: im.Height}
			if n := natural.Get(); n.Width > 0 && n.Height > 0 {
				s.AspectRatio = float32(n.Width / n.Height)
				if im.Width.IsAuto() && im.Height.IsAuto() {
					s.Width = core.Pt(n.Width)
				}
			}
			return s.Merge(r.style(PartImage))
		},
		Class:   r.class(PartImage),
		OnPress: press,
	})
}

// linkHint is the hint of a link to url titled title, drawn by LinkHint,
// or nil without it.
func (r *renderer) linkHint(url, title string) core.Node {
	if r.tv.LinkHint == nil {
		return nil
	}
	if h, ok := base.LinkHintOf(url, title); ok {
		return r.tv.LinkHint(h)
	}
	return nil
}

// around is n with tip as its tooltip and menu / iosMenu hearing secondary clicks,
// in a view styled style, or n alone without any.
func around(tip core.Node, menu func(core.ContextMenuEvent), iosMenu func() []core.MenuItem, style core.Style, n core.Node) core.Node {
	if tip == nil && menu == nil && iosMenu == nil {
		return n
	}
	return core.View{Style: style, Tooltip: tip, OnContextMenu: menu, IOS: core.IOSViewProps{ContextMenu: iosMenu}, Children: []core.Node{n}}
}

// alertTitle says a's title in the language the app shows under cx.
func alertTitle(cx *core.Scope, a Alert) string {
	m := locales.For(cx)
	switch a {
	case AlertNote:
		return m.AlertNote()
	case AlertTip:
		return m.AlertTip()
	case AlertImportant:
		return m.AlertImportant()
	case AlertWarning:
		return m.AlertWarning()
	case AlertCaution:
		return m.AlertCaution()
	}
	return ""
}

// selectable returns t selectable when the view is, as NSH marks the
// texts of a selectable TextView.
func (r *renderer) selectable(t core.Text) core.Text {
	if r.tv.Selectable {
		t.Selectable = core.SelectableOn
	}
	return t
}

// renderedImage is the app's rendering of an image, which still presses
// as the image and is named by its text, as NSH wraps it. In a line its
// child starts rather than stretches: an attachment is measured in a
// content-sized space much larger than the line, which is not the image's
// size. As a block it stretches across the text. Outside a link it gives way to the controls inside it, which its name would hide from screen readers.
func (r *renderer) renderedImage(cx *core.Scope, im Image, press func(core.PressEvent), menu func(core.ContextMenuEvent), iosMenu func() []core.MenuItem, tip core.Node, inline, linked bool) core.Node {
	var style core.Style
	if inline {
		style = fitLine
		style.AlignItems = core.AlignStart
	}
	return core.View{Label: im.Alt, Role: core.RoleImage, YieldsToControls: !linked, OnPress: press, OnContextMenu: menu, IOS: core.IOSViewProps{ContextMenu: iosMenu}, Tooltip: tip, Style: style, Children: []core.Node{r.tv.RenderImage(cx, im)}}
}
