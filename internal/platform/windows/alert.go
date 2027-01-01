//go:build windows

package windows

import (
	"slices"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Alerts are drawn in the surface, as NSH's Windows backend draws them,
// in the style of Windows 11's content dialog: a rounded card over a
// scrim, its title and message, and its buttons in a band at its foot,
// the default one in the system's accent color; an action sheet's stack.
// They are items the window draws over the views rather than a task
// dialog, so they stay with an embedded surface and never run a message
// loop of their own. While one shows, the pointer and the keys are its:
// Tab and the arrows move between the buttons, Return and Space press
// the focused one, and Escape cancels when the alert can be cancelled. An
// alert's text field is in alertfield.go.

var (
	mbGetString    = user32.NewProc("MB_GetString")
	getProcAddress = kernel32.NewProc("GetProcAddress")
)

const (
	alertPad     = 24
	alertGap     = 12
	alertSpacing = 8
	alertRadius  = 8
	alertMaxW    = 448
	alertMinW    = 320
	alertMargin  = 16 // around a card that fills its surface's height

	vkSpace = 0x20
)

// shownAlert is the alert showing: its config, its texts' layouts and
// where each part went in the last frame, in points.
type shownAlert struct {
	config                driver.AlertConfig
	labels                []string // the buttons'
	title, message        *comObject
	titleH, messageH      float32
	messageShown          float32 // messageH, or less where the surface cannot fit the card, whose message is then clipped
	buttonLayouts         []*comObject
	card, band            rectF
	buttons               []rectF
	hover, pressed, focus int        // a button's index, -1 for none, or for the field with the focus
	field                 *textInput // the text field, nil without one (alertfield.go)
	fieldBox              rectF
	waiting               bool // the field is required and empty
	cancel                int  // the cancel action's index, -1 for none
	cancelable            bool
	uia                   []*uiaElement // the parts' UI Automation providers, made on demand (uiadialog.go)
}

// showAlert shows the first queued alert unless one is showing.
func (w *window) showAlert() {
	if !w.modalAlive() {
		w.alerts = nil
		return
	}
	if w.alerting || len(w.alerts) == 0 {
		return
	}
	a := w.alerts[0]
	w.alerts = w.alerts[1:]
	w.alerting, w.alertShown = true, a
	s := &shownAlert{config: a, hover: -1, pressed: -1, focus: -1, cancel: -1}
	for i, act := range a.Actions {
		s.labels = append(s.labels, act.Label)
		if act.Role == driver.AlertCancel && s.cancel < 0 {
			s.cancel = i
		}
		if act.Role == driver.AlertDefault && s.focus < 0 {
			s.focus = i
		}
	}
	if len(s.labels) == 0 {
		// The system's own OK, in the user's language, falling back to
		// desktop/locales in the app's language.
		ok := locales.In(w.language).Ok()
		if r, _, _ := mbGetString.Call(0); r != 0 {
			p := *(**uint16)(unsafe.Pointer(&r))
			ok = syscall.UTF16ToString(unsafe.Slice(p, wcslen(p)))
		}
		s.labels = []string{ok}
	}
	if s.focus < 0 {
		s.focus = 0
	}
	s.cancelable = s.cancel >= 0 || a.Cancelable || len(a.Actions) == 0
	w.alert = s
	// The keys are the alert's; the field gets the focus back after.
	if in := w.focusedField(); in != nil {
		w.alertRestore = in
		w.blurAll()
	}
	w.addAlertField()
	if w.primary && w.opts.Hidden {
		w.showAlertWindow(s)
	}
	w.redrawAll()
	w.dialogAccessShown(s)
}

// showAlertWindow shows a hidden root window as the window of an alert the app asked from its own scope, which has no window to show it over, as macOS runs such an alert app-modal: sized to the alert's card and in front.
func (w *window) showAlertWindow(s *shownAlert) {
	s.layout(driver.Size{Width: alertMaxW + 2*alertMargin}, w.rtl)
	w.placeNew(alertMaxW+2*alertMargin, driver.Points(s.card.bottom-s.card.top)+2*alertMargin, true)
	w.rescaleEditors() // the window may have moved to a monitor of another scale
	w.alertWindow = true
	w.orderFront()
}

// answerAlert closes the alert with the action at index, -1 for none.
func (w *window) answerAlert(index int) {
	s := w.alert
	if s == nil {
		return
	}
	if len(s.config.Actions) == 0 {
		index = -1
	}
	ev := driver.Event{Kind: driver.EventAlert, Count: s.config.ID, Index: index}
	if s.field != nil {
		ev.Text, ev.Finished = w.closeField(s), true
		if w.alert != s {
			return
		}
	}
	s.resetLayouts()
	w.alert, w.alerting = nil, false
	w.dialogAccessClosed(s)
	w.dispatchModalEvent(ev)
	if !w.modalAlive() {
		w.alertRestore = nil
		w.alerts = nil
		return
	}
	in := w.alertRestore
	w.alertRestore = nil
	if in != nil && !in.v.deleted && in != w.focusedField() {
		w.setFocus(in)
	} else if w.alert == nil {
		w.dialogFocusReturned()
	}
	w.redrawAll()
	if len(w.alerts) > 0 {
		postMessageW.Call(w.hwnd, wmAlert, 0, 0)
	} else if w.alertWindow {
		w.alertWindow = false
		showWindow.Call(w.hwnd, swHide)
	}
}

// resetLayouts drops cached text layouts so the alert rebuilds them on the next
// layout pass (for example after the app's direction changes).
func (s *shownAlert) resetLayouts() {
	releaseAll(&s.title, &s.message)
	for i := range s.buttonLayouts {
		releaseAll(&s.buttonLayouts[i])
	}
	s.buttonLayouts = nil
}

// alertText makes a layout of text in font, wrapped at width.
func alertText(text string, font driver.Font, width float32, rtl bool) (*comObject, float32) {
	format := textFormat(font)
	if format == nil || text == "" {
		releaseAll(&format)
		return nil, 0
	}
	defer releaseAll(&format)
	units := utf16.Encode([]rune(text))
	if len(units) == 0 {
		return nil, 0
	}
	var layout *comObject
	if failed(dwriteFactory().callF(dwCreateTextLayout, 0b11000, uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)),
		format.ptr(), f32(width), f32(1e6), uintptr(unsafe.Pointer(&layout)))) {
		return nil, 0
	}
	layout.call(formatSetWordWrapping, dwWrap)
	if rtl {
		layout.call(formatSetReadingDirection, dwReadingRTL)
	}
	var m textMetrics
	layout.call(layoutGetMetrics, uintptr(unsafe.Pointer(&m)))
	return layout, m.height
}

