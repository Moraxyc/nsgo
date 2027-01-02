//go:build android || nsgoandroidhost

package android

import "github.com/nsgo-dev/nsgo/internal/driver"

func (s *surface) googleSignIn(surfaceID, count uint32, req *driver.GoogleSignInRequest) {
	if !s.googleSignInCap.Load() || req == nil {
		s.dispatchTo(surfaceID, driver.Event{
			Kind:  driver.EventSignInWithGoogle,
			Count: count,
			Data:  &driver.GoogleSignInAnswer{Error: driver.GoogleSignInUnavailable},
		})
		return
	}
	data, err := encodeGoogleSignInRequest(surfaceID, count, req)
	if err != nil {
		s.dispatchTo(surfaceID, driver.Event{
			Kind:  driver.EventSignInWithGoogle,
			Count: count,
			Data:  &driver.GoogleSignInAnswer{Error: driver.GoogleSignInFailed, Message: err.Error()},
		})
		return
	}
	if err := s.sendExtended(extGoogleSignIn, func(w *writer) { w.buf = append(w.buf, data...) }); err != nil {
		s.dispatchTo(surfaceID, driver.Event{
			Kind:  driver.EventSignInWithGoogle,
			Count: count,
			Data:  &driver.GoogleSignInAnswer{Error: driver.GoogleSignInUnavailable},
		})
	}
}

func (s *surface) googleSignInReply(payload []byte) {
	if surfaceID, ev, ok := decodeGoogleSignInReply(payload); ok {
		s.dispatchTo(surfaceID, ev)
	}
}
