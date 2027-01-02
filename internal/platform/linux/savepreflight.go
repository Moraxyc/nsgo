//go:build linux && !android

package linux

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	gDgettext                      func(domain, message *byte) *byte
	gtkFileChooserDialogNew        func(title *byte, parent uintptr, action int32, firstButton *byte) uintptr
	gtkFileChooserSetCurrentFolder func(chooser, folder, err uintptr) int32
	gtkFileChooserSetCurrentName   func(chooser uintptr, name *byte)
	gtkFileChooserAddFilter        func(chooser, filter uintptr)
	gtkFileChooserSetFilter        func(chooser, filter uintptr)
	gtkFileChooserGetFile          func(chooser uintptr) uintptr
	gtkDialogAddButton             func(dialog uintptr, label *byte, response int32) uintptr
	gtkDialogGetContentArea        func(dialog uintptr) uintptr
	gtkWindowSetModal              func(window uintptr, modal int32)
	cbSaveDialogResponse           uintptr

	bindSavePreflight = sync.OnceFunc(func() {
		purego.RegisterLibFunc(&gDgettext, glibLib, "g_dgettext")
		purego.RegisterLibFunc(&gtkFileChooserDialogNew, gtkLib, "gtk_file_chooser_dialog_new")
		purego.RegisterLibFunc(&gtkFileChooserSetCurrentFolder, gtkLib, "gtk_file_chooser_set_current_folder")
		purego.RegisterLibFunc(&gtkFileChooserSetCurrentName, gtkLib, "gtk_file_chooser_set_current_name")
		purego.RegisterLibFunc(&gtkFileChooserAddFilter, gtkLib, "gtk_file_chooser_add_filter")
		purego.RegisterLibFunc(&gtkFileChooserSetFilter, gtkLib, "gtk_file_chooser_set_filter")
		purego.RegisterLibFunc(&gtkFileChooserGetFile, gtkLib, "gtk_file_chooser_get_file")
		purego.RegisterLibFunc(&gtkDialogAddButton, gtkLib, "gtk_dialog_add_button")
		purego.RegisterLibFunc(&gtkDialogGetContentArea, gtkLib, "gtk_dialog_get_content_area")
		purego.RegisterLibFunc(&gtkWindowSetModal, gtkLib, "gtk_window_set_modal")
		cbSaveDialogResponse = newCallback(saveDialogResponse)
	})
)

func (w *window) saveFile(r driver.SaveRequest, id uint32) {
	if t := w.opts.test; t != nil && t.options.AnswerSave(r, id, &w.saves, w.engine.Dispatch) {
		return
	}
	s := &oneShotSave{r: r, shown: r, id: id}
	// Without GTK's schema, showSaveFile asks the portal, a one-shot chooser.
	if !r.Preflight || !hasGSettingsSchema(gtkFileChooserSchema) {
		w.showSaveFile(s)
		return
	}
	bindSavePreflight()
	go func() {
		portal := fileChooserUsesPortal()
		w.post(func() {
			if !w.closing.Load() {
				if portal {
					w.showSaveFile(s)
				} else {
					w.showValidatingSaveFile(r, id)
				}
			}
		})
	}()
}

// oneShotSave is a save through a chooser that closes before it answers, as
// the portal's does: a refused destination opens another chooser.
type oneShotSave struct {
	r           driver.SaveRequest
	shown       driver.SaveRequest // r as the next chooser shows it
	id, attempt uint32
	refusal     driver.Event // the last refused destination, which cancelling then answers
}

// chosenSave writes s to path off the main thread once its preflight, if
// any, approves path, and asks again after a refusal.
func (w *window) chosenSave(s *oneShotSave, path string) {
	if !s.r.Preflight {
		go func() { w.engine.Dispatch(driver.SaveResult(s.r, s.id, path)) }()
		return
	}
	s.attempt++
	attempt := s.attempt
	go func() {
		approved, reason := w.saves.Check(s.id, attempt, path, w.engine.Dispatch)
		if approved {
			w.engine.Dispatch(driver.SaveResult(s.r, s.id, path))
			return
		}
		w.post(func() {
			if w.closing.Load() {
				return
			}
			s.refuse(path, reason, documentsMount())
			w.showSaveFile(s)
		})
	}()
}

// answerSave ends s with no destination: why is empty for a cancel. After a
// refusal it answers with that, as the in-process dialog does.
func (w *window) answerSave(s *oneShotSave, why string) {
	ev := s.refusal
	if ev.Data == nil {
		ev = driver.Event{Kind: driver.EventFiles, Count: s.id, Text: why}
	}
	w.engine.Dispatch(ev)
}

