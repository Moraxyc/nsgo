//go:build js && wasm

package web

import (
	"strconv"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// Text fields follow NSH's web backend: an <input>, or a <textarea> when
// multiline, in the view's element, which draws the background and
// border. The browser keeps maxLength itself; Return submits unless it
// breaks the line (SubmitBehavior), and Shift or Alt with Return always
// break a textarea's. An input method's composition is followed with the
// composition events, and a value the app sets during one waits for its
// end, since setting the value would end the composition and commit the
// text as typed.

// fieldCSS colors placeholders that have a color.
const fieldCSS = `.nsgo-placeholder::placeholder { color: var(--nsgo-placeholder); opacity: 1; }`

var inputModes = map[driver.KeyboardType]string{
	driver.KeyboardEmail:   "email",
	driver.KeyboardNumber:  "numeric",
	driver.KeyboardDecimal: "decimal",
	driver.KeyboardPhone:   "tel",
	driver.KeyboardURL:     "url",
}

var enterHints = map[driver.ReturnKeyType]string{
	driver.ReturnKeyDone: "done", driver.ReturnKeyGo: "go", driver.ReturnKeyNext: "next",
	driver.ReturnKeySearch: "search", driver.ReturnKeySend: "send",
}

var capitalize = map[driver.AutoCapitalize]string{
	driver.AutoCapitalizeSentences: "sentences", driver.AutoCapitalizeNone: "off",
	driver.AutoCapitalizeWords: "words", driver.AutoCapitalizeCharacters: "characters",
}

// webInput is a text field's element and what it tracks.
type webInput struct {
	fs             field.State
	listeners      listeners
	props          *driver.ViewProps // the last, which a new element takes
	config         *driver.InputConfig
	look           classSlot // the field's class of its text style (classes.go)
	lang           string    // the lang attribute v.inner holds
	applied        uint32
	lastScroll     driver.Point
	lastScrollMax  driver.Points
	lastApplied    uint32
	scrollReported bool
	// quiet is where scrollInputTo put the textarea.
	quiet *[2]float64
	// glide is the wheel's over the textarea (wheel.go).
	glide *glide
	// inserting suppresses the synchronous DOM input event during ItemInsertText
	// so insertInput reports one change and selection update after any fallback.
	inserting bool
	// soft is whether the last key down named no key, as Android's software keyboards say, whose edits fieldTyped reports as keys.
	soft bool
	// deleted is whether the last key down reported a Backspace already.
	deleted bool
	// composed is the text the input method composed last.
	composed string
	// composition is what the input method composes, and where.
	composition composition
	// refocusing is commitComposition or setFieldElement taking the focus away and back, which the app does not hear.
	refocusing bool
	// doc is the custom editor's document the field shows in place of its value (docfield.go), nil for none.
	doc *fieldDoc
}

// createInput puts an <input> in v's element.
func (s *surface) createInput(v *view) {
	v.input = &webInput{fs: field.State{ID: v.id, Dispatch: s.engine.Dispatch, Inline: true}}
	s.setFieldElement(v, "input")
}

// setFieldElement makes v's field an element of tag, keeping its text and, while it has the focus, the focus and the selection, which the app does not hear.
func (s *surface) setFieldElement(v *view, tag string) {
	in := v.input
	value := ""
	focused := false
	var selection [3]any
	if !v.inner.IsUndefined() && !v.inner.IsNull() {
		if in.fs.Composing() {
			s.compose(v, false, "")
		}
		s.dropGlide(v)
		value = v.inner.Get("value").String()
		focused = v.inner.Equal(s.doc.Get("activeElement"))
		selection = [3]any{v.inner.Get("selectionStart"), v.inner.Get("selectionEnd"), v.inner.Get("selectionDirection")}
		in.listeners.release()
		v.inner.Call("remove")
	}
	el := s.element(tag)
	el.Get("classList").Call("add", "nsgo-field")
	if tag == "input" {
		el.Set("type", "text")
	}
	s.freeClass(&in.look)
	in.look = classSlot{} // the new element has none
	in.lang = ""
	in.applied = 0
	in.lastScroll = driver.Point{}
	in.lastScrollMax = 0
	in.lastApplied = 0
	in.scrollReported = false
	el.Set("value", value)
	v.inner = el
	if v.tabOff {
		setAttr(el, "tabindex", "-1")
	}
	setAttr(el, "id", v.accessPrefix+strconv.FormatUint(uint64(v.id), 10))
	// Keep the field beneath any overlay children such as a Scrollbar host.
	v.el.Call("insertBefore", el, v.el.Get("firstChild"))
	if v.border != (driver.Edges{}) {
		unborder(el, v.border)
	}
	if in.props != nil {
		setViewProps(v, in.props)
	}
	on := func(name string, fn func(e js.Value)) { in.listeners.on(el, name, fn) }
	// Typing and selecting take over from the wheel's glide, whose next frame would scroll the caret away again.
	for _, kind := range []string{"keydown", "pointerdown"} {
		on(kind, func(js.Value) { s.dropGlide(v) })
	}
	on("input", func(js.Value) {
		if in.inserting {
			return
		}
		s.fieldEdited(v)
		s.fieldSelection(v)
		s.composedSelection(v, true)
	})
	on("beforeinput", func(e js.Value) { s.fieldTyped(v, e) })
	for _, name := range []string{"compositionstart", "compositionupdate"} {
		on(name, func(e js.Value) {
			text := eventData(e)
			start, end, _ := selectionOf(el)
			in.composition.update(name == "compositionstart", text, start, end)
			s.compose(v, true, text)
		})
	}
	on("compositionend", func(e js.Value) {
		if text := eventData(e); !in.soft && text != "" {
			in.fs.Key(text)
		}
		// The committed text goes first; browsers differ in whether its
		// input event comes before or after this.
		s.fieldEdited(v)
		s.compose(v, false, "")
	})
	on("keydown", func(e js.Value) {
		key := e.Get("key").String()
		composing := composingKey(e)
		in.soft, in.deleted = key == "Unidentified", false
		if !e.Get("defaultPrevented").Bool() && !composing && !in.fs.Composing() {
			if cmds := resolveWebKeyTextCommands(in.fs.Config, false, apple, key, e.Get("code").String(), keyModifiers(e)); len(cmds) > 0 {
				e.Call("preventDefault")
				for _, cmd := range cmds {
					in.fs.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: v.id, Text: cmd})
				}
				return
			}
		}
		switch {
		case key == "Enter":
			if composing {
				return
			}
			lineBreak := tag == "textarea" && (e.Get("shiftKey").Bool() || e.Get("altKey").Bool())
			insert, blur := in.fs.Return(s.fieldText(v), lineBreak)
			if insert {
				in.fs.Key("Enter")
				return
			}
			e.Call("preventDefault")
			if blur {
				el.Call("blur")
			}
		case key == "Backspace" && !composing && !in.fs.Config.Readonly:
			// Text comes with beforeinput (fieldTyped), but a Backspace that deletes nothing has only its key.
			in.fs.Key("Backspace")
			in.deleted = true
		}
	})
	for _, name := range []string{"select", "keyup", "pointerup"} {
		on(name, func(js.Value) {
			if in.inserting {
				return
			}
			s.fieldSelection(v)
		})
	}
	for _, name := range []string{"select", "keyup", "pointerup", "input", "scroll", "focus"} {
		on(name, func(js.Value) {
			if in.inserting {
				return
			}
			s.caretMoved(v)
		})
	}
	if tag == "textarea" {
		on("scroll", func(js.Value) {
			s.reportInputScroll(v, false)
			s.inputScrolled(v)
		})
	}
	on("paste", func(e js.Value) { s.pasted(v, e) })
	on("focus", func(js.Value) {
		if !in.refocusing {
			s.send(v, driver.Event{Kind: driver.EventFocus})
		}
	})
	on("blur", func(js.Value) {
		s.compose(v, false, "")
		if !in.refocusing {
			s.send(v, driver.Event{Kind: driver.EventBlur})
		}
	})
	if focused {
		if selection[0].(js.Value).Type() == js.TypeNumber {
			el.Call("setSelectionRange", selection[:]...)
		}
		in.refocusing = true
		el.Call("focus", map[string]any{"preventScroll": true})
		in.refocusing = false
	}
}

