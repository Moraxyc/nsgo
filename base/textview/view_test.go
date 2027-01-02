package textview_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const doc = "# Title\n\n[Docs](https://nsgo.dev) and **bold**.\n\n- one\n- [x] two\n\n```go\nx := 1\n```\n\n" +
	"| A | B |\n|---|---|\n| 1 | 2 |\n\n> [!TIP]\n> Use it.\n\n:::callout\nInside\n:::\n\nNote[^1].\n\n[^1]: The note."

func TestTextViewBuildsBlocks(t *testing.T) {
	var pressed []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: doc, Selectable: true, TestID: "doc",
			Extensions:  []textview.Extension{{Name: "callout", Container: "callout"}},
			OnLinkPress: func(e textview.LinkPressEvent) { pressed = append(pressed, e.URL) },
			Highlighter: func(c textview.CodeBlock) []textview.Highlight {
				return []textview.Highlight{{Start: 0, End: 1, Style: core.Style{Color: core.RGB(0xff0000)}}, {Start: 0, End: 2}}
			},
			RenderCustom: func(cx *core.Scope, node textview.Custom) core.Node {
				return core.Text{Content: "custom " + node.Name, TestID: "custom"}
			},
			CodeBlockActions: []textview.CodeAction{{ID: textview.CopyAction}},
			RenderCodeBlockAction: func(cx *core.Scope, a textview.CodeBlockAction) core.Node {
				return core.Text{ContentFunc: func() string {
					if a.Done() {
						return "copied"
					}
					return a.ID
				}}
			},
			OnCodeBlockAction: func(e textview.CodeActionEvent) { pressed = append(pressed, e.ID+" "+e.Code.Code) },
		}
	})
	if !app.Find("id:doc").Props.SelectionArea {
		t.Error("a selectable text view is no selection area")
	}
	app.Find("role:header Title")
	for _, text := range []string{"Docs and bold.", "•", "one", "two", "x := 1", "A", "2", "Tip", "Use it.", "custom callout", "Note[1].", "1.", "The note."} {
		app.Find("text:" + text)
	}
	if !app.Find("role:checkbox").Props.Checked {
		t.Error("the done task is not checked")
	}
	app.Press("text:Docs and bold.")
	app.Press("label:copy")
	if want := []string{"https://nsgo.dev", "copy x := 1"}; strings.Join(pressed, "|") != strings.Join(want, "|") {
		t.Errorf("pressed %q, want %q", pressed, want)
	}
	if app.Clipboard != "x := 1" || !app.Exists("text:copied") {
		t.Errorf("clipboard %q, copied shown %v", app.Clipboard, app.Exists("text:copied"))
	}
	app.Advance(2 * time.Second)
	if app.Exists("text:copied") {
		t.Error("the copy action stays done")
	}
}

func TestTextViewStreamsWithACaret(t *testing.T) {
	var md *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		md = core.NewSignal(cx, "")
		return textview.TextView{MarkdownFunc: md.Get, Options: textview.Options{Streaming: true},
			StreamingCaret: core.View{TestID: "caret", Style: core.Style{Width: core.Pt(6), Height: core.Pt(12)}}}
	})
	app.Find("id:caret")
	md.Set("Some **bold")
	app.Settle()
	if p := app.Find("id:caret").Parent.Parent; p.Kind != nsgotest.KindText {
		t.Errorf("the caret is not in the paragraph's text: %v", p.Kind)
	}
	app.Find("text:Some bold")
	md.Set("Some **bold**\n\n- one\n- two")
	app.Settle()
	if n := len(app.Query("id:caret")); n != 1 {
		t.Fatalf("%d carets", n)
	}
	if !strings.Contains(app.Find("id:caret").Parent.Parent.Text, "two") {
		t.Error("the caret is not at the end of the last item")
	}
	md.Set("Done\n\n---\n")
	app.Settle()
	if p := app.Find("id:caret").Parent.Parent; p != nil && p.Kind == nsgotest.KindText {
		t.Error("after a rule the caret is not on a line of its own")
	}
}

// A custom inline image keeps the size its source declares; the huge content-size space a text attachment is measured in is not its size.
func TestRenderedInlineImageKeepsItsNaturalSize(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{
			textview.TextView{Markdown: "before ![x](https://x/y.png) after", RenderImage: func(cx *core.Scope, im textview.Image) core.Node {
				return core.Image{TestID: "inline-image", Source: core.ImageSource{Size: core.Size{Width: 160, Height: 80}}}
			}},
		}}
	})
	app.Settle()
	if got, want := app.Find("id:inline-image").Frame.Size, (core.Size{Width: 160, Height: 80}); got != want {
		t.Fatalf("inline image size = %v, want %v", got, want)
	}
}

// An image in a line of text is at most as wide as the text, as an image on its own is: the default rendering, one in a link, whose menu is a view around it, and a custom one that caps its width.
func TestInlineImageFitsTheText(t *testing.T) {
	wide := textview.Image{Src: "https://x/y.png", Alt: "x", Width: core.Pt(960), Height: core.Pt(240)}
	custom := func(*core.Scope, textview.Image) core.Node {
		return core.Image{Style: core.Style{Width: core.Pt(960), MaxWidth: core.Pct(100), AspectRatio: 4}}
	}
	for name, view := range map[string]textview.TextView{
		"default": {Document: textview.Document{Blocks: []textview.Block{textview.Paragraph{Content: []textview.Inline{textview.Text{Text: "before "}, wide}}}}},
		"linked":  {Document: textview.Document{Blocks: []textview.Block{textview.Paragraph{Content: []textview.Inline{textview.Text{Text: "before "}, textview.Link{URL: "https://x", Content: []textview.Inline{wide}}}}}}},
		"custom":  {Markdown: "before ![x](https://x/y.png)", RenderImage: custom},
	} {
		t.Run(name, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{view}}
			})
			app.Settle()
			images := app.Query("role:image")
			got := images[len(images)-1].Frame.Size
			if got.Width != 320 {
				t.Errorf("the image is %v points wide, want the text's 320\n%s", got.Width, app.Dump())
			}
			if name == "custom" && got.Height != 80 {
				t.Errorf("the image is %v points tall, want 80", got.Height)
			}
		})
	}
}

