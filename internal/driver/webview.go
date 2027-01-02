package driver

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/sysdigest"
)

// WebSource is what a web view shows: the page at Src, or HTML, whose relative links resolve against BaseURL, instead when it is set. With neither Src nor HTML it loads about:blank, with the usual load events (ResolveWebSource).
type WebSource struct {
	Src     string
	HTML    string
	BaseURL string
}

// ResolveWebSource is the source a backend loads for s: s itself, or about:blank for a source with neither Src nor HTML, whose BaseURL then has nothing to resolve. Core resolves sources before sending a WebConfig or WebLoad to any backend.
func ResolveWebSource(s WebSource) WebSource {
	if s.Src == "" && s.HTML == "" {
		return WebSource{Src: "about:blank"}
	}
	return s
}

// Origin is the origin of the page the source loads, as WebOrigin writes it: Src's, or for HTML, BaseURL's, which is "null" without one. An empty source loads about:blank, whose origin is "null".
func (s WebSource) Origin() string {
	s = ResolveWebSource(s)
	switch {
	case s.HTML != "" && s.BaseURL == "":
		return "null"
	case s.HTML != "":
		return WebOrigin(s.BaseURL)
	case s.Src != "":
		return WebOrigin(s.Src)
	}
	return ""
}

// Shows reports whether rawURL is the page s loads, which tells apart the pages of an opaque origin ("null"), as every one of them has the same: HTML without a base URL is at about:blank (about:srcdoc on the web), other HTML at BaseURL and a Src at itself, fragments aside. A page the view went to, such as a data: URL a frame sent it to, is not.
func (s WebSource) Shows(rawURL string) bool {
	s = ResolveWebSource(s)
	page, _, _ := strings.Cut(rawURL, "#")
	switch {
	case s.HTML != "" && s.BaseURL == "":
		u, err := url.Parse(page)
		return err == nil && strings.EqualFold(u.Scheme, "about") && (u.Opaque == "blank" || u.Opaque == "srcdoc")
	case s.HTML != "":
		return sameURL(page, s.BaseURL)
	case s.Src != "":
		return sameURL(page, s.Src)
	}
	return false
}

// sameURL reports whether page and want, a source's URL, are one URL, as platforms escape a data: URL's characters their own ways.
func sameURL(page, want string) bool {
	want, _, _ = strings.Cut(want, "#")
	if page == want {
		return true
	}
	p, err1 := url.PathUnescape(page)
	w, err2 := url.PathUnescape(want)
	return err1 == nil && err2 == nil && p == w
}

// WebOrigin is the origin of the page at rawURL as browsers write one: scheme://host, with the port when it is not the scheme's own, in lower case, such as "https://example.com" or "app://bundle". A blob: URL has the origin of the URL it holds and every file: URL "file://"; a URL with no host, such as about:blank or a data: URL, or one that does not parse, has an opaque origin, written "null". No URL ("") has no origin ("").
func WebOrigin(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "null"
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "blob":
		return WebOrigin(u.Opaque)
	case "file":
		return "file://"
	case "":
		return "null"
	}
	if u.Host == "" || u.Opaque != "" {
		return "null"
	}
	host := strings.ToLower(u.Host)
	if p := u.Port(); p != "" && p == defaultPorts[scheme] {
		host = strings.TrimSuffix(host, ":"+p)
	}
	return scheme + "://" + host
}

// defaultPorts are the ports WebOrigin leaves out, by scheme.
var defaultPorts = map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}

// WebNavigation is a web view's page and history.
type WebNavigation struct {
	URL          string
	Title        string
	Loading      bool
	CanGoBack    bool
	CanGoForward bool
}

// WebDownload is a download of a web view: its State, and where it is
// saved. Bytes is what it wrote once finished, and Message why it failed.
type WebDownload struct {
	State    WebDownloadState
	ID       string
	URL      string
	Filename string
	Path     string
	Bytes    int64
	Message  string
}

// WebDownloadState is how far a WebDownload got.
type WebDownloadState uint8

const (
	WebDownloadStarted WebDownloadState = iota
	WebDownloadFinished
	WebDownloadFailed
)

// WebDownloadRequest describes a download a web view is about to start, before
// its body is written (EventWebDownloadStart, core.WebView.OnDownloadStart).
// TotalBytes is the expected content length in bytes, or negative when unknown.
type WebDownloadRequest struct {
	ID                string
	URL               string
	SuggestedFilename string
	MIMEType          string
	TotalBytes        int64
}

// WebDownloadDecision is the Payload of ItemWebCommand(WebDecideDownload):
// Path is the absolute file path where download ID should be saved, or "" to
// cancel the download before writing its body.
type WebDownloadDecision struct {
	ID   string
	Path string
}

// SanitizeWebDownloadFilename strips directory components from suggested and
// falls back to "download" when empty or traversal-only.
func SanitizeWebDownloadFilename(suggested string) string {
	s := strings.ReplaceAll(suggested, "\\", "/")
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) == 2 && s[1] == ':' && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
		return "download"
	}
	if strings.TrimSpace(s) == "" || s == "." || s == ".." || strings.ContainsRune(s, 0) {
		return "download"
	}
	return s
}

// WebDownloadStagePath returns a sibling temporary path in dest's directory
// used to stage an in-progress download before atomically renaming it onto
// dest once complete.
func WebDownloadStagePath(dest, id string) string {
	cleanID := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, id)
	if cleanID == "" {
		cleanID = "dl"
	}
	return filepath.Join(filepath.Dir(dest), "."+filepath.Base(dest)+".nsgo-"+cleanID+".part")
}

