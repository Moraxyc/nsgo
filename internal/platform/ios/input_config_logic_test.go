package ios

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestInputConfigContentOnly(t *testing.T) {
	base := driver.InputConfig{
		Style: driver.TextStyle{
			Font:  driver.Font{Size: 15},
			Color: driver.RGB(0x111111),
		},
		Placeholder: "Message",
		Content:     driver.Bounds{Size: driver.Size{Width: 1, Height: 22}},
	}

	if inputConfigContentOnly(false, base, base) {
		t.Fatal("unconfigured input must run full configure")
	}

	resized := base
	resized.Content = driver.Bounds{Size: driver.Size{Width: 1, Height: 24}}
	if !inputConfigContentOnly(true, base, resized) {
		t.Fatal("content-only change should short-circuit full configure")
	}
	editor := base
	editor.ReportHistory = true
	typed := editor
	typed.HistoryActions = driver.EditUndo
	if !inputConfigContentOnly(true, editor, typed) {
		t.Fatal("updating document history must leave keyboard traits alone")
	}

	cases := []struct {
		name   string
		mutate func(*driver.InputConfig)
	}{
		{"history owner", func(c *driver.InputConfig) { c.ReportHistory = true }},
		{"multiline", func(c *driver.InputConfig) { c.Multiline = true }},
		{"readonly", func(c *driver.InputConfig) { c.Readonly = true }},
		{"disabled", func(c *driver.InputConfig) { c.Disabled = true }},
		{"masked", func(c *driver.InputConfig) { c.Masked = true }},
		{"placeholder", func(c *driver.InputConfig) { c.Placeholder = "Other" }},
		{"keyboardType", func(c *driver.InputConfig) { c.KeyboardType = driver.KeyboardEmail }},
		{"returnKey", func(c *driver.InputConfig) { c.ReturnKey = driver.ReturnKeySend }},
		{"noAutoCorrect", func(c *driver.InputConfig) { c.NoAutoCorrect = true }},
		{"padding", func(c *driver.InputConfig) { c.Padding = driver.All(4) }},
		{"fontSize", func(c *driver.InputConfig) { c.Style.Font.Size = 16 }},
		{"caretColor", func(c *driver.InputConfig) { c.CaretColor = driver.RGB(0x0066ff) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next := resized
			tc.mutate(&next)
			if inputConfigContentOnly(true, base, next) {
				t.Fatalf("%s change must not short-circuit configure", tc.name)
			}
		})
	}
}

func TestPlaceholderLinesFitTheBox(t *testing.T) {
	for _, c := range []struct {
		height, lineHeight float64
		want               int
	}{
		{20, 20, 1},   // one-line composer: the second line ellipsizes, not peeks
		{39.6, 20, 2}, // whole lines in fractional points
		{30, 20, 1},   // half a line more is no line
		{10, 20, 1},   // shorter than a line still shows one
		{100, 0, 1},   // unknown line height
		{100.2, 20, 5},
	} {
		if got := placeholderLines(c.height, c.lineHeight); got != c.want {
			t.Errorf("placeholderLines(%v, %v) = %d, want %d", c.height, c.lineHeight, got, c.want)
		}
	}
}

func TestPlaceholderLineLimitUsesStyleOrFontHeight(t *testing.T) {
	for _, c := range []struct {
		name       string
		cfg        driver.InputConfig
		fontHeight float64
		want       int
	}{
		{"style line height wins", driver.InputConfig{Style: driver.TextStyle{LineHeight: 20}, Content: driver.Bounds{Size: driver.Size{Height: 45}}}, 16, 2},
		{"font line height fallback", driver.InputConfig{Content: driver.Bounds{Size: driver.Size{Height: 45}}}, 20, 2},
		{"shorter box keeps one line", driver.InputConfig{Style: driver.TextStyle{LineHeight: 20}, Content: driver.Bounds{Size: driver.Size{Height: 10}}}, 16, 1},
		{"zero font height keeps one line", driver.InputConfig{Content: driver.Bounds{Size: driver.Size{Height: 100}}}, 0, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := placeholderLineLimit(&c.cfg, c.fontHeight); got != c.want {
				t.Fatalf("placeholderLineLimit(%+v, %v) = %d, want %d", c.cfg, c.fontHeight, got, c.want)
			}
		})
	}
}

