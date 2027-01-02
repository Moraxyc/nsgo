package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// WebView shows a web page in the platform's web view, which fills the view and takes its own pointer, wheel and keyboard input. Pages reach the app with window.nsgo.postMessage(data), which OnMessage and OnMessageFrom receive from the pages MessageOrigins allows; Ref.PostMessage dispatches a MessageEvent on the page's window. A view under DisplayNone since it was mounted loads nothing until it first shows, unless Ref.Reload loads it before; one hidden later keeps running, as RunInBackground says.
type WebView struct {
	// Source loads about:blank when neither Src nor HTML is set, clearing the previous page and reporting the usual load and navigation events.
	Source WebSource
	// The page loads again when SourceFunc's source changes.
	SourceFunc func() WebSource
	// InjectedJavaScript runs after each page loads, and
	// InjectedJavaScriptBeforeContent before each page's own scripts.
	InjectedJavaScript              string
	InjectedJavaScriptBeforeContent string
	// InjectedJavaScriptBeforeContentFunc, when set, gives the script before each page's own scripts in place of InjectedJavaScriptBeforeContent. When its script changes, the view loads its source again with the new script, as when SourceFunc's source changes, replacing the page it shows, one the user or Ref.Load navigated to included.
	InjectedJavaScriptBeforeContentFunc func() string
	// UserAgent replaces the platform's.
	UserAgent string
	// UserAgentSuffix is appended after a space to UserAgent, or to the platform's own user agent when UserAgent is empty, such as Version/26.0 Safari/605.1.15 for sites that want Safari's in WKWebView. Apple platforms add it to their own user agent only as the native view is first made, so changing it afterwards takes effect there only with UserAgent set. The web and mini programs ignore it, as they do UserAgent.
	UserAgentSuffix string
	// Headers are sent with the initial URL request where the platform
	// supports custom request headers. HTML sources do not make one.
	Headers map[string]string
	// Incognito keeps website data in memory for this view, apart from the app's other web views, on Apple platforms, Windows, Linux and HarmonyOS. Android has one cookie store and one set of website data per app, so there it only keeps the view from the HTTP cache, DOM storage and saved form data. It is read when the native view is first made; changing it afterwards has no effect.
	Incognito bool
	// DataStore names a persistent website data store (profile) kept apart from the app's default store and from every other name on macOS 14+, iOS 17+, Windows and Linux: cookies, localStorage, IndexedDB and caches survive restarts and are shared only by web views with the same DataStore. On macOS and Linux, a frame of another origin than its page keeps localStorage and IndexedDB only until the app quits, in the default store too, as WebKit holds a third party's storage in memory; iOS shares the engine, and is untested. Windows keeps a frame's as the page's. Such a frame can hand what it must keep to the page with window.parent.postMessage. Empty uses the app's default shared store, and Incognito takes precedence over DataStore. Check Env.HasIsolatedWebDataStore (or Env.WebViewCapabilities().IsolatedDataStore) before relying on named profiles: on Android, HarmonyOS, the web and Apple platforms before macOS 14 / iOS 17, setting a non-empty DataStore without Incognito fails closed, refusing to load the page and reporting OnError wrapping ErrWebDataStoreUnsupported (errors.ErrUnsupported) rather than silently sharing the default store. It is read when the native view is first made; changing it afterwards has no effect.
	DataStore string
	// Proxy routes this web view's network traffic through an HTTP, HTTPS or SOCKS5 proxy (such as WebProxy{URL: "socks5://127.0.0.1:1080"}) on macOS 14+, iOS 17+, Windows and Linux. Because these platforms attach proxy settings to the data store or network session, a proxy set with a DataStore applies to every view sharing that store (pass the same Proxy on each, as Windows reads it when the store's environment first starts); a proxy set without DataStore or Incognito uses an ephemeral store of its own so views on the default store stay direct. Apple's Network.framework always connects directly to loopback IP literals (127.0.0.1, ::1), while Windows and Linux route loopback addresses through the proxy unless listed in Bypass. Android, HarmonyOS, the web and Apple platforms before macOS 14 / iOS 17 cannot route a single view through a proxy and report OnError (wrapping errors.ErrUnsupported) without loading the page, as does an invalid proxy URL on any platform. It is read when the native view is first made; changing it afterwards has no effect.
	Proxy WebProxy
	// NoScroll keeps the user from scrolling the page; NoJavaScript keeps
	// pages from running scripts.
	NoScroll     bool
	NoJavaScript bool
	// NoKeyboardToolbar leaves out the bar with the previous and next field and Done that iOS puts over the keyboard of a page's fields, for a page with its own controls there, such as a composer. Other platforms have none. It is read when the view is made.
	NoKeyboardToolbar bool
	// Muted silences the entire web view on Windows, Linux and HarmonyOS, including frames and Web Audio. macOS 12 and iOS 15 or later suspend media playback until cleared. Other hosts keep their usual playback. The setting persists across navigations. MutedFunc updates it in place.
	Muted     bool
	MutedFunc func() bool
	// PinchZoom lets the user magnify the page with a pinch: a trackpad's on macOS, a touchpad's or a touch screen's on Windows, where it also allows Ctrl with the wheel or with + and -, as a touchpad's pinch reaches the page as Ctrl with the wheel, and a touch screen's on Android. Without it the page keeps its size on those platforms. iOS zooms as the page's viewport says, and WebKitGTK on Linux and the browser on the web keep their own handling, having no switch for it.
	PinchZoom bool
	// BackForwardGestures lets swipes go back and forward where the
	// platform has them (iOS, macOS trackpads).
	BackForwardGestures bool
	// Mobile shows the page as a phone sees it on Windows, macOS and Linux, for sites such as YouTube's Shorts that give their swipe-driven layout only to phones: the page gets a phone's user agent unless UserAgent is set, sees a touch screen without hover (navigator.maxTouchPoints, ontouchstart, and matchMedia's pointer: coarse and hover: none), and a drag with the mouse's primary button reaches it as a finger's touches, as does a wheel or trackpad scroll that nothing under it would scroll. Windows emulates Android Chrome through WebView2's DevTools protocol, as Chrome's device mode does, so stylesheets and native scrolling follow too. macOS, presenting iPhone Safari, and Linux, presenting Android Chrome, run a script before each page's own that makes the touch events, which pages see as untrusted, and pans what a drag the page leaves alone is over; stylesheets' media queries keep the desktop's pointer there. Phones, the web and mini programs show pages as they are.
	Mobile bool
	// Inspectable lets a release build's pages be opened in the engine's developer tools, as every other build's can be: Safari's Develop menu on macOS 13.3 and iOS 16.4 or later, Inspect in the page's own menu on Windows and Linux, and chrome://inspect on Android, where one such view makes every web view of the app inspectable. Leave it unset in what you ship: whoever has the device can then read and run scripts in the pages.
	Inspectable bool
	// RunInBackground keeps the page running while the view is out of sight, such as in a hidden window or under DisplayNone, on macOS 14 and iOS 17 or later. WebKit otherwise suspends a page, its timers and scripts included, minutes after it last showed, or seconds after it loaded when it never has. The page's timers still slow down, as in a browser's background tab. Windows, Linux, Android and the web do not suspend a page for its view being out of sight and ignore the setting, and no platform keeps a page going past the system suspending the whole app, as iOS does in the background. It is read when the native view is first made.
	RunInBackground bool
	// Media is what the pages may capture through getUserMedia:
	// WebMicrophone, WebCamera or both. The system still asks the user
	// for each device once, and a page asking for one Media leaves out is
	// refused. Packages declare their use: NSMicrophoneUsageDescription
	// and NSCameraUsageDescription in nsgo.yaml's apple.info, without
	// which Apple's platforms refuse the page, and RECORD_AUDIO and
	// CAMERA in android.permissions. It applies to the pages' next
	// requests, and on the web to the next page loaded. On the web only a
	// page of another site can capture: HTML loads in a sandbox without
	// an origin, where the browser refuses getUserMedia.
	Media WebMedia
	// Subresources, when set, are the only subresources the pages may load, refused by the platform as they start: scripts, stylesheets, images, fonts, media, fetch and XMLHttpRequest, WebSockets and frames, whatever page the view shows. The top-level page is not one; Access holds where it goes. An empty WebSubresources lets a page load nothing; nil keeps the platform's own behavior. It is read when the native view is first made, as Incognito is. Platforms differ in what they hold to it: Windows and Android always load data: and blob: URLs, which WebView2 and Android WebView raise no request for, and Android WebSockets (docs/architecture/native-views.md#subresources).
	Subresources *WebSubresources
	// AllowNavigation, when not nil, narrows for this view alone the hosts its pages may show and navigate to at the top level, the source and Ref.Load included, whose HTML loses a base URL it leaves out: patterns as Access.WebHosts writes them ("*", "*.example.com" or a host), which the platform holds the view to as it holds a scope's, intersected with what the scope's Access grants, never widening it. An empty list refuses every http and https page. Where Env.WebViewCapabilities().FilterNavigation is false, as on the web, a URL source of a view narrowed to anything but "*" fails closed with ErrWebRestrictionUnsupported. A pattern that does not read is dropped with a warning. Without an Access the view is held as a scope's would be with every page scheme allowed: about:, blob: and data: pages and the schemes the app serves load, and file: pages, which no host names, do not. Frames within a page are not held to it, but to Subresources. On Linux the request of a navigation it refuses can reach the host, whose page never shows, unless Subresources leaves the host out too, and a frame's download from a host it leaves out is refused. It is read as the view is made.
	AllowNavigation []string
	// PreserveState opts into checkpointing and restoring non-sensitive navigation history across native view detach and reattach on Android (such as Activity recreation). Ignored when Incognito is true; form inputs and private page data are never persisted, and a failed restore falls back to loading Source. Defaults to false.
	PreserveState bool
	// Class is Tailwind CSS classes, as View's.
	Class     string
	Style     Style
	StyleFunc func() Style

	// OnLoadStart, OnLoad and OnNavigationStateChange receive the page's
	// state as it starts loading, finishes and navigates.
	OnLoadStart func(WebNavigation)
	OnLoad      func(WebNavigation)
	// OnNavigationStateChange also reports same-document history and title changes, everywhere but on the web.
	OnNavigationStateChange func(WebNavigation)
	// OnOpenWindow receives a page's new-window request, everywhere but on the web. It may load the URL in this view or open it elsewhere. The platform creates no window, even without a callback, so window.open returns null to the page whatever the app does. On Android the page gets a window that closes at once, and without a callback a link to a new window opens in this view.
	OnOpenWindow func(WebWindowRequest)
	// OnFullScreenChange hears that a page put an element in full screen (Element.requestFullscreen, such as a video player's button), and that it left, by document.exitFullscreen, Escape or the system. The element covers the screen in a window of the engine's own on macOS and iOS. On Windows and Linux the app's window goes full screen while the element fills only the view, so make the view fill the window from true to false. On the web the browser shows it. On Android the element covers the activity's window with the system bars hidden, or the overlay the view is in, until the page, Back or Escape ends it, or the view hides, leaves or loses its process. HarmonyOS fills the view with the element and reports nothing.
	OnFullScreenChange func(full bool)
	// OnError receives a *WebError. A load cut short, by StopLoading, a new source, another navigation or a download it turned into, is no error. When the engine's process showing the page ends, as when the system reclaims its memory, on the platforms that report it ([web views](https://nsgo.dev/docs/web-views.md)), the error wraps ErrWebProcessGone, pending Evaluates end with it, and the view loads its page again, unless the process ended again before that page finished loading. Where the system lacks the engine, the error wraps ErrWebEngineMissing.
	OnError func(err error)
	// MessageOrigins are the origins whose pages reach OnMessage and OnMessageFrom, written as WebMessage.Origin is ("https://example.com"), or "*" for any. Without them only pages of the source's own origin do: Src's, or for HTML BaseURL's, and "null" for HTML without one. "null" is the origin of every page without one of its own, a data: URL a frame sent the view to as much as the source's HTML, so "null", by default or listed, lets in only the source's page; "*" lets in every page. Only the page posts, never a frame in it, on every platform; a frame reaches the app through the page, with window.parent.postMessage, whose event tells the page the frame's origin.
	MessageOrigins []string
	// OnMessage receives what the page posted, as a string, and OnMessageFrom with the origin of the page that posted it.
	OnMessage     func(data string)
	OnMessageFrom func(WebMessage)
	// OnDownloadStart runs before a download's body is written, on Apple
	// platforms (WKWebView), Windows (WebView2), Linux (WebKitGTK) and Android. Call
	// decide with an absolute file path to write the download there (staged
	// beside the destination and atomically renamed on completion), or "" to
	// cancel it before writing the body. decide may be called asynchronously
	// (such as from Scope.ChooseSaveDestination on Apple and Windows), at most
	// once; later calls do nothing, and abandoning decide or unmounting the
	// view cancels the download. On Linux, WebKitGTK's decide-destination
	// signal is synchronous with a bounded wait, so decide programmatically or
	// cancel and hand off to Scope.ChooseSaveDestination and Scope.Download.
	// On Android decide may take as long as it likes, and names a file in the app's own storage, as ChooseSaveDestination answers none there.
	// When OnDownloadStart is set, downloads never auto-save into the app's
	// data directory; OnDownload still observes accepted transfers.
	OnDownloadStart func(WebDownloadRequest, func(path string))
	// OnDownload follows what the page downloads, which only a web view
	// with one saves, to downloads/<id>/ in the app's data directory:
	// files WebKit cannot show and links that ask for a download, on
	// Apple platforms, Linux, Windows and Android.
	OnDownload func(WebDownload)
	OnLayout   func(Bounds)
	Ref        *Ref
	Label      string
	LabelFunc  func() string
	TestID     string
}

