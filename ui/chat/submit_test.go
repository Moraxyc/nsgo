package chat

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// startSubmit runs a composer with a plain draft, or one of runs and tokens, that keeps its draft when it sends.
func startSubmit(t *testing.T, e core.Environment, tokens bool, edit func(cx *core.Scope, c *Composer)) (app *nsgotest.App, text func() string, sends *int) {
	t.Helper()
	sends = new(int)
	app = start(t, e, func(cx *core.Scope) core.Node {
		c := Composer{Label: "Message", SendLabel: "Send", StopLabel: "Stop", OnSend: func() { *sends++ }}
		if tokens {
			draft := core.NewSignalFunc(cx, Draft{}, Draft.Equal)
			c.Tokens, c.OnTokensChange = draft.Get, draft.Set
			text = func() string { return draft.GetUntracked().Text() }
		} else {
			draft := core.NewSignal(cx, "")
			c.Draft, c.OnDraftChange = draft.Get, draft.Set
			text = draft.GetUntracked
		}
		edit(cx, &c)
		return c
	})
	return app, text, sends
}

// TestComposerSubmitBehavior checks what Return does by default on each device and as SubmitBehavior and SubmitBehaviorFunc say.
func TestComposerSubmitBehavior(t *testing.T) {
	const sent, broken = "ab", "ab\n"
	for name, tc := range map[string]struct {
		env      core.Environment
		behavior core.SubmitBehavior
		want     string
		blurs    bool
	}{
		"desktop default":         {desktopEnv, core.SubmitBehaviorDefault, sent, false},
		"desktop newline":         {desktopEnv, core.SubmitBehaviorNewline, broken, false},
		"desktop submit":          {desktopEnv, core.SubmitBehaviorSubmit, sent, false},
		"desktop blur and submit": {desktopEnv, core.SubmitBehaviorBlurAndSubmit, sent, true},
		"phone default":           {phoneEnv, core.SubmitBehaviorDefault, broken, false},
		"phone newline":           {phoneEnv, core.SubmitBehaviorNewline, broken, false},
		"phone submit":            {phoneEnv, core.SubmitBehaviorSubmit, sent, false},
	} {
		for _, tokens := range []bool{false, true} {
			for _, follows := range []bool{false, true} {
				mode := "/text"
				if tokens {
					mode = "/tokens"
				}
				if follows {
					mode += "/func"
				}
				t.Run(name+mode, func(t *testing.T) {
					app, text, sends := startSubmit(t, tc.env, tokens, func(_ *core.Scope, c *Composer) {
						if follows {
							c.SubmitBehaviorFunc = func() core.SubmitBehavior { return tc.behavior }
						} else {
							c.SubmitBehavior = tc.behavior
						}
					})
					app.Type("id:composer", "ab")
					app.Submit("id:composer")
					want := 0
					if tc.want == sent {
						want = 1
					}
					if text() != tc.want || *sends != want {
						t.Fatalf("Return left %q and sent %d times, want %q and %d", text(), *sends, tc.want, want)
					}
					if got := !app.Find("id:composer").Focused; got != tc.blurs {
						t.Fatalf("Return took the focus away: %v, want %v", got, tc.blurs)
					}
				})
			}
		}
	}
}

// TestComposerSubmitBehaviorFollowsSetting turns an app's "Press Return to send" setting off and on while the editor holds a draft, which keeps its text and focus.
func TestComposerSubmitBehaviorFollowsSetting(t *testing.T) {
	for name, tokens := range map[string]bool{"text": false, "tokens": true} {
		t.Run(name, func(t *testing.T) {
			var returnSends *core.Signal[bool]
			app, text, sends := startSubmit(t, desktopEnv, tokens, func(cx *core.Scope, c *Composer) {
				returnSends = core.NewSignal(cx, false)
				c.SubmitBehaviorFunc = func() core.SubmitBehavior {
					if returnSends.Get() {
						return core.SubmitBehaviorSubmit
					}
					return core.SubmitBehaviorNewline
				}
			})
			app.Type("id:composer", "ab")
			app.Key("enter")
			if text() != "ab\n" || *sends != 0 {
				t.Fatalf("with the setting off, Return left %q and sent %d times", text(), *sends)
			}
			returnSends.Set(true)
			app.Settle()
			if !app.Find("id:composer").Focused || text() != "ab\n" {
				t.Fatalf("changing the setting left focus %v and draft %q", app.Find("id:composer").Focused, text())
			}
			app.Key("enter")
			if text() != "ab\n" || *sends != 1 {
				t.Fatalf("with the setting on, Return left %q and sent %d times", text(), *sends)
			}
		})
	}
}

// TestComposerNewlineAcceptsSuggestion checks Return still takes the highlighted row of an open list where it otherwise breaks the line.
func TestComposerNewlineAcceptsSuggestion(t *testing.T) {
	app, s := startTokenComposer(t, desktopEnv, func(c *Composer) { c.SubmitBehavior = core.SubmitBehaviorNewline })
	app.Type("id:composer", "@ma")
	app.Key("enter")
	app.Key("enter")
	want := Draft{Runs: []Run{TokenRun(Token{ID: "f-main", Label: "main.go", Kind: "file"}), TextRun("\n")}}
	if got := s.draft.GetUntracked(); !got.Equal(want) || s.sends != 0 {
		t.Fatalf("draft %+v after %d sends, want %+v and none", got, s.sends, want)
	}
}

