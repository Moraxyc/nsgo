//go:build linux && !android

package linux

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
)

// Text inputs are GTK's own: a GtkEntry for one line, or a GtkTextView in
// a GtkScrolledWindow when multiline, hosted in the input's widget at its
// content box; the view draws the box. A text view has no placeholder, so
// a label under it shows one while the text is empty. The editors' signals
// answer maxLength (insert-text, cut and inserted again) and Return
// natively, and field.State turns them into NSH's events, holding a value
// the app sets while an input method preedits until the preedit ends.
// GTK counts characters, which the backend converts to UTF-16 units.
//
// Each editor's CSS is a display provider scoped to the editor's name,
// since a widget's own provider never reaches the nodes inside it: the
// selection, the placeholder, the caret.

// GtkTextIter, opaque and on the stack in C; generously sized.
type textIter [32]uintptr

var (
	gtkTextViewNew                  func() uintptr
	gtkTextViewGetBuffer            func(uintptr) uintptr
	gtkTextViewScrollMarkOnscreen   func(uintptr, uintptr)
	gtkTextBufferGetInsert          func(uintptr) uintptr
	gtkTextViewSetWrapMode          func(uintptr, int32)
	gtkTextViewSetEditable          func(uintptr, int32)
	gtkTextViewSetCursorVisible     func(uintptr, int32)
	gtkTextViewSetJustification     func(uintptr, int32)
	gtkTextViewSetAcceptsTab        func(uintptr, int32)
	gtkTextViewSetInputPurpose      func(uintptr, int32)
	gtkTextViewSetInputHints        func(uintptr, int32)
	gtkTextViewSetTopMargin         func(uintptr, int32)
	gtkTextViewSetBottomMargin      func(uintptr, int32)
	gtkTextViewSetLeftMargin        func(uintptr, int32)
	gtkTextViewSetRightMargin       func(uintptr, int32)
	gtkWidgetObserveControllers     func(uintptr) uintptr
	gtkEventControllerKeyGetType    func() uintptr
	gtkEventControllerKeyGetIM      func(uintptr) uintptr
	gtkIMContextReset               func(uintptr)
	gtkIMContextGetPreeditString    func(im uintptr, text, attrs *uintptr, cursor *int32)
	gtkIMContextSetCursorLocation   func(im uintptr, area *gdkRectangle)
	pangoAttrListGetIterator        func(uintptr) uintptr
	pangoAttrIteratorRange          func(iter uintptr, start, end *int32)
	pangoAttrIteratorNext           func(uintptr) int32
	pangoAttrIteratorGet            func(iter uintptr, kind int32) uintptr
	pangoAttrIteratorDestroy        func(uintptr)
	gtkTextBufferSetText            func(uintptr, *byte, int32)
	gtkTextBufferGetText            func(uintptr, *textIter, *textIter, int32) uintptr
	gtkTextBufferGetBounds          func(uintptr, *textIter, *textIter)
	gtkTextBufferGetSelectionBound  func(uintptr, *textIter, *textIter) int32
	gtkTextBufferGetIterAtOffset    func(uintptr, *textIter, int32)
	gtkTextBufferSelectRange        func(uintptr, *textIter, *textIter)
	gtkTextBufferInsert             func(uintptr, uintptr, *byte, int32)
	gtkTextBufferInsertAtCursor     func(uintptr, *byte, int32)
	gtkTextBufferDelete             func(uintptr, *textIter, *textIter)
	gtkTextBufferDeleteSelection    func(uintptr, int32, int32) int32
	gtkTextBufferBeginUserAction    func(uintptr)
	gtkTextBufferEndUserAction      func(uintptr)
	gtkTextBufferGetCanUndo         func(uintptr) int32
	gtkTextBufferUndo               func(uintptr)
	gtkTextBufferGetTagTable        func(uintptr) uintptr
	gtkTextBufferApplyTag           func(uintptr, uintptr, *textIter, *textIter)
	gtkTextBufferRemoveTag          func(uintptr, uintptr, *textIter, *textIter)
	gtkTextTagNew                   func(*byte) uintptr
	gtkTextTagTableAdd              func(uintptr, uintptr) int32
	gtkTextTagTableLookup           func(uintptr, *byte) uintptr
	gtkTextIterGetOffset            func(uintptr) int32
	gtkScrolledWindowNew            func() uintptr
	gtkScrolledWindowSetChild       func(uintptr, uintptr)
	gtkScrolledWindowSetPolicy      func(uintptr, int32, int32)
	gtkScrolledWindowGetVadjustment func(uintptr) uintptr
	gtkAdjustmentGetValue           func(uintptr) float64
	gtkAdjustmentSetValue           func(uintptr, float64)
	gtkAdjustmentGetLower           func(uintptr) float64
	gtkAdjustmentGetUpper           func(uintptr) float64
	gtkAdjustmentGetPageSize        func(uintptr) float64
	gtkEditableGetSelectionBounds   func(uintptr, *int32, *int32) int32
	gtkEditableInsertText           func(uintptr, *byte, int32, uintptr)
	gtkEditableSetPosition          func(uintptr, int32)
	gtkEditableGetDelegate          func(uintptr) uintptr
	gtkEntrySetInputPurpose         func(uintptr, int32)
	gtkEntrySetInputHints           func(uintptr, int32)
	gtkEntrySetAttributes           func(uintptr, uintptr)
	gtkWidgetSetName                func(uintptr, *byte)
	gtkLabelSetText                 func(uintptr, *byte)
	gtkLabelSetAttributes           func(uintptr, uintptr)
	gtkLabelSetXalign               func(uintptr, float32)
	gtkLabelSetYalign               func(uintptr, float32)
	gSignalStopEmissionByName       func(uintptr, *byte)
	gObjectSetStr                   func(uintptr, *byte, *byte, uintptr)
	pangoFindBaseDir                func(string, int32) int32
	gtkStyleContextAddForDisplay    func(uintptr, uintptr, uint32)
	gtkStyleContextRemoveDisplay    func(uintptr, uintptr)

	cbEntryInsert, cbEntryDelete, cbEntrySelection, cbPreedit                               uintptr
	cbBackspace, cbMoveCursor, cbDeleteFromCursor, cbSelectAll, cbBufferBegin, cbBufferEnd  uintptr
	cbBufferChanged, cbBufferInsert, cbBufferDelete, cbBufferMark, cbAreaKey, cbInputScroll uintptr
	editorProviders                                                                         atomic.Int64
)