// fieldTyped reports the key behind an edit about to happen, which a shortcut and a read-only field never make. An input method's text is one key as it commits (compositionend), except a software keyboard's, which composes each word as it is typed: its keydowns say no key, so each change of the composition is one.
func (s *surface) fieldTyped(v *view, e js.Value) {
	in, el := v.input, v.inner
	if cmd := resolveWebBeforeInputTextCommand(
		in.fs.Config,
		in.fs.Composing() || e.Get("isComposing").Bool(),
		in.inserting,
		in.soft,
		e.Get("cancelable").Bool(),
		e.Get("inputType").String(),
	); cmd != "" {
		e.Call("preventDefault")
		in.fs.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: v.id, Text: cmd})
		return
	}
	if in.inserting || in.fs.Config.Readonly {
		return
	}
	text := eventData(e)
	composed := in.composed
	in.composed = ""
	switch e.Get("inputType").String() {
	case "insertText":
		replaced := 0
		if start := el.Get("selectionStart"); start.Type() == js.TypeNumber {
			replaced = el.Get("selectionEnd").Int() - start.Int()
		}
		if text != "" {
			in.fs.Insert(el.Get("value").String(), replaced, text)
		}
	case "insertCompositionText":
		in.composed = text
		if !in.soft {
			return
		}
		if n, was := len([]rune(text)), len([]rune(composed)); n > was {
			in.fs.Key(string([]rune(text)[was:]))
		} else if n < was {
			in.fs.Key("Backspace")
		}
	case "deleteContentBackward":
		if !in.deleted {
			in.fs.Key("Backspace")
		}
		in.deleted = false
	}
}

