//go:build js && wasm

package web

import (
	goimage "image"
	"image/color"
	"strings"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Run in a browser, with a stand-in for the Notification API: nsgo test -target web.
func TestNotificationsLetGoWhenTheyEnd(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-notifications")
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")
	s := open(func(cx *core.Scope) core.Node { return core.View{} }, Options{Mount: "#nsgo-notifications"}, nil)
	defer s.engine.Close()

	global := js.Global()
	was := global.Get("Object").Call("getOwnPropertyDescriptor", global, "Notification")
	defer func() {
		if was.IsUndefined() {
			global.Delete("Notification")
		} else {
			global.Get("Object").Call("defineProperty", global, "Notification", was)
		}
	}()
	fake := global.Get("Function").New(`
		const N = function (title, options) { this.tag = options.tag; this.icon = options.icon || ""; this.image = options.image || ""; this.closed = false; N.made.push(this) };
		N.prototype.close = function () { this.closed = true };
		N.prototype.image = "";
		N.permission = "granted";
		N.made = [];
		return N;`).Invoke()
	global.Get("Object").Call("defineProperty", global, "Notification",
		map[string]any{"value": fake, "configurable": true, "writable": true})
	made := func(i int) js.Value { return fake.Get("made").Index(i) }

	show := func(id string) {
		s.notify(&driver.MountItem{Kind: driver.ItemShowNotification, Payload: &driver.Notification{ID: id, Title: id}})
	}
	ended := func(what string, note js.Value) {
		t.Helper()
		if !note.Get("closed").Bool() || !note.Get("onclick").IsNull() || !note.Get("onclose").IsNull() {
			t.Errorf("%s: closed %v, onclick %v, onclose %v; want closed without handlers", what,
				note.Get("closed"), note.Get("onclick"), note.Get("onclose"))
		}
	}
	event := func(kind string) js.Value { return js.ValueOf(map[string]any{"type": kind}) }

	show("a")
	show("a")
	ended("replaced", made(0))
	if n := len(shownNotifications); n != 1 {
		t.Fatalf("%d shown after a replace, want 1", n)
	}
	made(1).Call("onclose", event("close")) // the user dismissed it
	ended("dismissed", made(1))
	show("b")
	s.notify(&driver.MountItem{Kind: driver.ItemCloseNotification, Value: "b"})
	ended("closed", made(2))
	show("c")
	show("d")
	s.notify(&driver.MountItem{Kind: driver.ItemCloseNotification})
	ended("closed with the rest", made(3))
	ended("closed with the rest", made(4))
	show("e")
	made(5).Call("onclick", event("click"))
	ended("clicked", made(5))

	// Icon and Image sources populate Notification.icon and Notification.image and revoke object URLs on close.
	if !notificationImageAvailable(global) {
		t.Fatal("notificationImageAvailable() = false with Notification.prototype.image present, want true")
	}
	s.notify(&driver.MountItem{Kind: driver.ItemShowNotification, Payload: &driver.Notification{
		ID: "img-uri", Title: "Ada",
		Icon:  driver.ImageSource{URI: "https://example.com/ada.png"},
		Image: driver.ImageSource{URI: "https://example.com/photo.jpg"},
	}})
	if got := made(6).Get("icon").String(); got != "https://example.com/ada.png" {
		t.Errorf("URI icon = %q, want https://example.com/ada.png", got)
	}
	if got := made(6).Get("image").String(); got != "https://example.com/photo.jpg" {
		t.Errorf("URI image = %q, want https://example.com/photo.jpg", got)
	}
	s.notify(&driver.MountItem{Kind: driver.ItemCloseNotification, Value: "img-uri"})

	pix := goimage.NewRGBA(goimage.Rect(0, 0, 2, 2))
	pix.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	s.notify(&driver.MountItem{Kind: driver.ItemShowNotification, Payload: &driver.Notification{
		ID: "img-pix", Title: "Pix",
		Icon:  driver.ImageSource{Pixels: pix},
		Image: driver.ImageSource{Pixels: pix},
	}})
	if got := made(7).Get("icon").String(); !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Errorf("Pixels icon = %q, want data:image/png;base64,...", got)
	}
	if got := made(7).Get("image").String(); !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Errorf("Pixels image = %q, want data:image/png;base64,...", got)
	}
	s.notify(&driver.MountItem{Kind: driver.ItemCloseNotification, Value: "img-pix"})

	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	s.notify(&driver.MountItem{Kind: driver.ItemShowNotification, Payload: &driver.Notification{
		ID: "img-data", Title: "Data",
		Icon:  driver.ImageSource{Data: pngHeader},
		Image: driver.ImageSource{Data: pngHeader},
	}})
	if got := made(8).Get("icon").String(); !strings.HasPrefix(got, "blob:") {
		t.Errorf("Data icon = %q, want blob:...", got)
	}
	if got := made(8).Get("image").String(); !strings.HasPrefix(got, "blob:") {
		t.Errorf("Data image = %q, want blob:...", got)
	}
	s.notify(&driver.MountItem{Kind: driver.ItemCloseNotification, Value: "img-data"})

	// When the browser's Notification has no image property, only Icon is passed.
	fake.Get("prototype").Delete("image")
	if notificationImageAvailable(global) {
		t.Fatal("notificationImageAvailable() = true without Notification.prototype.image, want false")
	}
	s.notify(&driver.MountItem{Kind: driver.ItemShowNotification, Payload: &driver.Notification{
		ID: "no-img", Title: "NoImg",
		Icon:  driver.ImageSource{URI: "https://example.com/ada.png"},
		Image: driver.ImageSource{URI: "https://example.com/photo.jpg"},
	}})
	if got := made(9).Get("icon").String(); got != "https://example.com/ada.png" {
		t.Errorf("icon without image support = %q, want https://example.com/ada.png", got)
	}
	if got := made(9).Get("image").String(); got != "" {
		t.Errorf("image without image support = %q, want empty", got)
	}
	s.notify(&driver.MountItem{Kind: driver.ItemCloseNotification, Value: "no-img"})

	if n := len(shownNotifications); n != 0 {
		t.Errorf("%d shown at the end, want 0", n)
	}
}
