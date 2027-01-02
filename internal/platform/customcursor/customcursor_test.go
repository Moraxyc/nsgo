package customcursor

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nsgo-dev/nsgo/internal/platform/cursortest"
)

// animation is a GIF of 2×1 frames shown for delays, in hundredths of a second.
func animation(loops int, delays ...int) []byte {
	return cursortest.Animation(2, 1, loops, delays...)
}

func TestOpenReadsAnimationsAlone(t *testing.T) {
	f := Open(animation(0, 5, 10, 20))
	if f == nil || f.Width != 2 || f.Height != 1 || f.Plays != 0 ||
		!slices.Equal(f.Delays, []time.Duration{50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}) {
		t.Fatalf("Open = %+v", f)
	}
	for i, c := range cursortest.Colors[:3] {
		if pix := f.Next(); !bytes.Equal(pix, []byte{c.R, c.G, c.B, 255, c.R, c.G, c.B, 255}) {
			t.Fatalf("frame %d = %v, want %v twice", i, pix, c)
		}
	}

	var still bytes.Buffer
	if err := png.Encode(&still, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"still PNG": still.Bytes(), "GIF of one frame": animation(0, 5), "SVG": []byte("<svg/>"), "nothing": nil} {
		if Open(data) != nil {
			t.Errorf("%s opened as an animation", name)
		}
	}
}

// stage plays cursors whose handles count the system cursors made, from 1, and records what shows when.
type stage struct {
	*Cursors[int]
	shown, freed []int
	at           []time.Duration
	made         int
	began        time.Time
	drop         bool // the pointer shows something else
}

func newStage() *stage {
	s := &stage{began: time.Now()}
	s.Cursors = &Cursors[int]{
		Free: func(h int) { s.freed = append(s.freed, h) },
		Post: func(fn func()) { fn() },
		Step: func(h, _ int) bool {
			if s.drop {
				return false
			}
			s.shown, s.at = append(s.shown, h), append(s.at, time.Since(s.began).Round(time.Millisecond))
			return true
		},
	}
	return s
}

func (s *stage) animated(t *testing.T, loops int, delays ...int) *Cursor[int] {
	return Animated(Open(animation(loops, delays...)), func([]byte) int { s.made++; return s.made })
}

func (s *stage) idle() bool { return s.timer == nil && !s.Playing() }

func TestAnimationCyclesEveryFrameByItsDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStage()
		c := s.animated(t, 0, 5, 10, 20)
		s.Put("c", c)
		if s.made != 1 {
			t.Fatalf("made %d frames before playing, want the first alone", s.made)
		}
		if h, began := s.Show(c, true); h != 1 || !began {
			t.Fatalf("Show = %d, %v, want the first frame beginning", h, began)
		}
		time.Sleep(60 * time.Millisecond)
		if h, began := s.Show(c, true); h != 2 || began {
			t.Fatalf("Show = %d, %v as the pointer moves over the view, want the animation to go on", h, began)
		}
		time.Sleep(650 * time.Millisecond) // two rounds of 350ms in all
		ms := time.Millisecond
		if !slices.Equal(s.shown, []int{2, 3, 1, 2, 3, 1}) || !slices.Equal(s.at, []time.Duration{50 * ms, 150 * ms, 350 * ms, 400 * ms, 500 * ms, 700 * ms}) {
			t.Fatalf("shown %v at %v", s.shown, s.at)
		}
		if s.made != 3 {
			t.Errorf("made %d system cursors over two rounds, want one a frame", s.made)
		}

		// Kept from playing, as in an app that is not active, it stays at its frame.
		time.Sleep(50 * time.Millisecond)
		n := len(s.shown)
		if h, began := s.Show(c, false); h != 2 || began || !s.idle() {
			t.Errorf("Show = %d, %v, idle %v; want frame 2 standing still", h, began, s.idle())
		}
		time.Sleep(time.Second)
		if len(s.shown) != n {
			t.Error("a stopped animation went on")
		}
		if h, began := s.Show(c, true); h != 1 || !began {
			t.Error("playing again must begin at the first frame")
		}
		s.Close()
		if !slices.Equal(s.freed, []int{1, 2, 3}) || !s.idle() {
			t.Errorf("freed %v, idle %v; want every frame freed once and no timer", s.freed, s.idle())
		}
	})
}

func TestAnimationStopsAfterTheFilesPlays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			loops int // after the first play; -1 plays once
			want  []int
		}{{-1, []int{2}}, {1, []int{2, 1, 2}}} {
			s := newStage()
			c := s.animated(t, tc.loops, 5, 5)
			s.Show(c, true)
			time.Sleep(time.Second)
			if !slices.Equal(s.shown, tc.want) || s.timer != nil {
				t.Errorf("loops %d: shown %v, timer left %v; want %v and none", tc.loops, s.shown, s.timer != nil, tc.want)
			}
			if h, began := s.Show(c, true); h != 2 || began {
				t.Errorf("loops %d: a pointer still on the view began it again", tc.loops)
			}
		}
	})
}

