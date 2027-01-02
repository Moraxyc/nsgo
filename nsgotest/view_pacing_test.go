package nsgotest

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func pacedEachScrollView(count int, scrollRef *core.Ref, built map[int]bool) func(*core.Scope) core.Node {
	items := make([]int, count)
	for i := range items {
		items[i] = i
	}
	return func(*core.Scope) core.Node {
		return core.Scroll{
			TestID: "scroll",
			Ref:    scrollRef,
			Style:  core.Style{Height: core.Pt(300)},
			Children: []core.Node{
				core.Each(func() []int { return items }, func(i int) int { return i }, func(_ *core.Scope, item func() int, _ func() int) core.Node {
					i := item()
					built[i] = true
					id := strconv.Itoa(i)
					return core.View{
						TestID: "row-" + id,
						Style:  core.Style{Height: core.Pt(30), FlexShrink: core.NoShrink},
						Children: []core.Node{
							core.Text{Content: "Row " + id},
						},
					}
				}),
			},
		}
	}
}

func TestViewPacingKeepsDistantEachRowsLazyAndCulled(t *testing.T) {
	const count = 200

	t.Run("default disables view pacing", func(t *testing.T) {
		built := map[int]bool{}
		app := Start(t, pacedEachScrollView(count, nil, built), Size(390, 300))
		if len(built) != count {
			t.Fatalf("default Start built %d rows, want all %d", len(built), count)
		}
		if len(app.QueryMounted("id:row-199")) == 0 {
			t.Fatal("default Start did not mount id:row-199 at mount")
		}
	})

	t.Run("ViewPacing keeps distant rows lazy and culls scrolled-out rows", func(t *testing.T) {
		built := map[int]bool{}
		var scrollRef core.Ref
		app := Start(t, pacedEachScrollView(count, &scrollRef, built), Size(390, 300), ViewPacing())
		if len(built) == 0 || len(built) >= 50 {
			t.Fatalf("ViewPacing built %d rows at mount, want between 1 and 49", len(built))
		}
		if len(app.QueryMounted("id:row-0")) == 0 {
			t.Fatal("ViewPacing did not mount id:row-0 at mount")
		}
		if len(app.QueryMounted("id:row-199")) != 0 {
			t.Fatal("ViewPacing mounted id:row-199 before scrolling")
		}
		app.Post(func() { scrollRef.ScrollTo(core.Point{Y: (count - 1) * 30}, false) })
		app.Settle()
		if !built[count-1] {
			t.Fatal("ViewPacing did not build row-199 after scrolling to bottom")
		}
		if len(app.QueryMounted("id:row-199")) == 0 {
			t.Fatal("ViewPacing did not mount id:row-199 after scrolling to bottom")
		}
		if len(app.QueryMounted("id:row-0")) != 0 {
			t.Fatal("ViewPacing kept id:row-0 mounted after scrolling to bottom")
		}
	})
}

func TestViewPacingAppliesToOpenedDesktopWindows(t *testing.T) {
	const count = 200
	built := map[int]bool{}
	var scrollRef core.Ref
	app := StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(pacedEachScrollView(count, &scrollRef, built))
	}, Size(390, 300), Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), ViewPacing())
	if len(built) == 0 || len(built) >= 50 {
		t.Fatalf("desktop StartApp with ViewPacing built %d rows at mount, want between 1 and 49", len(built))
	}
	if len(app.QueryMounted("id:row-0")) == 0 {
		t.Fatal("desktop StartApp with ViewPacing did not mount id:row-0 at mount")
	}
	if len(app.QueryMounted("id:row-199")) != 0 {
		t.Fatal("desktop StartApp with ViewPacing mounted id:row-199 before scrolling")
	}
	app.Post(func() { scrollRef.ScrollTo(core.Point{Y: (count - 1) * 30}, false) })
	app.Settle()
	if !built[count-1] || len(app.QueryMounted("id:row-199")) == 0 {
		t.Fatal("desktop StartApp with ViewPacing did not build and mount id:row-199 after scrolling")
	}
	if len(app.QueryMounted("id:row-0")) != 0 {
		t.Fatal("desktop StartApp with ViewPacing kept id:row-0 mounted after scrolling")
	}
}

