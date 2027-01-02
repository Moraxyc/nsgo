package driver

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
)

// ErrPushUnavailable is what the push API reports where no host receives push messages: a platform without them, a build that did not declare them, or a call before the backend started.
var ErrPushUnavailable = errors.New("push is unavailable")

// ErrNoPushHandler is what RunPush reports when the app set no handler (mobile.OnPush).
var ErrNoPushHandler = errors.New("no push handler")

// PushDistributorAPNs is core's PushDistributorAPNs.
const PushDistributorAPNs = "com.apple.push"

// PushDistributor is core's PushDistributor.
type PushDistributor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PushRegistration is core's PushRegistration.
type PushRegistration struct {
	Instance    string `json:"instance"`
	Distributor string `json:"distributor"`
	Active      bool   `json:"active"`
}

// PushEvent is core's PushEvent, with its kind and failure as the platform names them.
type PushEvent struct {
	Kind     string `json:"kind"`
	Instance string `json:"instance"`
	Endpoint string `json:"endpoint"`
	Message  []byte `json:"message"`
	Failure  string `json:"reason"`
}

// PushHost is how core's push API reaches the platform outside any surface: Android's UnifiedPush distributors, Apple's push service or nsgotest's model.
type PushHost struct {
	// Run is what the handler reaches the platform through.
	Run *BackgroundRefreshHost
	// Distributors lists what can receive the app's messages.
	Distributors func() ([]PushDistributor, error)
	// Registrations lists the stored push registrations and whether each received an endpoint.
	Registrations func() ([]PushRegistration, error)
	// Register asks distributor for an endpoint for instance, which an event answers.
	Register func(distributor, instance, description string) error
	// Unregister ends instance's registration.
	Unregister func(instance string) error
}

var push struct {
	sync.Mutex
	host *PushHost
	run  func(context.Context, *PushHost, []PushEvent) error
}

var pushTest atomic.Pointer[PushHost]

var pushRunning = make(chan struct{}, 1)

// ConnectPush installs the platform's push host, nil to disconnect it.
func ConnectPush(h *PushHost) {
	push.Lock()
	push.host = h
	push.Unlock()
}

// ConnectPushTest installs a test's push host until the returned function disconnects it. The second result is false while another test owns it.
func ConnectPushTest(h *PushHost) (func(), bool) {
	if !pushTest.CompareAndSwap(nil, h) {
		return nil, false
	}
	return func() { pushTest.CompareAndSwap(h, nil) }, true
}

// CurrentPushHost is the test's push host while a test owns it, else the platform's, nil where none receives messages.
func CurrentPushHost() *PushHost {
	if h := pushTest.Load(); h != nil {
		return h
	}
	push.Lock()
	defer push.Unlock()
	return push.host
}

// SetPush sets what a run does, core's wrapper of the app's handler.
func SetPush(run func(context.Context, *PushHost, []PushEvent) error) {
	push.Lock()
	push.run = run
	push.Unlock()
}

// PushHandled reports whether the app set a handler.
func PushHandled() bool {
	push.Lock()
	defer push.Unlock()
	return push.run != nil
}

// RunPush runs the app's handler for events, after any earlier run. If the platform cancels ctx before the handler starts, it returns ctx.Err() without waiting.
func RunPush(ctx context.Context, events []PushEvent) error {
	push.Lock()
	run := push.run
	push.Unlock()
	if run == nil {
		return ErrNoPushHandler
	}
	host := CurrentPushHost()
	if host == nil {
		return ErrPushUnavailable
	}
	return runBackground(ctx, pushRunning, func(ctx context.Context, h *PushHost) error { return run(ctx, h, events) }, host)
}