// A custom block image still stretches across the text, so a rendering with no width of its own fills it.
func TestRenderedBlockImageStretchesAcrossTheText(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{
			textview.TextView{Markdown: "![x](https://x/y.png)", RenderImage: func(cx *core.Scope, im textview.Image) core.Node {
				return core.View{TestID: "block-image", Style: core.Style{Height: core.Pt(40)}}
			}},
		}}
	})
	app.Settle()
	if got, want := app.Find("id:block-image").Frame.Size, (core.Size{Width: 320, Height: 40}); got != want {
		t.Fatalf("block image size = %v, want %v", got, want)
	}
}

// A block growing as a reply streams in follows its text in place: its inline images, formulas and the caret keep their views as chunks arrive, those that arrive among them included, in a search too.
func TestTextViewStreamKeepsAttachments(t *testing.T) {
	for _, c := range []struct {
		name, start string
		chunks      []string
		attachments bool
	}{
		{"paragraph", "First.\n\nSee ![a](https://x.y/a.png) and $x$", []string{" then", " **mo", "re", "** words", "."}, true},
		{"paragraph gaining a formula", "First.\n\nSee ![a](https://x.y/a.png) and", []string{" $x$", " then", " more."}, true},
		{"list item", "> - one\n> - see ![a](https://x.y/a.png) and $x$", []string{" then", " more", " words."}, true},
		{"code", "```go\nx := 1", []string{"\ny", " := 2", "\nz := 3"}, false},
	} {
		for _, searching := range []bool{false, true} {
			t.Run(fmt.Sprint(c.name, " searching ", searching), func(t *testing.T) {
				var md *core.Signal[string]
				var images, formulas, carets int
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					md = core.NewSignal(cx, c.start)
					var s *textview.Search
					if searching {
						s = textview.NewSearch(cx)
						s.SetQuery("e")
						s.Open()
					}
					return textview.TextView{MarkdownFunc: md.Get, Options: textview.Options{Streaming: true}, Search: s,
						RenderImage: func(cx *core.Scope, im textview.Image) core.Node {
							images++
							return core.View{TestID: "image", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
						},
						Plugins: []textview.Plugin{{RenderMath: func(cx *core.Scope, m textview.Math) core.Node {
							formulas++
							return core.View{TestID: "formula", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
						}}},
						StreamingCaret: core.Func(func(cx *core.Scope) core.Node {
							carets++
							return core.View{TestID: "caret", Style: core.Style{Width: core.Pt(6), Height: core.Pt(12)}}
						})}
				})
				text := c.start
				for _, chunk := range c.chunks {
					text += chunk
					md.Set(text)
					app.Settle()
				}
				want := 0
				if c.attachments {
					want = 1
				}
				if images != want || formulas != want || carets != 1 {
					t.Errorf("after %d chunks the image was made %d times, the formula %d and the caret %d, want %d, %d and 1", len(c.chunks), images, formulas, carets, want, want)
				}
				if p := app.Find("id:caret").Parent.Parent; p.Kind != nsgotest.KindText || !strings.HasSuffix(p.Text, c.chunks[len(c.chunks)-1][1:]+"\ufffc") {
					t.Errorf("the caret is not at the end of the text: %q", p.Text)
				}
			})
		}
	}
}

// A code block growing in place keeps its text and action buttons mounted,
// copies all the code that has arrived, and streams across chunked code parts.
func TestTextViewStreamCopiesGrownCode(t *testing.T) {
	var md *core.Signal[string]
	var actionEvents []textview.CodeActionEvent
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		md = core.NewSignal(cx, "Intro.\n\n```go\nx := 1")
		return textview.TextView{
			MarkdownFunc:      md.Get,
			Options:           textview.Options{Streaming: true},
			CodeBlockActions:  []textview.CodeAction{{ID: textview.CopyAction}},
			OnCodeBlockAction: func(e textview.CodeActionEvent) { actionEvents = append(actionEvents, e) },
			Highlighter: func(c textview.CodeBlock) []textview.Highlight {
				// Highlight every occurrence of ":=" so codeParts spans multiple chunks.
				var out []textview.Highlight
				for at := 0; at < len(c.Code); {
					i := strings.Index(c.Code[at:], ":=")
					if i < 0 {
						break
					}
					out = append(out, textview.Highlight{Start: at + i, End: at + i + 2, Style: core.Style{Color: core.RGB(0x8250df)}})
					at += i + 2
				}
				return out
			},
			StreamingCaret: core.View{TestID: "caret", Style: core.Style{Width: core.Pt(6), Height: core.Pt(12)}},
		}
	})
	introID := app.Find("text:Intro.").ID
	codeID := app.Find("text:/x := 1/").ID
	copyBtnID := app.Find("label:copy").ID

	var sb strings.Builder
	sb.WriteString("Intro.\n\n```go\nx := 1")
	for i := 2; i <= 25; i++ {
		fmt.Fprintf(&sb, "\nv%d := %d", i, i)
		md.Set(sb.String())
		app.Settle()
	}
	if app.Find("text:Intro.").ID != introID {
		t.Error("the settled intro paragraph was made again")
	}
	if app.Find("text:/v25 := 25/").ID != codeID {
		t.Error("the code's text was made again")
	}
	if app.Find("label:copy").ID != copyBtnID {
		t.Error("the code block's copy action button was remounted during streaming")
	}
	app.Press("label:copy")
	wantCode := strings.TrimPrefix(sb.String(), "Intro.\n\n```go\n")
	if app.Clipboard != wantCode {
		t.Errorf("clipboard = %q, want %q", app.Clipboard, wantCode)
	}
	if len(actionEvents) != 1 || actionEvents[0].Code.Code != wantCode {
		t.Errorf("action event = %#v, want latest code", actionEvents)
	}
}

