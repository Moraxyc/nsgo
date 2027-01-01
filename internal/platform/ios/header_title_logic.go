package ios

import "github.com/nsgo-dev/nsgo/internal/driver"

// settledTitle is where a drag that would end with the page scrolled to ends instead: the nearer end of the large title's row while it would show a part of the title, and the start when the page cannot scroll the whole row, to its end at most.
func settledTitle(to, row, end driver.Points) driver.Points {
	if to <= 0 || to >= row {
		return to
	}
	if to < row/2 || end < row {
		return 0
	}
	return row
}
