package driver

import "strings"

// MediaSupport is how likely the platform's players are to play a type of media (core.MediaSupport).
type MediaSupport uint8

const (
	MediaUnsupported MediaSupport = iota
	MediaMaybe
	MediaProbably
)

// MediaType is a media type, lowercased, with the codecs its codecs parameter names.
type MediaType struct {
	Type   string
	Codecs []string
}

// String spells t as a browser's canPlayType takes it, such as video/webm; codecs="vp9,opus".
func (t MediaType) String() string {
	if len(t.Codecs) == 0 {
		return t.Type
	}
	return t.Type + "; codecs=\"" + strings.Join(t.Codecs, ",") + "\""
}

// MediaSupportHost is set by a backend whose players say which media they play, to a value implementing MediaSupporter. core.CanPlayMedia and core.MediaDecoders type-assert it, so, as with VideoFrameHost, a program that never asks links none of the probing.
var MediaSupportHost any

// MediaSupporter answers core.CanPlayMedia and core.MediaDecoders from any goroutine.
type MediaSupporter interface {
	CanPlayMedia(MediaType) MediaSupport
	// MediaDecoders names the decoders of a type CanPlayMedia does not answer MediaUnsupported, in the order they are tried, or the player where it does not say which it picks.
	MediaDecoders(MediaType) []string
}
