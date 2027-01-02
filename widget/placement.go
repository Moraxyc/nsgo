package widget

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Placement is a widget of the app that the user has placed.
type Placement struct {
	// Kind is the widget's kind in nsgo.yaml.
	Kind string
	// Configuration is what the user picked for the kind's parameters, as UpdateConfigured takes it: nil for a kind without parameters, and for a widget the system reports no pick for, such as one placed before the app set options.
	Configuration Configuration
}

// Placements asks the system which of the app's widgets the user has placed, so that the app publishes with UpdateConfigured only the configurations in use. It returns a Placement for each widget, in no particular order, so two may be equal, and on Apple platforms also the configuration a widget had before an edit, for a while after it; none without an error means the user has placed none.
//
// The user places and edits widgets while the app is away, and nothing tells it, so ask as it starts and as it comes back to the foreground. On Apple platforms a new widget has the first option SetOptions set, and reports it, so keep publishing that option's timeline for the widgets added before the app asks again.
//
// It waits for the system's answer until ctx ends, so call it from a goroutine of its own rather than the views'; it works before nsgo.Run too. The system may fail to answer. Elsewhere than macOS, iOS and Android, HarmonyOS included, the error is ErrUnsupported, and in an app not built with its widgets ErrNoWidgets.
func Placements(ctx context.Context) ([]Placement, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var placed []driver.WidgetPlacement
	var err error
	if host := testHost(); host != nil && host.Placements != nil {
		placed, err = host.Placements()
	} else {
		placed, err = placements(ctx)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Placement, 0, len(placed))
	for _, p := range placed {
		out = append(out, Placement{Kind: p.Kind, Configuration: Configuration(p.Configuration).picked()})
	}
	return out, nil
}

// decodePlacements reads the placed widgets as the Apple library and Android's runtime list them.
func decodePlacements(data []byte) ([]driver.WidgetPlacement, error) {
	var placed []driver.WidgetPlacement
	if err := json.Unmarshal(data, &placed); err != nil {
		return nil, fmt.Errorf("widget: the placed widgets: %w", err)
	}
	return placed, nil
}