func eventData(e js.Value) string {
	if d := e.Get("data"); d.Type() == js.TypeString {
		return d.String()
	}
	return ""
}

func (s *surface) compose(v *view, composing bool, text string) {
	el := v.inner
	if !composing {
		v.input.composition = composition{}
	}
	selection := v.input.composition.selection
	if in := v.input; in.doc != nil {
		// A value the app set meanwhile is the document's, which comes in now.
		in.fs.Compose(composing, text, selection, nil, in.fs.Known())
		if !composing {
			s.showDocument(v)
			s.selectHeld(v)
		}
		return
	}
	if value, apply := v.input.fs.Compose(composing, text, selection, nil, el.Get("value").String()); apply {
		s.setFieldValue(v, value)
	}
	if !composing {
		s.selectHeld(v)
	}
}

// selectHeld selects what the app set during a composition that has ended.
func (s *surface) selectHeld(v *view) {
	if r, ok := v.input.fs.TakeSelection(); ok {
		s.selectInput(v, r)
	}
}

// composedSelection reports the selection in what an input method composes in v's field, from the edit's input event or a selectionchange.
func (s *surface) composedSelection(v *view, input bool) {
	in, el := v.input, v.inner
	if !in.fs.Composing() {
		return
	}
	if start, end, ok := selectionOf(el); ok && in.composition.selected(el.Get("value").String(), start, end, input) {
		s.compose(v, true, in.composition.text)
	}
}

// selectionOf returns the selection of a text field's element, in UTF-16 units, or false for one of a type without any, such as an email field in Chrome.
func selectionOf(el js.Value) (start, end int, ok bool) {
	from, to := el.Get("selectionStart"), el.Get("selectionEnd")
	if from.Type() != js.TypeNumber || to.Type() != js.TypeNumber {
		return 0, 0, false
	}
	return from.Int(), to.Int(), true
}

// setFieldValue puts the app's text in v's field, whose caret the browser would move to the end, and keeps a focused field's caret where driver.CaretAfter puts it. Setting the text the field shows would move the caret too.
func (s *surface) setFieldValue(v *view, text string) {
	el := v.inner
	old := el.Get("value").String()
	if old == text {
		return
	}
	caret := el.Get("selectionEnd")
	if caret.Type() != js.TypeNumber || !el.Equal(s.doc.Get("activeElement")) {
		el.Set("value", text)
		return
	}
	// Browsers forget the undo history of a field whose value is set, so the one the user types in takes the part that differs as an edit.
	if in := v.input; !in.fs.Config.Masked && !in.fs.Config.Readonly && !in.fs.Config.Disabled {
		start, end, insert := field.Replaced(old, text)
		in.inserting = true
		el.Call("setSelectionRange", start, end)
		s.execInsert(el, insert)
		in.inserting = false
	}
	if el.Get("value").String() != text {
		el.Set("value", text)
	}
	at := driver.CaretAfter(old, caret.Int(), text)
	el.Call("setSelectionRange", at, at)
	v.input.fs.SetSelection(driver.TextRange{Start: at, End: at})
}

