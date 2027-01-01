//go:build windows

package windows

// The Text Services Framework side of a windowless RichEdit (SES_USECTF).
//
// An input method built on TSF, as Windows 11's own and most current
// ones are, composes straight into RichEdit's text store: it sends none of
// IMM32's WM_IME_STARTCOMPOSITION, WM_IME_COMPOSITION and
// WM_IME_ENDCOMPOSITION, which ime follows. So while a RichEdit field has
// the focus, its TSF context has a text edit sink (ITfTextEditSink) that
// reads, after each edit session, the context's composition as an app
// reads it: its range's text, the selection's active end as the caret,
// and the input method's display attributes (GUID_PROP_ATTRIBUTE, a
// TfGuidAtom per range, which ITfCategoryMgr turns into the GUID that
// ITfDisplayAttributeMgr describes as a TF_DISPLAYATTRIBUTE): the dotted
// line under what is typed, the bold one under the clause converted,
// their colors. The sink runs inside the edit session's read lock, so it
// only takes a snapshot and posts wmTSFComposition; the window applies it
// as ime applies IMM32's messages, and a field losing the focus applies
// what its terminated composition left before it reports the blur.

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// wmTSFComposition is posted when a field's TSF composition changed.
const wmTSFComposition = 0x8000 + 12

var (
	clsidTFThreadMgr                     = parseGUID("529a9e6b-6587-4f23-ab9e-9c7d683e3c50")
	iidTfThreadMgr                       = parseGUID("aa80e801-2021-11d2-93e0-0060b067b86e")
	iidTfKeystrokeMgr                    = parseGUID("aa80e7f0-2021-11d2-93e0-0060b067b86e")
	clsidTFCategoryMgr                   = parseGUID("a4b544a1-438d-4b41-9325-869523e2d6c7")
	iidTfCategoryMgr                     = parseGUID("c3acefb5-f69d-4905-938f-fcadcf4be830")
	clsidTFDisplayAttributeMgr           = parseGUID("3ce74de4-53d3-4d74-8b83-431b3828ba53")
	iidTfDisplayAttributeMgr             = parseGUID("8ded7393-5db1-475c-9e71-a39111b0ff67")
	iidTfSource                          = parseGUID("4ea48a35-60ae-446f-8fd6-e6a8d82459f7")
	iidTfTextEditSink                    = parseGUID("8127d409-ccd3-4683-967a-b43d5b482bf7")
	iidTfKeyTraceEventSink               = parseGUID("1cd4c13b-1c36-4191-a70a-7f3e611f367d")
	iidTfContextComposition              = parseGUID("d40c8aae-ac92-4fc7-9a11-0ee0e23aa39b")
	iidTfContextOwnerCompositionServices = parseGUID("86462810-593b-4916-9764-19c08e9ce110")
	iidTfRangeACP                        = parseGUID("057a6296-029b-4154-b79a-0d461d4ea94c")
	guidPropAttribute                    = parseGUID("34b45670-7526-11d2-a147-00105a2799b5")

	variantClear = oleaut32.NewProc("VariantClear")

	// tsfSinkVtbl is ITfTextEditSink's. Each callback takes exactly the
	// method's arguments, which 386's stdcall pops.
	tsfSinkVtbl = [4]uintptr{
		syscall.NewCallback(tsfSinkQueryInterface),
		syscall.NewCallback(tsfSinkAddRef),
		syscall.NewCallback(tsfSinkRelease),
		syscall.NewCallback(tsfSinkOnEndEdit),
	}
	// tsfKeySinkVtbl is ITfKeyTraceEventSink's.
	tsfKeySinkVtbl = [5]uintptr{
		syscall.NewCallback(tsfKeySinkQueryInterface),
		syscall.NewCallback(tsfKeySinkAddRef),
		syscall.NewCallback(tsfKeySinkRelease),
		syscall.NewCallback(tsfKeySinkOnKeyTraceDown),
		syscall.NewCallback(tsfKeySinkOnKeyTraceUp),
	}

	tsfSinksMu  sync.Mutex
	tsfSinks    = map[*tsfSink]struct{}{}
	tsfKeySinks = map[*tsfKeySink]struct{}{}
)