// Render implements Node.
func (w WebView) Render(*Scope) Node { return w }

func (w WebView) mountIn(t *Tree, cx *Scope, parent *node) { t.mountWebView(cx, parent, w) }

// WebSrc returns the source loading the page at url.
func WebSrc(url string) WebSource { return WebSource{Src: url} }

// WebHTML returns the source showing html, with relative links resolved
// against baseURL ("" for none).
func WebHTML(html, baseURL string) WebSource { return WebSource{HTML: html, BaseURL: baseURL} }

// WebMessage is what a web view's page posted, and the page's origin: scheme://host, with the port when it is not the scheme's own, in lower case ("https://example.com", "app://bundle"), "file://" for a file and "null" for a page without an origin of its own, such as HTML without a base URL.
type WebMessage struct {
	Data   string
	Origin string
}

// WebWindowRequest is a page's request to open a URL in a new window.
// UserInitiated reports when the platform associates it with user input.
type WebWindowRequest = driver.WebWindowRequest

// WebError is a page that failed to load, a navigation the platform refused,
// or a web content process that ended (wrapping ErrWebProcessGone); URL is the
// page's, when known.
type WebError struct {
	URL     string
	Message string
	// Domain and Code are the platform's: NSError's domain and code on Apple platforms, the GError domain's name and its code on Linux, COREWEBVIEW2_WEB_ERROR_STATUS and its value, or HRESULT and the HRESULT of a navigation WebView2 refused, on Windows, and android.webkit.WebViewClient and WebResourceError's error code on Android. Both are empty for a source or navigation Access refused or when the platform has no web view host.
	Domain string
	Code   int
	// Err is the underlying error when one applies, such as ErrWebProcessGone when the renderer process ended, ErrWebEngineMissing when the system has none, errors.ErrUnsupported on targets without a web view host, or ErrWebDataStoreUnsupported / ErrWebRestrictionUnsupported when a requested boundary is unavailable.
	Err error
	// Certificate is the server's certificate, in DER form, when the page failed to load because the platform does not trust it, as with a self-signed one on macOS, iOS, Linux and Windows. Show the user its fingerprint, and hand it to Ref.TrustCertificate to load the page all the same. It is empty for other failures and on other platforms.
	Certificate []byte
}

func (e *WebError) Error() string { return e.Message }

func (e *WebError) Unwrap() error { return e.Err }

