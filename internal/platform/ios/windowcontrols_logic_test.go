package ios

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestControlEdges(t *testing.T) {
	for _, c := range []struct {
		name        string
		left, right driver.Points
		want        driver.Edges
	}{
		{"no corners", 0, 0, driver.Edges{}},
		{"full screen with rounded corners", 9.5, 9.5, driver.Edges{}},
		{"a window on an iPad", 66, 9.5, driver.Edges{Left: 66}},
		{"a window with its controls on the right", 9.5, 66, driver.Edges{Right: 66}},
		{"a safe area that already covers the corners", -4, -8, driver.Edges{}},
	} {
		if got := controlEdges(c.left, c.right); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
