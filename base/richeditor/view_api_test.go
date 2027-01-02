package richeditor_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestEditorFuncSwapsSessionInPlaceAndRebindsShortcuts(t *testing.T) {
	var modKCount int
	s1 := session(t, "first document\n")
	s2, err := richeditor.NewSession(richeditor.SessionConfig{
		Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.Extension{
			Name: "custom-mod-k",
			Plugins: func(*richeditor.Schema) []*richeditor.Plugin {
				return []*richeditor.Plugin{richeditor.Keymap("custom-mod-k", map[string]richeditor.Command{
					"Mod-k": func(*richeditor.State, func(*richeditor.Transaction)) bool {
						modKCount++
						return true
					},
				})}
			},
		}),
		Markdown: "second document\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	var cur *core.Signal[*richeditor.Session]
	var appModJ int
	var blurs int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cur = core.NewSignal(cx, s1)
		cx.OnKey("mod+j", func() { appModJ++ })
		return richeditor.View{
			EditorFunc: cur.Get,
			AutoFocus:  true,
			OnBlur:     func() { blurs++ },
			Style:      core.Style{Width: core.Pt(320), Height: core.Pt(120)},
		}
	}, desktop(), nsgotest.Size(400, 200))
	app.Settle()

	if !app.Exists("text:first document") {
		t.Fatal("initial session document not shown")
	}
	// Unclaimed Mod shortcut passes through to the app.
	app.Key("mod+j")
	app.Settle()
	if appModJ != 1 {
		t.Fatalf("unclaimed mod+j reached app %d times, want 1", appModJ)
	}

	// Swap session via EditorFunc without losing focus.
	app.Post(func() { cur.Set(s2) })
	app.Settle()
	if !app.Exists("text:second document") || app.Exists("text:first document") {
		t.Fatal("swapped session document not shown")
	}
	if blurs != 0 {
		t.Fatalf("swapping session blurred the editor %d times", blurs)
	}

	// Newly swapped session's Mod-k binding must be active immediately.
	app.Key("mod+k")
	app.Settle()
	if modKCount != 1 {
		t.Fatalf("swapped session Mod-k fired %d times, want 1", modKCount)
	}
}

func TestPlaceholderFuncAndReturnKeyType(t *testing.T) {
	s := session(t, "")
	var ph *core.Signal[string]
	var rk *core.Signal[core.ReturnKeyType]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ph = core.NewSignal(cx, "Write here")
		rk = core.NewSignal(cx, core.ReturnKeySend)
		return richeditor.View{
			Editor:            s,
			Label:             "Editor",
			PlaceholderFunc:   ph.Get,
			ReturnKeyTypeFunc: rk.Get,
			Style:             core.Style{Width: core.Pt(240), Height: core.Pt(120)},
		}
	}, desktop(), nsgotest.Size(300, 200))
	app.Settle()

	p := app.Find("text:Write here")
	if p.MaxLines != 1 {
		t.Fatalf("placeholder MaxLines = %d, want 1", p.MaxLines)
	}
	app.Post(func() { ph.Set("Updated hint") })
	app.Settle()
	if !app.Exists("text:Updated hint") {
		t.Fatal("updated placeholder not shown")
	}

	sink := app.Find("label:Editor")
	if sink.Input.ReturnKey != core.ReturnKeySend {
		t.Fatalf("ReturnKey = %v, want %v", sink.Input.ReturnKey, core.ReturnKeySend)
	}
	app.Post(func() { rk.Set(core.ReturnKeyDone) })
	app.Settle()
	if got := app.Find("label:Editor").Input.ReturnKey; got != core.ReturnKeyDone {
		t.Fatalf("updated ReturnKey = %v, want %v", got, core.ReturnKeyDone)
	}
}

func TestOnPasteConsumesOrPassesThrough(t *testing.T) {
	s := session(t, "")
	consume := true
	var seen []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return richeditor.View{
			Editor:    s,
			Label:     "Editor",
			AutoFocus: true,
			OnPaste: func(e core.PasteEvent) bool {
				seen = append(seen, e.Text)
				return consume
			},
			Style: core.Style{Width: core.Pt(300), Height: core.Pt(120)},
		}
	}, desktop(), nsgotest.Size(320, 200))
	app.Settle()

	app.Paste("label:Editor", core.PasteEvent{Text: "blocked"})
	app.Settle()
	if got := s.Markdown(); got != "\n" && got != "" {
		t.Fatalf("consumed paste modified document: %q", got)
	}

	consume = false
	app.Paste("label:Editor", core.PasteEvent{Text: "allowed"})
	app.Settle()
	if got := s.State().Doc.TextContent(); got != "allowed" {
		t.Fatalf("unconsumed paste text = %q, want %q", got, "allowed")
	}
	if len(seen) != 2 || seen[0] != "blocked" || seen[1] != "allowed" {
		t.Fatalf("OnPaste saw %q, want [blocked allowed]", seen)
	}
}
