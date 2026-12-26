//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestConnectAndroidBackgroundControlHost(t *testing.T) {
	t.Setenv(backgroundRefreshEnv, "1")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	s := surface{out: w}
	s.connectBackgroundRefresh()
	defer func() {
		driver.ConnectBackgroundRefresh(nil)
		driver.ConnectAndroidBackgroundControl(nil)
		if s.background != nil {
			s.background.close()
		}
	}()
	ctrl := driver.CurrentAndroidBackgroundControlHost()
	if s.background == nil || ctrl == nil {
		t.Fatal("connectBackgroundRefresh did not connect AndroidBackgroundControlHost")
	}
	wire := bufio.NewReader(r)
	read := func() backgroundCommand {
		t.Helper()
		kind, payload, err := readMessage(wire)
		if err != nil {
			t.Fatalf("readMessage: %v", err)
		}
		if kind != msgExtended || len(payload) < 1 || payload[0] != extBackgroundRefresh {
			t.Fatalf("message kind=%d payload=%x, want extBackgroundRefresh", kind, payload)
		}
		var cmd backgroundCommand
		if err := json.Unmarshal(payload[1:], &cmd); err != nil {
			t.Fatalf("unmarshal command %s: %v", payload[1:], err)
		}
		return cmd
	}

	type statusRes struct {
		st  driver.AndroidBackgroundStatus
		err error
	}
	stCh := make(chan statusRes, 1)
	go func() {
		st, err := ctrl.Status("io.heckel.ntfy")
		stCh <- statusRes{st, err}
	}()
	cmd := read()
	if cmd.Op != "background_status" || cmd.PackageID != "io.heckel.ntfy" || cmd.Seq == 0 {
		t.Fatalf("Status sent %+v", cmd)
	}
	s.background.report(fmt.Appendf(nil, `{"op":"background_status","seq":%d,"status":{"ignoring_battery_optimizations":true,"background_restricted":false,"standby_bucket":10}}`, cmd.Seq))
	if res := <-stCh; res.err != nil || !res.st.IgnoringBatteryOptimizations || res.st.StandbyBucket != 10 {
		t.Errorf("Status returned %+v", res)
	}

	openCh := make(chan error, 1)
	go func() { openCh <- ctrl.OpenSettings("autostart", "") }()
	cmd = read()
	if cmd.Op != "open_background_settings" || cmd.Target != "autostart" || cmd.Seq == 0 {
		t.Fatalf("OpenSettings sent %+v", cmd)
	}
	s.background.report(fmt.Appendf(nil, `{"op":"background_settings","seq":%d,"opened":true}`, cmd.Seq))
	if err := <-openCh; err != nil {
		t.Errorf("OpenSettings returned %v", err)
	}
}