type webNode struct {
	config                      driver.WebConfig
	sent                        driver.WebConfig
	loadStart, load, navigation func(WebNavigation)
	loadError                   func(error)
	openWindow                  func(WebWindowRequest)
	fullScreen                  func(bool)
	message                     func(string)
	messageFrom                 func(WebMessage)
	downloadStart               func(WebDownloadRequest, func(path string))
	download                    func(WebDownload)
	// pendingDownloads are undecided OnDownloadStart requests, keyed by download ID.
	pendingDownloads map[string]*webPendingDownload
	// origins are MessageOrigins, as WebOrigin writes them; dropped is whether a message they refused was logged.
	origins []string
	dropped bool
	// refused is the source Access refused last.
	refused string
	// capRefused is the capability refusal key reported last, so repeated
	// commits do not re-emit the same unsupported error. blocked and blockErr
	// record when the current configuration is held closed by a missing
	// platform capability.
	capRefused string
	blocked    bool
	blockErr   error
	// evals are the Evaluates waiting for their pages' answers, by the
	// marker their answers start with.
	evals   map[string]*webEval
	evalSeq uint64
	// retiredEvals remembers markers of recently timed-out, cancelled or
	// navigated-away evaluations so late page replies are swallowed rather
	// than leaked to OnMessage or OnMessageFrom.
	retiredEvals []string
	// finds are the Finds the web view has not answered yet, by request, oldest first.
	finds []uint32
	// held is the button Ref.SendInput's last WebDown pressed and no WebUp has released.
	held MouseButton
	// hosts are AllowNavigation's patterns, nil when it is not set.
	hosts []string
}

// navigationHosts are the hosts a page of wn's may navigate to under a, space-separated: a's WebHosts, narrowed by AllowNavigation.
func (wn *webNode) navigationHosts(a Access) string {
	hosts := a.WebHosts()
	if wn.hosts != nil {
		hosts = driver.IntersectHosts(hosts, wn.hosts)
	}
	return strings.Join(hosts, " ")
}

// narrowedOut reports whether AllowNavigation keeps wn from starting the app's own load of rawURL under c, its config narrowed: one SourceNavigable refuses, which a URL that does not parse and a file: one are. Core asks it itself, so the app hears AccessDenied; the backends ask again.
func (wn *webNode) narrowedOut(c *driver.WebConfig, rawURL string) bool {
	return wn.hosts != nil && rawURL != "" && !c.SourceNavigable(rawURL)
}

// narrowWeb empties c's source when AllowNavigation leaves it out, as an Access refusing it would, reporting OnError once for each source refused, and drops a base URL it leaves out, as an Access does.
func (t *Tree) narrowWeb(n *node, c *driver.WebConfig) {
	wn := n.web
	if wn.narrowedOut(c, c.Source.BaseURL) {
		c.Source.BaseURL = ""
	}
	src := c.Source.Src
	if !wn.narrowedOut(c, src) {
		return
	}
	c.Source.Src = ""
	if t.checking || wn.refused == src {
		return
	}
	wn.refused = src
	t.reportWebError(n, narrowedError(src))
}

// narrowedError is the OnError of a load AllowNavigation refuses, which wraps AccessDenied.
func narrowedError(src string) *WebError {
	return &WebError{URL: src, Message: fmt.Sprintf("nsgo: WebView.AllowNavigation leaves out %q", src), Err: AccessDenied(AccessWebView, src)}
}

// allowNavigation is patterns, as AllowNavigation writes them, in lower case and without the ones that do not read, never nil.
func allowNavigation(patterns []string) []string {
	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		// "*" stands alone: the trailing dot is trimmed only from a pattern that is not, so "*." does not read as it.
		wild := p == "*"
		host := strings.ToLower(strings.TrimSuffix(p, "."))
		rest := strings.TrimPrefix(host, "*.")
		if !wild && (rest == "" || strings.ContainsAny(rest, "* \t\n\r/\\@?#")) {
			logging.Warnf("nsgo: WebView.AllowNavigation: %q is no host pattern, such as example.com or *.example.com", p)
			continue
		}
		out = append(out, host)
	}
	return out
}

// cloneSubresources copies p, so the app changing its slices later changes nothing the platform holds.
func cloneSubresources(p *WebSubresources) *WebSubresources {
	if p == nil {
		return nil
	}
	return &WebSubresources{Hosts: slices.Clone(p.Hosts), Schemes: slices.Clone(p.Schemes)}
}

func cloneWebHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	return maps.Clone(headers)
}

func (t *Tree) mountWebView(cx *Scope, parent *node, w WebView) {
	t.enableWebView()
	t.webDispatch = (*Tree).dispatchWeb
	t.webClose = (*Tree).closeWeb
	n := t.newNode(driver.KindWeb, parent, cx)
	t.setClasses(n, w.Class)
	t.bindStyle(cx, n, w.Style, w.StyleFunc)
	t.setRef(n, w.Ref)
	n.setHandlers(handlers{layout: w.OnLayout})
	n.setProps(driver.ViewProps{Label: w.Label, TestID: w.TestID})
	if w.LabelFunc != nil {
		t.bindAccessibilityText(cx, n, &n.ownProps().Label, w.LabelFunc)
	}
	n.ownExtra().web = &webNode{
		config: driver.WebConfig{Source: w.Source, InjectedJavaScript: w.InjectedJavaScript,
			InjectedJavaScriptBeforeContent: w.InjectedJavaScriptBeforeContent, UserAgent: w.UserAgent, UserAgentSuffix: w.UserAgentSuffix,
			Headers: cloneWebHeaders(w.Headers), Incognito: w.Incognito, DataStore: w.DataStore, Proxy: w.Proxy.Clone(),
			SchemeHandlers: webSchemesOf(cx),
			NoScroll:       w.NoScroll, NoJavaScript: w.NoJavaScript, NoKeyboardToolbar: w.NoKeyboardToolbar, PinchZoom: w.PinchZoom, BackForwardGestures: w.BackForwardGestures,
			Mobile: w.Mobile, Inspectable: w.Inspectable || inspectWebViews, RunInBackground: w.RunInBackground,
			Media: w.Media, Muted: w.Muted, Subresources: cloneSubresources(w.Subresources), PreserveState: w.PreserveState},
		loadStart: w.OnLoadStart, load: w.OnLoad, navigation: w.OnNavigationStateChange,
		loadError: w.OnError, openWindow: w.OnOpenWindow, fullScreen: w.OnFullScreenChange, message: w.OnMessage, messageFrom: w.OnMessageFrom,
		downloadStart: w.OnDownloadStart, download: w.OnDownload,
		origins: messageOrigins(w.MessageOrigins),
	}
	if w.AllowNavigation != nil {
		wn := n.web
		wn.hosts = allowNavigation(w.AllowNavigation)
		wn.config.Restricted, wn.config.Hosts, wn.config.Schemes = true, strings.Join(wn.hosts, " "), strings.Join(driver.PageSchemes, " ")
	}
	if w.OnDownloadStart != nil {
		n.web.config.DownloadStart = true
	} else if w.OnDownload != nil && cx.rt.dataDir != "" {
		n.web.config.DownloadDir = filepath.Join(cx.rt.dataDir, "downloads")
	}
	if w.SourceFunc != nil {
		cx.renderEffect(func() {
			if src := w.SourceFunc(); src != n.web.config.Source {
				n.web.config.Source = src
				t.touch(n)
			}
		})
	}
	if f := w.InjectedJavaScriptBeforeContentFunc; f != nil {
		cx.renderEffect(func() {
			if script := f(); script != n.web.config.InjectedJavaScriptBeforeContent {
				n.web.config.InjectedJavaScriptBeforeContent = script
				t.touch(n)
			}
		})
	}
	if f := w.MutedFunc; f != nil {
		cx.renderEffect(func() {
			if muted := f(); muted != n.web.config.Muted {
				n.web.config.Muted = muted
				t.touch(n)
			}
		})
	}
}

// messageOrigins returns origins as WebOrigin writes them, leaving out, with a log, what is no origin, so that "example.com" does not allow every page without an origin, as WebOrigin's "null" would. A list left with none keeps the default, the source's origin.
func messageOrigins(origins []string) []string {
	var out []string
	for _, o := range origins {
		switch w := driver.WebOrigin(o); {
		case o == "*" || o == "null":
			out = append(out, o)
		case w == "null":
			logging.Warnf("nsgo: WebView.MessageOrigins: %q is no origin, such as https://example.com", o)
		default:
			out = append(out, w)
		}
	}
	return out
}

