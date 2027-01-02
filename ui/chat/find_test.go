package chat

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// twoChats are two conversations side by side, the first with its composer below it, the second floating with its composer inside, beside a field of the app's.
func twoChats(t *testing.T) (app *nsgotest.App, first, second *ConversationState, shown *core.Signal[bool]) {
	app = start(t, desktopEnv, func(cx *core.Scope) core.Node {
		first, second, shown = NewConversationState(cx), NewConversationState(cx), core.NewSignal(cx, true)
		drafts := [2]*core.Signal[string]{core.NewSignal(cx, ""), core.NewSignal(cx, "")}
		column := core.Style{Width: core.Pt(400), Height: core.Pt(600)}
		return core.View{Children: []core.Node{
			core.Input{TestID: "other", Label: "Other"},
			core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{
				core.View{TestID: "one", Style: column, StyleFunc: func() core.Style {
					if shown.Get() {
						return core.Style{}
					}
					return core.Style{Display: core.DisplayNone}
				}, Children: []core.Node{
					Conversation{State: first, JumpLabel: "Latest", Children: []core.Node{textview.TextView{Markdown: "a needle"}, core.Input{TestID: "reply", Label: "Reply"}}},
					Composer{TestID: "first", Draft: drafts[0].Get, OnDraftChange: drafts[0].Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop", State: first},
				}},
				core.View{TestID: "two", Style: column, Children: []core.Node{
					FloatingConversation{State: second, JumpLabel: "Latest", Children: []core.Node{textview.TextView{Markdown: "a needle"}},
						Composer: []core.Node{Composer{TestID: "second", Draft: drafts[1].Get, OnDraftChange: drafts[1].Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop", Glass: true, State: second}}},
				}},
			}},
		}}
	})
	return app, first, second, shown
}

// TestFindKeyOfTwoConversations gives Mod+F to the conversation with the focus, in its transcript or its composer, else to the one that had it last, and Escape to the find bar with the focus.
func TestFindKeyOfTwoConversations(t *testing.T) {
	app, first, second, shown := twoChats(t)
	opens := func(when string, want *ConversationState) {
		t.Helper()
		app.Key("mod+f")
		if first.SearchOpen() != (want == first) || second.SearchOpen() != (want == second) {
			t.Fatalf("%s: Mod+F opened the first %v, the second %v", when, first.SearchOpen(), second.SearchOpen())
		}
		first.CloseSearch()
		second.CloseSearch()
		app.Settle()
	}
	opens("with none used", second)
	app.Focus("id:first-input")
	opens("in the first's composer", first)
	app.Focus("id:reply")
	opens("in the first's transcript", first)
	app.Focus("id:other")
	opens("after the first", first)
	app.Focus("id:second-input")
	opens("in the second's composer", second)
	app.Focus("id:other")
	opens("after the second", second)
	app.Focus("id:first-input")
	app.Focus("id:other")
	opens("after the first again", first)
	shown.Set(false)
	app.Settle()
	opens("with the first hidden", second)
	shown.Set(true)
	app.Settle()

	// With both bars open, Escape closes the one with the focus.
	second.OpenSearch()
	app.Settle()
	first.OpenSearch()
	app.Settle()
	app.Focus("id:two >> id:chat-find-input")
	app.Key("escape")
	if !first.SearchOpen() || second.SearchOpen() {
		t.Fatalf("Escape in the second's bar left the first open %v, the second %v", first.SearchOpen(), second.SearchOpen())
	}
}

// TestFindKeyBesideTheApps leaves an app's binding of Mod+F made after the only conversation's as it was: it comes first while the focus is elsewhere, however often the conversation had it.
func TestFindKeyBesideTheApps(t *testing.T) {
	var state *ConversationState
	taken := 0
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		state = NewConversationState(cx)
		return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{
			core.Input{TestID: "other", Label: "Other"},
			Conversation{State: state, JumpLabel: "Latest", Children: []core.Node{core.Input{TestID: "reply", Label: "Reply"}}},
			core.Func(func(cx *core.Scope) core.Node {
				cx.OnKeyWith("mod+f", core.KeyOptions{When: core.KeyAlways}, func() { taken++ })
				return core.View{Style: core.Style{Height: core.Pt(1)}}
			}),
		}}
	})
	app.Focus("id:reply")
	app.Focus("id:other")
	app.Key("mod+f")
	if taken != 1 || state.SearchOpen() {
		t.Fatalf("the app's binding ran %d times, the find bar is open %v", taken, state.SearchOpen())
	}
}

// TestNoFindKey leaves Mod+F to the app in both conversations, their transcripts and their composers, while OpenSearch still opens the find bar.
func TestNoFindKey(t *testing.T) {
	for name, floating := range map[string]bool{"plain": false, "floating": true} {
		t.Run(name, func(t *testing.T) {
			var state *ConversationState
			taken := 0
			app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
				state = NewConversationState(cx)
				draft := core.NewSignal(cx, "")
				cx.OnKeyWith("mod+f", core.KeyOptions{When: core.KeyAlways}, func() { taken++ })
				turns := []core.Node{core.Input{TestID: "reply", Label: "Reply"}}
				composer := Composer{TestID: "chat", Draft: draft.Get, OnDraftChange: draft.Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop", State: state}
				column := core.Style{Height: core.Pt(600)}
				if floating {
					return core.View{Style: column, Children: []core.Node{FloatingConversation{State: state, JumpLabel: "Latest", NoFindKey: true, Children: turns, Composer: []core.Node{composer}}}}
				}
				return core.View{Style: column, Children: []core.Node{Conversation{State: state, JumpLabel: "Latest", NoFindKey: true, Children: turns}, composer}}
			})
			for i, in := range []string{"reply", "chat-input"} {
				app.Focus("id:" + in)
				app.Key("mod+f")
				if taken != i+1 || state.SearchOpen() {
					t.Fatalf("in %s the app's binding ran %d times, the find bar is open %v", in, taken, state.SearchOpen())
				}
			}
			state.OpenSearch()
			app.Settle()
			if !app.Find("id:chat-find-input").Focused {
				t.Fatal("OpenSearch did not open the find bar")
			}
		})
	}
}
