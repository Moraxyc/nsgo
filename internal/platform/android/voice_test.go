package android

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestVoiceUnavailableReply(t *testing.T) {
	cases := []struct {
		name     string
		in       []byte
		wantType string
		wantID   uint64
		wantReq  uint64
	}{
		{
			name:     "open",
			in:       append([]byte{0x00}, []byte(`{"op":"open","id":7,"rate":48000}`)...),
			wantType: "opened",
			wantID:   7,
		},
		{
			name:     "start",
			in:       append([]byte{0x00}, []byte(`{"op":"start","id":11}`)...),
			wantType: "started",
			wantID:   11,
		},
		{
			name:     "route",
			in:       append([]byte{0x00}, []byte(`{"op":"route","id":15,"req":3,"route":1}`)...),
			wantType: "route_reply",
			wantID:   15,
			wantReq:  3,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := voiceUnavailableReply(tc.in)
			if len(got) < 2 || got[0] != 0x00 {
				t.Fatalf("unexpected reply frame: %q", got)
			}
			var rep struct {
				Type   string `json:"type"`
				ID     uint64 `json:"id"`
				Req    uint64 `json:"req"`
				Error  string `json:"error"`
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(got[1:], &rep); err != nil {
				t.Fatalf("unmarshal reply %q: %v", got[1:], err)
			}
			if rep.Type != tc.wantType || rep.ID != tc.wantID || rep.Req != tc.wantReq || rep.Error != "unavailable" || rep.Detail == "" {
				t.Fatalf("reply = %+v, want type=%q id=%d req=%d error=unavailable", rep, tc.wantType, tc.wantID, tc.wantReq)
			}
		})
	}

	// Binary render frames and fire-and-forget ops produce no synthetic reply.
	if got := voiceUnavailableReply([]byte{0x02, 0, 0, 0, 0, 0, 0, 0, 1}); got != nil {
		t.Fatalf("binary render reply = %q, want nil", got)
	}
	if got := voiceUnavailableReply(append([]byte{0x00}, []byte(`{"op":"close","id":1}`)...)); got != nil {
		t.Fatalf("close reply = %q, want nil", got)
	}
}

func TestVoiceJavaProtocolAndWiring(t *testing.T) {
	testhost.RequireSource(t)
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	proto := read("Protocol.java")
	for _, want := range []string{
		"static final int EXT_VOICE = 28;",
		"static final int VOICE_REPORT = 53;",
		"case EXT_VOICE:",
	} {
		if !strings.Contains(proto, want) {
			t.Errorf("Protocol.java missing %q", want)
		}
	}

	voiceJava := read("VoiceSession.java")
	for _, want := range []string{
		"PERMISSION_REQUEST = 0x6e81;",
		"MediaRecorder.AudioSource.VOICE_COMMUNICATION",
		"AudioAttributes.USAGE_VOICE_COMMUNICATION",
		"AcousticEchoCanceler.isAvailable()",
		"NoiseSuppressor.isAvailable()",
		"AutomaticGainControl.isAvailable()",
		"Audio.acquireCommunicationMode(context)",
		"RecordingService.acquireVoiceForeground(context)",
	} {
		if !strings.Contains(voiceJava, want) {
			t.Errorf("VoiceSession.java missing %q", want)
		}
	}

	engine := read("NsgoEngine.java")
	for _, want := range []string{
		"Protocol.EXT_VOICE",
		"VoiceSession.message(",
		"VoiceSession.ownerEnded(this);",
	} {
		if !strings.Contains(engine, want) {
			t.Errorf("NsgoEngine.java missing %q", want)
		}
	}

	view := read("NsgoView.java")
	for _, want := range []string{
		"VoiceSession.active(engine)",
		"engine.services.permissionResult(request, permissions, results)",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("NsgoView.java missing %q", want)
		}
	}
}
