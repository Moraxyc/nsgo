package main

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	projectcfg "github.com/nsgo-dev/nsgo/project"
	"go.yaml.in/yaml/v3"
)

func TestSignMacAppSignsLibrariesBeforeBundle(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Fixture.app")
	frameworks := filepath.Join(app, "Contents", "Frameworks")
	lib := filepath.Join(frameworks, "fixture.dylib")
	if err := os.MkdirAll(frameworks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p := &project{}
	p.Sign.Identity = "fixture identity"
	paths := []string{lib, app}
	calls := 0
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		if calls >= len(paths) {
			t.Fatalf("unexpected signing command %s %q", cmd.name, cmd.args)
		}
		want := []string{"--force", "--sign", "fixture identity", paths[calls]}
		if cmd.name != "codesign" || !slices.Equal(cmd.args, want) {
			t.Fatalf("sign command %d: %s %q, want codesign %q", calls, cmd.name, cmd.args, want)
		}
		calls++
		return nil, nil
	})
	if err := signMacApp(ctx, p, app); err != nil || calls != len(paths) {
		t.Fatalf("signing returned %v after %d commands", err, calls)
	}
}

// berTLV builds a definite-length DER/BER TLV element.
func berTLV(tag byte, content []byte) []byte {
	var out []byte
	out = append(out, tag)
	n := len(content)
	switch {
	case n < 0x80:
		out = append(out, byte(n))
	case n <= 0xff:
		out = append(out, 0x81, byte(n))
	case n <= 0xffff:
		out = append(out, 0x82, byte(n>>8), byte(n))
	default:
		out = append(out, 0x84, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	return append(out, content...)
}

// berIndefinite builds an indefinite-length BER constructed TLV element.
func berIndefinite(tag byte, parts ...[]byte) []byte {
	out := []byte{tag, 0x80}
	for _, p := range parts {
		out = append(out, p...)
	}
	return append(out, 0x00, 0x00)
}

// buildTestCMSDefinite wraps payload in a valid definite-length CMS SignedData
// DER structure (RFC 5652) matching Apple provisioning profiles.
func buildTestCMSDefinite(payload []byte) []byte {
	idSignedData := berTLV(0x06, []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x02})
	idData := berTLV(0x06, []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x01})
	version := berTLV(0x02, []byte{0x01})
	digestAlgs := berTLV(0x31, nil)
	eContent := berTLV(0xa0, berTLV(0x04, payload))
	encap := berTLV(0x30, append(idData, eContent...))
	signedData := berTLV(0x30, append(append(version, digestAlgs...), encap...))
	return berTLV(0x30, append(idSignedData, berTLV(0xa0, signedData)...))
}

// buildTestCMSIndefinite wraps payload chunks in an indefinite-length BER CMS
// SignedData with a constructed OCTET STRING (as streaming encoders emit).
func buildTestCMSIndefinite(chunks ...[]byte) []byte {
	idSignedData := berTLV(0x06, []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x02})
	idData := berTLV(0x06, []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x01})
	version := berTLV(0x02, []byte{0x01})
	digestAlgs := berTLV(0x31, nil)
	var parts [][]byte
	for _, c := range chunks {
		parts = append(parts, berTLV(0x04, c))
	}
	eContent := berIndefinite(0xa0, berIndefinite(0x24, parts...))
	encap := berIndefinite(0x30, idData, eContent)
	signedData := berIndefinite(0x30, version, digestAlgs, encap)
	return berIndefinite(0x30, idSignedData, berIndefinite(0xa0, signedData))
}

