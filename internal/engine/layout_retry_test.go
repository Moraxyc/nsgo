package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// growView builds a view whose OnLayout adds 5 points to its height until it
// reaches 100, or forever when always is set.
func growView(testID string, always bool) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		grow := core.NewSignal(cx, core.Points(0))
		return core.View{
			TestID: testID,
			StyleFunc: func() core.Style {
				return core.Style{Height: core.Pt(grow.Get()), FlexShrink: core.NoShrink}
			},
			OnLayout: func(b core.Bounds) {
				if always || b.Size.Height < 100 {
					grow.Set(b.Size.Height + 5)
				}
			},
		}
	}
}

// frameHeight returns the last frame height the platform received for testID.
func frameHeight(p *recorder, testID string) (driver.Points, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var id driver.NodeID
	var height driver.Points
	found := false
	for _, b := range p.batches {
		for _, it := range b.Items {
			if it.Kind == driver.ItemViewProps && it.ViewProps.TestID == testID {
				id = it.ID
			}
			if id != 0 && it.Kind == driver.ItemFrame && it.ID == id {
				height, found = it.Frame.Size.Height, true
			}
		}
	}
	return height, found
}

// TestLayoutBeyondRoundLimitStepsToFinalLayout checks that a layout needing
// more than eight rounds finishes on following display frames.
func TestLayoutBeyondRoundLimitStepsToFinalLayout(t *testing.T) {
	clock := core.NewManualClock(time.Unix(0, 0))
	p := &recorder{mounted: make(chan struct{}, 1)}
	build := growView("grow", false)
	e := Start(p, build, Options{Size: driver.Size{Width: 200, Height: 200}, Clock: clock})
	defer e.Close()
	<-p.mounted
	frames := 0
	for e.StepFrame() {
		frames++
		if frames > 20 {
			t.Fatal("layout kept asking for frames")
		}
	}
	if frames == 0 {
		t.Fatal("layout beyond eight rounds asked for no frame")
	}
	if height, ok := frameHeight(p, "grow"); !ok || height != 100 {
		t.Fatalf("grow height = %v (%v), want 100", height, ok)
	}
}

// TestLayoutNeverSettlingWarnsOnceAndStopsFrames checks that a layout that
// never settles stops requesting frames and warns once naming the view.
func TestLayoutNeverSettlingWarnsOnceAndStopsFrames(t *testing.T) {
	var warns []string
	remove := logging.AddObserver(func(level logging.Level, msg string) {
		if level == logging.Warn && strings.Contains(msg, "engine-restless") {
			warns = append(warns, msg)
		}
	})
	defer remove()
	clock := core.NewManualClock(time.Unix(0, 0))
	p := &recorder{mounted: make(chan struct{}, 1)}
	build := growView("engine-restless", true)
	e := Start(p, build, Options{Size: driver.Size{Width: 200, Height: 200}, Clock: clock})
	defer e.Close()
	<-p.mounted
	frames := 0
	for e.StepFrame() {
		frames++
		if frames > 20 {
			t.Fatal("never-settling layout kept asking for frames")
		}
	}
	if frames == 0 {
		t.Fatal("never-settling layout asked for no frame")
	}
	if len(warns) != 1 {
		t.Fatalf("warnings = %q, want one naming engine-restless", warns)
	}
}
