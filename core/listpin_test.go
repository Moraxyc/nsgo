package core

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// animatedScroller is a platform scroll view for these tests. An animated ItemScrollTo eases from where the view is to its target over a number of frames, reporting each offset with every scroll it was sent counted as applied, as UIKit's setContentOffset:animated: and Android's and macOS's eased scrolls do; another one on the way starts again from where the view is.
//
// An ItemScrollBy on the way is carried along to the ease's target, as ItemScrollBy says, unless drops, when it moves only the offset of that moment, which the ease's next frame replaces, or cancels, when it stops the ease where it is. lags reports a frame of the ease before the platform applies the batch the core sent meanwhile, so the report predates the core's latest scrolls.
type animatedScroller struct {
	offset        Points
	from, to      Points
	frame, frames int
	curve         func(float64) float64
	gliding       bool
	drops         bool
	cancels       bool
	lags          bool
	applied       uint32
}

func (p *animatedScroller) apply(b *driver.MountBatch, id NodeID, limit Points) {
	clamp := func(y Points) Points { return min(max(y, 0), limit) }
	for _, it := range b.Items {
		if it.ID != id {
			continue
		}
		switch it.Kind {
		case driver.ItemScrollTo:
			p.applied++
			if it.Animated {
				p.from, p.to, p.frame, p.gliding = p.offset, clamp(it.Point.Y), 0, true
			} else {
				p.offset, p.gliding = clamp(it.Point.Y), false
			}
		case driver.ItemScrollBy:
			p.applied++
			p.offset += it.Point.Y
			switch {
			case !p.gliding || p.drops:
			case p.cancels:
				p.gliding = false
			default:
				p.from += it.Point.Y
				p.to += it.Point.Y
			}
		}
	}
}

// step moves an ease one frame and reports where it is.
func (p *animatedScroller) step(h *host, id NodeID) {
	p.frame++
	p.offset = p.from + (p.to-p.from)*Points(p.curve(float64(p.frame)/float64(p.frames)))
	if p.frame >= p.frames {
		p.offset, p.gliding = p.to, false
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: id, Point: Point{Y: p.offset}, Count: p.applied})
}