// allows reports whether a message ev reports reaches the app: one the page's top frame posted, from an origin MessageOrigins allows, or without them the origin of the source the platform loaded.
func (wn *webNode) allows(ev driver.Event) bool {
	if !ev.MainFrame || ev.Origin == "" {
		return false
	}
	if slices.Contains(wn.origins, "*") {
		return true
	}
	// Every page without an origin of its own has "null", the source's HTML without a base URL as much as a data: URL a frame sent the view to, so the page's URL tells them apart.
	if ev.Origin == "null" && !wn.sent.Source.Shows(ev.URL) {
		return false
	}
	if wn.origins == nil {
		return ev.Origin == wn.sent.Source.Origin()
	}
	return slices.Contains(wn.origins, ev.Origin)
}

// restrictWeb holds c to the Access of n's owner: a source it refuses
// shows nothing, the platform refuses navigations to hosts it does not
// allow and the devices it does not grant, and nothing is downloaded.
func (t *Tree) restrictWeb(n *node, c *driver.WebConfig) {
	a := accessOf(n.owner)
	if a == nil {
		return
	}
	wn := n.web
	report := func(err error) {
		if wn.loadError != nil {
			wn.loadError(&WebError{URL: c.Source.Src, Message: err.Error()})
		}
	}
	t.refuseSource(n, AccessWebView, &c.Source.Src, &wn.refused, report)
	if c.Source.BaseURL != "" {
		if canon, err := resolveSource(n.owner, AccessWebView, c.Source.BaseURL); err != nil {
			c.Source.BaseURL = ""
		} else {
			c.Source.BaseURL = canon
		}
	}
	c.Restricted, c.Hosts, c.Schemes, c.DownloadDir, c.DownloadStart = true, wn.navigationHosts(a), strings.Join(webSchemes(a), " "), "", false
	for _, m := range webMediaNames {
		if c.Media&m.media != 0 && !a.Allows(AccessRequest{Permission: AccessWebView, Resource: m.name, Method: AccessMedia}) {
			c.Media &^= m.media
			// The refusal is logged once per device, under a key of its own beside the services'.
			key := service(AccessMedia + m.name)
			if !t.rt.refusals[key] {
				if t.rt.refusals == nil {
					t.rt.refusals = map[service]bool{}
				}
				t.rt.refusals[key] = true
				logging.Warnf("nsgo: a web view's %s needs the %q capability's media", m.name, AccessWebView)
			}
		}
	}
}

// WebMedia is the devices a web view's pages may capture (WebView.Media).
type WebMedia = driver.WebMedia

const (
	WebMicrophone = driver.WebMicrophone
	WebCamera     = driver.WebCamera
)

// webMediaNames are the devices by their names in AccessRequest.Resource.
var webMediaNames = [...]struct {
	media WebMedia
	name  string
}{{WebMicrophone, "microphone"}, {WebCamera, "camera"}}

// How far a WebDownload got.
const (
	WebDownloadStarted  = driver.WebDownloadStarted
	WebDownloadFinished = driver.WebDownloadFinished
	WebDownloadFailed   = driver.WebDownloadFailed
)

// dispatchWeb handles a web view's events.
func (t *Tree) dispatchWeb(n *node, ev driver.Event) {
	wn := n.web
	var nav WebNavigation
	if ev.Navigation != nil {
		nav = *ev.Navigation
		// Chromium's web views, WebView2 and Android's WebView, name an untitled about:blank page by its URL, where WebKit and browsers give it no title; an empty source reports no title on every backend.
		if nav.URL == "about:blank" && nav.Title == "about:blank" {
			nav.Title = ""
		}
	}
	call := func(fn func(WebNavigation)) {
		if fn != nil {
			t.within(n.owner, func() { fn(nav) })
		}
	}
	switch ev.Kind {
	case driver.EventLoadStart:
		// The page that would answer is going.
		t.endEvals(n, ErrWebPageLeft)
		call(wn.loadStart)
	case driver.EventLoad:
		call(wn.load)
	case driver.EventNavigationStateChange:
		call(wn.navigation)
	case driver.EventWebOpenWindow:
		if r, ok := ev.Data.(WebWindowRequest); ok && wn.openWindow != nil {
			t.within(n.owner, func() { wn.openWindow(r) })
		}
	case driver.EventWebFullScreen:
		if wn.fullScreen != nil {
			t.within(n.owner, func() { wn.fullScreen(ev.Finished) })
		}
	case driver.EventError:
		failure := driver.WebFailure{}
		switch f := ev.Data.(type) {
		case *driver.WebFailure:
			if f != nil {
				failure = *f
			}
		case driver.WebFailure:
			failure = f
		}
		if errors.Is(failure.Err, driver.ErrWebProcessGone) {
			// The page that would answer is gone.
			t.endEvals(n, ErrWebProcessGone)
			t.endFinds(n, ErrWebProcessGone)
		}
		if wn.loadError != nil {
			errVal := failure.Err
			if ev.Text == driver.NoWebDataStore {
				errVal = ErrWebDataStoreUnsupported
			}
			t.within(n.owner, func() {
				wn.loadError(&WebError{URL: nav.URL, Message: ev.Text, Domain: failure.Domain, Code: failure.Code, Err: errVal, Certificate: failure.Certificate})
			})
		}
	case driver.EventDownload:
		if d, ok := ev.Data.(*WebDownload); ok && wn.download != nil {
			t.within(n.owner, func() { wn.download(*d) })
		}
	case driver.EventWebDownloadStart:
		var req WebDownloadRequest
		switch r := ev.Data.(type) {
		case *WebDownloadRequest:
			if r != nil {
				req = *r
			}
		case WebDownloadRequest:
			req = r
		default:
			return
		}
		t.startWebDownload(n, req)
	case driver.EventMessage:
		if t.answerEval(n, ev.Text) {
			return
		}
		if !wn.allows(ev) {
			if !wn.dropped {
				wn.dropped = true
				from := "a frame of the page"
				if ev.MainFrame {
					from = "a page of " + ev.Origin
				}
				logging.Warnf("nsgo: a web view dropped a message from %s, which its MessageOrigins do not allow", from)
			}
			return
		}
		if wn.message != nil {
			t.within(n.owner, func() { wn.message(ev.Text) })
		}
		if wn.messageFrom != nil {
			t.within(n.owner, func() { wn.messageFrom(WebMessage{Data: ev.Text, Origin: ev.Origin}) })
		}
	}
}

// webEvents is what a web view reports.
func (wn *webNode) events() driver.EventMask {
	var m driver.EventMask
	bit := func(k driver.EventKind, on bool) {
		if on {
			m |= 1 << k
		}
	}
	bit(driver.EventLoadStart, wn.loadStart != nil || len(wn.evals) > 0)
	bit(driver.EventLoad, wn.load != nil)
	bit(driver.EventNavigationStateChange, wn.navigation != nil)
	bit(driver.EventError, wn.loadError != nil || len(wn.evals) > 0 || len(wn.finds) > 0)
	bit(driver.EventMessage, wn.message != nil || wn.messageFrom != nil || len(wn.evals) > 0)
	bit(driver.EventDownload, wn.download != nil)
	bit(driver.EventWebOpenWindow, wn.openWindow != nil)
	bit(driver.EventWebFullScreen, wn.fullScreen != nil)
	return m
}

// webCommand sends c to the web view r names.
func (r *Ref) webCommand(c driver.WebCommand, value string) {
	if r.n == nil || r.n.deleted || r.n.web == nil {
		return
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemWebCommand, ID: r.n.id, WebCommand: c, Value: value})
	r.t.changed = true
}

