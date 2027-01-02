//go:build windows

package windows

import (
	"slices"
	"unsafe"

	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The dialogs the window draws itself, an alert or the camera's card, in the UI Automation tree. No view draws them, so their providers stand for the dialog and a part of it: part 0 is the dialog, the root's only child while it shows, and its message, an alert's text field and its buttons are inside. They go with the dialog: a client that holds one hears that it is gone, not what the next dialog says.

const (
	dialogMessagePart = 1
	dialogFieldPart   = 2
	dialogButtonPart  = 3 // the first button's, the others' after it
)

// drawnDialog is a dialog the window draws over its views.
type drawnDialog interface {
	// accessElements holds the parts' providers, made on demand.
	accessElements() *[]*uiaElement
	// accessID tells the dialog from every other the window draws, in runtime IDs.
	accessID() [2]int32
	accessParts() dialogParts
	// accessField returns the dialog's text field, nil without one.
	accessField() *textInput
	// accessBoxes returns the parts' boxes, laid out for a surface of size.
	accessBoxes(w *window, size driver.Size) dialogBoxes
	// pressButton presses the button at index i, as a click on it does.
	pressButton(w *window, i int)
	// focusButton gives the button at index i the keys, if it can take them, or the field for -1.
	focusButton(w *window, i int)
}

// dialogParts is what a drawn dialog says. A dialog without a name is named by its message.
type dialogParts struct {
	name, message, field string // field is the text field's name
	buttons              []dialogButton
	focus                int // the index of the button that has the keys, -1 for the field
}

// focusPart is the part with the keys.
func (p dialogParts) focusPart() int {
	if p.focus < 0 {
		return dialogFieldPart
	}
	return dialogButtonPart + p.focus
}

type dialogButton struct {
	label               string
	disabled, focusable bool
}

type dialogBoxes struct {
	card, message, field rectF
	buttons              []rectF
}

func (s *shownAlert) accessElements() *[]*uiaElement { return &s.uia }

func (s *shownAlert) accessID() [2]int32 { return [2]int32{0, int32(s.config.ID)} }

func (s *shownAlert) accessParts() dialogParts {
	p := dialogParts{name: s.config.Title, message: s.config.Message, focus: s.focus}
	if s.field != nil {
		p.field = s.alertFieldName()
	}
	for i, l := range s.labels {
		off := s.disabled(i)
		p.buttons = append(p.buttons, dialogButton{label: l, disabled: off, focusable: !off})
	}
	return p
}

func (s *shownAlert) accessField() *textInput { return s.field }

func (s *shownAlert) accessBoxes(w *window, size driver.Size) dialogBoxes {
	s.layout(size, w.rtl)
	top := s.messageTop()
	return dialogBoxes{card: s.card, message: rectF{s.card.left + alertPad, top, s.card.right - alertPad, top + s.messageShown}, field: s.fieldBox, buttons: s.buttons}
}

func (s *shownAlert) pressButton(w *window, i int) { w.chooseAlert(i) }

func (s *shownAlert) focusButton(w *window, i int) { w.focusAlert(i) }

// The camera's buttons, in the order they are read.
const (
	scanCancelButton = iota
	scanShutterButton
)

func (sc *shownScanner) accessElements() *[]*uiaElement { return &sc.uia }

func (sc *shownScanner) accessID() [2]int32 { return [2]int32{1, int32(sc.id)} }

// accessParts names the card, which shows no title, as macOS and Linux title their camera windows. The shutter, the default button, has the keys from the start, though it takes no photo before a frame shows.
func (sc *shownScanner) accessParts() dialogParts {
	msgs, cancel := locales.In(sc.w.language), scanCancelLabel(sc.w.language)
	if sc.photo == nil {
		return dialogParts{name: msgs.ScanCode(), buttons: []dialogButton{{label: cancel, focusable: true}}, focus: sc.focus}
	}
	ready := sc.hasFrame()
	return dialogParts{name: msgs.TakePhoto(), focus: sc.focus,
		buttons: []dialogButton{{label: cancel, focusable: true}, {label: msgs.TakePhoto(), focusable: ready || sc.focus == scanShutterButton, disabled: !ready}}}
}

func (sc *shownScanner) accessField() *textInput { return nil }

func (sc *shownScanner) accessBoxes(_ *window, size driver.Size) dialogBoxes {
	sc.layout(size)
	b := dialogBoxes{card: sc.card, buttons: []rectF{sc.cancelBtn}}
	if sc.photo != nil {
		b.buttons = append(b.buttons, sc.shutterBtn)
	}
	return b
}

func (sc *shownScanner) pressButton(w *window, i int) {
	if i == scanShutterButton {
		w.shootPhoto(sc)
		return
	}
	w.finishScanner(sc, nil, "")
}

func (sc *shownScanner) focusButton(w *window, i int) {
	if i == sc.focus || i == scanShutterButton && !sc.hasFrame() {
		return
	}
	sc.focus = i
	w.dialogFocusChanged(sc)
	w.redrawAll()
}

// shutterEnabled tells clients the shutter takes a photo now, as the first frame shows.
func (sc *shownScanner) shutterEnabled() {
	sc.w.dialogButtonEnabled(sc, scanShutterButton, true)
}

// dialogButtonEnabled tells clients d's button at index i went on or off, if d has the keys.
func (w *window) dialogButtonEnabled(d drawnDialog, i int, on bool) {
	if w.drawnDialog() == d && uiaListening() {
		var was, now variant
		was.setBool(!on)
		now.setBool(on)
		w.dialogElement(d, dialogButtonPart+i).raise(propIsEnabled, &was, &now)
	}
}

// drawnDialog returns the dialog the window draws that has the pointer and the keys, nil for none: the camera's card takes them before an alert.
func (w *window) drawnDialog() drawnDialog {
	if w.scanner != nil {
		return w.scanner
	}
	if w.alert != nil {
		return w.alert
	}
	return nil
}

// dialogElement returns the provider of d's part, made once.
func (w *window) dialogElement(d drawnDialog, part int) *uiaElement {
	made := d.accessElements()
	if n := part + 1 - len(*made); n > 0 {
		*made = append(*made, make([]*uiaElement, n)...)
	}
	if (*made)[part] == nil {
		e := &uiaElement{w: w, dialog: d, part: part}
		e.setVtbls()
		(*made)[part] = e
	}
	return (*made)[part]
}

// dialogButton returns the index of the button e stands for, -1 for none.
func (e *uiaElement) dialogButton() int { return max(e.part-dialogButtonPart, -1) }

// dialogSpec returns what element e of a drawn dialog exposes.
func (e *uiaElement) dialogSpec() uiaSpec {
	p := e.dialog.accessParts()
	spec := uiaSpec{enabled: true, toggle: -1}
	switch i := e.dialogButton(); {
	case i >= 0:
		b := p.buttons[i]
		spec.control, spec.name, spec.enabled = ctButton, b.label, !b.disabled
		spec.invoke, spec.focusable, spec.focused = true, b.focusable, i == p.focus
	case e.part == dialogFieldPart:
		spec.control, spec.name = ctEdit, p.field
		spec.focusable, spec.focused, spec.password = true, p.focus < 0, e.dialog.accessField().masked()
	case e.part == dialogMessagePart:
		spec.control, spec.name = ctText, p.message
	default:
		spec.control, spec.name, spec.dialog = ctWindow, p.name, true
		if spec.name == "" {
			spec.name = p.message
		}
	}
	return spec
}

// dialogChildren returns the elements inside element e of a drawn dialog, as they are read: the dialog's message, its field, then its buttons.
func (e *uiaElement) dialogChildren() []*uiaElement {
	if e.part != 0 {
		return nil
	}
	var out []*uiaElement
	p := e.dialog.accessParts()
	if p.message != "" {
		out = append(out, e.w.dialogElement(e.dialog, dialogMessagePart))
	}
	if e.dialog.accessField() != nil {
		out = append(out, e.w.dialogElement(e.dialog, dialogFieldPart))
	}
	for i := range p.buttons {
		out = append(out, e.w.dialogElement(e.dialog, dialogButtonPart+i))
	}
	return out
}

// dialogBounds returns the box of element e of a drawn dialog in the surface, laid out for its size now, which no frame may have drawn yet.
func (e *uiaElement) dialogBounds() driver.Bounds {
	boxes := e.dialog.accessBoxes(e.w, e.w.clientSize())
	r := boxes.card
	if i := e.dialogButton(); i >= 0 {
		r = boxes.buttons[i]
	} else if e.part == dialogFieldPart {
		r = boxes.field
	} else if e.part == dialogMessagePart {
		r = boxes.message
	}
	return driver.Bounds{Origin: driver.Point{X: driver.Points(r.left), Y: driver.Points(r.top)},
		Size: driver.Size{Width: driver.Points(r.right - r.left), Height: driver.Points(r.bottom - r.top)}}
}

// dialogFromPoint returns the innermost element of the drawn dialog d at p, in the surface, or nil on the scrim around it.
func (w *window) dialogFromPoint(d drawnDialog, p driver.Point) *uiaElement {
	dialog := w.dialogElement(d, 0)
	for _, e := range append(dialog.dialogChildren(), dialog) {
		if e.dialogBounds().Contains(p) {
			return e
		}
	}
	return nil
}

// pressDialogButton presses the button e stands for. The press waits for a message of its own: Invoke must return at once, and a press that closes the dialog disconnects the provider it was called on.
func (e *uiaElement) pressDialogButton() {
	w, d, i := e.w, e.dialog, e.dialogButton()
	w.post(func() {
		if w.drawnDialog() == d && i >= 0 {
			d.pressButton(w, i)
		}
	})
}

// dialogFocusChanged tells clients the focus is on d's focused button or its field, if d has the keys.
func (w *window) dialogFocusChanged(d drawnDialog) {
	if w.drawnDialog() == d && uiaListening() {
		e := w.dialogElement(d, d.accessParts().focusPart())
		uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventFocusChanged)
	}
}

