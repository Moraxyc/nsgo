//go:build windows

package windows

import (
	"runtime"
	"slices"
	"unicode"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
	"github.com/nsgo-dev/nsgo/internal/platform/menutext"
)

// The window's chrome, as NSH's Windows backend has it:
//
//   - The hidden title bar: WM_NCCALCSIZE gives the client area the window's whole height (the side and bottom resize borders stay non-client), WM_NCUAHDRAWCAPTION and WM_NCUAHDRAWFRAME return 0 so Windows never paints the system caption buttons (such as during maximize or title updates). WM_NCPAINT is left to DefWindowProc, so it paints the resize border instead of leaving the Mica backdrop there; while the window is maximized, DWM's non-client rendering is off instead, as it would draw the system caption buttons (applyBare). WM_NCHITTEST answers the top resize border, the maximize button (HTMAXBUTTON, so Windows 11 shows snap layouts) and the views that drag the window (HTCAPTION: the system moves the window, maximizes it on a double click and opens its menu on a right click; with the system's title bar too). Minimize and close answer HTCLIENT and take client mouse messages before views, so Windows neither shows classic Win32 tooltips nor draws native button hover highlights over the custom buttons. The caption buttons are drawn over the app in Windows 11's style, and their non-client hover and clicks handled here, never by DefWindowProc, which would draw Windows 95's.
//   - Full screen: a borderless window the size of its monitor.
//   - The menu bar: a Win32 menu (SetMenu), not shown while the title bar
//     is hidden or in full screen; its shortcuts are matched on key downs
//     after the app's own, the editing roles excepted, which the focused
//     field handles itself.

var (
	setWindowPos             = user32.NewProc("SetWindowPos")
	isZoomed                 = user32.NewProc("IsZoomed")
	getDpiForWindow          = user32.NewProc("GetDpiForWindow")
	getSystemMetricsForDpi   = user32.NewProc("GetSystemMetricsForDpi")
	trackMouseEvent          = user32.NewProc("TrackMouseEvent")
	getWindowPlacement       = user32.NewProc("GetWindowPlacement")
	setWindowPlacement       = user32.NewProc("SetWindowPlacement")
	monitorFromWindow        = user32.NewProc("MonitorFromWindow")
	monitorFromRect          = user32.NewProc("MonitorFromRect")
	getMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	createMenu               = user32.NewProc("CreateMenu")
	createPopupMenu          = user32.NewProc("CreatePopupMenu")
	insertMenuItemW          = user32.NewProc("InsertMenuItemW")
	setMenu                  = user32.NewProc("SetMenu")
	destroyMenu              = user32.NewProc("DestroyMenu")
	deleteMenu               = user32.NewProc("DeleteMenu")
	adjustWindowRectEx       = user32.NewProc("AdjustWindowRectEx")
	adjustWindowRectExForDpi = user32.NewProc("AdjustWindowRectExForDpi")
	drawMenuBar              = user32.NewProc("DrawMenuBar")
	dwmGetWindowAttribute    = dwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	wmClose            = 0x0010
	wmGetMinMaxInfo    = 0x0024
	wmNCCalcSize       = 0x0083
	wmNCHitTest        = 0x0084
	wmNCActivate       = 0x0086
	wmNCMouseMove      = 0x00A0
	wmNCLButtonDown    = 0x00A1
	wmNCLButtonUp      = 0x00A2
	wmNCLButtonDblClk  = 0x00A3
	wmNCUAHDrawCaption = 0x00AE
	wmNCUAHDrawFrame   = 0x00AF
	wmNCMouseHover     = 0x02A0
	wmNCMouseLeave     = 0x02A2
	wmEnterSizeMove    = 0x0231

	htClient      = 1
	htCaption     = 2
	htMinButton   = 8
	htMaxButton   = 9
	htTop         = 12
	htTopLeft     = 13
	htLeft        = 10
	htRight       = 11
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17
	htClose       = 20

	smCyFrame                        = 33
	smCxPaddedBorder                 = 92
	dwmwaNCRenderingEnabled          = 1
	dwmwaVisibleFrameBorderThickness = 37

	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	swpFrameChanged  = 0x0020
	swpNoOwnerZOrder = 0x0200

	swMaximize = 3
	swMinimize = 6
	swRestore  = 9
	swShowNA   = 8 // SW_SHOWNA: shown in its state, not activated

	wsPopup            = 0x80000000
	monitorDefaultNear = 2
	tmeLeave           = 0x02
	tmeNonClient       = 0x10

	mfGrayed     = 0x0001
	mfChecked    = 0x0008
	mfPopup      = 0x0010
	mfByPosition = 0x0400

	miimState   = 0x0001
	miimID      = 0x0002
	miimSubMenu = 0x0004
	miimString  = 0x0040
	miimFType   = 0x0100
)

// winMenuItemInfo is Win32's MENUITEMINFOW, used with InsertMenuItemW so
// MFT_RIGHTORDER and MFT_RADIOCHECK are passed through fType officially.
type winMenuItemInfo struct {
	cbSize, fMask, fType, fState, wID    uint32
	hSubMenu, hbmpChecked, hbmpUnchecked uintptr
	dwItemData, dwTypeData               uintptr
	cch                                  uint32
	hbmpItem                             uintptr
}

// The caption buttons, as internal/platform/caption lays them out.
const (
	defaultCaptionHeight     = caption.DefaultHeight
	captionButtonSize        = caption.ButtonSize
	captionButtonGap         = caption.ButtonGap
	captionMargin            = caption.Margin
	captionGlyphSize         = caption.GlyphSize
	systemCaptionButtonWidth = caption.SystemWidth
)

// captionRight is how far NSGo's default buttons reach in from the right edge.
var captionRight = caption.Right(driver.WindowControlsDefault)

type ncCalcSizeParams struct {
	Rects [3]rect
	Pos   uintptr
}

type trackMouse struct {
	Size      uint32
	Flags     uint32
	Track     uintptr
	HoverTime uint32
}

// minMaxInfo is MINMAXINFO.
type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

type windowPlacement struct {
	Length, Flags, ShowCmd uint32
	MinPosition            point
	MaxPosition            point
	NormalPosition         rect
}

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

// chrome is what the window keeps of its chrome.
type chrome struct {
	titleBar driver.TitleBarStyle
	height   driver.Points // the app's title bar height; 0 for the default
	// background is the opaque color along the top of the content, which the default title bar blends with, or 0 when the core knows none (WindowSetBackground).
	background driver.Color
	controls   driver.WindowControlsStyle
	// offset moves the caption buttons in from the right edge and down (WindowControls.Offset).
	offset driver.Point
	// noButtons is set while the app draws its own caption buttons.
	noButtons bool
	hover     uint32 // the caption button under the mouse (HT*), 0 for none
	pressed   uint32
	tracking  bool // the mouse is tracked for WM_NCMOUSELEAVE
	inactive  bool

	// constraints are the app's limits on the window.
	constraints driver.WindowConstraints

	// bareZoomed is whether DWM renders the window as a maximized one (setBareZoomed).
	bareZoomed bool

	fullScreen        bool
	fullScreenMonitor uintptr
	// fullScreenStale is set when the displays changed under a minimized full screen window, which covers its own again once restored.
	fullScreenStale bool
	savedStyle      uintptr
	savedPlace      windowPlacement

	menu    []driver.MenuEntry // nil: no menu bar, Windows' default
	bar     uintptr
	tree    []winMenuItem      // the items in bar, which own its HBITMAPs, for updating it in place
	entries []menuRef          // the commands of the bar shown last; a command's id is commandBase + its index + 1
	keys    map[string]menuRef // the menu's shortcuts
	// commandBase moves as entries change, so that the WM_COMMAND of an item since replaced, still queued, chooses nothing rather than what took its place (setEntries).
	commandBase uint32
	// menuBar says when the bar shows; with MenuBarAutoHide, revealed is
	// set while Alt alone or a key that opens a menu shows it, altAlone
	// while Alt is down with no other key, and f10 while the last system
	// key was F10 without Shift.
	menuBar                 driver.MenuBarMode
	revealed, altAlone, f10 bool
	// barExtra is how many pixels the window grew for the menu bar, so its content keeps its height (fitMenuBar).
	barExtra int32
	// menuFont is the font of a blended menu bar's labels, for menuFontDPI (menuBarFont).
	menuFont    uintptr
	menuFontDPI uint32
}

