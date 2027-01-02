//go:build android || nsgoandroidhost

package android

import "github.com/nsgo-dev/nsgo/internal/driver"

// Keyboard focus routing for Go native components (driver.NativeFocuser) and
// NativeContext.FocusNext / FocusPrevious over the Android pipe.
//
// When a Go component implements driver.NativeFocuser, writeNative sets bit 1
// of ItemNative's flags byte. When keyboard focus lands on or leaves the view
// in Java (NativeFocusRoute), NsgoView sends msgNativeFocus (nativeFocusFocus /
// nativeFocusBlur) when the runtime negotiated featNativeFocus. Go routes those
// to Focus(direction) and Blur(), replying with extNativeFocus
// (nativeFocusReply) so Java can move focus into the embedded view when Focus
// returns true. NativeContext.FocusNext and FocusPrevious send extNativeFocus
// (nativeFocusNext / nativeFocusPrevious), gated on featNativeFocus so older
// runtimes never see an unknown extended message.

// handleNativeFocus routes a Java msgNativeFocus frame to the target
// component's NativeFocuser when the surface generation fence permits it.
func (s *surface) handleNativeFocus(r *reader) {
	surf, id, op := r.u32(), driver.NodeID(r.u32()), r.byte()
	switch op {
	case nativeFocusFocus:
		req := r.u32()
		dir := driver.NativeFocusDirection(r.byte())
		gen := r.u64()
		if !s.fence.permits(surf, id, gen) {
			return
		}
		if nh := natives.Load(); nh != nil && nh.nativeFocus != nil {
			nh.nativeFocus(s, surf, id, req, dir)
			return
		}
		s.sendNativeFocusReply(surf, id, req, false)
	case nativeFocusBlur:
		gen := r.u64()
		if !s.fence.permits(surf, id, gen) {
			return
		}
		if nh := natives.Load(); nh != nil && nh.nativeBlur != nil {
			nh.nativeBlur(s, surf, id)
		}
	}
}

// nativeFocused records that a focusing Go component's view took keyboard focus
// (including direct taps into its embedded controls, where Java reports
// EventFocus without asking Focus).
func (s *surface) nativeFocused(surf uint32, id driver.NodeID) {
	s.cmu.Lock()
	if v := s.natives[nativeKey{surf, id}]; v != nil && v.component != nil {
		if _, ok := v.component.(driver.NativeFocuser); ok {
			v.focused = true
		}
	}
	s.cmu.Unlock()
}

// nativeFocus delivers Focus(dir) to a Go component's NativeFocuser and
// answers Java with whether the component took focus into its own controls.
func (s *surface) nativeFocus(surf uint32, id driver.NodeID, req uint32, dir driver.NativeFocusDirection) {
	s.cmu.Lock()
	v := s.natives[nativeKey{surf, id}]
	var f driver.NativeFocuser
	if v != nil && v.component != nil {
		if focuser, ok := v.component.(driver.NativeFocuser); ok {
			v.focused = true
			f = focuser
		}
	}
	s.cmu.Unlock()
	moved := false
	if f != nil {
		moved = f.Focus(dir)
	}
	s.sendNativeFocusReply(surf, id, req, moved)
}

// nativeBlur delivers Blur() once to a Go component's NativeFocuser when focus
// leaves its view or embedded controls.
func (s *surface) nativeBlur(surf uint32, id driver.NodeID) {
	s.cmu.Lock()
	v := s.natives[nativeKey{surf, id}]
	var f driver.NativeFocuser
	if v != nil && v.focused && v.component != nil {
		v.focused = false
		f, _ = v.component.(driver.NativeFocuser)
	}
	s.cmu.Unlock()
	if f != nil {
		f.Blur()
	}
}

// sendNativeFocusReply writes extNativeFocus with nativeFocusReply when the
// runtime negotiated featNativeFocus.
func (s *surface) sendNativeFocusReply(surf uint32, id driver.NodeID, req uint32, moved bool) {
	if s.protocolFeatures.Load()&featNativeFocus == 0 {
		return
	}
	_ = s.sendExtended(extNativeFocus, func(w *writer) {
		w.u32(surf)
		w.u32(uint32(id))
		w.byte(nativeFocusReply)
		w.u32(req)
		w.flags(moved)
	})
}

// sendNativeFocusBeside writes extNativeFocus with nativeFocusNext or
// nativeFocusPrevious when the runtime negotiated featNativeFocus and the
// component is still mounted.
func (s *surface) sendNativeFocusBeside(surf uint32, id driver.NodeID, backward bool) {
	if s.protocolFeatures.Load()&featNativeFocus == 0 {
		return
	}
	s.cmu.Lock()
	live := s.natives[nativeKey{surf, id}] != nil
	s.cmu.Unlock()
	if !live {
		return
	}
	op := byte(nativeFocusNext)
	if backward {
		op = nativeFocusPrevious
	}
	_ = s.sendExtended(extNativeFocus, func(w *writer) {
		w.u32(surf)
		w.u32(uint32(id))
		w.byte(op)
	})
}
