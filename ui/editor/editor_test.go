package editor

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/editor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestEditorTakesUIsColorsAndFollowsTheTheme mounts code in ui's colors and
// switches to the dark appearance under it.
func TestEditorTakesUIsColorsAndFollowsTheTheme(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{TestID: "editor", Label: "Code", DefaultValue: "plain words\n", Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	}, nsgotest.Size(600, 400))
	app.Settle()
	text := app.Find("id:editor >> text:plain words")
	light := text.TextStyle.Color
	if light == 0 || text.TextStyle.Font.Size != ui.TypeCode.FontSize {
		t.Fatalf("color %#x, size %v; want ui's text color at %v\n%s", light, text.TextStyle.Font.Size, ui.TypeCode.FontSize, app.Dump())
	}
	app.SetEnvironment(core.Environment{Dark: true})
	app.Settle()
	if dark := app.Find("id:editor >> text:plain words").TextStyle.Color; dark == 0 || dark == light {
		t.Fatalf("dark color %#x, light %#x; want the dark palette's", dark, light)
	}
}

// TestEditorMergesTheAppsStylesOverUIs gives the content the app's color,
// keeping ui's size.
func TestEditorMergesTheAppsStylesOverUIs(t *testing.T) {
	red := core.RGB(0xff0000)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{TestID: "editor", DefaultValue: "plain words\n", Styles: editor.Styles{Content: core.Style{Color: red}},
			Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	}, nsgotest.Size(600, 400))
	app.Settle()
	if c := app.Find("id:editor >> text:plain words").TextStyle.Color; c != red {
		t.Fatalf("color %#x, want the app's %#x\n%s", c, red, app.Dump())
	}
}

// TestMergeCoversEveryPart sets each part in the app's styles and expects
// it over ui's.
func TestMergeCoversEveryPart(t *testing.T) {
	var app editor.Styles
	v := reflect.ValueOf(&app).Elem()
	for i := range v.NumField() {
		v.Field(i).Set(reflect.ValueOf(core.Style{FontSize: core.Points(i + 1)}))
	}
	got := reflect.ValueOf(merge(editor.Styles{}, app))
	for i := range got.NumField() {
		if s := got.Field(i).Interface().(core.Style); s.FontSize != core.Points(i+1) {
			t.Errorf("%s not merged", got.Type().Field(i).Name)
		}
	}
}

// TestEditorSupportsLineSpans verifies ui/editor.Editor forwards LineSpans.
func TestEditorSupportsLineSpans(t *testing.T) {
	kwColor := core.RGB(0x00aa66)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{
			TestID:         "editor",
			Language:       "go",
			NoHighlighting: true,
			DefaultValue:   "func main() {}\n",
			LineSpans: func(line int, text string) []editor.StyledSpan {
				if line == 0 {
					return []editor.StyledSpan{{Start: 0, End: 4, Style: core.Style{Color: kwColor, FontWeight: core.FontWeightBold}}}
				}
				return nil
			},
			Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)},
		}
	}, nsgotest.Size(600, 400))
	app.Settle()
	if got := app.SpanStyle("text:func main() {} >> nth=0").Color; got != kwColor {
		t.Fatalf("LineSpans color = %#x, want %#x", got, kwColor)
	}
}

// TestCompletionKindsShowWhole opens a completion list of the common kinds and finds each one whole in its column, with the labels lined up after it, in the approximate font and the platform's.
func TestCompletionKindsShowWhole(t *testing.T) {
	kinds := []editor.CompletionKind{"field", "method", "function", "variable", "class", "module", "property", "keyword"}
	engines := map[string]core.TextEngine{"approximate": core.ApproxTextEngine{}}
	if native := nsgotest.PlatformTextEngine(); native != nil {
		engines["platform"] = native
	}
	for name, engine := range engines {
		t.Run(name, func(t *testing.T) {
			var scope *core.Scope
			var app *nsgotest.App
			open := func(styles editor.Styles) []*nsgotest.View {
				ref := &editor.Ref{}
				app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
					scope = cx
					return Editor{Ref: ref, Label: "Code", Completion: true, Styles: styles, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)},
						OnCompletionRequest: func(r editor.CompletionRequest) {
							var items []editor.CompletionItem
							for _, kind := range kinds {
								items = append(items, editor.CompletionItem{Label: "x_" + string(kind), Kind: kind})
							}
							ref.PresentCompletions(r.ID, items, false)
						}}
				}, nsgotest.Size(600, 400), nsgotest.TextEngine(engine))
				ref.Focus()
				app.Settle()
				app.Type("label:Code", "x")
				rows := app.Query("role:menuitem")
				if len(rows) != len(kinds) {
					t.Fatalf("%d items, want %d\n%s", len(rows), len(kinds), app.Dump())
				}
				return rows
			}

			rows := open(editor.Styles{})
			for _, row := range rows {
				kind, label := row.Children[0], row.Children[1]
				var need core.Points
				app.Post(func() { need = core.Points(scope.MeasureText(kind.Text, kind.TextStyle.Font).Width) })
				app.Settle()
				if got := kind.Frame.Size.Width; need <= 0 || got < need {
					t.Errorf("%q takes %v points and has %v", kind.Text, need, got)
				}
				if got, want := label.Frame.Origin.X, rows[0].Children[1].Frame.Origin.X; got != want {
					t.Errorf("%q starts at %v, want %v as the first label", label.Text, got, want)
				}
			}

			rows = open(editor.Styles{CompletionKind: core.Style{Width: core.Pt(90)}})
			if got := rows[0].Children[0].Frame.Size.Width; got != 90 {
				t.Errorf("the app's kind column is %v wide, want its 90", got)
			}
		})
	}
}