type viewPacingSkipTB struct {
	testing.TB
	skipped string
}

func (s *viewPacingSkipTB) Helper() {}

func (s *viewPacingSkipTB) Skip(args ...any) {
	s.skipped = fmt.Sprint(args...)
	runtime.Goexit()
}

func (s *viewPacingSkipTB) Skipf(format string, args ...any) {
	s.skipped = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func TestViewPacingSkipsOnTarget(t *testing.T) {
	t.Setenv("NSGO_TEST_TARGET", "macos")
	capTB := &viewPacingSkipTB{TB: t}
	ran := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		Start(capTB, func(*core.Scope) core.Node {
			ran = true
			return core.View{}
		}, ViewPacing())
	}()
	<-done
	if ran {
		t.Fatal("ViewPacing started the app under NSGO_TEST_TARGET")
	}
	if !strings.Contains(capTB.skipped, "ViewPacing") || !strings.Contains(capTB.skipped, "headless only") {
		t.Fatalf("ViewPacing target skip = %q, want mention of ViewPacing and headless only", capTB.skipped)
	}
}

func TestViewPacingRevealAndFocusDistantKeyedRow(t *testing.T) {
	const count = 200
	items := make([]int, count)
	for i := range items {
		items[i] = i
	}
	builtA, builtB := map[int]bool{}, map[int]bool{}
	var secARef, secBRef core.Ref
	app := Start(t, func(*core.Scope) core.Node {
		return core.Scroll{
			TestID: "scroll",
			Style:  core.Style{Height: core.Pt(300)},
			Children: []core.Node{
				core.View{
					Ref:    &secARef,
					TestID: "secA",
					Children: []core.Node{
						core.Each(func() []int { return items }, func(i int) int { return i }, func(_ *core.Scope, item func() int, _ func() int) core.Node {
							i := item()
							builtA[i] = true
							return core.View{
								TestID:    "secA-row-" + strconv.Itoa(i),
								Focusable: func() bool { return true },
								Style:     core.Style{Height: core.Pt(44), Margin: core.Edges{Top: 6}, FlexShrink: core.NoShrink},
								Children:  []core.Node{core.Text{Content: "A " + strconv.Itoa(i)}},
							}
						}),
					},
				},
				core.View{
					Ref:    &secBRef,
					TestID: "secB",
					Children: []core.Node{
						core.Each(func() []int { return items }, func(i int) int { return i }, func(_ *core.Scope, item func() int, _ func() int) core.Node {
							i := item()
							builtB[i] = true
							return core.View{
								TestID:    "secB-row-" + strconv.Itoa(i),
								Focusable: func() bool { return true },
								Style:     core.Style{Height: core.Pt(44), Margin: core.Edges{Top: 6}, FlexShrink: core.NoShrink},
								Children:  []core.Node{core.Text{Content: "B " + strconv.Itoa(i)}},
							}
						}),
					},
				},
			},
		}
	}, Size(390, 300), Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), ViewPacing())

	if builtA[150] || builtB[150] {
		t.Fatalf("distant rows were built eagerly at mount (A150=%v, B150=%v)", builtA[150], builtB[150])
	}

	app.Post(func() {
		secBRef.RevealKey(150, core.RevealOptions{Vertical: core.ScrollAlignCenter})
		secBRef.FocusKey(150)
	})
	app.Settle()

	if !builtB[150] {
		t.Fatal("secB row 150 was not built by RevealKey/FocusKey")
	}
	if builtA[150] || builtB[80] {
		t.Fatalf("unrelated distant rows were built (A150=%v, B80=%v)", builtA[150], builtB[80])
	}
	row := app.FindMounted("id:secB-row-150")
	if !row.Focused {
		t.Fatal("secB-row-150 did not receive focus")
	}
	scrollBounds := app.FindMounted("id:scroll").Bounds()
	rowBounds := row.Bounds()
	if rowBounds.Origin.Y < scrollBounds.Origin.Y || rowBounds.Origin.Y+rowBounds.Size.Height > scrollBounds.Origin.Y+scrollBounds.Size.Height {
		t.Fatalf("secB-row-150 bounds %+v lie outside scroll viewport %+v", rowBounds, scrollBounds)
	}
}
