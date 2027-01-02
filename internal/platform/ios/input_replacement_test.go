//go:build ios && nsgotest

package ios

import (
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestNoAutoCorrectKeepsTextReplacementsOut types "omw", the text replacement every iPhone starts with, through the software keyboard with the traits the fields give it.
func TestNoAutoCorrectKeepsTextReplacementsOut(t *testing.T) {
	if OnTVForTest() {
		t.Skip("the iPhone and iPad software keyboard")
	}
	traits := verbatimTraits
	verbatimTraits = nil
	defer func() { verbatimTraits = traits }()
	var mu sync.Mutex
	var submitted string
	fields := []string{"plain", "line", "lines", "submit", "short", "blur"}
	values := map[string]*core.Signal[string]{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var nodes []core.Node
		for _, id := range fields {
			value := core.NewSignal(cx, "")
			values[id] = value
			in := core.Input{TestID: id, Multiline: id == "lines", AutoCapitalize: core.AutoCapitalizeNone, NoAutoCorrect: id != "plain", Value: value.Get, OnChange: value.Set,
				Style: core.Style{Height: core.Pt(40), Background: core.RGB(0xeeeeee)}}
			switch id {
			case "submit":
				in.OnSubmit = func(s string) { mu.Lock(); submitted = s; mu.Unlock() }
			case "short":
				in.MaxLength = 8
			}
			nodes = append(nodes, in)
		}
		return core.View{Style: core.Style{Padding: core.All(60), Gap: 4}, Children: nodes}
	})
	text := func(id string) string {
		time.Sleep(300 * time.Millisecond)
		app.Settle()
		var s string
		app.Post(func() { s = values[id].Get() })
		app.Settle()
		return s
	}
	// The keyboard makes none until it has loaded them, a while after the simulator starts.
	for start := time.Now(); ; {
		app.Focus("id:plain")
		app.Type("id:plain", "omw ")
		if got := text("plain"); len(got) >= 11 && got[len(got)-11:] == "On my way! " {
			break
		}
		if time.Since(start) > 30*time.Second {
			t.Skip("the simulator makes no text replacements")
		}
	}
	for _, c := range []struct{ id, typed, want string }{
		{"line", "omw to teh omw, x", "omw to teh omw, x"},
		{"lines", "omw to teh omw,\nomw\nx", "omw to teh omw,\nomw\nx"},
		{"short", "omw omw x", "omw omw "},
	} {
		app.Focus("id:" + c.id)
		app.Type("id:"+c.id, c.typed)
		if got := text(c.id); got != c.want {
			t.Errorf("%s: typing %q left %q, want %q", c.id, c.typed, got, c.want)
		}
	}
	app.Focus("id:submit")
	app.Type("id:submit", "omw\n")
	got := text("submit")
	mu.Lock()
	if got != "omw" || submitted != "omw" {
		t.Errorf("submitting omw left %q and submitted %q", got, submitted)
	}
	mu.Unlock()
	app.Focus("id:blur")
	app.Type("id:blur", "omw")
	app.Focus("id:submit")
	if got := text("blur"); got != "omw" {
		t.Errorf("leaving the field after omw left %q", got)
	}
}

// TestNoAutoCorrectKeepsAKeyboardsOwnEdits replaces letters before the caret as the Vietnamese keyboard does, and ends the word with a key of its own.
func TestNoAutoCorrectKeepsAKeyboardsOwnEdits(t *testing.T) {
	if OnTVForTest() {
		t.Skip("the iPhone and iPad software keyboard")
	}
	value := ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		text := core.NewSignal(cx, "")
		return core.Input{TestID: "return", AutoCapitalize: core.AutoCapitalizeNone, NoAutoCorrect: true, Value: text.Get, OnChange: func(s string) { text.Set(s); value = s },
			Style: core.Style{Width: core.Pt(240), Height: core.Pt(40)}}
	})
	app.Type("id:return", "viet")
	app.Settle()
	edit := func(location, length uint, text string) {
		onMainSync(func() {
			in := returnInput()
			r := apple.NSRange{Location: location, Length: length}
			if in.shouldChange(r, text) {
				in.edit(r, text)
			}
		})
	}
	edit(0, 4, "việt")
	edit(4, 0, " ")
	app.Settle()
	var got string
	app.Post(func() { got = value })
	app.Settle()
	if got != "việt " {
		t.Errorf("the field holds %q, want %q", got, "việt ")
	}
}
