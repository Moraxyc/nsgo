//go:build js && wasm

package miniprogram

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// Services are the mini program's own: alerts and action sheets are the
// platform's dialogs, the clipboard and storage its APIs, pictures come
// from its media picker, and the page's navigation bar shows the title.
// Requests it has no API for are answered at once, as failed. The
// runtime's api.js gives every platform's APIs WeChat's names, options
// and results.

// call calls API name with opts, and done with its result once it
// succeeds or fails.
func (s *surface) call(name string, opts map[string]any, done func(res js.Value, ok bool)) {
	var success, fail js.Func
	var settled bool
	finish := func(res js.Value, ok bool) {
		if settled {
			return
		}
		settled = true
		success.Release()
		fail.Release()
		if done != nil {
			done(res, ok)
		}
	}
	success = js.FuncOf(func(_ js.Value, args []js.Value) any { finish(first(args), true); return nil })
	fail = js.FuncOf(func(_ js.Value, args []js.Value) any { finish(first(args), false); return nil })
	opts["success"], opts["fail"] = success, fail
	if !s.api.Truthy() || s.api.Get(name).Type() != js.TypeFunction {
		// done may take mu, which the caller may hold: it runs once the caller is done, as a host's answer does.
		go finish(js.Undefined(), false)
		return
	}
	defer func() {
		switch r := recover().(type) {
		case nil:
		case js.Error:
			go finish(r.Value, false)
		case *js.ValueError:
			go finish(js.ValueOf(r.Error()), false)
		default:
			panic(r)
		}
	}()
	s.api.Call(name, opts)
}

func first(args []js.Value) js.Value {
	if len(args) > 0 {
		return args[0]
	}
	return js.Undefined()
}

// hostError is the error a host's failure carries: its errMsg, errorMessage or message, else fallback.
func hostError(res js.Value, fallback string) error {
	if res.Type() == js.TypeObject && !res.IsNull() {
		for _, key := range []string{"errMsg", "errorMessage", "message"} {
			if m := res.Get(key); m.Type() == js.TypeString && m.String() != "" {
				return errors.New(m.String())
			}
		}
	}
	if res.Type() == js.TypeString && res.String() != "" {
		return errors.New(res.String())
	}
	return errors.New(fallback)
}