func TestTextViewOptionsAndPlugins(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		textview.Provide(cx, textview.Plugin{
			Extension: textview.Extension{Name: "mention", Pattern: regexp.MustCompile(`@\w+`)},
			Render:    func(cx *core.Scope, n textview.Custom) core.Node { return core.Text{Content: "user " + n.Text} },
		})
		return core.View{Children: []core.Node{
			textview.TextView{Markdown: "---\ntitle: x\n---\nHi @ada, $5 is <b>cheap</b>.\n\n> [!NOTE]\n> Plain.",
				Options:    textview.Options{Frontmatter: true, NoHTML: true, NoAlerts: true, NoMath: true},
				CustomSpan: func(n textview.Custom) core.Span { return core.Span{Content: "user " + n.Text} },
				RenderCustom: func(cx *core.Scope, n textview.Custom) core.Node {
					return core.Text{Content: n.Name + ": " + n.Text, TestID: n.Name}
				}},
			textview.TextView{Markdown: "<Chart kind=\"bar\" />\n\nIt is {1 + 2}.", Options: textview.Options{MDX: true},
				CustomSpan: func(n textview.Custom) core.Span { return core.Span{Content: "[" + n.Name + ":" + n.Text + "]"} },
				RenderCustom: func(cx *core.Scope, n textview.Custom) core.Node {
					return core.Text{Content: n.Name + " " + n.Attributes["kind"], TestID: "mdx-" + n.Name}
				}},
		}}
	})
	if got := app.Find("id:frontmatter").Text; got != "frontmatter: title: x" {
		t.Errorf("front matter %q", got)
	}
	app.Find("text:Hi user @ada, $5 is <b>cheap</b>.")
	app.Find("text:[!NOTE]")
	app.Find("text:chart bar")
	app.Find("text:It is [expression:1 + 2].")
}

func TestTextViewRebuildsOnlyChangedBlocks(t *testing.T) {
	var md *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		md = core.NewSignal(cx, "First paragraph.\n\nSecond")
		return textview.TextView{MarkdownFunc: md.Get}
	})
	first := app.Find("text:First paragraph.").ID
	md.Set("First paragraph.\n\nSecond, longer")
	app.Settle()
	if app.Find("text:First paragraph.").ID != first {
		t.Error("an unchanged block was built again")
	}
	app.Find("text:Second, longer")
	md.Set("First paragraph.\n\n| a |\n|---|\n| b |")
	app.Settle()
	if app.Exists("text:Second") || !app.Exists("text:b") {
		t.Error("a block that changed kind was not replaced")
	}
}

// What a document's function reads changing costs no parse while the
// document stays, as a conversation's finished replies do.
func TestTextViewParsesOnlyWhenItsDocumentChanges(t *testing.T) {
	doc := strings.Repeat("A paragraph with **bold** text.\n\n", 200)
	var tick *core.Signal[int]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		tick = core.NewSignal(cx, 0)
		return textview.TextView{MarkdownFunc: func() string { tick.Get(); return doc }}
	})
	allocs := testing.AllocsPerRun(5, func() {
		tick.Update(func(n int) int { return n + 1 })
		app.Settle()
	})
	if allocs > 100 {
		t.Fatalf("%v allocations", allocs)
	}
}

func TestTextViewShowsHTML(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{HTML: "<h2>Title</h2><p>Press <kbd>Ctrl</kbd> and <mark>see</mark> x<sup>2</sup>.</p>" +
			"<details><summary>More</summary><p>Hidden</p></details>"}
	})
	app.Find("role:header Title")
	app.Find("text:Press Ctrl and see x2.")
	app.Find("text:▸")
	if app.Exists("text:Hidden") {
		t.Error("a closed disclosure shows its blocks")
	}
	app.Press("role:button")
	app.Settle()
	app.Find("text:▾")
	app.Find("text:Hidden")
}

func TestTextViewRendersFormulasAndInlineNodes(t *testing.T) {
	var shown []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{
			Markdown:   "Energy $E=mc^2$ and ![dot](dot.png) and @ada.\n\n$$\nx^2\n$$",
			Extensions: []textview.Extension{{Name: "mention", Pattern: regexp.MustCompile(`@(\w+)`)}},
			Plugins: []textview.Plugin{{RenderMath: func(cx *core.Scope, m textview.Math) core.Node {
				shown = append(shown, fmt.Sprint(m.TeX, " ", m.Display))
				return core.View{TestID: "math " + m.TeX, Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
			}}},
			RenderCustom: func(cx *core.Scope, node textview.Custom) core.Node {
				return core.View{TestID: "custom " + node.Text, Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
			},
		}
	})
	app.Find("id:math E=mc^2")
	app.Find("id:math x^2")
	app.Find("id:custom @ada")
	app.Find("role:image")
	if got := strings.Join(shown, "|"); got != "E=mc^2 false|x^2 true" {
		t.Errorf("rendered %q", got)
	}
	v := app.Find("text:Energy ￼ and ￼ and ￼.")
	// A copy takes a formula as its TeX, and leaves the other attachments out.
	var copies []string
	for _, sp := range v.Spans {
		if v.Text[sp.Start:sp.End] == "￼" {
			copies = append(copies, sp.Copy)
		}
	}
	if got := strings.Join(copies, "|"); got != "$E=mc^2$||" {
		t.Errorf("the attachments copy as %q", got)
	}
}

// A display formula centers in a sideways scroll that fills its block and takes PartDrawingScroll's padding, so its bar runs along the block's edge as a code block's does, and copies as its TeX between $$ fences.
func TestTextViewScrollsDisplayFormulasAtTheBlocksEdge(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: "$$\nx^2\n$$",
			Styles: textview.Styles{textview.PartDrawing: {Background: core.RGB(0xeeeeee)}, textview.PartDrawingScroll: {Padding: core.All(12)}},
			Plugins: []textview.Plugin{{RenderMath: func(cx *core.Scope, m textview.Math) core.Node {
				return core.View{TestID: "formula", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
			}}}}
	}, nsgotest.Size(300, 200))
	text := app.Find("id:formula")
	for text.Kind != nsgotest.KindText {
		text = text.Parent
	}
	if text.Spans[0].Copy != "$$\nx^2\n$$" {
		t.Errorf("the display formula copies as %q", text.Spans[0].Copy)
	}
	scroll := text.Parent
	if scroll.Kind != nsgotest.KindScroll || !scroll.Scroll.Horizontal {
		t.Fatalf("the formula's text is in a %v, not a sideways scroll", scroll.Kind)
	}
	if scroll.Scroll.HideIndicator {
		t.Errorf("the display formula's scroll bar is hidden without NoDrawingScrollbar")
	}
	block := scroll.Parent
	if block.Style.Background == 0 || scroll.Style.Background != 0 {
		t.Errorf("the block's background is %v and its scroll's %v: PartDrawing is the block", block.Style.Background, scroll.Style.Background)
	}
	if scroll.Frame.Size.Width != block.Frame.Size.Width || scroll.Frame.Size.Width != 300 {
		t.Errorf("the scroll is %v wide in a block %v wide: it fills the block", scroll.Frame.Size.Width, block.Frame.Size.Width)
	}
	// Headless text lays lines out at the start: the text is centered across the scroll inside its padding.
	if text.TextStyle.Align != core.TextAlignCenter || text.Frame.Origin.X != 12 || text.Frame.Size.Width != 300-24 {
		t.Errorf("the formula's text aligns %v, at %v and %v wide: it centers across the scroll's padded width", text.TextStyle.Align, text.Frame.Origin.X, text.Frame.Size.Width)
	}
}

