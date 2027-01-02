package ios

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
)

// applyIOSInputValue applies an ItemInputValue to fs and the native editor.
//
// On a focused editor, programmatic brackets the change with UIKit's
// UITextInputDelegate textWillChange:/selectionWillChange: and
// selectionDidChange:/textDidChange: notifications. UIKit's keyboard input
// delegate can drain queued keyboard tasks (firing shouldChange and
// EditingChanged) re-entrantly inside those notifications, so programmatic runs
// with applying=false and fs.Value is evaluated inside change: any queued user
// edit runs against the prior fs.Known, reports OnKeyPress and OnChange
// normally, and advances fs.Count so a now-stale value is dropped instead of
// wiping the typed character (#7026, #6943).
func applyIOSInputValue(
	fs *field.State,
	focused bool,
	text string,
	count uint32,
	currentText func() string,
	programmatic func(change func()),
	applyText func(string),
) {
	if !focused || count < fs.Count || fs.Composing() || currentText() == text {
		if fs.Value(text, count) && currentText() != text {
			applyText(text)
		}
		return
	}
	programmatic(func() {
		if fs.Value(text, count) && currentText() != text {
			applyText(text)
		}
	})
}

// applyIOSInputSelection applies an ItemSelection to fs and the native editor,
// evaluating fs.Select inside programmatic so any user edit drained during
// selectionWillChange: renders the selection stale instead of being lost.
func applyIOSInputSelection(
	fs *field.State,
	focused bool,
	r driver.TextRange,
	count uint32,
	programmatic func(change func()),
	applySelection func(driver.TextRange),
) {
	effective := count
	if effective == 0 {
		effective = fs.Count + 1
	}
	if !focused || fs.Composing() || fs.HoldsSelection() || effective <= fs.Count {
		if fs.Select(r, count) {
			applySelection(r)
		}
		return
	}
	programmatic(func() {
		if fs.Select(r, effective) {
			applySelection(r)
		}
	})
}
