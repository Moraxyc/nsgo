//go:build windows

package windows

import (
	"bytes"
	"image/png"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

// Windows notification-area icons are owned by the shell. The shell sends
// their button messages back to the window through trayCallbackMessage.
// Custom PNGs become private HICONs; the executable's icon is a shared
// fallback and is therefore never destroyed here.
//
// The icons use NOTIFYICON_VERSION_4: the callback's LOWORD(lParam) is the event and HIWORD(lParam) the icon's ID, and a click arrives both as its raw button message and as NIN_SELECT or WM_CONTEXTMENU, of which only the latter count; a middle click has only its button-up. When Explorer starts again it broadcasts TaskbarCreated, and the icons are added again.

var (
	shellNotifyIcon        = shell32.NewProc("Shell_NotifyIconW")
	shellNotifyIconGetRect = shell32.NewProc("Shell_NotifyIconGetRect")
	registerWindowMessageW = user32.NewProc("RegisterWindowMessageW")
)

// taskbarCreated is the message Explorer broadcasts as it creates the taskbar, after it started again.
var taskbarCreated = func() uint32 {
	m, _, _ := registerWindowMessageW.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	return uint32(m)
}()

const (
	nimAdd            = 0x00000000
	nimModify         = 0x00000001
	nimDelete         = 0x00000002
	nimSetVersion     = 0x00000004
	nifMessage        = 0x00000001
	nifIcon           = 0x00000002
	nifTip            = 0x00000004
	nifShowTip        = 0x00000080 // the standard tooltip, which version 4 otherwise suppresses
	notifyIconVersion = 4

	trayCallbackMessage = 0x8000 + 9
	wmNull              = 0x0000
	ninSelect           = 0x0400
	ninKeySelect        = 0x0401
)

// notifyIconData is NOTIFYICONDATAW. The fields after Tip are retained so
// cbSize matches the current Win32 structure on both 32- and 64-bit Windows.
type notifyIconData struct {
	Size        uint32
	Hwnd        uintptr
	ID          uint32
	Flags       uint32
	Callback    uint32
	Icon        uintptr
	Tip         [128]uint16
	State       uint32
	StateMask   uint32
	Info        [256]uint16
	Version     uint32
	InfoTitle   [64]uint16
	InfoFlags   uint32
	Guid        guid
	BalloonIcon uintptr
}

// notifyIconIdentifier identifies an icon for Shell_NotifyIconGetRect.
type notifyIconIdentifier struct {
	Size uint32
	Hwnd uintptr
	ID   uint32
	Guid guid
}

type trayIcon struct {
	cfg     driver.TrayConfig
	icon    uintptr
	private bool
	added   bool
	// unseen is whether the app was told the icon cannot be seen, as the shell refused to add it while it has no notification area.
	unseen bool
	// drawn says icon comes from the attached view and wins over the PNG fallback.
	drawn bool
	// blurred is when a panel shown from it hid as it lost the focus to a press on the icon: the click that press ends does not show it again.
	blurred time.Time
}

// blurClick is how long after a panel hid on blur the icon's next click is the one that hid it.
const blurClick = 2 * time.Second

func (w *window) applyTray(cfg driver.TrayConfig) {
	tr := w.trays[cfg.ID]
	if cfg.Removed {
		if tr != nil {
			w.removeTray(tr)
		}
		return
	}
	if tr == nil {
		tr = &trayIcon{}
		w.trays[cfg.ID] = tr
	}
	oldCfg, oldIcon, oldPrivate, oldDrawn := tr.cfg, tr.icon, tr.private, tr.drawn
	tr.cfg = cfg
	reused := cfg.View != 0 && cfg.View == oldCfg.View && tr.drawn
	if !reused {
		tr.icon, tr.private = trayHICON(cfg.Icon)
		tr.drawn = false
	}
	data := w.trayData(cfg, tr.icon)
	if tr.icon != 0 {
		data.Flags |= nifIcon
	}
	data.Size = uint32(unsafe.Sizeof(data))
	op := nimModify
	if !tr.added {
		op = nimAdd
	}
	if ok, _, _ := shellNotifyIcon.Call(uintptr(op), uintptr(unsafe.Pointer(&data))); ok == 0 {
		if tr.private && !reused {
			destroyIcon.Call(tr.icon)
		}
		if op == nimAdd {
			// Kept, to add again with its next change or once the taskbar exists (TaskbarCreated): the shell has no notification area before Explorer starts.
			if !reused {
				if oldPrivate && oldIcon != 0 {
					destroyIcon.Call(oldIcon)
				}
				tr.icon, tr.private = 0, false
			}
			w.reportTrayUnseen(tr, true)
			return
		}
		if !reused {
			tr.cfg, tr.icon, tr.private, tr.drawn = oldCfg, oldIcon, oldPrivate, oldDrawn
		}
		return
	}
	if oldPrivate && oldIcon != 0 && !reused {
		destroyIcon.Call(oldIcon)
	}
	if op == nimAdd {
		tr.added = true
		w.reportTrayUnseen(tr, false)
		version := data
		version.Version = notifyIconVersion
		version.Size = uint32(unsafe.Sizeof(version))
		shellNotifyIcon.Call(uintptr(nimSetVersion), uintptr(unsafe.Pointer(&version)))
	}
}

// reportTrayUnseen tells the app whether the icon cannot be seen, when that changed.
func (w *window) reportTrayUnseen(tr *trayIcon, unseen bool) {
	if tr.unseen == unseen || w.engine == nil {
		return
	}
	tr.unseen = unseen
	w.engine.Dispatch(driver.Event{Kind: driver.EventTrayVisible, Count: tr.cfg.ID, Finished: !unseen})
}

func (w *window) trayData(cfg driver.TrayConfig, icon uintptr) notifyIconData {
	d := notifyIconData{Hwnd: w.hwnd, ID: cfg.ID, Callback: trayCallbackMessage, Icon: icon}
	d.Flags = nifMessage | nifTip | nifShowTip
	copyUTF16Terminated(d.Tip[:], cfg.Tooltip)
	return d
}

func (w *window) removeTray(tr *trayIcon) {
	w.trayRemoved(tr.cfg.ID)
	d := w.trayData(tr.cfg, tr.icon)
	d.Size = uint32(unsafe.Sizeof(d))
	if tr.added {
		shellNotifyIcon.Call(uintptr(nimDelete), uintptr(unsafe.Pointer(&d)))
	}
	if tr.private && tr.icon != 0 {
		destroyIcon.Call(tr.icon)
	}
	tr.added = false
	delete(w.trays, tr.cfg.ID)
}

func (w *window) removeTrays() {
	for _, tr := range w.trays {
		w.removeTray(tr)
	}
	if w.menuOwner != 0 {
		destroyWindow.Call(w.menuOwner)
		w.menuOwner = 0
	}
}

// trayRect returns the notification area's screen rectangle. The shell can
// fail this call while Explorer is restarting or before the icon is visible.
func (w *window) trayRect(id uint32) (rect, bool) {
	root := w
	if root.hostWindow != nil {
		root = root.hostWindow
	}
	tr := root.trays[id]
	if tr == nil || !tr.added || root.hwnd == 0 {
		return rect{}, false
	}
	identifier := notifyIconIdentifier{Size: uint32(unsafe.Sizeof(notifyIconIdentifier{})), Hwnd: root.hwnd, ID: id}
	var bounds rect
	if hr, _, _ := shellNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&identifier)), uintptr(unsafe.Pointer(&bounds))); hr == 0 && !bounds.empty() {
		return bounds, true
	}
	return rect{}, false
}

