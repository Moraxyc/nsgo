package nsgo

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/backend"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// View is an app in a native view of a host app's own window, run by the
// host's own event loop: an NSView on macOS, a GtkWidget on Linux, a
// child window on Windows. Go desktop apps embed NSGo apps with it; iOS
// and Android apps embed them with the frameworks `nsgo build -embed`
// makes. Each View is an engine of its own, so a process shows as many
// as it likes, in one window or several. Call its methods on the
// platform's main thread.
type View struct {
	p    backend.View
	host *core.Host
	env  engine.HostEnvironment
}

// NewView makes a view showing app, for a host that runs the platform's
// event loop itself. The host puts Handle in its window and sizes it;
// the app starts once it is there, so settings made before are in its
// first frame. Component, Fonts, Appearance, Parent, DataDir, OnError,
// OnStopped and HostChannel apply; WindowMaterial, WindowSize and HideDock
// are Run's, as are the engine's command-line flags (--nsgo-fps). OnError
// applies to Run's app too. Close the view when the host is done with it.
func NewView(app App, opts ...Option) *View {
	o := options{platform: backend.Options{Appearance: startAppearance()}}
	for _, fn := range opts {
		fn(&o)
	}
	if o.host == nil {
		o.host = core.NewHost()
	}
	return &View{p: backend.NewView(app, o.platform, viewHostOptions(o)), host: o.host}
}

func viewHostOptions(o options) engine.HostOptions {
	return engine.HostOptions{Channel: o.host, Settings: &engine.HostSettings{}, OnError: o.onError, OnStopped: o.onStopped, DataDir: o.dataDir}
}

// Handle returns the native view: an NSView pointer on macOS, a
// GtkWidget pointer on Linux, the child window's HWND on Windows.
func (v *View) Handle() uintptr { return v.p.Handle() }

// Host returns the channel between the host and the app: the app's
// launch parameters, the events the host sends it and the functions it
// calls (core.Scope.CallHost), and the host's URL handler.
func (v *View) Host() *core.Host { return v.host }

// SetLocale has the app format for locale, a BCP 47 tag such as "de-CH",
// in place of the system's language; "" follows the system again. The
// layout direction stays the system's.
func (v *View) SetLocale(locale string) {
	v.env.Locale = locale
	v.p.SetHostEnvironment(v.env)
}

// SetFontScale sets the text size multiplier in place of the system's;
// 0 follows the system again.
func (v *View) SetFontScale(scale float32) {
	v.env.FontScale = scale
	v.p.SetHostEnvironment(v.env)
}

// SetAppearance shows the app light or dark in place of the system's
// appearance, the platform's own chrome in the view too;
// core.AppearanceSystem follows the system again. An appearance the app
// forces still wins.
func (v *View) SetAppearance(a core.Appearance) {
	v.env.Appearance = a
	v.p.SetHostEnvironment(v.env)
}

// SetTokens gives the app the values the host themes it with, which it
// reads with core.Env.Token.
func (v *View) SetTokens(t core.Tokens) { v.p.SetTokens(t) }

// Close stops the app, writing its storage, and destroys its native components and the view. Calling it again does nothing.
func (v *View) Close() {
	v.p.Close()
	engine.SyncStorage()
}

// Parent is the window NewView's view is made in: on Windows, where a
// view is a child window, the HWND of the host's window, which it needs.
// Other platforms ignore it.
func Parent(handle uintptr) Option {
	return func(o *options) { o.platform.Parent = handle }
}

// DataDir keeps a view's app data, its storage included, and its settings (Scope.ConfigDir) in dir rather than in the system's directory for the app's ID, and its logs (Scope.LogsDir) in dir/logs.
func DataDir(dir string) Option {
	return func(o *options) { o.dataDir = dir }
}

// OnError has fn hear each failure Run's or NewView's app does not catch
// with a core.Catch, after it is logged and on the app's goroutine; it must
// not block. A panic reaches fn as a *core.PanicError with its stack.
func OnError(fn func(error)) Option {
	return func(o *options) { o.onError = fn; o.platform.OnError = fn }
}

// OnStopped has fn hear once, after OnError, that the NewView app stopped
// by itself and will not draw again: the engine faulted, or starting the
// app failed and left nothing to show. It runs on the app's goroutine and
// must not block. Closing the view does not call it.
func OnStopped(fn func(error)) Option {
	return func(o *options) { o.onStopped = fn }
}

// HostChannel has a view use h as its channel to the host, made before
// it, rather than a new one.
func HostChannel(h *core.Host) Option {
	return func(o *options) { o.host = h }
}