// Load loads src in the web view, as a new Source would, even when it is the source the view already shows: the page loads with the view's Headers, and a source Access refuses reaches OnError and loads nothing. It navigates the view, as a link does, and leaves the source alone: Source or SourceFunc's next change loads again, a change to the scripts or headers loads the source again, and messages come by default from the source's origin, not src's.
func (r *Ref) Load(src WebSource) {
	if r.n == nil || r.n.deleted || r.n.web == nil {
		return
	}
	wn := r.n.web
	if r.t.rt.restricted {
		url := src.Src
		report := func(err error) {
			if wn.loadError != nil {
				wn.loadError(&WebError{URL: url, Message: err.Error()})
			}
		}
		var refused string
		r.t.refuseSource(r.n, AccessWebView, &src.Src, &refused, report)
		if refused != "" {
			return
		}
		if src.BaseURL != "" {
			if canon, err := resolveSource(r.n.owner, AccessWebView, src.BaseURL); err != nil {
				src.BaseURL = ""
			} else {
				src.BaseURL = canon
			}
		}
	}
	src = driver.ResolveWebSource(src)
	eff := wn.config
	if r.t.rt.restricted {
		if a := accessOf(r.n.owner); a != nil {
			eff.Restricted = true
			eff.Hosts = wn.navigationHosts(a)
			eff.Schemes = strings.Join(webSchemes(a), " ")
		}
	}
	if wn.narrowedOut(&eff, src.BaseURL) {
		src.BaseURL = ""
	}
	if wn.narrowedOut(&eff, src.Src) {
		r.t.reportWebError(r.n, narrowedError(src.Src))
		return
	}
	if _, webErr := webCapabilityError(r.n.owner.Env(), &eff, src); webErr != nil {
		r.t.endEvals(r.n, webErr)
		r.t.reportWebError(r.n, webErr)
		return
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemWebCommand, ID: r.n.id,
		WebCommand: driver.WebLoad, Payload: &src})
	r.t.changed = true
}

// TrustCertificate has the web view accept certificate, the DER form WebError.Certificate has, from host, a host name or an IP address without a port, although the platform does not trust it. Any other certificate of that host, and that certificate from another host, stay refused. It loads nothing itself: call Reload or Load next. Nothing is kept on disk, but the system's web engine shares the decision: every view with the same DataStore, and on Linux every view of the app, accepts the certificate until the app quits, so do not offer it as a choice for one view. Platforms that leave WebError.Certificate empty ignore it.
//
// Accepting a certificate the platform refuses gives up what protects the page from a server in between, so ask the user first, naming the host and the certificate's fingerprint.
func (r *Ref) TrustCertificate(host string, certificate []byte) {
	if r.n == nil || r.n.deleted || r.n.web == nil || host == "" || len(certificate) == 0 {
		return
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemWebCommand, ID: r.n.id, WebCommand: driver.WebTrustCertificate,
		Payload: &driver.WebTrust{Host: driver.WebTrustHost(host), Certificate: slices.Clone(certificate)}})
	r.t.changed = true
}

// Reload loads the web view's page again, or for the first time for a view that is not made yet, such as one hidden since it was mounted. On native targets, reloading the page of the app's own source is not held to AccessWebSchemes.
func (r *Ref) Reload() { r.webCommand(driver.WebReload, "") }

// GoBack goes back in the web view's history. On native targets, going back to the page of the app's own source is not held to AccessWebSchemes.
func (r *Ref) GoBack() { r.webCommand(driver.WebGoBack, "") }

// GoForward goes forward in the web view's history. On native targets, going forward to the page of the app's own source is not held to AccessWebSchemes.
func (r *Ref) GoForward() { r.webCommand(driver.WebGoForward, "") }

// StopLoading stops the web view's page loading.
func (r *Ref) StopLoading() { r.webCommand(driver.WebStopLoading, "") }

// PostMessage dispatches a MessageEvent carrying data on the web view's
// page.
func (r *Ref) PostMessage(data string) { r.webCommand(driver.WebPostMessage, data) }

// InjectJavaScript runs script in the web view's page.
func (r *Ref) InjectJavaScript(script string) { r.webCommand(driver.WebInjectJavaScript, script) }

// SendInput gives the web view's page input as the user's own, whose events are trusted and carry user activation, which no script the page runs can make: a click, typed text, a key, a move of the pointer, a press or release of a button, or the wheel. It takes the keyboard focus first. A move between WebDown and WebUp with no Button of its own holds the button pressed, dragging, and a WebUp with none releases it. It does nothing where Env.CanSendInput is false, and logs and drops input Env.CanSendWebInput refuses.
func (r *Ref) SendInput(in WebInput) {
	if r.n == nil || r.n.deleted || r.n.web == nil {
		return
	}
	if r.t.rt.restricted && refusal(accessOf(r.n.owner), AccessRequest{Permission: AccessWebView, Method: AccessInput}) != nil {
		logging.Warnf("nsgo: a web view's trusted input needs the %q capability's input", AccessWebView)
		return
	}
	env := r.n.owner.Env()
	if !Untracked(r.n.owner, env.CanSendInput) {
		return
	}
	web := r.n.web
	if (in.Kind == WebInputMove || in.Kind == WebInputUp) && in.Button == MouseButtonNone {
		in.Button = web.held
	}
	if !Untracked(r.n.owner, func() bool { return env.CanSendWebInput(in) }) {
		logging.Warnf("nsgo: this platform's web views take no such trusted input: %+v", in)
		return
	}
	switch in.Kind {
	case WebInputDown:
		web.held = max(in.Button, MouseButtonLeft)
	case WebInputUp:
		web.held = MouseButtonNone
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemWebCommand, ID: r.n.id, WebCommand: driver.WebSendInput, Payload: &in})
	r.t.changed = true
}

// WebClick is a primary click at x, y in CSS pixels from the page's viewport, as getBoundingClientRect reports them. Set its Button for another button's, its Clicks to 2 for a double click and its Modifiers for the keys held.
func WebClick(x, y Points) WebInput {
	return WebInput{Kind: driver.WebInputClick, Point: Point{X: x, Y: y}}
}

// WebText types text into what has the page's focus.
func WebText(text string) WebInput { return WebInput{Kind: driver.WebInputText, Text: text} }

// WebKey presses key, as KeyboardEvent.key names it: a character, or Enter, Tab, Escape, Backspace, Delete, ArrowLeft, ArrowRight, ArrowUp, ArrowDown, Home, End, PageUp, PageDown or F1 to F12. Set its Modifiers for the keys held, such as Platform and "a" to select all.
func WebKey(key string) WebInput { return WebInput{Kind: driver.WebInputKey, Key: key} }

// WebMove moves the pointer to x, y in the page's CSS pixels, hovering, or dragging between WebDown and WebUp.
func WebMove(x, y Points) WebInput {
	return WebInput{Kind: driver.WebInputMove, Point: Point{X: x, Y: y}}
}

// WebDown presses the primary button at x, y in the page's CSS pixels, starting a drag that WebUp ends; set its Button for another.
func WebDown(x, y Points) WebInput {
	return WebInput{Kind: driver.WebInputDown, Point: Point{X: x, Y: y}}
}

// WebUp releases the button WebDown pressed, or the primary one, at x, y in the page's CSS pixels; set its Button for another.
func WebUp(x, y Points) WebInput {
	return WebInput{Kind: driver.WebInputUp, Point: Point{X: x, Y: y}}
}

// WebWheel turns the wheel at x, y by dx, dy CSS pixels, as WheelEvent.deltaX and deltaY report them: positive scrolls right and down.
func WebWheel(x, y, dx, dy Points) WebInput {
	return WebInput{Kind: driver.WebInputWheel, Point: Point{X: x, Y: y}, Delta: Point{X: dx, Y: dy}}
}

// WebEvaluateTimeout is how long Ref.Evaluate waits for a script to answer
// when no context deadline is provided.
const WebEvaluateTimeout = 30 * time.Second

