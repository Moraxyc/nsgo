//go:build js && wasm

package web

import (
	"math"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/syslocale"
)

// watch is what the page's environment is read from. The page cannot
// tell whether a screen reader runs, so ScreenReader stays false.
type watch struct {
	dark, reduce, contrast, desktop, pointerFine, pointerCoarse js.Value // media query lists
	resolution                                                  js.Value // matches ratio only
	ratio                                                       float64
	// probe is padded by the safe area and as wide as the root font size.
	probe            js.Value
	probeObserver    js.Value
	changed          js.Func
	listeners        listeners
	refreshRate      float64
	measuringDisplay bool
	displayFrameID   js.Value
	displayFrameFn   js.Func
	tzTimer          js.Value
	tzTick           js.Func
	// settings are what Intl says of settingsFor's dates, hours and weeks.
	settingsFor string
	settings    driver.LocaleSettings
	// battery is the page's battery once getBattery resolves; known says whether it did.
	battery       js.Value
	batteryEvents js.Func
	batteryLevel  float64
	batteryCharge bool
	batteryKnown  bool
	batteryClosed bool
	// hardwareKeyboard records that a non-virtual keydown has been seen.
	hardwareKeyboard bool
}

// rtlLanguages are the languages written right to left.
var rtlLanguages = map[string]bool{
	"ar": true, "arc": true, "ckb": true, "dv": true, "fa": true, "he": true, "iw": true,
	"ks": true, "ps": true, "sd": true, "ug": true, "ur": true, "yi": true,
}

// watchStart prepares what the environment is read from. A page the app
// fills extends under notches and system bars, which only then report
// their safe area.
func (s *surface) watchStart(page bool) {
	g := js.Global()
	if meta := s.doc.Call("querySelector", `meta[name="viewport"]`); page && meta.Truthy() {
		content := meta.Call("getAttribute", "content")
		if content.Type() == js.TypeString && !strings.Contains(content.String(), "viewport-fit") {
			meta.Call("setAttribute", "content", content.String()+", viewport-fit=cover")
		}
	}
	w := &s.watch
	w.dark = g.Call("matchMedia", "(prefers-color-scheme: dark)")
	w.reduce = g.Call("matchMedia", "(prefers-reduced-motion: reduce)")
	w.contrast = g.Call("matchMedia", "(prefers-contrast: more), (forced-colors: active)")
	w.desktop = g.Call("matchMedia", "(hover: hover) and (pointer: fine) and (min-width: 600px)")
	w.pointerFine = g.Call("matchMedia", "(pointer: fine)")
	w.pointerCoarse = g.Call("matchMedia", "(pointer: coarse)")
	w.probe = s.doc.Call("createElement", "div")
	if css := g.Get("CSS"); css.Truthy() && css.Get("supports").Type() == js.TypeFunction && css.Call("supports", "color", "AccentColor").Bool() {
		setStyle(w.probe, map[string]string{"color": "AccentColor", "color-scheme": "light dark"})
	}
	setStyle(w.probe, map[string]string{
		"position": "fixed", "left": "0", "top": "0", "visibility": "hidden", "pointer-events": "none",
		"box-sizing": "content-box", "width": "1rem", "height": "0",
		"padding": "env(safe-area-inset-top, 0px) env(safe-area-inset-right, 0px) " +
			"env(safe-area-inset-bottom, 0px) env(safe-area-inset-left, 0px)",
	})
	s.host.Call("appendChild", w.probe)
}