// fieldSelection reports the selection the user left.
func (s *surface) fieldSelection(v *view) {
	el := v.inner
	if !v.input.fs.Events.Has(driver.EventSelectionChange) || el.Get("selectionStart").IsNull() {
		return
	}
	r := driver.TextRange{Start: el.Get("selectionStart").Int(), End: el.Get("selectionEnd").Int()}
	if in := v.input; in.doc != nil {
		var ok bool
		if r, ok = in.doc.toValue(r, in.fs.Known()); !ok {
			return
		}
	}
	v.input.fs.Selected(r)
}

// fieldText is the text v's field holds: its element's, or the value a field showing a document stands for.
func (s *surface) fieldText(v *view) string {
	if v.input.doc != nil {
		return v.input.fs.Known()
	}
	return v.inner.Get("value").String()
}

// fieldEdited reports the user's edit of v's field. In a field showing a document, the edit goes to the value; one outside what the value stands for, which the app cannot take, is undone.
func (s *surface) fieldEdited(v *view) {
	in, el := v.input, v.inner
	now := el.Get("value").String()
	if in.doc == nil {
		in.fs.Edited(now)
		return
	}
	value, ok := in.doc.edited(in.fs.Known(), now)
	if !ok {
		el.Set("value", in.doc.shown)
		r := in.doc.toField(in.fs.Selection(), in.fs.Known())
		el.Call("setSelectionRange", r.Start, r.End)
		return
	}
	in.fs.Edited(value)
}

// setFieldDocument is ViewProps.Document for v's field: the field shows the document in a textarea, which holds its lines, in place of its value.
func (s *surface) setFieldDocument(v *view, d *driver.AccessibilityDocument) {
	in := v.input
	if (d == nil) == (in.doc == nil) {
		if d != nil {
			in.doc.latest = d
			s.showDocument(v)
		}
		return
	}
	if d == nil {
		in.doc = nil
	} else {
		in.doc = &fieldDoc{latest: d}
	}
	// A document's field edits its value by the document, which takes in the value at the composition's end.
	in.fs.Inline = in.doc == nil
	if in.config != nil {
		s.setInput(v, in.config)
	}
	if d == nil {
		// The field shows its value again.
		v.inner.Set("value", in.fs.Known())
		r := in.fs.Selection()
		v.inner.Call("setSelectionRange", r.Start, r.End)
	} else {
		s.showDocument(v)
	}
}

// showDocument shows the latest document in v's field, with its selection, once no input method composes there and the value it goes with has come.
func (s *surface) showDocument(v *view) {
	in, el := v.input, v.inner
	f := in.doc
	if f == nil || in.fs.Composing() || !f.current(in.fs.Known()) || el.Get("localName").String() != "textarea" {
		return
	}
	f.show()
	d := f.latest
	if el.Get("value").String() != d.Text {
		el.Set("value", d.Text)
	}
	if ss, se := el.Get("selectionStart"), el.Get("selectionEnd"); ss.Type() != js.TypeNumber || ss.Int() != d.Selection.Start || se.Int() != d.Selection.End {
		el.Call("setSelectionRange", d.Selection.Start, d.Selection.End)
	}
}

// inputValue is ItemInputValue.
func (s *surface) inputValue(v *view, text string, count uint32) {
	if v.input.doc != nil {
		// The field shows the document that goes with the value.
		if v.input.fs.Value(text, count) {
			s.showDocument(v)
		}
		return
	}
	if v.input.fs.Value(text, count) {
		s.setFieldValue(v, text)
	}
}

// selectInput is ItemSelection.
func (s *surface) selectInput(v *view, r driver.TextRange) {
	in := v.input
	n := driver.UTF16Len(s.fieldText(v))
	start := min(max(r.Start, 0), n)
	end := min(max(r.End, start), n)
	in.fs.SetSelection(driver.TextRange{Start: start, End: end})
	if in.doc != nil {
		f := in.doc.toField(driver.TextRange{Start: start, End: end}, in.fs.Known())
		start, end = f.Start, f.End
	}
	v.inner.Call("setSelectionRange", start, end)
	s.revealInputCaret(v)
}

// commitComposition is ItemCommitComposition. What the input method composes is in the field's value already. A value the app set during the composition applies now, as setting a field's value ends its composition; otherwise, as no API ends a composition but leaving the field, where the input method commits it, the field takes the focus back at once, and the app hears neither.
func (s *surface) commitComposition(v *view) {
	in := v.input
	el := v.inner
	if in == nil || el.IsUndefined() || el.IsNull() || !in.fs.Composing() {
		return
	}
	if in.fs.Holds() {
		s.compose(v, false, "")
		return
	}
	in.refocusing = true
	defer func() { in.refocusing = false }()
	el.Call("blur")
	el.Call("focus", map[string]any{"preventScroll": true})
}

