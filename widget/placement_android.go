//go:build android

package widget

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// placements reads the list the Java runtime keeps of the app's widgets: it writes one before it starts Go and again as the user adds, configures or removes a widget, and names it in NSGO_WIDGET_PLACEMENTS, which runtimes before it and devices without App Widgets do not set.
func placements(context.Context) ([]driver.WidgetPlacement, error) {
	if !available() {
		return nil, ErrNoWidgets
	}
	path := os.Getenv("NSGO_WIDGET_PLACEMENTS")
	if path == "" {
		return nil, fmt.Errorf("widget: the app's Android runtime or the device does not report placed widgets: %w", errors.ErrUnsupported)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("widget: the placed widgets: %w", err)
	}
	return decodePlacements(data)
}