var (
	// ErrWebPageLeft ends a pending Ref.Evaluate when the web view navigates away
	// before the script answers.
	ErrWebPageLeft = errors.New("nsgo: the web view's page left before it answered")

	// ErrWebViewClosed ends a pending Ref.Evaluate or Ref.Find when the web view is unmounted
	// or closed before it answers, or when either is called on an
	// unmounted or closed ref.
	ErrWebViewClosed = errors.New("nsgo: the web view closed before it answered")

	// ErrWebEvaluateTimeout ends a pending Ref.Evaluate when the script does not
	// answer within WebEvaluateTimeout. It matches context.DeadlineExceeded via
	// errors.Is.
	ErrWebEvaluateTimeout error = fmt.Errorf("nsgo: the web view script did not answer in time: %w", context.DeadlineExceeded)

	// ErrWebDataStoreUnsupported reports that the active target cannot isolate
	// named WebView.DataStore profiles or named-store website data operations.
	// It carries CodeUnavailable and matches errors.ErrUnsupported via errors.Is.
	ErrWebDataStoreUnsupported error = &Error{
		Code:    CodeUnavailable,
		Message: driver.NoWebDataStore,
		Err:     errors.ErrUnsupported,
	}

	// ErrWebRestrictionUnsupported reports that the active target cannot
	// enforce a requested WebView security restriction (such as custom URL
	// scheme handlers, subresource restrictions on an external URL, per-view
	// proxies, or restricted navigation filtering on external URLs on the web).
	// It carries CodeUnavailable and matches errors.ErrUnsupported via errors.Is.
	ErrWebRestrictionUnsupported error = &Error{
		Code:    CodeUnavailable,
		Message: "nsgo: this platform cannot enforce the requested web view restriction",
		Err:     errors.ErrUnsupported,
	}

	// ErrWebProcessGone is wrapped by the *WebError OnError receives when the engine's process showing the page ended: it crashed, or the system ended it to reclaim memory, as iOS does to background apps' web views. It also ends a pending Ref.Evaluate.
	ErrWebProcessGone = driver.ErrWebProcessGone

	// ErrWebEngineMissing is wrapped by the *WebError OnError receives, once as the view is made, when the system lacks the engine that shows pages, which the user can install or enable: the WebView2 Runtime on Windows, WebKitGTK 6.0 on Linux or the WebView provider on Android, where a view made anew after its process ended may report it too. The view shows a placeholder until the app starts again with the engine there.
	ErrWebEngineMissing = driver.ErrWebEngineMissing

	errWebNoJS = errors.New("nsgo: the web view runs no JavaScript")
)

// evalMarker starts a page's answer to an Evaluate, before its random
// key, so no message of the page's own is taken for one. It is plain text:
// a platform's bridge may read the message as a C string.
const evalMarker = "nsgo-evaluate:"

const maxRetiredEvals = 64

type webEval struct {
	t      *Tree
	n      *node
	marker string
	seq    uint64
	done   func(json string, err error)
	// decode keeps driver.WebEvaluateAnswer referenced only from Evaluate paths,
	// so encoding/json links only into apps that call Ref.Evaluate/EvaluateContext.
	decode func(string) (string, error)

	settled atomic.Bool

	mu        sync.Mutex
	stopTimer func() bool
	stopCtx   func() bool
}

func (e *webEval) setStopTimer(stop func() bool) {
	e.mu.Lock()
	if e.settled.Load() {
		e.mu.Unlock()
		if stop != nil {
			stop()
		}
		return
	}
	e.stopTimer = stop
	e.mu.Unlock()
}

func (e *webEval) setStopCtx(stop func() bool) {
	e.mu.Lock()
	if e.settled.Load() {
		e.mu.Unlock()
		if stop != nil {
			stop()
		}
		return
	}
	e.stopCtx = stop
	e.mu.Unlock()
}

func (e *webEval) stopWatchers() {
	e.mu.Lock()
	stopTimer, stopCtx := e.stopTimer, e.stopCtx
	e.stopTimer, e.stopCtx = nil, nil
	e.mu.Unlock()
	if stopTimer != nil {
		stopTimer()
	}
	if stopCtx != nil {
		stopCtx()
	}
}

// failAsync settles e with err on the engine's goroutine from a timer,
// context watcher or deferred commit path.
func (e *webEval) failAsync(err error) {
	if e.settled.Load() {
		return
	}
	rt := e.t.rt
	if rt != nil && rt.post != nil {
		rt.post(func() { e.finish("", err) })
		return
	}
	e.finish("", err)
}

// finish settles e on the engine's goroutine, invoking done at most once.
func (e *webEval) finish(raw string, err error) {
	if !e.settled.CompareAndSwap(false, true) {
		return
	}
	e.stopWatchers()
	n, wn := e.n, e.n.web
	if wn != nil {
		if wn.evals != nil {
			if cur, ok := wn.evals[e.marker]; ok && cur == e {
				delete(wn.evals, e.marker)
				if len(wn.evals) == 0 {
					wn.evals = nil
					if !n.deleted {
						e.t.touch(n)
					}
				}
			}
		}
		if err != nil && !n.deleted {
			wn.retireEval(e.marker)
		}
	}
	if err == nil && e.decode != nil {
		raw, err = e.decode(raw)
	}
	owner := n.owner
	if owner == nil || owner.Disposed() {
		owner = e.t.root
	}
	done := e.done
	e.done = nil
	e.t.within(owner, func() { done(raw, err) })
}

func (wn *webNode) retireEval(marker string) {
	if len(wn.retiredEvals) >= maxRetiredEvals {
		copy(wn.retiredEvals, wn.retiredEvals[1:])
		wn.retiredEvals[len(wn.retiredEvals)-1] = marker
		return
	}
	wn.retiredEvals = append(wn.retiredEvals, marker)
}

func (wn *webNode) consumeRetiredEval(marker string) bool {
	if i := slices.Index(wn.retiredEvals, marker); i >= 0 {
		wn.retiredEvals = slices.Delete(wn.retiredEvals, i, i+1)
		return true
	}
	return false
}

// Evaluate runs script in the web view's page, as an expression, and calls done exactly once on the engine's goroutine with its result as JSON or an error: a promise it returns is awaited, undefined is null, and what JSON cannot hold (a function, a cycle) is an error, as is what does not parse as an expression, such as statements, which go in a function: (() => { ... })(). The page's Content Security Policy does not hold the script back, except on the web, where a page that allows neither eval nor inline scripts refuses it. The answer comes through the page's channel to the app, as OnMessage's, on every backend with web views.
//
// Evaluate settles with an error if the target lacks web views (errors.ErrUnsupported), if NoJavaScript is set, if the page navigates away (ErrWebPageLeft), if the web view closes or unmounts (ErrWebViewClosed), or if no answer arrives within WebEvaluateTimeout (ErrWebEvaluateTimeout). Use EvaluateContext for explicit cancellation or a custom deadline.
func (r *Ref) Evaluate(script string, done func(json string, err error)) {
	r.EvaluateContext(context.Background(), script, done)
}

// EvaluateContext is Evaluate bounded by ctx. When ctx is cancelled or its
// deadline expires before the page answers, done is called once with ctx.Err()
// and any late reply is ignored. When ctx has no deadline, WebEvaluateTimeout
// bounds the wait so a vanished bridge or never-resolving Promise cannot hang
// indefinitely.
func (r *Ref) EvaluateContext(ctx context.Context, script string, done func(json string, err error)) {
	if done == nil {
		return
	}
	if r == nil || r.n == nil || r.n.deleted {
		done("", ErrWebViewClosed)
		return
	}
	if r.n.web == nil {
		done("", errors.New("nsgo: Evaluate on no web view"))
		return
	}
	n, wn := r.n, r.n.web
	if n.owner == nil || n.owner.Disposed() {
		done("", ErrWebViewClosed)
		return
	}
	if ctx != nil && ctx.Err() != nil {
		done("", ctx.Err())
		return
	}
	if wn.config.NoJavaScript {
		done("", errWebNoJS)
		return
	}
	if wn.blocked && wn.blockErr != nil {
		done("", wn.blockErr)
		return
	}
	if !Untracked(n.owner, n.owner.Env().HasWebView) {
		done("", fmt.Errorf("nsgo: web views are not supported on this platform: %w", errors.ErrUnsupported))
		return
	}

	marker := fmt.Sprintf("%s%016x%016x:", evalMarker, rand.Uint64(), rand.Uint64())
	wn.evalSeq++
	ev := &webEval{
		t:      r.t,
		n:      n,
		marker: marker,
		seq:    wn.evalSeq,
		done:   done,
		decode: driver.WebEvaluateAnswer,
	}
	if wn.evals == nil {
		wn.evals = map[string]*webEval{}
		r.t.touch(n)
	}
	wn.evals[marker] = ev

	hasDeadline := false
	if ctx != nil {
		_, hasDeadline = ctx.Deadline()
		if ctx.Done() != nil {
			stopCtx := context.AfterFunc(ctx, func() {
				err := ctx.Err()
				if err == nil {
					err = context.Canceled
				}
				ev.failAsync(err)
			})
			ev.setStopCtx(stopCtx)
		}
	}
	if !hasDeadline && r.t != nil && r.t.rt != nil && r.t.rt.clock != nil {
		stopTimer := r.t.rt.clock.AfterFunc(WebEvaluateTimeout, func() {
			ev.failAsync(ErrWebEvaluateTimeout)
		})
		ev.setStopTimer(stopTimer)
	}

	for _, script := range driver.WebEvaluateScripts(script, marker) {
		r.webCommand(driver.WebInjectJavaScript, script)
	}
}