// service carries out an item no view shows.
func (s *surface) service(it *driver.MountItem) {
	switch it.Kind {
	case driver.ItemCheckForUpdates:
		s.checkForUpdates(it)
	case driver.ItemQuit:
		if it.On {
			s.applyUpdate()
		}
	case driver.ItemAlert:
		s.alert(it.Alert())
	case driver.ItemSetClipboard:
		s.writeClipboard(it, s.dispatch)
	case driver.ItemClearClipboard:
		// Reading the clipboard to see whether it still holds the text shows the host's notice, so an expiry leaves it (tracked in GitHub issues).
	case driver.ItemDiskSpace:
		s.engine.Dispatch(driver.DiskSpaceEvent(it.Count, driver.DiskSpace{}, driver.ErrDiskSpaceUnavailable))
	case driver.ItemReadClipboard:
		s.readClipboard(it)
	case driver.ItemSetClipboardImage:
		// Mini programs' clipboards hold text alone.
	case driver.ItemTitle:
		s.call("setNavigationBarTitle", map[string]any{"title": it.Value}, nil)
	case driver.ItemDismissKeyboard:
		s.call("hideKeyboard", map[string]any{}, nil)
	case driver.ItemOpenURL:
		// A mini program opens no other app nor browser: the link goes on
		// the clipboard for the user to paste, as the platforms' own pages do.
		s.call("setClipboardData", map[string]any{"data": it.Value}, nil)
		s.engine.Dispatch(driver.Event{Kind: driver.EventOpenURL, Count: it.Count})
	case driver.ItemPickImages, driver.ItemPickMedia, driver.ItemPickFiles, driver.ItemOpenFile:
		if handle, ok := mpFilePickers.Get(); ok {
			handle(s, it)
		}
	case driver.ItemTakePhoto:
		if handle, ok := mpCameras.Get(); ok {
			handle(s, it)
		}
	case driver.ItemPickDirectories:
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDirectoryPicker})
	case driver.ItemOpenDirectory, driver.ItemReleaseDirectory:
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDirectoryPersistence})
	case driver.ItemRevealFile, driver.ItemTrashFile:
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFileRevealer})
	case driver.ItemCapture:
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoCapture})
	case driver.ItemRenderDrawing:
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDrawingRenderer})
	case driver.ItemShare:
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoShareSheet})
	case driver.ItemInstallPackage:
		s.engine.Dispatch(driver.NoPackageInstaller(it.Count))
	case driver.ItemSaveFile, driver.ItemCanInstallPackages, driver.ItemInstallSettings,
		driver.ItemPickScreenColor:
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count})
	case driver.ItemPopupMenu:
		s.engine.Dispatch(driver.Event{Kind: driver.EventMenuClosed, Count: it.Count})
	case driver.ItemTrayMenu:
		if tm := it.TrayMenu(); tm != nil && tm.Update {
			return
		}
		s.engine.Dispatch(driver.Event{Kind: driver.EventMenuClosed, Count: it.Count})
	case driver.ItemLaunchAtLogin:
		s.engine.Dispatch(driver.Event{Kind: driver.EventLaunchAtLogin, Count: it.Count})
	case driver.ItemBiometricAvailability, driver.ItemBiometricAuthenticate:
		s.engine.Dispatch(driver.NoBiometric(it))
	case driver.ItemMiniProgramSignIn:
		s.signIn(it)
	case driver.ItemAuthSession:
		// A mini program signs in through its platform's own login.
		if ev, ok := driver.NoAuthSession(it); ok {
			s.engine.Dispatch(ev)
		}
	case driver.ItemImageInfo:
		if handle, ok := mpImageSizes.Get(); ok {
			handle(s, it)
		}
	case driver.ItemKeepImage:
		if keep, ok := mpImageKeep.Get(); ok {
			keep(s, it.Value)
		}
	case driver.ItemReleaseImage:
		if rel, ok := mpImageRelease.Get(); ok {
			rel(s, it.Value)
		}
	case driver.ItemImageCacheLimit:
		if lim, ok := mpImageLimit.Get(); ok {
			lim(s, it.Bytes)
		}
	case driver.ItemAppearance:
		s.appearance = it.Appearance
		s.navigationColors()
	case driver.ItemDirection:
		s.language = it.Language
	case driver.ItemStatusBar:
		s.statusBar(it.StatusBar())
	case driver.ItemSensor:
		if it.Sensor().Command != driver.SensorStop {
			s.engine.Dispatch(driver.NoSensor(it))
		}
	case driver.ItemSpeech:
		// The environment says it has no speech: the core sends none.
	case driver.ItemSpeak:
		if handle, ok := mpSpeaks.Get(); ok {
			handle(s, it)
		}
	case driver.ItemPermission:
		if it.Permission() != nil {
			if handle, ok := mpPermissions.Get(); ok {
				handle(s, it.Count, *it.Permission())
			}
		}
	case driver.ItemNotificationPermission, driver.ItemShowNotification:
		// A mini program shows no system notifications: its platforms' subscription messages are sent by a server.
		s.engine.Dispatch(driver.NoNotification(it))
	case driver.ItemHaptic:
		s.call("vibrateShort", map[string]any{"type": hapticType(it.Count)}, nil)
	case driver.ItemCloseNotification, driver.ItemBadge:
		// Nothing shows to close, and a mini program has no icon badge.
	}
}

// hapticType is the strength wx.vibrateShort plays a haptic at.
func hapticType(h driver.Haptic) string {
	switch h {
	case driver.HapticMedium, driver.HapticSuccess, driver.HapticWarning:
		return "medium"
	case driver.HapticHeavy, driver.HapticRigid, driver.HapticError:
		return "heavy"
	}
	return "light"
}

