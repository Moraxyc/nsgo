//go:build js && wasm

package miniprogram

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type alertChanHost struct {
	fakeHost
	ch chan driver.Event
}

func (h *alertChanHost) dispatch(ev driver.Event) {
	h.ch <- ev
}

func TestMiniProgramAlertInputWasmBridge(t *testing.T) {
	await := func(t *testing.T, ch <-chan driver.Event) driver.Event {
		t.Helper()
		select {
		case ev := <-ch:
			return ev
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for EventAlert")
			return driver.Event{}
		}
	}

	newSurface := func(api js.Value) (*surface, <-chan driver.Event) {
		h := &alertChanHost{ch: make(chan driver.Event, 4)}
		m := newMounter(h)
		return &surface{api: api, m: m}, h.ch
	}

	t.Run("editable-modal-returns-typed-text", func(t *testing.T) {
		api := js.Global().Get("Object").New()
		var gotEditable bool
		var gotContent, gotPlaceholder string
		fn := js.FuncOf(func(_ js.Value, args []js.Value) any {
			opts := args[0]
			gotEditable = opts.Get("editable").Bool()
			gotContent = opts.Get("content").String()
			gotPlaceholder = opts.Get("placeholderText").String()
			opts.Get("success").Invoke(map[string]any{"confirm": true, "cancel": false, "content": "Holiday"})
			return nil
		})
		defer fn.Release()
		api.Set("showModal", fn)

		s, ch := newSurface(api)
		cfg := &driver.AlertConfig{
			ID:      10,
			Title:   "Rename",
			Input:   &driver.AlertInput{Value: "Trip", Placeholder: "Name"},
			Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Save"}},
		}
		s.m.alerts[cfg.ID] = cfg
		s.alert(cfg)

		ev := await(t, ch)
		if !gotEditable || gotContent != "Trip" || gotPlaceholder != "Name" {
			t.Fatalf("showModal opts = (editable=%v, content=%q, placeholder=%q)", gotEditable, gotContent, gotPlaceholder)
		}
		if ev.Kind != driver.EventAlert || ev.Count != 10 || ev.Index != 1 || ev.Text != "Holiday" || !ev.Finished {
			t.Fatalf("event = %+v, want alert 10 index 1 text=Holiday finished=true", ev)
		}
	})

	t.Run("required-reprompts-until-non-empty", func(t *testing.T) {
		api := js.Global().Get("Object").New()
		calls := 0
		fn := js.FuncOf(func(_ js.Value, args []js.Value) any {
			calls++
			opts := args[0]
			if calls == 1 {
				// Confirm with empty text must re-prompt while Required is set.
				opts.Get("success").Invoke(map[string]any{"confirm": true, "cancel": false, "content": ""})
				return nil
			}
			opts.Get("success").Invoke(map[string]any{"confirm": true, "cancel": false, "content": "Filled"})
			return nil
		})
		defer fn.Release()
		api.Set("showModal", fn)

		s, ch := newSurface(api)
		cfg := &driver.AlertConfig{
			ID:      11,
			Title:   "Rename",
			Input:   &driver.AlertInput{Placeholder: "Name", Required: true},
			Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Save"}},
		}
		s.m.alerts[cfg.ID] = cfg
		s.alert(cfg)

		ev := await(t, ch)
		if calls != 2 {
			t.Fatalf("showModal calls = %d, want 2", calls)
		}
		if ev.Count != 11 || ev.Index != 1 || ev.Text != "Filled" || !ev.Finished {
			t.Fatalf("event = %+v, want alert 11 index 1 text=Filled finished=true", ev)
		}
	})

	t.Run("host-without-editable-answers-unfinished", func(t *testing.T) {
		api := js.Global().Get("Object").New()
		fn := js.FuncOf(func(_ js.Value, args []js.Value) any {
			// Older host ignores editable and returns no content string.
			args[0].Get("success").Invoke(map[string]any{"confirm": true, "cancel": false})
			return nil
		})
		defer fn.Release()
		api.Set("showModal", fn)

		s, ch := newSurface(api)
		cfg := &driver.AlertConfig{
			ID:      12,
			Title:   "Rename",
			Input:   &driver.AlertInput{Value: "Trip", Required: true},
			Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Save"}},
		}
		s.m.alerts[cfg.ID] = cfg
		s.alert(cfg)

		ev := await(t, ch)
		if ev.Count != 12 || ev.Index != 1 || ev.Text != "" || ev.Finished {
			t.Fatalf("event = %+v, want alert 12 index 1 text=\"\" finished=false", ev)
		}
	})

	t.Run("secure-input-omits-editable-and-answers-unfinished", func(t *testing.T) {
		api := js.Global().Get("Object").New()
		hasEditable := true
		fn := js.FuncOf(func(_ js.Value, args []js.Value) any {
			opts := args[0]
			hasEditable = !opts.Get("editable").IsUndefined()
			opts.Get("success").Invoke(map[string]any{"confirm": true, "cancel": false})
			return nil
		})
		defer fn.Release()
		api.Set("showModal", fn)

		s, ch := newSurface(api)
		cfg := &driver.AlertConfig{
			ID:      13,
			Title:   "Unlock",
			Input:   &driver.AlertInput{Value: "hunter2", Placeholder: "Password", Required: true, Secure: true},
			Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Unlock"}},
		}
		s.m.alerts[cfg.ID] = cfg
		s.alert(cfg)

		ev := await(t, ch)
		if hasEditable {
			t.Fatal("secure alert set editable option on showModal")
		}
		if ev.Count != 13 || ev.Index != 1 || ev.Text != "" || ev.Finished {
			t.Fatalf("event = %+v, want alert 13 index 1 text=\"\" finished=false", ev)
		}
	})
}
