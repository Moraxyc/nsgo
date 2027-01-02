//go:build ios

package ios

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func (s *surface) OpenAudioOutput(c driver.AudioOutputConfig) (driver.AudioOutput, error) {
	if onTV() {
		return nil, driver.ErrAudioOutputUnsupported
	}
	var quitting <-chan struct{}
	if eng := s.surfaceEngine(); eng != nil {
		quitting = eng.Stopping()
	}
	return apple.OpenAudioOutput(c, quitting)
}

func (*surface) SetAudioOutputRoute(r driver.AudioOutputRoute) error {
	if onTV() {
		return driver.ErrAudioRouteUnsupported
	}
	return apple.SetOutputRoute(r)
}