// trayMenuOwner returns the hidden window that owns the icons' menus: the root window when it is hidden, else one made for them.
func (w *window) trayMenuOwner() uintptr {
	if w.primary && w.opts.Hidden {
		return w.hwnd
	}
	if w.menuOwner == 0 {
		// Of the class Run registered, as openSurface's windows; no window state, so its messages go to DefWindowProc.
		instance, _, _ := getModuleHandleW.Call(0)
		w.menuOwner, _, _ = createWindowExW.Call(wsExToolWindow, uintptr(unsafe.Pointer(wide("NsgoWindow"))), 0, wsPopup,
			0, 0, 0, 0, 0, 0, instance, 0)
		if w.menuOwner == 0 {
			return w.hwnd
		}
	}
	return w.menuOwner
}

// readdTrays adds the icons again after Explorer started again, which forgot them.
func (w *window) readdTrays() {
	for _, tr := range w.trays {
		tr.added = false
		w.applyTray(tr.cfg)
	}
}

// panelBlurred notes that a panel shown from icon id hid as it lost the focus. A press on the icon takes the focus before the shell reports the click it ends, which must not show the panel again; a press elsewhere is not marked, unless the shell does not say where the icon is.
func (w *window) panelBlurred(id uint32) {
	tr := w.trays[id]
	if tr == nil {
		return
	}
	if r, ok := w.trayRect(id); ok {
		var at point
		getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
		if at.X < r.Left || at.X >= r.Right || at.Y < r.Top || at.Y >= r.Bottom {
			return
		}
	}
	tr.blurred = time.Now()
}

