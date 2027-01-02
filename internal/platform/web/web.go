//go:build js && wasm

// Package web is NSGo's browser backend: Go compiled to WebAssembly, one
// absolutely positioned element per view. Text is measured with the
// browser's own layout in a hidden element styled as the one that draws
// it, so measuring and drawing agree. The browser loads and draws images
// from their URIs, and alerts and context menus are drawn over the page.
//
// In WebAssembly the engine goroutine shares the page's only thread, so
// text is measured and batches are applied right where the engine asks.
package web

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/canvaslang"
	"github.com/nsgo-dev/nsgo/internal/platform/wasmhost"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// Options configure the page.
type Options struct {
	// Name is the displayed app name used by update replies.
	Name string
	// UpdateConfig is the published nsgo.json the loader started. Embedded hosts control their own lifetime; only standalone releases can reload.
	UpdateConfig string
	// Mount is the CSS selector of the element the app fills; the body
	// when empty.
	Mount string
	// ID names the app's browser storage.
	ID string
	// Storage selects the browser backend: localstorage (default) or indexeddb.
	Storage string
	// Components are the native components Native elements name.
	Components driver.NativeComponents
	// Fonts are font files under the app's resources, registered before
	// the first view.
	Fonts []string
	// Appearance is the appearance the app starts in.
	Appearance driver.Appearance
	// Host names the global the loader keeps the page's host bridge in (host.go); without one the app has no host.
	Host string
	// OnError hears the failures the app does not catch (nsgo.OnError).
	OnError func(error)
	// OS, when set and not OSWeb, is the platform the page runs as (--nsgo-os): the environment reports it, Simulated, with its idiom, phone for iOS and Android, desktop otherwise, rather than the one the desktop media query gives.
	OS driver.OS
	// Perf shows the performance monitor over the app (--nsgo-fps).
	Perf bool
}

const fontFamily = `system-ui, -apple-system, "Segoe UI", Roboto, sans-serif`

// cssFamily returns the CSS font-family of a family name.
func cssFamily(family string) string {
	switch family {
	case "":
		return fontFamily
	case driver.FontMonospace:
		return monospaceFamily
	}
	var list []string
	for _, f := range driver.FontFamilies(family) {
		switch f.Kind {
		case driver.FamilyMonospace:
			list = append(list, monospaceFamily)
		case driver.FamilySerif:
			list = append(list, "serif")
		case driver.FamilyRounded:
			list = append(list, "ui-rounded")
		case driver.FamilySystem:
			list = append(list, fontFamily)
		default:
			list = append(list, strconv.Quote(f.Name))
		}
	}
	return strings.Join(append(list, fontFamily), ", ")
}

// longPressDelay is how long a press is held to be a long press, in
// milliseconds.
const longPressDelay = 500

// clicks counts consecutive presses, which pointer events do not: one of the same view within 500 ms and 4 points of the last is its next click, as browsers count a mouse's. A press of another view, such as one a press just put where the last was, starts a new count (#1034).
type clicks struct {
	at     driver.Point
	target *view
	last   time.Time
	n      int
}

// down returns the count of a press of v at p, in surface points.
func (c *clicks) down(p driver.Point, v *view) int {
	now := time.Now()
	dx, dy := p.X-c.at.X, p.Y-c.at.Y
	if c.n > 0 && v == c.target && now.Sub(c.last) <= 500*time.Millisecond && dx*dx+dy*dy <= 16 {
		c.n++
	} else {
		c.n = 1
	}
	c.at, c.target, c.last = p, v, now
	return c.n
}

type surface struct {
	devGeometry   driver.GeometryObserver
	motion        motionService
	location      locationService
	notifications *webNotificationScheduler
	worker        notificationWorker
	doc           js.Value
	host          js.Value

	indexedStorage *indexedStorage
	localStorage   *localStorage

	// envPin turns the page's environment into the app's, a test's pinned one under a test host; nil outside one.
	envPin func(driver.Environment) driver.Environment
	// simulate is the OS the page runs as (Options.OS).
	simulate driver.OS
	// rtl and language are the app's direction and language (driver.ItemDirection),
	// which alerts use for layout and fallback dismissal labels.
	rtl      bool
	language string
	root     *view
	// drawn is whether the root's first batch is in the page, which the loader hears to take its launch screen away (announceDrawn).
	drawn bool
	// scrollsDue are the scroll views whose moves wait for reportScrolls
	// (scrollSoon).
	scrollsDue    []*view
	scrollTimer   js.Value
	reportScrolls js.Func
	// ghosts are the deleted views whose elements fade away, by their
	// faded root's data-nsgo-ghost, which ghostID numbers (vanish).
	ghosts  map[string][]*view
	ghostID int
	// effects are the views with an effect, a transition or a navigation
	// shader (effect.go); effectStyled whether their style sheet is in.
	effects      map[*view]bool
	effectStyled bool
	// glass manages Liquid Glass via HTML-in-Canvas + WebGL 2 (glass.go).
	glass            *glassStage
	measureRoot      js.Value // hidden contain:strict root isolating DOM text measurements
	measure          js.Value // a hidden element text is measured in
	measureCSS       *cssBox  // its style
	extentProbe      js.Value // hidden inline probe measuring font ascent/descent
	extentCSS        *cssBox  // extentProbe's style
	extentLang       string   // extentProbe's lang attribute
	extentBase       js.Value // 0x0 baseline marker in extentProbe
	extentTop        js.Value // 0x0 text-top marker in extentProbe
	extentBottom     js.Value // 0x0 text-bottom marker in extentProbe
	fontExtents      map[driver.FontKey]driver.FontExtent
	tabProbe         js.Value // hidden inline probe measuring eight spaces for tab-size
	tabCSS           *cssBox  // tabProbe's style
	tabLang          string   // tabProbe's lang attribute
	tabSpaces        map[driver.FontKey]driver.Points
	widths           textWidths // texts measured on a canvas
	paragraphs       map[paragraphKey]*paragraphStyle
	classes          classSheet
	cursorURLs       map[string]string
	cursorPlay       cursorPlay    // the animated cursor under the pointer
	css              cssText       // the buffer CSS for a class is built in
	dom              dom           // frames and texts applied in bulk (dom.go)
	parked           js.Value      // a hidden, inert element removed views wait in
	measuring        *preparedText // the text measure holds
	measureSpans     spanClasses   // the classes of its spans
	measureLang      string        // measure's lang attribute
	metrics          js.Value      // a canvas's 2D context, for fonts' metrics
	engine           *engine.Engine
	boundEngine      atomic.Pointer[engine.Engine]
	pendingPresent   uint64
	presentScheduled bool
	presentRAFID     js.Value
	presentRAFFn     js.Func
	updates          webUpdates
	audio            *webAudio
	nowPlaying       *webNowPlaying
	audioGesture     bool
	audioAllowedSent bool
	views            []*view // index is NodeID
	// treeOrders are the children's ids in the tree's order of the views whose children stack in another (driver.ItemTreeOrder), kept off view, which most never need.

	treeOrders    map[*view][]driver.NodeID
	dirtyOrder    []*view
	stackedCount  int
	stackCSS      bool
	pointerLock   webPointerLock
	press         press
	touch         fingers
	mouseDrag     *mouseDrag // the mouse's touch that may drag a scroll view (mouseastouch.go)
	covers        covers     // the modals and what they cover (focus.go)
	refocus       refocus    // what gets the focus back in an embedded page (focus.go)
	retab         bool       // a batch disabled or enabled a view, or moved one into or out of a disabled one
	nativeFocus   *view      // the native view whose component holds the focus (nativefocus.go)
	nativeHanded  bool       // DOM focus is in a descendant of nativeFocus.el
	nativeHanding *view      // the native view whose Focus is running now
	tabbing       uint8      // 1 for Tab, 2 for Shift+Tab, cleared after the event turn
	tabTimer      js.Value   // clears tabbing on the next turn
	tabClear      js.Func    // tabTimer callback
	history       history
	pageHead      pageHeadState
	screen        browserScreen

	// whole is set when the app fills the page; an app in an element of
	// it takes the page's keys only after a press in it, pressedIn, or
	// while the focus is in it, as another app on the page has them
	// otherwise.
	whole, pressedIn bool
	// menuKey is the last key down that asks browsers for a context menu, until a pointer goes down.
	menuKey js.Value
	// forced is the appearance the app forces and hosted the one the
	// page's host sets, which the browser's own parts follow
	// (setAppearance).
	forced, hosted driver.Appearance
	clicks         clicks
	streak         driver.PressStreak // the presses at one place, for the alerts they open
	pressing       pressing
	outside        []*view // views that report presses outside them
	alerts         []*alert
	popup          *popup // the context menu that shows, if any
	scanner        *codeScanner
	keys           []driver.KeyBinding // the keymap
	keyMatcher     driver.KeyMatcher
	keyLayout      driver.KeyLayout
	live           js.Value // the region announcements are read from
	liveTimer      js.Value // clears the live region after announceClearDelay
	liveClear      js.Func
	watch          watch
	env            driver.Environment // as last sent
	gestures       gestures
	slops          map[*view]bool // the views with a hit slop
	slopsMoved     bool           // where the slops go may have changed
	// canvasImages are the images canvases draw, bounded by count and byte budget, by ImageSource.Key.
	canvasImages boundedImageCache[*canvasImage]
	// svgImages caches browser-rendered SVG documents drawn through core.SVG
	// separately from canvasImages.
	svgImages boundedImageCache[*canvasImage]
	// canvasGL is the WebGL context canvas ops that shade or dither share.
	canvasGL     *canvasGL
	meshCanvas   js.Value
	ditherCanvas js.Value
	// placed are the views a batch gave a frame or their parent a border, whose reach it checks at its end (reaches).
	placed []*view
	// slicedCanvases are the canvases past the bitmap budget whose visible part is drawn and updated as scrolling or panning moves them.
	slicedCanvases map[*view]bool
	// canvasRasters are static drawings' pixels that canvases showing them
	// copy instead of playing them (canvas.go).
	canvasRasters *driver.RasterCache[canvasRasterKey, js.Value]
	// canvasFrames are the canvases of the pixels canvases drew last (canvasFrame).
	canvasFrames      []canvasFrame
	canvasFramePixels int // the pixels of canvasFrames together
	// canvasFrameUse counts the frames drawn; canvasFramePass is its value when the last pass of drawing ended and canvasFrameLastPass when the pass before it ended; canvasFramePassPosted says an endCanvasFramePass is queued.
	canvasFrameUse, canvasFramePass, canvasFrameLastPass uint64
	canvasFramePassPosted                                bool
	// offscreen caches offscreen <canvas> elements for OffscreenCanvas images by ID.
	offscreen          map[uint64]*offscreenEntry
	offscreenRendering map[uint64]bool
	// stickyBound are the sticky cells whose insets follow animated
	// values.
	stickyBound map[*view]bool
	// selectionCSS is whether the ::selection rule is in the page.
	selectionCSS bool
	// selectedArea is the area the selection is in, and selectedBox, selectedText and selectedRanges the extent, the text and per-text ranges it last reported.
	selectedArea   *view
	selectedBox    driver.Bounds
	selectedText   string
	selectedRanges []driver.SelectedRange
	selectedFocus  driver.SelectedCaret
	scrollCSS      bool
	barCSS         bool
	stickyCSS      bool
	// fieldCSS is whether fieldCSS is in the page.
	fieldCSS bool
	// pointerCSS is whether pointerCSS was added to the page.
	pointerCSS bool

	animator       *driver.Animator
	batch          uint64
	transitions    map[*view]bool
	layoutMotions  map[*view]bool
	frame          js.Func // the animation frame callback
	frameID        js.Value
	deadlineFn     js.Func
	deadlineID     js.Value
	deadlineAt     time.Duration
	sharedBackdrop js.Value
	ticking        bool
	// perfOnly is set while the pending animation frame is the performance monitor's alone (perfFrame).
	perfOnly       bool
	closed         bool
	unmounting     bool
	done           chan struct{}
	closeOnce      sync.Once
	listeners      listeners
	hostObserver   js.Value
	hostObserverFn js.Func
	closeHost      func()
	wasmObj        js.Value
	unmountFn      js.Func
	// frameWanted is set while the app waits for a display frame.
	frameWanted bool
	// gpuWaitsHeld counts the handlers blocking the event loop on the engine, during which GPU frames complete as they are submitted (holdGPUWaits).
	gpuWaitsHeld int
	// canvasRecoveryPending is set when the browser may have discarded its 2D backing buffers.
	canvasRecoveryPending bool
	// perf measures the surface when --nsgo-fps or nsgo test -fps asks.
	perf       *engine.PerfMonitor
	hud        *hud
	components driver.NativeComponents
	unknown    map[string]bool // component names warned about
	drag       *view           // the view files are dragged over
	fileDrag   *fileDrag       // the files dragged out of a view, nil for none
	// shading are the shader views to draw once the batch or the frame
	// is applied.
	shading []*view
	// gpuInitDue are newly configured KindGPU views awaiting backend initialization once the mount batch's frames are applied.
	gpuInitDue []*view
	// mouse is where the mouse last moved over the host, in client
	// coordinates, while mouseIn.
	mouse   driver.Point
	mouseIn bool
	// heldKeys is whether the app asked for every key held (MountItem.HeldKeys), and keysHeld the keys whose down focusKeyDown reported, by physical key, until they come up.
	heldKeys bool
	// typing is the text field that takes typed text while nothing has the focus (MountItem.Field).
	typing       driver.NodeID
	keysHeld     map[string]heldKey
	keyCodeNames map[string]string
	heldMouse    bool
	mouseHeld    map[driver.MouseButton]heldMouseBtn
	// releasedEarly are the mouse buttons reported up before they came up: a later up of theirs is not a second release.
	releasedEarly driver.EarlyReleases
	// aux follows the presses of buttons other than the left one toward an aux click.
	aux driver.AuxClicks
}

// view is the element of one NodeID.
type view struct {
	accessPrefix string
	id           driver.NodeID
	parent       *view
	children     []*view
	stackZ       int
	stacked      bool
	stackDirty   bool
	kind         driver.ViewKind
	el           js.Value // framed and styled by the view's items
	content      js.Value // where children go: el, or a scroll view's content
	inner        js.Value // a text view's text, a text field's <input> or a <canvas>
	textCSS      *cssBox  // a text view's inner style
	elCSS        *cssBox  // el's style but its frame (css)
	// look is el's class of the view style, feel of what its events make
	// of the pointer and selection, and textClass inner's of its
	// paragraph (classes.go).
	look, feel, textClass classSlot
	// spans are the classes of inner's spans.
	spans spanClasses
	// unbordered is the border of its parent its element is placed in.
	unbordered driver.Edges
	slop       *slop // its hit slop, once it has had one
	// para is the paragraph style textCSS last set; filled the text its
	// inner element holds, while plain (no spans or attachments).
	para   *paragraphStyle
	filled string
	plain  bool
	// lang is the lang attribute inner holds.
	lang string
	// textBox is the text's box last set on inner, while textBoxOK, and
	// oneLine whether it was kept on one line.
	textBox   driver.Bounds
	textBoxOK bool
	oneLine   bool
	// placed is the frame place last set on el, while placedOK.
	placed   driver.Bounds
	placedOK bool
	elStyle  js.Value // el's style, once place has set it
	events   driver.EventMask
	input    *webInput    // a text field's
	border   driver.Edges // the width of each side's border
	// over says the border is drawn over the content, which reaches it (reaches).
	over bool
	// borderOver says the element has the class that draws it so.
	borderOver    bool
	size          driver.Size // the frame's
	scroll        driver.Size // a scroll view's content size
	sc            *scrollState
	bar           *webBar // its scroll bar, once it has shown
	hoversBar     bool    // a multiline field's pointer moves show its bar
	layout        *textLayout
	image         *image
	drawing       *driver.Drawing // a canvas's
	canvasNodeEls []js.Value      // accessible DOM children for a canvas's nodes
	gl            *glShader       // a shader view's
	gpu           *gpuView        // a GPU view's
	fx            *effect         // its effect, transition or navigation shader (effect.go)
	glassActive   bool            // Liquid Glass drawn via the HTML-in-Canvas shader (glass.go)
	web           *webFrame       // a web view's
	video         *video          // a video's
	modal         driver.ModalAnimation
	presented     bool     // a modal was inserted once
	presentAnim   js.Value // running entrance Web Animation, if any
	cancelAnim    func()   // cancels presentAnim and releases its callbacks
	hover         bool     // pointerenter and pointerleave are listened to
	moves         bool     // pointermove is
	// canvasRatio is the pixels per point of the last replay, including scroll zoom and style transforms.
	canvasRatio float64
	// canvasTile is the drawing-point rectangle painted in inner, and canvasSliced whether inner is positioned as a visible sub-rectangle.
	canvasTile   canvasRect
	canvasSliced bool
	canvasWide   bool
	// canvasLast are the ops the <canvas> was last played with, bound
	// arguments in, for the damage of the next change.
	canvasLast []driver.DrawOp
	// canvasExact is whether the canvas's bitmap matches the screen pixels an axis-aligned zoom shows it at, which it then draws with image-rendering: pixelated.
	canvasExact bool
	// imageRendering is the image-rendering its <canvas> was last given (canvasRendering).
	imageRendering string
	// transformZoom and transformSkewed track the view's style/animated transform scale and whether it rotates/skews/tilts, for sharp canvas replay under style transforms.
	transformZoom   float64
	transformSkewed bool
	rasterTimer     js.Value
	rasterEnd       js.Func
	// focused is whether the view has the keyboard focus it reported.
	focused bool
	// panActivation decides when a drag on the view becomes its pan.
	panActivation driver.PanActivation
	listeners     listeners
	// A text's selection props, and whether a view is a selection area or
	// claims touches as the touch responder.
	selectable     driver.Selectable
	selColor       driver.Color
	area           bool
	touchResponder bool
	disabled       bool
	tabOff         bool // a disabled view around it keeps it from being a Tab stop
	// props are the view's last props; grouped hides its children from
	// screen readers, and a11yFocus keeps it focusable for them.
	props     *driver.ViewProps
	grouped   bool
	a11yFocus bool
	opZero    bool

	// style is the view's own, which its animated values draw over;
	// layoutAnim the layout animation moving it, appearAnim the one
	// bringing it in.
	style *driver.ViewStyle
	// keyframes is the keyframe animation the Web Animations in running
	// play, scaled to keyframeOpacity.
	keyframes       driver.KeyframeAnimation
	keyframeGate    driver.KeyframeGate
	keyframeOpacity float32
	running         []js.Value
	animated        driver.AnimatedValues
	styleTr         *driver.StyleTransition
	styled          bool
	born            uint64
	framed          bool
	layoutAnim      js.Value
	layoutMotion    *driver.LayoutMotion
	appearAnim      js.Value
	// layoutOvershoots says layoutAnim's curve goes past its end.
	layoutOvershoots bool

	component      driver.NativeComponent // a native view's
	componentTried bool

	// frame is the view's frame; a sticky cell's track holds it in its
	// list, stickyIn, along sticky's range.
	frame       driver.Bounds
	track       js.Value
	trackPage   bool // in a list in its scroll view's viewport
	pinnedTrack bool // pinned built-in bar mounted in scroll spacer outside v.content
	stickyIn    *view
	sticky      driver.StickyCell
}

func (v *view) viewStyle() *driver.ViewStyle {
	if v.style == nil {
		return &driver.ZeroViewStyle
	}
	return v.style
}

func (v *view) viewProps() *driver.ViewProps {
	if v.props == nil {
		return &driver.ZeroViewProps
	}
	return v.props
}

// listeners are event listeners added until their owner goes.
type listeners []listener

type listener struct {
	target  js.Value
	name    string
	fn      js.Func
	capture bool
}

// on listens to name on target until the listeners are released.
func (ls *listeners) on(target js.Value, name string, fn func(e js.Value)) {
	ls.add(target, name, false, fn)
}

func (ls *listeners) add(target js.Value, name string, capture bool, fn func(e js.Value)) {
	f := js.FuncOf(func(_ js.Value, args []js.Value) any {
		fn(args[0])
		return nil
	})
	*ls = append(*ls, listener{target, name, f, capture})
	target.Call("addEventListener", name, f, capture)
}

func (ls *listeners) addOptions(target js.Value, name string, opts map[string]any, fn func(e js.Value)) {
	capture, _ := opts["capture"].(bool)
	f := js.FuncOf(func(_ js.Value, args []js.Value) any {
		fn(args[0])
		return nil
	})
	*ls = append(*ls, listener{target, name, f, capture})
	target.Call("addEventListener", name, f, opts)
}

// release removes the listeners first, so no event queued for them can
// call a released function.
func (ls *listeners) release() {
	for _, l := range *ls {
		if l.target.Truthy() && l.target.Get("removeEventListener").Type() == js.TypeFunction {
			l.target.Call("removeEventListener", l.name, l.fn, l.capture)
		}
		l.fn.Release()
	}
	*ls = nil
}

// live is the surface Run opened, for nsgo dev -automation's live surface (automation.go).
var live *surface

// Run fills the page with app. Call it from main; it returns once the surface closes.
func Run(app engine.App, opts Options) {
	s := open(app, opts, nil)
	<-s.done
}

