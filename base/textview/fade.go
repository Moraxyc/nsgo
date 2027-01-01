package textview

import (
	"math"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// The characters a document gains fade in one after another, a step
// apart, each at most a lag behind its arrival: a burst of tokens spreads
// out over the lag rather than showing at once, and a slow stream shows
// each character as it comes.
const (
	fadeStep   = 14 * time.Millisecond
	fadeLag    = 160 * time.Millisecond
	fadeLevels = 32
	// fadeReduced is the longest fade under reduced motion, which shows
	// a chunk's characters together.
	fadeReduced = 200 * time.Millisecond
)

// fader fades in the characters a view's texts gain after it shows, by
// each text's place, so a text made again as its block's frame changes
// keeps the fades of the one before.
type fader struct {
	cx       *core.Scope
	ref      *core.Ref
	duration time.Duration
	step     time.Duration
	// settled is set once the view's first texts are made: characters
	// shown then do not fade.
	settled bool
	texts   map[string]*fadeText
	// now is the time of the frame the fades show, which the texts in
	// flight follow. It notifies for an equal time too, so settling a
	// hidden fade refreshes its spans.
	now *core.Signal[time.Time]
	// last is when the latest character starts to fade in, and until when
	// the last fade ends.
	last, until time.Time
	running     bool
}

// fadeText is what a text's characters fade: those before done show
// whole, then each run's from its start, step apart.
type fadeText struct {
	done  int
	runs  []fadeRun
	units int
}

type fadeRun struct {
	end   int
	start time.Time
	step  time.Duration
}

type fadeSeg struct {
	spanIdx int
	start   int
	end     int
	level   float32
}

type fadeCursor struct {
	f       *fader
	runs    []fadeRun
	done    int
	runIdx  int
	runFrom int
	now     time.Time
}

func (c *fadeCursor) alpha(unit int) float32 {
	if unit < c.done {
		return 1
	}
	for c.runIdx < len(c.runs) && unit >= c.runs[c.runIdx].end {
		c.runFrom = c.runs[c.runIdx].end
		c.runIdx++
	}
	if c.runIdx >= len(c.runs) {
		return 1
	}
	return c.f.alphaInRun(c.runs[c.runIdx], c.runFrom, unit, c.now)
}

func newFader(cx *core.Scope, d time.Duration, ref *core.Ref) *fader {
	f := &fader{cx: cx, ref: ref, duration: d, step: fadeStep, texts: map[string]*fadeText{}, now: core.NewSignalFunc(cx, cx.Now(), nil)}
	if core.Untracked(cx, cx.Env().ReduceMotion) {
		f.duration, f.step = min(d, fadeReduced), 0
	}
	cx.AfterFunc(0, func() { f.settled = true })
	return f
}

// text is the fade of the text at place.
func (f *fader) text(place TextRef) *fadeText {
	key := place.key()
	t := f.texts[key]
	if t == nil {
		t = &fadeText{}
		f.texts[key] = t
	}
	return t
}

// shown reports whether the view is displayed. A fader without a ref is
// always displayed.
func (f *fader) shown() bool {
	return f.ref == nil || f.ref.Displayed()
}

// complete shows every fade whole and stops its timing.
func (f *fader) complete(at time.Time) {
	changed := false
	for _, t := range f.texts {
		if t.done < t.units || len(t.runs) > 0 {
			t.done, t.runs = t.units, nil
			changed = true
		}
	}
	f.last, f.until = time.Time{}, time.Time{}
	if changed {
		f.now.Set(at)
	}
}

// grow records that t shows n units now, starting the fades of those it
// gains.
func (f *fader) grow(t *fadeText, n int) {
	if !f.shown() {
		f.complete(f.cx.Now())
		t.units, t.done, t.runs = n, n, nil
		return
	}
	if n < t.units {
		// The text lost characters, as a held line was made again.
		t.done = min(t.done, n)
		for i, r := range t.runs {
			if r.end > n {
				t.runs = t.runs[:i]
				if i == 0 || t.runs[i-1].end < n {
					t.runs = append(t.runs, fadeRun{end: n, start: r.start, step: r.step})
				}
				break
			}
		}
		t.units = n
		return
	}
	if n == t.units {
		return
	}
	added := n - t.units
	t.units = n
	if !f.settled {
		t.done = n
		return
	}
	now := f.cx.Now()
	start := now
	if next := f.last.Add(f.step); next.After(start) {
		start = next
	}
	if latest := now.Add(fadeLag); start.After(latest) {
		start = latest
	}
	step := f.step
	if added > 1 && start.Add(step*time.Duration(added-1)).After(now.Add(fadeLag)) {
		step = now.Add(fadeLag).Sub(start) / time.Duration(added-1)
	}
	t.runs = append(t.runs, fadeRun{end: n, start: start, step: step})
	f.last = start.Add(step * time.Duration(added-1))
	if end := f.last.Add(f.duration); end.After(f.until) {
		f.until = end
	}
	f.run()
}

// run moves the frames on while a fade is in flight.
func (f *fader) run() {
	if f.running {
		return
	}
	f.running = true
	var frame func(at time.Time)
	frame = func(at time.Time) {
		if !f.shown() {
			f.complete(at)
			f.running = false
			return
		}
		f.now.Set(at)
		if !f.shown() {
			f.complete(at)
			f.running = false
			return
		}
		if at.Before(f.until) {
			f.cx.RequestAnimationFrame(frame)
			return
		}
		f.running = false
	}
	// Under the view's scope, as the text growing may be made again first.
	f.cx.Post(func() {
		if !f.shown() {
			f.complete(f.cx.Now())
			f.running = false
			return
		}
		f.cx.RequestAnimationFrame(frame)
	})
}

func (f *fader) alphaInRun(r fadeRun, from, i int, now time.Time) float32 {
	start := r.start.Add(r.step * time.Duration(i-from))
	p := float64(now.Sub(start)) / float64(f.duration)
	if p <= 0 {
		return 0
	}
	if p >= 1 {
		return 1
	}
	// Ease out: quick to show, slow to settle. The product is rounded before the subtraction, so arm64 cannot fuse the two and the opacity matches amd64's (#6079).
	e := 1 - float64((1-p)*(1-p)*(1-p))
	return float32(math.Round(e*fadeLevels) / fadeLevels)
}

// alpha is unit i's opacity at now, in fadeLevels steps.
func (f *fader) alpha(t *fadeText, i int, now time.Time) float32 {
	if i < t.done {
		return 1
	}
	from := t.done
	for _, r := range t.runs {
		if i < r.end {
			return f.alphaInRun(r, from, i, now)
		}
		from = r.end
	}
	return 1
}

// spans fades spans, the text t shows: its characters split into spans
// of one opacity each, those yet to fade in transparent. It reads the
// frame's time while a fade in it is in flight.
func (f *fader) spans(t *fadeText, spans []core.Span) []core.Span {
	var unitBuf [64]int
	var unitCounts []int
	if len(spans) <= len(unitBuf) {
		unitCounts = unitBuf[:len(spans)]
	} else {
		unitCounts = make([]int, len(spans))
	}
	totalUnits := 0
	for idx, sp := range spans {
		if sp.Attachment != nil || sp.Content == "" {
			continue
		}
		u := contentUnits(sp.Content)
		unitCounts[idx] = u
		totalUnits += u
	}
	f.grow(t, totalUnits)
	if t.done == t.units {
		return spans
	}
	now := f.now.Get()
	// Runs whose fades are over show whole.
	from := t.done
	dropped := 0
	for dropped < len(t.runs) {
		r := t.runs[dropped]
		lastStart := r.start.Add(r.step * time.Duration(r.end-from-1))
		if now.Before(lastStart.Add(f.duration)) {
			break
		}
		t.done, from = r.end, r.end
		dropped++
	}
	if dropped > 0 {
		rem := copy(t.runs, t.runs[dropped:])
		t.runs = t.runs[:rem]
	}
	if t.done == t.units {
		return spans
	}

	var segBuf [64]fadeSeg
	segs := segBuf[:0]
	modified := false
	i := 0
	cur := fadeCursor{
		f:       f,
		runs:    t.runs,
		done:    t.done,
		runFrom: t.done,
		now:     now,
	}

	for idx, sp := range spans {
		if sp.Attachment != nil || sp.Content == "" {
			segs = append(segs, fadeSeg{spanIdx: idx, start: 0, end: len(sp.Content), level: 1})
			continue
		}
		u := unitCounts[idx]
		endUnit := i + u
		// Fast path 1: entire span is before t.done (already fully opaque).
		if endUnit <= t.done {
			segs = append(segs, fadeSeg{spanIdx: idx, start: 0, end: len(sp.Content), level: 1})
			i = endUnit
			continue
		}
		// Fast path 2: entire span lies within one run (or past all runs) with uniform opacity.
		if i >= t.done {
			for cur.runIdx < len(cur.runs) && i >= cur.runs[cur.runIdx].end {
				cur.runFrom = cur.runs[cur.runIdx].end
				cur.runIdx++
			}
			if cur.runIdx >= len(cur.runs) {
				segs = append(segs, fadeSeg{spanIdx: idx, start: 0, end: len(sp.Content), level: 1})
				i = endUnit
				continue
			}
			r := cur.runs[cur.runIdx]
			if endUnit <= r.end && r.step >= 0 && f.duration > 0 {
				firstA := f.alphaInRun(r, cur.runFrom, i, now)
				if u == 1 || firstA == f.alphaInRun(r, cur.runFrom, endUnit-1, now) {
					if firstA < 1 {
						modified = true
					}
					segs = append(segs, fadeSeg{spanIdx: idx, start: 0, end: len(sp.Content), level: firstA})
					i = endUnit
					continue
				}
			}
		}

		// Split span directly by byte offsets without copying into a Builder.
		content := sp.Content
		runStart := 0
		level := float32(-1)
		if u == len(content) {
			// Pure ASCII fast path: each byte is one unit and joins is always false.
			pos := 0
			if i < t.done {
				skip := t.done - i
				pos = skip
				i = t.done
				level = 1
			}
			for ; pos < len(content); pos++ {
				if a := cur.alpha(i); a != level {
					if pos > runStart {
						if level < 1 || runStart != 0 || pos != len(content) {
							modified = true
						}
						segs = append(segs, fadeSeg{spanIdx: idx, start: runStart, end: pos, level: level})
						runStart = pos
					}
					level = a
				}
				i++
			}
		} else {
			var prev rune
			for pos, r := range content {
				if !joins(prev, r) {
					if a := cur.alpha(i); a != level {
						if pos > runStart {
							if level < 1 || runStart != 0 || pos != len(content) {
								modified = true
							}
							segs = append(segs, fadeSeg{spanIdx: idx, start: runStart, end: pos, level: level})
							runStart = pos
						}
						level = a
					}
					i++
				}
				prev = r
			}
		}
		if runStart < len(content) {
			if level < 1 || runStart != 0 {
				modified = true
			}
			segs = append(segs, fadeSeg{spanIdx: idx, start: runStart, end: len(content), level: level})
		}
	}
	if !modified {
		return spans
	}
	out := make([]core.Span, len(segs))
	for k, seg := range segs {
		s := spans[seg.spanIdx]
		if seg.start != 0 || seg.end != len(s.Content) {
			s.Content = s.Content[seg.start:seg.end]
		}
		if seg.level < 1 {
			s.Style.Opacity = core.Alpha(seg.level)
		}
		out[k] = s
	}
	return out
}

// faded is t fading in the characters it gains, when the view fades.
func (r *renderer) faded(place TextRef, t core.Text) core.Text {
	f := r.fade
	if f == nil {
		return t
	}
	ft := f.text(place)
	var spans func() []core.Span
	switch {
	case t.SpansFunc != nil:
		spans = t.SpansFunc
	case t.Spans != nil:
		static := pinned(t.Spans)
		spans = func() []core.Span { return resolvedSpans(static) }
	default:
		static := []core.Span{{Content: t.Content}}
		spans = func() []core.Span { return static }
	}
	t.Content, t.Spans = "", nil
	t.SpansFunc = func() []core.Span { return f.spans(ft, spans()) }
	return t
}

// contentUnits counts the fade units of s, scanning pure-ASCII prefixes in
// 8-byte chunks without rune decoding.
func contentUnits(s string) int {
	i := 0
	for i+8 <= len(s) {
		if (s[i] | s[i+1] | s[i+2] | s[i+3] | s[i+4] | s[i+5] | s[i+6] | s[i+7]) >= utf8.RuneSelf {
			break
		}
		i += 8
	}
	for i < len(s) && s[i] < utf8.RuneSelf {
		i++
	}
	if i == len(s) {
		return i
	}
	n := i
	var prev rune
	if i > 0 {
		prev = rune(s[i-1])
	}
	for _, r := range s[i:] {
		if !joins(prev, r) {
			n++
		}
		prev = r
	}
	return n
}

// spanUnits counts the characters of spans' content that fade alone.
func spanUnits(spans []core.Span) int {
	n := 0
	for _, sp := range spans {
		if sp.Attachment != nil {
			continue
		}
		n += contentUnits(sp.Content)
	}
	return n
}

// joins reports whether r belongs to the character before it, prev, as
// marks, joiners, variation selectors and emoji modifiers do, so the two
// fade as one.
func joins(prev, r rune) bool {
	if prev == 0 {
		return false
	}
	if prev == '\u200d' {
		return true
	}
	if r < utf8.RuneSelf {
		return false
	}
	switch {
	case r == '\u200d':
		return true
	case unicode.Is(unicode.M, r):
		return true
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef, r >= 0xe0020 && r <= 0xe007f:
		return true
	case r >= 0x1f3fb && r <= 0x1f3ff:
		return true
	case isRegional(prev) && isRegional(r):
		return true
	}
	return false
}

func isRegional(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }
