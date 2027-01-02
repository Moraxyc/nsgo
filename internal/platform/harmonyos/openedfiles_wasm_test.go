//go:build js && wasm

package harmonyos

import (
	"slices"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestOpenedFilesReachTheEngine reports the host's copies of opened documents, and nothing for a report that names none.
func TestOpenedFilesReachTheEngine(t *testing.T) {
	var got []driver.Event
	s := &surface{dispatchFn: func(ev driver.Event) { got = append(got, ev) }}
	for _, data := range []string{`["/temp/nsgo-open-file-1/计划 1.flow"]`, `[]`, `{`} {
		s.event([]js.Value{js.ValueOf("openedfiles"), js.ValueOf(0), js.ValueOf(0), js.ValueOf(0), js.ValueOf(data)})
	}
	if len(got) != 1 || got[0].Kind != driver.EventOpenFiles {
		t.Fatalf("the engine heard %+v, want one EventOpenFiles", got)
	}
	if paths, _ := got[0].Data.([]string); !slices.Equal(paths, []string{"/temp/nsgo-open-file-1/计划 1.flow"}) {
		t.Errorf("the engine heard the paths %q", paths)
	}
}