func bindEditing() {
	bindEditorFont()
	for _, f := range []struct {
		fn   any
		name string
	}{
		{&gtkTextViewNew, "gtk_text_view_new"},
		{&gtkTextViewGetBuffer, "gtk_text_view_get_buffer"},
		{&gtkTextViewScrollMarkOnscreen, "gtk_text_view_scroll_mark_onscreen"},
		{&gtkTextBufferGetInsert, "gtk_text_buffer_get_insert"},
		{&gtkTextViewSetWrapMode, "gtk_text_view_set_wrap_mode"},
		{&gtkTextViewSetEditable, "gtk_text_view_set_editable"},
		{&gtkTextViewSetCursorVisible, "gtk_text_view_set_cursor_visible"},
		{&gtkTextViewSetJustification, "gtk_text_view_set_justification"},
		{&gtkTextViewSetAcceptsTab, "gtk_text_view_set_accepts_tab"},
		{&gtkTextViewSetInputPurpose, "gtk_text_view_set_input_purpose"},
		{&gtkTextViewSetInputHints, "gtk_text_view_set_input_hints"},
		{&gtkTextViewSetTopMargin, "gtk_text_view_set_top_margin"},
		{&gtkTextViewSetBottomMargin, "gtk_text_view_set_bottom_margin"},
		{&gtkTextViewSetLeftMargin, "gtk_text_view_set_left_margin"},
		{&gtkTextViewSetRightMargin, "gtk_text_view_set_right_margin"},
		{&gtkWidgetObserveControllers, "gtk_widget_observe_controllers"},
		{&gtkEventControllerKeyGetType, "gtk_event_controller_key_get_type"},
		{&gtkEventControllerKeyGetIM, "gtk_event_controller_key_get_im_context"},
		{&gtkIMContextReset, "gtk_im_context_reset"},
		{&gtkIMContextGetPreeditString, "gtk_im_context_get_preedit_string"},
		{&gtkIMContextSetCursorLocation, "gtk_im_context_set_cursor_location"},
		{&gtkTextBufferSetText, "gtk_text_buffer_set_text"},
		{&gtkTextBufferGetText, "gtk_text_buffer_get_text"},
		{&gtkTextBufferGetBounds, "gtk_text_buffer_get_bounds"},
		{&gtkTextBufferGetSelectionBound, "gtk_text_buffer_get_selection_bounds"},
		{&gtkTextBufferGetIterAtOffset, "gtk_text_buffer_get_iter_at_offset"},
		{&gtkTextBufferSelectRange, "gtk_text_buffer_select_range"},
		{&gtkTextBufferInsert, "gtk_text_buffer_insert"},
		{&gtkTextBufferInsertAtCursor, "gtk_text_buffer_insert_at_cursor"},
		{&gtkTextBufferDelete, "gtk_text_buffer_delete"},
		{&gtkTextBufferDeleteSelection, "gtk_text_buffer_delete_selection"},
		{&gtkTextBufferBeginUserAction, "gtk_text_buffer_begin_user_action"},
		{&gtkTextBufferEndUserAction, "gtk_text_buffer_end_user_action"},
		{&gtkTextBufferGetCanUndo, "gtk_text_buffer_get_can_undo"},
		{&gtkTextBufferUndo, "gtk_text_buffer_undo"},
		{&gtkTextBufferGetTagTable, "gtk_text_buffer_get_tag_table"},
		{&gtkTextBufferApplyTag, "gtk_text_buffer_apply_tag"},
		{&gtkTextBufferRemoveTag, "gtk_text_buffer_remove_tag"},
		{&gtkTextTagNew, "gtk_text_tag_new"},
		{&gtkTextTagTableAdd, "gtk_text_tag_table_add"},
		{&gtkTextTagTableLookup, "gtk_text_tag_table_lookup"},
		{&gtkTextIterGetOffset, "gtk_text_iter_get_offset"},
		{&gtkScrolledWindowNew, "gtk_scrolled_window_new"},
		{&gtkScrolledWindowSetChild, "gtk_scrolled_window_set_child"},
		{&gtkScrolledWindowSetPolicy, "gtk_scrolled_window_set_policy"},
		{&gtkScrolledWindowGetVadjustment, "gtk_scrolled_window_get_vadjustment"},
		{&gtkAdjustmentGetValue, "gtk_adjustment_get_value"},
		{&gtkAdjustmentSetValue, "gtk_adjustment_set_value"},
		{&gtkAdjustmentGetLower, "gtk_adjustment_get_lower"},
		{&gtkAdjustmentGetUpper, "gtk_adjustment_get_upper"},
		{&gtkAdjustmentGetPageSize, "gtk_adjustment_get_page_size"},
		{&gtkEditableGetSelectionBounds, "gtk_editable_get_selection_bounds"},
		{&gtkEditableInsertText, "gtk_editable_insert_text"},
		{&gtkEditableSetPosition, "gtk_editable_set_position"},
		{&gtkEditableGetDelegate, "gtk_editable_get_delegate"},
		{&gtkEntrySetInputPurpose, "gtk_entry_set_input_purpose"},
		{&gtkEntrySetInputHints, "gtk_entry_set_input_hints"},
		{&gtkEntrySetAttributes, "gtk_entry_set_attributes"},
		{&gtkWidgetSetName, "gtk_widget_set_name"},
		{&gtkLabelSetText, "gtk_label_set_text"},
		{&gtkLabelSetAttributes, "gtk_label_set_attributes"},
		{&gtkLabelSetXalign, "gtk_label_set_xalign"},
		{&gtkLabelSetYalign, "gtk_label_set_yalign"},
		{&gtkWidgetGetAncestor, "gtk_widget_get_ancestor"},
		{&gtkPopoverMenuGetType, "gtk_popover_menu_get_type"},
		{&gdkSeatGetKeyboard, "gdk_seat_get_keyboard"},
		{&gdkDeviceGetDirection, "gdk_device_get_direction"},
		{&gtkStyleContextAddForDisplay, "gtk_style_context_add_provider_for_display"},
		{&gtkStyleContextRemoveDisplay, "gtk_style_context_remove_provider_for_display"},
	} {
		purego.RegisterLibFunc(f.fn, gtkLib, f.name)
	}
	purego.RegisterLibFunc(&gSignalStopEmissionByName, gobjectLib, "g_signal_stop_emission_by_name")
	purego.RegisterLibFunc(&gObjectSetStr, gobjectLib, "g_object_set")
	purego.RegisterLibFunc(&pangoFindBaseDir, pangoLib, "pango_find_base_dir")
	purego.RegisterLibFunc(&pangoAttrListGetIterator, pangoLib, "pango_attr_list_get_iterator")
	purego.RegisterLibFunc(&pangoAttrIteratorRange, pangoLib, "pango_attr_iterator_range")
	purego.RegisterLibFunc(&pangoAttrIteratorNext, pangoLib, "pango_attr_iterator_next")
	purego.RegisterLibFunc(&pangoAttrIteratorGet, pangoLib, "pango_attr_iterator_get")
	purego.RegisterLibFunc(&pangoAttrIteratorDestroy, pangoLib, "pango_attr_iterator_destroy")
}

func init() {
	cbEntryInsert = newCallback(entryInsertCallback)
	cbEntryDelete = newCallback(entryDeleteCallback)
	cbEntrySelection = newCallback(entrySelectionCallback)
	cbPreedit = newCallback(preeditCallback)
	cbBufferChanged = newCallback(bufferChangedCallback)
	cbBufferInsert = newCallback(bufferInsertCallback)
	cbBufferDelete = newCallback(bufferDeleteCallback)
	cbBufferMark = newCallback(bufferMarkCallback)
	cbBufferBegin = newCallback(bufferBeginCallback)
	cbBufferEnd = newCallback(bufferEndCallback)
	cbBackspace = newCallback(backspaceCallback)
	cbMoveCursor = newCallback(moveCursorCallback)
	cbDeleteFromCursor = newCallback(deleteFromCursorCallback)
	cbSelectAll = newCallback(selectAllCallback)
	cbAreaKey = newCallback(areaKeyCallback)
	cbInputScroll = newCallback(inputScrollCallback)
}

// cssColor is c in CSS.
func cssColor(c driver.Color) string {
	r, g, b, a := c.Components()
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", int(r*255), int(g*255), int(b*255), a)
}

// editorNames numbers editors across the process. Each editor's CSS is the display's, so it reaches every window, and node ids start again in each window: named by its id, an editor took the CSS of another window's editor with the same id, one still open or one closed with its provider left, such as a family its own CSS leaves to GTK's default.
var editorNames atomic.Uint64

// editorName is the widget name v's CSS selects.
func editorName(v *view) string { return fmt.Sprintf("nsgo-input-%d", v.editorNum) }

// entryStyle is the CSS an editor takes: no look of GTK's own, the view
// draws its box, and the input's text style, caret, selection and
// placeholder colors. A text view's placeholder label takes the text style too.
func entryStyle(v *view) string {
	in := v.inputConfig()
	f := in.Style.Font
	name := "#" + editorName(v)
	// The editor's own parts are at most two levels in, an entry's under its text.
	// Its context menu hangs there too and keeps the theme's look; selection and
	// placeholder sit under text as well and take their own rules (or the theme's
	// selection when none is set) while inheriting font properties from text.
	all := name + ", " + name + " > *:not(popover):not(selection):not(placeholder), " + name + " > text > *:not(popover):not(selection):not(placeholder), " + name + "-hint"
	var b strings.Builder
	fmt.Fprintf(&b, "%s { padding: 0; margin: 0; min-width: 0; min-height: 0; border: none; border-radius: 0; box-shadow: none; background: none; background-color: transparent; outline: none; }\n", all)
	caret := in.Style.Color
	if in.Caret() != 0 {
		caret = in.Caret()
	}
	caretCSS := cssColor(caret)
	if in.HideCaret {
		caretCSS = "transparent"
	}
	fmt.Fprintf(&b, "%s { color: %s; caret-color: %s; }\n", all, cssColor(in.Style.Color), caretCSS)
	// The caret's blink taken over from GTK (caret.go): the class hides the caret it draws.
	off := name + "." + caretOffClass
	fmt.Fprintf(&b, "%s, %s > text, %s * { caret-color: transparent; -gtk-secondary-caret-color: transparent; }\n", off, off, off)
	if f.Family != "" {
		fmt.Fprintf(&b, "%s { font-family: %s; }\n", all, gtkFamilies(f.Family))
	}
	// GTK scales CSS points by gtk-xft-dpi over 72, where pixels stay as they are; the size is already in logical pixels and carries the user's text size.
	if f.Size > 0 {
		fmt.Fprintf(&b, "%s { font-size: %.3fpx; }\n", all, float64(f.Size))
	}
	if f.Weight > 0 {
		fmt.Fprintf(&b, "%s { font-weight: %d; }\n", all, int(f.Weight))
	}
	if f.Italic {
		fmt.Fprintf(&b, "%s { font-style: italic; }\n", all)
	}
	if s := in.Style.LetterSpacing; s != 0 {
		fmt.Fprintf(&b, "%s { letter-spacing: %.3fpx; }\n", all, float64(s))
	}
	// A text view's lines, as a text's (text.go): Pango centers the font in each. A field's one line stays centered in its box.
	if in.Multiline && in.Style.LineHeight > 0 {
		fmt.Fprintf(&b, "%s { line-height: %.3fpx; }\n", all, float64(in.Style.LineHeight))
	}
	if features := driver.FontCSSFeatureSettings(f); features != "" {
		fmt.Fprintf(&b, "%s { font-feature-settings: %s; }\n", all, features)
	}
	if variations := driver.FontCSSVariationSettings(f); variations != "" {
		fmt.Fprintf(&b, "%s { font-variation-settings: %s; }\n", all, variations)
	}
	if c := in.Highlight(); c != 0 {
		fmt.Fprintf(&b, "%s selection { background-color: %s; color: %s; }\n", name, cssColor(c), cssColor(in.Style.Color))
	}
	placeholder := in.Style.Color.Faded(0.5)
	if in.PlaceholderColor != 0 {
		placeholder = in.PlaceholderColor
	}
	fmt.Fprintf(&b, "%s placeholder, #%s-hint { color: %s; opacity: 1; }\n", name, editorName(v), cssColor(placeholder))
	return b.String()
}

