package ui

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func fruitOptions() []Option[string] {
	return []Option[string]{{Value: "apple", Label: "Apple"}, {Value: "pear", Label: "Pear"}, {Value: "plum", Label: "Plum"}}
}

// A searchable select filters its rows, shows Empty while none matches and
// clears through OnClear.
func TestSelectSearchesAndClears(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var fruit *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			fruit = core.NewSignal(cx, "pear")
			return Select[string]{TestID: "fruit", Label: "Fruit", Options: fruitOptions(), Value: fruit.Get, OnChange: fruit.Set,
				Searchable: true, SearchPlaceholder: "Find", Empty: "Nothing", OnClear: func() { fruit.Set("") }}
		})
		app.Press("id:fruit")
		app.Type("role:textbox", "pl")
		if app.Exists("role:option Pear") || !app.Exists("role:option Plum") {
			t.Fatal("the search did not filter the rows")
		}
		app.Type("role:textbox", "zz")
		if !app.Exists("text:Nothing") {
			t.Fatal("no Empty while none matches")
		}
		app.Key("Escape")
		app.Settle()
		app.Advance(time.Second)
		app.Press("label:Clear")
		if fruit.Get() != "" {
			t.Fatalf("value = %q after clearing", fruit.Get())
		}
	})
}

// OptionsFunc updates the list in place, keeping the field's focus, and the
// field follows its chosen option's label or the placeholder when it leaves.
func TestSelectOptionsFuncUpdatesInPlace(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var options *core.Signal[[]Option[string]]
		var value *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			options = core.NewSignalFunc(cx, fruitOptions(), nil)
			value = core.NewSignal(cx, "pear")
			return Select[string]{TestID: "fruit", Label: "Fruit", Placeholder: "Pick", OptionsFunc: options.Get, Value: value.Get, OnChange: value.Set}
		})
		if e.Idiom == core.IdiomDesktop {
			app.Focus("id:fruit")
			if !app.Find("role:combobox").Focused {
				t.Fatal("the select did not take focus")
			}
			options.Set([]Option[string]{{Value: "apple", Label: "Apple"}, {Value: "pear", Label: "Pear (new)"}, {Value: "orange", Label: "Orange"}})
			app.Settle()
			if !app.Find("role:combobox").Focused {
				t.Fatal("updating options moved focus from the select")
			}
			app.Press("id:fruit")
		} else {
			app.Press("id:fruit")
			if !app.Exists("role:option Pear") {
				t.Fatal("the initial options did not open")
			}
			options.Set([]Option[string]{{Value: "apple", Label: "Apple"}, {Value: "pear", Label: "Pear (new)"}, {Value: "orange", Label: "Orange"}})
			app.Settle()
		}
		if !app.Exists("role:option Orange") || app.Exists("role:option Plum") || !app.Exists("role:option Pear (new)") {
			t.Fatal("the options function did not update the open list")
		}
		app.Press("role:option Pear (new)")
		if value.Get() != "pear" {
			t.Fatalf("selected value = %q, want pear", value.Get())
		}
		app.Settle()
		app.Advance(time.Second)
		if !app.Exists("text:Pear (new)") {
			t.Fatal("the field did not show the chosen option's new label")
		}
		// A value no longer offered shows the placeholder and stays the app's.
		options.Set([]Option[string]{{Value: "apple", Label: "Apple"}})
		app.Settle()
		if !app.Exists("text:Pick") || app.Exists("text:Pear (new)") {
			t.Fatal("the field did not fall back to the placeholder when its value left the options")
		}
		if value.Get() != "pear" {
			t.Fatalf("value = %q after its option left, want it unchanged", value.Get())
		}
	})
}

// A combobox of several values toggles them, selecting their rows, and
// stays open.
func TestComboboxToggles(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var got []string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			value := core.NewSignalFunc(cx, []string{"apple"}, func(a, b []string) bool { return len(a) == len(b) })
			return Combobox[string]{Options: fruitOptions(), Multiple: true, Label: "Fruit", Value: value.Get,
				OnChange: func(v []string) { got = v; value.Set(v) }}
		})
		app.Press("role:button")
		app.Press("role:option Plum")
		if len(got) != 2 || got[1] != "plum" || !app.Exists("role:option Plum") {
			t.Fatalf("got %v, open %v", got, app.Exists("role:option Plum"))
		}
		if !app.Find("role:option Plum").Props.Selected {
			t.Fatal("a chosen option's row is not selected")
		}
	})
}

// An option's TestID names its row in a select, popup or sheet, and in a combobox; a select's options without one keep the field's TestID and their index.
func TestOptionTestIDNamesRows(t *testing.T) {
	for _, a := range []Adapt{{}, {Compact: CompactOn}} {
		each(t, func(t *testing.T, e core.Environment) {
			var mode *core.Signal[string]
			app, _ := start(t, e, func(cx *core.Scope) core.Node {
				mode = core.NewSignal(cx, "all")
				SetAdapt(cx, a)
				return Select[string]{TestID: "mode", Label: "Mode", Value: mode.Get, OnChange: mode.Set,
					Options: []Option[string]{{Value: "all", Label: "All"}, {Value: "staged", Label: "Staged", TestID: "mode-staged"}}}
			})
			app.Press("id:mode")
			if !app.Exists("id:mode-0") || app.Exists("id:mode-1") {
				t.Fatal("rows are not named by their option's TestID or, without one, by index")
			}
			app.Press("id:mode-staged")
			if mode.Get() != "staged" {
				t.Fatalf("pressing the option's TestID chose %q, want staged", mode.Get())
			}
		})
	}
	each(t, func(t *testing.T, e core.Environment) {
		var got []string
		app, _ := start(t, e, func(*core.Scope) core.Node {
			options := fruitOptions()
			options[2].TestID = "fruit-plum"
			return Combobox[string]{Options: options, Label: "Fruit", OnChange: func(v []string) { got = v }}
		})
		app.Press("role:button")
		app.Press("id:fruit-plum")
		if len(got) != 1 || got[0] != "plum" {
			t.Fatalf("pressing the option's TestID chose %v, want [plum]", got)
		}
	})
}