// dialogAccessShown puts the drawn dialog d, which shows now, in the tree instead of the views, with the focus on its field or button.
func (w *window) dialogAccessShown(d drawnDialog) {
	w.uiaChildren = nil
	w.structureChanged()
	w.dialogFocusChanged(d)
}

// dialogAccessClosed takes the drawn dialog d, which closed, out of the tree, which has the views again, or a dialog that was under d.
func (w *window) dialogAccessClosed(d drawnDialog) {
	w.uiaChildren = nil
	forgetDialogElements(d)
	w.structureChanged()
}

// dialogFocusReturned tells clients which element has the focus once a drawn dialog closed: the button of a dialog still showing, or the canvas part or view that kept it under the dialog.
func (w *window) dialogFocusReturned() {
	if d := w.drawnDialog(); d != nil {
		w.dialogFocusChanged(d)
		return
	}
	if v := w.view(w.axFocusView); v != nil && w.axFocusPart > 0 {
		w.focusCanvasNode(v, w.axFocusNodeID)
		return
	}
	w.uiaFocusChanged(w.focusedView())
}

// forgetDialogElements disconnects d's providers, the dialog's last, as forgetParts does a view's.
func forgetDialogElements(d drawnDialog) {
	made := d.accessElements()
	for _, e := range slices.Backward(*made) {
		if e != nil {
			e.disconnected.Store(true)
			disconnectUIAProvider(e)
		}
	}
	*made = nil
}
