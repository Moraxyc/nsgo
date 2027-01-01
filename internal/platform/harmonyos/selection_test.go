package harmonyos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

func TestInputSelectionColors(t *testing.T) {
	opaque := driver.RGB(0x2563eb)
	translucent := driver.RGBA(0x2563eb, 0.4)
	red := driver.RGB(0xff0000)
	transparentRGB := driver.Color(0x2563eb00)

	cases := []struct {
		name       string
		cfg        *driver.InputConfig
		wantCaret  string
		wantSelect string
	}{
		{
			name:       "nil config uses defaults",
			cfg:        nil,
			wantCaret:  "",
			wantSelect: "",
		},
		{
			name:       "unset colors use platform defaults",
			cfg:        &driver.InputConfig{},
			wantCaret:  "",
			wantSelect: "",
		},
		{
			name:       "explicit CaretColor only",
			cfg:        &driver.InputConfig{CaretColor: red},
			wantCaret:  webstyle.Color(red),
			wantSelect: "",
		},
		{
			name:       "opaque SelectionColor tints highlight at 20% and drives fallback caret",
			cfg:        &driver.InputConfig{SelectionColor: opaque},
			wantCaret:  webstyle.Color(opaque),
			wantSelect: "rgba(37,99,235,0.2)",
		},
		{
			name:       "translucent SelectionColor keeps highlight alpha as written",
			cfg:        &driver.InputConfig{SelectionColor: translucent},
			wantCaret:  webstyle.Color(translucent),
			wantSelect: webstyle.Color(translucent),
		},
		{
			name:       "separate CaretColor and SelectionColor",
			cfg:        &driver.InputConfig{CaretColor: red, SelectionColor: opaque},
			wantCaret:  webstyle.Color(red),
			wantSelect: "rgba(37,99,235,0.2)",
		},
		{
			name:       "transparent SelectionColor hides selection and fallback caret",
			cfg:        &driver.InputConfig{SelectionColor: driver.Transparent},
			wantCaret:  webstyle.Color(driver.Transparent),
			wantSelect: webstyle.Color(driver.Transparent),
		},
		{
			name:       "transparent RGB SelectionColor with explicit CaretColor hides only highlight",
			cfg:        &driver.InputConfig{CaretColor: red, SelectionColor: transparentRGB},
			wantCaret:  webstyle.Color(red),
			wantSelect: webstyle.Color(transparentRGB),
		},
		{
			name:       "HideCaret forces transparent caret while keeping selection highlight",
			cfg:        &driver.InputConfig{CaretColor: red, SelectionColor: opaque, HideCaret: true},
			wantCaret:  webstyle.Color(driver.Transparent),
			wantSelect: "rgba(37,99,235,0.2)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotCaret, gotSelect := inputSelectionColors(tc.cfg)
			if gotCaret != tc.wantCaret || gotSelect != tc.wantSelect {
				t.Errorf("inputSelectionColors() = (%q, %q), want (%q, %q)",
					gotCaret, gotSelect, tc.wantCaret, tc.wantSelect)
			}
		})
	}
}

func TestTextSelectionColors(t *testing.T) {
	opaque := driver.RGB(0x2563eb)
	translucent := driver.RGBA(0x2563eb, 0.4)
	nearOpaque := driver.Color(0x2563ebfe)
	transparentRGB := driver.Color(0x2563eb00)

	cases := []struct {
		name       string
		color      driver.Color
		wantSelect string
		wantHandle string
	}{
		{
			name:       "unset uses platform defaults",
			color:      0,
			wantSelect: "",
			wantHandle: "",
		},
		{
			name:       "opaque tints highlight at 20% and keeps handle opaque",
			color:      opaque,
			wantSelect: "rgba(37,99,235,0.2)",
			wantHandle: webstyle.Color(opaque),
		},
		{
			name:       "translucent keeps highlight alpha and makes handle opaque",
			color:      translucent,
			wantSelect: webstyle.Color(translucent),
			wantHandle: webstyle.Color(opaque),
		},
		{
			name:       "near-opaque keeps highlight alpha and makes handle opaque",
			color:      nearOpaque,
			wantSelect: webstyle.Color(nearOpaque),
			wantHandle: webstyle.Color(opaque),
		},
		{
			name:       "driver.Transparent hides both highlight and handles",
			color:      driver.Transparent,
			wantSelect: webstyle.Color(driver.Transparent),
			wantHandle: webstyle.Color(driver.Transparent),
		},
		{
			name:       "transparent RGB hides both highlight and handles",
			color:      transparentRGB,
			wantSelect: webstyle.Color(transparentRGB),
			wantHandle: webstyle.Color(transparentRGB),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotSelect, gotHandle := textSelectionColors(tc.color)
			if gotSelect != tc.wantSelect || gotHandle != tc.wantHandle {
				t.Errorf("textSelectionColors(%08x) = (%q, %q), want (%q, %q)",
					uint32(tc.color), gotSelect, gotHandle, tc.wantSelect, tc.wantHandle)
			}
		})
	}
}