func TestCommandRuns(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		ran := ""
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return Command{Label: "Commands", Placeholder: "Find", EmptyText: "Nothing", Style: core.Style{Height: core.Pt(200)},
				Items: func() []base.CommandItem {
					return []base.CommandItem{{ID: "a", Label: "Alpha", Shortcut: "mod+a"}, {ID: "b", Label: "Beta", Keywords: []string{"second"}}}
				}, OnSelect: func(id string) { ran = id }}
		})
		app.Type("role:textbox", "second")
		app.Press("role:option Beta")
		if ran != "b" {
			t.Fatalf("ran %q", ran)
		}
		app.Type("role:textbox", "zz")
		if !app.Exists("text:Nothing") {
			t.Fatal("no Empty while none matches")
		}
	})
}

func TestCommandShowsWhatAnItemSays(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return Command{Style: core.Style{Height: core.Pt(200)}, Items: func() []base.CommandItem {
				return []base.CommandItem{{ID: "a", Label: "Alpha", Description: "First letter", Icon: lucide.Settings(), Trailing: Badge{Text: "App"}, Group: "Letters"}}
			}}
		})
		for _, want := range []string{"role:option Alpha", "text:First letter", "text:App", "text:Letters"} {
			app.Find(want)
		}
		if !app.Exists("label:Search commands") {
			t.Fatal("no words of its own")
		}
		app.Type("role:textbox", "zz")
		if !app.Exists("text:No matching commands") {
			t.Fatal("no words of its own for no matches")
		}
	})
}

func TestCommandDialogTakesTheAppsSlots(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		ran := ""
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			return CommandDialog{Open: func() bool { return true }, Command: Command{OnSelect: func(id string) { ran = id },
				Items: func() []base.CommandItem {
					return []base.CommandItem{{ID: "a", Label: "Alpha", Group: "Letters"}, {ID: "b", Label: "Beta", Group: "Letters"}}
				},
				Header:       core.Text{Content: "Top"},
				Footer:       core.Text{Content: "2 results"},
				SearchSuffix: core.View{TestID: "suffix", Style: core.Style{Width: core.Pt(20), Height: core.Pt(20)}},
				Empty:        core.Text{Content: "Try another word"},
				RenderGroup:  func(g base.CommandGroup) core.Node { return core.Text{Content: g.Heading + " (2)"} },
				RenderItem: func(e base.CommandEntry) core.Node {
					return core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, Children: []core.Node{CommandRow(cx, e), core.Text{Content: "match " + e.ID}}}
				}}}
		})
		app.Settle()
		for _, want := range []string{"text:Top", "text:2 results", "text:Letters (2)", "text:Alpha", "text:match a", "text:match b"} {
			app.Find(want)
		}
		if app.Find("id:suffix").Frame.Origin.X <= app.Find("role:textbox").Frame.Origin.X {
			t.Fatal("SearchSuffix is not after the field")
		}
		app.Key("down")
		app.Key("enter")
		if ran != "b" {
			t.Fatalf("Return ran %q", ran)
		}
		app.Press("role:option Alpha")
		if ran != "a" {
			t.Fatalf("the pointer ran %q", ran)
		}
		app.Type("role:textbox", "zz")
		if !app.Exists("text:Try another word") || app.Exists("text:No matching commands") {
			t.Fatal("Empty does not take the message's place")
		}
	})
}

func TestCommandDialogCancelsAfterClearing(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var open *core.Signal[bool]
		ran := ""
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, false)
			return CommandDialog{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, Command: Command{OnSelect: func(id string) { ran = id; open.Set(false) },
				Items: func() []base.CommandItem {
					return []base.CommandItem{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}}
				}}}
		})
		open.Set(true)
		app.Settle()
		if !app.Find("role:textbox").Focused {
			t.Fatal("the search field has no keyboard")
		}
		app.Type("role:textbox", "be")
		app.Key("escape")
		if app.Find("role:textbox").Text != "" || !open.GetUntracked() {
			t.Fatal("Escape did not clear the query first")
		}
		app.Key("escape")
		if open.GetUntracked() {
			t.Fatal("Escape with no query did not close")
		}
		open.Set(true)
		app.Settle()
		app.Type("role:textbox", "be")
		app.Key("enter")
		if ran != "b" || open.GetUntracked() {
			t.Fatalf("ran %q, open %v", ran, open.GetUntracked())
		}
	})
}

func TestCommandDialogFitsTheFieldUntilASearch(t *testing.T) {
	var open *core.Signal[bool]
	app, _ := start(t, envs()[0].Environment, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		return CommandDialog{Open: open.Get, TestID: "palette", Command: Command{ExpandOnSearch: true, Items: func() []base.CommandItem {
			return []base.CommandItem{{ID: "a", Label: "Alpha"}}
		}}}
	})
	app.Settle()
	field := app.Find("id:palette").Frame.Size.Height
	app.Type("role:textbox", "a")
	if tall := app.Find("id:palette").Frame.Size.Height; field > 100 || tall < 400 {
		t.Fatalf("%v before a search, %v after", field, tall)
	}
}