func TestReadProfileDecodesCMSWithoutSecurity(t *testing.T) {
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		t.Fatalf("readProfile must not shell out to %s %q", cmd.name, cmd.args)
		return nil, nil
	})
	xmlPlist := encodePlist(map[string]any{
		"Name": "Fixture",
		"Entitlements": map[string]any{
			"application-identifier": "ABCDE12345.dev.example.fixture",
		},
	})

	t.Run("definite length CMS SignedData", func(t *testing.T) {
		profile, err := readProfile(ctx, buildTestCMSDefinite(xmlPlist))
		if err != nil {
			t.Fatalf("readProfile definite: %v", err)
		}
		if profile["Name"] != "Fixture" {
			t.Fatalf("Name = %v, want Fixture", profile["Name"])
		}
	})

	t.Run("indefinite length CMS with constructed OCTET STRING parts", func(t *testing.T) {
		mid := len(xmlPlist) / 2
		cms := buildTestCMSIndefinite(xmlPlist[:17], nil, xmlPlist[17:mid], xmlPlist[mid:])
		profile, err := readProfile(ctx, cms)
		if err != nil {
			t.Fatalf("readProfile indefinite: %v", err)
		}
		if profile["Name"] != "Fixture" {
			t.Fatalf("Name = %v, want Fixture", profile["Name"])
		}
	})

	t.Run("nested constructed OCTET STRING parts are joined in order", func(t *testing.T) {
		nested := berTLV(0x24, append(
			berTLV(0x04, []byte("hello ")),
			berTLV(0x24, append(berTLV(0x04, nil), berTLV(0x04, []byte("world"))...))...,
		))
		var out []byte
		if !berOctetString(nested, 0, &out) || string(out) != "hello world" {
			t.Fatalf("berOctetString = %q, want %q", out, "hello world")
		}
	})

	t.Run("plain XML plist", func(t *testing.T) {
		profile, err := readProfile(ctx, xmlPlist)
		if err != nil || profile["Name"] != "Fixture" {
			t.Fatalf("plain XML profile = %v, %v", profile, err)
		}
	})

	t.Run("invalid and bounded nesting inputs fail cleanly", func(t *testing.T) {
		deepIndef := make([]byte, 0, 200)
		for range 40 {
			deepIndef = append(deepIndef, 0x30, 0x80)
		}
		for range 40 {
			deepIndef = append(deepIndef, 0x00, 0x00)
		}
		deepOctet := berTLV(0x04, []byte("x"))
		for range 40 {
			deepOctet = berTLV(0x24, deepOctet)
		}
		definite := buildTestCMSDefinite(xmlPlist)
		indefinite := buildTestCMSIndefinite(xmlPlist[:20], xmlPlist[20:])
		for _, bad := range [][]byte{
			nil,
			[]byte("not CMS"),
			definite[:len(definite)-10],
			indefinite[:len(indefinite)-4],
			{0x30, 0x89, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09}, // length wider than 8 bytes
			{0x30, 0x7f, 0x01}, // length past end
			deepIndef,
		} {
			if _, err := readProfile(ctx, bad); err == nil {
				t.Errorf("readProfile accepted invalid input len=%d", len(bad))
			}
		}
		var out []byte
		if berOctetString(deepOctet, 0, &out) {
			t.Error("berOctetString accepted nesting deeper than maxBERDepth")
		}
	})
}

func TestSignMacAppUnsignedLeavesBundleUnsignedAndWritesEntitlements(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Fixture.app")
	frameworks := filepath.Join(app, "Contents", "Frameworks")
	if err := os.MkdirAll(frameworks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(frameworks, "fixture.dylib"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		t.Fatalf("unsigned macOS build must not invoke %s %q", cmd.name, cmd.args)
		return nil, nil
	})
	p := &project{Name: "Fixture", ID: "dev.example.fixture"}
	p.MacOS.Entitlements = map[string]any{
		"com.apple.security.files.downloads.read-write": true,
	}
	p.Widgets = []widgetKind{{Kind: "counter", Name: "Counter"}}

	var err error
	stderr := captureStderr(t, func() {
		err = signMacApp(ctx, p, app)
	})
	if err != nil {
		t.Fatalf("signMacApp unsigned: %v", err)
	}
	if !strings.Contains(stderr, "unsigned:") {
		t.Errorf("stderr %q missing unsigned notice", stderr)
	}
	appEntsPath := filepath.Join(dir, "Fixture.entitlements")
	rawAppEnts, err := os.ReadFile(appEntsPath)
	if err != nil {
		t.Fatalf("missing app entitlements file: %v", err)
	}
	decoded, err := decodePlist(rawAppEnts)
	if err != nil {
		t.Fatalf("decode app entitlements: %v", err)
	}
	if got := decoded.(map[string]any)["com.apple.security.files.downloads.read-write"]; got != true {
		t.Fatalf("app entitlements = %#v", decoded)
	}
	widgetEntsPath := filepath.Join(dir, "dev.example.fixture.widgets.entitlements")
	if _, err := os.Stat(widgetEntsPath); err != nil {
		t.Fatalf("missing widget entitlements file: %v", err)
	}

	// Clearing macos.entitlements removes stale Fixture.entitlements.
	p.MacOS.Entitlements = nil
	p.Widgets = nil
	if err := signMacApp(ctx, p, app); err != nil {
		t.Fatalf("signMacApp unsigned without entitlements: %v", err)
	}
	if _, err := os.Stat(appEntsPath); !os.IsNotExist(err) {
		t.Errorf("stale %s was not removed: err=%v", appEntsPath, err)
	}
}

