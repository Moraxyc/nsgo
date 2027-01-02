//go:build windows

package windows

import (
	"unsafe"
)

// Text dropped on a field: a drag that carries text but no files or value goes to the field under the pointer through the IDropTarget of its RichEdit, which follows the pointer with a caret, inserts the text there within the field's limits, and moves a selection dragged inside its own field. The window's drop target passes the drag on, so files and values keep their own destinations.

// IDropTarget's methods.
const (
	dropTargetEnter = 3
	dropTargetOver  = 4
	dropTargetLeave = 5
	dropTargetDrop  = 6
)

// textDrag is a drag of text over the window, and the field it is over.
type textDrag struct {
	data   *comObject // the drag's IDataObject, nil while none carries text
	field  *textInput
	target *comObject // the field's RichEdit's IDropTarget
}

func unicodeTextFormat() formatEtc {
	return formatEtc{format: cfUnicodeText, aspect: dvAspectContent, index: -1, tymed: tymedHGlobal}
}

// enterText starts following a drag whose data holds text.
func (t *dropTarget) enterText(data *comObject) {
	t.endText()
	if data == nil {
		return
	}
	f := unicodeTextFormat()
	if data.call(dataQueryGetData, uintptr(unsafe.Pointer(&f))) == sOK {
		data.addRef()
		t.text.data = data
	}
}

// overText tells the field at the screen pixel at of the drag, and the one it left, and answers with the field's effect.
func (t *dropTarget) overText(at point, effect *uint32) {
	field := t.textFieldAt(at)
	entered := field != t.text.field
	if entered {
		t.leaveText()
		if field != nil {
			t.text.target = field.dropTarget()
			if t.text.target != nil {
				t.text.field = field
			}
		}
	}
	target := t.text.target
	if target == nil {
		*effect = dropEffectNone
		return
	}
	if entered {
		target.call(dropTargetEnter, append(append([]uintptr{t.text.data.ptr(), t.keys}, pointWords(at)...), uintptr(unsafe.Pointer(effect)))...)
		return
	}
	target.call(dropTargetOver, append(append([]uintptr{t.keys}, pointWords(at)...), uintptr(unsafe.Pointer(effect)))...)
}

// dropText drops the text on the field at the screen pixel at, which takes the focus.
func (t *dropTarget) dropText(data *comObject, at point, effect *uint32) {
	allowed := *effect
	t.overText(at, effect)
	field, target := t.text.field, t.text.target
	if target != nil && *effect != dropEffectNone {
		*effect = allowed
		target.addRef()
		// The drop ends the drag in RichEdit, which gets no DragLeave after it.
		t.text.field, t.text.target = nil, nil
		if field.focusable() {
			t.w.setFocus(field)
		}
		target.call(dropTargetDrop, append(append([]uintptr{data.ptr(), t.keys}, pointWords(at)...), uintptr(unsafe.Pointer(effect)))...)
		target.release()
		target.release()
	}
	t.endText()
}

// leaveText tells the field under the drag that it left.
func (t *dropTarget) leaveText() {
	target := t.text.target
	t.text.field, t.text.target = nil, nil
	if target != nil {
		target.call(dropTargetLeave)
		target.release()
	}
}

// endText forgets the drag.
func (t *dropTarget) endText() {
	t.leaveText()
	data := t.text.data
	t.text.data = nil
	data.release()
}

// textFieldAt returns the editable field at a screen pixel, within the newest modal.
func (t *dropTarget) textFieldAt(at point) *textInput {
	w := t.w
	if w == nil || w.drop != t || w.hwnd == 0 {
		return nil
	}
	root := w.view(w.root)
	if root == nil {
		return nil
	}
	screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&at)))
	if w.alert != nil {
		return w.fieldAt(w.point(at.X, at.Y))
	}
	v := pick(root, w.point(at.X, at.Y))
	if v == nil || v.field == nil || !v.field.editable() || !isAncestor(w.focusScope(), v) {
		return nil
	}
	return v.field
}

// dropTarget returns the IDropTarget of the field's RichEdit, nil without one. The caller releases it.
func (in *textInput) dropTarget() (target *comObject) {
	re := in.ensureRichEdit()
	if re == nil || re.ts2 == nil || failed(re.ts2.call(tsTxGetDropTarget, uintptr(unsafe.Pointer(&target)))) {
		return nil
	}
	return target
}
