package android

import "testing"

// VideoNode extends TextureView, whose Android default is opaque=true. Verify
// that constructing and configuring VideoNode sets opaque=false so alpha from
// transparent decoders can composite over views behind the video.
func TestVideoNodeIsNotOpaque(t *testing.T) {
	runJavaAlgorithm(t, "videoalpha", "VideoAlphaCheck", nil, "Protocol", "VideoNode", "VideoPlayer", "NativeStateStore")
}

func TestVideoNodeFirstFrame(t *testing.T) {
	runJavaAlgorithm(t, "videoalpha", "VideoFirstFrameCheck", nil, "Protocol", "VideoNode", "VideoPlayer", "NativeStateStore")
}

func TestVideoNodeUnsupportedRate(t *testing.T) {
	runJavaAlgorithm(t, "videoalpha", "VideoRateCheck", nil, "Protocol", "VideoNode", "VideoPlayer", "NativeStateStore")
}

func TestVideoNodeStalledPlayer(t *testing.T) {
	runJavaAlgorithm(t, "videoalpha", "VideoStallCheck", nil, "Protocol", "VideoNode", "VideoPlayer", "NativeStateStore")
}