// watchChanges sends the environment again whenever a part of it may
// have changed.
func (s *surface) watchChanges() {
	g, w := js.Global(), &s.watch
	w.changed = js.FuncOf(func(js.Value, []js.Value) any {
		if s.closed {
			return nil
		}
		s.updateEnv()
		return nil
	})
	for _, q := range []js.Value{w.dark, w.reduce, w.contrast, w.desktop, w.pointerFine, w.pointerCoarse} {
		if q.Truthy() && q.Get("addEventListener").Type() == js.TypeFunction {
			q.Call("addEventListener", "change", w.changed)
		}
	}
	s.watchRatio(g.Get("devicePixelRatio").Float())
	w.listeners.on(g, "languagechange", func(js.Value) { s.updateEnv() })
	w.listeners.on(g, "hashchange", func(js.Value) { s.updateEnv() })
	w.listeners.on(g, "popstate", func(js.Value) { s.updateEnv() })
	if keyboard := g.Get("navigator").Get("keyboard"); keyboard.Truthy() && keyboard.Get("addEventListener").Type() == js.TypeFunction {
		w.listeners.on(keyboard, "layoutchange", func(js.Value) {
			s.readKeyboardLayout()
		})
	}
	w.listeners.on(g, "blur", func(js.Value) { s.updateEnv() })
	// Visibility and focus determine the app's lifecycle and can also
	// start a fresh display sample.
	displayChanged := func(js.Value) {
		s.updateEnv()
		s.measureDisplayRate()
	}
	w.listeners.on(g, "resize", displayChanged)
	w.listeners.on(g, "focus", func(js.Value) {
		s.updateEnv()
		s.readKeyboardLayout()
		s.measureDisplayRate()
	})
	w.listeners.on(s.doc, "visibilitychange", displayChanged)
	if screen := g.Get("screen"); screen.Truthy() {
		if screen.Get("addEventListener").Type() == js.TypeFunction {
			w.listeners.on(screen, "change", displayChanged)
		}
		if orientation := screen.Get("orientation"); orientation.Truthy() && eventTarget(orientation) {
			w.listeners.on(orientation, "change", func(js.Value) { s.updateEnv() })
		}
	}
	w.listeners.on(g, "orientationchange", func(js.Value) { s.updateEnv() })
	s.measureDisplayRate()
	s.watchBattery()
	w.listeners.on(g, "pageshow", func(js.Value) { s.updateEnv() })
	// Browsers fire no time-zone change event; re-check lightly while the page stays visible.
	if g.Get("setInterval").Type() == js.TypeFunction {
		w.tzTick = js.FuncOf(func(js.Value, []js.Value) any {
			if !s.closed && s.doc.Get("visibilityState").String() != "hidden" {
				refreshTimeZone()
			}
			return nil
		})
		w.tzTimer = g.Call("setInterval", w.tzTick, timeZoneCheckIntervalMS)
	}
	// A page that loses the focus or hides hears no key, mouse button or drag release, so held ones end then.
	w.listeners.on(g, "blur", func(js.Value) {
		s.aux.Cancel()
		s.releaseKeys(driver.Modifiers{}, true)
		s.releaseMouseButtons()
		s.cancelPan()
	})
	w.listeners.on(s.doc, "visibilitychange", func(js.Value) {
		if s.doc.Get("visibilityState").String() == "hidden" {
			s.aux.Cancel()
			s.releaseKeys(driver.Modifiers{}, true)
			s.releaseMouseButtons()
			s.cancelPan()
		}
	})
	w.listeners.on(s.doc, "fullscreenchange", func(js.Value) { s.updateEnv() })
	w.listeners.on(s.doc, "webkitfullscreenchange", func(js.Value) { s.updateEnv() })
	// A page that hides is the app quitting, unless the browser keeps it
	// in its back-forward cache to show again, where it may also discard
	// it unheard: the OnQuit handlers run then too, kept for the next.
	w.listeners.on(g, "pagehide", func(e js.Value) {
		s.aux.Cancel()
		s.releaseKeys(driver.Modifiers{}, true)
		s.releaseMouseButtons()
		s.cancelPan()
		s.stopHapticPattern()
		if e.Get("persisted").Bool() {
			if s.engine != nil {
				s.quit(s.engine.Hide)
			}
		} else {
			s.unmount()
		}
	})
	if vv := g.Get("visualViewport"); vv.Truthy() {
		w.listeners.on(vv, "resize", func(js.Value) {
			s.updateEnv()
			s.holdPage()
		})
		w.listeners.on(vv, "scroll", func(js.Value) {
			s.updateEnv()
			s.holdPage()
		})
	}
	// The probe's box follows the safe area and the root font size.
	w.probeObserver = g.Get("ResizeObserver").New(w.changed)
	w.probeObserver.Call("observe", w.probe, map[string]any{"box": "border-box"})
}

