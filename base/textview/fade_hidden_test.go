package textview

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

type frameHost struct {
	root     *core.Scope
	tree     *core.Tree
	clock    *core.ManualClock
	requests int
	wanted   bool
}

func newFrameHost(t *testing.T, env core.Environment, app func(*core.Scope) core.Node) *frameHost {
	t.Helper()
	h := &frameHost{clock: core.NewManualClock(time.Unix(0, 0))}
	h.root = core.NewRoot(core.RootOptions{
		Clock: h.clock,
		Post:  func(fn func()) { fn() },
		RequestFrame: func() {
			h.requests++
			h.wanted = true
		},
		Report: func(err error) { t.Errorf("app error: %v", err) },
	})
	t.Cleanup(h.root.Dispose)
	h.tree = core.NewTree(h.root, core.ApproxTextEngine{})
	h.tree.Resize(core.Size{Width: 390, Height: 844}, core.Geometry{})
	if env.OS != "" || env.HeaderHeight != 0 {
		h.tree.SetEnvironment(env)
	}
	h.tree.Mount(app)
	h.tree.Commit()
	return h
}

func (h *frameHost) frame() {
	if !h.wanted {
		return
	}
	h.wanted = false
	h.root.RunFrame()
}

func TestFaderSkipsFramesWhileHidden(t *testing.T) {
	var hidden *core.Signal[bool]
	var ref core.Ref
	h := newFrameHost(t, core.Environment{}, func(cx *core.Scope) core.Node {
		hidden = core.NewSignal(cx, false)
		return core.View{
			Ref: &ref,
			StyleFunc: func() core.Style {
				if hidden.Get() {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{}
			},
		}
	})
	f := newFader(h.root, 300*time.Millisecond, &ref)
	f.settled = true
	ft := &fadeText{}
	spans := func(s string) []core.Span {
		return []core.Span{{Content: s, Style: core.Style{Color: core.RGB(0x112233)}}}
	}

	hidden.Set(true)
	h.tree.Commit()
	if ref.Displayed() {
		t.Fatal("hidden view reports Displayed")
	}
	got := f.spans(ft, spans("hidden"))
	if h.requests != 0 {
		t.Fatalf("hidden view requested %d frames, want 0", h.requests)
	}
	if ft.done != ft.units || len(got) != 1 || got[0].Style.Opacity.Value() != 1 {
		t.Fatalf("text that arrived hidden faded: done=%d units=%d spans=%v", ft.done, ft.units, got)
	}

	hidden.Set(false)
	h.tree.Commit()
	got = f.spans(ft, spans("hidden more"))
	if h.requests == 0 || !h.wanted {
		t.Fatal("new text on a shown view requested no frame")
	}
	if len(got) < 2 || ft.done == ft.units {
		t.Fatalf("new text on a shown view did not fade: done=%d units=%d spans=%v", ft.done, ft.units, got)
	}
	h.clock.Advance(50 * time.Millisecond)
	h.frame()
	if ft.done == ft.units {
		t.Fatalf("fade finished before the frame time advanced enough: done=%d units=%d", ft.done, ft.units)
	}

	hidden.Set(true)
	h.tree.Commit()
	h.requests = 0
	got = f.spans(ft, spans("hidden more while hidden"))
	if h.requests != 0 {
		t.Fatalf("hidden view requested %d frames as its text grew, want 0", h.requests)
	}
	if ft.done != ft.units || len(got) != 1 || got[0].Style.Opacity.Value() != 1 {
		t.Fatalf("fade did not end when hidden: done=%d units=%d spans=%v", ft.done, ft.units, got)
	}
	h.frame()
	if h.requests != 0 {
		t.Fatalf("pending frame requested %d more frames while hidden, want 0", h.requests)
	}
	if f.running {
		t.Fatal("fader still running after its view hid")
	}
}

func TestTextViewHiddenRequestsNoFrames(t *testing.T) {
	var md *core.Signal[string]
	var hidden *core.Signal[bool]
	h := newFrameHost(t, core.Environment{}, func(cx *core.Scope) core.Node {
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
				TextView{MarkdownFunc: md.Get, FadeIn: 300 * time.Millisecond,
					Styles: Styles{PartParagraph: {Color: core.RGB(0x112233)}}},
			},
		}
	})
	h.clock.Advance(0)
	h.tree.Commit()
	hidden.Set(true)
	h.tree.Commit()
	h.requests = 0
	md.Set("Hello hidden")
	h.tree.Commit()
	if h.requests != 0 {
		t.Fatalf("TextView under DisplayNone requested %d frames as its text grew, want 0", h.requests)
	}
	hidden.Set(false)
	h.tree.Commit()
	if h.requests != 0 {
		t.Fatalf("TextView requested %d frames to show text that arrived hidden, want 0", h.requests)
	}
	md.Set("Hello hidden more")
	h.tree.Commit()
	if h.requests == 0 || !h.wanted {
		t.Fatal("TextView did not fade text added after it showed again")
	}
}

func TestTextViewCoveredRequestsNoFrames(t *testing.T) {
	var md *core.Signal[string]
	var routes *core.Signal[[]string]
	phone := core.Environment{OS: core.OSIOS, SafeArea: core.Edges{Top: 40, Bottom: 20}, HeaderHeight: 44, LargeHeaderHeight: 96}
	h := newFrameHost(t, phone, func(cx *core.Scope) core.Node {
		md = core.NewSignal(cx, "Hello")
		routes = core.NewSignalFunc(cx, []string{"Chat"}, nil)
		return core.Stack{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Each(routes.Get, func(r string) string { return r }, func(cx *core.Scope, r func() string, _ func() int) core.Node {
				name := r()
				var children []core.Node
				if name == "Chat" {
					children = []core.Node{
						TextView{MarkdownFunc: md.Get, FadeIn: 300 * time.Millisecond,
							Styles: Styles{PartParagraph: {Color: core.RGB(0x112233)}}},
					}
				}
				return core.Screen{Title: name, TestID: "screen-" + name, Children: children}
			}),
		}}
	})
	h.clock.Advance(0)
	h.tree.Commit()
	md.Set("Hello warm")
	h.tree.Commit()
	if h.requests == 0 || !h.wanted {
		t.Fatal("TextView did not start a fade before its page was covered")
	}
	routes.Set([]string{"Chat", "Settings"})
	h.tree.Commit()
	h.requests = 0
	md.Set("Hello hidden")
	h.tree.Commit()
	if h.requests != 0 {
		t.Fatalf("TextView on a covered page requested %d frames as its text grew, want 0", h.requests)
	}
	h.frame()
	if h.requests != 0 {
		t.Fatalf("covered TextView requested %d more frames after its pending frame, want 0", h.requests)
	}
	h.requests = 0
	routes.Set([]string{"Chat"})
	h.tree.Commit()
	if h.requests != 0 {
		t.Fatalf("TextView requested %d frames to show text that arrived on a covered page, want 0", h.requests)
	}
	md.Set("Hello hidden more")
	h.tree.Commit()
	if h.requests == 0 || !h.wanted {
		t.Fatal("TextView did not fade text added after its page showed again")
	}
}
