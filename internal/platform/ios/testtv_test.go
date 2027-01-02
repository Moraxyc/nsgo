//go:build ios && nsgotest

package ios

import (
	"strings"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// OnTVForTest reports whether the tests run on an Apple TV or its simulator. Before nsgotest.Start a test asks this rather than onTV, which then finds no UIKit to ask and would keep answering false.
func OnTVForTest() bool { return strings.HasPrefix(nsgotest.Target(), "tvos") }
