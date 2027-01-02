package android

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestBackgroundRefreshCommandsAndRuns drives the Android host of core's background refresh as BackgroundRefreshService does: a schedule and its cancel, a run whose handler shows a notification the runtime answers, and a run the system stops.
func TestBackgroundRefreshCommandsAndRuns(t *testing.T) {
	var mu sync.Mutex
	var sent []backgroundCommand
	commands := make(chan backgroundCommand, 16)
	b := newBackgroundRefresh(func(msg []byte) error {
		var c backgroundCommand
		if err := json.Unmarshal(msg, &c); err != nil {
			t.Errorf("command %s: %v", msg, err)
		}
		mu.Lock()
		sent = append(sent, c)
		mu.Unlock()
		commands <- c
		return nil
	}, nil, nil, nil)
	host := b.host()
	// A schedule returns what the runtime answers: the job scheduled, the service undeclared, or the system's refusal.
	for _, tc := range []struct {
		answer string
		want   func(error) bool
	}{
		{"", func(err error) bool { return err == nil }},
		{backgroundUnavailable, func(err error) bool { return errors.Is(err, driver.ErrBackgroundRefreshUnavailable) }},
		{"the system refused the job", func(err error) bool { return err != nil && strings.Contains(err.Error(), "refused") }},
	} {
		result := make(chan error, 1)
		go func() { result <- host.Schedule(30 * time.Minute) }()
		c := <-commands
		if c.Op != "schedule" || c.Interval != (30*time.Minute).Milliseconds() || c.Seq == 0 {
			t.Errorf("schedule sent %+v", c)
		}
		answer, _ := json.Marshal(backgroundReport{Op: "scheduled", Seq: c.Seq, Error: tc.answer})
		b.report(answer)
		if err := <-result; !tc.want(err) {
			t.Errorf("schedule answered %q returned %v", tc.answer, err)
		}
	}
	if err := host.Cancel(); err != nil {
		t.Fatal(err)
	}
	if c := <-commands; c.Op != "cancel" {
		t.Errorf("cancel sent %+v", c)
	}

	disconnect, ok := driver.ConnectBackgroundRefreshTest(host)
	if !ok {
		t.Fatal("another test owns background refresh")
	}
	defer disconnect()
	defer b.close()
	notified := make(chan bool, 1)
	driver.SetBackgroundRefresh(func(ctx context.Context, h *driver.BackgroundRefreshHost) error {
		shown, err := h.Notify(ctx, driver.Notification{ID: "cluster:prod", Title: "prod", At: time.UnixMilli(1_900_000_000_000),
			Actions: []driver.NotificationAction{{ID: "open", Title: "Open"}}})
		notified <- err == nil && shown
		<-ctx.Done()
		return ctx.Err()
	})
	defer driver.SetBackgroundRefresh(nil)

	b.report([]byte(`{"op":"run","run":7}`))
	c := <-commands
	if c.Op != "notify" || c.ID != "cluster:prod" || c.At != 1_900_000_000_000 || !strings.Contains(c.Actions, `"id":"open"`) || c.Seq == 0 {
		t.Fatalf("notify sent %+v", c)
	}
	b.report([]byte(`{"op":"notified","seq":` + jsonNumber(c.Seq) + `,"shown":true}`))
	// Wait for Notify to consume the buffered reply before cancellation can win its select.
	select {
	case shown := <-notified:
		if !shown {
			t.Fatal("Notify did not report a shown notification")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not receive the notification reply")
	}
	b.report([]byte(`{"op":"stop","run":7}`))
	select {
	case c := <-commands:
		if c.Op != "done" || c.Run != 7 || c.OK {
			t.Errorf("a stopped run ended with %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stopped run did not finish")
	}
}

// TestBackgroundRefreshWithoutHandlerOrRuntime holds the Android host to ending what cannot go on: a run in an app without a handler ends as done and cancels its job rather than have JobScheduler retry it, and a schedule waiting for an answer returns once the runtime is gone.
func TestBackgroundRefreshWithoutHandlerOrRuntime(t *testing.T) {
	commands := make(chan backgroundCommand, 16)
	b := newBackgroundRefresh(func(msg []byte) error {
		var c backgroundCommand
		if err := json.Unmarshal(msg, &c); err != nil {
			t.Errorf("command %s: %v", msg, err)
		}
		commands <- c
		return nil
	}, nil, nil, nil)
	disconnect, ok := driver.ConnectBackgroundRefreshTest(b.host())
	if !ok {
		t.Fatal("another test owns background refresh")
	}
	defer disconnect()
	driver.SetBackgroundRefresh(nil)
	b.report([]byte(`{"op":"run","run":3}`))
	if c := <-commands; c.Op != "done" || c.Run != 3 || !c.OK {
		t.Errorf("a run without a handler ended with %+v", c)
	}
	if c := <-commands; c.Op != "cancel" {
		t.Errorf("a run without a handler left its job: %+v", c)
	}

	result := make(chan error, 1)
	go func() { result <- b.host().Schedule(time.Hour) }()
	<-commands
	b.close()
	if err := <-result; !errors.Is(err, driver.ErrBackgroundRefreshUnavailable) {
		t.Errorf("a schedule after the runtime ended returned %v", err)
	}
	if err := b.host().Schedule(time.Hour); !errors.Is(err, driver.ErrBackgroundRefreshUnavailable) {
		t.Errorf("a schedule on an ended runtime returned %v", err)
	}
}

func jsonNumber(n uint64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// TestBackgroundRefreshJavaRuntime holds BackgroundRefreshService to what the Go host expects of it: the environment variable that connects the host, the engine routing its commands, the process launch the service shares with NsgoView, and a periodic job that waits for a network.
func TestBackgroundRefreshJavaRuntime(t *testing.T) {
	testhost.RequireSource(t)
	read := func(name string) string {
		data, err := os.ReadFile("java/dev/oneo/nsgo/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	service, engine, view := read("BackgroundRefreshService.java"), read("NsgoEngine.java"), read("NsgoView.java")
	for _, want := range []string{`"` + backgroundRefreshEnv + `"`, `"` + backgroundProcessingEnv + `"`, "setPeriodic(", "setRequiresCharging(", "NETWORK_TYPE_ANY", "NsgoView.processBuilder(", "NsgoView.createProcessHandler(", "serveWithoutSurface()", "NsgoEngine.running()", "Protocol.BACKGROUND_REFRESH"} {
		if !strings.Contains(service, want) {
			t.Errorf("BackgroundRefreshService.java lacks %s", want)
		}
	}
	for _, want := range []string{"Protocol.EXT_BACKGROUND_REFRESH", "BackgroundRefreshService.message(", "BackgroundRefreshService.ownerEnded(this)"} {
		if !strings.Contains(engine, want) {
			t.Errorf("NsgoEngine.java lacks %s", want)
		}
	}
	if !strings.Contains(view, "BackgroundRefreshService.prepare(context, builder)") {
		t.Error("NsgoView.processBuilder does not tell the process of BackgroundRefreshService")
	}
	// A view shows the process a run started, or ends it before starting its own (TestBackgroundRefreshServiceRuntime runs both).
	for _, want := range []string{"BackgroundRefreshService.adopt()", "BackgroundRefreshService.endHeadless()"} {
		if !strings.Contains(view, want) {
			t.Errorf("NsgoView.java lacks %s", want)
		}
	}
}

// TestBackgroundRefreshServiceRuntime runs the real BackgroundRefreshService against a stubbed JobScheduler and engines (testdata/backgroundrefresh): the answers to schedules, the job's namespace, and the engine it starts without a view, which a view takes over or ends, so that two processes of the app never write its data at once.
func TestBackgroundRefreshServiceRuntime(t *testing.T) {
	runBackgroundCheck(t, "BackgroundRefreshCheck")
}

// TestPushRuntime runs the real Push, PushReceiver, GmsPush, GmsPushReceiver and BackgroundRefreshService against the same stubs: a registration's life with its distributor, GMS included, and its events' way to the app.
func TestPushRuntime(t *testing.T) {
	runBackgroundCheck(t, "PushCheck")
}

// TestWidgetPressRuntime runs the real BackgroundRefreshService against the same stubs for presses of widgets' buttons: each reaches the app once, in its running process or one started for it.
func TestWidgetPressRuntime(t *testing.T) {
	runBackgroundCheck(t, "WidgetPressCheck")
}

func runBackgroundCheck(t *testing.T, check string) {
	t.Helper()
	testhost.RequireSource(t)
	javac, java := androidJDK(t)
	classes := t.TempDir()
	args := []string{"-d", classes}
	for _, name := range []string{"BackgroundRefreshService", "GmsPush", "GmsPushReceiver", "GmsRequest", "Protocol", "Push", "PushReceiver"} {
		args = append(args, "java/dev/oneo/nsgo/"+name+".java")
	}
	if err := filepath.WalkDir("testdata/backgroundrefresh", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".java") {
			args = append(args, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), java, "-Xmx32m", "-cp", classes, "dev.oneo.nsgo."+check).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", check, err, out)
	}
}

func TestBackgroundProcessingCommandsAndRuns(t *testing.T) {
	commands := make(chan backgroundCommand, 16)
	b := newBackgroundRefresh(func(msg []byte) error {
		var c backgroundCommand
		if err := json.Unmarshal(msg, &c); err != nil {
			t.Errorf("command %s: %v", msg, err)
		}
		commands <- c
		return nil
	}, nil, nil, nil)
	host := b.processingHost()
	result := make(chan error, 1)
	go func() {
		result <- host.Schedule(driver.BackgroundProcessingOptions{Earliest: 2 * time.Minute, NeedsNetwork: true, NeedsPower: true})
	}()
	c := <-commands
	if c.Op != "schedule_processing" || c.Earliest != (2*time.Minute).Milliseconds() || !c.NeedsNetwork || !c.NeedsPower || c.Seq == 0 {
		t.Fatalf("schedule_processing sent %+v", c)
	}
	answer, _ := json.Marshal(backgroundReport{Op: "scheduled", Seq: c.Seq})
	b.report(answer)
	if err := <-result; err != nil {
		t.Fatalf("schedule_processing returned %v", err)
	}
	if err := host.Cancel(); err != nil {
		t.Fatal(err)
	}
	if c := <-commands; c.Op != "cancel_processing" {
		t.Fatalf("cancel_processing sent %+v", c)
	}

	disconnect, ok := driver.ConnectBackgroundProcessingTest(host)
	if !ok {
		t.Fatal("another test owns background processing")
	}
	defer disconnect()
	ran := make(chan struct{})
	driver.SetBackgroundProcessing(func(ctx context.Context, _ *driver.BackgroundProcessingHost) error {
		close(ran)
		return nil
	})
	defer driver.SetBackgroundProcessing(nil)
	b.report([]byte(`{"op":"run","run":11,"kind":"processing"}`))
	<-ran
	if c := <-commands; c.Op != "done" || c.Run != 11 || !c.OK {
		t.Fatalf("processing run ended with %+v", c)
	}
}
