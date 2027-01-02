package harmonyos

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// harmonyHighlightTint is the opacity ArkUI draws an opaque selection color at,
// matching TextAttribute.selectedBackgroundColor / TextInputAttribute.selectedBackgroundColor
// and sys.color.ohos_id_color_text_highlight_bg (20%).
const harmonyHighlightTint float32 = 0.2

// inputSelectionColors returns the ArkUI caretColor and selectedBackgroundColor
// CSS strings for c, or "" where ArkUI should reset to its platform default.
func inputSelectionColors(c *driver.InputConfig) (caretColor, highlightColor string) {
	if c == nil {
		return "", ""
	}
	caret := c.Caret()
	if c.HideCaret {
		caret = driver.Transparent
	}
	return webstyle.Fill(caret), webstyle.Fill(c.SelectionColor.SelectionHighlight(harmonyHighlightTint))
}

// textSelectionColors returns the ArkUI selectedBackgroundColor and caretColor
// (selection handle) CSS strings for a text's SelectionColor, or "" where ArkUI
// should reset to its platform default.
func textSelectionColors(selection driver.Color) (highlightColor, handleColor string) {
	return webstyle.Fill(selection.SelectionHighlight(harmonyHighlightTint)),
		webstyle.Fill(selection.SelectionHandle())
}