// editorBounds returns the box v's editor fills: the padding box for a
// multiline text view so its scroll bar runs along the edges and its text
// scrolls under the padding, or the content box for a single-line entry.
func editorBounds(in *driver.InputConfig) driver.Bounds {
	b := in.Content
	if !in.Multiline {
		return b
	}
	p := in.Padding
	return driver.Bounds{
		Origin: driver.Point{X: b.Origin.X - p.Left, Y: b.Origin.Y - p.Top},
		Size:   driver.Size{Width: b.Size.Width + p.Left + p.Right, Height: b.Size.Height + p.Top + p.Bottom},
	}
}

// configure applies an input's look and behavior to its editor, making
// it on the first configuration and again when it becomes or stops being
// multiline.
func (w *window) configure(v *view, in *driver.InputConfig) {
	if v.kind == driver.KindInput && v.entry != 0 && w.focus == v && !v.inputConfig().Readonly && !v.inputConfig().Disabled &&
		(in.Disabled || in.Readonly || in.Multiline != (v.textView != 0)) {
		// Commit any active preedit while the old config still allows edits,
		// before turning disabled/read-only or rebuilding the editor.
		w.finishPreedit(v)
		w.endKeyWait(v)
	}
	v.input = in
	v.fs.Config = *in
	if v.kind != driver.KindInput {
		return
	}
	if v.entry != 0 && in.Multiline != (v.textView != 0) {
		text := w.editorText(v)
		focused := w.focus == v
		w.dropEditor(v)
		// Loaded first: a GtkText keeps the letter spacing it was made with.
		w.styleEntry(v)
		w.makeEditor(v, in.Multiline)
		w.setText(v, text)
		if focused {
			w.focusEntry(v)
		}
	} else if v.entry == 0 {
		w.makeEditor(v, in.Multiline)
	}
	w.queueAllocate(v.widget)
	editable := boolInt(!in.Readonly && !in.Disabled)
	purpose, hints := inputPurpose(in)
	dir := gtkTextDir(in.Style.RTL)
	if v.textView != 0 {
		// GTK_POLICY_AUTOMATIC = 1, GTK_POLICY_NEVER = 2, GTK_POLICY_EXTERNAL = 3. EXTERNAL hides GTK's scrollbar while keeping scrolling enabled.
		vpolicy := int32(1)
		if in.HideIndicator {
			vpolicy = 3
		}
		gtkScrolledWindowSetPolicy(v.entry, 2, vpolicy)
		tv := v.textView
		directTree(v.entry, dir)
		gtkWidgetSetDirection(v.hint, dir)
		gtkTextViewSetEditable(tv, editable)
		gtkTextViewSetCursorVisible(tv, boolInt(!in.HideCaret && !in.Readonly))
		gtkTextViewSetInputPurpose(tv, purpose)
		gtkTextViewSetInputHints(tv, hints)
		p := in.Padding
		gtkTextViewSetTopMargin(tv, int32(math.Round(float64(p.Top))))
		gtkTextViewSetBottomMargin(tv, int32(math.Round(float64(p.Bottom))))
		_, left, right := textViewBox(in)
		gtkTextViewSetLeftMargin(tv, left)
		gtkTextViewSetRightMargin(tv, right)
		// GTK turns left and right around for right-to-left text, the hint's place too.
		justify, x := int32(justifyLeft), float32(0)
		switch in.Style.Align {
		case driver.TextAlignCenter:
			justify, x = justifyCenter, 0.5
		case driver.TextAlignEnd:
			justify, x = justifyRight, 1
		}
		gtkTextViewSetJustification(tv, justify)
		gtkLabelSetJustify(v.hint, justify)
		gtkLabelSetText(v.hint, cstr(in.Placeholder))
		gtkLabelSetXalign(v.hint, x)
		// The placeholder wraps over the lines the box shows and ends the last in an ellipsis, rather than showing the top of a line cut by the box.
		lineH := float32(in.Style.LineHeight)
		if lineH <= 0 {
			e := w.fontExtent(in.Style.Font, uiFontFamily())
			lineH = float32(e.Ascent + e.Descent)
		}
		gtkLabelSetLines(v.hint, hintLines(float32(in.Content.Size.Height), lineH))
		gtkLabelSetEllipsize(v.hint, pangoEllipsizeEnd)
		setWidgetAttributes(v.hint, in, in.Placeholder, w.runRises(in, in.Placeholder, textViewWidth(in)), true)
		text := w.editorText(v)
		w.applyBufferStyle(v, text)
		w.updateEditorPlaceholder(v)
		v.showHint(text)
	} else {
		gtkEntrySetPlaceholderText(v.entry, cstr(in.Placeholder))
		directTree(v.entry, dir) // the placeholder's label too, which it made
		gtkEntrySetVisibility(v.entry, boolInt(!in.Masked))
		gtkEditableSetEditable(v.entry, editable)
		gtkEntrySetInputPurpose(v.entry, purpose)
		gtkEntrySetInputHints(v.entry, hints)
		w.styleEntryText(v, w.editorText(v), true)
		if label := entryPlaceholder(v.entry); label != 0 {
			setWidgetAttributes(label, in, in.Placeholder, w.runRises(in, in.Placeholder, driver.Auto), true)
		}
		w.alignEntry(v, w.editorText(v))
	}
	if in.Disabled && w.focus == v {
		// GTK takes the focus from an editor it makes insensitive without its focus controller's leave, and that controller then reports no enter as the field takes the focus again, so the focus leaves first.
		w.focusEntry(nil)
	}
	gtkWidgetSetSensitive(v.entry, boolInt(!in.Disabled))
	// A window that is not up keeps its focus: the blur is reported here.
	if in.Disabled && w.focus == v {
		w.focus = nil
		w.keyMatcher.Reset()
		w.stopCaretBlink()
		w.resetIMCursor()
		if v.events.Has(driver.EventBlur) {
			w.engine.Dispatch(driver.Event{Kind: driver.EventBlur, ID: v.id})
		}
	}
	w.styleEntry(v)
	if w.focus == v {
		w.scheduleIMCursor(true)
	}
}

// GtkWrapMode: at words, and at words, then characters.
const gtkWrapWord, gtkWrapWordChar = 2, 3

const gtkDeleteChars = 0 // GTK_DELETE_CHARS

// GTK's input purposes and hints.
const (
	purposeFreeForm, purposeDigits, purposeNumber, purposePhone = 0, 2, 3, 4
	purposeURL, purposeEmail, purposeName, purposePassword      = 5, 6, 7, 8
	purposePIN                                                  = 9

	hintSpellcheck, hintNoSpellcheck           = 1 << 0, 1 << 1
	hintUppercaseChars, hintUppercaseWords     = 1 << 4, 1 << 5
	hintUppercaseSentences, hintWordCompletion = 1 << 6, 1 << 2
)

// inputPurpose is what an input holds and how it is typed, for GTK's
// input methods and on-screen keyboards.
func inputPurpose(in *driver.InputConfig) (purpose, hints int32) {
	switch in.AutoComplete {
	case driver.AutoCompleteEmail:
		purpose = purposeEmail
	case driver.AutoCompleteTel:
		purpose = purposePhone
	case driver.AutoCompleteURL:
		purpose = purposeURL
	case driver.AutoCompleteName, driver.AutoCompleteGivenName, driver.AutoCompleteFamilyName, driver.AutoCompleteMiddleName:
		purpose = purposeName
	case driver.AutoCompletePassword, driver.AutoCompleteNewPassword:
		purpose = purposePassword
	case driver.AutoCompleteOneTimeCode:
		// GTK's PIN is digits only, so a code of letters too is free form.
		purpose = purposeFreeForm
		if in.KeyboardType == driver.KeyboardNumber {
			purpose = purposePIN
		}
	default:
		purpose = map[driver.KeyboardType]int32{driver.KeyboardEmail: purposeEmail, driver.KeyboardNumber: purposeDigits,
			driver.KeyboardDecimal: purposeNumber, driver.KeyboardPhone: purposePhone, driver.KeyboardURL: purposeURL}[in.KeyboardType]
	}
	if in.Masked && !in.Multiline {
		purpose = purposePassword
	}
	hints = hintSpellcheck | hintWordCompletion
	if in.NoAutoCorrect {
		hints = hintNoSpellcheck
	}
	switch in.AutoCapitalize {
	case driver.AutoCapitalizeSentences:
		hints |= hintUppercaseSentences
	case driver.AutoCapitalizeWords:
		hints |= hintUppercaseWords
	case driver.AutoCapitalizeCharacters:
		hints |= hintUppercaseChars
	}
	return purpose, hints
}

