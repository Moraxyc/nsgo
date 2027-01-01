package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/jsvm"
)

// recordedCode is what DevTools' page writes for steps, a JavaScript array.
func recordedCode(t *testing.T, steps string) string {
	t.Helper()
	page, err := os.ReadFile(filepath.Join("devtools", "devtools.js"))
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := strings.Cut(string(page), "// Recorder.\n")
	code, _, end := strings.Cut(code, "function renderRecorder()")
	if !ok || !end {
		t.Fatal("devtools.js has no recorder")
	}
	v, err := jsvm.New().RunString("const state = { steps: " + steps + " };\n" + code + "\ntestCode()")
	if err != nil {
		t.Fatal(err)
	}
	return v.String()
}

// Typing in a masked input is one step for a person to complete, and the test around it builds and runs as it is.
func TestDevToolsRecordMaskedTyping(t *testing.T) {
	code := recordedCode(t, `[
		{ action: "Type", selector: "id:name", text: "A" }, { action: "Type", selector: "id:name", text: "da" },
		{ action: "Type", selector: "id:secret", masked: true }, { action: "Type", selector: "id:secret", masked: true },
	]`)
	want := "\tapp.Type(\"id:name\", \"Ada\")\n" +
		"\t// a masked input: write what the test types into it in place of <masked text>\n" +
		"\tapp.Type(\"id:secret\", \"<masked text>\")\n}\n"
	if !strings.HasSuffix(code, want) {
		t.Fatalf("the recorder wrote\n%s\nwant it to end in\n%s", code, want)
	}
	if testing.Short() {
		t.Skip("builds and runs the recorded test")
	}
	keyOnNSGo(t, "")
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := copyAutomationApp(t, root)
	writeFiles(t, dir, map[string]string{"main.go": `package main

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

func main() { nsgo.Run(Root) }

func Root(cx *core.Scope) core.Node {
	return core.View{Children: []core.Node{core.Input{TestID: "name"}, core.Input{TestID: "secret", Masked: true}}}
}
`, "recorded_test.go": code})
	runExportedTest(t, root, dir)
}
