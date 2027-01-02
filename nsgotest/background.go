package nsgotest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// BackgroundRefresh has the app run background refreshes in the model: Env.CanBackgroundRefresh reports true, ScheduleBackgroundRefresh and CancelBackgroundRefresh change BackgroundRefreshInterval, and RunBackgroundRefresh runs the handler core.OnBackgroundRefresh set, whose BackgroundRefresh.Notify shows its notifications in App.Notifications as Scope.ShowNotification does headless, also under nsgo test -target. The service is process-wide, so tests using it must run one at a time.
func BackgroundRefresh() Option {
	return func(a *App) { a.background = &backgroundRefresh{} }
}

type backgroundRefresh struct {
	mu    sync.Mutex
	every time.Duration
}

func (b *backgroundRefresh) connect(a *App) {
	a.t.Helper()
	host := a.backgroundRunHost()
	host.Schedule = func(every time.Duration) error {
		b.mu.Lock()
		b.every = every
		b.mu.Unlock()
		return nil
	}
	host.Cancel = func() error {
		b.mu.Lock()
		b.every = 0
		b.mu.Unlock()
		return nil
	}
	disconnect, ok := driver.ConnectBackgroundRefreshTest(host)
	if !ok {
		a.t.Fatal("nsgotest: another app owns background refresh; run background refresh tests one at a time")
		return
	}
	atCleanup(a.t, disconnect)
}

// backgroundRunHost is what a run without a view reaches the model through.
func (a *App) backgroundRunHost() *driver.BackgroundRefreshHost {
	return &driver.BackgroundRefreshHost{
		Notify: func(_ context.Context, n driver.Notification) (bool, error) {
			return a.notifyInBackground(n), nil
		},
		CloseNotification: func(id string) error {
			a.closeNotification(id)
			return nil
		},
		DataDir: func() string {
			if a.target != nil {
				a.target.mu.Lock()
				scope := a.target.appScope
				a.target.mu.Unlock()
				if scope != nil {
					return scope.DataDir()
				}
			}
			return a.dataDir
		},
		Store: func() any {
			return a.store
		},
		Secrets: a.Secrets,
	}

}

// BackgroundRefreshInterval is the interval the app last asked background refreshes for with core.ScheduleBackgroundRefresh, MinBackgroundRefreshInterval at least, and 0 before it asked and after core.CancelBackgroundRefresh. It needs the BackgroundRefresh option.
func (a *App) BackgroundRefreshInterval() time.Duration {
	a.t.Helper()
	if a.background == nil {
		a.t.Fatal("nsgotest: BackgroundRefreshInterval needs the BackgroundRefresh option")
		return 0
	}
	a.background.mu.Lock()
	defer a.background.mu.Unlock()
	return a.background.every
}

// RunBackgroundRefresh has the system run the handler core.OnBackgroundRefresh set once, on the test's goroutine, as when its schedule comes due, with ctx as its context: cancel ctx to take the time back as the system does. It settles once the handler returns, and returns the handler's error, or core.ErrNoBackgroundRefreshHandler without one. It needs the BackgroundRefresh option, and runs whether or not the app scheduled refreshes.
func (a *App) RunBackgroundRefresh(ctx context.Context) error {
	a.t.Helper()
	if a.background == nil {
		a.t.Fatal("nsgotest: RunBackgroundRefresh needs the BackgroundRefresh option")
		return nil
	}
	err := driver.RunBackgroundRefresh(ctx)
	if err == driver.ErrNoBackgroundRefreshHandler {
		err = core.ErrNoBackgroundRefreshHandler
	}
	a.Settle()
	return err
}

// notifyInBackground shows or schedules n as the model does a ShowNotification's, while the permission is granted, and reports whether it did.
func (a *App) notifyInBackground(n driver.Notification) bool {
	if a.notificationPermission() != core.NotificationsGranted {
		return false
	}
	a.takeNotification(n)
	return true
}

