package richeditor_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	uirich "github.com/nsgo-dev/nsgo/ui/richeditor"
)

// TestViewTakesTyping lays a document out in ui's look and types into it.
func TestViewTakesTyping(t *testing.T) {
	s, err := richeditor.NewSession(richeditor.SessionConfig{
		Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.TableKit(richeditor.TableOptions{})),
		Markdown:   "# Title\n\nSome **bold** text\n\n| a | b |\n| --- | --- |\n| c | d |\n"})
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		return uirich.View{Editor: s, Label: "Doc", Style: core.Style{Width: core.Pt(360), Height: core.Pt(400)}}
	})
	app.Find("text:Title")
	if h := app.Find("text:Title").Frame.Size.Height; h < 30 {
		t.Fatalf("a heading's line is %v tall", h)
	}
	if a, d := app.Find(`text:"a"`).Parent, app.Find(`text:"d"`).Parent; a.Frame.Origin.X == d.Frame.Origin.X {
		t.Fatalf("the table's cells stack: %+v %+v", a.Frame, d.Frame)
	}
	app.Press("text:Some bold text")
	app.Settle()
	if _, ok := s.State().Selection.(*richeditor.TextSelection); !ok || s.State().Selection.FromPos().Parent().TextContent() != "Some bold text" {
		t.Fatalf("a press landed in %q", s.State().Selection.FromPos().Parent().TextContent())
	}
	app.Type("role:textbox", "!")
	if !strings.Contains(s.Text(), "!") {
		t.Fatalf("typing left %q", s.Text())
	}
}

// TestViewShowsAnInlineImage lays a sentence holding an image out in ui's
// look: the paragraph keeps the picture in the line, a press on it selects
// the node, and the Markdown reads as it came.
func TestViewShowsAnInlineImage(t *testing.T) {
	exts := append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.Extension{Name: "inlineImage",
		Nodes: []richeditor.NodeSpec{{Name: "inlineImage", Inline: true, Group: "inline", Atom: true,
			Attrs: []richeditor.AttrSpec{{Name: "src"}, {Name: "alt", HasDefault: true}, {Name: "title", HasDefault: true}}}}})
	s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: exts, Markdown: "see ![pic](a.png) here\n\n![solo](b.png)\n"})
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		return uirich.View{Editor: s, Label: "Doc", Style: core.Style{Width: core.Pt(360), Height: core.Pt(400)}}
	})
	// Two pictures, both views: the inline one's in the first paragraph's
	// line, the standalone one the second block.
	images := app.QueryMounted("role:image")
	if len(images) != 2 {
		t.Fatalf("%d image views", len(images))
	}
	text := app.Find("text:see ￼ here")
	pageY := func(v *nsgotest.View) core.Points {
		y := v.Frame.Origin.Y
		for p := v.Parent; p != nil; p = p.Parent {
			y += p.Frame.Origin.Y - p.Offset.Y
		}
		return y
	}
	if pageY(images[0]) < pageY(text) || pageY(images[0]) > pageY(text)+text.Frame.Size.Height {
		t.Fatalf("the inline image is not in the text's line: %v vs %v", images[0].Frame, text.Frame)
	}
	if pageY(images[1]) <= pageY(text) {
		t.Fatalf("the block image did not follow the line: %v", images[1].Frame)
	}
	app.PressAt("role:image", core.Point{X: images[0].Frame.Size.Width / 2, Y: images[0].Frame.Size.Height / 2})
	sel, ok := s.State().Selection.(*richeditor.NodeSelection)
	if !ok || sel.Node.Type.Name != "inlineImage" {
		t.Fatalf("selection %+v", s.State().Selection)
	}
	if got := s.Markdown(); !strings.Contains(got, "![pic](a.png)") || !strings.Contains(got, "![solo](b.png)") {
		t.Fatalf("markdown %q", got)
	}
}

