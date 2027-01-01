//go:build darwin && !ios

package macos

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func (s *surface) OpenAudioOutput(c driver.AudioOutputConfig) (driver.AudioOutput, error) {
	var quitting <-chan struct{}
	if eng := s.surfaceEngine(); eng != nil {
		quitting = eng.Stopping()
	}
	return apple.OpenAudioOutput(c, quitting)
}

func (*surface) AudioOutputDevices() []driver.AudioOutputDevice {
	return apple.OutputDevices()
}