func TestSignMacAppClaimsKeychainAccessGroups(t *testing.T) {
	const manifest = `name: Fixture
id: dev.example.fixture
apple:
  info:
    NSMicrophoneUsageDescription: Calls
macos:
  entitlements:
    com.apple.security.files.downloads.read-write: true
    keychain-access-groups:
      - ABCDE12345.dev.example.shared
      - ABCDE12345.dev.example.fixture
`
	for _, tc := range []struct {
		name     string
		identity string
		notarize string
		want     map[string]any
	}{
		{
			name:     "Developer ID without notarization",
			identity: "Developer ID Application: Jane (ABCDE12345)",
			want: map[string]any{
				"com.apple.security.files.downloads.read-write": true,
				"keychain-access-groups":                        []any{"ABCDE12345.dev.example.shared", "ABCDE12345.dev.example.fixture"},
			},
		},
		{
			name:     "Developer ID with notarization merges hardened entitlements",
			identity: "Developer ID Application: Jane (ABCDE12345)",
			notarize: "nsgo",
			want: map[string]any{
				"com.apple.security.device.audio-input":         true,
				"com.apple.security.files.downloads.read-write": true,
				"keychain-access-groups":                        []any{"ABCDE12345.dev.example.shared", "ABCDE12345.dev.example.fixture"},
			},
		},
		{
			name:     "ad hoc keeps safe macos.entitlements and omits keychain-access-groups",
			identity: "-",
			want: map[string]any{
				"com.apple.security.files.downloads.read-write": true,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p project
			if err := yaml.Unmarshal([]byte(manifest), &p); err != nil {
				t.Fatal(err)
			}
			p.Sign.Identity = tc.identity
			p.Sign.Notarize = tc.notarize
			p.Release = tc.notarize != ""
			app := filepath.Join(t.TempDir(), "Fixture.app")
			if err := os.MkdirAll(app, 0o755); err != nil {
				t.Fatal(err)
			}
			var gotEnts map[string]any
			ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
				if cmd.name != "codesign" {
					t.Fatalf("unexpected command %s %q", cmd.name, cmd.args)
				}
				if i := slices.Index(cmd.args, "--entitlements"); i >= 0 {
					data, err := os.ReadFile(cmd.args[i+1])
					if err != nil {
						t.Fatalf("reading entitlements plist: %v", err)
					}
					v, err := decodePlist(data)
					if err != nil {
						t.Fatalf("decoding entitlements plist: %v", err)
					}
					gotEnts, _ = v.(map[string]any)
				}
				return nil, nil
			})
			if err := signMacApp(ctx, &p, app); err != nil {
				t.Fatalf("signMacApp: %v", err)
			}
			if !reflect.DeepEqual(gotEnts, tc.want) {
				t.Fatalf("entitlements = %#v, want %#v", gotEnts, tc.want)
			}
		})
	}
}

