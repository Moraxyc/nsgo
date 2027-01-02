package ios

import "github.com/nsgo-dev/nsgo/internal/driver"

// controlEdges is the side with the window controls, of what the adaptation to the corners adds to the safe area on the left and the right. Rounded corners add the same to both sides, in full screen too, and are no controls.
func controlEdges(left, right driver.Points) driver.Edges {
	switch {
	case left > right && left > 0:
		return driver.Edges{Left: left}
	case right > left && right > 0:
		return driver.Edges{Right: right}
	}
	return driver.Edges{}
}
