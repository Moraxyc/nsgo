//go:build windows

package windows

// Windowless RichEdit (msftedit.dll) hosting via ITextServices2 and ITextHost2, drawn into the view's Direct2D device context with TxDrawD2D.
//
// Editing, multi-level undo/redo, native OS spell checking (IMF_SPELLCHECKING), password masking (TXTBIT_USEPASSWORD), selection, word breaks, and TSF/IMM32 input methods run through Windows' own RichEdit engine, without creating a child HWND so the input clips, transforms, and layers with the rest of the view tree. On architectures or environments where msftedit.dll or ITextServices2 is unavailable (such as 32-bit x86, where ITextHost uses __thiscall, or unit tests without a window), textInput falls back to editModel + DirectWrite.

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
)

var (
	msftedit                 = syscall.NewLazyDLL("msftedit.dll")
	createTextServicesProc   = msftedit.NewProc("CreateTextServices")
	shutdownTextServicesProc = msftedit.NewProc("ShutdownTextServices")

	coIncrementMTAUsage = ole32.NewProc("CoIncrementMTAUsage")
	resolveLocaleName   = kernel32.NewProc("ResolveLocaleName")
	localeNameToLCID    = kernel32.NewProc("LocaleNameToLCID")

	richEditGetDC       = user32.NewProc("GetDC")
	richEditReleaseDC   = user32.NewProc("ReleaseDC")
	richEditGetSysColor = user32.NewProc("GetSysColor")
	sysStringLen        = oleaut32.NewProc("SysStringLen")

	iidTextServices  = parseGUID(iidTextServicesStr)
	iidTextServices2 = parseGUID(iidTextServices2Str)
	iidTextHost      = parseGUID(iidTextHostStr)
	iidTextHost2     = parseGUID(iidTextHost2Str)
	iidTextDocument  = parseGUID(iidTextDocumentStr)
)

// richEditTimerBase is the first Win32 timer ID reserved on a window for RichEdit's TxSetTimer callbacks (window's own timers use 1..5).
const richEditTimerBase uintptr = 0x1000

// richEditTimerEntry maps a window timer ID back to a RichEdit host and its internal timer ID.
type richEditTimerEntry struct {
	in     *textInput
	richID uintptr
}

// richEditAvailable reports whether this process can host 64-bit windowless RichEdit via msftedit.dll's CreateTextServices. On 32-bit x86, ITextHost and ITextServices use __thiscall (this in ECX), so 32-bit falls back cleanly.
// Once msftedit.dll loads, it also holds a process-lifetime COM MTA usage
// cookie via CoIncrementMTAUsage so the last COM apartment ending cannot unload
// DLLs backing RichEdit's process-wide COM objects (such as its spell checker).
var (
	richEditAvailableOnce sync.Once
	richEditAvailableVal  bool
	richEditMTACookie     uintptr
)

func richEditAvailable() bool {
	richEditAvailableOnce.Do(func() {
		richEditAvailableVal = func() bool {
			if unsafe.Sizeof(uintptr(0)) != 8 {
				return false
			}
			if createTextServicesProc.Find() != nil {
				return false
			}
			if coIncrementMTAUsage.Find() == nil {
				if hr, _, _ := coIncrementMTAUsage.Call(uintptr(unsafe.Pointer(&richEditMTACookie))); failed(hr) {
					logging.Warnf("windows: COM may unload RichEdit's components: %#08x", uint32(hr))
				}
			}
			return true
		}()
	})
	return richEditAvailableVal
}

const localeCustomUnspecified uint32 = 0x1000

// localeToLCID maps a BCP 47 language tag (such as "zh-CN" or "ja") to a
// concrete Win32 LCID for RichEdit's CHARFORMAT2W.lcid, resolving neutral tags
// first so RichEdit receives a specific LCID rather than
// LOCALE_CUSTOM_UNSPECIFIED.
func localeToLCID(lang string) uint32 {
	if lang == "" {
		return 0
	}
	w := wide(lang)
	var resolved [85]uint16
	var lcid uintptr
	if resolveLocaleName.Find() == nil {
		if n, _, _ := resolveLocaleName.Call(uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&resolved[0])), uintptr(len(resolved))); n > 0 {
			lcid, _, _ = localeNameToLCID.Call(uintptr(unsafe.Pointer(&resolved[0])), 0)
		}
	}
	if lcid == 0 && localeNameToLCID.Find() == nil {
		lcid, _, _ = localeNameToLCID.Call(uintptr(unsafe.Pointer(w)), 0)
	}
	id := uint32(lcid)
	if id == 0 || id == localeCustomUnspecified {
		return 0
	}
	return id
}

// richEditHost implements ITextHost and ITextHost2 for one textInput. Its first field MUST be vtbl so its address is a valid COM interface pointer.
type richEditHost struct {
	vtbl *[th2VtblSize]uintptr
	refs atomic.Int32
	pin  runtime.Pinner

	in  *textInput
	unk *comObject // IUnknown returned by CreateTextServices
	ts2 *comObject // ITextServices2 queried from unk

	cf    charFormat2W
	pf    paraFormat2
	rich  bool // whether the editor is in rich text mode (richEditRich), which it keeps
	plain plainTextCallback
	lcid  uint32

	width, height float32 // content box size in DIPs
	yOffset       float32 // vertical alignment offset in DIPs (richEditYOffset)
	line0Top      float32 // unscrolled top of line 0 reported by RichEdit's EM_POSFROMCHAR(0), in DIPs
	line0TopValid bool
	clientBottom  int32 // last reported clientRect().Bottom in physical pixels
	activated     bool
	focused       bool
	imeActive     bool
	composing     bool

	// tsf watches the field's TSF context while it has the focus;
	// tsfComposing says the composition shown is TSF's, not IMM32's.
	// tsfCurrent is the composition the context's last edit session
	// left, tsfChanged whether it is yet to be applied and tsfPosted
	// whether a wmTSFComposition is on its way to apply it.
	tsf                   *tsfSink
	tsfComposing          bool
	tsfCurrent            *tsfComposition
	tsfChanged, tsfPosted bool
	// tsfKeys hears of the keys the input method gets.
	tsfKeys *tsfKeySink

	// suppressNotify silences re-entrant TxNotify callbacks while NSGo applies programmatic text/selection/config updates to RichEdit.
	suppressNotify int

	// probingCursor suppresses SetCursor side effects while isMarginPoint
	// queries OnTxSetCursor; marginCursor records whether RichEdit chose its
	// selection-bar reverse-arrow cursor, and cursorApplied records whether
	// OnTxSetCursor applied a cursor.
	probingCursor bool
	marginCursor  bool
	cursorApplied bool

	// peeking is set while drawUnderPadding has RichEdit scrolled elsewhere to draw: what RichEdit reports of it asks for no redraw, which would never end, and moves nothing.
	peeking bool

	caret richEditCaretState
	// dropCaret is where dragged text would drop, in RichEdit's client pixels, while a drag shows it (dropCaretShown).
	dropCaret      rect
	dropCaretShown bool
	scroll         richEditScrollState

	// zoomed is the zoom the text is laid out at (syncZoom).
	zoomed zoomRatio
	// measureScale is set on the host that only measures (richEditMeasurer), to the scale of the window it lays out for. It has no window itself.
	measureScale float64
	// asked is set while contentHeight asks RichEdit for the height, which comes to TxNotify, and askedHeight holds it.
	asked       bool
	askedHeight int32
}

var (
	richEditHostsMu sync.Mutex
	richEditHosts   = map[*richEditHost]struct{}{}
)

var richEditHostVtbl [th2VtblSize]uintptr

