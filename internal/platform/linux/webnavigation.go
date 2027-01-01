//go:build linux && !android

package linux

import "github.com/nsgo-dev/nsgo/internal/driver"

// A restricted view (driver.WebConfig.Restricted) holds its top level to the config and leaves its frames alone, as the other backends do. WebKitGTK says no navigation action's frame (webkit_navigation_action_get_frame_name names only a link's target), so an action the config refuses goes ahead, as it may be a frame's, and the top level's is refused where WebKit first tells it apart: as its main resource starts (webResourceStartedCallback) or is redirected (webLoadChangedCallback). The view reports it then, and its page never shows, as WebKit waits for webPolicyCallback at the main frame's response, which ignores it. The filter restrictTopLevel adds has WebKit block the request itself before then; without it, as while it compiles, the request can have reached the refused host, which is as far as a refused navigation gets. What needs no frame to refuse is refused before any request: a new window, a history step to an entry of the view's (refusedStep), and a URL neither the top level nor a frame may load (refusedAnywhere).

// navigable reports whether the top level may load url now: what the config allows a page, or, for the app's own load or history step, what it allows the app.
func (wv *web) navigable(url string) bool {
	if wv.ownNavigation && (wv.ownStep == "" || url == wv.ownStep) {
		return wv.config.SourceNavigable(url)
	}
	return wv.config.Navigable(url)
}

// refuse reports that v may not navigate to url.
func (w *window) refuse(v *view, url string) {
	w.report(v, driver.Event{Kind: driver.EventError, ID: v.id, Text: driver.RefusedNavigation(url),
		Navigation: &driver.WebNavigation{URL: url}})
}

// refuseLoad refuses the top level's load in progress, which goes to url: it marks the load failed, which webPolicyCallback ignores at its response, and has the page still shown post again. It leaves WebKit loading until then, as webkit_web_view_stop_loading would also end the requests of the page shown.
func (w *window) refuseLoad(v *view, url string) {
	wv := v.web
	wv.failed = true
	// The app's own load is refused with it, so the next navigation is not its.
	wv.ownNavigation, wv.ownStep = false, ""
	wv.aboutPending, wv.startPending, wv.uriPending = false, false, false
	wv.bridge.cancelNavigation()
	w.refuse(v, url)
}

// refusedAnywhere reports whether the config lets neither the top level nor a frame load url: WebConfig.Subresources, which holds frames, leaves it out too. The content rules made of them let every top-level document through, so without this a page confined to its subresources could send what it knows to any host by navigating there. It holds for a redirect too, which WebKit asks about as an action of its own before following it.
func (wv *web) refusedAnywhere(url string) bool {
	return !wv.navigable(url) && !wv.config.Subresources.Allows(url)
}

// refusedStep reports whether action, to url, which the config refuses, is a history step of the top level: one to an entry of the view's history, whose URI is always the top level's. WebKit has made the entry the current one by then, and undoes that when the step is refused. A page it kept in its cache would show again without a response to refuse.
func (wv *web) refusedStep(action uintptr, url string) bool {
	if wv.config.Navigable(url) || webkitNavigationActionGetType(action) != webkitBackForward {
		return false
	}
	item := webkitBackForwardListGetCurrentItem(webkitWebViewGetBackForwardList(wv.widget))
	return item != 0 && goString(webkitBackForwardListItemGetURI(item)) == url
}
