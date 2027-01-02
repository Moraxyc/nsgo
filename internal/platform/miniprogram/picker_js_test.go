//go:build js && wasm

package miniprogram

import (
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The platform's pickers take a count, at most the 100 chooseMessageFile allows, which a pick without a limit asks for.
func TestPickersTakeTheHostsCount(t *testing.T) {
	var asked int
	api := js.Global().Get("Object").New()
	fn := js.FuncOf(func(_ js.Value, args []js.Value) any { asked = args[0].Get("count").Int(); return nil })
	defer fn.Release()
	api.Set("chooseMedia", fn)
	api.Set("chooseMessageFile", fn)
	s := &surface{api: api}
	for limit, want := range map[int]int{0: 100, 1: 1, 9: 9, 150: 100} {
		for name, pick := range map[string]func(){
			"files":  func() { s.pickFiles(driver.FilesRequest{Limit: limit}, 1) },
			"media":  func() { s.pickMedia(driver.MediaRequest{Limit: limit}, 1) },
			"images": func() { s.pickImages(driver.PickRequest{Limit: limit}, 1, "album") },
		} {
			asked = 0
			pick()
			if asked != want {
				t.Errorf("%s with a limit of %d asked for %d, want %d", name, limit, asked, want)
			}
		}
	}
}
