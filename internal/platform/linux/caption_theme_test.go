package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
)

func TestResolveCaptionPaletteUsesGTKThemeColors(t *testing.T) {
	theme := map[string]driver.Color{
		"headerbar_fg_color":       0xd8dee9ff,
		"theme_unfocused_fg_color": 0x81a1c1ff,
		"insensitive_fg_color":     0x4c566aff,
	}
	p := resolveCaptionPalette(true, func(name string) (driver.Color, bool) {
		c, ok := theme[name]
		return c, ok
	}, func() (driver.Color, bool) {
		return 0x112233ff, true
	})
	if p.fg != 0xd8dee9ff {
		t.Errorf("fg = %#08x, want headerbar_fg_color 0xd8dee9ff", uint32(p.fg))
	}
	if p.inactiveFg != 0x81a1c1ff {
		t.Errorf("inactiveFg = %#08x, want theme_unfocused_fg_color 0x81a1c1ff", uint32(p.inactiveFg))
	}
	if p.disabledFg != 0x4c566aff {
		t.Errorf("disabledFg = %#08x, want insensitive_fg_color 0x4c566aff", uint32(p.disabledFg))
	}
}

func TestResolveCaptionPalettePriorityAndFallback(t *testing.T) {
	// Falls through headerbar_fg_color -> window_fg_color -> theme_fg_color -> widgetColor -> Adwaita fallback.
	pWidget := resolveCaptionPalette(true, func(string) (driver.Color, bool) { return 0, false }, func() (driver.Color, bool) {
		return 0xf8f8f2ff, true
	})
	if pWidget.fg != 0xf8f8f2ff {
		t.Errorf("widget fallback fg = %#08x, want 0xf8f8f2ff", uint32(pWidget.fg))
	}

	// Fallback never uses Windows' hardcoded #717171 / #b7b7b7 grays.
	for _, dark := range []bool{false, true} {
		p := resolveCaptionPalette(dark, nil, nil)
		if p.fg == 0x717171ff || p.fg == 0xb7b7b7ff {
			t.Errorf("dark=%v fallback fg %#08x uses Windows gray", dark, uint32(p.fg))
		}
		if p.disabledFg&0xff >= p.inactiveFg&0xff || p.inactiveFg&0xff >= p.fg&0xff {
			t.Errorf("dark=%v alphas disabled=%#x inactive=%#x active=%#x do not dim in order",
				dark, p.disabledFg&0xff, p.inactiveFg&0xff, p.fg&0xff)
		}
	}

	light := resolveCaptionPalette(false, nil, nil)
	dark := resolveCaptionPalette(true, nil, nil)
	if light == dark {
		t.Error("light and dark palettes must differ")
	}
}

// TestResolveCaptionPaletteReadsOnTheAppearance covers GTK themes that do not follow the appearance the app shows (#7743).
func TestResolveCaptionPaletteReadsOnTheAppearance(t *testing.T) {
	yaru := map[string]driver.Color{"theme_fg_color": 0x3d3d3dff, "theme_unfocused_fg_color": 0x636363ff, "insensitive_fg_color": 0x9c9c9cff}
	yaruDark := map[string]driver.Color{"theme_fg_color": 0xf7f7f7ff, "theme_unfocused_fg_color": 0xffffffa6, "insensitive_fg_color": 0x929292ff}
	darkHeader := map[string]driver.Color{"headerbar_fg_color": 0xffffffff, "theme_fg_color": 0x3c3c3cff, "theme_unfocused_fg_color": 0x666666ff}
	for _, tt := range []struct {
		name             string
		dark             bool
		theme            map[string]driver.Color
		fg, inactive, no driver.Color
	}{
		{"light theme, light app", false, yaru, 0x3d3d3dff, 0x636363ff, 0x9c9c9cff},
		{"light theme, dark app", true, yaru, adwaitaDarkFg, colorWithAlpha(adwaitaDarkFg, 0.55), colorWithAlpha(adwaitaDarkFg, 0.35)},
		{"dark theme, dark app", true, yaruDark, 0xf7f7f7ff, 0xffffffa6, 0x929292ff},
		{"dark theme, light app", false, yaruDark, adwaitaLightFg, colorWithAlpha(adwaitaLightFg, 0.55), colorWithAlpha(adwaitaLightFg, 0.35)},
		{"dark header bar, light app", false, darkHeader, 0x3c3c3cff, 0x666666ff, colorWithAlpha(0x3c3c3cff, 0.35)},
		{"dark header bar, dark app", true, darkHeader, 0xffffffff, colorWithAlpha(0xffffffff, 0.55), colorWithAlpha(0xffffffff, 0.35)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := resolveCaptionPalette(tt.dark, func(name string) (driver.Color, bool) {
				c, ok := tt.theme[name]
				return c, ok
			}, func() (driver.Color, bool) { return tt.theme["theme_fg_color"], true })
			if want := (captionPalette{fg: tt.fg, inactiveFg: tt.inactive, disabledFg: tt.no}); p != want {
				t.Errorf("palette = %#08x, want %#08x", p, want)
			}
		})
	}
}

