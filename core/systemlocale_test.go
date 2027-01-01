package core

import (
	goruntime "runtime"
	"strings"
	"testing"
)

// This test's process links no backend and never runs an app, as a command line handled before nsgo.Run does not.
func TestSystemLocale(t *testing.T) {
	switch goruntime.GOOS {
	case "android":
		if got := SystemLocale(); got != "" {
			t.Errorf("SystemLocale = %q before the runtime tells it, want none", got)
		}
	case "linux":
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_MESSAGES", "zh_TW.UTF-8")
		t.Setenv("LANG", "en_US.UTF-8")
		if got := SystemLocale(); got != "zh-TW" {
			t.Errorf("SystemLocale = %q, want zh-TW", got)
		}
	default:
		got := SystemLocale()
		if got == "" || strings.ContainsAny(got, "_@.") {
			t.Errorf("SystemLocale = %q, want a BCP 47 tag", got)
		}
	}
}