// TestCommandDialogStyleFuncFollowsTheAppearance turns the screen dark and changes the width while a palette is open, in the desktop and the touch form.
func TestCommandDialogStyleFuncFollowsTheAppearance(t *testing.T) {
	light, dark := core.RGB(0xf0f0f0), core.RGB(0x101010)
	for name, compact := range map[string]CompactMode{"desktop": CompactOff, "touch": CompactOn} {
		t.Run(name, func(t *testing.T) {
			each(t, func(t *testing.T, e core.Environment) {
				var scope *core.Scope
				var width *core.Signal[core.Points]
				ran := ""
				app, _ := start(t, e, func(cx *core.Scope) core.Node {
					scope = cx
					cx.SetAppearance(core.AppearanceLight)
					SetAdapt(cx, Adapt{Compact: compact})
					width = core.NewSignal(cx, core.Points(0))
					return CommandDialog{Open: func() bool { return true }, TestID: "palette", Style: core.Style{BorderWidth: 3, Background: core.RGB(0xff0000)}, StyleFunc: func() core.Style {
						s := core.Style{Background: light}
						if cx.Dark() {
							s.Background = dark
						}
						if w := width.Get(); w > 0 {
							s.Width = core.Pt(w)
						}
						return s
					}, Command: Command{OnSelect: func(id string) { ran = id }, Items: func() []base.CommandItem {
						return []base.CommandItem{{ID: "a", Label: "Alpha"}, {ID: "g", Label: "Gamma"}}
					}}}
				})
				app.Settle()
				app.Type("role:textbox", "a")
				app.Key("down")
				before := app.Find("palette")
				if before.Style.Background != light || before.Style.BorderWidth != 3 {
					t.Fatalf("the surface has background %v and border %v", before.Style.Background, before.Style.BorderWidth)
				}
				// The default width of the desktop form gives way to one of StyleFunc.
				if compact == CompactOff && e.Idiom == core.IdiomDesktop && before.Frame.Size.Width != 640 {
					t.Errorf("the palette is %v wide, want 640", before.Frame.Size.Width)
				}

				app.Post(func() {
					scope.SetAppearance(core.AppearanceDark)
					width.Set(300)
				})
				app.Settle()
				after := app.Find("palette")
				if after.Style.Background != dark || after.Style.BorderWidth != 3 {
					t.Errorf("in the dark the surface has background %v and border %v", after.Style.Background, after.Style.BorderWidth)
				}
				if got := after.Frame.Size.Width; got != 300 {
					t.Errorf("the palette is %v wide, want 300", got)
				}
				if field := app.Find("role:textbox"); field.Text != "a" || !field.Focused {
					t.Errorf("the field has %q, focused %v", field.Text, field.Focused)
				}
				app.Key("enter")
				app.Settle()
				if ran != "g" {
					t.Errorf("Return ran %q, not the highlighted item", ran)
				}
			})
		})
	}
}

