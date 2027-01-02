//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestMountSendsNotificationsWithoutAView holds a detached surface's notifications, which a batch would lose with no view to read it, to messages of their own in the app's order, where the runtime reads them, and keeps them in the control batch where it does not (#7754).
func TestMountSendsNotificationsWithoutAView(t *testing.T) {
	items := []driver.MountItem{
		{Kind: driver.ItemNotificationPermission, Count: 1},
		{Kind: driver.ItemNotificationPermission, Count: 2, On: true},
		{Kind: driver.ItemCloseNotification, Value: "old"},
		{Kind: driver.ItemBadge, Count: 3},
		{Kind: driver.ItemShowNotification, Count: 4, Payload: &driver.Notification{ID: "new", Title: "New"}},
	}
	for _, negotiated := range []bool{true, false} {
		pipe, err := os.Create(filepath.Join(t.TempDir(), "messages"))
		if err != nil {
			t.Fatal(err)
		}
		s := surface{out: pipe, main: treeView{id: 7, defaultsSent: true}}
		s.main.detached.Store(true)
		s.extendedMessages.Store(true)
		if negotiated {
			s.protocolFeatures.Store(featProcessServices)
		}
		if err := s.mount(&s.main, &driver.MountBatch{Root: 1, Items: items}); err != nil {
			t.Fatal(err)
		}
		if _, err := pipe.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		var got []any
		batchItems := 0
		for wire := bufio.NewReader(pipe); ; {
			kind, payload, err := readMessage(wire)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			r := reader{buf: payload}
			switch kind {
			case msgExtended:
				switch ext := r.byte(); ext {
				case extNotificationCommand:
					op := r.byte()
					got = append(got, op)
					switch op {
					case notificationPermission, notificationAsk:
						got = append(got, r.u32(), r.u32())
					case notificationClose:
						got = append(got, r.str())
					case notificationBadge:
						got = append(got, r.u32())
					}
				case extNotification:
					got = append(got, "show", r.u32(), r.u32(), r.str(), r.str())
				}
			case msgBatch:
				r.u32()
				if root := r.u32(); root != 0 {
					t.Errorf("negotiated %t: a detached surface's batch has root %d", negotiated, root)
				}
				r.byte()
				r.byte()
				batchItems += int(r.u32())
			}
		}
		pipe.Close()
		var want []any
		wantItems := len(items)
		if negotiated {
			want = []any{notificationPermission, uint32(7), uint32(1), notificationAsk, uint32(7), uint32(2), notificationClose, "old", notificationBadge, uint32(3), "show", uint32(7), uint32(4), "new", "New"}
			wantItems = 0
		}
		if !slices.Equal(got, want) || batchItems != wantItems {
			t.Errorf("negotiated %t: messages %v and %d batch items, want %v and %d", negotiated, got, batchItems, want, wantItems)
		}
	}
}

// TestNetworkChangeReachesEverySurface gives the network msgNetwork reports to every surface's environment, which no view sends while it is detached (#7754).
func TestNetworkChangeReachesEverySurface(t *testing.T) {
	s := &surface{overlays: map[uint32]*overlay{
		3: {initEnv: driver.Environment{PixelRatio: 2}},
		4: {ended: true},
	}}
	s.env = driver.Environment{PixelRatio: 3}
	for _, c := range []struct {
		bits byte
		want driver.Network
	}{{8 | 16 | 32, driver.Network{Online: true, Expensive: true}}, {8, driver.Network{}}} {
		s.networkChanged(c.bits)
		for name, env := range map[string]driver.Environment{"the first surface": s.env, "a client's": s.overlays[3].initEnv} {
			if env.Network == nil || *env.Network != c.want || env.PixelRatio == 0 {
				t.Errorf("bits %d: %s environment has network %+v and ratio %v, want %+v", c.bits, name, env.Network, env.PixelRatio, c.want)
			}
		}
	}
	if s.overlays[4].initEnv.Network != nil {
		t.Error("an ended surface's environment changed")
	}
	if s.networkChanged(0); s.env.Network != nil {
		t.Error("an unknown network is known")
	}
}