// open mounts app in the page and starts its engine; test, when set, is
// what a test host opens it with.
func open(app engine.App, opts Options, test *testOpen) *surface {
	if test == nil {
		if appObj := wasmhost.Object(); appObj.Type() == js.TypeObject && appObj.Get("unmounted").Truthy() {
			s := &surface{closed: true, done: make(chan struct{})}
			close(s.done)
			return s
		}
		if wasmhost.Configured() && wasmhost.Object().Type() != js.TypeObject {
			s := &surface{closed: true, done: make(chan struct{})}
			close(s.done)
			return s
		}
	}
	loadResourceNames()
	registerFonts(opts.Fonts)
	doc := js.Global().Get("document")
	relayAuthRedirect()
	host := doc.Get("body")
	if opts.Mount != "" {
		host = doc.Call("querySelector", opts.Mount)
		if !host.Truthy() {
			s := &surface{closed: true, done: make(chan struct{})}
			close(s.done)
			return s
		}
		setStyle(host, map[string]string{"position": "relative", "overflow": clipOverflow()})
	} else {
		// Without an overflow of the root element's own, the body's would go to the viewport, which focus can scroll whatever it is.
		setStyle(doc.Get("documentElement"), map[string]string{"overflow": clipOverflow(), "width": "100%", "height": "100%"})
		setStyle(host, map[string]string{"position": "relative", "overflow": clipOverflow(), "margin": "0", "width": "100%", "height": "100%"})
	}
	pageStyle(doc, "nsgo-base", baseCSS)
	s := &surface{doc: doc, host: host, components: opts.Components, unknown: map[string]bool{}, dom: newDOM(), effects: map[*view]bool{}, done: make(chan struct{})}
	s.animator = driver.NewAnimator(func(e driver.Event) { s.engine.Dispatch(e) })
	// Inside the host, measured text inherits what drawn text does, while a
	// single contain:strict root isolates measurement layout from the page so
	// Blink keeps its subtree-only layout fast path.
	s.measureRoot = doc.Call("createElement", "div")
	setAttr(s.measureRoot, "aria-hidden", "true")
	setStyle(s.measureRoot, map[string]string{
		"position": "absolute", "left": "0", "top": "0", "width": "0", "height": "0",
		"overflow": "hidden", "visibility": "hidden", "pointer-events": "none", "contain": "strict",
	})
	s.measure = doc.Call("createElement", "div")
	s.measureCSS = newCSSBox(s.measure)
	s.measureCSS.set(textBase)
	s.measureCSS.set(map[string]string{
		"position": "absolute", "left": "0", "top": "0", "width": "max-content",
	})
	s.measureRoot.Call("appendChild", s.measure)
	host.Call("appendChild", s.measureRoot)
	s.parked = doc.Call("createElement", "div")
	setStyle(s.parked, map[string]string{
		"position": "absolute", "visibility": "hidden", "left": "-10000px", "top": "0",
		"width": "0", "height": "0", "overflow": "hidden",
	})
	s.parked.Set("inert", true)
	setAttr(s.parked, "aria-hidden", "true")
	host.Call("appendChild", s.parked)
	s.listen()
	s.whole = opts.Mount == ""
	if opts.Mount == "" && opts.Host == "" && test == nil {
		s.worker.url = js.Global().Get("URL").New(notificationWorkerName, doc.Get("baseURI")).Get("href").String()
	}
	s.simulate = opts.OS
	s.listenHistory(&s.listeners, opts.Mount == "" && test == nil)
	s.watchStart(opts.Mount == "")

	s.env = s.environment()
	s.setAppearance(opts.Appearance)
	eopts := engine.Options{
		Updater:           s.initUpdates(opts),
		ReadAsset:         readAsset,
		ReadAssetProgress: readAssetProgress,
		OpenAsset:         openAsset,
		Size:              s.size(),
		Environment:       s.env,
		NetworkWatcher:    networkWatcher{},
		EnvProbe:          webEnvProbe{s: s},
		Appearance:        opts.Appearance,
		// Chrome can hang when a scope cleanup removes an iframe while
		// the HTML-in-Canvas stage is still in the document (or on the
		// same JS turn after removing it on SwiftShader). This hook
		// covers engine teardown only, not mid-session dynamic iframe
		// unmounts while glass remains active.
		BeforeDispose: s.prepareDispose,
	}
	if opts.Storage == "indexeddb" {
		s.indexedStorage = newIndexedStorage(opts.ID)
		eopts.Storage = engine.NewStorageWithQuota(s.indexedStorage, indexedStorageQuota)
	} else {
		s.localStorage = newLocalStorage(opts.ID)
		eopts.Storage = engine.NewStorage(s.localStorage)
	}
	if opts.Perf || (test != nil && test.options.FPS) {
		s.perf = engine.NewPerfMonitor()
		eopts.Perf = s.perf
	}
	if test == nil {
		eopts.Host, s.closeHost = connectHost(opts.Host, s.setHostEnvironment, s.unmount)
		if appObj := wasmhost.Object(); appObj.Type() == js.TypeObject {
			s.wasmObj = appObj
			s.unmountFn = js.FuncOf(func(js.Value, []js.Value) any {
				s.unmount()
				return nil
			})
			appObj.Set("unmount", s.unmountFn)
		}
	} else {
		eopts.UseTest(test.options, &test.pin)
		if eopts.TestCleanup != nil {
			// Register before engine.Start so the remaining DOM listeners and
			// frame callbacks are released after the engine stops, before Go exits.
			eopts.TestCleanup(s.close)
		}
		s.envPin = eopts.Pin
		// The page's size, which the test sets, is the surface's.
		eopts.Size = s.size()
	}
	if opts.OnError != nil {
		eopts.Host.OnError = opts.OnError
	}
	s.engine = engine.Start(s, app, eopts)
	if s.perf != nil {
		s.startPerf()
	}
	if test == nil {
		live = s
	}
	// The host can change size without the window doing so.
	s.hostObserverFn = js.FuncOf(func(js.Value, []js.Value) any {
		if s.closed {
			return nil
		}
		size := s.size()
		if env := s.environment(); !env.Equal(s.env) {
			s.applyEnvChange(env)
			s.engine.ResizeWithEnvironment(size, driver.Geometry{}, env)
		} else {
			s.engine.Resize(size, driver.Geometry{})
		}
		s.requestGlassPaint()
		return nil
	})
	s.hostObserver = js.Global().Get("ResizeObserver").New(s.hostObserverFn)
	s.hostObserver.Call("observe", host)
	s.watchChanges()
	return s
}

// testOpen is what a test host opens the app with: the test's options and
// the environment it pins.
type testOpen struct {
	options testhost.Options
	pin     engine.TestPin
}

func (s *surface) size() driver.Size {
	return driver.Size{
		Width:  driver.Points(s.host.Get("clientWidth").Float()),
		Height: driver.Points(s.host.Get("clientHeight").Float()),
	}
}

func (s *surface) view(id driver.NodeID) *view {
	if int(id) < len(s.views) {
		return s.views[id]
	}
	return nil
}

// send reports ev for v if v is still mounted and asked for ev's kind.
func (s *surface) send(v *view, ev driver.Event) {
	if s.view(v.id) != v || !v.events.Has(ev.Kind) {
		return
	}
	ev.ID = v.id
	if s.animator.Gesture(&ev) {
		s.applyAnimated()
	}
	if ev.Kind == driver.EventScroll && s.frameWanted {
		// The page reports a scroll before the animation frame it
		// belongs to: while the app waits for that frame, the report
		// rides with it, where it cost a pass of its own every frame of
		// an app scrolling in its frames.
		s.engine.DispatchBeforeFrame(ev)
		return
	}
	s.engine.Dispatch(ev)
}

func setStyle(el js.Value, props map[string]string) {
	style := el.Get("style")
	for k, v := range props {
		style.Call("setProperty", cssName(k), v)
	}
}

// cssNames are the properties' names as JavaScript strings, made once:
// every string that crosses into JavaScript costs Go's WebAssembly a
// finalizer, the most of what a batch of texts costs to apply.
var cssNames = map[string]js.Value{}

func cssName(k string) js.Value {
	v, ok := cssNames[k]
	if !ok {
		v = js.ValueOf(k)
		cssNames[k] = v
	}
	return v
}

// cssBox writes an element's inline style, sending only the properties
// that changed since it last sent them, for elements only the text code
// styles: a text's, the measuring element. A table's cells share a font,
// so a new text costs its content and its frame alone.
type cssBox struct {
	style js.Value
	sent  map[string]string
}

func newCSSBox(el js.Value) *cssBox {
	return &cssBox{style: el.Get("style"), sent: map[string]string{}}
}

func (b *cssBox) set(props map[string]string) {
	for k, v := range props {
		b.set1(k, v)
	}
}

// forget has the next set of props send them whatever they are:
// something else set them.
func (b *cssBox) forget(props ...string) {
	for _, k := range props {
		b.sent[k] = "\x00" // no value is
	}
}

// css is the box v's element's styles go through, but its frame, which
// place and sticky cells set.
func (v *view) css() *cssBox {
	if v.elCSS == nil {
		v.elCSS = newCSSBox(v.el)
	}
	return v.elCSS
}

// set1 sets one property; "" removes it, which an unsent one is.
func (b *cssBox) set1(k, v string) {
	if b.sent[k] == v {
		return
	}
	b.sent[k] = v
	b.style.Call("setProperty", cssName(k), v)
}

// setAttr sets an attribute, or removes it when value is empty.
func setAttr(el js.Value, name, value string) {
	if value == "" {
		el.Call("removeAttribute", name)
	} else {
		el.Call("setAttribute", name, value)
	}
}

// place sets v's element at frame f, sending only the edges that
// changed since it last placed it: scrolling a table moves its rows'
// tops alone.
func (v *view) place(f driver.Bounds) {
	if v.elStyle.IsUndefined() {
		v.elStyle = v.el.Get("style")
	}
	old, ok := v.placed, v.placedOK
	v.placed, v.placedOK = f, true
	set := func(k string, was, now driver.Points) {
		if !ok || was != now {
			v.elStyle.Call("setProperty", cssName(k), webstyle.Px(now))
		}
	}
	set("left", old.Origin.X, f.Origin.X)
	set("top", old.Origin.Y, f.Origin.Y)
	set("width", old.Size.Width, f.Size.Width)
	set("height", old.Size.Height, f.Size.Height)
}

func frameStyle(f driver.Bounds) map[string]string {
	return map[string]string{
		"left": webstyle.Px(f.Origin.X), "top": webstyle.Px(f.Origin.Y),
		"width": webstyle.Px(f.Size.Width), "height": webstyle.Px(f.Size.Height),
	}
}

// Text.

// textBase is how both the measuring element and drawn text break lines.
var textBase = map[string]string{"white-space": "pre-wrap", "overflow-wrap": "break-word"}

// whiteSpace is how a text keeps its spaces: on one line, or wrapped.
func whiteSpace(oneLine bool) string {
	if oneLine {
		return "pre"
	}
	return "pre-wrap"
}

// fontStyle is the CSS of a resolved text style.
// fontStyle returns the CSS of t, including SVG zigzag background layers when
// t uses DecorationZigzag.
func fontStyle(t driver.TextStyle) map[string]string {
	css := fontStyleBase(t)
	webstyle.ApplyZigzagDecoration(css, t)
	return css
}

// fontStyleBase returns the CSS of t without applying DecorationZigzag's
// repeating SVG background layers, so callers can compose them after
// spanBackground or move paragraph-level zigzags onto inline wrapper spans.
func fontStyleBase(t driver.TextStyle) map[string]string {
	family := cssFamily(t.Font.Family)
	italic := "normal"
	if t.Font.Italic {
		italic = "italic"
	}
	lineHeight := "normal"
	if t.LineHeight > 0 {
		lineHeight = webstyle.Px(t.LineHeight)
	}
	align := "start"
	switch t.Align {
	case driver.TextAlignCenter:
		align = "center"
	case driver.TextAlignEnd:
		align = "end"
	case driver.TextAlignJustify:
		align = "justify"
	}
	var lines []string
	if t.Decoration&driver.TextDecorationUnderline != 0 {
		lines = append(lines, "underline")
	}
	if t.Decoration&driver.TextDecorationLineThrough != 0 {
		lines = append(lines, "line-through")
	}
	decoration := "none"
	if len(lines) > 0 && !webstyle.HasZigzagDecoration(t) {
		decoration = strings.Join(lines, " ")
	}
	decorationColor := "currentcolor"
	if t.DecorationColor != 0 {
		decorationColor = webstyle.Color(t.DecorationColor)
	}
	thickness, offset := "auto", "auto"
	if t.DecorationThickness > 0 {
		thickness = webstyle.Px(t.DecorationThickness)
	}
	if o, ok := t.UnderlineOffset.Points(); ok {
		offset = webstyle.Px(o)
	}
	direction := "ltr"
	if t.RTL {
		direction = "rtl"
	}
	// each-line starts every paragraph's first line in, not only the text's.
	indent := "0px"
	if t.Indent > 0 {
		indent = webstyle.Px(t.Indent) + " each-line"
	}
	caps, numeric := "normal", "normal"
	if t.Font.Variant&driver.FontSmallCaps != 0 {
		caps = "small-caps"
	}
	var nums []string
	for _, n := range numericVariants {
		if t.Font.Variant&n.bit != 0 {
			nums = append(nums, n.css)
		}
	}
	if len(nums) > 0 {
		numeric = strings.Join(nums, " ")
	}
	wordBreak := "normal"
	if driver.KeepAllWords(t.Font.Language) {
		wordBreak = "keep-all"
	}
	variations := "normal"
	if v := driver.FontCSSVariationSettings(t.Font); v != "" {
		variations = v
	}
	features := "normal"
	if len(t.Font.Features) > 0 {
		if f := driver.FontCSSFeatureSettings(t.Font); f != "" {
			features = f
		}
	}
	// An explicit auto also overrides smoothing a host page sets.
	smoothing, mozSmoothing := "auto", "auto"
	if t.Antialiased {
		smoothing, mozSmoothing = "antialiased", "grayscale"
	}
	return map[string]string{
		"font-family": family, "font-size": webstyle.Px(t.Font.Size), "font-weight": fmt.Sprint(t.Font.Weight),
		"vertical-align": webstyle.Px(t.BaselineShift), "font-style": italic, "line-height": lineHeight, "letter-spacing": webstyle.Px(t.LetterSpacing),
		"color": webstyle.Color(t.Color), "text-align": align, "text-decoration-line": decoration,
		"text-decoration-style": webstyle.DecorationStyles[t.DecorationStyle], "text-decoration-color": decorationColor,
		"text-decoration-thickness": thickness, "text-underline-offset": offset,
		"font-variant-caps": caps, "font-variant-numeric": numeric,
		"font-variation-settings": variations, "font-feature-settings": features,
		"direction": direction, "word-break": wordBreak, "text-indent": indent,
		"-webkit-font-smoothing": smoothing, "-moz-osx-font-smoothing": mozSmoothing,
	}
}

// numericVariants are the CSS of font-variant-numeric's values.
var numericVariants = [...]struct {
	bit driver.FontVariant
	css string
}{
	{driver.FontOldstyleNums, "oldstyle-nums"}, {driver.FontLiningNums, "lining-nums"},
	{driver.FontTabularNums, "tabular-nums"}, {driver.FontProportionalNums, "proportional-nums"},
}

// richText is text with the CSS that lays it out: one style for the
// whole and one per span, and its attachments' placeholders.
type richText struct {
	text        string
	language    string
	style       map[string]string
	spans       []span
	attachments []driver.TextAttachment
	// aligns are the resolved CSS vertical-align values of attachments that
	// depend on surrounding font metrics (VerticalAlignCenter).
	aligns []string
	// copies are what a copy takes in place of each attachment (driver.TextSpan.Copy).
	copies []string
	// copyItems are extra clipboard representations for single-attachment copies (driver.TextSpan.CopyItem).
	copyItems []*driver.ClipboardItem
	// drawn is CSS over style for the element that draws the text: a
	// clipped text is measured as clamped and drawn cut by its box.
	drawn    map[string]string
	maxLines int
	// para is the paragraph style shared by texts of its style, which
	// style and drawn are.
	para *paragraphStyle
	// lineBreak is set for a text whose lines breakAt breaks, not the
	// browser: hangs are where, from the end of what a line shows to the
	// start of the next, in the width it was last broken at.
	lineBreak driver.LineBreak
	hangs     [][2]int
	vertical  bool
}

// span is a styled run of the text, from byte start to byte end.
type span struct {
	start, end  int
	style       map[string]string
	language    string
	link        bool
	contextMenu bool
	cursor      driver.Cursor
	// hidden marks a hidden span's element with data-hidden, which copySelection leaves out as the browser's copy does.
	hidden bool
	// synthetic marks an inline wrapper span created solely to repeat
	// paragraph-level DecorationZigzag across wrapped lines without
	// participating in app span hit-testing.
	synthetic bool
}

// preparedText is text styled for the browser to lay out.
type preparedText struct {
	s *surface
	richText
	// cut is the text, kept when it ellipsizes at its head or middle,
	// which CSS cannot: Layout cuts it, its last line's rest when it has
	// several (rest).
	cut  *driver.AttributedText
	rest bool
	// line is the canvas font of a text that may be measured on one line
	// on a canvas, empty for one that is not (measure.go).
	line lineFont
	// advances, tab and leastTab are what measureCharacters measured, and indent the paragraphs' own.
	advances              []driver.Points
	tab, leastTab, indent driver.Points
}

// textLayout is what the element that draws text needs; the browser lays
// it out at the size the engine measured.
type textLayout struct {
	richText
	// boxes are where the attachments' placeholders landed, in the
	// content box; shown is false for those the line limit cut off.
	boxes  []attachmentBox
	s      *surface
	width  driver.Points
	height driver.Points
	// oneLine is a text measured on a canvas that fits its width: the
	// element keeps it on one line, as a fraction of a point between the
	// canvas's width and the page's must not wrap it. A text whose lines
	// breakAt broke takes no others either.
	oneLine bool
	// carets hit-tests the lines, measured when first asked.
	carets driver.LazyCarets
}

// HitTest implements driver.TextHitTester.
func (l *textLayout) HitTest(p driver.Point) driver.Caret { return l.carets.HitTest(p) }

// CaretRect implements driver.TextHitTester.
func (l *textLayout) CaretRect(c driver.Caret) (driver.Bounds, bool) { return l.carets.CaretRect(c) }

// RangeRects implements driver.TextHitTester.
func (l *textLayout) RangeRects(start, end int, out []driver.Bounds) []driver.Bounds {
	return l.carets.RangeRects(start, end, out)
}

// caretLines lays the text out again in the measuring element at its
// width and reads each character's box with a range: its rows are the
// lines, the boxes their clusters, right to left in the scripts written
// so (neutral characters take the direction of the text).
func (l *textLayout) caretLines() driver.CaretLayout {
	p := &preparedText{s: l.s, richText: l.richText}
	m := p.hold()
	defer p.Release()
	l.s.measureCSS.set1("width", webstyle.Px(l.width))
	if l.vertical {
		l.s.measureCSS.set1("height", webstyle.Px(l.height))
		defer l.s.measureCSS.set1("height", "auto")
	} else {
		l.s.measureCSS.set1("height", "auto")
	}
	l.s.measureCSS.set1("max-width", "none")
	l.s.measureCSS.set1("max-height", "none")
	l.s.measureCSS.set1("white-space", whiteSpace(l.oneLine))
	defer l.s.measureCSS.set1("white-space", whiteSpace(false))
	defer l.s.measureCSS.set1("width", "max-content")
	origin := m.Call("getBoundingClientRect")
	left, top := origin.Get("left").Float(), origin.Get("top").Float()
	rtl := !l.vertical && js.Global().Call("getComputedStyle", m).Get("direction").String() == "rtl"
	r := l.s.doc.Call("createRange")
	var out driver.CaretLayout
	var bottom float64
	var colLeft float64
	unit := 0 // the UTF-16 offset of the node walked
	add := func(start, end int, b js.Value, right bool) {
		x0, y0 := b.Get("left").Float()-left, b.Get("top").Float()-top
		x1, y1 := x0+b.Get("width").Float(), y0+b.Get("height").Float()
		if l.vertical {
			if x1 <= x0 {
				return
			}
			if k := len(out); k == 0 || x1 <= colLeft+0.5 {
				if k > 0 {
					out[k-1].End = start
				}
				out = append(out, driver.CaretLine{Start: start,
					Box: driver.Bounds{Origin: driver.Point{X: driver.Points(x0), Y: driver.Points(y0)},
						Size: driver.Size{Width: driver.Points(x1 - x0), Height: driver.Points(y1 - y0)}}})
				colLeft = x0
			}
			cl := &out[len(out)-1]
			y := min(float64(cl.Box.Origin.Y), y0)
			cl.Box.Size.Height = driver.Points(max(float64(cl.Box.Origin.Y+cl.Box.Size.Height), y1) - y)
			cl.Box.Origin.Y = driver.Points(y)
			x := min(float64(cl.Box.Origin.X), x0)
			cl.Box.Size.Width = driver.Points(max(float64(cl.Box.Origin.X+cl.Box.Size.Width), x1) - x)
			cl.Box.Origin.X = driver.Points(x)
			cl.Clusters = append(cl.Clusters, driver.CaretCluster{Start: start, End: end, Left: driver.Points(y0),
				Right: driver.Points(y1)})
			colLeft = min(colLeft, x0)
			return
		}
		if y1 <= y0 {
			return
		}
		if k := len(out); k == 0 || y0 >= bottom-0.5 {
			if k > 0 {
				out[k-1].End = start
			}
			out = append(out, driver.CaretLine{Start: start, RTL: rtl,
				Box: driver.Bounds{Origin: driver.Point{X: driver.Points(x0), Y: driver.Points(y0)},
					Size: driver.Size{Width: driver.Points(x1 - x0), Height: driver.Points(y1 - y0)}}})
			bottom = y1
		}
		cl := &out[len(out)-1]
		x := min(float64(cl.Box.Origin.X), x0)
		cl.Box.Size.Width = driver.Points(max(float64(cl.Box.Origin.X+cl.Box.Size.Width), x1) - x)
		cl.Box.Origin.X = driver.Points(x)
		cl.Clusters = append(cl.Clusters, driver.CaretCluster{Start: start, End: end, Left: driver.Points(x0),
			Right: driver.Points(x1), RTL: right})
		bottom = max(bottom, y1)
	}
	var walk func(n js.Value)
	walk = func(n js.Value) {
		switch n.Get("nodeType").Int() {
		case 3: // text
			u := 0
			for _, c := range n.Get("data").String() {
				units := len(utf16.Encode([]rune{c}))
				if c != '\n' && c != '\r' {
					r.Call("setStart", n, u)
					r.Call("setEnd", n, u+units)
					add(unit+u, unit+u+units, r.Call("getBoundingClientRect"), writtenRTL(c, rtl))
				}
				u += units
			}
			unit += u
		case 1: // element
			if n.Call("hasAttribute", "data-attachment").Bool() {
				add(unit, unit+1, n.Call("getBoundingClientRect"), rtl)
				unit++
				return
			}
			for c := n.Get("firstChild"); !c.IsNull(); c = c.Get("nextSibling") {
				walk(c)
			}
		}
	}
	if l.text != "" {
		walk(m)
	}
	if len(out) == 0 {
		out = append(out, driver.CaretLine{Box: driver.Bounds{Size: driver.Size{
			Height: driver.Points(origin.Get("height").Float())}}})
	}
	out[len(out)-1].End = unit
	if l.maxLines > 0 && len(out) > l.maxLines {
		out = out[:l.maxLines]
		out[len(out)-1].End = unit
	}
	return out
}

// writtenRTL says whether c runs right to left: a letter of a script
// written so, or a character of no direction in a text that is.
func writtenRTL(c rune, rtl bool) bool {
	switch {
	case unicode.In(c, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko):
		return true
	case unicode.IsLetter(c) || unicode.IsDigit(c):
		return false
	}
	return rtl
}

