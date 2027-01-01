//go:build js && wasm && nsgotest

package web

import (
	"encoding/json"
	"strings"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// TestLineBreaksKeepTheCopyAndTheSpokenText copies broken texts with the keyboard, pastes them, and reads the browser's accessibility tree: both hold the app's text.
func TestLineBreaksKeepTheCopyAndTheSpokenText(t *testing.T) {
	if js.Global().Get("nsgoTest").Type() != js.TypeFunction {
		t.Skip("requires the browser test host: run with nsgo test -target web")
	}
	const text = "git status --short 你好 a/b/c 0123456789"
	for name, b := range map[string]core.LineBreak{"spaces": core.LineBreakSpaces, "anywhere": core.LineBreakAnywhere} {
		t.Run(name, func(t *testing.T) {
			s, mount := mountTestSurface(t, func(*core.Scope) core.Node {
				return core.View{Selectable: true, Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
					core.Text{Content: text, Style: core.Style{Width: core.Pt(60), FontSize: 14, LineBreak: b}},
				}}
			})
			el := mount.Call("querySelector", ".nsgo-text")
			if n := el.Call("querySelectorAll", "wbr").Length(); n < 3 {
				t.Fatalf("%d lines end", n)
			}
			page := &testSurface{s: s}
			data, err := page.ask(map[string]any{"op": "spoken"})
			if err != nil {
				t.Fatal(err)
			}
			var spoken []string
			if err := json.Unmarshal(data, &spoken); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(spoken, ""), text) {
				t.Errorf("a screen reader hears %q", spoken)
			}
			doc := js.Global().Get("document")
			js.Global().Call("getSelection").Call("selectAllChildren", el)
			if err := page.Key("mod+c"); err != nil {
				t.Fatal(err)
			}
			area := doc.Call("createElement", "textarea")
			doc.Get("body").Call("appendChild", area)
			defer area.Call("remove")
			area.Call("focus")
			if err := page.Key("mod+v"); err != nil {
				t.Fatal(err)
			}
			if got := area.Get("value").String(); got != text {
				t.Errorf("a copy pastes as %q", got)
			}
		})
	}
}