func TestCommandDialogTextFuncsUpdateWhileOpen(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var open, filesOnly, loading, blank *core.Signal[bool]
		var wantPlaceholder, wantSearchLabel, wantEmpty, wantLoading string
		highlighted := ""
		ran := ""
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			filesOnly = core.NewSignal(cx, false)
			loading = core.NewSignal(cx, false)
			blank = core.NewSignal(cx, false)
			wantPlaceholder = locales.CommandSearchPlaceholder(cx)
			wantSearchLabel = locales.CommandSearch(cx)
			wantEmpty = locales.CommandNoMatches(cx)
			wantLoading = locales.CommandLoading(cx)
			pick := func(commands, files string) func() string {
				return func() string {
					if blank.Get() {
						return ""
					}
					if filesOnly.Get() {
						return files
					}
					return commands
				}
			}
			return CommandDialog{
				Open:         open.Get,
				OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
				TestID:       "palette",
				Command: Command{
					Placeholder:     "Static placeholder",
					PlaceholderFunc: pick("Search commands…", "Search files…"),
					SearchLabel:     "Static search label",
					SearchLabelFunc: pick("Search commands", "Search files"),
					EmptyText:       "Static empty",
					EmptyTextFunc:   pick("No commands match", "No files match"),
					LoadingText:     "Static loading",
					LoadingTextFunc: pick("Searching commands…", "Searching files…"),
					Loading:         loading.Get,
					OnSelect:        func(id string) { ran = id },
					OnHighlightChange: func(id *string) {
						if id != nil {
							highlighted = *id
						} else {
							highlighted = ""
						}
					},
					Items: func() []base.CommandItem {
						return []base.CommandItem{{ID: "a", Label: "Alpha"}, {ID: "g", Label: "Gamma"}}
					},
				},
			}
		})
		app.Settle()
		app.Type("role:textbox", "a")
		app.Key("down")
		app.Select("role:textbox", 0, 1)
		before := app.Find("role:textbox")
		if !before.Focused || before.Text != "a" || before.Input.Placeholder != "Search commands…" || before.Props.Label != "Search commands" || highlighted != "g" {
			t.Fatalf("initial state: focus=%v text=%q placeholder=%q label=%q highlighted=%q", before.Focused, before.Text, before.Input.Placeholder, before.Props.Label, highlighted)
		}
		if got := app.Find("id:palette").Props.Label; got != "Search commands" {
			t.Fatalf("initial dialog label = %q, want Search commands", got)
		}

		// Switch mode while open: placeholder, search label and dialog label update in place without losing query, focus, selection or highlight.
		app.Post(func() { filesOnly.Set(true) })
		app.Settle()
		after := app.Find("role:textbox")
		if after.ID != before.ID || !after.Focused || after.Text != "a" || after.Selection.Start != 0 || after.Selection.End != 1 ||
			after.Input.Placeholder != "Search files…" || after.Props.Label != "Search files" {
			t.Fatalf("mode switch lost field state or words: id=%v/%v focus=%v text=%q sel=%+v placeholder=%q label=%q",
				after.ID, before.ID, after.Focused, after.Text, after.Selection, after.Input.Placeholder, after.Props.Label)
		}
		if got := app.Find("id:palette").Props.Label; got != "Search files" {
			t.Fatalf("updated dialog label = %q, want Search files", got)
		}
		if highlighted != "g" {
			t.Fatalf("highlight changed to %q, want g", highlighted)
		}
		app.Key("enter")
		if ran != "g" {
			t.Fatalf("enter ran %q after mode switch, want g", ran)
		}

		// Empty state updates in place as the signal changes.
		app.Type("role:textbox", "zzz")
		emptyBefore := app.Find("text:No files match")
		app.Post(func() { filesOnly.Set(false) })
		app.Settle()
		emptyAfter := app.Find("text:No commands match")
		if emptyAfter.ID != emptyBefore.ID {
			t.Fatal("EmptyTextFunc remounted the empty message")
		}
		if field := app.Find("role:textbox"); field.ID != before.ID || !field.Focused || field.Input.Placeholder != "Search commands…" || field.Props.Label != "Search commands" {
			t.Fatalf("field lost state on empty update: id=%v/%v focus=%v placeholder=%q label=%q", field.ID, before.ID, field.Focused, field.Input.Placeholder, field.Props.Label)
		}

		// Loading state updates in place as the signal changes.
		app.Post(func() { loading.Set(true) })
		app.Settle()
		loadBefore := app.Find("text:Searching commands…")
		app.Post(func() { filesOnly.Set(true) })
		app.Settle()
		loadAfter := app.Find("text:Searching files…")
		if loadAfter.ID != loadBefore.ID {
			t.Fatal("LoadingTextFunc remounted the loading message")
		}

		// Returning empty strings falls back to the localized defaults rather than the replaced static strings.
		app.Post(func() { blank.Set(true) })
		app.Settle()
		if field := app.Find("role:textbox"); field.ID != before.ID || field.Input.Placeholder != wantPlaceholder || field.Props.Label != wantSearchLabel {
			t.Fatalf("blank fallback field: placeholder=%q (want %q) label=%q (want %q)", field.Input.Placeholder, wantPlaceholder, field.Props.Label, wantSearchLabel)
		}
		if !app.Exists("text:" + wantLoading) {
			t.Fatalf("blank LoadingTextFunc did not fall back to %q", wantLoading)
		}
		app.Post(func() { loading.Set(false) })
		app.Settle()
		if !app.Exists("text:" + wantEmpty) {
			t.Fatalf("blank EmptyTextFunc did not fall back to %q", wantEmpty)
		}
	})
}

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCommandFilterRecyclesRowsWithoutWarning(t *testing.T) {
	headless(t)
	t.Run("description-and-trailing", func(t *testing.T) {
		var buf syncLogBuffer
		oldOut := log.Writer()
		log.SetOutput(&buf)
		defer log.SetOutput(oldOut)

		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			var items []base.CommandItem
			for i := range 50 {
				title := fmt.Sprintf("Demo %02d", i)
				items = append(items, base.CommandItem{
					ID:          title,
					Label:       title,
					Description: "Caption",
					Trailing:    core.Text{Content: "✓"},
				})
			}
			return Command{
				Items: func() []base.CommandItem { return items },
				Style: core.Style{Height: core.Pt(380)},
			}
		}, nsgotest.Size(800, 480))
		app.Advance(300 * time.Millisecond)
		app.Type("role:textbox", "4")
		app.Advance(400 * time.Millisecond)
		app.Type("role:textbox", "7")
		app.Advance(400 * time.Millisecond)
		app.WaitFor("text:Demo 47", time.Second)
		if !app.Exists("text:Caption") || !app.Exists("text:✓") {
			t.Fatal("recycled stock row lost description or trailing text")
		}
		if out := buf.String(); strings.Contains(out, "List.RowType") || strings.Contains(out, "while reusing") {
			t.Fatalf("Command filter triggered List reuse-churn warning:\n%s", out)
		}
	})

	t.Run("all-slots-and-groups", func(t *testing.T) {
		var buf syncLogBuffer
		oldOut := log.Writer()
		log.SetOutput(&buf)
		defer log.SetOutput(oldOut)

		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			colors := ColorsOf(cx)
			items := make([]base.CommandItem, 0, 60)
			for i := range 60 {
				title := fmt.Sprintf("Action %02d", i)
				item := base.CommandItem{
					ID:          title,
					Label:       title,
					Description: fmt.Sprintf("Detail %02d", i),
					Group:       fmt.Sprintf("Group %d", i%4),
					Shortcut:    "mod+k",
					Icon:        lucide.Settings(),
				}
				switch i % 4 {
				case 0:
					item.Leading = core.Text{Content: "★"}
					item.Trailing = Badge{Text: fmt.Sprintf("Tag %02d", i)}
				case 1:
					item.Leading = core.Icon{SVGFunc: lucide.Check, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: core.ColorTextMuted}}
					item.Trailing = core.Text{Content: fmt.Sprintf("#%02d", i)}
				case 2:
					item.Leading = core.View{TestID: fmt.Sprintf("dot-%02d", i), Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: colors.Accent()}}
					item.Trailing = core.Icon{SVGFunc: lucide.ArrowRight, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: core.ColorTextMuted}}
				default:
					// Keeps Icon visible (Leading == nil) with a text trailing label.
					item.Trailing = core.Text{Content: fmt.Sprintf("End %02d", i), Style: core.Style{FontSize: 11, Color: core.ColorTextMuted}}
				}
				items = append(items, item)
			}
			return Command{
				Items: func() []base.CommandItem { return items },
				Style: core.Style{Height: core.Pt(380)},
			}
		}, nsgotest.Size(800, 480))
		app.Settle()

		// Filter across multiple queries so cells recycle across every slot kind and group header.
		app.Type("role:textbox", "4")
		app.Settle()
		app.Type("role:textbox", "8")
		app.Settle()
		for _, want := range []string{"text:Action 48", "text:Detail 48", "text:Group 0", "text:★", "text:Tag 48"} {
			app.Find(want)
		}

		// Clear and filter to a different slot combination (case 2: leaf View leading + Icon trailing).
		app.Key("escape")
		app.Settle()
		app.Type("role:textbox", "5")
		app.Settle()
		app.Type("role:textbox", "4")
		app.Settle()
		for _, want := range []string{"text:Action 54", "text:Detail 54", "text:Group 2", "id:dot-54"} {
			app.Find(want)
		}

		// Clear and filter to case 3 (Icon without Leading + core.Label trailing).
		app.Key("escape")
		app.Settle()
		app.Type("role:textbox", "5")
		app.Settle()
		app.Type("role:textbox", "9")
		app.Settle()
		for _, want := range []string{"text:Action 59", "text:Detail 59", "text:Group 3", "text:End 59"} {
			app.Find(want)
		}

		if out := buf.String(); strings.Contains(out, "List.RowType") || strings.Contains(out, "while reusing") {
			t.Fatalf("Command filter with all slots and groups triggered List reuse-churn warning:\n%s", out)
		}
	})

	t.Run("custom-slot-fallback", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			items := make([]base.CommandItem, 0, 30)
			for i := range 30 {
				title := fmt.Sprintf("Item %02d", i)
				items = append(items, base.CommandItem{
					ID:          title,
					Label:       title,
					Description: "Caption",
					Trailing: core.View{
						Style:    core.Style{Direction: core.Row},
						Children: []core.Node{core.Text{Content: fmt.Sprintf("Custom %02d", i)}},
					},
				})
			}
			return Command{
				Items: func() []base.CommandItem { return items },
				Style: core.Style{Height: core.Pt(300)},
			}
		}, nsgotest.Size(800, 480))
		app.Settle()
		app.Type("role:textbox", "2")
		app.Settle()
		app.Type("role:textbox", "7")
		app.Settle()
		app.Find("text:Item 27")
		app.Find("text:Custom 27")
	})

	t.Run("class-and-classfunc-preserved", func(t *testing.T) {
		var buf syncLogBuffer
		oldOut := log.Writer()
		log.SetOutput(&buf)
		defer log.SetOutput(oldOut)

		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			items := make([]base.CommandItem, 0, 40)
			for i := range 40 {
				title := fmt.Sprintf("Styled %02d", i)
				items = append(items, base.CommandItem{
					ID:    title,
					Label: title,
					Leading: core.View{
						TestID:    fmt.Sprintf("swatch-%02d", i),
						Class:     "w-3",
						ClassFunc: func() string { return "h-2" },
					},
					Trailing: core.Text{
						TestID:    fmt.Sprintf("tag-%02d", i),
						Content:   fmt.Sprintf("T%02d", i),
						Class:     "font-bold",
						ClassFunc: func() string { return "text-lg" },
					},
				})
			}
			return Command{
				Items: func() []base.CommandItem { return items },
				Style: core.Style{Height: core.Pt(300)},
			}
		}, nsgotest.Size(800, 480))
		app.Settle()
		app.Type("role:textbox", "3")
		app.Settle()
		app.Type("role:textbox", "7")
		app.Settle()

		swatch := app.Find("id:swatch-37")
		if swatch.Frame.Size.Width != 12 || swatch.Frame.Size.Height != 8 {
			t.Fatalf("recycled View slot lost Class or ClassFunc: size=%v, want 12x8", swatch.Frame.Size)
		}
		tag := app.Find("id:tag-37")
		if tag.TextStyle.Font.Weight != core.FontWeightBold || tag.TextStyle.Font.Size != 18 {
			t.Fatalf("recycled Text slot lost Class or ClassFunc: weight=%v size=%v, want bold 18", tag.TextStyle.Font.Weight, tag.TextStyle.Font.Size)
		}
		if out := buf.String(); strings.Contains(out, "List.RowType") || strings.Contains(out, "while reusing") {
			t.Fatalf("Command filter with Class+ClassFunc triggered List reuse-churn warning:\n%s", out)
		}
	})

	t.Run("custom-row-recycles-without-warning", func(t *testing.T) {
		var buf syncLogBuffer
		oldOut := log.Writer()
		log.SetOutput(&buf)
		defer log.SetOutput(oldOut)

		built := 0
		renderItemCalls := 0
		selected := ""
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			items := make([]base.CommandItem, 0, 50)
			for i := range 50 {
				title := fmt.Sprintf("Task %02d", i)
				items = append(items, base.CommandItem{
					ID:          title,
					Label:       title,
					Description: fmt.Sprintf("Detail %02d", i),
					Group:       fmt.Sprintf("Sec %d", i%3),
				})
			}
			return CommandDialog{
				Open: func() bool { return true },
				Command: Command{
					Items:    func() []base.CommandItem { return items },
					OnSelect: func(id string) { selected = id },
					RenderItem: func(e base.CommandEntry) core.Node {
						renderItemCalls++
						return core.Text{Content: "fallback " + e.Label}
					},
					Row: func(cx *core.Scope, row base.CommandRow) core.Node {
						built++
						return core.View{
							Style: core.Style{Direction: core.Row, Gap: 8, FlexGrow: 1},
							Children: []core.Node{
								core.Text{ContentFunc: func() string { return row.Entry().Label }},
								core.Text{ContentFunc: func() string { return row.Entry().Description }},
							},
						}
					},
				},
			}
		}, nsgotest.Size(800, 480))
		app.Settle()

		initial := built
		if initial == 0 {
			t.Fatal("ui.Command.Row builder was never called")
		}
		if renderItemCalls != 0 {
			t.Fatalf("RenderItem was called %d times when Row was set", renderItemCalls)
		}

		app.Type("role:textbox", "4")
		app.Settle()
		app.Type("role:textbox", "7")
		app.Settle()
		app.Find("text:Task 47")
		app.Find("text:Detail 47")
		app.Find("text:Sec 2")

		app.Key("enter")
		app.Settle()
		if selected != "Task 47" {
			t.Fatalf("Return ran %q, want Task 47", selected)
		}
		if built > initial {
			t.Fatalf("filtering built %d custom rows (initial %d), expected recycled cells", built, initial)
		}
		if out := buf.String(); strings.Contains(out, "List.RowType") || strings.Contains(out, "while reusing") {
			t.Fatalf("Command with custom Row triggered List reuse-churn warning:\n%s", out)
		}
	})
}