func init() {
	richEditHostVtbl = [th2VtblSize]uintptr{
		thQueryInterface:                  syscall.NewCallback(reHostQueryInterface),
		thAddRef:                          syscall.NewCallback(reHostAddRef),
		thRelease:                         syscall.NewCallback(reHostRelease),
		thTxGetDC:                         syscall.NewCallback(reHostTxGetDC),
		thTxReleaseDC:                     syscall.NewCallback(reHostTxReleaseDC),
		thTxShowScrollBar:                 syscall.NewCallback(reHostTxShowScrollBar),
		thTxEnableScrollBar:               syscall.NewCallback(reHostTxEnableScrollBar),
		thTxSetScrollRange:                syscall.NewCallback(reHostTxSetScrollRange),
		thTxSetScrollPos:                  syscall.NewCallback(reHostTxSetScrollPos),
		thTxInvalidateRect:                syscall.NewCallback(reHostTxInvalidateRect),
		thTxViewChange:                    syscall.NewCallback(reHostTxViewChange),
		thTxCreateCaret:                   syscall.NewCallback(reHostTxCreateCaret),
		thTxShowCaret:                     syscall.NewCallback(reHostTxShowCaret),
		thTxSetCaretPos:                   syscall.NewCallback(reHostTxSetCaretPos),
		thTxSetTimer:                      syscall.NewCallback(reHostTxSetTimer),
		thTxKillTimer:                     syscall.NewCallback(reHostTxKillTimer),
		thTxScrollWindowEx:                syscall.NewCallback(reHostTxScrollWindowEx),
		thTxSetCapture:                    syscall.NewCallback(reHostTxSetCapture),
		thTxSetFocus:                      syscall.NewCallback(reHostTxSetFocus),
		thTxSetCursor:                     syscall.NewCallback(reHostTxSetCursor),
		thTxScreenToClient:                syscall.NewCallback(reHostTxScreenToClient),
		thTxClientToScreen:                syscall.NewCallback(reHostTxClientToScreen),
		thTxActivate:                      syscall.NewCallback(reHostTxActivate),
		thTxDeactivate:                    syscall.NewCallback(reHostTxDeactivate),
		thTxGetClientRect:                 syscall.NewCallback(reHostTxGetClientRect),
		thTxGetViewInset:                  syscall.NewCallback(reHostTxGetViewInset),
		thTxGetCharFormat:                 syscall.NewCallback(reHostTxGetCharFormat),
		thTxGetParaFormat:                 syscall.NewCallback(reHostTxGetParaFormat),
		thTxGetSysColor:                   syscall.NewCallback(reHostTxGetSysColor),
		thTxGetBackStyle:                  syscall.NewCallback(reHostTxGetBackStyle),
		thTxGetMaxLength:                  syscall.NewCallback(reHostTxGetMaxLength),
		thTxGetScrollBars:                 syscall.NewCallback(reHostTxGetScrollBars),
		thTxGetPasswordChar:               syscall.NewCallback(reHostTxGetPasswordChar),
		thTxGetAcceleratorPos:             syscall.NewCallback(reHostTxGetAcceleratorPos),
		thTxGetExtent:                     syscall.NewCallback(reHostTxGetExtent),
		thOnTxCharFormatChange:            syscall.NewCallback(reHostOnTxCharFormatChange),
		thOnTxParaFormatChange:            syscall.NewCallback(reHostOnTxParaFormatChange),
		thTxGetPropertyBits:               syscall.NewCallback(reHostTxGetPropertyBits),
		thTxNotify:                        syscall.NewCallback(reHostTxNotify),
		thTxImmGetContext:                 syscall.NewCallback(reHostTxImmGetContext),
		thTxImmReleaseContext:             syscall.NewCallback(reHostTxImmReleaseContext),
		thTxGetSelectionBarWidth:          syscall.NewCallback(reHostTxGetSelectionBarWidth),
		th2TxIsDoubleClickPending:         syscall.NewCallback(reHostTxIsDoubleClickPending),
		th2TxGetWindow:                    syscall.NewCallback(reHostTxGetWindow),
		th2TxSetForegroundWindow:          syscall.NewCallback(reHostTxSetForegroundWindow),
		th2TxGetPalette:                   syscall.NewCallback(reHostTxGetPalette),
		th2TxGetEastAsianFlags:            syscall.NewCallback(reHostTxGetEastAsianFlags),
		th2TxSetCursor2:                   syscall.NewCallback(reHostTxSetCursor2),
		th2TxFreeTextServicesNotification: syscall.NewCallback(reHostTxFreeTextServicesNotification),
		th2TxGetEditStyle:                 syscall.NewCallback(reHostTxGetEditStyle),
		th2TxGetWindowStyles:              syscall.NewCallback(reHostTxGetWindowStyles),
		th2TxShowDropCaret:                syscall.NewCallback(reHostTxShowDropCaret),
		th2TxDestroyCaret:                 syscall.NewCallback(reHostTxDestroyCaret),
		th2TxGetHorzExtent:                syscall.NewCallback(reHostTxGetHorzExtent),
	}
}

// newRichEditHost creates a windowless RichEdit ITextServices2 attached to in. It returns nil if RichEdit/ITextServices2 is unavailable or in has no HWND.
func newRichEditHost(in *textInput) *richEditHost {
	if in == nil || in.w == nil || in.w.hwnd == 0 || !richEditAvailable() {
		return nil
	}
	h := makeRichEditHost(&richEditHost{in: in})
	if h != nil {
		if h.rich {
			h.keepPlain()
		}
		h.activate()
	}
	return h
}

// activate makes h's text services active, which lays the text out in the client rectangle.
func (h *richEditHost) activate() {
	h.suppressNotify++
	rc := h.clientRect()
	h.clientBottom = rc.Bottom
	h.ts2.call(tsOnTxInPlaceActivate, uintptr(unsafe.Pointer(&rc)))
	h.activated = true
	h.syncYOffset(false)
	h.suppressNotify--
}

// makeRichEditHost makes the text services of h's input, not yet active, and returns h, or nil if it cannot.
func makeRichEditHost(h *richEditHost) *richEditHost {
	in := h.in
	h.vtbl = &richEditHostVtbl
	h.rich = richEditRich(in.config)
	h.width, h.height = richEditLayoutWidth(in.config, in.width), max(in.height, 1)
	h.lcid = localeToLCID(in.config.Style.Font.Language)
	h.cf = buildCharFormat2W(in.config, fontName(in.config.Style.Font.Family), h.lcid)
	h.cf.textColor = h.textColor()
	h.pf = buildParaFormat2(in.config)
	h.refs.Store(1)
	h.pin.Pin(h)
	h.pin.Pin(&h.cf)
	h.pin.Pin(&h.pf)
	richEditHostsMu.Lock()
	richEditHosts[h] = struct{}{}
	richEditHostsMu.Unlock()

	var unk *comObject
	hr, _, _ := createTextServicesProc.Call(0, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&unk)))
	if failed(hr) || unk == nil {
		h.in = nil
		reHostRelease(h)
		return nil
	}
	ts2 := unk.query(&iidTextServices2)
	if ts2 == nil {
		if shutdownTextServicesProc.Find() == nil {
			shutdownTextServicesProc.Call(unk.ptr())
		} else {
			unk.release()
		}
		h.in = nil
		reHostRelease(h)
		return nil
	}
	h.unk = unk
	h.ts2 = ts2

	h.suppressNotify++
	h.applyAllConfig(true)
	h.suppressNotify--

	return h
}

// close shuts down the ITextServices2 instance, kills any active host timers, and releases our reference on the host COM object.
func (h *richEditHost) close() {
	if h == nil {
		return
	}
	if h.in != nil && h.in.w != nil {
		h.in.w.killRichEditTimers(h.in)
	}
	h.suppressNotify++
	if h.ts2 != nil {
		if h.focused {
			h.focusLose()
		}
		if h.activated {
			h.ts2.call(tsOnTxInPlaceDeactivate)
			h.activated = false
		}
		h.ts2.release()
		h.ts2 = nil
	}
	if h.unk != nil {
		if shutdownTextServicesProc.Find() == nil {
			shutdownTextServicesProc.Call(h.unk.ptr())
		} else {
			h.unk.release()
		}
		h.unk = nil
	}
	h.in = nil
	h.suppressNotify--
	reHostRelease(h)
}

func (h *richEditHost) scale() float64 {
	if h != nil && h.measureScale > 0 {
		return h.measureScale
	}
	if h != nil && h.in != nil && h.in.w != nil && h.in.w.scale > 0 {
		return h.in.w.scale
	}
	return 1
}

func (h *richEditHost) hwnd() uintptr {
	if h != nil && h.in != nil && h.in.w != nil {
		return h.in.w.hwnd
	}
	return 0
}

func (h *richEditHost) clientRect() rect {
	s := h.scale()
	w := max(int32(math.Round(float64(h.width)*s)), 1)
	ht := max(int32(math.Round(float64(richEditClientHeight(h.height, h.yOffset))*s)), 1)
	return rect{Right: w, Bottom: ht}
}

func (h *richEditHost) measureLine0Top() float32 {
	if h == nil || h.ts2 == nil || !h.activated {
		return h.line0Top
	}
	var cur point
	if _, ok := h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&cur))); !ok {
		return h.line0Top
	}
	if cur.Y != 0 && h.line0TopValid {
		return h.line0Top
	}
	var p0 point
	if _, ok := h.sendMessage(emPosFromChar, uintptr(unsafe.Pointer(&p0)), 0); !ok {
		return h.line0Top
	}
	topPx := max(p0.Y+cur.Y, 0)
	h.line0Top = float32(topPx) / float32(h.scale())
	h.line0TopValid = true
	return h.line0Top
}

func (h *richEditHost) computeYOffset() float32 {
	if h == nil || h.in == nil {
		return 0
	}
	s := h.in.config.Style
	m := metricsOf(s.Font)
	size := max(float32(s.Font.Size), 1)
	fontH := (m.ascent + m.descent) * size
	if fontH <= 0 {
		fontH = size * 1.25
	}
	if h.rich {
		return richTextYOffset(float32(s.LineHeight), fontH, m.descent*size, float32(h.scale()), h.measureLine0Top())
	}
	return richEditYOffset(h.in.multiline(), h.height, float32(s.LineHeight), fontH, h.measureLine0Top())
}

func (h *richEditHost) syncYOffset(forceNotify bool) {
	if h == nil || h.ts2 == nil {
		return
	}
	forceNotify = h.syncZoom() || forceNotify
	h.yOffset = h.computeYOffset()
	rc := h.clientRect()
	if !forceNotify && rc.Bottom == h.clientBottom {
		return
	}
	h.clientBottom = rc.Bottom
	if !h.activated {
		return
	}
	h.suppressNotify++
	h.ts2.call(tsOnTxPropertyBitsChange, uintptr(txtBitClientRectChange|txtBitExtentChange), uintptr(txtBitClientRectChange|txtBitExtentChange))
	h.suppressNotify--
}

// sendMessage takes Go pointers in either parameter. Keep them stable
// across stack moves here, since comObject.call sees only the integers.
// Otherwise EM_GETSCROLLPOS can write to the old stack and leave a zero
// offset behind.
//
//go:uintptrescapes
func (h *richEditHost) sendMessage(msg uint32, wParam, lParam uintptr) (uintptr, bool) {
	if h == nil || h.ts2 == nil {
		return 0, false
	}
	var res uintptr
	hr := h.ts2.call(tsTxSendMessage, uintptr(msg), wParam, lParam, uintptr(unsafe.Pointer(&res)))
	return res, !failed(hr)
}