// TestComposerEditorHeight checks that EditorHeight opens the editor and lets it go back to its text, with the draft and the focus kept.
func TestComposerEditorHeight(t *testing.T) {
	for _, tokens := range []bool{false, true} {
		t.Run(map[bool]string{false: "text", true: "tokens"}[tokens], func(t *testing.T) {
			var least *core.Signal[core.Points]
			app, text, _ := startSubmit(t, desktopEnv, tokens, func(cx *core.Scope, c *Composer) {
				least = core.NewSignal(cx, core.Points(0))
				c.EditorHeight = least.Get
			})
			// The buttons are below the editor. In the token mode "id:composer" is the hidden input at the caret, whose height says nothing.
			below := func() core.Points { return app.Find("Send").Bounds().Origin.Y }
			app.Type("id:composer", "a long message")
			closed := below()
			app.Post(func() { least.Set(300) })
			app.Settle()
			// A line of text needs less than the editor's 40 points.
			if got := below() - closed; got != 300-40 {
				t.Fatalf("opening the editor moved the buttons by %v, want %v", got, 300-40)
			}
			if got := text(); got != "a long message" || !app.Find("id:composer").Focused {
				t.Fatalf("opened, the draft is %q, focused %v", got, app.Find("id:composer").Focused)
			}
			// Less than the text needs changes nothing.
			for _, h := range []core.Points{1, 0} {
				app.Post(func() { least.Set(h) })
				app.Settle()
				if got := below(); got != closed {
					t.Fatalf("with %v the buttons are at %v, want %v", h, got, closed)
				}
			}
		})
	}
}

// TestComposerContinuesLists breaks lines in lists as each kind of draft and device does, and takes a break back in a draft of tokens, whose undo is NSGo's own.
func TestComposerContinuesLists(t *testing.T) {
	for name, env := range map[string]core.Environment{"desktop": desktopEnv, "phone": phoneEnv} {
		for _, tokens := range []bool{false, true} {
			mode := "/text"
			if tokens {
				mode = "/tokens"
			}
			t.Run(name+mode, func(t *testing.T) {
				app, text, _ := startSubmit(t, env, tokens, func(_ *core.Scope, c *Composer) {
					c.SubmitBehavior, c.ContinueLists = core.SubmitBehaviorNewline, true
				})
				step := func(do func(), want string) {
					t.Helper()
					do()
					if got := text(); got != want {
						t.Fatalf("the draft is %q, want %q", got, want)
					}
				}
				typed := func(s string) func() { return func() { app.Type("id:composer", s) } }
				line := func() { app.Submit("id:composer") }
				step(typed("1. one"), "1. one")
				step(line, "1. one\n2. ")
				if tokens {
					step(func() { app.Key("mod+z") }, "1. one")
					step(line, "1. one\n2. ")
				}
				step(typed("two"), "1. one\n2. two")
				step(line, "1. one\n2. two\n3. ")
				step(line, "1. one\n2. two\n")
				step(typed("- [x] done"), "1. one\n2. two\n- [x] done")
				step(line, "1. one\n2. two\n- [x] done\n- [ ] ")
				step(typed("next"), "1. one\n2. two\n- [x] done\n- [ ] next")
			})
		}
	}
}

// TestComposerSendDoesNotFocusStop checks that pressing Enter on a focused Send
// button leaves Stop unfocused so a second Enter does not stop the reply, while
// deliberately Tabbing to Stop and pressing Enter still stops it once.
func TestComposerSendDoesNotFocusStop(t *testing.T) {
	for _, tc := range []struct {
		name, testID, sendID, stopID string
		variant                      ComposerVariant
	}{
		{"default", "", "composer-send", "composer-stop", ComposerStacked},
		{"named", "reply", "reply-send", "reply-stop", ComposerStacked},
		{"inline", "inline", "inline-send", "inline-stop", ComposerInline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent, stopped := 0, 0
			app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
				running, draft := core.NewSignal(cx, false), core.NewSignal(cx, "hi")
				return Composer{
					Variant: tc.variant, TestID: tc.testID,
					Label: "Message", SendLabel: "Send", StopLabel: "Stop",
					Draft: draft.Get, OnDraftChange: draft.Set, Running: running.Get,
					OnSend: func() { sent++; draft.Set(""); running.Set(true) },
					OnStop: func() { stopped++; running.Set(false) },
				}
			})
			tabTo := func(query string) {
				t.Helper()
				for range 10 {
					app.Key("tab")
					if app.Find(query).Focused {
						return
					}
				}
				t.Fatalf("Tab never reached %s", query)
			}

			tabTo("role:button Send")
			if got := app.Find("role:button Send").Props.TestID; got != tc.sendID {
				t.Errorf("Send TestID = %q, want %q", got, tc.sendID)
			}

			// First Enter sends the draft and replaces Send with Stop; Stop must
			// not inherit Send's keyboard focus.
			app.Key("enter")
			if sent != 1 || stopped != 0 {
				t.Fatalf("after first Enter: sent %d, stopped %d, want 1 and 0", sent, stopped)
			}
			stop := app.Find("role:button Stop")
			if stop.Props.TestID != tc.stopID {
				t.Errorf("Stop TestID = %q, want %q", stop.Props.TestID, tc.stopID)
			}
			if stop.Focused {
				t.Fatal("Stop inherited focus after Enter on Send")
			}

			// A second Enter must not trigger OnStop.
			app.Key("enter")
			if sent != 1 || stopped != 0 {
				t.Fatalf("after second Enter: sent %d, stopped %d, want 1 and 0", sent, stopped)
			}
			if app.Find("role:button Stop").Focused {
				t.Fatal("Stop became focused after second Enter")
			}

			// Deliberately Tabbing to Stop and pressing Enter stops the reply once.
			tabTo("id:" + tc.stopID)
			app.Key("enter")
			if stopped != 1 {
				t.Fatalf("after Tab+Enter on Stop: stopped %d, want 1", stopped)
			}
			if app.Find("id:" + tc.sendID).Focused {
				t.Fatal("Send inherited focus after Enter on Stop")
			}
		})
	}
}