// hidden reports whether the title bar is hidden now: full screen has
// none.
func (w *window) hidden() bool {
	return w.chrome.titleBar == driver.TitleBarHidden && !w.chrome.fullScreen && !w.transparent
}

// captionHeight is the app's bar height, and at least Windows' own.
func (w *window) captionHeight() driver.Points {
	return caption.Height(w.chrome.height)
}

// titleBarArea is what the hidden title bar's window controls cover.
func (w *window) titleBarArea() driver.Edges {
	if !w.hidden() {
		return driver.Edges{}
	}
	if w.chrome.noButtons {
		return driver.Edges{Top: w.captionHeight()}
	}
	return driver.Edges{Top: w.captionHeight(), Right: w.captionRight()}
}

// captionRight is how far the caption buttons reach in from the right edge in the window's style, moved in by the app's offset.
func (w *window) captionRight() driver.Points {
	return caption.Right(w.chrome.controls) + max(w.chrome.offset.X, 0)
}

// captionLayout is the caption buttons in a bar height tall, scale turning NSGo's lengths into the unit of height, moved by the app's offset.
func captionLayout[T int32 | driver.Points](w *window, height T, scale func(driver.Points) T) caption.Geometry[T] {
	return caption.Layout(w.chrome.controls, height, scale).Inset(scale(w.chrome.offset.X), scale(w.chrome.offset.Y), height)
}

// buttons reports whether the caption buttons show: in a hidden title
// bar the app did not take them from.
func (w *window) buttons() bool { return w.hidden() && !w.chrome.noButtons }

func (w *window) zoomed() bool {
	r, _, _ := isZoomed.Call(w.hwnd)
	return r != 0
}

// frameThickness is the resize border in pixels, also what a maximized
// window hangs off its monitor by.
func (w *window) frameThickness() int32 {
	dpi, _, _ := getDpiForWindow.Call(w.hwnd)
	if dpi == 0 {
		dpi = uintptr(w.scale * 96)
	}
	frame, _, _ := getSystemMetricsForDpi.Call(smCyFrame, dpi)
	padded, _, _ := getSystemMetricsForDpi.Call(smCxPaddedBorder, dpi)
	return int32(frame) + int32(padded)
}

// topBorder is the visible border Windows 11 draws along a window's top
// edge, in pixels.
func (w *window) topBorder() int32 {
	if dwmGetWindowAttribute.Find() != nil {
		return 0
	}
	var thickness uint32
	if r, _, _ := dwmGetWindowAttribute.Call(w.hwnd, dwmwaVisibleFrameBorderThickness,
		uintptr(unsafe.Pointer(&thickness)), 4); r != 0 {
		return 0
	}
	return int32(min(thickness, 8))
}

// frameChanged has the window compute its client area again.
func (w *window) frameChanged() {
	// Whether the window is shadowless follows its title bar, full screen and transparency.
	w.applyBare()
	setWindowPos.Call(w.hwnd, 0, 0, 0, 0, 0, swpFrameChanged|swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate)
}

// openTitleBar gives a window that has not shown yet the title bar it opened with (SurfaceConfig.TitleBar), whose chrome and environment already have it: its frame follows once the engine has the window, as the sizes the frame change sends reach the engine, which a window without one would start (wmSize). A window placed by its size (placeNew) is placed again so its client area, now reaching the window's top, keeps that size; one opened at a frame keeps the frame, which is the window's outer rectangle (windowFrame). It first shows after, with its first batch (presentFirst), so the system's title bar never shows.
func (w *window) openTitleBar(placeBySize, fit bool) {
	w.frameChanged()
	w.chromeChanged()
	if placeBySize {
		w.placeNew(w.opts.Width, w.opts.Height, fit)
	}
}

// openTitleBarHeld is openTitleBar for a window waiting for its first batch (showFirst): the frame change resizes the window, which applies the engine's batches at once (resize), so a first batch arriving then shows the window only once it is placed.
func (w *window) openTitleBarHeld(placeBySize, fit bool) {
	w.showFirst.hold()
	w.openTitleBar(placeBySize, fit)
	if w.showFirst.release(w.destroying) {
		w.presentFirst()
	}
}

// chromeChanged follows a change of the title bar or full screen: the
// menu bar, the area reported to the app and the drawing.
func (w *window) chromeChanged() {
	w.showMenuBar()
	w.updateEnvironment()
	w.redrawAll()
}

