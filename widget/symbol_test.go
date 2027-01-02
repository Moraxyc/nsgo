//go:build !(js && wasm)

package widget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

func testSVG(t *testing.T, body string) *core.SVG {
	t.Helper()
	svg, err := core.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` + body + `</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	return svg
}

// TestSymbolSVG publishes symbols' SVGs as Android does: once in a file of their own however many entries and families show them, removed when none does, with a warning for each name that has no artwork; elsewhere the timeline says the name alone.
func TestSymbolSVG(t *testing.T) {
	previous := encodeSVG
	t.Cleanup(func() { encodeSVG = previous })
	var warnings []string
	t.Cleanup(logging.AddObserver(func(level logging.Level, text string) {
		if level == logging.Warn {
			warnings = append(warnings, text)
		}
	}))
	drop, same := testSVG(t, `<path d="M4 4h16v16z"/>`), testSVG(t, `<path d="M4 4h16v16z"/>`)
	var entries []Entry
	now := time.Unix(1_800_000_000, 0)
	for i := range 50 {
		entries = append(entries, Entry{Date: now.Add(time.Duration(i) * time.Minute),
			View:     Symbol{Name: "drop.fill", SVG: drop, Style: Style{Link: "app://drop"}},
			Families: map[Family]View{Medium: Row{Children: []View{Symbol{Name: "plus", SVG: same}, Symbol{Name: "test.unknown"}, Symbol{Name: "star.fill"}}}}})
	}

	encodeSVG = nil
	dir := filepath.Join(t.TempDir(), "apple")
	if err := writeTimeline(dir, entries, now); err != nil {
		t.Fatal(err)
	}
	if tl, files := read(t, dir); len(files) != 0 || tl.Entries[0].View.Drawing != "" || tl.Entries[0].View.Symbol != "drop.fill" {
		t.Errorf("without a runtime that draws SVGs: %d files, %+v", len(files), tl.Entries[0].View)
	}
	if len(warnings) != 0 {
		t.Errorf("warned %q where the system has the symbols", warnings)
	}

	encodeSVG = driver.EncodeWidgetSVG
	dir = filepath.Join(t.TempDir(), "android")
	for range 2 {
		if err := writeTimeline(dir, entries, now); err != nil {
			t.Fatal(err)
		}
	}
	tl, files := read(t, dir)
	if len(files) != 1 {
		t.Fatalf("%d files of one drawing", len(files))
	}
	row := tl.Entries[49].Families[Medium].Children
	if v := tl.Entries[0].View; v.Drawing != files[0] || v.Symbol != "drop.fill" || v.Link != "app://drop" || row[0].Drawing != files[0] {
		t.Errorf("symbols name %+v and %+v, want the drawing %s", v, row[0], files[0])
	}
	if row[1].Drawing != "" || row[1].Symbol != "test.unknown" || row[2].Drawing != "" {
		t.Errorf("symbols without an SVG %+v, %+v", row[1], row[2])
	}
	if info, err := os.Stat(filepath.Join(dir, files[0])); err != nil || info.Size() > 200 {
		t.Errorf("the drawing takes %v, %v", info, err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], `"test.unknown"`) || !strings.Contains(warnings[0], "set Symbol.SVG") {
		t.Errorf("warnings %q, want one of test.unknown", warnings)
	}
	if err := writeTimeline(dir, []Entry{{View: Text{Content: "x"}}}, now); err != nil {
		t.Fatal(err)
	}
	if _, files := read(t, dir); len(files) != 0 {
		t.Errorf("%q stay after the timeline that drew them", files)
	}
}