// TestEditorFontSizeFuncDefaultsLineHeight changes a mounted editor's font
// size through its function and checks that ui's default line height follows.
func TestEditorFontSizeFuncDefaultsLineHeight(t *testing.T) {
	var size *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		size = core.NewSignal(cx, core.Points(ui.TypeCode.FontSize))
		return Editor{TestID: "editor", DefaultValue: "plain words\n", FontSizeFunc: size.Get,
			Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	}, nsgotest.Size(600, 400))
	app.Settle()
	check := func(fontSize core.Points) {
		t.Helper()
		text := app.Find("id:editor >> text:plain words")
		wantLH := fontSize * ui.TypeCode.LineHeight / ui.TypeCode.FontSize
		if text.TextStyle.Font.Size != fontSize || text.TextStyle.LineHeight != wantLH {
			t.Fatalf("the text is %v on %v, want %v on %v", text.TextStyle.Font.Size, text.TextStyle.LineHeight, fontSize, wantLH)
		}
	}
	check(ui.TypeCode.FontSize)
	app.Post(func() { size.Set(26) })
	app.Settle()
	check(26)
}

// TestEditorStylesInlineComposition verifies ui/editor's default Composition
// underline, Caret, CompositionBox, and app Styles.Composition overrides.
func TestEditorStylesInlineComposition(t *testing.T) {
	custom := core.RGB(0xcc2288)
	var ref editor.Ref
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:          &ref,
			TestID:       "editor",
			Label:        "Code",
			AutoFocus:    true,
			DefaultValue: "var x = ",
			Styles:       editor.Styles{Composition: core.Style{TextDecorationColor: custom}},
			Style:        core.Style{Width: core.Pt(400), Height: core.Pt(160)},
		}
	}, nsgotest.Size(400, 160))
	app.Settle()

	ref.SetSelections([]editor.Selection{{Anchor: editor.Position{Line: 0, Column: 8}, Head: editor.Position{Line: 0, Column: 8}}})
	app.Settle()

	app.Compose("label:Code", "nihao")
	app.Settle()

	if !app.Exists("text:var x = nihao") {
		t.Fatalf("ui/editor did not render inline composition:\n%s", app.Dump())
	}
	sp := app.SpanStyle("text:nihao")
	if sp.Decoration&core.TextDecorationUnderline == 0 || sp.DecorationColor != custom {
		t.Fatalf("composition span style = %+v, want underline with color %#x", sp, custom)
	}
	sink := app.Find("label:Code")
	if sink.Input.CompositionBox.Size.Width < 2 || sink.Input.CompositionBox.Size.Height <= 0 {
		t.Fatalf("ui/editor CompositionBox = %+v, want non-empty 2pt-wide caret anchor", sink.Input.CompositionBox)
	}

	app.Commit("label:Code", "42")
	app.Settle()
	if got := ref.Value(); got != "var x = 42" {
		t.Fatalf("value after commit = %q, want %q", got, "var x = 42")
	}
}

func TestEditorInDynamic(t *testing.T) {
	var item *core.Signal[string]
	var rev *core.Signal[int]
	makeText := func(prefix string) string {
		var text strings.Builder
		for i := range 500 {
			fmt.Fprintf(&text, "%s-%03d\n", prefix, i)
		}
		return text.String()
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		item = core.NewSignal(cx, "a")
		rev = core.NewSignal(cx, 0)
		return core.Dynamic(func(*core.Scope) core.Node {
			cur := item.Get()
			rev.Get()
			return Editor{DefaultValue: makeText(cur), Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}}
		})
	}, nsgotest.Size(400, 400))
	scrollID := app.Find("id:editor-scroll").ID
	app.Scroll("id:editor-scroll", 3000)
	app.Settle()

	visibleLine := func(prefix string) string {
		var shown []string
		for i := range 500 {
			s := fmt.Sprintf("%03d", i)
			if app.Exists(fmt.Sprintf("text:%s-%s", prefix, s)) {
				shown = append(shown, s)
			}
		}
		if len(shown) == 0 {
			return ""
		}
		return shown[len(shown)/2]
	}
	beforeLine := visibleLine("a")
	if beforeLine == "" || beforeLine == "000" {
		t.Fatalf("scrolled editor shows line %q, want a scrolled line past 000", beforeLine)
	}

	// Switching items hands the scroll view on and must lay out lines in view, not line 0.
	app.Post(func() { item.Set("b") })
	app.Settle()
	afterSwitch := app.Find("id:editor-scroll")
	if afterSwitch.ID != scrollID {
		t.Fatalf("scroll view ID changed %d -> %d", scrollID, afterSwitch.ID)
	}
	if y := afterSwitch.Offset.Y; y != 0 && app.Exists("text:b-000") {
		t.Fatalf("after switching item: the view is at %v, but the editor lays out its first lines", y)
	}
	if !app.Exists("text:b-" + beforeLine) {
		t.Fatalf("after switching item: expected line b-%s in view at offset %v", beforeLine, afterSwitch.Offset.Y)
	}

	// Rerunning the Dynamic for the same item must keep laying out lines in view.
	app.Post(func() { rev.Set(1) })
	app.Settle()
	afterSame := app.Find("id:editor-scroll")
	if afterSame.ID != scrollID {
		t.Fatalf("same-item rerun: scroll view ID changed %d -> %d", scrollID, afterSame.ID)
	}
	if y := afterSame.Offset.Y; y != 0 && app.Exists("text:b-000") {
		t.Fatalf("after same-item rerun: the view is at %v, but the editor lays out its first lines", y)
	}
	if !app.Exists("text:b-" + beforeLine) {
		t.Fatalf("after same-item rerun: expected line b-%s in view at offset %v", beforeLine, afterSame.Offset.Y)
	}
}