// layout places the alert's parts in a surface of size, making its
// texts' layouts at the card's width. A message too tall for the surface
// is clipped so the buttons stay in it; a height of 0 sets no limit.
func (s *shownAlert) layout(size driver.Size, rtl bool) {
	width := float32(min(max(float64(size.Width)-32, alertMinW), alertMaxW))
	inner := width - 2*alertPad
	titleFont, messageFont, buttonH := alertMetrics(s.config.FontScale)
	if s.title == nil && s.message == nil && s.buttonLayouts == nil {
		s.title, s.titleH = alertText(s.config.Title, titleFont, inner, rtl)
		s.message, s.messageH = alertText(s.config.Message, messageFont, inner, rtl)
		for _, l := range s.labels {
			b, _ := alertText(l, messageFont, 1e4, rtl)
			if b != nil {
				b.call(formatSetTextAlignment, dwAlignCenter)
				b.call(formatSetParagraphAlignment, dwParagraphCenter)
			}
			s.buttonLayouts = append(s.buttonLayouts, b)
		}
	}
	fieldH := float32(0) // with the gap over it
	if s.field != nil {
		fieldH = alertFieldH*max(s.config.FontScale, 1) + alertGap
	}
	n := len(s.labels)
	stacked := s.config.Sheet && n > 1
	band := 2*alertPad + buttonH
	if stacked {
		band = 2*alertPad + float32(n)*buttonH + float32((n-1)*alertSpacing)
	}
	body := float32(alertPad) + s.titleH
	s.messageShown = 0
	if s.message != nil {
		if s.title != nil {
			body += alertGap
		}
		s.messageShown = s.messageH
		if size.Height > 0 {
			room := float32(size.Height) - 2*alertMargin - body - alertPad - band - fieldH
			s.messageShown = min(s.messageH, max(room, 0))
		}
		body += s.messageShown
	}
	fieldTop := body + alertGap
	body += fieldH + alertPad
	left := (float32(size.Width) - width) / 2
	top := max((float32(size.Height)-body-band)/2, 0)
	s.card = rectF{left, top, left + width, top + body + band}
	s.band = rectF{left, top + body, left + width, top + body + band}
	if s.field != nil {
		s.fieldBox = rectF{left + alertPad, top + fieldTop, left + width - alertPad, top + body - alertPad}
		s.configureField(rtl)
	}
	s.buttons = s.buttons[:0]
	for i := range n {
		if stacked {
			y := s.band.top + alertPad + float32(i)*(buttonH+alertSpacing)
			s.buttons = append(s.buttons, rectF{left + alertPad, y, left + width - alertPad, y + buttonH})
			continue
		}
		bw := (inner - float32((n-1)*alertSpacing)) / float32(n)
		x := left + alertPad + float32(i)*(bw+alertSpacing)
		if rtl {
			x = left + width - alertPad - bw - float32(i)*(bw+alertSpacing)
		}
		s.buttons = append(s.buttons, rectF{x, s.band.top + alertPad, x + bw, s.band.top + alertPad + buttonH})
	}
	for i, l := range s.buttonLayouts {
		if l != nil {
			b := s.buttons[i]
			l.callF(layoutSetMaxWidth, 1, f32(b.right-b.left))
			l.callF(layoutSetMaxHeight, 1, f32(buttonH))
		}
	}
}