// october is the selector of a day of October 2026 by its label.
func october(cx *core.Scope) func(int) string {
	return func(d int) string {
		return "label:" + locales.CalendarDay(cx, base.NewDate(2026, 10, d, base.TimeOfDay{}))
	}
}

func TestCalendarPicksADay(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var got base.DateValue
		var day func(int) string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			day = october(cx)
			return Calendar{DefaultValue: base.DateValue{Start: base.NewDate(2026, 10, 9, base.TimeOfDay{})}, OnChange: func(v base.DateValue) { got = v }}
		})
		if !app.Exists(day(9)) || !app.Exists("text:October") && !app.Exists("text:Oct") {
			t.Fatal("no October")
		}
		app.Press(day(15))
		if d := base.ISODate(got.Start); d != "2026-10-15" {
			t.Fatalf("picked %q", d)
		}
	})
}

// February 2026 takes four weeks, May six, and the months and years replace
// them all: nothing moves.
func TestCalendarKeepsItsSize(t *testing.T) {
	headless(t)
	february := base.DateValue{Start: base.NewDate(2026, 2, 9, base.TimeOfDay{})}
	each(t, func(t *testing.T, e core.Environment) {
		var next, may, march14 string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			next = "label:" + locales.CalendarNext(cx)
			may = "label:" + locales.CalendarMonthName(cx, base.NewDate(2026, 5, 1, base.TimeOfDay{}))
			march14 = "label:" + locales.CalendarDay(cx, base.NewDate(2026, 3, 14, base.TimeOfDay{}))
			return Calendar{DefaultValue: february, TestID: "calendar"}
		})
		was := app.Find("id:calendar").Frame
		if was.Size.Width != 224 || was.Size.Height != 232 {
			t.Fatalf("a calendar is %v", was.Size)
		}
		if !app.Exists(march14) {
			t.Fatal("February does not show six weeks")
		}
		// Each toggle opens its view, and the first of its label closes it.
		for _, p := range []string{next, next, next, may, may + " >> nth=0", "label:2026", "label:2026 >> nth=0"} {
			app.Press(p)
			if now := app.Find("id:calendar").Frame; now != was {
				t.Fatalf("%v became %v after %s", was, now, p)
			}
		}
	})
}