func TestTextViewHidesDisplayFormulasScrollBarsWithNoDrawingScrollbar(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: "$$\nx^2\n$$\n\n```\ncode\n```", NoDrawingScrollbar: true,
			Plugins: []textview.Plugin{{RenderMath: func(cx *core.Scope, m textview.Math) core.Node {
				return core.View{TestID: "formula", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
			}}}}
	})
	scroll := app.Find("id:formula")
	for scroll.Kind != nsgotest.KindScroll {
		scroll = scroll.Parent
	}
	if !scroll.Scroll.HideIndicator {
		t.Errorf("NoDrawingScrollbar leaves the display formula's scroll bar showing")
	}
	code := app.Find("text:code")
	for code.Kind != nsgotest.KindScroll {
		code = code.Parent
	}
	if code.Scroll.HideIndicator {
		t.Errorf("NoDrawingScrollbar hides a code block's scroll bar: that is NoCodeBlockScrollbar's")
	}
}

func TestTextViewReportsImagePressesAndOpensLinksThatLeave(t *testing.T) {
	var links []string
	var images []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{
			Markdown: "![Alone](a.png)\n\n[![Linked](b.png)](https://b.example)\n\nSee [the site](https://nsgo.dev), [mail](mailto:x@nsgo.dev), " +
				"[a section](#title) and [a page](docs/page.md) ![inline](c.png).",
			OpenLinks:    true,
			Classes:      textview.Classes{textview.PartImage: "size-10"},
			OnLinkPress:  func(e textview.LinkPressEvent) { links = append(links, e.URL) },
			OnImagePress: func(im textview.Image) { images = append(images, im.Alt) },
		}
	})
	app.Press("label:Alone")
	app.Press("label:Linked")
	app.Press("label:inline")
	for _, l := range []string{"the site", "mail", "a section", "a page"} {
		app.Press("text:" + l)
	}
	if want := "Alone|inline"; strings.Join(images, "|") != want {
		t.Errorf("images pressed %q, want %q", images, want)
	}
	if want := "https://b.example|https://nsgo.dev|mailto:x@nsgo.dev|#title|docs/page.md"; strings.Join(links, "|") != want {
		t.Errorf("links pressed %q, want %q", links, want)
	}
	if want := "https://b.example|https://nsgo.dev|mailto:x@nsgo.dev"; strings.Join(app.OpenedURLs, "|") != want {
		t.Errorf("opened %q, want the links that leave the document", app.OpenedURLs)
	}
}

func TestTextViewOpenLinksAllowlistsSchemes(t *testing.T) {
	md := "See [site](https://nsgo.dev), [upper](HTTPS://example.com), [mail](mailto:x@nsgo.dev), [phone](tel:+15550100), " +
		"[invoice](search-ms:query=invoice&crumb=location:\\\\attacker.example\\share), [office](ms-officecmd:foo), " +
		"[diag](ms-msdt:/id), [share](smb://attacker.example/share/x), [script](javascript:alert(1)) and [chat](slack://channel)."

	var pressed []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{
			Markdown:    md,
			OpenLinks:   true,
			OnLinkPress: func(e textview.LinkPressEvent) { pressed = append(pressed, e.URL) },
		}
	})
	for _, label := range []string{"site", "upper", "mail", "phone", "invoice", "office", "diag", "share", "script", "chat"} {
		app.Press("text:" + label)
	}
	if len(pressed) != 10 {
		t.Fatalf("OnLinkPress received %d links (%v), want 10", len(pressed), pressed)
	}
	wantDefault := "https://nsgo.dev|HTTPS://example.com|mailto:x@nsgo.dev|tel:+15550100"
	if got := strings.Join(app.OpenedURLs, "|"); got != wantDefault {
		t.Errorf("default OpenedURLs = %q, want %q", got, wantDefault)
	}

	// Opting into an extra scheme opens only that scheme beside the defaults; refused schemes stay blocked.
	app2 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{
			Markdown:    md,
			OpenLinks:   true,
			LinkSchemes: []string{"slack", "search-ms", "javascript"},
		}
	})
	for _, label := range []string{"invoice", "share", "script", "chat"} {
		app2.Press("text:" + label)
	}
	if got := strings.Join(app2.OpenedURLs, "|"); got != "slack://channel" {
		t.Errorf("LinkSchemes OpenedURLs = %q, want %q", got, "slack://channel")
	}
}

func TestTextViewAlertTitleFollowsLanguage(t *testing.T) {
	i18n.SetApp(i18n.NewCatalog("en", "zh-Hans", "de"))
	defer i18n.SetApp(nil)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: "> [!WARNING]\n> Hot."}
	}, nsgotest.Environment(core.Environment{Locale: "zh-CN"}))
	app.Find("text:警告")
	app.SetEnvironment(core.Environment{Locale: "en-US"})
	app.Find("text:Warning")
	// German is the app's, which the text view lacks: its source shows.
	app.SetEnvironment(core.Environment{Locale: "de-DE"})
	app.Find("text:Warning")
}