func TestSignMacAppAppliesMacOSEntitlementsAndWarnsRestricted(t *testing.T) {
	const manifest = `name: Fixture
id: dev.example.fixture
apple:
  info:
    NSMicrophoneUsageDescription: Calls
    NSCameraUsageDescription: Video
macos:
  entitlements:
    com.apple.security.hypervisor: true
    com.apple.security.cs.allow-jit: true
    com.apple.security.device.audio-input: false
    com.apple.developer.associated-domains:
      - applinks:example.com
    aps-environment: development
    keychain-access-groups:
      - ABCDE12345.dev.example.fixture
`
	for _, tc := range []struct {
		name         string
		identity     string
		notarize     string
		wantCodesign bool
		want         map[string]any
		wantWarns    []string
		forbidWarns  []string
	}{
		{
			name:         "Developer ID with notarization merges and overrides hardened entitlements",
			identity:     "Developer ID Application: Jane (ABCDE12345)",
			notarize:     "nsgo",
			wantCodesign: true,
			want: map[string]any{
				"com.apple.security.hypervisor":         true,
				"com.apple.security.cs.allow-jit":       true,
				"com.apple.security.device.audio-input": false,
				"com.apple.security.device.camera":      true,
				"keychain-access-groups":                []any{"ABCDE12345.dev.example.fixture"},
			},
			wantWarns:   []string{"aps-environment, com.apple.developer.associated-domains", "sign.macos_profile"},
			forbidWarns: []string{"keychain-access-groups"},
		},
		{
			name:         "ad hoc identity applies safe entitlements and warns on restricted ones",
			identity:     "-",
			wantCodesign: true,
			want: map[string]any{
				"com.apple.security.hypervisor":         true,
				"com.apple.security.cs.allow-jit":       true,
				"com.apple.security.device.audio-input": false,
			},
			wantWarns: []string{
				"aps-environment, com.apple.developer.associated-domains",
				"sign.macos_profile",
				"keychain-access-groups",
				"ad hoc signing",
			},
		},
		{
			name:         "empty identity warns without re-signing",
			identity:     "",
			wantCodesign: false,
			wantWarns: []string{
				"aps-environment, com.apple.developer.associated-domains",
				"keychain-access-groups",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p project
			if err := yaml.Unmarshal([]byte(manifest), &p); err != nil {
				t.Fatal(err)
			}
			p.Sign.Identity = tc.identity
			p.Sign.Notarize = tc.notarize
			p.Release = tc.notarize != ""
			app := filepath.Join(t.TempDir(), "Fixture.app")
			if err := os.MkdirAll(app, 0o755); err != nil {
				t.Fatal(err)
			}
			var gotEnts map[string]any
			signed := false
			ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
				if cmd.name != "codesign" {
					t.Fatalf("unexpected command %s %q", cmd.name, cmd.args)
				}
				signed = true
				if i := slices.Index(cmd.args, "--entitlements"); i >= 0 {
					data, err := os.ReadFile(cmd.args[i+1])
					if err != nil {
						t.Fatalf("reading entitlements plist: %v", err)
					}
					v, err := decodePlist(data)
					if err != nil {
						t.Fatalf("decoding entitlements plist: %v", err)
					}
					gotEnts, _ = v.(map[string]any)
				}
				return nil, nil
			})
			var err error
			stderr := captureStderr(t, func() {
				err = signMacApp(ctx, &p, app)
			})
			if err != nil {
				t.Fatalf("signMacApp: %v", err)
			}
			if signed != tc.wantCodesign {
				t.Fatalf("codesign invoked = %t, want %t", signed, tc.wantCodesign)
			}
			if !reflect.DeepEqual(gotEnts, tc.want) {
				t.Fatalf("entitlements = %#v, want %#v", gotEnts, tc.want)
			}
			for _, w := range tc.wantWarns {
				if !strings.Contains(stderr, w) {
					t.Errorf("stderr %q missing warning %q", stderr, w)
				}
			}
			for _, w := range tc.forbidWarns {
				if strings.Contains(stderr, w) {
					t.Errorf("stderr %q unexpectedly warned about %q", stderr, w)
				}
			}
		})
	}
}

func TestSignUniversalAdHocAppliesMacOSEntitlements(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Fixture.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "Fixture"), []byte("app"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := &project{Name: "Fixture", ID: "dev.example.fixture"}
	p.MacOS.Entitlements = map[string]any{
		"com.apple.security.hypervisor":        true,
		"com.apple.developer.applesignin":      []any{"Default"},
		"keychain-access-groups":               []any{"ABCDE12345.dev.example.fixture"},
		"com.apple.security.temporary-example": 3,
	}
	var gotEnts map[string]any
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		if cmd.name != "codesign" {
			t.Fatalf("unexpected command %s %q", cmd.name, cmd.args)
		}
		if i := slices.Index(cmd.args, "--entitlements"); i >= 0 {
			data, err := os.ReadFile(cmd.args[i+1])
			if err != nil {
				t.Fatalf("reading entitlements plist: %v", err)
			}
			v, err := decodePlist(data)
			if err != nil {
				t.Fatalf("decoding entitlements plist: %v", err)
			}
			gotEnts, _ = v.(map[string]any)
		}
		return nil, nil
	})
	p.Sign.Identity = "-"
	var err error
	stderr := captureStderr(t, func() {
		err = signMacApp(ctx, p, app)
	})
	if err != nil {
		t.Fatalf("signMacApp: %v", err)
	}
	want := map[string]any{
		"com.apple.security.hypervisor":        true,
		"com.apple.security.temporary-example": int64(3),
	}
	if !reflect.DeepEqual(gotEnts, want) {
		t.Fatalf("entitlements = %#v, want %#v", gotEnts, want)
	}
	for _, w := range []string{"com.apple.developer.applesignin", "keychain-access-groups"} {
		if !strings.Contains(stderr, w) {
			t.Errorf("stderr %q missing warning %q", stderr, w)
		}
	}
}