// Methods of the TSF interfaces (msctf.h), after IUnknown's three.
const (
	threadMgrGetFocus              = 7 // ITfThreadMgr
	keystrokeMgrTestKeyDown        = 6 // ITfKeystrokeMgr
	keystrokeMgrKeyDown            = 8
	documentMgrGetTop              = 6  // ITfDocumentMgr
	contextGetSelection            = 5  // ITfContext
	contextGetProperty             = 12 // ITfContext
	sourceAdviseSink               = 3  // ITfSource
	sourceUnadviseSink             = 4  // ITfSource
	contextEnumCompositions        = 4  // ITfContextComposition
	contextTerminateComposition    = 7  // ITfContextOwnerCompositionServices
	enumNext                       = 4  // IEnumITfCompositionView, IEnumTfRanges
	compositionViewGetRange        = 4  // ITfCompositionView
	rangeGetText                   = 3  // ITfRange
	rangeACPGetExtent              = 25 // ITfRangeACP
	propertyEnumRanges             = 4  // ITfReadOnlyProperty
	propertyGetValue               = 5  // ITfReadOnlyProperty
	categoryMgrGetGUID             = 15 // ITfCategoryMgr
	displayAttributeMgrGetInfo     = 5  // ITfDisplayAttributeMgr
	displayAttributeInfoGetAttrInf = 5  // ITfDisplayAttributeInfo

	tfDefaultSelection = 0xFFFFFFFF // TF_DEFAULT_SELECTION
	tfAEStart          = 1          // TF_AE_START

	// TF_DA_COLORTYPE
	tfCTSysColor = 1
	tfCTColorRef = 2
	// TF_DA_LINESTYLE
	tfLSNone     = 0
	tfLSSolid    = 1
	tfLSDot      = 2
	tfLSDash     = 3
	tfLSSquiggle = 4
)

// tfDAColor is TF_DA_COLOR: a type and a COLORREF or a system color's
// index.
type tfDAColor struct {
	kind  int32
	value uint32
}

// tfDisplayAttribute is TF_DISPLAYATTRIBUTE.
type tfDisplayAttribute struct {
	text, background tfDAColor
	lineStyle        int32
	boldLine         int32
	line             tfDAColor
	attr             int32
}

// tfSelection is TF_SELECTION: a range and its TF_SELECTIONSTYLE.
type tfSelection struct {
	rng         *comObject
	activeEnd   int32
	interimChar int32
}

// fullVariant is a whole VARIANT, which a property's value is written to,
// of which only VT_I4's value is read: its type, three reserved words and
// a union two pointers wide (variant has only its first eight bytes).
type fullVariant struct {
	vt  uint16
	_   [3]uint16
	val [2]uintptr
}

// tsfComposition is what a TSF composition shows: its text, the caret in
// it and the clauses its input method styles, in UTF-16 units.
type tsfComposition struct {
	text    string
	cursor  int
	clauses []driver.CompositionClause
}

// tsfSink is the text edit sink a RichEdit field's TSF context calls on
// the window's thread. It stays pinned until TSF and the host, which keeps
// it while it is advised, release it.
type tsfSink struct {
	vtbl *[4]uintptr
	refs atomic.Int32
	pin  runtime.Pinner

	host    *richEditHost
	context *comObject // the ITfContext advised
	source  *comObject // its ITfSource
	cookie  uint32
	attrs   tsfAttributes // the thread's managers, which read its styles
}

func tsfSinkQueryInterface(s *tsfSink, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	if iid != nil && (*iid == iidUnknown || *iid == iidTfTextEditSink) {
		*out = unsafe.Pointer(s)
		s.refs.Add(1)
		return sOK
	}
	*out = nil
	return eNoInterface
}

func tsfSinkAddRef(s *tsfSink) uintptr { return uintptr(s.refs.Add(1)) }

func tsfSinkRelease(s *tsfSink) uintptr {
	n := s.refs.Add(-1)
	if n == 0 {
		tsfSinksMu.Lock()
		delete(tsfSinks, s)
		tsfSinksMu.Unlock()
		s.pin.Unpin()
	}
	return uintptr(n)
}