// makeEditor makes v's editor and connects its signals.
func (w *window) makeEditor(v *view, multiline bool) {
	if v.editorNum == 0 {
		v.editorNum = editorNames.Add(1)
	}
	v.fs.ID, v.fs.Dispatch = v.id, func(ev driver.Event) {
		if !w.closing.Load() && !v.deleted {
			w.engine.Dispatch(ev)
		}
	}
	v.inputScrollApplied = 0
	v.lastInputScroll = driver.Point{}
	v.lastInputScrollMax = 0
	v.lastInputApplied = 0
	v.inputScrollReported = false
	firstView := firstChildView(v.widget)
	if multiline {
		// The placeholder is exposed on the text view itself (GTK_ACCESSIBLE_PROPERTY_PLACEHOLDER), so its drawn label stays out of AT-SPI.
		v.hint = newAccessibleWidget(gtkLabelGetType(), enumValue("role", placeholderLabelRole))
		gObjectRefSink(v.hint)
		gtkWidgetSetFocusable(v.hint, 0)
		gtkWidgetSetCanTarget(v.hint, 0)
		gtkLabelSetWrap(v.hint, 1)
		// As applyLayout breaks the lines the field is measured with.
		gtkLabelSetWrapMode(v.hint, pangoWrapWordChar)
		// At the top of the content box, where the text view's first line is: a label centers its lines in its box.
		gtkLabelSetYalign(v.hint, 0)
		gtkWidgetSetName(v.hint, cstr(editorName(v)+"-hint"))
		gtkWidgetInsertBefore(v.hint, v.widget, firstView)
		v.entry = gtkScrolledWindowNew()
		gObjectRefSink(v.entry)
		gtkScrolledWindowSetPolicy(v.entry, 2, 1) // never across, as needed down
		v.textView = gtkTextViewNew()
		gtkTextViewSetWrapMode(v.textView, gtkWrapWordChar)
		gtkTextViewSetAcceptsTab(v.textView, 0)
		gtkScrolledWindowSetChild(v.entry, v.textView)
		v.buffer = gtkTextViewGetBuffer(v.textView)
		w.entries[v.textView] = v
		w.entries[v.buffer] = v
		gSignalConnect(v.buffer, "changed", cbBufferChanged, w.handle)
		gSignalConnect(v.buffer, "insert-text", cbBufferInsert, w.handle)
		gSignalConnect(v.buffer, "delete-range", cbBufferDelete, w.handle)
		gSignalConnect(v.buffer, "mark-set", cbBufferMark, w.handle)
		gSignalConnect(v.buffer, "begin-user-action", cbBufferBegin, w.handle)
		gSignalConnect(v.buffer, "end-user-action", cbBufferEnd, w.handle)
		gSignalConnect(v.textView, "backspace", cbBackspace, w.handle)
		gSignalConnect(v.textView, "move-cursor", cbMoveCursor, w.handle)
		gSignalConnect(v.textView, "delete-from-cursor", cbDeleteFromCursor, w.handle)
		gSignalConnect(v.textView, "select-all", cbSelectAll, w.handle)
		gSignalConnect(v.textView, "preedit-changed", cbPreedit, w.handle)
		gSignalConnect(v.textView, "paste-clipboard", cbPasteClipboard, w.handle)
		w.watchEditorKeys(v, v.textView)
		w.setupPrimaryPaste(v, v.textView)
		// Added after GtkTextView's own focus controller so GTK's focus-out
		// tells the GtkIMContext to leave before our leave callback runs.
		focus := gtkEventControllerFocusNew()
		gSignalConnect(focus, "enter", cbEntryFocusEnter, w.handle)
		gSignalConnect(focus, "leave", cbEntryFocusLeave, w.handle)
		gtkWidgetAddController(v.textView, focus)
		w.entries[focus] = v
		v.vadj = gtkScrolledWindowGetVadjustment(v.entry)
		if v.vadj != 0 {
			w.entries[v.vadj] = v
			gSignalConnect(v.vadj, "value-changed", cbInputScroll, w.handle)
			gSignalConnect(v.vadj, "changed", cbInputScroll, w.handle)
		}
		keys := gtkEventControllerKeyNew()
		gtkEventControllerSetPropagationPhase(keys, propagationPhaseCapture)
		gSignalConnect(keys, "key-pressed", cbAreaKey, w.handle)
		gtkWidgetAddController(v.textView, keys)
		w.entries[keys] = v
		gtkWidgetSetName(v.textView, cstr(editorName(v)))
	} else {
		v.entry = newEntry()
		gObjectRefSink(v.entry)
		gSignalConnect(v.entry, "changed", cbEntryChanged, w.handle)
		gSignalConnect(v.entry, "activate", cbEntryActivate, w.handle)
		gSignalConnect(v.entry, "notify::cursor-position", cbEntrySelection, w.handle)
		gSignalConnect(v.entry, "notify::selection-bound", cbEntrySelection, w.handle)
		// The entry's text widget, not the entry, takes the focus. Adding our
		// focus controller after GtkText's own ensures GTK's focus-out runs
		// gtk_im_context_focus_out before our leave callback commits or blurs.
		if text := gtkEditableGetDelegate(v.entry); text != 0 {
			focus := gtkEventControllerFocusNew()
			gSignalConnect(focus, "enter", cbEntryFocusEnter, w.handle)
			gSignalConnect(focus, "leave", cbEntryFocusLeave, w.handle)
			gtkWidgetAddController(text, focus)
			w.entries[focus] = v
			// The entry passes only changed on from its text widget, which makes the edits.
			gSignalConnect(text, "insert-text", cbEntryInsert, w.handle)
			gSignalConnect(text, "delete-text", cbEntryDelete, w.handle)
			gSignalConnect(text, "backspace", cbBackspace, w.handle)
			gSignalConnect(text, "move-cursor", cbMoveCursor, w.handle)
			gSignalConnect(text, "delete-from-cursor", cbDeleteFromCursor, w.handle)
			gSignalConnect(text, "preedit-changed", cbPreedit, w.handle)
			gSignalConnect(text, "paste-clipboard", cbPasteClipboard, w.handle)
			w.watchEditorKeys(v, text)
			w.setupPrimaryPaste(v, text)
			w.entries[text] = v
			trackAccessText(v, v.entry, text)
			w.watchEntryAlign(text)
		}
		gtkWidgetSetName(v.entry, cstr(editorName(v)))
	}
	// Hosted in the input's widget underneath any overlay children such as a Scrollbar host.
	gtkWidgetInsertBefore(v.entry, v.widget, firstView)
	w.entries[v.entry] = v
	w.syncFieldMenu(v)
	w.setNativeTarget(v, true)
	v.editorFocusable = w.inputFocusWidget(v) != 0
	if v.viewProps().ActiveDescendant != 0 || v.viewProps().Controls != nil {
		w.updateActiveAndControlsRelations(v)
	}
	if v.provider == 0 {
		v.provider = gtkCssProviderNew()
		gtkStyleContextAddForDisplay(gdkDisplayGetDefault(), v.provider, 800)
		editorProviders.Add(1)
	}
}

// dropEditor unparents and releases v's editor.
func (w *window) dropEditor(v *view) {
	w.clearEditorRelations(v)
	untrackAccessText(v)
	if w.focus == v {
		w.focus = nil
		w.resetIMCursor()
	}
	if w.caret.v == v {
		w.stopCaretBlink()
	}
	if w.awake == v {
		w.awake = nil
	}
	delete(w.resting, v)
	w.cancelKeyWait(v)
	v.preedit.Reset()
	w.setNativeTarget(v, false)
	for k, e := range w.entries {
		if e == v {
			delete(w.entries, k)
		}
	}
	for _, p := range []*uintptr{&v.entry, &v.hint} {
		if *p != 0 {
			w.unparentWidget(*p)
			gObjectUnref(*p)
			*p = 0
		}
	}
	v.textView, v.buffer, v.vadj = 0, 0, 0
	v.menuAction = false
	v.editorFocusable = false
	v.langTag, v.keepAllTag, v.alignTag = 0, 0, 0
	v.acting, v.changed, v.deleting, v.replacing = false, false, false, false
	v.riseTags = nil
	v.editorPlaceholder.reset()
}

// setWidgetAttributes gives a GtkLabel or GtkEntry showing text in in's style the attributes its CSS does not carry: the language, a Korean label's keep-all word breaks, no hyphens where a label breaks a word, and rises.
func setWidgetAttributes(widget uintptr, in *driver.InputConfig, text string, rises []runRise, label bool) {
	set := gtkEntrySetAttributes
	if label {
		set = gtkLabelSetAttributes
	}
	language := in.Style.Font.Language
	if language == "" && len(rises) == 0 && !label {
		set(widget, 0)
		return
	}
	list := pangoAttrListNew()
	add := func(attr uintptr, start, end uint32) {
		if attr != 0 {
			setAttributeRange(attr, start, end)
			pangoAttrListInsert(list, attr)
		}
	}
	if language != "" {
		add(pangoAttrLanguageNew(pangoLanguageFromString(cstr(language))), 0, ^uint32(0))
	}
	if label {
		add(pangoAttrInsertHyphensNew(0), 0, ^uint32(0))
	}
	if label && driver.KeepAllWords(language) && text != "" {
		for _, r := range driver.KeepAllWordRanges(text) {
			add(pangoAttrAllowBreaksNew(0), uint32(r[0]), uint32(r[1]))
		}
	}
	for _, r := range rises {
		add(pangoAttrRiseNew(r.rise), uint32(r.start), uint32(r.end))
	}
	set(widget, list)
	pangoAttrListUnref(list)
}

// styleEntryText gives a single-line editor holding text its attributes; without a restyle, for an edit, only when it has or had rises, which alone depend on the text.
func (w *window) styleEntryText(v *view, text string, restyle bool) {
	in := v.inputConfig()
	var rises []runRise
	if !in.Masked { // it shows bullets
		rises = w.runRises(in, text, driver.Auto)
	}
	if restyle || v.entryRises || len(rises) > 0 {
		setWidgetAttributes(v.entry, in, text, rises, false)
	}
	v.entryRises = len(rises) > 0
}

