package textview

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"
)

func newBenchFader(t testing.TB, start time.Time, reduceMotion bool) (*fader, *core.ManualClock, *core.Scope) {
	t.Helper()
	clock := core.NewManualClock(start)
	root := core.NewRoot(core.RootOptions{
		Clock:        clock,
		Post:         func(fn func()) { fn() },
		RequestFrame: func() {},
	})
	t.Cleanup(root.Dispose)
	f := newFader(root, 300*time.Millisecond, nil)
	if reduceMotion {
		f.duration, f.step = min(f.duration, fadeReduced), 0
	}
	f.settled = true
	return f, clock, root
}

func makeBenchSpans(nSpans int, tail string) []core.Span {
	out := make([]core.Span, 0, nSpans+1)
	for i := range nSpans {
		out = append(out, core.Span{
			Content: fmt.Sprintf("Settled streaming token segment number %02d with prose. ", i),
			Style:   core.Style{Color: core.RGB(0x112233)},
		})
	}
	if tail != "" {
		out = append(out, core.Span{
			Content: tail,
			Style:   core.Style{Color: core.RGB(0x112233)},
		})
	}
	return out
}

func BenchmarkFaderSpans(b *testing.B) {
	b.Run("StreamingActive40Spans", func(b *testing.B) {
		t0 := time.Unix(1000, 0)
		f, clock, _ := newBenchFader(b, t0, false)
		ft := &fadeText{}
		settled := makeBenchSpans(40, "")
		f.grow(ft, spanUnits(settled))
		// Advance past fade completion so settled spans are all before ft.done.
		clock.Advance(2 * time.Second)
		f.now.Set(clock.Now())
		_ = f.spans(ft, settled)

		// Add 3 bursts of newly streamed characters (total 36 chars in flight).
		s1 := makeBenchSpans(40, "First burst ")
		f.grow(ft, spanUnits(s1))
		clock.Advance(30 * time.Millisecond)
		s2 := makeBenchSpans(40, "First burst second burst ")
		f.grow(ft, spanUnits(s2))
		clock.Advance(30 * time.Millisecond)
		s3 := makeBenchSpans(40, "First burst second burst third burst")
		f.grow(ft, spanUnits(s3))
		clock.Advance(40 * time.Millisecond)
		f.now.Set(clock.Now())

		var sink []core.Span
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = f.spans(ft, s3)
		}
		_ = sink
	})

	b.Run("SingleLongSpanTail", func(b *testing.B) {
		t0 := time.Unix(1000, 0)
		f, clock, _ := newBenchFader(b, t0, false)
		ft := &fadeText{}
		prefix := strings.Repeat("Streaming response paragraph text with normal words. ", 15)
		base := []core.Span{{Content: prefix, Style: core.Style{Color: core.RGB(0x112233)}}}
		f.grow(ft, spanUnits(base))
		clock.Advance(2 * time.Second)
		f.now.Set(clock.Now())
		_ = f.spans(ft, base)

		full := []core.Span{{Content: prefix + "newly arrived streaming token chunk!", Style: core.Style{Color: core.RGB(0x112233)}}}
		f.grow(ft, spanUnits(full))
		clock.Advance(60 * time.Millisecond)
		f.now.Set(clock.Now())

		var sink []core.Span
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = f.spans(ft, full)
		}
		_ = sink
	})

	b.Run("SettledFastPath", func(b *testing.B) {
		t0 := time.Unix(1000, 0)
		f, clock, _ := newBenchFader(b, t0, false)
		ft := &fadeText{}
		spans := makeBenchSpans(40, "done")
		f.grow(ft, spanUnits(spans))
		clock.Advance(2 * time.Second)
		f.now.Set(clock.Now())
		_ = f.spans(ft, spans)

		var sink []core.Span
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = f.spans(ft, spans)
		}
		_ = sink
	})

	b.Run("UniformReducedMotion", func(b *testing.B) {
		t0 := time.Unix(1000, 0)
		f, clock, _ := newBenchFader(b, t0, true)
		ft := &fadeText{}
		spans := makeBenchSpans(20, "reduced motion chunk arriving together")
		f.grow(ft, spanUnits(spans))
		clock.Advance(50 * time.Millisecond)
		f.now.Set(clock.Now())

		var sink []core.Span
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = f.spans(ft, spans)
		}
		_ = sink
	})
}