// windowCommand carries out an ItemWindow.
func (w *window) windowCommand(c *driver.WindowCommand) {
	if w.primary && w.opts.PlatformMain && w.opts.Hidden && c.Action != driver.WindowDestroy {
		return
	}
	if c.Action == driver.WindowClose && !w.embedded && (!w.primary || w.opts.PlatformMain) {
		// Like the close button, this can be canceled, including before first show: only the app's answer, WindowDestroy, ends the window.
		if !w.destroying {
			w.engine.Dispatch(driver.Event{Kind: driver.EventWindowClose})
		}
		return
	}
	if w.showFirst.pending {
		// Whether it opens with the keyboard may change with it (opensForeground).
		w.post(w.reportFrameWindow)
	}
	w.showFirst.command(c.Action)
	switch c.Action {
	case driver.WindowRetireMain:
		w.showFirst.cancel()
		w.opts.Hidden, w.visible = true, false
		showWindow.Call(w.hwnd, swHide)
		w.updateEnvironment()
	case driver.WindowDestroy:
		if w.testID != 0 {
			delete(w.opts.test.windows, w.testID)
		}
		untrackLiveWindow(w.surfaceID, w)
		w.destroying = true
		w.visible = false
		w.endPopupForDestroy()
		w.cancelDialogs()
		if w.hwnd != 0 {
			destroyWindowFn(w.hwnd)
		}
	case driver.WindowSetTitleBar:
		if c.TitleBar != w.chrome.titleBar || c.Height != w.chrome.height {
			w.chrome.titleBar, w.chrome.height = c.TitleBar, c.Height
			w.frameChanged()
			w.chromeChanged()
			w.applyCaption()
		}
	case driver.WindowSetBackground:
		if c.Color != w.chrome.background {
			w.chrome.background = c.Color
			w.applyCaption()
		}
	case driver.WindowMinimize:
		w.minimize()
	case driver.WindowToggleMaximize:
		w.toggleMaximize()
	case driver.WindowSetMaximized:
		w.setMaximized(c.On)
	case driver.WindowToggleFullScreen:
		w.toggleFullScreen()
	case driver.WindowSetFullScreen:
		w.setFullScreen(c.On, c.DisplayID)
	case driver.WindowClose:
		w.cancelPanelFrame()
		w.destroying = true
		w.visible = false
		w.endPopupForDestroy()
		w.cancelDialogs()
		if w.hwnd != 0 {
			postMessageW.Call(w.hwnd, wmClose, 0, 0)
		}
	case driver.WindowShow:
		w.visible, w.focused = true, false
		if !w.parentVisible() {
			break
		}
		if w.kind == driver.SurfacePanel {
			w.anchor, w.blurTray, w.anchorBounds, w.placement, w.align = c.Anchor, c.BlurTray, c.AnchorBounds, c.Placement, c.Align
			if w.dock.Edge != driver.WindowPlaceDefault {
				if !w.placeDockedPanel() {
					break
				}
			} else {
				w.placeShownPanel()
			}
			// Placement can apply another batch through the native resize.
			if !w.visible || w.destroying || w.hwnd == 0 {
				break
			}
			w.orderFront()
		} else {
			// Without taking the focus from another app (core.Window.Show), unless it first shows maximized, which SW_SHOWMAXIMIZED activates.
			showWindow.Call(w.hwnd, w.firstShowCommand(swShowNA))
		}
	case driver.WindowHide:
		w.cancelSwapRetry()
		w.cancelPanelFrame()
		w.visible = false
		w.blurTray = 0
		showWindow.Call(w.hwnd, swHide)
	case driver.WindowSetFrame:
		w.setWindowFrame(c.Frame)
	case driver.WindowSetLevel:
		w.setLevel(c.Level)
	case driver.WindowSetWorkspaces:
		// Windows has no public API that shows a window on every virtual desktop: IVirtualDesktopManager only moves one to another, so it stays on its own, and the environment leaves CanSetWindowWorkspaces false.
	case driver.WindowOrderFront:
		w.visible, w.focused = true, false
		if !w.parentVisible() {
			break
		}
		if w.kind == driver.SurfacePanel {
			w.blurTray = c.BlurTray
			if w.dock.Edge != driver.WindowPlaceDefault {
				if !w.placeDockedPanel() {
					break
				}
			} else {
				w.placeShownPanel()
			}
			if !w.visible || w.destroying || w.hwnd == 0 {
				break
			}
		}
		w.orderFront()
	case driver.WindowSetMenuBar:
		w.setMenuBar(c.MenuBar)
	case driver.WindowSetControls:
		if c.Controls.Hidden != w.chrome.noButtons || c.Controls.Style != w.chrome.controls {
			w.chrome.noButtons = c.Controls.Hidden
			w.chrome.controls = c.Controls.Style
			w.chrome.offset = c.Controls.Offset
			w.clearCaptionState()
			w.chromeChanged()
		} else if c.Controls.Offset != w.chrome.offset {
			// A transition moves them each frame: the button under the pointer stays hovered.
			w.chrome.offset = c.Controls.Offset
			w.chromeChanged()
		}
	case driver.WindowSetMaterial:
		w.setMaterial(c.Material)
	case driver.WindowSetConstraints:
		w.setConstraints(c.Constraints)
	case driver.WindowSetPointerEvents:
		w.setPointerEvents(c.PointerEvents)
	case driver.WindowSetTransparent:
		if w.kind == driver.SurfaceWindow {
			w.setTransparent(c.On)
			w.showMenuBar()
		}
	case driver.WindowSetSkipTaskbar:
		if w.kind == driver.SurfaceWindow && !(w.primary && w.opts.Hidden) {
			w.setSkipTaskbar(c.On)
		}
	case driver.WindowSetExcludedFromCapture:
		if w.canExcludeFromCapture() {
			w.setExcludedFromCapture(c.On)
		}
	case driver.WindowSetShadow:
		if !w.embedded && w.kind == driver.SurfaceWindow && !(w.primary && w.opts.Hidden) {
			w.setShadow(c.On)
		}
	case driver.WindowFitSize:
		if w.kind == driver.SurfacePanel {
			w.fitPanel(c.Frame)
		}
	case driver.WindowSetAnchor:
		if w.kind == driver.SurfacePanel {
			w.anchor, w.anchorBounds, w.placement, w.align = 0, c.AnchorBounds, c.Placement, c.Align
			if c.Placement != driver.WindowPlaceDefault {
				w.panelFramed = false
			}
			// Moving a panel that shows changes neither the z-order nor the focus.
			if w.visible && w.placement != driver.WindowPlaceDefault {
				w.panelFrameSerial++
				w.placeBeside(w.anchorBounds, w.placement, w.align)
			}
		}
	}
}

// constrained returns style with the frame and the buttons the window's constraints leave: a transparent window's popup has no frame to resize by (frameStyle).
func (w *window) constrained(style uintptr) uintptr {
	if w.transparent {
		return w.frameStyle(style)
	}
	return constrainedStyle(style, w.chrome.constraints)
}

// constrainedStyle returns style with the frame and the buttons c leaves.
func constrainedStyle(style uintptr, c driver.WindowConstraints) uintptr {
	style |= wsThickFrame | wsMinimizeBox | wsMaximizeBox
	if c.NoResize {
		style &^= wsThickFrame
	}
	if c.NoMinimize {
		style &^= wsMinimizeBox
	}
	if c.NoMaximize {
		style &^= wsMaximizeBox
	}
	return style
}

// setConstraints limits the window and moves it into its new sizes; in
// full screen they wait for the style it goes back to.
func (w *window) setConstraints(c driver.WindowConstraints) {
	w.chrome.constraints = c
	w.clearCaptionState()
	if w.chrome.fullScreen {
		w.chrome.savedStyle = w.constrained(w.chrome.savedStyle)
		return
	}
	style, _, _ := getWindowLongPtrW.Call(w.hwnd, gwlStyle)
	setWindowLongPtrW.Call(w.hwnd, gwlStyle, w.constrained(style))
	w.frameChanged()
	w.redrawAll()
	if w.zoomed() || isIconicWindow(w.hwnd) {
		return
	}
	var outer, client rect
	getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&outer)))
	getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
	shown := w.point(client.Right, client.Bottom)
	size := driver.Size{Width: shown.X, Height: shown.Y}
	if fit := c.Clamp(size); fit != size {
		setWindowPos.Call(w.hwnd, 0, 0, 0,
			uintptr(outer.Right-outer.Left-client.Right+w.px(fit.Width)),
			uintptr(outer.Bottom-outer.Top-client.Bottom+w.px(fit.Height)),
			swpNoMove|swpNoZOrder|swpNoActivate)
	}
}

// minMaxInfo answers WM_GETMINMAXINFO: the constraints' content sizes
// with what the frame takes. Windows also holds SetWindowPos to these
// sizes, so full screen goes without them, and a minimized window has
// no client area to measure.
func (w *window) minMaxInfo(lParam uintptr) {
	c := &w.chrome.constraints
	if w.chrome.fullScreen || isIconicWindow(w.hwnd) {
		return
	}
	info := *(**minMaxInfo)(unsafe.Pointer(&lParam)) // the message's, valid while it is handled
	var outer, client rect
	getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&outer)))
	getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
	frameX, frameY := outer.Right-outer.Left-client.Right, outer.Bottom-outer.Top-client.Bottom
	if c.MinWidth > 0 {
		info.MinTrackSize.X = w.px(c.MinWidth) + frameX
	}
	if c.MinHeight > 0 {
		info.MinTrackSize.Y = w.px(c.MinHeight) + frameY
	}
	if c.MaxWidth > 0 {
		info.MaxTrackSize.X = w.px(c.MaxWidth) + frameX
		info.MaxSize.X = min(info.MaxSize.X, info.MaxTrackSize.X)
	}
	if c.MaxHeight > 0 {
		info.MaxTrackSize.Y = w.px(c.MaxHeight) + frameY
		info.MaxSize.Y = min(info.MaxSize.Y, info.MaxTrackSize.Y)
	}
}

func (w *window) minimize() {
	if !w.chrome.constraints.NoMinimize {
		w.maximizeFirst = false
		w.cancelPanelFrame()
		w.showFirst.cancel()
		showWindow.Call(w.hwnd, swMinimize)
	}
}

// restoreZoomed readies a maximized window to restore: DWM renders it as a restored window before the change begins, so it animates (setBareZoomed).
func (w *window) restoreZoomed() {
	if w.zoomed() {
		w.setBareZoomed(false)
	}
}

func (w *window) toggleMaximize() {
	if w.chrome.fullScreen {
		return
	}
	if w.maximizeFirst {
		// Not shown yet, and reported maximized: it shows at its size instead.
		w.maximizeFirst = false
		w.updateEnvironment()
		return
	}
	if w.zoomed() {
		w.cancelPanelFrame()
		w.showFirst.cancel()
		w.visible = true
		w.restoreZoomed()
		showWindow.Call(w.hwnd, swRestore)
	} else if !w.chrome.constraints.NoMaximize {
		w.cancelPanelFrame()
		w.showFirst.cancel()
		w.visible = true
		showWindow.Call(w.hwnd, swMaximize)
	}
}

