//go:build linux && !android

package linux

import (
	"cmp"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// alertField is the text field of the alert showing: a GtkEntry in the window GtkAlertDialog makes, a GtkMessageDialog, under its message. GtkAlertDialog itself has no room for one.
type alertField struct {
	entry, dialog uintptr
	// text is the entry's as it last changed: GTK reports an alert closed by Escape once the entry is gone.
	text string
}

var (
	gtkMessageDialogGetType        func() uintptr
	gtkMessageDialogGetMessageArea func(uintptr) uintptr
	gtkDialogSetResponseSensitive  func(dialog uintptr, response, sensitive int32)
	gtkEntrySetActivatesDefault    func(uintptr, int32)
	gTypeCheckInstanceIsA          func(instance, gtype uintptr) int32

	loadAlertFields = sync.OnceFunc(func() {
		purego.RegisterLibFunc(&gtkMessageDialogGetType, gtkLib, "gtk_message_dialog_get_type")
		purego.RegisterLibFunc(&gtkMessageDialogGetMessageArea, gtkLib, "gtk_message_dialog_get_message_area")
		purego.RegisterLibFunc(&gtkDialogSetResponseSensitive, gtkLib, "gtk_dialog_set_response_sensitive")
		purego.RegisterLibFunc(&gtkEntrySetActivatesDefault, gtkLib, "gtk_entry_set_activates_default")
		purego.RegisterLibFunc(&gTypeCheckInstanceIsA, gobjectLib, "g_type_check_instance_is_a")
	})
)

// addAlertField puts the field of alert a in dialog, the window GTK shows it in, focused. A GTK whose alerts are another window shows none, which the answer says.
func (w *window) addAlertField(dialog uintptr, a *driver.AlertConfig) {
	loadAlertFields()
	if gTypeCheckInstanceIsA(dialog, gtkMessageDialogGetType()) == 0 {
		return
	}
	in := a.Input
	entry := gtkEntryNew()
	if in.Secure {
		// Before the text, which is never shown. GTK copies and cuts none of a hidden text.
		gtkEntrySetVisibility(entry, 0)
		purpose, hints := inputPurpose(&driver.InputConfig{Masked: true, NoAutoCorrect: true, AutoCapitalize: driver.AutoCapitalizeNone})
		gtkEntrySetInputPurpose(entry, purpose)
		gtkEntrySetInputHints(entry, hints)
	}
	gtkEditableSetText(entry, cstr(in.Value))
	if in.Placeholder != "" {
		gtkEntrySetPlaceholderText(entry, cstr(in.Placeholder))
	}
	initAccessEnums()
	setAccessiblePropString(entry, accEnums.propLabel, cmp.Or(in.Placeholder, a.Title))
	if driver.AlertReturn(a) >= 0 {
		// The default button, which is the action Return chooses.
		gtkEntrySetActivatesDefault(entry, 1)
	}
	gtkBoxAppend(gtkMessageDialogGetMessageArea(dialog), entry)
	w.alertField = &alertField{entry: entry, dialog: dialog, text: in.Value}
	w.enableAlertActions()
	gSignalConnect(entry, "changed", cbAlertFieldChanged, w.handle)
	gtkEntryGrabFocusWithoutSelecting(entry)
	if in.SelectAll {
		gtkEditableSelectRegion(entry, 0, -1)
	} else {
		gtkEditableSelectRegion(entry, -1, -1)
	}
}

func alertFieldChangedCallback(entry, data uintptr) {
	if w := windowOf(data); w != nil && w.alertField != nil && w.alertField.entry == entry {
		w.alertField.text = goString(gtkEditableGetText(entry))
		w.enableAlertActions()
	}
}

// enableAlertActions disables the actions that wait for a required field's text, whose responses are their indexes.
func (w *window) enableAlertActions() {
	a, f := &w.alertShown, w.alertField
	if !a.Input.Required {
		return
	}
	for i := range a.Actions {
		on := int32(1)
		if driver.AlertDisabled(a, i, f.text) {
			on = 0
		}
		gtkDialogSetResponseSensitive(f.dialog, int32(i), on)
	}
}