func TestAnimationStopsForAnotherCursor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStage()
		for name, other := range map[string]func(){
			"a still cursor":              func() { s.Show(Still(9), true) },
			"none":                        func() { s.Show(nil, true) },
			"one the system shows itself": func() { s.drop = true; time.Sleep(60 * time.Millisecond) },
		} {
			s.drop = false
			s.Show(s.animated(t, 0, 5, 5), true)
			other()
			n := len(s.shown)
			time.Sleep(time.Second)
			if !s.idle() || len(s.shown) != n {
				t.Errorf("%s: the animation went on", name)
			}
		}
	})
}

// TestLateStepFindsItsAnimationGone runs a step posted before another animation began.
func TestLateStepFindsItsAnimationGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStage()
		var posted []func()
		s.Post = func(fn func()) { posted = append(posted, fn) }
		s.Show(s.animated(t, 0, 5, 5), true)
		time.Sleep(60 * time.Millisecond)
		s.Show(s.animated(t, 0, 50, 50), true)
		if len(posted) != 1 {
			t.Fatalf("%d steps posted, want 1", len(posted))
		}
		posted[0]()
		if len(s.shown) != 0 {
			t.Errorf("a stopped animation's step showed %v", s.shown)
		}
		s.Stop()
	})
}

func TestCursorsKeepTheMostRecent(t *testing.T) {
	s := newStage()
	for i := range maxCursors + 1 {
		if i == maxCursors {
			s.Get("0") // shown again, so 1 goes
		}
		s.Put(strconv.Itoa(i), Still(i+1))
	}
	if _, ok := s.Get("0"); !ok || !slices.Equal(s.freed, []int{2}) {
		t.Errorf("freed %v, want the least recently shown alone", s.freed)
	}
	if s.Loading("x") || !s.Loading("x") {
		t.Error("an image must load once at a time")
	}
	s.Put("x", nil)
	if c, ok := s.Get("x"); c != nil || !ok || s.Loading("x") {
		t.Error("an image that makes no cursor must be kept as none, its load over")
	}
	s.Close()
	if len(s.freed) != maxCursors+1 || s.order.Len() != 0 || len(s.entries) != 0 {
		t.Errorf("freed %d cursors in all, want each of %d once", len(s.freed), maxCursors+1)
	}
}

// TestCursorsBoundTheirFrames puts animations whose frames together are more than a process may hold handles of: the older go, the one playing among them stopped.
func TestCursorsBoundTheirFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStage()
		delays := make([]int, 400)
		for i := range delays {
			delays[i] = 5
		}
		first := s.animated(t, 0, delays...)
		s.Put("first", first)
		s.Show(first, true)
		s.Put("still", Still(-1))
		s.Put("second", s.animated(t, 0, delays...))
		s.Put("third", s.animated(t, 0, delays...))
		if _, ok := s.Get("first"); ok || !slices.Equal(s.freed, []int{1}) || !s.idle() {
			t.Errorf("first kept %v, freed %v, idle %v; want it gone", ok, s.freed, s.idle())
		}
		if _, ok := s.Get("still"); !ok {
			t.Error("a still cursor went for an animation's frames")
		}
	})
}

// TestStepKeepsTime steps late: the lateness does not add up, and a stall skips no frame.
func TestStepKeepsTime(t *testing.T) {
	s := newStage()
	c := s.animated(t, 0, 5, 5, 5)
	ms, now := time.Millisecond, time.Now()
	c.start(now)
	if wait := c.step(now.Add(49 * ms)); wait != ms || c.Handle() != 1 {
		t.Errorf("an early step: frame %d, wait %v", c.Handle(), wait)
	}
	if wait := c.step(now.Add(60 * ms)); wait != 40*ms || c.Handle() != 2 {
		t.Errorf("10ms late: frame %d, wait %v; want 2 and 40ms", c.Handle(), wait)
	}
	if wait := c.step(now.Add(900 * ms)); wait != 50*ms || c.Handle() != 3 {
		t.Errorf("after a stall: frame %d, wait %v; want 3 and 50ms", c.Handle(), wait)
	}
}

func TestCursorPlaysTheFramesItCanMake(t *testing.T) {
	made := 0
	c := Animated(Open(animation(0, 5, 5, 5)), func([]byte) int {
		if made++; made == 3 {
			return 0
		}
		return made
	})
	now := time.Now()
	c.start(now)
	var got []int
	for range 4 {
		now = c.due
		c.step(now)
		got = append(got, c.Handle())
	}
	if !slices.Equal(got, []int{2, 1, 2, 1}) || c.count != 2 || made != 3 {
		t.Errorf("showed %v of %d frames after %d tries, want 2 1 2 1 of 2 after 3", got, c.count, made)
	}
	if Animated(Open(animation(0, 5, 5)), func([]byte) int { return 0 }) != nil {
		t.Error("a cursor none of whose frames can be made must be nil")
	}
}
