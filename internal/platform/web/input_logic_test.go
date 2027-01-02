package web

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestInputShowsNothing(t *testing.T) {
	transparent := driver.RGBA(0xffffff, 0)
	opaque := driver.RGB(0x111111)

	for _, tc := range []struct {
		name string
		cfg  driver.InputConfig
		want bool
	}{
		{"visible single line", driver.InputConfig{Style: driver.TextStyle{Color: opaque}}, false},
		{"visible multiline", driver.InputConfig{Multiline: true, Style: driver.TextStyle{Color: opaque}}, false},
		{"hidden caret but visible text", driver.InputConfig{HideCaret: true, Style: driver.TextStyle{Color: opaque}}, false},
		{"transparent text but visible caret", driver.InputConfig{Style: driver.TextStyle{Color: transparent}}, false},
		{"invisible text sink", driver.InputConfig{HideCaret: true, Style: driver.TextStyle{Color: transparent}}, true},
		{"invisible multiline text sink", driver.InputConfig{Multiline: true, HideCaret: true, Style: driver.TextStyle{Color: transparent}}, true},
		{"sink with visible placeholder", driver.InputConfig{HideCaret: true, Placeholder: "Type", Style: driver.TextStyle{Color: transparent}}, false},
		{"sink with transparent placeholder", driver.InputConfig{HideCaret: true, Placeholder: "Type", PlaceholderColor: transparent, Style: driver.TextStyle{Color: transparent}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := inputShowsNothing(&tc.cfg); got != tc.want {
				t.Errorf("inputShowsNothing(%+v) = %v, want %v", tc.cfg, got, tc.want)
			}
		})
	}
}

// Each browser's events for the same edits, as recorded from Chrome 159, Firefox 162 and WebKit of macOS 27.3 with an input method's caret inside what it composes: they differ in the selection before the edit and at its input event, and agree at selectionchange.
func TestCompositionSelection(t *testing.T) {
	at := func(start, end int) *driver.TextRange { return &driver.TextRange{Start: start, End: end} }
	type step struct {
		event      string // start, update, input or selection
		text       string // of a composition event
		value      string // of the others
		start, end int
		want       *driver.TextRange
	}
	for name, steps := range map[string][]step{
		"Chrome": {
			{"start", "", "", 1, 1, nil}, {"update", "ni", "", 1, 1, nil}, {"input", "", "xnix", 3, 3, at(2, 2)}, {"selection", "", "xnix", 3, 3, at(2, 2)},
			{"update", "nihon", "", 1, 3, nil}, {"input", "", "xnihonx", 2, 2, at(1, 1)},
			{"update", "nihon", "", 1, 6, at(1, 1)}, {"input", "", "xnihonx", 2, 5, at(1, 4)},
			{"update", "日😀本", "", 1, 6, nil}, {"input", "", "x日😀本x", 4, 4, at(3, 3)},
		},
		"Safari": {
			{"start", "", "", 1, 1, nil}, {"update", "ni", "", 1, 1, nil}, {"input", "", "xnix", 1, 3, nil}, {"selection", "", "xnix", 3, 3, at(2, 2)},
			{"update", "nihon", "", 1, 3, nil}, {"input", "", "xnihonx", 1, 6, nil}, {"selection", "", "xnihonx", 2, 2, at(1, 1)},
			{"update", "nihon", "", 1, 6, at(1, 1)}, {"input", "", "xnihonx", 1, 6, at(1, 1)}, {"selection", "", "xnihonx", 1, 6, at(0, 5)},
			// Its commit deletes what was composed first.
			{"input", "", "xx", 1, 1, at(0, 5)},
		},
		"Firefox": {
			{"start", "", "", 1, 1, nil}, {"update", "ni", "", 1, 1, nil}, {"input", "", "xnix", 3, 3, at(2, 2)},
			{"update", "nihon", "", 3, 3, nil}, {"input", "", "xnihonx", 4, 4, at(3, 3)},
			// Moving the caret alone has no compositionupdate.
			{"input", "", "xnihonx", 1, 1, at(0, 0)},
		},
		"a word taken back to compose": {
			{"start", "hello", "", 6, 6, nil}, {"selection", "", "xhello", 6, 6, nil}, {"update", "hell", "", 1, 6, nil}, {"input", "", "xhell", 5, 5, at(4, 4)},
		},
	} {
		var c composition
		for i, st := range steps {
			switch st.event {
			case "start", "update":
				c.update(st.event == "start", st.text, st.start, st.end)
			default:
				c.selected(st.value, st.start, st.end, st.event == "input")
			}
			if !reflect.DeepEqual(c.selection, st.want) {
				t.Errorf("%s, step %d: %+v, want %+v", name, i, c.selection, st.want)
			}
		}
	}
}
