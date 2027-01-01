package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAndroidChannelsValidation(t *testing.T) {
	write := func(t *testing.T, yaml string) (*Config, error) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(dir)
	}

	t.Run("valid channels with empty and override entries", func(t *testing.T) {
		cfg, err := write(t, `name: Game
id: dev.example.game
version: 1.2.0
android:
  channels:
    appgallery:
      app_id: "100123456"
    xiaomi:
      min_sdk: 29
      target_sdk: 35
      exclude_resources:
        - play-only/
        - debug.bin
    oppo: {}
    vivo:
    taptap: {}
`)
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if len(cfg.Android.Channels) != 5 {
			t.Fatalf("channels = %d, want 5", len(cfg.Android.Channels))
		}
		if got := cfg.Android.Channels["appgallery"].AppID; got != "100123456" {
			t.Fatalf("appgallery app_id = %q, want 100123456", got)
		}
		if got := cfg.Android.Channels["xiaomi"]; got.MinSDK != 29 || got.TargetSDK != 35 || len(got.ExcludeResources) != 2 {
			t.Fatalf("xiaomi = %+v", got)
		}
	})

	cases := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "reserved all",
			yaml: "name: App\nandroid:\n  channels:\n    all: {}\n",
			want: "reserved",
		},
		{
			name: "uppercase channel name",
			yaml: "name: App\nandroid:\n  channels:\n    AppGallery: {}\n",
			want: "lowercase",
		},
		{
			name: "min_sdk below runtime floor",
			yaml: "name: App\nandroid:\n  channels:\n    xiaomi:\n      min_sdk: 26\n",
			want: "floor 28",
		},
		{
			name: "min_sdk exceeds target_sdk",
			yaml: "name: App\nandroid:\n  channels:\n    xiaomi:\n      min_sdk: 35\n      target_sdk: 34\n",
			want: "exceeds target_sdk",
		},
		{
			name: "negative target_sdk",
			yaml: "name: App\nandroid:\n  channels:\n    xiaomi:\n      target_sdk: -1\n",
			want: "must be positive",
		},
		{
			name: "invalid exclude_resources path",
			yaml: "name: App\nandroid:\n  channels:\n    xiaomi:\n      exclude_resources: [../secret]\n",
			want: "relative path",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := write(t, tc.yaml)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestAndroidPackagingSettingsValidation(t *testing.T) {
	const vapid = "BInZOPTxkqsQg9OKAmIU2JWXmJC4lPNFcet0FsgmCKsVhocU96fkUgLtM4j66ceMoIBv8n0a96l8SmRJrbwPQAc"
	load := func(t *testing.T, yaml string) (*Config, error) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(dir)
	}
	cfg, err := load(t, "name: App\nandroid:\n  min_sdk: 30\n  screen_orientation: sensorLandscape\n  channels:\n    xiaomi:\n      min_sdk: 31\n    oppo: {}\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Android.MinSDK != 30 || cfg.Android.ScreenOrientation != "sensorLandscape" {
		t.Fatalf("android = %+v", cfg.Android)
	}
	if cfg, err := load(t, "name: App\nandroid:\n  push: unifiedpush\n"); err != nil || cfg.Android.Push != AndroidPushUnifiedPush {
		t.Errorf("push: unifiedpush loaded %+v: %v", cfg, err)
	}
	if cfg, err := load(t, "name: App\nandroid:\n  push: unifiedpush\n  fcm:\n    vapid: "+vapid+"\n    endpoint: https://push.example/webpush/\n"); err != nil || cfg.Android.FCM != (AndroidFCMConfig{VAPID: vapid, Endpoint: "https://push.example/webpush/"}) {
		t.Errorf("fcm loaded %+v: %v", cfg, err)
	}
	for _, orientation := range AndroidScreenOrientations {
		if _, err := load(t, "name: App\nandroid:\n  screen_orientation: "+orientation+"\n"); err != nil {
			t.Errorf("screen_orientation %s: %v", orientation, err)
		}
	}
	for _, tc := range []struct{ name, yaml, want string }{
		{"min_sdk below the runtime floor", "name: App\nandroid:\n  min_sdk: 26\n", "android.min_sdk: 26 is below the Android runtime floor 28"},
		{"min_sdk above the default target", "name: App\nandroid:\n  min_sdk: 37\n", "set android.target_sdk to 37"},
		{"min_sdk above target_sdk", "name: App\nandroid:\n  min_sdk: 35\n  target_sdk: 34\n", "exceeds target_sdk 34"},
		{"negative target_sdk", "name: App\nandroid:\n  target_sdk: -1\n", "android.target_sdk: must be positive"},
		{"unknown push", "name: App\nandroid:\n  push: fcm\n", `android.push: "fcm" is not unifiedpush`},
		{"fcm without push", "name: App\nandroid:\n  fcm:\n    vapid: " + vapid + "\n    endpoint: https://push.example/\n", "android.fcm: needs android.push: unifiedpush"},
		{"fcm without vapid", "name: App\nandroid:\n  push: unifiedpush\n  fcm:\n    endpoint: https://push.example/\n", "android.fcm.vapid: expected"},
		{"fcm invalid vapid", "name: App\nandroid:\n  push: unifiedpush\n  fcm:\n    vapid: invalid\n    endpoint: https://push.example/\n", "android.fcm.vapid: expected"},
		{"fcm endpoint with query", "name: App\nandroid:\n  push: unifiedpush\n  fcm:\n    vapid: " + vapid + "\n    endpoint: https://push.example/?next=/\n", "is not an https URL ending in /"},
		{"fcm over http", "name: App\nandroid:\n  push: unifiedpush\n  fcm:\n    vapid: " + vapid + "\n    endpoint: http://push.example/\n", `android.fcm.endpoint: "http://push.example/" is not an https URL ending in /`},
		{"fcm endpoint without slash", "name: App\nandroid:\n  push: unifiedpush\n  fcm:\n    vapid: " + vapid + "\n    endpoint: https://push.example/webpush\n", "is not an https URL ending in /"},
		{"unknown orientation", "name: App\nandroid:\n  screen_orientation: Landscape\n", `android.screen_orientation: "Landscape" is not one of`},
		{"channel lowers min_sdk", "name: App\nandroid:\n  min_sdk: 30\n  channels:\n    xiaomi:\n      min_sdk: 29\n", "below android.min_sdk 30"},
		{"channel target below min_sdk", "name: App\nandroid:\n  min_sdk: 33\n  channels:\n    xiaomi:\n      target_sdk: 32\n", "min_sdk 33 exceeds target_sdk 32"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := load(t, tc.yaml); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load err = %v, want substring %q", err, tc.want)
			}
		})
	}
}