// watchClose stops all environment watchers, timers, observers and listeners.
func (s *surface) watchClose() {
	g, w := js.Global(), &s.watch
	if w.probeObserver.Truthy() {
		w.probeObserver.Call("disconnect")
		w.probeObserver = js.Undefined()
	}
	if !w.changed.IsUndefined() {
		for _, q := range []js.Value{w.dark, w.reduce, w.contrast, w.desktop, w.pointerFine, w.pointerCoarse, w.resolution} {
			if q.Truthy() && q.Get("removeEventListener").Type() == js.TypeFunction {
				q.Call("removeEventListener", "change", w.changed)
			}
		}
		w.changed.Release()
		w.changed = js.Func{}
	}
	w.dark = js.Undefined()
	w.reduce = js.Undefined()
	w.contrast = js.Undefined()
	w.desktop = js.Undefined()
	w.pointerFine = js.Undefined()
	w.pointerCoarse = js.Undefined()
	w.resolution = js.Undefined()
	w.listeners.release()
	if w.tzTimer.Truthy() {
		if g.Get("clearInterval").Type() == js.TypeFunction {
			g.Call("clearInterval", w.tzTimer)
		}
		w.tzTimer = js.Undefined()
	}
	if !w.tzTick.IsUndefined() {
		w.tzTick.Release()
		w.tzTick = js.Func{}
	}
	s.stopDisplayRate()
	s.stopBattery()
	if w.probe.Truthy() && w.probe.Get("remove").Type() == js.TypeFunction {
		w.probe.Call("remove")
	}
	w.probe = js.Undefined()
}

// A pagehide callback cannot wait for IndexedDB, including a save started
// by OnQuit. Keep the direct wait for the synchronous storage backend.
func (s *surface) quit(fn func()) {
	if s.indexedStorage != nil {
		go fn()
		return
	}
	// The engine may be waiting on a GPU frame's fence, which only the event loop this callback holds completes.
	if gpus.Load() != nil {
		defer s.holdGPUWaits()()
	}
	fn()
}

// watchRatio follows the pixel ratio from ratio on, as a resolution
// query matches one ratio only.
func (s *surface) watchRatio(ratio float64) {
	g, w := js.Global(), &s.watch
	if w.resolution.Truthy() && !w.changed.IsUndefined() {
		w.resolution.Call("removeEventListener", "change", w.changed)
	}
	if s.closed || w.changed.IsUndefined() {
		w.resolution = js.Undefined()
		return
	}
	w.ratio = ratio
	q := "(resolution: " + strconv.FormatFloat(ratio, 'g', -1, 64) + "dppx)"
	w.resolution = g.Call("matchMedia", q)
	if w.resolution.Truthy() && w.resolution.Get("addEventListener").Type() == js.TypeFunction {
		w.resolution.Call("addEventListener", "change", w.changed)
	}
}

// holdPage puts a page that the app fills back in its place after the browser moved it up to show a focused field. The app keeps its fields clear of the keyboard itself (KeyboardHeight), and moved up, its top would be out of sight. WebKit on iOS scrolls even a page that cannot scroll.
func (s *surface) holdPage() {
	if s.closed || !s.whole || s.env.KeyboardHeight == 0 {
		return
	}
	g := js.Global()
	if g.Get("scrollY").Float() != 0 || g.Get("visualViewport").Get("offsetTop").Float() != 0 {
		g.Call("scrollTo", 0, 0)
	}
}

func (s *surface) updateEnv() {
	if s.closed {
		return
	}
	refreshTimeZone()
	if ratio := js.Global().Get("devicePixelRatio").Float(); ratio != s.watch.ratio {
		s.watchRatio(ratio)
		s.measureDisplayRate()
	}
	if env := s.environment(); !env.Equal(s.env) {
		s.applyEnvChange(env)
		if s.engine != nil {
			s.engine.SetEnvironment(env)
		}
	}
}

