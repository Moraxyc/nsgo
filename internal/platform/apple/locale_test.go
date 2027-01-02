//go:build darwin && !ios

package apple

import (
	"testing"

	"github.com/ebitengine/purego/objc"
)

// The system's regional settings read as Intl names them.
func TestLocaleSettingsReadTheSystems(t *testing.T) {
	s := LocaleSettings()
	if s.ShortDatePattern == "" {
		t.Error("missing short date pattern")
	}
	if s.FirstDayOfWeek < 1 || s.FirstDayOfWeek > 7 {
		t.Errorf("first day of the week %d", s.FirstDayOfWeek)
	}
	switch s.HourCycle {
	case "h11", "h12", "h23", "h24":
	default:
		t.Errorf("hour cycle %q", s.HourCycle)
	}
	switch s.MeasurementSystem {
	case "metric", "us", "uk":
	default:
		t.Errorf("measurement system %q", s.MeasurementSystem)
	}
}

// The user's own short date format, set in Language & Region, wins over the locale's short style.
func TestShortDatePatternReadsTheUsersDefault(t *testing.T) {
	withPool(func() {
		defaults := objc.ID(Class("NSUserDefaults")).Send(sel("standardUserDefaults"))
		key := NSString("AppleICUDateFormatStrings")
		// Keep a value an earlier run left, as setting the key releases it.
		old := defaults.Send(sel("objectForKey:"), key)
		if old != 0 {
			old.Send(sel("retain"))
		}
		defer func() {
			if old == 0 {
				defaults.Send(sel("removeObjectForKey:"), key)
				return
			}
			defaults.Send(sel("setObject:forKey:"), old, key)
			old.Send(sel("release"))
		}()
		const pattern = "yyyy 'q' MM 'w' dd"
		formats := objc.ID(Class("NSDictionary")).Send(sel("dictionaryWithObject:forKey:"), NSString(pattern), NSString("1"))
		defaults.Send(sel("setObject:forKey:"), formats, key)
		if got := LocaleSettings().ShortDatePattern; got != pattern {
			t.Errorf("ShortDatePattern = %q, want %q", got, pattern)
		}
	})
}
