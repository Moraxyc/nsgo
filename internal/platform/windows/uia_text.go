//go:build windows

package windows

import (
	"runtime"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func (in *textInput) uiaDocument() driver.AccessibilityDocument {
	if in.masked() {
		return driver.AccessibilityDocument{}
	}
	if in.v != nil && in.v.viewProps().Document != nil {
		return *in.v.viewProps().Document
	}
	return driver.AccessibilityDocument{Text: in.model.text, Selection: in.selectionUnits()}
}

func (in *textInput) uiaSelectionMoved() {
	if in.w == nil || in.v == nil || in.v.viewProps().Document != nil || in.masked() || in.w.uia == nil {
		return
	}
	if e := in.w.fieldElement(in); e != nil && uiaListening() {
		if sel := in.selectionUnits(); sel != in.uiaSelection {
			in.uiaSelection = sel
			uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventTextSelectionChanged)
		}
	}
}

func (w *window) uiaDocumentChanged(v *view, old *driver.AccessibilityDocument) {
	d := v.viewProps().Document
	e := w.uia[uiaKey(v.id, 0)]
	if d == nil || e == nil || v.field == nil || v.field.masked() || !uiaListening() {
		return
	}
	if old == nil || d.Text != old.Text {
		e.raiseString(propValueValue, "", d.Text)
		uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventTextChanged)
	}
	if old == nil || d.Selection != old.Selection {
		uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventTextSelectionChanged)
	}
}

const uiaBadArgument = 0x80070057

var uiaTextVtbl [16]uintptr
var uiaTextRangeVtbl [21]uintptr