// focusGain UI-activates the windowless RichEdit, delivers WM_SETFOCUS so
// RichEdit claims TSF focus, and activates its IME context when imeEnabled
// is true. Callers must associate the host HWND's IME context (updateIME)
// before calling focusGain so ImmAssociateContextEx never steals TSF focus
// afterward (#3411).
func (h *richEditHost) focusGain(imeEnabled bool) {
	if h == nil || h.ts2 == nil || h.focused {
		return
	}
	h.focused = true
	h.ts2.call(tsOnTxUIActivate)
	h.sendMessage(wmSetFocus, 0, 0)
	if imeEnabled {
		h.sendMessage(wmImeSetContext, 1, iscShowUIAll&^iscShowUIComposit)
		h.imeActive = true
	}
	h.adviseTSF()
	h.adviseKeys()
}

// focusLose deactivates the windowless RichEdit's TSF focus, IME context,
// and UI-active state.
func (h *richEditHost) focusLose() {
	if h == nil || h.ts2 == nil {
		return
	}
	h.composing = false
	if !h.focused {
		return
	}
	h.focused = false
	// The input method commits what it composes, which the sink reads for
	// the field to apply, before RichEdit gives up TSF's focus.
	h.terminateTSFComposition()
	h.unadviseTSF()
	h.unadviseKeys()
	h.sendMessage(wmKillFocus, 0, 0)
	if h.imeActive {
		h.sendMessage(wmImeSetContext, 0, iscShowUIAll&^iscShowUIComposit)
		h.imeActive = false
	}
	h.ts2.call(tsOnTxUIDeactivate)
}

// withoutUndo suspends RichEdit's undo recording (tomSuspend/tomResume) while
// fn runs so programmatic formatting or LCID updates do not pollute the user's
// undo stack.
func (h *richEditHost) withoutUndo(fn func()) {
	if h == nil || h.ts2 == nil {
		return
	}
	doc := h.ts2.query(&iidTextDocument)
	if doc != nil {
		var ignored int32
		doc.call(tdUndo, uintptr(tomSuspend), uintptr(unsafe.Pointer(&ignored)))
	}
	fn()
	if doc != nil {
		var ignored int32
		doc.call(tdUndo, uintptr(tomResume), uintptr(unsafe.Pointer(&ignored)))
		doc.release()
	}
}

// applyLCID updates RichEdit's LCID on existing runs first (CFM_LCID only,
// leaving bound CJK charsets untouched) and then on SCF_DEFAULT with
// CFM_LCID | CFM_CHARSET (ANSI_CHARSET) so CJK-capable UI faces like
// Microsoft YaHei UI do not switch typed ASCII runs to Calibri.
func (h *richEditHost) applyLCID(lcid uint32) {
	if h == nil || h.ts2 == nil {
		return
	}
	allCF, defCF := buildLCIDFormats(lcid)
	h.withoutUndo(func() {
		h.sendMessage(emSetCharFormat, scfAll|scfNoKBUpdate, uintptr(unsafe.Pointer(&allCF)))
		h.sendMessage(emSetCharFormat, scfDefault|scfNoKBUpdate, uintptr(unsafe.Pointer(&defCF)))
	})
}

// setRangeLCID sets the language ID on UTF-16 range [start, end) via TOM
// without disturbing the selection, keyboard layout, or undo stack.
func (h *richEditHost) setRangeLCID(start, end int, lcid uint32) {
	if h == nil || h.ts2 == nil || lcid == 0 || start >= end {
		return
	}
	doc := h.ts2.query(&iidTextDocument)
	if doc == nil {
		return
	}
	defer doc.release()
	h.withoutUndo(func() {
		var rng *comObject
		if failed(doc.call(tdRange, uintptr(int32(start)), uintptr(int32(end)), uintptr(unsafe.Pointer(&rng)))) || rng == nil {
			return
		}
		defer rng.release()
		var font *comObject
		if failed(rng.call(trGetFont, uintptr(unsafe.Pointer(&font)))) || font == nil {
			return
		}
		defer font.release()
		font.call(tfSetLanguageID, uintptr(int32(lcid)))
	})
}

// typeText sends typed text to RichEdit: characters covered by ANSI_CHARSET
// (<= U+00FF) go as WM_CHAR, and non-ANSI runs (> U+00FF) go as undoable
// EM_REPLACESEL so RichEdit binds a font with glyphs for CJK and other scripts
// and inserts surrogate pairs together.
func (h *richEditHost) typeText(text string) {
	if h == nil || h.ts2 == nil || text == "" {
		return
	}
	for _, run := range splitRichEditTypedRuns(text) {
		if run.ansi {
			for _, r := range run.text {
				h.sendMessage(wmChar, uintptr(r), 1)
			}
		} else {
			h.replaceSel(run.text, true)
		}
	}
}

func (h *richEditHost) applyAllConfig(initial bool) {
	if h == nil || h.ts2 == nil || h.in == nil {
		return
	}
	cfg := h.in.config
	lcid := localeToLCID(cfg.Style.Font.Language)
	h.lcid = lcid
	h.cf = buildCharFormat2W(cfg, fontName(cfg.Style.Font.Family), lcid)
	h.cf.textColor = h.textColor()
	h.pf = buildParaFormat2(cfg)
	h.line0Top = 0
	h.line0TopValid = false

	bits := richEditPropertyBits(cfg)
	mask := txtBitMultiline | txtBitReadOnly | txtBitUsePassword |
		txtBitSaveSelection | txtBitAutoWordSel | txtBitWordWrap |
		txtBitAllowBeep | txtBitD2DDWrite
	// Set the text mode before seeding the editor. Notifying RichEdit about
	// its text mode again after it has text can reject the entire update,
	// including changes to read-only state. Naming the hidden selection again
	// hides a focused field's until it changes.
	if initial {
		mask |= txtBitRichText | txtBitHideSelection
	}
	h.ts2.call(tsOnTxPropertyBitsChange, uintptr(mask), uintptr(bits))

	es, esMask := richEditEditStyle(cfg)
	h.sendMessage(emSetEditStyle, uintptr(es), uintptr(esMask))

	esx, esxMask := richEditEditStyleEx(cfg)
	h.sendMessage(emSetEditStyleEx, uintptr(esx), uintptr(esxMask))

	// TxDrawD2D's last argument is a TXTVIEW, not Direct2D text flags.
	// Enable color fonts through RichEdit's typography options instead.
	h.sendMessage(emSetTypographyOptions, uintptr(richEditColorTypography), uintptr(richEditColorTypography))
	h.sendMessage(emSetLangOptions, 0, uintptr(richEditLangOptions(cfg)))
	h.sendMessage(emExLimitText, 0, uintptr(richEditMaxLength(cfg)))
	h.sendMessage(emSetPasswordChar, uintptr(richEditPasswordChar(cfg)), 0)
	h.withoutUndo(func() {
		h.sendMessage(emSetCharFormat, scfAll|scfNoKBUpdate, uintptr(unsafe.Pointer(&h.cf)))
		h.sendMessage(emSetCharFormat, scfDefault|scfNoKBUpdate, uintptr(unsafe.Pointer(&h.cf)))
	})
	h.applyLCID(lcid)
	h.withoutUndo(func() { h.sendMessage(emSetParaFormat, 0, uintptr(unsafe.Pointer(&h.pf))) })
	h.sendMessage(emSetEventMask, 0, uintptr(enmChange|enmSelChange|enmScroll|enmRequestResize))
	h.ts2.call(tsOnTxPropertyBitsChange, uintptr(txtBitCharFormatChange|txtBitParaFormatChange|txtBitScrollBarChange|txtBitMaxLengthChange|txtBitBackStyleChange),
		uintptr(txtBitCharFormatChange|txtBitParaFormatChange|txtBitScrollBarChange|txtBitMaxLengthChange|txtBitBackStyleChange))
	h.syncYOffset(false)
}

func (h *richEditHost) configure(old, cur driver.InputConfig) {
	if h == nil || h.ts2 == nil {
		return
	}
	h.suppressNotify++
	defer func() { h.suppressNotify-- }()

	oldNoLang, curNoLang := old.Style, cur.Style
	oldNoLang.Font.Language, curNoLang.Font.Language = "", ""
	nonLangChanged := !oldNoLang.Equal(curNoLang) || old.Multiline != cur.Multiline || old.Masked != cur.Masked ||
		old.Readonly != cur.Readonly || old.Disabled != cur.Disabled ||
		old.MaxLength != cur.MaxLength || old.NoAutoCorrect != cur.NoAutoCorrect || old.HideCaret != cur.HideCaret
	if nonLangChanged {
		h.applyAllConfig(false)
	} else if old.Style.Font.Language != cur.Style.Font.Language {
		lcid := localeToLCID(cur.Style.Font.Language)
		h.lcid = lcid
		h.cf.lcid = lcid
		if lcid != 0 {
			h.cf.mask |= cfmLCID
		} else {
			h.cf.mask &^= cfmLCID
		}
		h.applyLCID(lcid)
	}
	h.resize(float32(cur.Content.Size.Width), float32(cur.Content.Size.Height))
}

