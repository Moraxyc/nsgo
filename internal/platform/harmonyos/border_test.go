package harmonyos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

func TestEncodeStyleCornersAndBorders(t *testing.T) {
	red := driver.RGB(0xff0000)
	green := driver.RGB(0x00ff00)
	blue := driver.RGB(0x0000ff)
	yellow := driver.RGB(0xffff00)
	gray := driver.RGB(0xcccccc)
	clear := webstyle.Color(0)

	cases := []struct {
		name       string
		style      driver.ViewStyle
		wantRadius string
		wantWidth  string
		wantColor  string
	}{
		{
			name:       "zero/default stays compact",
			style:      driver.DefaultViewStyle,
			wantRadius: "0",
			wantWidth:  "0",
			wantColor:  `"` + clear + `"`,
		},
		{
			name: "uniform shorthand stays compact",
			style: driver.ViewStyle{
				CornerRadius: 10,
				BorderWidth:  2,
				BorderColor:  red,
			},
			wantRadius: "10",
			wantWidth:  "2",
			wantColor:  `"` + webstyle.Color(red) + `"`,
		},
		{
			name: "uniform per-corner and per-side collapse to scalars",
			style: driver.ViewStyle{
				Corners:      driver.AllCorners(8),
				Borders:      driver.All(1.5),
				BorderColors: driver.AllColors(blue),
			},
			wantRadius: "8",
			wantWidth:  "1.5",
			wantColor:  `"` + webstyle.Color(blue) + `"`,
		},
		{
			name: "top-rounded sheet with bottom-only border",
			style: driver.ViewStyle{
				CornerRadius: 4, // overridden by Corners
				Corners:      driver.Corners{TopLeft: 16, TopRight: 16},
				BorderWidth:  3, // overridden by Borders
				Borders:      driver.Edges{Bottom: 1},
				BorderColors: driver.EdgeColors{Bottom: gray},
			},
			wantRadius: "[16,16,0,0]",
			wantWidth:  "[0,0,1,0]",
			wantColor:  `["` + clear + `","` + clear + `","` + webstyle.Color(gray) + `","` + clear + `"]`,
		},
		{
			name: "top-only border with fallback uniform BorderColor",
			style: driver.ViewStyle{
				Borders:     driver.Edges{Top: 2},
				BorderColor: red,
			},
			wantRadius: "0",
			wantWidth:  "[2,0,0,0]",
			wantColor:  `"` + webstyle.Color(red) + `"`,
		},
		{
			name: "all four corners, border widths and border colors distinct",
			style: driver.ViewStyle{
				Corners:      driver.Corners{TopLeft: 2, TopRight: 4, BottomRight: 6, BottomLeft: 8},
				Borders:      driver.Edges{Top: 1, Right: 2, Bottom: 3, Left: 4},
				BorderColors: driver.EdgeColors{Top: red, Right: green, Bottom: blue, Left: yellow},
			},
			wantRadius: "[2,4,6,8]",
			wantWidth:  "[1,2,3,4]",
			wantColor:  `["` + webstyle.Color(red) + `","` + webstyle.Color(green) + `","` + webstyle.Color(blue) + `","` + webstyle.Color(yellow) + `"]`,
		},
		{
			name: "uniform width with partial per-side colors falling back to BorderColor",
			style: driver.ViewStyle{
				BorderWidth:  2,
				BorderColor:  gray,
				BorderColors: driver.EdgeColors{Top: red, Bottom: blue},
			},
			wantRadius: "0",
			wantWidth:  "2",
			wantColor:  `["` + webstyle.Color(red) + `","` + webstyle.Color(gray) + `","` + webstyle.Color(blue) + `","` + webstyle.Color(gray) + `"]`,
		},
		{
			name: "negative radii and border widths clamp to zero",
			style: driver.ViewStyle{
				Corners: driver.Corners{TopLeft: -4, TopRight: 6},
				Borders: driver.Edges{Top: -2, Bottom: 1},
			},
			wantRadius: "[0,6,0,0]",
			wantWidth:  "[0,0,1,0]",
			wantColor:  `"` + clear + `"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(encodeStyleCorners(&tc.style)); got != tc.wantRadius {
				t.Errorf("encodeStyleCorners = %s, want %s", got, tc.wantRadius)
			}
			if got := string(encodeStyleBorders(&tc.style)); got != tc.wantWidth {
				t.Errorf("encodeStyleBorders = %s, want %s", got, tc.wantWidth)
			}
			if got := string(encodeStyleBorderColors(&tc.style)); got != tc.wantColor {
				t.Errorf("encodeStyleBorderColors = %s, want %s", got, tc.wantColor)
			}
		})
	}
}
