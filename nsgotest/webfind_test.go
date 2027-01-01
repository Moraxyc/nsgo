package nsgotest

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestHeadlessWebFind(t *testing.T) {
	if Target() != "" {
		t.Skip("headless model test")
	}
	var page core.Ref
	app := Start(t, func(cx *core.Scope) core.Node {
		return core.WebView{Ref: &page, TestID: "page", Source: core.WebHTML("<p>hi</p>", ""),
			Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}
	}, Environment(core.Environment{OS: core.OSMacOS, HasWebView: true}))
	var got core.WebFindResult
	var gotErr error
	find := func(f core.WebFind) {
		app.Post(func() { page.Find(f, func(found core.WebFindResult, err error) { got, gotErr = found, err }) })
		app.Settle()
	}
	find(core.WebFind{Text: "hi"})
	if core.ErrorCode(gotErr) != core.CodeUnavailable {
		t.Fatalf("default headless find err = %v, want CodeUnavailable", gotErr)
	}

	var seen []core.WebFind
	app.FindWeb = func(v *View, f core.WebFind) (core.WebFindResult, error) {
		if v.Props.TestID == "page" {
			seen = append(seen, f)
		}
		return core.WebFindResult{Found: f.Text == "hi", Matches: 2}, nil
	}
	asked := []core.WebFind{{Text: "hi", Backward: true}, {}}
	find(asked[0])
	if gotErr != nil || got != (core.WebFindResult{Found: true, Matches: 2}) {
		t.Errorf("found %+v, %v", got, gotErr)
	}
	find(asked[1])
	if !slices.Equal(seen, asked) {
		t.Errorf("FindWeb saw %+v, want %+v", seen, asked)
	}
	app.Post(page.Focus)
	app.Settle()
	if !app.Find("id:page").Focused {
		t.Error("Focus did not give the page the keyboard")
	}
	commands := app.Find("id:page").WebCommands
	if n := len(commands); n == 0 || commands[n-1].Command != WebFind {
		t.Errorf("WebCommands = %+v, want a WebFind last", commands)
	}
}