// WebDownloadDecisionTimeout bounds how long a synchronous platform signal
// (such as WebKitGTK's decide-destination) waits for the engine to answer
// EventWebDownloadStart before cancelling the download.
const WebDownloadDecisionTimeout = 5 * time.Second

// WebDownloadDecisions holds pending synchronous download-destination waits
// for a surface (such as Linux WebKitGTK's decide-destination signal) and
// delivers answers arriving in MountCommitErr from the engine goroutine.
type WebDownloadDecisions struct {
	pending sync.Map // download ID (string) -> chan WebDownloadDecision
}

// Wait registers id, calls dispatch to emit EventWebDownloadStart, and waits
// up to timeout (defaulting to WebDownloadDecisionTimeout when <= 0) for
// Answer to deliver the decision. It returns the chosen path ("" to cancel)
// and whether an answer arrived before timeout.
func (d *WebDownloadDecisions) Wait(id string, timeout time.Duration, dispatch func()) (path string, ok bool) {
	if timeout <= 0 {
		timeout = WebDownloadDecisionTimeout
	}
	reply := make(chan WebDownloadDecision, 1)
	d.pending.Store(id, reply)
	defer d.pending.Delete(id)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	dispatch()
	select {
	case dec := <-reply:
		return dec.Path, true
	case <-timer.C:
		return "", false
	}
}

// Answer delivers dec to a waiting download decision at most once.
func (d *WebDownloadDecisions) Answer(dec WebDownloadDecision) {
	if reply, ok := d.pending.LoadAndDelete(dec.ID); ok {
		reply.(chan WebDownloadDecision) <- dec
	}
}

// WebSchemeRequest is a request for a URL of a scheme the app serves (WebConfig.SchemeHandlers).
type WebSchemeRequest struct {
	URL string
	// Method is the request's HTTP method in upper case, such as GET or
	// OPTIONS. It is empty where the platform reports none.
	Method string
	// Headers are the request's, nil where the platform gives none.
	Headers map[string]string
}

// Header returns the value of request header name, matched without case.
func (r *WebSchemeRequest) Header(name string) string {
	if r == nil {
		return ""
	}
	return webSchemeHeader(r.Headers, name)
}

// WebSchemeResponse is what a WebSchemeHandler answers: Status as HTTP's (0 is 200), the response's Headers and its Body. The response's Content-Type is Headers's when it names one, else what the platform infers from the request's URL and Body.
type WebSchemeResponse struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// Header returns the value of response header name, matched without case.
func (r *WebSchemeResponse) Header(name string) string {
	if r == nil {
		return ""
	}
	return webSchemeHeader(r.Headers, name)
}