// TestViewTouchSelectionHandlesUseThemeAccent checks that ui/richeditor styles touch selection handles with the theme accent and lets apps override them.
func TestViewTouchSelectionHandlesUseThemeAccent(t *testing.T) {
	if target := nsgotest.Target(); target != "" && target != "android" && !strings.HasPrefix(target, "ios") {
		t.Skipf("touch selection and its handles are a phone's: %s has none", target)
	}
	s, err := richeditor.NewSession(richeditor.SessionConfig{
		Extensions: richeditor.StarterKit(richeditor.StarterOptions{}),
		Markdown:   "touch selection test\n"})
	if err != nil {
		t.Fatal(err)
	}
	override := core.RGB(0xff2200)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		return uirich.View{Editor: s, Label: "Doc",
			Styles: richeditor.Styles{SelectionHandle: core.Style{Background: override}},
			Style:  core.Style{Width: core.Pt(360), Height: core.Pt(200)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.Settle()
	r, ok := coordsIn(app, s.PageCoordsAtPos, 3, 1)
	if !ok {
		t.Fatal("no page coords")
	}
	app.LongPressAt("id:rich-editor-content", core.Point{X: core.Points(r.X), Y: core.Points(r.Y + r.Height/2)})
	start := app.Find("id:rich-editor-selection-handle-start")
	if len(start.Children) == 0 || len(start.Children[0].Children) == 0 {
		t.Fatalf("handle missing knob view: %+v", start)
	}
	knob := start.Children[0].Children[0]
	if knob.Style.Background != override {
		t.Fatalf("knob background = %v, want %v", knob.Style.Background, override)
	}
	if app.EditMenu == nil {
		t.Fatal("expected system edit menu on touch long press")
	}
}

func TestViewForwardsAutoCapitalizeAndNoAutoCorrect(t *testing.T) {
	for _, tc := range []struct {
		name           string
		autoCapitalize core.AutoCapitalize
		noAutoCorrect  bool
		wantCap        core.AutoCapitalize
		wantNoCorrect  bool
	}{
		{
			name:          "default",
			wantCap:       core.AutoCapitalizeSentences,
			wantNoCorrect: false,
		},
		{
			name:           "none and no autocorrect",
			autoCapitalize: core.AutoCapitalizeNone,
			noAutoCorrect:  true,
			wantCap:        core.AutoCapitalizeNone,
			wantNoCorrect:  true,
		},
		{
			name:           "words",
			autoCapitalize: core.AutoCapitalizeWords,
			wantCap:        core.AutoCapitalizeWords,
			wantNoCorrect:  false,
		},
		{
			name:           "characters and no autocorrect",
			autoCapitalize: core.AutoCapitalizeCharacters,
			noAutoCorrect:  true,
			wantCap:        core.AutoCapitalizeCharacters,
			wantNoCorrect:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := richeditor.NewSession(richeditor.SessionConfig{
				Extensions: richeditor.StarterKit(richeditor.StarterOptions{}),
				Markdown:   "hello\n"})
			if err != nil {
				t.Fatal(err)
			}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(core.DefaultTheme())
				return uirich.View{
					Editor:         s,
					Label:          "Doc",
					AutoCapitalize: tc.autoCapitalize,
					NoAutoCorrect:  tc.noAutoCorrect,
					Style:          core.Style{Width: core.Pt(360), Height: core.Pt(200)},
				}
			})
			got := app.Find("role:textbox").Input
			if got.AutoCapitalize != tc.wantCap || got.NoAutoCorrect != tc.wantNoCorrect {
				t.Fatalf("sink AutoCapitalize=%v NoAutoCorrect=%v, want %v %v",
					got.AutoCapitalize, got.NoAutoCorrect, tc.wantCap, tc.wantNoCorrect)
			}
		})
	}
}

// TestViewDrawsFolds draws a fold's content under its summary's text, and
// closes it from the chevron.
func TestViewDrawsFolds(t *testing.T) {
	s, err := richeditor.NewSession(richeditor.SessionConfig{
		Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.Details()),
		Markdown:   "<details open>\n<summary>More</summary>\n\nbody\n\n</details>\n"})
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		return uirich.View{Editor: s, Label: "Doc", Style: core.Style{Width: core.Pt(360), Height: core.Pt(400)}}
	})
	app.Settle()
	line, ok := coordsIn(app, s.CoordsAtPos, 2, 1)
	body, ok2 := coordsIn(app, s.CoordsAtPos, 9, 1)
	if !ok || !ok2 || line.X != body.X || body.Y <= line.Y {
		t.Fatalf("the summary's text is at %+v, the content's at %+v", line, body)
	}
	if marker := app.Find("id:rich-editor-details-marker").Frame; float64(marker.Size.Height) != 22 || marker.Size.Width != 24 {
		t.Fatalf("the marker is %+v", marker)
	}
	app.Press("id:rich-editor-details-marker")
	if app.Exists("text:body") {
		t.Fatal("the chevron does not close the fold")
	}
}

// TestViewLinkHintIsTheAppsToTurnOff rests the pointer on a link: ui's hint
// shows, unless the app's LinkHint returns nil for a link card of its own.
func TestViewLinkHintIsTheAppsToTurnOff(t *testing.T) {
	for _, tc := range []struct {
		name string
		hint func(base.LinkHint) core.Node
		want bool
	}{
		{"ui's", nil, true},
		{"none", func(base.LinkHint) core.Node { return nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: richeditor.StarterKit(richeditor.StarterOptions{}), Markdown: "[link](https://example.test/docs)\n"})
			if err != nil {
				t.Fatal(err)
			}
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return uirich.View{Editor: s, LinkHint: tc.hint, Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)}}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			app.Settle()
			r, ok := coordsIn(app, s.CoordsAtPos, 2, 1)
			if !ok {
				t.Fatal("no coordinates in the link")
			}
			app.HoverAt("id:rich-editor-content", core.Point{X: core.Points(r.X), Y: core.Points(r.Y + r.Height/2)})
			app.Advance(600 * time.Millisecond)
			if got := app.Exists("id:link-hint-url"); got != tc.want {
				t.Fatalf("hint shown: %v, want %v", got, tc.want)
			}
		})
	}
}

// coordsIn is at(pos, side), a session's CoordsAtPos or PageCoordsAtPos, on app's goroutine, which on a target is the platform's engine's.
func coordsIn(app *nsgotest.App, at func(pos, side int) (richeditor.Rect2, bool), pos, side int) (r richeditor.Rect2, ok bool) {
	app.Post(func() { r, ok = at(pos, side) })
	app.Settle()
	return r, ok
}
