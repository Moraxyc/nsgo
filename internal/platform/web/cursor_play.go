//go:build js && wasm

package web

import (
	"errors"
	goimage "image"
	"strconv"
	"sync"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/customcursor"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// cursorPlay plays the animated cursor under the pointer. Browsers show only an animated image's first frame as a cursor, which the view's class gives it, so the frames go in the view's own style one after another, as data URLs made once.
type cursorPlay struct {
	frames    customcursor.Cursors[string]
	listeners listeners
	listens   bool

	over js.Value // the element under the pointer
	// view is the one whose cursor plays or stays at a frame, and shown its custom cursor, of density.
	view    *view
	shown   *driver.CustomCursor
	density int
}

// cursorImageSet is the name of the CSS image-set function cursors take, "" in a browser with none.
var cursorImageSet = sync.OnceValue(func() string {
	css := js.Global().Get("CSS")
	if css.Truthy() && css.Get("supports").Type() == js.TypeFunction {
		for _, set := range []string{"image-set", "-webkit-image-set"} {
			if css.Call("supports", "cursor", set+`(url("a.png") 2x) 0 0, default`).Bool() {
				return set
			}
		}
	}
	return ""
})

// followCursor plays the animated cursor under the pointer, or stops the one playing, after v's pointer style changed, or for a nil v, after what every cursor depends on did.
func (s *surface) followCursor(v *view) {
	p := &s.cursorPlay
	custom := v != nil && v.viewStyle().CursorImage != nil
	if !p.listens {
		if !custom {
			return
		}
		p.listens = true
		p.frames.Free = func(string) {}
		p.frames.Post = func(fn func()) { fn() }
		p.frames.Step = s.stepCursor
		p.listeners.add(s.doc, "pointerover", true, func(e js.Value) {
			p.over = js.Undefined()
			if hovers(e) {
				p.over = e.Get("target")
			}
			s.pickCursor()
		})
		p.listeners.on(s.doc.Get("documentElement"), "pointerleave", func(js.Value) {
			p.over = js.Undefined()
			s.pickCursor()
		})
	}
	if v == nil || custom || v == p.view || p.view != nil && v.viewStyle().Cursor != driver.CursorAuto {
		s.pickCursor()
	}
}

// pickCursor plays the cursor of the view under the pointer when it is animated, from its first frame unless it plays already.
func (s *surface) pickCursor() {
	p := &s.cursorPlay
	v := s.cursorView(p.over)
	if p.view != nil && (v != p.view || !p.shown.Equal(v.viewStyle().CursorImage)) {
		s.leaveCursor()
	}
	if v == nil {
		return
	}
	cc := v.viewStyle().CursorImage
	src, density := cc.SelectSource(s.env.PixelRatio)
	if src.Empty() || src.Pixels != nil || density > 1 && cursorImageSet() == "" {
		return
	}
	key := strconv.Itoa(density) + "x:" + src.Key()
	cursor, ok := p.frames.Get(key)
	if !ok {
		if len(src.Data) == 0 {
			if !p.frames.Loading(key) {
				url := s.cursorURL(src)
				go func() {
					data, err := fetchCursor(url)
					if s.closed {
						return
					}
					if err != nil {
						data = nil
					}
					p.frames.Put(key, animatedCursor(data))
					s.pickCursor()
				}()
			}
			return
		}
		cursor = animatedCursor(src.Data)
		p.frames.Put(key, cursor)
	}
	plays := s.env.Lifecycle == driver.LifecycleActive && s.pointerLock.active == nil
	frame, began := p.frames.Show(cursor, plays)
	switch {
	case cursor == nil:
		s.leaveCursor()
	case began:
		p.view, p.shown, p.density = v, cc, density
		s.showCursorFrame(frame, "")
	}
}

// cursorView returns the view whose custom cursor the pointer shows over el, nil where another view or element has a cursor of its own, such as a text field or a link in a text.
func (s *surface) cursorView(el js.Value) *view {
	if s.closed || !el.Truthy() || !el.Get("isConnected").Bool() {
		return nil
	}
	for n := el; n.Truthy() && !n.Equal(s.host); n = n.Get("parentElement") {
		v := s.viewOf(n)
		if v == nil {
			continue
		}
		vs := v.viewStyle()
		if vs.CursorImage == nil {
			if vs.Cursor != driver.CursorAuto {
				return nil
			}
			continue
		}
		if !n.Equal(el) {
			// A cursor is inherited, so one between the two shows as a difference.
			g := js.Global()
			if g.Call("getComputedStyle", el).Get("cursor").String() != g.Call("getComputedStyle", n).Get("cursor").String() {
				return nil
			}
		}
		return v
	}
	return nil
}

func (s *surface) stepCursor(frame, was string) bool {
	v := s.cursorPlay.view
	if v == nil || !v.el.Get("isConnected").Bool() || !v.el.Call("matches", ":hover").Bool() {
		s.cursorPlay.over = js.Undefined()
		s.unshowCursor()
		return false
	}
	s.showCursorFrame(frame, was)
	return true
}

func (s *surface) showCursorFrame(frame, was string) {
	p := &s.cursorPlay
	p.view.el.Get("style").Set("cursor", webstyle.CursorFrameValue(p.view.viewStyle().Cursor, p.shown, frame, was, p.density, cursorImageSet()))
}

// leaveCursor stops the animated cursor and gives its view back the one its class has.
func (s *surface) leaveCursor() {
	s.cursorPlay.frames.Stop()
	s.unshowCursor()
}

func (s *surface) unshowCursor() {
	p := &s.cursorPlay
	if p.view != nil {
		p.view.el.Get("style").Call("removeProperty", "cursor")
		p.view, p.shown = nil, nil
	}
}

func (s *surface) closeCursor() {
	p := &s.cursorPlay
	s.unshowCursor()
	p.frames.Close()
	p.listeners.release()
	p.over = js.Undefined()
}

// animatedCursor returns the frames of data as data URLs, or nil unless it is an animation.
func animatedCursor(data []byte) *customcursor.Cursor[string] {
	frames := customcursor.Open(data)
	if frames == nil {
		return nil
	}
	el := js.Global().Get("document").Call("createElement", "canvas")
	canvas := newPixelCanvas(el)
	return customcursor.Animated(frames, func(pix []byte) string {
		canvas.put(&goimage.RGBA{Pix: pix, Stride: frames.Width * 4, Rect: goimage.Rect(0, 0, frames.Width, frames.Height)}, 0)
		return el.Call("toDataURL", "image/png").String()
	})
}

// fetchCursor reads the image at url, which the browser has shown already, from its cache. A server that keeps its bytes from the page leaves the cursor still.
func fetchCursor(url string) ([]byte, error) {
	response, err := await(js.Global().Call("fetch", url, map[string]any{"cache": "force-cache"}))
	if err != nil {
		return nil, err
	}
	if !response.Get("ok").Bool() {
		return nil, errors.New("web: cannot read the cursor image")
	}
	buffer, err := await(response.Call("arrayBuffer"))
	if err != nil {
		return nil, err
	}
	array := js.Global().Get("Uint8Array").New(buffer)
	data := make([]byte, array.Get("length").Int())
	js.CopyBytesToGo(data, array)
	return data, nil
}
