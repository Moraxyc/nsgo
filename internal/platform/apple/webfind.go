//go:build darwin

package apple

import (
	"errors"
	"runtime"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// Find selects a match of find in the page and calls done once with what it found. WebKit's public API tells only whether there is a match; findMarked counts them too where it may. Call it on the main thread.
func (w *Web) Find(find driver.WebFind, done func(driver.WebFindResult, error)) {
	switch {
	case w.web == 0:
		done(driver.WebFindResult{}, errors.New("apple: the web view has no page"))
		return
	case find.Text == "":
		w.endFind()
		done(driver.WebFindResult{}, nil)
		return
	case w.findMarked(find, done):
		return
	}
	w.findPublic(find, done)
}

// findPublic is Find through WebKit's public API, which selects the match without marking the others.
func (w *Web) findPublic(find driver.WebFind, done func(driver.WebFindResult, error)) {
	const method = "findString:withConfiguration:completionHandler:"
	if !responds(w.web, method) {
		done(driver.WebFindResult{}, errors.New(driver.NoWebFind))
		return
	}
	options := objc.ID(Class("WKFindConfiguration")).Send(sel("new"))
	defer options.Send(sel("release"))
	options.Send(sel("setBackwards:"), find.Backward)
	options.Send(sel("setCaseSensitive:"), find.MatchCase)
	options.Send(sel("setWraps:"), true)
	answer := objcblock.New(func(_ objc.Block, result objc.ID) {
		found := driver.WebFindResult{Found: result != 0 && objc.Send[bool](result, sel("matchFound"))}
		if !found.Found || runtime.GOOS != "ios" {
			done(found, nil)
			return
		}
		w.showSelection(func() { done(found, nil) })
	})
	defer answer.Release()
	w.web.Send(sel(method), NSString(find.Text), options, answer)
}

// showSelection scrolls the page's selection into sight and calls done, which WebKit's search leaves to the app on iOS. The script runs apart from the page's own, which can neither change nor see it.
func (w *Web) showSelection(done func()) {
	if w.web == 0 {
		done()
		return
	}
	answer := objcblock.New(func(objc.Block, objc.ID, objc.ID) { done() })
	defer answer.Release()
	w.web.Send(sel("evaluateJavaScript:inFrame:inContentWorld:completionHandler:"), NSString(driver.WebShowSelection), objc.ID(0), objc.ID(Class("WKContentWorld")).Send(sel("defaultClientWorld")), answer)
}
