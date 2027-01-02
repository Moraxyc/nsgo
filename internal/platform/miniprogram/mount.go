package miniprogram

import (
	"cmp"
	"errors"
	"image"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/textselect"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

const (
	noMiniProgramWebView = "nsgo: web views are unavailable in mini programs (<web-view> fills a page of its own)"
	noMiniProgramNative  = "nsgo: native components are unavailable in mini programs"
	noMiniProgramShader  = "nsgo: shaders are unavailable in mini programs"
)

// The mounter turns each batch into the runtime's operations and the
// user's touches back into events. It is plain Go over a host, the logic
// layer's or a test's, so everything but the bridge is tested on any
// machine.
//
// The operations, which nsgo/tree.js applies to the tree the page draws:
//
//	c  id kind               create a view: view, text, input, scroll, image, canvas, video, modal
//	root id                  the view the page shows
//	i  parent id before      insert id below sibling before (null: on top)
//	r  id                    detach a view, keeping it
//	d  id                    destroy a view
//	f  id x y w h            its frame, in its parent's padding box
//	s  id css                its style as inline CSS
//	a  id css                what its animated values draw over its style
//	tr id css                the transition of its frame's next change
//	ka id frames             its keyframe animation (null: none)
//	t  id text               a text's runs: {x, y, s: [css], r: [[text, x, y, h, style]], b: [[x, y, w, h, color, radius]]}
//	hl id highlight          a text's selection highlight rectangles (null: none)
//	sh id handles            a selection area's start and end handles (null: none)
//	e  id bits               the touches it reports (touch* constants)
//	hs id css                where its hit slop takes presses, around its padding box (null: none)
//	cl id css                its content's clip when that moves off it to spare its hit slop (null: none)
//	sc id config             a scroll view's: {h, hide, rf, rt}
//	ss id w h                a scroll view's content size
//	so id x y animated       scroll to an offset
//	im id src mode css [t]   an encoded image's source, mode, inline CSS and optional tint mask CSS
//	px id css                a pixel image's fitted canvas, or "" to clear it
//	vd id config             a video's configuration: {src, ap, loop, muted, ctrl, fit}
//	vc id [seq, cmds]        ordered VideoContext commands (play, pause, seek, rate)
//	fd id config             a text field's configuration
//	iv id text               a text field's value
//	fo id focused            focus or blur a text field
//	sel id start end         a text field's selection, in UTF-16 units
//	cv id url                what a canvas drew, as an image
//	cn id on                 whether a canvas mounts a canvas node its drawing goes on, once it animates or is redrawn again and again, over its last cv
//	ax id props              its accessibility attributes (null: none)
//	bk id on                 whether back goes through the app (id 0)
//
// What no view shows (alerts, the clipboard, titles) goes to the host.

// The touches a view reports (op e).
const (
	touchPress      = 1 << iota // taps: EventPress
	touchPressInOut             // EventPressDown and EventPressUp
	touchLongPress              // EventLongPress
	touchFollow                 // every touch, for pans, pinches and EventTouch
	touchCapture                // and the scroll views around it scroll no more
)

// host is what the mounter needs of the mini program.
type host interface {
	// submit hands the runtime a batch of operations (JSON).
	submit(ops []byte)
	// dispatch hands the engine an event.
	dispatch(ev driver.Event)
	// service carries out an item no view shows: an alert, the
	// clipboard, the title.
	service(it *driver.MountItem)
	// imageURL is what an <image> or <video> loads for src.
	imageURL(src driver.ImageSource) string
	// viewImageURL is what mounted image view id loads for src, pinning any
	// USER_DATA_PATH temp file for id and releasing any previous pin held by id.
	viewImageURL(id driver.NodeID, src driver.ImageSource) string
	// imageMaskURL is a CSS-usable URL (https/http or data URI) for a tinted
	// image's mask-image layer.
	imageMaskURL(src driver.ImageSource) string
	// loadAsset reports true when src can be loaded now; otherwise it loads the
	// subpackage holding src and calls done once it has (with the surface's lock
	// held), with nil on success or the subpackage's error on failure.
	loadAsset(src driver.ImageSource, done func(error)) bool
	supportsPixelImages() bool
	// imagePixels writes a version into an image view (recoloring opaque pixels
	// when tint != 0), or releases it for nil.
	imagePixels(id driver.NodeID, pixels *image.RGBA, tint driver.Color)
	// setClipboard writes text to the host clipboard (for selection copy).
	setClipboard(text string)
	// paint draws a canvas's ops at size points, its pixel ratio's
	// pixels times scale (Drawing.ResolutionScale), stretched to the
	// pixel ratio's to their nearest unless smooth, and returns the
	// picture as a URL; "" while an image it draws loads, which paints it
	// again (repaint).
	paint(id driver.NodeID, d *driver.Drawing, ops []driver.DrawOp, size driver.Size, scale float64, smooth bool) string
	// supportsCanvasNodes reports whether a canvas view whose drawing animates or is redrawn again and again mounts a canvas node (op cn) that drawCanvas draws on, in place of paint's pictures.
	supportsCanvasNodes() bool
	// drawCanvas draws a canvas's ops on its canvas node as paint would, and reports whether it drew them all: false while its component has not handed the node over (canvasNodeReady) or an image they draw loads, which draws them again (repaint).
	drawCanvas(id driver.NodeID, d *driver.Drawing, ops []driver.DrawOp, size driver.Size, scale float64, smooth bool) bool
	// tick asks for a call of mounter.tick at the next frame.
	tick()
	// releaseView drops host-owned temporary resources (such as canvas temp files) for a deleted or cleared view.
	releaseView(id driver.NodeID)
}

// view is the mounter's record of one view.
var zeroScrollConfig driver.ScrollConfig

// viewStyle, viewProps and scrollConfig are v's style, props and a scroll
// view's configuration, read-only.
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

func (v *view) scrollConfig() *driver.ScrollConfig {
	if v.scroll == nil {
		return &zeroScrollConfig
	}
	return v.scroll
}

// ownProps gives v props of their own to change in place.
func (v *view) ownProps() *driver.ViewProps {
	p := *v.viewProps()
	v.props = &p
	return v.props
}

type view struct {
	id                            driver.NodeID
	kind                          driver.ViewKind
	parent                        *view
	children                      []*view
	frame                         driver.Bounds
	framed, wasCovered, sentFocus bool
	// wasCovered is covered as its subtree's styles were last sent, slop its hit slop as sent, clip its clip wrapper as sent, and sentFocus whether the render layer was last told to focus it.
	slop string
	clip string
	// transition is what the page last heard moves the frame, and transitionEnd when that is over; nil when the frame moves at once.
	transition    *driver.LayoutTransition
	transitionEnd time.Time
	// layoutMotion is an in-flight physics LayoutSpring moving v's frame on the frame clock; nil while v's frame is at rest or driven by a timed CSS transition.
	layoutMotion *driver.LayoutMotion
	// style, props and scroll are the batch's, shared rather than copied;
	// nil stands for the zero value (viewStyle, viewProps, scrollConfig),
	// and ownProps copies them before a change in place.
	style *driver.ViewStyle
	css   string // as last sent
	// trans is the in-flight style transition the render layer draws.
	trans    *driver.StyleTransition
	animated driver.AnimatedValues
	acss     string // as last sent
	// shift is a sticky cell's from its frame.
	shift           driver.Point
	events          driver.EventMask
	props           *driver.ViewProps
	ax              string // last sent accessibility JSON, empty for none
	accessCovered   bool   // covered by the newest visible modal
	overflow        driver.Bounds
	transformedKids bool
	layout          *TextLayout
	text            *driver.TextContent
	selHL           string // last sent selection highlight JSON
	selSH           string // last sent selection handles JSON
	// A scroll view's offset, content size, axis, the scrolls it applied and sticky cells.
	offset      driver.Point
	contentSize driver.Size
	// refreshable and refreshing are a scroll view's pull to refresh, as the app last configured it.
	refreshable, refreshing bool
	horizontal              bool
	scroll                  *driver.ScrollConfig
	applied                 uint32
	sticky                  []driver.StickyCell
	// A text field's edits by the user, the value it shows, its configuration and whether the automation selected all of it.
	edits                                     uint32
	value                                     string
	inputConfig                               *driver.InputConfig
	inputDisabled, inputReadonly, selectedAll bool
	maxLength                                 int
	// A canvas's drawing; whether it animates or is redrawn again and again (live), how many times it was redrawn since redrawsSince, whether it mounted a canvas node and whether it shows a picture (cv); an image's state, a video's state.
	drawing                         *driver.Drawing
	redraws                         int
	redrawsSince                    time.Time
	liveCanvas, canvasNode, picture bool
	image                           *driver.ImageConfig
	imageNatural                    driver.Size
	imageGen                        uint32
	imageSent                       bool
	pixelImage                      *driver.ImageConfig
	pixelTint                       driver.Color
	pixelCSS                        string
	video                           *videoState
	modal                           driver.ModalAnimation
	shown                           bool // a modal was presented
	// animationStart is when its keyframe animation last started, which screen painting and pointer hit-testing evaluate it from.
	animationStart time.Duration
	// appearStart, appearDur and appearScale track a one-shot render-layer appear animation (op ka) from an insert's transition.
	appearStart, appearDur time.Duration
	appearScale            bool
}

// displayFrame returns the frame v currently shows: its live physics spring
// frame when moving under LayoutSpring, else its committed layout frame.
func (v *view) displayFrame() driver.Bounds {
	if v.layoutMotion != nil {
		return v.layoutMotion.Shown()
	}
	return v.frame
}

// border returns the width of each side of v's border.
func (v *view) border() driver.Edges {
	if v.viewStyle().Borders != (driver.Edges{}) {
		return v.viewStyle().Borders
	}
	return driver.All(v.viewStyle().BorderWidth)
}

type mounter struct {
	h            host
	views        []*view
	root         driver.NodeID
	modals       []*view
	accessCovers []*view
	blocking     *view
	// outside are the views listening for presses outside them, for which the root and the modals follow touches.
	outside map[*view]struct{}
	// focused is the text field with the focus, alerts the alerts showing by ID and viewport the page's size, which nsgo dev -automation reads (testsurface.go).
	focused  *view
	alerts   map[uint32]*driver.AlertConfig
	viewport driver.Size
	o        ops
	emitOps  bool
	dirty    bool
	animator *driver.Animator
	// ticking is set while a frame is asked for.
	ticking     bool
	frameWanted bool
	// frame is called when a frame the engine asked for begins.
	frame func()
	// back is whether back goes through the app, as last sent.
	back    bool
	reduce  bool // the environment reduces motion
	apple   bool // "mod" is Command (iOS / macOS)
	touches touches
	keys    keyState
	// repaint are canvases whose drawing waits for an image.
	repaint map[driver.NodeID]bool
	// layoutMotions holds views currently animating their frames under physics LayoutSpring on the frame clock.
	layoutMotions map[*view]struct{}
	// presenting holds modals currently playing their entrance keyframe animation until tick reaches their end and reports EventModalShown.
	presenting  map[driver.NodeID]modalPresent
	now         time.Duration
	hasNow      bool
	touchNow    time.Duration
	hasTouchNow bool
	// Active text selection state across a SelectionArea or standalone SelectableOn text.
	selecting       *textselect.Selection
	selected        []*view
	selArea         *view
	selDragging     bool
	selHandle       driver.SelectionHandle
	selHandleActive bool
	selGrab         driver.Point
	// scrollTo and focusChanged, when set, take what a render layer would: a mini game scrolls its scroll views and shows the keyboard itself, so the mounter hands it the scrolls the app asks for and the fields it focuses and blurs instead of writing their operations.
	scrollTo func(v *view, to driver.Point, animated bool)
	// scrollBy, when set, moves a scroll view by the offset given, carrying what moves it along.
	scrollBy     func(v *view, by driver.Point)
	focusChanged func(v *view, focused bool)
	// scrollChanged, when set, is told of a scroll view whose content size, frame or refreshing changed: a mini game keeps its offset within its scrolling itself, as a render layer would.
	scrollChanged func(v *view)
	// clock, when set, is the monotonic time now, which animations and modal entrances mounted between frames start at: a mini game's screen painter runs them, and the last frame's time may be long past.
	clock func() time.Duration
	// wallNow is the wall clock, which tells a canvas redrawn again and again from one redrawn now and then (liveCanvasRedraws).
	wallNow func() time.Time
	// gl, when set, takes the shader and GPU items a mini game draws through WebGL, and is told of each view deleted; it reports whether it took the item (minigame_gl.go).
	gl func(v *view, it *driver.MountItem) bool
}

type modalPresent struct {
	view    *view
	dur     time.Duration
	started bool
	end     time.Duration
}

// A canvas whose drawing is replaced liveCanvasRedraws times within liveCanvasWindow, about eight frames a second, is redrawn often enough to go on a canvas node where the host has them: below that rate, such as an icon recolored as it is pressed or resized as its layout settles, a picture costs less than a canvas node.
const (
	liveCanvasRedraws = 8
	liveCanvasWindow  = time.Second
)

func newMounter(h host) *mounter {
	m := &mounter{h: h, emitOps: true, wallNow: time.Now, alerts: map[uint32]*driver.AlertConfig{}, repaint: map[driver.NodeID]bool{}, presenting: map[driver.NodeID]modalPresent{}}
	m.animator = driver.NewAnimator(h.dispatch)
	return m
}

// answerAlert dispatches an alert's answer once, forgetting the alert so a later native dismissal or duplicate call cannot answer it twice.
func (m *mounter) answerAlert(id uint32, index int, text string, shown bool) bool {
	c, ok := m.alerts[id]
	if !ok {
		return false
	}
	delete(m.alerts, id)
	if !shown || c.Input == nil {
		text, shown = "", false
	}
	m.h.dispatch(driver.Event{Kind: driver.EventAlert, Count: id, Index: index, Text: text, Finished: shown})
	return true
}

func (m *mounter) view(id driver.NodeID) *view {
	if int(id) < len(m.views) {
		return m.views[id]
	}
	return nil
}

// kindName is the kind a view is drawn as.
func kindName(k driver.ViewKind) string {
	switch k {
	case driver.KindText:
		return "text"
	case driver.KindInput:
		return "input"
	case driver.KindScroll:
		return "scroll"
	case driver.KindImage:
		return "image"
	case driver.KindCanvas:
		return "canvas"
	case driver.KindVideo:
		return "video"
	case driver.KindModal:
		return "modal"
	}
	return "view"
}

// mount applies a batch and hands its operations to the host.
func (m *mounter) mount(b *driver.MountBatch) {
	if m.emitOps {
		m.o.reset()
	}
	m.dirty = false
	var detached driver.DetachBatch[view]
	compact := func(p *view) {
		p.children = slices.DeleteFunc(p.children, func(c *view) bool { return c.parent != p })
	}
	for i := range b.Items {
		it := &b.Items[i]
		if it.Kind != driver.ItemRemove && it.Kind != driver.ItemDelete {
			detached.Flush(compact)
		}
		m.item(b, it, &detached)
	}
	detached.Flush(compact)
	m.coverAccess()
	m.applyAnimated()
	m.refreshSelection()
	if m.emitOps {
		m.flushVideos()
	}
	m.flush()
	if m.animator.Running() || len(m.layoutMotions) > 0 {
		m.startTicking()
	}
}

// flush hands what was written to the host.
func (m *mounter) flush() {
	if !m.emitOps {
		if m.dirty {
			m.dirty = false
			m.h.submit(nil)
		}
		return
	}
	if !m.o.empty() {
		m.h.submit(m.o.bytes())
		m.o.reset()
	}
}

func (m *mounter) item(b *driver.MountBatch, it *driver.MountItem, detached *driver.DetachBatch[view]) {
	switch it.Kind {
	case driver.ItemAnimation:
		m.animator.Apply(it.Animation())
		return
	case driver.ItemKeymap:
		m.setKeymap(it.Keys(), it.HeldKeys)
		return
	case driver.ItemClearTextSelection:
		m.clearSelection()
		return
	case driver.ItemCreate:
		for len(m.views) <= int(it.ID) {
			m.views = append(m.views, nil)
		}
		v := &view{id: it.ID, kind: it.View, style: &driver.DefaultViewStyle}
		m.views[it.ID] = v
		if m.emitOps {
			m.o.op("c", it.ID).str(kindName(it.View))
			if it.ID == b.Root {
				m.root = it.ID
				m.o.op("root", it.ID)
			}
		} else {
			if it.ID == b.Root {
				m.root = it.ID
			}
			m.dirty = true
		}
		return
	case driver.ItemHistory:
		if on := it.Count > 0; on != m.back {
			m.back = on
			if m.emitOps {
				m.o.op("bk", 0).boolean(on)
			} else {
				m.dirty = true
			}
		}
		return
	case driver.ItemAppearance, driver.ItemDirection:
		m.h.service(it)
		return
	case driver.ItemWebCookies:
		// A mini program's web-view component keeps the platform's own cookies.
		m.h.dispatch(driver.NoWebCookies(it))
		return
	case driver.ItemBlockNative:
		var next *view
		if it.ID != 0 {
			next = m.view(it.ID)
		}
		m.blockNative(next)
		return
	}
	v := m.view(it.ID)
	if v == nil {
		if it.ID == 0 {
			if it.Kind == driver.ItemAlert && it.Alert() != nil {
				m.alerts[it.Alert().ID] = it.Alert()
			}
			m.h.service(it)
		}
		return
	}
	switch it.Kind {
	case driver.ItemInsert:
		parent := m.view(it.Parent)
		if parent == nil {
			return
		}
		wasDetached := v.parent == nil
		m.detach(v)
		if wasDetached && v.viewStyle().Animation.Active() {
			v.animationStart, _ = m.startTime()
			v.appearDur, v.appearScale = 0, false
		}
		at := len(parent.children)
		if before := m.view(it.Before); before != nil {
			for k, c := range parent.children {
				if c == before {
					at = k
					break
				}
			}
		}
		parent.children = append(parent.children[:at], append([]*view{v}, parent.children[at:]...)...)
		v.parent = parent
		if v.kind == driver.KindModal {
			m.modals = append(m.modals, v)
		}
		if m.emitOps {
			m.o.op("i", parent.id).num(float64(v.id))
			if before := m.view(it.Before); before != nil && before.parent == parent {
				m.o.num(float64(before.id))
			} else {
				m.o.null()
			}
			// Placed in its new parent's padding box, styled by its props.
			if v.framed {
				m.sendFrame(v)
			}
			m.sendStyle(v)
			if c := v.covered(); c != v.wasCovered {
				v.wasCovered = c
				m.sendPointerEvents(v)
			}
			if v.kind == driver.KindModal && len(m.outside) > 0 {
				m.sendEvents(v)
			}
		} else {
			m.dirty = true
		}
		if v.kind == driver.KindModal && !v.shown {
			v.shown = true
			m.present(v)
		}
		if tr := it.Transition(); tr != nil {
			m.appear(v, tr)
		}
	case driver.ItemRemove:
		m.detachModal(v)
		detached.Detach(&v.parent)
		if m.emitOps {
			m.o.op("r", v.id)
		} else {
			m.dirty = true
		}
	case driver.ItemDelete:
		if v.pixelImage != nil {
			m.h.imagePixels(v.id, nil, 0)
		}
		m.h.releaseView(v.id)
		if m.selecting != nil && m.selecting.Area == v.id {
			m.clearSelection()
		}
		isModal := v.kind == driver.KindModal
		delete(m.presenting, v.id)
		m.detachModal(v)
		detached.Detach(&v.parent)
		for _, c := range v.children {
			c.parent = nil
		}
		v.children = nil
		m.views[it.ID] = nil
		if m.blocking == v {
			m.blocking = nil
		}
		m.hearOutside(v, false)
		if m.focused == v {
			m.focused = nil
		}
		if m.selArea == v {
			m.selArea = nil
		}
		if m.gl != nil {
			m.gl(v, it)
		}
		if v.layoutMotion != nil {
			v.layoutMotion = nil
			delete(m.layoutMotions, v)
		}
		m.animator.Forget(v.id)
		delete(m.repaint, v.id)
		m.touches.forget(v)
		if m.emitOps {
			m.o.op("d", v.id)
		} else {
			m.dirty = true
		}
		if isModal {
			m.h.dispatch(driver.Event{Kind: driver.EventModalDismissed, ID: v.id})
		}
	case driver.ItemFrame:
		prevShown := v.displayFrame()
		wasFramed := v.framed
		v.frame, v.framed = it.Frame, true
		tr := it.Transition()
		switch {
		case tr != nil && tr.Curve == driver.LayoutSpring && !m.reduce && wasFramed:
			if v.transition != nil {
				v.transition = nil
				if m.emitOps {
					m.o.op("tr", v.id).str("")
				}
			}
			stamp, _ := m.startTime()
			if v.layoutMotion != nil {
				if it.Frame != v.layoutMotion.Target() || *tr != v.layoutMotion.Transition() {
					v.layoutMotion.Retarget(it.Frame, *tr, stamp)
				}
			} else if prevShown != it.Frame {
				lm := driver.StartLayoutMotion(prevShown, it.Frame, *tr, stamp)
				v.layoutMotion = &lm
			}
			if v.layoutMotion != nil {
				if v.layoutMotion.Done() {
					v.layoutMotion = nil
					delete(m.layoutMotions, v)
				} else {
					if m.layoutMotions == nil {
						m.layoutMotions = map[*view]struct{}{}
					}
					m.layoutMotions[v] = struct{}{}
				}
			}
		case tr == nil && it.Continues() && v.layoutMotion != nil:
			v.layoutMotion.Redirect(it.Frame)
			if v.layoutMotion.Done() {
				v.layoutMotion = nil
				delete(m.layoutMotions, v)
			}
		default:
			if v.layoutMotion != nil {
				v.layoutMotion = nil
				delete(m.layoutMotions, v)
			}
			if m.emitOps {
				switch {
				case tr != nil && tr.Curve != driver.LayoutSpring && tr.End() > 0 && !m.reduce:
					v.transition, v.transitionEnd = tr, m.wallNow().Add(tr.End())
					m.o.op("tr", v.id).str(layoutTransitionCSS(tr))
				case v.transition != nil && it.Continues() && m.wallNow().Before(v.transitionEnd):
					// CSS starts a transition over from where the view shows, so it gets the time that is left: on time, though on an easing begun anew.
					rest := driver.LayoutTransition{Curve: v.transition.Curve, Bezier: v.transition.Bezier, Duration: v.transitionEnd.Sub(m.wallNow())}
					m.o.op("tr", v.id).str(layoutTransitionCSS(&rest))
				case v.transition != nil:
					v.transition = nil
					m.o.op("tr", v.id).str("")
				}
			}
		}
		m.sendFrame(v)
		if v.displayFrame().Size != prevShown.Size {
			m.frameResized(v)
		}
	case driver.ItemViewStyle:
		old := v.border()
		oldTint := v.viewStyle().TintColor
		anim := v.viewStyle().Animation
		prev := *v.viewStyle()
		v.style = it.ViewStyle
		m.startStyleTransition(v, prev)
		m.sendStyle(v)
		if v.viewStyle().TintColor != oldTint {
			if v.pixelImage != nil {
				v.pixelTint = v.viewStyle().TintColor
				m.h.imagePixels(v.id, v.pixelImage.Source.Pixels, v.viewStyle().TintColor)
			}
			if v.image != nil {
				m.sendImage(v)
			}
		}
		if v.border() != old {
			for _, c := range v.children {
				if c.framed {
					m.sendFrame(c)
				}
			}
			if v.contentSize != (driver.Size{}) {
				m.sendContentSize(v)
			}
			if v.kind == driver.KindCanvas {
				m.paint(v)
			}
			if v.pixelImage != nil {
				m.placePixelImage(v)
			}
			if v.image != nil && v.viewStyle().TintColor != 0 && v.viewStyle().TintColor == oldTint {
				m.sendImage(v)
			}
		}
		if !v.viewStyle().Animation.Equal(anim) {
			m.keyframes(v)
		}
		if v.animated.Set != 0 {
			m.animator.Touch(v.id)
		}
	case driver.ItemViewProps:
		was := v.viewProps().PointerEvents
		v.props = it.ViewProps
		m.sendStyle(v)
		if was != v.viewProps().PointerEvents {
			for _, c := range v.children {
				m.sendStyle(c)
			}
			m.sendPointerEvents(v)
		}
		m.sendAccess(v)
		m.sendEvents(v)
	case driver.ItemAccessibilityLabel:
		v.ownProps().Label = it.Value
		m.sendAccess(v)
	case driver.ItemEvents:
		v.events = it.Events
		m.sendEvents(v)
		m.hearOutside(v, v.events.Has(driver.EventPressOutside))
	case driver.ItemOverflow:
		v.overflow, v.transformedKids = it.Frame, it.Transformed
	case driver.ItemText:
		v.text = it.Text
		v.layout, _ = it.Text.Layout.(*TextLayout)
		m.sendText(v)
	case driver.ItemInput:
		v.inputConfig = it.Input()
		v.inputDisabled = it.Input().Disabled
		v.inputReadonly = it.Input().Readonly
		v.maxLength = it.Input().MaxLength
		m.sendInput(v, it.Input())
	case driver.ItemInputValue:
		// A value the app set before the user's latest edit is stale; one
		// the field shows is not sent again, which would move the caret.
		if it.Count < v.edits || it.Value == v.value {
			return
		}
		v.value = it.Value
		v.selectedAll = false
		if m.emitOps {
			m.o.op("iv", v.id).str(it.Value)
		} else {
			m.dirty = true
		}
	case driver.ItemFocus:
		prev := m.focused
		m.focused = v
		if m.focusChanged != nil {
			if prev != nil && prev != v {
				if prev.kind == driver.KindInput {
					m.focusChanged(prev, false)
				}
				m.send(prev, driver.Event{Kind: driver.EventBlur})
			}
			m.focusChanged(v, true)
			if v.kind != driver.KindInput && prev != v {
				m.send(v, driver.Event{Kind: driver.EventFocus})
			}
			if !m.emitOps {
				m.dirty = true
			}
			break
		}
		if m.emitOps {
			m.o.op("fo", v.id).boolean(true)
			v.sentFocus = true
		} else {
			m.dirty = true
		}
	case driver.ItemBlur:
		wasFocused := m.focused == v
		if wasFocused {
			m.focused = nil
		}
		if m.focusChanged != nil {
			m.focusChanged(v, false)
			if wasFocused && v.kind != driver.KindInput {
				m.send(v, driver.Event{Kind: driver.EventBlur})
			}
			if !m.emitOps {
				m.dirty = true
			}
			break
		}
		if m.emitOps {
			m.o.op("fo", v.id).boolean(false)
			v.sentFocus = false
		} else {
			m.dirty = true
		}
	case driver.ItemSelection:
		if m.emitOps {
			m.o.op("sel", v.id).num(float64(it.Selection.Start)).num(float64(it.Selection.End))
		} else {
			m.dirty = true
		}
	case driver.ItemScrollConfig:
		v.horizontal = it.Scroll().Horizontal
		v.scroll = it.Scroll()
		refreshing := v.refreshing
		v.refreshable, v.refreshing = it.Scroll().Refreshable, it.Scroll().Refreshing
		if m.scrollChanged != nil && refreshing != v.refreshing {
			m.scrollChanged(v)
		}
		if m.emitOps {
			var cfg object
			cfg.boolean("h", it.Scroll().Horizontal).boolean("hide", it.Scroll().HideIndicator).
				boolean("rf", it.Scroll().Refreshable).boolean("rt", it.Scroll().Refreshing).
				boolean("off", it.Scroll().Behavior.NoScroll).boolean("bounce", !it.Scroll().Behavior.NoBounces).
				boolean("paging", it.Scroll().Behavior.Paging)
			m.o.op("sc", v.id).raw(cfg.bytes())
		} else {
			m.dirty = true
		}
	case driver.ItemScrollContent:
		v.contentSize = it.Size
		if m.scrollChanged != nil {
			m.scrollChanged(v)
		}
		m.sendContentSize(v)
	case driver.ItemScrollTo:
		v.applied++
		if m.scrollTo != nil {
			m.scrollTo(v, it.Point, it.Animated)
			if !m.emitOps {
				m.dirty = true
			}
			break
		}
		if m.emitOps {
			m.o.op("so", v.id).pt(it.Point.X).pt(it.Point.Y).boolean(it.Animated)
		} else {
			m.dirty = true
		}
	case driver.ItemScrollBy:
		v.applied++
		if m.scrollBy != nil {
			m.scrollBy(v, it.Point)
			if !m.emitOps {
				m.dirty = true
			}
			break
		}
		if m.emitOps {
			to := driver.Point{X: v.offset.X + it.Point.X, Y: v.offset.Y + it.Point.Y}
			m.o.op("so", v.id).pt(to.X).pt(to.Y).boolean(false)
		} else {
			m.dirty = true
		}
	case driver.ItemStickyCells:
		for _, c := range v.sticky {
			if cell := m.view(c.Cell); cell != nil && cell.shift != (driver.Point{}) {
				cell.shift = driver.Point{}
				m.animatedStyle(cell)
			}
		}
		v.sticky = it.Sticky()
		m.stick(v)
	case driver.ItemImage:
		if it.Image().Source.Pixels != nil && m.h.supportsPixelImages() {
			if v.pixelImage == nil || v.pixelImage.Source.Pixels != it.Image().Source.Pixels || v.pixelTint != v.viewStyle().TintColor {
				v.pixelTint = v.viewStyle().TintColor
				m.h.imagePixels(v.id, it.Image().Source.Pixels, v.viewStyle().TintColor)
			}
			if v.pixelImage == nil && m.emitOps {
				m.o.op("im", v.id).str("").str("").str("")
			}
			m.h.releaseView(v.id)
			v.image, v.imageNatural = nil, driver.Size{}
			v.imageGen++
			v.imageSent = false
			v.pixelImage = it.Image()
			m.placePixelImage(v)
			break
		}
		if v.pixelImage != nil {
			v.pixelImage, v.pixelCSS, v.pixelTint = nil, "", 0
			m.h.imagePixels(v.id, nil, 0)
			if m.emitOps {
				m.o.op("px", v.id).str("")
			} else {
				m.dirty = true
			}
		}
		if v.image == nil || v.image.Source.Key() != it.Image().Source.Key() {
			v.imageNatural = driver.Size{}
		}
		v.image = it.Image()
		m.sendImage(v)
	case driver.ItemVideo:
		m.setVideo(v, it.Video())
	case driver.ItemVideoSeek:
		m.seekVideo(v, it.Time)
	case driver.ItemCanvas:
		// A drawing that animates, or that replaces one liveCanvasRedraws times within liveCanvasWindow, is drawn again and again: where the host has canvas nodes it goes on one from now on (paint). One redrawn now and then, as an icon is when its color or size changes, stays a picture.
		if m.emitOps {
			if it.Drawing != nil && len(it.Drawing.Slots) > 0 {
				v.liveCanvas = true
			} else if it.Drawing != nil && v.drawing != nil && !v.liveCanvas {
				now := m.wallNow()
				if v.redraws == 0 || now.Sub(v.redrawsSince) > liveCanvasWindow {
					v.redraws, v.redrawsSince = 0, now
				}
				v.redraws++
				v.liveCanvas = v.redraws >= liveCanvasRedraws
			}
		}
		v.drawing = it.Drawing
		var slots []driver.DrawSlot
		if it.Drawing != nil {
			slots = it.Drawing.Slots
		}
		m.animator.BindCanvas(v.id, slots)
		m.paint(v)
	case driver.ItemModal:
		v.modal = it.Modal().Animation
	case driver.ItemWeb:
		if it.Web() != nil {
			m.webViewUnsupported(v, it.Web().Source)
		}
	case driver.ItemWebCommand:
		switch it.WebCommand {
		case driver.WebSnapshotPage, driver.WebFindText:
			if ev, ok := driver.NoWebAnswer(it); ok {
				m.h.dispatch(ev)
			}
		case driver.WebLoad:
			if src, ok := it.Data().(*driver.WebSource); ok && src != nil {
				m.webViewUnsupported(v, *src)
			}
		case driver.WebInjectJavaScript:
			if marker, ok := driver.WebEvaluateMarker(it.Value); ok {
				m.send(v, driver.Event{
					Kind: driver.EventMessage,
					Text: driver.WebEvaluateUnsupported(marker, noMiniProgramWebView),
				})
			}
		}
	case driver.ItemNative:
		m.send(v, driver.Event{Kind: driver.EventError, Text: noMiniProgramNative, Data: errors.ErrUnsupported})
	case driver.ItemNativeCommand:
		// Mini programs host no custom native components.
	case driver.ItemShader:
		if m.gl == nil || !m.gl(v, it) {
			m.send(v, driver.Event{Kind: driver.EventError, Text: noMiniProgramShader, Data: errors.ErrUnsupported})
		}
	case driver.ItemShaderTransition, driver.ItemShaderInput, driver.ItemGPU:
		// Mini programs have no GPU shader surface; a mini game with WebGL takes them.
		if m.gl != nil {
			m.gl(v, it)
		}
	default:
		m.h.service(it)
	}
}

func (m *mounter) webViewUnsupported(v *view, src driver.WebSource) {
	url := src.Src
	if url == "" {
		url = src.BaseURL
	}
	m.send(v, driver.Event{
		Kind:       driver.EventError,
		Text:       noMiniProgramWebView,
		Navigation: &driver.WebNavigation{URL: url},
		Data:       driver.WebFailure{Err: errors.ErrUnsupported},
	})
}

// samplingCSS is the inline CSS that scales an image with sampling, as the web's image views do: image-rendering, which the image component's inner element and the pixel canvas inherit.
func samplingCSS(sampling driver.ImageSampling) string {
	if sampling == driver.ImageSamplingNearest {
		return "image-rendering:pixelated"
	}
	return ""
}

// sendImage emits the "im" op for an encoded image view, including a CSS mask
// layer when TintColor is non-zero so opaque pixels recolor without leaking
// untinted pixels. If the image is an asset in an unloaded subpackage, it loads
// the subpackage first and emits the op (or reports the subpackage's error)
// once the load completes.
func (m *mounter) sendImage(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	c := v.image
	if c == nil {
		return
	}
	v.imageGen++
	gen := v.imageGen
	mode := "aspectFill"
	switch c.ResizeMode {
	case driver.Contain, driver.ScaleDown:
		mode = "aspectFit"
	case driver.Stretch:
		mode = "scaleToFill"
	case driver.Center:
		mode = "center"
	}
	inline := imageInlineCSS(c)
	src := ""
	if c.Source.URI != "" || len(c.Source.Data) > 0 {
		if !m.h.loadAsset(c.Source, func(err error) {
			if m.view(v.id) != v || v.image == nil || v.imageGen != gen {
				return
			}
			if err != nil {
				m.send(v, driver.Event{Kind: driver.EventError, Text: err.Error()})
				m.send(v, driver.Event{Kind: driver.EventLoadEnd})
				return
			}
			m.sendImage(v)
			m.flush()
		}) {
			if v.imageSent {
				v.imageSent = false
				m.h.releaseView(v.id)
				m.o.op("im", v.id).str("").str(mode).str(inline)
			}
			return
		}
		src = m.h.viewImageURL(v.id, c.Source)
	} else {
		m.h.releaseView(v.id)
	}
	v.imageSent = src != ""
	if v.viewStyle().TintColor != 0 && src != "" {
		maskURL := m.h.imageMaskURL(c.Source)
		if maskURL == "" {
			maskURL = src
		}
		if tintCSS := imageTintCSS(v, maskURL); tintCSS != "" {
			m.o.op("im", v.id).str(src).str(mode).str(inline).str(tintCSS)
			return
		}
	}
	m.o.op("im", v.id).str(src).str(mode).str(inline)
}

// imageLoaded records natural dimensions from <image>'s bindload, refreshes
// tinted mask sizing when needed, and dispatches EventLoad and EventLoadEnd.
func (m *mounter) imageLoaded(id driver.NodeID, width, height driver.Points) {
	v := m.view(id)
	if v == nil {
		return
	}
	if width > 0 && height > 0 {
		natural := driver.Size{Width: width, Height: height}
		if natural != v.imageNatural {
			v.imageNatural = natural
			if v.image != nil && v.viewStyle().TintColor != 0 {
				m.sendImage(v)
				m.flush()
			}
		}
	}
	m.send(v, driver.Event{Kind: driver.EventLoad, Size: driver.Size{Width: width, Height: height}})
	m.send(v, driver.Event{Kind: driver.EventLoadEnd})
}

// placePixelImage keeps the buffer at its fitted rectangle as its box changes.
func (m *mounter) placePixelImage(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	c := v.pixelImage
	natural := c.Source.Size
	if natural.Width <= 0 || natural.Height <= 0 {
		b := c.Source.Pixels.Rect
		natural = driver.Size{Width: driver.Points(b.Dx()), Height: driver.Points(b.Dy())}
	}
	border := v.border()
	size := v.displayFrame().Size
	box := driver.Size{Width: max(0, size.Width-border.Left-border.Right),
		Height: max(0, size.Height-border.Top-border.Bottom)}
	fit := c.ResizeMode.Fit(natural, box, c.Position)
	css := "left:" + webstyle.Px(fit.Origin.X) + ";top:" + webstyle.Px(fit.Origin.Y) +
		";width:" + webstyle.Px(fit.Size.Width) + ";height:" + webstyle.Px(fit.Size.Height)
	if c.BlurRadius > 0 {
		css += ";filter:blur(" + webstyle.Px(c.BlurRadius) + ")"
	}
	if s := samplingCSS(c.Sampling); s != "" {
		css += ";" + s
	}
	if css != v.pixelCSS {
		v.pixelCSS = css
		m.o.op("px", v.id).str(css)
	}
}

func (m *mounter) detachModal(v *view) {
	if v.kind != driver.KindModal {
		return
	}
	for k, modal := range m.modals {
		if modal == v {
			m.modals = append(m.modals[:k], m.modals[k+1:]...)
			break
		}
	}
}

// detach takes v out of its parent's children.
func (m *mounter) detach(v *view) {
	m.detachModal(v)
	p := v.parent
	if p == nil {
		return
	}
	for k, c := range p.children {
		if c == v {
			p.children = append(p.children[:k], p.children[k+1:]...)
			break
		}
	}
	v.parent = nil
}

// sendFrame sends v's frame in its parent's padding box, which CSS
// places absolute children in.
func (m *mounter) sendFrame(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	f := v.displayFrame()
	if p := v.parent; p != nil && v.kind != driver.KindModal {
		b := p.border()
		f.Origin.X -= b.Left
		f.Origin.Y -= b.Top
	}
	m.o.op("f", v.id).pt(f.Origin.X).pt(f.Origin.Y).pt(f.Size.Width).pt(f.Size.Height)
}

// frameResized updates size-dependent view properties when v's displayed box
// size changes (from a direct frame commit or a physics spring tick).
func (m *mounter) frameResized(v *view) {
	if v.kind == driver.KindScroll && m.scrollChanged != nil {
		m.scrollChanged(v)
	}
	// Gradients are resolved against the box.
	if e := v.viewStyle().Effects; e != nil && (len(e.Gradients) > 0 || e.Mask != nil) {
		m.sendStyle(v)
	}
	if v.kind == driver.KindCanvas {
		m.paint(v)
	}
	if v.pixelImage != nil {
		m.placePixelImage(v)
	}
	if v.image != nil && v.viewStyle().TintColor != 0 {
		m.sendImage(v)
	}
}

// stepLayoutMotions advances all active physics LayoutSpring frame motions to
// now, emitting updated frame operations and retiring settled motions.
func (m *mounter) stepLayoutMotions(now time.Duration) {
	if len(m.layoutMotions) == 0 {
		return
	}
	views := make([]*view, 0, len(m.layoutMotions))
	for v := range m.layoutMotions {
		views = append(views, v)
	}
	slices.SortFunc(views, func(a, b *view) int { return cmp.Compare(a.id, b.id) })
	for _, v := range views {
		if v.layoutMotion == nil {
			delete(m.layoutMotions, v)
			continue
		}
		prev := v.layoutMotion.Shown()
		shown, done := v.layoutMotion.StepFrame(now)
		if done {
			v.layoutMotion = nil
			delete(m.layoutMotions, v)
		}
		if shown != prev || done {
			m.sendFrame(v)
			if shown.Size != prev.Size {
				m.frameResized(v)
			}
		}
	}
}

// sendContentSize sends the size of what scroll view v scrolls over. The core's counts the border, inside which CSS scrolls.
func (m *mounter) sendContentSize(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	b := v.border()
	m.o.op("ss", v.id).pt(v.contentSize.Width - b.Left - b.Right).pt(v.contentSize.Height - b.Top - b.Bottom)
}

// startStyleTransition starts or retargets the transition the render layer's
// CSS transition runs, from the style v showed before its change.
func (m *mounter) startStyleTransition(v *view, from driver.ViewStyle) {
	// A mini game's screen painter draws no style transitions.
	if !m.emitOps {
		v.trans = nil
		return
	}
	next := *v.viewStyle()
	vt := webstyle.ViewTransition(&next)
	props := vt.Properties & driver.TransitionDrawn
	if vt.Properties == 0 && next.Transition.Properties == 0 {
		props = driver.TransitionDrawn
	}
	anim, _ := m.animator.Values(v.id)
	start, _ := m.startTime()
	v.trans = driver.StartStyleTransition(v.trans, from, next, start, props, anim)
}

func (m *mounter) sendStyle(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	if c := viewCSS(v, v.parent); c != v.css {
		v.css = c
		m.o.op("s", v.id).str(c)
	}
	m.sendHitSlop(v)
	m.sendClip(v)
}

// sendPointerEvents sends the styles in v's subtree that follow from the pointer events around them.
func (m *mounter) sendPointerEvents(v *view) {
	for _, c := range v.children {
		if v.viewProps().PointerEvents != driver.PointerEventsAuto {
			m.sendStyle(c)
		}
		m.sendPointerEvents(c)
	}
}

// sendHitSlop sends where v's hit slop takes the presses it reports, in its padding box, when it changed.
func (m *mounter) sendHitSlop(v *view) {
	if !m.emitOps {
		return
	}
	c := hitSlopCSS(v)
	if c == v.slop {
		return
	}
	v.slop = c
	if c == "" {
		m.o.op("hs", v.id).null()
	} else {
		m.o.op("hs", v.id).str(c)
	}
}

// sendClip sends the style of the element that clips v's children in its place, when v's own clip would cut its hit slop.
func (m *mounter) sendClip(v *view) {
	if !m.emitOps {
		return
	}
	c := clipWrapperCSS(v)
	if c == v.clip {
		return
	}
	v.clip = c
	if c == "" {
		m.o.op("cl", v.id).null()
	} else {
		m.o.op("cl", v.id).str(c)
	}
}

// hearOutside notes whether v listens for presses outside it: while any view does, the root and the modals follow the touches no other view reports.
func (m *mounter) hearOutside(v *view, on bool) {
	if _, was := m.outside[v]; was == on {
		return
	}
	if on {
		if m.outside == nil {
			m.outside = map[*view]struct{}{}
		}
		m.outside[v] = struct{}{}
	} else {
		delete(m.outside, v)
	}
	if on && len(m.outside) == 1 || !on && len(m.outside) == 0 {
		if root := m.view(m.root); root != nil {
			m.sendEvents(root)
		}
		for _, modal := range m.modals {
			m.sendEvents(modal)
		}
	}
}

// pressOutside reports a finger going down on hit, at the page point at, to each shown view listening for presses outside it that holds neither.
func (m *mounter) pressOutside(hit *view, at driver.Point) {
	var out []*view
	for v := range m.outside {
		if hit.within(v) || !m.shown(v) {
			continue
		}
		if p, ok := m.surfacePoint(v, at); ok && (driver.Bounds{Size: v.displayFrame().Size}).Contains(p) {
			continue
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b *view) int { return cmp.Compare(a.id, b.id) })
	for _, v := range out {
		m.send(v, driver.Event{Kind: driver.EventPressOutside, Point: at})
	}
}

// shown reports whether v is in the tree with nothing around it hidden.
func (m *mounter) shown(v *view) bool {
	for ; v != nil; v = v.parent {
		if m.shownStyle(v).Hidden {
			return false
		}
		if v.id == m.root {
			return true
		}
	}
	return false
}

// within reports whether v is w or in it.
func (v *view) within(w *view) bool {
	for ; v != nil; v = v.parent {
		if v == w {
			return true
		}
	}
	return false
}

// covered reports whether a view around v takes the touches in it from what it holds, or lets them all through.
func (v *view) covered() bool {
	for p := v.parent; p != nil; p = p.parent {
		if pe := p.viewProps().PointerEvents; pe == driver.PointerEventsNone || pe == driver.PointerEventsBoxOnly {
			return true
		}
		if p.kind == driver.KindModal {
			break
		}
	}
	return false
}

func (m *mounter) sendAccess(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	data := accessJSON(v.kind, v.viewProps(), v.accessCovered)
	s := string(data)
	if s == v.ax {
		return
	}
	v.ax = s
	if len(data) == 0 {
		m.o.op("ax", v.id).null()
		return
	}
	m.o.op("ax", v.id).raw(data)
}

// newestModal returns the last visible modal in tree order, or nil.
func (m *mounter) newestModal() *view {
	if len(m.modals) == 0 {
		return nil
	}
	root := m.view(m.root)
	if root == nil {
		return nil
	}
	var modal *view
	var find func(v *view)
	find = func(v *view) {
		if v == nil || v.viewStyle().Hidden {
			return
		}
		if v.kind == driver.KindModal {
			modal = v
		}
		for _, c := range v.children {
			find(c)
		}
	}
	find(root)
	return modal
}

// coverAccess hides the outermost views the newest visible modal covers from
// screen readers (aria-hidden) and restores those no modal covers any longer.
// Views inside or above the modal stay reachable.
func (m *mounter) coverAccess() {
	if !m.emitOps || (len(m.modals) == 0 && len(m.accessCovers) == 0) {
		return
	}
	was := m.accessCovers
	m.accessCovers = nil
	if modal := m.newestModal(); modal != nil {
		viewtree.Covered(modal, func(v *view) *view { return v.parent }, func(v *view) []*view { return v.children }, func(v *view) {
			m.accessCovers = append(m.accessCovers, v)
		})
	}
	for _, v := range was {
		v.accessCovered = false
	}
	for _, v := range m.accessCovers {
		v.accessCovered = true
		m.sendAccess(v)
	}
	for _, v := range was {
		if !v.accessCovered && m.view(v.id) == v {
			m.sendAccess(v)
		}
	}
}

// animatedStyle sends what v's animated values draw, when it changed.
func (m *mounter) animatedStyle(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	if c := animatedCSS(v); c != v.acss {
		v.acss = c
		m.o.op("a", v.id).str(c)
	}
}

func (m *mounter) sendEvents(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	ev := v.events
	if v.viewProps().PointerEvents == driver.PointerEventsNone {
		ev = 0
	}
	bits := 0
	if ev.Has(driver.EventPress) {
		bits |= touchPress
	}
	if ev.Has(driver.EventPressDown) || ev.Has(driver.EventPressUp) {
		bits |= touchPressInOut
	}
	if ev.Has(driver.EventLongPress) {
		bits |= touchLongPress
	}
	if ev.Has(driver.EventPan) || ev.Has(driver.EventPinch) || ev.Has(driver.EventRotation) ||
		ev.Has(driver.EventTouch) || m.animator.PanBound(v.id) {
		bits |= touchFollow
		// A pan that fails on vertical drags leaves them to the scroll
		// views around it; others keep the drags they start.
		pa := v.viewProps().PanActivation
		if (ev.Has(driver.EventPan) || m.animator.PanBound(v.id)) && pa.FailOffsetY == 0 && pa.ActiveOffsetX == 0 {
			bits |= touchCapture
		}
		if m.blocking == v && ev.Has(driver.EventTouch) {
			bits |= touchCapture
		}
	}
	if isSelectionTrigger(v) {
		bits |= touchLongPress | touchFollow
	}
	if m.selecting != nil && v.id == m.root {
		bits |= touchFollow
	}
	if len(m.outside) > 0 && (v.id == m.root || v.kind == driver.KindModal) {
		bits |= touchFollow
	}
	m.o.op("e", v.id).num(float64(bits))
	m.sendStyle(v)
}

// sendText sends a text's runs, in its view's padding box.
func (m *mounter) sendText(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	l := v.layout
	if l == nil {
		m.o.op("t", v.id).null()
		return
	}
	var t object
	off := v.text.Content.Origin
	b := v.border()
	t.num("x", float64(off.X-b.Left)).num("y", float64(off.Y-b.Top))
	var styles []byte
	styles = append(styles, '[')
	for k, s := range l.styles {
		if k > 0 {
			styles = append(styles, ',')
		}
		styles = appendString(styles, s)
	}
	t.raw("s", append(styles, ']'))
	hasLang := false
	for _, lang := range l.languages {
		if lang != "" {
			hasLang = true
			break
		}
	}
	if hasLang {
		langs := []byte{'['}
		for k, lang := range l.languages {
			if k > 0 {
				langs = append(langs, ',')
			}
			langs = appendString(langs, lang)
		}
		t.raw("l", append(langs, ']'))
	}
	runs := []byte{'['}
	n := 0
	for _, r := range l.runs {
		if r.text == "" {
			continue
		}
		if n > 0 {
			runs = append(runs, ',')
		}
		n++
		runs = append(runs, '[')
		runs = appendString(runs, r.text)
		for _, x := range []driver.Points{r.x, r.y, r.height} {
			runs = append(runs, ',')
			runs = appendNum(runs, float64(x))
		}
		runs = append(runs, ',')
		runs = appendNum(runs, float64(r.style))
		runs = append(runs, ']')
	}
	t.raw("r", append(runs, ']'))
	backgrounds := []byte{'['}
	for i, bg := range l.under {
		if i > 0 {
			backgrounds = append(backgrounds, ',')
		}
		backgrounds = append(backgrounds, '[')
		for k, x := range []driver.Points{bg.box.Origin.X, bg.box.Origin.Y, bg.box.Size.Width, bg.box.Size.Height} {
			if k > 0 {
				backgrounds = append(backgrounds, ',')
			}
			backgrounds = appendNum(backgrounds, float64(x))
		}
		backgrounds = append(backgrounds, ',')
		backgrounds = appendString(backgrounds, webstyle.Color(bg.color))
		backgrounds = append(backgrounds, ',')
		backgrounds = appendNum(backgrounds, float64(min(bg.radius, bg.box.Size.Width/2, bg.box.Size.Height/2)))
		backgrounds = append(backgrounds, ']')
	}
	t.raw("b", append(backgrounds, ']'))
	if s := v.text.Shadow; s.Color != 0 {
		t.str("sh", webstyle.TextShadow(s))
	}
	m.o.op("t", v.id).raw(t.bytes())
}

// sendInput configures a text field: the <input> or <textarea> the
// render layer shows in its content box.
func (m *mounter) sendInput(v *view, c *driver.InputConfig) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	var j object
	css := fontCSS(c.Style.Font) + "color:" + webstyle.Color(c.Style.Color) + ";"
	if c.Multiline && driver.KeepAllWords(c.Style.Font.Language) {
		css += "word-break:keep-all;"
	}
	if c.HideCaret {
		css += "caret-color:transparent;"
	} else if c.CaretColor != 0 {
		css += "caret-color:" + webstyle.Color(c.CaretColor) + ";"
	}
	switch c.Style.Align {
	case driver.TextAlignCenter:
		css += "text-align:center;"
	case driver.TextAlignEnd, driver.TextAlignRight:
		css += "text-align:right;"
	}
	kind := "text"
	switch c.KeyboardType {
	case driver.KeyboardNumber, driver.KeyboardPhone:
		kind = "number"
	case driver.KeyboardDecimal:
		kind = "digit"
	}
	confirm := "done"
	switch c.ReturnKey {
	case driver.ReturnKeyGo:
		confirm = "go"
	case driver.ReturnKeyNext:
		confirm = "next"
	case driver.ReturnKeySearch:
		confirm = "search"
	case driver.ReturnKeySend:
		confirm = "send"
	}
	ph := c.PlaceholderColor
	if ph == 0 {
		ph = c.Style.Color&0xffffff00 | (c.Style.Color&0xff)/2
	}
	maxLength := -1
	if c.MaxLength > 0 {
		maxLength = c.MaxLength
	}
	b := v.border()
	submit := c.Submit()
	j.str("css", css).str("ph", c.Placeholder).str("phs", "color:"+webstyle.Color(ph)+";"+fontCSS(c.Style.Font)).
		boolean("pw", c.Masked).str("type", kind).boolean("ml", c.Multiline).num("max", float64(maxLength)).
		boolean("off", c.Disabled).boolean("ro", c.Readonly).str("confirm", confirm).
		boolean("hold", submit == driver.SubmitBehaviorSubmit).
		boolean("nl", c.Multiline && submit == driver.SubmitBehaviorNewline).
		num("x", float64(c.Content.Origin.X-b.Left)).num("y", float64(c.Content.Origin.Y-b.Top)).
		num("w", float64(c.Content.Size.Width)).num("h", float64(c.Content.Size.Height))
	if c.Style.Font.Language != "" {
		j.str("lang", c.Style.Font.Language)
	}
	m.o.op("fd", v.id).raw(j.bytes())
}