// setMaximized maximizes the window, or restores it, unless it already is so. A window that does not show and is not maximized only takes it as it next shows (firstShowCommand), as one opened maximized does, rather than showing now at its size first; the environment reports it at once.
func (w *window) setMaximized(on bool) {
	if w.chrome.fullScreen || w.hwnd == 0 {
		return
	}
	if shown, _, _ := isWindowVisible.Call(w.hwnd); shown == 0 && !w.zoomed() {
		w.maximizeFirst = on && !w.chrome.constraints.NoMaximize
		w.updateEnvironment()
		return
	}
	if w.zoomed() != on {
		w.toggleMaximize()
	}
}

// canGoFullScreen reports whether F11 and the menu's full screen item act on the window: one of the app's own (CanFullScreen: not a panel, an embedded view or the hidden main window) that shows and is not minimized, or one in full screen that shows, which can always come back.
func (w *window) canGoFullScreen() bool {
	if w.hwnd == 0 || w.destroying || w.kind != driver.SurfaceWindow || w.embedded || w.primary && w.opts.Hidden {
		return false
	}
	if shown, _, _ := isWindowVisible.Call(w.hwnd); shown == 0 {
		return false
	}
	return w.chrome.fullScreen || !isIconicWindow(w.hwnd)
}

// toggleFullScreen makes the window a borderless one covering its
// monitor, or puts it back as it was.
func (w *window) toggleFullScreen() {
	w.setFullScreen(!w.chrome.fullScreen, "")
}

func (w *window) setFullScreen(on bool, displayID string) {
	c := &w.chrome
	if on {
		monitor, _, _ := monitorFromWindow.Call(w.hwnd, monitorDefaultNear)
		if displayID != "" {
			monitor = 0
			for _, display := range monitorLayout() {
				if display.display.ID == displayID {
					monitor = display.monitor
					break
				}
			}
		}
		if monitor == 0 || c.fullScreen && (displayID == "" || c.fullScreenMonitor == monitor) {
			return
		}
		if _, ok := monitorBounds(monitor); !ok {
			return
		}
		w.cancelPanelFrame()
		if !c.fullScreen {
			c.savedPlace = windowPlacement{}
			c.savedPlace.Length = uint32(unsafe.Sizeof(c.savedPlace))
			if ok, _, _ := getWindowPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&c.savedPlace))); ok == 0 {
				return
			}
			c.savedStyle, _, _ = getWindowLongPtrW.Call(w.hwnd, gwlStyle)
			c.fullScreen = true
			w.showMenuBar()
			setWindowLongPtrW.Call(w.hwnd, gwlStyle, c.savedStyle&^wsOverlappedWindow|wsPopup)
		}
		w.coverMonitor(monitor)
	} else {
		if !c.fullScreen {
			return
		}
		w.cancelPanelFrame()
		c.fullScreen, c.fullScreenMonitor, c.fullScreenStale = false, 0, false
		setWindowLongPtrW.Call(w.hwnd, gwlStyle, c.savedStyle)
		w.showMenuBar()
		setWindowPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&c.savedPlace)))
		setWindowPos.Call(w.hwnd, 0, 0, 0, 0, 0,
			swpNoMove|swpNoSize|swpNoZOrder|swpNoOwnerZOrder|swpNoActivate|swpFrameChanged)
	}
	if w.engine != nil {
		w.chromeChanged()
	}
}

// monitorBounds returns a monitor's rectangle in the virtual desktop's pixels.
func monitorBounds(monitor uintptr) (rect, bool) {
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	r, _, _ := getMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&mi)))
	return mi.Monitor, r != 0
}

// coverMonitor has a full screen window cover monitor, whatever size Windows suggests as the move changes its DPI (wmDPIChanged).
func (w *window) coverMonitor(monitor uintptr) {
	m, ok := monitorBounds(monitor)
	if !ok {
		return
	}
	w.chrome.fullScreenMonitor = monitor
	placing := w.placing
	w.placing = true
	setWindowPos.Call(w.hwnd, 0, uintptr(m.Left), uintptr(m.Top), uintptr(m.Right-m.Left), uintptr(m.Bottom-m.Top),
		swpNoOwnerZOrder|swpFrameChanged)
	w.placing = placing
}

// displayChanged has a full screen window cover the monitor it is on again, whose resolution, scale or place changed, or which it was moved to.
func (w *window) displayChanged() {
	c := &w.chrome
	if !c.fullScreen {
		return
	}
	if c.fullScreenStale = isIconicWindow(w.hwnd); c.fullScreenStale {
		return
	}
	monitor, _, _ := monitorFromWindow.Call(w.hwnd, monitorDefaultNear)
	if m, ok := monitorBounds(monitor); ok {
		var at rect
		if getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&at))); at != m || monitor != c.fullScreenMonitor {
			w.coverMonitor(monitor)
		}
	}
}

// ncCalcSize answers WM_NCCALCSIZE with the title bar hidden: the client
// area reaches the window's top.
func (w *window) ncCalcSize(wParam, lParam uintptr) (uintptr, bool) {
	if wParam == 0 || !w.hidden() {
		return 0, false
	}
	if zoomed := w.zoomed(); zoomed && !w.chrome.bareZoomed {
		// Maximizing: DWM's non-client rendering goes off once the change and its animation have begun.
		postMessageW.Call(w.hwnd, wmBareZoomed, 0, 0)
	} else if !zoomed && !isIconicWindow(w.hwnd) {
		// Restored without restoreZoomed, such as by dragging the window off its maximized place.
		w.setBareZoomed(false)
	}
	if w.shadowless() && !w.zoomed() {
		// The proposed window rectangle is the client area: no non-client frame for DefWindowProc to paint once DWM no longer does.
		return 0, true
	}
	params := *(**ncCalcSizeParams)(unsafe.Pointer(&lParam)) // the message's, valid while it is handled
	top := params.Rects[0].Top
	defWindowProcW.Call(w.hwnd, wmNCCalcSize, wParam, lParam)
	// A maximized window hangs off its monitor by its resize border;
	// another one's top row would be under Windows 11's border.
	if w.zoomed() {
		params.Rects[0].Top = top + w.frameThickness()
	} else {
		params.Rects[0].Top = top + w.topBorder()
	}
	return 0, true
}

// captionAt returns the caption button at p (client points), as its hit
// test code, or 0.
func (w *window) captionAt(p driver.Point) uint32 {
	if !w.buttons() {
		return 0
	}
	var client rect
	getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
	g := captionLayout(w, w.captionHeight(), func(p driver.Points) driver.Points { return p })
	code := captionCode(g.At(p.X, p.Y, w.point(client.Right, 0).X))
	if !w.captionEnabled(code) {
		return 0
	}
	return code
}

// captionCode is b's hit test code, 0 for none.
func captionCode(b caption.Button) uint32 {
	switch b {
	case caption.Minimize:
		return htMinButton
	case caption.Maximize:
		return htMaxButton
	case caption.Close:
		return htClose
	}
	return 0
}

// captionButton is the button of hit test code, None for another code.
func captionButton(code uint32) caption.Button {
	switch code {
	case htMinButton:
		return caption.Minimize
	case htMaxButton:
		return caption.Maximize
	case htClose:
		return caption.Close
	}
	return caption.None
}

// captionEnabled reports whether the app's constraints leave the caption
// button code.
func (w *window) captionEnabled(code uint32) bool {
	return caption.Enabled(captionButton(code), w.chrome.constraints)
}

