package driver

import "testing"

func TestEarlyReleases(t *testing.T) {
	var r EarlyReleases
	r.Add(MouseButtonForward)
	r.Add(MouseButtonLeft)
	if r.Take(MouseButtonBack) {
		t.Error("the back button was never reported early")
	}
	if !r.Take(MouseButtonForward) {
		t.Error("the forward button's early release was lost")
	}
	if r.Take(MouseButtonForward) {
		t.Error("one early release swallowed two releases")
	}
	r.Forget(MouseButtonLeft)
	if r.Take(MouseButtonLeft) {
		t.Error("the left button's new press kept its old early release")
	}
}
