//go:build windows

package windows

import (
	"runtime"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestWebPDFIsOnePage prints a page taller than its view, with styles that differ on paper, and wants one page as large as the document on the screen.
func TestWebPDFIsOnePage(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if _, err := findWebView2(); err != nil {
		t.Skip(err)
	}
	const page = `<!doctype html><style>@media print{div{display:none}}</style><body style="margin:0"><div style="height:2000px;background:#f00">top</div><div style="height:2000px;background:#00f">bottom</div></body>`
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
	const title = "Web PDF"
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)
		Run(app, Options{Title: title, Width: 200, Height: 150})
	}()
	hwnd := waitForWindow(t, title, done)
	if hwnd == 0 {
		return
	}
	t.Cleanup(func() {
		postMessageW.Call(hwnd, wmClose, 0, 0)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the window did not close")
		}
	})
	var got answer
	select {
	case got = <-answers:
	case <-time.After(60 * time.Second):
		t.Fatal("the web view answered no PDF")
	}
	if got.err != nil {
		t.Fatal(got.err)
	}
	// A CSS pixel is 0.75 points on paper, and a scroll bar can take some of the width.
	if pages, width, height, err := testhost.PDFPages(got.data); err != nil || pages != 1 || width > 151 || width < 135 || height < 2999 || height > 3002 {
		t.Fatalf("the PDF has %d pages, the first %gx%g points (%v), want one of 150x3000", pages, width, height, err)
	}
}