// ncHitTest answers WM_NCHITTEST: the hidden title bar's resize border
// and caption buttons, and the views that drag the window.
func (w *window) ncHitTest(lParam uintptr) uintptr {
	def, _, _ := defWindowProcW.Call(w.hwnd, wmNCHitTest, 0, lParam)
	if def != htClient {
		return def
	}
	at := point{int32(int16(lParam & 0xffff)), int32(int16(lParam >> 16 & 0xffff))}
	screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&at)))
	p := w.point(at.X, at.Y)
	if w.hidden() {
		border := w.frameThickness()
		resizable := !w.zoomed() && !w.chrome.constraints.NoResize
		if resizable && at.Y < border {
			var client rect
			getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
			switch {
			case at.X < border*2:
				return htTopLeft
			case at.X >= client.Right-border*2:
				return htTopRight
			}
			return htTop
		}
		// A shadowless window's client covers its side and bottom resize borders too.
		if resizable && w.shadowless() {
			var client rect
			getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
			if code := edgeHit(at, client, border); code != 0 {
				return code
			}
		}
		if code := w.captionAt(p); code != 0 {
			if code == htMaxButton {
				return uintptr(code)
			}
			return htClient
		}
	}
	if w.windowDragAt(p) {
		return htCaption
	}
	return htClient
}

// edgeHit returns the side or bottom resize edge a client point at is within border pixels of, in a client area of size client, or 0.
func edgeHit(at point, client rect, border int32) uintptr {
	left, right, bottom := at.X < border, at.X >= client.Right-border, at.Y >= client.Bottom-border
	switch {
	case bottom && at.X < border*2:
		return htBottomLeft
	case bottom && at.X >= client.Right-border*2:
		return htBottomRight
	case bottom:
		return htBottom
	case left:
		return htLeft
	case right:
		return htRight
	}
	return 0
}

func isButton(code uint32) bool { return code == htMinButton || code == htMaxButton || code == htClose }

// clientCaptionButton reports whether code is handled on client mouse messages
// rather than returned as a non-client button from WM_NCHITTEST.
func clientCaptionButton(code uint32) bool { return code == htMinButton || code == htClose }

func (w *window) setHover(code uint32) {
	if w.chrome.hover != code {
		w.chrome.hover = code
		w.redrawAll()
	}
}

func (w *window) clearCaptionState() {
	if clientCaptionButton(w.chrome.pressed) {
		if cap, _, _ := getCapture.Call(); cap == w.hwnd {
			releaseCapture.Call()
		}
	}
	w.chrome.hover, w.chrome.pressed = 0, 0
}

func (w *window) invokeCaptionButton(code uint32) {
	switch code {
	case htMinButton:
		w.setHover(0)
		w.minimize()
	case htMaxButton:
		w.toggleMaximize()
	case htClose:
		postMessageW.Call(w.hwnd, wmClose, 0, 0)
	}
}

// captionButtonUnderCursor reports whether the cursor is over a client-handled
// caption button (or one is pressed), so WM_SETCURSOR keeps the arrow cursor.
func (w *window) captionButtonUnderCursor() bool {
	if w.embedded || !w.buttons() {
		return false
	}
	if clientCaptionButton(w.chrome.pressed) {
		return true
	}
	var at point
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&at))); ok == 0 {
		return false
	}
	if ok, _, _ := screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&at))); ok == 0 {
		return false
	}
	return clientCaptionButton(w.captionAt(w.point(at.X, at.Y)))
}

// captionMouse handles client mouse messages for the minimize and close caption
// buttons before views or hosted content see them, reporting whether it took
// the message.
func (w *window) captionMouse(message uint32, lParam uintptr) bool {
	if w.embedded || !w.buttons() {
		return false
	}
	c := &w.chrome
	held := clientCaptionButton(c.pressed)
	if !held {
		if w.rawWeb != nil || w.barVideo != nil || w.barDrag != nil || w.selecting != nil || w.pan != nil ||
			(w.textSelection != nil && w.textSelection.Dragging) {
			return false
		}
		if cap, _, _ := getCapture.Call(); cap == w.hwnd {
			return false
		}
	}
	x, y := int16(lParam&0xffff), int16(lParam>>16&0xffff)
	code := w.captionAt(w.point(int32(x), int32(y)))
	if !clientCaptionButton(code) {
		code = 0
	}
	switch message {
	case wmMouseMove:
		if !held && code == 0 {
			return false
		}
		if !w.tracking {
			w.tracking = true
			t := trackMouse{Flags: tmeLeave, Track: w.hwnd}
			t.Size = uint32(unsafe.Sizeof(t))
			trackMouseEvent.Call(uintptr(unsafe.Pointer(&t)))
		}
		if w.pointerIn {
			w.pointerIn = false
			w.hoverViews()
			if wh := webViews.Load(); wh != nil {
				wh.mouseLeft(w)
			}
			if w.barDrag == nil {
				w.hoverBars(driver.Point{X: -1, Y: -1})
			}
		}
		if held {
			if code == c.pressed {
				w.setHover(code)
			} else {
				w.setHover(0)
			}
		} else {
			w.setHover(code)
		}
		return true
	case wmLButtonDown, wmLButtonDblClk:
		if code == 0 {
			return false
		}
		w.hideMenuBar()
		w.pressOutside(int32(x), int32(y))
		c.pressed = code
		w.setHover(code)
		setCapture.Call(w.hwnd)
		w.redrawAll()
		return true
	case wmLButtonUp:
		if !held {
			return code != 0
		}
		pressed := c.pressed
		c.pressed = 0
		if cap, _, _ := getCapture.Call(); cap == w.hwnd {
			releaseCapture.Call()
		}
		if code == pressed {
			w.invokeCaptionButton(pressed)
		} else {
			w.setHover(code)
		}
		w.redrawAll()
		return true
	case wmRButtonDown, wmRButtonUp, wmMButtonDown, wmMButtonUp, wmXButtonDown, wmXButtonUp:
		return held || code != 0
	}
	return false
}

// trackNonClientLeave asks to hear when the pointer leaves the non-client area, once until it does.
func (w *window) trackNonClientLeave() {
	if w.chrome.tracking {
		return
	}
	w.chrome.tracking = true
	t := trackMouse{Flags: tmeLeave | tmeNonClient, Track: w.hwnd}
	t.Size = uint32(unsafe.Sizeof(t))
	trackMouseEvent.Call(uintptr(unsafe.Pointer(&t)))
}

// ncMouse handles the non-client mouse messages over the caption
// buttons, reporting whether it took the message.
func (w *window) ncMouse(message uint32, wParam uintptr) bool {
	c := &w.chrome
	code := uint32(wParam)
	switch message {
	case wmNCMouseMove:
		w.trackNonClientLeave()
		if isButton(code) && w.hidden() {
			w.setHover(code)
			return true
		}
		w.setHover(0)
	case wmNCMouseHover:
		if isButton(code) && w.hidden() {
			return true
		}
	case wmNCMouseLeave:
		c.tracking = false
		if !clientCaptionButton(c.pressed) {
			c.pressed = 0
		}
		if !clientCaptionButton(c.hover) {
			w.setHover(0)
		}
		if w.hidden() {
			return true
		}
	case wmNCLButtonDown, wmNCLButtonDblClk:
		if isButton(code) && w.hidden() {
			c.pressed = code
			w.redrawAll()
			return true
		}
	case wmNCLButtonUp:
		if isButton(code) && w.hidden() {
			pressed := c.pressed
			c.pressed = 0
			if pressed == code {
				w.invokeCaptionButton(code)
			}
			w.redrawAll()
			return true
		}
	}
	return false
}

// ncActivate handles WM_NCACTIVATE: the caption buttons dim in an
// inactive window, and with the title bar hidden the default handling
// must not paint the old caption over the app (lParam -1).
func (w *window) ncActivate(wParam, lParam uintptr) uintptr {
	w.chrome.inactive = wParam == 0
	w.redrawAll()
	if w.hidden() {
		lParam = ^uintptr(0)
	}
	r, _, _ := defWindowProcW.Call(w.hwnd, wmNCActivate, wParam, lParam)
	w.paintMenuBarBottomBorder()
	return r
}

