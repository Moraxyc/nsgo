package android

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestCallRoute runs the runtime's choice of a call's device on a fake AudioManager: the speaker yields to every kind of headset, follows one that comes or goes, and ends with its call.
func TestCallRoute(t *testing.T) {
	out := runJavaAlgorithm(t, "callroute", "CallRouteCheck", nil, "CallRoute")
	if got := strings.TrimSpace(string(out)); got != "ok" {
		t.Fatalf("CallRouteCheck printed %q", got)
	}
}

// TestCallRoutesAgree compares the route numbers of the runtime and of the check's stand-in with the driver's, and that both places that take a route leave the choice to CallRoute.
func TestCallRoutesAgree(t *testing.T) {
	testhost.RequireSource(t)
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	audio, session := read("java/dev/oneo/nsgo/Audio.java"), read("java/dev/oneo/nsgo/VoiceSession.java")
	for name, want := range map[string]driver.AudioOutputRoute{
		"DEFAULT": driver.AudioOutputRouteDefault, "SPEAKER": driver.AudioOutputRouteSpeaker,
		"EARPIECE": driver.AudioOutputRouteEarpiece, "BLUETOOTH": driver.AudioOutputRouteBluetooth,
	} {
		number := regexp.MustCompile(`\bROUTE_` + name + ` = (\d+)`)
		for file, source := range map[string]string{"Audio.java": audio, "the check's Audio.java": read("testdata/callroute/dev/oneo/nsgo/Audio.java")} {
			if m := number.FindStringSubmatch(source); m == nil || m[1] != strconv.Itoa(int(want)) {
				t.Errorf("%s has ROUTE_%s = %q, the driver %d", file, name, m, want)
			}
		}
	}
	for _, want := range []string{"CallRoute.setCall(context, this, route);", "CallRoute.endCall(context, this);"} {
		if !strings.Contains(session, want) {
			t.Errorf("VoiceSession.java misses %q", want)
		}
	}
	if !strings.Contains(audio, "CallRoute.setApp(context, route);") {
		t.Error("Audio.java does not hand the app's route to CallRoute")
	}
	for file, source := range map[string]string{"Audio.java": audio, "VoiceSession.java": session} {
		for _, call := range []string{"CommunicationDevice(", "setSpeakerphoneOn("} {
			if strings.Contains(source, call) {
				t.Errorf("%s chooses a device itself with %s", file, call)
			}
		}
	}
}
