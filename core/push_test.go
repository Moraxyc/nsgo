package core_test

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPushNeedsAHostAndAHandler(t *testing.T) {
	t.Cleanup(func() { core.OnPush(nil) })
	core.OnPush(nil)
	if core.PushSupported() {
		t.Error("PushSupported is true without a host")
	}
	if _, err := core.PushDistributors(); !errors.Is(err, core.ErrPushUnavailable) {
		t.Errorf("distributors without a host: %v", err)
	}
	if _, err := core.PushRegistrations(); !errors.Is(err, core.ErrPushUnavailable) {
		t.Errorf("registrations without a host: %v", err)
	}
	if err := core.RegisterPush("io.heckel.ntfy", "alice", ""); !errors.Is(err, core.ErrPushUnavailable) {
		t.Errorf("register without a host: %v", err)
	}
	if err := core.UnregisterPush("alice"); !errors.Is(err, core.ErrPushUnavailable) {
		t.Errorf("unregister without a host: %v", err)
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return core.View{} }, nsgotest.Push())
	if !core.PushSupported() {
		t.Error("PushSupported is false with nsgotest.Push")
	}
	if err := core.RegisterPush("io.heckel.ntfy", "alice", ""); !errors.Is(err, core.ErrNoPushHandler) {
		t.Errorf("register without a handler: %v", err)
	}
	if err := app.DeliverPush(t.Context(), core.PushEvent{Kind: core.PushMessage, Instance: "alice"}); !errors.Is(err, core.ErrNoPushHandler) {
		t.Errorf("deliver without a handler: %v", err)
	}
	core.OnPush(func(*core.PushRun) error { return nil })
	if core.RegisterPush("", "alice", "") == nil || core.RegisterPush("io.heckel.ntfy", "", "") == nil {
		t.Error("registered without a distributor or an instance")
	}
	if got := app.PushRegistrations(); len(got) != 0 {
		t.Errorf("refused registrations were made: %v", got)
	}
}

func TestPushRegistersAndDelivers(t *testing.T) {
	t.Cleanup(func() { core.OnPush(nil) })
	ntfy := core.PushDistributor{ID: "io.heckel.ntfy", Name: "ntfy"}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return core.View{} }, nsgotest.Push(ntfy))
	app.NotificationPermission = core.NotificationsGranted
	if found, err := core.PushDistributors(); err != nil || !slices.Equal(found, []core.PushDistributor{ntfy}) {
		t.Fatalf("distributors %v: %v", found, err)
	}

	failed := errors.New("homeserver unreachable")
	var heard []core.PushEvent
	core.OnPush(func(r *core.PushRun) error {
		heard = append(heard, r.Events...)
		for _, e := range r.Events {
			switch e.Kind {
			case core.PushMessage:
				if _, err := r.Notify(core.Notification{ID: e.Instance, Title: string(e.Message)}); err != nil {
					return err
				}
			case core.PushUnregistered:
				if err := r.CloseNotification(e.Instance); err != nil {
					return err
				}
			case core.PushFailed:
				return failed
			}
		}
		return nil
	})

	// The description's 100th byte falls inside the last letter, which is left out whole.
	if err := core.RegisterPush(ntfy.ID, "alice", strings.Repeat("a", 99)+"é"); err != nil {
		t.Fatal(err)
	}
	want := map[string]nsgotest.PushRegistration{"alice": {Distributor: ntfy.ID, Description: strings.Repeat("a", 99)}}
	if got := app.PushRegistrations(); !maps.Equal(got, want) {
		t.Errorf("registrations %v, want %v", got, want)
	}
	if regs, err := core.PushRegistrations(); err != nil || !slices.Equal(regs, []core.PushRegistration{{Instance: "alice", Distributor: ntfy.ID, Active: false}}) {
		t.Errorf("PushRegistrations before registered = %+v, %v", regs, err)
	}

	events := []core.PushEvent{
		{Kind: core.PushRegistered, Instance: "alice", Endpoint: "https://ntfy.sh/up1"},
		{Kind: core.PushMessage, Instance: "alice", Message: []byte("hello")},
	}
	if err := app.DeliverPush(t.Context(), events...); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(heard, events) {
		t.Errorf("heard %+v, want %+v", heard, events)
	}
	if regs, err := core.PushRegistrations(); err != nil || !slices.Equal(regs, []core.PushRegistration{{Instance: "alice", Distributor: ntfy.ID, Active: true}}) {
		t.Errorf("PushRegistrations after registered = %+v, %v", regs, err)
	}
	if len(app.Notifications) != 1 || app.Notifications[0].ID != "alice" || app.Notifications[0].Title != "hello" {
		t.Errorf("notifications %+v", app.Notifications)
	}
	if err := app.DeliverPush(t.Context(), core.PushEvent{Kind: core.PushUnregistered, Instance: "alice"}); err != nil || len(app.Notifications) != 0 {
		t.Errorf("after CloseNotification: %v, notifications %+v", err, app.Notifications)
	}
	if err := app.DeliverPush(t.Context(), core.PushEvent{Kind: core.PushFailed, Instance: "alice", Failure: core.PushFailureAction}); !errors.Is(err, failed) {
		t.Errorf("the handler's error arrived as %v", err)
	}
	if last := heard[len(heard)-1]; last.Failure != core.PushFailureAction {
		t.Errorf("the failure arrived as %+v", last)
	}

	if err := core.UnregisterPush("alice"); err != nil || len(app.PushRegistrations()) != 0 {
		t.Errorf("unregistered: %v, registrations %v", err, app.PushRegistrations())
	}
}