// drawCaptionButtons draws the caption buttons over the app, with the title bar hidden, at the right of a client area width pixels wide: NSGo's rounded squares in the middle of the bar, or with WindowControlsSystem Windows 11's full-height rectangles flush with the edge and its Segoe Fluent Icons glyphs (drawCaptionSymbol), the close one red under the pointer, all moved by the app's offset (captionLayout). It draws in pixels, so the glyphs' lines fall on whole ones.
func (p *painter) drawCaptionButtons(width int32) {
	w := p.w
	if !w.buttons() {
		return
	}
	// In the topmost layer, above web views.
	p.realize()
	p.setTransform(scaling(1/w.scale, 1/w.scale))
	c := &w.chrome
	dark := w.shownDark()
	g := captionLayout(w, w.px(w.captionHeight()), w.px)
	button, buttonHeight, top := g.Width, g.Height, g.Top
	glyph := w.px(captionGlyphSize)
	stroke := float32(max(w.px(1), 1))
	system := c.controls == driver.WindowControlsSystem
	radius := float32(0)
	if !system {
		radius = float32(w.px(8))
	}
	for i, b := range caption.Buttons {
		code := captionCode(b)
		x := g.Left(i, width)
		r := rect{x, top, x + button, top + buttonHeight}
		hovered := c.hover == code
		pressed := hovered && c.pressed == code
		bg := caption.Background(b, c.controls, hovered, pressed, dark)
		p.fillRounded(rectF{float32(r.Left), float32(r.Top), float32(r.Right), float32(r.Bottom)}, radius, bg)
		fg := caption.Foreground(b, hovered, w.captionEnabled(code), c.inactive, dark)
		if system && p.drawCaptionSymbol(r, systemCaptionGlyph(code, w.zoomed()), glyph, fg) {
			continue
		}
		left, glyphTop := float32(r.Left+(button-glyph)/2), float32(top+(buttonHeight-glyph)/2)
		if code == htMinButton && !system {
			// NSGo's minus sits a little low, as its glyph reads; Windows
			// 11's ChromeMinimize is centered.
			glyphTop += float32(w.px(2))
		}
		size := float32(glyph)
		// box strokes a square's outline inside the pixels from x, y.
		box := func(x, y, side float32) {
			line := rectF{x + stroke/2, y + stroke/2, x + side - stroke/2, y + side - stroke/2}
			p.dc.callF(rtDrawRectangle, 0b100, uintptr(unsafe.Pointer(&line)), p.solid(fg).ptr(), f32(stroke), 0)
		}
		switch {
		case code == htMinButton:
			mid := glyphTop + size/2
			p.fillRect(rectF{left, mid, left + size, mid + stroke}, fg)
		case code == htMaxButton && w.zoomed():
			// Restore: a square with another behind it.
			o := float32(max(w.px(2), 2))
			box(left, glyphTop+o, size-o)
			p.fillRect(rectF{left + o, glyphTop, left + size, glyphTop + stroke}, fg)
			p.fillRect(rectF{left + size - stroke, glyphTop, left + size, glyphTop + size - o}, fg)
			p.fillRect(rectF{left + o, glyphTop, left + o + stroke, glyphTop + o}, fg)
			p.fillRect(rectF{left + size - o, glyphTop + size - o - stroke, left + size, glyphTop + size - o}, fg)
		case code == htMaxButton:
			box(left, glyphTop, size)
		default:
			cross := p.pathGeometry(d2dFillAlternate, func(sink *comObject) {
				for _, l := range [2][2]pointF{{{left, glyphTop}, {left + size, glyphTop + size}}, {{left + size, glyphTop}, {left, glyphTop + size}}} {
					sink.callPoint(sinkBeginFigure, l[0].x, l[0].y, d2dFigureHollow)
					sink.call(sinkAddLines, uintptr(unsafe.Pointer(&l[1])), 1)
					sink.call(sinkEndFigure, d2dFigureOpen)
				}
			})
			if cross != nil {
				p.dc.callF(rtDrawGeometry, 0b100, cross.ptr(), p.solid(fg).ptr(), f32(stroke), 0)
				cross.release()
			}
		}
	}
}

// windowDragAt reports whether a press at p (client points) drags the
// window, as core.Tree.WindowDragAt decides: the nearest view around it
// that sets WindowDrag, unless a view nearer than it takes presses.
func (w *window) windowDragAt(p driver.Point) bool {
	if w.kind == driver.SurfacePanel && !w.floating {
		return false
	}
	root := w.view(w.root)
	if root == nil {
		return false
	}
	for v := pick(root, p); v != nil; v = v.parent {
		switch v.viewProps().WindowDrag {
		case driver.WindowDragOn:
			return true
		case driver.WindowDragOff:
			return false
		}
		if driver.TakesPress(v.kind, v.events, v.viewProps()) {
			return false
		}
	}
	return false
}

// setMenu replaces the application menu; nil is Windows' default, none.
func (w *window) setMenu(entries []driver.MenuEntry) {
	w.chrome.menu = entries
	w.chrome.keys = map[string]menuRef{}
	w.menuKeys(entries)
	w.showMenuBar()
}

// shortcutOf returns e's shortcut, its role's when it has none.
func shortcutOf(e *driver.MenuEntry) string {
	return driver.MenuShortcutKey(*e, false)
}

// menuKeys gathers the shortcuts of entries' items, skipping editing roles
// without OnSelect (ID == 0), whose keys the focused field handles itself.
func (w *window) menuKeys(entries []driver.MenuEntry) {
	for i := range entries {
		e := &entries[i]
		switch {
		case e.Separator, e.Disabled, driver.MenuRoleUnsupported(e.Role, driver.OSWindows, speakAvailable()):
		case len(e.Items) > 0:
			w.menuKeys(e.Items)
		default:
			if k := shortcutOf(e); k != "" && (!e.Role.EditsText() || e.ID != 0) {
				if _, taken := w.chrome.keys[k]; !taken {
					w.chrome.keys[k] = menuRef{e.ID, e.Role, e.NotInText}
				}
			}
		}
	}
}

// menuPopups reports whether the window shows its application menu as a popup, having one and a hidden title bar, which Windows draws no menu bar in, full screen or not. A hidden root offers no menu, as in showMenuBar.
func (w *window) menuPopups() bool {
	c := &w.chrome
	return c.menu != nil && c.titleBar == driver.TitleBarHidden && !(w.primary && w.opts.Hidden)
}

// popupApplicationMenu shows entries of the application menu as a popup from the window's top leading corner, where a menu bar's menus drop from, with its first item selected, as the keys that open it open a bar's menu. It replaces a context menu tracking, as popupMenu does.
func (w *window) popupApplicationMenu(entries []driver.MenuEntry) {
	if !w.modalAlive() {
		return
	}
	var at driver.Point
	if w.rtl {
		var client rect
		getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
		at = w.point(client.Right, 0)
	}
	if w.popupTracking {
		endMenuFn()
	}
	w.popups = append(w.popups, popupRequest{entries: entries, at: at, keyboard: true})
	modalPostMessageFn(w.hwnd, wmPopup, 0, 0)
}

// menuChar takes the character of Alt with a key (WM_SYSCHAR) in a window whose menu pops up: the top-level menu it is the mnemonic of opens, or a command there is chosen, as a menu bar's would. It reports whether one was; DefWindowProc keeps the others, such as Alt+Space's window menu. WM_SYSCHAR is the keyboard layout's character, so a label in any script matches.
func (w *window) menuChar(char uintptr) bool {
	if !w.menuPopups() {
		return false
	}
	e := w.mnemonicEntry(char)
	if e == nil {
		return false
	}
	if len(e.Items) > 0 {
		w.popupApplicationMenu(e.Items)
	} else if !w.menuEntryDisabled(e) {
		w.chooseMenu(menuRef{e.ID, e.Role, e.NotInText})
	}
	return true
}

