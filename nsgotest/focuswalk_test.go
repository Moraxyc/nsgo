package nsgotest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// tabSurface is a platform whose Tab moves the focus along stops, reporting it as a real one does. It counts the settles, which alone ask what animates, by the stop they waited at.
type tabSurface struct {
	noSurface
	tg    *target
	stops []driver.NodeID
	at    int // the stop with the focus, -1 for none
	tabs  int
	// tab replaces what the nth Tab does, from 1, returning false to leave it to move.
	tab func(n int) bool
	// apply is what the platform reports as it applies the app's commits, late barriers from now.
	apply func()
	late  int
	// settled are the Tabs a settle followed.
	settled []int
}

func (s *tabSurface) Sync() {}

func (s *tabSurface) Animating() bool {
	if !slices.Contains(s.settled, s.tabs) {
		s.settled = append(s.settled, s.tabs)
	}
	return false
}

func (s *tabSurface) WaitPresented(context.Context) error { return nil }

func (s *tabSurface) WaitApplied(context.Context) error {
	if s.late > 0 {
		s.late--
		return nil
	}
	if apply := s.apply; apply != nil {
		s.apply = nil
		apply()
	}
	return nil
}

func (s *tabSurface) Key(string) error {
	s.tabs++
	if s.tab == nil || !s.tab(s.tabs) {
		s.focus((s.at + 1) % len(s.stops))
	}
	return nil
}

// focus moves the focus to stop i, -1 for none, blurring the last one first.
func (s *tabSurface) focus(i int) {
	if s.at >= 0 {
		s.tg.event(driver.Event{Kind: driver.EventBlur, ID: s.stops[s.at]})
	}
	if s.at = i; i >= 0 {
		s.tg.event(driver.Event{Kind: driver.EventFocus, ID: s.stops[i]})
	}
}

// focusWalk runs Focus on the last of n stops with nothing focused and returns the platform and the message the step ended the test with, "" for none. unreached keeps Tab from the last one.
func focusWalk(t *testing.T, n int, unreached bool, script func(*tabSurface)) (*tabSurface, string) {
	t.Helper()
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	t.Setenv(timeoutScaleEnv, "5") // a busy machine must not turn a wait for the focus into a settle
	a := Start(t, func(*core.Scope) core.Node {
		var stops []core.Node
		for i := range n {
			stops = append(stops, core.View{TestID: fmt.Sprint("stop-", i), OnPress: func(core.PressEvent) {},
				Style: core.Style{Width: core.Pt(100), Height: core.Pt(4)}})
		}
		return core.View{Children: stops}
	}, Size(400, 800))
	t.Setenv("NSGO_TEST_TARGET", "linux")
	s := &tabSurface{at: -1}
	for i := range n {
		s.stops = append(s.stops, a.Find(fmt.Sprint("id:stop-", i)).ID)
	}
	if unreached {
		s.stops = s.stops[:n-1]
	}
	s.tg = &target{a: a, surface: s, source: s}
	if script != nil {
		script(s)
	}
	tb := &refusedTB{TB: t}
	a.t, a.target = tb, s.tg
	defer func() { a.t, a.target = t, nil }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.Focus(fmt.Sprint("id:stop-", n-1))
	}()
	<-done
	message, _, _ := strings.Cut(tb.ended, "\n")
	return s, message
}

func wantWalk(t *testing.T, s *tabSurface, message string, tabs int, settled ...int) {
	t.Helper()
	if message != "" {
		t.Fatalf("Focus failed: %s", message)
	}
	if s.tabs != tabs || !slices.Equal(s.settled, settled) {
		t.Errorf("Focus pressed Tab %d times and settled after %v, want %d and %v", s.tabs, s.settled, tabs, settled)
	}
}

// Each settle takes at least quietFor: a walk settling at every stop takes seconds in a long list (#5176).
func TestFocusSettlesOnceAtTheEndOfItsWalk(t *testing.T) {
	s, message := focusWalk(t, 81, false, nil)
	wantWalk(t, s, message, 81, 81)
}

// The next Tab waits for a report that comes late, rather than taking it for its own.
func TestFocusWaitsForALateReport(t *testing.T) {
	s, message := focusWalk(t, 6, false, func(s *tabSurface) {
		s.tab = func(int) bool {
			to := s.at + 1
			s.apply, s.late = func() { s.focus(to) }, 3
			return true
		}
	})
	wantWalk(t, s, message, 6, 6)
}

// A stop whose handler hands the focus on does so before the next Tab.
func TestFocusFollowsAStopThatHandsTheFocusOn(t *testing.T) {
	s, message := focusWalk(t, 6, false, func(s *tabSurface) {
		s.tab = func(n int) bool {
			if n == 2 {
				s.apply = func() { s.focus(3) }
			}
			return false
		}
	})
	wantWalk(t, s, message, 4, 4) // 0, 1 to 3, 4, 5
}

// A handler takes the focus off the very view the step is for, once, as it settles there.
func TestFocusGoesOnWhenTheViewHandsTheFocusOn(t *testing.T) {
	s, message := focusWalk(t, 4, false, func(s *tabSurface) {
		s.tab = func(n int) bool {
			if n == 4 {
				s.apply = func() { s.focus(1) }
			}
			return false
		}
	})
	wantWalk(t, s, message, 6, 6)
}

// A stop that takes the focus without a report, such as a page's own content, is decided by a settle, and the walk goes on.
func TestFocusSettlesAtAStopThatReportsNothing(t *testing.T) {
	s, message := focusWalk(t, 5, false, func(s *tabSurface) {
		s.tab = func(n int) bool {
			switch n {
			case 3:
				s.focus(-1)
			case 4:
				s.focus(3)
			default:
				return false
			}
			return true
		}
	})
	wantWalk(t, s, message, 5, 3, 5)
}

// An app that moves the focus after the walk went on leads the first walk past the view; the second, settling at each stop, reaches it.
func TestFocusGoesAroundAgainSettlingAtEachStop(t *testing.T) {
	s, message := focusWalk(t, 4, false, func(s *tabSurface) {
		s.tab = func(n int) bool {
			if n != 4 {
				return false
			}
			s.focus(0)
			return true
		}
	})
	wantWalk(t, s, message, 7, 5, 6, 7)
}

func TestFocusFailsWhereTabLeavesTheFocus(t *testing.T) {
	s, message := focusWalk(t, 4, false, func(s *tabSurface) { s.tab = func(n int) bool { return n >= 3 } })
	if !strings.Contains(message, "Tab left the focus where it was, as it does when the app binds Tab") {
		t.Errorf("Focus ended the test with %q", message)
	}
	if s.tabs != 3 || !slices.Equal(s.settled, []int{3}) {
		t.Errorf("Focus pressed Tab %d times and settled after %v, want a settle to decide at the third", s.tabs, s.settled)
	}
}

func TestFocusFailsOnceTabWentAround(t *testing.T) {
	s, message := focusWalk(t, 4, true, nil)
	if !strings.Contains(message, "Tab went around every stop without reaching it") {
		t.Errorf("Focus ended the test with %q", message)
	}
	// 0, 1, 2 and 0 again, then 1, 2, 0 and 1 settling at each.
	if s.tabs != 8 || !slices.Equal(s.settled, []int{5, 6, 7, 8}) {
		t.Errorf("Focus pressed Tab %d times and settled after %v, want 8 and the second walk's four", s.tabs, s.settled)
	}
}