// insertInput is ItemInsertText: replaces the current selection (or inserts at
// a collapsed caret) with text as one edit obeying single-line, MaxLength,
// Readonly and Disabled rules, preserving browser undo where supported and
// never firing a paste event.
func (s *surface) insertInput(v *view, text string) {
	in := v.input
	el := v.inner
	if in == nil || el.IsUndefined() || el.IsNull() || in.fs.Config.Readonly || in.fs.Config.Disabled {
		return
	}
	if in.fs.Composing() {
		s.fieldEdited(v)
		s.compose(v, false, "")
	}
	if in.doc != nil {
		s.insertDocumentInput(v, text)
		return
	}
	current := el.Get("value").String()
	selRange := in.fs.Selection()
	if ss, se := el.Get("selectionStart"), el.Get("selectionEnd"); ss.Type() == js.TypeNumber && se.Type() == js.TypeNumber {
		selRange = driver.TextRange{
			Start: ss.Int(),
			End:   se.Int(),
		}
	}
	if in.fs.Config.Multiline {
		// HTML <textarea> normalizes CRLF and CR to LF; match it so MaxLength,
		// caret placement, and execCommand undo preservation stay exact.
		text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	}
	edit, ok := driver.ApplyInsert(current, selRange, text, in.fs.Config)
	if !ok {
		return
	}
	in.inserting = true
	if ss, se := el.Get("selectionStart"), el.Get("selectionEnd"); ss.Type() != js.TypeNumber || se.Type() != js.TypeNumber || ss.Int() != edit.Start || se.Int() != edit.End {
		el.Call("setSelectionRange", edit.Start, edit.End)
	}
	if !s.execInsert(el, edit.Text) || el.Get("value").String() != edit.Value {
		if el.Get("value").String() == current && el.Get("setRangeText").Type() == js.TypeFunction {
			el.Call("setRangeText", edit.Text, edit.Start, edit.End, "end")
		}
		if el.Get("value").String() != edit.Value {
			el.Set("value", edit.Value)
			el.Call("setSelectionRange", edit.Caret, edit.Caret)
		}
	}
	if ss, se := el.Get("selectionStart"), el.Get("selectionEnd"); ss.Type() != js.TypeNumber || se.Type() != js.TypeNumber || ss.Int() != edit.Caret || se.Int() != edit.Caret {
		el.Call("setSelectionRange", edit.Caret, edit.Caret)
	}
	in.inserting = false
	s.revealInputCaret(v)
	in.fs.Edited(el.Get("value").String())
	if in.fs.Events.Has(driver.EventSelectionChange) {
		s.fieldSelection(v)
	} else {
		in.fs.SetSelection(driver.TextRange{Start: edit.Caret, End: edit.Caret})
	}
	s.caretMoved(v)
}

// execInsert replaces the selection of el, when it has the focus, with text through the browser's editing command, which keeps the undo history, and reports whether the browser took it.
func (s *surface) execInsert(el js.Value, text string) bool {
	if !el.Equal(s.doc.Get("activeElement")) || s.doc.Get("execCommand").Type() != js.TypeFunction {
		return false
	}
	if text == "" {
		return s.doc.Call("execCommand", "delete", false, nil).Bool()
	}
	return s.doc.Call("execCommand", "insertText", false, text).Bool()
}

// insertDocumentInput is insertInput in a field showing a document: the edit is the value's, made where the value stands in the document.
func (s *surface) insertDocumentInput(v *view, text string) {
	in, el := v.input, v.inner
	known := in.fs.Known()
	edit, ok := driver.ApplyInsert(known, in.fs.Selection(), text, in.fs.Config)
	if !ok {
		return
	}
	r := in.doc.toField(driver.TextRange{Start: edit.Start, End: edit.End}, known)
	in.inserting = true
	el.Call("setSelectionRange", r.Start, r.End)
	usedExec := false
	if el.Equal(s.doc.Get("activeElement")) && s.doc.Get("execCommand").Type() == js.TypeFunction {
		if edit.Text == "" {
			usedExec = r.Start == r.End || s.doc.Call("execCommand", "delete", false, nil).Bool()
		} else {
			usedExec = s.doc.Call("execCommand", "insertText", false, edit.Text).Bool()
		}
	}
	if !usedExec {
		el.Call("setRangeText", edit.Text, r.Start, r.End, "end")
	}
	in.inserting = false
	s.fieldEdited(v)
	caret := driver.TextRange{Start: edit.Caret, End: edit.Caret}
	in.fs.SetSelection(caret)
	c := in.doc.toField(caret, in.fs.Known())
	el.Call("setSelectionRange", c.Start, c.End)
	s.revealInputCaret(v)
	s.caretMoved(v)
}