// alert shows the platform's modal for one or two actions, its action sheet
// for more or for a sheet. The sheet lists the actions but the cancel
// one, which its own cancel button is.
func (s *surface) alert(c *driver.AlertConfig) {
	// A host may answer within showModal or showActionSheet, called with mu held: the answer takes mu on a goroutine of its own.
	answer := func(index int, text string, shown bool) {
		go func() {
			s.mu.Lock()
			defer s.unlock()
			s.m.answerAlert(c.ID, index, text, shown)
		}()
	}
	cancel := -1
	for i, a := range c.Actions {
		if a.Role == driver.AlertCancel {
			cancel = i
		}
	}
	actions := c.Actions
	if len(actions) == 0 {
		actions = []driver.AlertAction{{Label: driver.AlertDismissLabel(s.language)}}
	}
	if c.Sheet || len(actions) > 2 {
		var labels []any
		var index []int
		for i, a := range actions {
			if i != cancel {
				labels = append(labels, a.Label)
				index = append(index, i)
			}
		}
		opts := map[string]any{"itemList": labels}
		if c.Title != "" || c.Message != "" {
			opts["alertText"] = c.Title + map[bool]string{true: "\n", false: ""}[c.Title != "" && c.Message != ""] + c.Message
		}
		s.call("showActionSheet", opts, func(res js.Value, ok bool) {
			if !ok {
				answer(cancel, "", false)
				return
			}
			if i := res.Get("tapIndex").Int(); i >= 0 && i < len(index) {
				answer(index[i], "", false)
			}
		})
		return
	}
	confirm, other := len(actions)-1, -1
	if len(actions) == 2 {
		confirm, other = 1, 0
		if cancel == 1 {
			confirm, other = 0, 1
		}
	}
	opts, editable := modalAlertOptions(c, actions, confirm, other)
	var show func()
	show = func() {
		s.call("showModal", maps.Clone(opts), func(res js.Value, ok bool) {
			var chosen int
			switch {
			case ok && res.Get("confirm").Bool():
				chosen = confirm
			case ok && other >= 0:
				chosen = other
			default:
				chosen = cancel
			}
			var text string
			var shown bool
			if editable && ok && res.Type() == js.TypeObject && !res.IsNull() {
				if v := res.Get("content"); v.Type() == js.TypeString {
					text = v.String()
					shown = true
				}
			}
			if shown && driver.AlertDisabled(c, chosen, text) {
				go func() {
					s.mu.Lock()
					defer s.unlock()
					if _, pending := s.m.alerts[c.ID]; pending {
						show()
					}
				}()
				return
			}
			answer(chosen, text, shown)
		})
	}
	show()
}

func (s *surface) writeClipboard(it *driver.MountItem, dispatch func(driver.Event)) {
	count := it.Count
	var done func(js.Value, bool)
	if count != 0 {
		done = func(res js.Value, ok bool) {
			var err error
			if !ok {
				err = hostError(res, "the clipboard refused the text")
			}
			dispatch(driver.Event{Kind: driver.EventClipboard, Count: count, Data: driver.ClipboardResult{Err: err}})
		}
	}
	s.call("setClipboardData", map[string]any{"data": it.Value}, done)
}

func (s *surface) readClipboard(it *driver.MountItem) {
	ev := driver.Event{Kind: driver.EventClipboard, Count: it.Count}
	switch it.Clipboard {
	case driver.ClipboardReadText, driver.ClipboardReadHasText:
		s.call("getClipboardData", map[string]any{}, func(res js.Value, ok bool) {
			if ok && res.Get("data").Type() == js.TypeString {
				ev.Text = res.Get("data").String()
				ev.Finished = ev.Text != ""
				if it.Clipboard == driver.ClipboardReadHasText {
					ev.Text = ""
				}
			}
			s.engine.Dispatch(ev)
		})
	default:
		if it.Clipboard == driver.ClipboardReadImage {
			ev.Data = (*driver.ClipboardImage)(nil)
		}
		s.engine.Dispatch(ev)
	}
}

// readFile reads a file of the mini program's file system.
func (s *surface) readFile(p string) ([]byte, bool) {
	var data []byte
	ok := func() (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()
		buf := s.api.Call("getFileSystemManager").Call("readFileSync", p)
		arr := js.Global().Get("Uint8Array").New(buf)
		data = make([]byte, arr.Length())
		js.CopyBytesToGo(data, arr)
		return true
	}()
	return data, ok
}

// maxPickerLimit is the most files chooseMessageFile lets the user choose; chooseMedia stops them at fewer itself.
const maxPickerLimit = 100

// pickerLimit is the count the platform's pickers take for a pick of at most limit, 0 for no limit.
func pickerLimit(limit int) int {
	if limit <= 0 {
		return maxPickerLimit
	}
	return min(limit, maxPickerLimit)
}

