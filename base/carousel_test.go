package base_test

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// startMac starts app on a Mac, whose views take the keyboard focus.
func startMac(t *testing.T, app func(cx *core.Scope) core.Node) *nsgotest.App {
	return nsgotest.Start(t, app, sliderDesktop)
}

// carouselSlides are slides of width points named "slide 0" on.
func carouselSlides(n int, width core.Points) []core.Node {
	var out []core.Node
	for i := range n {
		out = append(out, base.CarouselItem{TestID: "slide " + strconv.Itoa(i), Style: core.Style{Width: core.Pt(width), FlexShrink: core.NoShrink}})
	}
	return out
}

// TestCarouselKeepsTheSlideAsTheTrackTurns shows the same slide after its track turns right to left, whoever holds the index, with the arrows moving their way and the controls by slide.
func TestCarouselKeepsTheSlideAsTheTrackTurns(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		var rtl *core.Signal[bool]
		index, changes := 0, 0
		app := startMac(t, func(cx *core.Scope) core.Node {
			rtl = core.NewSignal(cx, false)
			shown := core.NewSignal(cx, 0)
			c := base.Carousel{TestID: "carousel", OnChange: func(i int) {
				index = i
				changes++
				shown.Set(i)
			}, Children: []core.Node{
				base.CarouselContent{TestID: "track", Style: core.Style{Height: core.Pt(50)}, Children: carouselSlides(5, 100)},
				base.CarouselPrevious{Label: "Previous", Style: core.Style{Height: core.Pt(30)}},
				base.CarouselNext{Label: "Next", Style: core.Style{Height: core.Pt(30)}},
			}}
			if controlled {
				c.Index = shown.Get
			}
			return core.View{StyleFunc: func() core.Style {
				s := core.Style{Width: core.Pt(200)}
				if rtl.Get() {
					s.LayoutDirection = core.DirectionRTL
				}
				return s
			}, Children: []core.Node{c}}
		})
		// at is where slide i starts in the viewport, from the reading start.
		at := func(i int) core.Points {
			x := app.Find("id:slide "+strconv.Itoa(i)).Frame.Origin.X - app.Find("id:track").Offset.X
			if rtl.GetUntracked() {
				return 200 - 100 - x
			}
			return x
		}
		expect := func(what string, want int, start core.Points) {
			t.Helper()
			app.Advance(time.Second)
			if index != want || at(want) != start {
				t.Fatalf("controlled %v, %s: slide %d with slide %d at %v, want %d at %v", controlled, what, index, want, at(want), want, start)
			}
		}
		app.Press("label:Next")
		app.Press("label:Next")
		expect("Next twice", 2, 0)
		changes = 0
		rtl.Set(true)
		app.Settle()
		expect("turned", 2, 0)
		if changes != 0 {
			t.Fatalf("turning the track reported %d changes", changes)
		}
		app.Focus("id:carousel")
		app.Key("right")
		expect("Right", 1, 0)
		app.Key("left")
		app.Key("left")
		expect("Left twice", 3, 0)
		if !app.Find("label:Next").Props.Disabled {
			t.Fatal("Next is enabled at the last stop")
		}
		app.Key("home")
		expect("Home", 0, 0)
		if !app.Find("label:Previous").Props.Disabled {
			t.Fatal("Previous is enabled on the first slide")
		}
		app.DragScroll("id:track", core.Point{X: app.Find("id:track").Offset.X - 100}, 0)
		expect("a swipe on", 1, 0)
		rtl.Set(false)
		app.Settle()
		expect("turned back", 1, 0)
	}
}

