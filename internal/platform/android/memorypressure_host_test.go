//go:build android || nsgoandroidhost

package android

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestMemoryPressureWithoutSurfaceKeepsReading holds the reader goroutine to go on when memory pressure reaches an engine started in the background, which has no surface: it once waited there for the surface whose start only it reads, so the app opened blank and later runs hung.
func TestMemoryPressureWithoutSurfaceKeepsReading(t *testing.T) {
	s := surface{started: make(chan struct{})}
	read := make(chan struct{})
	go func() {
		defer close(read)
		s.receiveMemoryPressure(&reader{buf: []byte{byte(driver.MemoryPressureCritical)}})
	}()
	select {
	case <-read:
	case <-time.After(10 * time.Second):
		t.Fatal("the reader waits for a surface")
	}
}
