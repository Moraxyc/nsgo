//go:build js && wasm && nsgotest

package harmonyos

import (
	"slices"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestChoosePopupReportsAndClosesTheHostsMenu checks that the test surface chooses from the menu the host shows as a tap does, and leaves reporting its closing to the host.
func TestChoosePopupReportsAndClosesTheHostsMenu(t *testing.T) {
	var got []uint32
	var shown []string
	bridge := js.Global().Get("Object").New()
	s := &surface{bridge: bridge, dispatchFn: func(ev driver.Event) { got = append(got, ev.Count) }}
	m := &mounter{s: s, views: map[driver.NodeID]*view{}}
	s.m = m
	popupmenu := js.FuncOf(func(_ js.Value, args []js.Value) any {
		shown = append(shown, args[0].String())
		if args[0].String() == "" && m.popup != 0 {
			s.event([]js.Value{js.ValueOf("menuclosed"), js.ValueOf(int(m.popup))})
		}
		return nil
	})
	defer popupmenu.Release()
	bridge.Set("popupmenu", popupmenu)
	ts := &testSurface{s: s}
	if err := ts.ChoosePopup(7); err == nil {
		t.Fatal("chose from no menu")
	}
	if err := ts.ChoosePopup(0); err != nil {
		t.Fatalf("closing no menu: %v", err)
	}
	for _, c := range []struct {
		choose uint32
		want   []uint32
	}{{7, []uint32{7, 6}}, {0, []uint32{6}}} {
		got = nil
		it := driver.NewPopupMenuItem(6, driver.Bounds{}, []driver.MenuEntry{{ID: 7, Label: "Name"}})
		m.item(&driver.MountBatch{}, &it)
		if err := ts.ChoosePopup(c.choose); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, c.want) || shown[len(shown)-1] != "" || m.popup != 0 {
			t.Fatalf("choosing %d reported %v with %q last shown, want %v and nothing", c.choose, got, shown[len(shown)-1], c.want)
		}
	}
}
