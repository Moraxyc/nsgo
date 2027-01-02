//go:build windows && !nsgo_steam && !nsgo_noupdates

package windows

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

// The largest image of an executable's icon is read from its resources, and nothing from one without an icon.
func TestModuleIconIsTheLargestImage(t *testing.T) {
	source, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "where.exe"))
	if err != nil {
		t.Fatal(err)
	}
	// The icons are only told apart here, so they need no pixels.
	small, large := []byte("\x89PNG\r\n\x1a\nsmall"), []byte("\x89PNG\r\n\x1a\nlarge")
	group := []byte{0, 0, 1, 0, 2, 0}
	for i, icon := range []struct {
		side byte
		data []byte
	}{{64, small}, {0, large}} {
		group = append(group, icon.side, icon.side, 0, 0, 1, 0, 32, 0)
		group = binary.LittleEndian.AppendUint32(group, uint32(len(icon.data)))
		group = binary.LittleEndian.AppendUint16(group, uint16(i+1))
	}

	// module is where.exe with resources, by type and ID, in place of its own.
	module := func(resources map[[2]uintptr][]byte) uintptr {
		t.Helper()
		path := filepath.Join(t.TempDir(), "app.exe")
		if err := os.WriteFile(path, source, 0o755); err != nil {
			t.Fatal(err)
		}
		const deleteExisting, neutral = 1, 0
		update, _, err := kernel32.NewProc("BeginUpdateResourceW").Call(uintptr(unsafe.Pointer(wide(path))), deleteExisting)
		if update == 0 {
			t.Fatal(err)
		}
		for key, data := range resources {
			if r, _, err := kernel32.NewProc("UpdateResourceW").Call(update, key[0], key[1], neutral, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data))); r == 0 {
				t.Fatal(err)
			}
		}
		if r, _, err := kernel32.NewProc("EndUpdateResourceW").Call(update, 0); r == 0 {
			t.Fatal(err)
		}
		const asDatafile = 2 // LOAD_LIBRARY_AS_DATAFILE
		h, _, err := kernel32.NewProc("LoadLibraryExW").Call(uintptr(unsafe.Pointer(wide(path))), 0, asDatafile)
		if h == 0 {
			t.Fatal(err)
		}
		t.Cleanup(func() { kernel32.NewProc("FreeLibrary").Call(h) })
		return h
	}
	if got := moduleIcon(module(map[[2]uintptr][]byte{{rtGroupIcon, appIconGroup}: group, {rtIcon, 1}: small, {rtIcon, 2}: large})); string(got) != string(large) {
		t.Errorf("icon = %q, want the image of 256 pixels", got)
	}
	if got := moduleIcon(module(map[[2]uintptr][]byte{{24, 1}: []byte("<assembly/>")})); got != nil {
		t.Errorf("an executable without an icon gave %q", got)
	}
	if got := moduleIcon(module(map[[2]uintptr][]byte{{rtGroupIcon, appIconGroup}: group, {rtIcon, 1}: small, {rtIcon, 2}: []byte("a bitmap")})); got != nil {
		t.Errorf("an icon in another format gave %q", got)
	}
}
