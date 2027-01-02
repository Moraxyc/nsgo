package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestAndroidDocumentTypesEndToEnd packages and installs a receiver and opens documents of its own extension with it, as a file manager does: content URIs of the system's media provider, granted for the one intent.
//
//	NSGO_FULL_MATRIX=android NSGO_ANDROID_E2E=1 NSGO_ANDROID_DEVICE=emulator-5554 go tool nsgo test -run '^TestAndroidDocumentTypesEndToEnd$' ./cmd/nsgo
func TestAndroidDocumentTypesEndToEnd(t *testing.T) {
	if os.Getenv("NSGO_ANDROID_E2E") != "1" {
		t.Skip("set NSGO_ANDROID_E2E=1 to run tests on an Android device")
	}
	ctx := t.Context()
	d, err := adbDevice(ctx, os.Getenv("NSGO_ANDROID_DEVICE"))
	if err != nil {
		t.Fatal(err)
	}
	arch, err := d.goarch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	keyOnNSGo(t, "android/arm64", "testdata/iosdocuments", "internal/platform/android")
	p, err := load(filepath.Join("..", "..", "testdata", "iosdocuments"))
	if err != nil {
		t.Fatal(err)
	}
	p.devAutomation = true // Make the fixture debuggable so run-as can read its private files.
	apk, err := buildAndroidAPK(ctx, p, t.TempDir(), arch)
	if err != nil {
		t.Fatal(err)
	}
	shell := func(command string) string {
		t.Helper()
		out, err := d.output(ctx, "shell", command)
		if err != nil {
			t.Fatalf("%s: %v\n%s", command, err, out)
		}
		return strings.TrimSpace(out)
	}
	const dir = "/sdcard/Download/nsgo-documents"
	d.output(ctx, "uninstall", p.ID) // A run that was killed leaves it.
	if err := d.run(ctx, "install", apk); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		d.output(cleanup, "shell", "rm -rf "+dir)
		d.output(cleanup, "shell", "content delete --uri content://media/external/file --where \"_data LIKE '%/nsgo-documents%'\"")
		if err := d.run(cleanup, "uninstall", p.ID); err != nil {
			t.Error(err)
		}
	})
	if err := d.prepareTestScreen(ctx); err != nil {
		t.Fatal(err)
	}
	shell("mkdir -p " + dir)

	// document puts a file on the device and returns its content URI.
	rowID := regexp.MustCompile(`_id=(\d+)`)
	document := func(name string, body []byte) string {
		t.Helper()
		local := filepath.Join(t.TempDir(), "document")
		if err := os.WriteFile(local, body, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := d.run(ctx, "push", local, path.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		shell("content call --uri content://media --method scan_file --arg '/storage/emulated/0/Download/nsgo-documents/" + name + "'")
		row := shell(`content query --uri content://media/external/file --projection _id:mime_type --where "_display_name='` + name + `'"`)
		id := rowID.FindStringSubmatch(row)
		if id == nil {
			t.Fatalf("the media provider has no %s: %s", name, row)
		}
		return "content://media/external/file/" + id[1]
	}
	// By package alone, so that the intent resolves through the manifest's filter.
	open := func(uri string) {
		t.Helper()
		if out := shell("am start --grant-read-uri-permission -a android.intent.action.VIEW -t application/octet-stream -d " + uri + " -p " + p.ID); strings.Contains(out, "Error") {
			t.Fatalf("the system opens %s with no activity of the app: %s", uri, out)
		}
	}
	type event struct {
		Kind, Path, Body, SHA256 string
		PID                      int
	}
	var events []event
	// next waits for the app's next record.
	next := func(kind string) event {
		t.Helper()
		n := len(events)
		for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			data, _ := d.output(ctx, "shell", "run-as "+p.ID+" find . -name opened.jsonl -exec cat {} +")
			events = events[:0]
			for line := range strings.Lines(data) {
				var e event
				if json.Unmarshal([]byte(line), &e) == nil {
					events = append(events, e)
				}
			}
			if len(events) > n {
				e := events[n]
				events = events[:n+1]
				if e.Kind != kind {
					t.Fatalf("the app recorded %+v, want %q", e, kind)
				}
				return e
			}
			if time.Now().After(deadline) {
				logs, _ := d.output(ctx, "logcat", "-d", "-t", "200")
				t.Fatalf("the app recorded no %q after %+v\n%s", kind, events, logs)
			}
		}
	}
	opened := func(name string, body []byte, pid int) {
		t.Helper()
		e := next("file")
		sum := sha256.Sum256(body)
		if path.Base(e.Path) != name || e.SHA256 != hex.EncodeToString(sum[:]) || e.PID != pid {
			t.Fatalf("opened %+v, want %s in process %d", e, name, pid)
		}
	}

	cold := []byte("cold\n")
	uri := document("cold #日本.nsgo1385doc", cold)
	open(uri)
	pid := next("started").PID
	opened("cold #日本.nsgo1385doc", cold, pid)

	warm := []byte("warm\n")
	second := document("warm.nsgo1385doc", warm)
	open(second)
	opened("warm.nsgo1385doc", warm, pid)

	// One after another, the large one first: each arrives, in order.
	large := make([]byte, 64<<20)
	for i := range large {
		large[i] = byte(i >> 12)
	}
	big := document("large.nsgo1385doc", large)
	open(big)
	open(uri)
	open(second)
	opened("large.nsgo1385doc", large, pid)
	opened("cold #日本.nsgo1385doc", cold, pid)
	opened("warm.nsgo1385doc", warm, pid)

	// An intent that names the activity passes the filters by: of these, only the last is a document the app takes.
	named := " -a android.intent.action.VIEW -n " + p.ID + androidComponent
	shell("am start --grant-read-uri-permission -t application/pdf -d " + uri + named)
	shell("am start -t application/octet-stream -d " + document("private.nsgo1385doc", cold) + named)
	open(second)
	opened("warm.nsgo1385doc", warm, pid)

	// The system ends the process in the background and restores the activity, whose first intent was a document it opened already, for the next.
	shell("input keyevent KEYCODE_HOME")
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Second) {
		shell("am kill " + p.ID)
		if out, _ := d.output(ctx, "shell", "pidof", p.ID); strings.TrimSpace(out) == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the system did not end the app in the background")
		}
	}
	open(second)
	if restored := next("started").PID; restored == pid {
		t.Fatalf("process %d still runs", pid)
	} else {
		pid = restored
	}
	opened("warm.nsgo1385doc", warm, pid)
	open(uri)
	opened("cold #日本.nsgo1385doc", cold, pid)
}