func TestSignForStoreDropsWildcardKeychainAccessGroupsAndMatchesXcode(t *testing.T) {
	const (
		team     = "LXCL4Z68GU"
		bundleID = "ai.yldm.kando.mobile"
	)
	expandXcode := func(groups []any) []any {
		out := make([]any, len(groups))
		for i, g := range groups {
			out[i] = strings.ReplaceAll(g.(string), "$(AppIdentifierPrefix)", team+".")
		}
		return out
	}

	for _, tc := range []struct {
		name     string
		sys      *appleOS
		declared []string
		profile  []any
		want     []any
		wantErr  string
	}{
		{
			name:    "iOS default replaces profile wildcard and com.apple.token",
			sys:     iOS,
			profile: []any{team + ".*", "com.apple.token"},
			want:    []any{team + "." + bundleID},
		},
		{
			name:    "tvOS default replaces profile wildcard",
			sys:     tvOS,
			profile: []any{team + ".*", "com.apple.token"},
			want:    []any{team + "." + bundleID},
		},
		{
			name:     "declared bare shared group keeps bundle group first",
			sys:      iOS,
			declared: []string{"ai.yldm.shared"},
			profile:  []any{team + ".*", "com.apple.token"},
			want:     []any{team + "." + bundleID, team + ".ai.yldm.shared"},
		},
		{
			name:     "wildcard migration entry stays second after bundle group",
			sys:      iOS,
			declared: []string{"*"},
			profile:  []any{team + ".*", "com.apple.token"},
			want:     []any{team + "." + bundleID, team + ".*"},
		},
		{
			name:     "explicitly ordered self group preserves order",
			sys:      iOS,
			declared: []string{"ai.yldm.shared", bundleID},
			profile:  []any{team + ".*"},
			want:     []any{team + ".ai.yldm.shared", team + "." + bundleID},
		},
		{
			name:     "ungranted group fails validation",
			sys:      iOS,
			declared: []string{"OTHER12345.ai.yldm.shared"},
			profile:  []any{team + ".*", "com.apple.token"},
			wantErr:  "does not grant keychain access group OTHER12345.ai.yldm.shared",
		},
		{
			name:    "wrong team wildcard in profile fails validation",
			sys:     iOS,
			profile: []any{"OTHER12345.*"},
			wantErr: "does not grant keychain access group " + team + "." + bundleID,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &project{Dir: dir, Name: "Kando", ID: bundleID, Version: "1.0.0"}
			p.Apple.KeychainAccessGroups = tc.declared
			p.Sign.Identity = "Apple Distribution: Example (" + team + ")"
			p.Sign.Profile = filepath.Join(dir, "AppStore.mobileprovision")
			profileData := encodePlist(map[string]any{
				"Name": "AppStore",
				"Entitlements": map[string]any{
					"application-identifier":              team + "." + bundleID,
					"com.apple.developer.team-identifier": team,
					keychainAccessGroupsEntitlement:       tc.profile,
				},
			})
			if err := os.WriteFile(p.Sign.Profile, profileData, 0o600); err != nil {
				t.Fatal(err)
			}
			app := filepath.Join(dir, "Kando.app")
			if err := os.MkdirAll(app, 0o755); err != nil {
				t.Fatal(err)
			}
			var gotEnts map[string]any
			ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
				if cmd.name != "codesign" {
					t.Fatalf("unexpected command %s %q", cmd.name, cmd.args)
				}
				if i := slices.Index(cmd.args, "--entitlements"); i >= 0 {
					data, err := os.ReadFile(cmd.args[i+1])
					if err != nil {
						t.Fatal(err)
					}
					v, err := decodePlist(data)
					if err != nil {
						t.Fatal(err)
					}
					gotEnts, _ = v.(map[string]any)
				}
				return nil, nil
			})
			err := signForStore(ctx, p, tc.sys, app)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("signForStore error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("signForStore: %v", err)
			}
			gotGroups, _ := gotEnts[keychainAccessGroupsEntitlement].([]any)
			if !reflect.DeepEqual(gotGroups, tc.want) {
				t.Fatalf("store keychain-access-groups = %#v, want %#v", gotGroups, tc.want)
			}
			// Compare against Xcode automatic signing entitlements for the same project.
			xcodeEnts := p.xcodeEntitlements(false, false)
			xcodeGroups, _ := xcodeEnts[keychainAccessGroupsEntitlement].([]any)
			if expanded := expandXcode(xcodeGroups); !reflect.DeepEqual(expanded, gotGroups) {
				t.Fatalf("expanded Xcode keychain-access-groups = %#v, want store %#v", expanded, gotGroups)
			}
		})
	}
}