func (s *surface) applyEnvChange(env driver.Environment) {
	if env.Lifecycle == driver.LifecycleBackground || !env.HapticPatterns {
		s.stopHapticPattern()
	}
	repaint := env.PixelRatio != s.env.PixelRatio
	darkChanged := env.Dark != s.env.Dark
	wasReduced := s.motionReduced()
	lifecycleChanged := env.Lifecycle != s.env.Lifecycle
	s.env = env
	if follow, ok := webCursorFollows.Get(); ok && (repaint || lifecycleChanged) {
		follow(s, nil)
	}
	motionChanged := s.motionReduced() != wasReduced
	for _, v := range s.views {
		if motionChanged && v != nil {
			if vs := v.viewStyle(); vs.Animation.Active() {
				s.setKeyframes(v, vs.Animation)
			}
			if v.viewStyle().Transition.Duration > 0 {
				s.setLook(v)
			}
		}
		if repaint && v != nil && v.kind == driver.KindCanvas {
			if ch := canvases.Load(); ch != nil {
				ch.paint(s, v)
			}
		}
		if repaint && v != nil && v.gl != nil {
			if sh := shaders.Load(); sh != nil {
				sh.shadeLater(s, v)
			}
		}
		if repaint && v != nil && v.gpu != nil {
			if g := gpus.Load(); g != nil {
				g.resize(s, v)
			}
		}
	}
	if repaint || darkChanged {
		s.refreshGlassAppearance()
	}
}

// webInterfaceOrientation reads screen.orientation.type where the browser exposes it.
func webInterfaceOrientation(screen js.Value) driver.Orientation {
	if !screen.Truthy() {
		return 0
	}
	orientation := screen.Get("orientation")
	if !orientation.Truthy() {
		return 0
	}
	typ := orientation.Get("type")
	if typ.Type() != js.TypeString {
		return 0
	}
	return parseScreenOrientation(typ.String())
}

// motionReduced is the app's reduced motion: the page's, or what a test pins over it.
func (s *surface) motionReduced() bool { return driver.Pinned(s.env, s.envPin).ReduceMotion }

// watchBattery follows the page's battery, where the browser exposes its status.
func (s *surface) watchBattery() {
	navigator := js.Global().Get("navigator")
	if !navigator.Truthy() || navigator.Get("getBattery").Type() != js.TypeFunction {
		return
	}
	promise := navigator.Call("getBattery")
	if !promise.Truthy() || promise.Get("then").Type() != js.TypeFunction {
		return
	}
	w := &s.watch
	read := func() {
		if w.batteryClosed || !w.battery.Truthy() {
			return
		}
		level, charging := w.battery.Get("level"), w.battery.Get("charging")
		if level.Type() != js.TypeNumber || charging.Type() != js.TypeBoolean {
			return
		}
		w.batteryLevel = level.Float()
		w.batteryCharge = charging.Bool()
		w.batteryKnown = true
		s.updateEnv()
	}
	w.batteryEvents = js.FuncOf(func(js.Value, []js.Value) any {
		read()
		return nil
	})
	var then, ignore js.Func
	release := func() {
		then.Release()
		ignore.Release()
	}
	then = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer release()
		if w.batteryClosed || len(args) == 0 || !args[0].Truthy() {
			s.stopBattery()
			return nil
		}
		w.battery = args[0]
		// Privacy extensions such as AdGuard answer with a plain object
		// that cannot be listened to; its values are still read once.
		if eventTarget(w.battery) {
			w.battery.Call("addEventListener", "levelchange", w.batteryEvents)
			w.battery.Call("addEventListener", "chargingchange", w.batteryEvents)
		}
		read()
		return nil
	})
	ignore = js.FuncOf(func(js.Value, []js.Value) any {
		defer release()
		s.stopBattery()
		return nil
	})
	promise.Call("then", then, ignore)
}

// stopBattery removes battery listeners and releases its callback once the page closes or getBattery fails.
func (s *surface) stopBattery() {
	w := &s.watch
	w.batteryClosed = true
	if w.battery.Truthy() && eventTarget(w.battery) && w.batteryEvents.Truthy() {
		w.battery.Call("removeEventListener", "levelchange", w.batteryEvents)
		w.battery.Call("removeEventListener", "chargingchange", w.batteryEvents)
	}
	w.battery = js.Undefined()
	if w.batteryEvents.Truthy() {
		w.batteryEvents.Release()
		w.batteryEvents = js.Func{}
	}
}

