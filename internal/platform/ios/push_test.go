//go:build ios && nsgotest

package ios

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestPushThroughAppleService(t *testing.T) {
	calls := make(chan string, 4)
	app := objc.ID(register("NsgoTestPushApplication", apple.Class("NSObject"), nil, []objc.MethodDef{
		{Cmd: sel("registerForRemoteNotifications"), Fn: func(objc.ID, objc.SEL) { calls <- "register" }},
		{Cmd: sel("unregisterForRemoteNotifications"), Fn: func(objc.ID, objc.SEL) { calls <- "unregister" }},
	})).Send(sel("new"))
	system := pushApplication
	pushApplication = func() objc.ID { return app }
	events := make(chan []driver.PushEvent, 4)
	driver.SetPush(func(_ context.Context, host *driver.PushHost, got []driver.PushEvent) error {
		if host.Run.Notify == nil || host.Run.CloseNotification == nil || host.Run.Secrets == nil {
			t.Error("the handler lacks notifications or secrets")
		}
		events <- got
		return nil
	})
	connectPush(apple.BackgroundRefreshStorage{})
	t.Cleanup(func() {
		driver.ConnectPush(nil)
		driver.SetPush(nil)
		pushApplication = system
		pushDefaults().Send(sel("removeObjectForKey:"), apple.NSString(pushInstancesKey))
	})
	host := driver.CurrentPushHost()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-calls:
			if got != want {
				t.Fatalf("UIKit was asked to %s, want %s", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("UIKit was not asked to %s", want)
		}
	}
	heard := func(want ...driver.PushEvent) {
		t.Helper()
		select {
		case got := <-events:
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("events %+v, want %+v", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the handler did not run")
		}
	}

	if err := host.Register("io.heckel.ntfy", "alice", ""); err == nil {
		t.Error("registered with a distributor iOS lacks")
	}
	if err := host.Register(driver.PushDistributorAPNs, "alice", ""); err != nil {
		t.Fatal(err)
	}
	expect("register")
	onMainSync(func() { pushTokenReceived(0, 0, 0, apple.NSData([]byte{0xab, 0x01})) })
	heard(driver.PushEvent{Kind: "registered", Instance: "alice", Endpoint: apnsEndpoint([]byte{0xab, 0x01}, apnsSandboxed())})
	if regs, err := host.Registrations(); err != nil || !reflect.DeepEqual(regs, []driver.PushRegistration{{Instance: "alice", Distributor: driver.PushDistributorAPNs, Active: true}}) {
		t.Errorf("registrations %+v: %v", regs, err)
	}

	if err := host.Register(driver.PushDistributorAPNs, "alice", ""); err != nil {
		t.Fatal(err)
	}
	expect("register")
	onMainSync(func() {
		offline := objc.ID(apple.Class("NSError")).Send(sel("errorWithDomain:code:userInfo:"), apple.NSString("NSURLErrorDomain"), -1009, objc.ID(0))
		pushTokenRefused(0, 0, 0, offline)
	})
	heard(driver.PushEvent{Kind: "failed", Instance: "alice", Failure: "NETWORK"})

	if err := host.Unregister("alice"); err != nil {
		t.Fatal(err)
	}
	expect("unregister")
}