// A store build of an app with apple.push takes the push environment from its profile, and a profile without one refuses it.
func TestSignForStoreNeedsPush(t *testing.T) {
	for _, tc := range []struct{ environment, want string }{{"production", ""}, {"", "Push Notifications capability"}} {
		dir := t.TempDir()
		p := &project{Dir: dir, Name: "Hello", ID: "dev.example.hello", Version: "1.0.0"}
		p.Apple.Push = true
		p.Sign.Identity = "Apple Distribution: Example (TEAM)"
		p.Sign.Profile = filepath.Join(dir, "AppStore.mobileprovision")
		granted := map[string]any{"application-identifier": "TEAM.dev.example.hello", keychainAccessGroupsEntitlement: []any{"TEAM.*"}}
		if tc.environment != "" {
			granted[pushEntitlement] = tc.environment
		}
		if err := os.WriteFile(p.Sign.Profile, encodePlist(map[string]any{"Name": "AppStore", "Entitlements": granted}), 0o600); err != nil {
			t.Fatal(err)
		}
		app := filepath.Join(dir, "Hello.app")
		if err := os.MkdirAll(app, 0o755); err != nil {
			t.Fatal(err)
		}
		var signed any
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			if i := slices.Index(cmd.args, "--entitlements"); i >= 0 {
				data, err := os.ReadFile(cmd.args[i+1])
				if err != nil {
					t.Fatal(err)
				}
				signed, err = decodePlist(data)
				if err != nil {
					t.Fatal(err)
				}
			}
			return nil, nil
		})
		err := signForStore(ctx, p, iOS, app)
		if tc.want != "" {
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("profile without push: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if ents, _ := signed.(map[string]any); ents[pushEntitlement] != tc.environment {
			t.Errorf("signed with %v", signed)
		}
	}
}

