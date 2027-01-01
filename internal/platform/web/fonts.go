//go:build js && wasm

package web

import (
	"errors"
	"strconv"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/fontfile"
)

// registerFonts loads the app's font files, paths under its resources,
// into the document's fonts as FontFaces named by their families, read
// from the files, and returns once they loaded or failed: text measures
// with them from the first view.
func registerFonts(paths []string) {
	if len(paths) == 0 {
		return
	}
	g := js.Global()
	done := make(chan struct{}, len(paths))
	var funcs []js.Func
	fn := func(f func(js.Value) any) js.Value {
		jf := js.FuncOf(func(_ js.Value, args []js.Value) any {
			var v js.Value
			if len(args) > 0 {
				v = args[0]
			}
			return f(v)
		})
		funcs = append(funcs, jf)
		return jf.Value
	}
	for _, p := range paths {
		failed := fn(func(err js.Value) any {
			logging.Errorf("nsgo: font %s: %s", p, err.Call("toString").String())
			done <- struct{}{}
			return nil
		})
		loaded := fn(func(buf js.Value) any {
			data := make([]byte, buf.Get("byteLength").Int())
			js.CopyBytesToGo(data, g.Get("Uint8Array").New(buf))
			sfnt, err := driver.NormalizeFontData(data)
			if err != nil {
				logging.Errorf("nsgo: font %s: %v", p, err)
				done <- struct{}{}
				return nil
			}
			faces, err := fontfile.Describe(sfnt)
			if err != nil || len(faces) == 0 {
				logging.Errorf("nsgo: font %s: %v", p, err)
				done <- struct{}{}
				return nil
			}
			// A collection's faces cannot be told apart by a FontFace:
			// it takes the first.
			f := faces[0]
			style := "normal"
			if f.Italic {
				style = "italic"
			}
			srcBuf := buf
			if driver.IsWOFF(data) {
				u8 := g.Get("Uint8Array").New(len(sfnt))
				js.CopyBytesToJS(u8, sfnt)
				srcBuf = u8.Get("buffer")
			}
			face := g.Get("FontFace").New(f.Family, srcBuf, map[string]any{"weight": strconv.Itoa(f.Weight), "style": style})
			face.Call("load").Call("then", fn(func(face js.Value) any {
				g.Get("document").Get("fonts").Call("add", face)
				done <- struct{}{}
				return nil
			}), failed)
			return nil
		})
		g.Call("fetch", resourceURL(p)).Call("then", fn(func(r js.Value) any {
			if !r.Get("ok").Bool() {
				return g.Get("Promise").Call("reject", g.Get("Error").New("HTTP "+strconv.Itoa(r.Get("status").Int())))
			}
			return r.Call("arrayBuffer")
		})).Call("then", loaded).Call("catch", failed)
	}
	for range paths {
		<-done
	}
	for _, f := range funcs {
		f.Release()
	}
}

// RegisterFont implements driver.FontRegistrar: the document's fonts
// take it as a FontFace, which loads after this returns, so its text is
// prepared again once it has.
func (s *surface) RegisterFont(data []byte) error {
	sfnt, err := driver.NormalizeFontData(data)
	if err != nil {
		return err
	}
	faces, err := fontfile.Describe(sfnt)
	if err != nil {
		return err
	}
	if len(faces) == 0 {
		return errors.New("no faces")
	}
	g := js.Global()
	buf := g.Get("Uint8Array").New(len(sfnt))
	js.CopyBytesToJS(buf, sfnt)
	f := faces[0]
	style := "normal"
	if f.Italic {
		style = "italic"
	}
	face := g.Get("FontFace").New(f.Family, buf.Get("buffer"), map[string]any{"weight": strconv.Itoa(f.Weight), "style": style})
	var loaded, failed js.Func
	done := func() { loaded.Release(); failed.Release() }
	loaded = js.FuncOf(func(js.Value, []js.Value) any {
		g.Get("document").Get("fonts").Call("add", face)
		done()
		s.widths.forget()
		s.fontExtents = nil
		s.tabSpaces = nil
		s.paragraphs = nil
		s.canvasRasters.Clear()
		s.engine.FontsChanged()
		return nil
	})
	failed = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			logging.Errorf("nsgo: font %s: %s", f.Family, args[0].Call("toString").String())
		}
		done()
		return nil
	})
	face.Call("load").Call("then", loaded, failed)
	return nil
}
