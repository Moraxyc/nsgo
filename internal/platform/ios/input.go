//go:build ios

package ios

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
)

// Text inputs follow NSH's: a UITextField for one line, or a UITextView
// when multiline, at the content box inside the input's view, which
// draws the decoration and is the editor's delegate. A text view has no
// placeholder, so a label under it shows one while the text is empty.
// The delegate answers the editor's questions natively (maxLength, what
// Return does) and field.State turns what it hears into NSH's events,
// holding a value the app sets while an input method composes (the
// editor's marked text) until the composition ends.

type input struct {
	fs    field.State
	field objc.ID // the UITextField or UITextView
	undo  objc.ID // the document undo manager
	label objc.ID // a text view's placeholder
	// lift is how far a text view's lines, and its placeholder's, are drawn above where UIKit puts them: UIKit sets a line's extra height above its glyphs, where core.Text centers the font in the line.
	lift       float64
	bar        objc.ID // the InputAccessoryView's view
	multiline  bool
	focused    bool
	configured bool
	// applying is a change made here, clipping an insertion cut to
	// maxLength, lineBreak a line break typed with a modifier.
	applying, clipping, lineBreak bool
	// notifying counts active programmatic inputDelegate will/did scopes so
	// callbacks drained during them never nest programmatic notifications.
	notifying int
	// hardwareReturn keeps a physical Return's unhandled UIKit edit from being matched again as an unmodified software-keyboard action.
	hardwareReturn bool
	// replacement is the word the keyboard last put another text in place of in a field with NoAutoCorrect, until the main thread's next turn.
	replacement textReplacement
	// caretDrag is a floating cursor reported as EventCaretDrag, begun at
	// caretFrom and last at caretAt.
	caretDrag          bool
	caretFrom, caretAt apple.CGPoint
	// Multiline scrolling: scrollApplied counts ItemScrollTo commands applied; lastScroll* deduplicate scrollViewDidScroll: notifications.
	scrollApplied     uint32
	lastScroll        driver.Point
	lastScrollMax     driver.Points
	lastScrollApplied uint32
	scrollReported    bool
	// editMenu is the touch edit menu ItemEditMenu opened on this input: offered actions (0 when closed), its generation, its target rect in the editor, and the UIEditMenuInteraction (iOS 16+).
	editMenu        driver.EditAction
	editMenuGen     uint
	editMenuRect    apple.CGRect
	editInteraction objc.ID
	// mirror is the hidden text view VoiceOver reads a custom editor's document through, holding mirrored (documentMirror).
	mirror   objc.ID
	mirrored string
}

var classField, classTextView objc.Class

