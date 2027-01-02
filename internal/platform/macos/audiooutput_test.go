//go:build darwin && !ios

package macos

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/syswait"
)

// TestQuittingEndsTheWaitForAnAudioOutput checks that a surface gives up on its outputs once its app is to end, whatever CoreAudio does.
func TestQuittingEndsTheWaitForAnAudioOutput(t *testing.T) {
	eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	eng.Close()
	o, err := (&surface{engine: eng}).OpenAudioOutput(driver.AudioOutputConfig{SampleRate: 48000, Channels: 2, Render: func([]float32) int { return 0 }})
	if o != nil || !errors.Is(err, syswait.ErrQuitting) {
		t.Fatalf("OpenAudioOutput = %v, %v, want it to end with the app", o, err)
	}
}
