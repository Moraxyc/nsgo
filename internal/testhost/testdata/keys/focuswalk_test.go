package keys_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// walk records the stops the focus came to, in order.
type walk struct {
	mu    sync.Mutex
	stops []string
}

func (w *walk) came(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stops = append(w.stops, id)
}

func (w *walk) seen() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.stops)
}

func (w *walk) want(t *testing.T, want []string) {
	t.Helper()
	if got := w.seen(); !slices.Equal(got, want) {
		t.Errorf("the focus came to\n%s\nwant\n%s", strings.Join(got, " "), strings.Join(want, " "))
	}
}

func rowIDs(from, to int) []string {
	var ids []string
	for i := from; i <= to; i++ {
		ids = append(ids, fmt.Sprint("row-", i))
	}
	return ids
}

// Focus reaches the last of 81 buttons with their focus rings through every one before it (#5176).
func TestFocusWalksEveryStopOfALongList(t *testing.T) {
	w := new(walk)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		rows := make([]core.Node, 0, 81)
		for i := range 81 {
			id := fmt.Sprint("row-", i)
			rows = append(rows, ui.Button{Text: id, TestID: id, OnPress: func() {}, OnFocusIn: func() { w.came(id) }})
		}
		return core.Scroll{Style: core.Style{Height: core.Pt(400)}, Children: rows}
	}, desktopEnv)
	start := time.Now()
	app.Focus("id:row-80")
	t.Logf("Focus took %v", time.Since(start).Round(time.Millisecond))
	if !app.Find("id:row-80").Focused {
		t.Error("the last row has no focus")
	}
	w.want(t, rowIDs(0, 80))
}

// Focus walks through every row of a lazy list up to the last one mounted, again from there as the list scrolls to the focus where the platform does, so rows mount and are recycled around the walk.
func TestFocusWalksALazyList(t *testing.T) {
	w := new(walk)
	size := core.Style{Width: core.Pt(180), Height: core.Pt(15)}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.List{Style: core.Style{Height: core.Pt(200)}, Count: func() int { return 200 }, EstimatedSize: 30,
			Row: func(_ *core.Scope, row core.ListRow) core.Node {
				field := func() string { return fmt.Sprint("field-", row.Index()) }
				button := func() string { return fmt.Sprint("row-", row.Index()) }
				return core.View{Children: []core.Node{
					core.Input{Style: size, OnFocus: func() { w.came(field()) }},
					core.View{TestIDFunc: button, Style: size, OnPress: func(core.PressEvent) {}, OnFocus: func() { w.came(button()) }},
				}}
			}}
	}, desktopEnv)
	last := -1
	for range 4 {
		next := last
		for i := last + 1; app.Exists(fmt.Sprint("id:row-", i)); i++ {
			next = i
		}
		if next == last {
			break
		}
		last = next
		app.Focus(fmt.Sprint("id:row-", last))
		if !app.Find(fmt.Sprint("id:row-", last)).Focused {
			t.Fatalf("row %d has no focus", last)
		}
	}
	t.Logf("walked to row %d", last)
	var want []string
	for i := range last + 1 {
		want = append(want, fmt.Sprint("field-", i), fmt.Sprint("row-", i))
	}
	w.want(t, want)
}

// A stop that hands the focus on, leaves the walk going on from where it went.
func TestFocusWalksPastAStopThatHandsTheFocusOn(t *testing.T) {
	s := new(stops)
	w := new(walk)
	var to core.Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		stop := func(id string) core.View {
			v := s.view(id)
			v.OnFocus = func() { w.came(id) }
			return v
		}
		hands, takes := stop("hands"), stop("takes")
		hands.OnFocus = func() { w.came("hands"); to.Focus() }
		takes.Ref = &to
		return core.View{Children: []core.Node{stop("a"), hands, stop("skipped"), takes, stop("b"), stop("last")}}
	}, nsgotest.Size(300, 300), desktopEnv)
	app.Focus("id:last")
	w.want(t, []string{"a", "hands", "takes", "b", "last"})
	if !app.Find("id:last").Focused {
		t.Error("the last stop has no focus")
	}
}