// inputMethods are the delegate methods of an input's view.
func inputMethods() []objc.MethodDef {
	return append([]objc.MethodDef{
		{Cmd: sel("layoutSubviews"), Fn: inputLayout},
		{Cmd: selChanged, Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).changed() }},
		{Cmd: sel("textFieldShouldReturn:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) bool {
			in := inputAt(self)
			if in == nil {
				return false
			}
			in.returnPressed()
			return false
		}},
		{Cmd: sel("textFieldDidBeginEditing:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).focusChanged(true) }},
		{Cmd: sel("textViewDidBeginEditing:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).focusChanged(true) }},
		{Cmd: sel("textFieldDidEndEditing:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).focusChanged(false) }},
		{Cmd: sel("textViewDidEndEditing:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).focusChanged(false) }},
		{Cmd: sel("textFieldDidChangeSelection:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).selectionMoved() }},
		{Cmd: sel("textViewDidChangeSelection:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).selectionMoved() }},
		{Cmd: sel("textViewDidChange:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).changed() }},
		{Cmd: sel("textField:shouldChangeCharactersInRange:replacementString:"), Fn: inputShouldChange},
		{Cmd: sel("textView:shouldChangeTextInRange:replacementText:"), Fn: inputShouldChange},
		{Cmd: sel("scrollViewDidScroll:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { inputAt(self).didScroll() }},
	}, editMenuMethods()...)
}

// registerInput registers the editor classes.
func registerInput() {
	caretRect := objc.MethodDef{Cmd: sel("caretRectForPosition:"), Fn: func(self objc.ID, cmd objc.SEL, pos objc.ID) apple.CGRect {
		if in := inputOf(self); in != nil && (in.fs.Config.HideCaret || in.fs.Config.Readonly) {
			return apple.CGRect{}
		}
		return apple.SendSuper[apple.CGRect](self, cmd, pos)
	}}
	deleteBackward := objc.MethodDef{Cmd: sel("deleteBackward"), Fn: func(self objc.ID, cmd objc.SEL) {
		in := inputOf(self)
		empty := false
		if in != nil {
			r, ok := in.selection()
			empty = in.text() == "" || ok && r == (driver.TextRange{})
		}
		apple.Super(self, cmd)
		// Deleting at the start of the field changes nothing, so no
		// delegate call reports it.
		if empty {
			in.fs.Key("Backspace")
		}
	}}
	editorPress := objc.MethodDef{Cmd: sel("pressesBegan:withEvent:"), Fn: func(self objc.ID, cmd objc.SEL, presses, event objc.ID) {
		in := inputOf(self)
		if in != nil {
			if v := views[self]; v != nil && v.surface != nil {
				if !iosInputAllowed(v.surface.window, event) {
					return
				}
				v.surface.noteModifiers(presses, true)
				if v.surface.engine != nil && v.surface.fieldKeys(v, presses) {
					v.surface.keyMatcher.Reset()
					return
				}
			}
			if in.fs.Config.ReportTextCommands && !in.fs.Config.Disabled {
				consumed := false
				apple.ForEach(presses, func(p objc.ID) {
					if key := p.Send(sel("key")); key != 0 {
						chars := apple.GoString(key.Send(sel("charactersIgnoringModifiers")))
						code := objc.Send[int](key, sel("keyCode"))
						flags := objc.Send[uint](key, sel("modifierFlags"))
						if in.dispatchTextCommand(chars, code, flags, true) {
							consumed = true
						}
					}
				})
				if consumed {
					return
				}
			}
		}
		hardwareReturn := false
		apple.ForEach(presses, func(p objc.ID) {
			if key := p.Send(sel("key")); key != 0 {
				code := objc.Send[int](key, sel("keyCode"))
				hardwareReturn = hardwareReturn || code == 40 || code == 88 // Return, keypad Enter
			}
		})
		if in == nil || !hardwareReturn {
			apple.Super(self, cmd, presses, event)
			return
		}
		in.hardwareReturn = true
		defer func() { in.hardwareReturn = false }()
		if _, composing := in.markedText(); composing {
			apple.Super(self, cmd, presses, event)
			return
		}
		// UITextField/UITextView can consume a physical Return before it reaches the controller: offer its actual modifiers first.
		pressesBegan(self, cmd, presses, event)
	}}
	returnEnd := objc.MethodDef{Cmd: sel("pressesEnded:withEvent:"), Fn: pressesEnded}
	returnCancel := objc.MethodDef{Cmd: sel("pressesCancelled:withEvent:"), Fn: pressesEnded}
	editorKeys := objc.MethodDef{Cmd: sel("keyCommands"), Fn: editorKeyCommands}
	floating := floatingCursorMethods()
	history := documentUndoMethods()
	textCmdAction := objc.MethodDef{Cmd: sel("nsgoTextCommand:"), Fn: invokeEditorTextCommand}
	classField = register("NsgoField", apple.Class("UITextField"), nil,
		slices.Concat([]objc.MethodDef{caretRect, deleteBackward, editorPress, returnEnd, returnCancel, editorKeys, textCmdAction}, pasteMethods(), editorAccess(), documentAccess(), floating, history))
	classTextView = register("NsgoTextView", apple.Class("UITextView"), nil, append(slices.Concat(pasteMethods(), editorAccess(), documentAccess(), floating, history), caretRect, deleteBackward, editorPress, returnEnd, returnCancel, editorKeys, textCmdAction,
		objc.MethodDef{Cmd: sel("nsgoInsertLineBreak:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if in := inputOf(self); in != nil && !in.fs.Config.Readonly {
				in.lineBreak = true
				self.Send(sel("insertText:"), apple.NSString("\n"))
				in.lineBreak = false
			}
		}},
	))
}

// textCommandUIKeyCommands builds the cached UIKeyCommands that intercept
// standard Apple/Cocoa Emacs Control chords ahead of UIKit's text input system
// on editors with InputConfig.ReportTextCommands. Created without a title so
// they do not appear in the iPadOS Command-hold shortcut HUD.
var (
	textCommandUIKeyCommandsOnce sync.Once
	textCommandUIKeyCommandsVal  objc.ID
)

func textCommandUIKeyCommands() objc.ID {
	textCommandUIKeyCommandsOnce.Do(func() {
		textCommandUIKeyCommandsVal = func() objc.ID {
			arr := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
			for _, spec := range iosTextCommandSpecs {
				c := objc.ID(apple.Class("UIKeyCommand")).Send(sel("keyCommandWithInput:modifierFlags:action:"),
					apple.NSString(spec.input), spec.flags, sel("nsgoTextCommand:"))
				c.Send(sel("setWantsPriorityOverSystemBehavior:"), true)
				c.Send(sel("setAllowsAutomaticLocalization:"), false)
				c.Send(sel("setAllowsAutomaticMirroring:"), false)
				arr.Send(sel("addObject:"), c)
			}
			return arr.Send(sel("copy"))
		}()
	})
	return textCommandUIKeyCommandsVal
}

func editorKeyCommands(self objc.ID, cmd objc.SEL) objc.ID {
	inherited := apple.SendSuper[objc.ID](self, cmd)
	in := inputOf(self)
	if in == nil {
		return inherited
	}
	needTextCmds := !onTV() && in.fs.Config.ReportTextCommands && !in.fs.Config.Disabled
	needLineBreak := in.multiline && in.fs.Config.Submit() != driver.SubmitBehaviorNewline
	if !needTextCmds && !needLineBreak {
		return inherited
	}
	commands := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	if needTextCmds {
		commands.Send(sel("addObjectsFromArray:"), textCommandUIKeyCommands())
	}
	if needLineBreak {
		// Shift and Option with Return break the line of a text view whose
		// Return submits, as chat apps do on hardware keyboards.
		for _, mods := range []int{1 << 17, 1 << 19} { // Shift, Option
			c := objc.ID(apple.Class("UIKeyCommand")).Send(sel("keyCommandWithInput:modifierFlags:action:"),
				apple.NSString("\r"), mods, sel("nsgoInsertLineBreak:"))
			c.Send(sel("setWantsPriorityOverSystemBehavior:"), true)
			commands.Send(sel("addObject:"), c)
		}
	}
	if inherited != 0 {
		commands.Send(sel("addObjectsFromArray:"), inherited)
	}
	return commands
}

func invokeEditorTextCommand(self objc.ID, _ objc.SEL, sender objc.ID) {
	in := inputOf(self)
	if in == nil || sender == 0 || !objc.Send[bool](sender, sel("isKindOfClass:"), apple.Class("UIKeyCommand")) {
		return
	}
	chars := apple.GoString(sender.Send(sel("input")))
	flags := objc.Send[uint](sender, sel("modifierFlags"))
	in.dispatchTextCommand(chars, 0, flags, true)
}

// floatingCursorMethods report the floating cursor of a held space bar,
// or of two fingers on an iPad's keyboard, as EventCaretDrag on an input
// with ReportCaretDrag, leaving the field's selection; a drag that begins
// while an input method composes moves it as UIKit does.
func floatingCursorMethods() []objc.MethodDef {
	drag := func(in *input, phase driver.GesturePhase, p apple.CGPoint) {
		in.caretAt = p
		at := driver.Point{X: driver.Points(p.X - in.caretFrom.X), Y: driver.Points(p.Y - in.caretFrom.Y)}
		in.fs.Dispatch(driver.Event{Kind: driver.EventCaretDrag, ID: in.fs.ID, Phase: phase, Point: at})
	}
	return []objc.MethodDef{
		{Cmd: sel("beginFloatingCursorAtPoint:"), Fn: func(self objc.ID, cmd objc.SEL, p apple.CGPoint) {
			in := inputOf(self)
			if in == nil || !in.fs.Config.ReportCaretDrag {
				apple.Super(self, cmd, p)
				return
			}
			if _, composing := in.markedText(); composing {
				apple.Super(self, cmd, p)
				return
			}
			in.caretDrag, in.caretFrom = true, p
			drag(in, driver.GestureBegan, p)
		}},
		{Cmd: sel("updateFloatingCursorAtPoint:"), Fn: func(self objc.ID, cmd objc.SEL, p apple.CGPoint) {
			if in := inputOf(self); in != nil && in.caretDrag {
				drag(in, driver.GestureChanged, p)
				return
			}
			apple.Super(self, cmd, p)
		}},
		{Cmd: sel("endFloatingCursor"), Fn: func(self objc.ID, cmd objc.SEL) {
			if in := inputOf(self); in != nil && in.caretDrag {
				in.caretDrag = false
				drag(in, driver.GestureEnded, in.caretAt)
				return
			}
			apple.Super(self, cmd)
		}},
	}
}

func (in *input) canPerformTextCommand(sender objc.ID) bool {
	if in == nil || !in.fs.Config.ReportTextCommands || in.fs.Config.Disabled {
		return false
	}
	if _, composing := in.markedText(); composing {
		return false
	}
	if sender != 0 && objc.Send[bool](sender, sel("isKindOfClass:"), apple.Class("UIKeyCommand")) {
		var keys []driver.KeyBinding
		if v := views[in.field]; v != nil && v.surface != nil {
			keys = v.surface.keys
		}
		chars := apple.GoString(sender.Send(sel("input")))
		flags := objc.Send[uint](sender, sel("modifierFlags"))
		return len(resolveIOSTextCommands(in.fs.Config, false, keys, chars, 0, flags)) > 0
	}
	return true
}

func (in *input) dispatchTextCommand(chars string, hidKeyCode int, flags uint, matchKeymap bool) bool {
	if in == nil || in.fs.Dispatch == nil {
		return false
	}
	_, composing := in.markedText()
	cmds := resolveIOSTextCommands(in.fs.Config, composing, nil, chars, hidKeyCode, flags)
	if len(cmds) == 0 {
		return false
	}
	if v := views[in.field]; v != nil && v.surface != nil && v.surface.engine != nil {
		s := v.surface
		if !apple.Modifiers(flags).HoldsShortcut(false) {
			s.engine.InputModality(driver.ModalityKeyboard)
		}
		if matchKeymap && s.dispatchKeyChord(apple.KeyNames(normalizeTextCommandKey(chars, hidKeyCode), flags)) {
			return true
		}
	}
	for _, cmd := range cmds {
		in.fs.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: in.fs.ID, Text: cmd})
	}
	return true
}

// inputOf returns the input an editor belongs to; inputAt the one of an
// input's view.
func inputOf(editor objc.ID) *input {
	if v := views[editor]; v != nil {
		return v.input
	}
	return nil
}

func inputAt(native objc.ID) *input { return inputOf(native) }

func (v *view) newInput() {
	v.native = objc.ID(classInput).Send(selNew)
	v.input = &input{fs: field.State{ID: v.id, Dispatch: v.surface.engine.Dispatch, Inline: true}}
	v.setEditor(false)
}

// setEditor replaces an input's editor, keeping its text.
func (v *view) setEditor(multiline bool) {
	in := v.input
	text := ""
	if in.field != 0 {
		in.closeEditMenu()
		in.editInteraction = 0
		text = in.text()
		in.field.Send(selRemoveFromSuperview)
		delete(views, in.field)
		in.dropUndo()
		if in.label != 0 {
			in.label.Send(selRemoveFromSuperview)
			in.label = 0
		}
	}
	in.scrollApplied = 0
	in.lastScroll = driver.Point{}
	in.lastScrollMax = 0
	in.lastScrollApplied = 0
	in.scrollReported = false
	if multiline {
		tv := objc.ID(classTextView).Send(selNew)
		tv.Send(sel("setBackgroundColor:"), objc.ID(apple.Class("UIColor")).Send(sel("clearColor")))
		tv.Send(sel("setTextContainerInset:"), edgeInsets{})
		// As a scroll view's (newScroll): UIKit would add the safe area a field reaches into, such as the status bar's, as empty room above or below its text, and scroll offsets count from there.
		tv.Send(sel("setContentInsetAdjustmentBehavior:"), 2) // never
		tv.Send(sel("textContainer")).Send(sel("setLineFragmentPadding:"), 0.0)
		tv.Send(selSetDeleg, v.native)
		if d := textDropDelegate(); d != 0 && objc.Send[bool](tv, sel("respondsToSelector:"), sel("setTextDropDelegate:")) {
			tv.Send(sel("setTextDropDelegate:"), d)
		}
		label := objc.ID(apple.Class("UILabel")).Send(selNew)
		label.Send(sel("setNumberOfLines:"), 0)
		label.Send(sel("setLineBreakMode:"), nsLineBreakByTruncatingTail)
		label.Send(selSetHidden, true)
		// The placeholder is exposed on the text view itself (editorAccess), so its drawn label is not a separate VoiceOver stop.
		label.Send(selSetIsAccessibilityElement, false)
		label.Send(selSetAccessibilityElementsHidden, true)
		in.field, in.label = tv, label
	} else {
		f := objc.ID(classField).Send(selNew)
		f.Send(selSetDeleg, v.native)
		if d := textDropDelegate(); d != 0 && objc.Send[bool](f, sel("respondsToSelector:"), sel("setTextDropDelegate:")) {
			f.Send(sel("setTextDropDelegate:"), d)
		}
		const editingChanged = 1 << 17
		f.Send(sel("addTarget:action:forControlEvents:"), v.native, selChanged, uint(editingChanged))
		in.field = f
	}
	in.multiline = multiline
	// Place the editor (and placeholder behind it) underneath any overlay children such as a Scrollbar host.
	v.children().Send(sel("insertSubview:atIndex:"), in.field, 0)
	in.field.Send(selRelease)
	if in.label != 0 {
		v.children().Send(sel("insertSubview:atIndex:"), in.label, 0)
		in.label.Send(selRelease)
	}
	views[in.field] = v
	if v.surface != nil {
		v.surface.directTree(v.native)
	}
	if in.bar != 0 {
		in.field.Send(sel("setInputAccessoryView:"), in.bar)
	}
	if text != "" {
		in.replaceText(text)
	}
}

func (in *input) text() string { return apple.GoString(in.field.Send(selText)) }

// hasMarkedText reports whether UIKit's UITextInput currently has a non-nil markedTextRange (active IME composition).
func (in *input) hasMarkedText() bool {
	return in != nil && in.field != 0 && in.field.Send(sel("markedTextRange")) != 0
}

// hasKeyAncestor reports whether a live mounted view around v hears keys (View.OnKeyDown or OnKeyUp).
func (v *view) hasKeyAncestor() bool {
	if v == nil || v.surface == nil {
		return false
	}
	return iosAncestorHearsKeys(v, nil, func(cur *view) (*view, driver.EventMask, bool) {
		p := cur.up
		if p == nil {
			return nil, 0, false
		}
		alive := int(p.id) < len(v.surface.views) && v.surface.views[p.id] == p
		return p, p.events, alive
	})
}

// markedText is what an input method composes in the editor, if it does.
func (in *input) markedText() (string, bool) {
	marked, _, ok := in.markedState()
	return marked, ok
}

// markedState returns what an input method composes in the editor, its
// selection relative to the marked range in UTF-16 units (if available), and
// whether a composition is active.
func (in *input) markedState() (string, *driver.TextRange, bool) {
	f := in.field
	r := f.Send(sel("markedTextRange"))
	if r == 0 {
		return "", nil, false
	}
	t := apple.GoString(f.Send(sel("textInRange:"), r))
	if t == "" {
		return "", nil, false
	}
	var selRange *driver.TextRange
	if sr := f.Send(sel("selectedTextRange")); sr != 0 {
		mStart := r.Send(sel("start"))
		n := driver.UTF16Len(t)
		start := min(max(objc.Send[int](f, sel("offsetFromPosition:toPosition:"), mStart, sr.Send(sel("start"))), 0), n)
		end := min(max(objc.Send[int](f, sel("offsetFromPosition:toPosition:"), mStart, sr.Send(sel("end"))), start), n)
		tr := driver.TextRange{Start: start, End: end}
		selRange = &tr
	}
	return t, selRange, true
}

// selection is the editor's selection in UTF-16 units.
func (in *input) selection() (driver.TextRange, bool) {
	f := in.field
	r := f.Send(sel("selectedTextRange"))
	if r == 0 {
		return driver.TextRange{}, false
	}
	begin := f.Send(sel("beginningOfDocument"))
	offset := func(p objc.ID) int {
		return max(objc.Send[int](f, sel("offsetFromPosition:toPosition:"), begin, p), 0)
	}
	return driver.TextRange{Start: offset(r.Send(sel("start"))), End: offset(r.Send(sel("end")))}, true
}

// selectRange selects r, clamped to the text.
func (in *input) selectRange(r driver.TextRange) {
	f := in.field
	begin := f.Send(sel("beginningOfDocument"))
	n := objc.Send[int](f, sel("offsetFromPosition:toPosition:"), begin, f.Send(sel("endOfDocument")))
	start := min(max(r.Start, 0), n)
	end := min(max(r.End, start), n)
	from := f.Send(sel("positionFromPosition:offset:"), begin, start)
	to := f.Send(sel("positionFromPosition:offset:"), begin, end)
	if from == 0 || to == 0 {
		return
	}
	f.Send(sel("setSelectedTextRange:"), f.Send(sel("textRangeFromPosition:toPosition:"), from, to))
}

// replaceText sets the text without reporting it, keeping the caret where driver.CaretAfter puts it. A focused editor replaces only what changed, through UITextInput, and tells the keyboard (programmatic).
func (in *input) replaceText(text string) {
	if !in.focused {
		in.applyText(text)
		return
	}
	if in.notifying > 0 {
		in.replaceLater(text)
		return
	}
	count := in.fs.Count
	in.programmatic(true, func() {
		if in.fs.Count != count || in.fs.Composing() || in.fs.Known() != text {
			return
		}
		in.applyText(text)
	})
}

// applyText updates the editor's text and caret with applying held only across
// NSGo's own mutation, never across inputDelegate will/did notifications.
func (in *input) applyText(text string) {
	current := in.text()
	if current == text {
		return
	}
	caret, ok := in.selection()
	in.applying = true
	if in.focused {
		if !in.replaceRange(current, text) {
			in.field.Send(selSetText, apple.NSString(text))
		}
		if ok {
			at := driver.CaretAfter(current, caret.End, text)
			in.selectRange(driver.TextRange{Start: at, End: at})
		}
	} else {
		in.field.Send(selSetText, apple.NSString(text))
	}
	in.styleLines()
	in.applying = false
	in.updatePlaceholder()
}

func uiTextAlignment(a driver.TextAlign, rtl bool) int {
	switch a {
	case driver.TextAlignCenter:
		return uiAlignCenter
	case driver.TextAlignEnd:
		if rtl {
			return uiAlignLeft
		}
		return uiAlignRight
	default:
		if rtl {
			return uiAlignRight
		}
		return uiAlignLeft
	}
}

// styleLines styles a text view's lines after its text is replaced.
func (in *input) styleLines() {
	if !in.multiline {
		return
	}
	c := &in.fs.Config
	font := apple.Font(c.Style.Font)
	defer apple.Release(font)
	styleLines(in.field, objc.ID(font), uiColor(c.Style.Color), c.Style.LineHeight, uiTextAlignment(c.Style.Align, c.Style.RTL), c.Style.Font.Language, c.Style.LetterSpacing, c.Style.RTL)
}

// replaceRange replaces the part of current that differs from text, as the keyboard's own edits do, reporting whether the editor took it.
func (in *input) replaceRange(current, text string) bool {
	start, end, insert := field.Replaced(current, text)
	f := in.field
	begin := f.Send(sel("beginningOfDocument"))
	from := f.Send(sel("positionFromPosition:offset:"), begin, start)
	to := f.Send(sel("positionFromPosition:offset:"), begin, end)
	if from == 0 || to == 0 {
		return false
	}
	r := f.Send(sel("textRangeFromPosition:toPosition:"), from, to)
	if r == 0 {
		return false
	}
	f.Send(sel("replaceRange:withText:"), r, apple.NSString(insert))
	return in.text() == text
}

// programmatic makes change, NSGo's change to a focused editor's text (when text) and selection, between the input delegate's will and did calls, as UITextInput asks of changes from outside the text input system, so the keyboard rereads the text around the caret and drops what it offered for the old text. A keyboard that counts the characters of the word it is completing may still delete that many on its next key: on an iPhone, Qwen's English mode turned "@re" accepted as "README.md" into "README.c" with a following "c", as it does after a tap that moves the caret in Apple's own text fields, and only hiding and showing the keyboard resets it.
func (in *input) programmatic(text bool, change func()) {
	in.notifying++
	defer func() { in.notifying-- }()
	d := in.field.Send(sel("inputDelegate"))
	if d != 0 {
		if text {
			d.Send(sel("textWillChange:"), in.field)
		}
		d.Send(sel("selectionWillChange:"), in.field)
	}
	change()
	if d != 0 {
		d.Send(sel("selectionDidChange:"), in.field)
		if text {
			d.Send(sel("textDidChange:"), in.field)
		}
	}
}

func (in *input) updatePlaceholder() {
	if in.label != 0 {
		in.label.Send(selSetHidden, in.fs.Config.Placeholder == "" || in.text() != "")
	}
}

// changed reports the user's edit, a composition starting or changing
// before the text holding it and one ending after the text it committed.
func (in *input) changed() {
	if in == nil {
		return
	}
	in.updatePlaceholder()
	if in.applying {
		return
	}
	marked, selRange, composing := in.markedState()
	if composing {
		in.compose(true, marked, selRange)
	}
	in.fs.Edited(in.text())
	if !composing {
		in.compose(false, "", nil)
	}
	in.selectionMoved()
}

func (in *input) compose(composing bool, marked string, selRange *driver.TextRange) {
	cancelled := in.fs.Known() != in.text()
	if value, apply := in.fs.Compose(composing, marked, selRange, nil, in.text()); apply && cancelled {
		in.replaceLater(value)
	} else if apply {
		in.replaceText(value)
	}
	if !composing {
		in.selectLater()
	}
}

// selectLater selects what the app set during a composition once UIKit is done with the edit that ended it, which leaves its own caret.
func (in *input) selectLater() {
	if !in.fs.HoldsSelection() {
		return
	}
	apple.OnMain(func() {
		if v := views[in.field]; v != nil && v.input == in {
			in.selectHeld()
		}
	})
}

// selectHeld selects what the app set during a composition, if it has ended.
func (in *input) selectHeld() {
	if r, ok := in.fs.TakeSelection(); ok {
		in.setSelection(r)
	}
}

// replaceLater puts the app's text in the field once UIKit is done with the edit that cancelled a composition: it goes on to change the text by the ranges it had before. An edit or a value that comes first wins.
func (in *input) replaceLater(text string) {
	count := in.fs.Count
	apple.OnMain(func() {
		if v := views[in.field]; v == nil || v.input != in || in.fs.Composing() || in.fs.Count != count || in.fs.Known() != text {
			return
		}
		in.replaceText(text)
	})
}

// selectionMoved reports the user's selection, and a composition the
// input method ended by unmarking, which leaves the text as it was.
func (in *input) selectionMoved() {
	if in == nil || in.applying || !in.focused {
		return
	}
	// UIKit moves the caret of an edit (textFieldDidChangeSelection:, textViewDidChangeSelection:) before it reports the edit's text (EditingChanged, textViewDidChange:). Reported in that order, the selection would be in text the engine does not know yet, and an editor that maps it onto its document, as the rich editor's sink does, would place it in the wrong text. The edit goes first: changed reports the selection after it.
	if in.text() != in.fs.Known() {
		return
	}
	marked, selRange, composing := in.markedState()
	in.compose(composing, marked, selRange)
	if r, ok := in.selection(); ok && in.fs.Events.Has(driver.EventSelectionChange) {
		in.fs.Selected(r)
	}
	in.caretMoved()
}

func (in *input) focusChanged(focused bool) {
	if in == nil || in.focused == focused {
		return
	}
	in.focused = focused
	v := views[in.field]
	if focused {
		v.surface.nativeFocusCame(v)
		v.dispatch(driver.EventFocus)
		in.selectionMoved()
		v.surface.keepFocusedClear()
	} else {
		in.closeEditMenu()
		in.undoReplacement()
		in.compose(false, "", nil)
		v.dispatch(driver.EventBlur)
	}
	v.surface.refreshKeyCommands()
}

// takeSoftwareReturn offers one complete software-keyboard action to the surface's current keymap, without changing input modality or starting a hardware repeat timer. Native editing and composition keep their keys.
func (in *input) takeSoftwareReturn() bool {
	if in.hardwareReturn || in.applying || in.clipping || in.lineBreak {
		return false
	}
	v := views[in.field]
	if v == nil || v.surface.engine == nil {
		return false
	}
	id, ok := v.surface.keyMatcher.Match([]string{"enter"}, driver.KeyUseText, false, time.Now())
	if ok && id != 0 {
		v.surface.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: id})
	}
	return ok
}

// returnPressed is Return in a single line (UITextFieldDelegate's action) and in a read-only text view, which breaks no line. A Return that commits marked text belongs to the input method, before shortcuts too.
func (in *input) returnPressed() {
	if _, composing := in.markedText(); composing {
		return
	}
	in.undoReplacement()
	if in.takeSoftwareReturn() {
		return
	}
	if _, blur := in.fs.Return(in.text(), false); blur {
		in.field.Send(selResign)
	}
}

// readonlyReturn answers a hardware Return in a read-only text view, which UIKit gives no delegate call as it edits nothing, after the keymap: it submits as an editable one does, and Shift or Option with it, which would break a line, does nothing. It reports whether the key is taken; a text field's Return reaches returnPressed.
func (in *input) readonlyReturn(presses objc.ID) bool {
	if in == nil || !in.multiline || !in.hardwareReturn || !in.fs.Config.Readonly || in.fs.Config.Disabled {
		return false
	}
	taken := false
	apple.ForEach(presses, func(p objc.ID) {
		key := p.Send(sel("key"))
		if key == 0 || taken || pressesKey(key) != "enter" {
			return
		}
		mods := apple.Modifiers(objc.Send[uint](key, sel("modifierFlags")))
		if mods.Control || mods.Platform {
			return
		}
		taken = true
		if !mods.Shift && !mods.Alt {
			in.returnPressed()
		}
	})
	return taken
}

// shouldChange answers whether the editor may replace r with repl: Return in a text view does what SubmitBehavior says, and an insertion is cut to maxLength, the cut edit made here, as is one after a text replacement that NoAutoCorrect undoes.
func (in *input) shouldChange(r apple.NSRange, repl string) bool {
	if in.applying || in.clipping {
		return true
	}
	if in.fs.Config.Readonly {
		if in.multiline && repl == "\n" && !in.lineBreak {
			in.returnPressed()
		}
		return false
	}
	held := in.replacement
	undone := held.endsAt(int(r.Location), int(r.Length), repl) && in.undoReplacement()
	if undone {
		r.Location = uint(held.start + driver.UTF16Len(held.was))
	}
	in.replacement = textReplacement{}
	if in.multiline && repl == "\n" && !in.lineBreak {
		if _, composing := in.markedText(); !composing {
			if in.takeSoftwareReturn() {
				return false
			}
			insert, blur := in.fs.Return(in.text(), false)
			if !insert {
				if blur {
					in.field.Send(selResign)
				}
				return false
			}
		}
	}
	kept, ok, whole := in.fs.Insert(in.text(), int(r.Length), repl)
	in.holdReplacement(r, kept)
	if whole && !undone {
		return true
	}
	if ok && kept != "" {
		in.edit(r, kept)
	}
	return false
}

// edit replaces r with text as an edit of the user's.
func (in *input) edit(r apple.NSRange, text string) {
	f := in.field
	begin := f.Send(sel("beginningOfDocument"))
	from := f.Send(sel("positionFromPosition:offset:"), begin, int(r.Location))
	to := f.Send(sel("positionFromPosition:offset:"), begin, int(r.Location+r.Length))
	if from == 0 || to == 0 {
		return
	}
	in.clipping = true
	f.Send(sel("replaceRange:withText:"), f.Send(sel("textRangeFromPosition:toPosition:"), from, to), apple.NSString(text))
	in.clipping = false
	in.changed()
}

// holdReplacement remembers that the keyboard puts repl in place of r, the word before the caret, in a field with NoAutoCorrect. iOS makes the text replacements of the user's settings whatever the autocorrection, and the trait that turns them off is private. It makes one and enters the key that ended the word in the same turn of the main thread, which tells it from a keyboard that composes by replacing letters, as the Vietnamese one does, and from dictation.
func (in *input) holdReplacement(r apple.NSRange, repl string) {
	if !in.fs.Config.NoAutoCorrect || r.Length == 0 || repl == "" {
		return
	}
	if _, composing := in.markedText(); composing {
		return
	}
	end := int(r.Location + r.Length)
	if s, ok := in.selection(); !ok || s != (driver.TextRange{Start: end, End: end}) {
		return
	}
	held := textReplacement{start: int(r.Location), was: textAt(in.text(), int(r.Location), int(r.Length)), now: repl}
	in.replacement = held
	apple.OnMain(func() {
		if in.replacement == held {
			in.replacement = textReplacement{}
		}
	})
}

// undoReplacement puts back the word of a text replacement the keyboard has just made, if its text is still there.
func (in *input) undoReplacement() bool {
	held := in.replacement
	n := driver.UTF16Len(held.now)
	if held.was == "" || textAt(in.text(), held.start, n) != held.now {
		return false
	}
	in.edit(apple.NSRange{Location: uint(held.start), Length: uint(n)}, held.was)
	return true
}

func inputShouldChange(self objc.ID, _ objc.SEL, _ objc.ID, r apple.NSRange, repl objc.ID) bool {
	in := inputAt(self)
	return in == nil || in.shouldChange(r, apple.GoString(repl))
}

// value is ItemInputValue.
func (in *input) value(text string, count uint32) {
	applyIOSInputValue(
		&in.fs,
		in.focused,
		text,
		count,
		in.text,
		func(change func()) { in.programmatic(true, change) },
		in.applyText,
	)
}

// selectItem is ItemSelection.
func (in *input) selectItem(r driver.TextRange, count uint32) {
	applyIOSInputSelection(
		&in.fs,
		in.focused,
		r,
		count,
		func(change func()) { in.programmatic(false, change) },
		in.applySelection,
	)
}

// setSelection selects r without reporting it, as selectHeld does once a composition ends.
func (in *input) setSelection(r driver.TextRange) {
	if !in.focused {
		in.applySelection(r)
		return
	}
	count := in.fs.Count
	in.programmatic(false, func() {
		if in.fs.Count != count || in.fs.Composing() {
			return
		}
		in.applySelection(r)
	})
}

func (in *input) applySelection(r driver.TextRange) {
	in.fs.SetSelection(r)
	in.applying = true
	in.selectRange(r)
	in.applying = false
}

// commitComposition is ItemCommitComposition, and what an insert does first: the marked text stays as text (UITextInput's unmarkText), which the engine already knows, and the composition's end applies a value the app set during it.
func (in *input) commitComposition() {
	if in == nil || in.field == 0 || in.field.Send(sel("markedTextRange")) == 0 {
		return
	}
	in.applying = true
	in.field.Send(sel("unmarkText"))
	in.applying = false
	in.updatePlaceholder()
	in.fs.Edited(in.text())
	in.compose(false, "", nil)
	in.selectHeld()
}

// insertText is ItemInsertText: replaces the current selection (or inserts at
// a collapsed caret) with text as a single native UITextInput edit obeying
// single-line, MaxLength, Readonly and Disabled rules.
func (in *input) insertText(text string) {
	if in == nil || in.field == 0 || in.fs.Config.Readonly || in.fs.Config.Disabled {
		return
	}
	f := in.field
	in.commitComposition()
	current := in.text()
	selRange, ok := in.selection()
	if !ok {
		selRange = in.fs.Selection()
	}
	edit, ok := driver.ApplyInsert(current, selRange, text, in.fs.Config)
	if !ok {
		return
	}
	begin := f.Send(sel("beginningOfDocument"))
	var r objc.ID
	if begin != 0 {
		from := f.Send(sel("positionFromPosition:offset:"), begin, edit.Start)
		to := f.Send(sel("positionFromPosition:offset:"), begin, edit.End)
		if from != 0 && to != 0 {
			r = f.Send(sel("textRangeFromPosition:toPosition:"), from, to)
		}
	}
	caret := driver.TextRange{Start: edit.Caret, End: edit.Caret}
	if r != 0 {
		in.applying = true
		f.Send(sel("replaceRange:withText:"), r, apple.NSString(edit.Text))
		if curSel, ok := in.selection(); !ok || curSel != caret {
			in.selectRange(caret)
		}
		in.applying = false
		in.changed()
		if !in.focused {
			in.fs.SetSelection(caret)
		}
		return
	}
	// Unfocused UITextField without a text range yet: update text and tracked selection directly.
	in.applying = true
	f.Send(selSetText, apple.NSString(edit.Value))
	in.styleLines()
	in.selectRange(caret)
	in.applying = false
	in.updatePlaceholder()
	in.fs.SetSelection(caret)
	in.fs.Edited(edit.Value)
}

// setBar makes bar the view above the editor's keyboard.
func (in *input) setBar(bar objc.ID) {
	in.bar = bar
	in.field.Send(sel("setInputAccessoryView:"), bar)
	if objc.Send[bool](in.field, sel("isFirstResponder")) {
		in.field.Send(sel("reloadInputViews"))
	}
}

// UIKit's text alignments.
const uiAlignLeft, uiAlignCenter, uiAlignRight = 0, 1, 2

// UIKeyboardType of each core keyboard type.
var keyboards = map[driver.KeyboardType]int{
	driver.KeyboardDefault: 0, driver.KeyboardURL: 3, driver.KeyboardNumber: 4,
	driver.KeyboardPhone: 5, driver.KeyboardEmail: 7, driver.KeyboardDecimal: 8,
}

// UIReturnKeyType of each return key.
var returnKeys = map[driver.ReturnKeyType]int{
	driver.ReturnKeyDefault: 0, driver.ReturnKeyGo: 1, driver.ReturnKeySearch: 6, driver.ReturnKeySend: 7,
	driver.ReturnKeyDone: 9, driver.ReturnKeyNext: 4,
}

// UITextAutocapitalizationType of each capitalization.
var capitalizations = map[driver.AutoCapitalize]int{
	driver.AutoCapitalizeNone: 0, driver.AutoCapitalizeWords: 1, driver.AutoCapitalizeSentences: 2,
	driver.AutoCapitalizeCharacters: 3,
}

// contentTypes are UIKit's UITextContentType constants.
var contentTypes = map[driver.AutoComplete]string{
	driver.AutoCompleteUsername: "UITextContentTypeUsername", driver.AutoCompletePassword: "UITextContentTypePassword",
	driver.AutoCompleteNewPassword: "UITextContentTypeNewPassword", driver.AutoCompleteOneTimeCode: "UITextContentTypeOneTimeCode",
	driver.AutoCompleteEmail: "UITextContentTypeEmailAddress", driver.AutoCompleteTel: "UITextContentTypeTelephoneNumber",
	driver.AutoCompleteName: "UITextContentTypeName", driver.AutoCompleteGivenName: "UITextContentTypeGivenName",
	driver.AutoCompleteFamilyName: "UITextContentTypeFamilyName", driver.AutoCompleteMiddleName: "UITextContentTypeMiddleName",
	driver.AutoCompleteNickname: "UITextContentTypeNickname", driver.AutoCompleteOrganization: "UITextContentTypeOrganizationName",
	driver.AutoCompleteStreetAddress: "UITextContentTypeFullStreetAddress", driver.AutoCompleteAddressLine1: "UITextContentTypeStreetAddressLine1",
	driver.AutoCompleteAddressLine2: "UITextContentTypeStreetAddressLine2", driver.AutoCompleteCity: "UITextContentTypeAddressCity",
	driver.AutoCompleteRegion: "UITextContentTypeAddressState", driver.AutoCompletePostalCode: "UITextContentTypePostalCode",
	driver.AutoCompleteCountry: "UITextContentTypeCountryName", driver.AutoCompleteCreditCardNumber: "UITextContentTypeCreditCardNumber",
	driver.AutoCompleteCreditCardExpiration:   "UITextContentTypeCreditCardExpiration",
	driver.AutoCompleteCreditCardSecurityCode: "UITextContentTypeCreditCardSecurityCode",
	driver.AutoCompleteCreditCardName:         "UITextContentTypeCreditCardName", driver.AutoCompleteURL: "UITextContentTypeURL",
	driver.AutoCompleteBirthdate: "UITextContentTypeBirthdate",
}

func uiColor(c driver.Color) objc.ID {
	r, g, b, a := c.Components()
	return objc.ID(apple.Class("UIColor")).Send(sel("colorWithRed:green:blue:alpha:"), r, g, b, a)
}

// nsLineBreakStrategyHangulWordPriority is NSLineBreakStrategyHangulWordPriority (iOS 14+).
const nsLineBreakStrategyHangulWordPriority uint = 1 << 1

// textAttrs are UIKit's attributed-string keys, read once because the
// constants are process-wide. UIKit exports these Foundation constants from
// its umbrella framework on iOS.
var (
	textAttrsOnce sync.Once
	textAttrsVal  struct{ font, color, paragraph, language objc.ID }
)

func textAttrs() struct{ font, color, paragraph, language objc.ID } {
	textAttrsOnce.Do(func() {
		textAttrsVal = func() (a struct{ font, color, paragraph, language objc.ID }) {
			a.font = apple.Global(uikitPath, "NSFontAttributeName")
			a.color = apple.Global(uikitPath, "NSForegroundColorAttributeName")
			a.paragraph = apple.Global(uikitPath, "NSParagraphStyleAttributeName")
			a.language = apple.LanguageAttr()
			return a
		}()
	})
	return textAttrsVal
}

// newParagraph returns a paragraph style aligned as align whose lines are lineHeight tall when that is set, as a core.Text's are (apple/text.go). Korean paragraphs break lines between words as CSS's word-break: keep-all does. The caller releases it.
func newParagraph(lineHeight driver.Points, align int, language string, rtl bool) objc.ID {
	para := objc.ID(apple.Class("NSMutableParagraphStyle")).Send(selAlloc).Send(sel("init"))
	para.Send(sel("setAlignment:"), align)
	para.Send(sel("setBaseWritingDirection:"), uiWritingDirection(rtl))
	if lineHeight > 0 {
		para.Send(sel("setMinimumLineHeight:"), float64(lineHeight))
		para.Send(sel("setMaximumLineHeight:"), float64(lineHeight))
	}
	if driver.KeepAllWords(language) {
		para.Send(sel("setLineBreakStrategy:"), nsLineBreakStrategyHangulWordPriority)
	}
	return para
}

func setLanguageAttr(attrs objc.ID, language string) {
	if a := textAttrs(); language != "" && a.language != 0 {
		attrs.Send(sel("setObject:forKey:"), apple.NSString(driver.KeepAllLanguage(language)), a.language)
	}
}

// styleLines gives a text view's text, and what is typed or pasted into it later, the input's alignment, line height, language and letter spacing. UIKit lays a text view's lines at its font's own height otherwise, and a new text drops the paragraph style the old one had, so this goes over the whole text each time.
func styleLines(tv, font, color objc.ID, lineHeight driver.Points, align int, language string, kern driver.Points, rtl bool) {
	a := textAttrs()
	if tv == 0 || font == 0 || color == 0 || a.font == 0 || a.color == 0 || a.paragraph == 0 {
		return
	}
	para := newParagraph(lineHeight, align, language, rtl)
	attrs := objc.ID(apple.Class("NSMutableDictionary")).Send(sel("dictionary"))
	attrs.Send(sel("setObject:forKey:"), font, a.font)
	attrs.Send(sel("setObject:forKey:"), color, a.color)
	attrs.Send(sel("setObject:forKey:"), para, a.paragraph)
	setLanguageAttr(attrs, language)
	apple.SetKern(attrs, kern)
	tv.Send(sel("setTypingAttributes:"), attrs)
	if n := objc.Send[uint](tv.Send(selText), sel("length")); n > 0 {
		storage := tv.Send(sel("textStorage"))
		storage.Send(sel("addAttribute:value:range:"), a.paragraph, para, apple.NSRange{Length: n})
		apple.KernStorage(storage, n, kern)
		if a.language != 0 {
			if language != "" {
				storage.Send(sel("addAttribute:value:range:"), a.language, apple.NSString(driver.KeepAllLanguage(language)), apple.NSRange{Length: n})
			} else {
				storage.Send(sel("removeAttribute:range:"), a.language, apple.NSRange{Length: n})
			}
		}
	}
	para.Send(selRelease)
}

// setFieldAttributes sets a UITextField's defaultTextAttributes so both existing and typed text carry the field's font, color, language and letter spacing. Its paragraph clips the line as macOS's field cell does (macos/input.go): a paragraph style breaks by word by default, and a UITextField draws a value too long for it on as many lines as that makes while it is not being edited, cut off by its height.
func setFieldAttributes(f, font, color objc.ID, align int, language string, kern driver.Points, rtl bool) {
	a := textAttrs()
	if f == 0 || font == 0 || color == 0 || a.font == 0 || a.color == 0 {
		return
	}
	attrs := objc.ID(apple.Class("NSMutableDictionary")).Send(sel("dictionary"))
	attrs.Send(sel("setObject:forKey:"), font, a.font)
	attrs.Send(sel("setObject:forKey:"), color, a.color)
	if a.paragraph != 0 {
		para := newParagraph(0, align, language, rtl)
		// The value ends in an ellipsis at the field's edge while it is not being edited, as UITextField's own does: clipping only keeps it on one line, and UIKit draws a clipped line on past the field's text rect, under its padding and beyond its edge.
		para.Send(sel("setLineBreakMode:"), nsLineBreakByTruncatingTail)
		attrs.Send(sel("setObject:forKey:"), para, a.paragraph)
		para.Send(selRelease)
	}
	setLanguageAttr(attrs, language)
	apple.SetKern(attrs, kern)
	f.Send(sel("setDefaultTextAttributes:"), attrs)
}

// setPlaceholderLabel sets a text view's placeholder label, its lines as tall as the text view's, in its language and letter spacing.
func setPlaceholderLabel(label objc.ID, text string, font objc.ID, color driver.Color, lineHeight driver.Points, align int, language string, kern driver.Points, rtl bool) {
	a := textAttrs()
	if (lineHeight <= 0 && language == "" && kern == 0) || a.font == 0 || a.color == 0 || a.paragraph == 0 {
		label.Send(selSetText, apple.NSString(text))
		return
	}
	para := newParagraph(lineHeight, align, language, rtl)
	attrs := objc.ID(apple.Class("NSMutableDictionary")).Send(sel("dictionary"))
	attrs.Send(sel("setObject:forKey:"), font, a.font)
	attrs.Send(sel("setObject:forKey:"), uiColor(color), a.color)
	attrs.Send(sel("setObject:forKey:"), para, a.paragraph)
	setLanguageAttr(attrs, language)
	apple.SetKern(attrs, kern)
	str := objc.ID(apple.Class("NSAttributedString")).Send(selAlloc).Send(
		sel("initWithString:attributes:"), apple.NSString(text), attrs)
	label.Send(sel("setAttributedText:"), str)
	str.Send(selRelease)
	para.Send(selRelease)
}

// setPlaceholder gives a field its placeholder in its font, color, language, letter spacing, alignment and direction.
func setPlaceholder(f objc.ID, text string, font objc.ID, color driver.Color, language string, kern driver.Points, align int, rtl bool) {
	a := textAttrs()
	if a.font == 0 || a.color == 0 {
		f.Send(sel("setPlaceholder:"), apple.NSString(text))
		return
	}
	attrs := objc.ID(apple.Class("NSMutableDictionary")).Send(sel("dictionary"))
	attrs.Send(sel("setObject:forKey:"), uiColor(color), a.color)
	attrs.Send(sel("setObject:forKey:"), font, a.font)
	if a.paragraph != 0 {
		para := newParagraph(0, align, language, rtl)
		attrs.Send(sel("setObject:forKey:"), para, a.paragraph)
		para.Send(selRelease)
	}
	setLanguageAttr(attrs, language)
	apple.SetKern(attrs, kern)
	str := objc.ID(apple.Class("NSAttributedString")).Send(selAlloc).Send(
		sel("initWithString:attributes:"), apple.NSString(text), attrs)
	f.Send(sel("setAttributedPlaceholder:"), str)
	str.Send(selRelease)
}

// configure is ItemInput.
func (v *view) configure(c *driver.InputConfig) {
	in := v.input
	if inputConfigContentOnly(in.configured, in.fs.Config, *c) {
		in.fs.Config = *c
		if in.multiline {
			fontLineHeight := objc.Send[float64](in.label.Send(sel("font")), sel("lineHeight"))
			in.label.Send(sel("setNumberOfLines:"), placeholderLineLimit(c, fontLineHeight))
		}
		v.inset = c.Content
		v.native.Send(selSetNeedsLayout)
		return
	}
	if c.Multiline != in.multiline {
		focused := in.focused
		if focused {
			in.field.Send(selResign)
		}
		v.setEditor(c.Multiline)
		if focused {
			in.field.Send(selBecomeFirst)
		}
	}
	in.fs.Config = *c
	if !c.ReportHistory {
		in.dropUndo()
	}
	in.configured = true
	f := in.field
	font := apple.Font(c.Style.Font)
	f.Send(selSetFont, objc.ID(font))
	f.Send(selSetTextColor, uiColor(c.Style.Color))
	align := uiTextAlignment(c.Style.Align, c.Style.RTL)
	lang := c.Style.Font.Language
	f.Send(selSetTextAlignment, align)
	placeholder := c.Style.Color.Faded(0.5)
	if c.PlaceholderColor != 0 {
		placeholder = c.PlaceholderColor
	}
	if in.multiline {
		f.Send(sel("setShowsVerticalScrollIndicator:"), !c.HideIndicator)
		f.Send(sel("setShowsHorizontalScrollIndicator:"), false)
		in.label.Send(selSetFont, objc.ID(font))
		in.label.Send(selSetTextColor, uiColor(placeholder))
		in.label.Send(selSetTextAlignment, align)
		// The placeholder wraps over the lines the box shows and ends the last in an ellipsis, rather than showing the top of a line cut by the box.
		in.label.Send(sel("setNumberOfLines:"), placeholderLineLimit(c, objc.Send[float64](objc.ID(font), sel("lineHeight"))))
		setPlaceholderLabel(in.label, c.Placeholder, objc.ID(font), placeholder, c.Style.LineHeight, align, lang, c.Style.LetterSpacing, c.Style.RTL)
		styleLines(f, objc.ID(font), uiColor(c.Style.Color), c.Style.LineHeight, align, lang, c.Style.LetterSpacing, c.Style.RTL)
		f.Send(sel("setEditable:"), !c.Readonly && !c.Disabled)
		f.Send(sel("setSelectable:"), !c.Disabled)
		in.lift = 0
		if lh := float64(c.Style.LineHeight); lh > 0 {
			// Match CoreText's half-leading baseline (apple/strut.go): TextKit
			// places a fixed-height line's baseline at lineHeight - |descender|,
			// whereas CoreText places it at round(ascent) + ceil((lh - h)/2 - 0.5).
			rawA := objc.Send[float64](objc.ID(font), sel("ascender"))
			rawD := -objc.Send[float64](objc.ID(font), sel("descender"))
			rA, rD := math.Round(rawA), math.Round(rawD)
			in.lift = (lh - rawD) - (rA + math.Ceil((lh-(rA+rD))/2-0.5))
		}
		// The lift comes off the top padding and goes below the text, so the text scrolls as far; UIKit takes no negative inset, so inputLayout raises the text view by what the top padding lacks.
		p := c.Padding
		f.Send(sel("setTextContainerInset:"), edgeInsets{Top: max(float64(p.Top)-in.lift, 0), Left: float64(p.Left),
			Bottom: max(float64(p.Bottom)+in.lift, 0), Right: float64(p.Right)})
	} else {
		setFieldAttributes(f, objc.ID(font), uiColor(c.Style.Color), align, lang, c.Style.LetterSpacing, c.Style.RTL)
		f.Send(selSetTextAlignment, align)
		setPlaceholder(f, c.Placeholder, objc.ID(font), placeholder, lang, c.Style.LetterSpacing, align, c.Style.RTL)
		f.Send(selSetEnabled, !c.Disabled)
		// A read-only field still takes the focus, so the user can select and copy its text, but with no keyboard: an empty view is its input view, and shouldChange refuses every edit.
		if c.Readonly != (f.Send(sel("inputView")) != 0) {
			var none objc.ID
			if c.Readonly {
				none = objc.ID(apple.Class("UIView")).Send(selNew)
			}
			f.Send(sel("setInputView:"), none)
			if none != 0 {
				none.Send(selRelease)
			}
			if objc.Send[bool](f, sel("isFirstResponder")) {
				f.Send(sel("reloadInputViews"))
			}
		}
	}
	apple.Release(font)
	f.Send(selSetSecure, c.Masked && !c.Multiline)
	f.Send(selSetKeyboardType, keyboards[c.KeyboardType])
	f.Send(sel("setReturnKeyType:"), returnKeys[c.ReturnKey])
	f.Send(sel("setAutocapitalizationType:"), capitalizations[c.AutoCapitalize])
	correction := 0 // default
	if c.NoAutoCorrect {
		correction = 1
	}
	f.Send(sel("setAutocorrectionType:"), correction)
	// Smart quotes and dashes, and the spaces around a word cut or pasted, change text whatever the autocorrection. Their types number default and no as its do.
	f.Send(sel("setSmartQuotesType:"), correction)
	f.Send(sel("setSmartDashesType:"), correction)
	f.Send(sel("setSmartInsertDeleteType:"), correction)
	f.Send(sel("setSpellCheckingType:"), inputSpellCheckingType(*c))
	f.Send(sel("setKeyboardAppearance:"), uiKeyboardAppearance(c.KeyboardAppearance))
	var contentType objc.ID
	if name := contentTypes[c.AutoComplete]; name != "" {
		contentType = apple.Global(uikitPath, name)
	} else if c.AutoComplete == driver.AutoCompleteOff {
		contentType = apple.NSString("")
	}
	f.Send(sel("setTextContentType:"), contentType)
	if tint := inputTintColor(*c); tint != 0 {
		f.Send(sel("setTintColor:"), uiColor(tint))
	} else {
		f.Send(sel("setTintColor:"), objc.ID(0))
	}
	in.updatePlaceholder()
	v.inset = c.Content
	v.native.Send(selSetNeedsLayout)
}

func inputLayout(self objc.ID, cmd objc.SEL) {
	apple.Super(self, cmd)
	v := views[self]
	// UIKit can lay out a view an outgoing transition still holds after the engine has unmounted it.
	if v == nil || v.input == nil {
		return
	}
	in, box := v.input, v.inset
	frame := apple.Rect(float64(box.Origin.X), float64(box.Origin.Y), float64(box.Size.Width), float64(box.Size.Height))
	if in.multiline {
		// The text view fills the padding box, its text inset by the
		// padding, so its indicator runs along the edges and the text
		// scrolls under the padding.
		p := in.fs.Config.Padding
		up := max(in.lift-float64(p.Top), 0)
		in.field.Send(selSetFrame, apple.Rect(float64(box.Origin.X-p.Left), float64(box.Origin.Y-p.Top)-up,
			float64(box.Size.Width+p.Left+p.Right), float64(box.Size.Height+p.Top+p.Bottom)+up))
	} else {
		in.field.Send(selSetFrame, frame)
	}
	if in.label != 0 {
		fit := objc.Send[apple.CGSize](in.label, sel("sizeThatFits:"), apple.CGSize{Width: frame.Size.Width, Height: 1e7})
		frame.Size.Height = min(fit.Height, frame.Size.Height+in.lift)
		frame.Origin.Y -= in.lift
		in.label.Send(selSetFrame, frame)
	}
}

func (in *input) scrollMetrics() (offset driver.Point, maxY driver.Points) {
	if !in.multiline || in.field == 0 {
		return driver.Point{}, 0
	}
	start, end := scrollLimits(in.field)
	off := objc.Send[apple.CGPoint](in.field, sel("contentOffset"))
	offset = driver.Point{
		X: driver.Points(off.X - start.X),
		Y: driver.Points(off.Y - start.Y),
	}
	if in.text() == "" {
		return offset, 0
	}
	maxY = driver.Points(max(end.Y-start.Y, 0))
	return offset, maxY
}

func (in *input) didScroll() {
	if in == nil || !in.multiline {
		return
	}
	in.reportScroll(false)
}

func (in *input) reportScroll(force bool) {
	if in == nil || !in.multiline || in.field == 0 {
		return
	}
	v := views[in.field]
	if v == nil || v.surface == nil {
		return
	}
	offset, maxY := in.scrollMetrics()
	if !force && in.scrollReported && offset == in.lastScroll && maxY == in.lastScrollMax && in.scrollApplied == in.lastScrollApplied {
		return
	}
	in.scrollReported = true
	in.lastScroll = offset
	in.lastScrollMax = maxY
	in.lastScrollApplied = in.scrollApplied
	frame := objc.Send[apple.CGRect](v.native, selBounds).Size
	v.report(driver.Event{
		Kind:  driver.EventScroll,
		Point: offset,
		Size:  driver.Size{Width: driver.Points(frame.Width), Height: driver.Points(frame.Height) + maxY},
		Count: in.scrollApplied,
	})
}

func (v *view) scrollInputTo(p driver.Point, animated bool) {
	in := v.input
	if in == nil || !in.multiline || in.field == 0 {
		return
	}
	in.scrollApplied++
	v.native.Send(sel("layoutIfNeeded"))
	in.field.Send(sel("layoutIfNeeded"))
	start, end := scrollLimits(in.field)
	cur := objc.Send[apple.CGPoint](in.field, sel("contentOffset"))
	to := apple.CGPoint{
		X: min(max(start.X+float64(p.X), start.X), end.X),
		Y: min(max(start.Y+float64(p.Y), start.Y), end.Y),
	}
	in.field.Send(sel("setContentOffset:animated:"), to, animated)
	if (!animated || cur == to) && in.lastScrollApplied != in.scrollApplied {
		in.reportScroll(true)
	}
}

// nsLineBreakByTruncatingTail is NSLineBreakByTruncatingTail.
const nsLineBreakByTruncatingTail = 4