// An animated ScrollToIndexAt to a row hundreds of rows from the measured ones, all shorter than the estimate, ends with the row at viewPosition and the pin done, on platforms whose eases carry a scroll by along and on those whose eases do not: the rows measured on the way, above the viewport and in it, move the target while the platform eases to it (#2719).
func TestListAnimatedPinReachesAFarRow(t *testing.T) {
	const count, viewport = 846, 800
	height := func(i int) Points { return Points(42 + i*7%22) }
	easeOut := func(t float64) float64 { return 1 - (1-t)*(1-t)*(1-t) }
	easeInOut := func(t float64) float64 { return t * t * (3 - 2*t) }
	platforms := []struct {
		name     string
		scroller animatedScroller
	}{
		{"carries", animatedScroller{frames: 18, curve: easeOut}},
		{"drops", animatedScroller{frames: 18, curve: easeInOut, drops: true}},
		{"cancels", animatedScroller{frames: 18, curve: easeInOut, cancels: true}},
		{"lags", animatedScroller{frames: 18, curve: easeInOut, cancels: true, lags: true}},
	}
	for _, pl := range platforms {
		for _, tc := range []struct{ from, to int }{{74, 406}, {74, 845}, {600, 20}} {
			t.Run(fmt.Sprintf("%s/%d-%d", pl.name, tc.from, tc.to), func(t *testing.T) {
				ref := &Ref{}
				var frame *Signal[int]
				bound := map[int]int{}
				h := newHost(t, Size{Width: 400, Height: viewport}, func(cx *Scope) Node {
					frame = NewSignal(cx, 0)
					return List{Ref: ref, TestID: "list", Style: Style{FlexGrow: 1},
						Count: func() int { return count }, EstimatedSize: 64,
						Row: func(cx *Scope, r ListRow) Node {
							return View{StyleFunc: func() Style {
								// A row takes its size two frames after it binds, as text laid out again does, by which time a fast scroll has left it above the viewport.
								i, f := r.Index(), frame.Get()
								if _, ok := bound[i]; !ok {
									bound[i] = f
								}
								if f-bound[i] < 2 {
									return Style{Height: Pt(height(i) - 8)}
								}
								return Style{Height: Pt(height(i))}
							}}
						}}
				})
				h.commit()
				list := h.find("list")
				ln := list.list
				p := pl.scroller
				var sent []string
				run := func() {
					quiet := 0
					for range 2000 {
						h.advanceFrame()
						frame.Set(frame.Get() + 1)
						b := h.commit()
						for _, it := range b.Items {
							if it.ID == list.id && (it.Kind == driver.ItemScrollTo || it.Kind == driver.ItemScrollBy) {
								sent = append(sent, fmt.Sprintf("%v %v (animated %v) at %v", it.Kind, it.Point.Y, it.Animated, p.offset))
							}
						}
						lagged := p.lags && p.gliding
						if lagged {
							p.step(h, list.id)
						}
						p.apply(b, list.id, max(list.scroll.content.Height-viewport, 0))
						if len(b.Items) > 0 {
							h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: list.id, Point: Point{Y: p.offset}, Count: p.applied})
						}
						switch {
						case p.gliding:
							if !lagged {
								p.step(h, list.id)
							}
						case len(b.Items) > 0 || h.tree.Pacing():
							quiet = 0
						default:
							if quiet++; quiet == 10 {
								return
							}
						}
					}
					t.Fatal("the list never came to rest")
				}
				ref.ScrollToIndexAt(tc.from, 0, 0, false)
				run()
				sent = nil
				ref.ScrollToIndexAt(tc.to, 0.3, 0, true)
				run()
				want := 0.3 * (viewport - height(tc.to))
				if tc.to == count-1 {
					// The last row goes no further than the viewport's end.
					want = viewport - height(tc.to)
				}
				c := ln.byIndex[tc.to]
				if c == nil {
					t.Fatalf("row %d is not bound at rest, the platform at %v; scrolls sent:\n%s", tc.to, p.offset, strings.Join(sent, "\n"))
				}
				if got := c.node.frame.Origin.Y - p.offset; abs32(got-want) > 1 {
					t.Errorf("row %d is %v from the viewport's start, want %v; scrolls sent:\n%s", tc.to, got, want, strings.Join(sent, "\n"))
				}
				if ln.st.pin != nil {
					t.Errorf("at rest the pin %+v is still on", *ln.st.pin)
				}
			})
		}
	}
}

// Rapid animated ScrollToIndexAt commands while the platform is still easing
// through earlier offsets must not advance scrollTracker.offset ahead of the
// platform and recycle trailing rows that are still visible in the viewport (#2792).
func TestListAnimatedScrollKeepsVisibleTrailingCells(t *testing.T) {
	const (
		count    = 200
		rowSize  = 64
		viewport = 400
	)
	ref := &Ref{}
	h := newHost(t, Size{Width: 300, Height: viewport}, func(cx *Scope) Node {
		return List{
			Ref:           ref,
			TestID:        "list",
			Style:         Style{FlexGrow: 1},
			Count:         func() int { return count },
			EstimatedSize: rowSize,
			Row: func(cx *Scope, r ListRow) Node {
				return View{Style: Style{Height: Pt(rowSize)}}
			},
		}
	})
	h.commit()
	list := h.find("list")
	ln := list.list

	// Issue a first animated scroll far ahead, then a second one before the
	// platform reports applying the second scroll (as happens under key repeat).
	ref.ScrollToIndexAt(40, 0.5, 0, true)
	h.commit()
	if list.scroll.Offset.Y != 0 {
		t.Fatalf("animated ScrollToIndexAt jumped scroll.Offset to %v before platform scrolled", list.scroll.Offset.Y)
	}
	if list.scroll.settled() {
		t.Fatal("pending animated ScrollTo should keep scrollTracker unsettled")
	}

	// Platform applies scroll #1 and starts easing (now at Y=32). Meanwhile the
	// app issues scroll #2 to an even further row before the platform sees it.
	ref.ScrollToIndexAt(60, 0.5, 0, true)
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: list.id, Point: Point{Y: 32}, Count: 1})
	h.commit()

	if got := list.scroll.Offset.Y; got != 32 {
		t.Fatalf("scroll.Offset during lagging animated scroll = %v, want 32", got)
	}
	// Every row intersecting the actual viewport [32, 432] must still be bound.
	for i := 0; i <= 6; i++ {
		if ln.byIndex[i] == nil {
			t.Fatalf("visible trailing row %d was recycled while platform viewport is at Y=32", i)
		}
	}

	// An immediate (non-animated) scroll still updates offset right away.
	ref.ScrollToIndexAt(80, 0, 0, false)
	h.commit()
	if got, want := list.scroll.Offset.Y, Points(80*rowSize); got != want {
		t.Fatalf("non-animated ScrollToIndexAt offset = %v, want %v", got, want)
	}
}

