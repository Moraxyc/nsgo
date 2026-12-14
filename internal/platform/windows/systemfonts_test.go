//go:build windows

package windows

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSystemFonts(t *testing.T) {
	if driver.SystemFontLister == nil {
		t.Fatal("driver.SystemFontLister is nil")
	}
	fonts := SystemFonts()
	if len(fonts) == 0 {
		t.Fatal("SystemFonts() returned no fonts")
	}
	byKey := make(map[string]driver.SystemFontFamily, len(fonts))
	for i, f := range fonts {
		if f.Name == "" || strings.HasPrefix(f.Name, ".") || strings.HasPrefix(f.Name, "@") || strings.ContainsRune(f.Name, ',') {
			t.Fatalf("fonts[%d] has invalid name %q", i, f.Name)
		}
		key := strings.ToLower(f.Name)
		if _, dup := byKey[key]; dup {
			t.Fatalf("duplicate family %q", f.Name)
		}
		byKey[key] = f
		if i > 0 && strings.ToLower(fonts[i-1].Name) > key {
			t.Fatalf("fonts not sorted at %d: %q > %q", i, fonts[i-1].Name, f.Name)
		}
	}
	if f, ok := byKey["segoe ui"]; ok && f.Monospace {
		t.Errorf("Segoe UI reported Monospace=true, want false")
	}
	if f, ok := byKey["consolas"]; ok && !f.Monospace {
		t.Errorf("Consolas reported Monospace=false, want true")
	} else if f, ok := byKey["courier new"]; ok && !f.Monospace {
		t.Errorf("Courier New reported Monospace=false, want true")
	}
}