// eventTarget reports whether v can be listened to, as a page's own
// objects can and a privacy extension's stand-ins may not.
func eventTarget(v js.Value) bool {
	return v.Get("addEventListener").Type() == js.TypeFunction && v.Get("removeEventListener").Type() == js.TypeFunction
}

// webBattery maps a page's battery level and charging flag to a battery.
func webBattery(level float64, charging, known bool) driver.Battery {
	if !known {
		return driver.Battery{}
	}
	l := float32(-1)
	if !math.IsNaN(level) && !math.IsInf(level, 0) && level >= 0 {
		if level > 1 {
			level = 1
		}
		l = float32(level)
	}
	b := driver.Battery{Level: l}
	switch {
	case charging && l >= 1:
		b.State = driver.BatteryFull
	case charging:
		b.State = driver.BatteryCharging
	default:
		b.State = driver.BatteryUnplugged
	}
	return b
}

// environment reads the page's environment.
func (s *surface) environment() driver.Environment {
	g, w := js.Global(), &s.watch
	css := g.Call("getComputedStyle", w.probe)
	length := func(name string) driver.Points {
		f := g.Call("parseFloat", css.Get(name)).Float()
		if math.IsNaN(f) {
			return 0
		}
		return driver.Points(f)
	}
	nav := g.Get("navigator")
	env := driver.Environment{
		HardwareConcurrency: webHardwareConcurrency(nav),
		DeviceMemoryGB:      webDeviceMemoryGB(nav),
		KeyCodeNames:        s.keyCodeNames,
		ScreenColor:         js.Global().Get("EyeDropper").Truthy(),
		Speech:              speechAvailable(),
		// The async Clipboard API's promise and the copy command's result say whether a write happened.
		ClipboardWriteResult: true,
		Speak:                speakAvailable(),
		Gamepads:             nav.Get("getGamepads").Type() == js.TypeFunction,
		Audio:                webAudioAvailable(),
		NowPlaying:           webNowPlayingAvailable(g),
		// AudioBufferSourceNode.start(when) schedules on the output context's clock.
		AudioSchedule:         webAudioAvailable(),
		CanLockPointer:        webCanLockPointer(s.doc),
		CanRenderDrawings:     true,
		CanvasBackend:         driver.CanvasBackendCanvas2D,
		WideColor:             webWideColor(g, s.doc),
		AudioPlaybackControls: webAudioAvailable(),
		AudioRequiresGesture:  webAudioAvailable() && !s.audioGesture,
		HapticPatterns:        hapticPatternsAvailable(nav),
		GPU:                   webGPUAvailable(),
		// Scheduled notifications are kept in memory while the page runs where Notification is available.
		ScheduledNotifications: g.Get("Notification").Truthy(),
		NotificationIcon:       g.Get("Notification").Truthy(),
		NotificationImage:      notificationImageAvailable(g),
		NotificationActions:    notificationActionsAvailable(g, s.worker.url),
		// Browsers on touch screens open the camera for an input's capture.
		Camera:   w.pointerCoarse.Get("matches").Bool(),
		ScanCode: scanCodeAvailable(),
		SafeArea: driver.Edges{
			Top: length("paddingTop"), Right: length("paddingRight"),
			Bottom: length("paddingBottom"), Left: length("paddingLeft"),
		},
		Dark:                    w.dark.Get("matches").Bool(),
		ReduceMotion:            w.reduce.Get("matches").Bool(),
		IncreaseContrast:        w.contrast.Get("matches").Bool(),
		FontScale:               float32(length("width") / 16),
		PixelRatio:              float32(g.Get("devicePixelRatio").Float()),
		OS:                      driver.OSWeb,
		TreeOrder:               true,
		AccessibilityDocuments:  true,
		CanSetPageHead:          s.whole,
		HasWebView:              true,
		HasIsolatedWebDataStore: false,
		// Browser iframes cannot isolate named DataStores, enforce cross-origin
		// navigation/scheme policies, inject CSP into external URLs, serve
		// custom Go scheme handlers, or route per-view proxies.
		WebViewCapabilities:  driver.WebViewCapabilities{},
		CustomCursor:         true,
		CanUseMouseAsTouch:   true,
		AppleKeyboard:        apple,
		HardwareKeyboard:     webHardwareKeyboard(navigatorKeyboardAvailable(g), w.hardwareKeyboard),
		Idiom:                driver.IdiomPhone,
		InterfaceOrientation: webInterfaceOrientation(g.Get("screen")),
		FullScreen:           s.browserFullscreen(),
		CanFullScreen:        s.browserCanFullscreen(),
		Battery:              webBattery(w.batteryLevel, w.batteryCharge, w.batteryKnown),
	}
	if s.whole {
		env.OpenedURL = g.Get("location").Get("href").String()
	}
	if s.history.owned {
		env.PageURL = g.Get("location").Get("href").String()
		if base := s.doc.Call("querySelector", "base[href]"); base.Truthy() {
			env.PageBaseURL = s.doc.Get("baseURI").String()
		}
	}
	env.Displays, env.DisplayID = s.displaySnapshot()
	s.canvasShaders(&env)
	if w.desktop.Get("matches").Bool() {
		env.Idiom = driver.IdiomDesktop
	}
	switch {
	case w.pointerFine.Get("matches").Bool():
		env.Pointer = driver.PointerFine
	case w.pointerCoarse.Get("matches").Bool():
		env.Pointer = driver.PointerCoarse
	default:
		env.Pointer = driver.PointerNone
	}
	simulate(&env, s.simulate)
	switch {
	case s.doc.Get("visibilityState").String() == "hidden":
		env.Lifecycle = driver.LifecycleBackground
	case !s.doc.Call("hasFocus").Bool():
		env.Lifecycle = driver.LifecycleInactive
	}
	// Check the inline declaration first. An unsupported system color would otherwise resolve to inherited text.
	if w.probe.Get("style").Get("color").String() != "" {
		if c, err := driver.ParseColor(css.Get("color").String()); err == nil && !c.IsDeferred() {
			env.AccentColor = c
		}
	}
	if lang := syslocale.System(); lang != "" {
		env.Locale = lang
		primary, _, _ := strings.Cut(strings.ToLower(env.Locale), "-")
		env.RTL = rtlLanguages[primary]
		env.LocaleSettings = s.localeSettings(env.Locale)
	}
	// The keyboard shrinks the visual viewport from the bottom; so does
	// a pinch zoom, which is told apart by its scale.
	if vv := g.Get("visualViewport"); vv.Truthy() && math.Abs(vv.Get("scale").Float()-1) < 0.01 {
		pan := vv.Get("offsetTop").Float()
		if s.whole {
			pan = 0 // holdPage undoes it.
		}
		env.KeyboardHeight = coveredBottom(g.Get("innerHeight").Float(), s.doc.Get("documentElement").Get("clientHeight").Float(), vv.Get("height").Float(), pan)
	}
	return env
}

