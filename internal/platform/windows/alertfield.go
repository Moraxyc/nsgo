//go:build windows

package windows

import (
	"cmp"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The text field of an alert is the editor an input view has (input.go), in a view of its own outside the tree: it has the window's focus, and with it the caret, the input method, the clipboard and the edit menu, as any field does. While it is there the views cannot take the focus: what would have moved it decides who gets it back once the alert closes (focusField, heldView).

const (
	alertFieldH   = 32 // at the default text size
	alertFieldPad = 10
)

// alertField returns the field of the alert showing, or nil.
func (w *window) alertField() *textInput {
	if w.alert == nil {
		return nil
	}
	return w.alert.field
}

// heldView is the view with the focus or, under an alert with a field, the one that gets it back as the alert closes.
func (w *window) heldView() *view {
	if w.alertField() == nil {
		return w.focusedView()
	}
	if in := w.alertRestore; in != nil && !in.v.deleted {
		return in.v
	}
	return w.controlFocus
}

// addAlertField gives the alert showing the field it asks for, with the focus.
func (w *window) addAlertField() {
	s := w.alert
	if s.config.Input == nil || s.config.Sheet {
		return
	}
	v := &view{window: w, kind: driver.KindInput}
	in := newTextInput(w, v)
	v.field, s.field, s.focus = in, in, -1
	s.layout(w.clientSize(), w.rtl)
	in.setValue(s.config.Input.Value, 0)
	in.fs.Events = 1 << driver.EventChangeText
	in.fs.Dispatch = func(driver.Event) { w.alertTextChanged(s) }
	// A page keeps the keyboard until the window takes it back.
	if wh := webViews.Load(); wh != nil {
		wh.blurFocused(w)
	}
	w.moveFocus(in, false)
	if s.config.Input.SelectAll {
		in.selectAll()
	} else {
		end := driver.UTF16Len(in.model.text)
		in.selectRange(driver.TextRange{Start: end, End: end})
	}
	in.reveal()
	s.waiting = s.config.Input.Required && s.text() == ""
}

// text is the field's text, without what an input method still composes.
func (s *shownAlert) text() string {
	if s.field == nil {
		return ""
	}
	return s.field.fs.Known()
}

// disabled reports whether the button at index i waits for text in a required field.
func (s *shownAlert) disabled(i int) bool {
	return s.field != nil && driver.AlertDisabled(&s.config, i, s.text())
}

// alertTextChanged follows the text of s's field: a required one enables the buttons as it gets text and disables them as it loses it, and a disabled button gives the focus back to the field.
func (w *window) alertTextChanged(s *shownAlert) {
	if w.alert != s || !s.config.Input.Required || s.waiting == (s.text() == "") {
		return
	}
	s.waiting = !s.waiting
	for i := range s.labels {
		if driver.AlertDisabled(&s.config, i, "") {
			w.dialogButtonEnabled(s, i, !s.waiting)
		}
	}
	if s.disabled(s.focus) {
		w.focusAlert(-1)
	}
	w.redrawAll()
}

// configureField lays the field out in its box, in the alert's font and colors.
func (s *shownAlert) configureField(rtl bool) {
	in, r := s.field, s.fieldBox
	_, font, _ := alertMetrics(s.config.FontScale)
	color := driver.RGB(0x1a1a1a)
	if in.w.env.Dark {
		color = driver.RGB(0xffffff)
	}
	size := driver.Size{Width: driver.Points(r.right - r.left), Height: driver.Points(r.bottom - r.top)}
	in.v.frame = driver.Bounds{Origin: driver.Point{X: driver.Points(r.left), Y: driver.Points(r.top)}, Size: size}
	c := driver.InputConfig{
		Style:         driver.TextStyle{Font: font, Color: color, RTL: rtl},
		Placeholder:   s.config.Input.Placeholder,
		Masked:        s.config.Input.Secure,
		NoAutoCorrect: true,
		Content:       driver.Bounds{Origin: driver.Point{X: alertFieldPad}, Size: driver.Size{Width: size.Width - 2*alertFieldPad, Height: size.Height}},
		Padding:       driver.Edges{Left: alertFieldPad, Right: alertFieldPad},
	}
	if !in.config.Equal(c) {
		in.configure(&c)
	}
}

// drawAlertField draws the field as Windows 11's text boxes are, with a line of the accent under the focused one.
func (p *painter) drawAlertField(fill, border driver.Color) {
	s := p.w.alert
	r := s.fieldBox
	p.fillRounded(rectF{r.left - 1, r.top - 1, r.right + 1, r.bottom + 1}, 5, border)
	p.fillRounded(r, 4, fill)
	if s.focus < 0 {
		p.pushClipRounded(r, 4)
		p.fillRect(rectF{r.left, r.bottom - 2, r.right, r.bottom}, accentColor())
		p.pop()
	}
	world := translation(float64(r.left), float64(r.top))
	p.setTransform(world)
	s.field.draw(p, world)
	p.setTransform(identity)
}

// closeField takes the field out of the alert as it closes and returns the text it holds, with what an input method composes in it.
func (w *window) closeField(s *shownAlert) string {
	in := s.field
	in.commitComposition()
	text := s.text()
	if w.selecting == in {
		w.fieldUp(driver.Point{})
	}
	in.v.deleted = true
	w.focusedField() // which lets a deleted field's focus go
	s.field = nil
	in.release()
	return text
}

// chooseAlert answers the alert showing with the button at index i as the user presses it, unless it is disabled. What an input method composes is the field's text first.
func (w *window) chooseAlert(i int) {
	s := w.alert
	if s.field != nil {
		s.field.commitComposition()
	}
	if i >= 0 && w.alert == s && !s.disabled(i) {
		w.answerAlert(i)
	}
}

// focusAlert moves the keys to the alert's button at index i, or to its field for -1.
func (w *window) focusAlert(i int) {
	s := w.alert
	if i == s.focus || i < 0 && s.field == nil || s.disabled(i) {
		return
	}
	if i < 0 {
		w.setFocus(s.field)
		return
	}
	s.focus = i
	if s.field != nil {
		w.moveFocus(nil, false)
	}
	w.dialogFocusChanged(s)
	w.redrawAll()
}

// alertFieldKey is alertKey while the field has the keys, reporting whether it took this one: Tab, and Escape and Return but for what an input method composes, are the alert's.
func (w *window) alertFieldKey(vk uintptr, ctrl, shift, alt bool) bool {
	s := w.alert
	in := s.field
	if in == nil || s.focus >= 0 {
		return false
	}
	composing := in.isComposing() || in.model.composition != nil
	switch {
	case vk == vkTab, vk == vkEscape && !composing:
		return false
	case vk == vkReturn && !composing:
		w.chooseAlert(driver.AlertReturn(&s.config))
	default:
		w.editKey(vk, ctrl, shift, alt)
	}
	return true
}

// moveAlertFocus moves the keys as Tab, back with shift, and the arrows do in a drawn dialog, past disabled buttons. Tab reaches the field too, before the buttons, and selects its text, as in Windows' dialogs; the arrows stay among the buttons.
func (w *window) moveAlertFocus(vk uintptr, shift bool) {
	s := w.alert
	first := 0
	if s.field != nil && vk == vkTab {
		first = -1
	}
	n := len(s.labels) - first
	mirrored := w.rtl && !(s.config.Sheet && len(s.labels) > 1)
	for at := s.focus - first; ; {
		next := dialogFocusMoved(vk, shift, at, n, mirrored)
		if next == at || next == s.focus-first {
			return
		}
		at = next
		switch i := at + first; {
		case i < 0:
			w.tabTo(s.field)
			return
		case !s.disabled(i):
			w.focusAlert(i)
			return
		}
	}
}

// alertFieldName is what assistive technology calls the field.
func (s *shownAlert) alertFieldName() string {
	return cmp.Or(s.config.Input.Placeholder, s.config.Title, s.config.Message)
}