// present animates a modal in as it is first inserted and schedules EventModalShown for when the entrance finishes (or at once when none runs); reduced motion fades what would slide.
func (m *mounter) present(v *view) {
	v.appearDur, v.appearScale = 0, false
	anim := v.modal
	if anim == driver.ModalSlide && m.reduce {
		anim = driver.ModalFade
	}
	switch anim {
	case driver.ModalSlide:
		if m.emitOps {
			m.o.op("ka", v.id).raw([]byte(`{"d":` + ms(driver.ModalSlide.Duration()) +
				`,"n":1,"f":[{"offset":0,"translateY":"100%","ease":"cubic-bezier(0.2,0.8,0.2,1)"},{"offset":1,"translateY":"0%"}]}`))
		} else {
			m.dirty = true
		}
	case driver.ModalFade:
		if m.emitOps {
			m.o.op("ka", v.id).raw([]byte(`{"d":` + ms(driver.ModalFade.Duration()) +
				`,"n":1,"f":[{"offset":0,"opacity":0,"ease":"ease-out"},{"offset":1,"opacity":1}]}`))
		} else {
			m.dirty = true
		}
	default:
		m.h.dispatch(driver.Event{Kind: driver.EventModalShown, ID: v.id})
		return
	}
	p := modalPresent{view: v, dur: anim.Duration()}
	if now, ok := m.startTime(); ok {
		p.started, p.end = true, now+p.dur
	}
	m.presenting[v.id] = p
	m.startTicking()
}

