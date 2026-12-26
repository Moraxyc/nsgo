//go:build (android || nsgoandroidhost) && !nsgotui

package nfc

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

type transceiveResult struct {
	resp []byte
	err  error
}

type readerEntry struct {
	cx      *core.Scope
	onTag   func(*IsoDepTag)
	onError func(error)
	closed  atomic.Bool
}

type hceEntry struct {
	cx            *core.Scope
	onAPDU        func([]byte, func([]byte))
	onDeactivated func(DeactivateReason)
	onError       func(error)
	closed        atomic.Bool
}

var androidNFC = struct {
	initOnce sync.Once
	mu       sync.Mutex
	nextID   atomic.Uint32

	stateReqs    map[uint32]func(StateInfo)
	settingsReqs map[uint32]func(bool)
	readers      map[uint32]*readerEntry
	hceSessions  map[uint32]*hceEntry
	transceives  map[uint32]chan transceiveResult
}{
	stateReqs:    make(map[uint32]func(StateInfo)),
	settingsReqs: make(map[uint32]func(bool)),
	readers:      make(map[uint32]*readerEntry),
	hceSessions:  make(map[uint32]*hceEntry),
	transceives:  make(map[uint32]chan transceiveResult),
}

func ensureAndroidNFCHandler() {
	androidNFC.initOnce.Do(func() {
		androidNFC.nextID.Store(1)
		driver.HearNFC(handleAndroidNFCReport)
	})
}

func supported(_ *core.Scope) bool {
	return true
}

func queryState(cx *core.Scope, done func(StateInfo)) {
	ensureAndroidNFCHandler()
	reqID := androidNFC.nextID.Add(1)
	androidNFC.mu.Lock()
	androidNFC.stateReqs[reqID] = func(info StateInfo) {
		if cx != nil {
			cx.Post(func() { done(info) })
		} else {
			done(info)
		}
	}
	androidNFC.mu.Unlock()
	driver.SendNFC(encodeAndroidQueryStateCmd(reqID))
}

func openSettings(cx *core.Scope, done func(opened bool)) {
	ensureAndroidNFCHandler()
	reqID := androidNFC.nextID.Add(1)
	if done != nil {
		androidNFC.mu.Lock()
		androidNFC.settingsReqs[reqID] = func(opened bool) {
			if cx != nil {
				cx.Post(func() { done(opened) })
			} else {
				done(opened)
			}
		}
		androidNFC.mu.Unlock()
	}
	driver.SendNFC(encodeAndroidOpenSettingsCmd(reqID))
}

func startReader(cx *core.Scope, opts ReaderOptions) (*ReaderSession, error) {
	ensureAndroidNFCHandler()
	sessionID := androidNFC.nextID.Add(1)
	entry := &readerEntry{
		cx:      cx,
		onTag:   opts.OnTag,
		onError: opts.OnError,
	}
	androidNFC.mu.Lock()
	androidNFC.readers[sessionID] = entry
	androidNFC.mu.Unlock()

	stop := func() {
		if !entry.closed.CompareAndSwap(false, true) {
			return
		}
		androidNFC.mu.Lock()
		delete(androidNFC.readers, sessionID)
		androidNFC.mu.Unlock()
		driver.SendNFC(encodeAndroidStopReaderCmd(sessionID))
	}
	if cx != nil {
		cx.Cleanup(stop)
	}
	driver.SendNFC(encodeAndroidStartReaderCmd(sessionID, opts.Flags))
	return &ReaderSession{stop: stop}, nil
}

func startHostEmulation(cx *core.Scope, opts HostOptions) (*HostSession, error) {
	ensureAndroidNFCHandler()
	sessionID := androidNFC.nextID.Add(1)
	entry := &hceEntry{
		cx:            cx,
		onAPDU:        opts.OnAPDU,
		onDeactivated: opts.OnDeactivated,
		onError:       opts.OnError,
	}
	androidNFC.mu.Lock()
	androidNFC.hceSessions[sessionID] = entry
	androidNFC.mu.Unlock()

	stop := func() {
		if !entry.closed.CompareAndSwap(false, true) {
			return
		}
		androidNFC.mu.Lock()
		delete(androidNFC.hceSessions, sessionID)
		androidNFC.mu.Unlock()
		driver.SendNFC(encodeAndroidStopHCECmd(sessionID))
	}
	if cx != nil {
		cx.Cleanup(stop)
	}
	driver.SendNFC(encodeAndroidStartHCECmd(sessionID, opts.AIDs))
	return &HostSession{stop: stop}, nil
}

func newAndroidIsoDepTag(tagID uint32, maxLen int) *IsoDepTag {
	var closed atomic.Bool
	return &IsoDepTag{
		maxLen: maxLen,
		transceive: func(ctx context.Context, apdu []byte) ([]byte, error) {
			if closed.Load() {
				return nil, ErrClosed
			}
			reqID := androidNFC.nextID.Add(1)
			ch := make(chan transceiveResult, 1)
			androidNFC.mu.Lock()
			androidNFC.transceives[reqID] = ch
			androidNFC.mu.Unlock()

			driver.SendNFC(encodeAndroidTransceiveCmd(tagID, reqID, apdu))

			select {
			case res := <-ch:
				return res.resp, res.err
			case <-ctx.Done():
				androidNFC.mu.Lock()
				delete(androidNFC.transceives, reqID)
				androidNFC.mu.Unlock()
				return nil, ctx.Err()
			}
		},
		closeFn: func() {
			if closed.CompareAndSwap(false, true) {
				driver.SendNFC(encodeAndroidCloseTagCmd(tagID))
			}
		},
	}
}

