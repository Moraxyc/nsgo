package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testAndroidProcessServices has testdata/viewless, whose engine a foreground service keeps, use the system's services once its host shows no view of it and holds none: each answers once, and what only an activity can do fails at once.
func testAndroidProcessServices(t *testing.T) {
	h := newEmbedHost(t, "cmd/nsgo/testdata/viewless",
		`<uses-permission android:name="android.permission.RECORD_AUDIO" />`+
			`<uses-permission android:name="android.permission.CAMERA" />`+
			`<uses-permission android:name="android.permission.FOREGROUND_SERVICE_MICROPHONE" />`,
		`<service android:name="dev.oneo.nsgo.RecordingService" android:exported="false" android:foregroundServiceType="microphone" />`)
	clip, err := filepath.Abs(filepath.Join("..", "..", "internal", "platform", "android", "testdata", "pip.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	h.run("push", clip, "/data/local/tmp/viewless.mp4")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		h.d.run(ctx, "shell", "rm", "-f", "/data/local/tmp/viewless.mp4")
		h.d.run(ctx, "shell", "cmd", "connectivity", "airplane-mode", "disable")
	})
	h.run("shell", "am", "start", "-W", "-n", embedHostActivity)
	h.waitFor("the app", h.shows(1, "viewless"))
	pid := h.appProcess()
	h.run("shell", "run-as", embedHostID, "cp", "/data/local/tmp/viewless.mp4", "files/clip.mp4")
	h.run("shell", "input", "keyevent", "BACK")
	h.holds(0)

	report := func(step string, want ...string) {
		t.Helper()
		h.run("shell", "run-as", embedHostID, "touch", "files/"+step)
		var got string
		deadline := time.Now().Add(4 * time.Minute)
		for got == "" && time.Now().Before(deadline) {
			time.Sleep(500 * time.Millisecond)
			got, _ = h.d.output(t.Context(), "shell", "run-as", embedHostID, "cat", "files/"+step+".report", "2>/dev/null")
		}
		t.Logf("%s without a view:\n%s", step, got)
		for _, wrong := range []string{"no answer", "more answers", ", late", "video frame: error"} {
			if strings.Contains(got, wrong) {
				t.Errorf("%s without a view: a service's answer is %q", step, wrong)
			}
		}
		for _, line := range want {
			// The device's output comes without its last newline.
			if !strings.Contains("\n"+got+"\n", "\n"+line) {
				t.Errorf("%s without a view: no line %q", step, line)
			}
		}
	}
	report("ungranted",
		"authorize: error: microphone: ", "capture: error: microphone: ", "frames: error: camera: ",
		"ask notifications: default\n", "notification: shown false\n",
		"camera permission: prompt\n", "ask camera: prompt\n", "motion permission: granted\n",
		"biometric availability: kind ", "biometric auth: result 4\n",
		"open url: opened false\n", "pick images: picked 0\n",
		"pick files: error: ", "save file: error: ", "share: error: ")
	for _, permission := range []string{"RECORD_AUDIO", "CAMERA", "POST_NOTIFICATIONS"} {
		h.run("shell", "pm", "grant", embedHostID, "android.permission."+permission)
	}
	report("granted",
		"video frame: ", "notification permission: granted\n", "notification: shown true\n", "picture: shown true\n", "scheduled: shown true\n",
		"now playing: set\n", "authorize: authorized\n", "capture: captured\n", "cameras: listed\n", "audio output: played\n",
		"audio player: played\n", "camera permission: granted\n", "voices: voices ",
		"game services: error: ", "cloud: error: ", "network: online true\n")
	if shown := h.output("shell", "dumpsys", "notification", "--noredact"); !strings.Contains(shown, "Plain Viewless") || !strings.Contains(shown, "Pictured Viewless") {
		t.Error("the system does not show the notifications")
	}
	if sessions := h.output("shell", "dumpsys", "media_session"); !strings.Contains(sessions, "Viewless Track") {
		t.Errorf("the system has no media session of the app:\n%s", sessions)
	}
	h.run("shell", "cmd", "connectivity", "airplane-mode", "enable")
	report("offline", "network: online false\n")
	h.sameProcess(pid)
	h.holds(0)
}