// appear fades a view the batch inserts in on tr, a spring over its settling time.
func (m *mounter) appear(v *view, tr *driver.LayoutTransition) {
	delay := max(tr.Delay, 0)
	dur := tr.End() - delay
	if !m.emitOps || dur <= 0 {
		return
	}
	if now, ok := m.startTime(); ok {
		v.appearStart, v.appearDur, v.appearScale = now+delay, dur, tr.Property == driver.LayoutScale
	} else {
		v.appearDur, v.appearScale = 0, false
	}
	from := `"opacity":0`
	if tr.Property == driver.LayoutScale {
		from = `"scale":[0,0]`
	}
	wait := ""
	if delay > 0 {
		// Fill 2 shows the first step during the delay.
		wait = `,"delay":` + ms(delay) + `,"fill":2`
	}
	m.o.op("ka", v.id).raw([]byte(`{"d":` + ms(dur) + `,"n":1` + wait + `,"f":[{"offset":0,` + from +
		`,"ease":"ease-out"},{"offset":1}]}`))
}

// keyframes runs v's keyframe animation in the render layer, which keeps
// it going with no work here.
func (m *mounter) keyframes(v *view) {
	v.animationStart, _ = m.startTime()
	v.appearDur, v.appearScale = 0, false
	if !m.emitOps {
		m.dirty = true
		return
	}
	a := v.viewStyle().Animation
	d, frames := a.Cycle()
	if d <= 0 || m.reduce {
		m.o.op("ka", v.id).null()
		return
	}
	var j object
	j.num("d", float64(d.Milliseconds())).num("n", float64(a.Iterations)).num("delay", float64(a.Delay.Milliseconds()))
	if a.Fill != driver.FillNone {
		// 1 keeps the last step at the end, 2 shows the first during the
		// delay, 3 both.
		j.num("fill", float64(a.Fill))
	}
	hasX := false
	for _, f := range frames {
		if f.TranslateX != 0 {
			hasX = true
			break
		}
	}
	list := []byte{'['}
	for k, f := range frames {
		if k > 0 {
			list = append(list, ',')
		}
		var o object
		o.num("offset", float64(f.Offset)).num("opacity", float64(f.Opacity)).num("scale", float64(f.Scale)).
			num("rotate", float64(f.Rotate))
		if hasX {
			o.str("translateX", formatPercent(f.TranslateX))
		}
		o.str("translateY", formatPercent(f.TranslateY))
		if f.Easing != (driver.Curve{}) {
			o.str("ease", webstyle.Easing(f.Easing))
		}
		list = append(list, o.bytes()...)
	}
	j.raw("f", append(list, ']'))
	m.o.op("ka", v.id).raw(j.bytes())
}