// Snapshot renders the web view's page to a PNG at the surface's pixel scale, the whole document with opts.FullPage, else its viewport, or with opts.PDF to a PDF of the whole document on one page as large as it, and calls done on the engine's goroutine. The web view renders the page itself rather than the window's pixels, so it works while the view is covered or outside the window; a hidden or zero-sized view's support differs by target (docs/architecture/images.md). Targets that cannot render a page, the web, mini programs, HarmonyOS, watchOS and terminals among them, answer with CodeUnavailable, as Android does for a PDF. A web view held to Access or confined, as Scope.Capture's are, is refused.
func (r *Ref) Snapshot(opts WebSnapshot, done func(data []byte, err error)) {
	if done == nil {
		return
	}
	if r.n == nil || r.n.deleted || r.n.web == nil {
		done(nil, errors.New("nsgo: Snapshot on no web view"))
		return
	}
	owner := r.n.owner
	if accessOf(owner) != nil || confinement(owner) != nil {
		owner.Post(func() { done(nil, AccessDenied("capture", "")) })
		return
	}
	item := driver.MountItem{Kind: driver.ItemWebCommand, ID: r.n.id, WebCommand: driver.WebSnapshotPage, Payload: &opts}
	r.t.requestFor(owner, item, func(ev driver.Event) {
		switch ev.Text {
		case driver.NoWebSnapshot:
			done(nil, Unavailable(ev.Text))
		case "":
			data, _ := ev.Data.([]byte)
			if len(data) == 0 {
				done(nil, errors.New("nsgo: the web view rendered nothing"))
				return
			}
			done(data, nil)
		default:
			done(nil, errors.New(ev.Text))
		}
	})
}

// Find selects a match of find.Text in the web view's page, scrolls it into sight and calls done, when it is not nil, on the engine's goroutine with what it found: the match after the page's selection, or the one before it with find.Backward, going on at the other end of the page past the last one. A search whose Text grows stays at its match while that still fits. A Find with no Text ends the search, taking away the marks the engine put on the page and leaving the match selected. Find moves no focus, so the field the user types the search into keeps it: focus the web view through its Ref to go on in the page.
//
// It answers once: with CodeUnavailable where the web view cannot find text (the web, Android, HarmonyOS, mini programs, tvOS, watchOS and terminals), and with ErrWebViewClosed or ErrWebProcessGone when the view closes or its process ends first.
func (r *Ref) Find(find WebFind, done func(WebFindResult, error)) {
	if done == nil {
		done = func(WebFindResult, error) {}
	}
	if r.n == nil || r.n.deleted || r.n.web == nil {
		done(WebFindResult{}, ErrWebViewClosed)
		return
	}
	t, n := r.t, r.n
	item := driver.MountItem{Kind: driver.ItemWebCommand, ID: n.id, WebCommand: driver.WebFindText, Payload: &find}
	var id uint32
	id = t.requestFor(n.owner, item, func(ev driver.Event) {
		if wn := n.web; wn != nil {
			if i := slices.Index(wn.finds, id); i >= 0 {
				wn.finds = slices.Delete(wn.finds, i, i+1)
				if len(wn.finds) == 0 && !n.deleted {
					t.touch(n)
				}
			}
		}
		found, ok := ev.Data.(WebFindResult)
		switch err, _ := ev.Data.(error); {
		case ok:
			done(found, nil)
		case err != nil:
			done(WebFindResult{}, err)
		case ev.Text == driver.NoWebFind:
			done(WebFindResult{}, Unavailable(ev.Text))
		default:
			done(WebFindResult{}, errors.New(ev.Text))
		}
	})
	n.web.finds = append(n.web.finds, id)
	t.touch(n)
}

// endFinds ends the Finds n's web view still owes an answer with err.
func (t *Tree) endFinds(n *node, err error) {
	if n.web == nil {
		return
	}
	for _, id := range slices.Clone(n.web.finds) {
		t.answer(driver.Event{Kind: driver.EventFiles, Count: id, Data: err})
	}
}

// answerEval hands a page's answer to the Evaluate it is for, and
// reports whether text was an evaluation reply (including a late reply for a
// retired evaluation, which is swallowed rather than passed to OnMessage).
func (t *Tree) answerEval(n *node, text string) bool {
	wn := n.web
	if (len(wn.evals) == 0 && len(wn.retiredEvals) == 0) || !strings.HasPrefix(text, evalMarker) {
		return false
	}
	i := strings.IndexByte(text[len(evalMarker):], ':')
	if i < 0 {
		return false
	}
	marker := text[:len(evalMarker)+i+1]
	if ev, ok := wn.evals[marker]; ok {
		ev.finish(text[len(marker):], nil)
		return true
	}
	return wn.consumeRetiredEval(marker)
}

type webPendingDownload struct {
	t       *Tree
	n       *node
	id      string
	settled atomic.Bool
	cleanup goruntime.Cleanup
}

func cancelAbandonedWebDownload(p *webPendingDownload) {
	if p.settled.CompareAndSwap(false, true) {
		p.deliver("")
	}
}

func (p *webPendingDownload) deliver(dest string) {
	if rt := p.t.rt; rt != nil && rt.post != nil {
		rt.post(func() { p.sendOnEngine(dest) })
		return
	}
	p.sendOnEngine(dest)
}

func (p *webPendingDownload) sendOnEngine(dest string) {
	if wn := p.n.web; wn != nil && wn.pendingDownloads != nil {
		if cur, ok := wn.pendingDownloads[p.id]; ok && cur == p {
			delete(wn.pendingDownloads, p.id)
			if len(wn.pendingDownloads) == 0 {
				wn.pendingDownloads = nil
			}
		}
	}
	p.t.sendWebDownloadDecision(p.n, p.id, dest)
}

func (t *Tree) sendWebDownloadDecision(n *node, id, dest string) {
	if n == nil || n.deleted || n.web == nil {
		return
	}
	t.commands = append(t.commands, driver.NewWebDownloadDecisionItem(n.id, &driver.WebDownloadDecision{ID: id, Path: dest}))
	t.changed = true
}

func normalizeWebDownloadPath(path string) string {
	if path == "" {
		return ""
	}
	if strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		logging.Warnf("nsgo: WebView.OnDownloadStart: destination %q must be an absolute file path; cancelling download", path)
		return ""
	}
	clean := filepath.Clean(path)
	if clean == string(filepath.Separator) || clean == filepath.VolumeName(clean)+string(filepath.Separator) {
		logging.Warnf("nsgo: WebView.OnDownloadStart: destination %q must name a file; cancelling download", path)
		return ""
	}
	return clean
}

func (t *Tree) startWebDownload(n *node, req WebDownloadRequest) {
	wn := n.web
	if wn == nil || wn.downloadStart == nil || n.deleted || (n.owner != nil && n.owner.Disposed()) {
		t.sendWebDownloadDecision(n, req.ID, "")
		return
	}
	p := &webPendingDownload{t: t, n: n, id: req.ID}
	if wn.pendingDownloads == nil {
		wn.pendingDownloads = map[string]*webPendingDownload{}
	}
	wn.pendingDownloads[req.ID] = p

	// Attach a cleanup to a sentinel reachable only through decide so that
	// abandoning decide without calling it cancels the native download rather
	// than leaking completion handlers or deferrals.
	token := new(byte)
	p.cleanup = goruntime.AddCleanup(token, cancelAbandonedWebDownload, p)

	var (
		mu       sync.Mutex
		inSync   = true
		syncDone bool
		syncDest string
	)
	decide := func(path string) {
		goruntime.KeepAlive(token)
		if !p.settled.CompareAndSwap(false, true) {
			return
		}
		p.cleanup.Stop()
		dest := normalizeWebDownloadPath(path)
		mu.Lock()
		if inSync {
			syncDone = true
			syncDest = dest
			mu.Unlock()
			return
		}
		mu.Unlock()
		p.deliver(dest)
	}

	cb := wn.downloadStart
	returned := false
	t.within(n.owner, func() {
		cb(req, decide)
		returned = true
	})

	mu.Lock()
	inSync = false
	decided := syncDone
	dest := syncDest
	mu.Unlock()
	if decided {
		p.sendOnEngine(dest)
	} else if !returned && p.settled.CompareAndSwap(false, true) {
		p.cleanup.Stop()
		p.sendOnEngine("")
	}
}

