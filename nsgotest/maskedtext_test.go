package nsgotest

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/automation"
)

const (
	maskedSecret  = "hunter2"
	maskedBullets = "••••••••"
)

// maskedApp shows a masked input holding maskedSecret beside a plain one.
func maskedApp(ref *core.Ref) func(cx *core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.Input{Ref: ref, TestID: "secret", Masked: true, DefaultValue: maskedSecret},
			core.Input{TestID: "plain", DefaultValue: "open"},
			core.Input{TestID: "empty", Masked: true},
			core.Input{Label: "Unnamed", Masked: true, DefaultValue: maskedSecret},
		}}
	}
}

// hides fails when out, what a tool printed, holds the secret or lacks the bullets.
func hides(t *testing.T, what, out string) {
	t.Helper()
	if strings.Contains(out, maskedSecret) || !strings.Contains(out, `"`+maskedBullets+`"`) {
		t.Errorf("%s shows the text, or no bullets:\n%s", what, out)
	}
}

func TestDumpHidesMaskedText(t *testing.T) {
	app := Start(t, maskedApp(nil))
	hides(t, "the dump", app.Dump())
	if out := app.Dump(); !strings.Contains(out, `id=plain "open"`) || !strings.Contains(out, `id=empty ""`) {
		t.Errorf("the dump lacks the plain text or fills the empty field:\n%s", out)
	}
	hides(t, "the outline's name", app.Find("label:Unnamed").outlineName())
	if got := app.Find("id:secret").Text; got != maskedSecret {
		t.Errorf("Find gives %q, want the real text", got)
	}
	// A longer text prints the same, so nothing tells its length.
	before := app.Dump()
	app.Type("id:secret", "-and-more")
	if after := app.Dump(); after != before {
		t.Errorf("the dump changed with the text's length:\n%s\n%s", before, after)
	}
}

func TestTraceHidesMaskedText(t *testing.T) {
	var out bytes.Buffer
	ref := &core.Ref{}
	app := Start(t, maskedApp(ref), Trace(&out))
	hides(t, "the trace of the first value", out.String())
	if !strings.Contains(out.String(), `"open"`) {
		t.Errorf("the trace lacks the plain value:\n%s", out.String())
	}
	out.Reset()
	app.Post(func() { ref.InsertText(maskedSecret) })
	app.Settle()
	if !strings.Contains(out.String(), "insert-text") {
		t.Fatalf("no insert in the trace:\n%s", out.String())
	}
	hides(t, "the trace of an insert", out.String())
}

// Under a target Compose and Commit name their step with the text, which failure messages and traces print.
func TestStepNamesHideMaskedText(t *testing.T) {
	app := Start(t, maskedApp(nil))
	if got := app.printedFor("id:secret", maskedSecret); got != maskedBullets {
		t.Errorf("a step on the masked input prints %q", got)
	}
	if got := app.printedFor("id:plain", "open"); got != "open" {
		t.Errorf("a step on the plain input prints %q", got)
	}
}

func TestAgentHidesMaskedText(t *testing.T) {
	app := Start(t, maskedApp(nil))
	g := newAgent()
	t.Cleanup(g.close)
	g.serve(1, app, "Masked")
	var snap automation.SnapshotResult
	result(t, g, automation.Snapshot, automation.SnapshotParams{}, &snap)
	hides(t, "the snapshot", snap.Text)
	if !strings.Contains(snap.Text, `text="open"`) {
		t.Errorf("the snapshot lacks the plain text:\n%s", snap.Text)
	}
	var found automation.FindResult
	result(t, g, automation.Find, automation.FindParams{Selector: "id:secret"}, &found)
	if len(found.Elements) != 1 || found.Elements[0].Text != maskedBullets {
		t.Errorf("found %+v", found.Elements)
	}

	placeholder := `"` + maskedPlaceholder + `")`
	for _, c := range []struct {
		method string
		params any
		want   string
	}{
		{automation.Type, automation.TypeParams{Selector: "id:secret", Clear: true, Text: maskedSecret, Submit: true},
			"app.Clear(\"id:secret\")\napp.Type(\"id:secret\", " + placeholder + "\napp.Submit(\"id:secret\")"},
		{automation.Key, automation.KeyParams{Selector: "id:secret", Key: "x"}, `app.Type("id:secret", ` + placeholder},
		{automation.Type, automation.TypeParams{Selector: "id:secret"}, `app.Focus("id:secret")`},
		{automation.Key, automation.KeyParams{Key: "x"}, `app.Type("id:secret", ` + placeholder},
		{automation.Key, automation.KeyParams{Selector: "id:secret", Key: "Backspace"}, `app.KeyPress("id:secret", "Backspace")`},
		{automation.Type, automation.TypeParams{Selector: "id:plain", Text: "Ada"}, `app.Type("id:plain", "Ada")`},
	} {
		line, note := stepLine(t, g, c.method, c.params)
		if hidden := strings.Contains(c.want, maskedPlaceholder); line != c.want || strings.Contains(note, maskedPlaceholder) != hidden {
			t.Errorf("%s %+v: line\n%s\nnote %q, want\n%s", c.method, c.params, line, note, c.want)
		}
	}
}