func (h *richEditHost) resize(width, height float32) {
	if h == nil || h.ts2 == nil {
		return
	}
	var cfg driver.InputConfig
	if h.in != nil {
		cfg = h.in.config
	}
	w := richEditLayoutWidth(cfg, width)
	ht := max(height, 1)
	if w == h.width && ht == h.height && h.zoom() == h.zoomed {
		return
	}
	h.width, h.height = w, ht
	h.syncYOffset(true)
}

// rescaleEditors lays the editors out again at the window's new scale: one whose box keeps its size in points gets no new one from the engine.
func (w *window) rescaleEditors() {
	for _, v := range w.views {
		if v != nil && v.field != nil && v.field.re != nil {
			v.field.re.resize(v.field.width, v.field.height)
		}
	}
	if in := w.alertField(); in != nil && in.re != nil {
		in.re.resize(in.width, in.height)
	}
}

func (h *richEditHost) zoom() zoomRatio {
	return richEditZoom(h.cf.yHeight, h.scale(), systemScale())
}

// syncZoom has RichEdit, which lays out at the scale the process started with, lay out at the window's, and reports whether that changed. Left to itself it takes its zoom from TxGetClientRect over TxGetExtent, which are whole pixels and hundredths of a millimeter, so the size of its text, and where its lines break, would vary a little with the field's height.
func (h *richEditHost) syncZoom() bool {
	z := h.zoom()
	if h.ts2 == nil || z == h.zoomed {
		return false
	}
	h.zoomed = z
	h.line0TopValid = false
	h.sendMessage(emSetZoom, uintptr(z.num), uintptr(z.den))
	return true
}

// isEmpty reports whether the control holds zero characters via EM_GETTEXTLENGTHEX,
// avoiding a BSTR allocation on every empty-field paint.
func (h *richEditHost) isEmpty() bool {
	if h == nil || h.ts2 == nil {
		return true
	}
	gtl := getTextLengthEx{flags: gtlNumChars, codepage: cpUnicode}
	n, ok := h.sendMessage(emGetTextLengthEx, uintptr(unsafe.Pointer(&gtl)), 0)
	if !ok || int32(n) < 0 {
		return h.getText() == ""
	}
	return int32(n) == 0
}

// getText reads the control's text via ITextServices::TxGetText and normalizes paragraph breaks (\r -> \n) so UTF-16 offsets match 1:1.
func (h *richEditHost) getText() string {
	if h == nil || h.ts2 == nil {
		return ""
	}
	var bstr *uint16
	if failed(h.ts2.call(tsTxGetText, uintptr(unsafe.Pointer(&bstr)))) || bstr == nil {
		return ""
	}
	defer sysFreeString.Call(uintptr(unsafe.Pointer(bstr)))
	n, _, _ := sysStringLen.Call(uintptr(unsafe.Pointer(bstr)))
	if n == 0 {
		return ""
	}
	units := unsafe.Slice(bstr, int(n))
	if h.rich && units[n-1] == '\r' {
		units = units[:n-1] // the last paragraph's own mark
	}
	return richEditToNSGoText(string(utf16.Decode(units)))
}

// setText replaces the control's entire text programmatically without firing user edit notifications and clears the undo stack.
func (h *richEditHost) setText(text string) {
	if h == nil || h.ts2 == nil {
		return
	}
	h.suppressNotify++
	defer func() { h.suppressNotify-- }()
	h.caret.hasPos = false

	st := setTextEx{flags: stDefault | stUnicode, codepage: cpUnicode}
	set := nsgoToRichEditText(text)
	rest := ""
	if h.rich && readsAsRTF(set) {
		set, rest = set[:1], set[1:] // no longer RTF in either part
	}
	h.sendMessage(emSetTextEx, uintptr(unsafe.Pointer(&st)), uintptr(unsafe.Pointer(wide(set))))
	if rest != "" {
		h.setSel(1, 1)
		st.flags = stSelection | stUnicode
		h.sendMessage(emSetTextEx, uintptr(unsafe.Pointer(&st)), uintptr(unsafe.Pointer(wide(rest))))
		h.setSel(0, 0)
	}
	h.zoomed = zoomRatio{} // which the message resets
	h.syncZoom()
	h.sendMessage(emEmptyUndoBuffer, 0, 0)
	h.sendMessage(emSetCharFormat, scfAll|scfNoKBUpdate, uintptr(unsafe.Pointer(&h.cf)))
	if h.lcid != 0 {
		h.applyLCID(h.lcid)
	}
	h.sendMessage(emSetParaFormat, 0, uintptr(unsafe.Pointer(&h.pf)))
	h.syncYOffset(false)
}

// replaceText turns the text old into text by replacing the part that differs, without firing user edit notifications, as an undo step of its own.
func (h *richEditHost) replaceText(old, text string) {
	if h == nil || h.ts2 == nil {
		return
	}
	h.suppressNotify++
	defer func() { h.suppressNotify-- }()
	start, end, insert := field.Replaced(old, text)
	h.setSel(start, end)
	h.stopGroupTyping()
	h.replaceSel(insert, true)
	if h.lcid != 0 && insert != "" {
		h.setRangeLCID(start, start+driver.UTF16Len(insert), h.lcid)
	}
	h.stopGroupTyping()
	h.syncYOffset(false)
}

// replaceSel replaces the current selection with text, optionally recording an undo step.
func (h *richEditHost) replaceSel(text string, canUndo bool) {
	if h == nil || h.ts2 == nil {
		return
	}
	undoFlag := uintptr(0)
	if canUndo {
		undoFlag = 1
	}
	if h.rich && readsAsRTF(text) && h.replaceSelLiterally(text) {
		return
	}
	w := wide(nsgoToRichEditText(text))
	h.sendMessage(emReplaceSel, undoFlag, uintptr(unsafe.Pointer(w)))
}

// replaceSelLiterally replaces the selection with text that EM_REPLACESEL would read as RTF, through TOM, which does not, and reports whether it could.
func (h *richEditHost) replaceSelLiterally(text string) bool {
	doc := h.ts2.query(&iidTextDocument)
	if doc == nil {
		return false
	}
	defer doc.release()
	start, end := h.getSel()
	var rng *comObject
	if failed(doc.call(tdRange, uintptr(int32(start)), uintptr(int32(end)), uintptr(unsafe.Pointer(&rng)))) || rng == nil {
		return false
	}
	defer rng.release()
	bstr, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(nsgoToRichEditText(text)))))
	if bstr == 0 {
		return false
	}
	defer sysFreeString.Call(bstr)
	if failed(rng.call(trSetText, bstr)) {
		return false
	}
	at := start + driver.UTF16Len(text)
	h.setSel(at, at)
	return true
}

// getSel returns the current selection range in UTF-16 code units.
func (h *richEditHost) getSel() (start, end int) {
	if h == nil || h.ts2 == nil {
		return 0, 0
	}
	var cr charRange
	h.sendMessage(emExGetSel, 0, uintptr(unsafe.Pointer(&cr)))
	s, e := int(cr.cpMin), int(cr.cpMax)
	if s < 0 {
		s = 0
	}
	e = max(e, s)
	if h.rich && e > s {
		// The last paragraph's own mark, which selecting all takes in, is not the text's.
		gtl := getTextLengthEx{flags: gtlNumChars, codepage: cpUnicode}
		if n, ok := h.sendMessage(emGetTextLengthEx, uintptr(unsafe.Pointer(&gtl)), 0); ok && int32(n) >= 0 {
			e = min(e, int(n))
			s = min(s, e)
		}
	}
	return s, e
}

// setSel sets the selection range in UTF-16 code units without firing user notifications.
func (h *richEditHost) setSel(start, end int) {
	if h == nil || h.ts2 == nil {
		return
	}
	h.suppressNotify++
	defer func() { h.suppressNotify-- }()
	prevS, prevE := h.getSel()
	prevCaret := h.caret
	if prevS != start || prevE != end {
		h.caret.hasPos = false
	}
	cr := charRange{cpMin: int32(start), cpMax: int32(end)}
	h.sendMessage(emExSetSel, 0, uintptr(unsafe.Pointer(&cr)))
	if !h.caret.hasPos {
		if curS, curE := h.getSel(); curS == prevS && curE == prevE {
			h.caret = prevCaret
		}
	}
}

func (h *richEditHost) selectAll() {
	if h == nil || h.ts2 == nil {
		return
	}
	h.caret.hasPos = false
	cr := charRange{cpMin: 0, cpMax: -1}
	h.sendMessage(emExSetSel, 0, uintptr(unsafe.Pointer(&cr)))
}

func (h *richEditHost) canUndo() bool {
	r, ok := h.sendMessage(emCanUndo, 0, 0)
	return ok && r != 0
}

func (h *richEditHost) canRedo() bool {
	r, ok := h.sendMessage(emCanRedo, 0, 0)
	return ok && r != 0
}

func (h *richEditHost) undo() bool {
	r, ok := h.sendMessage(emUndo, 0, 0)
	return ok && r != 0
}

func (h *richEditHost) redo() bool {
	r, ok := h.sendMessage(emRedo, 0, 0)
	return ok && r != 0
}

// stopGroupTyping ends RichEdit's current typing undo group so an adjacent
// EM_REPLACESEL edit stands as its own undo step.
func (h *richEditHost) stopGroupTyping() {
	h.sendMessage(emStopGroupTyping, 0, 0)
}

func (h *richEditHost) scrollCaret() {
	if h == nil || h.ts2 == nil {
		return
	}
	var before point
	h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&before)))
	prevCaret := h.caret
	h.caret.hasPos = false
	h.sendMessage(emScrollCaret, 0, 0)
	if !h.caret.hasPos {
		var after point
		h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&after)))
		if after == before {
			h.caret = prevCaret
		}
	}
}