func TestLinuxCaptionBackgroundNeverUsesWindowsRed(t *testing.T) {
	const (
		windowsCloseHover   driver.Color = 0xe81123ff
		windowsClosePressed driver.Color = 0xc42b1cff
	)
	for _, dark := range []bool{false, true} {
		p := resolveCaptionPalette(dark, nil, nil)
		for _, style := range []driver.WindowControlsStyle{driver.WindowControlsDefault, driver.WindowControlsSystem} {
			idle := p.background(style, false, false, true, false)
			hover := p.background(style, true, false, true, false)
			pressed := p.background(style, true, true, true, false)
			disabled := p.background(style, true, false, false, false)

			if hover == windowsCloseHover || pressed == windowsClosePressed {
				t.Errorf("dark=%v style=%v uses Windows red close fill (hover=%#08x pressed=%#08x)",
					dark, style, uint32(hover), uint32(pressed))
			}
			if disabled != 0 {
				t.Errorf("dark=%v style=%v disabled background = %#08x, want 0", dark, style, uint32(disabled))
			}
			if hover&0xff <= idle&0xff || pressed&0xff <= hover&0xff {
				t.Errorf("dark=%v style=%v alphas idle=%#x hover=%#x pressed=%#x do not intensify",
					dark, style, idle&0xff, hover&0xff, pressed&0xff)
			}
			if style == driver.WindowControlsDefault && idle&0xff == 0 {
				t.Errorf("dark=%v default style idle circular pill should be visible", dark)
			}
			if style == driver.WindowControlsSystem && idle != 0 {
				t.Errorf("dark=%v system style idle background = %#08x, want 0", dark, uint32(idle))
			}
		}
	}
}

func TestCaptionButtonVisualCircularVsSystem(t *testing.T) {
	bx, by, bw, bh, circular := captionButtonVisual(driver.WindowControlsDefault, 100, 4, 32, 32, linuxCaptionCircleSize)
	if !circular || bx != 104 || by != 8 || bw != 24 || bh != 24 {
		t.Errorf("default visual = (%v,%v,%v,%v,circular=%v), want (104,8,24,24,true)", bx, by, bw, bh, circular)
	}
	bx, by, bw, bh, circular = captionButtonVisual(driver.WindowControlsSystem, 100, 0, 46, 32, linuxCaptionCircleSize)
	if circular || bx != 100 || by != 0 || bw != 46 || bh != 32 {
		t.Errorf("system visual = (%v,%v,%v,%v,circular=%v), want (100,0,46,32,false)", bx, by, bw, bh, circular)
	}
	if captionGlyphSize(driver.WindowControlsDefault) != linuxCaptionGlyphSize || captionGlyphSize(driver.WindowControlsSystem) != caption.GlyphSize {
		t.Error("captionGlyphSize returned unexpected size")
	}
}
