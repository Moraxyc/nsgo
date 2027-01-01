//go:build linux && !android

package linux

import (
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestWebPDFIsOnePage prints a page taller than its view, whose styles for paper keep its colors, and wants one page as large as the document.
func TestWebPDFIsOnePage(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if os.Getenv("NSGO_TEST_WEBKIT_PROCESS") != t.Name() {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_WEBKIT_PROCESS="+t.Name())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if strings.Contains(string(out), "--- SKIP") {
			t.Skipf("%s", out)
		}
		return
	}
	if err := openWebKit(); err != nil {
		t.Skip(err)
	}
	const page = `<!doctype html><body style="margin:0"><div style="height:2000px;background:#f00">top</div><div style="height:2000px;background:#00f">bottom</div></body>`
	type answer struct {
		data []byte
		err  error
	}
	answers := make(chan answer, 1)
	var ref core.Ref
	app := func(*core.Scope) core.Node {
		return core.WebView{Ref: &ref, Source: core.WebHTML(page, ""), Incognito: true, Style: core.Style{Width: core.Pt(200), Height: core.Pt(150)},
			OnLoad: func(core.WebNavigation) {
				ref.Snapshot(core.WebSnapshot{PDF: true}, func(data []byte, err error) { answers <- answer{data, err} })
			}}
	}
	startTestWindow(t, app, Options{Title: "Web PDF", Width: 200, Height: 150})
	var got answer
	select {
	case got = <-answers:
	case <-time.After(30 * time.Second):
		t.Fatal("the web view answered no PDF")
	}
	if got.err != nil {
		t.Fatal(got.err)
	}
	// A CSS pixel is 0.8 points on paper, a scroll bar can take some of the width, and onePagePaper leaves a little room.
	if pages, width, height, err := testhost.PDFPages(got.data); err != nil || pages != 1 || width > 161 || width < 145 || height < 3200 || height > 3210 {
		t.Fatalf("the PDF has %d pages, the first %gx%g points (%v), want one of 161x3206", pages, width, height, err)
	}
	if left, _ := os.ReadDir(os.TempDir()); strings.Contains(strings.Join(names(left), " "), "nsgo-print-") {
		t.Errorf("%s keeps the folder of a print", os.TempDir())
	}
}

func TestOnePagePaper(t *testing.T) {
	for _, c := range []struct{ width, height, paperWidth, paperHeight float64 }{{200, 4000, 161, 3206}, {1280, 720, 1025, 578}, {1279.5, 100000.5, 1025, 80018}} {
		width, height := onePagePaper(c.width, c.height)
		if width != c.paperWidth || height != c.paperHeight {
			t.Errorf("a document of %gx%g gets paper of %gx%g, want %gx%g", c.width, c.height, width, height, c.paperWidth, c.paperHeight)
		}
		layout := math.Floor(width * 1.25)
		if page := math.Floor(layout / width * height); layout < c.width || page < c.height {
			t.Errorf("a document of %gx%g gets pages of %gx%g pixels", c.width, c.height, layout, page)
		}
	}
}

func names(entries []os.DirEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}
