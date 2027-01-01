//go:build darwin && !ios && nsgotest

package macos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The Dock tile is outside the window, so an offscreen test of an app that changes it goes on.
func TestOffscreenAcceptsDockTile(t *testing.T) {
	accept := offscreenGuard(t.Errorf)
	for _, it := range []driver.MountItem{{Kind: driver.ItemBadge, Count: 3}, {Kind: driver.ItemTaskProgress, Payload: &driver.TaskProgress{}}, {Kind: driver.ItemFrame}} {
		if !accept(&driver.MountBatch{Items: []driver.MountItem{it}}) {
			t.Errorf("%s is refused", it.Kind)
		}
	}
}