// refuse has the next chooser suggest the refused path and say reason in its
// title, the only text of the app's a portal shows. A path under documents,
// the document portal's mount, names no folder the user knows, so the chooser
// opens where the last one did.
func (s *oneShotSave) refuse(path, reason, documents string) {
	s.refusal = driver.Event{Kind: driver.EventFiles, Count: s.id, Data: path, Text: reason}
	if reason != "" {
		s.shown.Title = reason
	}
	s.shown.Name = filepath.Base(path)
	if documents == "" || !strings.HasPrefix(path, documents+"/") {
		s.shown.Start = filepath.Dir(path)
	}
}

// documentsMount is where the document portal shows a sandboxed app the files
// outside its sandbox, "" without a runtime directory.
func documentsMount() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "doc")
	}
	return ""
}

type saveDialogPreflight struct {
	r           driver.SaveRequest
	id, attempt uint32
	warning     uintptr
	pending     bool
	refusal     driver.Event
}

const (
	fileChooserSave = 1
	dialogAccept    = -3
	dialogCancel    = -6
)

// GtkFileDialog answers after it closes. When no portal is available,
// GTK's in-process chooser lets us keep the same dialog open on refusal.
func (w *window) showValidatingSaveFile(r driver.SaveRequest, id uint32) {
	if !hasGSettingsSchema(gtkFileChooserSchema) {
		w.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: id, Text: driver.NoFileChooser})
		return
	}
	domain := cstr("gtk40")
	title, button := gDgettext(domain, cstr("Save")), gDgettext(domain, cstr("_Save"))
	if r.Title != "" {
		title = cstr(r.Title)
	}
	if r.Button != "" {
		button = cstr(r.Button)
	}
	dialog := gtkFileChooserDialogNew(title, w.toplevel(), fileChooserSave, nil)
	gtkWindowSetModal(dialog, 1)
	gtkDialogAddButton(dialog, gDgettext(domain, cstr("_Cancel")), dialogCancel)
	gtkDialogAddButton(dialog, button, dialogAccept)
	if folder := dialogStartFolder(r.Start); folder != 0 {
		gtkFileChooserSetCurrentFolder(dialog, folder, 0)
		gObjectUnref(folder)
	}
	for i, f := range r.SaveFilters() {
		filter := gtkSaveFilter(f)
		gtkFileChooserAddFilter(dialog, filter)
		if i == 0 {
			gtkFileChooserSetFilter(dialog, filter)
		}
		gObjectUnref(filter)
	}
	gtkFileChooserSetCurrentName(dialog, cstr(r.Name))
	warning := gtkLabelNew(nil)
	gtkLabelSetXalign(warning, 0)
	gtkLabelSetWrap(warning, 1)
	gtkWidgetSetVisible(warning, 0)
	gtkBoxAppend(gtkDialogGetContentArea(dialog), warning)
	if w.saveDialogs == nil {
		w.saveDialogs = make(map[uintptr]*saveDialogPreflight)
	}
	w.saveDialogs[dialog] = &saveDialogPreflight{r: r, id: id, warning: warning}
	gSignalConnect(dialog, "response", cbSaveDialogResponse, w.handle)
	gtkWindowPresent(dialog)
}

func saveDialogResponse(dialog uintptr, response int32, handle uintptr) {
	w := windowOf(handle)
	if w == nil || w.saveDialogs[dialog] == nil {
		return
	}
	p := w.saveDialogs[dialog]
	if response != dialogAccept {
		ev := p.refusal
		if ev.Data == nil {
			ev = driver.Event{Kind: driver.EventFiles, Count: p.id}
		}
		w.destroySaveDialog(dialog)
		w.engine.Dispatch(ev)
		return
	}
	if p.pending {
		return
	}
	path := saveDialogDestination(dialog)
	if path == "" {
		return
	}
	p.pending = true
	p.attempt++
	attempt := p.attempt
	gtkWidgetSetVisible(p.warning, 0)
	go func() {
		approved, reason := w.saves.Check(p.id, attempt, path, w.engine.Dispatch)
		w.post(func() {
			if w.saveDialogs[dialog] != p {
				return
			}
			p.pending = false
			if !approved {
				p.refusal = driver.Event{Kind: driver.EventFiles, Count: p.id, Data: path, Text: reason}
				gtkLabelSetText(p.warning, cstr(reason))
				gtkWidgetSetVisible(p.warning, 1)
				return
			}
			if saveDialogDestination(dialog) == path {
				w.destroySaveDialog(dialog)
				go func() { w.engine.Dispatch(driver.SaveResult(p.r, p.id, path)) }()
			}
		})
	}()
}

func saveDialogDestination(dialog uintptr) string {
	file := gtkFileChooserGetFile(dialog)
	if file == 0 {
		return ""
	}
	defer gObjectUnref(file)
	return filePath(file)
}

func (w *window) destroySaveDialog(dialog uintptr) {
	delete(w.saveDialogs, dialog)
	gtkWindowDestroy(dialog)
}

func (w *window) closeSaveDialogs() {
	for dialog := range w.saveDialogs {
		w.destroySaveDialog(dialog)
	}
}