func ms(d time.Duration) string { return string(appendNum(nil, float64(d.Milliseconds()))) }

func formatPercent(f float32) string { return string(appendNum(nil, float64(f)*100)) + "%" }

// paint draws a canvas's drawing, with its animated arguments, inside its border. A canvas drawn once or redrawn now and then, such as an icon, is shown as a picture; one whose drawing animates or is redrawn again and again (liveCanvasRedraws) mounts a canvas node where the host has them and draws each change on it, keeping its last picture under the node until the node has drawn, so a page of icons mounts no canvas nodes and a redrawn canvas sends no pictures.
func (m *mounter) paint(v *view) {
	if !m.emitOps {
		m.dirty = true
		return
	}
	if v.drawing == nil || !v.framed {
		if v.drawing == nil {
			if v.canvasNode {
				v.canvasNode = false
				m.o.op("cn", v.id).boolean(false)
			}
			if v.picture || !m.h.supportsCanvasNodes() {
				if v.picture {
					m.h.releaseView(v.id)
				}
				v.picture = false
				m.o.op("cv", v.id).str("")
			}
		}
		return
	}
	b := v.border()
	fsize := v.displayFrame().Size
	size := driver.Size{Width: max(fsize.Width-b.Left-b.Right, 0), Height: max(fsize.Height-b.Top-b.Bottom, 0)}
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	if v.canvasNode || v.liveCanvas && m.h.supportsCanvasNodes() {
		if !v.canvasNode {
			v.canvasNode = true
			m.o.op("cn", v.id).boolean(true)
		}
		if !m.h.drawCanvas(v.id, v.drawing, m.animator.CanvasOps(v.id, v.drawing), size, v.drawing.ResolutionScale(), v.drawing.Smooth()) {
			m.repaint[v.id] = true
			return
		}
		delete(m.repaint, v.id)
		if v.picture {
			v.picture = false
			m.h.releaseView(v.id)
			m.o.op("cv", v.id).str("")
		}
		return
	}
	url := m.h.paint(v.id, v.drawing, m.animator.CanvasOps(v.id, v.drawing), size, v.drawing.ResolutionScale(), v.drawing.Smooth())
	if url == "" {
		m.repaint[v.id] = true
		return
	}
	delete(m.repaint, v.id)
	v.picture = true
	m.o.op("cv", v.id).str(url)
}

