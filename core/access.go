package core

import (
	"path/filepath"
	goruntime "runtime"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// Access says what code under a scope may reach (NSH's nsh_core::access): a host gives it to code it did not write, such as a plugin, with Scope.ProvideAccess. Without one, as for an app's own code, everything is allowed. Core checks it where each request is made, whoever makes it, so a Go component showing the code's data is held to it too: images, videos and web views refused show nothing and report OnError, and the services fail as AccessDenied or answer as the system would with nothing there.
//
// Allows is asked about a web view's source, not about where its pages go: the platform decides those as they start, from WebHosts and, for the about:, blob: and data: pages a page makes itself, AccessWebSchemes.
//
// Elements are held by the Access of the owner that rendered them, services by the running owner's, the one whose render, effect, handler or Run is running, or outside one by that of the scope they are called on. A Host's handlers run outside the owner that called them, so they are held to the scope they call services on.
type Access interface {
	// Allows reports whether req is granted. It is called on the engine's
	// goroutine and may also be called from image-loading worker goroutines
	// when validating HTTP redirects or local files, so it must read only
	// immutable state.
	Allows(req AccessRequest) bool
	// WebHosts are the hosts a web view's pages may navigate to at the top level: "*", "*.example.com" or a host. The platform refuses navigations to other http and https hosts, and to other schemes but the pages' own (AccessWebSchemes) and the app's (Scope.ServeScheme), as they start.
	WebHosts() []string
}

// AccessWebSchemes is an Access that also says which pages of their own making a web view's pages may navigate to at the top level, by scheme: "about", "blob" and "data"; other names are ignored. The platform refuses the rest as they start, as it refuses hosts WebHosts leaves out, but for an about: page on Linux, which WebKitGTK shows before the app can tell the top level's navigation from a frame's: it is refused as it commits, posts nothing, reports no load start or navigation state, and the view goes back to the page before it. An Access without WebSchemes allows all three; one whose WebSchemes returns nil allows none. The app's own sources, WebView.Source and what Ref.Load loads, and the schemes it serves (Scope.ServeScheme) are not held to it, nor are a page's frames, nor, on the native backends, Ref.Reload, GoBack and GoForward taking the view to such a source's page again. A page reloading itself or stepping through its history is held to it, but on Android, which checks neither, and on Apple platforms for a reload of the app's source. On the web, restricted HTML and data:text/html sources enforce WebHosts and WebSchemes in the frame's sandbox, Content-Security-Policy and navigation bridge, while remote http(s) iframe pages keep the sandbox's popup, download and top-navigation blocks but hide their subsequent in-frame navigations behind the browser's same-origin policy.
type AccessWebSchemes interface {
	Access
	WebSchemes() []string
}

// AccessRequest is what Access is asked for.
type AccessRequest struct {
	// Permission is the capability asked for: AccessNetwork, ...
	Permission string
	// Resource is what is asked of it: a URL, a host handler's name, or
	// with AccessMedia "microphone" or "camera"; "" for a capability
	// with none.
	Resource string
	// Method is a network request's HTTP method, AccessInput for a web view's trusted input, AccessMedia for what its pages capture, or AccessCookies for a cookie the web views' store takes.
	Method string
}

// The capabilities Access is asked for, by NSH's keys.
const (
	// AccessNetwork is fetch and the images and videos loaded from the
	// network, by URL.
	AccessNetwork = "network"
	// AccessFS is local files read for media (images, videos, audio and menu
	// item icons) under granted roots, with AccessRead as Method and the
	// symlink-resolved canonical local file path as Resource. With AccessOpen as Method it is the files and folders OpenFile and desktop.RevealFile hand to other apps, by their resolved path too.
	AccessFS = "fs"
	// AccessWebView is the pages a web view shows, by URL, with AccessInput the trusted input Ref.SendInput gives them, with AccessMedia the devices WebView.Media lets them capture, and with AccessCookies the cookies SetWebCookies writes and WebCookies lists, by a URL each goes to, "" standing for the whole store WebCookies lists and ClearWebsiteData clears.
	AccessWebView = "webview"
	// AccessOpenURL is OpenURL, by URL.
	AccessOpenURL = "openUrl"
	// AccessClipboard is reading and writing the system clipboard.
	AccessClipboard = "clipboard"
	// AccessPicker is the system's photo, camera and file pickers, and its code scanner.
	AccessPicker = "picker"
	// AccessSpeech is the microphone and the speech recognizer.
	AccessSpeech = "speech"
	// AccessTextToSpeech is speaking text aloud with the system's voices (Speak), refused with SpeakNotAllowed, and listing them (Voices).
	AccessTextToSpeech = "textToSpeech"
	// AccessStatusBar is setting the status bar.
	AccessStatusBar = "statusBar"
	// AccessNotifications is system notifications and the app's badge.
	AccessNotifications = "notifications"
	// AccessBiometrics is Face ID, Touch ID and device biometric unlock.
	AccessBiometrics = "biometrics"
	// AccessSignInWithApple is Sign in with Apple and its credentials' states.
	AccessSignInWithApple = "signInWithApple"
	// AccessSignInWithGoogle is native Google ID token sign-in (SignInWithGoogle).
	AccessSignInWithGoogle = "signInWithGoogle"
	// AccessPurchases is in-app purchases: the store's products, buying them, their transactions and updates.
	AccessPurchases = "purchases"
	// AccessAgeRange is the platform's declared age range and supervision signals (RequestAgeRange).
	AccessAgeRange = "ageRange"
	// AccessSecrets is the app's secure store (Scope.Secrets), with Resource the service of a refused item.
	AccessSecrets = "secrets"
	// AccessPermissions is checking, asking for and opening the settings of the system's permissions, by the permission's key (AccessRequest.Resource), and guiding the user to give them.
	AccessPermissions = "permissions"
	// AccessOverlay is windows over other apps on Android (OpenOverlay), and desktop windows that let the pointer through to them (SetWindowPointerEvents), which a sandbox host need not offer the code it runs.
	AccessOverlay = "overlay"
	// AccessAudio is the audio package's sounds and players, refused with AudioNotAllowed.
	AccessAudio = "audio"
	// AccessGamepad is reading connected game controllers and their per-frame input (package gamepad).
	AccessGamepad = "gamepad"
	// AccessBluetooth is Bluetooth Low Energy scanning, connections and GATT operations (package ble).
	AccessBluetooth = "bluetooth"
	// AccessAuthSession is signing in through the system's authentication session (AuthSession).
	AccessAuthSession = "authSession"
	// AccessMiniProgramSignIn permits requesting a mini program host login code.
	AccessMiniProgramSignIn = "miniProgramSignIn"
	// AccessHost is the host's handlers, by name (CallHost, PostHost).
	AccessHost = "host"
	// AccessLocation is the location fixes Locate and WatchLocation give and PermissionLocation, AccessBackgroundLocation a stream that goes on in the background and PermissionBackgroundLocation, and AccessMotion raw/fitness samples and their PermissionMotion and PermissionActivityRecognition grants.
	AccessLocation           = "location"
	AccessBackgroundLocation = "backgroundLocation"
	AccessMotion             = "motion"
	// AccessBackgroundMotion permits explicit finite background motion streams.
	AccessBackgroundMotion = "backgroundMotion"
	// AccessFrontmostApp is the application in front on the desktop (Scope.FrontmostApp and Scope.CanReadFrontmostApp), as it says what else the user runs.
	AccessFrontmostApp = "frontmostApp"
	// AccessServiceDiscovery is DNS-SD advertising and browsing by service type.
	AccessServiceDiscovery = "serviceDiscovery"
	// AccessCursorPoint is the pointer position outside the app's windows (desktop.CursorPoint).
	AccessCursorPoint = "cursorPoint"
	// AccessIdleTime is the time since the user's last input in any app (desktop.IdleTime, desktop.CanReadIdleTime, desktop.WatchIdle and desktop.CanWatchIdle), as it says whether the user is at the computer.
	AccessIdleTime = "idleTime"
	// AccessWatchPointer is observing pointer events across other apps (desktop.WatchPointer and desktop.CanWatchPointer).
	AccessWatchPointer = "watchPointer"
	// AccessRemovableStorage is the removable volumes and USB mass-storage devices attached (Env.RemovableStorage and Scope.OnRemovableStorageChange), as their names, IDs and paths say what the user plugs in.
	AccessRemovableStorage = "removableStorage"
)

// AccessInput is AccessRequest.Method for a web view's trusted input, AccessMedia for the devices its pages capture, AccessCookies for writing, listing or clearing the store every web view of the app shares, which a sandbox host grants only on purpose, AccessRead for reading local media files under AccessFS, and AccessOpen for opening a file or folder in its default app or showing it in the file manager under AccessFS. Opening a program or a script runs it, outside what holds the code that asked, so an Access allows AccessOpen only on purpose.
const (
	AccessInput   = "input"
	AccessMedia   = "media"
	AccessCookies = "cookies"
	AccessRead    = "read"
	AccessOpen    = "open"
)

// accessKey is where ProvideAccess keeps an owner's Access.
type accessKey struct{}

// ProvideAccess holds the current owner and what it owns to a: what they
// render and the services they call, until the owner is disposed. An
// owner below with an Access of its own is held to both.
func (cx *Scope) ProvideAccess(a Access) {
	if a == nil {
		return
	}
	o := cx.current()
	if outer := accessOf(o); outer != nil {
		a = bothAccess{outer, a}
	}
	if o.values == nil {
		o.values = map[any]any{}
	}
	o.values[accessKey{}] = a
	cx.rt.restricted = true
	cx.rt.gate = gateScopes
	cx.rt.access = &activeAccessHooks
}

// CheckAccess returns AccessDenied when the current owner's Access refuses req, for the requests core does not make itself, such as a fetch a script runtime makes for its code. Call it on the graph's goroutine, as it reads the current owner; Scope.Post enters the receiving scope on that goroutine.
func (cx *Scope) CheckAccess(req AccessRequest) error {
	if !cx.rt.restricted {
		return nil
	}
	return refusal(accessOf(cx.current()), req)
}

// accessOf is the Access nearest o, nil for none.
func accessOf(o *Scope) Access {
	if o == nil || !o.rt.restricted {
		return nil
	}
	for s := o; s != nil; s = s.parent {
		if a, ok := s.values[accessKey{}]; ok {
			return a.(Access)
		}
	}
	return nil
}

// refusal is AccessDenied when a refuses req.
func refusal(a Access, req AccessRequest) error {
	if a == nil || a.Allows(req) {
		return nil
	}
	resource := req.Resource
	if req.Method == AccessInput {
		resource = AccessInput
	}
	return AccessDenied(req.Permission, resource)
}

// A service is a kind of request core's services make for code an Access may hold. Each such service asks gate for its kind before it reaches the platform, and services says how each kind is held, so a kind missing there is refused to held code rather than allowed. gate_test.go lists every exported Scope method as gated, with its kind, or exempt, with why.
type service string

// The services core holds to Access.
const (
	serviceOpenURL            service = "openURL"
	serviceStatusBar          service = "statusBar"
	serviceNotifications      service = "notifications"
	serviceBiometrics         service = "biometrics"
	serviceSignInWithApple    service = "signInWithApple"
	serviceSignInWithGoogle   service = "signInWithGoogle"
	servicePurchases          service = "purchases"
	serviceAgeRange           service = "ageRange"
	serviceSecrets            service = "secrets"
	servicePermissions        service = "permissions"
	serviceHost               service = "host"
	serviceImage              service = "image"
	serviceClipboard          service = "clipboard"
	servicePicker             service = "picker"
	serviceSpeech             service = "speech"
	serviceSpeak              service = "speak"
	serviceOverlay            service = "overlay"
	serviceAudio              service = "audio"
	serviceAuthSession        service = "authSession"
	serviceMiniProgramSignIn  service = "miniProgramSignIn"
	serviceLocation           service = "location"
	serviceBackgroundLocation service = "backgroundLocation"
	serviceMotion             service = "motion"
	serviceBackgroundMotion   service = "backgroundMotion"
	serviceWebCookies         service = "webCookies"
	serviceFrontmostApp       service = "frontmostApp"
	serviceDiscovery          service = "serviceDiscovery"
	serviceCursorPoint        service = "cursorPoint"
	serviceIdleTime           service = "idleTime"
	serviceWatchPointer       service = "watchPointer"
	serviceRemovableStorage   service = "removableStorage"
	serviceStore              service = "store"
	serviceCloudStore         service = "cloudStore"
	serviceOpenFile           service = "openFile"
	serviceRevealFile         service = "revealFile"
	serviceTrashFile          service = "trashFile"
	serviceShare              service = "share"
	serviceInstallPackage     service = "installPackage"
	serviceLaunchAtLogin      service = "launchAtLogin"
	serviceHotKey             service = "hotKey"
	serviceTray               service = "tray"
)

// serviceRule is how core holds a kind of service to Access.
type serviceRule struct {
	// permission is the capability Access is asked for, with the request's resource.
	permission string
	// source says the resource is a URL the service loads, held as an element's source is (sourceRefusal).
	source bool
	// method is the request's Method, with the request's resource.
	method string
	// runtimeOnly says core lets the service through and only a sandbox host's runtime asks Access for it, as a Go component's copy, paste, pickers and microphone act on the user's own input.
	runtimeOnly bool
	// unrestrictedOnly says no Access may grant this service: any restricted owner is refused outright with AccessDenied.
	unrestrictedOnly bool
}

type accessHooks struct {
	resolveSource    func(o *Scope, permission, uri string) (string, error)
	refuseSource     func(t *Tree, n *node, permission string, uri, refused *string, report func(error))
	refuseImage      func(t *Tree, n *node, src *ImageSource, refused *string, report func(error))
	refuseImageOwner func(t *Tree, owner *Scope, src *ImageSource)
}

var activeAccessHooks = accessHooks{
	resolveSource:    resolveSourceImpl,
	refuseSource:     (*Tree).refuseSourceImpl,
	refuseImage:      (*Tree).refuseImageImpl,
	refuseImageOwner: (*Tree).refuseImageOwnerImpl,
}

// serviceRuleOf returns how gate holds kind, or false when kind is unknown.
func serviceRuleOf(kind service) (serviceRule, bool) {
	switch kind {
	case serviceOpenURL:
		return serviceRule{permission: AccessOpenURL}, true
	case serviceStatusBar:
		return serviceRule{permission: AccessStatusBar}, true
	case serviceNotifications:
		return serviceRule{permission: AccessNotifications}, true
	case serviceBiometrics:
		return serviceRule{permission: AccessBiometrics}, true
	case serviceSignInWithApple:
		return serviceRule{permission: AccessSignInWithApple}, true
	case serviceSignInWithGoogle:
		return serviceRule{permission: AccessSignInWithGoogle}, true
	case servicePurchases:
		return serviceRule{permission: AccessPurchases}, true
	case serviceAgeRange:
		return serviceRule{permission: AccessAgeRange}, true
	case serviceSecrets:
		return serviceRule{permission: AccessSecrets}, true
	case servicePermissions:
		return serviceRule{permission: AccessPermissions}, true
	case serviceHost:
		return serviceRule{permission: AccessHost}, true
	case serviceImage:
		return serviceRule{permission: AccessNetwork, source: true}, true
	case serviceClipboard:
		return serviceRule{permission: AccessClipboard, runtimeOnly: true}, true
	case servicePicker:
		return serviceRule{permission: AccessPicker, runtimeOnly: true}, true
	case serviceSpeech:
		return serviceRule{permission: AccessSpeech, runtimeOnly: true}, true
	case serviceSpeak:
		return serviceRule{permission: AccessTextToSpeech}, true
	case serviceOverlay:
		return serviceRule{permission: AccessOverlay}, true
	case serviceAudio:
		return serviceRule{permission: AccessAudio}, true
	case serviceAuthSession:
		return serviceRule{permission: AccessAuthSession}, true
	case serviceMiniProgramSignIn:
		return serviceRule{permission: AccessMiniProgramSignIn}, true
	case serviceLocation:
		return serviceRule{permission: AccessLocation}, true
	case serviceBackgroundLocation:
		return serviceRule{permission: AccessBackgroundLocation}, true
	case serviceMotion:
		return serviceRule{permission: AccessMotion}, true
	case serviceBackgroundMotion:
		return serviceRule{permission: AccessBackgroundMotion}, true
	case serviceWebCookies:
		return serviceRule{permission: AccessWebView, method: AccessCookies}, true
	case serviceFrontmostApp:
		return serviceRule{permission: AccessFrontmostApp}, true
	case serviceDiscovery:
		return serviceRule{permission: AccessServiceDiscovery}, true
	case serviceCursorPoint:
		return serviceRule{permission: AccessCursorPoint}, true
	case serviceIdleTime:
		return serviceRule{permission: AccessIdleTime}, true
	case serviceWatchPointer:
		return serviceRule{permission: AccessWatchPointer}, true
	case serviceRemovableStorage:
		return serviceRule{permission: AccessRemovableStorage}, true
	case serviceStore:
		return serviceRule{permission: string(serviceStore), unrestrictedOnly: true}, true
	case serviceCloudStore:
		return serviceRule{permission: string(serviceCloudStore), unrestrictedOnly: true}, true
	case serviceOpenFile:
		return serviceRule{permission: AccessFS, method: AccessOpen}, true
	case serviceRevealFile:
		return serviceRule{permission: AccessFS, method: AccessOpen}, true
	case serviceTrashFile:
		return serviceRule{permission: string(serviceTrashFile), unrestrictedOnly: true}, true
	case serviceShare:
		return serviceRule{permission: string(serviceShare), unrestrictedOnly: true}, true
	case serviceInstallPackage:
		return serviceRule{permission: string(serviceInstallPackage), unrestrictedOnly: true}, true
	case serviceLaunchAtLogin:
		return serviceRule{permission: string(serviceLaunchAtLogin), unrestrictedOnly: true}, true
	case serviceHotKey:
		return serviceRule{permission: string(serviceHotKey), unrestrictedOnly: true}, true
	case serviceTray:
		return serviceRule{permission: string(serviceTray), unrestrictedOnly: true}, true
	}
	return serviceRule{}, false
}

// gate is the refusal of a service of kind for resource by the running owner's Access (and cx's own when they differ), as services holds it; a kind services lacks is refused.
func (cx *Scope) gate(kind service, resource string) error {
	if cx.rt.gate == nil {
		return nil
	}
	return cx.rt.gate(cx, kind, resource)
}

// gateScopes is gate once an owner holds an Access, which ProvideAccess sets as the runtime's, so an app that never restricts its code links none of the checks.
func gateScopes(cx *Scope, kind service, resource string) error {
	o := cx.current()
	if err := gateScope(o, kind, resource); err != nil {
		return err
	}
	if o != cx {
		return gateScope(cx, kind, resource)
	}
	return nil
}

func gateScope(o *Scope, kind service, resource string) error {
	a := accessOf(o)
	if a == nil {
		return nil
	}
	rule, ok := serviceRuleOf(kind)
	switch {
	case !ok:
		return AccessDenied(string(kind), resource)
	case rule.unrestrictedOnly:
		return AccessDenied(rule.permission, resource)
	case rule.runtimeOnly:
		return nil
	case rule.source:
		return sourceRefusal(o, rule.permission, resource)
	}
	return refusal(a, AccessRequest{Permission: rule.permission, Resource: resource, Method: rule.method})
}

// denied reports whether gate refuses a service of kind for resource, logging the first refusal of each kind.
func (cx *Scope) denied(kind service, resource string) bool {
	err := cx.gate(kind, resource)
	if err == nil {
		return false
	}
	if !cx.rt.refusals[kind] {
		if cx.rt.refusals == nil {
			cx.rt.refusals = map[service]bool{}
		}
		cx.rt.refusals[kind] = true
		logging.Warnf("nsgo: %v", err)
	}
	return true
}

// bothAccess allows what both allow.
type bothAccess struct{ outer, inner Access }

func (b bothAccess) Allows(req AccessRequest) bool { return b.outer.Allows(req) && b.inner.Allows(req) }

func (b bothAccess) WebHosts() []string {
	return driver.IntersectHosts(b.outer.WebHosts(), b.inner.WebHosts())
}

func (b bothAccess) WebSchemes() []string {
	return driver.IntersectSchemes(webSchemes(b.outer), webSchemes(b.inner))
}

// webSchemes are the page schemes a allows, in lower case and without names AccessWebSchemes does not know: all of them for an Access without WebSchemes.
func webSchemes(a Access) []string {
	if s, ok := a.(AccessWebSchemes); ok {
		return driver.IntersectSchemes(s.WebSchemes(), driver.PageSchemes)
	}
	return driver.PageSchemes
}

// sourceRefusal is the refusal of what a node of owner o loads from uri.
func sourceRefusal(o *Scope, permission, uri string) error {
	_, err := resolveSource(o, permission, uri)
	return err
}

// isURLScheme reports whether s is a multi-character RFC 3986 scheme, so a
// single-letter Windows drive prefix ("C:") is treated as a local path.
func isURLScheme(s string) bool {
	if len(s) < 2 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		letter := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
		digit := '0' <= c && c <= '9'
		if i == 0 {
			if !letter {
				return false
			}
			continue
		}
		if !letter && !digit && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

// resolveSource validates uri against the Access of owner o and returns the
// exact canonical URL to load: http(s) URLs are canonicalized and checked
// against permission ("GET"); for media (AccessNetwork), file: URLs and bare
// absolute local paths are symlink-resolved, checked against AccessFS ("read")
// and returned as canonical file:/// URLs; bytes (data:, blob:) and valid
// bundled assets (asset:) need no grant. Web views (AccessWebView) also allow
// about: and registered ServeScheme schemes, and never allow local fs.read
// files.
func resolveSource(o *Scope, permission, uri string) (string, error) {
	if o == nil || !o.rt.restricted || o.rt.access == nil || uri == "" {
		return uri, nil
	}
	return o.rt.access.resolveSource(o, permission, uri)
}

func resolveSourceImpl(o *Scope, permission, uri string) (string, error) {
	a := accessOf(o)
	if a == nil || uri == "" {
		return uri, nil
	}
	return resolveSourceWithAccess(a, o, permission, uri)
}

func resolveSourceWithAccess(a Access, o *Scope, permission, uri string) (string, error) {
	if a == nil || uri == "" {
		return uri, nil
	}
	if scheme, _, ok := strings.Cut(uri, ":"); ok && isURLScheme(scheme) {
		switch strings.ToLower(scheme) {
		case "data", "blob":
			return uri, nil
		case "asset":
			if _, err := driver.ParseAssetURI(uri); err != nil {
				return "", AccessDenied(permission, uri)
			}
			return uri, nil
		case "about":
			if permission == AccessWebView {
				return uri, nil
			}
			return "", AccessDenied(permission, uri)
		case "http", "https":
			canon, err := driver.CanonicalHTTPURL(uri)
			if err != nil {
				return "", AccessDenied(permission, uri)
			}
			if err := refusal(a, AccessRequest{Permission: permission, Resource: canon, Method: "GET"}); err != nil {
				return "", err
			}
			return canon, nil
		case "file":
			if permission != AccessNetwork {
				return "", AccessDenied(permission, uri)
			}
			return resolveLocalFileGrant(a, uri)
		}
		if permission == AccessWebView && o != nil && servesWebScheme(o, strings.ToLower(scheme)) {
			return uri, nil
		}
		return "", AccessDenied(permission, uri)
	}
	if permission != AccessNetwork {
		return "", AccessDenied(permission, uri)
	}
	return resolveLocalFileGrant(a, uri)
}

func resolveLocalFileGrant(a Access, raw string) (string, error) {
	win := goruntime.GOOS == "windows"
	canonPath, err := driver.ResolveLocalMediaPath(raw, win)
	if err != nil {
		return "", AccessDenied(AccessFS, raw)
	}
	if err := refusal(a, AccessRequest{Permission: AccessFS, Resource: canonPath, Method: AccessRead}); err != nil {
		return "", err
	}
	return driver.CanonicalFileURL(canonPath, win), nil
}

// combinedAccess returns the effective Access for service calls on cx: both
// cx.current()'s Access and cx's own Access when they differ.
func combinedAccess(cx *Scope) Access {
	if !cx.rt.restricted {
		return nil
	}
	o := cx.current()
	ao := accessOf(o)
	if o == cx {
		return ao
	}
	ac := accessOf(cx)
	switch {
	case ao == nil:
		return ac
	case ac == nil || ao == ac:
		return ao
	default:
		return bothAccess{ao, ac}
	}
}

// openable is the path OpenFile and RevealFile hand on for path: itself for the app's own code, and with its symlinks resolved for code held to an Access, whose gate then asks about the file that opens. A relative path and one that names nothing are refused to held code like one it was not granted, so the refusal does not say what exists.
func (cx *Scope) openable(path string) (string, error) {
	if combinedAccess(cx) == nil {
		return path, nil
	}
	if !filepath.IsAbs(path) {
		return "", AccessDenied(AccessFS, path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", AccessDenied(AccessFS, path)
	}
	return resolved, nil
}

// imageSourceCheck returns a redirect and local-file validator for a, or nil
// when a is nil. Called by imageload on every HTTP redirect hop and before
// reading restricted local files.
func imageSourceCheck(a Access) func(string) error {
	if a == nil {
		return nil
	}
	win := goruntime.GOOS == "windows"
	return func(raw string) error {
		switch {
		case driver.HasSchemePrefix(raw, "http"), driver.HasSchemePrefix(raw, "https"):
			canon, err := driver.CanonicalHTTPURL(raw)
			if err != nil {
				return AccessDenied(AccessNetwork, raw)
			}
			return refusal(a, AccessRequest{Permission: AccessNetwork, Resource: canon, Method: "GET"})
		case driver.HasSchemePrefix(raw, "file"):
			canonPath, err := driver.ResolveLocalMediaPath(raw, win)
			if err != nil {
				return AccessDenied(AccessFS, raw)
			}
			return refusal(a, AccessRequest{Permission: AccessFS, Resource: canonPath, Method: AccessRead})
		default:
			return AccessDenied(AccessNetwork, raw)
		}
	}
}

// refuseSource validates *uri against the Access of n's owner, replacing it
// with the canonical checked URL when granted, or emptying *uri and having
// report hear each refused URI once after the commit.
func (t *Tree) refuseSource(n *node, permission string, uri, refused *string, report func(error)) {
	if !t.rt.restricted || t.rt.access == nil {
		return
	}
	t.rt.access.refuseSource(t, n, permission, uri, refused, report)
}

func (t *Tree) refuseSourceImpl(n *node, permission string, uri, refused *string, report func(error)) {
	raw := *uri
	resolved, err := resolveSource(n.owner, permission, raw)
	if err == nil {
		*uri = resolved
		return
	}
	if *refused != raw && report != nil && t.rt.post != nil {
		owner := n.owner
		t.rt.post(func() {
			if !owner.Disposed() {
				t.within(owner, func() { report(err) })
			}
		})
	}
	*refused, *uri = raw, ""
}

// refuseImage empties the image sources n's Access refuses, canonicalizes
// granted URIs so backends load the exact URL that was checked, and attaches
// the scope's redirect/local-file validator for imageload.
func (t *Tree) refuseImage(n *node, src *ImageSource, refused *string, report func(error)) {
	if !t.rt.restricted || t.rt.access == nil {
		return
	}
	t.rt.access.refuseImage(t, n, src, refused, report)
}

func (t *Tree) refuseImageImpl(n *node, src *ImageSource, refused *string, report func(error)) {
	if len(src.Data) > 0 || src.Compressed != nil || src.Pixels != nil || src.Offscreen != nil {
		return
	}
	t.refuseSource(n, AccessNetwork, &src.URI, refused, report)
	if src.URI == "" {
		src.Variants = nil
		src.Headers = nil
		driver.SetImageSourceCheck(src, nil)
		return
	}
	var kept map[float32]string
	for scale, uri := range src.Variants {
		if resolved, err := resolveSource(n.owner, AccessNetwork, uri); err == nil {
			if kept == nil {
				kept = map[float32]string{}
			}
			kept[scale] = resolved
		}
	}
	src.Variants = kept
	driver.SetImageSourceCheck(src, imageSourceCheck(accessOf(n.owner)))
}

func (t *Tree) refuseImageOwner(owner *Scope, src *ImageSource) {
	if !t.rt.restricted || t.rt.access == nil {
		return
	}
	t.rt.access.refuseImageOwner(t, owner, src)
}

func (t *Tree) refuseImageOwnerImpl(owner *Scope, src *ImageSource) {
	if len(src.Data) > 0 || src.Compressed != nil || src.Pixels != nil || src.Offscreen != nil {
		return
	}
	a := accessOf(owner)
	if a == nil {
		return
	}
	resolved, err := resolveSourceWithAccess(a, owner, AccessNetwork, src.URI)
	if err != nil {
		src.URI = ""
		src.Variants = nil
		src.Headers = nil
		driver.SetImageSourceCheck(src, nil)
		return
	}
	src.URI = resolved
	var kept map[float32]string
	for scale, uri := range src.Variants {
		if r, err := resolveSourceWithAccess(a, owner, AccessNetwork, uri); err == nil {
			if kept == nil {
				kept = map[float32]string{}
			}
			kept[scale] = r
		}
	}
	src.Variants = kept
	driver.SetImageSourceCheck(src, imageSourceCheck(a))
}