// tsfSinkOnEndEdit reads the composition an edit session left, with ec
// its read-only cookie, and posts it when it differs. The cookie is a
// DWORD, whose register's upper half is undefined.
func tsfSinkOnEndEdit(s *tsfSink, context *comObject, ec uintptr, record *comObject) uintptr {
	h := s.host
	if h == nil || context == nil {
		return sOK
	}
	next := readTSFComposition(context, uint32(ec), s.attrs)
	if sameTSFComposition(next, h.tsfCurrent) {
		return sOK
	}
	h.tsfCurrent, h.tsfChanged = next, true
	if hwnd := h.hwnd(); hwnd != 0 && !h.tsfPosted {
		h.tsfPosted = true
		postMessageW.Call(hwnd, wmTSFComposition, 0, 0)
	}
	return sOK
}

func sameTSFComposition(a, b *tsfComposition) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.text != b.text || a.cursor != b.cursor || len(a.clauses) != len(b.clauses) {
		return false
	}
	for i := range a.clauses {
		if a.clauses[i] != b.clauses[i] {
			return false
		}
	}
	return true
}

// adviseTSF watches the TSF context RichEdit made current as it took the
// focus. It does nothing when the thread has no TSF or RichEdit no
// context, as with an IME disabled.
func (h *richEditHost) adviseTSF() {
	if h == nil || h.tsf != nil {
		return
	}
	context := focusedTSFContext()
	if context == nil {
		return
	}
	source := context.query(&iidTfSource)
	if source == nil {
		context.release()
		return
	}
	s := &tsfSink{vtbl: &tsfSinkVtbl, host: h, context: context, source: source}
	s.refs.Store(1)
	s.pin.Pin(s)
	tsfSinksMu.Lock()
	tsfSinks[s] = struct{}{}
	tsfSinksMu.Unlock()
	if failed(source.call(sourceAdviseSink, uintptr(unsafe.Pointer(&iidTfTextEditSink)), uintptr(unsafe.Pointer(s)),
		uintptr(unsafe.Pointer(&s.cookie)))) {
		releaseAll(&source, &context)
		tsfSinkRelease(s)
		return
	}
	s.attrs = displayAttributes()
	h.tsf = s
}

// unadviseTSF stops watching the context.
func (h *richEditHost) unadviseTSF() {
	s := h.tsf
	if s == nil {
		return
	}
	h.tsf = nil
	s.host = nil
	s.source.call(sourceUnadviseSink, uintptr(s.cookie))
	releaseAll(&s.source, &s.context)
	s.attrs.release()
	tsfSinkRelease(s)
}

// isComposing reports whether an IMM32 or TSF composition is active on h,
// including a TSF composition observed in OnEndEdit before wmTSFComposition
// runs.
func (h *richEditHost) isComposing() bool {
	return h != nil && (h.composing || h.tsfCurrent != nil)
}

// terminateTSFComposition has the input method commit what it composes
// in the field's context, as a field losing the focus does: its edit
// session runs, and the sink reads what it left, within the call.
func (h *richEditHost) terminateTSFComposition() {
	s := h.tsf
	if s == nil || h.tsfCurrent == nil {
		return
	}
	if owner := s.context.query(&iidTfContextOwnerCompositionServices); owner != nil {
		owner.call(contextTerminateComposition, 0)
		owner.release()
	}
}

// takeTSFComposition returns the composition the sink saw last, and
// whether it changed since it was last taken. What it saw stays after the
// field loses the focus, which commits its composition.
func (h *richEditHost) takeTSFComposition() (*tsfComposition, bool) {
	changed := h.tsfChanged
	h.tsfChanged, h.tsfPosted = false, false
	return h.tsfCurrent, changed
}

// tsfThreadMgr returns the thread's TSF manager, nil without TSF.
func tsfThreadMgr() *comObject {
	var threadMgr *comObject
	if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTFThreadMgr)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidTfThreadMgr)), uintptr(unsafe.Pointer(&threadMgr))); failed(hr) {
		return nil
	}
	return threadMgr
}

// tsfKeyDown offers a key going down to the input method of the field that has just taken the focus, and reports whether it took the key. TSF looks at a key as GetMessageW gets it, which for this one was before the field had the focus.
func tsfKeyDown(vk, lParam uintptr) bool {
	threadMgr := tsfThreadMgr()
	if threadMgr == nil {
		return false
	}
	defer threadMgr.release()
	keys := threadMgr.query(&iidTfKeystrokeMgr)
	if keys == nil {
		return false
	}
	defer keys.release()
	var eaten int32
	if failed(keys.call(keystrokeMgrTestKeyDown, vk, lParam, uintptr(unsafe.Pointer(&eaten)))) || eaten == 0 {
		return false
	}
	eaten = 0
	return !failed(keys.call(keystrokeMgrKeyDown, vk, lParam, uintptr(unsafe.Pointer(&eaten)))) && eaten != 0
}

