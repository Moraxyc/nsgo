//go:build ios

package watchos

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// setFrame applies an ItemFrame to v, moving to it on the item's transition, and updates field and image layouts to match. A frame that continues a motion turns it toward the frame.
func (s *surface) setFrame(v *view, it *driver.MountItem, now time.Time) {
	frame := it.Frame
	if !it.Continues() || !s.redirectNode(v.watchNode, frame) {
		s.setNodeFrame(v.watchNode, frame, it.Transition(), now)
	}
	if v.kind == driver.KindInput {
		s.relayoutField(v)
	}
	if v.image != nil {
		v.image.Layout(apple.CGSize{Width: float64(frame.Size.Width), Height: float64(frame.Size.Height)})
	}
}

// stepMotions advances style transitions, keyframes, layout frame motions,
// entrances and leaving-ghost exits to now.
func (s *surface) stepMotions() {
	s.stepNodes(time.Now(), s.destroyPayload)
}
