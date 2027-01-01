//go:build android && nsgotest

package android

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func (s *rangeStage) toolbar(choose string) []string {
	s.t.Helper()
	op := map[string]any{"op": "selection-toolbar"}
	if choose != "" {
		op["choose"] = choose
	}
	reply, err := s.s.ask(op)
	s.do(err)
	var titles []string
	if reply != "" {
		s.do(json.Unmarshal([]byte(reply), &titles))
	}
	return titles
}

// The selection's toolbar offers the area's own actions after Copy and Select all, as the app's state has them, and answers with the chosen one's name while the text stays selected.
func TestLongPressSelectionOffersTheAppsActions(t *testing.T) {
	chosen := make(chan string, 4)
	var saved *core.Signal[bool]
	s := openRangeStage(t, func(area core.View) core.Node {
		area.SelectionActionsFunc = func() []core.SelectionAction {
			if saved.Get() {
				return []core.SelectionAction{{Name: "remove", Label: "Remove Note"}}
			}
			return []core.SelectionAction{{Name: "quote", Label: "Quote"}, {Name: "note", Label: "Add Note"}, {Name: "hidden"}}
		}
		area.OnSelectionAction = func(name string) { chosen <- name }
		return core.Func(func(cx *core.Scope) core.Node {
			saved = core.NewSignal(cx, false)
			return area
		})
	}, rangeText{content: "One two three", wide: 280})
	heard := func(want string) {
		t.Helper()
		select {
		case got := <-chosen:
			if got != want {
				t.Errorf("chose %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			if want != "" {
				t.Errorf("nothing was chosen, want %q", want)
			}
		}
	}
	own := func(want ...string) {
		t.Helper()
		titles := s.toolbar("")
		if len(titles) < 2+len(want) || !slices.Equal(titles[2:2+len(want)], want) {
			t.Errorf("the toolbar offers %q, want %q after Copy and Select all", titles, want)
		}
		for _, title := range titles[min(2+len(want), len(titles)):] {
			if title == "Quote" || title == "Add Note" || title == "Remove Note" || title == "" {
				t.Errorf("the toolbar offers %q also", title)
			}
		}
	}
	s.check(s.hold(s.in(0, 5)), "two", "0:4-7", false)
	own("Quote", "Add Note")
	s.toolbar("Quote")
	heard("quote")
	if titles := s.toolbar(""); titles != nil {
		t.Errorf("the toolbar still offers %q", titles)
	}
	s.check(s.settle(), "two", "0:4-7", false)

	// Its actions change while it shows.
	s.tap()
	s.check(s.hold(s.in(0, 9)), "three", "0:8-13", false)
	own("Quote", "Add Note")
	s.scope.Post(func() { saved.Set(true) })
	s.settle()
	own("Remove Note")
	s.toolbar("Remove Note")
	heard("remove")
	s.tap()
	if titles := s.toolbar(""); titles != nil {
		t.Errorf("without a selection the toolbar offers %q", titles)
	}
	heard("")
}
