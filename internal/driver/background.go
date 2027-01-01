package driver

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// ErrBackgroundRefreshUnavailable is what the background refresh API reports where no host runs refreshes: a platform without them, a build that did not declare them, or a call before the backend started.
var ErrBackgroundRefreshUnavailable = errors.New("background refresh is unavailable")

// ErrNoBackgroundRefreshHandler is what RunBackgroundRefresh reports when the app set no handler (core.OnBackgroundRefresh) before the system ran a refresh.
var ErrNoBackgroundRefreshHandler = errors.New("no background refresh handler")

// BackgroundRefreshHost is how core's background refresh reaches the platform outside any surface: Apple's schedulers in process, Android's JobScheduler through the runtime, or nsgotest's model.
type BackgroundRefreshHost struct {
	// Schedule asks the system to run the refresh again and again, no more often than every, replacing what an earlier call asked for.
	Schedule func(every time.Duration) error
	// Cancel stops the runs Schedule asked for.
	Cancel func() error
	// Notify shows n, or schedules it for its At, outside any surface, and reports whether the system took it; it waits no longer than ctx.
	Notify func(ctx context.Context, n Notification) (bool, error)
	// CloseNotification removes the notification called id outside any surface; nil where the platform has no way to.
	CloseNotification func(id string) error
	// DataDir returns the app's data directory, the same one core.Scope.DataDir returns; "" when none.
	DataDir func() string
	// Store returns the app's *core.Store, the same one core.Scope.Storage uses; nil leaves core.BackgroundRefresh.Storage with an in-memory store.
	Store func() any
	// Secrets is the platform's SecretStore, the same one core.Scope.Secrets uses; nil when unavailable.
	Secrets SecretStore
}

var backgroundRefresh struct {
	sync.Mutex
	host *BackgroundRefreshHost
	run  func(context.Context, *BackgroundRefreshHost) error
}

// backgroundRefreshTest is nsgotest's host, which takes the platform's place while a test owns it.
var backgroundRefreshTest atomic.Pointer[BackgroundRefreshHost]

// Platforms can start a task while an earlier one is still running. Refresh and processing each have their own slot.
var backgroundRefreshRunning = make(chan struct{}, 1)

func runBackground[H any](ctx context.Context, slot chan struct{}, run func(context.Context, *H) error, host *H) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case slot <- struct{}{}:
		defer func() { <-slot }()
	}
	// Both cases can be ready when the previous run ends as this one expires.
	if err := ctx.Err(); err != nil {
		return err
	}
	return run(ctx, host)
}

// ConnectBackgroundRefresh installs the platform's host, nil to disconnect it.
func ConnectBackgroundRefresh(h *BackgroundRefreshHost) {
	backgroundRefresh.Lock()
	backgroundRefresh.host = h
	backgroundRefresh.Unlock()
}

// ConnectBackgroundRefreshTest installs a test's host until the returned function disconnects it. The second result is false while another test owns it.
func ConnectBackgroundRefreshTest(h *BackgroundRefreshHost) (func(), bool) {
	if !backgroundRefreshTest.CompareAndSwap(nil, h) {
		return nil, false
	}
	return func() { backgroundRefreshTest.CompareAndSwap(h, nil) }, true
}

// CurrentBackgroundRefreshHost is the test's host while a test owns it, else the platform's, nil where none runs refreshes.
func CurrentBackgroundRefreshHost() *BackgroundRefreshHost {
	if h := backgroundRefreshTest.Load(); h != nil {
		return h
	}
	backgroundRefresh.Lock()
	defer backgroundRefresh.Unlock()
	return backgroundRefresh.host
}

// SetBackgroundRefresh sets what a run does, core's wrapper of the app's handler, which reaches the host a run is for.
func SetBackgroundRefresh(run func(context.Context, *BackgroundRefreshHost) error) {
	backgroundRefresh.Lock()
	backgroundRefresh.run = run
	backgroundRefresh.Unlock()
}

// BackgroundRefreshHandled reports whether the app set a handler, which a platform registers its scheduler's task for.
func BackgroundRefreshHandled() bool {
	backgroundRefresh.Lock()
	defer backgroundRefresh.Unlock()
	return backgroundRefresh.run != nil
}

