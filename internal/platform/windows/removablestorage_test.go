//go:build windows

package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestCollectWindowsRemovableDrives(t *testing.T) {
	// C: fixed, E: removable ready, F: removable empty card slot, G: removable read-only without label.
	mask := uint32(1<<('C'-'A') | 1<<('E'-'A') | 1<<('F'-'A') | 1<<('G'-'A'))
	got := collectWindowsRemovableDrives(mask, func(root string) winDriveInfo {
		switch root {
		case `C:\`:
			return winDriveInfo{driveType: 3, name: "OS", serial: 0x1111, ready: true}
		case `E:\`:
			return winDriveInfo{driveType: driveRemovable, name: "BACKUP", serial: 0xABCD1234, ready: true}
		case `F:\`:
			return winDriveInfo{driveType: driveRemovable, ready: false}
		case `G:\`:
			return winDriveInfo{driveType: driveRemovable, name: "", serial: 0, flags: fileReadOnlyVolume, ready: true}
		default:
			return winDriveInfo{}
		}
	})
	want := driver.RemovableStorage{
		Supported: true,
		Volumes: []driver.RemovableStorageVolume{
			{ID: `win:abcd1234:E:\`, Name: "BACKUP", Path: `E:\`, ReadOnly: false},
			{ID: `G:\`, Name: "G:", Path: `G:\`, ReadOnly: true},
		},
	}.Normalize()
	if !got.Equal(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