// entryPlaceholder is the label a GtkEntry's GtkText shows its placeholder in, or 0.
func entryPlaceholder(entry uintptr) uintptr {
	text := gtkEditableGetDelegate(entry)
	if text == 0 {
		return 0
	}
	for c := gtkWidgetGetFirstChild(text); c != 0; c = gtkWidgetGetNextSibling(c) {
		if gTypeIsA(c, gtkLabelGetType()) != 0 {
			return c
		}
	}
	return 0
}

// GTK's justifications, where left is a line's start.
const justifyLeft, justifyRight, justifyCenter = 0, 1, 2

// alignParagraphs keeps each paragraph of v at the start or end of the input's direction, as texts are: GTK takes them from the paragraph's own letters, so one written the other way gets the opposite justification.
func (w *window) alignParagraphs(v *view, text string, start, end *textIter) {
	if v.alignTag != 0 {
		gtkTextBufferRemoveTag(v.buffer, v.alignTag, start, end)
	}
	st := v.inputConfig().Style
	if st.Align == driver.TextAlignCenter {
		return
	}
	other := oppositeParagraphs(text, st.RTL)
	if len(other) == 0 {
		return
	}
	if v.alignTag == 0 {
		v.alignTag = gtkTextTagNew(nil)
		gtkTextTagTableAdd(gtkTextBufferGetTagTable(v.buffer), v.alignTag)
		gObjectUnref(v.alignTag)
	}
	justify := int32(justifyRight)
	if st.Align == driver.TextAlignEnd {
		justify = justifyLeft
	}
	gObjectSetBool(v.alignTag, cstr("justification"), justify, 0)
	v.tagRanges(v.alignTag, other)
}

// oppositeParagraphs returns the paragraphs of text, in characters with their line breaks, that GTK lays out against rtl. One without letters follows the one before it, else the one after.
func oppositeParagraphs(text string, rtl bool) (out [][2]int) {
	if !rtl && !strings.ContainsFunc(text, func(r rune) bool { return r >= 0x590 }) {
		return nil
	}
	at, last := 0, int32(pangoDirectionNeutral)
	for line := range strings.SplitAfterSeq(text, "\n") {
		end := at + utf8.RuneCountInString(line)
		if d := pangoFindBaseDir(line, int32(len(line))); d != pangoDirectionNeutral {
			if last == pangoDirectionNeutral {
				if (d == pangoDirectionRTL) != rtl && at > 0 {
					out = append(out, [2]int{0, at}) // those before the first with letters
				}
			}
			last = d
		}
		if last != pangoDirectionNeutral && (last == pangoDirectionRTL) != rtl && end > at {
			out = append(out, [2]int{at, end})
		}
		at = end
	}
	return out
}

// tagRanges applies tag to ranges of the text view's characters.
func (v *view) tagRanges(tag uintptr, ranges [][2]int) {
	var a, b textIter
	for _, r := range ranges {
		gtkTextBufferGetIterAtOffset(v.buffer, &a, int32(r[0]))
		gtkTextBufferGetIterAtOffset(v.buffer, &b, int32(r[1]))
		gtkTextBufferApplyTag(v.buffer, tag, &a, &b)
	}
}

// applyBufferStyle updates language, word breaks, alignment and baselines after edits and reflow.
func (w *window) applyBufferStyle(v *view, text string) {
	lang := v.inputConfig().Style.Font.Language
	var start, end textIter
	gtkTextBufferGetBounds(v.buffer, &start, &end)
	w.alignBuffer(v, text, &start, &end)
	w.alignParagraphs(v, text, &start, &end)
	if lang != "" {
		if v.langTag == 0 {
			tag := gtkTextTagNew(nil)
			gtkTextTagTableAdd(gtkTextBufferGetTagTable(v.buffer), tag)
			gObjectUnref(tag)
			v.langTag = tag
		}
		gObjectSetStr(v.langTag, cstr("language"), cstr(lang), 0)
		gtkTextBufferApplyTag(v.buffer, v.langTag, &start, &end)
	} else if v.langTag != 0 {
		gObjectSetBool(v.langTag, cstr("language-set"), 0, 0)
		gtkTextBufferRemoveTag(v.buffer, v.langTag, &start, &end)
	}
	tags, name := gtkTextBufferGetTagTable(v.buffer), cstr("no-hyphens")
	noHyphens := gtkTextTagTableLookup(tags, name)
	if noHyphens == 0 {
		noHyphens = gtkTextTagNew(name)
		gObjectSetBool(noHyphens, cstr("insert-hyphens"), 0, 0)
		gtkTextTagTableAdd(tags, noHyphens)
		gObjectUnref(noHyphens)
	} else {
		gtkTextBufferRemoveTag(v.buffer, noHyphens, &start, &end)
	}
	v.tagRanges(noHyphens, runeRanges(text, unhyphenatedRanges(text)))
	if v.keepAllTag != 0 {
		gtkTextBufferRemoveTag(v.buffer, v.keepAllTag, &start, &end)
	}
	if driver.KeepAllWords(lang) {
		ranges := keepAllRuneRanges(text)
		if len(ranges) > 0 {
			if v.keepAllTag == 0 {
				tag := gtkTextTagNew(nil)
				gObjectSetBool(tag, cstr("allow-breaks"), 0, 0)
				gtkTextTagTableAdd(gtkTextBufferGetTagTable(v.buffer), tag)
				gObjectUnref(tag)
				v.keepAllTag = tag
			}
			v.tagRanges(v.keepAllTag, ranges)
		}
	}
}

// releaseEditor lets a deleted input's editor and CSS go.
func (w *window) releaseEditor(v *view) {
	if v.provider != 0 {
		gtkStyleContextRemoveDisplay(gdkDisplayGetDefault(), v.provider)
		gObjectUnref(v.provider)
		editorProviders.Add(-1)
		v.provider = 0
	}
	if v.entry != 0 {
		w.dropEditor(v)
		w.keyframeChanged(v)
	}
}

// styleEntry reloads the editor's CSS from its input configuration.
func (w *window) styleEntry(v *view) {
	if v.provider != 0 {
		gtkCssProviderLoadFromString(v.provider, cstr(entryStyle(v)))
	}
}

// editorText is the text v's editor holds.
func (w *window) editorText(v *view) string {
	if v.buffer != 0 {
		var start, end textIter
		gtkTextBufferGetBounds(v.buffer, &start, &end)
		p := gtkTextBufferGetText(v.buffer, &start, &end, 0)
		s := goString(p)
		gFree(p)
		return s
	}
	if v.entry != 0 {
		return goString(gtkEditableGetText(v.entry))
	}
	return ""
}

// setText sets the editor's text, reporting nothing, keeping the caret
// where driver.CaretAfter puts it.
func (w *window) setText(v *view, text string) {
	old := w.editorText(v)
	if old == text {
		return
	}
	_, oldEnd := w.selection(v)
	v.setting = true
	v.deleting = false
	// GTK forgets the undo history of an editor whose whole text is set, so the field the user types in takes the part that differs as an edit.
	if w.focus == v && !v.inputConfig().Masked {
		from, to, insert := field.Replaced(old, text)
		start, end := charsOf(old, from), charsOf(old, to)
		if v.buffer != 0 {
			replaceInBuffer(v.buffer, start, end, insert)
		} else if delegate := gtkEditableGetDelegate(v.entry); delegate != 0 {
			// Only what the keys' signals do comes into an entry's history. A selection would take the primary one from the user.
			gtkEditableSetPosition(v.entry, int32(start))
			if gone := old[driver.UTF16Offset(old, from):driver.UTF16Offset(old, to)]; gone != "" {
				n := 0
				for it := graphemes.FromString(gone); it.Next(); {
					n++
				}
				gSignalEmitByName(delegate, cstr("delete-from-cursor"), int32(gtkDeleteChars), int32(n))
			}
			if insert != "" {
				gSignalEmitByName(delegate, cstr("insert-at-cursor"), cstr(insert))
			}
		}
	}
	if w.editorText(v) != text {
		if v.buffer != 0 {
			gtkTextBufferSetText(v.buffer, cstr(text), -1)
		} else {
			gtkEditableSetText(v.entry, cstr(text))
		}
	}
	u := driver.CaretAfter(old, unitsOf(old, oldEnd), text)
	at := utf8.RuneCountInString(text[:driver.UTF16Offset(text, u)])
	if v.buffer != 0 {
		var it textIter
		gtkTextBufferGetIterAtOffset(v.buffer, &it, int32(at))
		gtkTextBufferSelectRange(v.buffer, &it, &it)
		runtime.KeepAlive(&it)
	} else {
		w.placeCaret(v, at, at)
	}
	v.setting = false
	v.fs.SetSelection(driver.TextRange{Start: u, End: u})
	w.updateHint(v)
	if w.focus == v {
		w.scheduleIMCursor(true)
	}
}

// updateHint shows a text view's placeholder while its text and IME preedit are empty.
func (w *window) updateHint(v *view) {
	if v.hint != 0 {
		v.showHint(w.editorText(v))
	}
}

func (v *view) showHint(text string) {
	gtkWidgetSetVisible(v.hint, boolInt(shouldShowHint(v.inputConfig().Placeholder, text, v.preedit.Active())))
}

// setValue sets an input's text unless the user edited it after edit
// number count; during a preedit it waits for its end, and while an input
// method has a key in flight, for what the key does.
func (w *window) setValue(v *view, value string, count uint32) {
	if v.entry == 0 || count < v.fs.Count {
		return
	}
	if w.holdKeyWaitValue(v, value, count) {
		return
	}
	if v.fs.Value(value, count) {
		w.setText(v, value)
	}
}