// messageTop is where the message starts, under the title.
func (s *shownAlert) messageTop() float32 {
	y := s.card.top + alertPad
	if s.title != nil {
		y += s.titleH + alertGap
	}
	return y
}

// accentColor is the system's accent, the default button's fill.
func accentColor() driver.Color {
	if c := systemAccentColor(); c != 0 {
		return c
	}
	return driver.RGB(0x005fb8)
}

// drawAlert draws the alert showing over the views.
func (p *painter) drawAlert(size driver.Size) {
	s := p.w.alert
	if s == nil {
		return
	}
	s.layout(size, p.w.rtl)
	dark := p.w.env.Dark
	text, card, band, button, border := driver.RGB(0x1a1a1a), driver.RGB(0xffffff), driver.RGB(0xf3f3f3),
		driver.RGB(0xfbfbfb), driver.RGBA(0x000000, 0.08)
	if dark {
		text, card, band, button, border = driver.RGB(0xffffff), driver.RGB(0x2b2b2b), driver.RGB(0x202020),
			driver.RGB(0x373737), driver.RGBA(0xffffff, 0.08)
	}
	p.setTransform(identity)
	p.fillRect(rectF{0, 0, float32(size.Width), float32(size.Height)}, driver.RGBA(0x000000, 0.3))
	// A hairline border, then the card and its band.
	p.fillRounded(rectF{s.card.left - 1, s.card.top - 1, s.card.right + 1, s.card.bottom + 1}, alertRadius+1, border)
	p.fillRounded(s.card, alertRadius, band)
	// The body's rounded bottom goes under the band.
	p.fillRounded(rectF{s.card.left, s.card.top, s.card.right, s.band.top + alertRadius}, alertRadius, card)
	p.fillRect(rectF{s.card.left, s.band.top, s.card.right, s.band.top + alertRadius}, band)
	p.fillRect(rectF{s.card.left, s.band.top, s.card.right, s.band.top + 1}, border)
	if s.title != nil {
		p.dc.callPoint(rtDrawTextLayout, s.card.left+alertPad, s.card.top+alertPad, s.title.ptr(), p.solid(text).ptr(), d2dDrawTextEnableColorFont)
	}
	if s.message != nil {
		y := s.messageTop()
		clipped := s.messageShown < s.messageH
		if clipped {
			p.pushClipRect(rectF{s.card.left, y, s.card.right, y + s.messageShown})
		}
		p.dc.callPoint(rtDrawTextLayout, s.card.left+alertPad, y, s.message.ptr(), p.solid(text).ptr(), d2dDrawTextEnableColorFont)
		if clipped {
			p.pop()
		}
	}
	if s.field != nil {
		p.drawAlertField(button, border)
	}
	accent := accentColor()
	for i, r := range s.buttons {
		fill, label := button, text
		primary := i < len(s.config.Actions) && s.config.Actions[i].Role == driver.AlertDefault || len(s.config.Actions) == 0
		if primary {
			fill, label = accent, driver.RGB(0xffffff)
		}
		if i < len(s.config.Actions) && s.config.Actions[i].Role == driver.AlertDestructive {
			label = driver.RGB(0xc42b1c)
			if dark {
				label = driver.RGB(0xff99a4)
			}
		}
		switch {
		case i == s.pressed && i == s.hover:
			fill = fill&^0xff | fill&0xff*8/10
		case i == s.hover:
			fill = fill&^0xff | fill&0xff*9/10
		}
		if s.disabled(i) {
			fill, label, primary = band, text.Faded(0.4), false
		}
		if !primary {
			p.fillRounded(rectF{r.left - 1, r.top - 1, r.right + 1, r.bottom + 1}, 5, border)
		}
		p.fillRounded(r, 4, fill)
		if i == s.focus {
			p.drawDialogFocus(r)
		}
		if l := s.buttonLayouts[i]; l != nil {
			p.dc.callPoint(rtDrawTextLayout, r.left, r.top, l.ptr(), p.solid(label).ptr(), d2dDrawTextEnableColorFont)
		}
	}
}

