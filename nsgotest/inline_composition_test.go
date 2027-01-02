package nsgotest_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// composedField is an app with one field whose value follows what it hears, and the log of what it heard.
type composedField struct {
	*nsgotest.App
	ref   core.Ref
	value *core.Signal[string]
	log   []string
}

func startComposedField(t *testing.T, input core.Input, opts ...nsgotest.Option) *composedField {
	t.Helper()
	f := &composedField{}
	f.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		f.value = core.NewSignal(cx, "")
		input.TestID, input.Ref, input.Value = "field", &f.ref, f.value.Get
		input.OnChange = func(s string) {
			f.log = append(f.log, "change "+s)
			f.value.Set(s)
		}
		input.OnCompositionChange = func(c core.Composition) {
			if c.Composing {
				f.log = append(f.log, "compose "+c.Text)
			} else {
				f.log = append(f.log, "end")
			}
		}
		return input
	}, opts...)
	f.Press("field")
	return f
}

// start types text, puts the selection from start to end and forgets what was heard.
func (f *composedField) start(text string, start, end int) {
	f.Type("field", text)
	f.Select("field", start, end)
	f.log = nil
}

func (f *composedField) set(value string) {
	f.Post(func() { f.value.Set(value) })
	f.Settle()
}

func (f *composedField) check(t *testing.T, step, text string, caret int, heard ...string) {
	t.Helper()
	v := f.Find("field")
	if v.Text != text || v.Selection != (core.TextRange{Start: caret, End: caret}) {
		t.Errorf("%s: the field holds %q with the selection %+v, want %q with the caret at %d", step, v.Text, v.Selection, text, caret)
	}
	if !slices.Equal(f.log, heard) {
		t.Errorf("%s: the app heard %q, want %q", step, f.log, heard)
	}
	f.log = nil
}

// TestInlineCompositionReachesTheValue checks that a component combining its value with the composition sees the composed letters twice with InlineComposition, as on Android, and once by default (#7225).
func TestInlineCompositionReachesTheValue(t *testing.T) {
	for _, c := range []struct {
		name  string
		opts  []nsgotest.Option
		value string
		query string
	}{
		{"default", nil, "", "mhy"},
		{"inline", []nsgotest.Option{nsgotest.InlineComposition()}, "mhy", "mhymhy"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var value *core.Signal[string]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				value = core.NewSignal(cx, "")
				composed := core.NewSignal(cx, "")
				return core.VStack(core.Style{},
					core.Input{TestID: "field", Value: value.Get, OnChange: value.Set,
						OnCompositionChange: func(c core.Composition) { composed.Set(c.Text) }},
					core.Text{TestID: "query", ContentFunc: func() string { return value.Get() + composed.Get() }})
			}, c.opts...)
			app.Press("field")
			app.Compose("field", "mhy")
			if got := app.Find("field").Text; got != c.value {
				t.Errorf("the field holds %q, want %q", got, c.value)
			}
			if got := app.Find("query").Text; got != c.query {
				t.Errorf("the query is %q, want %q", got, c.query)
			}
			app.Commit("field", "梅花")
			if got := app.Find("query").Text; got != "梅花" {
				t.Errorf("after the commit the query is %q, want %q", got, "梅花")
			}
		})
	}
}

