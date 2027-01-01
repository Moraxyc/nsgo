package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// MinBackgroundRefreshInterval is the shortest interval ScheduleBackgroundRefresh asks for: Android's shortest period, which NSGo keeps on every platform.
const MinBackgroundRefreshInterval = 15 * time.Minute

// ErrBackgroundRefreshUnavailable is what ScheduleBackgroundRefresh, CancelBackgroundRefresh and BackgroundRefresh.Notify report where Env.CanBackgroundRefresh is false.
var ErrBackgroundRefreshUnavailable = fmt.Errorf("nsgo: background refresh needs macOS, watchOS, or iOS, tvOS or Android with background.refresh in nsgo.yaml, and a started app: %w", errors.ErrUnsupported)

// ErrNoBackgroundRefreshHandler is what ScheduleBackgroundRefresh reports in an app that set no handler with OnBackgroundRefresh.
var ErrNoBackgroundRefreshHandler = errors.New("nsgo: background refresh needs a handler: call core.OnBackgroundRefresh in main, before nsgo.Run")

// ErrBackgroundProcessingUnavailable is what ScheduleBackgroundProcessing and CancelBackgroundProcessing report where Env.CanBackgroundProcessing is false.
var ErrBackgroundProcessingUnavailable = fmt.Errorf("nsgo: background processing needs iOS, tvOS or Android with background.processing in nsgo.yaml, and a started app: %w", errors.ErrUnsupported)

// ErrNoBackgroundProcessingHandler is what ScheduleBackgroundProcessing reports in an app that set no handler with OnBackgroundProcessing.
var ErrNoBackgroundProcessingHandler = errors.New("nsgo: background processing needs a handler: call core.OnBackgroundProcessing in main, before nsgo.Run")

// BackgroundProcessingOptions configures a long background processing run requested with ScheduleBackgroundProcessing.
type BackgroundProcessingOptions struct {
	// Earliest is the shortest wait before the system starts the task (0 means whenever constraints are met).
	Earliest time.Duration
	// NeedsNetwork asks the system to wait for network connectivity before starting the task.
	NeedsNetwork bool
	// NeedsPower asks the system to wait until the device is connected to external power / charging.
	NeedsPower bool
}

// BackgroundRefresh is one run of the handler OnBackgroundRefresh sets, in the time the system grants the app.
type BackgroundRefresh struct {
	ctx       context.Context
	host      *driver.BackgroundRefreshHost
	storeOnce sync.Once
	store     *Store
}

// Context ends as the system takes the app's time back, or as the handler returns: give it to the network requests the handler makes, and return soon after it ends.
func (r *BackgroundRefresh) Context() context.Context { return r.ctx }

// Storage returns the app's key-value storage, backed by the same store Scope.Storage uses, without a view. Changes persist as Scope.Storage's do and update any views running in the same process.
func (r *BackgroundRefresh) Storage() Storage {
	r.storeOnce.Do(func() {
		if r.host != nil && r.host.Store != nil {
			if s, ok := r.host.Store().(*Store); ok && s != nil {
				r.store = s
			}
		}
		if r.store == nil {
			r.store = NewStore(nil)
		}
	})
	return Storage{store: r.store}
}

// DataDir returns the directory the app keeps its files in, the same directory Scope.DataDir returns, without a view; "" where the target has none.
func (r *BackgroundRefresh) DataDir() string {
	if r.host == nil || r.host.DataDir == nil {
		return ""
	}
	return r.host.DataDir()
}

// Secrets returns the app's secure store under its default service, backed by the same keychain or keystore Scope.Secrets uses, without a view.
//
// On iOS and tvOS (and macOS's data protection keychain), background refresh tasks often run while the device is locked: write credentials the handler must read with SecretAfterFirstUnlock or SecretAfterFirstUnlockThisDeviceOnly, because the default accessibility (SecretWhenUnlocked) is unreadable while locked.
func (r *BackgroundRefresh) Secrets() Secrets {
	var store driver.SecretStore
	if r.host != nil {
		store = r.host.Secrets
	}
	return Secrets{Service: secretService(), store: store}
}

// Notify shows n, or schedules it for its At, as Scope.ShowNotification does, without a view: it reports whether the system took it, false without the notification permission, which only the app's views can ask for. It returns ErrNotification for n ShowNotification refuses, and the context's error once it ends. Presses and actions reach Scope.OnNotificationPress and OnNotificationAction as the app's views start.
func (r *BackgroundRefresh) Notify(n Notification) (shown bool, err error) {
	dn, err := n.driverNotification(time.Now())
	if err != nil {
		return false, err
	}
	if err := r.ctx.Err(); err != nil {
		return false, err
	}
	shown, err = r.host.Notify(r.ctx, dn)
	return shown, backgroundRefreshError(err)
}

// CloseNotification removes the notification called id, as Scope.CloseNotification does, without a view: one that no longer matters, such as a message read elsewhere. It returns ErrBackgroundRefreshUnavailable where the platform cannot, which so far is everywhere but Android.
func (r *BackgroundRefresh) CloseNotification(id string) error {
	if r.host == nil || r.host.CloseNotification == nil {
		return ErrBackgroundRefreshUnavailable
	}
	return backgroundRefreshError(r.host.CloseNotification(id))
}