// RevealIndex scrolls the least that shows a row whole, not at all while
// it does, and to the start of a row taller than the viewport.
func TestListRevealIndexScrollsTheLeast(t *testing.T) {
	const viewport = 400
	sizes := func(i int) Points {
		if i == 10 || i == 11 {
			return 1000
		}
		return 50
	}
	ref := &Ref{}
	h := newHost(t, Size{Width: 300, Height: viewport}, func(cx *Scope) Node {
		return List{
			Ref:           ref,
			TestID:        "list",
			Style:         Style{FlexGrow: 1},
			Count:         func() int { return 40 },
			EstimatedSize: 50,
			Row: func(cx *Scope, r ListRow) Node {
				return View{StyleFunc: func() Style { return Style{Height: Pt(sizes(r.Index()))} }}
			},
		}
	})
	h.commit()
	list := h.find("list")
	at := func(i int) Points {
		var y Points
		for j := range i {
			y += sizes(j)
		}
		return y
	}
	for _, c := range []struct {
		row  int
		want Points
	}{
		{3, 0},                  // whole already
		{9, at(10) - viewport},  // below: its end at the viewport's
		{10, at(10)},            // taller: its start
		{11, at(11)},            // the next taller one: its start
		{12, at(13) - viewport}, // below again: its end at the viewport's
		{11, at(11)},            // above, taller: its start
		{2, at(2)},              // above: its start at the viewport's
	} {
		ref.RevealIndex(c.row, false)
		h.commit()
		if got := list.scroll.Offset.Y; got != c.want {
			t.Fatalf("RevealIndex(%d): offset %v, want %v", c.row, got, c.want)
		}
	}
}