// trayEvent decodes a version 4 callback: the icon's ID and the button, 0 for the primary, of a click; ok is false for what is not a click, the raw button messages that come before NIN_SELECT and WM_CONTEXTMENU among them.
func trayEvent(lParam uintptr) (id uint32, index int, ok bool) {
	id = uint32(lParam>>16) & 0xffff
	switch uint32(lParam) & 0xffff {
	case ninSelect, ninKeySelect, wmMButtonUp:
		return id, 0, true
	case wmContextMenu:
		return id, 1, true
	}
	return 0, 0, false
}

func (w *window) trayMessage(lParam uintptr) {
	id, index, ok := trayEvent(lParam)
	if !ok || w.engine == nil {
		return
	}
	tr := w.trays[id]
	if tr == nil {
		return
	}
	if !tr.blurred.IsZero() {
		// The next click is the one the press that hid the panel ends, whatever its button: it spends the mark, and only a primary one is dropped, so a right-click that hid the panel does not swallow the primary click after it.
		blurred := time.Since(tr.blurred) < blurClick
		tr.blurred = time.Time{}
		if blurred && index == 0 {
			return
		}
	}
	var bounds any
	if r, ok := w.trayRect(id); ok {
		monitor, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&r)), monitorDefaultNear)
		for _, p := range monitorLayout() {
			if p.monitor == monitor {
				bounds = driver.Bounds{Origin: p.point(r.Left, r.Top), Size: driver.Size{
					Width: driver.Points(float64(r.Right-r.Left) / p.scale), Height: driver.Points(float64(r.Bottom-r.Top) / p.scale)}}
				break
			}
		}
	}
	w.engine.Dispatch(driver.Event{Kind: driver.EventTray, Count: id, Index: index, Data: bounds})
}

func trayHICON(data []byte) (uintptr, bool) {
	if len(data) > 0 {
		if icon := iconFromPNG(data); icon != 0 {
			return icon, true
		}
	}
	instance, _, _ := getModuleHandleW.Call(0)
	const appIcon = 1
	icon, _, _ := loadIconW.Call(instance, appIcon)
	return icon, false
}

func iconFromPNG(data []byte) uintptr {
	// Gate on the header first, as imagedecode's still path does: png.Decode
	// allocates w*h*4 for a header-only PNG before it refuses the pixels.
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > imagedecode.MaxBitmapPixels {
		return 0
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Empty() {
		return 0
	}
	img = exif.Upright(img, data)
	const size = 32
	pix := make([]byte, size*size*4)
	b := img.Bounds()
	for y := range size {
		sy := b.Min.Y + y*b.Dy()/size
		for x := range size {
			sx := b.Min.X + x*b.Dx()/size
			r, g, bl, a := img.At(sx, sy).RGBA()
			i := (y*size + x) * 4
			pix[i] = byte(bl / 0x100)
			pix[i+1] = byte(g / 0x100)
			pix[i+2] = byte(r / 0x100)
			pix[i+3] = byte(a / 0x100)
		}
	}
	return iconFromPixels(pix, size, size)
}

// iconFromPixels copies premultiplied BGRA pixels into a private HICON.
func iconFromPixels(pix []byte, width, height int) uintptr {
	if width <= 0 || height <= 0 || width*height > maxOffscreenPixels || len(pix) != width*height*4 {
		return 0
	}
	bi := bitmapInfo{Width: int32(width), Height: -int32(height), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi)) - 4
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		return 0
	}
	defer deleteDC.Call(dc)
	var bits unsafe.Pointer
	dib, _, _ := createDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return 0
	}
	defer deleteObject.Call(dib)
	copy(unsafe.Slice((*byte)(bits), len(pix)), pix)
	mask, _, _ := createBitmap.Call(uintptr(width), uintptr(height), 1, 1, 0)
	if mask == 0 {
		return 0
	}
	defer deleteObject.Call(mask)
	info := iconInfo{Icon: 1, Mask: mask, Color: dib}
	icon, _, _ := createIconIndirect.Call(uintptr(unsafe.Pointer(&info)))
	return icon
}