// A popup has no frame to find: its next button stays under the pointer.
func TestDatePickerKeepsItsSize(t *testing.T) {
	headless(t)
	each(t, func(t *testing.T, e core.Environment) {
		var next, may string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			next = "label:" + locales.CalendarNext(cx)
			may = "label:" + locales.CalendarMonthName(cx, base.NewDate(2026, 5, 1, base.TimeOfDay{}))
			return DatePicker{DefaultValue: base.DateValue{Start: base.NewDate(2026, 2, 9, base.TimeOfDay{})}, TestID: "picker", Label: "Date"}
		})
		app.Press("id:picker")
		was := app.Find(next).Frame
		for _, p := range []string{next, next, next, may} {
			app.Press(p)
			if now := app.Find(next).Frame; now != was {
				t.Fatalf("%v became %v after %s", was, now, p)
			}
		}
	})
}

func TestDatePickerShowsWhatItPicked(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var day func(int) string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			day = october(cx)
			return DatePicker{DefaultValue: base.DateValue{Start: base.NewDate(2026, 10, 9, base.TimeOfDay{})}, Placeholder: "Pick", TestID: "date", Label: "Date"}
		})
		if !app.Exists("text:2026-10-09") {
			t.Fatal("the field does not show its date")
		}
		app.Press("id:date")
		app.Press(day(15))
		if !app.Exists("text:2026-10-15") {
			t.Fatal("the field does not show the date picked")
		}
	})
}

func TestTimeFieldEdits(t *testing.T) {
	var got base.TimeOfDay
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return TimeField{Label: "Time", DefaultValue: base.TimeOfDay{Hour: 9, Minute: 30}, OnChange: func(v base.TimeOfDay) { got = v }}
		})
		app.Type("label:Time", "2")
		if got.Hour != 2 {
			t.Fatalf("got %+v", got)
		}
	})
}

