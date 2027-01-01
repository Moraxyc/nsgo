//go:build !ios

package audiosession

// applySession does nothing outside iOS, whose systems play every app's audio together with no session to set.
func applySession(from, to Level, route OutputRoute) error { return nil }

// OtherAudioPlaying reports false outside iOS.
func OtherAudioPlaying() bool { return false }
