//go:build linux && !android

package linux

import (
	"errors"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// webFindRequest is a WebFindText command's Data with the request it answers.
type webFindRequest struct {
	count uint32
	find  *driver.WebFind
}

// findWeb answers a WebFindText command through the page's WebKitFindController, which marks every match. It answers in the order it was asked (webFoundCallback).
func (w *window) findWeb(v *view, req *webFindRequest) {
	answer := func(err error) {
		w.engine.Dispatch(driver.WebFindAnswer(req.count, driver.WebFindResult{}, err))
	}
	if v == nil || v.web == nil || v.web.widget == 0 || req.find == nil {
		answer(errors.New("linux: the view shows no web page"))
		return
	}
	controller := webkitWebViewGetFindController(v.web.widget)
	if req.find.Text == "" {
		webkitFindControllerSearchFinish(controller)
		answer(nil)
		return
	}
	const caseInsensitive, backwards, wrapAround = 1 << 0, 1 << 3, 1 << 4 // WebKitFindOptions
	options := uint32(wrapAround)
	if !req.find.MatchCase {
		options |= caseInsensitive
	}
	if req.find.Backward {
		options |= backwards
	}
	v.web.finds = append(v.web.finds, req.count)
	webkitFindControllerSearch(controller, cstr(req.find.Text), options, driver.WebFindLimit)
}

// webFoundCallback hears that a search found matches, or more than it counts, which WebKit gives as the largest number.
func webFoundCallback(controller uintptr, matches uint32, data uintptr) {
	webAnswerFind(controller, data, driver.WebFindResult{Found: true, Matches: int(min(matches, driver.WebFindLimit))})
}

func webNotFoundCallback(controller, data uintptr) {
	webAnswerFind(controller, data, driver.WebFindResult{})
}

// webAnswerFind answers the oldest search controller's page still owes an answer.
func webAnswerFind(controller, data uintptr, found driver.WebFindResult) {
	w, v := nativeOf(data, controller)
	if v == nil || v.web == nil || len(v.web.finds) == 0 {
		return
	}
	count := v.web.finds[0]
	v.web.finds = v.web.finds[1:]
	w.engine.Dispatch(driver.WebFindAnswer(count, found, nil))
}