func refJoins(prev, r rune) bool {
	switch {
	case prev == 0:
		return false
	case prev == '\u200d', r == '\u200d':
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

func refSpanUnits(spans []core.Span) int {
	n := 0
	for _, sp := range spans {
		if sp.Attachment != nil {
			continue
		}
		var prev rune
		for _, r := range sp.Content {
			if !refJoins(prev, r) {
				n++
			}
			prev = r
		}
	}
	return n
}

func refFaderSpans(f *fader, t *fadeText, spans []core.Span) []core.Span {
	f.grow(t, refSpanUnits(spans))
	if t.done == t.units {
		return spans
	}
	now := f.now.Get()
	from := t.done
	for len(t.runs) > 0 {
		r := t.runs[0]
		lastStart := r.start.Add(r.step * time.Duration(r.end-from-1))
		if now.Before(lastStart.Add(f.duration)) {
			break
		}
		t.done, from, t.runs = r.end, r.end, t.runs[1:]
	}
	if t.done == t.units {
		return spans
	}
	out := make([]core.Span, 0, len(spans)+4)
	i := 0
	for _, sp := range spans {
		if sp.Attachment != nil || sp.Content == "" {
			out = append(out, sp)
			continue
		}
		var b strings.Builder
		level := float32(-1)
		flush := func() {
			if b.Len() == 0 {
				return
			}
			s := sp
			s.Content = b.String()
			if level < 1 {
				s.Style.Opacity = core.Alpha(level)
			}
			out = append(out, s)
			b.Reset()
		}
		var prev rune
		for _, r := range sp.Content {
			if !refJoins(prev, r) {
				if a := f.alpha(t, i, now); a != level {
					flush()
					level = a
				}
				i++
			}
			b.WriteRune(r)
			prev = r
		}
		flush()
	}
	return out
}

func assertSpansEqual(t *testing.T, label string, got, want []core.Span) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: len=%d, want %d", label, len(got), len(want))
	}
	for i := range got {
		if got[i].Content != want[i].Content ||
			got[i].Style.Opacity != want[i].Style.Opacity ||
			got[i].Style.Color != want[i].Style.Color ||
			(got[i].Attachment != nil) != (want[i].Attachment != nil) {
			t.Fatalf("%s[%d]: got (%q, opacity=%v, attach=%v), want (%q, opacity=%v, attach=%v)",
				label, i,
				got[i].Content, got[i].Style.Opacity, got[i].Attachment != nil,
				want[i].Content, want[i].Style.Opacity, want[i].Attachment != nil)
		}
	}
}

func TestFaderSpansParityAndImmutability(t *testing.T) {
	attach := core.View{}
	sequences := []struct {
		name         string
		reduceMotion bool
		steps        [][]core.Span
	}{
		{
			name: "ASCIIAndMultiSpan",
			steps: [][]core.Span{
				{{Content: "Hello ", Style: core.Style{Color: core.RGB(0x112233)}}},
				{
					{Content: "Hello ", Style: core.Style{Color: core.RGB(0x112233)}},
					{Content: "world streaming text!", Style: core.Style{Color: core.RGB(0x223344), Opacity: core.Alpha(0.8)}},
				},
				{
					{Content: "Hello ", Style: core.Style{Color: core.RGB(0x112233)}},
					{Content: "world streaming text!", Style: core.Style{Color: core.RGB(0x223344), Opacity: core.Alpha(0.8)}},
					{Content: "", Style: core.Style{}},
					{Content: "TeX", Attachment: attach},
					{Content: " more tail words arriving fast", Style: core.Style{Color: core.RGB(0x334455)}},
				},
				// Shrink case (held line rewritten shorter).
				{
					{Content: "Hello ", Style: core.Style{Color: core.RGB(0x112233)}},
					{Content: "short", Style: core.Style{Color: core.RGB(0x223344)}},
				},
			},
		},
		{
			name: "UnicodeJoinersEmojiMarksAndCJK",
			steps: [][]core.Span{
				{{Content: "cafe\u0301 ", Style: core.Style{Color: core.RGB(0x111111)}}},
				{
					{Content: "cafe\u0301 ", Style: core.Style{Color: core.RGB(0x111111)}},
					{Content: "👩\u200d🔬👍🏽❤️🇺🇸 中文a\u200db test", Style: core.Style{Color: core.RGB(0x222222)}},
				},
			},
		},
		{
			name:         "ReducedMotion",
			reduceMotion: true,
			steps: [][]core.Span{
				{{Content: "initial"}},
				{{Content: "initial"}, {Content: " second chunk fading uniformly"}},
			},
		},
		{
			name: "SingleLongASCIISpanAcrossDone",
			steps: [][]core.Span{
				{{Content: strings.Repeat("abcdefghij", 12)}},
				{{Content: strings.Repeat("abcdefghij", 12) + "newly-added-tail-chars"}},
			},
		},
	}

	for _, tc := range sequences {
		t.Run(tc.name, func(t *testing.T) {
			t0 := time.Unix(2000, 0)
			fGot, cGot, _ := newBenchFader(t, t0, tc.reduceMotion)
			fRef, cRef, _ := newBenchFader(t, t0, tc.reduceMotion)
			ftGot := &fadeText{}
			ftRef := &fadeText{}

			var retained []core.Span
			var retainedCopy []core.Span

			for stepIdx, in := range tc.steps {
				for tick := range 12 {
					if tick > 0 {
						cGot.Advance(35 * time.Millisecond)
						cRef.Advance(35 * time.Millisecond)
						fGot.now.Set(cGot.Now())
						fRef.now.Set(cRef.Now())
					}
					got := fGot.spans(ftGot, in)
					want := refFaderSpans(fRef, ftRef, in)
					assertSpansEqual(t, fmt.Sprintf("step=%d tick=%d", stepIdx, tick), got, want)
					if retained != nil {
						assertSpansEqual(t, "retained-immutability", retained, retainedCopy)
					}
					if len(got) > 1 {
						retained = got
						retainedCopy = append([]core.Span(nil), got...)
					}
				}
			}
		})
	}

	t.Run("SettledZeroAllocs", func(t *testing.T) {
		t0 := time.Unix(3000, 0)
		f, clock, _ := newBenchFader(t, t0, false)
		ft := &fadeText{}
		spans := makeBenchSpans(20, "all settled")
		f.grow(ft, spanUnits(spans))
		clock.Advance(2 * time.Second)
		f.now.Set(clock.Now())
		_ = f.spans(ft, spans)

		allocs := testing.AllocsPerRun(100, func() {
			_ = f.spans(ft, spans)
		})
		if allocs != 0 {
			t.Fatalf("settled fader.spans allocated %.1f allocs/run, want 0", allocs)
		}
	})
}
