package harmony

import (
	"bytes"
	"testing"
)

// TestResIndexRoundTrip verifies that parsing and re-encoding the committed
// host's RestoolV2 resources.index reproduces it byte for byte.
func TestResIndexRoundTrip(t *testing.T) {
	raw, err := host.ReadFile("host/resources.index")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := parseResIndex(raw)
	if err != nil {
		t.Fatalf("parseResIndex: %v", err)
	}
	got, err := idx.marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("round-trip mismatch: got %d bytes, want %d bytes", len(got), len(raw))
	}
}

func resValuesByConfig(t *testing.T, idx *resIndex, resType uint32, name string) (uint32, map[string]string) {
	t.Helper()
	keyName := map[uint32]string{}
	for _, k := range idx.keys {
		switch {
		case len(k.params) == 0:
			keyName[k.id] = "base"
		case len(k.params) == 1 && k.params[0].kind == keyTypeColorMode && k.params[0].value == colorModeDark:
			keyName[k.id] = "dark"
		default:
			keyName[k.id] = "other"
		}
	}
	for _, g := range idx.types {
		if g.resType != resType {
			continue
		}
		for _, item := range g.items {
			if item.name != name {
				continue
			}
			out := make(map[string]string, len(item.values))
			for _, v := range item.values {
				s, err := decodeResString(v.raw)
				if err != nil {
					t.Fatalf("decodeResString(%s): %v", name, err)
				}
				out[keyName[v.cfgID]] = s
			}
			return item.id, out
		}
	}
	return 0, nil
}

func TestResIndexApplyLaunchScreen(t *testing.T) {
	raw, err := host.ReadFile("host/resources.index")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("light and dark background and image", func(t *testing.T) {
		idx, err := parseResIndex(raw)
		if err != nil {
			t.Fatal(err)
		}
		bgID, iconID := idx.applyLaunchScreen(LaunchScreen{
			Light: LaunchAppearance{Background: "#F5F1EA", Image: []byte("light")},
			Dark:  LaunchAppearance{Background: "#201C26", Image: []byte("dark")},
		}, "entry")
		if bgID != 0x01000002 {
			t.Errorf("bgID = %#x, want 0x01000002", bgID)
		}
		if iconID != 0x01000005 {
			t.Errorf("iconID = %#x, want 0x01000005", iconID)
		}
		encoded, err := idx.marshal()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parseResIndex(encoded)
		if err != nil {
			t.Fatalf("re-parse failed: %v", err)
		}
		if len(parsed.keys) != 2 {
			t.Fatalf("key count = %d, want 2 (base + dark)", len(parsed.keys))
		}
		if gotID, vals := resValuesByConfig(t, parsed, resTypeColor, launchBackgroundName); gotID != bgID ||
			vals["base"] != "#f5f1ea" || vals["dark"] != "#201c26" || len(vals) != 2 {
			t.Errorf("start_window_background = (%#x, %v)", gotID, vals)
		}
		if gotID, vals := resValuesByConfig(t, parsed, resTypeMedia, launchIconName); gotID != iconID ||
			vals["base"] != "entry/"+launchBaseImageFile || vals["dark"] != "entry/"+launchDarkImageFile || len(vals) != 2 {
			t.Errorf("nsgo_launch_image = (%#x, %v)", gotID, vals)
		}
		// Existing host resources stay intact.
		if _, vals := resValuesByConfig(t, parsed, resTypeMedia, "app_icon"); vals["base"] != "entry/resources/base/media/app_icon.svg" {
			t.Errorf("app_icon changed: %v", vals)
		}
		if _, vals := resValuesByConfig(t, parsed, 9, "app_name"); vals["base"] != "NSGo" {
			t.Errorf("app_name changed: %v", vals)
		}

		// Re-applying without dark overrides removes dark values and prunes the unused dark key.
		bgID2, iconID2 := parsed.applyLaunchScreen(LaunchScreen{
			Light: LaunchAppearance{Background: "#112233", Image: []byte("light-only")},
		}, "entry")
		if bgID2 != bgID || iconID2 != iconID {
			t.Errorf("re-applied IDs = (%#x, %#x), want (%#x, %#x)", bgID2, iconID2, bgID, iconID)
		}
		encoded2, err := parsed.marshal()
		if err != nil {
			t.Fatal(err)
		}
		parsed2, err := parseResIndex(encoded2)
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed2.keys) != 1 {
			t.Errorf("unused dark key was not pruned: %d keys remain", len(parsed2.keys))
		}
		if _, vals := resValuesByConfig(t, parsed2, resTypeColor, launchBackgroundName); vals["base"] != "#112233" || len(vals) != 1 {
			t.Errorf("re-applied background = %v", vals)
		}
		if _, vals := resValuesByConfig(t, parsed2, resTypeMedia, launchIconName); vals["base"] != "entry/"+launchBaseImageFile || len(vals) != 1 {
			t.Errorf("re-applied icon = %v", vals)
		}
	})

	t.Run("background only leaves launch icon unset and adds no dark key without dark override", func(t *testing.T) {
		idx, err := parseResIndex(raw)
		if err != nil {
			t.Fatal(err)
		}
		bgID, iconID := idx.applyLaunchScreen(LaunchScreen{
			Light: LaunchAppearance{Background: "#14A7CD"},
		}, "entry")
		if bgID != 0x01000002 || iconID != 0 {
			t.Fatalf("IDs = (%#x, %#x), want (0x01000002, 0)", bgID, iconID)
		}
		encoded, err := idx.marshal()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parseResIndex(encoded)
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed.keys) != 1 {
			t.Errorf("key count = %d, want 1", len(parsed.keys))
		}
		if _, vals := resValuesByConfig(t, parsed, resTypeColor, launchBackgroundName); vals["base"] != "#14a7cd" || len(vals) != 1 {
			t.Errorf("start_window_background = %v", vals)
		}
		if id, _ := resValuesByConfig(t, parsed, resTypeMedia, launchIconName); id != 0 {
			t.Errorf("unexpected nsgo_launch_image id %#x", id)
		}
	})

	t.Run("rejects malformed resources.index", func(t *testing.T) {
		for _, bad := range [][]byte{
			nil,
			[]byte("index"),
			append([]byte("RestoolV1 "), make([]byte, 200)...),
			raw[:len(raw)-5],
		} {
			if _, err := parseResIndex(bad); err == nil {
				t.Errorf("parseResIndex accepted invalid %d-byte input", len(bad))
			}
		}
	})
}
