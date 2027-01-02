//go:build ios && nsgotest

package ios

import (
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTitledKeyCommandsUseUIKit(t *testing.T) {
	if OnTVForTest() {
		t.Skip("UIKit shortcut discovery is on iOS")
	}
	var locale func()
	var hide, cover *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		count := core.NewSignal(cx, 0)
		hide, cover = core.NewSignal(cx, false), core.NewSignal(cx, false)
		cx.SetLocale("en")
		locale = func() { cx.SetLocale("fr") }
		cx.OnKey("mod+2", func() { count.Update(func(n int) int { return n + 10 }) })
		return core.View{Children: []core.Node{
			core.Text{TestID: "shortcut-count", ContentFunc: func() string { return strconv.Itoa(count.Get()) }},
			core.Func(func(cx *core.Scope) core.Node {
				cx.OnKeyWith("mod+1", core.KeyOptions{Title: func() string {
					if cx.Env().Locale() == "fr" {
						return "Ouvrir"
					}
					return "Open"
				}, Group: func() string { return "Document" }}, func() { count.Update(func(n int) int { return n + 1 }) })
				return core.Text{Content: "Shortcut owner", StyleFunc: func() core.Style {
					if hide.Get() {
						return core.Style{Display: core.DisplayNone}
					}
					return core.Style{}
				}}
			}),
			core.Show{When: cover.Get, Then: func(*core.Scope) core.Node { return core.Modal{} }},
		}}
	})

	check := func(title string) {
		t.Helper()
		var want []nsgotest.KeyCommand
		var wantTitles []string
		if title != "" {
			want = []nsgotest.KeyCommand{{Key: "mod+1", Title: title, Group: "Document"}}
			wantTitles = []string{title}
		}
		if got := app.KeyCommands(); !slices.Equal(got, want) {
			t.Errorf("KeyCommands = %v, want %v", got, want)
		}
		var titles []string
		onMainSync(func() {
			apple.ForEach(runner.controller.Send(sel("keyCommands")), func(c objc.ID) {
				if objc.Send[objc.SEL](c, sel("action")) == sel("nsgoKeyCommand:") {
					titles = append(titles, apple.GoString(c.Send(sel("discoverabilityTitle"))))
					if key := apple.GoString(c.Send(sel("input"))); key != "1" || objc.Send[uint](c, sel("modifierFlags")) != 1<<20 {
						t.Errorf("UIKit command input = %q, want Command+1", key)
					}
				}
			})
			menus := runner.keyCommandMenus()
			if len(menus) != len(want) {
				t.Errorf("UIKit has %d command groups, want %d", len(menus), len(want))
				return
			}
			if len(menus) == 0 {
				return
			}
			if group := apple.GoString(menus[0].Send(sel("title"))); group != "Document" {
				t.Errorf("UIKit command group = %q, want Document", group)
			}
			var items []string
			apple.ForEach(menus[0].Send(sel("children")), func(c objc.ID) {
				items = append(items, apple.GoString(c.Send(sel("title"))))
			})
			if !slices.Equal(items, []string{title}) {
				t.Errorf("UIKit group commands = %v, want [%s]", items, title)
			}
		})
		if !slices.Equal(titles, wantTitles) {
			t.Errorf("UIKit titles = %v, want %v", titles, wantTitles)
		}
	}
	check("Open")
	// UIKit drops the modifier state of the first chord a synthesized keyboard sends in a newly launched app, and matches its key commands by that state: a Shift tap first sets the keyboard up.
	app.Key("shift")
	app.Key("mod+1")
	if got := app.Find("id:shortcut-count").Text; got != "1" {
		t.Errorf("Command+1 left the count at %q, want 1", got)
	}
	app.Key("mod+2")
	if got := app.Find("id:shortcut-count").Text; got != "11" {
		t.Errorf("Command+2 left the count at %q, want 11", got)
	}
	app.Post(locale)
	check("Ouvrir")
	app.Post(func() { hide.Set(true) })
	check("")
	app.Key("mod+1")
	app.Post(func() { hide.Set(false) })
	check("Ouvrir")
	app.Post(func() { cover.Set(true) })
	check("")
	app.Key("mod+1")
	app.Post(func() { cover.Set(false) })
	check("Ouvrir")
	if got := app.Find("id:shortcut-count").Text; got != "11" {
		t.Fatalf("pressing a suspended shortcut left the count at %q, want 11", got)
	}
	onMainSync(func() {
		action := sel("nsgoKeyCommand:")
		apple.ForEach(runner.controller.Send(sel("keyCommands")), func(c objc.ID) {
			if objc.Send[objc.SEL](c, sel("action")) == action {
				runner.controller.Send(action, c)
			}
		})
	})
	app.Settle()
	if got := app.Find("id:shortcut-count").Text; got != "12" {
		t.Errorf("choosing the UIKit command left the count at %q, want 12", got)
	}
	t.Run("AroundInputs", checkInputPassesKeys)
}

