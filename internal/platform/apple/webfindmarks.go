//go:build darwin && !ios && !nsgo_appstore

package apple

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// webFindMarks hears what findMarked's searches found, which WebKit tells its find delegate in the order they were asked.
func webFindMarks() []objc.MethodDef {
	return []objc.MethodDef{
		{Cmd: sel("_webView:didFindMatches:forString:withMatchIndex:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID, matches uint, _ objc.ID, _ int) {
			// WebKit gives the largest number for more matches than it counts. Its index of the match counts the searches since the page loaded, whatever their text, and is no use.
			webHandlers[self].found(driver.WebFindResult{Found: true, Matches: int(min(matches, driver.WebFindLimit))})
		}},
		{Cmd: sel("_webView:didFailToFindString:"), Fn: func(self objc.ID, _ objc.SEL, _, _ objc.ID) {
			webHandlers[self].found(driver.WebFindResult{})
		}},
	}
}

// found answers the oldest search the page still owes an answer.
func (w *Web) found(found driver.WebFindResult) {
	if w == nil || len(w.finds) == 0 {
		return
	}
	done := w.finds[0]
	w.finds = w.finds[1:]
	done(found, nil)
}

// findMarked is Find through WebKit's private search, which also counts the matches and marks them all in the page, as Safari does. It reports false where this WebKit has none, and nothing has been asked then.
func (w *Web) findMarked(find driver.WebFind, done func(driver.WebFindResult, error)) bool {
	const method = "_findString:options:maxCount:"
	if w.handler == 0 || !responds(w.web, method) || !responds(w.web, "_setFindDelegate:") {
		return false
	}
	const caseInsensitive, backwards, wrapAround, showIndicator, showHighlight = 1 << 0, 1 << 3, 1 << 4, 1 << 6, 1 << 7 // _WKFindOptions
	options := uint(wrapAround | showIndicator | showHighlight)
	if !find.MatchCase {
		options |= caseInsensitive
	}
	if find.Backward {
		options |= backwards
	}
	w.web.Send(sel("_setFindDelegate:"), w.handler)
	w.finds = append(w.finds, done)
	w.web.Send(sel(method), NSString(find.Text), options, uint(driver.WebFindLimit))
	return true
}

// endFind takes findMarked's marks off the page.
func (w *Web) endFind() {
	if responds(w.web, "_hideFindUI") {
		w.web.Send(sel("_hideFindUI"))
	}
}