func TestInlineComposition(t *testing.T) {
	for _, c := range []struct {
		name  string
		input core.Input
		run   func(t *testing.T, f *composedField)
	}{
		{"at the caret, replaced, committed unchanged", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("ab😀cd", 4, 4)
			f.Compose("field", "n")
			f.check(t, "compose", "ab😀ncd", 5, "compose n", "change ab😀ncd")
			f.Compose("field", "nihao")
			f.check(t, "replace", "ab😀nihaocd", 9, "compose nihao", "change ab😀nihaocd")
			f.Compose("field", "ni")
			f.check(t, "shorten", "ab😀nicd", 6, "compose ni", "change ab😀nicd")
			f.Commit("field", "ni")
			f.check(t, "commit", "ab😀nicd", 6, "end")
			f.Type("field", "!")
			f.check(t, "type on", "ab😀ni!cd", 7, "change ab😀ni!cd")
		}},
		{"over the selection, committed as other text", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("abcd", 1, 3)
			f.Compose("field", "ni")
			f.check(t, "compose", "anid", 3, "compose ni", "change anid")
			f.Commit("field", "你好")
			f.check(t, "commit", "a你好d", 3, "change a你好d", "end")
		}},
		{"committed by typing", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("ab", 1, 1)
			f.Compose("field", "ni")
			f.log = nil
			f.Type("field", "你好")
			f.Compose("field", "")
			f.check(t, "commit", "a你好b", 3, "change a你b", "change a你好b", "end")
		}},
		{"cancelled", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("abcd", 2, 2)
			f.Compose("field", "ni")
			f.log = nil
			f.Compose("field", "")
			f.check(t, "cancel", "abcd", 2, "change abcd", "end")
		}},
		{"cancelled with Escape", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("abcd", 2, 2)
			f.Compose("field", "ni")
			f.log = nil
			f.Key("escape")
			f.check(t, "cancel", "abcd", 2, "change abcd", "end")
		}},
		{"cancelled after the app set a value", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("abcd", 2, 2)
			f.Compose("field", "ni")
			f.set("one")
			f.set("two")
			f.check(t, "set", "abnicd", 4, "compose ni", "change abnicd")
			f.Compose("field", "")
			f.check(t, "cancel", "two", 2, "end")
		}},
		{"committed unchanged after the app set a value", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("ab", 2, 2)
			f.Compose("field", "ni")
			f.set("")
			f.log = nil
			f.Commit("field", "ni")
			f.check(t, "commit", "", 0, "end")
		}},
		{"committed as other text after the app set a value", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("ab", 2, 2)
			f.Compose("field", "ni")
			f.set("")
			f.log = nil
			f.Commit("field", "你")
			f.check(t, "commit", "你", 1, "change 你", "end")
		}},
		{"ended by the app", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("ab", 1, 1)
			f.Compose("field", "ni")
			f.log = nil
			f.Post(f.ref.CommitComposition)
			f.Settle()
			f.check(t, "commit", "anib", 3, "end")
		}},
		{"ended as the focus leaves", core.Input{}, func(t *testing.T, f *composedField) {
			f.start("ab", 1, 1)
			f.Compose("field", "ni")
			f.log = nil
			f.Post(f.ref.Blur)
			f.Settle()
			f.check(t, "blur", "anib", 3, "end")
		}},
		{"within MaxLength", core.Input{MaxLength: 4}, func(t *testing.T, f *composedField) {
			f.start("ab", 1, 1)
			f.Compose("field", "nihao")
			f.check(t, "compose", "anib", 3, "compose nihao", "change anib")
			f.Commit("field", "你好啊")
			f.check(t, "commit", "a你好b", 3, "change a你好b", "end")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.run(t, startComposedField(t, c.input, nsgotest.InlineComposition()))
		})
	}
}

// TestInlineCompositionInAWindow checks that the app's other windows compose as its own does.
func TestInlineCompositionInAWindow(t *testing.T) {
	var changes []string
	app := nsgotest.StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(func(*core.Scope) core.Node { return core.View{} })
		desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Search", Width: 200, Height: 100},
			func(*core.Scope) core.Node {
				return core.Input{TestID: "field", OnChange: func(s string) { changes = append(changes, s) }}
			})
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), nsgotest.InlineComposition())
	app.Surface("title:Search").Compose("field", "ni")
	if !slices.Equal(changes, []string{"ni"}) {
		t.Errorf("the window's field reported %q, want %q", changes, []string{"ni"})
	}
}

// TestInlineCompositionCancelledInRewritingField checks that cancelling an inline
// composition in a field whose OnChange rewrites the value drops the composed
// letters, while committing unchanged applies the rewritten value and an
// external Value update mid-composition still wins on cancel (#7065).
func TestInlineCompositionCancelledInRewritingField(t *testing.T) {
	var value *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		value = core.NewSignal(cx, "")
		return core.Input{
			TestID:   "field",
			Value:    value.Get,
			OnChange: func(s string) { value.Set(strings.ToUpper(s)) },
		}
	}, nsgotest.InlineComposition())
	app.Press("field")
	app.Type("field", "ab")
	if got := app.Find("field").Text; got != "AB" {
		t.Fatalf("after typing ab, field holds %q, want AB", got)
	}
	app.Compose("field", "n")
	app.Compose("field", "ni")
	app.Key("escape")
	if got := app.Find("field").Text; got != "AB" {
		t.Fatalf("after Escape, field holds %q, want AB", got)
	}
	app.Type("field", "c")
	if got := app.Find("field").Text; got != "ABC" {
		t.Fatalf("after typing c, field holds %q, want ABC", got)
	}
	app.Compose("field", "de")
	app.Commit("field", "de")
	if got := app.Find("field").Text; got != "ABCDE" {
		t.Fatalf("after unchanged commit, field holds %q, want ABCDE", got)
	}
	app.Compose("field", "fg")
	app.Post(func() { value.Set("RESET") })
	app.Settle()
	app.Compose("field", "")
	if got := app.Find("field").Text; got != "RESET" {
		t.Fatalf("after external value override and cancel, field holds %q, want RESET", got)
	}
}
