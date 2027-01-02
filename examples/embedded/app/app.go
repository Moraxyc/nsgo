// Package app is an NSGo app made to be embedded: it greets the user its
// host names in its launch parameters, shows the host's messages, calls
// and posts to the host, shows the host's own badge as a native
// component, opens a link the host routes, and themes itself with the
// host's tokens, locale and text size. The Go desktop host in
// examples/embed-desktop and the page in examples/embed-web show it
// twice; examples/embedded builds it for the iOS and Android hosts and,
// with host.js as its page's host, for the web.
package app

import (
	"fmt"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Badge is the native component a host registers for the app: a view of
// the host's own showing the "count" prop, which emits "tap".
const Badge = "host.badge"

// OrderURL is the link the app opens, which a host routes to its own
// order page.
const OrderURL = "https://example.com/orders/42"

// state is what every view of the app shares.
type state struct {
	messages, taps *core.Signal[int]
	last, answer   *core.Signal[string]
}

// App is the app for nsgo.Run: its state is the app's own, so further views
// of one running app, as Android views sharing an NsgoEngine are, show the
// same messages and taps, each in a tree of its own with its own opened link.
func App(cx *core.Scope) { nsgo.SetMainView(cx, newState(cx).view) }

// Root is the app as one view with a state of its own, for hosts that make
// each view with nsgo.NewView.
func Root(cx *core.Scope) core.Node { return newState(cx).view(cx) }

func newState(cx *core.Scope) *state {
	s := &state{
		messages: core.NewSignal(cx, 0),
		taps:     core.NewSignal(cx, 0),
		last:     core.NewSignal(cx, "No message from the host yet."),
		answer:   core.NewSignal(cx, ""),
	}
	cx.OnHostEvent("message", func(data any) {
		s.messages.Set(s.messages.Get() + 1)
		if m, ok := data.(map[string]any); ok {
			if text, ok := m["text"].(string); ok {
				s.last.Set(text)
			}
		}
	})
	return s
}

func (s *state) view(cx *core.Scope) core.Node {
	env := cx.Env()
	opened := core.NewSignal(cx, "") // This view's alone.
	// Every view's, as the storage is the app's, and kept after the app ends.
	starred := core.NewPersisted(cx, "starred", false, core.PersistOptions{})
	user, _ := cx.HostParams()["user"].(string)
	if user == "" {
		user = "there"
	}

	// The app's colors; a host's tokens go over them by the same names.
	theme := core.DefaultTheme()
	theme.Light.Background, theme.Dark.Background = core.RGB(0xffffff), core.RGB(0x0d1117)
	theme.Light.Text, theme.Dark.Text = core.RGB(0x1f2328), core.RGB(0xe6edf3)
	theme.Light.TextMuted, theme.Dark.TextMuted = core.RGB(0x656d76), core.RGB(0x8d96a0)
	theme.Light.Accent, theme.Dark.Accent = core.RGB(0x0969da), core.RGB(0x4493f8)
	cx.SetTheme(theme)
	text := func(content func() string, size core.Points, tone core.Color, id string) core.Node {
		return core.Text{ContentFunc: content, TestID: id,
			Style: core.Style{FontSize: size, Color: tone}}
	}
	button := func(label func() string, id string, press func()) core.Node {
		return base.Button{LabelFunc: label, TestID: id, OnPress: func(core.PressEvent) { press() },
			Style:    core.Style{Padding: core.Symmetric(8, 14), CornerRadius: 8, Background: core.ColorAccent, AlignSelf: core.AlignStart},
			Children: []core.Node{core.Text{ContentFunc: label, Style: core.Style{Color: core.RGB(0xffffff), FontSize: 14}}}}
	}

	return core.VStack(
		core.Style{FlexGrow: 1, Padding: core.All(20), Gap: 12, Background: core.ColorBackground},
		text(func() string { return "Hello, " + user }, 22, core.ColorText, "greeting"),
		text(func() string {
			return fmt.Sprintf("Locale %q, text size %.2fx", env.Locale(), env.FontScale())
		}, 13, core.ColorTextMuted, "environment"),
		text(core.Format("%d messages · %s", s.messages, s.last), 15, core.ColorText, "messages"),
		button(named("Ask the host the time"), "ask", func() {
			cx.CallHost("time", nil, func(result any, err error) {
				if err != nil {
					s.answer.Set("The host failed: " + err.Error())
					return
				}
				s.answer.Set(fmt.Sprintf("The host says %v", result))
			})
		}),
		core.Show{When: func() bool { return s.answer.Get() != "" }, Then: func(cx *core.Scope) core.Node {
			return text(s.answer.Get, 14, core.ColorTextMuted, "answer")
		}},
		button(named("Tell the host"), "tell", func() {
			s.taps.Set(s.taps.Get() + 1)
			cx.PostHost("tapped", map[string]any{"count": s.taps.Get()})
		}),
		core.Native{Component: Badge, TestID: "badge", Label: "The host's badge",
			PropsFunc: func() map[string]any { return map[string]any{"count": s.taps.Get()} },
			OnEvent: func(name string, data any) {
				if name == "tap" {
					s.taps.Set(0)
				}
			},
			Style: core.Style{AlignSelf: core.AlignStart, MinWidth: core.Pt(120), MinHeight: core.Pt(28)}},
		core.HStack(core.Style{Gap: 12},
			button(named("Open order 42"), "open", func() {
				cx.OpenURL(OrderURL, func(ok bool) { opened.Set(fmt.Sprintf("opened: %v", ok)) })
			}),
			button(func() string {
				if starred.Get() {
					return "Starred"
				}
				return "Star"
			}, "star", func() {
				if err := starred.Update(func(on bool) bool { return !on }); err != nil {
					opened.Set("not saved: " + err.Error())
				}
			})),
		text(opened.Get, 13, core.ColorTextMuted, "opened"),
	)
}

func named(label string) func() string { return func() string { return label } }