// checkInputPassesKeys holds a focused UIKit editor to pass Tab and the function keys on to the views around it, before a titled UIKeyCommand of the same key.
func checkInputPassesKeys(t *testing.T) {
	if !runningOnSimulator() {
		t.Skip("hardware keyboard injection requires a simulator")
	}
	var mu sync.Mutex
	var outer, inner, ups []string
	var lineText string
	var titled int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		for _, key := range []string{"f6", "f7"} {
			cx.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways, Title: func() string { return key }}, func() {
				mu.Lock()
				titled++
				mu.Unlock()
			})
		}
		return core.View{
			OnKeyDown: func(e core.KeyEvent) bool {
				mu.Lock()
				outer = append(outer, e.Key)
				mu.Unlock()
				return false
			},
			Children: []core.Node{
				core.View{
					OnKeyDown: func(e core.KeyEvent) bool {
						mu.Lock()
						inner = append(inner, e.Key)
						take := e.Key == "f6" || e.Key == "tab"
						mu.Unlock()
						return take
					},
					OnKeyUp: func(e core.KeyEvent) {
						mu.Lock()
						ups = append(ups, e.Key)
						mu.Unlock()
					},
					Children: []core.Node{
						core.Input{TestID: "line", Style: core.Style{Width: core.Pt(200), Height: core.Pt(36)},
							OnChange: func(s string) {
								mu.Lock()
								lineText = s
								mu.Unlock()
							}},
						core.Input{TestID: "lines", Multiline: true, Style: core.Style{Width: core.Pt(200), Height: core.Pt(64)}},
					},
				},
				core.Input{TestID: "plain", Style: core.Style{Width: core.Pt(200), Height: core.Pt(36)}},
			},
		}
	}, nsgotest.Size(300, 220))

	app.Type("id:line", "ab")
	app.Key("shift") // Sets the synthesized keyboard up, as in TestTitledKeyCommandsUseUIKit.
	app.Key("f6")
	app.Key("f7")
	app.Key("f13")
	app.Key("tab")
	if !app.Find("id:line").Focused {
		t.Fatal("consumed Tab moved focus out of single-line input")
	}
	app.Type("id:line", "c")

	mu.Lock()
	gotText := lineText
	gotInner := slices.Clone(inner)
	gotOuter := slices.Clone(outer)
	gotUps := slices.Clone(ups)
	gotTitled := titled
	inner = nil
	mu.Unlock()

	if gotText != "abc" || !slices.Equal(gotInner, []string{"f6", "f7", "f13", "tab"}) || !slices.Equal(gotOuter, []string{"f7", "f13"}) {
		t.Fatalf("text=%q inner=%v outer=%v, want abc, [f6 f7 f13 tab], [f7 f13]", gotText, gotInner, gotOuter)
	}
	if !slices.Equal(gotUps, []string{"f6", "f7", "f13", "tab"}) {
		t.Fatalf("ups=%v, want [f6 f7 f13 tab]", gotUps)
	}
	if gotTitled != 1 {
		t.Fatalf("titled commands fired %d times, want once, for the f7 no view consumed", gotTitled)
	}

	// Multiline passes F1-F24 but keeps Tab, and active IME composition skips all passthrough.
	app.Focus("id:lines")
	app.Key("f13")
	app.Key("tab")
	app.Compose("id:lines", "ni")
	app.Key("f6")

	mu.Lock()
	gotMulti := slices.Clone(inner)
	mu.Unlock()
	if !slices.Equal(gotMulti, []string{"f13"}) {
		t.Fatalf("multiline/composing inner=%v, want [f13]", gotMulti)
	}
}