// TestColorPickerFields edits the color in every notation, keeping the
// alpha through six digits and taking it from eight.
func TestColorPickerFields(t *testing.T) {
	var value core.Color
	ended := 0
	app, _ := start(t, envs()[0].Environment, func(*core.Scope) core.Node {
		return ColorPicker{DefaultValue: 0xff000080, OnChange: func(c core.Color, _ string) { value = c }, OnChangeEnd: func(core.Color, string) { ended++ }}
	})
	retype := func(label, text string) {
		t.Helper()
		app.Clear("label:" + label)
		app.Type("label:"+label, text)
	}
	if got := app.Find("label:Hex color").Text; got != "FF0000" {
		t.Fatalf("hex reads %q", got)
	}
	if got := app.Find("label:Red").Text; got != "255" {
		t.Fatalf("red reads %q", got)
	}
	retype("Hex color", "112233")
	if value != core.SetColor(0x11223380) {
		t.Fatalf("six digits gave %x, as they were typed with the alpha kept", value)
	}
	retype("Hex color", "44556640")
	if value != core.SetColor(0x44556640) {
		t.Fatalf("eight digits gave %x", value)
	}
	app.Focus("label:Green")
	before := ended
	retype("Green", "200")
	if value != core.SetColor(0x44c86640) {
		t.Fatalf("green gave %x as it was typed", value)
	}
	if ended != before {
		t.Fatal("typing ended the change")
	}
	app.Focus("label:Opacity percent")
	if got := app.Find("label:Hex color").Text; got != "44C866" {
		t.Fatalf("hex follows as %q", got)
	}
	if ended != before+1 {
		t.Fatalf("leaving a field ended the change %d times", ended-before)
	}
	retype("Opacity percent", "100%")
	if value != core.SetColor(0x44c866ff) {
		t.Fatalf("opacity gave %x", value)
	}
	app.Press("label:Color format")
	app.Press("text:HSBA")
	app.Settle()
	if app.Exists("label:Red") {
		t.Fatal("the format did not change the fields")
	}
	if got := app.Find("label:Hue degrees").Text; got != "135.5" {
		t.Fatalf("hue reads %q", got)
	}
	if got := app.Find("label:Saturation percent").Text; !strings.HasSuffix(got, "%") {
		t.Fatalf("saturation reads %q", got)
	}
	retype("Brightness percent", "0")
	app.Focus("label:Saturation percent")
	retype("Brightness percent", "78.4%")
	app.Focus("label:Saturation percent")
	if got := app.Find("label:Hue degrees").Text; got != "135.5" {
		t.Fatalf("black lost the hue: %q", got)
	}
	app.Press("label:Color format")
	app.Press("text:HSLA")
	app.Settle()
	app.Find("label:Lightness percent")
}

// TestColorPickerScrubs moves a channel by its letter, a change ending as
// the drag does.
func TestColorPickerScrubs(t *testing.T) {
	var value core.Color
	ended := 0
	app, _ := start(t, envs()[0].Environment, func(*core.Scope) core.Node {
		return ColorPicker{DefaultValue: 0x640000ff, OnChange: func(c core.Color, _ string) { value = c }, OnChangeEnd: func(core.Color, string) { ended++ }}
	})
	app.Pan(`text:"R"`, core.Point{X: 4}, core.Point{X: 10})
	if value != core.SetColor(0x6e0000ff) {
		t.Fatalf("a scrub of ten points gave %x", value)
	}
	if ended != 1 {
		t.Fatalf("a scrub ended the change %d times", ended)
	}
}

// TestColorPickerCopies writes the color in the menu's formats, and leaves
// alpha out with NoAlpha.
func TestColorPickerCopies(t *testing.T) {
	app, _ := start(t, envs()[0].Environment, func(*core.Scope) core.Node {
		return ColorPicker{DefaultValue: 0xff000080}
	})
	for item, want := range map[string]string{"RGBA": "rgb(255 0 0 / 0.5)", "HSBA": "hsb(0 100% 100% / 0.5)", "HSLA": "hsl(0 100% 50% / 0.5)", "HEX": "#ff000080"} {
		app.Press("label:Copy color")
		app.Press("role:menu >> text:" + item)
		app.Settle()
		if got := app.Clipboard; got != want {
			t.Fatalf("%s copied %q, want %q", item, got, want)
		}
	}
	plain, _ := start(t, envs()[0].Environment, func(*core.Scope) core.Node {
		return ColorPicker{DefaultValue: 0xff0000ff, NoAlpha: true}
	})
	if plain.Exists("label:Opacity percent") || plain.Exists("label:Opacity") || plain.Find("label:Color format") == nil {
		t.Fatal("NoAlpha kept the opacity")
	}
	plain.Find("text:RGB")
}

// TestColorPickerEyeDropper shows the eyedropper where there is a sampler,
// and takes its color.
func TestColorPickerEyeDropper(t *testing.T) {
	app, _ := start(t, envs()[0].Environment, func(*core.Scope) core.Node { return ColorPicker{DefaultValue: 0xff0000ff} })
	if app.Exists("label:Pick a color from the screen") {
		t.Fatal("an eyedropper shows with no sampler")
	}
	env := desktopEnv
	env.ScreenColor = true
	var value core.Color
	sampled, _ := start(t, env, func(*core.Scope) core.Node {
		return ColorPicker{DefaultValue: 0xff0000ff, OnChangeEnd: func(c core.Color, _ string) { value = c }}
	})
	sampled.PickScreenColor = func() (driver.Color, bool) { return core.SetColor(0x00ff00ff), true }
	sampled.Press("label:Pick a color from the screen")
	if value != core.SetColor(0x00ff00ff) {
		t.Fatalf("the eyedropper gave %x", value)
	}
}