// mnemonicEntry returns the first top-level entry of the application menu that char, pressed with Alt, is the mnemonic of, or nil.
func (w *window) mnemonicEntry(char uintptr) *driver.MenuEntry {
	key := unicode.ToLower(rune(char))
	for i := range w.chrome.menu {
		e := &w.chrome.menu[i]
		if !e.Separator && !e.Disabled && !driver.MenuRoleUnsupported(e.Role, driver.OSWindows, speakAvailable()) && menutext.Mnemonic(menutext.Label(w.language, e, "")) == key {
			return e
		}
	}
	return nil
}

// showMenuBar shows the application menu as the window's menu bar, unless the title bar is hidden, the window is in full screen or transparent, the bar hides until Alt shows it or the window is a hidden root. A bar already shown is updated in place, so setting the menu again (such as checking an item) neither flickers the bar nor closes a menu the user has open.
func (w *window) showMenuBar() {
	defer w.fitMenuBar()
	c := &w.chrome
	shown := c.menuBar == driver.MenuBarShown || c.revealed
	// A hidden root only ever shows as an app-modal alert's window (showAlertWindow), which must not offer the app's menus while the alert waits.
	hiddenRoot := w.primary && w.opts.Hidden
	if c.menu == nil || c.titleBar == driver.TitleBarHidden || c.fullScreen || !shown || hiddenRoot || w.transparent {
		if c.bar == 0 {
			return
		}
		// entries stay: Windows queues the WM_COMMAND of an item chosen before it sends WM_EXITMENULOOP, which hides the bar, so the command comes after.
		setMenu.Call(w.hwnd, 0)
		destroyMenu.Call(c.bar)
		w.freeMenuBitmaps()
		c.bar = 0
		drawMenuBar.Call(w.hwnd)
		return
	}
	var refs []menuRef
	next := buildWinMenuTreeValidated(c.menu, w.language, w.menuTypeFlags(), speakAvailable(), w.menuIconLook(), &refs, w.validateEditingMenuRole)
	c.setEntries(refs, next)
	ops := win32MenuOps{w}
	if c.bar != 0 {
		changed := syncWinMenu(ops, c.bar, c.tree, next)
		c.tree = next
		if changed {
			drawMenuBar.Call(w.hwnd)
		}
		return
	}
	bar, _, _ := createMenu.Call()
	if bar == 0 {
		return
	}
	syncWinMenu(ops, bar, nil, next)
	c.bar, c.tree = bar, next
	setMenu.Call(w.hwnd, bar)
	drawMenuBar.Call(w.hwnd)
}

// maxMenuCommand bounds a command's id, which WM_COMMAND carries in 16 bits.
const maxMenuCommand = 0xffff

// setEntries makes refs the bar's commands and numbers tree's items, which buildWinMenuTree numbered from 1, after commandBase. Changed commands take ids past those before them, starting over once they run out, long after a message with a first id has been read.
func (c *chrome) setEntries(refs []menuRef, tree []winMenuItem) {
	if !slices.Equal(refs, c.entries) {
		c.commandBase += uint32(len(c.entries))
		if c.commandBase+uint32(len(refs)) > maxMenuCommand {
			c.commandBase = 0
		}
		c.entries = refs
	}
	var items []*winMenuItem
	trayMenuCommands(tree, &items)
	for _, it := range items {
		it.commandID += c.commandBase
	}
}

// fitMenuBar keeps the content the size the app asked for as the menu bar attaches, changes height or goes: the window grows by the bar's height and shrinks back without it, its top left staying put. A bar Alt reveals with MenuBarAutoHide shows over the content instead, as it soon hides again. A maximized, minimized or full-screen window keeps its size, and so does the extra it already has.
func (w *window) fitMenuBar() {
	c := &w.chrome
	target := int32(0)
	if c.bar != 0 && c.menuBar == driver.MenuBarShown {
		target = w.menuBarHeight()
	}
	if target == c.barExtra || c.fullScreen || w.zoomed() || isIconicWindow(w.hwnd) {
		return
	}
	var outer rect
	getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&outer)))
	height := outer.Bottom - outer.Top + target - c.barExtra
	c.barExtra = target
	setWindowPos.Call(w.hwnd, 0, 0, 0, uintptr(outer.Right-outer.Left), uintptr(height), swpNoMove|swpNoZOrder|swpNoActivate)
}

// menuBarHeight is how many pixels the menu bar takes from the client area, all its rows: how much taller the window's frame is than the frame its style has without a menu.
func (w *window) menuBarHeight() int32 {
	var outer, client rect
	getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&outer)))
	getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
	style, _, _ := getWindowLongPtrW.Call(w.hwnd, gwlStyle)
	ex, _, _ := getWindowLongPtrW.Call(w.hwnd, gwlExStyle)
	var frame rect
	if adjustWindowRectExForDpi.Find() == nil {
		dpi, _, _ := getDpiForWindow.Call(w.hwnd)
		adjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&frame)), style, 0, ex, dpi)
	} else {
		adjustWindowRectEx.Call(uintptr(unsafe.Pointer(&frame)), style, 0, ex)
	}
	return max(outer.Bottom-outer.Top-client.Bottom-(frame.Bottom-frame.Top), 0)
}

// menuIconLook is what the menu's icons' pixels depend on besides the icons: their size at the window's DPI and the appearance a template icon is tinted for.
func (w *window) menuIconLook() winMenuIconLook {
	return winMenuIconLook{size: w.menuIconSize(), dark: w.shownDark()}
}

// win32MenuOps applies menu sync operations to a window's HMENUs.
type win32MenuOps struct{ w *window }

func (win32MenuOps) createPopup() uintptr {
	sub, _, _ := createPopupMenu.Call()
	return sub
}

func (win32MenuOps) insertItem(menu uintptr, pos uint32, it *winMenuItem) {
	mi := winMenuItemInfo{
		cbSize: uint32(unsafe.Sizeof(winMenuItemInfo{})),
		fMask:  miimFType,
		fType:  it.fType,
	}
	var title *uint16
	if it.kind != winMenuSeparator {
		title = wide(it.label)
		mi.fMask |= miimState | miimString
		mi.fState = it.fState
		mi.dwTypeData = uintptr(unsafe.Pointer(title))
		if it.kind == winMenuSubmenu {
			mi.fMask |= miimSubMenu
			mi.hSubMenu = it.handle
		} else {
			mi.fMask |= miimID
			mi.wID = it.commandID
		}
		if it.bitmap != 0 {
			mi.fMask |= miimBitmap
			mi.hbmpItem = it.bitmap
		}
	}
	insertMenuItemW.Call(menu, uintptr(pos), 1, uintptr(unsafe.Pointer(&mi)))
	runtime.KeepAlive(title)
}

func (win32MenuOps) updateItem(menu uintptr, pos uint32, next *winMenuItem, diff winMenuDiff) {
	mi := winMenuItemInfo{cbSize: uint32(unsafe.Sizeof(winMenuItemInfo{}))}
	if diff.fTypeChanged {
		mi.fMask |= miimFType
		mi.fType = next.fType
	}
	if diff.fStateChanged {
		mi.fMask |= miimState
		mi.fState = next.fState
	}
	if diff.idChanged {
		mi.fMask |= miimID
		mi.wID = next.commandID
	}
	var title *uint16
	if diff.labelChanged {
		title = wide(next.label)
		mi.fMask |= miimString
		mi.dwTypeData = uintptr(unsafe.Pointer(title))
	}
	if diff.iconChanged {
		mi.fMask |= miimBitmap
		mi.hbmpItem = next.bitmap
	}
	if mi.fMask != 0 {
		setMenuItemInfoW.Call(menu, uintptr(pos), 1, uintptr(unsafe.Pointer(&mi)))
		runtime.KeepAlive(title)
	}
}

func (win32MenuOps) deleteItem(menu uintptr, pos uint32) {
	deleteMenu.Call(menu, uintptr(pos), mfByPosition)
}

func (o win32MenuOps) iconBitmap(icon driver.MenuIcon) uintptr {
	if fn, ok := winMenuIcons.Get(); ok {
		return fn(o.w, icon, o.w != nil && o.w.shownDark())
	}
	return 0
}

func (win32MenuOps) freeBitmap(bitmap uintptr) { deleteObject.Call(bitmap) }