// A plugin draws the code blocks of its language, in any case, in a sideways scroll whose padded width BlockWidth gives it, copying as their fenced source; a view's own plugins come before those Provide gives, and other languages stay code.
func TestTextViewPluginsDrawCodeBlocks(t *testing.T) {
	var width func() core.Points
	draw := func(id string) textview.Plugin {
		return textview.Plugin{CodeLanguage: "Chart", RenderCode: func(cx *core.Scope, code textview.CodeBlock) core.Node {
			if width == nil {
				width = textview.BlockWidth(cx)
			}
			return core.View{TestID: id, Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
		}}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		textview.Provide(cx, draw("provided"))
		return core.Func(func(cx *core.Scope) core.Node {
			return textview.TextView{Markdown: "```chart\nbars\n```\n\n```go\nx\n```",
				Styles:  textview.Styles{textview.PartDrawingScroll: {Padding: core.All(12)}},
				Plugins: []textview.Plugin{draw("own")}}
		})
	}, nsgotest.Size(300, 200))
	if app.Exists("id:provided") {
		t.Errorf("a provided plugin drew the block the view's own draws")
	}
	text := app.Find("id:own")
	for text.Kind != nsgotest.KindText {
		text = text.Parent
	}
	if got := text.Spans[0].Copy; got != "```chart\nbars\n```" {
		t.Errorf("the drawn block copies as %q", got)
	}
	if width == nil || width() != 300-24 {
		t.Errorf("BlockWidth gives no width or one other than the scroll's padded %v", 300-24)
	}
	if !app.Exists("text:x") {
		t.Errorf("a go block shows no code")
	}
}

func TestTextViewColorsSpansAndRevealsSpoilers(t *testing.T) {
	text, bar, red := core.RGB(0x101010), core.RGB(0x808080), core.RGB(0xe01b24)
	hiddenColor := core.SetColor(bar.Faded(0))
	var opened []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{
			Document: textview.Document{Blocks: []textview.Block{textview.Paragraph{Content: []textview.Inline{
				textview.Span{Content: []textview.Inline{textview.Text{Text: "blue"}}, Color: core.RGB(0x336699)},
				textview.Text{Text: " then "},
				textview.Spoiler{Content: []textview.Inline{textview.Text{Text: "secret"}}, Reason: "plot"},
				textview.Text{Text: " and "},
				textview.Spoiler{Content: []textview.Inline{
					textview.Span{Content: []textview.Inline{textview.Text{Text: "red"}}, Color: red},
					textview.Mark{Content: []textview.Inline{textview.Text{Text: "marked"}}},
					textview.Link{URL: "https://example.com", Content: []textview.Inline{textview.Strong{Content: []textview.Inline{textview.Text{Text: "linked"}}}}},
				}},
			}}}},
			OnLinkPress: func(ev textview.LinkPressEvent) { opened = append(opened, ev.URL) },
			Styles: textview.Styles{
				textview.PartRoot:    {Color: text},
				textview.PartLink:    {Color: core.RGB(0x0066cc), TextDecoration: core.TextDecorationUnderline},
				textview.PartSpoiler: {Background: bar},
			},
		}
	})
	if got := app.SpanStyle("text:blue").Color; got != core.RGB(0x336699) {
		t.Errorf("span color = %08x, want 336699ff", got)
	}
	hidden := app.Span("text:secret")
	if hidden.Style.Color != hiddenColor || hidden.Background.Color != bar {
		t.Errorf("hidden spoiler color %08x on %08x, want %08x on %08x", hidden.Style.Color, hidden.Background.Color, hiddenColor, bar)
	}
	// What the content asks for (colors, marks, decorations) stays hidden until revealed.
	for _, chars := range []string{"red", "marked", "linked"} {
		sp := app.Span("text:" + chars)
		if sp.Style.Color != hiddenColor || sp.Background.Color != bar {
			t.Errorf("hidden %s color %08x on %08x, want %08x on %08x", chars, sp.Style.Color, sp.Background.Color, hiddenColor, bar)
		}
		if sp.Style.Decoration != 0 {
			t.Errorf("hidden %s decoration = %v, want none", chars, sp.Style.Decoration)
		}
	}
	app.Press("text:secret")
	app.Settle()
	shown := app.Span("text:secret")
	if shown.Style.Color != text || shown.Background.Color != 0 {
		t.Errorf("revealed spoiler color %08x on %08x, want %08x on none", shown.Style.Color, shown.Background.Color, text)
	}
	// First press on a hidden linked spoiler reveals it without firing OnLinkPress.
	app.Press("text:linked")
	app.Settle()
	if len(opened) != 0 {
		t.Fatalf("pressing hidden link fired OnLinkPress: %v", opened)
	}
	if got := app.SpanStyle("text:red").Color; got != red {
		t.Errorf("revealed span color %08x, want %08x", got, red)
	}
	if got := app.Span("text:linked").Style.Decoration; got != core.TextDecorationUnderline {
		t.Errorf("revealed link decoration = %v, want underline", got)
	}
	app.Press("text:linked")
	app.Settle()
	if len(opened) != 1 || opened[0] != "https://example.com" {
		t.Errorf("pressing revealed link opened %v, want [https://example.com]", opened)
	}
}

