//go:build darwin

package widget

import (
	"context"
	"fmt"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// placing holds the calls of placements the library has not answered, by the number it answers them with.
var placing struct {
	setup    sync.Once
	fn       uintptr
	callback uintptr
	err      error

	mu    sync.Mutex
	last  int64
	calls map[int64]chan placementsAnswer
}

type placementsAnswer struct {
	json, err string
}

// placements asks WidgetKit, which answers on a queue of its own, through the library (widgets/Reload.swift).
func placements(ctx context.Context) ([]driver.WidgetPlacement, error) {
	if _, err := containerDir(); err != nil {
		return nil, err
	}
	placing.setup.Do(func() {
		lib, err := kit()
		if err == nil {
			placing.fn, err = purego.Dlsym(lib, "nsgo_widgets_placed")
		}
		if err != nil {
			placing.err = fmt.Errorf("widget: the app cannot ask for its placed widgets: %w", err)
			return
		}
		placing.calls = map[int64]chan placementsAnswer{}
		placing.callback = purego.NewCallback(func(call int64, json, failure uintptr) {
			answer := placementsAnswer{json: cString(json), err: cString(failure)}
			placing.mu.Lock()
			defer placing.mu.Unlock()
			if c := placing.calls[call]; c != nil {
				delete(placing.calls, call)
				c <- answer
			}
		})
	})
	if placing.err != nil {
		return nil, placing.err
	}
	answer := make(chan placementsAnswer, 1)
	placing.mu.Lock()
	placing.last++
	call := placing.last
	placing.calls[call] = answer
	placing.mu.Unlock()
	purego.SyscallN(placing.fn, uintptr(call), placing.callback)
	select {
	case a := <-answer:
		if a.err != "" {
			return nil, fmt.Errorf("widget: WidgetKit did not report the placed widgets: %s", a.err)
		}
		return decodePlacements([]byte(a.json))
	case <-ctx.Done():
		placing.mu.Lock()
		delete(placing.calls, call)
		placing.mu.Unlock()
		return nil, ctx.Err()
	}
}