func TestInputTintColor(t *testing.T) {
	accent := driver.RGB(0x4e5397)
	custom := driver.RGB(0x1f6feb)
	clearWhite := driver.RGBA(0xffffff, 0)
	clearZero := driver.Color(0x00000100)

	cases := []struct {
		name string
		cfg  driver.InputConfig
		want driver.Color
	}{
		{
			name: "opaque caret preserved",
			cfg:  driver.InputConfig{CaretColor: accent, AccentColor: accent},
			want: accent,
		},
		{
			name: "translucent selection fallback opacified",
			cfg:  driver.InputConfig{SelectionColor: driver.RGBA(0x4e5397, 0.09), AccentColor: accent},
			want: accent,
		},
		{
			name: "translucent explicit caret preserved on normal input",
			cfg:  driver.InputConfig{CaretColor: driver.RGBA(0x1f6feb, 0.25), AccentColor: accent},
			want: driver.RGBA(0x1f6feb, 0.25),
		},
		{
			name: "core transparent explicit caret preserved on normal input",
			cfg:  driver.InputConfig{CaretColor: clearZero, AccentColor: accent},
			want: clearZero,
		},
		{
			name: "zero-alpha explicit caret preserved on normal input",
			cfg:  driver.InputConfig{CaretColor: clearWhite, AccentColor: accent},
			want: clearWhite,
		},
		{
			name: "zero-alpha selection falls back to accent",
			cfg:  driver.InputConfig{SelectionColor: clearWhite, AccentColor: accent},
			want: accent,
		},
		{
			name: "core transparent selection falls back to accent",
			cfg:  driver.InputConfig{SelectionColor: clearZero, AccentColor: accent},
			want: accent,
		},
		{
			name: "hidden caret with clear selection uses accent",
			cfg:  driver.InputConfig{HideCaret: true, SelectionColor: clearWhite, AccentColor: accent},
			want: accent,
		},
		{
			name: "hidden caret ignores selection color in favor of accent",
			cfg:  driver.InputConfig{HideCaret: true, SelectionColor: custom, AccentColor: accent},
			want: accent,
		},
		{
			name: "hidden caret honors explicit visible caret color",
			cfg:  driver.InputConfig{HideCaret: true, SelectionColor: clearWhite, CaretColor: driver.RGBA(0x1f6feb, 0.4), AccentColor: accent},
			want: custom,
		},
		{
			name: "hidden caret with zero-alpha caret color falls back to accent",
			cfg:  driver.InputConfig{HideCaret: true, SelectionColor: clearWhite, CaretColor: clearWhite, AccentColor: accent},
			want: accent,
		},
		{
			name: "translucent accent fallback opacified",
			cfg:  driver.InputConfig{HideCaret: true, SelectionColor: clearWhite, AccentColor: driver.RGBA(0x4e5397, 0.5)},
			want: accent,
		},
		{
			name: "all unset or zero-alpha returns zero for UIKit default",
			cfg:  driver.InputConfig{HideCaret: true, SelectionColor: clearWhite},
			want: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inputTintColor(tc.cfg); got != tc.want {
				t.Fatalf("inputTintColor(%+v) = %08x, want %08x", tc.cfg, uint32(got), uint32(tc.want))
			}
		})
	}
}

func TestInputSpellCheckingType(t *testing.T) {
	cases := []struct {
		name string
		cfg  driver.InputConfig
		want int
	}{
		{name: "default uses UIKit default", cfg: driver.InputConfig{}, want: 0},
		{name: "NoAutoCorrect disables spell checking", cfg: driver.InputConfig{NoAutoCorrect: true}, want: 1},
		{name: "HideCaret disables spell checking", cfg: driver.InputConfig{HideCaret: true}, want: 1},
		{name: "HideCaret and NoAutoCorrect disables spell checking", cfg: driver.InputConfig{HideCaret: true, NoAutoCorrect: true}, want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inputSpellCheckingType(tc.cfg); got != tc.want {
				t.Fatalf("inputSpellCheckingType(%+v) = %d, want %d", tc.cfg, got, tc.want)
			}
		})
	}
}

func TestUIKeyboardAppearance(t *testing.T) {
	// UIKeyboardAppearance's values in UITextInputTraits.h.
	const uiDefault, uiDark, uiLight = 0, 1, 2
	for a, want := range map[driver.KeyboardAppearance]int{
		driver.KeyboardAppearanceDefault: uiDefault,
		driver.KeyboardAppearanceLight:   uiLight,
		driver.KeyboardAppearanceDark:    uiDark,
	} {
		if got := uiKeyboardAppearance(a); got != want {
			t.Errorf("uiKeyboardAppearance(%d) = %d, want %d", a, got, want)
		}
	}
}