func init() {
	// UiaPoint and VARIANT are passed by value. On 386 the callee must pop each word even for unsupported calls.
	pointSlot := syscall.NewCallback(func(i *uiaIface, point uintptr, out **uiaTextRange) uintptr { return eNotImpl })
	attrSlot := syscall.NewCallback(func(r *uiaTextRange, id, attr, back uintptr, out **uiaTextRange) uintptr { return eNotImpl })
	if runtime.GOARCH == "386" {
		pointSlot = syscall.NewCallback(func(i *uiaIface, a, b, c, d uintptr, out **uiaTextRange) uintptr { return eNotImpl })
		attrSlot = syscall.NewCallback(func(r *uiaTextRange, id, a, b, c, d, back uintptr, out **uiaTextRange) uintptr { return eNotImpl })
	}
	uiaTextVtbl = [16]uintptr{
		syscall.NewCallback(uiaQueryInterface), syscall.NewCallback(uiaAddRef), syscall.NewCallback(uiaRelease),
		syscall.NewCallback(uiaTextSelection), syscall.NewCallback(uiaTextVisible),
		syscall.NewCallback(func(i *uiaIface, child uintptr, out **uiaTextRange) uintptr { return uiaBadArgument }),
		pointSlot, syscall.NewCallback(uiaTextDocument),
		syscall.NewCallback(func(i *uiaIface, out *int32) uintptr { *out = 1; return sOK }),
	}
	unsupported := syscall.NewCallback(func(r *uiaTextRange) uintptr { return eNotImpl })
	uiaTextRangeVtbl = [21]uintptr{
		syscall.NewCallback(uiaTextQuery), syscall.NewCallback(uiaTextAddRef), syscall.NewCallback(uiaTextRelease),
		syscall.NewCallback(uiaTextClone), syscall.NewCallback(uiaTextCompare), syscall.NewCallback(uiaTextCompareEndpoints),
		syscall.NewCallback(uiaTextExpand), attrSlot, syscall.NewCallback(uiaTextFind), syscall.NewCallback(uiaTextAttribute),
		syscall.NewCallback(uiaTextBounds), syscall.NewCallback(uiaTextEnclosing), syscall.NewCallback(uiaTextRead),
		syscall.NewCallback(uiaTextMove), syscall.NewCallback(uiaTextMoveEndpoint), syscall.NewCallback(uiaTextSetEndpoint),
		syscall.NewCallback(uiaTextSelect), unsupported, unsupported,
		syscall.NewCallback(func(r *uiaTextRange, align uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(r *uiaTextRange, out *uintptr) uintptr { *out = 0; return sOK }),
	}
}

// Each range is a separate COM object. A client can hold it across keystrokes, masking or removal, so it resolves its provider and clamps its endpoints on each read.
type uiaTextRange struct {
	vtbl *[21]uintptr
	el   *uiaElement
	span driver.TextRange
}

// Guarded by uiaElementsMu, like uiaElements.
var uiaTextRanges = map[*uiaTextRange]uintptr{}

func newTextRange(e *uiaElement, span driver.TextRange) *uiaTextRange {
	r := &uiaTextRange{vtbl: &uiaTextRangeVtbl, el: e, span: span}
	uiaTextAddRef(r)
	return r
}

func uiaTextAddRef(r *uiaTextRange) uintptr {
	uiaElementsMu.Lock()
	defer uiaElementsMu.Unlock()
	uiaTextRanges[r]++
	return uiaTextRanges[r]
}

func uiaTextRelease(r *uiaTextRange) uintptr {
	uiaElementsMu.Lock()
	defer uiaElementsMu.Unlock()
	n := uiaTextRanges[r] - 1
	if n == 0 {
		delete(uiaTextRanges, r)
	} else {
		uiaTextRanges[r] = n
	}
	return n
}

func uiaTextQuery(r *uiaTextRange, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil || iid == nil {
		return ePointer
	}
	*out = nil
	if *iid != iidUnknown && *iid != iidTextRangeProvider {
		return eNoInterface
	}
	*out = unsafe.Pointer(r)
	uiaTextAddRef(r)
	return sOK
}

func (e *uiaElement) textField() *textInput {
	in := e.field()
	if in == nil || in.masked() {
		return nil
	}
	return in
}

func uiaTextSelection(i *uiaIface, out *uintptr) uintptr {
	in := i.el.textField()
	if in == nil {
		return uiaElementGone
	}
	return uiaTextArray(newTextRange(i.el, in.uiaDocument().Selection), out)
}

func uiaTextDocument(i *uiaIface, out **uiaTextRange) uintptr {
	in := i.el.textField()
	if in == nil {
		return uiaElementGone
	}
	*out = newTextRange(i.el, driver.TextRange{End: driver.UTF16Len(in.uiaDocument().Text)})
	return sOK
}

func uiaTextVisible(i *uiaIface, out *uintptr) uintptr {
	var r *uiaTextRange
	if hr := uiaTextDocument(i, &r); hr != sOK {
		return hr
	}
	return uiaTextArray(r, out)
}

func uiaTextArray(r *uiaTextRange, out *uintptr) uintptr {
	arr, _, _ := safeArrayCreateVector.Call(vtUnknown, 0, 1)
	if arr == 0 {
		uiaTextRelease(r)
		return eOutOfMemory
	}
	var data **uiaTextRange
	if hr, _, _ := safeArrayAccessData.Call(arr, uintptr(unsafe.Pointer(&data))); hr != 0 {
		safeArrayDestroy.Call(arr)
		uiaTextRelease(r)
		return hr
	}
	*data = r
	safeArrayUnaccessData.Call(arr)
	*out = arr
	return sOK
}

func uiaTextBounds(r *uiaTextRange, out *uintptr) uintptr {
	in := r.el.textField()
	if in == nil {
		return uiaElementGone
	}
	boxes := []uiaRect{r.el.screenBounds()}
	if doc := in.v.viewProps().Document; doc != nil && in.v.parent != nil {
		boxes = r.el.w.documentRects(doc, r.span)
		if len(boxes) == 0 {
			boxes = []uiaRect{r.el.w.element(in.v.parent.id, 0).screenBounds()}
		}
	} else if rects := in.re.rangeRects(r.span.Start, r.span.End); len(rects) > 0 {
		// The field's own text, where RichEdit lays it out.
		c := in.config.Content.Origin
		boxes = boxes[:0]
		for _, b := range rects {
			b.Origin.X += c.X
			b.Origin.Y += c.Y
			box, _ := in.v.placed(b)
			boxes = append(boxes, r.el.w.screenRect(box))
		}
	}
	arr, _, _ := safeArrayCreateVector.Call(vtR8, 0, uintptr(4*len(boxes)))
	if arr == 0 {
		return eOutOfMemory
	}
	var data *uiaRect
	if hr, _, _ := safeArrayAccessData.Call(arr, uintptr(unsafe.Pointer(&data))); hr != 0 {
		safeArrayDestroy.Call(arr)
		return hr
	}
	copy(unsafe.Slice(data, len(boxes)), boxes)
	safeArrayUnaccessData.Call(arr)
	*out = arr
	return sOK
}

// documentRects are the screen boxes where a custom editor's document shows its range r: each line of each text showing it, or the whole of another view; none when no run shows it.
func (w *window) documentRects(doc *driver.AccessibilityDocument, r driver.TextRange) []uiaRect {
	var out []uiaRect
	for _, p := range doc.Pieces(r) {
		t := w.view(p.View)
		if t == nil || t.deleted {
			continue
		}
		var boxes []driver.Bounds
		if t.kind == driver.KindText && t.text != nil {
			boxes = driver.PieceRects(t.text, t.content, p)
		} else {
			boxes = []driver.Bounds{{Size: t.frame.Size}}
		}
		for _, b := range boxes {
			box, _ := t.placed(b)
			out = append(out, w.screenRect(box))
		}
	}
	return out
}

func uiaTextEnclosing(r *uiaTextRange, out *unsafe.Pointer) uintptr {
	if r.el.textField() == nil {
		return uiaElementGone
	}
	r.el.addRef()
	*out = unsafe.Pointer(&r.el.simple)
	return sOK
}

func uiaTextSelect(r *uiaTextRange) uintptr {
	in := r.el.textField()
	if in == nil {
		return uiaElementGone
	}
	if in.v.viewProps().Document != nil {
		return eNotImpl
	}
	in.selectRange(r.span)
	return sOK
}

func uiaTextAttribute(r *uiaTextRange, id uintptr, out *variant) uintptr {
	in := r.el.textField()
	if in == nil {
		return uiaElementGone
	}
	*out = variant{}
	if id == 40015 {
		out.setBool(in.config.Readonly)
	}
	return sOK
}
