package diff

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A recycled cell shows another file from its left, while an edit of the
// open file leaves the reader where they are.
func TestSetSidewaysOffset(t *testing.T) {
	for name, unified := range map[string]bool{"split": false, "unified": true} {
		t.Run(name, func(t *testing.T) {
			ref := &Ref{}
			if ref.SetSidewaysOffset(10); ref.SidewaysOffset() != 0 {
				t.Fatal("a Ref of no view is scrolled")
			}
			long := func(word string) string { return word + strings.Repeat(" "+word, 200) + "\n" }
			var text *core.Signal[string]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				text = core.NewSignal(cx, long("new"))
				return DiffView{Ref: ref, OldValue: func() string { return long("old") }, NewValue: text.Get, Unified: unified,
					Style: core.Style{Width: core.Pt(600), Height: core.Pt(300)}}
			}, nsgotest.Size(600, 400))
			app.Settle()
			check := func(want core.Points) {
				t.Helper()
				sides := app.Query("id:diff-rows")
				if n := map[bool]int{false: 2, true: 1}[unified]; len(sides) != n {
					t.Fatalf("%d sides, want %d", len(sides), n)
				}
				for _, rows := range sides {
					if x := rows.Parent.Offset.X; x != want {
						t.Fatalf("a side is at %v, want %v", x, want)
					}
				}
				// The layout rounds the lines' width to whole pixels.
				if x := ref.SidewaysOffset(); x < want-0.5 || x > want+0.5 {
					t.Fatalf("SidewaysOffset is %v, want %v", x, want)
				}
			}
			show := func(s string, then func()) {
				app.Post(func() { text.Set(s); then() })
				app.Settle()
			}

			app.Scroll("id:diff-rows >> nth=0", 200)
			app.Settle()
			check(200)
			show(long("edited"), func() {})
			check(200)
			show(long("other"), func() { ref.SetSidewaysOffset(0) })
			check(0)
			app.Scroll("id:diff-rows >> nth=0", 90)
			app.Settle()
			check(90)

			app.Post(func() { ref.SetSidewaysOffset(120) })
			app.Settle()
			check(120)
			app.Post(func() { ref.SetSidewaysOffset(-5) })
			app.Settle()
			check(0)
			app.Post(func() { ref.SetSidewaysOffset(1e6) })
			app.Settle()
			rows := app.Query("id:diff-rows")[0]
			check(rows.Bounds().Size.Width - rows.Parent.Bounds().Size.Width)
		})
	}
}

// Wrapped lines have no way to go sideways.
func TestSetSidewaysOffsetWhileWrapped(t *testing.T) {
	d := startWrapDiff(t, false, false)
	d.set(true, false)
	d.app.Post(func() { d.ref.SetSidewaysOffset(50) })
	d.app.Settle()
	if x := d.ref.SidewaysOffset(); x != 0 {
		t.Fatalf("wrapped lines are at %v, want 0", x)
	}
	d.set(false, false)
	d.app.WaitUntil(time.Second, func() bool { return d.app.Query("id:diff-rows")[0].Parent.Offset.X == 0 })
}
