package nsgotest_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestRemovableStorageHeadlessAttachDetach(t *testing.T) {
	var changes []core.RemovableStorageChange
	initial := core.RemovableStorage{
		Supported: true,
		Volumes: []core.RemovableStorageVolume{
			{ID: "sd-1", Name: "SD Card", Path: "/Volumes/SD"},
		},
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.OnRemovableStorageChange(func(ch core.RemovableStorageChange) {
			changes = append(changes, ch)
		})
		return core.Text{
			TestID: "status",
			ContentFunc: func() string {
				st := cx.Env().RemovableStorage()
				return fmt.Sprintf("supported=%t present=%t count=%d", st.Supported, st.Present(), len(st.Volumes))
			},
		}
	}, nsgotest.RemovableStorage(initial))

	if got := app.Find("id:status").Text; got != "supported=true present=true count=1" {
		t.Fatalf("initial status = %q", got)
	}
	if len(changes) != 0 {
		t.Fatalf("initial registration fired changes: %+v", changes)
	}

	usb := core.RemovableStorageVolume{ID: "usb-1", Name: "USB Drive", Path: "/Volumes/USB", ReadOnly: true}
	app.AttachRemovableStorage(usb)
	if got := app.Find("id:status").Text; got != "supported=true present=true count=2" {
		t.Fatalf("after attach status = %q", got)
	}
	if len(changes) != 1 || !slices.Equal(changes[0].Attached, []core.RemovableStorageVolume{usb}) || len(changes[0].Detached) != 0 {
		t.Fatalf("after attach changes = %+v", changes)
	}

	app.DetachRemovableStorage("sd-1")
	if got := app.Find("id:status").Text; got != "supported=true present=true count=1" {
		t.Fatalf("after detach sd-1 status = %q", got)
	}
	if len(changes) != 2 || len(changes[1].Attached) != 0 || len(changes[1].Detached) != 1 || changes[1].Detached[0].ID != "sd-1" {
		t.Fatalf("after detach sd-1 changes = %+v", changes)
	}

	app.DetachRemovableStorage("usb-1")
	if got := app.Find("id:status").Text; got != "supported=true present=false count=0" {
		t.Fatalf("after detach usb-1 status = %q", got)
	}
	if len(changes) != 3 || changes[2].Storage.Present() || len(changes[2].Detached) != 1 || changes[2].Detached[0].ID != "usb-1" {
		t.Fatalf("after detach usb-1 changes = %+v", changes)
	}
}

func TestRemovableStorageScopeUnsubscribesOnUnmount(t *testing.T) {
	var show *core.Signal[bool]
	events := 0

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		show = core.NewSignal(cx, true)
		return core.Show{
			When: show.Get,
			Then: func(sub *core.Scope) core.Node {
				sub.OnRemovableStorageChange(func(core.RemovableStorageChange) {
					events++
				})
				return core.Text{Content: "watching"}
			},
		}
	}, nsgotest.RemovableStorage(core.RemovableStorage{Supported: true}))

	app.AttachRemovableStorage(core.RemovableStorageVolume{ID: "u1", Name: "Flash", Path: "/Volumes/Flash"})
	if events != 1 {
		t.Fatalf("events while mounted = %d, want 1", events)
	}

	app.Post(func() { show.Set(false) })
	app.Settle()
	app.DetachRemovableStorage("u1")
	if events != 1 {
		t.Fatalf("events after unmount = %d, want 1", events)
	}
}
