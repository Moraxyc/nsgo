//go:build ios

package ios

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/appstartup"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// pushInstancesKey keeps the registered instances and their endpoints, as JSON, in the app's user defaults.
const pushInstancesKey = "NSGoPushInstances"

var pushRegistered = pushInstances{
	load: func() map[string]string {
		kept := map[string]string{}
		apple.WithPool(func() {
			if stored := apple.GoString(pushDefaults().Send(sel("stringForKey:"), apple.NSString(pushInstancesKey))); stored != "" {
				_ = json.Unmarshal([]byte(stored), &kept)
			}
		})
		return kept
	},
	save: func(kept map[string]string) {
		b, err := json.Marshal(kept)
		if err != nil {
			return
		}
		apple.WithPool(func() {
			pushDefaults().Send(sel("setObject:forKey:"), apple.NSString(string(b)), apple.NSString(pushInstancesKey))
		})
	},
}

func pushDefaults() objc.ID {
	return objc.ID(apple.Class("NSUserDefaults")).Send(sel("standardUserDefaults"))
}

// declaresPush reports whether nsgo.yaml sets apple.push, which gives the app the entitlement Apple's service asks for.
func declaresPush() bool {
	return objc.ID(apple.Class("NSBundle")).Send(sel("mainBundle")).Send(sel("objectForInfoDictionaryKey:"), apple.NSString(appstartup.PushKey)) != 0
}

// pushMethods are the app delegate's methods Apple's service answers through, which only an app with apple.push has, as App Store Connect warns about them in others.
func pushMethods() []objc.MethodDef {
	if !declaresPush() {
		return nil
	}
	return []objc.MethodDef{
		{Cmd: sel("application:didRegisterForRemoteNotificationsWithDeviceToken:"), Fn: pushTokenReceived},
		{Cmd: sel("application:didFailToRegisterForRemoteNotificationsWithError:"), Fn: pushTokenRefused},
	}
}

// pushApplication returns UIKit's application, a variable so tests stand in for it.
var pushApplication = func() objc.ID {
	return objc.ID(apple.Class("UIApplication")).Send(sel("sharedApplication"))
}

// connectPush connects Apple's push service as the one distributor of core's push API.
func connectPush(storage apple.BackgroundRefreshStorage) {
	secrets := storage.Secrets
	if secrets == nil {
		secrets = apple.Keychain{}
	}
	driver.ConnectPush(&driver.PushHost{
		Run: &driver.BackgroundRefreshHost{
			Notify: apple.BackgroundRefreshNotify,
			CloseNotification: func(id string) error {
				apple.WithPool(func() { apple.CloseNotification(id) })
				return nil
			},
			DataDir: storage.DataDir,
			Store:   storage.Store,
			Secrets: secrets,
		},
		Distributors: func() ([]driver.PushDistributor, error) {
			return []driver.PushDistributor{{ID: driver.PushDistributorAPNs, Name: "Apple Push Notification service"}}, nil
		},
		Registrations: func() ([]driver.PushRegistration, error) { return pushRegistered.registrations(), nil },
		Register: func(distributor, instance, _ string) error {
			if distributor != driver.PushDistributorAPNs {
				return fmt.Errorf("ios: no push distributor %q: iOS has only %s", distributor, driver.PushDistributorAPNs)
			}
			pushRegistered.add(instance)
			apple.OnMain(func() { pushApplication().Send(sel("registerForRemoteNotifications")) })
			return nil
		},
		Unregister: func(instance string) error {
			if pushRegistered.remove(instance) {
				apple.OnMain(func() { pushApplication().Send(sel("unregisterForRemoteNotifications")) })
			}
			return nil
		},
	})
}

var apnsSandboxed = sync.OnceValue(func() bool {
	if isSimulatorEnv(os.Getenv) {
		return true
	}
	bundle := apple.GoString(objc.ID(apple.Class("NSBundle")).Send(sel("mainBundle")).Send(sel("bundlePath")))
	profile, err := os.ReadFile(filepath.Join(bundle, "embedded.mobileprovision"))
	return err == nil && apnsSandbox(profile)
})

func pushTokenReceived(_ objc.ID, _ objc.SEL, _, token objc.ID) {
	runPush(pushRegistered.registered(apnsEndpoint(apple.Bytes(token), apnsSandboxed())))
}

func pushTokenRefused(_ objc.ID, _ objc.SEL, _, failure objc.ID) {
	fmt.Fprintln(os.Stderr, "nsgo: push registration:", apple.GoString(failure.Send(sel("localizedDescription"))))
	reason := "INTERNAL_ERROR"
	if apple.GoString(failure.Send(sel("domain"))) == "NSURLErrorDomain" {
		reason = "NETWORK"
	}
	runPush(pushRegistered.failed(reason))
}

// runPush, on the main thread, runs the app's handler for events on a goroutine of its own, keeping the app running meanwhile should the user leave it.
func runPush(events []driver.PushEvent) {
	if len(events) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	task := apple.BeginBackgroundTask("NSGo push", cancel)
	go func() {
		defer task.End()
		defer cancel()
		if err := driver.RunPush(ctx, events); err != nil {
			fmt.Fprintln(os.Stderr, "nsgo: push:", err)
		}
	}()
}
