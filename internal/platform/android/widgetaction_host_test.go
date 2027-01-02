//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestWidgetActionWorksWithoutSurface verifies that a start for a press of a widget's button (NSGO_WIDGET_ACTIONS=1 alone) runs the handler package widget set, and tells the runtime it took the press before the handler runs, and that the system's stop before then leaves the press to a later job.
func TestWidgetActionWorksWithoutSurface(t *testing.T) {
	t.Setenv(widgetActionsEnv, "1")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	s := surface{out: w}
	s.connectBackgroundRefresh()
	if s.background == nil {
		t.Fatal("NSGO_WIDGET_ACTIONS=1 connected no host")
	}
	defer s.background.close()
	wire := bufio.NewReader(r)
	expect := func(op string, run int64, ok bool) {
		t.Helper()
		kind, payload, err := readMessage(wire)
		if err != nil || kind != msgExtended || len(payload) < 2 || payload[0] != extBackgroundRefresh {
			t.Fatalf("got kind=%d payload=%x, %v", kind, payload, err)
		}
		var cmd backgroundCommand
		if err := json.Unmarshal(payload[1:], &cmd); err != nil || cmd.Op != op || cmd.Run != run || cmd.OK != ok {
			t.Fatalf("got %+v, %v, want %s of run %d, %v", cmd, err, op, run, ok)
		}
	}

	// Without a handler the press is done with: giving it again would change nothing.
	driver.SetWidgetAction(nil)
	s.background.report([]byte(`{"op":"run","run":1,"kind":"widget","action":"refresh"}`))
	expect("done", 1, true)

	presses, release := make(chan string), make(chan struct{})
	driver.SetWidgetAction(func(action string) {
		presses <- action
		<-release
	})
	defer driver.SetWidgetAction(nil)
	s.background.report([]byte(`{"op":"run","run":2,"kind":"widget","action":"refresh"}`))
	expect("took", 2, false)
	if action := <-presses; action != "refresh" {
		t.Fatalf("the handler heard %q", action)
	}
	// The next press waits for the handler; stopped meanwhile, it was not taken.
	s.background.report([]byte(`{"op":"run","run":3,"kind":"widget","action":"again"}`))
	s.background.report([]byte(`{"op":"stop","run":3}`))
	expect("done", 3, false)
	close(release)
	expect("done", 2, true)
}