// webSchemeHeader is headers[name], matched without case as HTTP header
// names compare.
func webSchemeHeader(headers map[string]string, name string) string {
	if v, ok := headers[name]; ok {
		return v
	}
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// WebSchemeHandler answers a request for a URL of a scheme the app serves: nil
// is 404, an empty body. It runs on the platform's UI thread.
type WebSchemeHandler func(*WebSchemeRequest) *WebSchemeResponse

// WebFailure identifies the platform error behind an EventError. Domain is empty for an error the engine produced itself, such as a refused navigation or an unavailable host. Err, when set, is wrapped by core.WebError (such as errors.ErrUnsupported).
type WebFailure struct {
	Domain string
	Code   int
	Err    error
	// Certificate is the DER form of the server certificate the platform refused, empty for other failures and where the platform does not give it.
	Certificate []byte
}

// WebTrust is the Payload of ItemWebCommand(WebTrustCertificate): the certificate, in DER form, the web view accepts from Host.
type WebTrust struct {
	// Host is a host name or an IP address as WebTrustHost writes it.
	Host        string
	Certificate []byte
}

// WebTrusted is the certificate a web view accepts from each host.
type WebTrusted map[string][]byte

// Add accepts t's certificate from its host, in place of the one accepted before.
func (w *WebTrusted) Add(t WebTrust) {
	if *w == nil {
		*w = WebTrusted{}
	}
	(*w)[t.Host] = t.Certificate
}

// Accepts reports whether certificate is the one accepted from host.
func (w WebTrusted) Accepts(host string, certificate []byte) bool {
	return len(certificate) > 0 && bytes.Equal(w[WebTrustHost(host)], certificate)
}

// WebTrustHost writes host in lower case and an IPv6 address without its brackets.
func WebTrustHost(host string) string { return strings.ToLower(strings.Trim(host, "[]")) }

// WebConfig is everything a web view loads and allows (ItemWeb).
// Platforms load the source again when it or the scripts change.
type WebConfig struct {
	Source                          WebSource
	InjectedJavaScript              string
	InjectedJavaScriptBeforeContent string
	UserAgent                       string
	UserAgentSuffix                 string
	// Headers are sent with the initial URL request where the platform
	// supports custom request headers. HTML sources do not make one.
	Headers map[string]string
	// Incognito keeps website data in memory for this view. Platforms read
	// this when the native view is first made.
	Incognito bool
	// DataStore names a persistent website data store kept apart from the
	// app's default store and from other named stores. Empty uses the
	// default store; Incognito takes precedence. Platforms read this when
	// the native view is first made.
	DataStore string
	// Proxy routes network traffic through a proxy server. Platforms read
	// this when the native view is first made.
	Proxy WebProxy
	// SchemeHandlers are app-owned URL schemes and their responders.
	// Platforms read them when the native view is first made.
	SchemeHandlers map[string]WebSchemeHandler
	NoScroll       bool
	NoJavaScript   bool
	// NoKeyboardToolbar leaves out the bar that iOS puts over the keyboard of a page's fields. The platform reads it when the native view is first made.
	NoKeyboardToolbar bool
	// Muted silences web audio or suspends playback, where supported.
	Muted bool
	// PinchZoom enables the platform web view's pinch magnification where it has a setting for it. Platforms without one keep their native behavior.
	PinchZoom           bool
	BackForwardGestures bool
	// Mobile presents the page as a phone sees it on desktop platforms: a phone's user agent unless UserAgent is set, touch support and touches from the mouse. Platforms load the source again when it changes.
	Mobile bool
	// Inspectable lets the engine's developer tools open the page: core sets it in all but release builds, and there when the app asks.
	Inspectable bool
	// RunInBackground keeps the page running while the view is out of sight on Apple platforms, whose WebKit suspends it otherwise. They read this when the native view is first made.
	RunInBackground bool
	// DownloadDir is where the view saves what its pages download, a
	// directory of its own for each (<id>/<file name>); "" saves nothing
	// unless DownloadStart is set.
	DownloadDir string
	// DownloadStart asks the engine where to save (or whether to cancel)
	// each download via EventWebDownloadStart before writing its body,
	// answered by ItemWebCommand(WebDecideDownload).
	DownloadStart bool
	// Restricted has the platform refuse the top-level navigations
	// Navigable refuses, as they start, reporting EventError.
	Restricted bool
	// Hosts are the hosts Navigable allows, space-separated patterns:
	// "*", "*.example.com" or a host.
	Hosts string
	// Schemes are the PageSchemes Navigable allows, space-separated in lower case.
	Schemes string
	// Media is what the pages may capture through getUserMedia; the
	// platform refuses the rest as the page asks.
	Media WebMedia
	// Subresources, when set, are the only subresources the pages may load; the platform refuses the rest as they start. Platforms read it when the native view is first made.
	Subresources *WebSubresources
	// PreserveState opts into checkpointing and restoring non-sensitive navigation state across native surface detach/reattach on Android. Ignored when Incognito is true; form state is never persisted.
	PreserveState bool
}

// WebProxy routes a web view's network traffic through a proxy server.
type WebProxy struct {
	// URL is the proxy server URL: "http://host:port", "https://host:port" or "socks5://host:port".
	// Empty uses the system's default network settings.
	URL string
	// Bypass lists hosts or domain patterns that connect directly instead of through the proxy,
	// such as "localhost", "127.0.0.1" or "*.internal".
	Bypass []string
}

// Equal reports whether p and q name the same proxy configuration.
func (p WebProxy) Equal(q WebProxy) bool {
	return p.URL == q.URL && slices.Equal(p.Bypass, q.Bypass)
}

// Clone copies p so later changes to its Bypass slice do not affect what a backend holds.
func (p WebProxy) Clone() WebProxy {
	return WebProxy{URL: p.URL, Bypass: slices.Clone(p.Bypass)}
}

// ParsedWebProxy is a validated, normalized WebProxy ready for a backend.
type ParsedWebProxy struct {
	Scheme   string // "http", "https" or "socks5"
	Host     string // unbracketed hostname or IP literal
	Port     string // numeric port 1..65535
	Username string
	Password string
	HasAuth  bool
	Bypass   []string
}

// joinHostPort formats host and port without importing net (keeping core free of net).
func joinHostPort(host, port string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

// ServerURL returns "scheme://host:port" without credentials (with IPv6 hosts bracketed).
func (p ParsedWebProxy) ServerURL() string {
	if p.Scheme == "" {
		return ""
	}
	return p.Scheme + "://" + joinHostPort(p.Host, p.Port)
}

// URI returns the full proxy URI including optional userinfo.
func (p ParsedWebProxy) URI() string {
	if p.Scheme == "" {
		return ""
	}
	u := url.URL{Scheme: p.Scheme, Host: joinHostPort(p.Host, p.Port)}
	if p.HasAuth {
		if p.Password != "" {
			u.User = url.UserPassword(p.Username, p.Password)
		} else {
			u.User = url.User(p.Username)
		}
	}
	return u.String()
}

// ParseWebProxy validates p and returns its normalized components. An empty URL returns a zero ParsedWebProxy and nil error.
func ParseWebProxy(p WebProxy) (ParsedWebProxy, error) {
	if p.URL == "" {
		return ParsedWebProxy{}, nil
	}
	badChars := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool {
			return r <= 0x20 || r == 0x7f || r == '"' || r == '\'' || r == ';'
		})
	}
	if badChars(p.URL) {
		return ParsedWebProxy{}, fmt.Errorf("nsgo: invalid web view proxy URL %q", p.URL)
	}
	u, err := url.Parse(p.URL)
	if err != nil || u.Opaque != "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return ParsedWebProxy{}, fmt.Errorf("nsgo: invalid web view proxy URL %q", p.URL)
	}
	var scheme, defaultPort string
	switch strings.ToLower(u.Scheme) {
	case "http":
		scheme, defaultPort = "http", "80"
	case "https":
		scheme, defaultPort = "https", "443"
	case "socks5", "socks5h":
		scheme, defaultPort = "socks5", "1080"
	default:
		return ParsedWebProxy{}, fmt.Errorf("nsgo: unsupported web view proxy scheme %q (want http, https or socks5)", u.Scheme)
	}
	host := u.Hostname()
	if host == "" || badChars(host) {
		return ParsedWebProxy{}, fmt.Errorf("nsgo: web view proxy URL %q has no host", p.URL)
	}
	port := u.Port()
	if port == "" {
		port = defaultPort
	} else {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return ParsedWebProxy{}, fmt.Errorf("nsgo: web view proxy URL %q has invalid port %q", p.URL, port)
		}
		port = strconv.Itoa(n)
	}
	out := ParsedWebProxy{Scheme: scheme, Host: host, Port: port}
	if u.User != nil {
		out.HasAuth = true
		out.Username = u.User.Username()
		out.Password, _ = u.User.Password()
	}
	for _, entry := range p.Bypass {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if badChars(entry) {
			return ParsedWebProxy{}, fmt.Errorf("nsgo: invalid web view proxy bypass rule %q", entry)
		}
		out.Bypass = append(out.Bypass, entry)
	}
	return out, nil
}

