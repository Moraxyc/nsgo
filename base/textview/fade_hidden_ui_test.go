package textview_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTextViewCoveredTextShowsWholeWhenShownAgain(t *testing.T) {
	var md *core.Signal[string]
	var routes *core.Signal[[]string]
	env := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 40, Bottom: 20}, HeaderHeight: 44, LargeHeaderHeight: 96}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		md = core.NewSignal(cx, "Hello")
		routes = core.NewSignalFunc(cx, []string{"Chat"}, nil)
		return core.Stack{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Each(routes.Get, func(r string) string { return r }, func(cx *core.Scope, r func() string, _ func() int) core.Node {
				name := r()
				var children []core.Node
				if name == "Chat" {
					children = []core.Node{textview.TextView{MarkdownFunc: md.Get, FadeIn: 300 * time.Millisecond,
						Styles: textview.Styles{textview.PartParagraph: {Color: core.RGB(0x112233)}}}}
				}
				return core.Screen{Title: name, TestID: "screen-" + name, HeaderHidden: true, Children: children}
			}),
		}}
	}, nsgotest.Environment(env), nsgotest.Size(390, 844))
	app.Advance(50 * time.Millisecond)

	md.Set("Hello world")
	app.Advance(20 * time.Millisecond)
	if v := app.Find("text:Hello world"); len(v.Spans) < 2 {
		t.Fatalf("visible text did not fade in: %v", alphas(v))
	}

	routes.Set([]string{"Chat", "Settings"})
	app.Advance(20 * time.Millisecond)
	if vs := app.QueryMounted("text:Hello world"); len(vs) != 1 {
		t.Fatalf("covered text matches = %d, want 1", len(vs))
	} else if len(vs[0].Spans) != 1 || vs[0].Spans[0].Style.Color != core.RGB(0x112233) {
		t.Fatalf("fade did not end when its page was covered: %v", alphas(vs[0]))
	}
	md.Set("Hello world hidden")
	app.Advance(20 * time.Millisecond)
	if vs := app.QueryMounted("text:Hello world hidden"); len(vs) != 1 {
		t.Fatalf("covered text matches = %d, want 1", len(vs))
	} else if a := alphas(vs[0]); a["Hello world hidden"] != 0xff {
		t.Errorf("text that arrived hidden faded: %v", a)
	}

	routes.Set([]string{"Chat"})
	app.Advance(20 * time.Millisecond)
	v := app.Find("text:Hello world hidden")
	if len(v.Spans) != 1 || v.Spans[0].Style.Color != core.RGB(0x112233) {
		t.Fatalf("fade did not end when its page was covered: %v", alphas(v))
	}

	md.Set("Hello world hidden more")
	app.Advance(20 * time.Millisecond)
	v = app.Find("text:Hello world hidden more")
	if len(v.Spans) < 2 {
		t.Fatalf("new text after showing did not fade: %v", alphas(v))
	}
	if last := v.Spans[len(v.Spans)-1]; last.Style.Color&0xff == 0xff {
		t.Errorf("latest characters show whole before their turn: %v", alphas(v))
	}
	app.Advance(time.Second)
	if v := app.Find("text:Hello world hidden more"); len(v.Spans) != 1 || v.Spans[0].Style.Color != core.RGB(0x112233) {
		t.Errorf("the new fade did not end: %v", alphas(v))
	}
}

func TestTextViewDisplayNoneTextShowsWholeWhenShownAgain(t *testing.T) {
	var md *core.Signal[string]
	var hidden *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		md = core.NewSignal(cx, "Hello")
		hidden = core.NewSignal(cx, false)
		return core.View{
			StyleFunc: func() core.Style {
				if hidden.Get() {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{}
			},
			Children: []core.Node{
				textview.TextView{MarkdownFunc: md.Get, FadeIn: 300 * time.Millisecond,
					Styles: textview.Styles{textview.PartParagraph: {Color: core.RGB(0x112233)}}},
			},
		}
	})
	app.Advance(50 * time.Millisecond)

	hidden.Set(true)
	app.Advance(20 * time.Millisecond)
	md.Set("Hello hidden")
	app.Advance(20 * time.Millisecond)
	hidden.Set(false)
	app.Advance(20 * time.Millisecond)
	v := app.Find("text:Hello hidden")
	if len(v.Spans) != 1 || v.Spans[0].Style.Color != core.RGB(0x112233) {
		t.Fatalf("text that arrived under DisplayNone faded: %v", alphas(v))
	}

	md.Set("Hello hidden more")
	app.Advance(20 * time.Millisecond)
	v = app.Find("text:Hello hidden more")
	if len(v.Spans) < 2 {
		t.Fatalf("new text after showing did not fade: %v", alphas(v))
	}
	if last := v.Spans[len(v.Spans)-1]; last.Style.Color&0xff == 0xff {
		t.Errorf("latest characters show whole before their turn: %v", alphas(v))
	}
	app.Advance(time.Second)
	if v := app.Find("text:Hello hidden more"); len(v.Spans) != 1 || v.Spans[0].Style.Color != core.RGB(0x112233) {
		t.Errorf("the new fade did not end: %v", alphas(v))
	}
}