func TestTextViewSpoilerEdgeCases(t *testing.T) {
	// Default unstyled PartSpoiler falls back to the text's color for its bar.
	t.Run("unstyled_bar_uses_text_color", func(t *testing.T) {
		text := core.RGB(0x222222)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{
				Document: textview.Document{Blocks: []textview.Block{textview.Paragraph{Content: []textview.Inline{
					textview.Spoiler{Content: []textview.Inline{textview.Text{Text: "plain"}}},
				}}}},
				Styles: textview.Styles{textview.PartRoot: {Color: text}},
			}
		})
		sp := app.Span("text:plain")
		if sp.Style.Color != text || sp.Background.Color != text {
			t.Errorf("unstyled hidden spoiler = %08x on %08x, want both %08x", sp.Style.Color, sp.Background.Color, text)
		}
	})

	// Translucent PartSpoiler background keeps text alpha at zero so it cannot double-composite visibly.
	t.Run("translucent_bar_hides_text_alpha", func(t *testing.T) {
		bar := core.RGBA(0x333333, 0.55)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{
				Document: textview.Document{Blocks: []textview.Block{textview.Paragraph{Content: []textview.Inline{
					textview.Spoiler{Content: []textview.Inline{textview.Text{Text: "faded"}}},
				}}}},
				Styles: textview.Styles{textview.PartSpoiler: {Background: bar}},
			}
		})
		sp := app.Span("text:faded")
		if sp.Style.Color&0xff != 0 || sp.Background.Color != bar {
			t.Errorf("translucent spoiler = %08x on %08x, want alpha 0 on %08x", sp.Style.Color, sp.Background.Color, bar)
		}
	})

	// Reveal state survives streaming prefix growth and resets when replaced by a different spoiler.
	t.Run("reveal_resets_on_content_change", func(t *testing.T) {
		text, bar := core.RGB(0x101010), core.RGB(0x808080)
		var secret *core.Signal[string]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			secret = core.NewSignal(cx, "sec")
			return textview.TextView{
				DocumentFunc: func() textview.Document {
					return textview.Document{Blocks: []textview.Block{textview.Paragraph{Content: []textview.Inline{
						textview.Spoiler{Content: []textview.Inline{textview.Text{Text: secret.Get()}}},
					}}}}
				},
				Styles: textview.Styles{
					textview.PartRoot:    {Color: text},
					textview.PartSpoiler: {Background: bar},
				},
			}
		})
		app.Press("text:sec")
		app.Settle()
		if got := app.Span("text:sec").Background.Color; got != 0 {
			t.Fatalf("revealed spoiler bg = %08x, want 0", got)
		}
		// Streaming growth keeps it revealed.
		secret.Set("secret")
		app.Settle()
		if got := app.Span("text:secret").Background.Color; got != 0 {
			t.Errorf("grown spoiler bg = %08x, want 0 (should stay revealed)", got)
		}
		// Replacing with a new spoiler hides it again.
		secret.Set("different")
		app.Settle()
		if got := app.Span("text:different").Background.Color; got != bar {
			t.Errorf("replaced spoiler bg = %08x, want %08x (should reset to hidden)", got, bar)
		}
	})

	// An inline attachment inside a hidden spoiler blocks its own press and reveals the spoiler on press.
	t.Run("attachment_blocks_own_press_and_reveals", func(t *testing.T) {
		bar := core.RGB(0x808080)
		var imagePresses int
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{
				Document: textview.Document{Blocks: []textview.Block{textview.Paragraph{Content: []textview.Inline{
					textview.Spoiler{Content: []textview.Inline{textview.Image{Src: "cat.png", Alt: "cat", Width: core.Pt(40), Height: core.Pt(40)}}},
				}}}},
				OnImagePress: func(textview.Image) { imagePresses++ },
				Styles:       textview.Styles{textview.PartSpoiler: {Background: bar}},
			}
		})
		// While hidden, the image is transparent inside a bar view that takes the reveal press.
		img := app.Find("cat")
		barView := img.Parent.Parent
		if barView.Style.Background != bar {
			t.Fatalf("hidden attachment bar background = %08x, want %08x", barView.Style.Background, bar)
		}
		if img.Parent.Style.Opacity != 0 {
			t.Errorf("hidden attachment inner opacity = %v, want 0", img.Parent.Style.Opacity)
		}
		// Pressing at the image's location hits the bar (revealing the spoiler), not OnImagePress.
		app.Press("cat")
		app.Settle()
		if imagePresses != 0 {
			t.Fatalf("pressing hidden attachment fired OnImagePress %d times", imagePresses)
		}
		// After reveal, pressing the image fires OnImagePress.
		app.Press("cat")
		app.Settle()
		if imagePresses != 1 {
			t.Errorf("pressing revealed attachment fired OnImagePress %d times, want 1", imagePresses)
		}
	})
}

// TestTextViewCodeBlockMaxLines caps a long code block at CodeBlockMaxLines
// lines of its line height and its scroll's padding, and leaves a short one
// its own height.
func TestTextViewCodeBlockMaxLines(t *testing.T) {
	for _, tc := range []struct {
		lines      int
		want       core.Points
		wantScroll bool
	}{
		{30, 16*10 + 2*4, true},
		{16, 16*10 + 2*4, false},
		{3, 3*10 + 2*4, false},
	} {
		code := strings.TrimSuffix(strings.Repeat("line\n", tc.lines), "\n")
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{Markdown: "```\n" + code + "\n```", TestID: "doc", CodeBlockMaxLines: 16,
				StyleOf: func(p textview.Part) core.Style {
					switch p {
					case textview.PartCodeBlockScroll:
						return core.Style{Padding: core.Edges{Top: 4, Bottom: 4}}
					case textview.PartCodeBlockCode:
						return core.Style{FontSize: 8, LineHeight: 10}
					}
					return core.Style{}
				}}
		})
		if got := app.Find("id:doc").Frame.Size.Height; got != tc.want {
			t.Errorf("%d lines: height %v, want %v", tc.lines, got, tc.want)
		}
		hscroll := app.Find("text:/line/").Parent
		vscroll := hscroll.Parent
		if hscroll.Kind != nsgotest.KindScroll || !hscroll.Scroll.Horizontal {
			t.Fatalf("%d lines: inner parent is %v (horizontal=%v), want horizontal scroll", tc.lines, hscroll.Kind, hscroll.Scroll.Horizontal)
		}
		if vscroll.Kind != nsgotest.KindScroll || vscroll.Scroll.Horizontal {
			t.Fatalf("%d lines: outer parent is %v (horizontal=%v), want vertical scroll", tc.lines, vscroll.Kind, vscroll.Scroll.Horizontal)
		}
		overflows := vscroll.Content.Height > vscroll.Frame.Size.Height
		if overflows != tc.wantScroll {
			t.Errorf("%d lines: vertical overflow = %v (content %v, frame %v), want %v",
				tc.lines, overflows, vscroll.Content.Height, vscroll.Frame.Size.Height, tc.wantScroll)
		}
	}
}