// canvasNodeReady draws canvas id on the canvas node its component has just handed the runtime, which shows nothing until then; a component mounted again, as its view moves, hands over a new one.
func (m *mounter) canvasNodeReady(id driver.NodeID) {
	if v := m.view(id); v != nil && v.kind == driver.KindCanvas && v.canvasNode {
		m.paint(v)
		m.flush()
	}
}

// repaintCanvases paints the canvases among ids again, as repaintWaiting does, with those that waited for an image: an image they drew failed and may load again.
func (m *mounter) repaintCanvases(ids map[driver.NodeID]bool) {
	for id := range ids {
		if v := m.view(id); v != nil && v.kind == driver.KindCanvas {
			m.repaint[id] = true
		}
	}
	m.repaintWaiting()
}

// repaintWaiting paints the canvases that waited for an image again.
func (m *mounter) repaintWaiting() {
	for id := range m.repaint {
		if v := m.view(id); v != nil {
			m.paint(v)
		} else {
			delete(m.repaint, id)
		}
	}
	m.flush()
}

// applyAnimated writes the animated values that changed.
func (m *mounter) applyAnimated() {
	m.animator.Changed(func(id driver.NodeID, vals driver.AnimatedValues) {
		if v := m.view(id); v != nil {
			v.animated = vals
			m.animatedStyle(v)
		}
	})
	m.animator.ChangedCanvases(func(id driver.NodeID) {
		if v := m.view(id); v != nil && v.kind == driver.KindCanvas {
			v.liveCanvas = true
			m.paint(v)
		}
	})
}