// TestCarouselLoopsRightToLeft goes around both ends of a mirrored loop onto the neighboring slide.
func TestCarouselLoopsRightToLeft(t *testing.T) {
	index := 0
	app := startMac(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(250), LayoutDirection: core.DirectionRTL}, Children: []core.Node{
			base.Carousel{Looping: true, OnChange: func(i int) { index = i }, Children: []core.Node{
				base.CarouselContent{TestID: "track", Style: core.Style{Height: core.Pt(50), Gap: 10}, Children: carouselSlides(4, 100)},
				base.CarouselPrevious{Label: "Previous", Style: core.Style{Height: core.Pt(30)}},
				base.CarouselNext{Label: "Next", Style: core.Style{Height: core.Pt(30)}},
			}},
		}}
	})
	expect := func(what string, want int) {
		t.Helper()
		app.Advance(time.Second)
		// Each slide shown rests at the right edge, the next one on its left.
		for ahead, from := range []core.Points{150, 40} {
			slide := app.Find("id:slide " + strconv.Itoa((want+ahead)%4))
			if x := slide.Frame.Origin.X + core.Points(slide.Animated.TranslateX) - app.Find("id:track").Offset.X; index != want || x != from {
				t.Fatalf("%s: slide %d, with %d ahead at %v; want slide %d and it at %v", what, index, ahead, x, want, from)
			}
		}
	}
	expect("start", 0)
	app.Press("label:Previous")
	expect("Previous around the start", 3)
	app.Press("label:Next")
	expect("Next around the end", 0)
	for i := 1; i <= 4; i++ {
		app.Press("label:Next")
		expect("Next", i%4)
	}
}

// TestCarouselCountsSlidesInTreeOrder gives a slide mounted between others the index of its place.
func TestCarouselCountsSlidesInTreeOrder(t *testing.T) {
	var inserted *core.Signal[bool]
	var index *core.Signal[int]
	app := startMac(t, func(cx *core.Scope) core.Node {
		inserted = core.NewSignal(cx, false)
		index = core.NewSignal(cx, 0)
		return core.View{Style: core.Style{Width: core.Pt(100), LayoutDirection: core.DirectionRTL}, Children: []core.Node{
			base.Carousel{Index: index.Get, OnChange: index.Set, Children: []core.Node{
				base.CarouselContent{TestID: "track", Style: core.Style{Height: core.Pt(50)}, Children: []core.Node{
					core.Each(func() []string {
						if inserted.Get() {
							return []string{"a", "b", "c"}
						}
						return []string{"a", "c"}
					}, func(s string) string { return s }, func(_ *core.Scope, item func() string, _ func() int) core.Node {
						return base.CarouselItem{TestID: item(), Style: core.Style{Width: core.Pt(100), FlexShrink: core.NoShrink}}
					}),
				}},
			}},
		}}
	})
	inserted.Set(true)
	app.Settle()
	for i, name := range []string{"a", "b", "c"} {
		index.Set(i)
		app.Advance(time.Second)
		if x := app.Find("id:"+name).Frame.Origin.X - app.Find("id:track").Offset.X; x != 0 {
			t.Errorf("index %d leaves %s at %v", i, name, x)
		}
	}
}

// TestCarouselLetsGoOfTheKeysAsAFocusedPartUnmounts leaves the arrows and Home to others once the focused control, pagination item or whole carousel is gone.
func TestCarouselLetsGoOfTheKeysAsAFocusedPartUnmounts(t *testing.T) {
	for _, part := range []string{"id:next", "id:dot", "id:carousel"} {
		t.Run(part, func(t *testing.T) {
			var parts, all *core.Signal[bool]
			changes, outside := 0, 0
			app := startMac(t, func(cx *core.Scope) core.Node {
				parts, all = core.NewSignal(cx, true), core.NewSignal(cx, true)
				for _, key := range []string{"right", "home"} {
					cx.OnKey(key, func() { outside++ })
				}
				return core.View{Style: core.Style{Width: core.Pt(100)}, Children: []core.Node{
					core.Show{When: all.Get, Then: func(*core.Scope) core.Node {
						return base.Carousel{TestID: "carousel", DefaultIndex: 1, OnChange: func(int) { changes++ }, Children: []core.Node{
							base.CarouselContent{Style: core.Style{Height: core.Pt(50)}, Children: carouselSlides(4, 100)},
							core.Show{When: parts.Get, Then: func(*core.Scope) core.Node {
								return core.Group([]core.Node{
									base.CarouselNext{Label: "Next", TestID: "next", Style: core.Style{Height: core.Pt(30)}},
									base.CarouselPagination{Children: []core.Node{base.CarouselPaginationItem{Index: 1, TestID: "dot", Style: core.Style{Height: core.Pt(10)}}}},
								})
							}},
						}}
					}},
				}}
			})
			app.Focus(part)
			app.Key("right")
			if changes != 1 || outside != 0 {
				t.Fatalf("focused: %d changes, %d keys outside; want the carousel's", changes, outside)
			}
			if part == "id:carousel" {
				all.Set(false)
			} else {
				parts.Set(false)
			}
			app.Advance(time.Second)
			app.Key("right")
			app.Key("home")
			if changes != 1 || outside != 2 {
				t.Fatalf("unmounted: %d changes, %d keys outside; want 1 and 2", changes, outside)
			}
		})
	}
}

