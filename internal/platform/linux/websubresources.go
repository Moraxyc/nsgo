//go:build linux && !android

package linux

import (
	"os"
	"strconv"
	"sync"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

var (
	webkitFilterStoreNew        func(path *byte) uintptr
	webkitFilterStoreSave       func(store uintptr, id *byte, source, cancellable, callback, data uintptr)
	webkitFilterStoreSaveFinish func(store, result, gerr uintptr) uintptr
	webkitFilterStoreRemove     func(store uintptr, id *byte, cancellable, callback, data uintptr)
	webkitContentAddFilter      func(content, filter uintptr)
	webkitContentRemoveFilter   func(content, filter uintptr)
	webkitFilterUnref           func(filter uintptr)
)

var (
	// filterStore keeps the filters it compiles in a directory of the process's own, from which each is removed once its page holds it.
	filterStore = sync.OnceValue(func() uintptr {
		dir, err := os.MkdirTemp("", "nsgo-webkit-filters-")
		if err != nil {
			return 0
		}
		return webkitFilterStoreNew(cstr(dir))
	})
	filters int
)

// restrictSubresources compiles p into a WebKitUserContentFilter, WebKit's content rules, and adds it to the page's content manager, holding back the page's load until then. WebKit blocks the loads it refuses in its web process, as they start. A filter that does not compile loads nothing and reports an error, rather than letting the page load everything.
func (w *window) restrictSubresources(v *view, p *driver.WebSubresources) {
	wv := v.web
	fail := func(message string) {
		w.report(v, driver.Event{Kind: driver.EventError, ID: v.id, Text: "nsgo: the web view's subresource rules do not compile: " + message})
	}
	wv.ruling = true
	compileFilter(v, p.ContentRules(), func(pw *window, filter uintptr, message string) {
		if filter == 0 {
			fail(message)
			return
		}
		webkitContentAddFilter(wv.content, filter)
		webkitFilterUnref(filter)
		wv.ruling = false
		if wv.pending {
			pw.loadWeb(v)
		}
	})
}

// restrictTopLevel holds the top level of v to its config's hosts with a filter too, which WebKit applies in its web process before it sends a request or follows a redirect, so that neither reaches a host left out; the signals of webnavigation.go still refuse what a page without the filter sends. The filter before goes at once, as it may block a host allowed now, and loads wait for the new one. One that does not compile leaves the view to the signals.
func (w *window) restrictTopLevel(v *view) {
	wv := v.web
	if wv.topFilter != 0 {
		webkitContentRemoveFilter(wv.content, wv.topFilter)
		webkitFilterUnref(wv.topFilter)
		wv.topFilter = 0
	}
	wv.topFilters++
	wv.topRuling = wv.config.Restricted
	if !wv.topRuling {
		return
	}
	serial := wv.topFilters
	compileFilter(v, wv.config.TopLevelRules(), func(pw *window, filter uintptr, message string) {
		if serial != wv.topFilters {
			if filter != 0 {
				webkitFilterUnref(filter)
			}
			return
		}
		if filter != 0 {
			webkitContentAddFilter(wv.content, filter)
			wv.topFilter = filter
		} else {
			logging.Errorf("nsgo: the web view's host rules do not compile: %s", message)
		}
		wv.topRuling = false
		if wv.pending {
			pw.loadWeb(v)
		}
	})
}

// compileFilter compiles rules into a WebKitUserContentFilter and calls done with it, which done owns, or with 0 and why, unless v's page is gone by then.
func compileFilter(v *view, rules string, done func(w *window, filter uintptr, message string)) {
	widget := v.web.widget
	store := filterStore()
	if store == 0 {
		pw, _ := webPageOf(widget)
		done(pw, 0, "no directory to compile them in")
		return
	}
	filters++
	id := "nsgo-filter-" + strconv.Itoa(filters)
	source := gBytesNew(unsafe.Pointer(unsafe.StringData(rules)), uintptr(len(rules)))
	webkitFilterStoreSave(store, cstr(id), source, 0, cbAsync, async(func(_, result uintptr) {
		var gerr uintptr
		filter := webkitFilterStoreSaveFinish(store, result, uintptr(unsafe.Pointer(&gerr)))
		webkitFilterStoreRemove(store, cstr(id), 0, cbAsync, async(func(_, _ uintptr) {})) // WebKit removes nothing without a callback
		message := "WebKit gave no reason"
		if gerr != 0 {
			message = gErrorMessage(gerr)
			gErrorFree(gerr)
		}
		pw, pv := webPageOf(widget)
		if pv != v {
			if filter != 0 {
				webkitFilterUnref(filter)
			}
			return
		}
		done(pw, filter, message)
	}))
	gBytesUnref(source)
}
