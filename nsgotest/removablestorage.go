package nsgotest

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// RemovableStorage starts the app with state as its removable storage snapshot
// (core.Env.RemovableStorage), taking precedence over Environment in either
// order. Under `nsgo test -target` it pins removable storage without altering
// other platform environment fields.
func RemovableStorage(state core.RemovableStorage) Option {
	norm := state.Normalize()
	return func(a *App) { a.removableStorage = &norm }
}

// SetRemovableStorage reports state as the system's removable storage snapshot
// (core.Env.RemovableStorage, core.Scope.OnRemovableStorageChange) and settles.
// The rest of the environment stays as the test last set it.
func (a *App) SetRemovableStorage(state core.RemovableStorage) {
	a.t.Helper()
	if a.owner != nil {
		a.owner.SetRemovableStorage(state)
		return
	}
	norm := state.Normalize()
	a.removableStorage = &norm
	if a.target != nil {
		a.target.setEnvironment()
		return
	}
	var env driver.Environment
	if a.env != nil {
		env = *a.env
	}
	env.RemovableStorage = &norm
	a.SetEnvironment(env)
}

// AttachRemovableStorage marks removable storage supported, adds or replaces
// vol by its identity key, reports the updated snapshot, and settles.
func (a *App) AttachRemovableStorage(vol core.RemovableStorageVolume) {
	a.t.Helper()
	if a.owner != nil {
		a.owner.AttachRemovableStorage(vol)
		return
	}
	cur := a.currentRemovableStorage()
	cur.Supported = true
	key := vol.Key()
	replaced := false
	for i, existing := range cur.Volumes {
		if existing.Key() == key && key != "" {
			cur.Volumes[i] = vol
			replaced = true
			break
		}
	}
	if !replaced {
		cur.Volumes = append(cur.Volumes, vol)
	}
	a.SetRemovableStorage(cur)
}

// DetachRemovableStorage marks removable storage supported, removes any volume
// whose ID or Path matches id, reports the updated snapshot, and settles.
func (a *App) DetachRemovableStorage(id string) {
	a.t.Helper()
	if a.owner != nil {
		a.owner.DetachRemovableStorage(id)
		return
	}
	cur := a.currentRemovableStorage()
	cur.Supported = true
	cur.Volumes = slices.DeleteFunc(cur.Volumes, func(v core.RemovableStorageVolume) bool {
		return v.ID == id || v.Path == id || v.Key() == id
	})
	a.SetRemovableStorage(cur)
}

func (a *App) currentRemovableStorage() core.RemovableStorage {
	if a.removableStorage != nil {
		return a.removableStorage.Clone()
	}
	if a.env != nil && a.env.RemovableStorage != nil {
		return a.env.RemovableStorage.Clone()
	}
	return core.RemovableStorage{}
}
