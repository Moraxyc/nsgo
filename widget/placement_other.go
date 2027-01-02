//go:build !darwin && !android

package widget

import (
	"context"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// placements reports that the platform has no widgets, or, as HarmonyOS, does not say which are placed.
func placements(context.Context) ([]driver.WidgetPlacement, error) { return nil, ErrUnsupported }