func TestColorPickerHexFieldFocusWinsOverHover(t *testing.T) {
	app, _ := start(t, desktopEnv, func(*core.Scope) core.Node {
		return ColorPicker{DefaultValue: 0xff0000ff}
	})
	app.Hover("label:Hex color")
	bar := app.Find("label:Hex color").Parent
	hovered := bar.Style.BorderColor
	app.Focus("label:Hex color")
	focusedHovered := app.Find("label:Hex color").Parent.Style.BorderColor
	app.HoverOut()
	focused := app.Find("label:Hex color").Parent.Style.BorderColor
	if hovered == focused {
		t.Fatalf("hover border %x equals focus border %x, test cannot tell them apart", hovered, focused)
	}
	if focusedHovered != focused {
		t.Fatalf("focused hovered border = %x, want focus border %x", focusedHovered, focused)
	}
}

// On a desktop a select opens below its field, and with an option chosen
// lays that row over the field.
func TestSelectLaysItsChoiceOverTheField(t *testing.T) {
	desktop := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US"}
	var fruit *core.Signal[string]
	app, _ := start(t, envs()[0].Environment, func(cx *core.Scope) core.Node {
		fruit = core.NewSignal(cx, "")
		return core.View{Style: core.Style{Padding: core.Edges{Top: 200}}, Children: []core.Node{
			Select[string]{TestID: "fruit", Label: "Fruit", Options: fruitOptions(), Value: fruit.Get, OnChange: fruit.Set},
		}}
	}, nsgotest.Environment(desktop))
	popupTop := func() driver.Points { return app.Find("role:listbox").Parent.Frame.Origin.Y }
	app.Press("id:fruit")
	below := popupTop()
	app.Key("Escape")
	app.Settle()
	fruit.Set("plum")
	app.Press("id:fruit")
	app.Settle()
	over := popupTop()
	if over >= below {
		t.Fatalf("the popup starts at %v with a choice and %v without", over, below)
	}
}

// TestPickerStyle gives a Select's and a DatePicker's field the height and
// type their Style sets, as an Input's, so a small one lines up with a
// SizeSmall Button, and leaves the field a default Button's height in the
// body's type without.
func TestPickerStyle(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		small := core.Style{Width: core.Pt(160), Height: core.Pt(SizeSmall.Height()), FontSize: 12}
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{AlignItems: core.AlignStart, Gap: 8}, Children: []core.Node{
				Select[string]{TestID: "small", Label: "Fruit", Placeholder: "Small fruit", Options: fruitOptions(), Style: small},
				DatePicker{TestID: "date", Label: "Date", Placeholder: "Small date", Style: small},
				Select[string]{TestID: "plain", Label: "Fruit", Placeholder: "Plain fruit", Options: fruitOptions()},
			}}
		})
		for id, text := range map[string]string{"small": "Small fruit", "date": "Small date"} {
			if f := app.Find(id).Frame.Size; f.Height != SizeSmall.Height() || f.Width != 160 {
				t.Errorf("%s's field = %v, want 160 × %v", id, f, SizeSmall.Height())
			}
			if got := app.Find("text:" + text).TextStyle.Font.Size; got != 12 {
				t.Errorf("%s's text is %v pt, want 12", id, got)
			}
		}
		if h := app.Find("plain").Frame.Size.Height; h != fieldWant(e) {
			t.Errorf("a field of no style is %v tall, want %v", h, fieldWant(e))
		}
		if got := app.Find("text:Plain fruit").TextStyle.Font.Size; got != TypeBody.FontSize {
			t.Errorf("a field of no style sets its text at %v, want the body's %v", got, TypeBody.FontSize)
		}
	})
}

// TestDatePickerPopupFitsCalendar opens date pickers narrower and wider than a calendar: the popup starts at the field and leaves the same margin on both sides of what it holds, and a small window's sheet still spans it.
func TestDatePickerPopupFitsCalendar(t *testing.T) {
	headless(t)
	each(t, func(t *testing.T, e core.Environment) {
		for _, c := range []struct {
			name    string
			width   core.Points
			presets []base.DatePreset
		}{
			{"narrow", 160, nil},
			{"wide", 340, nil},
			{"wide with presets", 700, []base.DatePreset{{Label: "Mid June", Value: base.DateValue{Start: base.NewDate(2026, 6, 15, base.TimeOfDay{})}}}},
		} {
			t.Run(c.name, func(t *testing.T) {
				var next string
				app, _ := start(t, e, func(cx *core.Scope) core.Node {
					next = "label:" + locales.CalendarNext(cx)
					return DatePicker{TestID: "date", Label: "Date", Presets: c.presets, Style: core.Style{Width: core.Pt(c.width)}}
				})
				app.Press("id:date")
				button := app.Find(next)
				header := button.Parent.Bounds()
				panel := button.Parent
				for panel.Parent != nil && panel.Style.BorderWidth == 0 && panel.Frame.Size.Width != 390 {
					panel = panel.Parent
				}
				got := panel.Bounds()
				if e.Idiom != core.IdiomDesktop {
					if got.Size.Width != 390 {
						t.Fatalf("sheet = %v, want the window's width", got)
					}
					return
				}
				if field := app.Find("id:date").Bounds(); got.Origin.X != field.Origin.X {
					t.Errorf("popup at %v, want at the field's start %v", got.Origin.X, field.Origin.X)
				}
				first := header.Origin.X
				if c.presets != nil {
					first = app.Find("text:Mid June").Parent.Parent.Bounds().Origin.X
				}
				if left, right := first-got.Origin.X, got.Origin.X+got.Size.Width-header.Origin.X-header.Size.Width; left != right || header.Size.Width != calendarWidth {
					t.Errorf("popup %v leaves %v before its content and %v after the %v wide calendar", got, left, right, header.Size.Width)
				}
			})
		}
	})
}