// stick moves scroll view v's sticky cells for its offset.
func (m *mounter) stick(v *view) {
	for _, c := range v.sticky {
		cell := m.view(c.Cell)
		if cell == nil {
			continue
		}
		shift := c.Shift(v.offset, v.scrollHorizontal(), 0)
		if shift != cell.shift {
			cell.shift = shift
			m.animatedStyle(cell)
		}
	}
}

// scrollHorizontal reports whether a scroll view's sticky cells move
// across: its content is wider than it and no taller.
func (v *view) scrollHorizontal() bool {
	return v.offset.X != 0 && v.offset.Y == 0
}

func (m *mounter) startTicking() {
	if !m.ticking {
		m.ticking = true
		m.h.tick()
	}
}

// requestFrame has the next frame call the engine's frame callbacks.
func (m *mounter) requestFrame() {
	m.frameWanted = true
	m.startTicking()
}

// startTime is when an animation or entrance mounted now starts, and whether it is known: the clock's time where the surface has one, else the latest frame or touch time.
func (m *mounter) startTime() (time.Duration, bool) {
	if m.clock != nil {
		return m.clock(), true
	}
	if m.hasNow || m.hasTouchNow {
		if !m.hasNow || (m.hasTouchNow && m.touchNow > m.now) {
			return m.touchNow, true
		}
		return m.now, true
	}
	return 0, false
}