// pickImages shows the platform's media picker for images from source, the
// album or the camera.
func (s *surface) pickImages(r driver.PickRequest, count uint32, source string) {
	answer := func(files []driver.PickedFile, failed string) {
		s.engine.Dispatch(driver.Event{Kind: driver.EventPick, Count: count, Data: files, Text: failed})
	}
	sizes := []any{"original"}
	if r.MaxDimension > 0 || r.Quality > 0 {
		sizes = []any{"compressed"}
	}
	s.call("chooseMedia", map[string]any{"count": pickerLimit(r.Limit), "mediaType": []any{"image"},
		"sourceType": []any{source}, "sizeType": sizes}, func(res js.Value, ok bool) {
		if !ok {
			answer(nil, "")
			return
		}
		var files []driver.PickedFile
		list := res.Get("tempFiles")
		for i := range list.Length() {
			f := list.Index(i)
			p := f.Get("tempFilePath").String()
			data, ok := s.readFile(p)
			if !ok {
				continue
			}
			pf := driver.PickedFile{Name: path.Base(p), Data: data}
			if w := f.Get("width"); w.Type() == js.TypeNumber {
				pf.Size = driver.Size{Width: driver.Points(w.Float()), Height: driver.Points(f.Get("height").Float())}
			}
			files = append(files, pf)
		}
		answer(driver.FinishPick(r, files, nil), "")
	})
}

// pickMedia shows the platform's media picker for images, videos, or both
// from the album, returning disk-backed File handles.
func (s *surface) pickMedia(r driver.MediaRequest, count uint32) {
	answer := func(files []driver.File) {
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: count, Data: files})
	}
	mediaType := []any{"image", "video"}
	switch r.Kind {
	case driver.MediaImages:
		mediaType = []any{"image"}
	case driver.MediaVideos:
		mediaType = []any{"video"}
	}
	s.call("chooseMedia", map[string]any{"count": pickerLimit(r.Limit), "mediaType": mediaType,
		"sourceType": []any{"album"}}, func(res js.Value, ok bool) {
		if !ok {
			answer(nil)
			return
		}
		var files []driver.File
		list := res.Get("tempFiles")
		for i := range list.Length() {
			f := list.Index(i)
			p := f.Get("tempFilePath").String()
			name := path.Base(p)
			files = append(files, driver.File{
				Name:      name,
				MIME:      driver.MIMEForName(name),
				Size:      int64(f.Get("size").Float()),
				Path:      p,
				Temporary: true,
			})
		}
		answer(files)
	})
}

// pickFiles picks files from a chat, the only files a mini program
// reaches, where the platform has them.
func (s *surface) pickFiles(r driver.FilesRequest, count uint32) {
	answer := func(files []driver.File) {
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: count, Data: files})
	}
	s.call("chooseMessageFile", map[string]any{"count": pickerLimit(r.Limit), "type": "all"}, func(res js.Value, ok bool) {
		if !ok {
			answer(nil)
			return
		}
		var files []driver.File
		list := res.Get("tempFiles")
		for i := range list.Length() {
			f := list.Index(i)
			name := f.Get("name").String()
			files = append(files, driver.File{Name: name, MIME: driver.MIMEForName(name),
				Size: int64(f.Get("size").Float()), Path: f.Get("path").String(), Temporary: true})
		}
		answer(files)
	})
}

// openFile opens a document in the platform's viewer.
func (s *surface) openFile(f *driver.SharedFile, count uint32) {
	if f == nil || f.Path == "" {
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: count, Text: driver.NoFileOpener})
		return
	}
	s.call("openDocument", map[string]any{"filePath": f.Path, "showMenu": true}, func(res js.Value, ok bool) {
		ev := driver.Event{Kind: driver.EventFiles, Count: count, Finished: ok}
		if !ok {
			ev.Text = hostError(res, "the document did not open").Error()
		}
		s.engine.Dispatch(ev)
	})
}

func (s *surface) imageInfo(it *driver.MountItem) {
	ev := driver.Event{Kind: driver.EventImageInfo, Count: it.Count}
	src := it.Image().Source
	fetch := func() {
		s.call("getImageInfo", map[string]any{"src": s.imageURL(src)}, func(res js.Value, ok bool) {
			var w, h js.Value
			if ok && res.Type() == js.TypeObject {
				w, h = res.Get("width"), res.Get("height")
			}
			if w.Type() == js.TypeNumber && h.Type() == js.TypeNumber {
				ev.Size = driver.Size{Width: driver.Points(w.Float()), Height: driver.Points(h.Float())}
			} else {
				ev.Text = hostError(res, "the image did not load").Error()
			}
			s.engine.Dispatch(ev)
		})
	}
	if asset, ok := assetRelPath(src); ok && s.assetNeed != nil {
		if !s.assetNeed(asset, func(err error) {
			if err != nil {
				ev.Text = err.Error()
				s.engine.Dispatch(ev)
				return
			}
			fetch()
		}) {
			return
		}
	}
	fetch()
}