// fieldBox returns the box the field element fills: the padding box for a
// multiline textarea so its scroll bar runs along the edges and its text
// scrolls under the padding, or the content box for a single-line input.
func fieldBox(c *driver.InputConfig) driver.Bounds {
	b := c.Content
	if !c.Multiline {
		return b
	}
	p := c.Padding
	return driver.Bounds{
		Origin: driver.Point{X: b.Origin.X - p.Left, Y: b.Origin.Y - p.Top},
		Size:   driver.Size{Width: b.Size.Width + p.Left + p.Right, Height: b.Size.Height + p.Top + p.Bottom},
	}
}

func (s *surface) setInput(v *view, c *driver.InputConfig) {
	if v.kind != driver.KindInput {
		return
	}
	in := v.input
	if (c.Readonly || c.Disabled) && in.fs.Composing() {
		// The browser drops the composition without a word.
		s.fieldEdited(v)
		s.compose(v, false, "")
	}
	in.config = c
	tag := "input"
	if c.Multiline || in.doc != nil {
		tag = "textarea"
	}
	if v.inner.Get("localName").String() != tag {
		s.setFieldElement(v, tag)
	}
	in.fs.Config = *c
	el := v.inner
	setStyle(el, frameStyle(fieldBox(c)))
	wrap := ""
	if in.doc != nil {
		// A document's lines stay lines, as screen readers read them.
		wrap = "off"
	}
	setAttr(el, "wrap", wrap)
	if tag == "input" {
		// A search field stays type=text with ARIA's searchbox role (setViewProps): type=search would add the browser's clear button and look, and clear the field on Escape.
		kind := "text"
		if c.Masked {
			kind = "password"
		}
		if el.Get("type").String() != kind {
			el.Set("type", kind)
		}
	}
	el.Set("placeholder", c.Placeholder)
	el.Set("readOnly", c.Readonly)
	el.Set("disabled", c.Disabled)
	setAttr(el, "inputmode", inputModes[c.KeyboardType])
	// A textarea that submits shows the return key's action too.
	hint := ""
	if c.Submit() != driver.SubmitBehaviorNewline {
		hint = enterHints[c.ReturnKey]
		if hint == "" {
			hint = "enter"
		}
	}
	setAttr(el, "enterkeyhint", hint)
	setAttr(el, "autocapitalize", capitalize[c.AutoCapitalize])
	el.Set("spellcheck", !c.NoAutoCorrect && !c.HideCaret)
	autocorrect := ""
	if c.NoAutoCorrect {
		autocorrect = "off"
	}
	setAttr(el, "autocorrect", autocorrect)
	setAttr(el, "autocomplete", c.AutoComplete.String())
	maxLength := ""
	if c.MaxLength > 0 {
		maxLength = strconv.Itoa(c.MaxLength)
	}
	setAttr(el, "maxlength", maxLength)
	if in.lang != c.Style.Font.Language {
		in.lang = c.Style.Font.Language
		setAttr(el, "lang", in.lang)
	}
	css := fontStyle(c.Style)
	if c.Multiline && !inputShowsNothing(c) {
		css["tab-size"] = s.tabSizeCSS(c.Style)
	}
	if c.Multiline && c.Padding != (driver.Edges{}) {
		pad := webstyle.Px(c.Padding.Top) + " " + webstyle.Px(c.Padding.Right) + " " + webstyle.Px(c.Padding.Bottom) + " " + webstyle.Px(c.Padding.Left)
		css["padding"] = pad
		css["scroll-padding"] = pad
	}
	switch {
	case c.HideCaret:
		css["caret-color"] = "transparent"
	case c.Caret() != 0:
		css["caret-color"] = webstyle.Color(c.Caret())
	}
	classes := el.Get("classList")
	if c.SelectionColor != 0 {
		s.selectionStyle()
		classes.Call("add", "nsgo-selection")
		css["--nsgo-selection"] = webstyle.Color(c.Highlight())
	} else {
		classes.Call("remove", "nsgo-selection")
	}
	if c.PlaceholderColor != 0 {
		s.fieldStyle()
		classes.Call("add", "nsgo-placeholder")
		css["--nsgo-placeholder"] = webstyle.Color(c.PlaceholderColor)
	} else {
		classes.Call("remove", "nsgo-placeholder")
	}
	// A textarea's bar is NSGo's own (scrollbar.go).
	if c.Multiline {
		s.barStyle()
		classes.Call("add", "nsgo-no-bar")
		if !v.hoversBar {
			v.hoversBar = true
			v.listeners.on(v.el, "pointermove", func(e js.Value) { s.hoverBar(v, e) })
		}
		if c.HideIndicator {
			s.hideBar(v)
		}
	} else {
		classes.Call("remove", "nsgo-no-bar")
	}
	if inputShowsNothing(c) {
		// An editor's hidden text sink is not a user-scrollable box: a
		// textarea's default overflow: auto promotes each narrow sink into
		// composited scroller layers. Hidden overflow keeps it uncomposited
		// while the browser still scrolls it to keep the IME caret in view.
		css["opacity"] = "0"
		css["overflow"] = "hidden"
	}
	s.setClass(el, &in.look, s.sortedCSS(css))
	if in.doc != nil {
		s.showDocument(v)
	}
}

