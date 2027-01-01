//go:build js && wasm

package harmonyos

import (
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestSensorsAnswerUnavailable feeds every sensor command through the mounter: no kit backs them here, so each answers at once rather than leaving a permission check or a stream waiting, and a stop needs no answer.
func TestSensorsAnswerUnavailable(t *testing.T) {
	var got []driver.Event
	m := &mounter{s: &surface{dispatchFn: func(ev driver.Event) { got = append(got, ev) }}, views: map[driver.NodeID]*view{}}
	commands := []driver.SensorCommand{
		driver.SensorReadPermission, driver.SensorRequestPermission, driver.SensorLocate,
		driver.SensorWatchLocation, driver.SensorWatchMotion, driver.SensorStop,
		driver.SensorWatchSteps, driver.SensorWatchActivity, driver.SensorWatchPressure,
		driver.SensorWatchGeofences, driver.SensorRequestPreciseLocation, driver.SensorWatchBackgroundMotion,
	}
	for i, c := range commands {
		got = nil
		id := uint32(10 + i)
		m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemSensor, Count: id,
			Payload: &driver.SensorRequest{Command: c, Kind: driver.SensorLocation, Generation: 7}})
		if c == driver.SensorStop {
			if len(got) != 0 {
				t.Errorf("stop dispatched %v, want nothing", got)
			}
			continue
		}
		if len(got) != 1 || got[0].Kind != driver.EventSensor || got[0].Count != id {
			t.Fatalf("command %d dispatched %v, want one EventSensor for %d", c, got, id)
		}
		r, _ := got[0].Data.(*driver.SensorReport)
		if r == nil || r.Generation != 7 || !r.End {
			t.Fatalf("command %d reported %+v, want the generation's end", c, r)
		}
		if c <= driver.SensorRequestPermission {
			if r.Grant == nil || r.Grant.Authorization != driver.SensorUnavailable || r.Error != "" {
				t.Errorf("permission command %d reported %+v, want an unavailable grant", c, r)
			}
		} else if r.Error != "unavailable" || r.Grant != nil {
			t.Errorf("command %d reported %+v, want unavailable", c, r)
		}
	}
}

// TestAuthSessionAnswersUnavailable feeds an auth session through the mounter: its start ends unavailable at once, and an open or a cancel of a session that never started needs no answer.
func TestAuthSessionAnswersUnavailable(t *testing.T) {
	var got []driver.Event
	m := &mounter{s: &surface{dispatchFn: func(ev driver.Event) { got = append(got, ev) }}, views: map[driver.NodeID]*view{}}
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemAuthSession, Count: 3,
		Payload: &driver.AuthRequest{Command: driver.AuthStart, Scheme: "com.example.app", Path: "/callback"}})
	if len(got) != 1 || got[0].Kind != driver.EventAuthSession || got[0].Count != 3 {
		t.Fatalf("start dispatched %v, want one EventAuthSession for 3", got)
	}
	if a, _ := got[0].Data.(*driver.AuthEvent); a == nil || a.Phase != driver.AuthEnded || a.Error != driver.AuthUnavailable {
		t.Fatalf("start reported %+v, want it ended unavailable", got[0].Data)
	}
	got = nil
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemAuthSession, Count: 3,
		Payload: &driver.AuthRequest{Command: driver.AuthOpen, URL: "https://example.com/authorize"}})
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemAuthSession, Count: 3,
		Payload: &driver.AuthRequest{Command: driver.AuthCancel}})
	if len(got) != 0 {
		t.Errorf("open and cancel dispatched %v, want nothing", got)
	}
}

// TestPopupMenuClosesAtOnce feeds a popup menu through the mounter: HarmonyOS reads as Android, so the core sends one for base.MenuButton, and with no menu to show it must close at once or its closed callback never runs.
func TestPopupMenuClosesAtOnce(t *testing.T) {
	var got []driver.Event
	m := &mounter{s: &surface{dispatchFn: func(ev driver.Event) { got = append(got, ev) }}, views: map[driver.NodeID]*view{}}
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemPopupMenu, Count: 5})
	if len(got) != 1 || got[0].Kind != driver.EventMenuClosed || got[0].Count != 5 {
		t.Fatalf("popup menu dispatched %v, want one EventMenuClosed for 5", got)
	}
}