// currentTime is the monotonic time now: the surface clock's where set, else the latest frame or touch time.
func (m *mounter) currentTime() time.Duration {
	if m.clock != nil {
		c := m.clock()
		if !m.hasNow || c >= m.now {
			return c
		}
		return m.now
	}
	if m.hasNow && (!m.hasTouchNow || m.now >= m.touchNow) {
		return m.now
	}
	return m.touchNow
}

// tick runs one frame at now, a monotonic time.
func (m *mounter) tick(now time.Duration) {
	m.ticking = false
	m.now, m.hasNow = now, true
	m.animator.Step(now)
	m.applyAnimated()
	m.stepLayoutMotions(now)
	if m.selecting != nil {
		m.listSelection(m.selecting)
		m.sendHandles()
	}
	m.flush()
	for id, p := range m.presenting {
		if !p.started {
			p.started, p.end = true, now+p.dur
			m.presenting[id] = p
			continue
		}
		if now >= p.end {
			delete(m.presenting, id)
			if m.view(id) == p.view {
				m.h.dispatch(driver.Event{Kind: driver.EventModalShown, ID: id})
			}
		}
	}
	if m.frameWanted {
		m.frameWanted = false
		if m.frame != nil {
			m.frame()
		}
	}
	if m.animator.Running() || m.frameWanted || len(m.presenting) > 0 || len(m.layoutMotions) > 0 {
		m.startTicking()
	}
}

