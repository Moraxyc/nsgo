package customcursor

import (
	"container/list"
	"time"
)

// Cursor is a custom cursor made of the system's cursors H, whose zero value is none: one, or one for each frame of an animation.
type Cursor[H comparable] struct {
	frames *Frames // nil for a still cursor
	load   func(pix []byte) H
	loaded []H
	count  int // the frames it plays, fewer once one cannot be decoded

	at, played int
	due        time.Time // when the frame at at gives way to the next
}

// Still returns the cursor h, or nil for none.
func Still[H comparable](h H) *Cursor[H] {
	var none H
	if h == none {
		return nil
	}
	return &Cursor[H]{loaded: []H{h}, count: 1}
}

// Animated returns a cursor of f's frames, which load makes the system's cursors from their pixels (Frames.Next), or nil when the first fails.
func Animated[H comparable](f *Frames, load func(pix []byte) H) *Cursor[H] {
	c := &Cursor[H]{frames: f, load: load, count: len(f.Delays)}
	if !c.has(0) {
		return nil
	}
	return c
}

// has makes frame i, the one after those loaded, and reports whether there is one.
func (c *Cursor[H]) has(i int) bool {
	if i >= c.count {
		return false
	}
	if i < len(c.loaded) {
		return true
	}
	var h, none H
	if pix := c.frames.Next(); pix != nil {
		h = c.load(pix)
	}
	if h == none {
		c.count = i
		return false
	}
	c.loaded = append(c.loaded, h)
	return true
}

// Handle is the system's cursor of the frame showing.
func (c *Cursor[H]) Handle() H { return c.loaded[c.at] }

// start goes back to the first frame and returns how long it shows.
func (c *Cursor[H]) start(now time.Time) time.Duration {
	c.at, c.played = 0, 0
	c.due = now.Add(c.frames.Delays[0])
	return c.frames.Delays[0]
}

// step goes on to the next frame once the one showing is due and returns how long until the one after, 0 once the file's plays are over: the last frame stays. A late step does not shorten its frame unless the next is not due either, so a timer's lateness does not add up and no frame is skipped.
func (c *Cursor[H]) step(now time.Time) time.Duration {
	if early := c.due.Sub(now); early > 0 {
		return early
	}
	switch {
	case c.has(c.at + 1):
		c.at++
	case c.count < 2:
		return 0
	default:
		c.at = 0
		c.played++
	}
	if c.frames.Plays > 0 && c.played+1 >= c.frames.Plays && !c.has(c.at+1) {
		return 0
	}
	delay := c.frames.Delays[c.at]
	c.due = c.due.Add(delay)
	if !c.due.After(now) {
		c.due = now.Add(delay)
	}
	return c.due.Sub(now)
}

const (
	// maxCursors is the most cursors a cache keeps, and maxKeptFrames and maxKeptBytes the most frames of animations, as Windows allows a process 10,000 handles of its cursors and their bitmaps. The newest stays whatever it takes.
	maxCursors    = 64
	maxKeptFrames = 1024
	maxKeptBytes  = 64 << 20
)

// Cursors is a pointer's custom cursors: those made, by key, the least recently shown going first, and the animated one playing. Its methods and callbacks run on the thread that owns the pointer, and nothing runs while no animation plays.
type Cursors[H comparable] struct {
	// Free frees a system cursor.
	Free func(H)
	// Post runs fn on the thread that owns the pointer.
	Post func(fn func())
	// Step shows h, the next frame of the animation playing, in place of was. It returns false when the pointer shows something else by now, which stops the animation.
	Step func(h, was H) bool

	order   list.List // of entry[H]
	entries map[string]*list.Element
	loading map[string]bool

	playing *Cursor[H]
	timer   *time.Timer
	turn    int // counts the animations begun and stopped, so that a late step finds its own gone
}

type entry[H comparable] struct {
	key    string
	cursor *Cursor[H]
}