// drawDialogFocus draws the ring around the button at r of a dialog the window draws, which has the keys.
func (p *painter) drawDialogFocus(r rectF) {
	focus := driver.RGB(0x000000)
	if p.w.env.Dark {
		focus = driver.RGB(0xffffff)
	}
	p.strokeRounded(rectF{r.left - 3, r.top - 3, r.right + 3, r.bottom + 3}, 7, 2, focus)
}

// strokeRounded strokes r's rounded outline width wide.
func (p *painter) strokeRounded(r rectF, radius, width float32, c driver.Color) {
	rr := roundedRect{rect: r, radiusX: radius, radiusY: radius}
	p.dc.callF(rtDrawRoundedRectangle, 0b100, uintptr(unsafe.Pointer(&rr)), p.solid(c).ptr(), f32(width), 0)
}

// buttonAt returns the button under p, -1 for none.
func (s *shownAlert) buttonAt(p driver.Point) int {
	return slices.IndexFunc(s.buttons, func(r rectF) bool {
		return float32(p.X) >= r.left && float32(p.X) < r.right && float32(p.Y) >= r.top && float32(p.Y) < r.bottom
	})
}

// alertMouse takes the pointer while an alert shows; it reports whether
// one does. A press in its field is the field's until it is let go.
func (w *window) alertMouse(message uint32, wParam, lParam uintptr) bool {
	s := w.alert
	if s == nil {
		return false
	}
	x, y := int32(int16(lParam&0xffff)), int32(int16(lParam>>16&0xffff))
	at := w.point(x, y)
	hover := s.buttonAt(at)
	if hover >= 0 && s.disabled(hover) {
		hover = -1
	}
	switch message {
	case wmLButtonDown:
		if w.fieldDown(at, w.countClicks(lParam), wParam&mkShift != 0) {
			return true
		}
		s.pressed = hover
		setCapture.Call(w.hwnd)
	case wmMouseMove:
		if w.selecting != nil {
			w.fieldMove(at)
			return true
		}
	case wmRButtonUp:
		if in := w.fieldAt(at); in != nil {
			w.fieldMenu(in, x, y)
		}
		return true
	case wmLButtonUp:
		if w.fieldUp(at) {
			return true
		}
		pressed := s.pressed
		s.pressed = -1
		releaseCapture.Call()
		if pressed >= 0 && pressed == hover {
			w.chooseAlert(pressed)
			return true
		}
	}
	if hover != s.hover || message != wmMouseMove {
		s.hover = hover
		w.redrawAll()
	}
	return true
}

// alertKey takes the keys while an alert shows; it reports whether one
// does.
func (w *window) alertKey(vk uintptr, ctrl, shift, alt bool) bool {
	s := w.alert
	if s == nil {
		return false
	}
	if w.alertFieldKey(vk, ctrl, shift, alt) {
		return true
	}
	switch vk {
	case vkEscape:
		if s.cancelable {
			w.answerAlert(s.cancel)
			return true
		}
	case vkReturn, vkSpace:
		// A space's character comes after the key, for a field that has the focus again by then.
		w.skipChar = vk == vkSpace
		w.chooseAlert(s.focus)
		return true
	}
	w.moveAlertFocus(vk, shift)
	w.redrawAll()
	return true
}

// dialogFocusMoved returns which of a drawn dialog's n buttons has the focus after key vk, from the one at index focus: Tab, back with shift, goes around, and the arrows stop at the ends. mirrored is whether the buttons run from right to left.
func dialogFocusMoved(vk uintptr, shift bool, focus, n int, mirrored bool) int {
	switch {
	case vk == vkTab && shift:
		return (focus + n - 1) % n
	case vk == vkTab:
		return (focus + 1) % n
	case vk == vkUp, vk == vkLeft && !mirrored, vk == vkRight && mirrored:
		return max(focus-1, 0)
	case vk == vkDown, vk == vkRight && !mirrored, vk == vkLeft && mirrored:
		return min(focus+1, n-1)
	}
	return focus
}