func (h *richEditHost) posFromChar(cp int) (x, y int32, ok bool) {
	const unset = math.MinInt32
	pt := point{X: unset, Y: unset}
	res, sent := h.sendMessage(emPosFromChar, uintptr(unsafe.Pointer(&pt)), uintptr(cp))
	if !sent || int32(res) == -1 || (pt.X == unset && pt.Y == unset) {
		return 0, 0, false
	}
	return pt.X, pt.Y, true
}

// caretRect returns the caret's x, y, height in the content box's DIPs.
func (h *richEditHost) caretRect() (x, y, height float32, ok bool) {
	if h == nil || h.ts2 == nil {
		return 0, 0, 0, false
	}
	scale := float32(h.scale())
	if h.caret.validPos() {
		return float32(h.caret.x) / scale, float32(h.caret.y)/scale + h.yOffset, float32(h.caret.h) / scale, true
	}
	lineH := float32(h.in.config.Style.LineHeight)
	if lineH <= 0 {
		lineH = max(float32(h.in.config.Style.Font.Size)*1.25, 12)
	}
	_, end := h.getSel()
	multiline := h.in != nil && h.in.multiline()
	caretLine, firstVisible, lineStart := -1, -1, -1
	if multiline {
		if l, sent := h.sendMessage(emExLineFromChar, 0, uintptr(end)); sent {
			caretLine = int(int32(l))
		}
		if f, sent := h.sendMessage(emGetFirstVisibleLine, 0, 0); sent {
			firstVisible = int(int32(f))
		}
		if caretLine >= 0 {
			if idx, sent := h.sendMessage(emLineIndex, uintptr(caretLine), 0); sent {
				lineStart = int(int32(idx))
			}
		}
	}
	x, y, height = resolveRichEditCaretPos(multiline, end, caretLine, firstVisible, lineStart, scale, h.yOffset, lineH, h.posFromChar)
	return x, y, height, true
}

// rangeRects returns the boxes of the UTF-16 units from to to in the content box's DIPs, one a line, or a point-wide caret's when they are equal.
func (h *richEditHost) rangeRects(from, to int) []driver.Bounds {
	if h == nil || h.ts2 == nil || from > to {
		return nil
	}
	scale := float32(h.scale())
	lineH := float32(h.in.config.Style.LineHeight)
	if lineH <= 0 {
		lineH = max(float32(h.in.config.Style.Font.Size)*1.25, 12)
	}
	at := func(i int) (point, bool) {
		x, y, ok := h.posFromChar(i)
		return point{X: x, Y: y}, ok
	}
	box := func(a point, w float32) driver.Bounds {
		return driver.Bounds{Origin: driver.Point{X: driver.Points(float32(a.X) / scale), Y: driver.Points(float32(a.Y)/scale + h.yOffset)},
			Size: driver.Size{Width: driver.Points(max(w, 1)), Height: driver.Points(lineH)}}
	}
	if from == to {
		if a, ok := at(from); ok {
			return []driver.Bounds{box(a, 1)}
		}
		return nil
	}
	var out []driver.Bounds
	for start := from; start < to; {
		line, _ := h.sendMessage(emExLineFromChar, 0, uintptr(start))
		end := to
		if next, _ := h.sendMessage(emLineIndex, line+1, 0); int(int32(next)) > start && int(int32(next)) < to {
			end = int(int32(next))
		}
		a, ok := at(start)
		if !ok {
			return out
		}
		right := h.width
		if b, ok := at(end); ok && b.Y == a.Y {
			right = float32(b.X) / scale
		}
		out = append(out, box(a, right-float32(a.X)/scale))
		start = end
	}
	return out
}

// vScrollMetrics returns the vertical scroll offset and total content height in DIPs. The offset is EM_GETSCROLLPOS's. Windowless RichEdit keeps no scroll range of its own unless it shows a scroll bar through the host, which NSGo draws itself, so TxGetVScroll and TxSetScrollRange report none (as on Windows 11 26300): the content height is contentHeight's instead, unless TxGetVScroll does report a range.
func (h *richEditHost) vScrollMetrics() (pos, contentHeight float32, ok bool) {
	if h == nil || h.ts2 == nil {
		return 0, 0, false
	}
	scale := float32(h.scale())
	var cur point
	if _, sent := h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&cur))); !sent {
		return 0, 0, false
	}
	pos = float32(max(cur.Y, 0)) / scale
	var minV, maxV, posV, pageV, enabled int32
	hr := h.ts2.call(tsTxGetVScroll,
		uintptr(unsafe.Pointer(&minV)),
		uintptr(unsafe.Pointer(&maxV)),
		uintptr(unsafe.Pointer(&posV)),
		uintptr(unsafe.Pointer(&pageV)),
		uintptr(unsafe.Pointer(&enabled)))
	if !failed(hr) && maxV > minV {
		return pos, max(float32(maxV-minV)/scale+h.yOffset, h.height), true
	}
	height, _ := h.contentHeight()
	return pos, max(height, h.height), true
}

// contentHeight returns the height of the text's lines in DIPs, with the space yOffset keeps above them, which in rich text mode is part of their line height. EM_REQUESTRESIZE answers with it through TxNotify.
func (h *richEditHost) contentHeight() (float32, bool) {
	if h == nil || h.ts2 == nil {
		return 0, false
	}
	h.asked, h.askedHeight = true, 0
	h.sendMessage(emRequestResize, 0, 0)
	h.asked = false
	height := float32(float64(h.askedHeight) / h.scale())
	if !h.rich {
		height += h.yOffset
	}
	return height, h.askedHeight > 0
}

// setVScroll scrolls RichEdit vertically to y DIPs and reports whether the scroll offset changed.
func (h *richEditHost) setVScroll(y float32) bool {
	if h == nil || h.ts2 == nil {
		return false
	}
	var cur point
	h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&cur)))
	scale := float32(h.scale())
	target := point{X: cur.X, Y: int32(math.Round(float64(max(y, 0) * scale)))}
	if target.Y == cur.Y {
		return false
	}
	prevCaret := h.caret
	h.caret.hasPos = false
	h.sendMessage(emSetScrollPos, 0, uintptr(unsafe.Pointer(&target)))
	var after point
	h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&after)))
	if after.Y == cur.Y {
		if !h.caret.hasPos {
			h.caret = prevCaret
		}
		return false
	}
	return true
}

func (h *richEditHost) localPixelPoint(at driver.Point) (px, py int32) {
	lx, ly := h.in.local(at)
	s := h.scale()
	px = int32(math.Round(float64(lx) * s))
	py = int32(math.Round(float64(ly-h.yOffset) * s))
	return px, py
}

func packPointLParam(px, py int32) uintptr {
	return uintptr(uint16(int16(px))) | uintptr(uint16(int16(py)))<<16
}

// packLocalPoint maps a client point (in window DIPs) into a packed WM_MOUSE* lParam in RichEdit's local physical pixel coordinates.
func (h *richEditHost) packLocalPoint(at driver.Point) uintptr {
	px, py := h.localPixelPoint(at)
	return packPointLParam(px, py)
}

// isMarginPoint reports whether RichEdit treats local pixel (px, py) as its
// selection-bar margin (where it shows a reverse arrow and selects whole lines).
func (h *richEditHost) isMarginPoint(px, py int32) bool {
	if h == nil || h.ts2 == nil {
		return false
	}
	rc := h.clientRect()
	if px < rc.Left || px >= rc.Right || rc.Bottom <= rc.Top {
		return false
	}
	qy := min(max(py, rc.Top), rc.Bottom-1)
	h.probingCursor = true
	h.marginCursor = false
	hr := h.ts2.call(tsOnTxSetCursor,
		dvAspectContent, 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&rc)), uintptr(px), uintptr(qy))
	h.probingCursor = false
	return !failed(hr) && h.marginCursor
}

// pressLocalPoint maps a press point into RichEdit's local physical pixels,
// clamping points in RichEdit's leading selection-bar margin onto the line's
// leading edge so clicks and drags act on characters instead of whole lines (#5063).
func (h *richEditHost) pressLocalPoint(at driver.Point) (px, py int32, inMargin bool) {
	px, py = h.localPixelPoint(at)
	rc := h.clientRect()
	rtl := h.pf.effects&pfeRTLPara != 0
	clamped, inMargin := clampRichEditPressX(px, rc.Right, rtl, func(x int32) bool {
		return h.isMarginPoint(x, py)
	})
	return clamped, py, inMargin
}

// localToScreen converts a RichEdit local physical pixel point to screen pixels.
func (h *richEditHost) localToScreen(pt *point) bool {
	if pt == nil || h == nil || h.in == nil || h.in.w == nil || h.in.w.hwnd == 0 {
		return false
	}
	in := h.in
	s := h.scale()
	c := in.config.Content.Origin
	lx := float64(pt.X)/s + float64(c.X)
	ly := float64(pt.Y)/s + float64(c.Y) + float64(h.yOffset)
	gx, gy := in.toSurface().apply(lx, ly)
	pt.X = int32(math.Round(gx * s))
	pt.Y = int32(math.Round(gy * s))
	r, _, _ := clientToScreen.Call(in.w.hwnd, uintptr(unsafe.Pointer(pt)))
	return r != 0
}