// endDownloads retires undecided download-start requests when n unmounts.
func (t *Tree) endDownloads(n *node) {
	wn := n.web
	if wn == nil || len(wn.pendingDownloads) == 0 {
		return
	}
	for _, p := range wn.pendingDownloads {
		p.settled.Store(true)
		p.cleanup.Stop()
	}
	wn.pendingDownloads = nil
}

func (t *Tree) closeWeb(n *node) {
	t.endEvals(n, ErrWebViewClosed)
	t.endFinds(n, ErrWebViewClosed)
}

// endEvals ends the Evaluates n waits for with err, in call order.
func (t *Tree) endEvals(n *node, err error) {
	if err == ErrWebViewClosed {
		t.endDownloads(n)
	}
	wn := n.web
	if wn == nil || len(wn.evals) == 0 {
		return
	}
	pending := make([]*webEval, 0, len(wn.evals))
	for _, ev := range wn.evals {
		pending = append(pending, ev)
	}
	slices.SortFunc(pending, func(a, b *webEval) int {
		return cmp.Compare(a.seq, b.seq)
	})
	wn.evals = nil
	if !n.deleted {
		t.touch(n)
	}
	for _, ev := range pending {
		ev.finish("", err)
	}
}

// endEvalsDeferred schedules pending Evaluates on n to fail with err on the
// next engine turn, safe to invoke during Commit.
func (t *Tree) endEvalsDeferred(n *node, err error) {
	wn := n.web
	if wn == nil || len(wn.evals) == 0 {
		return
	}
	pending := make([]*webEval, 0, len(wn.evals))
	for _, ev := range wn.evals {
		pending = append(pending, ev)
	}
	slices.SortFunc(pending, func(a, b *webEval) int {
		return cmp.Compare(a.seq, b.seq)
	})
	for _, ev := range pending {
		ev.failAsync(err)
	}
}

// reportWebError delivers err to n's OnError callback on the next engine turn
// (or directly when no poster is configured), skipping disposed owners.
func (t *Tree) reportWebError(n *node, err error) {
	if n == nil || n.web == nil || n.web.loadError == nil || err == nil {
		return
	}
	owner := n.owner
	cb := n.web.loadError
	if t.rt != nil && t.rt.post != nil {
		t.rt.post(func() {
			if owner == nil || !owner.Disposed() {
				t.within(owner, func() { cb(err) })
			}
		})
		return
	}
	if owner == nil || !owner.Disposed() {
		t.within(owner, func() { cb(err) })
	}
}

// enforceWebCapabilities checks c against the configured platform WebView
// capabilities. When a requested storage or security boundary cannot be
// enforced, it neutralizes c so nothing loads unsafely, reports the *WebError
// once via OnError, and returns true.
func (t *Tree) enforceWebCapabilities(n *node, c *driver.WebConfig) bool {
	wn := n.web
	key, webErr := webCapabilityError(n.owner.Env(), c, c.Source)
	if webErr == nil {
		if !t.checking {
			wn.blocked = false
			wn.blockErr = nil
			wn.capRefused = ""
		}
		return false
	}
	c.Source = driver.WebSource{Src: "about:blank"}
	c.DataStore = ""
	c.Proxy = driver.WebProxy{}
	c.Subresources = nil
	c.SchemeHandlers = nil
	if !t.checking {
		wn.blocked = true
		wn.blockErr = webErr
		if wn.capRefused != key {
			wn.capRefused = key
			t.endEvalsDeferred(n, webErr)
			t.reportWebError(n, webErr)
		}
	}
	return true
}

// webCapabilityError returns a *WebError wrapping ErrWebDataStoreUnsupported or
// ErrWebRestrictionUnsupported when env has been configured with a WebView host
// that cannot enforce a requested storage or security restriction for c and src.
func webCapabilityError(env *Env, c *driver.WebConfig, src driver.WebSource) (string, *WebError) {
	if env == nil || !env.configured || !env.hasWebView.GetUntracked() {
		return "", nil
	}
	caps := env.webViewCapabilities.GetUntracked()
	targetURL := src.Src
	if targetURL == "" {
		targetURL = src.BaseURL
	}
	// 1. Named persistent DataStore isolation. Incognito takes precedence.
	if !c.Incognito && c.DataStore != "" && !caps.IsolatedDataStore {
		return "datastore:" + c.DataStore + ":" + targetURL, &WebError{
			URL:     targetURL,
			Message: driver.NoWebDataStore,
			Err:     ErrWebDataStoreUnsupported,
		}
	}
	// 2. Per-view network proxy.
	if c.Proxy.URL != "" && !caps.Proxy {
		return "proxy:" + c.Proxy.URL + ":" + targetURL, &WebError{
			URL:     targetURL,
			Message: "nsgo: this platform does not support per-view web view proxies, so the view loads nothing",
			Err:     ErrWebRestrictionUnsupported,
		}
	}
	// 3. App-owned custom URL scheme handlers (ServeScheme / ServeSchemeRequest).
	if len(c.SchemeHandlers) > 0 && !caps.HandleSchemes {
		return "schemes:" + targetURL, &WebError{
			URL:     targetURL,
			Message: "nsgo: this platform does not support custom web view URL scheme handlers, so the view loads nothing",
			Err:     ErrWebRestrictionUnsupported,
		}
	}
	// 4. Subresource allowlist (WebView.Subresources). On the web, srcdoc HTML
	// (and restricted data:text/html decoded to srcdoc) receives a CSP meta
	// element; external URLs cannot be restricted. On other targets lacking
	// RestrictSubresources (HarmonyOS, older Android runtimes), neither HTML
	// nor URL sources can enforce Subresources.
	isBlank := src.HTML == "" && (src.Src == "" || strings.EqualFold(src.Src, "about:blank"))
	if c.Subresources != nil && !caps.RestrictSubresources {
		isWebSrcdoc := env.hostUntracked() == OSWeb && (src.HTML != "" || (c.Restricted && isHTMLDataURL(src.Src)))
		if !isWebSrcdoc && !isBlank {
			return "subresources:" + targetURL, &WebError{
				URL:     targetURL,
				Message: "nsgo: this platform cannot restrict subresources for this web view source, so the view loads nothing",
				Err:     ErrWebRestrictionUnsupported,
			}
		}
	}
	// 5. Restricted navigation allowlists / page-scheme policies on external
	// URLs where the host cannot intercept subsequent in-frame navigations.
	if c.Restricted && !caps.FilterNavigation && restrictsWebNavigation(c) {
		isSrcdoc := src.HTML != "" || isHTMLDataURL(src.Src)
		if !isSrcdoc && !isBlank {
			return "navigation:" + targetURL, &WebError{
				URL:     targetURL,
				Message: "nsgo: this platform cannot enforce restricted navigation or scheme policies on external URLs, so the view loads nothing",
				Err:     ErrWebRestrictionUnsupported,
			}
		}
	}
	return "", nil
}

// restrictsWebNavigation reports whether c narrows allowed navigation hosts
// (omitting "*") or page schemes (omitting any of about, blob, data).
func restrictsWebNavigation(c *driver.WebConfig) bool {
	if !c.Restricted {
		return false
	}
	if !slices.Contains(strings.Fields(c.Hosts), "*") {
		return true
	}
	schemes := strings.Fields(c.Schemes)
	for _, ps := range driver.PageSchemes {
		if !slices.ContainsFunc(schemes, func(s string) bool { return strings.EqualFold(s, ps) }) {
			return true
		}
	}
	return false
}

// isHTMLDataURL reports whether rawURL is a data: URL with an HTML media type
// that the web target decodes through its guarded srcdoc pipeline.
func isHTMLDataURL(rawURL string) bool {
	if len(rawURL) < 5 || !strings.EqualFold(rawURL[:5], "data:") {
		return false
	}
	meta, _, ok := strings.Cut(rawURL[5:], ",")
	if !ok {
		return false
	}
	mediaType, _, _ := strings.Cut(meta, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	return mediaType == "text/html" || mediaType == "application/xhtml+xml"
}