// focusedTSFContext returns the thread's focused TSF context: the top of
// its focused document manager, which RichEdit pushes and focuses as it
// takes the focus.
func focusedTSFContext() *comObject {
	threadMgr := tsfThreadMgr()
	if threadMgr == nil {
		return nil
	}
	defer threadMgr.release()
	var docMgr, context *comObject
	if failed(threadMgr.call(threadMgrGetFocus, uintptr(unsafe.Pointer(&docMgr)))) || docMgr == nil {
		return nil
	}
	defer docMgr.release()
	if failed(docMgr.call(documentMgrGetTop, uintptr(unsafe.Pointer(&context)))) {
		return nil
	}
	return context
}

// readTSFComposition reads context's first composition with the read-only
// cookie ec, nil when it has none.
func readTSFComposition(context *comObject, ec uint32, attrs tsfAttributes) *tsfComposition {
	compositions := context.query(&iidTfContextComposition)
	if compositions == nil {
		return nil
	}
	defer compositions.release()
	var enum *comObject
	if failed(compositions.call(contextEnumCompositions, uintptr(unsafe.Pointer(&enum)))) || enum == nil {
		return nil
	}
	defer enum.release()
	var view *comObject
	var fetched uint32
	if enum.call(enumNext, 1, uintptr(unsafe.Pointer(&view)), uintptr(unsafe.Pointer(&fetched))) != sOK || fetched == 0 || view == nil {
		return nil
	}
	defer view.release()
	var rng *comObject
	if failed(view.call(compositionViewGetRange, uintptr(unsafe.Pointer(&rng)))) || rng == nil {
		return nil
	}
	defer rng.release()
	start, length, ok := rangeExtent(rng)
	if !ok || length <= 0 {
		return nil
	}
	buf := make([]uint16, length)
	var got uint32
	if failed(rng.call(rangeGetText, uintptr(ec), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&got)))) {
		return nil
	}
	buf = buf[:min(int(got), len(buf))]
	if len(buf) == 0 {
		return nil
	}
	c := &tsfComposition{text: string(utf16.Decode(buf)), cursor: len(buf)}
	if caret, ok := selectionCaret(context, ec); ok {
		c.cursor = min(max(caret-start, 0), len(buf))
	}
	c.clauses = displayClauses(context, ec, attrs, rng, start, len(buf))
	return c
}

// rangeExtent returns a range's start and length in the document, in
// UTF-16 units.
func rangeExtent(rng *comObject) (start, length int, ok bool) {
	acp := rng.query(&iidTfRangeACP)
	if acp == nil {
		return 0, 0, false
	}
	defer acp.release()
	var s, n int32
	if failed(acp.call(rangeACPGetExtent, uintptr(unsafe.Pointer(&s)), uintptr(unsafe.Pointer(&n)))) {
		return 0, 0, false
	}
	return int(s), int(n), true
}

// selectionCaret returns the default selection's active end in the
// document, in UTF-16 units.
func selectionCaret(context *comObject, ec uint32) (int, bool) {
	var sel tfSelection
	var fetched uint32
	if failed(context.call(contextGetSelection, uintptr(ec), tfDefaultSelection, 1, uintptr(unsafe.Pointer(&sel)),
		uintptr(unsafe.Pointer(&fetched)))) || fetched == 0 || sel.rng == nil {
		return 0, false
	}
	defer sel.rng.release()
	start, length, ok := rangeExtent(sel.rng)
	if !ok {
		return 0, false
	}
	if sel.activeEnd == tfAEStart {
		return start, true
	}
	return start + length, true
}

