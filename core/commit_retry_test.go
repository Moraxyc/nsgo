package core

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/logging"
)

// TestLayoutRoundLimitSettlesOnLaterFrames checks that a layout needing more
// than maxRounds reaches its final frame through follow-up commits requested
// on later display frames, with no further app event.
func TestLayoutRoundLimitSettlesOnLaterFrames(t *testing.T) {
	var grow *Signal[Points]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		grow = NewSignal(cx, Points(0))
		return View{
			TestID: "grow",
			StyleFunc: func() Style {
				return Style{Height: Pt(grow.Get()), FlexShrink: NoShrink}
			},
			OnLayout: func(b Bounds) {
				if b.Size.Height < 100 {
					grow.Set(b.Size.Height + 5)
				}
			},
		}
	})
	h.commit()
	if !h.frameWanted {
		t.Fatal("a layout left changed by the round limit requested no frame")
	}
	frames := 0
	for h.frameWanted {
		if frames > maxLayoutRetries {
			t.Fatalf("layout still requested frames after %d follow-ups", frames)
		}
		h.frame()
		h.commit()
		frames++
	}
	if frames == 0 {
		t.Fatal("layout settled without a follow-up frame")
	}
	if got := h.find("grow").frame.Size.Height; got != 100 {
		t.Fatalf("grow height = %v, want 100", got)
	}
}

// TestLayoutRoundLimitWarnsOnceAndStopsFrames checks that a layout that never
// settles warns once naming its view and stops requesting frames.
func TestLayoutRoundLimitWarnsOnceAndStopsFrames(t *testing.T) {
	var warns []string
	remove := logging.AddObserver(func(level logging.Level, msg string) {
		if level == logging.Warn && strings.Contains(msg, "restless") {
			warns = append(warns, msg)
		}
	})
	defer remove()
	var grow *Signal[Points]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		grow = NewSignal(cx, Points(0))
		return View{
			TestID: "restless",
			StyleFunc: func() Style {
				return Style{Height: Pt(grow.Get()), FlexShrink: NoShrink}
			},
			OnLayout: func(b Bounds) {
				grow.Set(b.Size.Height + 1)
			},
		}
	})
	h.commit()
	frames := 0
	for h.frameWanted {
		if frames > maxLayoutRetries+1 {
			t.Fatalf("layout kept requesting frames after %d follow-ups", frames)
		}
		h.frame()
		h.commit()
		frames++
	}
	if frames != maxLayoutRetries {
		t.Fatalf("follow-up frames = %d, want %d", frames, maxLayoutRetries)
	}
	if len(warns) != 1 {
		t.Fatalf("warnings = %q, want one", warns)
	}
	if !strings.Contains(warns[0], "restless") {
		t.Errorf("warning %q does not name the view", warns[0])
	}
	h.commit()
	if len(warns) != 1 || h.frameWanted {
		t.Errorf("after warning: %d warnings, frameWanted %v; want one warning and no frame", len(warns), h.frameWanted)
	}
}

// TestLayoutRoundLimitResetsAfterSettling checks that settling clears the
// retry state so a later independent episode retries and warns again.
func TestLayoutRoundLimitResetsAfterSettling(t *testing.T) {
	warns := 0
	remove := logging.AddObserver(func(level logging.Level, msg string) {
		if level == logging.Warn && strings.Contains(msg, "relapse") {
			warns++
		}
	})
	defer remove()
	var grow *Signal[Points]
	var stuck *Signal[bool]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		grow = NewSignal(cx, Points(0))
		stuck = NewSignal(cx, true)
		return View{
			TestID: "relapse",
			StyleFunc: func() Style {
				return Style{Height: Pt(grow.Get()), FlexShrink: NoShrink}
			},
			OnLayout: func(b Bounds) {
				if stuck.GetUntracked() {
					grow.Set(b.Size.Height + 1)
				}
			},
		}
	})
	h.commit()
	runFrames := func() int {
		frames := 0
		for h.frameWanted && frames <= maxLayoutRetries+1 {
			h.frame()
			h.commit()
			frames++
		}
		return frames
	}
	if frames := runFrames(); frames != maxLayoutRetries {
		t.Fatalf("first episode ran %d follow-up frames, want %d", frames, maxLayoutRetries)
	}
	if warns != 1 {
		t.Fatalf("first episode warned %d times, want 1", warns)
	}
	stuck.Set(false)
	h.commit()
	if b := h.tree.Commit(); b != nil {
		t.Fatal("layout did not settle once the handler stopped changing it")
	}
	if h.frameWanted {
		t.Fatal("settled layout still waits for a frame")
	}
	stuck.Set(true)
	grow.Set(0)
	h.commit()
	if !h.frameWanted {
		t.Fatal("second episode requested no frame")
	}
	if frames := runFrames(); frames != maxLayoutRetries {
		t.Fatalf("second episode ran %d follow-up frames, want %d", frames, maxLayoutRetries)
	}
	if warns != 2 {
		t.Fatalf("two episodes warned %d times, want 2", warns)
	}
}
