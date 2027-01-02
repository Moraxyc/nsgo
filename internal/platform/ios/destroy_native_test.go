//go:build ios && nsgotest

package ios

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// The engine's last batch after a fault, a WindowDestroy with no root, ends the first scene's surface as it does a further scene's, instead of looking up a root view it does not have (https://github.com/nsgo-dev/nsgo/issues/3343).
func TestFirstSurfaceAppliesTheDestroyBatch(t *testing.T) {
	onMainSync(func() {
		host := objc.ID(apple.Class("UIView")).Send(selNew)
		defer host.Send(selRelease)
		s := &surface{native: host, animator: driver.NewAnimator(nil)}
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("applying the destroy batch to the first surface panicked: %v", r)
			}
		}()
		s.apply(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemWindow, Payload: &driver.WindowCommand{Action: driver.WindowDestroy}}}})
		if s.ending {
			t.Error("the first scene's surface was marked ending, which only a further scene's is")
		}
	})
}