// TestSetClipboardReportsWriteResult exercises ItemSetClipboard across the bridge: written and refused pasteboard.setData completions, fire-and-forget writes (Count == 0), and missing clipset bridge fallback.
func TestSetClipboardReportsWriteResult(t *testing.T) {
	var got []driver.Event
	bridge := js.Global().Get("Object").New()
	s := &surface{bridge: bridge, dispatchFn: func(ev driver.Event) { got = append(got, ev) }}
	m := &mounter{s: s, views: map[driver.NodeID]*view{}}

	// Missing clipset bridge answers Count != 0 with failure instead of hanging.
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemSetClipboard, Count: 9, Value: "offline"})
	if len(got) != 1 || got[0].Kind != driver.EventClipboard || got[0].Count != 9 || got[0].Data.(driver.ClipboardResult).Err == nil {
		t.Fatalf("missing bridge dispatched %+v, want failed EventClipboard for 9", got)
	}

	var calls []struct {
		text string
		id   int
		html string
	}
	clipset := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 3 {
			t.Errorf("clipset received %d args, want 3", len(args))
			return nil
		}
		text, id, html := args[0].String(), args[1].Int(), args[2].String()
		calls = append(calls, struct {
			text string
			id   int
			html string
		}{text: text, id: id, html: html})
		if id > 0 {
			if text == "refuse" {
				s.event([]js.Value{js.ValueOf("clip"), js.ValueOf(id), js.ValueOf(2), js.ValueOf(0), js.ValueOf("pasteboard refused")})
			} else {
				s.event([]js.Value{js.ValueOf("clip"), js.ValueOf(id), js.ValueOf(2), js.ValueOf(1), js.ValueOf("")})
			}
		}
		return nil
	})
	defer clipset.Release()
	bridge.Set("clipset", clipset)

	got = nil
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemSetClipboard, Value: "silent"})
	if len(calls) != 1 || calls[0].text != "silent" || calls[0].id != 0 || calls[0].html != "" || len(got) != 0 {
		t.Fatalf("silent write: calls=%+v got=%+v", calls, got)
	}

	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemSetClipboard, Count: 11, Value: "written"})
	if len(got) != 1 || got[0].Kind != driver.EventClipboard || got[0].Count != 11 || got[0].Data.(driver.ClipboardResult).Err != nil {
		t.Fatalf("written dispatched %+v, want nil Err", got)
	}
	if calls[len(calls)-1].html != "" {
		t.Fatalf("plain write forwarded html %q, want empty", calls[len(calls)-1].html)
	}

	got = nil
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemSetClipboard, Count: 12, Value: "refuse"})
	if len(got) != 1 || got[0].Kind != driver.EventClipboard || got[0].Count != 12 {
		t.Fatalf("refused dispatched %+v, want EventClipboard for 12", got)
	}
	if err := got[0].Data.(driver.ClipboardResult).Err; err == nil || err.Error() != "pasteboard refused" {
		t.Fatalf("refused err = %v, want pasteboard refused", err)
	}

	// HTML payload rides alongside plain text, while m.clipboard keeps the plain text mirror.
	got = nil
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemSetClipboard, Value: "Hello", Payload: "<b>Hello</b>"})
	if last := calls[len(calls)-1]; last.text != "Hello" || last.id != 0 || last.html != "<b>Hello</b>" || len(got) != 0 {
		t.Fatalf("silent html write: last=%+v got=%+v", last, got)
	}
	if m.clipboard != "Hello" {
		t.Fatalf("m.clipboard = %q, want plain text %q", m.clipboard, "Hello")
	}

	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemSetClipboard, Count: 13, Value: "Rich", Payload: "<p><em>Rich</em></p>"})
	if last := calls[len(calls)-1]; last.text != "Rich" || last.id != 13 || last.html != "<p><em>Rich</em></p>" {
		t.Fatalf("answered html write: last=%+v", last)
	}
	if len(got) != 1 || got[0].Kind != driver.EventClipboard || got[0].Count != 13 || got[0].Data.(driver.ClipboardResult).Err != nil {
		t.Fatalf("answered html write dispatched %+v, want nil Err", got)
	}
	if m.clipboard != "Rich" {
		t.Fatalf("m.clipboard = %q, want plain text %q", m.clipboard, "Rich")
	}
}
