package web

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// inputShowsNothing reports whether c configures an invisible text sink (such
// as Editor's, RichEditor's, or Terminal's hidden input): its caret is hidden,
// its text color is fully transparent, and it displays no visible placeholder.
// On the web, such sinks get opacity: 0 and overflow: hidden so a textarea's
// default overflow: auto does not promote every sink into composited scroller
// layers.
func inputShowsNothing(c *driver.InputConfig) bool {
	if c == nil || !c.HideCaret {
		return false
	}
	if c.Placeholder != "" && (c.PlaceholderColor == 0 || c.PlaceholderColor.IsDeferred() || c.PlaceholderColor&0xff != 0) {
		return false
	}
	return !c.Style.Color.IsDeferred() && c.Style.Color&0xff == 0
}

// composition is what an input method composes in a field and where in the field's value it is, in UTF-16 units. The browser's composition events say neither where the text is nor where the caret is in it: both come from the field's selection.
type composition struct {
	text  string
	start int
	// selection is the caret or the selected part of text, nil until the browser has placed it.
	selection *driver.TextRange
}

// update takes a compositionstart or compositionupdate, with the field's selection before the edit it announces. A new composition goes where the selection starts; for later ones Chrome and Safari select the text about to be replaced, and Firefox leaves the caret in it.
func (c *composition) update(began bool, text string, start, end int) {
	if began || end > start {
		c.start = start
	}
	if began || text != c.text {
		c.text, c.selection = text, nil
	}
}

// selected takes the field's selection in value during the composition, and reports whether it says where the input method's is: not when the text is elsewhere, nor in the input event of an edit that leaves all of the text selected, as Safari does until it places the caret and fires selectionchange.
func (c *composition) selected(value string, start, end int, input bool) bool {
	n := driver.UTF16Len(c.text)
	if n == 0 || start < c.start || end > c.start+n || !strings.HasPrefix(value[driver.UTF16Offset(value, c.start):], c.text) {
		return false
	}
	if input && start == c.start && end == c.start+n {
		return false
	}
	c.selection = &driver.TextRange{Start: start - c.start, End: end - c.start}
	return true
}