// TestMountSendsProcessRequestsWithoutAView routes audio, sensors, speech, speaking, permissions, biometrics, pickers, saving, sharing and opening a URL through extServiceItem when featProcessRequests is negotiated, and keeps them in the control batch for older runtimes (#7796).
func TestMountSendsProcessRequestsWithoutAView(t *testing.T) {
	items := []driver.MountItem{
		{Kind: driver.ItemAudio, Count: 1, Payload: &driver.AudioRequest{Command: driver.AudioPause}},
		{Kind: driver.ItemSensor, Count: 2, Payload: &driver.SensorRequest{Kind: driver.SensorMotion, Command: driver.SensorReadPermission}},
		{Kind: driver.ItemSpeech, Count: 3, Payload: &driver.SpeechRequest{Command: driver.SpeechStart, Lang: "en-US"}},
		{Kind: driver.ItemSpeak, Count: 4, Payload: &driver.SpeakRequest{Command: driver.SpeakVoices}},
		{Kind: driver.ItemPermission, Count: 5, Payload: &driver.PermissionRequest{Command: driver.PermissionCheck, Name: driver.PermissionCamera}},
		{Kind: driver.ItemBiometricAvailability, Count: 6},
		{Kind: driver.ItemBiometricAuthenticate, Count: 7, Value: "Unlock"},
		{Kind: driver.ItemOpenURL, Count: 8, Value: "https://example.com"},
		{Kind: driver.ItemPickImages, Count: 9, Payload: &driver.PickRequest{Limit: 1}},
		{Kind: driver.ItemPickFiles, Count: 10, Payload: &driver.FilesRequest{Limit: 1}},
		{Kind: driver.ItemSaveFile, Count: 11, Payload: &driver.SaveRequest{Path: "/tmp/a.txt", Name: "a.txt", MIME: "text/plain"}},
		{Kind: driver.ItemShare, Count: 12, Payload: &driver.ShareRequest{Text: "hi"}},
	}
	for _, negotiated := range []bool{true, false} {
		pipe, err := os.Create(filepath.Join(t.TempDir(), "messages"))
		if err != nil {
			t.Fatal(err)
		}
		s := surface{out: pipe, main: treeView{id: 7, defaultsSent: true}}
		s.EnableSensors()
		s.main.detached.Store(true)
		s.extendedMessages.Store(true)
		if negotiated {
			s.protocolFeatures.Store(featProcessRequests)
		}
		if err := s.mount(&s.main, &driver.MountBatch{Root: 1, Items: items}); err != nil {
			t.Fatal(err)
		}
		if _, err := pipe.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		var got []driver.ItemKind
		batchItems := 0
		for wire := bufio.NewReader(pipe); ; {
			kind, payload, err := readMessage(wire)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			r := reader{buf: payload}
			switch kind {
			case msgExtended:
				if r.byte() == extServiceItem {
					if surf := r.u32(); surf != 7 {
						t.Errorf("negotiated %t: extServiceItem surface = %d, want 7", negotiated, surf)
					}
					got = append(got, driver.ItemKind(r.byte()))
				}
			case msgBatch:
				r.u32()
				if root := r.u32(); root != 0 {
					t.Errorf("negotiated %t: detached batch root = %d, want 0", negotiated, root)
				}
				r.byte()
				r.byte()
				batchItems += int(r.u32())
			}
		}
		pipe.Close()
		var want []driver.ItemKind
		wantBatch := len(items)
		if negotiated {
			for _, it := range items {
				want = append(want, wireServiceItemKind(&it))
			}
			wantBatch = 0
		}
		if !slices.Equal(got, want) || batchItems != wantBatch {
			t.Errorf("negotiated %t: extServiceItem kinds %v and %d batch items, want %v and %d", negotiated, got, batchItems, want, wantBatch)
		}
	}
}