// OnBackgroundRefresh sets fn to run each time the system grants the app time in the background, as ScheduleBackgroundRefresh asks: on iOS and tvOS through BGTaskScheduler's app refresh tasks, on Android through a periodic JobScheduler job that waits for a network, and on macOS through NSBackgroundActivityScheduler while the app runs. Set it in main, before nsgo.Run, so it is ready when the system starts the app for a run: iOS and Android then run fn without the app's views, and iOS registers its task only during launch.
//
// fn runs on a goroutine of its own, never on the engine's, one run at a time, also while the app's views show; reach them through a Scope's Post. It may update widgets (widget.Update) and show notifications (BackgroundRefresh.Notify), and returns once its work is done or r.Context ends: an error tells iOS the run failed and has Android retry it sooner. Each run keeps the schedule.
func OnBackgroundRefresh(fn func(r *BackgroundRefresh) error) {
	if fn == nil {
		driver.SetBackgroundRefresh(nil)
		return
	}
	driver.SetBackgroundRefresh(func(ctx context.Context, host *driver.BackgroundRefreshHost) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		return fn(&BackgroundRefresh{ctx: ctx, host: host})
	})
}

// ScheduleBackgroundRefresh asks the system to run OnBackgroundRefresh's handler again and again, no more often than every, MinBackgroundRefreshInterval at least, replacing what an earlier call asked for. The system picks the times, often later than asked, and fewer while the battery is low or the user rarely opens the app; Android waits for a network. The schedule outlives the app on iOS, tvOS and Android, across restarts of the device on Android, until CancelBackgroundRefresh; macOS keeps it only while the app runs, so call it as the app starts. Call it once the app has started, from its views or the handler: before nsgo.Run it reports ErrBackgroundRefreshUnavailable.
func ScheduleBackgroundRefresh(every time.Duration) error {
	host := driver.CurrentBackgroundRefreshHost()
	if host == nil {
		return ErrBackgroundRefreshUnavailable
	}
	if !driver.BackgroundRefreshHandled() {
		return ErrNoBackgroundRefreshHandler
	}
	return backgroundRefreshError(host.Schedule(max(every, MinBackgroundRefreshInterval)))
}

// CancelBackgroundRefresh stops the runs ScheduleBackgroundRefresh asked for; one that has started goes on until its handler returns.
func CancelBackgroundRefresh() error {
	host := driver.CurrentBackgroundRefreshHost()
	if host == nil {
		return ErrBackgroundRefreshUnavailable
	}
	return backgroundRefreshError(host.Cancel())
}

func backgroundRefreshError(err error) error {
	if errors.Is(err, driver.ErrBackgroundRefreshUnavailable) {
		return ErrBackgroundRefreshUnavailable
	}
	if errors.Is(err, driver.ErrBackgroundProcessingUnavailable) {
		return ErrBackgroundProcessingUnavailable
	}
	return err
}

// CanBackgroundRefresh reports whether ScheduleBackgroundRefresh runs OnBackgroundRefresh's handler here: on macOS and watchOS, on iOS, tvOS and Android in an app built with background.refresh in nsgo.yaml (including embedded iOS hosts whose Info.plist permits the task), or in a test app with nsgotest.BackgroundRefresh. Elsewhere (Windows, Linux, the web, HarmonyOS, mini programs and the terminal) it is false.
func (e *Env) CanBackgroundRefresh() bool {
	return driver.CurrentBackgroundRefreshHost() != nil
}

// OnBackgroundProcessing sets fn to run when the system grants the app a longer processing window requested by ScheduleBackgroundProcessing: on iOS and tvOS through BGTaskScheduler's BGProcessingTask, and on Android through a constrained JobScheduler job. Set it in main, before nsgo.Run, so it is ready when the system starts the app without views.
//
// fn runs on a goroutine of its own, one processing run at a time, with the same Storage, DataDir, Secrets and Notify access as OnBackgroundRefresh. Return nil on success or an error to ask the system to retry.
func OnBackgroundProcessing(fn func(r *BackgroundRefresh) error) {
	if fn == nil {
		driver.SetBackgroundProcessing(nil)
		return
	}
	driver.SetBackgroundProcessing(func(ctx context.Context, host *driver.BackgroundProcessingHost) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		return fn(&BackgroundRefresh{
			ctx: ctx,
			host: &driver.BackgroundRefreshHost{
				Notify:  host.Notify,
				DataDir: host.DataDir,
				Store:   host.Store,
				Secrets: host.Secrets,
			},
		})
	})
}

// ScheduleBackgroundProcessing asks the system for a one-time longer processing run matching opts, replacing any pending processing request. Call it once the app has started; before nsgo.Run or without background.processing in nsgo.yaml it reports ErrBackgroundProcessingUnavailable.
func ScheduleBackgroundProcessing(opts BackgroundProcessingOptions) error {
	host := driver.CurrentBackgroundProcessingHost()
	if host == nil {
		return ErrBackgroundProcessingUnavailable
	}
	if !driver.BackgroundProcessingHandled() {
		return ErrNoBackgroundProcessingHandler
	}
	if opts.Earliest < 0 {
		opts.Earliest = 0
	}
	return backgroundRefreshError(host.Schedule(driver.BackgroundProcessingOptions{
		Earliest:     opts.Earliest,
		NeedsNetwork: opts.NeedsNetwork,
		NeedsPower:   opts.NeedsPower,
	}))
}

// CancelBackgroundProcessing cancels any pending processing request from ScheduleBackgroundProcessing; a run already underway continues until its handler returns.
func CancelBackgroundProcessing() error {
	host := driver.CurrentBackgroundProcessingHost()
	if host == nil {
		return ErrBackgroundProcessingUnavailable
	}
	return backgroundRefreshError(host.Cancel())
}

// CanBackgroundProcessing reports whether ScheduleBackgroundProcessing runs OnBackgroundProcessing's handler here: on iOS, tvOS and Android in an app built with background.processing in nsgo.yaml (including embedded iOS hosts whose Info.plist permits the task), or in a test app with nsgotest.BackgroundProcessing.
func (e *Env) CanBackgroundProcessing() bool {
	return driver.CurrentBackgroundProcessingHost() != nil
}
