package android

import "github.com/nsgo-dev/nsgo/internal/driver"

// Operations of extRemovableStorage, kept in sync with Protocol.java's
// REMOVABLE_STORAGE_STOP / REMOVABLE_STORAGE_WATCH constants.
const (
	removableStorageStop  = 0
	removableStorageWatch = 1
)

// decodeRemovableStorage decodes a msgRemovableStorage payload written by
// RemovableStorage.encode: supported (1 byte), count (u32), then each volume's
// id, name, path (length-prefixed UTF-8 strings) and readOnly (1 byte).
func decodeRemovableStorage(payload []byte) driver.RemovableStorage {
	r := reader{buf: payload}
	if len(r.buf) < 5 {
		return driver.RemovableStorage{}
	}
	supported := r.byte() != 0
	count := int(r.u32())
	if !supported || count == 0 {
		return driver.RemovableStorage{Supported: supported}
	}
	// Each volume encodes at least 3 string lengths (12 bytes) + 1 bool byte.
	maxPossible := len(r.buf) / 13
	if count > maxPossible {
		count = maxPossible
	}
	volumes := make([]driver.RemovableStorageVolume, 0, count)
	for range count {
		if len(r.buf) < 13 {
			break
		}
		id := r.str()
		name := r.str()
		path := r.str()
		readOnly := len(r.buf) > 0 && r.byte() != 0
		volumes = append(volumes, driver.RemovableStorageVolume{
			ID:       id,
			Name:     name,
			Path:     path,
			ReadOnly: readOnly,
		})
	}
	return (driver.RemovableStorage{Supported: true, Volumes: volumes}).Normalize()
}