// setSelection is ItemSelection: it waits for an in-flight key or active
// composition as setValue does, reporting whether the selection was applied
// or held.
func (w *window) setSelection(v *view, r driver.TextRange, count uint32) bool {
	if v.entry == 0 || count != 0 && count <= v.fs.Count {
		return false
	}
	if w.holdKeyWaitSelection(v, r, count) {
		return true
	}
	if !v.fs.Select(r, count) {
		return false
	}
	w.selectRange(v, r)
	return true
}

// selection is the editor's selection in characters.
func (w *window) selection(v *view) (start, end int) {
	if v.buffer != 0 {
		var s, e textIter
		gtkTextBufferGetSelectionBound(v.buffer, &s, &e)
		so, eo := int(gtkTextIterGetOffset(uintptr(unsafe.Pointer(&s)))), int(gtkTextIterGetOffset(uintptr(unsafe.Pointer(&e))))
		runtime.KeepAlive(&s)
		runtime.KeepAlive(&e)
		return so, eo
	}
	if r := w.resting[v]; r != nil {
		return min(r.bound, r.at), max(r.bound, r.at)
	}
	var s, e int32
	gtkEditableGetSelectionBounds(v.entry, &s, &e)
	return int(min(s, e)), int(max(s, e))
}

// unitsOf converts n characters of text to UTF-16 units, and charsOf
// back.
func unitsOf(text string, n int) int {
	i := 0
	for b := range text {
		if i == n {
			return driver.UTF16Units(text, b)
		}
		i++
	}
	return driver.UTF16Len(text)
}

func charsOf(text string, units int) int {
	return utf8.RuneCountInString(text[:driver.UTF16Offset(text, units)])
}

// selectRange is ItemSelection.
func (w *window) selectRange(v *view, r driver.TextRange) {
	if v.entry == 0 {
		return
	}
	text := w.editorText(v)
	start, end := charsOf(text, max(r.Start, 0)), charsOf(text, max(r.End, r.Start))
	v.setting = true
	if v.buffer != 0 {
		var s, e textIter
		gtkTextBufferGetIterAtOffset(v.buffer, &s, int32(end))
		gtkTextBufferGetIterAtOffset(v.buffer, &e, int32(start))
		gtkTextBufferSelectRange(v.buffer, &s, &e)
	} else {
		w.placeCaret(v, start, end)
	}
	v.setting = false
	v.fs.SetSelection(driver.TextRange{Start: unitsOf(text, start), End: unitsOf(text, end)})
	w.revealInputCaret(v)
	if w.focus == v {
		w.scheduleIMCursor(true)
	}
}

// revealInputCaret lets GTK validate layout before minimally scrolling to the
// insertion mark. Unfocused fields keep their viewport.
func (w *window) revealInputCaret(v *view) {
	if w.focus == v && v.textView != 0 {
		gtkTextViewScrollMarkOnscreen(v.textView, gtkTextBufferGetInsert(v.buffer))
	}
}

// commitComposition is ItemCommitComposition: GTK resets the editor's input method, as it does when the focus leaves, and what it composed is committed as on a blur. A value the app set during the composition replaces what was composed instead, as GTK keeps the preedit out of the text: what an input method commits on the reset anyway, as IBus engines in commit mode, Hangul and GtkIMContextSimple's tentative match do, is not the user's edit.
func (w *window) commitComposition(v *view) {
	if v.entry == 0 || !v.preedit.Active() {
		w.endKeyWait(v)
		return
	}
	value, ok := v.fs.Replace(func() {
		// What the reset brings back, a commit or the preedit's end, belongs to a composition that is over.
		v.preedit.Reset()
		resetInputMethod(v)
		v.preedit.Reset()
	})
	if !ok {
		w.finishPreedit(v)
		return
	}
	w.setText(v, value)
	w.selectHeld(v)
	w.updateHint(v)
}

// resetInputMethod resets the input method context of v's editor. It is reset whether a key or anything else began the composition, which gtk_text_view_reset_im_context leaves alone.
func resetInputMethod(v *view) {
	widget := v.textView
	if widget == 0 {
		widget = gtkEditableGetDelegate(v.entry)
	}
	if im := inputMethodOf(widget); im != 0 {
		gtkIMContextReset(im)
	}
}

// inputMethodOf returns the input method context of an editor, a GtkText or a GtkTextView, which GTK keeps private and hands to the editor's key controller, or 0 when the controllers have none, as a read-only GtkText's. The editor owns it.
func inputMethodOf(editor uintptr) uintptr {
	if editor == 0 {
		return 0
	}
	controllers := gtkWidgetObserveControllers(editor)
	if controllers == 0 {
		return 0
	}
	defer gObjectUnref(controllers)
	key := gtkEventControllerKeyGetType()
	for i := range gListModelGetNItems(controllers) {
		c := gListModelGetItem(controllers, i)
		if c == 0 {
			continue
		}
		var im uintptr
		if gTypeIsA(c, key) != 0 {
			im = gtkEventControllerKeyGetIM(c)
		}
		gObjectUnref(c)
		if im != 0 {
			return im
		}
	}
	return 0
}

// replaceInBuffer replaces the characters of a text view's buffer from start to end with text as one step of its undo history, with the caret behind it.
func replaceInBuffer(buffer uintptr, start, end int, text string) {
	gtkTextBufferBeginUserAction(buffer)
	var s, e textIter
	gtkTextBufferGetIterAtOffset(buffer, &s, int32(start))
	if start != end {
		gtkTextBufferGetIterAtOffset(buffer, &e, int32(end))
		gtkTextBufferDelete(buffer, &s, &e)
	}
	if text != "" {
		gtkTextBufferInsert(buffer, uintptr(unsafe.Pointer(&s)), cstr(text), int32(len(text)))
	}
	gtkTextBufferSelectRange(buffer, &s, &s)
	runtime.KeepAlive(&s)
	runtime.KeepAlive(&e)
	gtkTextBufferEndUserAction(buffer)
}

// insertText is ItemInsertText: replaces the current selection (or inserts at
// a collapsed caret) with text as a native edit obeying single-line,
// MaxLength, Readonly and Disabled rules, preserving GTK undo history and
// reporting one EventChangeText without firing EventKeyPress or EventPaste.
func (w *window) insertText(v *view, text string) {
	if v.entry == 0 || v.inputConfig().Readonly || v.inputConfig().Disabled {
		return
	}
	w.endKeyWait(v)
	if v.preedit.Active() {
		w.finishPreedit(v)
	}
	current := w.editorText(v)
	sChar, eChar := w.selection(v)
	sel := driver.TextRange{Start: unitsOf(current, sChar), End: unitsOf(current, eChar)}
	edit, ok := driver.ApplyInsert(current, sel, text, *v.inputConfig())
	if !ok {
		return
	}
	startChar := charsOf(current, edit.Start)
	endChar := charsOf(current, edit.End)
	caretChar := startChar + utf8.RuneCountInString(edit.Text)
	v.setting = true
	if v.buffer != 0 {
		replaceInBuffer(v.buffer, startChar, endChar, edit.Text)
	} else {
		delete(w.resting, v)
		gtkEditableSelectRegion(v.entry, int32(startChar), int32(endChar))
		if delegate := gtkEditableGetDelegate(v.entry); delegate != 0 {
			if startChar != endChar {
				gSignalEmitByName(delegate, cstr("backspace"))
			}
			if edit.Text != "" {
				gSignalEmitByName(delegate, cstr("insert-at-cursor"), cstr(edit.Text))
			}
		} else {
			if startChar != endChar {
				gtkEditableDeleteSelection(v.entry)
			}
			if edit.Text != "" {
				pos := int32(startChar)
				gtkEditableInsertText(v.entry, cstr(edit.Text), int32(len(edit.Text)), uintptr(unsafe.Pointer(&pos)))
			}
		}
		if sNow, eNow := w.selection(v); sNow != caretChar || eNow != caretChar || w.entryRests(v) {
			w.placeCaret(v, caretChar, caretChar)
		}
	}
	v.setting = false
	after := w.editorText(v)
	if v.buffer != 0 {
		w.applyBufferStyle(v, after)
		v.showHint(after)
	}
	if v.fs.Edited(after) {
		v.preedit.Edited()
	}
	w.revealInputCaret(v)
	w.blinkCaret(v)
	if v.fs.Events.Has(driver.EventSelectionChange) {
		w.reportSelection(v)
	} else {
		sNow, eNow := w.selection(v)
		v.fs.SetSelection(driver.TextRange{Start: unitsOf(after, sNow), End: unitsOf(after, eNow)})
		w.caretMoved(v)
	}
}

// reportSelection reports the user's selection in UTF-16 units. One an edit leaves waits for its text (edited).
func (w *window) reportSelection(v *view) {
	if !v.setting && (v.acting || w.editorText(v) != v.fs.Known()) {
		return
	}
	if !v.setting {
		w.caretMoved(v)
		if w.focus == v {
			w.scheduleIMCursor(true)
		}
	}
	if v.setting || v.entry == 0 || !v.fs.Events.Has(driver.EventSelectionChange) {
		return
	}
	text := w.editorText(v)
	s, e := w.selection(v)
	v.fs.Selected(driver.TextRange{Start: unitsOf(text, s), End: unitsOf(text, e)})
}