// BackgroundProcessing has the app run background processing tasks in the model: Env.CanBackgroundProcessing reports true, ScheduleBackgroundProcessing and CancelBackgroundProcessing update BackgroundProcessingRequest, and RunBackgroundProcessing runs the handler core.OnBackgroundProcessing set. The service is process-wide, so tests using it must run one at a time.
func BackgroundProcessing() Option {
	return func(a *App) { a.backgroundProcessing = &backgroundProcessing{} }
}

type backgroundProcessing struct {
	mu      sync.Mutex
	pending bool
	opts    core.BackgroundProcessingOptions
}

func (b *backgroundProcessing) connect(a *App) {
	a.t.Helper()
	host := &driver.BackgroundProcessingHost{
		Schedule: func(opts driver.BackgroundProcessingOptions) error {
			b.mu.Lock()
			b.pending = true
			b.opts = core.BackgroundProcessingOptions{
				Earliest:     opts.Earliest,
				NeedsNetwork: opts.NeedsNetwork,
				NeedsPower:   opts.NeedsPower,
			}
			b.mu.Unlock()
			return nil
		},
		Cancel: func() error {
			b.mu.Lock()
			b.pending = false
			b.opts = core.BackgroundProcessingOptions{}
			b.mu.Unlock()
			return nil
		},
		Notify: func(_ context.Context, n driver.Notification) (bool, error) {
			return a.notifyInBackground(n), nil
		},
		DataDir: func() string {
			if a.target != nil {
				a.target.mu.Lock()
				scope := a.target.appScope
				a.target.mu.Unlock()
				if scope != nil {
					return scope.DataDir()
				}
			}
			return a.dataDir
		},
		Store: func() any {
			return a.store
		},
		Secrets: a.Secrets,
	}
	disconnect, ok := driver.ConnectBackgroundProcessingTest(host)
	if !ok {
		a.t.Fatal("nsgotest: another app owns background processing; run background processing tests one at a time")
		return
	}
	atCleanup(a.t, disconnect)
}

// BackgroundProcessingRequest reports the pending request scheduled by core.ScheduleBackgroundProcessing and whether one is currently pending. It needs the BackgroundProcessing option.
func (a *App) BackgroundProcessingRequest() (core.BackgroundProcessingOptions, bool) {
	a.t.Helper()
	if a.backgroundProcessing == nil {
		a.t.Fatal("nsgotest: BackgroundProcessingRequest needs the BackgroundProcessing option")
		return core.BackgroundProcessingOptions{}, false
	}
	a.backgroundProcessing.mu.Lock()
	defer a.backgroundProcessing.mu.Unlock()
	return a.backgroundProcessing.opts, a.backgroundProcessing.pending
}

// RunBackgroundProcessing runs the handler core.OnBackgroundProcessing set once, on the test's goroutine, with ctx as its context: cancel ctx to reclaim time as the system does. It clears any pending one-shot request, settles once the handler returns, and returns the handler's error or core.ErrNoBackgroundProcessingHandler. It needs the BackgroundProcessing option.
func (a *App) RunBackgroundProcessing(ctx context.Context) error {
	a.t.Helper()
	if a.backgroundProcessing == nil {
		a.t.Fatal("nsgotest: RunBackgroundProcessing needs the BackgroundProcessing option")
		return nil
	}
	a.backgroundProcessing.mu.Lock()
	a.backgroundProcessing.pending = false
	a.backgroundProcessing.opts = core.BackgroundProcessingOptions{}
	a.backgroundProcessing.mu.Unlock()
	err := driver.RunBackgroundProcessing(ctx)
	if err == driver.ErrNoBackgroundProcessingHandler {
		err = core.ErrNoBackgroundProcessingHandler
	}
	a.Settle()
	return err
}

// closeNotification removes the notification called id, shown or scheduled, and every one for "".
func (a *App) closeNotification(id string) {
	if id == "" {
		a.Notifications, a.PendingNotifications = nil, nil
		return
	}
	called := func(n core.Notification) bool { return n.ID == id }
	a.Notifications = slices.DeleteFunc(a.Notifications, called)
	a.PendingNotifications = slices.DeleteFunc(a.PendingNotifications, called)
}