func TestTextViewCodeBlockMaxLinesEdgeCases(t *testing.T) {
	lines30 := strings.TrimSuffix(strings.Repeat("line\n", 30), "\n")

	t.Run("zero and negative do not cap or add vertical scroll", func(t *testing.T) {
		for _, capLines := range []int{0, -4} {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return textview.TextView{Markdown: "```\n" + lines30 + "\n```", TestID: "doc", CodeBlockMaxLines: capLines,
					Styles: textview.Styles{
						textview.PartCodeBlockScroll: {Padding: core.Edges{Top: 4, Bottom: 4}},
						textview.PartCodeBlockCode:   {FontSize: 8, LineHeight: 10},
					}}
			})
			if got, want := app.Find("id:doc").Frame.Size.Height, core.Points(30*10+8); got != want {
				t.Errorf("cap=%d: height %v, want %v", capLines, got, want)
			}
			hscroll := app.Find("text:/line/").Parent
			if hscroll.Parent.Kind == nsgotest.KindScroll {
				t.Errorf("cap=%d: unexpected outer scroll view around code block", capLines)
			}
		}
	})

	t.Run("line height forms, borders and font scale", func(t *testing.T) {
		// LineHeightEm + FontSize + BorderWidth on PartCodeBlockScroll.
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{Markdown: "```\n" + lines30 + "\n```", TestID: "doc", CodeBlockMaxLines: 10,
				Styles: textview.Styles{
					textview.PartRoot:            {FontSize: 10},
					textview.PartCodeBlockScroll: {Padding: core.Edges{Top: 4, Bottom: 4}, BorderWidth: 1},
					textview.PartCodeBlockCode:   {LineHeightEm: 1.5},
				}}
		})
		// 10 lines * (1.5 * 10) + 8 padding + 2 border = 160.
		if got, want := app.Find("id:doc").Frame.Size.Height, core.Points(10*15+8+2); got != want {
			t.Errorf("LineHeightEm+border height = %v, want %v", got, want)
		}
		// Dynamic Type FontScale scales lines, not padding or borders.
		app.SetEnvironment(core.Environment{FontScale: 2})
		if got, want := app.Find("id:doc").Frame.Size.Height, core.Points(10*30+8+2); got != want {
			t.Errorf("FontScale=2 height = %v, want %v", got, want)
		}

		// LineHeightMultiple inherits from PartRoot and multiplies PartCodeBlockCode's FontSize.
		app2 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{Markdown: "```\n" + lines30 + "\n```", TestID: "doc", CodeBlockMaxLines: 10,
				Styles: textview.Styles{
					textview.PartRoot:          {LineHeightMultiple: 1.5},
					textview.PartCodeBlockCode: {FontSize: 12},
				}}
		})
		if got, want := app2.Find("id:doc").Frame.Size.Height, core.Points(10*18); got != want {
			t.Errorf("LineHeightMultiple height = %v, want %v", got, want)
		}

		// LineHeightEm without FontSize overrides PartRoot's LineHeight instead of leaking it.
		app3 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{Markdown: "```\n" + lines30 + "\n```", TestID: "doc", CodeBlockMaxLines: 10,
				Styles: textview.Styles{
					textview.PartRoot:          {LineHeight: 20},
					textview.PartCodeBlockCode: {LineHeightEm: 1.5},
				}}
		})
		hscroll := app3.Find("text:/line/").Parent
		vscroll := hscroll.Parent
		if vscroll.Content.Height > vscroll.Frame.Size.Height {
			t.Errorf("LineHeightEm without FontSize should not cap using PartRoot.LineHeight (content %v, frame %v)",
				vscroll.Content.Height, vscroll.Frame.Size.Height)
		}
	})

	t.Run("horizontal and vertical scroll plus NoCodeBlockScrollbar", func(t *testing.T) {
		longCode := strings.TrimSuffix(strings.Repeat(strings.Repeat("x", 80)+"\n", 20), "\n")
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{
				Markdown:             "```\n" + longCode + "\n```",
				TestID:               "doc",
				CodeBlockMaxLines:    8,
				NoCodeBlockScrollbar: true,
				Styles: textview.Styles{
					textview.PartCodeBlockScroll: {Padding: core.Edges{Top: 4, Bottom: 4, Left: 6, Right: 6}},
					textview.PartCodeBlockCode:   {FontSize: 10, LineHeight: 12},
				},
			}
		}, nsgotest.Size(160, 400))
		hscroll := app.Find("text:/xxxx/").Parent
		vscroll := hscroll.Parent
		if hscroll.Content.Width <= hscroll.Frame.Size.Width {
			t.Errorf("horizontal scroll did not overflow: content %v <= frame %v", hscroll.Content.Width, hscroll.Frame.Size.Width)
		}
		if vscroll.Content.Height <= vscroll.Frame.Size.Height {
			t.Errorf("vertical scroll did not overflow: content %v <= frame %v", vscroll.Content.Height, vscroll.Frame.Size.Height)
		}
		if !hscroll.Scroll.HideIndicator || !vscroll.Scroll.HideIndicator {
			t.Errorf("NoCodeBlockScrollbar did not hide both indicators: horizontal=%v vertical=%v",
				hscroll.Scroll.HideIndicator, vscroll.Scroll.HideIndicator)
		}
	})

	t.Run("does not shrink below natural or capped height in fixed column", func(t *testing.T) {
		shortCode := "a\nb\nc"
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{
				Style: core.Style{Height: core.Pt(80)},
				Children: []core.Node{
					core.View{Style: core.Style{Height: core.Pt(70)}},
					textview.TextView{
						Markdown:          "```\n" + shortCode + "\n```",
						TestID:            "doc",
						CodeBlockMaxLines: 16,
						Styles: textview.Styles{
							textview.PartCodeBlockScroll: {Padding: core.Edges{Top: 4, Bottom: 4}},
							textview.PartCodeBlockCode:   {FontSize: 8, LineHeight: 10},
						},
					},
				},
			}
		})
		vscroll := app.Find("text:/a/").Parent.Parent
		if got, want := vscroll.Frame.Size.Height, core.Points(3*10+8); got != want {
			t.Errorf("short code block shrank to %v, want %v", got, want)
		}
	})

	t.Run("selection and copy across capped code block", func(t *testing.T) {
		var sel core.TextSelection
		md := "Before\n\n```go\n" + lines30 + "\n```\n\nAfter"
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{
				TestID:            "doc",
				Markdown:          md,
				Selectable:        true,
				CodeBlockMaxLines: 8,
				OnTextSelection:   func(s core.TextSelection) { sel = s },
				Styles: textview.Styles{
					textview.PartCodeBlockScroll: {Padding: core.Edges{Top: 4, Bottom: 4}},
					textview.PartCodeBlockCode:   {FontSize: 8, LineHeight: 10},
				},
			}
		})
		app.SelectTextRange("id:doc", "text:Before", 0, "text:After", 5)
		if sel.Markdown != md {
			t.Errorf("Markdown mismatch across capped code block:\ngot:\n%s\nwant:\n%s", sel.Markdown, md)
		}
		if !strings.Contains(sel.Text, "Before") || !strings.Contains(sel.Text, lines30) || !strings.Contains(sel.Text, "After") {
			t.Errorf("plain Text missing content across capped code block: %q", sel.Text)
		}
	})
}

