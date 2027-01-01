package nsgotest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestTextIMECorpus executes the shared Unicode, selection, and IME composition
// test corpus headlessly in both default (phone) and desktop environments.
func TestTextIMECorpus(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		RunTextIMECorpus(t)
	})
	t.Run("desktop", func(t *testing.T) {
		RunTextIMECorpus(t, Environment(core.Environment{
			OS:               core.OSMacOS,
			Idiom:            core.IdiomDesktop,
			HardwareKeyboard: true,
		}))
	})
	t.Run("inline", func(t *testing.T) {
		RunTextIMECorpus(t, InlineComposition())
	})
}

type imeOutcomeTB struct {
	testing.TB
	skipped string
	fatal   string
}

func (tb *imeOutcomeTB) Helper() {}
func (tb *imeOutcomeTB) Skipf(format string, args ...any) {
	tb.skipped = fmt.Sprintf(format, args...)
}
func (tb *imeOutcomeTB) Fatalf(format string, args ...any) {
	tb.fatal = fmt.Sprintf(format, args...)
}

// TestTargetIMERequireEnvDisallowsSilentSkip verifies that NSGO_REQUIRE_IME=1
// turns testhost.ErrNoInputMethod into a fatal test failure instead of a skip
// (#3823).
func TestTargetIMERequireEnvDisallowsSilentSkip(t *testing.T) {
	t.Run("default-skips", func(t *testing.T) {
		t.Setenv(testhost.RequireInputMethodEnv, "")
		tb := &imeOutcomeTB{TB: t}
		tg := &target{a: &App{t: tb, stepName: "compose(id:field, \"ni\")"}}
		tg.ime(testhost.ErrNoInputMethod)
		if tb.fatal != "" {
			t.Fatalf("unexpected fatal when %s unset: %s", testhost.RequireInputMethodEnv, tb.fatal)
		}
		if !strings.Contains(tb.skipped, testhost.ErrNoInputMethod.Error()) {
			t.Fatalf("expected skip mentioning %q, got %q", testhost.ErrNoInputMethod, tb.skipped)
		}
	})

	t.Run("strict-fails", func(t *testing.T) {
		t.Setenv(testhost.RequireInputMethodEnv, "1")
		tb := &imeOutcomeTB{TB: t}
		tg := &target{a: &App{t: tb, stepName: "compose(id:field, \"ni\")"}}
		tg.ime(testhost.ErrNoInputMethod)
		if tb.skipped != "" {
			t.Fatalf("unexpected skip when %s=1: %s", testhost.RequireInputMethodEnv, tb.skipped)
		}
		if !strings.Contains(tb.fatal, testhost.RequireInputMethodEnv) {
			t.Fatalf("expected fatal mentioning %s, got %q", testhost.RequireInputMethodEnv, tb.fatal)
		}
	})
}
