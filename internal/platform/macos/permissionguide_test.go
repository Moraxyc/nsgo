//go:build darwin && !ios

package macos

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestGuideEndsOnceAndUnansweredAsItsSurfaceCloses(t *testing.T) {
	var answers []driver.Event
	newGuide := func(s *surface, id uint32) *permissionGuide {
		return &permissionGuide{s: s, id: id, dispatch: func(ev driver.Event) { answers = append(answers, ev) }, stop: make(chan struct{})}
	}
	ended := func(g *permissionGuide) bool {
		select {
		case <-g.stop:
			return true
		default:
			return false
		}
	}
	s, other := &surface{}, &surface{}

	// A new guide ends the one before, which still answers, once.
	first, second := newGuide(s, 1), newGuide(s, 2)
	s.adoptGuide(first)
	s.adoptGuide(second)
	if !ended(first) || ended(second) {
		t.Fatalf("first ended %v, second ended %v", ended(first), ended(second))
	}
	first.finish(driver.PermissionDenied)
	if len(answers) != 1 || answers[0].Count != 1 || answers[0].Index != driver.PermissionDenied || answers[0].Kind != driver.EventPermission {
		t.Errorf("answers %+v", answers)
	}

	// StopGuide ends only its own surface's guide of its number.
	stopGuide(other, 2)
	stopGuide(s, 1)
	if ended(second) {
		t.Error("another surface's or number's stop ended the guide")
	}
	stopGuide(s, 2)
	if !ended(second) {
		t.Error("the guide's stop did not end it")
	}
	second.finish(driver.PermissionGranted)
	if len(answers) != 2 || answers[1].Count != 2 || answers[1].Index != driver.PermissionGranted {
		t.Errorf("answers %+v", answers)
	}

	// The surface keeps one stop for all its guides and nothing of those that answered.
	third := newGuide(s, 3)
	s.adoptGuide(third)
	if len(s.stops) != 1 {
		t.Errorf("the surface keeps %d stops for its guides", len(s.stops))
	}
	if live := liveGuides[s]; len(live) != 1 {
		t.Errorf("the surface keeps %d guides", len(live))
	}

	// Its surface closing ends it unanswered.
	for _, stop := range s.stops {
		stop()
	}
	if !ended(third) {
		t.Fatal("closing the surface did not end its guide")
	}
	third.finish(driver.PermissionDenied)
	if len(answers) != 2 {
		t.Errorf("a closed surface's guide answered: %+v", answers[2:])
	}
	if currentGuide != nil {
		t.Error("a guide is still running")
	}
	if _, ok := liveGuides[s]; ok {
		t.Error("a closed surface's guides are kept")
	}
}

// TestGuideGrantedByANewProcess checks a guide ends as granted once a process started now has the permission, which the app's own, refused since it launched, may not have until it restarts.
func TestGuideGrantedByANewProcess(t *testing.T) {
	g := &permissionGuide{name: "a permission without a status"}
	if guidePermissionAllowed(g.status()) {
		t.Fatal("granted without a permission")
	}
	g.askFresh()
	if g.asking.Load() {
		t.Error("asked a new process for a permission other than Full Disk Access")
	}
	g.fresh.Store(true)
	if got := g.status(); got != driver.PermissionGranted {
		t.Errorf("status %d, want granted", got)
	}
}

// TestPickerGuideLayout builds the Full Disk Access guide of macOS 27.3 at the panel's usual and least widths, in the shortest and a long language: the steps stand in order inside the panel, which has nothing to drag, since the pane's list refuses it.
func TestPickerGuideLayout(t *testing.T) {
	onMain(func() {
		loadAppKit()
		if !loadGuide() {
			t.Skip("the guide's frameworks are missing")
		}
		for _, lang := range []string{"en", "zh-Hans", "ja"} {
			for _, w := range []float64{485, guideMinWidth} {
				g := &permissionGuide{name: driver.PermissionFullDiskAccess, app: "/System/Applications/Calculator.app", label: "Calculator", lang: lang, style: guidePicker, stop: make(chan struct{})}
				g.build(w)
				h := g.layout(w)
				if len(g.views.steps) != 2 {
					t.Fatalf("%s: %d steps, want 2", lang, len(g.views.steps))
				}
				frame := func(view objc.ID) guideRect { return fromCG(objc.Send[apple.CGRect](view, sel("frame"))) }
				first, second := frame(g.views.steps[0].label), frame(g.views.steps[1].label)
				if first.Y < second.maxY() || first.maxY() > h || second.Y < 0 {
					t.Errorf("%s at %v: steps %+v, %+v in %v points", lang, w, first, second, h)
				}
				if g.views.card != 0 || g.views.cardBox != 0 {
					t.Errorf("%s at %v: a card to drag", lang, w)
				}
				for i, step := range g.views.steps {
					if badge := frame(step.badge); step.badge != 0 && (badge.maxX() > first.X || badge.Y < 0) {
						t.Errorf("%s at %v: badge %d at %+v", lang, w, i+1, badge)
					}
				}
				g.destroy()
			}
		}
	})
}