// An animated upward ScrollToIndexAt to an already-visible row must keep its
// anchoring ItemScrollBy when unmeasured rows enter the top overscan and grow
// taller than EstimatedSize, so the viewport never jumps upward and then eases
// back downward.
func TestListAnimatedPinAnchorsWhenOverscanRowsGrow(t *testing.T) {
	const count, viewport = 100, Points(600)
	// Recent messages are ~120pt; older messages just above the initial
	// overscan are taller (260pt, e.g. images/long replies) than EstimatedSize.
	height := func(i int) Points {
		if i < count-27 {
			return 260
		}
		return 48
	}
	easeOut := func(t float64) float64 { return 1 - (1-t)*(1-t)*(1-t) }
	ref := &Ref{}
	h := newHost(t, Size{Width: 400, Height: viewport}, func(cx *Scope) Node {
		return List{
			Ref:                            ref,
			TestID:                         "list",
			Alignment:                      ListAlignEnd,
			MaintainVisibleContentPosition: &VisibleContentPosition{},
			OnLoadMoreAtStart:              func() {},
			Style:                          Style{FlexGrow: 1},
			Count:                          func() int { return count },
			EstimatedSize:                  56,
			Row: func(cx *Scope, r ListRow) Node {
				return View{Style: Style{Height: Pt(height(r.Index()))}}
			},
		}
	})
	h.commit()
	list := h.find("list")
	ln := list.list
	p := animatedScroller{frames: 18, curve: easeOut}

	// Start at the bottom so bottom rows and top overscan are measured while
	// earlier rows remain unmeasured at EstimatedSize (56pt < 260pt).
	ref.ScrollToEnd(false)
	for range 20 {
		b := h.commit()
		p.apply(b, list.id, max(list.scroll.content.Height-viewport, 0))
		if len(b.Items) > 0 {
			h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: list.id, Point: Point{Y: p.offset}, Count: p.applied})
		}
		if !p.gliding && ln.st.pin == nil && len(ln.waiting) == 0 && len(b.Items) == 0 {
			break
		}
	}

	// Pick the top-most visible row and animate it to 0.4 so the upward scroll
	// pulls unmeasured rows into the top overscan window.
	target := count - 12
	prevScreenY := ln.st.itemAt(target) - p.offset
	wantScreenY := Points(0.4) * (viewport - height(target))
	if prevScreenY >= wantScreenY-10 {
		t.Fatalf("setup: target screenY = %v, expected near top (< %v)", prevScreenY, wantScreenY)
	}

	ref.ScrollToIndexAt(target, 0.4, 0, true)
	sawAnchorBy := false
	for range 200 {
		h.advanceFrame()
		b := h.commit()
		for _, it := range b.Items {
			if it.ID == list.id && it.Kind == driver.ItemScrollBy && it.Point.Y > 0 {
				sawAnchorBy = true
			}
		}
		p.apply(b, list.id, max(list.scroll.content.Height-viewport, 0))
		if len(b.Items) > 0 {
			h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: list.id, Point: Point{Y: p.offset}, Count: p.applied})
		}
		if p.gliding {
			p.step(h, list.id)
		}
		screenY := ln.st.itemAt(target) - p.offset
		if screenY < prevScreenY-1 {
			t.Fatalf("viewport shook/reversed during upward pin ease: target screenY went from %v down to %v (want monotonic rise toward %v)", prevScreenY, screenY, wantScreenY)
		}
		if screenY > wantScreenY+2 {
			t.Fatalf("viewport overshot target during upward pin ease: target screenY = %v > want %v", screenY, wantScreenY)
		}
		prevScreenY = screenY
		if !p.gliding && ln.st.pin == nil && len(b.Items) == 0 {
			break
		}
	}
	if !sawAnchorBy {
		t.Fatal("expected unmeasured overscan rows growing above viewport to emit ItemScrollBy")
	}
	if diff := abs32(prevScreenY - wantScreenY); diff > 2 {
		t.Fatalf("final target screenY = %v, want %v", prevScreenY, wantScreenY)
	}
}

func TestListItemRangeReportsMountedAndRecycledRows(t *testing.T) {
	ref := &Ref{}
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		return List{
			Ref:           ref,
			TestID:        "list",
			Style:         Style{FlexGrow: 1},
			Count:         func() int { return 50 },
			EstimatedSize: 50,
			Row: func(cx *Scope, r ListRow) Node {
				return View{Style: Style{Height: Pt(60)}}
			},
		}
	})
	h.commit()

	// Row 0 is mounted and measured at 60pt.
	start, size, ok := ref.ListItemRange(0)
	if !ok || start != 0 || size != 60 {
		t.Fatalf("ListItemRange(0) = (%v, %v, %v), want (0, 60, true)", start, size, ok)
	}
	// Row 49 is recycled/unmounted far below the viewport, still reported cleanly.
	start49, size49, ok49 := ref.ListItemRange(49)
	if !ok49 || start49 <= 0 || size49 != 50 {
		t.Fatalf("ListItemRange(49) = (%v, %v, %v), want (>0, 50, true)", start49, size49, ok49)
	}
	if _, _, ok := ref.ListItemRange(-1); ok {
		t.Fatal("ListItemRange(-1) = true, want false")
	}
	if _, _, ok := ref.ListItemRange(50); ok {
		t.Fatal("ListItemRange(50) = true, want false")
	}
}