// screenToClient converts a screen pixel point to RichEdit local physical pixels.
func (h *richEditHost) screenToClient(pt *point) bool {
	if pt == nil || h == nil || h.in == nil || h.in.w == nil || h.in.w.hwnd == 0 {
		return false
	}
	in := h.in
	r, _, _ := screenToClient.Call(in.w.hwnd, uintptr(unsafe.Pointer(pt)))
	if r == 0 {
		return false
	}
	at := in.w.point(pt.X, pt.Y)
	lx, ly := in.local(at)
	s := h.scale()
	pt.X = int32(math.Round(float64(lx) * s))
	pt.Y = int32(math.Round(float64(ly-h.yOffset) * s))
	return true
}

// onSetCursor forwards WM_SETCURSOR hit testing to ITextServices::OnTxSetCursor.
func (h *richEditHost) onSetCursor(at driver.Point) bool {
	if h == nil || h.ts2 == nil || h.in == nil {
		return false
	}
	px, py := h.localPixelPoint(at)
	rc := h.clientRect()
	if px < rc.Left || px >= rc.Right || py < rc.Top || py >= rc.Bottom {
		return false
	}
	h.cursorApplied = false
	hr := h.ts2.call(tsOnTxSetCursor,
		dvAspectContent, 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&rc)), uintptr(px), uintptr(py))
	return !failed(hr) && h.cursorApplied
}

func (h *richEditHost) applyCursor(hcur uintptr, isText bool) uintptr {
	arrow := systemCursor(driver.CursorDefault)
	ibeam := systemCursor(driver.CursorText)
	if h != nil && h.probingCursor {
		h.marginCursor = richEditMarginCursor(hcur, isText, arrow, ibeam)
		return 0
	}
	resolved := richEditCursorHandle(hcur, isText, arrow, ibeam)
	if resolved != 0 {
		if h != nil {
			h.cursorApplied = true
		}
		prev, _, _ := setCursor.Call(resolved)
		return prev
	}
	return 0
}

// richEditBackground composes solid ancestor fills over the window's backdrop.
// COLORREF cannot represent per-pixel alpha over gradients, images or glass.
func richEditBackground(v *view, base driver.Color) driver.Color {
	if v == nil {
		return base
	}
	s := v.viewStyle()
	bg := s.Background
	if s.Effects != nil && s.Effects.BackgroundClipText {
		bg = 0
	}
	if bg&0xff == 0xff {
		return bg
	}
	return blendOverOpaque(bg, richEditBackground(v.parent, base))
}

func (h *richEditHost) textColor() uint32 {
	c := h.in.config.Style.Color
	if c&0xff != 0xff {
		base := windowBackground(h.in.w != nil && h.in.w.shownDark())
		if h.in.w != nil {
			base = h.in.w.edgeColor()
		}
		c = blendOverOpaque(c, richEditBackground(h.in.v, base))
	}
	return colorToColorRef(c)
}

// syncTextColor also follows background-only changes, which do not reconfigure
// the input. Apply only CFM_COLOR so bound fallback fonts and undo stay intact.
func (h *richEditHost) syncTextColor() {
	color := h.textColor()
	if h.cf.textColor == color {
		return
	}
	h.suppressNotify++
	defer func() { h.suppressNotify-- }()
	format := h.cf
	format.textColor = color
	cf := charFormat2W{cbSize: 116, mask: cfmColor, textColor: color}
	h.withoutUndo(func() {
		h.sendMessage(emSetCharFormat, scfAll|scfNoKBUpdate, uintptr(unsafe.Pointer(&cf)))
		h.sendMessage(emSetCharFormat, scfDefault|scfNoKBUpdate, uintptr(unsafe.Pointer(&cf)))
	})
	h.cf = format
}

// drawD2D draws the RichEdit control into p.dc at the content box's origin (shifted by yOffset for single-line centering).
func (h *richEditHost) drawD2D(p *painter, world matrix) bool {
	if h == nil || h.ts2 == nil || h.in == nil || p == nil || p.dc == nil {
		return false
	}
	in := h.in
	h.resize(in.width, in.height)
	h.syncYOffset(false)
	if !textColorPaints(in.config.Style.Color) {
		return true
	}
	h.syncTextColor()
	ok := h.drawLines(p, world, 0)
	if in.multiline() {
		h.drawUnderPadding(p, world)
	}
	return ok
}

// drawLines draws the lines in RichEdit's client rectangle into p.dc, moved down by down pixels.
func (h *richEditHost) drawLines(p *painter, world matrix, down int32) bool {
	c := h.in.config.Content
	p.realize()
	place := translation(float64(c.Origin.X), float64(c.Origin.Y)+float64(h.yOffset)+float64(down)/h.scale()).then(world)

	bounds := h.clientRect()
	// Without the update rectangle RichEdit draws each line of its client rectangle, a field's whole text where it grows with it.
	update := visibleLines(bounds, scaling(1/h.scale(), 1/h.scale()).then(place), p.clipBounds(), h.lineOverhang())
	if update.empty() {
		return true
	}
	// RichEdit lays out in the window's pixels, but draws and clips its lines on those of the scale the process started with, whatever DPI the target has: at that DPI its pixels are the target's, where scaling the transform instead cut the last pixels off some lines.
	toStarted := h.scale() / systemScale()
	var hr uintptr
	draw := func() {
		dpi := f32(96 * p.scale / float32(toStarted))
		p.dc.callF(rtSetDpi, 0b11, dpi, dpi)
		at := place
		at.e, at.f = place.e*toStarted, place.f*toStarted
		p.set = false
		p.setTransform(at)
		hr = h.ts2.call(ts2TxDrawD2D, p.dc.ptr(), uintptr(unsafe.Pointer(&bounds)), uintptr(unsafe.Pointer(&update)), uintptr(uint32(txtViewActive)))
		p.dc.callF(rtSetDpi, 0b11, f32(96*p.scale), f32(96*p.scale))
	}
	if toStarted == 1 || !p.recording() {
		draw()
	} else {
		// A command list, which a filter, a blend mode or a shadow records the view into, keeps no DPI: the text would replay toStarted times its size. One of its own, drawn scaled, keeps the size and whole lines.
		var list *comObject
		if failed(p.dc.call(dcCreateCommandList, uintptr(unsafe.Pointer(&list)))) {
			return false
		}
		defer list.release()
		p.flatten(func() {
			var target *comObject
			p.dc.call(dcGetTarget, uintptr(unsafe.Pointer(&target)))
			p.dc.call(dcSetTarget, list.ptr())
			draw()
			p.dc.call(dcSetTarget, target.ptr())
			target.release()
			p.set = false
		})
		if failed(list.call(commandListClose)) {
			return false
		}
		p.set = false
		p.setTransform(scaling(1/toStarted, 1/toStarted))
		p.dc.call(dcDrawImage, list.ptr(), 0, 0, d2dInterpolationLinear, 0)
	}

	// TxDrawD2D may alter the render target's transform internally; force the painter to re-emit world on the next draw call.
	p.set = false
	p.setTransform(world)

	return !failed(hr)
}

// drawUnderPadding draws the lines of a multiline editor that show over its top and bottom padding. RichEdit cuts its lines at its client rectangle, the content box, so it draws these scrolled by up to the padding, or by its own height at a time, and scrolls back.
func (h *richEditHost) drawUnderPadding(p *painter, world matrix) {
	in, s, client := h.in, h.scale(), h.clientRect()
	pad := in.config.Padding
	// The padding box's edges in the client's pixels.
	top := int32(math.Floor(-(float64(pad.Top) + float64(h.yOffset)) * s))
	bottom := int32(math.Ceil((float64(in.height) + float64(pad.Bottom) - float64(h.yOffset)) * s))
	var from point
	if _, ok := h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&from))); !ok {
		return
	}
	top = max(top, -from.Y) // above it is no text
	if top >= 0 && bottom <= client.Bottom {
		return
	}
	box := in.paddingBox()
	// strip is what lies between two heights of the client, as wide as the padding box.
	strip := func(y0, y1 int32) rectF {
		at := func(y int32) float32 { return float32(in.config.Content.Origin.Y) + h.yOffset + float32(float64(y)/s) }
		return rectF{box.left, at(y0), box.right, at(y1)}
	}
	seen := func(y0, y1 int32) bool { return !mapBounds(world, strip(y0, y1)).intersect(p.clipBounds()).empty() }
	scroll := func(by int32) (moved int32) {
		to := point{X: from.X, Y: from.Y + by}
		h.sendMessage(emSetScrollPos, 0, uintptr(unsafe.Pointer(&to)))
		h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&to)))
		return to.Y - from.Y
	}
	draw := func(y0, y1, moved int32) {
		p.pushClipRect(strip(y0, y1))
		h.drawLines(p, world, moved)
		p.pop()
	}

	h.suppressNotify++
	h.peeking = true
	caret, scrolled := h.caret, false
	for edge := int32(0); edge > top; {
		next := max(edge-client.Bottom, top)
		if seen(next, edge) {
			scrolled = true
			moved := scroll(next)
			draw(next, edge, moved)
		}
		edge = next
	}
	for edge := client.Bottom; edge < bottom; {
		next := min(edge+client.Bottom, bottom)
		if seen(edge, next) {
			scrolled = true
			// It scrolls no further than its text goes.
			moved := scroll(next - client.Bottom)
			next = min(next, client.Bottom+moved)
			if next <= edge {
				break
			}
			draw(edge, next, moved)
		}
		edge = next
	}
	if scrolled {
		scroll(0)
		h.caret = caret
	}
	h.peeking = false
	h.suppressNotify--
}

