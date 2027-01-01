//go:build (darwin && !ios) || (linux && !android) || windows

package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestTerminalKeysIncludeLegacyControlCodes(t *testing.T) {
	for _, tc := range []struct {
		event      *tcell.EventKey
		name, text string
	}{
		{tcell.NewEventKey(tcell.KeyCtrlK, "", tcell.ModCtrl), "k", ""},
		{tcell.NewEventKey(tcell.KeyRune, "k", tcell.ModCtrl), "k", ""},
		{tcell.NewEventKeyEx(tcell.KeyRune, "k", tcell.ModCtrl, true, 0, 1), "k", "k"},
		{tcell.NewEventKey(tcell.KeyEnter, "", 0), "enter", ""},
		{tcell.NewEventKey(tcell.KeyBacktab, "", 0), "tab", ""},
		{tcell.NewEventKey(tcell.KeyRune, " ", 0), "space", " "},
		{tcell.NewEventKey(tcell.KeyRune, "界", 0), "界", "界"},
		{tcell.NewEventKey(tcell.KeyBackspace2, "", 0), "backspace", ""},
		{tcell.NewEventKey(tcell.KeyInsert, "", 0), "insert", ""},
		{tcell.NewEventKey(tcell.KeyPrint, "", 0), "printscreen", ""},
	} {
		if name, text := keyOf(tc.event); name != tc.name || text != tc.text {
			t.Errorf("%s decoded as %q %q, want %q %q", tc.event.Name(), name, text, tc.name, tc.text)
		}
	}
}

// One press of Escape closes one layer: its repeats neither go back nor cancel the alert that shows next.
func TestHeldEscapeGoesBackOnce(t *testing.T) {
	tr, events := fixture()
	cancelable := func(id uint32) driver.MountItem {
		return driver.MountItem{Kind: driver.ItemAlert, Payload: &driver.AlertConfig{ID: id, Title: "Discard?", Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}}}}
	}
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{cancelable(1), cancelable(2)}})
	hold := func(want driver.EventKind) {
		t.Helper()
		n := len(*events)
		tr.key("escape", "", driver.Modifiers{}, false)
		tr.key("escape", "", driver.Modifiers{}, true)
		tr.key("escape", "", driver.Modifiers{}, true)
		if got := (*events)[n:]; len(got) != 1 || got[0].Kind != want {
			t.Fatalf("a held Escape reported %+v, want one event of kind %v", got, want)
		}
	}
	hold(driver.EventAlert)
	hold(driver.EventAlert)
	hold(driver.EventBack)
}

// Shift+F10 in a text field asks for its menu under the caret, whether or not the caret shows (#5752).
func TestShiftF10AsksForAFieldsContextMenu(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		tr, events := fixture()
		v := tr.views[2]
		v.ownInput().HideCaret = hidden
		tr.setFocus(v)
		tr.key("a", "abc", driver.Modifiers{}, false)
		if g := tr.render(40, 10); (g.cursorX < 0) != hidden {
			t.Fatalf("caret hidden %v, but the cursor is in column %d", hidden, g.cursorX)
		}
		*events = nil
		tr.key("f10", "", driver.Modifiers{Shift: true}, false)
		want := driver.Point{X: 3 * cellWidth, Y: cellHeight}
		if len(*events) != 1 || (*events)[0].Kind != driver.EventContextMenu || (*events)[0].ID != 2 || !(*events)[0].Keyboard || (*events)[0].Page != want || (*events)[0].Point != want {
			t.Fatalf("caret hidden %v: Shift+F10 reported %+v, want it at %v", hidden, *events, want)
		}
	}
}

// Shift+F10 asks for the focused view's context menu, once per press (#5752).
func TestShiftF10AsksForAContextMenu(t *testing.T) {
	tr, events := fixture()
	tr.setFocus(tr.views[3])
	*events = nil
	shift := driver.Modifiers{Shift: true}
	tr.key("f10", "", shift, false)
	tr.key("f10", "", shift, true)
	tr.key("f10", "", driver.Modifiers{}, false)
	if len(*events) != 1 || (*events)[0].Kind != driver.EventContextMenu || (*events)[0].ID != 3 || !(*events)[0].Keyboard {
		t.Fatalf("Shift+F10 held, then F10, reported %+v", *events)
	}
}