// Get returns the cursor Put kept under key, nil for an image that makes none.
func (s *Cursors[H]) Get(key string) (c *Cursor[H], ok bool) {
	el := s.entries[key]
	if el == nil {
		return nil, false
	}
	s.order.MoveToFront(el)
	return el.Value.(entry[H]).cursor, true
}

// Loading notes that key's image is being loaded off the thread, until Put, and reports whether it was already.
func (s *Cursors[H]) Loading(key string) bool {
	was := s.loading[key]
	if s.loading == nil {
		s.loading = map[string]bool{}
	}
	s.loading[key] = true
	return was
}

// Put keeps c, nil for an image that makes no cursor, under key, freeing the cursors that no longer fit.
func (s *Cursors[H]) Put(key string, c *Cursor[H]) {
	delete(s.loading, key)
	if el := s.entries[key]; el != nil {
		s.drop(el)
	}
	if s.entries == nil {
		s.entries = map[string]*list.Element{}
	}
	s.entries[key] = s.order.PushFront(entry[H]{key, c})
	kept, frames, bytes := 0, 0, 0
	for el := s.order.Front(); el != nil; {
		at := el
		el = el.Next()
		f, b := at.Value.(entry[H]).cursor.size()
		if kept > 0 && (kept == maxCursors || f > 0 && (frames+f > maxKeptFrames || bytes+b > maxKeptBytes)) {
			s.drop(at)
			continue
		}
		kept, frames, bytes = kept+1, frames+f, bytes+b
	}
}

// size is how many frames an animation holds once each has shown, and their pixels' bytes.
func (c *Cursor[H]) size() (frames, bytes int) {
	if c == nil || c.frames == nil {
		return 0, 0
	}
	return c.count, c.count * c.frames.Width * c.frames.Height * 4
}

func (s *Cursors[H]) drop(el *list.Element) {
	e := s.order.Remove(el).(entry[H])
	delete(s.entries, e.key)
	if e.cursor == nil {
		return
	}
	if e.cursor == s.playing {
		s.Stop()
	}
	for _, h := range e.cursor.loaded {
		s.Free(h)
	}
}

// Show returns the system cursor to show for c, which the pointer is over, and whether it is the first frame of an animation that begins: one already playing goes on, and one that may not play stays at its frame. Any other animation stops.
func (s *Cursors[H]) Show(c *Cursor[H], mayPlay bool) (h H, began bool) {
	if c == nil || c.count < 2 || !mayPlay {
		s.Stop()
	}
	if c == nil {
		return h, false
	}
	if c.count > 1 && mayPlay && c != s.playing {
		s.Stop()
		s.playing, began = c, true
		s.next(c.start(time.Now()))
	}
	return c.Handle(), began
}

// Playing reports whether an animation plays, its file's plays over or not.
func (s *Cursors[H]) Playing() bool { return s.playing != nil }

// Stop ends the animation playing and its timer, as the pointer goes to something else, hides or leaves. The frame showing stays until the caller shows another cursor.
func (s *Cursors[H]) Stop() {
	s.turn++
	s.playing = nil
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func (s *Cursors[H]) next(wait time.Duration) {
	turn := s.turn
	s.timer = time.AfterFunc(wait, func() { s.Post(func() { s.step(turn) }) })
}

func (s *Cursors[H]) step(turn int) {
	if turn != s.turn {
		return
	}
	s.timer = nil
	c := s.playing
	was := c.Handle()
	wait := c.step(time.Now())
	if h := c.Handle(); h != was && !s.Step(h, was) {
		s.Stop()
	}
	if turn == s.turn && wait > 0 {
		s.next(wait)
	}
}

// Close stops the animation playing and frees every cursor.
func (s *Cursors[H]) Close() {
	s.Stop()
	for s.order.Len() > 0 {
		s.drop(s.order.Front())
	}
	clear(s.loading)
}