// visibleLines returns the part of an editor's client rectangle to draw so that clip, in the target's coordinates, shows what it would with all of it drawn: as wide as the client, and overhang taller than what is visible, for the glyphs that reach out of the lines beside it. toTarget maps the client's pixels there.
func visibleLines(client rect, toTarget matrix, clip rectF, overhang int32) rect {
	if toTarget.a*toTarget.d == toTarget.b*toTarget.c {
		return rect{}
	}
	seen := mapBounds(toTarget.invert(), clip)
	if seen.left >= float32(client.Right) || seen.right <= float32(client.Left) {
		return rect{}
	}
	top, bottom := float64(client.Top), float64(client.Bottom)
	return rect{
		Left:   client.Left,
		Top:    int32(math.Floor(min(max(float64(seen.top)-float64(overhang), top), bottom))),
		Right:  client.Right,
		Bottom: int32(math.Ceil(min(max(float64(seen.bottom)+float64(overhang), top), bottom))),
	}
}

// lineOverhang is how far, in RichEdit's pixels, a line's glyphs are taken to reach out of it at most, such as stacked marks: two ems.
func (h *richEditHost) lineOverhang() int32 {
	return int32(math.Ceil(2 * max(float64(h.in.config.Style.Font.Size), 16) * h.scale()))
}

// --- Window timer bridge for RichEdit ---------------------------------------

func (w *window) setRichEditTimer(in *textInput, richID uintptr, timeoutMs uint32) bool {
	if w == nil || w.hwnd == 0 || in == nil {
		return false
	}
	if w.reTimers == nil {
		w.reTimers = map[uintptr]richEditTimerEntry{}
		w.nextReTimer = richEditTimerBase
	}
	var winID uintptr
	for id, e := range w.reTimers {
		if e.in == in && e.richID == richID {
			winID = id
			break
		}
	}
	if winID == 0 {
		winID = w.nextReTimer
		w.nextReTimer++
		w.reTimers[winID] = richEditTimerEntry{in: in, richID: richID}
	}
	r, _, _ := setTimer.Call(w.hwnd, winID, uintptr(timeoutMs), 0)
	return r != 0
}

func (w *window) killRichEditTimer(in *textInput, richID uintptr) {
	if w == nil || w.reTimers == nil {
		return
	}
	for id, e := range w.reTimers {
		if e.in == in && e.richID == richID {
			if w.hwnd != 0 {
				killTimer.Call(w.hwnd, id)
			}
			delete(w.reTimers, id)
			return
		}
	}
}

func (w *window) killRichEditTimers(in *textInput) {
	if w == nil || w.reTimers == nil {
		return
	}
	for id, e := range w.reTimers {
		if e.in == in {
			if w.hwnd != 0 {
				killTimer.Call(w.hwnd, id)
			}
			delete(w.reTimers, id)
		}
	}
}

func (w *window) richEditTimer(winID uintptr) {
	if w == nil || w.reTimers == nil {
		return
	}
	e, ok := w.reTimers[winID]
	if !ok || e.in == nil || e.in.re == nil || e.in.v == nil || e.in.v.deleted {
		return
	}
	e.in.re.sendMessage(wmTimer, e.richID, 0)
}

// --- IUnknown / ITextHost / ITextHost2 COM callbacks ------------------------

func reHostQueryInterface(h *richEditHost, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	if iid != nil && (*iid == iidUnknown || *iid == iidTextHost || *iid == iidTextHost2) {
		*out = unsafe.Pointer(h)
		h.refs.Add(1)
		return sOK
	}
	*out = nil
	return eNoInterface
}

func reHostAddRef(h *richEditHost) uintptr {
	return uintptr(h.refs.Add(1))
}

func reHostRelease(h *richEditHost) uintptr {
	n := h.refs.Add(-1)
	if n == 0 {
		richEditHostsMu.Lock()
		delete(richEditHosts, h)
		richEditHostsMu.Unlock()
		h.pin.Unpin()
	}
	return uintptr(n)
}

func reHostTxGetDC(h *richEditHost) uintptr {
	hwnd := h.hwnd()
	if hwnd == 0 && h.measureScale == 0 {
		return 0
	}
	dc, _, _ := richEditGetDC.Call(hwnd) // the screen's to measure
	return dc
}

func reHostTxReleaseDC(h *richEditHost, hdc uintptr) uintptr {
	if hdc == 0 {
		return 0
	}
	r, _, _ := richEditReleaseDC.Call(h.hwnd(), hdc)
	return r
}

func reHostTxShowScrollBar(h *richEditHost, fnBar, fShow uintptr) uintptr {
	h.scroll.showBar(int32(fnBar), fShow != 0)
	return 1
}

func reHostTxEnableScrollBar(h *richEditHost, fuSBFlags, fuArrowFlags uintptr) uintptr {
	return 1
}

func reHostTxSetScrollRange(h *richEditHost, fnBar, nMinPos, nMaxPos, fRedraw uintptr) uintptr {
	h.scroll.setRange(int32(fnBar), int32(nMinPos), int32(nMaxPos))
	if int32(fnBar) == sbVert && h.in != nil {
		s := float32(h.scale())
		h.in.contentHeight = max(float32(int32(nMaxPos)-int32(nMinPos))/s+h.yOffset, h.height)
	}
	return 1
}

func reHostTxSetScrollPos(h *richEditHost, fnBar, nPos, fRedraw uintptr) uintptr {
	if h.peeking {
		return 1
	}
	h.scroll.setPos(int32(fnBar), int32(nPos))
	if int32(fnBar) == sbVert && h.in != nil {
		s := float32(h.scale())
		old := h.in.scroll
		h.in.scroll = max(float32(int32(nPos))/s, 0)
		if h.suppressNotify == 0 && h.in.multiline() && h.in.scroll != old && h.in.w != nil && h.in.v != nil {
			h.in.w.showBar(h.in.v)
		}
		if fRedraw != 0 && h.in.w != nil && h.in.v != nil {
			h.in.w.redrawView(h.in.v)
		}
	}
	return 1
}

func reHostTxInvalidateRect(h *richEditHost, prc, fMode uintptr) uintptr {
	if h.peeking {
		return 0
	}
	if h.in != nil && h.in.w != nil {
		if h.in.v != nil {
			h.in.w.redrawView(h.in.v)
		} else {
			h.in.w.invalidate()
		}
	}
	return 0
}

func reHostTxViewChange(h *richEditHost, fUpdate uintptr) uintptr {
	if h.peeking {
		return 0
	}
	if h.in != nil && h.in.w != nil {
		if h.in.v != nil {
			h.in.w.redrawView(h.in.v)
		} else {
			h.in.w.invalidate()
		}
	}
	return 0
}

func reHostTxCreateCaret(h *richEditHost, hbmp, xWidth, yHeight uintptr) uintptr {
	h.caret.create(hbmp, int32(xWidth), int32(yHeight))
	return 1
}

func reHostTxShowCaret(h *richEditHost, fShow uintptr) uintptr {
	h.caret.show(fShow != 0)
	// RichEdit hides the caret and shows it again to say how tall its text is, which drawing asks: a redraw for that would never end.
	if !h.asked && !h.peeking && h.in != nil && h.in.w != nil && h.in.v != nil {
		h.in.w.redrawView(h.in.v)
	}
	return 1
}

func reHostTxSetCaretPos(h *richEditHost, x, y uintptr) uintptr {
	h.caret.setPos(int32(x), int32(y))
	if !h.peeking && h.in != nil && h.in.w != nil {
		if h.suppressNotify == 0 {
			h.in.caretMoved()
			h.in.w.followCaretIME()
		}
		if h.in.v != nil {
			h.in.w.redrawView(h.in.v)
		}
	}
	return 1
}

func reHostTxSetTimer(h *richEditHost, idTimer, uTimeout uintptr) uintptr {
	if h.in != nil && h.in.w != nil && h.in.w.setRichEditTimer(h.in, idTimer, uint32(uTimeout)) {
		return 1
	}
	return 0
}

func reHostTxKillTimer(h *richEditHost, idTimer uintptr) uintptr {
	if h.in != nil && h.in.w != nil {
		h.in.w.killRichEditTimer(h.in, idTimer)
	}
	return 0
}

func reHostTxScrollWindowEx(h *richEditHost, dx, dy, lprcScroll, lprcClip, hrgnUpdate, lprcUpdate, fuScroll uintptr) uintptr {
	if h.peeking {
		return 0
	}
	if h.in != nil && h.in.w != nil {
		if h.in.v != nil {
			h.in.w.redrawView(h.in.v)
		} else {
			h.in.w.invalidate()
		}
	}
	return 0
}

func reHostTxSetCapture(h *richEditHost, fCapture uintptr) uintptr {
	if h.in == nil || h.in.w == nil || h.in.w.hwnd == 0 {
		return 0
	}
	if fCapture != 0 {
		h.in.w.selecting = h.in
		setCapture.Call(h.in.w.hwnd)
	} else {
		if h.in.w.selecting == h.in {
			h.in.w.selecting = nil
		}
		releaseCapture.Call()
	}
	return 0
}

func reHostTxSetFocus(h *richEditHost) uintptr {
	if h.in != nil && h.in.w != nil && h.in.focusable() {
		h.in.w.setFocus(h.in)
	}
	return 0
}

func reHostTxSetCursor(h *richEditHost, hcur, fText uintptr) uintptr {
	h.applyCursor(hcur, fText != 0)
	return 0
}

func reHostTxScreenToClient(h *richEditHost, lppt *point) uintptr {
	if h.screenToClient(lppt) {
		return 1
	}
	return 0
}

