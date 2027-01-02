package ios

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestHeaderViewHandlesTouches(t *testing.T) {
	if headerViewHandlesTouches(0, false, false, false, false, false) {
		t.Error("plain non-interactive view should not claim header touches")
	}
	for _, kind := range []driver.EventKind{
		driver.EventPress,
		driver.EventLongPress,
		driver.EventPressDown,
		driver.EventPressUp,
		driver.EventPan,
		driver.EventTouch,
	} {
		mask := driver.EventMask(1) << kind
		if !headerViewHandlesTouches(mask, false, false, false, false, false) {
			t.Errorf("event kind %v should claim header touches", kind)
		}
	}
	for _, tc := range []struct {
		name           string
		touchResponder bool
		hasInput       bool
		hasMenu        bool
		hasContextMenu bool
		hasLongPress   bool
	}{
		{name: "touch responder", touchResponder: true},
		{name: "input", hasInput: true},
		{name: "menu button", hasMenu: true},
		{name: "context menu", hasContextMenu: true},
		{name: "selection long press", hasLongPress: true},
	} {
		if !headerViewHandlesTouches(0, tc.touchResponder, tc.hasInput, tc.hasMenu, tc.hasContextMenu, tc.hasLongPress) {
			t.Errorf("%s should claim header touches", tc.name)
		}
	}
}

func TestShouldIgnoreHeaderBarLongPress(t *testing.T) {
	cases := []struct {
		name           string
		isLongPress    bool
		ownerIsNavBar  bool
		ownerIsTarget  bool
		handlesTouches bool
		want           bool
	}{
		{
			name:           "navigation bar accessibility HUD long press on custom header button",
			isLongPress:    true,
			ownerIsNavBar:  true,
			ownerIsTarget:  false,
			handlesTouches: true,
			want:           true,
		},
		{
			name:           "system bar item keeps accessibility HUD",
			isLongPress:    true,
			ownerIsNavBar:  true,
			ownerIsTarget:  false,
			handlesTouches: false,
			want:           false,
		},
		{
			name:           "non-long-press recognizer on navigation bar",
			isLongPress:    false,
			ownerIsNavBar:  true,
			ownerIsTarget:  false,
			handlesTouches: true,
			want:           false,
		},
		{
			name:           "long press recognizer owned by custom view itself",
			isLongPress:    true,
			ownerIsNavBar:  false,
			ownerIsTarget:  true,
			handlesTouches: true,
			want:           false,
		},
		{
			name:           "long press recognizer on non-navigation-bar ancestor",
			isLongPress:    true,
			ownerIsNavBar:  false,
			ownerIsTarget:  false,
			handlesTouches: true,
			want:           false,
		},
		{
			name:           "recognizer attached directly to navigation bar when bar itself is target",
			isLongPress:    true,
			ownerIsNavBar:  true,
			ownerIsTarget:  true,
			handlesTouches: true,
			want:           false,
		},
	}
	for _, tc := range cases {
		if got := shouldIgnoreHeaderBarLongPress(tc.isLongPress, tc.ownerIsNavBar, tc.ownerIsTarget, tc.handlesTouches); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