func (s *surface) inputScrollMetrics(v *view) (offset driver.Point, maxY driver.Points) {
	if v.input == nil || v.input.config == nil || !v.input.config.Multiline || v.inner.IsUndefined() || v.inner.IsNull() {
		return driver.Point{}, 0
	}
	el := v.inner
	offset = driver.Point{
		X: driver.Points(max(el.Get("scrollLeft").Float(), 0)),
		Y: driver.Points(max(el.Get("scrollTop").Float(), 0)),
	}
	if el.Get("value").String() == "" {
		return offset, 0
	}
	maxY = driver.Points(max(el.Get("scrollHeight").Float()-el.Get("clientHeight").Float(), 0))
	return offset, maxY
}

func (s *surface) reportInputScroll(v *view, force bool) {
	in := v.input
	if in == nil || in.config == nil || !in.config.Multiline {
		return
	}
	offset, maxY := s.inputScrollMetrics(v)
	if !force && in.scrollReported && offset == in.lastScroll && maxY == in.lastScrollMax && in.applied == in.lastApplied {
		return
	}
	in.scrollReported = true
	in.lastScroll = offset
	in.lastScrollMax = maxY
	in.lastApplied = in.applied
	s.send(v, driver.Event{
		Kind:  driver.EventScroll,
		Point: offset,
		Size:  driver.Size{Width: v.frame.Size.Width, Height: v.frame.Size.Height + maxY},
		Count: in.applied,
	})
}

func (s *surface) scrollInputTo(v *view, to driver.Point, animated bool) {
	in := v.input
	if in == nil || in.config == nil || !in.config.Multiline || v.inner.IsUndefined() || v.inner.IsNull() {
		return
	}
	s.dropGlide(v)
	el := v.inner
	_, maxY := s.inputScrollMetrics(v)
	y := min(max(float64(to.Y), 0), float64(maxY))
	if animated {
		opts := js.Global().Get("Object").New()
		opts.Set("top", y)
		opts.Set("behavior", "smooth")
		el.Call("scrollTo", opts)
	} else {
		el.Set("scrollTop", y)
	}
	in.quiet = &[2]float64{el.Get("scrollLeft").Float(), el.Get("scrollTop").Float()}
	s.reportInputScroll(v, true)
}

// inputScrolled shows a textarea's bar as the user scrolls it; a scroll of
// the core's (scrollInputTo) only moves it.
func (s *surface) inputScrolled(v *view) {
	in, el := v.input, v.inner
	quiet := in.quiet != nil && in.quiet[0] == el.Get("scrollLeft").Float() && in.quiet[1] == el.Get("scrollTop").Float()
	in.quiet = nil
	if !quiet {
		s.showBar(v)
	} else if v.bar != nil {
		s.placeBar(v)
	}
}

// fieldStyle adds fieldCSS to the page once.
func (s *surface) fieldStyle() {
	if s.fieldCSS {
		return
	}
	s.fieldCSS = true
	pageStyle(s.doc, "nsgo-field", fieldCSS)
}