func reHostTxClientToScreen(h *richEditHost, lppt *point) uintptr {
	if h.compositionBoxCorner(lppt) || h.localToScreen(lppt) {
		return 1
	}
	return 0
}

func reHostTxActivate(h *richEditHost, plOldState *int32) uintptr {
	if plOldState != nil {
		*plOldState = 0
	}
	return sOK
}

func reHostTxDeactivate(h *richEditHost, lNewState uintptr) uintptr {
	return sOK
}

func reHostTxGetClientRect(h *richEditHost, prc *rect) uintptr {
	if prc == nil {
		return ePointer
	}
	*prc = h.clientRect()
	return sOK
}

func reHostTxGetViewInset(h *richEditHost, prc *rect) uintptr {
	if prc == nil {
		return ePointer
	}
	*prc = rect{}
	return sOK
}

func reHostTxGetCharFormat(h *richEditHost, ppCF **charFormatW) uintptr {
	if ppCF == nil {
		return ePointer
	}
	*ppCF = &h.cf.charFormatW
	return sOK
}

func reHostTxGetParaFormat(h *richEditHost, ppPF **paraFormat2) uintptr {
	if ppPF == nil {
		return ePointer
	}
	*ppPF = &h.pf
	return sOK
}

func reHostTxGetSysColor(h *richEditHost, nIndex uintptr) uintptr {
	idx := int32(nIndex)
	if h.in != nil {
		switch idx {
		case sysColorWindow:
			if h.in.v != nil && visible(h.in.v.viewStyle().Background) && uint32(h.in.v.viewStyle().Background&0xff) == 255 {
				return uintptr(colorToColorRef(h.in.v.viewStyle().Background))
			}
		case sysColorWindowText:
			return uintptr(h.textColor())
		case sysColorHighlight:
			c := h.in.selectionColor()
			// Blend translucent highlight colors over a light/dark base so the opaque COLORREF matches the configured selection tint.
			if alpha := uint32(c & 0xff); alpha < 255 {
				base := driver.RGB(0xffffff)
				if h.in.w != nil && h.in.w.shownDark() {
					base = driver.RGB(0x1e1e1e)
				}
				c = blendOverOpaque(c, base)
			}
			return uintptr(colorToColorRef(c))
		case sysColorHighlightText:
			c := h.in.selectionColor()
			if uint32(c&0xff) < 255 {
				return uintptr(h.textColor())
			}
		}
	}
	r, _, _ := richEditGetSysColor.Call(nIndex)
	return r
}

func reHostTxGetBackStyle(h *richEditHost, pstyle *uint32) uintptr {
	if pstyle == nil {
		return ePointer
	}
	*pstyle = txtBackTransparent
	return sOK
}

func reHostTxGetMaxLength(h *richEditHost, plength *uint32) uintptr {
	if plength == nil {
		return ePointer
	}
	if h.in != nil {
		*plength = richEditMaxLength(h.in.config)
	} else {
		*plength = richEditUnlimitedLength
	}
	return sOK
}

func reHostTxGetScrollBars(h *richEditHost, pdwScrollBar *uint32) uintptr {
	if pdwScrollBar == nil {
		return ePointer
	}
	if h.in != nil {
		*pdwScrollBar = richEditScrollBars(h.in.config)
	} else {
		*pdwScrollBar = esAutoHScroll
	}
	return sOK
}

func reHostTxGetPasswordChar(h *richEditHost, pch *uint16) uintptr {
	if pch == nil {
		return ePointer
	}
	if h.in != nil {
		*pch = richEditPasswordChar(h.in.config)
	} else {
		*pch = 0
	}
	return sOK
}

func reHostTxGetAcceleratorPos(h *richEditHost, pcp *int32) uintptr {
	if pcp == nil {
		return ePointer
	}
	*pcp = -1
	return sOK
}

func reHostTxGetExtent(h *richEditHost, lpExtent *sizeL) uintptr {
	if lpExtent == nil {
		return ePointer
	}
	lpExtent.cx = dipsToHimetric(float64(h.width))
	lpExtent.cy = dipsToHimetric(float64(richEditClientHeight(h.height, h.yOffset)))
	return sOK
}

func reHostOnTxCharFormatChange(h *richEditHost, pCF *charFormatW) uintptr {
	if pCF != nil {
		if pCF.cbSize == 116 {
			h.cf = *(*charFormat2W)(unsafe.Pointer(pCF))
		} else {
			h.cf.charFormatW = *pCF
		}
	}
	return sOK
}

func reHostOnTxParaFormatChange(h *richEditHost, pPF *paraFormat2) uintptr {
	if pPF != nil && pPF.cbSize == 188 {
		h.pf = *pPF
	}
	return sOK
}

func reHostTxGetPropertyBits(h *richEditHost, dwMask uintptr, pdwBits *uint32) uintptr {
	if pdwBits == nil {
		return ePointer
	}
	var bits uint32
	if h.in != nil {
		bits = richEditPropertyBits(h.in.config)
	} else {
		bits = txtBitD2DDWrite
	}
	*pdwBits = bits & uint32(dwMask)
	return sOK
}

func reHostTxNotify(h *richEditHost, iNotify uintptr, pv unsafe.Pointer) uintptr {
	if h.asked && uint32(iNotify) == enRequestResize && pv != nil {
		rc := (*reqResize)(pv).rc
		h.askedHeight = rc.Bottom - rc.Top
		return sOK
	}
	if h.suppressNotify > 0 || h.in == nil || h.in.v == nil || h.in.v.deleted {
		return sOK
	}
	switch uint32(iNotify) {
	case enChange:
		h.in.onRichEditChange()
	case enSelChange:
		h.in.onRichEditSelChange()
	case enVScroll, enHScroll:
		h.in.onRichEditScroll()
	case enRequestResize:
		if pv != nil {
			rr := (*reqResize)(pv)
			s := float32(h.scale())
			if ht := float32(rr.rc.Bottom-rr.rc.Top) / s; ht > 0 {
				h.in.contentHeight = ht
			}
		}
	}
	return sOK
}

func reHostTxImmGetContext(h *richEditHost) uintptr {
	hwnd := h.hwnd()
	if hwnd == 0 {
		return 0
	}
	himc, _, _ := immGetContext.Call(hwnd)
	return himc
}

func reHostTxImmReleaseContext(h *richEditHost, himc uintptr) uintptr {
	if himc != 0 {
		immReleaseContext.Call(h.hwnd(), himc)
	}
	return 0
}

func reHostTxGetSelectionBarWidth(h *richEditHost, lSelBarWidth *int32) uintptr {
	if lSelBarWidth == nil {
		return ePointer
	}
	*lSelBarWidth = 0
	return sOK
}

// --- ITextHost2 callbacks ---------------------------------------------------

func reHostTxIsDoubleClickPending(h *richEditHost) uintptr {
	return 0
}

func reHostTxGetWindow(h *richEditHost, phwnd *uintptr) uintptr {
	if phwnd == nil {
		return ePointer
	}
	*phwnd = h.hwnd()
	return sOK
}

func reHostTxSetForegroundWindow(h *richEditHost) uintptr {
	if hwnd := h.hwnd(); hwnd != 0 {
		setForegroundWindow.Call(hwnd)
	}
	return sOK
}

func reHostTxGetPalette(h *richEditHost) uintptr {
	return 0
}

func reHostTxGetEastAsianFlags(h *richEditHost, pFlags *int32) uintptr {
	if pFlags != nil {
		*pFlags = 0
	}
	return sOK
}

func reHostTxSetCursor2(h *richEditHost, hcur, bText uintptr) uintptr {
	return h.applyCursor(hcur, bText != 0)
}

func reHostTxFreeTextServicesNotification(h *richEditHost) uintptr {
	return 0
}

func reHostTxGetEditStyle(h *richEditHost, dwItem uintptr, pdwData *uint32) uintptr {
	if pdwData != nil {
		*pdwData = 0
	}
	return sOK
}

func reHostTxGetWindowStyles(h *richEditHost, pdwStyle, pdwExStyle *uint32) uintptr {
	var style, exStyle uint32
	if h.in != nil {
		style, exStyle = richEditWindowStyles(h.in.config)
	}
	if pdwStyle != nil {
		*pdwStyle = style
	}
	if pdwExStyle != nil {
		*pdwExStyle = exStyle
	}
	return sOK
}

// reHostTxShowDropCaret has the host draw the caret that follows a drag of text over the control.
func reHostTxShowDropCaret(h *richEditHost, fShow, hdc uintptr, prc *rect) uintptr {
	h.dropCaretShown = fShow != 0 && prc != nil
	if h.dropCaretShown {
		h.dropCaret = *prc
	}
	if h.in != nil && h.in.w != nil && h.in.v != nil {
		h.in.w.redrawView(h.in.v)
	}
	return sOK
}

func reHostTxDestroyCaret(h *richEditHost) uintptr {
	h.caret.destroy()
	if h.in != nil && h.in.w != nil && h.in.v != nil {
		h.in.w.redrawView(h.in.v)
	}
	return sOK
}

func reHostTxGetHorzExtent(h *richEditHost, plHorzExtent *int32) uintptr {
	return eNotImpl
}

// recording reports whether the painter draws into a command list rather than a bitmap.
func (p *painter) recording() bool {
	var target *comObject
	p.dc.call(dcGetTarget, uintptr(unsafe.Pointer(&target)))
	if target == nil {
		return false
	}
	defer target.release()
	bitmap := target.query(&iidD2D1Bitmap)
	if bitmap == nil {
		return true
	}
	bitmap.release()
	return false
}