// edited follows a change of the editor's text and reports the user's edit, one in a text view when the user action it is part of ends: typing or pasting over a selection deletes it, then inserts.
func (w *window) edited(v *view) {
	text := w.editorText(v)
	if v.buffer != 0 {
		w.applyBufferStyle(v, text)
		v.showHint(text)
	} else {
		w.styleEntryText(v, text, false)
		if entryFollowsLetters() {
			w.alignEntry(v, text)
		}
	}
	if v.setting {
		return
	}
	if w.entryRests(v) {
		w.post(func() { w.restCaret(v) }) // edited without the focus, as by a paste the app asked for
	}
	if v.acting {
		v.changed = true
		return
	}
	w.reportEdit(v, text)
}

// reportEdit reports the edit that left text.
func (w *window) reportEdit(v *view, text string) {
	if v.deleting {
		v.deleting = false
		v.fs.Key("Backspace")
	}
	if v.fs.Edited(text) {
		v.preedit.Edited()
	}
	w.endKeyWait(v)
	w.blinkCaret(v)
	w.reportSelection(v)
}

// focusedEntry returns the input with keyboard focus, or nil.
func (w *window) focusedEntry() *view { return w.focus }

// focusEntry moves keyboard focus to v's editor without selecting a
// single-line field's text, or away from the focused one when v is nil.
func (w *window) focusEntry(v *view) {
	w.setControlFocus(nil)
	if v != nil && v.entry != 0 {
		w.setEditorFocusable(v, true)
		if v.textView != 0 {
			gtkWidgetGrabFocus(v.textView)
		} else {
			gtkEntryGrabFocusWithoutSelecting(v.entry)
			if !w.entryRests(v) {
				w.wakeCaret(v)
			}
		}
		return
	}
	if top := w.toplevel(); top != 0 {
		gtkWindowSetFocus(top, 0)
	}
}

// editorOf returns the live input an editor's signal came from.
func editorOf(widget, data uintptr) (*window, *view) {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return nil, nil
	}
	v := w.entries[widget]
	if v == nil || v.deleted {
		return nil, nil
	}
	return w, v
}

// entryChangedCallback reports a user's edit of a field.
func entryChangedCallback(entry uintptr, data uintptr) {
	if w, v := editorOf(entry, data); v != nil {
		w.edited(v)
	}
}

// entryActivateCallback is Return in a field.
func entryActivateCallback(entry uintptr, data uintptr) {
	if w, v := editorOf(entry, data); v != nil {
		w.endKeyWait(v)
		if _, blur := v.fs.Return(w.editorText(v), false); blur {
			w.focusEntry(nil)
		}
	}
}

// insertion answers whether the user may insert text, reporting its key:
// a cut insertion is made here instead.
func (w *window) insertion(v *view, text string, insert func(kept string)) bool {
	if v.setting || v.clipping {
		return true
	}
	lines := text
	if v.inputConfig().Multiline {
		lines = driver.LineFeeds(text)
	}
	kept, ok, whole := v.fs.Insert(w.editorText(v), 0, lines)
	if ok {
		v.deleting = false // the selection the text replaces
	}
	if whole && lines == text {
		return true
	}
	if ok && kept != "" {
		v.clipping = true
		insert(kept)
		v.clipping = false
	} else {
		w.endKeyWait(v)
	}
	return false
}

func entryInsertCallback(entry uintptr, text uintptr, length int32, position uintptr, data uintptr) {
	w, v := editorOf(entry, data)
	if v == nil {
		return
	}
	s := goString(text)
	if length >= 0 && int(length) < len(s) {
		s = s[:length]
	}
	if !w.insertion(v, s, func(kept string) { gtkEditableInsertText(entry, cstr(kept), -1, position) }) {
		gSignalStopEmissionByName(entry, cstr("insert-text"))
	}
}

func entryDeleteCallback(entry uintptr, start, end int32, data uintptr) {
	if _, v := editorOf(entry, data); v != nil && !v.setting && end != start {
		v.deleting = true
	}
}

func entrySelectionCallback(entry uintptr, pspec uintptr, data uintptr) {
	if w, v := editorOf(entry, data); v != nil {
		if !v.setting {
			delete(w.resting, v) // GTK moved its caret
		}
		w.reportSelection(v)
	}
}

// editorHasFocus reports whether editor still owns keyboard focus. During
// focus-out GTK updates the window's focus widget and clears has-focus
// before or as GtkText/GtkTextView notifies its GtkIMContext, so a
// preedit-changed("") from focus-out sees false while a user cancelling
// preedit while focused sees true.
func (w *window) editorHasFocus(v *view, editor uintptr) bool {
	if w.focus != v || editor == 0 || gtkWidgetHasFocus(editor) == 0 {
		return false
	}
	if top := w.toplevel(); top != 0 {
		if f := gtkWindowGetFocus(top); f != editor && f != v.entry {
			return false
		}
	}
	return true
}

// commitEditorText inserts text over any selection or at the caret through
// GTK's editing APIs so MaxLength, SingleLine and EventChangeText run normally.
func (w *window) commitEditorText(v *view, text string) {
	if text == "" || v.entry == 0 || v.inputConfig().Readonly || v.inputConfig().Disabled {
		return
	}
	if v.textView != 0 {
		gtkTextBufferDeleteSelection(v.buffer, 1, 1)
		gtkTextBufferInsertAtCursor(v.buffer, cstr(text), -1)
		return
	}
	gtkEditableDeleteSelection(v.entry)
	at := gtkEditableGetPosition(v.entry)
	gtkEditableInsertText(v.entry, cstr(text), int32(len(text)), uintptr(unsafe.Pointer(&at)))
	gtkEditableSetPosition(v.entry, at)
}

// finishPreedit commits any uncommitted preedit text and ends the active
// composition before the editor blurs or stops taking text. The input method
// is reset first: IBus answers a reset, which GTK's editors also do on any
// insertion, by committing the preedit itself, so inserting it before would
// enter it twice.
func (w *window) finishPreedit(v *view) {
	if v.preedit.Active() {
		v.preedit.BeginForceFinish()
		resetInputMethod(v)
	}
	if commit, _ := v.preedit.Finish(); commit != "" {
		w.commitEditorText(v, commit)
	}
	w.endComposition(v)
}

// endComposition reports the composition's end and applies a value and a selection the app set while it lasted.
func (w *window) endComposition(v *view) {
	if value, apply := v.fs.Compose(false, "", nil, nil, w.editorText(v)); apply {
		w.setText(v, value)
	}
	w.selectHeld(v)
	w.updateHint(v)
}

// selectHeld selects what the app set during a composition that has ended.
func (w *window) selectHeld(v *view) {
	if r, ok := v.fs.TakeSelection(); ok {
		w.selectRange(v, r)
	}
}

// preeditCallback follows an input method's preedit: its end applies a
// value the app set while it lasted, or defers to leave when focus is going.
func preeditCallback(widget uintptr, preedit uintptr, data uintptr) {
	w, v := editorOf(widget, data)
	if v == nil {
		return
	}
	text := goString(preedit)
	// Only defer to leave when v is the currently focused editor; otherwise
	// no leave callback will follow to finish a deferred preedit.
	focused := w.focus != v || w.editorHasFocus(v, widget)
	switch v.preedit.Changed(text, focused) {
	case preeditUpdate:
		sel, clauses := preeditDetail(widget, text)
		if value, apply := v.fs.Compose(true, text, sel, clauses, w.editorText(v)); apply {
			w.setText(v, value)
		}
		w.endKeyWait(v)
		w.updateHint(v)
		if w.focus == v {
			w.scheduleIMCursor(true)
		}
	case preeditEnd:
		w.endComposition(v)
		w.endKeyWait(v)
		if w.focus == v {
			w.scheduleIMCursor(true)
		}
	case preeditAwait:
		// Posted tasks run below the priority of the input method's messages, so the commit that follows the cleared preedit is reported first.
		w.post(func() {
			if !v.deleted && v.preedit.EndAwaited() {
				w.endComposition(v)
				if w.focus == v {
					w.scheduleIMCursor(true)
				}
			}
		})
	}
}

func bufferChangedCallback(buffer uintptr, data uintptr) {
	if w, v := editorOf(buffer, data); v != nil {
		w.edited(v)
	}
}

func bufferInsertCallback(buffer uintptr, iter uintptr, text uintptr, length int32, data uintptr) {
	w, v := editorOf(buffer, data)
	if v == nil {
		return
	}
	s := goString(text)
	if length >= 0 && int(length) < len(s) {
		s = s[:length]
	}
	if !w.insertion(v, s, func(kept string) { gtkTextBufferInsert(buffer, iter, cstr(kept), -1) }) {
		gSignalStopEmissionByName(buffer, cstr("insert-text"))
	}
}

func bufferDeleteCallback(buffer uintptr, start, end uintptr, data uintptr) {
	if w, v := editorOf(buffer, data); v != nil && !v.setting && gtkTextIterGetOffset(start) != gtkTextIterGetOffset(end) {
		if v.deleting && v.replacing {
			w.reportEdit(v, w.editorText(v)) // the last one, which no text replaced
		}
		s, e := w.selection(v)
		v.deleting, v.replacing = true, s != e && int(gtkTextIterGetOffset(start)) == s && int(gtkTextIterGetOffset(end)) == e
	}
}

func bufferBeginCallback(buffer uintptr, data uintptr) {
	if _, v := editorOf(buffer, data); v != nil {
		v.acting = true
	}
}

