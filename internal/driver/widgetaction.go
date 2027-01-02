package driver

import (
	"context"
	"errors"
	"sync"
)

// ErrNoWidgetActionHandler is what RunWidgetAction reports when the app set no handler (widget.OnAction).
var ErrNoWidgetActionHandler = errors.New("no handler for widget buttons")

var widgetAction struct {
	sync.Mutex
	run func(action string)
}

var widgetActionRunning = make(chan struct{}, 1)

// SetWidgetAction is package widget's: run handles a press of a widget's button the Android runtime starts a run for.
func SetWidgetAction(run func(action string)) {
	widgetAction.Lock()
	widgetAction.run = run
	widgetAction.Unlock()
}

// RunWidgetAction runs the app's handler for a press of action, after any earlier press, calling took before the handler: from then on the platform must not deliver the press again. If the platform cancels ctx before the handler starts, or took fails, it returns the error without running it.
func RunWidgetAction(ctx context.Context, action string, took func() error) error {
	widgetAction.Lock()
	run := widgetAction.run
	widgetAction.Unlock()
	if run == nil {
		return ErrNoWidgetActionHandler
	}
	return runBackground(ctx, widgetActionRunning, func(context.Context, *struct{}) error {
		if err := took(); err != nil {
			return err
		}
		run(action)
		return nil
	}, nil)
}