func handleAndroidNFCReport(payload []byte) {
	r := androidNFCReader{b: payload}
	kind, ok := r.u8()
	if !ok {
		return
	}
	switch kind {
	case androidNFCRepState:
		reqID, ok1 := r.u32()
		st, ok2 := r.u8()
		hce, ok3 := r.u8()
		if !ok1 || !ok2 || !ok3 {
			return
		}
		androidNFC.mu.Lock()
		cb := androidNFC.stateReqs[reqID]
		delete(androidNFC.stateReqs, reqID)
		androidNFC.mu.Unlock()
		if cb != nil {
			cb(StateInfo{State: AdapterState(st), HCESupported: hce != 0})
		}

	case androidNFCRepSettingsOpened:
		reqID, ok1 := r.u32()
		opened, ok2 := r.u8()
		if !ok1 || !ok2 {
			return
		}
		androidNFC.mu.Lock()
		cb := androidNFC.settingsReqs[reqID]
		delete(androidNFC.settingsReqs, reqID)
		androidNFC.mu.Unlock()
		if cb != nil {
			cb(opened != 0)
		}

	case androidNFCRepTagDiscovered:
		sessionID, ok1 := r.u32()
		tagID, ok2 := r.u32()
		maxLen, ok3 := r.u32()
		if !ok1 || !ok2 || !ok3 {
			return
		}
		androidNFC.mu.Lock()
		entry := androidNFC.readers[sessionID]
		androidNFC.mu.Unlock()
		if entry == nil || entry.closed.Load() || entry.onTag == nil {
			driver.SendNFC(encodeAndroidCloseTagCmd(tagID))
			return
		}
		tag := newAndroidIsoDepTag(tagID, int(maxLen))
		if entry.cx != nil {
			entry.cx.Post(func() {
				if !entry.closed.Load() {
					entry.onTag(tag)
				} else {
					tag.Close()
				}
			})
		} else {
			entry.onTag(tag)
		}

	case androidNFCRepTransceive:
		_, ok1 := r.u32() // tagID
		reqID, ok2 := r.u32()
		errCode, ok3 := r.u8()
		errMsg, ok4 := r.str()
		resp, ok5 := r.bytes()
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			return
		}
		androidNFC.mu.Lock()
		ch := androidNFC.transceives[reqID]
		delete(androidNFC.transceives, reqID)
		androidNFC.mu.Unlock()
		if ch != nil {
			ch <- transceiveResult{resp: resp, err: mapAndroidNFCError(errCode, errMsg)}
		}

	case androidNFCRepHCECommand:
		sessionID, ok1 := r.u32()
		cmdID, ok2 := r.u32()
		apdu, ok3 := r.bytes()
		if !ok1 || !ok2 || !ok3 {
			return
		}
		androidNFC.mu.Lock()
		entry := androidNFC.hceSessions[sessionID]
		androidNFC.mu.Unlock()
		if entry == nil || entry.closed.Load() || entry.onAPDU == nil {
			driver.SendNFC(encodeAndroidHCEReplyCmd(cmdID, []byte{0x69, 0x85}))
			return
		}
		var replied atomic.Bool
		reply := func(resp []byte) {
			if replied.CompareAndSwap(false, true) {
				driver.SendNFC(encodeAndroidHCEReplyCmd(cmdID, resp))
			}
		}
		if entry.cx != nil {
			entry.cx.Post(func() {
				if !entry.closed.Load() {
					entry.onAPDU(apdu, reply)
				} else {
					reply([]byte{0x69, 0x85})
				}
			})
		} else {
			entry.onAPDU(apdu, reply)
		}

	case androidNFCRepHCEDeactivated:
		sessionID, ok1 := r.u32()
		reason, ok2 := r.u8()
		if !ok1 || !ok2 {
			return
		}
		androidNFC.mu.Lock()
		entry := androidNFC.hceSessions[sessionID]
		androidNFC.mu.Unlock()
		if entry == nil || entry.closed.Load() || entry.onDeactivated == nil {
			return
		}
		if entry.cx != nil {
			entry.cx.Post(func() {
				if !entry.closed.Load() {
					entry.onDeactivated(DeactivateReason(reason))
				}
			})
		} else {
			entry.onDeactivated(DeactivateReason(reason))
		}

	case androidNFCRepReaderError:
		sessionID, ok1 := r.u32()
		errCode, ok2 := r.u8()
		errMsg, ok3 := r.str()
		if !ok1 || !ok2 || !ok3 {
			return
		}
		androidNFC.mu.Lock()
		entry := androidNFC.readers[sessionID]
		androidNFC.mu.Unlock()
		if entry != nil && !entry.closed.Load() && entry.onError != nil {
			err := mapAndroidNFCError(errCode, errMsg)
			if entry.cx != nil {
				entry.cx.Post(func() { entry.onError(err) })
			} else {
				entry.onError(err)
			}
		}

	case androidNFCRepHCEError:
		sessionID, ok1 := r.u32()
		errCode, ok2 := r.u8()
		errMsg, ok3 := r.str()
		if !ok1 || !ok2 || !ok3 {
			return
		}
		androidNFC.mu.Lock()
		entry := androidNFC.hceSessions[sessionID]
		androidNFC.mu.Unlock()
		if entry != nil && !entry.closed.Load() && entry.onError != nil {
			err := mapAndroidNFCError(errCode, errMsg)
			if entry.cx != nil {
				entry.cx.Post(func() { entry.onError(err) })
			} else {
				entry.onError(err)
			}
		}
	}
}