func TestIOSExtensionsDropWildcardKeychainAccessGroups(t *testing.T) {
	const (
		team     = "LXCL4Z68GU"
		bundleID = "ai.yldm.kando.mobile"
	)
	dir := t.TempDir()
	p := &project{
		Dir:      dir,
		Name:     "Kando",
		ID:       bundleID,
		Version:  "1.0.0",
		Widgets:  []widgetKind{{Kind: "status"}},
		Keyboard: &projectcfg.Keyboard{ID: bundleID + ".keyboard", Name: "Kando Keyboard", Main: "./keyboard"},
		AppClip:  &appClip{Name: "Kando Clip", ID: bundleID + ".Clip"},
	}
	p.Apple.ShareTypes = []string{"public.url"}
	p.Sign.Identity = "Apple Distribution: Example (" + team + ")"

	writeProf := func(name, appID string, extra map[string]any) string {
		ents := map[string]any{
			"application-identifier":                appID,
			"com.apple.developer.team-identifier":   team,
			"com.apple.security.application-groups": []any{p.appGroup()},
			keychainAccessGroupsEntitlement:         []any{team + ".*", "com.apple.token"},
		}
		maps.Copy(ents, extra)
		path := filepath.Join(dir, name+".mobileprovision")
		if err := os.WriteFile(path, encodePlist(map[string]any{"Name": name, "Entitlements": ents}), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	p.Sign.Profile = writeProf("app", team+"."+bundleID, map[string]any{
		"com.apple.developer.associated-appclip-app-identifiers": []any{team + "." + p.AppClip.ID},
	})
	p.Sign.WidgetsProfile = writeProf("widgets", team+"."+bundleID+".widgets", nil)
	p.Sign.ShareProfile = writeProf("share", team+"."+bundleID+".share", nil)
	p.Sign.KeyboardProfile = writeProf("keyboard", team+"."+p.Keyboard.ID, nil)
	p.Sign.ClipProfile = writeProf("clip", team+"."+p.AppClip.ID, map[string]any{
		"com.apple.developer.parent-application-identifiers": []any{team + "." + bundleID},
	})
	p.Sign.AssetPacksProfile = writeProf("assets", team+"."+bundleID+".assetdownloader", nil)
	p.Keyboard = &projectcfg.Keyboard{ID: bundleID + ".keyboard"}
	p.Sign.KeyboardProfile = writeProf("keyboard", team+"."+p.Keyboard.ID, nil)

	app := filepath.Join(dir, "Kando.app")
	for _, sub := range []string{
		iosWidgetsAppex(app),
		iosSharePath(app),
		iosKeyboardPath(app),
		iosClipApp(p, app),
		assetDownloaderAppex(app),
		iosKeyboardPath(app),
	} {
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	gotByTarget := map[string][]any{}
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		if cmd.name != "codesign" {
			t.Fatalf("unexpected command %s %q", cmd.name, cmd.args)
		}
		target := cmd.args[len(cmd.args)-1]
		if i := slices.Index(cmd.args, "--entitlements"); i >= 0 {
			data, err := os.ReadFile(cmd.args[i+1])
			if err != nil {
				t.Fatal(err)
			}
			v, err := decodePlist(data)
			if err != nil {
				t.Fatal(err)
			}
			ents := v.(map[string]any)
			groups, _ := ents[keychainAccessGroupsEntitlement].([]any)
			gotByTarget[target] = groups
		}
		return nil, nil
	})
	if err := signForStore(ctx, p, iOS, app); err != nil {
		t.Fatalf("signForStore: %v", err)
	}
	for target, want := range map[string][]any{
		app:                       {team + "." + bundleID},
		iosWidgetsAppex(app):      {team + "." + bundleID + ".widgets"},
		iosSharePath(app):         {team + "." + bundleID + ".share"},
		iosKeyboardPath(app):      {team + "." + p.Keyboard.ID},
		iosClipApp(p, app):        {team + "." + p.AppClip.ID},
		assetDownloaderAppex(app): {team + "." + bundleID + ".assetdownloader"},
		iosKeyboardPath(app):      {team + "." + p.Keyboard.ID},
	} {
		if !reflect.DeepEqual(gotByTarget[target], want) {
			t.Errorf("%s keychain-access-groups = %#v, want %#v", filepath.Base(target), gotByTarget[target], want)
		}
	}

	// A group the keyboard's profile does not grant fails the build.
	p.Apple.KeychainAccessGroups = []string{"$(AppIdentifierPrefix)shared"}
	p.Sign.KeyboardProfile = writeProf("narrow", team+"."+p.Keyboard.ID, map[string]any{keychainAccessGroupsEntitlement: []any{team + "." + p.Keyboard.ID}})
	if err := signIOSKeyboard(ctx, p, app, p.Sign.Identity); err == nil || !strings.Contains(err.Error(), "sign.keyboard_profile does not grant keychain access group "+team+".shared") {
		t.Errorf("signIOSKeyboard = %v, want the group its profile lacks", err)
	}
}

func TestSignIOSKeyboardKeychainAccessGroups(t *testing.T) {
	const (
		team       = "LXCL4Z68GU"
		bundleID   = "ai.yldm.kando.mobile"
		keyboardID = bundleID + ".keyboard"
	)
	for _, tc := range []struct {
		name     string
		declared []string
		profile  []any
		want     []any
		wantErr  string
	}{
		{
			name:    "default replaces profile wildcard and com.apple.token with keyboard identifier",
			profile: []any{team + ".*", "com.apple.token"},
			want:    []any{team + "." + keyboardID},
		},
		{
			name:     "declared groups follow keyboard identifier",
			declared: []string{"ai.yldm.shared"},
			profile:  []any{team + ".*", "com.apple.token"},
			want:     []any{team + "." + keyboardID, team + ".ai.yldm.shared"},
		},
		{
			name:     "ungranted declared group fails and names sign.keyboard_profile",
			declared: []string{"OTHER12345.ai.yldm.shared"},
			profile:  []any{team + ".*", "com.apple.token"},
			wantErr:  "sign.keyboard_profile does not grant keychain access group OTHER12345.ai.yldm.shared",
		},
		{
			name:    "profile not granting keyboard identifier fails and names sign.keyboard_profile",
			profile: []any{"OTHER12345.*"},
			wantErr: "sign.keyboard_profile does not grant keychain access group " + team + "." + keyboardID,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &project{
				Dir:      dir,
				Name:     "Kando",
				ID:       bundleID,
				Version:  "1.0.0",
				Keyboard: &projectcfg.Keyboard{ID: keyboardID, Name: "Kando Keyboard", Main: "./keyboard"},
			}
			p.Apple.KeychainAccessGroups = tc.declared
			p.Sign.KeyboardProfile = filepath.Join(dir, "Keyboard.mobileprovision")
			profileData := encodePlist(map[string]any{
				"Name": "Keyboard",
				"Entitlements": map[string]any{
					"application-identifier":              team + "." + keyboardID,
					"com.apple.developer.team-identifier": team,
					keychainAccessGroupsEntitlement:       tc.profile,
				},
			})
			if err := os.WriteFile(p.Sign.KeyboardProfile, profileData, 0o600); err != nil {
				t.Fatal(err)
			}
			app := filepath.Join(dir, "Kando.app")
			if err := os.MkdirAll(iosKeyboardPath(app), 0o755); err != nil {
				t.Fatal(err)
			}
			var gotGroups []any
			signed := false
			ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
				if cmd.name != "codesign" {
					t.Fatalf("unexpected command %s %q", cmd.name, cmd.args)
				}
				signed = true
				if i := slices.Index(cmd.args, "--entitlements"); i >= 0 {
					data, err := os.ReadFile(cmd.args[i+1])
					if err != nil {
						t.Fatal(err)
					}
					v, err := decodePlist(data)
					if err != nil {
						t.Fatal(err)
					}
					ents, _ := v.(map[string]any)
					gotGroups, _ = ents[keychainAccessGroupsEntitlement].([]any)
				}
				return nil, nil
			})
			err := signIOSKeyboard(ctx, p, app, "Apple Distribution: Example ("+team+")")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("signIOSKeyboard error = %v, want %q", err, tc.wantErr)
				}
				if signed {
					t.Fatal("codesign ran despite ungranted keychain access group")
				}
				return
			}
			if err != nil {
				t.Fatalf("signIOSKeyboard: %v", err)
			}
			if !signed {
				t.Fatal("codesign did not run")
			}
			if !reflect.DeepEqual(gotGroups, tc.want) {
				t.Fatalf("keyboard keychain-access-groups = %#v, want %#v", gotGroups, tc.want)
			}
		})
	}
}

// TestIOSAssetDownloaderRefusesProfileWithoutEntitlements checks that a
// profile without entitlements fails with an error rather than a panic.
func TestIOSAssetDownloaderRefusesProfileWithoutEntitlements(t *testing.T) {
	dir := t.TempDir()
	p := &project{Dir: dir, Name: "Kando", ID: "ai.yldm.kando.mobile", Version: "1.0.0"}
	profile := filepath.Join(dir, "assets.mobileprovision")
	if err := os.WriteFile(profile, encodePlist(map[string]any{"Name": "assets"}), 0o600); err != nil {
		t.Fatal(err)
	}
	p.Sign.AssetPacksProfile = profile
	app := filepath.Join(dir, "Kando.app")
	if err := os.MkdirAll(assetDownloaderAppex(app), 0o755); err != nil {
		t.Fatal(err)
	}
	err := signIOSAssetDownloader(context.Background(), p, app, "Apple Distribution: Example")
	if err == nil || !strings.Contains(err.Error(), "has no entitlements") {
		t.Fatalf("signIOSAssetDownloader = %v, want a missing entitlements error", err)
	}
}