type attachmentBox struct {
	box   driver.Bounds
	shown bool
}

// Release implements core.TextLayout.
func (*textLayout) Retain()  {}
func (*textLayout) Release() {}

// Attachment implements core.AttachmentLayout.
func (l *textLayout) Attachment(i int) (driver.Bounds, bool) {
	if i < 0 || i >= len(l.boxes) {
		return driver.Bounds{}, false
	}
	return l.boxes[i].box, l.boxes[i].shown
}

// Prepare implements core.TextEngine.
func (s *surface) Prepare(t *driver.AttributedText) driver.PreparedText {
	ps := s.paragraphStyle(t)
	style, drawn := ps.style, ps.drawn
	var paraZigzag map[string]string
	if webstyle.HasZigzagDecoration(t.Style) {
		paraZigzag = map[string]string{}
		webstyle.ApplyZigzagDecoration(paraZigzag, t.Style)
	}
	var spans []span
	at := 0
	for _, sp := range t.Spans {
		start, end := max(sp.Start, at), min(sp.End, len(t.Text))
		if start >= end {
			continue
		}
		if paraZigzag != nil && start > at {
			spans = append(spans, span{start: at, end: start, style: paraZigzag, language: t.Style.Font.Language, synthetic: true})
		}
		// Alignment is the paragraph's.
		css := fontStyleBase(sp.Style)
		delete(css, "text-align")
		delete(css, "text-indent")
		if sp.Background.Color != 0 {
			spanBackground(css, sp.Background)
		}
		webstyle.ApplyZigzagDecoration(css, sp.Style)
		if sp.Hidden {
			// In place, as the browser hides an inline box: out of copies
			// and screen readers too.
			css["visibility"] = "hidden"
		}
		spans = append(spans, span{start: start, end: end, style: css, language: sp.Style.Font.Language, link: sp.Link, contextMenu: sp.ContextMenu, cursor: sp.Cursor, hidden: sp.Hidden})
		at = end
	}
	if paraZigzag != nil && at < len(t.Text) {
		spans = append(spans, span{start: at, end: len(t.Text), style: paraZigzag, language: t.Style.Font.Language, synthetic: true})
	}
	var copies []string
	var copyItems []*driver.ClipboardItem
	var aligns []string
	for i, a := range t.Attachments {
		if a.Align == driver.VerticalAlignCenter {
			if aligns == nil {
				aligns = make([]string, len(t.Attachments))
			}
			ext := s.fontExtent(placeholderStyle(t, a.Offset))
			aligns[i] = webstyle.Px(a.Ascent(ext) - a.Size.Height)
		}
		for _, sp := range t.Spans {
			if sp.Start == a.Offset {
				if sp.Copy != "" {
					if copies == nil {
						copies = make([]string, len(t.Attachments))
					}
					copies[i] = sp.Copy
				}
				if sp.CopyItem != nil && len(sp.CopyItem.Representations) > 0 {
					if copyItems == nil {
						copyItems = make([]*driver.ClipboardItem, len(t.Attachments))
					}
					copyItems[i] = sp.CopyItem
				}
			}
		}
	}
	p := &preparedText{
		s:    s,
		text: t.Text, language: t.Style.Font.Language, style: style, spans: spans,
		attachments: t.Attachments, aligns: aligns, copies: copies, copyItems: copyItems,
		drawn: drawn, maxLines: t.MaxLines, para: ps, vertical: t.Style.WritingMode.IsVertical(),
		indent: t.Style.Indent,
	}
	if t.MaxLines != 1 && t.Text != "" {
		p.lineBreak = t.Style.LineBreak
	}
	// A canvas measures no indent, so an indented text takes the DOM's.
	if len(spans) == 0 && len(t.Attachments) == 0 && oneLine(t.Text) && t.Style.Indent <= 0 {
		p.line = ps.line
	}
	if t.Ellipsize == driver.EllipsizeHead || t.Ellipsize == driver.EllipsizeMiddle {
		switch {
		case t.MaxLines == 1 && !strings.ContainsAny(t.Text, "\n\r"):
			c := *t
			p.cut = &c
		case t.MaxLines > 1:
			c := *t
			p.cut, p.rest = &c, true
		}
	}
	return p
}

