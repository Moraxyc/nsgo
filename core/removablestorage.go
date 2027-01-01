package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// RemovableStorageVolume describes one attached removable storage volume or
// USB mass-storage device reported by the platform.
type RemovableStorageVolume = driver.RemovableStorageVolume

// RemovableStorage describes the system's currently attached removable storage
// volumes and USB mass-storage devices.
type RemovableStorage = driver.RemovableStorage

// RemovableStorageChange describes a removable storage attach, detach, or
// volume metadata update delivered to Scope.OnRemovableStorageChange.
type RemovableStorageChange = driver.RemovableStorageChange

type removableStorageState struct {
	owner    *Scope
	value    *Signal[RemovableStorage]
	native   RemovableStorage
	reported bool
	// Installed on first read or subscription so apps that never query
	// removable storage retain no native watcher in their binary.
	activate func()
}

func newRemovableStorageState(owner *Scope) *removableStorageState {
	return &removableStorageState{
		owner: owner,
		value: NewSignalFunc(owner, RemovableStorage{}, RemovableStorage.Equal),
	}
}

// RemovableStorage reports the system's currently attached removable storage
// volumes and USB mass-storage devices. On platforms that cannot monitor
// removable storage, Supported is false and Volumes is empty. Bindings that
// read it follow attach and detach updates reactively. Where the running
// owner's Access refuses AccessRemovableStorage it answers as those platforms
// do, tracking nothing.
func (e *Env) RemovableStorage() RemovableStorage {
	if e.owner.denied(serviceRemovableStorage, "") {
		return RemovableStorage{}
	}
	e.removableStorage.observe()
	return e.removableStorage.value.Get().Clone()
}

// OnRemovableStorageChange calls fn on the graph's goroutine whenever the
// attached removable storage volumes change (attached, detached, or updated),
// until cx is disposed. The initial state at registration does not trigger fn;
// read Env().RemovableStorage() for the current snapshot. Where the current
// owner's Access refuses AccessRemovableStorage, fn is never called.
func (cx *Scope) OnRemovableStorageChange(fn func(RemovableStorageChange)) {
	if fn == nil || cx == nil || cx.Disposed() || cx.denied(serviceRemovableStorage, "") {
		return
	}
	state := cx.Env().removableStorage
	state.observe()
	last := state.value.GetUntracked()
	cx.Effect(func() {
		if next := state.value.Get(); !next.Equal(last) {
			change := driver.DiffRemovableStorage(last, next)
			last = next
			cx.Untrack(func() { fn(change) })
		}
	})
}

func (r *removableStorageState) observe() {
	if r.activate == nil {
		r.activate = r.start
	}
	r.activate()
}

func (r *removableStorageState) start() {
	watcher := r.owner.rt.removableStorageWatcher
	if watcher == nil || r.reported {
		return
	}
	r.owner.rt.removableStorageWatcher = nil
	initial, stop := watcher.WatchRemovableStorage(func(value RemovableStorage) {
		norm := value.Normalize()
		r.owner.Post(func() {
			r.native = norm
			if !r.reported {
				r.value.Set(norm)
			}
		})
	})
	if stop != nil {
		r.owner.addCleanup(stop)
	}
	r.native = initial.Normalize()
	r.value.Set(r.native)
}

func (r *removableStorageState) setEnvironment(value *RemovableStorage) {
	r.reported = value != nil
	if value != nil {
		r.value.Set(value.Normalize())
		return
	}
	if r.activate != nil {
		r.activate()
	}
	r.value.Set(r.native)
}
