//go:build windows

package windows

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// webSnapshotRequest is a WebSnapshot command's Data as the web view keeps it until its controller exists.
type webSnapshotRequest struct {
	count uint32
	opts  driver.WebSnapshot
}

// answer dispatches a request's answer, which no event mask holds back.
func (wv *webView) answer(e driver.Event) {
	if wv.dispatch != nil {
		wv.dispatch(e)
		return
	}
	wv.w.engine.Dispatch(e)
}

// snapshot renders the page through the DevTools protocol: as a PDF with printPDF, else with Page.captureScreenshot, at the window's scale: its viewport, or with FullPage the whole document, which captureBeyondViewport lays out past the viewport. WebView2 renders only a page it shows, so a view NSGo hides, one with no size or outside its window's visible part, answers with an error rather than waiting for a frame that never comes.
func (wv *webView) snapshot(req *webSnapshotRequest) {
	fail := func(err error) { wv.answer(driver.CaptureResult(req.count, nil, err)) }
	if req.opts.PDF {
		wv.printPDF(func(pdf []byte, err error) { wv.answer(driver.CaptureResult(req.count, pdf, err)) })
		return
	}
	if !wv.shown {
		fail(errors.New("windows: WebView2 renders only a web view it shows"))
		return
	}
	capture := func(params string) {
		wv.devTools("Page.captureScreenshot", params, "render its page", func(data string, err error) {
			if err != nil {
				fail(err)
				return
			}
			png, err := devToolsData(data)
			wv.answer(driver.CaptureResult(req.count, png, err))
		})
	}
	if !req.opts.FullPage {
		capture(`{"format":"png"}`)
		return
	}
	wv.devTools("Page.getLayoutMetrics", "{}", "measure its page", func(data string, err error) {
		if err != nil {
			fail(err)
			return
		}
		size, err := cssContentSize(data)
		if err != nil {
			fail(err)
			return
		}
		capture(fmt.Sprintf(`{"format":"png","captureBeyondViewport":true,"clip":{"x":0,"y":0,"width":%g,"height":%g,"scale":1}}`, size.Width, size.Height))
	})
}

// devToolsData reads the bytes a DevTools method answers with.
func devToolsData(answer string) ([]byte, error) {
	var file struct {
		Data []byte `json:"data"`
	}
	err := json.Unmarshal([]byte(answer), &file)
	return file.Data, err
}

// printPDF has Page.printToPDF print the whole document on one page of its size, with the styles of the screen rather than those for paper, as WebKit's PDFs of a page are on Apple platforms.
func (wv *webView) printPDF(done func([]byte, error)) {
	wv.devTools("Page.getLayoutMetrics", "{}", "measure its page", func(data string, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		size, err := cssContentSize(data)
		if err != nil {
			done(nil, err)
			return
		}
		wv.devTools("Emulation.setEmulatedMedia", `{"media":"screen"}`, "print with the screen's styles", func(_ string, err error) {
			if err != nil {
				done(nil, err)
				return
			}
			wv.devTools("Page.printToPDF", pdfParams(size), "print its page", func(data string, err error) {
				wv.devTools("Emulation.setEmulatedMedia", `{"media":""}`, "go back to its own styles", func(string, error) {})
				if err != nil {
					done(nil, err)
					return
				}
				done(devToolsData(data))
			})
		})
	})
}

// pdfParams are Page.printToPDF's for a document of size, in CSS pixels, on one page without margins. Paper is measured in inches of 96 CSS pixels, and one more pixel keeps a rounded height from starting a second page.
func pdfParams(size driver.Size) string {
	const inch = 96
	return fmt.Sprintf(`{"printBackground":true,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,"paperWidth":%g,"paperHeight":%g}`, float64(size.Width)/inch, (float64(size.Height)+1)/inch)
}

// cssContentSize reads the document's size in CSS pixels from Page.getLayoutMetrics's answer.
func cssContentSize(metrics string) (driver.Size, error) {
	var m struct {
		CSS struct {
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"cssContentSize"`
	}
	if err := json.Unmarshal([]byte(metrics), &m); err != nil {
		return driver.Size{}, err
	}
	if m.CSS.Width <= 0 || m.CSS.Height <= 0 {
		return driver.Size{}, errors.New("windows: the web view's page has no size")
	}
	return driver.Size{Width: driver.Points(m.CSS.Width), Height: driver.Points(m.CSS.Height)}, nil
}
