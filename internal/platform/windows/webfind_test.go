//go:build windows

package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestWebFindScript writes the text as a string of the script whatever it holds, and goes back to the selection's edge only for a search that is not the last one again.
func TestWebFindScript(t *testing.T) {
	last := driver.WebFind{Text: "in"}
	for _, c := range []struct {
		find driver.WebFind
		want string
	}{
		{driver.WebFind{Text: "in"}, `(() => { if (!window.find("in", false, false, true, false, true)) return false; `},
		{driver.WebFind{Text: "in", Backward: true}, `(() => { if (!window.find("in", false, true, true, false, true)) return false; `},
		{driver.WebFind{Text: "inv"}, `(() => { const s = getSelection(); if (s && s.rangeCount) s.collapseToStart(); if (!window.find("inv", false, false, true, false, true)) return false; `},
		{driver.WebFind{Text: "in", MatchCase: true, Backward: true}, `(() => { const s = getSelection(); if (s && s.rangeCount) s.collapseToEnd(); if (!window.find("in", true, true, true, false, true)) return false; `},
		{driver.WebFind{Text: "\"); alert(\"\u2028</script>"}, `(() => { const s = getSelection(); if (s && s.rangeCount) s.collapseToStart(); if (!window.find("\"); alert(\"\u2028\u003c/script\u003e", false, false, true, false, true)) return false; `},
	} {
		want := c.want + "try { " + driver.WebShowSelection + " } catch {} return true; })()"
		if got := webFindScript(c.find, last); got != want {
			t.Errorf("%+v:\n got %s\nwant %s", c.find, got, want)
		}
	}
}