func TestTextViewCodeBlockActionHitSlop(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{
			Markdown: "```go\nx := 1\n```",
			CodeBlockActions: []textview.CodeAction{
				{ID: textview.CopyAction, Label: "Copy"},
				{ID: "export", Label: "Export"},
			},
		}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	copyBtn := app.Find("label:Copy")
	exportBtn := app.Find("label:Export")
	copyID := copyBtn.ID
	if got, want := copyBtn.Props.HitSlop, core.All(2); got != want {
		t.Fatalf("desktop Copy HitSlop = %v, want %v", got, want)
	}
	if got, want := exportBtn.Props.HitSlop, core.All(2); got != want {
		t.Fatalf("desktop Export HitSlop = %v, want %v", got, want)
	}

	// Coarse pointer (touch) expands hit slop to 10 pt a side in place.
	app.SetEnvironment(core.Environment{Idiom: core.IdiomPhone})
	copyBtn = app.Find("label:Copy")
	if copyBtn.ID != copyID {
		t.Fatalf("Copy button remounted on pointer change: %d -> %d", copyID, copyBtn.ID)
	}
	if got, want := copyBtn.Props.HitSlop, core.All(10); got != want {
		t.Fatalf("phone Copy HitSlop = %v, want %v", got, want)
	}
	if got, want := app.Find("label:Export").Props.HitSlop, core.All(10); got != want {
		t.Fatalf("phone Export HitSlop = %v, want %v", got, want)
	}

	// Explicit coarse pointer on web/desktop takes 10 pt; Mac idiom takes 2 pt.
	app.SetEnvironment(core.Environment{OS: core.OSWeb, Idiom: core.IdiomDesktop, Pointer: core.PointerCoarse})
	if got, want := app.Find("label:Copy").Props.HitSlop, core.All(10); got != want {
		t.Fatalf("coarse web Copy HitSlop = %v, want %v", got, want)
	}
	app.SetEnvironment(core.Environment{Idiom: core.IdiomMac})
	if got, want := app.Find("label:Copy").Props.HitSlop, core.All(2); got != want {
		t.Fatalf("mac-idiom Copy HitSlop = %v, want %v", got, want)
	}
}

func TestTextViewCodeBlockPinsLTRInRTLContainer(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{LayoutDirection: core.DirectionRTL, Width: core.Pt(320)},
			Children: []core.Node{
				textview.TextView{
					Markdown:         "Paragraph.\n\n```go\nreturn f(x);\n```",
					CodeBlockActions: []textview.CodeAction{{ID: textview.CopyAction, Label: "Copy"}},
					Styles: textview.Styles{
						textview.PartCodeBlockAction: {Width: core.Pt(40), Height: core.Pt(24)},
					},
				},
			},
		}
	}, nsgotest.Size(320, 200))

	para := app.Find("text:Paragraph.")
	if !para.TextStyle.RTL {
		t.Fatal("paragraph inside RTL container should lay out RTL")
	}
	code := app.Find("text:/return f\\(x\\);/")
	if code.TextStyle.RTL {
		t.Fatal("code block text must stay LTR inside an RTL container")
	}
	copyBtn := app.Find("label:Copy")
	block := code.Parent.Parent
	btnLeft := copyBtn.Bounds().Origin.X
	blockMid := block.Bounds().Origin.X + block.Frame.Size.Width/2
	if btnLeft < blockMid {
		t.Fatalf("code block action x=%v should stay on right side (>= %v) in RTL container", btnLeft, blockMid)
	}
}

// A custom image is one named image, until it holds a control, which screen readers then reach; a linked one stays its link's.
func TestRenderedImageExposesItsControls(t *testing.T) {
	for _, c := range []struct {
		name, markdown string
		control, named bool
	}{
		{"block picture", "![A chart](https://x/y.png)", false, true},
		{"block with a control", "![A chart](https://x/y.png)", true, false},
		{"inline with a control", "See ![A chart](https://x/y.png) here", true, false},
		{"linked with a control", "[![A chart](https://x/y.png)](https://x)", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return textview.TextView{Markdown: c.markdown, OnImagePress: func(textview.Image) {}, RenderImage: func(*core.Scope, textview.Image) core.Node {
					v := core.View{TestID: "picture", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
					if c.control {
						v.Children = []core.Node{core.View{TestID: "zoom", Role: core.RoleButton, Label: "Zoom", OnPress: func(core.PressEvent) {}}}
					}
					return v
				}}
			})
			app.Settle()
			p := app.Find("id:picture").Parent.Props
			if named := p.Role == core.RoleImage && p.Label == "A chart"; named != c.named || named == (p.Accessible == core.AccessibleNo) {
				t.Fatalf("image props = %+v, want a named image: %v", p, c.named)
			}
		})
	}
}

func TestTextViewMaxLines(t *testing.T) {
	longText := strings.TrimSpace(strings.Repeat("word ", 60))
	measure := func(t *testing.T, md string, maxLines int) core.Points {
		t.Helper()
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{
				Style: core.Style{Width: core.Pt(120)},
				Children: []core.Node{
					textview.TextView{
						TestID:   "doc",
						Markdown: md,
						MaxLines: maxLines,
						Styles: textview.Styles{
							textview.PartParagraph: {FontSize: 10, LineHeight: 12},
							textview.PartHeading1:  {FontSize: 12, LineHeight: 16},
						},
					},
				},
			}
		})
		return app.Find("id:doc").Frame.Size.Height
	}

	t.Run("paragraph", func(t *testing.T) {
		uncapped := measure(t, longText, 0)
		capped := measure(t, longText, 2)
		if capped <= 0 || capped >= uncapped {
			t.Fatalf("capped paragraph height = %v, uncapped = %v; want 0 < capped < uncapped", capped, uncapped)
		}
		if want := core.Points(24); capped != want {
			t.Errorf("capped paragraph height = %v, want %v", capped, want)
		}
	})

	t.Run("heading", func(t *testing.T) {
		md := "# " + longText
		uncapped := measure(t, md, 0)
		capped := measure(t, md, 1)
		if capped <= 0 || capped >= uncapped {
			t.Fatalf("capped heading height = %v, uncapped = %v; want 0 < capped < uncapped", capped, uncapped)
		}
		if want := core.Points(16); capped != want {
			t.Errorf("capped heading height = %v, want %v", capped, want)
		}
	})
}
