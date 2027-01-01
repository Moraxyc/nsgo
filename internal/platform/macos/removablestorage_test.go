//go:build darwin && !ios

package macos

import (
	"slices"
	"sync"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestIsRemovableMacVolume(t *testing.T) {
	cases := []struct {
		name        string
		path        string
		isLocal     bool
		hasLocal    bool
		isRemovable bool
		isEjectable bool
		isInternal  bool
		hasInternal bool
		want        bool
	}{
		{"root volume", "/", true, true, true, true, false, true, false},
		{"empty path", "", true, true, true, true, false, true, false},
		{"internal disk", "/System/Volumes/Data", true, true, false, false, true, true, false},
		{"network share", "/Volumes/NAS", false, true, true, true, false, true, false},
		{"usb flash drive", "/Volumes/USB", true, true, true, true, false, true, true},
		{"external usb ssd", "/Volumes/SamsungT7", true, true, false, false, false, true, true},
		{"ejectable media", "/Volumes/SDCARD", true, true, false, true, true, true, true},
	}
	for _, tc := range cases {
		if got := isRemovableMacVolume(tc.path, tc.isLocal, tc.hasLocal, tc.isRemovable, tc.isEjectable, tc.isInternal, tc.hasInternal); got != tc.want {
			t.Errorf("%s: got %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestReadRemovableStorageReturnsSupportedSnapshot(t *testing.T) {
	snap := readRemovableStorage()
	if !snap.Supported {
		t.Fatal("readRemovableStorage().Supported = false, want true on macOS")
	}
	for _, v := range snap.Volumes {
		if v.Path == "/" || v.Path == "" {
			t.Errorf("unexpected volume path in snapshot: %+v", v)
		}
		if v.ID == "" {
			t.Errorf("volume lacks ID: %+v", v)
		}
	}
}

func TestWatchMacRemovableStorageFollowsWorkspaceNotificationsAndCleansUp(t *testing.T) {
	onMain(func() {
		loadAppKit()
		apple.WithPool(func() {
			ws := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace"))
			if ws == 0 {
				t.Skip("NSWorkspace unavailable")
			}
			center := ws.Send(sel("notificationCenter"))
			if center == 0 {
				t.Skip("NSWorkspace notificationCenter unavailable")
			}

			var (
				mu      sync.Mutex
				current = driver.RemovableStorage{Supported: true}
				events  []driver.RemovableStorage
			)
			read := func() driver.RemovableStorage {
				mu.Lock()
				defer mu.Unlock()
				return current.Clone()
			}

			initial, stop := watchMacRemovableStorage(read, func(s driver.RemovableStorage) {
				mu.Lock()
				events = append(events, s)
				mu.Unlock()
			})
			if !initial.Supported || initial.Present() {
				t.Fatalf("initial = %+v, want supported empty", initial)
			}

			post := func(name string) {
				center.Send(sel("postNotificationName:object:"), apple.Global(appKitPath, name), ws)
				loop := objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop"))
				until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.02)
				loop.Send(sel("runUntilDate:"), until)
			}

			vol := driver.RemovableStorageVolume{ID: "vol-1", Name: "BACKUP", Path: "/Volumes/BACKUP"}
			mu.Lock()
			current = driver.RemovableStorage{Supported: true, Volumes: []driver.RemovableStorageVolume{vol}}
			mu.Unlock()
			post("NSWorkspaceDidMountNotification")

			// Duplicate mount notification with unchanged state should not re-emit.
			post("NSWorkspaceDidMountNotification")

			renamed := driver.RemovableStorageVolume{ID: "vol-1", Name: "ARCHIVE", Path: "/Volumes/ARCHIVE"}
			mu.Lock()
			current = driver.RemovableStorage{Supported: true, Volumes: []driver.RemovableStorageVolume{renamed}}
			mu.Unlock()
			post("NSWorkspaceDidRenameVolumeNotification")

			mu.Lock()
			current = driver.RemovableStorage{Supported: true}
			mu.Unlock()
			post("NSWorkspaceDidUnmountNotification")

			stop()
			// Calling stop twice is safe and further notifications are not delivered.
			stop()
			mu.Lock()
			current = driver.RemovableStorage{Supported: true, Volumes: []driver.RemovableStorageVolume{vol}}
			mu.Unlock()
			post("NSWorkspaceDidMountNotification")

			mu.Lock()
			got := slices.Clone(events)
			mu.Unlock()
			if len(got) != 3 {
				t.Fatalf("got %d events (%+v), want 3", len(got), got)
			}
			if !slices.Equal(got[0].Volumes, []driver.RemovableStorageVolume{vol}) {
				t.Fatalf("event[0] = %+v, want mount of %+v", got[0], vol)
			}
			if !slices.Equal(got[1].Volumes, []driver.RemovableStorageVolume{renamed}) {
				t.Fatalf("event[1] = %+v, want rename to %+v", got[1], renamed)
			}
			if got[2].Present() {
				t.Fatalf("event[2] = %+v, want empty after unmount", got[2])
			}
		})
	})
}
