package core

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ErrPushUnavailable is mobile.ErrPushUnavailable.
var ErrPushUnavailable = fmt.Errorf("nsgo: push needs android.push on Android or apple.push on iOS in nsgo.yaml, and a started app: %w", errors.ErrUnsupported)

// ErrNoPushHandler is mobile.ErrNoPushHandler.
var ErrNoPushHandler = errors.New("nsgo: push needs a handler: call mobile.OnPush in main, before nsgo.Run")

// PushDistributor is mobile.PushDistributor.
type PushDistributor struct {
	// ID is the app's package name, or PushDistributorAPNs.
	ID string
	// Name is what the system calls the app.
	Name string
}

// PushDistributorGMS is mobile.PushDistributorGMS.
const PushDistributorGMS = "com.google.android.gms"

// PushDistributorAPNs is mobile.PushDistributorAPNs.
const PushDistributorAPNs = driver.PushDistributorAPNs

// PushRegistration is mobile.PushRegistration.
type PushRegistration struct {
	// Instance is the registration's app-chosen identifier.
	Instance string
	// Distributor is the distributor's ID.
	Distributor string
	// Active reports whether the distributor answered with an endpoint.
	Active bool
}

// PushEventKind is mobile.PushEventKind.
type PushEventKind string

const (
	// PushRegistered is mobile.PushRegistered.
	PushRegistered PushEventKind = "registered"
	// PushMessage is mobile.PushMessage.
	PushMessage PushEventKind = "message"
	// PushUnregistered is mobile.PushUnregistered.
	PushUnregistered PushEventKind = "unregistered"
	// PushFailed is mobile.PushFailed.
	PushFailed PushEventKind = "failed"
)

// PushFailure is mobile.PushFailure.
type PushFailure string

const (
	// PushFailureInternal is mobile.PushFailureInternal.
	PushFailureInternal PushFailure = "INTERNAL_ERROR"
	// PushFailureNetwork is mobile.PushFailureNetwork.
	PushFailureNetwork PushFailure = "NETWORK"
	// PushFailureAction is mobile.PushFailureAction.
	PushFailureAction PushFailure = "ACTION_REQUIRED"
	// PushFailureVAPID is mobile.PushFailureVAPID.
	PushFailureVAPID PushFailure = "VAPID_REQUIRED"
)

// PushEvent is mobile.PushEvent.
type PushEvent struct {
	Kind PushEventKind
	// Instance is the registration the event is about, by the name the app gave it.
	Instance string
	// Endpoint is where the app's server sends the instance's messages, for PushRegistered. It may be one an earlier event had.
	Endpoint string
	// Message is what the server sent, for PushMessage.
	Message []byte
	// Failure is why the registration failed, for PushFailed.
	Failure PushFailure
}

// PushRun is mobile.PushRun.
type PushRun struct {
	*BackgroundRefresh
	// Events are what the run is for, oldest first.
	Events []PushEvent
}

// OnPush implements mobile.OnPush.
func OnPush(fn func(r *PushRun) error) {
	if fn == nil {
		driver.SetPush(nil)
		return
	}
	driver.SetPush(func(ctx context.Context, host *driver.PushHost, events []driver.PushEvent) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		r := &PushRun{BackgroundRefresh: &BackgroundRefresh{ctx: ctx, host: host.Run}, Events: make([]PushEvent, len(events))}
		for i, e := range events {
			r.Events[i] = PushEvent{Kind: PushEventKind(e.Kind), Instance: e.Instance, Endpoint: e.Endpoint, Message: e.Message, Failure: PushFailure(e.Failure)}
		}
		return fn(r)
	})
}

// PushDistributors implements mobile.PushDistributors.
func PushDistributors() ([]PushDistributor, error) {
	host := driver.CurrentPushHost()
	if host == nil {
		return nil, ErrPushUnavailable
	}
	found, err := host.Distributors()
	if err != nil {
		return nil, pushError(err)
	}
	distributors := make([]PushDistributor, len(found))
	for i, d := range found {
		distributors[i] = PushDistributor(d)
	}
	return distributors, nil
}

// PushRegistrations implements mobile.PushRegistrations.
func PushRegistrations() ([]PushRegistration, error) {
	host := driver.CurrentPushHost()
	if host == nil || host.Registrations == nil {
		return nil, ErrPushUnavailable
	}
	found, err := host.Registrations()
	if err != nil {
		return nil, pushError(err)
	}
	regs := make([]PushRegistration, len(found))
	for i, r := range found {
		regs[i] = PushRegistration(r)
	}
	return regs, nil
}

// maxPushDescription is how many bytes of a registration's description UnifiedPush allows.
const maxPushDescription = 100

// RegisterPush implements mobile.RegisterPush.
func RegisterPush(distributor, instance, description string) error {
	host := driver.CurrentPushHost()
	if host == nil {
		return ErrPushUnavailable
	}
	if !driver.PushHandled() {
		return ErrNoPushHandler
	}
	if distributor == "" || instance == "" {
		return errors.New("nsgo: RegisterPush needs a distributor and an instance")
	}
	if len(description) > maxPushDescription {
		end := maxPushDescription
		for !utf8.RuneStart(description[end]) {
			end--
		}
		description = description[:end]
	}
	return pushError(host.Register(distributor, instance, description))
}

// UnregisterPush implements mobile.UnregisterPush.
func UnregisterPush(instance string) error {
	host := driver.CurrentPushHost()
	if host == nil {
		return ErrPushUnavailable
	}
	return pushError(host.Unregister(instance))
}

// PushSupported implements mobile.PushSupported.
func PushSupported() bool { return driver.CurrentPushHost() != nil }

func pushError(err error) error {
	if errors.Is(err, driver.ErrPushUnavailable) {
		return ErrPushUnavailable
	}
	return err
}