// origin returns where v's top left is on the page: its frames' origins
// less the offsets of the scroll views it is in.
func (m *mounter) origin(v *view) driver.Point {
	var p driver.Point
	for c := v; c != nil; c = c.parent {
		o := c.displayFrame().Origin
		p.X += o.X + c.shift.X
		p.Y += o.Y + c.shift.Y
		if c.kind == driver.KindModal {
			break
		}
		if c.parent != nil && c.parent.kind == driver.KindScroll {
			p.X -= c.parent.offset.X
			p.Y -= c.parent.offset.Y
		}
	}
	return p
}

// pointer returns an event of kind for v at page point page.
func (m *mounter) pointer(v *view, kind driver.EventKind, page driver.Point) driver.Event {
	local, ok := m.surfacePoint(v, page)
	if !ok {
		o := m.origin(v)
		local = driver.Point{X: page.X - o.X, Y: page.Y - o.Y}
	}
	return driver.Event{Kind: kind, ID: v.id, Page: page, Count: 1, Point: local, Pointer: driver.PointerTouch}
}

// send dispatches ev for v when v is mounted and asked for its kind.
func (m *mounter) send(v *view, ev driver.Event) {
	if m.view(v.id) != v || !v.events.Has(ev.Kind) {
		return
	}
	ev.ID = v.id
	if m.animator.Gesture(&ev) {
		m.applyAnimated()
		m.flush()
		if m.animator.Running() {
			m.startTicking()
		}
	}
	m.h.dispatch(ev)
}

// press reports a tap, a long press or a press going down or up on view
// id at page point page.
func (m *mounter) press(id driver.NodeID, kind driver.EventKind, page driver.Point) {
	v := m.view(id)
	if v == nil || v.viewProps().Disabled && kind == driver.EventPress {
		return
	}
	if kind == driver.EventPress && m.selecting != nil && !m.selectionContains(page) {
		m.clearSelection()
		m.flush()
	}
	if kind == driver.EventLongPress && !v.events.Has(driver.EventLongPress) {
		if m.selectLongPress(v, page) {
			return
		}
	}
	ev := m.pointer(v, kind, page)
	if (kind == driver.EventPress || kind == driver.EventLongPress) && v.layout != nil && v.text != nil {
		// A text's links take the presses on them.
		p := driver.Point{X: ev.Point.X - v.text.Content.Origin.X, Y: ev.Point.Y - v.text.Content.Origin.Y}
		ev.Index = -1
		if c := v.layout.HitTest(p); c.Offset >= 0 {
			ev.Index = driver.UTF16Offset(v.text.Text, c.Offset)
		}
		if !driver.PressesAt(v.text.Spans, ev.Index) {
			if kind == driver.EventLongPress {
				m.selectLongPress(v, page)
			}
			return
		}
	}
	if kind == driver.EventLongPress && v.events.Has(driver.EventLongPress) && v.viewProps().TouchResponder && !v.viewProps().Disabled && len(m.touches.pointers) > 0 {
		// A view that may claim the touch as it moves on, as a text's sweep does,
		// has it from here: its claim comes from the engine after the move, by
		// when a scroll view may have taken the finger.
		if m.blockNative(v) {
			m.flush()
		}
	}
	m.send(v, ev)
}

// blockNative keeps scroll views around next and other views' pans from taking
// the active touches, or lets them go when next is nil. It reports whether the
// blocking view changed.
func (m *mounter) blockNative(next *view) bool {
	if next != nil && m.view(next.id) != next {
		next = nil
	}
	prev := m.blocking
	if prev == next {
		if next != nil {
			m.cancelOtherPans(next)
		}
		return false
	}
	m.blocking = nil
	if prev != nil {
		m.sendEvents(prev)
	}
	if next != nil {
		m.blocking = next
		m.sendEvents(next)
		m.cancelOtherPans(next)
	}
	return true
}

func (m *mounter) cancelOtherPans(owner *view) {
	for _, p := range m.touches.pointers {
		if p.pan != nil && p.pan != owner {
			if p.panState == 1 {
				m.send(p.pan, m.panEvent(p, driver.GestureCancelled))
			}
			p.pan, p.panState = nil, -1
		}
	}
}

// scrolled reports that scroll view id scrolled to offset.
func (m *mounter) scrolled(id driver.NodeID, offset driver.Point) {
	v := m.view(id)
	if v == nil {
		return
	}
	v.offset = offset
	if m.animator.Scroll(v.id, offset) {
		m.applyAnimated()
		if m.animator.Running() {
			m.startTicking()
		}
	}
	m.stick(v)
	if m.selecting != nil {
		m.listSelection(m.selecting)
		m.sendHandles()
	}
	m.flush()
	m.send(v, driver.Event{Kind: driver.EventScroll, Point: offset, Count: v.applied})
}

// scrollPhase reports a drag of scroll view id starting or ending, or
// its scrolling coming to rest.
func (m *mounter) scrollPhase(id driver.NodeID, kind driver.EventKind) {
	if v := m.view(id); v != nil {
		if kind == driver.EventScrollEnd {
			m.animator.Settle(v.id)
		}
		m.send(v, driver.Event{Kind: kind, Point: v.offset, Count: v.applied})
	}
}

// edited reports the user changing text field id's text.
func (m *mounter) edited(id driver.NodeID, text string) {
	if v := m.view(id); v != nil {
		if v.inputDisabled || v.inputReadonly {
			if m.emitOps {
				m.o.op("iv", v.id).str(v.value)
				m.flush()
			}
			return
		}
		v.edits++
		v.value = text
		m.send(v, driver.Event{Kind: driver.EventChangeText, Text: text, Count: v.edits})
	}
}

// backPressed clears the page-container guard and dispatches EventBack so the
// next ItemHistory re-arms it whenever the app still has history to pop.
func (m *mounter) backPressed() {
	m.back = false
	m.h.dispatch(driver.Event{Kind: driver.EventBack})
}

// field reports a text field's focus, blur or submit.
func (m *mounter) field(id driver.NodeID, kind driver.EventKind, text string) {
	if v := m.view(id); v != nil {
		switch kind {
		case driver.EventFocus:
			m.focused = v
		case driver.EventBlur:
			if m.focused == v {
				m.focused = nil
			}
			if v.sentFocus && m.emitOps {
				// The render layer focuses a field when its focus turns true, so it must turn false for the app to focus the field again.
				v.sentFocus = false
				m.o.op("fo", v.id).boolean(false)
				m.flush()
			}
		case driver.EventSubmitEditing:
			if v.inputDisabled {
				return
			}
			if v.inputReadonly {
				text = v.value
			}
		}
		m.send(v, driver.Event{Kind: kind, Text: text})
	}
}