// A looping carousel resized keeps its slide: the resize scrolls it at once, more than once as its parts are laid out, and none of those scrolls' ends is the user's.
func TestLoopingCarouselKeepsItsSlideAsItResizes(t *testing.T) {
	var width *core.Signal[core.Points]
	var root *core.Scope

	var changes []int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		root = cx
		width = core.NewSignal(cx, core.Points(300))
		size := func() core.Style { return core.Style{Width: core.Pt(width.Get()), Height: core.Pt(100)} }
		var items []core.Node
		for i := range 5 {
			items = append(items, base.CarouselItem{TestID: fmt.Sprint("slide", i), StyleFunc: func() core.Style {
				return size().Merge(core.Style{FlexShrink: core.NoShrink})
			}})
		}
		return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
			base.Carousel{Looping: true, DefaultIndex: 2, Label: "Photos", OnChange: func(i int) { changes = append(changes, i) }, Children: []core.Node{
				base.CarouselContent{TestID: "content", StyleFunc: size, Children: items},
			}}}}
	}, nsgotest.Size(400, 300))
	shows := func() int {
		content := app.FindMounted("id:content")
		for i := range 5 {
			s := app.FindMounted(fmt.Sprint("id:slide", i))
			if x := s.Frame.Origin.X + core.Points(s.Animated.TranslateX) - content.Offset.X; x > -1 && x < 1 {
				return i
			}
		}
		return -1
	}
	for _, w := range []core.Points{300, 220, 340} {
		root.Post(func() { width.Set(w) })
		app.Settle()
		app.Advance(time.Second)
		app.Settle()
		if index := shows(); index != 2 || len(changes) != 0 {
			t.Errorf("%v wide, slide %d shows and the app heard of %v, want slide 2 and nothing", w, index, changes)
		}
	}
}

// Resized slides and the scroll that keeps the one shown in place reach the platform in one batch, so no frame shows the new slides at the old offset.
func TestCarouselResizesInOneBatch(t *testing.T) {
	var trace bytes.Buffer
	var width *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		width = core.NewSignal(cx, core.Points(300))
		size := func() core.Style { return core.Style{Width: core.Pt(width.Get()), Height: core.Pt(100)} }
		var items []core.Node
		for range 4 {
			items = append(items, base.CarouselItem{StyleFunc: func() core.Style {
				return size().Merge(core.Style{FlexShrink: core.NoShrink})
			}})
		}
		return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
			base.Carousel{DefaultIndex: 2, Label: "Photos", Children: []core.Node{
				base.CarouselContent{TestID: "content", StyleFunc: size, Children: items},
			}}}}
	}, nsgotest.Size(400, 300), nsgotest.Trace(&trace))
	app.Settle()
	app.Advance(time.Second)
	if x := app.Find("id:content").Offset.X; x != 600 {
		t.Fatalf("slide 2 of 300 points rests at %v, want 600", x)
	}
	trace.Reset()
	app.Post(func() { width.Set(220) })
	app.Settle()
	if x := app.Find("id:content").Offset.X; x != 440 {
		t.Errorf("slide 2 of 220 points rests at %v, want 440", x)
	}
	if n := strings.Count(trace.String(), "── "); n != 1 {
		t.Errorf("the resize took %d batches, want 1\n%s", n, trace.String())
	}
}
