package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestMouseMessageModifiersMergeWParamBits(t *testing.T) {
	base := driver.Modifiers{Alt: true, Platform: true}
	if got := mouseMessageModifiers(base, 0); got != base {
		t.Fatalf("no wParam bits changed modifiers: %+v, want %+v", got, base)
	}
	if got := mouseMessageModifiers(base, winMKLButton); got != base {
		t.Fatalf("button bits changed modifiers: %+v, want %+v", got, base)
	}
	want := driver.Modifiers{Control: true, Shift: true, Alt: true, Platform: true}
	if got := mouseMessageModifiers(base, winMKControl|winMKShift|winMKLButton); got != want {
		t.Fatalf("merged modifiers = %+v, want %+v", got, want)
	}
	if base.Control || base.Shift {
		t.Fatalf("merge changed its argument: %+v", base)
	}
}