// RunBackgroundRefresh runs the app's handler once after any earlier refresh. If the platform cancels ctx before the handler starts, it returns ctx.Err() without waiting.
// It returns the handler's error, ErrNoBackgroundRefreshHandler without one and ErrBackgroundRefreshUnavailable without a host.
func RunBackgroundRefresh(ctx context.Context) error {
	backgroundRefresh.Lock()
	run := backgroundRefresh.run
	backgroundRefresh.Unlock()
	if run == nil {
		return ErrNoBackgroundRefreshHandler
	}
	host := CurrentBackgroundRefreshHost()
	if host == nil {
		return ErrBackgroundRefreshUnavailable
	}
	return runBackground(ctx, backgroundRefreshRunning, run, host)
}

// ErrBackgroundProcessingUnavailable is what the background processing API reports where no host runs processing tasks: a platform without them, a build that did not declare them, or a call before the backend started.
var ErrBackgroundProcessingUnavailable = errors.New("background processing is unavailable")

// ErrNoBackgroundProcessingHandler is what RunBackgroundProcessing reports when the app set no handler (core.OnBackgroundProcessing) before the system ran a processing task.
var ErrNoBackgroundProcessingHandler = errors.New("no background processing handler")

// BackgroundProcessingOptions configures a long background processing run: earliest start delay and network/external-power constraints.
type BackgroundProcessingOptions struct {
	Earliest     time.Duration
	NeedsNetwork bool
	NeedsPower   bool
}

// BackgroundProcessingHost is how core's background processing reaches the platform outside any surface: iOS/tvOS BGProcessingTask, Android constrained JobScheduler job, or nsgotest's model.
type BackgroundProcessingHost struct {
	Schedule func(opts BackgroundProcessingOptions) error
	Cancel   func() error
	Notify   func(ctx context.Context, n Notification) (bool, error)
	DataDir  func() string
	Store    func() any
	Secrets  SecretStore
}

var backgroundProcessing struct {
	sync.Mutex
	host *BackgroundProcessingHost
	run  func(context.Context, *BackgroundProcessingHost) error
}

var backgroundProcessingTest atomic.Pointer[BackgroundProcessingHost]

var backgroundProcessingRunning = make(chan struct{}, 1)

// ConnectBackgroundProcessing installs the platform's processing host, nil to disconnect it.
func ConnectBackgroundProcessing(h *BackgroundProcessingHost) {
	backgroundProcessing.Lock()
	backgroundProcessing.host = h
	backgroundProcessing.Unlock()
}

// ConnectBackgroundProcessingTest installs a test's processing host until the returned function disconnects it. The second result is false while another test owns it.
func ConnectBackgroundProcessingTest(h *BackgroundProcessingHost) (func(), bool) {
	if !backgroundProcessingTest.CompareAndSwap(nil, h) {
		return nil, false
	}
	return func() { backgroundProcessingTest.CompareAndSwap(h, nil) }, true
}

// CurrentBackgroundProcessingHost is the test's processing host while a test owns it, else the platform's, nil where none runs processing tasks.
func CurrentBackgroundProcessingHost() *BackgroundProcessingHost {
	if h := backgroundProcessingTest.Load(); h != nil {
		return h
	}
	backgroundProcessing.Lock()
	defer backgroundProcessing.Unlock()
	return backgroundProcessing.host
}

// SetBackgroundProcessing sets what a processing run does, core's wrapper of the app's handler.
func SetBackgroundProcessing(run func(context.Context, *BackgroundProcessingHost) error) {
	backgroundProcessing.Lock()
	backgroundProcessing.run = run
	backgroundProcessing.Unlock()
}

// BackgroundProcessingHandled reports whether the app set a processing handler.
func BackgroundProcessingHandled() bool {
	backgroundProcessing.Lock()
	defer backgroundProcessing.Unlock()
	return backgroundProcessing.run != nil
}

// RunBackgroundProcessing runs the app's handler once after any earlier processing run. If the platform cancels ctx before the handler starts, it returns ctx.Err() without waiting.
func RunBackgroundProcessing(ctx context.Context) error {
	backgroundProcessing.Lock()
	run := backgroundProcessing.run
	backgroundProcessing.Unlock()
	if run == nil {
		return ErrNoBackgroundProcessingHandler
	}
	host := CurrentBackgroundProcessingHost()
	if host == nil {
		return ErrBackgroundProcessingUnavailable
	}
	return runBackground(ctx, backgroundProcessingRunning, run, host)
}
