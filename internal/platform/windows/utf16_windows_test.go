//go:build windows

package windows

import (
	"strings"
	"syscall"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestAlertTextHandlesNUL(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{name: "middle_nul", text: "Cannot open\x00binary.dat"},
		{name: "leading_nul", text: "\x00error"},
		{name: "trailing_nul", text: "OK\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout, _ := alertText(tc.text, driver.Font{Size: 14}, 320, false)
			layout.release()
		})
	}
}

func TestTrayDataHandlesNUL(t *testing.T) {
	w := &window{hwnd: 0x1234}
	for _, tc := range []struct {
		name    string
		tooltip string
		want    string
	}{
		{name: "middle_nul", tooltip: "Status\x00hidden", want: "Status"},
		{name: "leading_nul", tooltip: "\x00hidden", want: ""},
		{name: "trailing_nul", tooltip: "Ready\x00", want: "Ready"},
		{name: "long_with_nul", tooltip: strings.Repeat("a", 200) + "\x00tail", want: strings.Repeat("a", 127)},
		{name: "long_surrogate_boundary", tooltip: strings.Repeat("a", 126) + "\U0001F600tail", want: strings.Repeat("a", 126)},
		{name: "long_surrogate_fits", tooltip: strings.Repeat("a", 125) + "\U0001F600tail", want: strings.Repeat("a", 125) + "\U0001F600"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := w.trayData(driver.TrayConfig{ID: 7, Tooltip: tc.tooltip}, 0)
			if d.Tip[len(d.Tip)-1] != 0 {
				t.Fatalf("tray Tip is not NUL-terminated at last slot")
			}
			if got := syscall.UTF16ToString(d.Tip[:]); got != tc.want {
				t.Fatalf("trayData(%q).Tip = %q, want %q", tc.tooltip, got, tc.want)
			}
		})
	}
}

func TestDialogFiltersHandleNUL(t *testing.T) {
	name, pattern := fileFilter(driver.FilesRequest{
		TypesName: "Docs\x00Hidden",
		Types:     []string{".txt\x00exe", ".\x00", ".md"},
	})
	if name != "Docs" || pattern != "*.md;*.txt" {
		t.Fatalf("fileFilter = (%q, %q), want (%q, %q)", name, pattern, "Docs", "*.md;*.txt")
	}
}

// TestAlertClipsATallMessage keeps a message taller than the surface from
// pushing the buttons out of it.
func TestAlertClipsATallMessage(t *testing.T) {
	s := &shownAlert{
		config: driver.AlertConfig{Title: "Update", Message: strings.Repeat("A long line of release notes.\n", 80)},
		labels: []string{"Later", "Install"},
	}
	defer s.resetLayouts()
	s.layout(driver.Size{Width: 420, Height: 300}, false)
	if s.messageShown >= s.messageH {
		t.Fatalf("message shown %v of %v, want it clipped", s.messageShown, s.messageH)
	}
	if s.card.top < alertMargin || s.card.bottom > 300-alertMargin {
		t.Fatalf("card %v outside the surface's margins", s.card)
	}
	for _, b := range s.buttons {
		if b.bottom > s.card.bottom {
			t.Fatalf("button %v below the card %v", b, s.card)
		}
	}
	s.resetLayouts()
	s.layout(driver.Size{Width: 420}, false)
	if s.messageShown != s.messageH {
		t.Fatalf("with no height, message shown %v of %v, want all", s.messageShown, s.messageH)
	}
}

// TestAlertTextFollowsFontScale lays an alert out at the app's text size
// and twice it, which doubles the title's and the message's lines and
// grows the buttons with them.
func TestAlertTextFollowsFontScale(t *testing.T) {
	measure := func(scale float32) (title, message, button float32) {
		s := &shownAlert{
			config: driver.AlertConfig{Title: "Delete file?", Message: "It cannot be undone.", FontScale: scale},
			labels: []string{"Cancel", "Delete"},
		}
		defer s.resetLayouts()
		s.layout(driver.Size{Width: 1200, Height: 900}, false)
		b := s.buttons[0]
		return s.titleH, s.messageH, b.bottom - b.top
	}
	t1, m1, b1 := measure(1)
	t2, m2, b2 := measure(2)
	if t2 < 1.8*t1 || m2 < 1.8*m1 {
		t.Errorf("at twice the text size, title %v → %v and message %v → %v, want about double", t1, t2, m1, m2)
	}
	if b2 <= b1 {
		t.Errorf("at twice the text size, button height %v → %v, want taller", b1, b2)
	}
}