// WebDataStoreKey returns a deterministic, filesystem- and profile-safe ASCII key for a named web view data store.
func WebDataStoreKey(name string) string {
	sum := sysdigest.Sum256([]byte("nsgo-web-datastore:" + name))
	return "nsgo-" + hex.EncodeToString(sum[:16])
}

// WebDataStoreUUID returns a deterministic RFC 9562 UUIDv8 string for a named web view data store, used by Apple's WKWebsiteDataStore(forIdentifier:).
func WebDataStoreUUID(name string) string {
	sum := sysdigest.Sum256([]byte("nsgo-web-datastore-uuid:" + name))
	var b [16]byte
	copy(b[:], sum[:16])
	b[6] = (b[6] & 0x0f) | 0x80 // version 8
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122/9562 variant
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// WebProxyKey returns a deterministic ASCII key identifying p, used to isolate per-proxy WebView2 environments on Windows.
func WebProxyKey(p ParsedWebProxy) string {
	h := sysdigest.New()
	h.Write([]byte("nsgo-web-proxy:"))
	h.Write([]byte(p.URI()))
	for _, b := range p.Bypass {
		h.Write([]byte{0})
		h.Write([]byte(b))
	}
	return "proxy-" + hex.EncodeToString(h.Sum(nil)[:16])
}

// WebSubresources says what a web view's pages may load besides the top-level page: scripts, stylesheets, images, fonts, media, fetch and XMLHttpRequest, WebSockets and frames.
type WebSubresources struct {
	// Hosts are the hosts of the http, https, ws and wss URLs allowed: "*", "*.example.com", which leaves out example.com itself, or a host.
	Hosts []string
	// Schemes are the other schemes allowed, such as "data" and "blob", in any case. Windows and Android load data: and blob: URLs whether or not Schemes names them, as WebView2 and Android WebView raise no request for them to refuse.
	Schemes []string
}

// Allows reports whether a page may load rawURL as a subresource; a nil p allows everything.
func (p *WebSubresources) Allows(rawURL string) bool {
	if p == nil {
		return true
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if webHostSchemes[scheme] {
		return AllowsHost(p.Hosts, u.Hostname())
	}
	return slices.ContainsFunc(p.Schemes, func(s string) bool { return strings.EqualFold(s, scheme) })
}

// Equal reports whether p and q allow the same.
func (p *WebSubresources) Equal(q *WebSubresources) bool {
	if p == nil || q == nil {
		return p == q
	}
	return slices.Equal(p.Hosts, q.Hosts) && slices.Equal(p.Schemes, q.Schemes)
}

// webHostSchemes are the schemes WebSubresources.Hosts govern.
var webHostSchemes = map[string]bool{"http": true, "https": true, "ws": true, "wss": true}

// ContentRules is p as a WebKit content rule list (WKContentRuleList, WebKitUserContentFilter): block every load, then let the top frame's document, the allowed hosts and the allowed schemes through. WebKit's url-filter has no alternation, so each scheme and host takes a rule of its own.
func (p *WebSubresources) ContentRules() string {
	type trigger struct {
		URLFilter    string   `json:"url-filter"`
		ResourceType []string `json:"resource-type,omitempty"`
		LoadContext  []string `json:"load-context,omitempty"`
	}
	type action struct {
		Type string `json:"type"`
	}
	type rule struct {
		Trigger trigger `json:"trigger"`
		Action  action  `json:"action"`
	}
	allow := func(filter string) rule { return rule{trigger{URLFilter: filter}, action{"ignore-previous-rules"}} }
	rules := []rule{
		{trigger{URLFilter: ".*"}, action{"block"}},
		{trigger{URLFilter: ".*", ResourceType: []string{"document"}, LoadContext: []string{"top-frame"}}, action{"ignore-previous-rules"}},
	}
	for _, host := range p.Hosts {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		var re string
		switch suffix, sub := strings.CutPrefix(host, "*."); {
		case host == "*":
			re = ""
		case sub:
			re = `([^/@]*@)?([^./:@]+\.)+` + regexp.QuoteMeta(suffix) + "[:/]"
		default:
			re = `([^/@]*@)?` + regexp.QuoteMeta(host) + "[:/]"
		}
		for _, scheme := range []string{"https?", "wss?"} {
			rules = append(rules, allow("^"+scheme+"://"+re))
		}
	}
	for _, scheme := range p.Schemes {
		rules = append(rules, allow("^"+regexp.QuoteMeta(strings.ToLower(scheme))+":"))
	}
	data, _ := json.Marshal(rules)
	return string(data)
}

// TopLevelRules is where Hosts lets a restricted view's top level go as a WebKit content rule list, as ContentRules is for subresources: block the top frame's http and https documents, then let those of the allowed hosts through.
func (c *WebConfig) TopLevelRules() string {
	rule := func(filter, action string) string {
		data, _ := json.Marshal(filter)
		return `{"trigger":{"url-filter":` + string(data) + `,"resource-type":["document"],"load-context":["top-frame"]},"action":{"type":"` + action + `"}}`
	}
	rules := []string{rule("^https?://", "block")}
	for host := range strings.FieldsSeq(c.Hosts) {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		var re string
		switch suffix, sub := strings.CutPrefix(host, "*."); {
		case host == "*":
			rules = append(rules, rule("^https?://", "ignore-previous-rules"))
			continue
		case sub:
			re = `([^./:@]+\.)+` + regexp.QuoteMeta(suffix)
		case strings.Contains(host, ":"):
			re = `\[` + regexp.QuoteMeta(strings.Trim(host, "[]")) + `\]`
		default:
			re = regexp.QuoteMeta(host)
		}
		// The port ends at the path, so that a user name such as "allowed.example:1@" is not taken for the host.
		rules = append(rules, rule(`^https?://([^/@]*@)?`+re+`\.?(:[0-9]*)?/`, "ignore-previous-rules"))
	}
	return "[" + strings.Join(rules, ",") + "]"
}

// ContentSecurityPolicy is p as a Content-Security-Policy for a document the platform writes itself: every fetch directive allows only p's sources, while the page's inline scripts and styles, which are no subresources, keep running.
func (p *WebSubresources) ContentSecurityPolicy() string {
	var sources []string
	for _, host := range p.Hosts {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if host == "*" {
			sources = append(sources, "http:", "https:", "ws:", "wss:")
			continue
		}
		for _, scheme := range []string{"http", "https", "ws", "wss"} {
			sources = append(sources, scheme+"://"+host)
		}
	}
	for _, scheme := range p.Schemes {
		sources = append(sources, strings.ToLower(scheme)+":")
	}
	list := strings.Join(sources, " ")
	if list == "" {
		list = "'none'"
	}
	return "default-src " + list + "; script-src " + strings.TrimPrefix(list+" ", "'none' ") + "'unsafe-inline' 'unsafe-eval'; style-src " + strings.TrimPrefix(list+" ", "'none' ") + "'unsafe-inline'"
}

// WebUserAgent appends suffix to base with one separating space.
func WebUserAgent(base, suffix string) string {
	if suffix == "" {
		return base
	}
	if base == "" {
		return suffix
	}
	return base + " " + suffix
}

// WebMedia is a set of the devices a web view's pages may capture.
type WebMedia uint8

const (
	WebMicrophone WebMedia = 1 << iota
	WebCamera
)

// Allows reports whether m holds every device of want, so a page asking
// for both gets neither unless both are allowed.
func (m WebMedia) Allows(want WebMedia) bool { return want != 0 && m&want == want }

// PageSchemes are the schemes of the pages a page makes itself, which Schemes holds: about:, blob: and data:.
var PageSchemes = []string{"about", "blob", "data"}

// Navigable reports whether a restricted view's page may navigate to rawURL at its top level: a page of its own making (PageSchemes) whose scheme Schemes allows, an http or https one of a host Hosts allows, or one of a scheme the app serves (SchemeHandlers). Other schemes, file: among them, are refused.
func (c *WebConfig) Navigable(rawURL string) bool {
	return c.navigable(rawURL, false)
}

// SourceNavigable reports whether a restricted view may start the app's own load of its Source, at rawURL: as Navigable, except that a page of PageSchemes is the app's and not held to Schemes. A backend asks it for its own loads and trusted reloads or history traversals of app-owned entries, and Navigable for page-created navigations.
func (c *WebConfig) SourceNavigable(rawURL string) bool {
	return c.navigable(rawURL, true)
}

// RefusedSource returns the URL a view may not load of src, the app's own load: its Src, or the BaseURL its HTML loads at, when SourceNavigable refuses it, or "" when the view may load src.
func (c *WebConfig) RefusedSource(src WebSource) string {
	rawURL := src.Src
	if src.HTML != "" {
		rawURL = src.BaseURL
	}
	if rawURL == "" || c.SourceNavigable(rawURL) {
		return ""
	}
	return rawURL
}

func (c *WebConfig) navigable(rawURL string, source bool) bool {
	if !c.Restricted {
		return true
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	switch scheme := strings.ToLower(u.Scheme); scheme {
	case "about", "data", "blob":
		return source || slices.Contains(strings.Fields(c.Schemes), scheme)
	case "http", "https":
		return AllowsHost(strings.Fields(c.Hosts), u.Hostname())
	}
	if _, ok := c.SchemeHandlers[strings.ToLower(u.Scheme)]; ok {
		return true
	}
	return false
}

// WebWindowRequest is a request by the page to open a URL in a new window.
type WebWindowRequest struct {
	URL           string
	UserInitiated bool
}

// OpenWindowEvent routes a new-window request through the page's navigation
// policy. The backend always suppresses creation of the new window.
func (c *WebConfig) OpenWindowEvent(r WebWindowRequest) Event {
	if !c.Navigable(r.URL) {
		return Event{Kind: EventError, Text: RefusedNavigation(r.URL), Navigation: &WebNavigation{URL: r.URL}}
	}
	return Event{Kind: EventWebOpenWindow, Data: r}
}

// RefusedNavigation is the message of EventError for a navigation Navigable refused.
func RefusedNavigation(url string) string {
	return "nsgo: the web view may not navigate to " + url + " (the webview capability's hosts or schemes)"
}

// ErrWebProcessGone is WebFailure.Err of the EventError a web view reports when the engine's process rendering its page ended, crashed or was killed, as by the system reclaiming memory (core.ErrWebProcessGone).
var ErrWebProcessGone = errors.New("nsgo: the web view's content process ended")

// ErrWebEngineMissing is WebFailure.Err of the EventError a web view reports when the system lacks the engine that shows pages (core.ErrWebEngineMissing).
var ErrWebEngineMissing = errors.New("nsgo: the system has no web view engine")

// WebEngineMissing is why, what the system lacks, wrapping ErrWebEngineMissing, whose words it leaves out.
func WebEngineMissing(why error) error { return webEngineMissing{why} }

type webEngineMissing struct{ error }

func (webEngineMissing) Unwrap() error { return ErrWebEngineMissing }

// WebProcessGoneEvent is the EventError a web view reports when its content process ended: url is the page it showed, domain and code the platform's reason, and reason that reason in words, "" for none.
func WebProcessGoneEvent(url, domain string, code int, reason string) Event {
	text := ErrWebProcessGone.Error()
	if reason != "" {
		text += ": " + reason
	}
	return Event{Kind: EventError, Text: text, Navigation: &WebNavigation{URL: url},
		Data: &WebFailure{Domain: domain, Code: code, Err: ErrWebProcessGone}}
}

// WebRecovery is whether a web view whose content process ended loads its page again: once for each page that finished loading, so a page that ends the process again before it loads is left, not loaded over and over. Its zero value reloads.
type WebRecovery struct {
	reloading bool
}

// Gone reports whether the view should load its page again after its content process ended.
func (r *WebRecovery) Gone() bool {
	if r.reloading {
		return false
	}
	r.reloading = true
	return true
}

// Loaded records that a page finished loading.
func (r *WebRecovery) Loaded() { r.reloading = false }

// AllowsHost reports whether one of patterns allows host: "*" any, "*.example.com"
// its subdomains, else the host itself. Hosts compare in lower case.
func AllowsHost(patterns []string, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, p := range patterns {
		if HostCovers(p, host) {
			return true
		}
	}
	return false
}

// IntersectSchemes returns the PageSchemes both lists name, in any case, in PageSchemes' order; an empty list names none.
func IntersectSchemes(a, b []string) []string {
	var out []string
	for _, scheme := range PageSchemes {
		if slices.ContainsFunc(a, func(s string) bool { return strings.EqualFold(s, scheme) }) &&
			slices.ContainsFunc(b, func(s string) bool { return strings.EqualFold(s, scheme) }) {
			out = append(out, scheme)
		}
	}
	return out
}

// HostCovers reports whether pattern covers other, a host or a pattern.
func HostCovers(pattern, other string) bool {
	pattern, other = strings.ToLower(pattern), strings.ToLower(other)
	if pattern == "*" {
		return true
	}
	if suffix, ok := strings.CutPrefix(pattern, "*."); ok {
		if inner, ok := strings.CutPrefix(other, "*."); ok && inner == suffix {
			return true
		}
		// Every label before the parent domain must be non-empty: WHATWG URL
		// parsing accepts empty labels ("a..example.com", "..example.com"),
		// which are not valid subdomains.
		sub, ok := strings.CutSuffix(other, "."+suffix)
		if !ok || sub == "" {
			return false
		}
		for label := range strings.SplitSeq(sub, ".") {
			if label == "" {
				return false
			}
		}
		return true
	}
	return pattern == other
}

// IntersectHosts returns the patterns allowing what both a and b allow.
func IntersectHosts(a, b []string) []string {
	var out []string
	for _, x := range a {
		for _, y := range b {
			switch {
			case HostCovers(x, y):
				out = append(out, y)
			case HostCovers(y, x):
				out = append(out, x)
			}
		}
	}
	return out
}

// WebCommand is what ItemWebCommand asks a web view to do.
type WebCommand uint8

const (
	WebReload WebCommand = iota + 1
	WebGoBack
	WebGoForward
	WebStopLoading
	// WebPostMessage dispatches a MessageEvent carrying Value on the
	// page's window.
	WebPostMessage
	// WebInjectJavaScript runs Value in the page.
	WebInjectJavaScript
	// WebSendInput gives the page Data, a *WebInput, as the user's own
	// input.
	WebSendInput
	// WebLoad loads the WebSource in Data, even when it equals the current source. The current WebConfig's request headers still apply.
	WebLoad
	// WebSnapshotPage renders the page to a PNG or a PDF, as Data, a *WebSnapshot, asks, and answers Count with EventFiles (CaptureResult), or with NoWebSnapshot where the platform cannot.
	WebSnapshotPage
	// WebDecideDownload answers an EventWebDownloadStart request with Data, a *WebDownloadDecision, naming the destination file path or "" to cancel before writing the body.
	WebDecideDownload
	// WebTrustCertificate accepts the server certificate that Data, a *WebTrust, names. It loads nothing.
	WebTrustCertificate
	// WebFindText selects a match of Data, a *WebFind, in the page and answers Count with WebFindAnswer, or with NoWebFind where the platform cannot.
	WebFindText
)

// WebSnapshot is what a WebSnapshot command renders: a PNG of the page's whole document when FullPage is set, else of its viewport, either at the surface's pixel scale. PDF asks for a PDF of the whole document instead, one page as large as the document, whose text stays text.
type WebSnapshot struct {
	FullPage bool
	PDF      bool
}

// NoWebSnapshot is how a platform that cannot render a web view's page reports it.
const NoWebSnapshot = "this platform cannot render a web view's page"

// WebFind is the text a web view looks for in its page: the next match after what the page has selected, or the one before it with Backward, going on at the page's other end. No Text ends the search.
type WebFind struct {
	Text string
	// Backward looks for the match before the selection instead of the one after it.
	Backward bool
	// MatchCase tells upper and lower case apart.
	MatchCase bool
}

// WebFindResult is what a web view found.
type WebFindResult struct {
	// Found reports whether the page has the text; its match is then selected and in sight.
	Found bool
	// Matches is how many matches the page has, at most WebFindLimit, or 0 where the engine does not say.
	Matches int
}

// WebFindLimit is how many matches a web view counts.
const WebFindLimit = 1000

// NoWebFind is how a platform that cannot find text in a web view's page reports it.
const NoWebFind = "this platform cannot find text in a web view's page"

// WebFindAnswer answers a WebFindText command with what it found, or with err.
func WebFindAnswer(count uint32, found WebFindResult, err error) Event {
	if err != nil {
		return Event{Kind: EventFiles, Count: count, Text: err.Error()}
	}
	return Event{Kind: EventFiles, Count: count, Data: found}
}

// NoWebAnswer is how a platform without web views, or whose engine lacks what it asks, answers a web command that waits for an answer, and whether it is one.
func NoWebAnswer(it *MountItem) (Event, bool) {
	switch it.WebCommand {
	case WebSnapshotPage:
		return Event{Kind: EventFiles, Count: it.Count, Text: NoWebSnapshot}, true
	case WebFindText:
		return Event{Kind: EventFiles, Count: it.Count, Text: NoWebFind}, true
	}
	return Event{}, false
}

// WebInput is input a web view's page takes as the user's hands give it:
// its events are trusted (isTrusted), which no script it runs can make.
type WebInput struct {
	Kind WebInputKind
	// Point is where pointer input is, in CSS pixels from the viewport's top left, as getBoundingClientRect reports.
	Point Point
	// Button is what a click, a down or an up presses, none being the primary (left) button, and what a move holds down: none hovers, another drags.
	Button MouseButton
	// Clicks is a click's count: 0 or 1 is a single click, 2 a double click, each press before it sent as the user's would be.
	Clicks int
	// Delta is how far a wheel scrolls, in CSS pixels, as WheelEvent.deltaX and deltaY report: positive is right and down.
	Delta Point
	// Modifiers are the modifier keys held for a key or pointer input.
	Modifiers Modifiers
	// Text is what WebInputText types.
	Text string
	// Key is what WebInputKey presses, as KeyboardEvent.key names it: a character, or Enter, Tab, Escape, Backspace, Delete, ArrowLeft, ArrowRight, ArrowUp, ArrowDown, Home, End, PageUp, PageDown or F1 to F12.
	Key string
}

// WebInputKind is what a WebInput gives.
type WebInputKind uint8

const (
	// WebInputClick presses and releases Button at Point, Clicks times.
	WebInputClick WebInputKind = iota
	// WebInputText types Text into what has the page's focus.
	WebInputText
	// WebInputKey presses and releases Key.
	WebInputKey
	// WebInputMove moves the pointer to Point, holding Button.
	WebInputMove
	// WebInputDown presses Button at Point, starting a drag.
	WebInputDown
	// WebInputUp releases Button at Point, ending a drag.
	WebInputUp
	// WebInputWheel turns the wheel by Delta at Point.
	WebInputWheel
)

// WebInputFeatures are the trusted input a platform's web views take beyond what Environment.CanSendInput reports: a primary click, text and a key without modifiers.
type WebInputFeatures uint8

const (
	// WebInputFeatureButtons is the secondary and middle buttons.
	WebInputFeatureButtons WebInputFeatures = 1 << iota
	// WebInputFeatureMultiClick is a click's count above one.
	WebInputFeatureMultiClick
	// WebInputFeatureKeyModifiers is modifier keys held for a key.
	WebInputFeatureKeyModifiers
	// WebInputFeaturePointerModifiers is modifier keys held for pointer input.
	WebInputFeaturePointerModifiers
	// WebInputFeatureHover is a move with no button held.
	WebInputFeatureHover
	// WebInputFeatureDrag is a down, an up and a move holding a button.
	WebInputFeatureDrag
	// WebInputFeatureWheel is the wheel.
	WebInputFeatureWheel

	// WebInputFeaturesAll is every feature.
	WebInputFeaturesAll = WebInputFeatureButtons | WebInputFeatureMultiClick | WebInputFeatureKeyModifiers | WebInputFeaturePointerModifiers | WebInputFeatureHover | WebInputFeatureDrag | WebInputFeatureWheel
)

// Gives reports whether a platform with f delivers in. The back and forward buttons are never delivered.
func (f WebInputFeatures) Gives(in WebInput) bool {
	var need WebInputFeatures
	switch in.Kind {
	case WebInputText:
		return true
	case WebInputKey:
		if in.Modifiers != (Modifiers{}) {
			need = WebInputFeatureKeyModifiers
		}
		return f&need == need
	case WebInputClick:
		if in.Clicks > 1 {
			need = WebInputFeatureMultiClick
		}
	case WebInputDown, WebInputUp:
		need = WebInputFeatureDrag
	case WebInputMove:
		need = WebInputFeatureHover
		if in.Button != MouseButtonNone {
			need = WebInputFeatureDrag
		}
	case WebInputWheel:
		need = WebInputFeatureWheel
	default:
		return false
	}
	switch in.Button {
	case MouseButtonNone, MouseButtonLeft:
	case MouseButtonRight, MouseButtonMiddle:
		need |= WebInputFeatureButtons
	default:
		return false
	}
	if in.Modifiers != (Modifiers{}) {
		need |= WebInputFeaturePointerModifiers
	}
	return f&need == need
}

// WebBridge is the script a platform runs at the start of every page
// before the app's, given post, the JavaScript expression of a function
// that sends its string argument to the app.
func WebBridge(post string) string {
	return "window.nsgo = window.nsgo || { postMessage: function (data) { (" + post + ")(String(data)); } };"
}

// WebEvaluateScripts are the scripts that together run script in a page as an expression and post its answer through the bridge, marker first: its result as JSON, a promise's once settled, or what it threw (decoded by WebEvaluateAnswer). They are WebInjectJavaScript commands to run in order.
//
// script is in the second as source, never as a string given to eval, which a page's Content Security Policy refuses without 'unsafe-eval' (as Trusted Types do). A script that does not parse runs none of its own code to say so, and platforms do not all report it, so the first leaves in the page what takes the answer, which the second uses up as it runs, and the third, finding it still there, answers with a syntax error. A page left between them has none, and gets no answer.
func WebEvaluateScripts(script, marker string) [3]string {
	take := "window[" + JSString(marker) + "]"
	// The semicolon a statement may end in is no part of its expression. The newline below ends a line comment.
	source := strings.TrimRight(strings.ToValidUTF8(script, "\uFFFD"), "; \t\r\n")
	return [3]string{
		webEvaluateHead + JSString(marker) + ` + JSON.stringify(answer)); };
  var fail = function (e) { send({ error: String(e && e.message !== undefined ? e.message : e) }); };
  ` + take + ` = function (run) {
    delete ` + take + `;
    if (!run) { fail(` + JSString(webEvaluateSyntax) + `); return; }
    try {
      Promise.resolve(run()).then(function (v) {
        var json;
        try { json = JSON.stringify(v === undefined ? null : v); } catch (e) { fail(e); return; }
        if (json === undefined) { fail("the result is no JSON value"); return; }
        send({ json: json });
      }, fail);
    } catch (e) { fail(e); }
  };
})();`,
		webEvaluateNext + take + " && " + take + "(() => (\n" + source + "\n));",
		webEvaluateNext + take + " && " + take + "();",
	}
}

const (
	// webEvaluateHead starts the first of every WebEvaluateScripts, up to its marker.
	webEvaluateHead = `(function () {
  var bridge = window.nsgo, post = bridge && bridge.postMessage;
  if (!post) return;
  var send = function (answer) { post.call(bridge, `
	// webEvaluateNext starts the others.
	webEvaluateNext = "/* nsgo evaluate */ "
	// webEvaluateSyntax is the error of a script that does not parse.
	webEvaluateSyntax = "SyntaxError: the script is not a JavaScript expression (put statements in a function: (() => { ... })())"
)

// WebEvaluateFollows reports whether script follows the first of WebEvaluateScripts, whose answer is also its answer, for a backend that has no page to run it in.
func WebEvaluateFollows(script string) bool { return strings.HasPrefix(script, webEvaluateNext) }

// WebEvaluateMarker returns the marker of the first script WebEvaluateScripts made, for a backend that has no page to run it in and answers it with WebEvaluateFailure instead.
func WebEvaluateMarker(script string) (string, bool) {
	rest, ok := strings.CutPrefix(script, webEvaluateHead)
	if !ok || !strings.HasPrefix(rest, `"`) {
		return "", false
	}
	for i := 1; i < len(rest); i++ {
		switch rest[i] {
		case '\\':
			i++
		case '"':
			// JSString's literals are JSON's.
			var marker string
			if json.Unmarshal([]byte(rest[:i+1]), &marker) != nil {
				return "", false
			}
			return marker, true
		}
	}
	return "", false
}

// WebEvaluateFailure is what a page posts when the script after marker threw message, as WebEvaluateAnswer decodes it.
func WebEvaluateFailure(marker, message string) string {
	answer, _ := json.Marshal(map[string]string{"error": message})
	return marker + string(answer)
}

// WebEvaluateUnsupported is WebEvaluateFailure for a platform that provides no
// web view host, so WebEvaluateAnswer wraps errors.ErrUnsupported.
func WebEvaluateUnsupported(marker, message string) string {
	answer, _ := json.Marshal(struct {
		Error       string `json:"error"`
		Unsupported bool   `json:"unsupported"`
	}{Error: message, Unsupported: true})
	return marker + string(answer)
}

// WebEvaluateAnswer decodes what WebEvaluateScripts posted after its
// marker: the result as JSON, or the error the script threw.
func WebEvaluateAnswer(answer string) (string, error) {
	var a struct {
		JSON        *string `json:"json"`
		Error       *string `json:"error"`
		Unsupported bool    `json:"unsupported"`
	}
	if err := json.Unmarshal([]byte(answer), &a); err != nil {
		return "", err
	}
	switch {
	case a.Error != nil:
		if a.Unsupported {
			return "", fmt.Errorf("%s: %w", *a.Error, errors.ErrUnsupported)
		}
		return "", errors.New(*a.Error)
	case a.JSON == nil:
		return "", errors.New("nsgo: a web view's answer holds no result")
	}
	return *a.JSON, nil
}

// webDialogRunes is how much of a page's message a dialog shows, about what fills one without pushing its buttons off a screen.
const webDialogRunes, webDialogLines = 1000, 20

// WebDialogText is a page's message as a dialog of the app's shows it, cut short with an ellipsis as browsers do: a page picks its length, and must not hide the buttons.
func WebDialogText(s string) string {
	lines, runes := 1, 0
	for i, r := range s {
		if r == '\n' {
			lines++
		}
		if runes++; runes > webDialogRunes || lines > webDialogLines {
			return strings.TrimRight(s[:i], " \t\r\n") + "…"
		}
	}
	return s
}

// WebMessageScript is the script WebPostMessage runs in the page.
func WebMessageScript(data string) string {
	return "window.dispatchEvent(new MessageEvent('message', { data: " + JSString(data) + " }));"
}

// JSString quotes s as a JavaScript string literal.
func JSString(s string) string {
	b := make([]byte, 0, len(s)+2)
	b = append(b, '"')
	for _, r := range s {
		switch {
		case r == '"':
			b = append(b, '\\', '"')
		case r == '\\':
			b = append(b, '\\', '\\')
		case r == '\n':
			b = append(b, '\\', 'n')
		case r == '\r':
			b = append(b, '\\', 'r')
		case r < 0x20 || r == 0x2028 || r == 0x2029:
			const hex = "0123456789abcdef"
			b = append(b, '\\', 'u', hex[r>>12&15], hex[r>>8&15], hex[r>>4&15], hex[r&15])
		default:
			b = append(b, string(r)...)
		}
	}
	return string(append(b, '"'))
}