func bufferEndCallback(buffer uintptr, data uintptr) {
	w, v := editorOf(buffer, data)
	if v == nil {
		return
	}
	v.acting = false
	if !v.changed {
		w.reportSelection(v)
		return
	}
	v.changed = false
	if v.deleting && v.replacing {
		// GTK deletes the selection typed text replaces in an action of its own: the insertion that follows reports both.
		w.post(func() { w.endDeletion(v) })
		return
	}
	w.edited(v)
}

// endDeletion reports the deletion of a selection that no text replaced.
func (w *window) endDeletion(v *view) {
	if v.deleting && !v.acting && !v.deleted && v.entry != 0 {
		w.edited(v)
	}
}

// backspaceCallback reports deleteBackward: via EventTextCommand for inputs
// with ReportTextCommands (stopping GTK's own deletion), or otherwise reports
// a Backspace with nothing before the caret to delete, which an input of tags
// takes its last tag away by; one that deletes is reported as it does.
func backspaceCallback(editor uintptr, data uintptr) {
	w, v := editorOf(editor, data)
	if v == nil || v.setting || v.inputConfig().Disabled {
		return
	}
	if shouldReportTextCommand(*v.inputConfig(), v.setting, v.preedit.Active()) {
		gSignalStopEmissionByName(editor, cstr("backspace"))
		w.engine.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: v.id, Text: "deleteBackward:"})
		return
	}
	if v.inputConfig().Readonly {
		return
	}
	w.endKeyWait(v)
	if _, end := w.selection(v); end == 0 {
		v.fs.Key("Backspace")
	}
}

func moveCursorCallback(editor uintptr, step, count, extend int32, data uintptr) {
	w, v := editorOf(editor, data)
	if v == nil || !shouldReportTextCommand(*v.inputConfig(), v.setting, v.preedit.Active()) {
		return
	}
	if cmd := gtkMoveCursorCommand(step, count, extend); cmd != "" {
		gSignalStopEmissionByName(editor, cstr("move-cursor"))
		w.engine.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: v.id, Text: cmd})
	}
}

func deleteFromCursorCallback(editor uintptr, kind, count int32, data uintptr) {
	w, v := editorOf(editor, data)
	if v == nil || !shouldReportTextCommand(*v.inputConfig(), v.setting, v.preedit.Active()) {
		return
	}
	if cmd := gtkDeleteFromCursorCommand(kind, count); cmd != "" {
		gSignalStopEmissionByName(editor, cstr("delete-from-cursor"))
		w.engine.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: v.id, Text: cmd})
	}
}

func selectAllCallback(editor uintptr, selectAll int32, data uintptr) {
	w, v := editorOf(editor, data)
	if v == nil || !shouldReportTextCommand(*v.inputConfig(), v.setting, v.preedit.Active()) {
		return
	}
	if cmd := gtkSelectAllCommand(selectAll); cmd != "" {
		gSignalStopEmissionByName(editor, cstr("select-all"))
		w.engine.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: v.id, Text: cmd})
	}
}

func bufferMarkCallback(buffer uintptr, iter uintptr, mark uintptr, data uintptr) {
	if w, v := editorOf(buffer, data); v != nil {
		w.reportSelection(v)
	}
}

// areaKeyCallback answers Return in a text view: it breaks the line
// unless SubmitBehavior submits, and Shift or Alt with it always break.
func areaKeyCallback(controller uintptr, keyval, keycode, state uint32, data uintptr) int32 {
	w, v := editorOf(controller, data)
	if w != nil && w.ignoreTestInput() {
		return 1
	}
	if v == nil || keyval != gdkReturn && keyval != gdkKPEnter || v.fs.Composing() {
		return 0
	}
	return boolInt(!w.areaReturn(v, state))
}

// areaReturn answers Return in text view v with the modifiers in state, and reports whether the view still has to break the line.
func (w *window) areaReturn(v *view, state uint32) (insert bool) {
	w.endKeyWait(v)
	w.endDeletion(v)
	insert, blur := v.fs.Return(w.editorText(v), state&(gdkShift|gdkAlt) != 0)
	if !insert && blur {
		w.focusEntry(nil)
	}
	return insert
}

// entryFocusEnterCallback reports an editor taking keyboard focus, which ends a text selection: its keys are the editor's now.
func entryFocusEnterCallback(controller, data uintptr) {
	w, v := editorOf(controller, data)
	if v == nil || w.focus == v {
		return
	}
	w.setControlFocus(nil)
	w.clearSelection()
	w.focus = v
	w.keyMatcher.Reset()
	w.blinkCaret(v)
	if v.events.Has(driver.EventFocus) {
		w.engine.Dispatch(driver.Event{Kind: driver.EventFocus, ID: v.id})
	}
	w.caretMoved(v)
	w.scheduleIMCursor(true)
}

// entryFocusLeaveCallback reports an editor losing keyboard focus, after
// GTK's own focus controller has notified the editor's GtkIMContext. Any
// uncommitted preedit is committed and the composition ended before EventBlur.
func entryFocusLeaveCallback(controller, data uintptr) {
	w, v := editorOf(controller, data)
	if v == nil || w.focus != v {
		return
	}
	w.focus = nil
	w.keyMatcher.Reset()
	w.stopCaretBlink()
	w.resetIMCursor()
	w.endDeletion(v)
	w.finishPreedit(v)
	w.endKeyWait(v)
	if v.events.Has(driver.EventBlur) {
		w.engine.Dispatch(driver.Event{Kind: driver.EventBlur, ID: v.id})
	}
}

func (w *window) inputScrollMetrics(v *view) (offset driver.Point, maxY driver.Points) {
	if v.vadj == 0 {
		return driver.Point{}, 0
	}
	lower := gtkAdjustmentGetLower(v.vadj)
	upper := gtkAdjustmentGetUpper(v.vadj)
	page := gtkAdjustmentGetPageSize(v.vadj)
	val := gtkAdjustmentGetValue(v.vadj)
	offset = driver.Point{Y: driver.Points(max(val-lower, 0))}
	if w.editorText(v) == "" {
		return offset, 0
	}
	maxY = driver.Points(max(upper-lower-page, 0))
	return offset, maxY
}

func (w *window) reportInputScroll(v *view, force bool) {
	if v.textView == 0 || v.vadj == 0 || v.deleted || w.closing.Load() || w.engine == nil {
		return
	}
	offset, maxY := w.inputScrollMetrics(v)
	if !force && v.inputScrollReported && offset == v.lastInputScroll && maxY == v.lastInputScrollMax && v.inputScrollApplied == v.lastInputApplied {
		return
	}
	v.inputScrollReported = true
	v.lastInputScroll = offset
	v.lastInputScrollMax = maxY
	v.lastInputApplied = v.inputScrollApplied
	frame := v.frame.Size
	w.engine.Dispatch(driver.Event{
		Kind:  driver.EventScroll,
		ID:    v.id,
		Point: offset,
		Size:  driver.Size{Width: frame.Width, Height: frame.Height + maxY},
		Count: v.inputScrollApplied,
	})
}

func (w *window) scrollInputTo(v *view, p driver.Point) {
	if v.textView == 0 || v.vadj == 0 {
		return
	}
	v.inputScrollApplied++
	lower := gtkAdjustmentGetLower(v.vadj)
	upper := gtkAdjustmentGetUpper(v.vadj)
	page := gtkAdjustmentGetPageSize(v.vadj)
	maxY := max(upper-lower-page, 0)
	target := lower + min(max(float64(p.Y), 0), maxY)
	gtkAdjustmentSetValue(v.vadj, target)
	if v.lastInputApplied != v.inputScrollApplied {
		w.reportInputScroll(v, true)
	}
}

func (w *window) wheelInput(v *view, dy float64, notches bool) bool {
	if v.textView == 0 || v.vadj == 0 || dy == 0 {
		return false
	}
	lower := gtkAdjustmentGetLower(v.vadj)
	upper := gtkAdjustmentGetUpper(v.vadj)
	page := gtkAdjustmentGetPageSize(v.vadj)
	cur := gtkAdjustmentGetValue(v.vadj)
	if notches {
		dy *= float64(wheelNotchStep(driver.Points(page)))
	} else {
		dy *= touchpadScrollFactor
	}
	maxY := max(upper-lower-page, 0)
	next := lower + min(max(cur-lower+dy, 0), maxY)
	if next == cur {
		return false
	}
	gtkAdjustmentSetValue(v.vadj, next)
	return true
}

func inputScrollCallback(adj uintptr, data uintptr) {
	if w, v := editorOf(adj, data); v != nil {
		w.reportInputScroll(v, false)
		if w.focus == v {
			w.scheduleIMCursor(true)
		}
	}
}

// settleInputScroll lets multiline editor v's text view take its new
// height b. GTK's text view leaves its vertical adjustment alone as it is
// allocated while a scroll to the caret animates, and nothing updates
// the adjustment after the animation: a field that grows a line as the
// caret moves to it keeps its old page size and goes on scrolling toward
// the caret in it, its first line out of view. Ending the animation and
// allocating the text view again sizes the page and clamps the scroll.
func (w *window) settleInputScroll(v *view, b driver.Bounds) {
	if v.vadj == 0 || v.textView == 0 {
		return
	}
	height := gtkWidgetGetHeight(v.textView)
	if height <= 0 || gtkAdjustmentGetPageSize(v.vadj) == float64(height) {
		return
	}
	gtkAdjustmentSetValue(v.vadj, gtkAdjustmentGetValue(v.vadj))
	gtkWidgetQueueAllocate(v.textView)
	allocateNative(v.entry, b)
}
