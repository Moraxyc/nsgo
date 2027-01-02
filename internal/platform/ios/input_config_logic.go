package ios

import "github.com/nsgo-dev/nsgo/internal/driver"

// Changing only the content rect or the available history steps must
// leave text attributes and keyboard traits alone during IME or dictation.
func inputConfigContentOnly(configured bool, prev, next driver.InputConfig) bool {
	if !configured {
		return false
	}
	prev.Content = next.Content
	prev.HistoryActions = next.HistoryActions
	return prev.Equal(next)
}

// placeholderLines is how many lines of a multiline input's placeholder fit in
// its content box height, each lineHeight tall: at least one, so a box shorter
// than a line still shows the first, ellipsized.
func placeholderLines(height, lineHeight float64) int {
	if lineHeight <= 0 {
		return 1
	}
	// A box sized to whole lines in fractional points still holds them all.
	return max(1, int((height+0.5)/lineHeight))
}

// placeholderLineLimit is how many lines a multiline input's placeholder may
// wrap over, by its style's line height or else the font's.
func placeholderLineLimit(c *driver.InputConfig, fontLineHeight float64) int {
	lineH := float64(c.Style.LineHeight)
	if lineH <= 0 {
		lineH = fontLineHeight
	}
	return placeholderLines(float64(c.Content.Size.Height), lineH)
}

// inputTintColor resolves the UIKit tintColor for an input's UITextField or
// UITextView, or 0 to keep UIKit's default tint. UIKit drives the caret,
// selection handles (automatically fading tintColor for selection highlights),
// and the iPadOS hardware-keyboard floating IME candidate capsule from
// tintColor. Explicit non-zero CaretColor on normal inputs (HideCaret == false)
// is preserved verbatim to honor CSS caret-color semantics; implicit
// SelectionColor fallbacks and hidden-caret sinks resolve to an opaque visible
// color (falling back to AccentColor) so the IME candidate capsule stays
// readable.
func inputTintColor(c driver.InputConfig) driver.Color {
	if c.HideCaret {
		col := c.CaretColor
		if col&0xff == 0 {
			col = c.AccentColor
		}
		if col&0xff == 0 {
			return 0
		}
		return col | 0xff
	}
	if c.CaretColor != 0 {
		return c.CaretColor
	}
	col := c.SelectionColor
	if col&0xff == 0 {
		col = c.AccentColor
	}
	if col&0xff == 0 {
		return 0
	}
	return col.SelectionHandle()
}

// uiKeyboardAppearance returns the UIKeyboardAppearance of a, whose dark comes before its light.
func uiKeyboardAppearance(a driver.KeyboardAppearance) int {
	switch a {
	case driver.KeyboardAppearanceDark:
		return 1
	case driver.KeyboardAppearanceLight:
		return 2
	}
	return 0
}

// inputSpellCheckingType returns UITextSpellCheckingTypeNo (1) for inputs with
// autocorrect off or an invisible HideCaret sink, else UITextSpellCheckingTypeDefault (0).
func inputSpellCheckingType(c driver.InputConfig) int {
	if c.NoAutoCorrect || c.HideCaret {
		return 1
	}
	return 0
}
