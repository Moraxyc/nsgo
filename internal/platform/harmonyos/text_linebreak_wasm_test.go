//go:build js && wasm

package harmonyos

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestBrokenTextIsSpokenWhole checks that a text drawn with newlines at its lines' ends is spoken as the app wrote it, unless its view has a label, and no longer once it fits.
func TestBrokenTextIsSpokenWhole(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{3: {}}}
	ops := func(items ...*driver.MountItem) (label string, drawn string) {
		m.o.reset()
		for _, it := range items {
			m.item(&driver.MountBatch{}, it)
		}
		var got [][]any
		if err := json.Unmarshal(m.o.bytes(), &got); err != nil {
			t.Fatal(err)
		}
		label = "unchanged"
		for _, op := range got {
			switch op[0] {
			case "al":
				label = op[2].(string)
			case "vp":
				label = op[4].(string)
			case "t":
				drawn = op[2].(string)
			}
		}
		return label, drawn
	}
	text := func(edits ...lineEdit) *driver.MountItem {
		return &driver.MountItem{Kind: driver.ItemText, ID: 3, Text: &driver.TextContent{Text: "git status --short", Layout: &layout{edits: edits}}}
	}
	if label, drawn := ops(text(lineEdit{10, 11})); label != "git status --short" || drawn != "git status\n--short" {
		t.Errorf("a broken text is drawn as %q and labelled %q", drawn, label)
	}
	props := func(label string) *driver.MountItem {
		return &driver.MountItem{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{Label: label}}
	}
	if label, _ := ops(props("Command")); label != "Command" {
		t.Errorf("the view's own label became %q", label)
	}
	if label, _ := ops(text(lineEdit{10, 11})); label != "unchanged" {
		t.Errorf("the text replaced the view's own label with %q", label)
	}
	if label, _ := ops(props("")); label != "git status --short" {
		t.Errorf("without its own label the view is labelled %q", label)
	}
	if label, drawn := ops(text()); label != "" || drawn != "git status --short" {
		t.Errorf("a text that fits is drawn as %q and labelled %q", drawn, label)
	}
}
