package syslocale

import (
	"strings"
	"testing"
)

func TestSystemReadsTheUsersLocale(t *testing.T) {
	if got := System(); got == "" || strings.Contains(got, "_") {
		t.Errorf("System = %q, want a BCP 47 tag", got)
	}
	if got := displayLanguage(); got == "" {
		t.Error("displayLanguage is empty")
	}
}

// The language is the display's and the region the regional format's.
func TestCombineTakesTheDisplayLanguage(t *testing.T) {
	for _, c := range []struct{ format, display, want string }{
		{"ja-JP", "en-US", "en-JP"},
		{"en-US", "ja-JP", "ja-US"},
		{"en-US", "en-US", "en-US"},
		{"en-GB", "en-US", "en-GB"},
		{"zh-CN", "zh-CN", "zh-CN"},
		{"zh-TW", "zh-CN", "zh-Hans-TW"},
		{"en-US", "zh-TW", "zh-Hant-US"},
		{"de-DE", "sr-Latn-RS", "sr-Latn-DE"},
		{"es-419", "en-US", "en-419"},
		{"ja-JP", "", "ja-JP"},
	} {
		if got := combine(c.format, c.display, localeInfo); got != c.want {
			t.Errorf("combine(%q, %q) = %q, want %q", c.format, c.display, got, c.want)
		}
	}
}
