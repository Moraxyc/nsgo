package widget

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestDecodePlacements(t *testing.T) {
	got, err := decodePlacements([]byte(`[{"kind":"cluster","configuration":{"cluster":"prod-東京"}},{"kind":"counter","configuration":{}}]`))
	want := []driver.WidgetPlacement{{Kind: "cluster", Configuration: map[string]string{"cluster": "prod-東京"}}, {Kind: "counter", Configuration: map[string]string{}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("decodePlacements = %v, %v, want %v", got, err, want)
	}
	if got, err := decodePlacements([]byte("")); err == nil {
		t.Errorf("an empty answer = %v, want an error", got)
	}
}

func TestPlacementsOutsideAnApp(t *testing.T) {
	want := errors.ErrUnsupported
	switch runtime.GOOS {
	case "darwin", "ios", "android":
		want = ErrNoWidgets
	}
	if got, err := Placements(t.Context()); got != nil || !errors.Is(err, want) {
		t.Errorf("Placements = %v, %v, want %v", got, err, want)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Placements(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Placements with an ended context: %v", err)
	}
}