// webHardwareConcurrency reads navigator.hardwareConcurrency, returning 0 when absent or invalid.
func webHardwareConcurrency(nav js.Value) int {
	if !nav.Truthy() {
		return 0
	}
	v := nav.Get("hardwareConcurrency")
	if v.Type() != js.TypeNumber {
		return 0
	}
	f := v.Float()
	if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0
	}
	return int(f)
}

// webDeviceMemoryGB reads navigator.deviceMemory in gigabytes, returning 0 when absent or invalid.
func webDeviceMemoryGB(nav js.Value) float32 {
	if !nav.Truthy() {
		return 0
	}
	v := nav.Get("deviceMemory")
	if v.Type() != js.TypeNumber {
		return 0
	}
	f := v.Float()
	if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0
	}
	return float32(f)
}

// navigatorKeyboardAvailable reports whether the browser exposes the Keyboard
// API (navigator.keyboard with getLayoutMap).
func navigatorKeyboardAvailable(g js.Value) bool {
	nav := g.Get("navigator")
	if !nav.Truthy() {
		return false
	}
	kb := nav.Get("keyboard")
	return kb.Truthy() && kb.Get("getLayoutMap").Type() == js.TypeFunction
}

// simulate has env report os (Options.OS) as the platform it runs on, its idiom a phone for iOS and Android and a desktop otherwise. The web, or none, leaves env the browser's.
func simulate(env *driver.Environment, os driver.OS) {
	if os == "" || os == driver.OSWeb {
		return
	}
	env.OS, env.Simulated, env.Idiom, env.Pointer = os, true, driver.IdiomDesktop, driver.PointerFine
	env.HardwareKeyboard = true
	if os == driver.OSIOS || os == driver.OSAndroid {
		env.Idiom = driver.IdiomPhone
		env.Pointer = driver.PointerCoarse
		env.CustomCursor = false
		env.HardwareKeyboard = false
	}
}