// spanBackground paints each inline fragment separately. A background image gives an inset band its own rounded corners without changing the size of the inline box or the text's selection.
func spanBackground(css map[string]string, bg driver.TextBackground) {
	inset := func(l driver.Length) (length string, percent float32) {
		if p, ok := l.Percent(); ok && p > 0 {
			return fmt.Sprintf("%g%%", min(100, p)), min(100, p)
		}
		if p, ok := l.Points(); ok && p > 0 {
			if math.IsInf(float64(p), 1) {
				return "100%", 100
			}
			return webstyle.Px(p), 0
		}
		return "0px", 0
	}
	top, topPct := inset(bg.Top)
	bottom, bottomPct := inset(bg.Bottom)
	css["box-decoration-break"], css["-webkit-box-decoration-break"] = "clone", "clone"
	if top == "0px" && bottom == "0px" {
		css["background-color"] = webstyle.Color(bg.Color)
		css["border-radius"] = webstyle.Px(bg.Radius)
		return
	}
	css["background-size"] = "100% max(0px, calc(100% - " + top + " - " + bottom + "))"
	css["background-repeat"] = "no-repeat"
	// A percentage position is measured over the free space (the top and bottom insets together), rather than the whole inline box.
	y := top
	if topPct > 0 {
		if bottomPct > 0 {
			y = fmt.Sprintf("%g%%", 100*topPct/(topPct+bottomPct))
		} else {
			y = "calc(100% - " + bottom + ")"
		}
	}
	css["background-position"] = "left " + y
	fill := webstyle.Color(bg.Color)
	if bg.Radius <= 0 {
		css["background-image"] = "linear-gradient(" + fill + "," + fill + ")"
		return
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="100%%" height="100%%" rx="%g" fill="%s"/></svg>`, bg.Radius, fill)
	css["background-image"] = "url(data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)) + ")"
}

// paragraphStyle is the CSS of t's paragraph, kept by what makes it: a
// table's cells share a few, and making the CSS anew for every text was
// a third of preparing it. Its maps are shared, never changed.
type paragraphStyle struct {
	style, drawn map[string]string
	line         lineFont // empty when a canvas cannot measure it
	css          string   // the drawn text's, once made (paragraphCSS)
	// tab and leastTab are what measureCharacters measured last: the least follows from the font, as a tab does.
	tab, leastTab driver.Points
}

type paragraphKey struct {
	style     driver.TextStyleKey
	shadow    driver.TextShadow
	maxLines  int
	ellipsize driver.EllipsizeMode
	tabs      bool
}

func (s *surface) paragraphStyle(t *driver.AttributedText) *paragraphStyle {
	hasTabs := strings.IndexByte(t.Text, '\t') >= 0
	key := paragraphKey{driver.TextStyleKeyOf(t.Style), t.Shadow, t.MaxLines, t.Ellipsize, hasTabs}
	if ps, ok := s.paragraphs[key]; ok {
		return ps
	}
	style := fontStyleBase(t.Style)
	// Every property is set, so the measuring element keeps none of the
	// last text's.
	style["display"], style["-webkit-box-orient"], style["-webkit-line-clamp"], style["overflow"] =
		"block", "", "", "visible"
	if t.Style.WritingMode.IsVertical() {
		style["writing-mode"] = "vertical-rl"
		style["text-orientation"] = "mixed"
	} else {
		style["writing-mode"] = "horizontal-tb"
		style["text-orientation"] = "mixed"
	}
	style["text-shadow"] = webstyle.TextShadow(t.Shadow)
	if hasTabs {
		style["tab-size"] = s.tabSizeCSS(t.Style)
	} else {
		style["tab-size"] = "8"
	}
	var drawn map[string]string
	if t.MaxLines > 0 {
		style["display"], style["-webkit-box-orient"], style["-webkit-line-clamp"], style["overflow"] =
			"-webkit-box", "vertical", strconv.Itoa(t.MaxLines), "hidden"
		if t.Ellipsize == driver.EllipsizeClip {
			drawn = map[string]string{"display": "block", "-webkit-box-orient": "", "-webkit-line-clamp": ""}
		}
	}
	ps := &paragraphStyle{style: style, drawn: drawn}
	ps.line, _ = canvasFont(t.Style)
	if s.paragraphs == nil || len(s.paragraphs) >= 1024 {
		s.paragraphs = map[paragraphKey]*paragraphStyle{}
	}
	s.paragraphs[key] = ps
	return ps
}

// spanClass is the class of a span of style css, nil for none, held
// by one more holder.
func (s *surface) spanClass(css map[string]string) *classRule {
	c := s.sortedCSS(css)
	s.css = c
	if len(c) == 0 {
		return nil
	}
	r, _ := s.classSheet().class(string(c))
	return r
}

// sortedCSS is css in the order of its names, in the surface's buffer.
func (s *surface) sortedCSS(css map[string]string) cssText {
	names := make([]string, 0, len(css))
	for k := range css {
		names = append(names, k)
	}
	slices.Sort(names)
	c := s.css[:0]
	for _, k := range names {
		c.add(k, css[k])
	}
	s.css = c
	return c
}

// paragraphCSS is the CSS of a text drawn in paragraph style ps, or of
// r's own style without one.
func (s *surface) paragraphCSS(ps *paragraphStyle, r *richText) cssText {
	if ps != nil && ps.css != "" {
		return cssText(ps.css)
	}
	style, drawn := r.style, r.drawn
	if ps != nil {
		style, drawn = ps.style, ps.drawn
	}
	names := make([]string, 0, len(style)+len(drawn))
	for k := range style {
		if _, ok := drawn[k]; !ok {
			names = append(names, k)
		}
	}
	for k := range drawn {
		names = append(names, k)
	}
	slices.Sort(names)
	var c cssText
	for _, k := range names {
		v, ok := drawn[k]
		if !ok {
			v = style[k]
		}
		c.add(k, v)
	}
	if ps != nil {
		ps.css = string(c)
	}
	return c
}

const maxWebFontExtents = 256

// placeholderStyle returns the text style surrounding the attachment at byte
// offset i: the enclosing span's style when one covers i, else the paragraph's.
func placeholderStyle(t *driver.AttributedText, i int) driver.TextStyle {
	for _, sp := range t.Spans {
		if sp.Start <= i && i < sp.End {
			return sp.Style
		}
	}
	return t.Style
}

// fontExtent returns the ascent and descent of st's font in points, measured
// once per FontKey against the browser's inline text-top/text-bottom box inside
// measureRoot (falling back to Canvas2D fontBoundingBox metrics when
// measureRoot is absent).
func (s *surface) fontExtent(st driver.TextStyle) driver.FontExtent {
	key := driver.FontKeyOf(st.Font)
	if ext, ok := s.fontExtents[key]; ok {
		return ext
	}
	var asc, desc float64
	if s.doc.Truthy() && s.measureRoot.Truthy() && s.measureRoot.Get("isConnected").Bool() {
		if !s.extentProbe.Truthy() {
			probe := s.doc.Call("createElement", "div")
			setStyle(probe, map[string]string{
				"position": "absolute", "left": "0", "top": "0",
				"white-space": "nowrap", "line-height": "normal",
			})
			mk := func(va string) js.Value {
				sp := s.doc.Call("createElement", "span")
				setStyle(sp, map[string]string{
					"display": "inline-block", "width": "0", "height": "0", "vertical-align": va,
				})
				probe.Call("appendChild", sp)
				return sp
			}
			probe.Call("append", "\u200b")
			s.extentBase = mk("baseline")
			s.extentTop = mk("text-top")
			s.extentBottom = mk("text-bottom")
			s.extentCSS = newCSSBox(probe)
			s.measureRoot.Call("appendChild", probe)
			s.extentProbe = probe
		}
		css := fontStyleBase(st)
		css["line-height"] = "normal"
		css["vertical-align"] = "baseline"
		css["white-space"] = "nowrap"
		s.extentCSS.set(css)
		if s.extentLang != st.Font.Language {
			s.extentLang = st.Font.Language
			setAttr(s.extentProbe, "lang", st.Font.Language)
		}
		baseY := s.extentBase.Call("getBoundingClientRect").Get("bottom").Float()
		topY := s.extentTop.Call("getBoundingClientRect").Get("top").Float()
		botY := s.extentBottom.Call("getBoundingClientRect").Get("bottom").Float()
		asc = baseY - topY
		desc = botY - baseY
	}
	if !(asc+desc > 0) && s.doc.Truthy() {
		if s.metrics.IsUndefined() || s.metrics.IsNull() {
			s.metrics = s.doc.Call("createElement", "canvas").Call("getContext", "2d")
		}
		if s.metrics.Truthy() {
			italic := "normal"
			if st.Font.Italic {
				italic = "italic"
			}
			weight := st.Font.Weight
			if weight == 0 {
				weight = 400
			}
			var lang canvaslang.Lang
			changed := lang.Set(s.metrics, st.Font.Language)
			lang.Font(s.metrics, italic+" "+strconv.Itoa(int(weight))+" "+webstyle.Px(st.Font.Size)+" "+cssFamily(st.Font.Family), changed)
			m := s.metrics.Call("measureText", "H")
			a, d := m.Get("fontBoundingBoxAscent"), m.Get("fontBoundingBoxDescent")
			if a.Type() == js.TypeNumber && d.Type() == js.TypeNumber {
				if fa, fd := a.Float(), d.Float(); fa+fd > 0 {
					asc, desc = fa, fd
				}
			}
		}
	}
	if !(asc+desc > 0) {
		asc = float64(st.Font.Size) * 0.8
		desc = float64(st.Font.Size) * 0.2
	}
	ext := driver.FontExtent{
		Ascent:  driver.Points(max(0, asc)),
		Descent: driver.Points(max(0, desc)),
	}
	if s.fontExtents == nil || len(s.fontExtents) >= maxWebFontExtents {
		s.fontExtents = map[driver.FontKey]driver.FontExtent{}
	}
	s.fontExtents[key] = ext
	return ext
}

// tabSizeCSS returns a CSS tab-size length equal to eight shaped spaces of st's
// font plus letter spacing, or "8" when DOM metrics are unavailable. Blink's
// default tab-size: 8 multiplies the font's raw untracked space advance, which
// diverges from shaped spaces on tracked system fonts such as SF Pro on macOS.
func (s *surface) tabSizeCSS(st driver.TextStyle) string {
	return tabStopCSS(s.eightSpacesWidth(st.Font), st.LetterSpacing)
}

func (s *surface) eightSpacesWidth(f driver.Font) driver.Points {
	key := driver.FontKeyOf(f)
	if w, ok := s.tabSpaces[key]; ok {
		return w
	}
	if !s.doc.Truthy() || !s.measureRoot.Truthy() || !s.measureRoot.Get("isConnected").Bool() {
		return 0
	}
	if !s.tabProbe.Truthy() {
		probe := s.doc.Call("createElement", "div")
		setStyle(probe, map[string]string{
			"position": "absolute", "left": "0", "top": "0",
			"white-space": "pre", "width": "max-content",
		})
		probe.Set("textContent", "        ")
		s.tabCSS = newCSSBox(probe)
		s.measureRoot.Call("appendChild", probe)
		s.tabProbe = probe
	}
	s.tabCSS.set(fontStyleBase(driver.TextStyle{Font: f}))
	if s.tabLang != f.Language {
		s.tabLang = f.Language
		setAttr(s.tabProbe, "lang", f.Language)
	}
	w := driver.Points(s.tabProbe.Call("getBoundingClientRect").Get("width").Float())
	if !(w > 0) {
		return 0
	}
	if s.tabSpaces == nil || len(s.tabSpaces) >= maxWebFontExtents {
		s.tabSpaces = map[driver.FontKey]driver.Points{}
	}
	s.tabSpaces[key] = w
	return w
}

// verticalAligns are the CSS keywords of the vertical aligns that correspond
// directly to CSS's vertical-align of a replaced inline box against the font
// around it; VerticalAlignCenter has no CSS keyword and resolves in Prepare to
// a vertical-align length from the surrounding font's ascent and descent.
var verticalAligns = map[driver.VerticalAlign]string{
	driver.VerticalAlignTextTop:    "text-top",
	driver.VerticalAlignTextBottom: "text-bottom",
	driver.VerticalAlignMiddle:     "middle",
}

// appendText appends the text from byte start to end to el, an empty inline block of its size in place of each attachment's character: the line holds it as core.TextAttachment.Extent says, its baseline its bottom less its Descent, and its view is drawn over it. A block carries what a copy takes in its place in data-copy.
func (r *richText) appendText(doc, el js.Value, start, end int) {
	for i, a := range r.attachments {
		if a.Offset < start || a.Offset >= end {
			continue
		}
		before := a.Offset
		leading := a.Spacer && a.Offset == start
		if a.Spacer && !leading {
			before -= len(driver.PaddingGlue)
		}
		if before > start {
			r.appendLines(doc, el, start, before)
		}
		glue := func() {
			g := doc.Call("createElement", "span")
			g.Call("setAttribute", "data-hidden", "")
			g.Call("setAttribute", "aria-hidden", "true")
			g.Call("append", driver.PaddingGlue)
			el.Call("appendChild", g)
		}
		if a.Spacer && !leading {
			glue()
		}
		align := verticalAligns[a.Align]
		if i < len(r.aligns) && r.aligns[i] != "" {
			align = r.aligns[i]
		}
		if align == "" {
			align = "baseline"
			if a.Descent > 0 {
				// An empty inline block's baseline is its bottom: lowered, it reaches Descent below the line's.
				align = webstyle.Px(-a.Descent)
			}
		}
		ph := doc.Call("createElement", "span")
		ph.Call("setAttribute", "data-attachment", i)
		if i < len(r.copies) && r.copies[i] != "" {
			ph.Call("setAttribute", "data-copy", r.copies[i])
		}
		if i < len(r.copyItems) && r.copyItems[i] != nil {
			if encoded := encodeWebCopyItem(r.copyItems[i]); encoded != "" {
				ph.Call("setAttribute", "data-copy-item", encoded)
			}
		}
		setStyle(ph, map[string]string{
			"display": "inline-block", "vertical-align": align,
			"width": webstyle.Px(a.Size.Width), "height": webstyle.Px(a.Size.Height),
			"user-select": "none", "-webkit-user-select": "none",
		})
		el.Call("appendChild", ph)
		start = a.Offset + len(string(driver.AttachmentRune))
		if r.breaksAt(start) {
			appendBreak(doc, el, "", true)
		}
		if leading {
			glue()
			start += len(driver.PaddingGlue)
		}
	}
	if start < end {
		r.appendLines(doc, el, start, end)
	}
}

// fill puts the text in el: as it is, or as a <span> per span carrying its byte offset, so a press can tell the character it hit. Links take keyboard focus when interactive. The caller sets el's lang; a span in another language carries its own. held is the classes of el's spans, which fill lets go of for the new ones.
func (r *richText) fill(s *surface, el js.Value, interactive bool, held *spanClasses) {
	s.classes.releaseSpans(held)
	doc := s.doc
	if r.plain() {
		el.Set("textContent", r.text)
		return
	}
	el.Set("textContent", "")
	at := 0
	for _, sp := range r.spans {
		if sp.start > at {
			r.appendText(doc, el, at, sp.start)
		}
		e := doc.Call("createElement", "span")
		link := sp.link && interactive
		if c := s.spanClass(sp.style); c != nil {
			e.Set("className", c.name)
			*held = append(*held, c)
		}
		if sp.cursor != driver.CursorAuto {
			setStyle(e, map[string]string{"cursor": sp.cursor.Name()})
		}
		if sp.language != r.language && sp.language != "" {
			e.Call("setAttribute", "lang", sp.language)
		}
		r.appendText(doc, e, sp.start, sp.end)
		if !sp.synthetic {
			e.Call("setAttribute", "data-start", sp.start)
		}
		if sp.hidden {
			e.Call("setAttribute", "data-hidden", "")
		}
		if link {
			e.Call("setAttribute", "role", "link")
			e.Call("setAttribute", "tabindex", "0")
		}
		el.Call("appendChild", e)
		at = sp.end
	}
	if at < len(r.text) {
		r.appendText(doc, el, at, len(r.text))
	}
}

// Measure implements core.PreparedText with the browser's layout.
func (p *preparedText) Measure(maxExtent driver.Points) driver.Size {
	if size, ok := p.quick(); ok && (maxExtent.IsAuto() || size.Width <= maxExtent) {
		return size
	}
	p.breakAt(maxExtent)
	m := p.hold()
	limit := "none"
	if !maxExtent.IsAuto() {
		limit = webstyle.Px(maxExtent)
	}
	if p.vertical {
		p.s.measureCSS.set1("width", "max-content")
		p.s.measureCSS.set1("height", "max-content")
		p.s.measureCSS.set1("max-width", "none")
		p.s.measureCSS.set1("max-height", limit)
		r := m.Call("getBoundingClientRect")
		h := r.Get("height").Float()
		if p.text == "" {
			h = 0
		}
		return driver.Size{Width: driver.Points(r.Get("width").Float()), Height: driver.Points(h)}
	}
	p.s.measureCSS.set1("height", "auto")
	p.s.measureCSS.set1("max-height", "none")
	p.s.measureCSS.set1("max-width", limit)
	r := m.Call("getBoundingClientRect")
	w := r.Get("width").Float()
	if p.text == "" {
		w = 0
	}
	return driver.Size{Width: driver.Points(w), Height: driver.Points(r.Get("height").Float())}
}

// unclamped returns the inline extent of p on one line (width horizontally, height vertically).
func (p *preparedText) unclamped() driver.Points {
	if size, ok := p.quick(); ok {
		return size.Width
	}
	p.breakAt(driver.Auto)
	m := p.hold()
	p.s.measureCSS.set1("max-width", "none")
	p.s.measureCSS.set1("max-height", "none")
	if p.vertical {
		p.s.measureCSS.set1("width", "max-content")
		p.s.measureCSS.set1("height", "max-content")
		return driver.Points(m.Call("getBoundingClientRect").Get("height").Float())
	}
	p.s.measureCSS.set1("height", "auto")
	return driver.Points(m.Call("getBoundingClientRect").Get("width").Float())
}

// FirstBaseline measures the actual browser line baseline, including the metrics of any fallback fonts. The bottom of an empty inline block with baseline alignment sits on that baseline.
func (l *textLayout) FirstBaseline() (driver.Points, bool) {
	if l.vertical {
		return 0, false
	}
	p := &preparedText{s: l.s, richText: l.richText}
	m := p.hold()
	defer p.Release()
	l.s.measureCSS.set1("width", webstyle.Px(l.width))
	l.s.measureCSS.set1("max-width", "none")
	l.s.measureCSS.set1("white-space", whiteSpace(l.oneLine))
	defer l.s.measureCSS.set1("white-space", whiteSpace(false))
	defer l.s.measureCSS.set1("width", "max-content")
	marker := l.s.doc.Call("createElement", "span")
	setStyle(marker, map[string]string{
		"display": "inline-block", "width": "0", "height": "0", "vertical-align": "baseline",
	})
	m.Call("prepend", marker)
	defer marker.Call("remove")
	y := marker.Call("getBoundingClientRect").Get("bottom").Float() - m.Call("getBoundingClientRect").Get("top").Float()
	return driver.Points(y), true
}

// TextLines implements core.LineLayout: the text laid out again in the
// measuring element at its width, its lines the rows its characters'
// boxes fall in, their metrics those of the font each starts in.
func (l *textLayout) TextLines() []driver.TextLine {
	if l.text == "" {
		return nil
	}
	p := &preparedText{s: l.s, richText: l.richText}
	m := p.hold()
	defer p.Release()
	l.s.measureCSS.set1("width", webstyle.Px(l.width))
	if l.vertical {
		l.s.measureCSS.set1("height", webstyle.Px(l.height))
		defer l.s.measureCSS.set1("height", "auto")
	} else {
		l.s.measureCSS.set1("height", "auto")
	}
	l.s.measureCSS.set1("max-width", "none")
	l.s.measureCSS.set1("max-height", "none")
	l.s.measureCSS.set1("white-space", whiteSpace(l.oneLine))
	defer l.s.measureCSS.set1("white-space", whiteSpace(false))
	defer l.s.measureCSS.set1("width", "max-content")
	origin := m.Call("getBoundingClientRect")
	left, top := origin.Get("left").Float(), origin.Get("top").Float()
	r := l.s.doc.Call("createRange")
	var lines []driver.TextLine
	var bottom float64
	var colLeft float64
	at := 0       // the byte offset of the node walked
	opens := -1   // that of an attachment a line starts with, until its first character
	opensAt := 0. // where that is
	var walk func(n js.Value)
	walk = func(n js.Value) {
		switch n.Get("nodeType").Int() {
		case 3: // text
			s := n.Get("data").String()
			u := 0
			for i, c := range s {
				units := len(utf16.Encode([]rune{c}))
				r.Call("setStart", n, u)
				r.Call("setEnd", n, u+units)
				u += units
				b := r.Call("getBoundingClientRect")
				x0, y0 := b.Get("left").Float()-left, b.Get("top").Float()-top
				x1, y1 := x0+b.Get("width").Float(), y0+b.Get("height").Float()
				if l.vertical {
					if x1 <= x0 {
						continue
					}
					if k := len(lines); k == 0 || x1 <= colLeft+0.5 {
						font := n.Get("parentElement").Call("closest", "span, div")
						tl := l.s.lineAt(font, at+i, x0, y0, x1-x0, y1-y0)
						tl.Bounds = driver.Bounds{Origin: driver.Point{X: driver.Points(x0), Y: driver.Points(y0)},
							Size: driver.Size{Width: driver.Points(x1 - x0), Height: driver.Points(y1 - y0)}}
						lines = append(lines, tl)
						colLeft = x0
					} else {
						last := &lines[k-1]
						y := min(float64(last.Bounds.Origin.Y), y0)
						bot := max(float64(last.Bounds.Origin.Y+last.Bounds.Size.Height), y1)
						last.Bounds.Origin.Y, last.Bounds.Size.Height = driver.Points(y), driver.Points(bot-y)
						x := min(float64(last.Bounds.Origin.X), x0)
						right := max(float64(last.Bounds.Origin.X+last.Bounds.Size.Width), x1)
						last.Bounds.Origin.X, last.Bounds.Size.Width = driver.Points(x), driver.Points(right-x)
						colLeft = min(colLeft, x0)
					}
					lines[len(lines)-1].End = at + i + len(string(c))
					continue
				}
				if y1 <= y0 {
					continue
				}
				if k := len(lines); k == 0 || y0 >= bottom-0.5 {
					font := n.Get("parentElement").Call("closest", "span, div")
					start := at + i
					if opens >= 0 {
						start, x1, x0 = opens, max(x1, opensAt), min(x0, opensAt)
						opens = -1
					}
					lines = append(lines, l.s.lineAt(font, start, x0, y0, x1-x0, y1-y0))
					bottom = y1
				} else {
					last := &lines[k-1]
					x := min(float64(last.Bounds.Origin.X), x0)
					right := max(float64(last.Bounds.Origin.X+last.Bounds.Size.Width), x1)
					last.Bounds.Origin.X, last.Bounds.Size.Width = driver.Points(x), driver.Points(right-x)
					bottom = max(bottom, y1)
				}
				lines[len(lines)-1].End = at + i + len(string(c))
			}
			at += len(s)
		case 1: // element
			if n.Call("hasAttribute", "data-attachment").Bool() {
				b := n.Call("getBoundingClientRect")
				x0, x1 := b.Get("left").Float()-left, b.Get("right").Float()-left
				middle := (b.Get("top").Float()+b.Get("bottom").Float())/2 - top
				if k := len(lines); k > 0 && middle < bottom {
					last := &lines[k-1]
					x := min(float64(last.Bounds.Origin.X), x0)
					right := max(float64(last.Bounds.Origin.X+last.Bounds.Size.Width), x1)
					last.Bounds.Origin.X, last.Bounds.Size.Width = driver.Points(x), driver.Points(right-x)
					last.End = at + len(string(driver.AttachmentRune))
				} else if opens < 0 {
					opens, opensAt = at, x0
				}
				at += len(string(driver.AttachmentRune))
				return
			}
			for c := n.Get("firstChild"); !c.IsNull(); c = c.Get("nextSibling") {
				walk(c)
			}
		}
	}
	walk(m)
	if l.maxLines > 0 && len(lines) > l.maxLines {
		lines = lines[:l.maxLines]
		lines[len(lines)-1].End = len(l.text)
	}
	return lines
}

// lineAt starts a line at byte offset i, its first character's box
// x, y, w, h, with the metrics of el's font, from a canvas, counting
// CSS half-leading in Ascender, Descender and the line's vertical Bounds.
func (s *surface) lineAt(el js.Value, i int, x, y, w, h float64) driver.TextLine {
	if s.metrics.IsUndefined() || s.metrics.IsNull() {
		s.metrics = s.doc.Call("createElement", "canvas").Call("getContext", "2d")
	}
	cs := js.Global().Call("getComputedStyle", el)
	s.metrics.Set("font", cs.Get("fontStyle").String()+" "+cs.Get("fontWeight").String()+" "+
		cs.Get("fontSize").String()+" "+cs.Get("fontFamily").String())
	capital := s.metrics.Call("measureText", "H")
	small := s.metrics.Call("measureText", "x")
	lineY, lineH, asc, desc := lineMetrics(
		y, h,
		parseCSSLineHeight(cs.Get("lineHeight").String()),
		capital.Get("fontBoundingBoxAscent").Float(),
		capital.Get("fontBoundingBoxDescent").Float(),
	)
	return driver.TextLine{Start: i, End: i,
		Bounds:    driver.Bounds{Origin: driver.Point{X: driver.Points(x), Y: driver.Points(lineY)}, Size: driver.Size{Width: driver.Points(w), Height: driver.Points(lineH)}},
		Ascender:  driver.Points(asc),
		Descender: driver.Points(desc),
		CapHeight: driver.Points(capital.Get("actualBoundingBoxAscent").Float()),
		XHeight:   driver.Points(small.Get("actualBoundingBoxAscent").Float()),
	}
}

// hold puts p in the measuring element and returns it.
func (p *preparedText) hold() js.Value {
	m := p.s.measure
	if p.s.measuring != p {
		p.s.measuring = p
		p.s.measureCSS.set(p.style)
		p.s.measureCSS.set1("white-space", whiteSpace(p.lineBreak != 0))
		if p.s.measureLang != p.language {
			p.s.measureLang = p.language
			setAttr(m, "lang", p.language)
		}
		if p.text == "" {
			p.s.classes.releaseSpans(&p.s.measureSpans)
			m.Set("textContent", "​") // an empty text keeps a line's height
		} else {
			p.fill(p.s, m, false, &p.s.measureSpans)
		}
	}
	return m
}

// Layout implements core.PreparedText. Where the text has attachments,
// it lays the text out in the measuring element at size's width, as the
// element drawing it will, and reads where their placeholders landed.
func (p *preparedText) Layout(size driver.Size) driver.TextLayout {
	inlineLimit := size.Width
	if p.vertical {
		inlineLimit = size.Height
	}
	// The most characters that fit around the ellipsis, as a text of
	// their own.
	fits := func(c *driver.AttributedText) bool {
		q := p.s.Prepare(c).(*preparedText)
		defer q.Release()
		return q.unclamped() <= inlineLimit+0.01
	}
	var cut driver.AttributedText
	switch {
	case p.cut == nil:
	case p.rest:
		// The lines before the last as they wrap, the rest cut.
		whole := *p.cut
		whole.MaxLines = 0
		q := p.s.Prepare(&whole).(*preparedText)
		lines := q.Layout(size).(*textLayout).TextLines()
		q.Release()
		if len(lines) > p.cut.MaxLines {
			cut = p.cut.CutRest(lines[p.cut.MaxLines-1].Start, fits)
		}
	case p.unclamped() > inlineLimit+0.01:
		cut = p.cut.CutToFit(fits)
	}
	if cut.Text != "" {
		q := p.s.Prepare(&cut).(*preparedText)
		defer q.Release()
		l := q.Layout(size).(*textLayout)
		// Attachments by the app's indices: those cut out are hidden.
		if len(p.cut.Attachments) > 0 {
			boxes := make([]attachmentBox, len(p.cut.Attachments))
			for k, o := range cut.Origin {
				if k < len(l.boxes) && o < len(boxes) {
					boxes[o] = l.boxes[k]
				}
			}
			l.boxes = boxes
		}
		return l
	}
	oneLine := p.lineBreak != 0
	if q, ok := p.quick(); ok && q.Width <= size.Width {
		oneLine, p.hangs = true, nil
	} else {
		p.breakAt(inlineLimit)
	}
	l := &textLayout{richText: p.richText, s: p.s, width: size.Width, height: size.Height, oneLine: oneLine}
	l.carets.Set(l.caretLines)
	if len(p.attachments) == 0 {
		return l
	}
	m := p.hold()
	p.s.measureCSS.set1("width", webstyle.Px(size.Width))
	if p.vertical {
		p.s.measureCSS.set1("height", webstyle.Px(size.Height))
		defer p.s.measureCSS.set1("height", "auto")
	} else {
		p.s.measureCSS.set1("height", "auto")
	}
	p.s.measureCSS.set1("max-width", "none")
	p.s.measureCSS.set1("max-height", "none")
	r := m.Call("getBoundingClientRect")
	left, top := r.Get("left").Float(), r.Get("top").Float()
	// A line limit hides the lines below the element's height.
	bottom := top + r.Get("height").Float()
	l.boxes = make([]attachmentBox, len(p.attachments))
	phs := m.Call("querySelectorAll", "[data-attachment]")
	for i := range phs.Length() {
		ph := phs.Index(i)
		k, err := strconv.Atoi(ph.Call("getAttribute", "data-attachment").String())
		if err != nil || k >= len(l.boxes) {
			continue
		}
		b := ph.Call("getBoundingClientRect")
		y := b.Get("top").Float()
		l.boxes[k] = attachmentBox{
			box: driver.Bounds{
				Origin: driver.Point{X: driver.Points(b.Get("left").Float() - left), Y: driver.Points(y - top)},
				Size:   p.attachments[k].Size,
			},
			shown: y+b.Get("height").Float() <= bottom+0.5,
		}
	}
	p.s.measureCSS.set1("width", "max-content")
	return l
}

// Release implements core.PreparedText.
func (p *preparedText) Release() {
	if p.s.measuring == p {
		p.s.measuring = nil
	}
}

// Mounting.

// scrollTo is a batch's scroll of a view, made once its other changes
// are in.
type scrollTo struct {
	v        *view
	to       driver.Point
	animated bool
	relative bool
}

func (s *surface) surfaceEngine() *engine.Engine {
	if eng := s.boundEngine.Load(); eng != nil {
		return eng
	}
	return s.engine
}

// BindEngine implements engine.EngineBinder.
func (s *surface) BindEngine(e *engine.Engine) {
	s.boundEngine.Store(e)
}

// BarrierCapabilities implements engine.BarrierReporter.
func (s *surface) BarrierCapabilities() engine.BarrierCapabilities {
	return engine.BarrierCapabilities{Applied: true, Presented: true}
}

// MountsAtOnce implements engine.SharedMounter: Mount applies a batch
// before it returns.
func (s *surface) MountsAtOnce() {}

// Mount implements engine.Platform; the page has one thread, so it
// applies the batch right away.
func (s *surface) Mount(b *driver.MountBatch) {
	s.MountCommit(0, b)
}

// MountCommit implements engine.SequencedMounter: applies synchronously on the
// page thread (WaitApplied completes on return via SharedMounter) and schedules
// MarkPresented on the next requestAnimationFrame callback.
func (s *surface) MountCommit(seq uint64, b *driver.MountBatch) {
	if s.closed {
		return
	}
	if s.perf != nil && !b.Sent.IsZero() {
		s.perf.RecordLatency(time.Since(b.Sent))
	}
	done := s.perfWork(true)
	driver.Apply(b, s.mount)
	done()
	s.announceDrawn()
	if seq > 0 && !s.closed {
		s.schedulePresent(seq)
	}
}

func (s *surface) schedulePresent(seq uint64) {
	s.pendingPresent = max(s.pendingPresent, seq)
	if s.presentScheduled {
		return
	}
	g := js.Global()
	if g.Get("requestAnimationFrame").Type() != js.TypeFunction {
		doneSeq := s.pendingPresent
		s.pendingPresent = 0
		if eng := s.surfaceEngine(); eng != nil && doneSeq > 0 {
			eng.MarkPresented(eng.SurfaceID(), doneSeq)
		}
		return
	}
	if s.presentRAFFn.IsUndefined() {
		s.presentRAFFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
			s.presentScheduled = false
			s.presentRAFID = js.Undefined()
			if s.closed {
				return nil
			}
			doneSeq := s.pendingPresent
			s.pendingPresent = 0
			if eng := s.surfaceEngine(); eng != nil && doneSeq > 0 {
				eng.MarkPresented(eng.SurfaceID(), doneSeq)
			}
			return nil
		})
	}
	s.presentScheduled = true
	s.presentRAFID = g.Call("requestAnimationFrame", s.presentRAFFn)
}

// announceDrawn tells nsgo.js, the loader, once the app's first frame is in the page, so the page's launch screen fades away over it rather than leaving before the app draws.
func (s *surface) announceDrawn() {
	if s.drawn || s.root == nil {
		return
	}
	s.drawn = true
	if shown := wasmhost.Field("shown"); shown.Type() == js.TypeFunction {
		shown.Invoke()
	}
}

// mount applies b to the page at once, which runs on its one thread.
func (s *surface) mount(b *driver.MountBatch) {
	s.devGeometry.Begin(b.GeometryVersion)
	defer func() { s.devGeometry.End(); s.reportGeometry() }()
	defer collectLater()
	defer s.uncoverFocus()
	defer s.syncTabIndexes()
	s.batch++
	wasSuppressed := s.animator.Running() && !s.animatorWantsFrames()
	preStepped := false
	if wasSuppressed {
		for i := range b.Items {
			if b.Items[i].Kind == driver.ItemAnimation {
				s.animator.Step(s.clock())
				preStepped = true
				break
			}
		}
	}
	var scrolls []scrollTo
	var detached driver.DetachBatch[view]
	compact := func(p *view) {
		p.children = slices.DeleteFunc(p.children, func(c *view) bool { return c.parent != p })
	}
	for i := range b.Items {
		it := &b.Items[i]
		if it.Kind != driver.ItemFrame && it.Kind != driver.ItemText {
			s.dom.flush()
		}
		if it.Kind != driver.ItemRemove && it.Kind != driver.ItemDelete {
			detached.Flush(compact)
		}
		switch it.Kind {
		case driver.ItemAnimation:
			s.animator.Apply(it.Animation())
			continue
		case driver.ItemCreate:
			v := s.create(it.ID, it.View)
			if it.ID == b.Root {
				s.root = v
				s.host.Call("appendChild", v.el)
			}
			continue
		case driver.ItemAlert:
			if fn, ok := webAlerts.Get(); ok {
				fn(s, it.Alert())
			}
			continue
		case driver.ItemDismissKeyboard:
			if el := s.doc.Get("activeElement"); editing(el) {
				el.Call("blur")
			}
			continue
		case driver.ItemSetClipboard:
			s.answerSetClipboard(it)
			continue
		case driver.ItemClearTextSelection:
			s.clearSelection()
			continue
		case driver.ItemClearClipboard:
			s.clearClipboard(it.Value)
			continue
		case driver.ItemReadClipboard:
			s.readClipboard(it)
			continue
		case driver.ItemDiskSpace:
			if fn, ok := webDiskSpaces.Get(); ok {
				fn(s, it.Count)
			}
			continue
		case driver.ItemSetClipboardImage:
			if fn, ok := webClipboardImages.Get(); ok {
				if data, ok := it.Data().([]byte); ok {
					fn(s, data)
				}
			}
			continue
		case driver.ItemOpenURL:
			s.openURL(it.Value, it.Count)
			continue
		case driver.ItemKeepAwake:
			if it.Awake() != nil && it.Awake().Display {
				if fn, ok := webAwakeKeep.Get(); ok {
					fn(s, it.Count)
				}
			}
			continue
		case driver.ItemReleaseAwake:
			if fn, ok := webAwakeRelease.Get(); ok {
				fn(s, it.Count)
			}
			continue
		case driver.ItemSensor:
			if fn, ok := webSensors.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemBiometricAvailability, driver.ItemBiometricAuthenticate:
			s.engine.Dispatch(driver.NoBiometric(it))
			continue
		case driver.ItemAuthSession:
			if fn, ok := webAuthSessions.Get(); ok {
				fn(s, it.Count, *it.Auth())
			}
			continue
		case driver.ItemAudio:
			if fn, ok := webAudios.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemNowPlaying:
			if fn, ok := webNowPlayings.Get(); ok {
				fn(s, it.Count, it.NowPlaying())
			}
			continue
		case driver.ItemSpeech:
			if fn, ok := webSpeeches.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemSpeak:
			if fn, ok := webSpeaks.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemWebCookies:
			// A page reaches no frame's cookie store, and none of another origin's or an HttpOnly one at all.
			s.engine.Dispatch(driver.NoWebCookies(it))
			continue
		case driver.ItemNotificationPermission, driver.ItemShowNotification, driver.ItemCloseNotification, driver.ItemBadge, driver.ItemTaskProgress:
			if fn, ok := webNotifications.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemPermission:
			if fn, ok := webPermissions.Get(); ok {
				fn(s, it.Count, *it.Permission())
			}
			continue
		case driver.ItemPickImages, driver.ItemPickMedia, driver.ItemPickFiles, driver.ItemPickDirectories,
			driver.ItemPickScreenColor, driver.ItemShare, driver.ItemSaveFile:
			if fn, ok := webFilePickers.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemTakePhoto, driver.ItemScanCode:
			if fn, ok := webCameras.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemOpenDirectory, driver.ItemReleaseDirectory:
			s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDirectoryPersistence})
			continue
		case driver.ItemOpenFile:
			s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFileOpener})
			continue
		case driver.ItemRevealFile, driver.ItemTrashFile:
			s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFileRevealer})
			continue
		case driver.ItemInstallPackage:
			s.engine.Dispatch(driver.NoPackageInstaller(it.Count))
			continue
		case driver.ItemCapture:
			if fn, ok := webCaptures.Get(); ok {
				fn(s, it.ID, it.Count)
			}
			continue
		case driver.ItemRenderDrawing:
			if fn, ok := webRenderDrawings.Get(); ok {
				fn(s, it.Count, it.RenderDrawing())
			} else {
				s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDrawingRenderer})
			}
			continue
		case driver.ItemAppearance:
			s.setAppearance(it.Appearance)
			continue
		case driver.ItemMouseAsTouch:
			setMouseAsTouch(it.On)
			continue
		case driver.ItemDirection:
			s.rtl, s.language = it.RTL, it.Language
			continue
		case driver.ItemCheckForUpdates:
			s.checkForUpdates(it)
			continue
		case driver.ItemQuit:
			if it.On {
				s.restartUpdatedPage()
			}
			continue
		case driver.ItemPopupMenu:
			if fn, ok := webPopupMenus.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemPointerLock:
			if fn, ok := webPointerLocks.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemImageInfo:
			if fn, ok := webImageSizes.Get(); ok {
				fn(s, it)
			}
			continue
		case driver.ItemKeepImage:
			if fn, ok := webImageKeep.Get(); ok {
				fn(s, it.Value)
			}
			continue
		case driver.ItemReleaseImage:
			if fn, ok := webImageRelease.Get(); ok {
				fn(s, it.Value)
			}
			continue
		case driver.ItemImageCacheLimit:
			if fn, ok := webImageLimit.Get(); ok {
				fn(s, it.Bytes)
			}
			continue
		case driver.ItemTrimMemory:
			s.canvasRasters.Clear()
			if fn, ok := webImageTrim.Get(); ok {
				fn(s)
			}
			continue
		case driver.ItemAnnounce:
			s.announce(it.Value)
			continue
		case driver.ItemHapticPattern:
			s.playHapticPattern(it.HapticPattern())
			continue
		case driver.ItemKeymap:
			s.setKeymap(it.Keys(), it.HeldKeys, it.HeldMouseButtons, it.Field)
			continue
		case driver.ItemTitle:
			s.setPageTitle(it.Value)
			continue
		case driver.ItemPageHead:
			if it.Head() != nil {
				s.setPageHead(*it.Head())
			}
			continue
		case driver.ItemStatusBar, driver.ItemBackUnhandled, driver.ItemBackPreview, driver.ItemMenu, driver.ItemRequestReview:
			// A page has no status bar, menu bar or store review prompt, and
			// the browser's back is its own.
			continue
		case driver.ItemHistory:
			s.setHistory(int(it.Count), it.Address())
			continue
		case driver.ItemOrientation:
			s.setOrientation(driver.Orientation(it.Count))
			continue
		case driver.ItemWindow:
			s.windowCommand(it.Window())
			continue
		case driver.ItemBlockNative:
			s.setBlockNative(it.ID)
			continue
		case driver.ItemReleaseOffscreen:
			if fn, ok := webReleaseOffscreens.Get(); ok {
				fn(s, it.OffscreenID)
			}
			continue
		}
		v := s.view(it.ID)
		if v == nil {
			continue
		}
		switch it.Kind {
		case driver.ItemInsert:
			parent := s.view(it.Parent)
			if parent == nil {
				continue
			}
			if old := v.parent; old != nil {
				old.children = slices.DeleteFunc(old.children, func(c *view) bool { return c == v })
				if old != parent {
					v.setStackZ(0)
					if old.stacked || len(s.treeOrders[old]) > 0 {
						s.markOrder(old)
					}
				}
			}
			v.parent = parent
			at := len(parent.children)
			for j, c := range parent.children {
				if c.id == it.Before {
					at = j
					break
				}
			}
			parent.children = slices.Insert(parent.children, at, v)
			s.slopsMoved = s.slopsMoved || len(s.slops) > 0
			if v.tabOff || v.inDisabledView() {
				s.retab = true
			}
			if el := v.outer(); el.Truthy() && !v.pinnedTrack {
				if el.Get("parentNode").Equal(parent.content) {
					s.markOrder(parent)
				} else if parent.stackDirty || parent.stacked || len(s.treeOrders[parent]) > 0 {
					s.placeChild(parent.content, el, js.Null())
					s.markOrder(parent)
				} else {
					ref := js.Null()
					if before := s.view(it.Before); before != nil && !before.pinnedTrack && before.outer().Get("parentNode").Equal(parent.content) {
						ref = before.outer()
					}
					s.placeChild(parent.content, el, ref)
				}
			}
			b := driver.Edges{}
			if parent.kind != driver.KindScroll {
				b = parent.border
			}
			v.unborder(b)
			if parent.grouped || v.el.Call("hasAttribute", "aria-hidden").Bool() {
				v.hideFromReaders()
			}
			// A text's children are its attachments, which copying leaves
			// out.
			v.el.Get("classList").Call("toggle", "nsgo-attachment", parent.kind == driver.KindText)
			if v.kind == driver.KindModal && !v.presented {
				v.presented = true
				s.present(v)
				s.covers.modals = append(s.covers.modals, v)
			}
			s.covers.stale = true
			s.appear(v, it.Transition())
			if v.framed && v.el.Get("isConnected").Bool() {
				// Kept content can move between scroll views without a new drawing, and a new subtree's canvases drew before it reached the page. A subtree still being assembled waits for its root's insert, so each canvas is checked once.
				if ch := canvases.Load(); ch != nil {
					ch.refreshScale(s, v.el)
				}
			}
			s.markGlassDirty()
		case driver.ItemTreeOrder:
			if order := it.TreeOrder(); len(order) > 0 {
				if s.treeOrders == nil {
					s.treeOrders = map[*view][]driver.NodeID{}
				}
				s.treeOrders[v] = order
			} else {
				delete(s.treeOrders, v)
			}
			s.markOrder(v)
			s.covers.stale = true
			s.markGlassDirty()
		case driver.ItemRemove:
			s.covers.stale = true
			if old := v.parent; old != nil && (old.stacked || len(s.treeOrders[old]) > 0) {
				s.markOrder(old)
			}
			detached.Detach(&v.parent)
			v.setStackZ(0)
			if el := v.outer(); canMove() && el.Get("isConnected").Bool() {
				// Parked, not taken out of the page, so its scroll offsets and
				// an iframe's page are there when it is inserted again.
				s.parked.Call("moveBefore", el, js.Null())
			} else {
				el.Call("remove")
			}
			s.markGlassDirty()
		case driver.ItemDelete:
			// Forgotten first, so events its removal fires are not sent.
			s.covers.stale = true
			if old := v.parent; old != nil && (old.stacked || len(s.treeOrders[old]) > 0) {
				s.markOrder(old)
			}
			detached.Detach(&v.parent)
			delete(s.treeOrders, v)
			if v.stacked {
				v.stacked = false
				s.stackedCount--
			}
			v.children = nil
			s.views[it.ID] = nil
			s.removeGlassView(v)
			if v.sc != nil {
				v.sc.stopRaster()
				v.sc.stopZoom()
			}
			if v.bar != nil {
				v.bar.stop()
			}
			v.stopTransformRaster()
			delete(s.slicedCanvases, v)
			delete(s.stickyBound, v)
			delete(s.slops, v)
			s.dom.forget(it.ID)
			if v.kind == driver.KindModal {
				if v.cancelAnim != nil {
					v.cancelAnim()
				}
				s.covers.modals = slices.DeleteFunc(s.covers.modals, func(m *view) bool { return m == v })
				id := v.id
				defer s.engine.Dispatch(driver.Event{Kind: driver.EventModalDismissed, ID: id})
			}
			if v.track.Truthy() {
				v.track.Call("remove")
			}
			vanishing := s.vanish(v, it.Transition())
			if !vanishing {
				v.el.Call("remove")
			}
			s.animator.Forget(v.id)
			delete(s.transitions, v)
			s.endEffect(v)
			if s.drag == v {
				s.drag = nil
			}
			if v.sc != nil {
				s.dropEase(v)
				s.dropGlide(v)
			}
			if v.input != nil {
				s.dropGlide(v)
			}
			if !vanishing { // a fading element keeps its rules until it is gone (vanish)
				s.freeClasses(v)
			}
			if v.component != nil {
				s.nativeGone(v)
				v.component.Close()
			}
			if v.layout != nil {
				v.layout.Release()
			}
			if v.image != nil {
				v.image.release()
			}
			if v.gl != nil {
				v.gl.release()
			}
			if v.gpu != nil {
				if g := gpus.Load(); g != nil {
					g.release(v.gpu)
				}
				v.gpu = nil
			}
			if v.web != nil {
				v.web.close()
			}
			if v.video != nil {
				v.video.release()
			}
			s.setOutside(v, false)
			if v.layoutMotion != nil {
				delete(s.layoutMotions, v)
				v.layoutMotion = nil
			}
			v.listeners.release()
			v.stopKeyframes()
			if v.input != nil {
				v.input.listeners.release()
			}
		case driver.ItemMatch:
			s.dom.flush()
			s.match(v, s.view(it.Before), it.Transition())
		case driver.ItemFrame:
			v.frame = it.Frame
			s.slopsMoved = s.slopsMoved || len(s.slops) > 0
			s.placed = append(s.placed, v)
			switch {
			case v.track.Truthy():
				s.dom.flush()
				s.placeTrack(v)
			case s.dom.ok && it.Transition() == nil && v.layoutMotion == nil && !v.layoutAnim.Truthy():
				s.dom.frame(opFrame, v.id, it.Frame, v.placed, !v.placedOK)
				v.placed, v.placedOK = it.Frame, true
			default:
				s.dom.flush()
				if !s.moveFrame(v, it) {
					v.place(it.Frame)
				}
			}
			v.framed = true
			if v.size != it.Frame.Size {
				s.dom.flush()
				v.size = it.Frame.Size
				if v.image != nil {
					v.image.draw(v.size)
				}
				if v.kind == driver.KindCanvas {
					if ch := canvases.Load(); ch != nil {
						ch.paint(s, v)
					}
				}
				if v.kind == driver.KindShader {
					if sh := shaders.Load(); sh != nil {
						sh.shadeLater(s, v)
					}
				}
				if v.kind == driver.KindGPU && v.gpu != nil {
					if g := gpus.Load(); g != nil {
						g.resize(s, v)
					}
				}
				if v.kind == driver.KindScroll {
					v.placeContent() // centering and snap points follow the size
					s.placeEdges(v)
				}
				s.redrawGradients(v)
				if len(s.slicedCanvases) > 0 {
					s.checkSlicedCanvases()
				}
			}
		case driver.ItemViewStyle:
			prev := *v.viewStyle()
			v.style = it.ViewStyle
			s.covers.stale = s.covers.stale || prev.Hidden != it.ViewStyle.Hidden
			s.updateStyleTransition(v, prev)
			v.styled = true
			s.setViewStyle(v, it.ViewStyle)
			if v.animated.Set != 0 {
				s.animator.Touch(v.id)
			}
		case driver.ItemNative:
			if nh := natives.Load(); nh != nil {
				nh.configure(s, v, it.Native())
			}
		case driver.ItemNativeCommand:
			if nh := natives.Load(); nh != nil {
				nh.command(v, it.Value, it.Data())
			}
		case driver.ItemText:
			s.setText(v, it.Text)
		case driver.ItemInput:
			s.setInput(v, it.Input())
		case driver.ItemImage:
			if fn, ok := webImages.Get(); ok {
				fn(s, v, it.Image())
			}
		case driver.ItemWeb:
			if wh := webViews.Load(); wh != nil {
				wh.setWeb(s, v, it.Web())
			}
		case driver.ItemWebCommand:
			if ev, ok := driver.NoWebAnswer(it); ok {
				// A cross-origin iframe's pixels and text are not the page's to read.
				s.engine.Dispatch(ev)
				continue
			}
			if wh := webViews.Load(); wh != nil {
				wh.command(s, v, it.WebCommand, it.Value, it.Data())
			}
		case driver.ItemVideo:
			if v.video != nil {
				if vh := videos.Load(); vh != nil {
					vh.setVideo(s, v, it.Video())
				}
			}
		case driver.ItemVideoSeek:
			if vh := videos.Load(); vh != nil {
				vh.seek(v, it.Time)
			}
		case driver.ItemPictureInPictureCommand:
			if v.video != nil {
				v.video.pip.command(it.Count)
			}
		case driver.ItemModal:
			v.modal = it.Modal().Animation
		case driver.ItemCanvas:
			if v.kind == driver.KindCanvas {
				if ch := canvases.Load(); ch != nil {
					ch.setDrawing(s, v, it.Drawing)
				}
			}
		case driver.ItemShader:
			if sh := shaders.Load(); sh != nil {
				if v.gl != nil && it.Shader() != nil && it.Shader().Role == driver.ShaderFill {
					sh.setShader(s, v, it.Shader())
				} else {
					sh.setEffect(s, v, it.Shader())
				}
			}
		case driver.ItemShaderTransition:
			if sh := shaders.Load(); sh != nil {
				sh.startTransition(s, v)
			}
		case driver.ItemShaderInput:
			if v.fx != nil {
				v.fx.stale = true
				s.startTicking()
			}
		case driver.ItemGPU:
			if v.gpu != nil && it.GPU() != nil {
				if g := gpus.Load(); g != nil {
					g.configure(s, v, *it.GPU())
				}
			}
		case driver.ItemScrollTo:
			if v.kind == driver.KindScroll {
				// The browser clamps the offset and reports the scroll.
				// It lays the page out to know where it can scroll, so it
				// waits for the batch's other changes: one layout for all.
				v.sc.applied++
				s.interruptMomentum(v)
				scrolls = append(scrolls, scrollTo{v: v, to: it.Point, animated: it.Animated})
			} else if v.kind == driver.KindInput && v.input != nil {
				v.input.applied++
				scrolls = append(scrolls, scrollTo{v: v, to: it.Point, animated: it.Animated})
			}
		case driver.ItemScrollBy:
			if v.kind == driver.KindScroll {
				v.sc.applied++
				scrolls = append(scrolls, scrollTo{v: v, to: it.Point, relative: true})
			}
		case driver.ItemStickyCells:
			if v.kind == driver.KindScroll {
				s.setSticky(v, it.Sticky())
			}
		case driver.ItemZoomTo:
			if v.kind == driver.KindScroll {
				s.zoomCommand(v, it.Zoom(), it.Animated)
			}
		case driver.ItemInputValue:
			if v.input != nil {
				s.inputValue(v, it.Value, it.Count)
			}
		case driver.ItemSelection:
			if v.input != nil && v.input.fs.Select(it.Selection, it.Count) {
				s.selectInput(v, it.Selection)
			}
		case driver.ItemInsertText:
			if v.input != nil {
				s.insertInput(v, it.Value)
			}
		case driver.ItemEditCommand:
			if v.input != nil {
				s.editCommand(v, driver.EditAction(it.Count))
			}
		case driver.ItemCommitComposition:
			if v.input != nil {
				s.commitComposition(v)
			}
		case driver.ItemEvents:
			s.setEvents(v, it.Events)
		case driver.ItemAccessibilityLabel:
			if v.viewProps().Label != it.Value {
				cp := *v.viewProps()
				cp.Label = it.Value
				v.props = &cp
			}
			el := v.el
			if v.kind == driver.KindInput {
				el = v.inner
			}
			setAttr(el, "aria-label", it.Value)
		case driver.ItemAccessibilityFocus:
			v.focusAccessibilityNode(it.Value)
		case driver.ItemViewProps:
			if v.viewProps().Disabled != it.ViewProps.Disabled {
				s.retab = true
			}
			v.disabled = it.ViewProps.Disabled
			passive := v.viewProps().TouchPassive
			v.props = it.ViewProps
			if passive != it.ViewProps.TouchPassive {
				s.setFeel(v)
			}
			s.setDocumentProps(v, it.ViewProps)
			wasGrouped := v.grouped
			setViewProps(v, it.ViewProps)
			if v.grouped != wasGrouped {
				s.groupChildren(v)
			}
			s.setPointer(v, it.ViewProps)
			if v.input != nil {
				v.input.props = it.ViewProps
				s.setFieldDocument(v, it.ViewProps.Document)
			}
			s.setSelection(v, it.ViewProps)
			if v.panActivation != it.ViewProps.PanActivation {
				v.panActivation = it.ViewProps.PanActivation
				s.setFeel(v)
			}
		case driver.ItemScrollConfig:
			if v.kind == driver.KindScroll {
				s.configureScroll(v, it.Scroll())
				s.slopsMoved = s.slopsMoved || len(s.slops) > 0
			}
		case driver.ItemScrollContent:
			v.scroll = it.Size
			v.placeContent()
			s.slopsMoved = s.slopsMoved || len(s.slops) > 0
			for _, c := range v.sc.tracks {
				s.placeTrack(c)
			}
		case driver.ItemFocus:
			detached.Flush(compact)
			s.flushOrder()
			s.dom.flush()
			s.coverViews()
			s.tabbing = 0
			if v.kind == driver.KindInput {
				s.focus(v.inner)
			} else if v.viewProps().FocusStop(v.events) {
				if v.kind == driver.KindNative && s.nativeFocus == v && s.nativeContains(v, s.doc.Get("activeElement")) {
					break
				}
				s.focus(v.el)
			}
		case driver.ItemBlur:
			detached.Flush(compact)
			s.flushOrder()
			s.coverViews()
			el := v.el
			if v.kind == driver.KindInput {
				el = v.inner
			} else if v.kind == driver.KindNative {
				if active := s.doc.Get("activeElement"); s.nativeContains(v, active) {
					el = active
				}
			}
			if s.refocus.el.Equal(el) || (v.kind == driver.KindNative && s.nativeContains(v, s.refocus.el)) {
				s.refocus.el = js.Undefined()
			}
			el.Call("blur")
			if v.kind == driver.KindNative && s.nativeFocus == v {
				s.nativeFocusLeft()
			}
		}
	}
	detached.Flush(compact)
	s.flushOrder()
	s.dom.flush()
	s.placeSlops()
	if s.selectedArea != nil {
		s.selectionChanged()
	}
	for _, sc := range scrolls {
		if sc.v.kind == driver.KindInput {
			s.scrollInputTo(sc.v, sc.to, sc.animated)
		} else if sc.relative {
			sc.v.scrollBy(sc.to)
		} else {
			s.scrollTo(sc.v, sc.to, sc.animated)
		}
	}
	for _, v := range s.placed {
		s.reaches(v)
	}
	clear(s.placed)
	s.placed = s.placed[:0]
	s.animator.InvalidateVisibility()
	if wasSuppressed && s.animatorWantsFrames() {
		if !preStepped {
			s.animator.Step(s.clock())
		}
		s.animator.MarkBoundDirty()
	}
	s.applyAnimated()
	if sh := shaders.Load(); sh != nil {
		sh.changedShaders(s)
	}
	if s.glass != nil {
		if s.glass.dirty {
			s.syncGlass()
		} else if s.glass.active {
			s.requestGlassPaint()
		}
	}
	if g := gpus.Load(); g != nil {
		g.initPending(s)
	}
	if s.animatorWantsFrames() || len(s.shading) > 0 || len(s.transitions) > 0 {
		s.startTicking()
	}
	s.syncDeadline()
}

// RequestFrame implements engine.Platform: the app waits for the next
// display frame. The page runs everything on one thread, so no hop is
// needed here.
func (s *surface) RequestFrame() {
	s.frameWanted = true
	s.startTicking()
}

// SubmitGPU executes an off-commit GPUFrame directly on the target KindGPU view without triggering a UI view-tree commit. The view completes the frame (gpu.FrameFence) once the GPU has finished it; a frame no view takes completes at once.
func (s *surface) SubmitGPU(frame driver.GPUFrame) {
	v := s.view(frame.ViewID)
	if v == nil || v.gpu == nil {
		if frame.OnComplete != nil {
			frame.OnComplete()
		}
		return
	}
	v.gpu.submit(frame)
}

// baseCSS places the elements the surface makes (nsgo-el) where their
// frames say, starts views (nsgo-view) without a border or the browser's
// focus ring, so their styles only write what they draw, draws the borders
// of views whose content reaches them over it (nsgo-over), breaks texts'
// lines (nsgo-text) as the measuring element does (textBase), and takes
// the browser's own look off text fields (nsgo-field).
const baseCSS = `.nsgo-el { position: absolute; box-sizing: border-box; margin: 0; left: 0; top: 0; }
.nsgo-el:is(h1,h2,h3,h4,h5,h6,a) { font: inherit; color: inherit; text-decoration: none; cursor: inherit; }
.nsgo-view { border: 0 solid transparent; outline: none; }
.nsgo-over::after { content: ""; position: absolute; inset: var(--nsgo-border-inset); box-sizing: border-box; pointer-events: none; border-width: var(--nsgo-border-width); border-style: var(--nsgo-border-style); border-color: var(--nsgo-border-color); border-radius: inherit; corner-shape: inherit; transition: inherit; }
.nsgo-text { white-space: pre-wrap; overflow-wrap: break-word; }
.nsgo-field { padding: 0; border: 0; outline: none; background: transparent; resize: none; }`

func (s *surface) element(tag string) js.Value {
	el := s.doc.Call("createElement", tag)
	el.Set("className", "nsgo-el")
	return el
}

func (s *surface) create(id driver.NodeID, kind driver.ViewKind) *view {
	for len(s.views) <= int(id) {
		s.views = append(s.views, nil)
	}
	// A new view has the default style and no props or events: the core
	// sends them only when they differ, and the element shows them as it is.
	v := &view{id: id, kind: kind, el: s.element("div"), style: &driver.DefaultViewStyle, born: s.batch,
		accessPrefix: fmt.Sprintf("nsgo-a11y-%p-", s)}
	v.el.Get("classList").Call("add", "nsgo-view")
	v.el.Set("nsgoID", int(id))
	v.content = v.el
	switch kind {
	case driver.KindText:
		v.inner = s.element("div")
		v.inner.Get("classList").Call("add", "nsgo-text")
		v.textCSS = newCSSBox(v.inner)
		v.el.Call("appendChild", v.inner)
	case driver.KindInput:
		s.createInput(v)
	case driver.KindImage:
		s.createImage(v)
	case driver.KindWeb:
		if wh := webViews.Load(); wh != nil {
			wh.create(s, v)
		}
	case driver.KindVideo:
		if vh := videos.Load(); vh != nil {
			vh.create(s, v)
		}
	case driver.KindCanvas:
		v.inner = s.element("canvas")
		setStyle(v.inner, map[string]string{"width": "100%", "height": "100%"})
		v.el.Call("appendChild", v.inner)
	case driver.KindShader:
		if sh := shaders.Load(); sh != nil {
			sh.create(s, v)
		}
	case driver.KindGPU:
		if g := gpus.Load(); g != nil {
			g.create(s, v)
		}
	case driver.KindScroll:
		v.css().set1("overflow", "auto")
		v.content = s.element("div")
		v.el.Call("appendChild", v.content)
		s.newScroll(v)
	}
	s.views[id] = v
	el := v.el
	if kind == driver.KindInput {
		el = v.inner
	}
	setAttr(el, "id", v.accessPrefix+strconv.FormatUint(uint64(v.id), 10))
	s.dom.register(v)
	return v
}

func (s *surface) setViewStyle(v *view, vs *driver.ViewStyle) {
	border := driver.All(vs.BorderWidth)
	if vs.Borders != (driver.Edges{}) {
		border = vs.Borders
	}
	if im := v.image; im != nil && im.tint != vs.TintColor {
		im.tint = vs.TintColor
		im.draw(v.size)
	}
	if border != v.border {
		v.border = border
		switch v.kind {
		case driver.KindScroll:
			v.placeContent()
		case driver.KindCanvas:
			if ch := canvases.Load(); ch != nil {
				ch.paint(s, v)
			}
		case driver.KindShader:
			if sh := shaders.Load(); sh != nil {
				sh.shadeLater(s, v)
			}
		case driver.KindGPU:
			if g := gpus.Load(); g != nil {
				g.resize(s, v)
			}
		}
		if v.kind != driver.KindScroll {
			kids := v.content.Get("children")
			for i := range kids.Length() {
				el := kids.Index(i)
				if kid := s.viewOf(el); kid != nil {
					kid.unborder(border)
					s.placed = append(s.placed, kid)
				} else if el.Equal(v.inner) && (v.kind == driver.KindText || v.kind == driver.KindInput) {
					unborder(el, border)
				}
			}
		}
	}
	s.syncGlassView(v)
	s.setLook(v)
	s.setFeel(v)
	v.clipSlop()
	s.slopsMoved = s.slopsMoved || v.slop != nil
	s.setKeyframes(v, vs.Animation)
	s.followTransform(v, false)
	if len(s.slicedCanvases) > 0 {
		s.checkSlicedCanvases()
	}
}

// setLook gives v the class of its view style, at its size.
func (s *surface) setLook(v *view) {
	c := s.css[:0]
	vs := v.viewStyle()
	if vs.Transition.Duration > 0 && s.motionReduced() {
		still := *vs
		still.Transition = driver.Transition{}
		vs = &still
	}
	over := v.border != (driver.Edges{}) && (v.kind == driver.KindImage || v.over)
	viewCSS(&c, vs, v.size, v.kind, v.glassActive, s.shownDark(), over)
	if over != v.borderOver {
		v.borderOver = over
		v.el.Get("classList").Call("toggle", "nsgo-over", over)
	}
	s.setClass(v.el, &v.look, c)
	s.css = c
	op := vs.Opacity
	if v.animated.Has(driver.PropOpacity) {
		op = v.animated.Opacity
	}
	s.setZeroOpacityPointer(v, op <= 0)
}

// viewCSS appends the CSS of view style vs at size. A scroll view's
// overflow is its configuration's. over draws the border over the content
// (nsgo-over): CSS draws an element's own under it.
func viewCSS(c *cssText, vs *driver.ViewStyle, size driver.Size, kind driver.ViewKind, glassActive, dark, over bool) {
	if vs.Hidden {
		c.add("display", "none")
	}
	clipText := vs.Effects != nil && vs.Effects.BackgroundClipText
	// BackgroundClipText applies to Text views only: non-Text views have no
	// text of their own, so omit their background and gradients rather than
	// clipping onto descendant text, matching native backends.
	hideBg := clipText && kind != driver.KindText
	switch {
	case vs.Glass != driver.GlassNone && glassActive:
		// The glass shader draws vs.Background as its tint.
	case vs.Glass != driver.GlassNone:
		c.add("background-color", webstyle.GlassFallbackTint(vs, dark))
	case !hideBg:
		c.add("background-color", webstyle.Fill(vs.Background))
	}
	c.add("opacity", webstyle.Opacity(vs.Opacity))
	c.add("transform", webstyle.Transform(vs.Transform))
	c.add("transition", webstyle.Transition(webstyle.ViewTransition(vs)))
	if clipText && kind == driver.KindText {
		// The background color and gradients fill only the glyphs, so a
		// transparent text color shows the gradient.
		c.add("background-clip", "text")
		c.add("-webkit-background-clip", "text")
	}
	decorCSS(c, vs, size, kind, glassActive, dark)
	border, colors := driver.All(vs.BorderWidth), driver.AllColors(vs.BorderColor)
	if vs.Borders != (driver.Edges{}) {
		border, colors = vs.Borders, vs.BorderColors
	}
	style, width, color := webstyle.LineStyle(vs.BorderStyle), "", webstyle.Fill(colors.Top)
	if border != (driver.Edges{}) {
		width = webstyle.Px(border.Top)
		if border != driver.All(border.Top) {
			width += " " + webstyle.Px(border.Right) + " " + webstyle.Px(border.Bottom) + " " + webstyle.Px(border.Left)
		}
	}
	if colors != driver.AllColors(colors.Top) {
		color = webstyle.Color(colors.Top) + " " + webstyle.Color(colors.Right) + " " + webstyle.Color(colors.Bottom) + " " + webstyle.Color(colors.Left)
	}
	if over {
		inset := "0px"
		if kind != driver.KindImage {
			// A view's children are placed inside its border, which keeps its
			// width; a picture fills the whole box.
			inset = webstyle.Px(-border.Top) + " " + webstyle.Px(-border.Right) + " " + webstyle.Px(-border.Bottom) + " " + webstyle.Px(-border.Left)
			c.add("border-width", width)
		}
		c.add("--nsgo-border-inset", inset)
		c.add("--nsgo-border-width", width)
		c.add("--nsgo-border-style", style)
		c.add("--nsgo-border-color", cmp.Or(color, "transparent"))
	} else {
		if style != "solid" {
			c.add("border-style", style)
		}
		c.add("border-width", width)
		c.add("border-color", color)
	}
	if kind != driver.KindScroll && vs.Clip {
		c.add("overflow", clipOverflow())
	}
}

// reaches draws the borders of the views around v over their content where
// v's frame reaches them, as v leaves its parent's padding box and its
// parent, which does not clip it, leaves its own.
func (s *surface) reaches(v *view) {
	f := v.frame
	for p := v.parent; p != nil && p.kind == driver.KindView && p.content.Equal(p.el); p = p.parent {
		vs := p.viewStyle()
		if vs.Clip {
			return
		}
		b, size := vs.BorderWidths(), p.frame.Size
		if b != (driver.Edges{}) && !p.over && (f.Origin.X < b.Left || f.Origin.Y < b.Top ||
			f.Origin.X+f.Size.Width > size.Width-b.Right || f.Origin.Y+f.Size.Height > size.Height-b.Bottom) {
			p.over = true
			s.setLook(p)
		}
		if f.Origin.X >= 0 && f.Origin.Y >= 0 && f.Origin.X+f.Size.Width <= size.Width && f.Origin.Y+f.Size.Height <= size.Height {
			return
		}
		f.Origin.X += p.frame.Origin.X
		f.Origin.Y += p.frame.Origin.Y
	}
}

// setFeel gives v the class of what its events and props make of the
// pointer.
func (s *surface) setFeel(v *view) {
	c := v.feelCSSWith(s.css[:0], s)
	s.setClass(v.el, &v.feel, c)
	s.css = c
	if follow, ok := webCursorFollows.Get(); ok {
		follow(s, v)
	}
}

// feelCSS appends to c what v's events and props make of the pointer: its cursor only from Style.Cursor or Style.CursorImage, so pressable views keep the arrow as on the desktops; the browser's touch scrolling and zooming kept out of its gestures and raw touches; pressable views, views with gestures and views that follow raw touches keep the page's own text selection and callout out, pressable views its tap highlight too, and a selection area selects text, also when it hears touches, which tooltips and observers such as ContextMenu's ask for without claiming them.
func (v *view) feelCSS(c cssText) cssText {
	return v.feelCSSWith(c, nil)
}

func (v *view) feelCSSWith(c cssText, s *surface) cssText {
	vs := v.viewStyle()
	if vs.CursorImage != nil {
		var urls [3]string
		for i, src := range driver.CursorImages(vs.CursorImage) {
			urls[i] = s.cursorURL(*src)
		}
		for _, decl := range webstyle.CustomCursorDeclarations(vs.Cursor, vs.CursorImage, urls) {
			c.add("cursor", decl)
		}
	} else if vs.Cursor != driver.CursorAuto {
		c.add("cursor", vs.Cursor.Name())
	}
	if v.kind != driver.KindInput {
		c.add("touch-action", v.touchAction())
		switch {
		case v.touchResponder || v.pressable() || v.hasGestures() || !v.area && v.events.Has(driver.EventTouch):
			c.add("user-select", "none")
			c.add("-webkit-user-select", "none")
			c.add("-webkit-touch-callout", "none")
		case v.area:
			c.add("user-select", "text")
			c.add("-webkit-user-select", "text")
		}
		if v.pressable() {
			c.add("-webkit-tap-highlight-color", "transparent")
		}
	}
	return c
}

// unborder places el, framed from its parent view's origin, where the
// frame says: CSS places it inside the parent's border b.
func unborder(el js.Value, b driver.Edges) {
	setStyle(el, map[string]string{"margin-left": webstyle.Px(-b.Left), "margin-top": webstyle.Px(-b.Top)})
}

// unborder places v's element inside its parent's border b, unless it is
// there: a new element is at no border.
func (v *view) unborder(b driver.Edges) {
	if b.Left != v.unbordered.Left || b.Top != v.unbordered.Top {
		v.unbordered = b
		unborder(v.el, b)
	}
}

// present animates a modal in as it is first inserted and reports EventModalShown once its entrance finishes (or at once without one); reduced motion fades what would slide.
func (s *surface) present(v *view) {
	id := v.id
	shown := func() {
		if s.view(id) == v {
			s.engine.Dispatch(driver.Event{Kind: driver.EventModalShown, ID: id})
		}
	}
	anim := v.modal
	if s.navigating(s.root) {
		shown()
		return // the dialog's shader draws its coming
	}
	if anim == driver.ModalSlide && s.motionReduced() {
		anim = driver.ModalFade
	}
	var wa js.Value
	switch anim {
	case driver.ModalSlide:
		wa = animate(v.el, map[string]any{"transform": "translateY(100%)"}, int(driver.ModalSlide.Duration().Milliseconds()), "cubic-bezier(0.2, 0.8, 0.2, 1)")
	case driver.ModalFade:
		wa = animate(v.el, map[string]any{"opacity": 0}, int(driver.ModalFade.Duration().Milliseconds()), "ease-out")
	default:
		shown()
		return
	}
	if !wa.Truthy() {
		shown()
		return
	}
	var finishFn, cancelFn js.Func
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		v.presentAnim = js.Undefined()
		v.cancelAnim = nil
		finishFn.Release()
		cancelFn.Release()
	}
	finishFn = js.FuncOf(func(js.Value, []js.Value) any {
		release()
		shown()
		return nil
	})
	cancelFn = js.FuncOf(func(js.Value, []js.Value) any {
		release()
		return nil
	})
	wa.Set("onfinish", finishFn)
	wa.Set("oncancel", cancelFn)
	v.presentAnim = wa
	v.cancelAnim = func() {
		a := v.presentAnim
		if a.Truthy() {
			// The browser dispatches cancel, and a finish it has already queued, after this returns: detach the handlers so neither calls a released func.
			a.Set("onfinish", js.Null())
			a.Set("oncancel", js.Null())
			a.Call("cancel")
		}
		release()
	}
}

// animate runs el from the keyframe from to its own style and returns its Animation. The animation leaves nothing behind, so the style items set stays in charge.
func animate(el js.Value, from map[string]any, ms int, easing string) js.Value {
	from["offset"] = 0
	return el.Call("animate", []any{from}, map[string]any{"duration": ms, "easing": easing})
}

func (s *surface) setText(v *view, t *driver.TextContent) {
	if v.kind != driver.KindText {
		return
	}
	l, _ := t.Layout.(*textLayout)
	if v.layout != nil && v.layout != l {
		v.layout.Release()
	}
	v.layout = l
	if l == nil {
		s.dom.flush()
		v.inner.Set("textContent", "")
		s.classes.releaseSpans(&v.spans)
		v.plain, v.filled = true, ""
		return
	}
	if v.lang != l.language {
		// Set apart from the batch, and only as it changes, which is rarely.
		v.lang = l.language
		setAttr(v.inner, "lang", l.language)
	}
	// A text of the style it had sends its content and box alone, queued
	// for the page to apply with the batch's other texts and frames.
	if l.para != v.para || l.para == nil {
		s.dom.flush()
		v.para = l.para
		s.setClass(v.inner, &v.textClass, s.paragraphCSS(l.para, &l.richText))
	}
	c := t.Content
	if s.dom.ok {
		s.dom.frame(opInnerFrame, v.id, c, v.textBox, !v.textBoxOK)
		if !v.textBoxOK || v.oneLine != l.oneLine {
			s.dom.whiteSpace(v.id, l.oneLine)
		}
	} else {
		v.textCSS.set1("left", webstyle.Px(c.Origin.X))
		v.textCSS.set1("top", webstyle.Px(c.Origin.Y))
		v.textCSS.set1("width", webstyle.Px(c.Size.Width))
		v.textCSS.set1("height", webstyle.Px(c.Size.Height))
		v.textCSS.set1("white-space", whiteSpace(l.oneLine))
	}
	v.textBox, v.textBoxOK, v.oneLine = c, true, l.oneLine
	plain := l.plain()
	switch {
	case plain && v.plain && v.filled == l.text:
	case plain && s.dom.ok:
		s.dom.setText(v.id, l.text)
		s.classes.releaseSpans(&v.spans)
	default:
		s.dom.flush()
		l.fill(s, v.inner, true, &v.spans)
	}
	v.plain, v.filled = plain, l.text
}

// Events and accessibility.

var roles = map[driver.Role]string{
	driver.RoleButton:       "button",
	driver.RoleLink:         "link",
	driver.RoleHeader:       "heading",
	driver.RoleImage:        "img",
	driver.RoleCheckbox:     "checkbox",
	driver.RoleSwitch:       "switch",
	driver.RoleRadio:        "radio",
	driver.RoleTab:          "tab",
	driver.RoleRadioGroup:   "radiogroup",
	driver.RoleTabList:      "tablist",
	driver.RoleMenu:         "menu",
	driver.RoleMenuItem:     "menuitem",
	driver.RoleDialog:       "dialog",
	driver.RoleAlertDialog:  "alertdialog",
	driver.RoleAlert:        "alert",
	driver.RoleAdjustable:   "slider",
	driver.RoleSpinButton:   "spinbutton",
	driver.RoleCombobox:     "combobox",
	driver.RoleProgressBar:  "progressbar",
	driver.RoleTable:        "table",
	driver.RoleGrid:         "grid",
	driver.RoleRowGroup:     "rowgroup",
	driver.RoleRow:          "row",
	driver.RoleTreeGrid:     "treegrid",
	driver.RoleColumnHeader: "columnheader",
	driver.RoleRowHeader:    "rowheader",
	driver.RoleCell:         "cell",
	driver.RoleTabPanel:     "tabpanel",
	driver.RoleList:         "list",
	driver.RoleListItem:     "listitem",

	driver.RoleListbox:          "listbox",
	driver.RoleOption:           "option",
	driver.RoleGroup:            "group",
	driver.RoleRegion:           "region",
	driver.RoleNavigation:       "navigation",
	driver.RoleTree:             "tree",
	driver.RoleTreeItem:         "treeitem",
	driver.RoleToolbar:          "toolbar",
	driver.RoleMenuItemCheckbox: "menuitemcheckbox",
	driver.RoleMenuItemRadio:    "menuitemradio",
	driver.RoleStatus:           "status",
	driver.RoleTimer:            "timer",
	driver.RoleSearchField:      "searchbox",
}

// colorSchemes are CSS's color-scheme of each appearance, inherited for
// the system's.
var colorSchemes = [...]string{driver.AppearanceLight: "light", driver.AppearanceDark: "dark"}

var liveRegions = [...]string{driver.LiveRegionPolite: "polite", driver.LiveRegionAssertive: "assertive"}

var orientations = [...]string{driver.AccessibilityHorizontal: "horizontal", driver.AccessibilityVertical: "vertical"}

// actionKeys are the keys that perform a focused view's standard actions,
// as ARIA's sliders and dialogs take them, without Control, Alt or Meta, whose shortcuts are the browser's and the app's.
var actionKeys = map[string]string{
	"ArrowUp": driver.ActionIncrement, "ArrowRight": driver.ActionIncrement,
	"ArrowDown": driver.ActionDecrement, "ArrowLeft": driver.ActionDecrement,
	"Escape": driver.ActionEscape, "Enter": driver.ActionActivate, " ": driver.ActionActivate,
}

// setViewProps maps props to ARIA. A text field's go on its <input>,
// whose role is its own.
func setViewProps(v *view, p *driver.ViewProps) {
	el := v.el
	if v.kind == driver.KindInput {
		el = v.inner
	}
	if !el.Call("hasAttribute", "id").Bool() {
		setAttr(el, "id", v.accessPrefix+strconv.FormatUint(uint64(v.id), 10))
	}
	var labelled []string
	if p.LabelledBy != nil {
		for _, id := range *p.LabelledBy {
			labelled = append(labelled, v.accessPrefix+strconv.FormatUint(uint64(id), 10))
		}
	}
	setAttr(el, "aria-labelledby", strings.Join(labelled, " "))
	active := ""
	if p.ActiveDescendant != 0 {
		active = v.accessPrefix + strconv.FormatUint(uint64(p.ActiveDescendant), 10)
	}
	setAttr(el, "aria-activedescendant", active)
	var controls []string
	if p.Controls != nil {
		for _, id := range *p.Controls {
			controls = append(controls, v.accessPrefix+strconv.FormatUint(uint64(id), 10))
		}
	}
	setAttr(el, "aria-controls", strings.Join(controls, " "))
	flag := func(on bool) string {
		if on {
			return "true"
		}
		return ""
	}
	checked := flag(p.Checked)
	switch p.Role {
	case driver.RoleCheckbox, driver.RoleSwitch, driver.RoleRadio, driver.RoleMenuItemCheckbox, driver.RoleMenuItemRadio:
		checked = strconv.FormatBool(p.Checked)
		if p.Indeterminate {
			checked = "mixed"
		}
	}
	role := roles[p.Role]
	grouped := p.Accessible == driver.AccessibleYes && v.kind != driver.KindText && v.kind != driver.KindInput
	if role == "" && grouped {
		role = "group"
	}
	if p.Accessible == driver.AccessibleNo && p.Role == driver.RoleNone {
		role = "presentation"
	}
	setAttr(el, "role", role)
	setAttr(el, "aria-label", p.Label)
	setAttr(el, "aria-description", p.HelpText())
	setAttr(el, "aria-keyshortcuts", driver.SpellKeyShortcuts(p.KeyShortcuts, nil))
	setAttr(el, "aria-disabled", flag(p.Disabled))
	// A selected view says so; an item of a selectable collection, a tab or an option also says when it is not.
	selected := flag(p.Selected)
	if p.SelectionItem || p.Role == driver.RoleTab || p.Role == driver.RoleOption {
		selected = strconv.FormatBool(p.Selected)
	}
	setAttr(el, "aria-selected", selected)
	multi := ""
	if p.MultiSelectable {
		multi = "true"
	}
	setAttr(el, "aria-multiselectable", multi)
	setAttr(el, "aria-checked", checked)
	setAttr(el, "aria-pressed", flag(p.Pressed))
	setAttr(el, "aria-busy", flag(p.Busy))
	setAttr(el, "aria-invalid", flag(p.Invalid))
	setAttr(el, "aria-current", p.Current.String())
	expanded := ""
	if p.Expandable {
		expanded = strconv.FormatBool(p.Expanded)
	}
	setAttr(el, "aria-expanded", expanded)
	level := ""
	if p.Level > 0 {
		level = strconv.Itoa(p.Level)
	}
	setAttr(el, "aria-level", level)
	count := func(n int) string {
		if n > 0 {
			return strconv.Itoa(n)
		}
		return ""
	}
	setAttr(el, "aria-rowindex", count(p.Position.RowIndex))
	setAttr(el, "aria-rowcount", count(p.Position.RowCount))
	setAttr(el, "aria-posinset", count(p.Position.PosInSet))
	setAttr(el, "aria-setsize", count(p.Position.SetSize))
	var lo, hi, now string
	if val := p.Value; val.IsRange() {
		f := func(x float32) string { return strconv.FormatFloat(float64(x), 'g', -1, 32) }
		lo, hi, now = f(val.Min), f(val.Max), f(val.Now)
		if val.NoNow {
			now = ""
		}
	}
	setAttr(el, "aria-valuemin", lo)
	setAttr(el, "aria-valuemax", hi)
	setAttr(el, "aria-valuenow", now)
	setAttr(el, "aria-valuetext", p.Value.Text)
	setAttr(el, "aria-live", liveRegions[p.LiveRegion])
	setAttr(el, "aria-orientation", orientations[p.Orientation])
	atomic := ""
	if p.Role == driver.RoleStatus {
		atomic = "true"
	}
	setAttr(el, "aria-atomic", atomic)
	if v.kind == driver.KindInput {
		setAttr(el, "aria-hidden", flag(p.ElementsHidden))
	} else {
		v.hideFromReaders()
	}
	if v.kind == driver.KindText {
		// Hide the drawn text alone; its attachment children stay reachable.
		setAttr(v.inner, "aria-hidden", map[bool]string{true: "true"}[p.Accessible == driver.AccessibleNo])
	}
	setAttr(el, "data-testid", p.TestID)
	v.el.Get("style").Set("colorScheme", colorSchemes[p.Appearance])
	v.grouped = grouped
	v.setTabIndex()
}

// hideFromReaders hides v's element from screen readers while its parent groups its children, which are read through the group's label alone, or v hides itself.
func (v *view) hideFromReaders() {
	hidden := v.parent != nil && v.parent.grouped || v.kind != driver.KindInput && v.viewProps().ElementsHidden
	setAttr(v.el, "aria-hidden", map[bool]string{true: "true"}[hidden])
}

// groupChildren follows a change of whether v groups its children. An element of v's own that says nothing about itself, such as a page's frame, follows the group too.
func (s *surface) groupChildren(v *view) {
	for c := v.content.Get("firstElementChild"); c.Truthy(); c = c.Get("nextElementSibling") {
		kid := s.viewOf(c)
		if in := c.Get("firstElementChild"); kid == nil && in.Truthy() {
			if stuck := s.viewOf(in); stuck != nil && stuck.outer().Equal(c) {
				kid = stuck // in its sticky track
			}
		}
		if kid != nil {
			kid.hideFromReaders()
		} else if v.grouped && !c.Call("hasAttribute", "aria-hidden").Bool() {
			setAttr(c, "aria-hidden", "true")
			c.Set("nsgoGrouped", true)
		} else if !v.grouped && c.Get("nsgoGrouped").Truthy() {
			setAttr(c, "aria-hidden", "")
			c.Set("nsgoGrouped", false)
		}
	}
}

// pointerCSS gives pointer events and hit slop their CSS: none takes the
// subtree out, box-none the view alone, its own text with it, box-only its children.
const pointerCSS = `.nsgo-pe-none, .nsgo-pe-none * { pointer-events: none !important; }
.nsgo-op-zero, .nsgo-op-zero * { pointer-events: none !important; }
.nsgo-pe-box-none { pointer-events: none; }
:where(.nsgo-pe-box-none > *) { pointer-events: auto; }
.nsgo-pe-box-none > .nsgo-text { pointer-events: none; }
.nsgo-pe-box-only * { pointer-events: none !important; }`

// setZeroOpacityPointer disables pointer hit-testing for views at Opacity <= 0
// so the web matches native backends' transparent pass-through rule.
func (s *surface) setZeroOpacityPointer(v *view, zero bool) {
	if v.kind == driver.KindModal {
		zero = false
	}
	if v.opZero == zero {
		return
	}
	v.opZero = zero
	if zero && !s.pointerCSS {
		s.pointerCSS = true
		pageStyle(s.doc, "nsgo-pointer", pointerCSS)
	}
	v.el.Get("classList").Call("toggle", "nsgo-op-zero", zero)
}

var pointerClasses = map[driver.PointerEvents]string{
	driver.PointerEventsNone: "nsgo-pe-none", driver.PointerEventsBoxNone: "nsgo-pe-box-none",
	driver.PointerEventsBoxOnly: "nsgo-pe-box-only",
}

// setPointer applies v's pointer events and hit slop. The browser finds
// children outside their parent itself, so no area is needed.
func (s *surface) setPointer(v *view, p *driver.ViewProps) {
	s.setSlop(v, p.HitSlop)
	if !s.pointerCSS {
		if p.PointerEvents == driver.PointerEventsAuto {
			return
		}
		s.pointerCSS = true
		pageStyle(s.doc, "nsgo-pointer", pointerCSS)
	}
	classes := v.el.Get("classList")
	for pe, name := range pointerClasses {
		classes.Call("toggle", name, pe == p.PointerEvents)
	}
}

// inDisabledView reports whether a view around v is disabled.
func (v *view) inDisabledView() bool {
	for p := v.parent; p != nil; p = p.parent {
		if p.disabled {
			return true
		}
	}
	return false
}

// syncTabIndexes takes the controls in the views a batch disabled out of the Tab order, and puts those in the ones it enabled back.
func (s *surface) syncTabIndexes() {
	if !s.retab {
		return
	}
	s.retab = false
	for _, v := range s.views {
		if v == nil || v.tabOff == v.inDisabledView() {
			continue
		}
		v.setTabIndex()
	}
}

// setTabIndex makes pressable views and views with keyboard actions
// Tab stops, and a view the screen reader was moved to focusable.
func (v *view) setTabIndex() {
	if v.kind == driver.KindInput {
		off := v.inDisabledView()
		if off == v.tabOff {
			return
		}
		v.tabOff = off
		setAttr(v.inner, "tabindex", map[bool]string{true: "-1"}[off])
		if off && v.inner.Equal(v.el.Get("ownerDocument").Get("activeElement")) {
			v.inner.Call("blur")
		}
		return
	}
	v.tabOff = v.inDisabledView()
	tabIndex := ""
	switch {
	case v.tabOff:
	case v.viewProps().ElementsHidden || v.viewProps().Disabled:
	case (v.pressable() || v.viewProps().Focusable) && !v.viewProps().NoFocus || v.events.Has(driver.EventAccessibilityAction) && v.hasKeyAction():
		tabIndex = "0"
	case v.a11yFocus:
		tabIndex = "-1"
	}
	setAttr(v.el, "tabindex", tabIndex)
	// A focused view that stops being a stop lets the focus go.
	if tabIndex == "" {
		active := v.el.Get("ownerDocument").Get("activeElement")
		if v.el.Equal(active) {
			v.el.Call("blur")
		} else if v.kind == driver.KindNative && v.component != nil && active.Truthy() && v.el.Call("contains", active).Bool() {
			active.Call("blur")
		}
	}
}

func (v *view) hasKeyAction() bool {
	for _, a := range v.viewProps().ActionList() {
		for _, name := range actionKeys {
			if a.Name == name {
				return true
			}
		}
	}
	return false
}

// focusAccessibility moves the focus, which screen readers follow, to v.
func (v *view) focusAccessibility() {
	el := v.el
	if v.kind == driver.KindInput {
		el = v.inner
	} else if !el.Call("hasAttribute", "tabindex").Bool() {
		v.a11yFocus = true
		v.setTabIndex()
	}
	el.Call("focus")
}

// focusAccessibilityNode moves focus to the named CanvasNode, or to v when
// nodeID is empty.
func (v *view) focusAccessibilityNode(nodeID string) {
	if nodeID == "" {
		v.focusAccessibility()
		return
	}
	for _, el := range v.canvasNodeEls {
		if el.Call("getAttribute", "data-canvas-node-id").String() == nodeID {
			if !el.Call("hasAttribute", "tabindex").Bool() {
				setAttr(el, "tabindex", "-1")
			}
			el.Call("focus")
			return
		}
	}
}

// pressable reports whether v captures presses on its descendants.
func (v *view) pressable() bool {
	m := v.events
	return m.Has(driver.EventPress) || m.Has(driver.EventLongPress) ||
		m.Has(driver.EventPressDown) || m.Has(driver.EventPressUp)
}

func (s *surface) setEvents(v *view, m driver.EventMask) {
	dragged := v.draggable()
	v.events = m
	if v.draggable() != dragged {
		v.el.Set("draggable", !dragged)
	}
	if v.input != nil {
		v.input.fs.Events = m
	}
	s.setOutside(v, m.Has(driver.EventPressOutside))
	s.setFeel(v)
	if v.kind == driver.KindInput {
		return
	}
	// Pressable views take keyboard focus.
	v.setTabIndex()
	if !v.hover && (m.Has(driver.EventMouseEnter) || m.Has(driver.EventMouseLeave)) {
		v.hover = true
		// Touches never hover; a pen over a tablet does, as the mouse.
		for name, kind := range map[string]driver.EventKind{"pointerenter": driver.EventMouseEnter, "pointerleave": driver.EventMouseLeave} {
			v.listeners.on(v.el, name, func(e js.Value) {
				if hovers(e) && hoversMouse(e) {
					s.send(v, s.mouseEvent(v, kind, e))
				}
			})
		}
	}
	// Moves bubble, so each view under the pointer hears them, innermost
	// first.
	if !v.moves && m.Has(driver.EventMouseMove) {
		v.moves = true
		v.listeners.on(v.el, "pointermove", func(e js.Value) {
			if hovers(e) && hoversMouse(e) && v.events.Has(driver.EventMouseMove) {
				s.send(v, s.mouseEvent(v, driver.EventMouseMove, e))
			}
		})
	}
}

// hovers reports whether pointer event e's device hovers.
func hovers(e js.Value) bool { return e.Get("pointerType").String() != "touch" }

// listenModifiers follows the mouse over the host and reports a modifier
// key pressed or released while it rests as a mouse move to where it is
// with the new modifiers, so a view hears Control come and go under a
// still mouse.
func (s *surface) listenModifiers(ls *listeners) {
	ls.on(s.host, "pointermove", func(e js.Value) {
		if e.Get("pointerType").String() == "mouse" {
			s.mouse = driver.Point{X: driver.Points(e.Get("clientX").Float()), Y: driver.Points(e.Get("clientY").Float())}
			s.mouseIn = true
			if s.aux.Active() {
				s.aux.Move(s.hostPagePoint(e.Get("clientX").Float(), e.Get("clientY").Float()))
			}
		}
	})
	ls.on(s.host, "pointercancel", func(js.Value) { s.aux.Cancel() })
	ls.on(s.host, "pointerleave", func(e js.Value) {
		if e.Get("pointerType").String() == "mouse" {
			s.mouseIn = false
		}
	})
	changed := func(e js.Value) {
		switch e.Get("key").String() {
		case "Control", "Alt", "Shift", "Meta":
		default:
			return
		}
		if !s.mouseIn || e.Get("repeat").Bool() {
			return
		}
		el := s.doc.Call("elementFromPoint", float64(s.mouse.X), float64(s.mouse.Y))
		for ; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
			if v := s.viewOf(el); v != nil && v.el.Equal(el) && v.events.Has(driver.EventMouseMove) {
				s.send(v, s.pointerAt(v, driver.EventMouseMove, float64(s.mouse.X), float64(s.mouse.Y), e))
			}
		}
	}
	ls.on(s.doc, "keydown", changed)
	ls.on(s.doc, "keyup", changed)
	ls.on(s.doc, "selectionchange", func(js.Value) {
		s.selectionChanged()
		if v := s.fieldOf(s.doc.Get("activeElement")); v != nil && !v.input.inserting {
			s.fieldSelection(v)
			s.composedSelection(v, false)
			s.caretMoved(v)
		}
	})
	ls.on(s.doc, "selectstart", s.selectStart)
	ls.on(s.host, "mousedown", func(e js.Value) {
		s.mouseButtonDown(e)
		s.pressAux(e)
	})
	ls.on(js.Global(), "mouseup", func(e js.Value) {
		s.mouseButtonUp(e)
		s.releaseAux(e)
	})
}

// heldMouseBtn is a mouse button whose down was reported: the view it went to (nil/0 for none).
type heldMouseBtn struct {
	id driver.NodeID
	v  *view
}

// domMouseButton maps a DOM MouseEvent.button value (0=Left, 1=Middle, 2=Right, 3=Back, 4=Forward) to a MouseButton.
func domMouseButton(b int) driver.MouseButton {
	switch b {
	case 0:
		return driver.MouseButtonLeft
	case 1:
		return driver.MouseButtonMiddle
	case 2:
		return driver.MouseButtonRight
	case 3:
		return driver.MouseButtonBack
	case 4:
		return driver.MouseButtonForward
	default:
		return driver.MouseButtonNone
	}
}

// mouseViewFor finds the innermost view from target up to s.host that listens for mouse button events.
func (s *surface) mouseViewFor(target js.Value) *view {
	for el := target; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		if v := s.viewOf(el); v != nil && v.el.Equal(el) && v.events.Has(driver.EventMouseDown) {
			return v
		}
	}
	return nil
}

// auxButton is the button of DOM button number b an aux click reports,
// and the number for a MouseButtonOther.
func auxButton(b int) (driver.MouseButton, uint32) {
	if b >= 5 {
		return driver.MouseButtonOther, uint32(b)
	}
	return domMouseButton(b), 0
}

// auxViewFor returns the innermost view from target up to s.host and
// whether a view around it hears aux clicks, the press of btn on it given
// way to the context menu of a view or a field, or to the browser's back
// and forward when no view hears the button.
func (s *surface) auxViewFor(target js.Value, btn driver.MouseButton) (hit *view, hears bool) {
	mouse := false
	for el := target; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		v := s.viewOf(el)
		if v == nil || !v.el.Equal(el) {
			continue
		}
		if hit == nil {
			hit = v
		}
		if btn == driver.MouseButtonRight && (v.kind == driver.KindInput || v.events.Has(driver.EventContextMenu)) {
			return hit, false
		}
		hears = hears || v.events.Has(driver.EventAuxClick)
		mouse = mouse || v.events.Has(driver.EventMouseDown)
	}
	if (btn == driver.MouseButtonBack || btn == driver.MouseButtonForward) && !mouse {
		return hit, false
	}
	return hit, hears
}

// pressAux follows mousedown e toward an aux click.
func (s *surface) pressAux(e js.Value) {
	btn, number := auxButton(e.Get("button").Int())
	if btn == driver.MouseButtonNone || btn == driver.MouseButtonLeft || s.engine == nil {
		return
	}
	hit, hears := s.auxViewFor(e.Get("target"), btn)
	if !hears {
		s.aux.CancelButton(btn, number)
		return
	}
	s.aux.Press(btn, number, s.hostPagePoint(e.Get("clientX").Float(), e.Get("clientY").Float()), hit.id)
}

// releaseAux reports mouseup e as an aux click, after its mouse up, when
// its press is still followed.
func (s *surface) releaseAux(e js.Value) {
	if !s.aux.Active() || s.engine == nil {
		return
	}
	btn, number := auxButton(e.Get("button").Int())
	x, y := e.Get("clientX").Float(), e.Get("clientY").Float()
	hit, _ := s.auxViewFor(e.Get("target"), driver.MouseButtonNone)
	if hit == nil {
		s.aux.CancelButton(btn, number)
		return
	}
	if ev, ok := s.aux.Release(btn, number, s.hostPagePoint(x, y), hit.id, keyModifiers(e)); ok {
		// The event is in the root view the release is in.
		ev.Page = s.pointerAt(hit, driver.EventAuxClick, x, y, e).Page
		s.engine.Dispatch(ev)
	}
}

// hostPagePoint converts client coordinates (x, y) into s.host's points.
func (s *surface) hostPagePoint(x, y float64) driver.Point {
	r := s.host.Call("getBoundingClientRect")
	return driver.Point{X: driver.Points(x - r.Get("left").Float()), Y: driver.Points(y - r.Get("top").Float())}
}

func (s *surface) mouseButtonDown(e js.Value) {
	defer s.perfWork(false)()
	s.keyMatcher.Reset()
	btn := domMouseButton(e.Get("button").Int())
	if btn == driver.MouseButtonNone || s.engine == nil || s.pressing.finger {
		return
	}
	s.engine.InputModality(driver.ModalityPointer)
	s.releasedEarly.Forget(btn)
	v := s.mouseViewFor(e.Get("target"))
	if v == nil && !s.heldMouse {
		return
	}
	mods := driver.Modifiers{
		Control:  e.Get("ctrlKey").Bool(),
		Alt:      e.Get("altKey").Bool(),
		Shift:    e.Get("shiftKey").Bool(),
		Platform: e.Get("metaKey").Bool(),
	}
	clicks := uint32(max(e.Get("detail").Int(), 1))
	x, y := e.Get("clientX").Float(), e.Get("clientY").Float()
	if prev, ok := s.mouseHeld[btn]; ok {
		delete(s.mouseHeld, btn)
		s.engine.Dispatch(driver.Event{Kind: driver.EventMouseUp, ID: prev.id, Modifiers: mods, Button: btn})
	}
	if s.mouseHeld == nil {
		s.mouseHeld = map[driver.MouseButton]heldMouseBtn{}
	}
	if v != nil {
		if btn == driver.MouseButtonBack || btn == driver.MouseButtonForward {
			e.Call("preventDefault")
		}
		s.mouseHeld[btn] = heldMouseBtn{id: v.id, v: v}
		ev := s.pointerAt(v, driver.EventMouseDown, x, y, e)
		ev.Button, ev.Count = btn, clicks
		s.send(v, ev)
		return
	}
	s.mouseHeld[btn] = heldMouseBtn{}
	s.engine.Dispatch(driver.Event{
		Kind:      driver.EventMouseDown,
		Page:      s.hostPagePoint(x, y),
		Modifiers: mods,
		Button:    btn,
		Count:     clicks,
	})
}

func (s *surface) mouseButtonUp(e js.Value) {
	defer s.perfWork(false)()
	btn := domMouseButton(e.Get("button").Int())
	if btn == driver.MouseButtonNone || s.engine == nil {
		return
	}
	mods := driver.Modifiers{
		Control:  e.Get("ctrlKey").Bool(),
		Alt:      e.Get("altKey").Bool(),
		Shift:    e.Get("shiftKey").Bool(),
		Platform: e.Get("metaKey").Bool(),
	}
	clicks := uint32(max(e.Get("detail").Int(), 1))
	x, y := e.Get("clientX").Float(), e.Get("clientY").Float()
	if h, ok := s.mouseHeld[btn]; ok {
		delete(s.mouseHeld, btn)
		if h.v != nil && (btn == driver.MouseButtonBack || btn == driver.MouseButtonForward) {
			e.Call("preventDefault") // Chrome navigates as the button comes up.
		}
		if h.v != nil && s.views[h.id] == h.v {
			// Dispatched as it is: EventMouseUp is in no view's mask, which send checks.
			ev := s.pointerAt(h.v, driver.EventMouseUp, x, y, e)
			ev.ID, ev.Button, ev.Count = h.v.id, btn, clicks
			s.engine.Dispatch(ev)
			return
		}
		s.engine.Dispatch(driver.Event{
			Kind:      driver.EventMouseUp,
			ID:        h.id,
			Page:      s.hostPagePoint(x, y),
			Modifiers: mods,
			Button:    btn,
			Count:     clicks,
		})
		return
	}
	if s.releasedEarly.Take(btn) {
		return
	}
	if v := s.mouseViewFor(e.Get("target")); v != nil && !s.pressing.finger {
		ev := s.pointerAt(v, driver.EventMouseUp, x, y, e)
		ev.ID, ev.Button, ev.Count = v.id, btn, clicks
		s.engine.Dispatch(ev)
	}
}

// releaseMouseButtons reports every held mouse button coming up with zero modifiers and clicks when the page loses focus or hides.
func (s *surface) releaseMouseButtons() {
	if s.engine == nil {
		return
	}
	for b := driver.MouseButtonLeft; b <= driver.MouseButtonForward; b++ {
		if h, ok := s.mouseHeld[b]; ok {
			delete(s.mouseHeld, b)
			s.releasedEarly.Add(b)
			s.engine.Dispatch(driver.Event{Kind: driver.EventMouseUp, ID: h.id, Button: b})
		}
	}
}

// pointer returns where e's pointer is in v and in v's root view, the
// modal around it or the surface, and the modifier keys held.
func (s *surface) pointer(v *view, kind driver.EventKind, e js.Value) driver.Event {
	return s.pointerAt(v, kind, e.Get("clientX").Float(), e.Get("clientY").Float(), e)
}

// mouseEvent is pointer with the button a pointer event's buttons hold
// down: the first, each a bit in the order of the DOM's.
func (s *surface) mouseEvent(v *view, kind driver.EventKind, e js.Value) driver.Event {
	ev := s.pointer(v, kind, e)
	buttons := e.Get("buttons").Int()
	for i, b := range []driver.MouseButton{driver.MouseButtonLeft, driver.MouseButtonRight, driver.MouseButtonMiddle,
		driver.MouseButtonBack, driver.MouseButtonForward} {
		if buttons&(1<<i) != 0 {
			ev.Button = b
			break
		}
	}
	return ev
}

// pointerAt is pointer for the client point (x, y), with the modifier keys
// e holds.
func (s *surface) pointerAt(v *view, kind driver.EventKind, x, y float64, e js.Value) driver.Event {
	lx, ly := v.localPoint(x, y)
	ev := driver.Event{Kind: kind,
		Point: driver.Point{X: driver.Points(lx), Y: driver.Points(ly)},
		Page:  s.pagePoint(v, x, y),
		Modifiers: driver.Modifiers{Control: e.Get("ctrlKey").Bool(), Alt: e.Get("altKey").Bool(),
			Shift: e.Get("shiftKey").Bool(), Platform: e.Get("metaKey").Bool()},
	}
	if e.Get("clientX").Type() == js.TypeNumber {
		ev.PointerState = pointerStateOf(e)
		if kind == driver.EventMouseMove {
			// The page's offset from the client is the same for each sample.
			px, py := float64(ev.Page.X)-x, float64(ev.Page.Y)-y
			ev.Coalesced = coalescedOf(e, -px, -py)
		}
	}
	return ev
}

// pagePoint is the client point (x, y) in v's page: the modal v is in, else the surface.
func (s *surface) pagePoint(v *view, x, y float64) driver.Point {
	root := s.host
	for el := v.el; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		if m := s.viewOf(el); m != nil && m.kind == driver.KindModal {
			root = el
			break
		}
	}
	px, py := clientPoint(root, x, y)
	return driver.Point{X: driver.Points(px - root.Get("clientLeft").Float()), Y: driver.Points(py - root.Get("clientTop").Float())}
}

// windowCommand carries out what a page can of a window's commands: full
// screen and closing a window the page opened.
func (s *surface) windowCommand(c *driver.WindowCommand) {
	switch c.Action {
	case driver.WindowToggleFullScreen:
		s.toggleBrowserFullscreen()
	case driver.WindowSetFullScreen:
		s.setBrowserFullscreen(c.On)
	case driver.WindowClose:
		js.Global().Call("close")
	case driver.WindowDestroy:
		s.close()
	}
}

// glassTeardownYieldTimeout caps how long prepareDispose waits for the browser
// event loop after tearing down an active Liquid Glass stage so disposal stays
// well within core.QuitTimeout even if timers are throttled.
const glassTeardownYieldTimeout = 50 * time.Millisecond

// prepareDispose tears down an active Liquid Glass stage before scope cleanups
// run on engine shutdown or fault abort (it does not cover mid-session dynamic
// iframe unmounts while glass remains active). On software-rendered Chrome
// (SwiftShader), removing an iframe in the same JS turn as tearing down the
// HTML-in-Canvas stage still hangs the renderer, so yield one macrotask when
// an active stage was actually removed.
func (s *surface) prepareDispose() {
	hadGlass := s.glass != nil && s.glass.active
	s.teardownGlass()
	if !hadGlass {
		return
	}
	g := js.Global()
	if g.Get("setTimeout").Type() != js.TypeFunction {
		return
	}
	done := make(chan struct{}, 1)
	var id js.Value
	fired := false
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		select {
		case done <- struct{}{}:
		default:
		}
		return nil
	})
	defer func() {
		if !fired && !id.IsUndefined() && !id.IsNull() && g.Get("clearTimeout").Type() == js.TypeFunction {
			g.Call("clearTimeout", id)
		}
		cb.Release()
	}()
	id = g.Call("setTimeout", cb, 0)
	timer := time.NewTimer(glassTeardownYieldTimeout)
	defer timer.Stop()
	select {
	case <-done:
		fired = true
	case <-s.done:
	case <-timer.C:
	}
}

// close releases all surface resources, closes IndexedDB if open, releases host
// callbacks and unblocks Run. It is safe to call from the engine goroutine
// (driver.WindowDestroy) and idempotent across repeated calls.
func (s *surface) close() {
	s.closeResources()
	s.closeStorage()
	s.finishClose()
}

// unmount tears down the surface when triggered from the page (pagehide without
// bfcache or the loader's player.unmount). It detaches DOM listeners, observers,
// timers and views immediately, stops the engine so OnQuit handlers can finish,
// closes IndexedDB, and unblocks Run.
func (s *surface) unmount() {
	if s.unmounting {
		return
	}
	s.unmounting = true
	if !s.closed {
		s.aux.Cancel()
		s.releaseKeys(driver.Modifiers{}, true)
		s.releaseMouseButtons()
		s.cancelPan()
		s.stopHapticPattern()
	}
	s.closeResources()
	finish := func() {
		if s.engine != nil {
			s.engine.Close()
		}
		s.closeStorage()
		s.finishClose()
	}
	if s.engine != nil {
		s.quit(finish)
	} else {
		finish()
	}
}

func (s *surface) closeResources() {
	if s.closed {
		return
	}
	s.closed = true
	if live == s {
		live = nil
	}
	s.stopPerf()
	s.stopTicking()
	if s.presentScheduled && s.presentRAFID.Truthy() && js.Global().Get("cancelAnimationFrame").Type() == js.TypeFunction {
		js.Global().Call("cancelAnimationFrame", s.presentRAFID)
	}
	s.presentScheduled = false
	s.presentRAFID = js.Undefined()
	if !s.presentRAFFn.IsUndefined() {
		s.presentRAFFn.Release()
		s.presentRAFFn = js.Func{}
	}
	if !s.frame.IsUndefined() {
		s.frame.Release()
		s.frame = js.Func{}
	}
	s.stopDeadline()
	if !s.deadlineFn.IsUndefined() {
		s.deadlineFn.Release()
		s.deadlineFn = js.Func{}
	}
	s.sharedBackdrop = js.Undefined()
	s.closePresses()
	s.closeNativeFocus()
	if s.scrollTimer.Truthy() && js.Global().Get("clearTimeout").Type() == js.TypeFunction {
		js.Global().Call("clearTimeout", s.scrollTimer)
		s.scrollTimer = js.Undefined()
	}
	s.scrollsDue = nil
	if !s.reportScrolls.IsUndefined() {
		s.reportScrolls.Release()
		s.reportScrolls = js.Func{}
	}
	s.stopHapticPattern()
	s.closeGestures()
	if s.hostObserver.Truthy() {
		s.hostObserver.Call("disconnect")
		s.hostObserver = js.Undefined()
	}
	if !s.hostObserverFn.IsUndefined() {
		s.hostObserverFn.Release()
		s.hostObserverFn = js.Func{}
	}
	s.watchClose()
	if fn, ok := webCursorClose.Get(); ok {
		fn(s)
	}
	s.listeners.release()
	s.closeUpdates()
	if fn, ok := webAudioClose.Get(); ok {
		fn(s)
	}
	if fn, ok := webNowPlayingClear.Get(); ok {
		fn(s)
	}
	if fn, ok := webNotificationsClose.Get(); ok {
		fn(s)
	}
	if fn, ok := webAwakeClear.Get(); ok {
		fn(s)
	}
	if fn, ok := webPointerLockClose.Get(); ok {
		fn(s)
	}
	if fn, ok := webSensorsClose.Get(); ok {
		fn(s)
	}
	if fn, ok := webCameraClose.Get(); ok {
		fn(s)
	}
	if fn, ok := webAlertsClose.Get(); ok {
		fn(s)
	}
	if fn, ok := webPopupMenuClose.Get(); ok {
		fn(s)
	}
	s.teardownGlass()
	for i, v := range s.views {
		if v == nil {
			continue
		}
		s.views[i] = nil
		s.releaseView(v)
	}
	s.views = nil
	s.treeOrders = nil
	s.dirtyOrder = nil
	s.stackedCount = 0
	s.root = nil
	s.outside = nil
	s.drag = nil
	s.shading = nil
	s.gpuInitDue = nil
	s.selectedArea = nil
	s.transitions = nil
	s.layoutMotions = nil
	s.slicedCanvases = nil
	s.canvasRasters.Clear()
	s.stickyBound = nil
	for _, group := range s.ghosts {
		for _, v := range group {
			if v == nil {
				continue
			}
			if v.el.Truthy() && v.el.Get("remove").Type() == js.TypeFunction {
				v.el.Call("remove")
			}
			s.freeClasses(v)
		}
	}
	s.ghosts = nil
	for _, el := range s.covers.inert {
		if el.Truthy() {
			el.Set("inert", false)
		}
	}
	s.covers = covers{}
	if s.canvasGL != nil {
		s.canvasGL.release()
		s.canvasGL = nil
	}
	if s.ditherCanvas.Truthy() {
		s.ditherCanvas.Set("width", 0)
		s.ditherCanvas.Set("height", 0)
		s.ditherCanvas = js.Undefined()
	}
	s.canvasImages.clear()
	s.svgImages.clear()
	s.offscreen = nil
	s.offscreenRendering = nil
	s.canvasFrames = nil
	s.canvasFramePixels = 0
	clearTints()
	if s.measure.Truthy() && s.measure.Get("remove").Type() == js.TypeFunction {
		s.measure.Call("remove")
	}
	s.measure = js.Undefined()
	s.extentProbe = js.Undefined()
	s.extentBase = js.Undefined()
	s.extentTop = js.Undefined()
	s.extentBottom = js.Undefined()
	s.extentCSS = nil
	s.fontExtents = nil
	s.tabProbe = js.Undefined()
	s.tabCSS = nil
	s.tabLang = ""
	s.tabSpaces = nil
	s.paragraphs = nil
	if s.measureRoot.Truthy() && s.measureRoot.Get("remove").Type() == js.TypeFunction {
		s.measureRoot.Call("remove")
	}
	s.measureRoot = js.Undefined()
	if s.parked.Truthy() && s.parked.Get("remove").Type() == js.TypeFunction {
		s.parked.Call("remove")
	}
	s.parked = js.Undefined()
	if s.liveTimer.Truthy() {
		js.Global().Call("clearTimeout", s.liveTimer)
		s.liveTimer = js.Undefined()
	}
	if !s.liveClear.IsUndefined() {
		s.liveClear.Release()
		s.liveClear = js.Func{}
	}
	if s.live.Truthy() && s.live.Get("remove").Type() == js.TypeFunction {
		s.live.Call("remove")
	}
	s.live = js.Undefined()
	s.classes.close(s.doc)
}

func (s *surface) releaseView(v *view) {
	v.children = nil
	v.stacked = false
	s.removeGlassView(v)
	if v.sc != nil {
		v.sc.stopRaster()
		v.sc.stopZoom()
		s.dropEase(v)
		s.dropGlide(v)
	}
	if v.input != nil {
		s.dropGlide(v)
	}
	if v.bar != nil {
		v.bar.stop()
		v.bar = nil
	}
	v.stopTransformRaster()
	delete(s.slicedCanvases, v)
	delete(s.stickyBound, v)
	s.dom.forget(v.id)
	if v.cancelAnim != nil {
		v.cancelAnim()
		v.cancelAnim = nil
	}
	if v.track.Truthy() && v.track.Get("remove").Type() == js.TypeFunction {
		v.track.Call("remove")
		v.track = js.Undefined()
	}
	if v.el.Truthy() && v.el.Get("remove").Type() == js.TypeFunction {
		v.el.Call("remove")
	}
	if s.animator != nil {
		s.animator.Forget(v.id)
	}
	delete(s.transitions, v)
	s.endEffect(v)
	s.freeClasses(v)
	if v.component != nil {
		s.nativeGone(v)
		v.component.Close()
		v.component = nil
	}
	if v.layout != nil {
		v.layout.Release()
		v.layout = nil
	}
	if v.image != nil {
		v.image.release()
		v.image = nil
	}
	if v.gl != nil {
		v.gl.release()
		v.gl = nil
	}
	if v.gpu != nil {
		if g := gpus.Load(); g != nil {
			g.release(v.gpu)
		}
		v.gpu = nil
	}
	if v.web != nil {
		v.web.close()
		v.web = nil
	}
	if v.video != nil {
		v.video.release()
		v.video = nil
	}
	if v.layoutMotion != nil {
		delete(s.layoutMotions, v)
		v.layoutMotion = nil
	}
	v.listeners.release()
	v.stopKeyframes()
	if v.input != nil {
		v.input.listeners.release()
	}
}

func (s *surface) closeStorage() {
	if s.indexedStorage != nil {
		s.indexedStorage.close()
	}
	if s.localStorage != nil {
		s.localStorage.close()
	}
}

func (s *surface) finishClose() {
	s.closeOnce.Do(func() {
		if s.closeHost != nil {
			s.closeHost()
			s.closeHost = nil
		}
		if s.wasmObj.Truthy() && !s.unmountFn.IsUndefined() && s.wasmObj.Get("unmount").Equal(s.unmountFn.Value) {
			s.wasmObj.Set("unmount", js.Null())
		}
		s.wasmObj = js.Undefined()
		if !s.unmountFn.IsUndefined() {
			s.unmountFn.Release()
			s.unmountFn = js.Func{}
		}
		if s.done != nil {
			close(s.done)
		}
	})
}

// canMove reports whether the browser moves an element in one step
// (Element.moveBefore).
var (
	canMoveOnce sync.Once
	canMoveVal  bool
)

func canMove() bool {
	canMoveOnce.Do(func() {
		canMoveVal = func() bool {
			return js.Global().Get("Element").Get("prototype").Get("moveBefore").Type() == js.TypeFunction
		}()
	})
	return canMoveVal
}

// placeChild puts child before ref in host. Moving an already-connected view
// uses atomic Element.moveBefore when supported and within the same root so
// iframes do not reload and focus, scroll offsets and animations stay intact.
// Without moveBefore, a same-parent restack preserves focus first and
// otherwise spares an iframe inside child by moving its siblings around it
// when none of those siblings hold focus or an iframe.
func (s *surface) placeChild(host, child, ref js.Value) {
	if !ref.Truthy() {
		ref = js.Null()
	}
	sameParent := child.Get("parentNode").Equal(host)
	if sameParent && (child.Equal(ref) || child.Get("nextSibling").Equal(ref)) {
		return
	}
	if canMove() && host.Get("moveBefore").Type() == js.TypeFunction &&
		child.Get("isConnected").Bool() && host.Get("isConnected").Bool() &&
		sameRootNode(child, host) {
		host.Call("moveBefore", child, ref)
		return
	}
	if !sameParent {
		host.Call("insertBefore", child, ref)
		return
	}
	var active js.Value
	if s.doc.Truthy() {
		active = s.doc.Get("activeElement")
	}
	body := js.Null()
	if s.doc.Truthy() {
		body = s.doc.Get("body")
	}
	hasFocus := func(el js.Value) bool {
		return active.Truthy() && !active.Equal(body) && el.Get("contains").Type() == js.TypeFunction && el.Call("contains", active).Bool()
	}
	hasFrame := func(el js.Value) bool {
		if el.Get("tagName").String() == "IFRAME" {
			return true
		}
		return el.Get("querySelector").Type() == js.TypeFunction && el.Call("querySelector", "iframe").Truthy()
	}
	keepFocus := hasFocus(child)
	keepFrame := !keepFocus && hasFrame(child)
	if !keepFocus && !keepFrame {
		host.Call("insertBefore", child, ref)
		return
	}
	forward := ref.IsNull()
	if !forward {
		for n := child.Get("nextSibling"); n.Truthy(); n = n.Get("nextSibling") {
			if n.Equal(ref) {
				forward = true
				break
			}
		}
	}
	var moved []js.Value
	if forward {
		for n := child.Get("nextSibling"); n.Truthy() && !n.Equal(ref); n = n.Get("nextSibling") {
			moved = append(moved, n)
		}
	} else {
		for n := ref; n.Truthy() && !n.Equal(child); n = n.Get("nextSibling") {
			moved = append(moved, n)
		}
	}
	if keepFrame {
		for _, n := range moved {
			if hasFocus(n) || hasFrame(n) {
				host.Call("insertBefore", child, ref)
				return
			}
		}
	}
	if forward {
		for _, n := range moved {
			host.Call("insertBefore", n, child)
		}
	} else {
		anchor := child.Get("nextSibling")
		for _, n := range moved {
			host.Call("insertBefore", n, anchor)
		}
	}
}

func sameRootNode(a, b js.Value) bool {
	if a.Get("getRootNode").Type() != js.TypeFunction || b.Get("getRootNode").Type() != js.TypeFunction {
		return true
	}
	return a.Call("getRootNode").Equal(b.Call("getRootNode"))
}

// ignore is a promise rejection handler doing nothing.
var ignore = js.FuncOf(func(js.Value, []js.Value) any { return nil })

func (s *surface) handleAudioGesture(event js.Value) {
	if !event.Get("isTrusted").Bool() {
		return
	}
	if activation := js.Global().Get("navigator").Get("userActivation"); activation.Truthy() && !activation.Get("isActive").Bool() {
		return
	}
	s.audioGesture = true
	if fn, ok := webAudioActivate.Get(); ok {
		fn(s, event)
	}
}

// listen follows presses on the whole page: the nearest pressable view
// takes a press, unless a text field holds it first. The document's
// listeners see presses outside views and Escape anywhere.
func (s *surface) listen() {
	ls := &s.listeners
	s.listenCanvasRecovery(ls)
	for _, name := range []string{"pointerup", "touchend", "click"} {
		ls.on(s.host, name, func(e js.Value) {
			s.handleAudioGesture(e)
		})
	}
	s.listenPresses(ls)
	ls.on(s.host, "keydown", s.keyDown)
	ls.on(s.host, "contextmenu", s.contextMenu)
	ls.on(s.doc, "copy", s.copySelection)
	ls.on(s.doc, "keydown", s.escape)
	ls.on(s.doc, "fullscreenchange", s.screenChanged)
	ls.on(s.doc, "webkitfullscreenchange", s.screenChanged)
	ls.on(s.doc, "webkitfullscreenerror", s.screenFailed)
	s.listenModifiers(ls)
	s.listenGestures(ls)
	s.listenTouches(ls)
	s.listenMouseTouch(ls)
	s.listenFocus(ls)
	s.listenFiles(ls)
	s.listenViewDrags(ls)
	// Captured, so shortcuts come before what has focus.
	ls.add(s.doc, "keydown", true, func(e js.Value) {
		if !s.watch.hardwareKeyboard && isHardwareKeyDown(e.Get("key").String(), e.Get("code").String(), composingKey(e), s.env.KeyboardHeight) {
			s.watch.hardwareKeyboard = true
			s.updateEnv()
		}
		if e.Get("key").String() == "Escape" {
			if lose, ok := webPointerLockLose.Get(); ok && lose(s) {
				e.Call("preventDefault")
				e.Call("stopPropagation")
				return
			}
		}
		if k := e.Get("key").String(); k == "ContextMenu" || k == "F10" && e.Get("shiftKey").Bool() {
			s.menuKey = e
		}
		if s.owns() {
			s.handleAudioGesture(e)
			if !modifierKey(e.Get("key").String()) && !keyModifiers(e).HoldsShortcut(altGraph(e)) {
				s.engine.InputModality(driver.ModalityKeyboard)
			}
			if s.focusKeyDown(e) {
				s.keyMatcher.Reset()
			} else {
				s.shortcut(e)
				s.focusOnTyping(e)
				s.notifyKeyScroll(e)
			}
		}
	})
	// Captured too, and heard wherever the focus has gone since a key went down, which owns may no longer see: only the keys this surface recorded going down report.
	ls.add(s.doc, "keyup", true, func(e js.Value) {
		s.focusKeyUp(e)
	})
	// Captured, so it sees presses that views stop from bubbling.
	ls.add(s.doc, "pointerdown", true, func(e js.Value) {
		s.menuKey = js.Undefined()
		s.pressedIn = s.host.Call("contains", e.Get("target")).Bool()
		if s.pressedIn {
			s.handleAudioGesture(e)
			s.engine.InputModality(driver.ModalityPointer)
		}
		if s.pressedIn && e.Get("button").Int() == 3 && s.mouseViewFor(e.Get("target")) == nil {
			return // It goes back as it comes up, and one press closes one layer.
		}
		s.pressOutside(e)
	})
}

// target returns the view that takes a press on el: the nearest text
// field or pressable view holding it.
func (s *surface) target(el js.Value) *view {
	for ; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		if v := s.viewOf(el); v != nil && (v.kind == driver.KindInput || v.pressable()) {
			return v
		}
	}
	return nil
}

// viewOf returns the view whose element el is, if any.
func (s *surface) viewOf(el js.Value) *view {
	id := el.Get("nsgoID")
	if id.IsUndefined() {
		return nil
	}
	if v := s.view(driver.NodeID(id.Int())); v != nil && v.el.Equal(el) {
		return v
	}
	return nil
}

// textIndex returns the byte offset of the character of text view v at
// e's pointer, or -1 when e is not on a span.
func (s *surface) textIndex(v *view, e js.Value) int {
	return s.textIndexAt(v, e.Get("target"), e.Get("clientX").Float(), e.Get("clientY").Float())
}

// textIndexAt is textIndex for client point x, y, on element el.
func (s *surface) textIndexAt(v *view, el js.Value, x, y float64) int {
	sp := el.Call("closest", "[data-start]")
	if v.kind != driver.KindText || !sp.Truthy() || !v.inner.Call("contains", sp).Bool() {
		return -1
	}
	start, _ := strconv.Atoi(sp.Call("getAttribute", "data-start").String())
	text := sp.Get("textContent").String()
	// The caret nearest the pointer is before or after the character.
	var node, off js.Value
	switch {
	case s.doc.Get("caretPositionFromPoint").Truthy():
		if p := s.doc.Call("caretPositionFromPoint", x, y); p.Truthy() {
			node, off = p.Get("offsetNode"), p.Get("offset")
		}
	case s.doc.Get("caretRangeFromPoint").Truthy():
		if r := s.doc.Call("caretRangeFromPoint", x, y); r.Truthy() {
			node, off = r.Get("startContainer"), r.Get("startOffset")
		}
	}
	if off.Type() != js.TypeNumber || node.Get("nodeType").Int() != 3 || !sp.Call("contains", node).Bool() {
		return start
	}
	// Browsers count UTF-16 units, from the node's start: a span that
	// wraps where breakAt says holds several.
	r := s.doc.Call("createRange")
	r.Call("setStart", sp, 0)
	r.Call("setEnd", node, 0)
	before := driver.UTF16Len(r.Call("toString").String())
	i, n := off.Int(), len(utf16.Encode([]rune(text)))
	if before+i >= n {
		i = n - 1 - before
	} else if i > 0 {
		r.Call("setStart", node, i-1)
		r.Call("setEnd", node, i)
		if b := r.Call("getBoundingClientRect"); x >= b.Get("left").Float() && x <= b.Get("right").Float() {
			i--
		}
	}
	i += before
	units := 0
	for b, r := range text {
		if units >= i {
			return start + b
		}
		units += utf16.RuneLen(r)
	}
	return start
}

// escape cancels the topmost alert, or clears a text selection, or reports back unless an element that edits, other than an input's field, takes Escape: Escape goes back from a field, as on the other platforms. It also gives Select All to text selections.
func (s *surface) escape(e js.Value) {
	if !s.owns() {
		return
	}
	if !s.covered() && s.selectKey(e) {
		return
	}
	if e.Get("key").String() != "Escape" || composingKey(e) || e.Get("defaultPrevented").Bool() {
		return
	}
	// One press closes one layer.
	if e.Get("repeat").Bool() {
		return
	}
	if s.scanner != nil {
		e.Call("preventDefault")
		s.closeScanner(s.scanner, nil, "")
		return
	}
	// A browser that delivers Escape to the page leaves full screen before
	// the app treats the key as a back action.
	if s.browserFullscreen() {
		e.Call("preventDefault")
		s.setBrowserFullscreen(false)
		return
	}
	if n := len(s.alerts); n > 0 {
		e.Call("preventDefault")
		if a := s.alerts[n-1]; a.cancel >= 0 || a.cancelable {
			s.answer(a, a.cancel)
		}
		return
	}
	if el := s.doc.Get("activeElement"); !editing(el) || s.fieldOf(el) != nil {
		s.engine.Dispatch(driver.Event{Kind: driver.EventBack, Text: "escape"})
	}
}

// modifierKey reports whether key, a KeyboardEvent's, is a modifier alone.
func modifierKey(key string) bool {
	switch key {
	case "Shift", "Control", "Alt", "Meta", "AltGraph", "CapsLock", "Fn", "OS":
		return true
	}
	return false
}

// owns reports whether the page's keys are the app's: it fills the page,
// or the last press or the focus is in its element.
func (s *surface) owns() bool {
	return s.whole || s.pressedIn || s.host.Call("contains", s.doc.Get("activeElement")).Bool()
}

// editing reports whether el takes typed text.
func editing(el js.Value) bool {
	if !el.Truthy() {
		return false
	}
	switch el.Get("tagName").String() {
	case "INPUT", "TEXTAREA", "SELECT":
		return true
	}
	return el.Get("isContentEditable").Bool()
}

// contextMenu reports a secondary click to the nearest view asking for
// it, instead of the browser's menu; a text field keeps its own unless it
// asks for it, with the edit actions it can take.
func (s *surface) contextMenu(e js.Value) {
	byKey := s.menuKey.Truthy()
	if byKey && (s.menuKey.Get("defaultPrevented").Bool() || s.menuKey.Get("repeat").Bool()) {
		// The app took the key, whose menu Windows' browsers open as it comes up all the same, or it is held.
		e.Call("preventDefault")
		return
	}
	pointer := func(v *view) driver.Event {
		ev := s.pointer(v, driver.EventContextMenu, e)
		if kind := e.Get("pointerType"); kind.Type() == js.TypeString && !byKey {
			ev.Pointer = pointerKindOf(kind.String())
		}
		return ev
	}
	for el := e.Get("target"); el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		v := s.viewOf(el)
		switch {
		case v == nil:
			continue
		case v.kind == driver.KindInput:
			if v.events.Has(driver.EventContextMenu) {
				e.Call("preventDefault")
				ev := pointer(v)
				ev.Count, ev.Keyboard = uint32(s.inputEdits(v)), byKey
				s.send(v, ev)
			}
			return
		case byKey:
			// The view with the focus: the engine finds the menu, its own or the nearest around it, and where it opens. Without one the browser's opens, as for a secondary click.
			if s.opensContextMenu(el) || s.holdsContextMenu(v) {
				e.Call("preventDefault")
				s.engine.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: v.id, Modifiers: keyModifiers(s.menuKey), Keyboard: true})
			}
			return
		case v.events.Has(driver.EventContextMenu):
			if v.kind == driver.KindText && v.layout != nil {
				idx := s.textIndex(v, e)
				if !webContextMenuAt(v.layout.spans, idx) {
					continue
				}
				e.Call("preventDefault")
				ev := pointer(v)
				ev.Index = idx
				s.send(v, ev)
				return
			}
			e.Call("preventDefault")
			s.send(v, pointer(v))
			return
		}
	}
}

func webContextMenuAt(spans []span, i int) bool {
	has := false
	for _, sp := range spans {
		if sp.contextMenu {
			if !sp.hidden && i >= sp.start && i < sp.end {
				return true
			}
			has = true
		}
	}
	return !has
}

// keyDown presses a focused pressable view with Enter or Space.
func (s *surface) keyDown(e js.Value) {
	defer s.perfWork(false)()
	k := e.Get("key").String()
	el := e.Get("target")
	if s.canvasNodeKeyDown(e, el) {
		return
	}
	v := s.target(el)
	if v == nil || v.kind == driver.KindInput {
		return
	}
	if name := actionKeys[k]; name != "" && v.el.Equal(el) && v.viewProps().HasAction(name) &&
		v.events.Has(driver.EventAccessibilityAction) && !composingKey(e) && !keyModifiers(e).HoldsShortcut(false) {
		e.Call("preventDefault")
		e.Call("stopPropagation")
		s.send(v, driver.Event{Kind: driver.EventAccessibilityAction, Text: name})
		return
	}
	if k != "Enter" && k != " " {
		return
	}
	index := -1
	switch {
	case el.Get("tagName").String() == "SPAN" && el.Call("hasAttribute", "data-start").Bool():
		// A focused link of a text.
		index, _ = strconv.Atoi(el.Call("getAttribute", "data-start").String())
	case !v.el.Equal(el):
		return
	}
	e.Call("preventDefault")
	if e.Get("repeat").Bool() {
		return // a held key presses once
	}
	mods := driver.Modifiers{Control: e.Get("ctrlKey").Bool(), Alt: e.Get("altKey").Bool(),
		Shift: e.Get("shiftKey").Bool(), Platform: e.Get("metaKey").Bool()}
	s.send(v, driver.Event{Kind: driver.EventPressDown, Modifiers: mods})
	s.send(v, driver.Event{Kind: driver.EventPressUp, Modifiers: mods})
	s.send(v, driver.Event{Kind: driver.EventPress, Index: index, Modifiers: mods})
}
