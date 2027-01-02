package diff

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// growingAnnotations shows a diff with an annotation of a height that changes, "grows", over one of a fixed height, "below".
func growingAnnotations(t *testing.T, opts ...nsgotest.Option) (app *nsgotest.App, root *core.Ref, height *core.Signal[core.Points]) {
	t.Helper()
	root = &core.Ref{}
	text := strings.Repeat("line\n", 12)
	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		height = core.NewSignal(cx, core.Points(40))
		return core.View{Ref: root, Style: core.Style{Width: core.Pt(400), Height: core.Pt(600)}, Children: []core.Node{DiffView{
			Unified:  true,
			OldValue: func() string { return text },
			NewValue: func() string { return "new\n" + text },
			Annotations: func() []Annotation {
				return []Annotation{{ID: "grows", Side: New, Line: 0}, {ID: "below", Side: New, Line: 1}}
			},
			RenderAnnotation: func(_ *core.Scope, a Annotation) core.Node {
				return core.View{TestID: a.ID, StyleFunc: func() core.Style {
					if a.ID == "grows" {
						return core.Style{Height: core.Pt(height.Get())}
					}
					return core.Style{Height: core.Pt(20)}
				}}
			},
		}}}
	}, opts...)
	app.Settle()
	return app, root, height
}

// shownTop is where v shows from the top of the window, layout animations included, with nothing scrolled.
func shownTop(v *nsgotest.View) (y core.Points) {
	for ; v != nil; v = v.Parent {
		y += v.ShownFrame.Origin.Y
	}
	return y
}

// TestAnnotationGrowthReachesThePlatformInOneBatch fails when the rows below an annotation follow it a commit later.
func TestAnnotationGrowthReachesThePlatformInOneBatch(t *testing.T) {
	var trace bytes.Buffer
	app, _, height := growingAnnotations(t, nsgotest.Trace(&trace))
	was := app.Find("id:below").Bounds().Origin.Y
	trace.Reset()
	app.Post(func() { height.Set(90) })
	app.Settle()
	if got := app.Find("id:below").Bounds().Origin.Y - was; got != 50 {
		t.Fatalf("the annotation below moved by %v, want 50", got)
	}
	if n := strings.Count(trace.String(), "── "); n != 1 {
		t.Errorf("the growth took %d batches, want 1\n%s", n, trace.String())
	}
}

// TestRowsMoveWithAnAnnotationUnderAnimateLayout fails when the rows below jump to their new place while the annotation still grows over it.
func TestRowsMoveWithAnAnnotationUnderAnimateLayout(t *testing.T) {
	app, root, height := growingAnnotations(t, nsgotest.ManualFrames())
	was := shownTop(app.Find("id:below"))
	app.Post(func() {
		root.AnimateLayout(core.LayoutEaseInEaseOutPreset)
		height.Set(90)
	})
	app.Settle()
	moving := false
	for range 100 {
		grown := app.Find("id:grows").ShownFrame.Size.Height - 40
		moved := shownTop(app.Find("id:below")) - was
		if d := moved - grown; d < -.01 || d > .01 {
			t.Fatalf("the annotation grew by %v while the one below moved by %v", grown, moved)
		}
		if grown == 50 {
			if !moving {
				t.Fatal("the growth did not animate")
			}
			return
		}
		moving = true
		app.Advance(16 * time.Millisecond)
	}
	t.Fatal("the growth did not end")
}