// statusBar sets the navigation bar's text, which the status bar takes.
func (s *surface) statusBar(c *driver.StatusBarConfig) {
	dark := s.dark()
	switch c.Style {
	case driver.StatusBarDark:
		dark = false
	case driver.StatusBarLight:
		dark = true
	}
	s.setNavigationColors(dark)
}

// dark reports whether the app shows dark: the system's or the one it
// forces.
func (s *surface) dark() bool {
	switch s.appearance {
	case driver.AppearanceDark:
		return true
	case driver.AppearanceLight:
		return false
	}
	return s.env.Dark
}

// navigationColors colors the navigation bar for the app's appearance.
func (s *surface) navigationColors() { s.setNavigationColors(s.dark()) }

func (s *surface) setNavigationColors(dark bool) {
	front, back := "#000000", "#ffffff"
	if dark {
		front, back = "#ffffff", "#000000"
	}
	s.bridge.Call("navigationColors", front, back)
}

// storage keeps the app's entries in the mini program's storage, each
// under its key with the app's prefix.
type storage struct {
	api    js.Value
	prefix string
}

var _ driver.StorageBackendWithErrors = (*storage)(nil)

func jsStorageErrorString(e js.Error) string {
	v := e.Value
	if v.Type() == js.TypeObject && !v.IsNull() {
		if msg := v.Get("errMsg"); msg.Type() == js.TypeString && msg.String() != "" {
			return msg.String()
		}
		if msg := v.Get("message"); msg.Type() == js.TypeString && msg.String() != "" {
			return msg.String()
		}
		if ts := v.Get("toString"); ts.Type() == js.TypeFunction {
			if s := v.Call("toString").String(); s != "" && s != "[object Object]" {
				return s
			}
		}
	}
	if v.Type() == js.TypeString {
		return v.String()
	}
	return e.Error()
}

func storagePanicError(op string, r any) error {
	switch e := r.(type) {
	case js.Error:
		return fmt.Errorf("miniprogram storage %s: %s", op, jsStorageErrorString(e))
	case *js.ValueError:
		return fmt.Errorf("miniprogram storage %s: %w", op, e)
	default:
		panic(r)
	}
}

func (st *storage) Load() (entries map[string]string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = storagePanicError("load", r)
			entries = nil
		}
	}()
	if !st.api.Truthy() {
		return nil, errors.New("miniprogram storage load: host API unavailable")
	}
	info := st.api.Call("getStorageInfoSync")
	if !info.Truthy() {
		return nil, errors.New("miniprogram storage load: getStorageInfoSync returned empty")
	}
	keys := info.Get("keys")
	entries = map[string]string{}
	if !keys.Truthy() {
		return entries, nil
	}
	for i := range keys.Length() {
		k := keys.Index(i).String()
		if strings.HasPrefix(k, st.prefix) {
			if v := st.api.Call("getStorageSync", k); v.Type() == js.TypeString {
				entries[k[len(st.prefix):]] = v.String()
			}
		}
	}
	return entries, nil
}

func (st *storage) Write(c driver.StorageChange) {
	if err := st.WriteErr(c); err != nil {
		logging.Errorf("nsgo: the app's storage could not be written: %v", err)
	}
}

func (st *storage) WriteErr(c driver.StorageChange) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = storagePanicError("write", r)
		}
	}()
	if !st.api.Truthy() {
		return errors.New("miniprogram storage write: host API unavailable")
	}
	switch c.Op {
	case driver.StorageSet:
		st.api.Call("setStorageSync", st.prefix+c.Key, c.Value)
	case driver.StorageRemove:
		st.api.Call("removeStorageSync", st.prefix+c.Key)
	case driver.StorageClear:
		info := st.api.Call("getStorageInfoSync")
		if !info.Truthy() {
			return errors.New("miniprogram storage write: getStorageInfoSync returned empty")
		}
		keys := info.Get("keys")
		if !keys.Truthy() {
			return nil
		}
		for i := range keys.Length() {
			if k := keys.Index(i).String(); strings.HasPrefix(k, st.prefix) {
				st.api.Call("removeStorageSync", k)
			}
		}
	}
	return nil
}
