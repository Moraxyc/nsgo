//go:build windows

package windows

import (
	"encoding/json"
	"errors"
	"strconv"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// webFindRequest is a WebFindText command's Data as the web view keeps it until its controller exists.
type webFindRequest struct {
	count uint32
	find  driver.WebFind
}

// noPage answers a command that waits for an answer when the view has no page to ask.
func (wv *webView) noPage(data any) {
	err := errors.New("windows: the web view has no page")
	switch req := data.(type) {
	case *webSnapshotRequest:
		wv.answer(driver.CaptureResult(req.count, nil, err))
	case *webFindRequest:
		wv.answer(driver.WebFindAnswer(req.count, driver.WebFindResult{}, err))
	}
}

// find selects the page's next match through window.find, which Chromium runs whatever the page's Content Security Policy or IsScriptEnabled say when the app executes it, and which tells only whether there is one. ICoreWebView2Find, which counts too, is missing in the runtimes of many machines.
func (wv *webView) find(req *webFindRequest) {
	answer := func(found bool, err error) {
		wv.answer(driver.WebFindAnswer(req.count, driver.WebFindResult{Found: found}, err))
	}
	last := wv.lastFind
	wv.lastFind = req.find
	if req.find.Text == "" {
		answer(false, nil)
		return
	}
	web := wv.web
	var h *comHandler
	h = newHandler(&iidExecuteScriptCompleted, func(hr uintptr, result unsafe.Pointer) {
		defer h.release()
		if wv.closed || wv.web != web {
			return // core has answered it
		}
		if failed(hr) {
			answer(false, hresultError("nsgo: the web view could not find text", hr))
			return
		}
		answer(result != nil && wideString((*uint16)(result)) == "true", nil)
	})
	if hr := web.call(webExecuteScript, uintptr(unsafe.Pointer(wide(webFindScript(req.find, last)))), h.ptr()); failed(hr) {
		h.release()
		answer(false, hresultError("nsgo: the web view could not find text", hr))
	}
}

// webFindScript searches for find after last. window.find goes on from the selection's end, so another text or case first goes back to its start: a search that grew by a letter then stays at its match. Chromium selects a match in a box that scrolls by itself without scrolling to it, so the script does.
func webFindScript(find, last driver.WebFind) string {
	text, _ := json.Marshal(find.Text) // a string always encodes
	from := ""
	if find.Text != last.Text || find.MatchCase != last.MatchCase {
		edge := "collapseToStart"
		if find.Backward {
			edge = "collapseToEnd"
		}
		from = "const s = getSelection(); if (s && s.rangeCount) s." + edge + "(); "
	}
	// window.find(text, matchCase, backward, wrapAround, wholeWord, searchInFrames)
	return "(() => { " + from + "if (!window.find(" + string(text) + ", " + strconv.FormatBool(find.MatchCase) + ", " + strconv.FormatBool(find.Backward) + ", true, false, true)) return false; try { " + driver.WebShowSelection + " } catch {} return true; })()"
}
