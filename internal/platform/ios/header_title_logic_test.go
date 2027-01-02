package ios

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSettledTitle(t *testing.T) {
	for _, tc := range []struct{ to, row, end, want driver.Points }{
		{-20, 52, 900, -20},
		{0, 52, 900, 0},
		{25, 52, 900, 0},
		{26, 52, 900, 52},
		{51, 52, 900, 52},
		{52, 52, 900, 52},
		{300, 52, 900, 300},
		// A page too short for the title to leave.
		{30, 52, 40, 0},
		// No title that scrolls with the page.
		{30, 0, 900, 30},
	} {
		if got := settledTitle(tc.to, tc.row, tc.end); got != tc.want {
			t.Errorf("settledTitle(%v, %v, %v) = %v, want %v", tc.to, tc.row, tc.end, got, tc.want)
		}
	}
}
