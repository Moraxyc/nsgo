//go:build js && wasm

package web

import (
	"errors"
	"syscall/js"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// then calls done with what promise resolves to, or fail with why it is
// rejected.
func then(promise js.Value, done, fail func(js.Value)) {
	var ok, bad js.Func
	settle := func(fn func(js.Value), args []js.Value) any {
		ok.Release()
		bad.Release()
		arg := js.Undefined()
		if len(args) > 0 {
			arg = args[0]
		}
		fn(arg)
		return nil
	}
	ok = js.FuncOf(func(_ js.Value, args []js.Value) any { return settle(done, args) })
	bad = js.FuncOf(func(_ js.Value, args []js.Value) any { return settle(fail, args) })
	promise.Call("then", ok, bad)
}

// setClipboard puts text, and its HTML unless "", on the clipboard through the async Clipboard API, falling back to the copy command where the page may not use it, and calls done, when set, with whether one of them took the text.
func (s *surface) setClipboard(text, html string, done func(error)) {
	if done == nil {
		done = func(error) {}
	}
	byCommand := func() {
		if !s.copyByCommand(text, html) {
			done(errors.New("the browser refused the copy"))
			return
		}
		done(nil)
	}
	c := js.Global().Get("navigator").Get("clipboard")
	if html != "" {
		kind := js.Global().Get("ClipboardItem")
		if !c.Truthy() || !c.Get("write").Truthy() || !kind.Truthy() {
			byCommand()
			return
		}
		blob := func(mime, data string) js.Value {
			return js.Global().Get("Blob").New([]any{data}, map[string]any{"type": mime})
		}
		item := kind.New(map[string]any{"text/plain": blob("text/plain", text), "text/html": blob("text/html", html)})
		then(c.Call("write", []any{item}), func(js.Value) { done(nil) }, func(js.Value) { byCommand() })
		return
	}
	if c.Truthy() && c.Get("writeText").Truthy() {
		then(c.Call("writeText", text), func(js.Value) { done(nil) }, func(js.Value) { byCommand() })
		return
	}
	byCommand()
}

// answerSetClipboard answers an ItemSetClipboard, reporting its outcome when the item asks.
func (s *surface) answerSetClipboard(it *driver.MountItem) {
	var done func(error)
	if count := it.Count; count != 0 {
		done = func(err error) {
			s.engine.Dispatch(driver.Event{Kind: driver.EventClipboard, Count: count, Data: driver.ClipboardResult{Err: err}})
		}
	}
	s.setClipboard(it.Value, it.HTML(), done)
}

// clearClipboard answers an ItemClearClipboard as far as a page can: browsers have no expiry and let a page read the clipboard only with the user's leave, so it reads only where the clipboard-read permission is already granted, never asking for it, and empties the clipboard if it still holds text. Elsewhere, Safari's and Firefox's among them, the text stays.
func (s *surface) clearClipboard(text string) {
	nav := js.Global().Get("navigator")
	c, permissions := nav.Get("clipboard"), nav.Get("permissions")
	if text == "" || !c.Truthy() || !c.Get("readText").Truthy() || !permissions.Truthy() {
		return
	}
	ignore := func(js.Value) {}
	then(permissions.Call("query", map[string]any{"name": "clipboard-read"}), func(status js.Value) {
		if !status.Truthy() || status.Get("state").String() != "granted" {
			return
		}
		then(c.Call("readText"), func(v js.Value) {
			if v.Type() == js.TypeString && v.String() == text {
				then(c.Call("writeText", ""), ignore, ignore)
			}
		}, ignore)
	}, ignore)
}

// copyByCommand copies text, with its HTML unless "", through a selected text area, for pages without the Clipboard API, such as ones served over plain http, and reports whether the browser ran the copy.
func (s *surface) copyByCommand(text, html string) bool {
	focus := s.doc.Get("activeElement")
	area := s.doc.Call("createElement", "textarea")
	area.Set("value", text)
	setStyle(area, map[string]string{"position": "fixed", "left": "-10000px", "top": "0", "opacity": "0"})
	s.doc.Get("body").Call("appendChild", area)
	area.Call("select")
	if html != "" {
		copying := js.FuncOf(func(_ js.Value, args []js.Value) any {
			data := args[0].Get("clipboardData")
			data.Call("setData", "text/plain", text)
			data.Call("setData", "text/html", html)
			args[0].Call("preventDefault")
			return nil
		})
		defer copying.Release()
		area.Call("addEventListener", "copy", copying)
	}
	copied := s.doc.Call("execCommand", "copy").Truthy()
	area.Call("remove")
	if focus.Truthy() {
		focus.Call("focus", map[string]any{"preventScroll": true})
	}
	return copied
}

// readClipboard answers an ItemReadClipboard. The page reads the text,
// and the PNG browsers put images on the clipboard as; it has no files.
// Text it may not read reads as nothing, an image as a failure.
func (s *surface) readClipboard(it *driver.MountItem) {
	ev := driver.Event{Kind: driver.EventClipboard, Count: it.Count}
	answer := func() { s.engine.Dispatch(ev) }
	c := js.Global().Get("navigator").Get("clipboard")
	switch it.Clipboard {
	case driver.ClipboardReadText:
		if !c.Truthy() || !c.Get("readText").Truthy() {
			answer()
			return
		}
		then(c.Call("readText"), func(v js.Value) {
			if v.Type() == js.TypeString {
				ev.Text = v.String()
			}
			answer()
		}, func(js.Value) { answer() })
	case driver.ClipboardReadFiles:
		answer()
	default:
		if !c.Truthy() || !c.Get("read").Truthy() {
			answer()
			return
		}
		// An image the page holds but may not read fails its read.
		failed := func(err js.Value) {
			if it.Clipboard == driver.ClipboardReadImage {
				ev.Data = driver.ReadClipboardImage(nil, driver.Size{}, jsError(err))
			}
			answer()
		}
		then(c.Call("read"), func(items js.Value) {
			want := "text/plain"
			if it.Clipboard != driver.ClipboardReadHasText {
				want = "image/png"
			}
			for i := range items.Length() {
				item := items.Index(i)
				if !item.Get("types").Call("includes", want).Bool() {
					continue
				}
				if it.Clipboard != driver.ClipboardReadImage {
					ev.Finished = true
					break
				}
				then(item.Call("getType", want), func(blob js.Value) {
					then(blob.Call("arrayBuffer"), func(buf js.Value) {
						data := make([]byte, buf.Get("byteLength").Int())
						js.CopyBytesToGo(data, js.Global().Get("Uint8Array").New(buf))
						ev.Data = driver.ClipboardPNG(data)
						answer()
					}, failed)
				}, failed)
				return
			}
			answer()
		}, failed)
	}
}

// setClipboardImage puts the image data encodes on the clipboard as the
// PNG browsers take.
func (s *surface) setClipboardImage(data []byte) {
	c := js.Global().Get("navigator").Get("clipboard")
	item := js.Global().Get("ClipboardItem")
	if !c.Truthy() || !c.Get("write").Truthy() || !item.Truthy() {
		return
	}
	write := func(png []byte) {
		then(c.Call("write", []any{item.New(map[string]any{"image/png": blobOf(png, "image/png")})}),
			func(js.Value) {}, func(js.Value) {})
	}
	mime := driver.SniffImage(data)
	if mime == "image/png" {
		write(data)
		return
	}
	decodeImage(data, mime, func(bitmap js.Value) {
		encodeImage(bitmap, bitmap.Get("width").Int(), bitmap.Get("height").Int(), "image/png", 1, write, func() {})
	}, func() {})
}

// blobOf returns a Blob of data of type mime.
func blobOf(data []byte, mime string) js.Value {
	arr := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(arr, data)
	return js.Global().Get("Blob").New([]any{arr}, map[string]any{"type": mime})
}

// openURL opens a web page in a new tab, and has the browser hand any
// other link to the app that handles it. The browser tells only whether
// a tab opened, and a popup blocker answers no.
func (s *surface) openURL(u string, id uint32) {
	openURLWith(s.doc, u, id, s.engine.Dispatch)
}

func openURLWith(doc js.Value, u string, id uint32, dispatch func(driver.Event)) {
	opened := true
	if opensInNewTab(u) {
		w := js.Global().Call("open", u, "_blank")
		if opened = w.Truthy(); opened {
			w.Set("opener", js.Null())
		}
	} else {
		a := doc.Call("createElement", "a")
		a.Set("href", u)
		a.Call("click")
	}
	dispatch(driver.Event{Kind: driver.EventOpenURL, Count: id, Finished: opened})
}

// pickImages shows the browser's file chooser for images and prepares
// the ones chosen as r asks; a cancelled chooser answers with none.
func (s *surface) pickImages(r driver.PickRequest, id uint32) { s.chooseImages(r, id, false) }

// takePhoto shows the file chooser of an input that asks for the rear
// camera, which mobile browsers open, and prepares the photo always
// encoded again, upright; others offer files.
func (s *surface) takePhoto(r driver.PickRequest, id uint32) {
	r.Quality = r.JPEGQuality()
	s.chooseImages(r, id, true)
}

// chooseImages shows the file chooser for images, or the camera.
func (s *surface) chooseImages(r driver.PickRequest, id uint32, camera bool) {
	input := s.doc.Call("createElement", "input")
	input.Set("type", "file")
	if camera {
		input.Set("accept", "image/*")
		input.Call("setAttribute", "capture", "environment")
	} else if r.Format == driver.PickCompatible {
		input.Set("accept", "image/jpeg,image/png,image/gif,image/webp")
	} else {
		input.Set("accept", "image/*")
	}
	input.Set("multiple", r.Limit > 1)
	var change, cancel js.Func
	answered := false
	chosen := 0
	answer := func(files []driver.PickedFile) {
		if answered {
			return
		}
		answered = true
		change.Release()
		cancel.Release()
		s.engine.Dispatch(driver.Event{Kind: driver.EventPick, Count: id, Data: files, Index: chosen})
	}
	change = js.FuncOf(func(js.Value, []js.Value) any {
		list := input.Get("files")
		chosen = list.Length()
		n := min(chosen, max(r.Limit, 1))
		files := make([]driver.PickedFile, n)
		left := n
		if n == 0 {
			answer(nil)
			return nil
		}
		for i := range n {
			f := list.Index(i)
			files[i] = driver.PickedFile{Name: f.Get("name").String(), MIME: f.Get("type").String(),
				Modified: time.UnixMilli(int64(f.Get("lastModified").Float()))}
			if size := int64(f.Get("size").Float()); size > driver.MaxPickedFileBytes {
				files[i].TooLarge = size
				if left--; left == 0 {
					preparePicked(r, files, answer)
				}
				continue
			}
			then(f.Call("arrayBuffer"), func(buf js.Value) {
				if size := int64(buf.Get("byteLength").Float()); size > driver.MaxPickedFileBytes {
					files[i].TooLarge = size
				} else {
					files[i].Data = make([]byte, int(size))
					js.CopyBytesToGo(files[i].Data, js.Global().Get("Uint8Array").New(buf))
				}
				if left--; left == 0 {
					preparePicked(r, files, answer)
				}
			}, func(js.Value) {
				if left--; left == 0 {
					preparePicked(r, files, answer)
				}
			})
		}
		return nil
	})
	cancel = js.FuncOf(func(js.Value, []js.Value) any { answer(nil); return nil })
	input.Call("addEventListener", "change", change)
	input.Call("addEventListener", "cancel", cancel)
	input.Call("click")
}

// setAppearance has the browser draw its own parts, such as form
// controls and scroll bars, in a, the appearance the app forces, or else
// as the page's host or the system's appearance asks. An app in an element
// sets its element's, leaving the page's to the page.
func (s *surface) setAppearance(a driver.Appearance) {
	s.forced = a
	if a == driver.AppearanceSystem {
		a = s.hosted
	}
	scheme := ""
	switch a {
	case driver.AppearanceLight:
		scheme = "light"
	case driver.AppearanceDark:
		scheme = "dark"
	}
	target := s.host
	if s.whole {
		target = s.doc.Get("documentElement")
	}
	target.Get("style").Set("colorScheme", scheme)
	s.refreshGlassAppearance()
}

// setHostEnvironment follows the appearance the page's host sets.
func (s *surface) setHostEnvironment(env engine.HostEnvironment) {
	if s.closed {
		return
	}
	s.hosted = env.Appearance
	s.setAppearance(s.forced)
}

// announceClearDelay is how long an announcement stays in the live region
// (ms) before it is cleared so it is not left in the accessibility tree
// after being read (matching React Aria's LiveAnnouncer and NSH).
var announceClearDelay = 7000

// announce has screen readers say text: each message is a new node of a
// live region, so repeating one is read again, and clears it after
// announceClearDelay once read.
func (s *surface) announce(text string) {
	if !s.live.Truthy() {
		s.live = s.doc.Call("createElement", "div")
		s.live.Call("setAttribute", "role", "status")
		s.live.Call("setAttribute", "aria-live", "polite")
		setStyle(s.live, map[string]string{
			"position": "fixed", "width": "1px", "height": "1px", "overflow": "hidden",
			"clip-path": "inset(50%)", "white-space": "nowrap",
		})
		s.doc.Get("body").Call("appendChild", s.live)
	}
	if s.liveTimer.Truthy() {
		js.Global().Call("clearTimeout", s.liveTimer)
		s.liveTimer = js.Undefined()
	}
	if text == "" {
		s.live.Call("replaceChildren")
		return
	}
	msg := s.doc.Call("createElement", "div")
	msg.Set("textContent", text)
	s.live.Call("replaceChildren", msg)
	if s.liveClear.IsUndefined() {
		s.liveClear = js.FuncOf(func(js.Value, []js.Value) any {
			s.liveTimer = js.Undefined()
			if !s.closed && s.live.Truthy() {
				s.live.Call("replaceChildren")
			}
			return nil
		})
	}
	s.liveTimer = js.Global().Call("setTimeout", s.liveClear, announceClearDelay)
}

// pickScreenColor opens the browser's EyeDropper, answering id.
func (s *surface) pickScreenColor(id uint32) {
	answer := func(data any, finished bool) {
		s.engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: id, Finished: finished, Data: data})
	}
	then(js.Global().Get("EyeDropper").New().Call("open"), func(result js.Value) {
		if c, err := driver.ParseColor(result.Get("sRGBHex").String()); err == nil && !c.IsDeferred() {
			answer(c, true)
			return
		}
		answer(nil, false)
	}, func(js.Value) { answer(nil, false) })
}