// localeSettings reads Intl's short date, hour cycle and first day of the week once per locale.
func (s *surface) localeSettings(locale string) driver.LocaleSettings {
	if s.watch.settingsFor == locale {
		return s.watch.settings
	}
	var out driver.LocaleSettings
	intl := js.Global().Get("Intl")
	if intl.Truthy() {
		out.ShortDatePattern = shortDatePattern(intl, locale)
		opts := intl.Get("DateTimeFormat").New(locale, map[string]any{"hour": "numeric"}).Call("resolvedOptions")
		if hc := opts.Get("hourCycle"); hc.Type() == js.TypeString {
			out.HourCycle = hc.String()
		}
		if loc := intl.Get("Locale"); loc.Truthy() {
			l := loc.New(locale)
			info := l.Get("weekInfo")
			if get := l.Get("getWeekInfo"); get.Type() == js.TypeFunction {
				info = l.Call("getWeekInfo")
			}
			if info.Type() == js.TypeObject {
				if d := info.Get("firstDay"); d.Type() == js.TypeNumber {
					out.FirstDayOfWeek = d.Int()
				}
			}
		}
	}
	s.watch.settingsFor, s.watch.settings = locale, out
	return out
}

// A single-digit month and day distinguish zero-padded fields. Use Latin digits to count widths independently of the user's numbering system.
func shortDatePattern(intl js.Value, locale string) string {
	f := intl.Get("DateTimeFormat").New(locale, map[string]any{"dateStyle": "short", "numberingSystem": "latn"})
	if f.Get("formatToParts").Type() != js.TypeFunction {
		return ""
	}
	parts := f.Call("formatToParts", js.Global().Get("Date").New(2001, 0, 2))
	var out strings.Builder
	for i := 0; i < parts.Length(); i++ {
		part := parts.Index(i)
		v := part.Get("value").String()
		switch part.Get("type").String() {
		case "year":
			if len(v) == 2 {
				out.WriteString("yy")
			} else {
				out.WriteString("y")
			}
		case "month":
			out.WriteString(strings.Repeat("M", min(2, len(v))))
		case "day":
			out.WriteString(strings.Repeat("d", min(2, len(v))))
		case "era":
			out.WriteString("G")
		case "literal":
			if strings.ContainsAny(v, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ'") {
				v = "'" + strings.ReplaceAll(v, "'", "''") + "'"
			}
			out.WriteString(v)
		default:
			return ""
		}
	}
	return out.String()
}

// webWideColor reports whether the browser reports a P3 display gamut and its
// 2D canvas accepts a display-p3 rendering context.
func webWideColor(g, doc js.Value) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	mm := g.Get("matchMedia")
	if mm.Type() != js.TypeFunction || !mm.Invoke("(color-gamut: p3)").Get("matches").Bool() {
		return false
	}
	if !doc.Truthy() {
		return false
	}
	probe := doc.Call("createElement", "canvas")
	probe.Set("width", 1)
	probe.Set("height", 1)
	ctx := probe.Call("getContext", "2d", map[string]any{"colorSpace": "display-p3"})
	if !ctx.Truthy() || ctx.Get("getContextAttributes").Type() != js.TypeFunction {
		return false
	}
	attrs := ctx.Call("getContextAttributes")
	return attrs.Truthy() && attrs.Get("colorSpace").String() == "display-p3"
}
