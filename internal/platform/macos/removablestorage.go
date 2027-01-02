//go:build darwin && !ios

package macos

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

const foundationFrameworkPath = "/System/Library/Frameworks/Foundation.framework/Foundation"

var (
	macVolumeKeysOnce sync.Once
	macVolumeKeysVal  macVolumeKeys
)

type macVolumeKeys struct {
	local         objc.ID
	removable     objc.ID
	ejectable     objc.ID
	internal      objc.ID
	name          objc.ID
	localizedName objc.ID
	uuid          objc.ID
	readOnly      objc.ID
}

func loadMacVolumeKeys() macVolumeKeys {
	macVolumeKeysOnce.Do(func() {
		macVolumeKeysVal = macVolumeKeys{
			local:         apple.Global(foundationFrameworkPath, "NSURLVolumeIsLocalKey"),
			removable:     apple.Global(foundationFrameworkPath, "NSURLVolumeIsRemovableKey"),
			ejectable:     apple.Global(foundationFrameworkPath, "NSURLVolumeIsEjectableKey"),
			internal:      apple.Global(foundationFrameworkPath, "NSURLVolumeIsInternalKey"),
			name:          apple.Global(foundationFrameworkPath, "NSURLVolumeNameKey"),
			localizedName: apple.Global(foundationFrameworkPath, "NSURLVolumeLocalizedNameKey"),
			uuid:          apple.Global(foundationFrameworkPath, "NSURLVolumeUUIDStringKey"),
			readOnly:      apple.Global(foundationFrameworkPath, "NSURLVolumeIsReadOnlyKey"),
		}
	})
	return macVolumeKeysVal
}

// isRemovableMacVolume decides whether a mounted macOS volume is a local
// removable or external mass-storage volume rather than an internal system
// volume or a network mount.
func isRemovableMacVolume(path string, isLocal, hasLocal, isRemovable, isEjectable, isInternal, hasInternal bool) bool {
	if path == "" || path == "/" {
		return false
	}
	if hasLocal && !isLocal {
		return false
	}
	return isRemovable || isEjectable || (hasInternal && !isInternal)
}

func nsDictBool(dict, key objc.ID) (bool, bool) {
	if dict == 0 || key == 0 {
		return false, false
	}
	v := dict.Send(sel("objectForKey:"), key)
	if v == 0 {
		return false, false
	}
	return objc.Send[bool](v, sel("boolValue")), true
}

func nsDictString(dict, key objc.ID) string {
	if dict == 0 || key == 0 {
		return ""
	}
	v := dict.Send(sel("objectForKey:"), key)
	if v == 0 {
		return ""
	}
	return apple.GoString(v)
}

// readRemovableStorage enumerates currently mounted local removable or
// external volumes through NSFileManager without requiring elevated access.
func readRemovableStorage() driver.RemovableStorage {
	loadAppKit()
	var volumes []driver.RemovableStorageVolume
	apple.WithPool(func() {
		keys := loadMacVolumeKeys()
		rawKeys := make([]objc.ID, 0, 8)
		for _, k := range []objc.ID{
			keys.local, keys.removable, keys.ejectable, keys.internal,
			keys.name, keys.localizedName, keys.uuid, keys.readOnly,
		} {
			if k != 0 {
				rawKeys = append(rawKeys, k)
			}
		}
		if len(rawKeys) == 0 {
			return
		}
		nsKeys := objc.ID(apple.Class("NSArray")).Send(sel("arrayWithObjects:count:"), unsafe.Pointer(&rawKeys[0]), uint(len(rawKeys)))
		fm := objc.ID(apple.Class("NSFileManager")).Send(sel("defaultManager"))
		if fm == 0 {
			return
		}
		const skipHiddenVolumes = 1 << 1 // NSVolumeEnumerationSkipHiddenVolumes
		urls := fm.Send(sel("mountedVolumeURLsIncludingResourceValuesForKeys:options:"), nsKeys, uint(skipHiddenVolumes))
		if urls == 0 {
			return
		}
		count := objc.Send[uint](urls, sel("count"))
		for i := range count {
			u := urls.Send(sel("objectAtIndex:"), i)
			if u == 0 {
				continue
			}
			path := apple.GoString(u.Send(sel("path")))
			if path == "" || path == "/" {
				continue
			}
			var cause objc.ID
			vals := u.Send(sel("resourceValuesForKeys:error:"), nsKeys, unsafe.Pointer(&cause))
			if vals == 0 {
				continue
			}
			isLocal, hasLocal := nsDictBool(vals, keys.local)
			isRemovable, _ := nsDictBool(vals, keys.removable)
			isEjectable, _ := nsDictBool(vals, keys.ejectable)
			isInternal, hasInternal := nsDictBool(vals, keys.internal)
			if !isRemovableMacVolume(path, isLocal, hasLocal, isRemovable, isEjectable, isInternal, hasInternal) {
				continue
			}
			isReadOnly, _ := nsDictBool(vals, keys.readOnly)
			name := nsDictString(vals, keys.localizedName)
			if name == "" {
				name = nsDictString(vals, keys.name)
			}
			if name == "" {
				name = filepath.Base(path)
			}
			id := nsDictString(vals, keys.uuid)
			if id == "" {
				id = path
			}
			volumes = append(volumes, driver.RemovableStorageVolume{
				ID:       id,
				Name:     name,
				Path:     path,
				ReadOnly: isReadOnly,
			})
		}
	})
	return (driver.RemovableStorage{Supported: true, Volumes: volumes}).Normalize()
}

// removableStorageWatcher watches macOS mounted removable volumes via
// NSFileManager and NSWorkspace mount/unmount/rename notifications.
type removableStorageWatcher struct{}

func (removableStorageWatcher) WatchRemovableStorage(changed func(driver.RemovableStorage)) (driver.RemovableStorage, func()) {
	return watchMacRemovableStorage(readRemovableStorage, changed)
}

func watchMacRemovableStorage(read func() driver.RemovableStorage, changed func(driver.RemovableStorage)) (driver.RemovableStorage, func()) {
	loadAppKit()
	initial := read().Normalize()

	var (
		stopped  atomic.Bool
		stopOnce sync.Once
		lastMu   sync.Mutex
		last     = initial
		stops    []func()
	)

	apple.WithPool(func() {
		ws := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace"))
		if ws == 0 {
			return
		}
		center := ws.Send(sel("notificationCenter"))
		if center == 0 {
			return
		}
		notify := func(objc.ID) {
			if stopped.Load() {
				return
			}
			next := read().Normalize()
			lastMu.Lock()
			if next.Equal(last) {
				lastMu.Unlock()
				return
			}
			last = next
			lastMu.Unlock()
			if changed != nil && !stopped.Load() {
				changed(next)
			}
		}
		for _, name := range []string{
			"NSWorkspaceDidMountNotification",
			"NSWorkspaceDidUnmountNotification",
			"NSWorkspaceDidRenameVolumeNotification",
		} {
			if n := apple.Global(appKitPath, name); n != 0 {
				stops = append(stops, apple.Observe(center, n, notify))
			}
		}
	})

	stop := func() {
		stopOnce.Do(func() {
			stopped.Store(true)
			apple.WithPool(func() {
				for _, s := range stops {
					s()
				}
				stops = nil
			})
		})
	}
	return initial, stop
}
