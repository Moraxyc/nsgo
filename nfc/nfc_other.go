//go:build !((android || nsgoandroidhost) && !nsgotui)

package nfc

import "github.com/nsgo-dev/nsgo/core"

func supported(_ *core.Scope) bool {
	return false
}

func queryState(cx *core.Scope, done func(StateInfo)) {
	info := StateInfo{State: StateUnsupported}
	if cx != nil {
		cx.Post(func() { done(info) })
	} else {
		done(info)
	}
}

func openSettings(cx *core.Scope, done func(opened bool)) {
	if done == nil {
		return
	}
	if cx != nil {
		cx.Post(func() { done(false) })
	} else {
		done(false)
	}
}

func startReader(_ *core.Scope, _ ReaderOptions) (*ReaderSession, error) {
	return nil, ErrUnsupported
}

func startHostEmulation(_ *core.Scope, _ HostOptions) (*HostSession, error) {
	return nil, ErrUnsupported
}