// menuTypeFlags are the MFT_* flags of every item of a menu: right to left in
// an app laid out so, whatever the system's direction.
func (w *window) menuTypeFlags() uint32 {
	if w.rtl {
		return mfString | mfRightOrder
	}
	return mfString
}

// insertSeparator appends a separator to menu at position pos.
func insertSeparator(menu uintptr, pos uint32) {
	mi := winMenuItemInfo{
		cbSize: uint32(unsafe.Sizeof(winMenuItemInfo{})),
		fMask:  miimFType,
		fType:  mfSeparator,
	}
	insertMenuItemW.Call(menu, uintptr(pos), 1, uintptr(unsafe.Pointer(&mi)))
}

// insertMenuItem appends a labeled item or submenu to menu at position pos.
func insertMenuItem(menu uintptr, pos uint32, fType, fState, id uint32, sub uintptr, label string) {
	title := wide(label)
	mi := winMenuItemInfo{
		cbSize:     uint32(unsafe.Sizeof(winMenuItemInfo{})),
		fMask:      miimFType | miimState | miimString,
		fType:      fType,
		fState:     fState,
		dwTypeData: uintptr(unsafe.Pointer(title)),
	}
	if sub != 0 {
		mi.fMask |= miimSubMenu
		mi.hSubMenu = sub
	} else {
		mi.fMask |= miimID
		mi.wID = id
	}
	insertMenuItemW.Call(menu, uintptr(pos), 1, uintptr(unsafe.Pointer(&mi)))
	runtime.KeepAlive(title)
}

// popupFlags are TrackPopupMenuEx's flags of a context menu, which opens
// leftward in an app laid out right to left.
func (w *window) popupFlags() uintptr {
	if w.rtl {
		return tpmReturnCmd | tpmRightButton | tpmLayoutRTL | tpmRightAlign
	}
	return tpmReturnCmd | tpmRightButton
}

// appendMenuTo appends entries to menu, numbering their commands by their index in refs plus one, records the HBITMAPs it creates in bitmaps, and returns how many items it appended. A separator goes between items only, so the roles Windows leaves out leave no separator at either end, and a submenu left with no items is left out too (buildWinMenuTree).
func (w *window) appendMenuTo(menu uintptr, entries []driver.MenuEntry, refs *[]menuRef, bitmaps *[]uintptr) int {
	tree := buildWinMenuTreeValidated(entries, w.language, w.menuTypeFlags(), speakAvailable(), w.menuIconLook(), refs, w.validateEditingMenuRole)
	syncWinMenu(win32MenuOps{w}, menu, nil, tree)
	if w != nil {
		w.popupHMenu, w.popupTree = menu, tree
	}
	if bitmaps != nil {
		*bitmaps = appendWinMenuBitmaps(*bitmaps, tree)
	}
	return len(tree)
}

// appendWinMenuBitmaps appends the HBITMAPs items and their submenus hold to bitmaps.
func appendWinMenuBitmaps(bitmaps []uintptr, items []winMenuItem) []uintptr {
	for i := range items {
		if items[i].bitmap != 0 {
			bitmaps = append(bitmaps, items[i].bitmap)
		}
		bitmaps = appendWinMenuBitmaps(bitmaps, items[i].children)
	}
	return bitmaps
}

// menuCommand handles a WM_COMMAND from the menu bar.
func (w *window) menuCommand(command uint16) {
	if i := int(command) - int(w.chrome.commandBase) - 1; i >= 0 && i < len(w.chrome.entries) {
		w.chooseMenu(w.chrome.entries[i])
	}
}

// lookupMenuShortcut finds the application menu item with shortcut key and the window whose menu it is in: w's own, else, in a window the app opened, the app's own surface's, which is every such window's opener.
func (w *window) lookupMenuShortcut(key string) (ref menuRef, owner *window, ok bool) {
	if ref, ok := w.chrome.keys[key]; ok {
		return ref, w, true
	}
	if opener := w.menuOpener(); opener != nil {
		if ref, ok := opener.chrome.keys[key]; ok {
			return ref, opener, true
		}
	}
	return menuRef{}, nil, false
}

// menuOpener returns the window whose menu's shortcuts w falls back to, nil for the app's own surface and once that one closes.
func (w *window) menuOpener() *window {
	if opener := w.appWindow(); opener != w && !opener.destroying && !opener.destroyed {
		return opener
	}
	return nil
}

// menuShortcut chooses the item with shortcut key, reporting whether
// there is one.
func (w *window) menuShortcut(key string) bool {
	ref, owner, ok := w.lookupMenuShortcut(key)
	if ok && (ref.notInText || ref.role.EditsText()) && w.editing() {
		return false // the field's or the page's key
	}
	if ok && ref.id == 0 && ref.role == driver.MenuToggleFullScreen && !w.canGoFullScreen() {
		return false // the app's key, in a window that cannot go full screen
	}
	if ok {
		w.chooseMenuOf(owner, ref)
	}
	return ok
}

// chooseMenu carries out an item of w's own menu (chooseMenuOf).
func (w *window) chooseMenu(ref menuRef) { w.chooseMenuOf(w, ref) }

// chooseMenuOf carries out an item's role on w and tells the app about it through owner, the window whose menu it is in. An editing role tells the app only when neither the focused field, the focused page nor the text selection takes it.
func (w *window) chooseMenuOf(owner *window, ref menuRef) {
	if ref.id != 0 && !ref.role.EditsText() && ref.role != driver.MenuPasteAndMatchStyle {
		owner.engine.Dispatch(driver.Event{Kind: driver.EventMenu, Count: ref.id})
		return
	}
	edited := false
	switch ref.role {
	case driver.MenuQuit:
		w.requestQuit()
	case driver.MenuClose:
		postMessageW.Call(w.hwnd, wmClose, 0, 0)
	case driver.MenuMinimize:
		w.minimize()
	case driver.MenuZoom:
		w.toggleMaximize()
	case driver.MenuToggleFullScreen:
		if w.canGoFullScreen() {
			w.toggleFullScreen()
		}
	case driver.MenuUndo, driver.MenuRedo, driver.MenuCut, driver.MenuCopy, driver.MenuPaste, driver.MenuPasteAndMatchStyle, driver.MenuDelete, driver.MenuSelectAll:
		edited = w.menuEdit(ref.role, ref.id != 0)
	case driver.MenuStartSpeaking:
		w.speakMenu(true)
	case driver.MenuStopSpeaking:
		w.speakMenu(false)
	}
	if ref.id != 0 && !edited {
		owner.engine.Dispatch(driver.Event{Kind: driver.EventMenu, Count: ref.id})
	}
}

// menuEdit carries out an editing role with the focused field's own keys, else the focused page's editing command, else, for an item with no OnSelect of its own (fallback), with the app's key binding for its shortcut, else on the text selection (Copy and Select All), reporting whether one of them took it. A focused field takes every editing role, even one it has nothing to do for.
func (w *window) menuEdit(role driver.MenuRole, fallback bool) bool {
	in := w.focusedField()
	switch {
	case in == nil:
		if wh := webViews.Load(); wh != nil && wh.edit(w, role) {
			return true
		}
		if !fallback && w.editMenuBinding(role, true) {
			return true
		}
		return w.selectionEdit(role)
	case role == driver.MenuPasteAndMatchStyle:
		if in.editable() {
			w.paste(in)
		}
	case role == driver.MenuDelete:
		// Delete removes the selection alone, as the field's context menu does; with none it would remove the character after the caret.
		if in.model.hasSelection() {
			w.editKey(vkDelete, false, false, false)
		}
	default:
		vk := map[driver.MenuRole]uintptr{driver.MenuUndo: 'Z', driver.MenuRedo: 'Y', driver.MenuCut: 'X',
			driver.MenuCopy: 'C', driver.MenuPaste: 'V', driver.MenuSelectAll: 'A'}[role]
		w.editKey(vk, true, false, false)
	}
	return true
}
