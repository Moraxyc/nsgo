package mobile

import "github.com/nsgo-dev/nsgo/core"

type (
	// PushDistributor receives the app's push messages: on Android an app on
	// the device that does so through UnifiedPush (https://unifiedpush.org),
	// such as ntfy, and on iOS Apple's push service.
	PushDistributor = core.PushDistributor

	// PushRegistration is a stored registration for an instance and
	// whether its distributor has returned an endpoint.
	PushRegistration = core.PushRegistration

	// PushRun is one run of the handler OnPush sets. Like a background refresh
	// it reaches the app's storage, secrets and notifications without a view.
	PushRun = core.PushRun

	// PushEvent is what a distributor said of one of the app's registrations.
	PushEvent = core.PushEvent

	// PushEventKind tells the push events apart.
	PushEventKind = core.PushEventKind

	// PushFailure says why a distributor refused a registration.
	PushFailure = core.PushFailure
)

// PushDistributorGMS is the ID PushDistributors gives Google Play services or
// microG when nsgo.yaml sets android.fcm. Each instance registered with it
// gets a Web Push endpoint delivered through FCM, directly or via a gateway.
const PushDistributorGMS = core.PushDistributorGMS

// PushDistributorAPNs is the ID PushDistributors gives the Apple Push
// Notification service, the one distributor on iOS. Its endpoint is the URL the
// app's server posts to with the app's APNs key, in the sandbox for a build
// signed for development, and the same one for every instance, as Apple's
// service knows only the app. The system shows the notifications itself, so the
// handler hears no PushMessage; a press reaches cx.OnNotificationPress with the
// apns-collapse-id the server sent.
const PushDistributorAPNs = core.PushDistributorAPNs

const (
	// PushRegistered gives the instance's endpoint, for the app's server.
	PushRegistered = core.PushRegistered
	// PushMessage brings a message the server sent.
	PushMessage = core.PushMessage
	// PushUnregistered says that the distributor ended the registration, so its
	// endpoint takes no more messages.
	PushUnregistered = core.PushUnregistered
	// PushFailed answers a registration the distributor refused.
	PushFailed = core.PushFailed
)

const (
	// PushFailureInternal has no cause the app can act on; it may ask again.
	PushFailureInternal = core.PushFailureInternal
	// PushFailureNetwork asks the app to register again once there is a network.
	PushFailureNetwork = core.PushFailureNetwork
	// PushFailureAction needs the user to do something in the distributor.
	PushFailureAction = core.PushFailureAction
	// PushFailureVAPID comes from a distributor that serves only servers with a
	// VAPID key, which RegisterPush does not take.
	PushFailureVAPID = core.PushFailureVAPID
)

var (
	// ErrPushUnavailable reports that the app cannot receive push messages: it
	// runs on neither Android nor iOS, or nsgo.yaml has no android.push or
	// apple.push.
	ErrPushUnavailable = core.ErrPushUnavailable

	// ErrNoPushHandler reports a registration in an app that set no handler.
	ErrNoPushHandler = core.ErrNoPushHandler
)

// OnPush sets fn to run when a distributor has something for the app: an
// endpoint, a message, or the end of a registration. Set it in main, before
// nsgo.Run: Android starts the app without its views for an event that finds it
// closed, and views that start meanwhile show the same process.
//
// fn runs on a goroutine of its own, one run at a time, also while the app's
// views show. Events that come during a run wait for the next. Return soon after
// r.Context ends. After an error Android gives the events to a later run, a few
// times at most, so fn may see an event again.
func OnPush(fn func(r *PushRun) error) { core.OnPush(fn) }

// PushSupported reports whether the app can receive push messages: on Android
// with android.push in nsgo.yaml, though perhaps with no distributor installed,
// and on iOS with apple.push.
func PushSupported() bool { return core.PushSupported() }

// PushDistributors lists the distributors the device has. It waits for
// the system's answer, so call it off the engine's goroutine.
func PushDistributors() ([]PushDistributor, error) { return core.PushDistributors() }

// PushRegistrations lists the app's stored registrations and
// whether each has received an endpoint from its distributor. It waits for the
// system's answer, so call it off the engine's goroutine.
func PushRegistrations() ([]PushRegistration, error) { return core.PushRegistrations() }

// RegisterPush asks the distributor with the ID distributor for an endpoint for
// instance, the app's own name for the registration, such as an account's ID.
// OnPush's handler hears the answer. The distributor may show the first 100 bytes
// of description to the user.
//
// Registrations outlive the app. Register them again each time the app starts,
// as a distributor may have lost them: one that has not answers with the
// endpoint it gave. Another distributor takes the instance over from its last.
func RegisterPush(distributor, instance, description string) error {
	return core.RegisterPush(distributor, instance, description)
}

// UnregisterPush ends the registration of instance, if there is one. No event
// answers it. On iOS the endpoint works until the last instance ends, so also
// tell the server to stop.
func UnregisterPush(instance string) error { return core.UnregisterPush(instance) }