// displayClauses returns the clauses the input method's display
// attributes style over the composition's range, which starts at start
// and is n units long, covering it in order: a part without an attribute
// is solid, as a field draws a composition its input method does not
// style. It returns nil when no part has one.
func displayClauses(context *comObject, ec uint32, attrs tsfAttributes, composition *comObject, start, n int) []driver.CompositionClause {
	var prop *comObject
	if failed(context.call(contextGetProperty, uintptr(unsafe.Pointer(&guidPropAttribute)), uintptr(unsafe.Pointer(&prop)))) || prop == nil {
		return nil
	}
	defer prop.release()
	var ranges *comObject
	if failed(prop.call(propertyEnumRanges, uintptr(ec), uintptr(unsafe.Pointer(&ranges)), composition.ptr())) || ranges == nil {
		return nil
	}
	defer ranges.release()
	var clauses []driver.CompositionClause
	styled := false
	at := 0
	for {
		var rng *comObject
		var fetched uint32
		if ranges.call(enumNext, 1, uintptr(unsafe.Pointer(&rng)), uintptr(unsafe.Pointer(&fetched))) != sOK || fetched == 0 || rng == nil {
			break
		}
		s, length, ok := rangeExtent(rng)
		clause := driver.CompositionClause{}
		if da, found := attrs.at(prop, ec, rng); found {
			clause, styled = clauseOf(da), true
		}
		rng.release()
		if !ok {
			continue
		}
		from, to := min(max(s-start, at), n), min(max(s-start+length, 0), n)
		if from >= to {
			continue
		}
		if from > at {
			clauses = append(clauses, driver.CompositionClause{Range: driver.TextRange{Start: at, End: from}})
		}
		clause.Range = driver.TextRange{Start: from, End: to}
		clauses = append(clauses, clause)
		at = to
	}
	if !styled {
		return nil
	}
	if at < n {
		clauses = append(clauses, driver.CompositionClause{Range: driver.TextRange{Start: at, End: n}})
	}
	return clauses
}

// tsfAttributes turns a range's display attribute property into the
// TF_DISPLAYATTRIBUTE its input method describes.
type tsfAttributes struct {
	categories, display *comObject
}

// displayAttributes returns the thread's category and display attribute
// managers, which TSF keeps per thread; a nil one finds nothing.
func displayAttributes() tsfAttributes {
	var a tsfAttributes
	coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTFCategoryMgr)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidTfCategoryMgr)), uintptr(unsafe.Pointer(&a.categories)))
	coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTFDisplayAttributeMgr)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidTfDisplayAttributeMgr)), uintptr(unsafe.Pointer(&a.display)))
	return a
}

// at reads the display attribute over rng.
func (a tsfAttributes) at(prop *comObject, ec uint32, rng *comObject) (tfDisplayAttribute, bool) {
	var da tfDisplayAttribute
	if a.categories == nil || a.display == nil {
		return da, false
	}
	var v fullVariant
	if failed(prop.call(propertyGetValue, uintptr(ec), rng.ptr(), uintptr(unsafe.Pointer(&v)))) {
		return da, false
	}
	defer variantClear.Call(uintptr(unsafe.Pointer(&v)))
	if v.vt != vtI4 {
		return da, false
	}
	atom := uint32(v.val[0])
	var g guid
	if a.categories.call(categoryMgrGetGUID, uintptr(atom), uintptr(unsafe.Pointer(&g))) != sOK {
		return da, false
	}
	var info *comObject
	if failed(a.display.call(displayAttributeMgrGetInfo, uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&info)), 0)) || info == nil {
		return da, false
	}
	defer info.release()
	if failed(info.call(displayAttributeInfoGetAttrInf, uintptr(unsafe.Pointer(&da)))) {
		return da, false
	}
	return da, true
}

func (a *tsfAttributes) release() {
	releaseAll(&a.categories, &a.display)
}

// clauseOf is the clause a TF_DISPLAYATTRIBUTE styles.
func clauseOf(da tfDisplayAttribute) driver.CompositionClause {
	c := driver.CompositionClause{Thick: da.boldLine != 0,
		Color: tfColor(da.text), Background: tfColor(da.background), LineColor: tfColor(da.line)}
	switch da.lineStyle {
	case tfLSNone:
		c.Underline = driver.CompositionUnderlineNone
	case tfLSDot:
		c.Underline = driver.CompositionUnderlineDotted
	case tfLSDash:
		c.Underline = driver.CompositionUnderlineDashed
	case tfLSSquiggle:
		c.Underline = driver.CompositionUnderlineWavy
	default:
		c.Underline = driver.CompositionUnderlineSolid
	}
	return c
}

