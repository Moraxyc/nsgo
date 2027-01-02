package android

import "testing"

// TestViewDragDropResult checks that Android's ViewDrag helper returns true
// from ACTION_DROP only when Go's EXT_VIEW_DRAG_REPLY proposes acceptance, and
// false for forbidden, cancel, post-exit, or teardown cancellation.
func TestViewDragDropResult(t *testing.T) {
	runJavaAlgorithm(t, "viewdrag", "ViewDragCheck", nil, "Protocol", "ViewDrag")
}