// tfColor is a TF_DA_COLOR as a Color, 0 for TF_CT_NONE: the field's own.
func tfColor(c tfDAColor) driver.Color {
	var ref uint32
	switch c.kind {
	case tfCTColorRef:
		ref = c.value
	case tfCTSysColor:
		r, _, _ := richEditGetSysColor.Call(uintptr(c.value))
		ref = uint32(r)
	default:
		return 0
	}
	// A COLORREF is 0x00BBGGRR.
	return driver.Color(ref&0xff)<<24 | driver.Color(ref>>8&0xff)<<16 | driver.Color(ref>>16&0xff)<<8 | 0xff
}

// applyTSFComposition shows the composition the field's TSF context left,
// as ime shows IMM32's, or ends it when ended says the field gave up the
// focus. A composition IMM32 shows keeps it.
func (in *textInput) applyTSFComposition(ended bool) {
	if ended {
		defer in.endKeyWait()
	}
	re := in.re
	if re == nil {
		return
	}
	c, changed := re.takeTSFComposition()
	if ended {
		c, changed = nil, changed || re.tsfComposing
		re.tsfCurrent = nil
	}
	if !changed || re.composing && !re.tsfComposing {
		return
	}
	w := in.w
	in.syncFromRichEdit()
	if c == nil {
		if !re.tsfComposing {
			in.reportRichEditText()
			return
		}
		re.composing, re.tsfComposing = false, false
		in.model.composition = nil
		in.reportRichEditText()
		in.reportSelection()
		in.reveal()
		in.compose()
		w.invalidate()
		return
	}
	re.composing, re.tsfComposing = true, true
	in.model.composition = &imeText{text: c.text, cursor: utf16ToByte(c.text, uint32(c.cursor)), clauses: c.clauses}
	in.reportSelection()
	in.wakeCaret()
	in.reveal()
	in.compose()
	w.invalidate()
	w.placeIME()
}

// The place of the input method's windows, by the app's composition box.
//
// A field the app draws over, such as base/terminal's hidden input, shows
// what an input method composes where the app draws it, at
// InputConfig.CompositionBox, not where RichEdit lays the field's text out,
// which can have text the app keeps, scroll, and take other fonts. RichEdit
// answers TSF's ITfContextView::GetTextExt and GetScreenExt, which input
// methods place their windows by, through ITextHost::TxClientToScreen: the
// range's top-left corner and then its bottom-right, in its client pixels.
// So the host maps what is above the middle of the caret's line to the
// box's top-left corner and what is below to its bottom-right, and the
// input method reads the box, whatever range it asks about, as Windows
// Terminal answers GetTextExt with its cursor: its windows stay put as the
// composition changes. IMM32's windows go by the box as well (placeIME).

// compositionBox returns the field's composition box in window pixels.
func (in *textInput) compositionBox() (topLeft, bottomRight point, ok bool) {
	b := in.config.CompositionBox
	if !hasCompositionBox(b) || in.w == nil {
		return point{}, point{}, false
	}
	world := in.toSurface()
	scale := in.w.scale
	if scale <= 0 {
		scale = 1
	}
	px := func(x, y driver.Points) point {
		gx, gy := world.apply(float64(x), float64(y))
		return point{int32(math.Round(gx * scale)), int32(math.Round(gy * scale))}
	}
	o := b.Origin
	return px(o.X, o.Y), px(o.X+b.Size.Width, o.Y+b.Size.Height), true
}

// compositionBoxCorner maps the RichEdit client point pt to the screen
// corner of the field's composition box it stands for, and reports whether
// the field has one.
func (h *richEditHost) compositionBoxCorner(pt *point) bool {
	if pt == nil || h == nil || h.in == nil || h.in.w == nil || h.in.w.hwnd == 0 {
		return false
	}
	topLeft, bottomRight, ok := h.in.compositionBox()
	if !ok {
		return false
	}
	middle := max(h.clientRect().Bottom/2, 1)
	if h.caret.hasPos && h.caret.h > 0 {
		middle = h.caret.y + h.caret.h/2
	}
	corner := bottomRight
	if pt.Y < middle {
		corner = topLeft
	}
	r, _, _ := clientToScreen.Call(h.in.w.hwnd, uintptr(unsafe.Pointer(&corner)))
	if r == 0 {
		return false
	}
	*pt = corner
	return true
}
