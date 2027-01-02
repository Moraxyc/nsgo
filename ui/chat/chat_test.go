package chat

import (
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/ui/chat/locales"
)

// TestMain hands the main thread to the platform under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

var (
	desktopEnv = core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US", PopupMaterials: true}
	phoneEnv   = core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Locale: "en-US"}
)

// each runs fn in the four presentations every component is tested in.
func each(t *testing.T, fn func(t *testing.T, e core.Environment)) {
	darkDesktop, darkPhone := desktopEnv, phoneEnv
	darkDesktop.Dark, darkPhone.Dark = true, true
	for name, e := range map[string]core.Environment{"desktop": desktopEnv, "desktop-dark": darkDesktop, "phone": phoneEnv, "phone-dark": darkPhone} {
		t.Run(name, func(t *testing.T) { fn(t, e) })
	}
}

// start runs content under ui's theme for e, as an app sets it, with opts.
func start(t *testing.T, e core.Environment, content func(cx *core.Scope) core.Node, opts ...nsgotest.Option) *nsgotest.App {
	t.Helper()
	size := nsgotest.Size(1000, 760)
	if e.Idiom != core.IdiomDesktop {
		size = nsgotest.Size(390, 844)
	}
	return nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(16), Gap: 12, Background: core.ColorBackground},
			Children: []core.Node{core.Func(content)}}
	}, append([]nsgotest.Option{size, nsgotest.Environment(e)}, opts...)...)
}

// chatStage is a transcript of one turn and a composer the test drives.
type chatStage struct {
	status *core.Signal[Status]
	final  *core.Signal[bool]
	draft  *core.Signal[string]
	sends  int
	stops  int
}

func startChat(t *testing.T, e core.Environment) (*nsgotest.App, *chatStage) {
	t.Helper()
	s := &chatStage{}
	app := start(t, e, func(cx *core.Scope) core.Node {
		s.status, s.final, s.draft = core.NewSignal(cx, Running), core.NewSignal(cx, false), core.NewSignal(cx, "")
		state := NewConversationState(cx)
		return FloatingConversation{State: state, JumpLabel: "Latest",
			Children: []core.Node{ui.Button{Text: "Complete", OnPress: func() { s.status.Set(Completed) }}, ui.Button{Text: "Finish", OnPress: func() { s.final.Set(true) }}, Turn{Status: s.status.Get, Conversation: state,
				Summary: func() string { return "Worked" }, Working: func() string { return "Working" },
				Prompt: func(*core.Scope) core.Node { return core.Text{Content: "Prompt"} },
				Steps: func() []Step {
					return []Step{{ID: "work", Title: "Ran it", Activities: []Activity{{ID: "read", Action: "Read", Detail: "main.go", Status: Completed,
						Content: func(*core.Scope) core.Node { return core.Text{Content: "Output"} }}}}}
				},
				HasFinal: s.final.Get, Final: func(*core.Scope) core.Node { return core.Text{Content: "Answer"} }}},
			Composer: []core.Node{Composer{Draft: s.draft.Get, OnDraftChange: s.draft.Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop",
				Running: func() bool { return s.status.Get() == Running }, Glass: true, State: state,
				OnSend: func() { s.sends++ }, OnStop: func() { s.stops++ }}}}
	})
	return app, s
}

// TestConversationSearch searches folded steps and reasoning across turns from Mod+F, reveals each selected match clear of the find bar and the floating composer, and closes with Escape, the focus back in the composer and the turns folded again.
func TestConversationSearch(t *testing.T) {
	var state *ConversationState
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		state = NewConversationState(cx)
		draft := core.NewSignal(cx, "")
		turn := func(n int) core.Node {
			id := strconv.Itoa(n)
			word := "hay"
			if n%4 == 0 {
				word = "needle"
			}
			return Turn{Status: func() Status { return Completed }, HasFinal: func() bool { return true }, Conversation: state,
				Summary: func() string { return "Worked " + id }, Prompt: func(*core.Scope) core.Node { return core.Text{Content: "Prompt " + id} },
				Reasoning: func(*core.Scope) core.Node {
					return Reasoning{Text: func() string { return "reason " + id + " " + word }, Status: func() Status { return Completed }, Conversation: state}
				},
				Steps: func() []Step {
					return []Step{{ID: "step", Message: func(*core.Scope) core.Node {
						return textview.TextView{Markdown: "step " + id + " " + word}
					}}}
				},
				Final: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{Height: core.Pt(240)}, Children: []core.Node{core.Text{Content: "Answer " + id}}}
				}}
		}
		var turns []core.Node
		for n := range 12 {
			turns = append(turns, turn(n+1))
		}
		return core.View{Style: core.Style{Height: core.Pt(700)}, Children: []core.Node{FloatingConversation{State: state, JumpLabel: "Latest", TopInset: 20, Children: turns,
			Composer: []core.Node{Composer{Draft: draft.Get, OnDraftChange: draft.Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop", Glass: true, State: state}}}}}
	})
	if app.Exists("text:reason 4 needle") {
		t.Fatal("a completed turn's reasoning should start folded")
	}
	app.Focus("id:composer")
	app.Key("mod+f")
	if !app.Find("id:chat-find-input").Focused {
		t.Fatal("Mod+F did not focus the find field")
	}
	if app.Exists("text:reason 4 needle") {
		t.Fatal("the find bar unfolded the transcript before a query")
	}
	app.Type("id:chat-find-input", "needle")
	if !app.Exists("text:1 of 6") {
		t.Fatalf("the count is not 1 of 6\n%s", app.Dump())
	}
	if !app.Exists("text:reason 4 needle") || !app.Exists("text:step 12 needle") {
		t.Fatal("the search did not unfold the transcript's reasoning and steps")
	}
	clear := func(n int) {
		t.Helper()
		match, ok := state.Search().SelectedBounds()
		bar, composer := app.Find("id:chat-find-input").Parent.Bounds(), app.Find("id:chat-composer").Bounds()
		if !ok || match.Origin.Y < bar.Origin.Y+bar.Size.Height || match.Origin.Y+match.Size.Height > composer.Origin.Y {
			t.Fatalf("match %d at %v is not clear of the bar %v and the composer %v", n, match, bar, composer)
		}
	}
	clear(1)
	for n := 2; n <= 6; n++ {
		app.Press("id:chat-find-next")
		if !app.Exists("text:" + strconv.Itoa(n) + " of 6") {
			t.Fatalf("after next the count is not %d of 6", n)
		}
		clear(n)
	}
	app.Press("id:chat-find-previous")
	if !app.Exists("text:5 of 6") {
		t.Fatal("previous did not go back to 5 of 6")
	}
	app.Focus("id:chat-find-input")
	app.Key("escape")
	if app.Exists("id:chat-find-input") {
		t.Fatal("Escape left the find bar open")
	}
	if !app.Find("id:composer").Focused {
		t.Fatal("closing the find bar did not give the focus back to the composer")
	}
	if app.Exists("text:reason 4 needle") {
		t.Fatal("the reasoning stayed unfolded after the search closed")
	}
}

// TestConversationOpenSearch opens and closes the find bar from the app, as a Find button or menu item does, with the focus given back as Mod+F and Escape give it, and keeps no focus to give back from a search closed through Search().Close.
func TestConversationOpenSearch(t *testing.T) {
	var state *ConversationState
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		state = NewConversationState(cx)
		draft := core.NewSignal(cx, "")
		return core.View{Style: core.Style{Height: core.Pt(700)}, Children: []core.Node{
			core.Input{TestID: "other", Label: "Other"},
			FloatingConversation{State: state, JumpLabel: "Latest", Children: []core.Node{textview.TextView{Markdown: "a needle"}},
				Composer: []core.Node{Composer{Draft: draft.Get, OnDraftChange: draft.Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop", Glass: true, State: state}}},
		}}
	})
	app.Focus("id:composer")
	state.OpenSearch()
	app.Settle()
	if !app.Find("id:chat-find-input").Focused {
		t.Fatal("OpenSearch did not focus the find field")
	}
	app.Key("escape")
	if app.Exists("id:chat-find-input") || !app.Find("id:composer").Focused {
		t.Fatal("Escape after OpenSearch did not give the focus back to the composer")
	}
	app.Key("mod+f")
	state.CloseSearch()
	app.Settle()
	if app.Exists("id:chat-find-input") || !app.Find("id:composer").Focused {
		t.Fatal("CloseSearch did not give the focus back to the composer")
	}
	// Mod+F notes the composer; a search closed and opened again through Search() has nothing to give back.
	app.Key("mod+f")
	state.Search().Close()
	app.Focus("id:other")
	state.Search().Open()
	app.Settle()
	app.Focus("id:chat-find-input")
	app.Key("escape")
	if app.Exists("id:chat-find-input") || app.Find("id:composer").Focused {
		t.Fatal("Escape gave the focus to where an earlier Mod+F found it")
	}
}

// TestTurnFolds checks a live group, then the fold a completed turn
// takes with its final response, and that a choice outlives updates.
func TestTurnFolds(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := startChat(t, e)
		app.Find("text:Read")
		app.Find("text:Working")
		app.Press("role:button Complete")
		// A settled group closes, but the turn stays open for its answer.
		if app.Exists("text:Read") {
			t.Fatal("a settled group stayed open")
		}
		app.Find("text:Ran it")
		app.Press("role:button Finish")
		app.Find("text:Answer")
		if app.Exists("text:Ran it") {
			t.Fatal("a completed turn kept its steps")
		}
		app.Press("role:button Worked")
		app.Press("role:button Ran it")
		app.Press("role:button Read main.go")
		app.Find("text:Output")
	})
}

// TestTurnNilSummaryAndStatus verifies that Turn defaults a nil Status to
// Completed and a nil Summary to ui/chat's catalog label without panicking,
// including when transitioning from Running to Completed.
func TestTurnNilSummaryAndStatus(t *testing.T) {
	// 1. Prompt-only turn with nil Status renders as completed without panic.
	appPrompt := start(t, desktopEnv, func(*core.Scope) core.Node {
		return Turn{
			Prompt: func(*core.Scope) core.Node { return core.Text{Content: "Past question"} },
		}
	})
	appPrompt.Find("text:Past question")

	// 2. Completed turn with steps, final answer, nil Status and nil Summary
	// mounts the fold row with the catalog label in English, Japanese, zh-Hans and zh-Hant.
	i18n.SetApp(locales.Catalog)
	defer i18n.SetApp(nil)
	for _, tc := range []struct {
		locale string
		label  string
	}{
		{"en-US", "Worked"},
		{"ja-JP", "作業内容"},
		{"zh-Hans", "工作过程"},
		{"zh-Hant", "處理過程"},
		{"zh-TW", "處理過程"},
		{"zh-HK", "處理過程"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			env := desktopEnv
			env.Locale = tc.locale
			app := start(t, env, func(*core.Scope) core.Node {
				return Turn{
					Steps: func() []Step {
						return []Step{{ID: "work", Title: "Ran it", Activities: []Activity{{ID: "a1", Action: "Read", Status: Completed}}}}
					},
					HasFinal: func() bool { return true },
					Final:    func(*core.Scope) core.Node { return core.Text{Content: "Done"} },
				}
			})
			app.Find("text:Done")
			if app.Exists("text:Ran it") {
				t.Fatal("completed turn with nil Status did not fold its steps")
			}
			app.Press("role:button " + tc.label)
			app.Find("text:Ran it")
		})
	}

	// 3. Running -> Completed transition without Summary mounts fold row safely.
	var status *core.Signal[Status]
	var hasFinal *core.Signal[bool]
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		status = core.NewSignal(cx, Running)
		hasFinal = core.NewSignal(cx, false)
		return Turn{
			Status: status.Get,
			Steps: func() []Step {
				return []Step{{ID: "s1", Title: "Step one", Activities: []Activity{{ID: "a1", Action: "Read", Status: Completed}}}}
			},
			HasFinal: hasFinal.Get,
			Final:    func(*core.Scope) core.Node { return core.Text{Content: "Final answer"} },
		}
	})
	app.Find("text:Step one")
	app.Post(func() {
		status.Set(Completed)
		hasFinal.Set(true)
	})
	app.Settle()
	app.Find("text:Final answer")
	if app.Exists("text:Step one") {
		t.Fatal("steps did not fold after transitioning to Completed")
	}
	app.Press("role:button Worked")
	app.Find("text:Step one")
}

// TestTurnAuthors checks that a turn signs the prompt and the answer below
// them with its user and agent, whose
// avatars assistive technology skips for the names beside them.
func TestTurnAuthors(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app := start(t, e, func(cx *core.Scope) core.Node {
			return Turn{Status: func() Status { return Completed }, HasFinal: func() bool { return true },
				Prompt: func(*core.Scope) core.Node { return core.Text{Content: "Question"} },
				Final:  func(*core.Scope) core.Node { return core.Text{Content: "Answer"} },
				User:   Author{Name: "Robin Lee"}, Agent: Author{Name: "Helper", Icon: lucide.Sparkles}}
		})
		user, agent := app.Find("text:Robin Lee").Bounds().Origin, app.Find("text:Helper").Bounds().Origin
		question, answer := app.Find("text:Question").Bounds().Origin, app.Find("text:Answer").Bounds().Origin
		if user.Y <= question.Y || agent.Y <= answer.Y {
			t.Fatalf("authors at %v and %v, prompt at %v, answer at %v", user, agent, question, answer)
		}
		for _, name := range []string{"role:image Robin Lee", "text:RL"} {
			hidden := false
			for v := app.Find(name); v != nil && !hidden; v = v.Parent {
				hidden = v.Props.ElementsHidden
			}
			if !hidden {
				t.Fatalf("assistive technology reads %s beside the name", name)
			}
		}
	})
}

// TestTurnReadsItsStepsOnce checks that what reads a turn's steps shares one
// computation of them.
func TestTurnReadsItsStepsOnce(t *testing.T) {
	var tick *core.Signal[int]
	reads := 0
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		tick = core.NewSignal(cx, 0)
		return Turn{Status: func() Status { return Completed }, Summary: func() string { return "Worked" },
			Steps: func() []Step {
				tick.Get()
				reads++
				return []Step{{ID: "work", Title: "Ran it"}}
			}}
	})
	reads = 0
	tick.Set(1)
	app.Settle()
	if reads != 1 {
		t.Fatalf("%d reads", reads)
	}
}

// TestComposer checks Send follows the draft and that a draft takes
// Stop's place while running.
func TestComposer(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, s := startChat(t, e)
		app.Press("role:button Stop")
		if s.stops != 1 {
			t.Fatalf("stops = %d", s.stops)
		}
		app.Type("id:composer", "Hello")
		if app.Exists("role:button Stop") {
			t.Fatal("Stop shows beside a draft")
		}
		app.Press("role:button Send")
		if s.sends != 1 {
			t.Fatalf("sends = %d", s.sends)
		}
	})
}

func TestComposerLabelsFollowTheirFuncs(t *testing.T) {
	for _, tokens := range []bool{false, true} {
		var german, running *core.Signal[bool]
		app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			german, running = core.NewSignal(cx, false), core.NewSignal(cx, false)
			draft := core.NewSignal(cx, "")
			in := func(en, de string) func() string {
				return func() string {
					if german.Get() {
						return de
					}
					return en
				}
			}
			c := Composer{
				Draft: draft.Get, OnDraftChange: draft.Set, Running: running.Get,
				LabelFunc: in("Message", "Nachricht"), SendLabelFunc: in("Send", "Senden"), StopLabelFunc: in("Stop", "Anhalten"),
			}
			if tokens {
				tokenDraft := core.NewSignalFunc(cx, Draft{}, Draft.Equal)
				c.Draft, c.OnDraftChange, c.Tokens, c.OnTokensChange = nil, nil, tokenDraft.Get, tokenDraft.Set
			}
			return c
		})
		for _, want := range []struct {
			german            bool
			label, send, stop string
		}{{false, "Message", "Send", "Stop"}, {true, "Nachricht", "Senden", "Anhalten"}} {
			app.Post(func() { german.Set(want.german); running.Set(false) })
			app.Settle()
			if got := app.Find("id:composer").Props.Label; got != want.label {
				t.Errorf("tokens %v: the editor's label = %q, want %q", tokens, got, want.label)
			}
			app.Find("role:button " + want.send)
			app.Find("text:" + want.send)
			app.Post(func() { running.Set(true) })
			app.Settle()
			app.Find("role:button " + want.stop)
			app.Find("text:" + want.stop)
		}
	}
}

func TestComposerSendsComposedWord(t *testing.T) {
	var sent []string
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		draft := core.NewSignal(cx, "")
		return Composer{
			Draft: draft.Get, OnDraftChange: draft.Set, SendLabel: "Send",
			OnSend: func() {
				sent = append(sent, draft.GetUntracked())
				draft.Set("")
			},
		}
	})
	app.Focus("id:composer")
	app.Compose("id:composer", "你")
	app.Press("role:button Send")
	app.Type("id:composer", "a")
	app.Compose("id:composer", "好")
	app.Press("role:button Send")
	if !slices.Equal(sent, []string{"你", "a好"}) {
		t.Fatalf("sent %q, want the complete drafts once each", sent)
	}
	if v := app.Find("id:composer"); v.Text != "" || v.Composing != "" {
		t.Fatalf("after sending: text %q, composing %q", v.Text, v.Composing)
	}
}

func TestComposerSendsComposedWordAfterToken(t *testing.T) {
	app, s := startTokenComposer(t, desktopEnv)
	app.Type("id:composer", "@ma")
	app.Key("enter")
	app.Compose("id:composer", "对比")
	app.Press("role:button Send")
	want := Draft{Runs: []Run{TokenRun(Token{ID: "f-main", Label: "main.go", Kind: "file"}), TextRun("对比")}}
	if len(s.submitted) != 1 || !s.submitted[0].Equal(want) || s.sends != 1 {
		t.Fatalf("submitted %+v, sends %d, want %+v once", s.submitted, s.sends, want)
	}
	if !s.draft.GetUntracked().Empty() || app.Find("id:composer").Text != "" {
		t.Fatal("the committed text returned after clearing the draft")
	}
}

func TestComposerSendsAttachmentsWithoutDraft(t *testing.T) {
	var attached, running, disabled *core.Signal[bool]
	sends := 0
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		attached = core.NewSignal(cx, false)
		running = core.NewSignal(cx, false)
		disabled = core.NewSignal(cx, false)
		return Composer{
			Draft:          func() string { return "" },
			Label:          "Message",
			SendLabel:      "Send",
			StopLabel:      "Stop",
			HasAttachments: attached.Get,
			Attachments:    func(*core.Scope) core.Node { return Attachment{Label: "screenshot.png"} },
			Running:        running.Get,
			SendDisabled:   disabled.Get,
			OnSend:         func() { sends++ },
		}
	})
	app.Focus("id:composer")
	app.Key("enter")
	if sends != 0 || !app.Find("role:button Send").Props.Disabled {
		t.Fatal("an empty message can be sent")
	}
	attached.Set(true)
	app.Settle()
	app.Key("enter")
	if sends != 1 {
		t.Fatalf("Return sent %d messages, want 1", sends)
	}
	running.Set(true)
	app.Settle()
	if app.Exists("role:button Stop") {
		t.Fatal("Stop shows with an attachment waiting to send")
	}
	app.Press("role:button Send")
	if sends != 2 {
		t.Fatalf("after pressing Send, sent %d messages, want 2", sends)
	}
	disabled.Set(true)
	app.Settle()
	app.Key("enter")
	if sends != 2 || !app.Find("role:button Send").Props.Disabled {
		t.Fatal("an attachment bypasses SendDisabled")
	}
	attached.Set(false)
	app.Settle()
	if !app.Exists("role:button Stop") {
		t.Fatal("Stop is missing after removing the attachment")
	}
}

func TestComposerSubmitsAttachmentsWithoutTokens(t *testing.T) {
	var running *core.Signal[bool]
	var submitted []Draft
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		draft := core.NewSignalFunc(cx, Draft{}, Draft.Equal)
		running = core.NewSignal(cx, false)
		return Composer{
			Tokens:         draft.Get,
			OnTokensChange: draft.Set,
			Label:          "Message",
			SendLabel:      "Send",
			StopLabel:      "Stop",
			HasAttachments: func() bool { return true },
			Attachments:    func(*core.Scope) core.Node { return Attachment{Label: "screenshot.png"} },
			Running:        running.Get,
			OnSubmit:       func(d Draft) { submitted = append(submitted, d) },
		}
	})
	app.Focus("id:composer")
	app.Key("enter")
	if len(submitted) != 1 || !submitted[0].Blank() {
		t.Fatalf("Return submitted %+v, want one blank draft", submitted)
	}
	running.Set(true)
	app.Settle()
	if app.Exists("role:button Stop") {
		t.Fatal("Stop shows with an attachment waiting to send")
	}
	app.Press("role:button Send")
	if len(submitted) != 2 {
		t.Fatalf("after pressing Send, submitted %d drafts, want 2", len(submitted))
	}
}

// TestFloatingEdgeFollowsComposer blurs the transcript behind a composer,
// and not at all once it goes.
func TestFloatingEdgeFollowsComposer(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var composing *core.Signal[bool]
		app := start(t, e, func(cx *core.Scope) core.Node {
			composing = core.NewSignal(cx, true)
			state := NewConversationState(cx)
			return FloatingConversation{State: state, JumpLabel: "Latest", Children: []core.Node{core.Text{Content: "Done"}},
				Composer: []core.Node{core.Show{When: composing.Get, Then: func(*core.Scope) core.Node {
					return Composer{Label: "Message", SendLabel: "Send", Glass: true, State: state}
				}}}}
		})
		if h := app.Find("id:chat-edge").Frame.Size.Height; h <= 0 {
			t.Fatalf("edge %v behind a composer", h)
		}
		composing.Set(false)
		app.Settle()
		if app.Exists("id:chat-edge") {
			t.Fatal("edge without a composer")
		}
	})
}

// TestContentWidth caps the transcript and the composer at a conversation's
// reading width, keeping the scroll view at its edges, and caps neither
// without one.
func TestContentWidth(t *testing.T) {
	for _, width := range []core.Points{0, 660} {
		app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			return FloatingConversation{State: NewConversationState(cx), JumpLabel: "Latest", ContentWidth: width,
				Children: []core.Node{core.View{TestID: "turn", Style: core.Style{Height: core.Pt(40)}}},
				Composer: []core.Node{core.View{TestID: "composer", Style: core.Style{Height: core.Pt(40)}}}}
		})
		scroll := app.Find("id:chat-transcript").Frame.Size.Width
		want := scroll - 40
		if width > 0 {
			want = width
		}
		for _, id := range []string{"turn", "composer"} {
			if got := app.Find("id:" + id).Frame.Size.Width; got != want {
				t.Errorf("ContentWidth %v: %s %v wide in %v, want %v", width, id, got, scroll, want)
			}
		}
		if scroll != 968 {
			t.Errorf("ContentWidth %v: transcript %v wide, want the conversation's 968", width, scroll)
		}
	}
}

// TestComposerAutoFocus focuses the editor as the composer mounts only with AutoFocus.
func TestComposerAutoFocus(t *testing.T) {
	for _, auto := range []bool{false, true} {
		app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			return Composer{Label: "Message", SendLabel: "Send", AutoFocus: auto}
		})
		if focused := app.Find("id:composer").Focused; focused != auto {
			t.Fatalf("AutoFocus %v: focused %v", auto, focused)
		}
	}
}

// TestComposerEditorHooks gives each of two composers' editors an id of its own, puts Ref on it and reports its focus and selection.
func TestComposerEditorHooks(t *testing.T) {
	refs := map[string]*core.Ref{"a": new(core.Ref), "b": new(core.Ref)}
	drafts := map[string]*core.Signal[string]{}
	var heard []string
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		var composers []core.Node
		for _, id := range []string{"a", "b"} {
			drafts[id] = core.NewSignal(cx, "")
			composers = append(composers, Composer{Draft: drafts[id].Get, OnDraftChange: drafts[id].Set, Label: "Message " + id, SendLabel: "Send", StopLabel: "Stop", TestID: id, Ref: refs[id],
				OnFocus: func() { heard = append(heard, id+" focus") },
				OnBlur:  func() { heard = append(heard, id+" blur") },
				OnSelectionChange: func(r core.TextRange) {
					heard = append(heard, id+" select "+strconv.Itoa(r.Start)+"-"+strconv.Itoa(r.End))
				}})
		}
		return core.View{Children: composers}
	})
	app.Type("id:a-input", "hi")
	app.Type("id:b-input", "yo")
	if a, b := drafts["a"].GetUntracked(), drafts["b"].GetUntracked(); a != "hi" || b != "yo" {
		t.Fatalf("drafts %q and %q", a, b)
	}
	if refs["a"].HoldsFocus() || !refs["b"].HoldsFocus() {
		t.Fatalf("a holds the focus %v, b %v", refs["a"].HoldsFocus(), refs["b"].HoldsFocus())
	}
	refs["a"].Focus()
	app.Settle()
	if !app.Find("id:a-input").Focused || !refs["a"].HoldsFocus() {
		t.Fatal("Ref.Focus left the editor unfocused")
	}
	heard = nil
	app.Select("id:a-input", 0, 1)
	if !slices.Contains(heard, "a select 0-1") {
		t.Fatalf("heard %q", heard)
	}
	app.Focus("id:b-input")
	if !slices.Contains(heard, "a blur") || !slices.Contains(heard, "b focus") {
		t.Fatalf("heard %q", heard)
	}
}

// TestComposerRecallsHistory recalls the last message sent with Up, through a binding shown while the editor has the focus, when the caret starts the draft.
func TestComposerRecallsHistory(t *testing.T) {
	var draft *core.Signal[string]
	history := []string{"first", "second"}
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		draft = core.NewSignal(cx, "")
		focused, caret := core.NewSignal(cx, false), core.NewSignal(cx, 0)
		recall := func() {
			if caret.GetUntracked() == 0 {
				draft.Set(history[len(history)-1])
			}
		}
		composer := Composer{Draft: draft.Get, OnDraftChange: draft.Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop", TestID: "main",
			OnFocus: func() { focused.Set(true) }, OnBlur: func() { focused.Set(false) },
			OnSelectionChange: func(r core.TextRange) { caret.Set(r.Start) }}
		return core.View{Children: []core.Node{composer, core.Input{TestID: "other", Label: "Other"}, core.Show{When: focused.Get, Then: func(cx *core.Scope) core.Node {
			cx.OnKeyWith("up", core.KeyOptions{When: core.KeyAlways}, recall)
			return nil
		}}}}
	})
	app.Type("id:main-input", "hi")
	app.Key("up")
	if got := draft.GetUntracked(); got != "hi" {
		t.Fatalf("Up past the start recalled %q", got)
	}
	app.Select("id:main-input", 0, 0)
	app.Key("up")
	if got := draft.GetUntracked(); got != "second" {
		t.Fatalf("draft %q, want second", got)
	}
	draft.Set("")
	app.Focus("id:other")
	app.Key("up")
	if got := draft.GetUntracked(); got != "" {
		t.Fatalf("Up in another field recalled %q", got)
	}
}

// TestComposerPasteBehavior inserts a paste into the draft by default and, with PasteReport, only reports it to OnPaste.
func TestComposerPasteBehavior(t *testing.T) {
	for _, tc := range []struct {
		behavior core.PasteBehavior
		want     string
	}{{core.PasteInsert, "hello log"}, {core.PasteReport, "hello "}} {
		var draft *core.Signal[string]
		var pasted []string
		app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			draft = core.NewSignal(cx, "hello ")
			return Composer{Draft: draft.Get, OnDraftChange: draft.Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop", PasteBehavior: tc.behavior,
				OnPaste: func(p core.PasteEvent) { pasted = append(pasted, p.Text) }}
		})
		app.Paste("id:composer", core.PasteEvent{Text: "log"})
		if len(pasted) != 1 || pasted[0] != "log" {
			t.Errorf("PasteBehavior %v: OnPaste heard %q, want [log]", tc.behavior, pasted)
		}
		if got := draft.GetUntracked(); got != tc.want {
			t.Errorf("PasteBehavior %v: draft %q, want %q", tc.behavior, got, tc.want)
		}
		if got := app.Find("id:composer").Text; got != tc.want {
			t.Errorf("PasteBehavior %v: editor shows %q, want %q", tc.behavior, got, tc.want)
		}
	}
}

// suggestStage is a composer whose Suggest offers the files a query starts, README.md and release.md unless given others, and whose OnSend clears the draft, beside another field.
type suggestStage struct {
	draft                     *core.Signal[string]
	keyboardHeight            atomic.Int64
	changes, sends, submitted int
}

func startSuggest(t *testing.T, e core.Environment, files ...Suggestion) (*nsgotest.App, *suggestStage) {
	t.Helper()
	s := &suggestStage{}
	if files == nil {
		files = []Suggestion{file("readme", "README.md"), file("release", "release.md")}
	}
	app := start(t, e, func(cx *core.Scope) core.Node {
		s.draft = core.NewSignal(cx, "")
		cx.Effect(func() { s.keyboardHeight.Store(int64(cx.Env().KeyboardHeight())) })
		return core.View{Children: []core.Node{
			core.Scroll{
				TestID: "keyboard-dismiss-control", Style: core.Style{Height: core.Pt(40)},
				Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsNever},
				Children: []core.Node{core.View{
					TestID: "keyboard-dismiss-tap", NoFocus: true,
					OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(40)},
				}},
			},
			Composer{Draft: s.draft.Get, OnDraftChange: func(v string) { s.changes++; s.draft.Set(v) }, Label: "Message", SendLabel: "Send", SuggestLabel: "Files",
				OnSend: func() { s.sends++; s.draft.Set("") },
				Suggest: func(query string) []Suggestion {
					var out []Suggestion
					for _, row := range files {
						if strings.HasPrefix(strings.ToLower(row.Label), strings.ToLower(query)) {
							out = append(out, row)
						}
					}
					return out
				}},
			core.Input{TestID: "other", Label: "Other", OnSubmit: func(string) { s.submitted++ }},
		}}
	})
	return app, s
}

// file is a row of a file inserted by its name.
func file(id, name string) Suggestion {
	return Suggestion{ID: id, Label: name, Insert: name}
}

// TestComposerSuggestionsSkipDisabledRows highlights and accepts the enabled rows only, and shows a row's detail.
func TestComposerSuggestionsSkipDisabledRows(t *testing.T) {
	off := file("rejected", "rejected.md")
	off.Disabled, off.Detail = true, "Locked"
	notes := file("notes", "release-notes.md")
	notes.Icon, notes.Detail = lucide.File, "docs/"
	app, s := startSuggest(t, desktopEnv, off, file("readme", "README.md"), notes)
	app.Type("id:composer", "@re")
	app.Find("text:Locked")
	app.Find("text:docs/")
	if !app.Find("role:option rejected.md").Props.Disabled {
		t.Fatal("the disabled row is enabled")
	}
	app.Key("down")
	app.Key("down")
	app.Key("enter")
	if draft := s.draft.GetUntracked(); draft != "README.md" {
		t.Fatalf("draft %q", draft)
	}
}

// TestComposerSuggestionsScroll scrolls the list to the highlighted row as the keys move it past the rows in view.
func TestComposerSuggestionsScroll(t *testing.T) {
	var files []Suggestion
	for i := range 20 {
		files = append(files, file("f"+strconv.Itoa(i), "file"+strconv.Itoa(i)+".go"))
	}
	app, s := startSuggest(t, desktopEnv, files...)
	app.Type("id:composer", "@file")
	list := app.Find("role:listbox Files")
	if list.Content.Height <= list.Frame.Size.Height {
		t.Fatalf("content %v in a list %v tall: nothing to scroll", list.Content.Height, list.Frame.Size.Height)
	}
	app.Key("up")
	if y := app.Find("role:listbox Files").Offset.Y; y <= 0 {
		t.Fatalf("offset %v with the last row highlighted", y)
	}
	app.Key("enter")
	if draft := s.draft.GetUntracked(); draft != "file19.go" {
		t.Fatalf("draft %q", draft)
	}
}

// TestComposerSuggestions filters rows at the caret and accepts the selected row in the middle of the draft, the caret after it, without sending the message.
func TestComposerSuggestions(t *testing.T) {
	app, s := startSuggest(t, desktopEnv)
	app.Type("id:composer", "@re and more")
	app.Select("id:composer", 3, 3)
	app.Find("role:listbox Files")
	app.Find("text:README.md")
	app.Find("text:release.md")
	if !app.Find("role:combobox Message").Props.Expanded {
		t.Fatal("the editor is not expanded while the rows show")
	}
	changes := s.changes
	app.Key("down")
	app.Key("enter")
	if draft := s.draft.GetUntracked(); draft != "release.md and more" || s.changes != changes+1 || s.sends != 0 || app.Exists("id:composer-suggestions") {
		t.Fatalf("draft %q, %d changes, %d sends, list shown %v", draft, s.changes-changes, s.sends, app.Exists("id:composer-suggestions"))
	}
	if app.Find("role:combobox Message").Props.Expanded {
		t.Fatal("the editor stayed expanded")
	}
	if r := app.Find("id:composer").Selection; r.Start != 10 || r.End != 10 {
		t.Fatalf("selection %v", r)
	}
}

// TestComposerSuggestionsTapOnAPhone chooses a row by tapping it, as a phone's software keyboard sends no arrow keys: the list's taps leave the keyboard up and its rows take no focus, so the field keeps the focus.
func TestComposerSuggestionsTapOnAPhone(t *testing.T) {
	target := os.Getenv("NSGO_TEST_TARGET")
	if (runtime.GOOS == "ios" || runtime.GOOS == "android") && target == "" {
		t.Fatal("mobile mention acceptance needs NSGo's native test host, not a headless simulator process")
	}
	nativePhone := strings.HasPrefix(target, "ios") || strings.HasPrefix(target, "android")
	app, s := startSuggest(t, phoneEnv)
	if nativePhone {
		// Prove the real keyboard is present and the native dismissing tap works.
		app.Focus("id:composer")
		app.WaitUntil(10*time.Second, func() bool { return s.keyboardHeight.Load() > 0 })
		app.Press("id:keyboard-dismiss-tap")
		app.WaitUntil(10*time.Second, func() bool { return s.keyboardHeight.Load() == 0 && !app.Find("id:composer").Focused })
	}
	app.Type("id:composer", "@re")
	if nativePhone {
		app.WaitUntil(10*time.Second, func() bool { return s.keyboardHeight.Load() > 0 })
	}
	if taps := app.Find("role:listbox Files").Scroll.Behavior.KeyboardShouldPersistTaps; taps != core.KeyboardTapsHandled {
		t.Fatalf("KeyboardShouldPersistTaps = %v", taps)
	}
	if !app.Find("role:option README.md").Props.NoFocus {
		t.Fatal("a row takes the focus")
	}
	app.Press("role:option README.md")
	if draft := s.draft.GetUntracked(); draft != "README.md" || app.Exists("id:composer-suggestions") || !app.Find("id:composer").Focused {
		t.Fatalf("draft %q, list shown %v, field focused %v", draft, app.Exists("id:composer-suggestions"), app.Find("id:composer").Focused)
	}
	if nativePhone {
		// Observe through a keyboard dismissal animation, which can outlive Press.
		until := time.Now().Add(500 * time.Millisecond)
		app.WaitUntil(2*time.Second, func() bool {
			if s.keyboardHeight.Load() <= 0 || !app.Find("id:composer").Focused {
				t.Fatal("accepting a mention dismissed the software keyboard or blurred the field")
			}
			return time.Now().After(until)
		})
	}
}

// TestComposerSuggestionsPressDown accepts a row on a desktop as the button goes down, before the press could move the focus.
func TestComposerSuggestionsPressDown(t *testing.T) {
	app, s := startSuggest(t, desktopEnv)
	app.Type("id:composer", "@re")
	app.PressDown("role:option release.md")
	if draft := s.draft.GetUntracked(); draft != "release.md" || app.Exists("id:composer-suggestions") {
		t.Fatalf("draft %q, list shown %v", draft, app.Exists("id:composer-suggestions"))
	}
}

// TestComposerSuggestionsEscape closes the list and keeps the draft, which Return then sends.
func TestComposerSuggestionsEscape(t *testing.T) {
	app, s := startSuggest(t, desktopEnv)
	app.Type("id:composer", "@re")
	app.Key("escape")
	if app.Exists("id:composer-suggestions") || s.draft.GetUntracked() != "@re" {
		t.Fatalf("list shown %v, draft %q", app.Exists("id:composer-suggestions"), s.draft.GetUntracked())
	}
	app.Key("enter")
	if s.sends != 1 {
		t.Fatalf("sends = %d", s.sends)
	}
}

// TestComposerSuggestionsCloseWithTheFocus closes the list as another field takes the focus, whose Return is its own.
func TestComposerSuggestionsCloseWithTheFocus(t *testing.T) {
	app, s := startSuggest(t, desktopEnv)
	app.Type("id:composer", "@re")
	app.Type("id:other", "q")
	if app.Exists("id:composer-suggestions") {
		t.Fatal("the list stayed open")
	}
	app.Key("enter")
	if s.submitted != 1 || s.draft.GetUntracked() != "@re" {
		t.Fatalf("%d submits, draft %q", s.submitted, s.draft.GetUntracked())
	}
}

// TestComposerSuggestionsWithNoRows shows nothing for a query no row matches, and Return sends.
func TestComposerSuggestionsWithNoRows(t *testing.T) {
	app, s := startSuggest(t, desktopEnv)
	app.Type("id:composer", "ping @bob")
	if app.Exists("id:composer-suggestions") {
		t.Fatal("an empty list shows")
	}
	app.Key("enter")
	if s.sends != 1 {
		t.Fatalf("sends = %d", s.sends)
	}
}

// TestComposerSuggestionsFollowTheDraft closes the list as sending clears the draft, so Return does not bring the sent text back.
func TestComposerSuggestionsFollowTheDraft(t *testing.T) {
	app, s := startSuggest(t, desktopEnv)
	app.Type("id:composer", "hi @re")
	app.Find("id:composer-suggestions")
	app.Press("role:button Send")
	if s.sends != 1 || s.draft.GetUntracked() != "" || app.Exists("id:composer-suggestions") {
		t.Fatalf("%d sends, draft %q, list shown %v", s.sends, s.draft.GetUntracked(), app.Exists("id:composer-suggestions"))
	}
	app.Key("enter")
	if draft := s.draft.GetUntracked(); draft != "" {
		t.Fatalf("draft %q", draft)
	}
}

// triggerStage is a composer with Suggest's files after "@" and Triggers for commands after "/" at the draft's start, skills after "$" and issues after "#", whose rows attach the issue instead of inserting it.
type triggerStage struct {
	// attached is the issues attached, joined by commas.
	draft, attached *core.Signal[string]
	accepted        []string
	changes         int
	sent            []string
}

func startTriggers(t *testing.T) (*nsgotest.App, *triggerStage) {
	t.Helper()
	s := &triggerStage{}
	matching := func(rows ...Suggestion) func(string) []Suggestion {
		return func(query string) []Suggestion {
			var out []Suggestion
			for _, row := range rows {
				if strings.HasPrefix(row.Label, query) {
					out = append(out, row)
				}
			}
			return out
		}
	}
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		s.draft, s.attached = core.NewSignal(cx, ""), core.NewSignal(cx, "")
		return Composer{Draft: s.draft.Get, OnDraftChange: func(v string) { s.changes++; s.draft.Set(v) }, Label: "Message", SendLabel: "Send", SuggestLabel: "Files", SuggestSeveral: true,
			OnSend:         func() { s.sent = append(s.sent, s.draft.GetUntracked()); s.draft.Set("") },
			Suggest:        matching(file("readme", "README.md")),
			Attachments:    func(*core.Scope) core.Node { return core.Text{ContentFunc: s.attached.Get} },
			HasAttachments: func() bool { return s.attached.Get() != "" },
			Triggers: []Trigger{
				{Text: "/", AtStart: true, Label: "Commands", Suggest: matching(Suggestion{ID: "review", Label: "review", Insert: "/review "})},
				{Text: "$", Label: "Skills", Suggest: matching(Suggestion{ID: "deploy", Label: "deploy"})},
				{Text: "#", Label: "Issues", Suggest: matching(Suggestion{ID: "issue-12", Label: "12 Crash"}, Suggestion{ID: "issue-13", Label: "13 Leak"}),
					OnAccept: func(row Suggestion, index int) string {
						s.accepted = append(s.accepted, row.ID+"@"+strconv.Itoa(index))
						s.attached.Update(func(ids string) string { return strings.TrimPrefix(ids+","+row.ID, ",") })
						return ""
					}},
			}}
	})
	return app, s
}

// TestComposerTriggers opens each trigger's own list under its label, a command's only at the draft's start, and inserts the chosen row.
func TestComposerTriggers(t *testing.T) {
	app, s := startTriggers(t)
	for _, tc := range []struct{ typed, list, row string }{{"/re", "Commands", "review"}, {"@RE", "Files", "README.md"}, {"$de", "Skills", "deploy"}, {"#1", "Issues", "12 Crash"}} {
		app.Clear("id:composer")
		app.Type("id:composer", tc.typed)
		app.Find("role:listbox " + tc.list)
		app.Find("role:option " + tc.row)
		if !app.Find("role:combobox Message").Props.Expanded {
			t.Fatalf("%s: the editor is not expanded", tc.typed)
		}
	}
	app.Clear("id:composer")
	app.Type("id:composer", "see /re")
	if app.Exists("id:composer-suggestions") {
		t.Fatal("a command's list opened after the draft's start")
	}
	app.Clear("id:composer")
	app.Type("id:composer", "/re")
	app.Key("enter")
	if draft := s.draft.GetUntracked(); draft != "/review " || len(s.sent) != 0 || app.Exists("id:composer-suggestions") {
		t.Fatalf("draft %q, sent %q, list shown %v", draft, s.sent, app.Exists("id:composer-suggestions"))
	}
	app.Type("id:composer", "$de")
	app.Key("tab")
	if draft := s.draft.GetUntracked(); draft != "/review deploy" {
		t.Fatalf("draft %q", draft)
	}
}

// TestComposerTriggerSendsACommand sends a command with Return when no rows show for it, as with a query no row matches or an argument after it.
func TestComposerTriggerSendsACommand(t *testing.T) {
	app, s := startTriggers(t)
	app.Type("id:composer", "/clear")
	if app.Exists("id:composer-suggestions") {
		t.Fatal("an empty list shows")
	}
	app.Key("enter")
	app.Type("id:composer", "/review main")
	app.Key("enter")
	if want := []string{"/clear", "/review main"}; !slices.Equal(s.sent, want) {
		t.Fatalf("sent %q, want %q", s.sent, want)
	}
}

// TestComposerTriggerOnAccept attaches the chosen issue instead of inserting it: OnAccept hears the row once, and its "" leaves the draft without the trigger and the query, the editor collapsed and nothing sent.
func TestComposerTriggerOnAccept(t *testing.T) {
	app, s := startTriggers(t)
	app.Type("id:composer", "fix #1 now")
	app.Select("id:composer", 6, 6)
	changes := s.changes
	app.Key("down")
	app.Key("enter")
	if draft := s.draft.GetUntracked(); draft != "fix  now" || s.changes != changes+1 || len(s.sent) != 0 || app.Exists("id:composer-suggestions") {
		t.Fatalf("draft %q, %d changes, sent %q, list shown %v", draft, s.changes-changes, s.sent, app.Exists("id:composer-suggestions"))
	}
	if r := app.Find("id:composer").Selection; r.Start != 4 || r.End != 4 {
		t.Fatalf("selection %v", r)
	}
	if app.Find("role:combobox Message").Props.Expanded {
		t.Fatal("the editor stayed expanded")
	}
	if want := []string{"issue-13@1"}; !slices.Equal(s.accepted, want) || s.attached.GetUntracked() != "issue-13" {
		t.Fatalf("accepted %q, attached %q", s.accepted, s.attached.GetUntracked())
	}
	app.Find("text:issue-13")
	app.Select("id:composer", 8, 8)
	app.Type("id:composer", " #")
	app.Press("role:option 12 Crash")
	if want := []string{"issue-13@1", "issue-12@0"}; !slices.Equal(s.accepted, want) || s.draft.GetUntracked() != "fix  now " {
		t.Fatalf("accepted %q, draft %q", s.accepted, s.draft.GetUntracked())
	}
}

// TestComposerTakesSeveralRows attaches two issues and inserts a file for one query each time the command key is down, and sends nothing.
func TestComposerTakesSeveralRows(t *testing.T) {
	app, s := startTriggers(t)
	app.Type("id:composer", "fix #1")
	app.Key("mod+enter")
	app.Key("down")
	app.Key("mod+enter")
	if want := []string{"issue-12@0", "issue-13@1"}; !slices.Equal(s.accepted, want) || s.draft.GetUntracked() != "fix #1" || len(s.sent) != 0 || !app.Exists("id:composer-suggestions") {
		t.Fatalf("accepted %q, draft %q, sent %q, list shown %v", s.accepted, s.draft.GetUntracked(), s.sent, app.Exists("id:composer-suggestions"))
	}
	app.Key("enter")
	if s.draft.GetUntracked() != "fix " || app.Exists("id:composer-suggestions") {
		t.Fatalf("draft %q, list shown %v after Return", s.draft.GetUntracked(), app.Exists("id:composer-suggestions"))
	}
}

// TestComposerFooterHidesWithKeyboard leaves the footer out while the
// software keyboard shows.
func TestComposerFooterHidesWithKeyboard(t *testing.T) {
	app := start(t, phoneEnv, func(cx *core.Scope) core.Node {
		return Composer{Label: "Message", SendLabel: "Send", Footer: func(*core.Scope) core.Node { return ui.Button{Text: "Project"} }}
	})
	if !app.Exists("role:button Project") {
		t.Fatal("footer missing without the keyboard")
	}
	e := phoneEnv
	e.KeyboardHeight = 300
	app.SetEnvironment(e)
	if app.Exists("role:button Project") {
		t.Fatal("footer shows over the keyboard")
	}
	app.SetEnvironment(phoneEnv)
	if !app.Exists("role:button Project") {
		t.Fatal("footer stays away after the keyboard")
	}
}

// TestChipYields shortens a yielding chip before the one beside it.
func TestChipYields(t *testing.T) {
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		measured := Chip{Text: "High", OnPress: func() {}, TestID: "measured"}
		return core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{measured}},
			core.View{Style: core.Style{Direction: core.Row, Width: core.Pt(150), Gap: 4}, Children: []core.Node{
				Chip{Text: "A rather long model name that cannot fit", Yield: true, OnPress: func() {}, TestID: "yielding"},
				Chip{Text: "High", OnPress: func() {}, TestID: "other"},
			}},
		}}
	})
	whole := app.Find("id:measured").Frame.Size.Width
	other, yielding := app.Find("id:other").Frame.Size.Width, app.Find("id:yielding").Frame.Size.Width
	if other != whole {
		t.Fatalf("other chip = %v, want %v", other, whole)
	}
	if yielding+other+4 > 150 {
		t.Fatalf("chips = %v and %v in 150", yielding, other)
	}
}

// TestPickerChooses checks the options a query leaves and choosing one.
func TestPickerChooses(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app := start(t, e, func(cx *core.Scope) core.Node {
			v := core.NewSignal(cx, "a")
			return Picker{Label: v.Get, Selected: v.Get, OnChange: v.Set, SearchLabel: "Search", EmptyText: "None", Searchable: 1, TestID: "picker",
				Options: []Option{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta", Group: "Second"}}}
		})
		app.Press("id:picker")
		app.Press("role:button Beta")
		app.Find("text:b")
		if app.Exists("role:button Alpha") {
			t.Fatal("choosing kept the popover open")
		}
	})
}

// TestEffortStaysOpen checks a press on the bar picks its level and
// keeps the panel.
func TestEffortStaysOpen(t *testing.T) {
	chosen := ""
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		v := core.NewSignal(cx, "off")
		return EffortPicker{Label: "Effort", Selected: v.Get, OnChange: func(id string) { chosen = id; v.Set(id) }, Off: true, TestID: "effort",
			Levels: []Option{{ID: "off", Label: "Off"}, {ID: "low", Label: "Low"}, {ID: "max", Label: "Top"}}}
	})
	app.Press("id:effort")
	track := app.Find("id:effort-bar").Children[0]
	app.Touch("view:"+strconv.Itoa(int(track.ID)), core.Point{X: track.Frame.Size.Width / 2, Y: 2}).Lift()
	app.Advance(time.Second)
	if chosen != "low" || !app.Exists("id:effort-bar") {
		t.Fatalf("chose %q, want the middle level with the panel open", chosen)
	}
}

// TestEffortNamesFitAtFontScale gives each level's name the room it takes at the user's text size.
func TestEffortNamesFitAtFontScale(t *testing.T) {
	e := desktopEnv
	e.FontScale = 2
	var needed float32
	app := start(t, e, func(cx *core.Scope) core.Node {
		needed = cx.MeasureText("Extended", core.Font{Size: 23, Weight: ui.Semibold}).Width
		return EffortPicker{Label: "Effort", Selected: func() string { return "low" }, TestID: "effort", Levels: []Option{{ID: "low", Label: "Low"}, {ID: "long", Label: "Extended"}, {ID: "max", Label: "Top"}}}
	})
	app.Press("id:effort")
	app.Settle()
	if got := app.Find("text:Extended").Frame.Size.Width; float32(got) < needed {
		t.Fatalf("a name that takes %v has %v of room", needed, got)
	}
}

// TestEffortKeys moves the level with the keys, the bar's thumb taking the
// focus as the panel opens, and assistive technology hears the level's name.
func TestEffortKeys(t *testing.T) {
	chosen := ""
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		v := core.NewSignal(cx, "off")
		return EffortPicker{Label: "Effort", Selected: v.Get, OnChange: func(id string) { chosen = id; v.Set(id) }, TestID: "effort",
			Levels: []Option{{ID: "off", Label: "Off"}, {ID: "low", Label: "Low"}, {ID: "max", Label: "Top"}}}
	})
	app.Press("id:effort")
	app.Settle()
	app.Key("end")
	if chosen != "max" {
		t.Fatalf("End chose %q", chosen)
	}
	if got := app.Find("role:adjustable").Props.Value.Text; got != "Top" {
		t.Fatalf("the thumb reads %q", got)
	}
}

// TestPickerLeavesNoFill checks the trigger returns to rest once the
// pointer has left while its popover was open.
func TestPickerLeavesNoFill(t *testing.T) {
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		v := core.NewSignal(cx, "a")
		return Picker{Label: v.Get, Selected: v.Get, OnChange: v.Set, TestID: "picker",
			Options: []Option{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}}}
	})
	rest := app.Find("id:picker").Style.Background
	app.Hover("id:picker")
	app.Press("id:picker")
	app.HoverOut()
	app.Press("role:button Beta")
	if got := app.Find("id:picker").Style.Background; got != rest {
		t.Fatalf("background after closing = %x, want %x", got, rest)
	}
}

// TestFloatingMargin lets a footer stand in the safe area, and the keyboard
// replace the safe area.
func TestFloatingMargin(t *testing.T) {
	e := phoneEnv
	e.SafeArea = core.Edges{Bottom: 34}
	var withFooter, without core.Points
	start(t, e, func(cx *core.Scope) core.Node {
		withFooter, without = FloatingMargin(cx, FooterHeight), FloatingMargin(cx, 0)
		return core.View{}
	})
	if withFooter != 14 || without != 42 {
		t.Fatalf("margins %v and %v", withFooter, without)
	}
}

// TestQuotaPace marks a row's pace across its bar, in the panel and the
// summary, and leaves a bar without one alone.
func TestQuotaPace(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		rows := []QuotaRow{{Label: "5-hour limit", Value: "60% left", Fraction: 0.6, Pace: 0.25}, {Label: "Weekly", Value: "90% left", Fraction: 0.9}}
		app := start(t, e, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(300)}, Children: []core.Node{
				core.View{TestID: "panel", Children: []core.Node{Quota{ID: "demo", Title: "Account", Rows: func() []QuotaRow { return rows }}}},
				core.View{TestID: "summary", Style: core.Style{Direction: core.Row}, Children: []core.Node{QuotaSummary{Label: "Limits", Row: func() QuotaRow { return rows[0] }}}},
			}}
		})
		for _, id := range []string{"panel", "summary"} {
			var marks []core.DrawOp
			for _, v := range quotaViews(app.Find(id)) {
				for _, op := range v.Ops {
					if op.Kind == core.DrawRoundRect {
						marks = append(marks, op)
						if bar := v.Frame.Size.Width; op.X+op.W/2 != float32(bar)/4 || op.H != float32(v.Frame.Size.Height) {
							t.Errorf("%s mark at %v of %v, want a quarter across", id, op.X+op.W/2, bar)
						}
					}
				}
			}
			if len(marks) != 1 {
				t.Errorf("%s draws %d marks, want 1", id, len(marks))
			}
		}
	})
}

func quotaViews(v *nsgotest.View) []*nsgotest.View {
	out := []*nsgotest.View{v}
	for _, c := range v.Children {
		out = append(out, quotaViews(c)...)
	}
	return out
}

// The system's glass draws its own rim on macOS, iOS and Windows, but not on the watch or in a web build that runs as them.
func TestChatGlassEdge(t *testing.T) {
	rim := core.RGB(0x123456)
	for _, tc := range []struct {
		env  core.Environment
		want core.Color
	}{
		{desktopEnv, core.Transparent},
		{core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Simulated: true}, rim},
		{core.Environment{OS: core.OSIOS, Idiom: core.IdiomWatch}, rim},
		{core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}, rim},
	} {
		var got core.Color
		nsgotest.Start(t, func(cx *core.Scope) core.Node {
			got = chatGlassEdge(cx, rim)
			return core.View{}
		}, nsgotest.Environment(tc.env))
		if got != tc.want {
			t.Errorf("%s, idiom %v, simulated %v: edge %v", tc.env.OS, tc.env.Idiom, tc.env.Simulated, got)
		}
	}
}

func TestChatPopupSurfaceOpaqueElsewhereAndMenuGlassOnMacOS(t *testing.T) {
	for _, tc := range []struct {
		name  string
		env   core.Environment
		glass bool
	}{
		{"macos", desktopEnv, true},
		{"macos simulated", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US", Simulated: true}, false},
		{"windows", core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Locale: "en-US"}, false},
		{"linux", core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, Locale: "en-US"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var surface core.Color
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				surface = cx.Palette().Surface
				return Picker{
					TestID:   "picker",
					Label:    func() string { return "Model" },
					Selected: func() string { return "a" },
					Options:  []Option{{ID: "a", Label: "Alpha"}},
				}
			}, nsgotest.Environment(tc.env))
			app.Press("id:picker")
			popup := app.Find("role:dialog").Style
			if tc.glass {
				if popup.Background != ui.Alpha(surface, 0.45) || popup.Material != core.BackdropRegular ||
					popup.Glass != core.GlassNone || popup.Effects == nil || len(popup.Effects.BackdropFilters) != 1 {
					t.Fatalf("macOS chat popup = %+v, want macOS menu glass", popup)
				}
				return
			}
			if popup.Background != surface || popup.Material != 0 || popup.Glass != core.GlassNone ||
				(popup.Effects != nil && len(popup.Effects.BackdropFilters) != 0) {
				t.Fatalf("%s chat popup = %+v, want opaque surface %#x with no backdrop", tc.name, popup, surface)
			}
		})
	}
}

// historyStage is a Conversation of 160-point turns keyed by number, the last of which grows as a reply streams.
type historyStage struct {
	app   *nsgotest.App
	state *ConversationState
	turns *core.Signal[[]int]
	reply *core.Signal[core.Points]
	refs  map[int]*core.Ref
	loads int
	// onLoad, when set, runs in the start callback after counting it.
	onLoad func()
}

func startHistory(t *testing.T) *historyStage {
	t.Helper()
	h := &historyStage{refs: map[int]*core.Ref{}}
	h.app = start(t, desktopEnv, func(cx *core.Scope) core.Node {
		h.state = NewConversationState(cx)
		recent := make([]int, 20)
		for i := range recent {
			recent[i] = 100 + i
		}
		h.turns, h.reply = core.NewSignalFunc(cx, recent, nil), core.NewSignal(cx, core.Points(40))
		turns := core.Each(h.turns.Get, func(n int) int { return n }, func(cx *core.Scope, n func() int, _ func() int) core.Node {
			ref := &core.Ref{}
			h.refs[n()] = ref
			return core.View{Ref: ref, TestID: "turn-" + strconv.Itoa(n()), Style: core.Style{Height: core.Pt(160)}, Children: []core.Node{core.Text{Content: "Turn " + strconv.Itoa(n())}}}
		})
		reply := core.View{TestID: "reply", StyleFunc: func() core.Style { return core.Style{Height: core.Pt(h.reply.Get())} }}
		return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{Conversation{State: h.state, JumpLabel: "Latest", TestID: "transcript",
			OnLoadMoreAtStart: func() {
				h.loads++
				if h.onLoad != nil {
					h.onLoad()
				}
			}, Children: []core.Node{turns, reply}}}}
	})
	return h
}

// scroll is the transcript's scroll view.
func (h *historyStage) scroll() *nsgotest.View {
	v := h.app.Find("id:turn-119")
	for v.Kind != nsgotest.KindScroll {
		v = v.Parent
	}
	return v
}

// The start callback runs once as the user scrolls near the start, and again only after the user left that zone and came back; not as the transcript opens at its end.
func TestConversationLoadsMoreAtStartOncePerApproach(t *testing.T) {
	h := startHistory(t)
	if !h.state.AtLatest() || h.loads != 0 {
		t.Fatalf("opened following %v with %d loads, want following and none", h.state.AtLatest(), h.loads)
	}
	end := h.scroll().Offset.Y
	h.app.Scroll("id:transcript", -(end - 400))
	if h.loads != 1 {
		t.Fatalf("%d loads within a viewport of the start, want 1", h.loads)
	}
	h.app.Scroll("id:transcript", -300)
	if h.loads != 1 {
		t.Fatalf("%d loads scrolling on within the zone, want 1", h.loads)
	}
	h.app.Scroll("id:transcript", 1200)
	h.app.Scroll("id:transcript", -1150)
	if h.loads != 2 {
		t.Fatalf("%d loads after leaving the zone and coming back, want 2", h.loads)
	}
}

// prependTurns puts n turns before the first.
func (h *historyStage) prependTurns(n int) {
	h.turns.Update(func(turns []int) []int {
		older := make([]int, 0, n+len(turns))
		for i := n; i > 0; i-- {
			older = append(older, turns[0]-i)
		}
		return append(older, turns...)
	})
}

// Scrolled to the top, the start callback runs, and the older turns it puts before the others leave the turn read in place, past the transcript's padding.
func TestConversationLoadsOlderTurnsAtTheTopInPlace(t *testing.T) {
	h := startHistory(t)
	h.onLoad = func() {
		if h.loads == 1 {
			h.prependTurns(5)
		}
	}
	h.app.Post(func() { h.state.Scroll().ScrollTo(core.Point{}, false) })
	h.app.Settle()
	if h.loads != 1 {
		t.Fatalf("%d loads at the top, want 1", h.loads)
	}
	if !h.app.Exists("id:turn-95") {
		t.Fatal("the older turns did not arrive")
	}
	viewport, turn := h.scroll().WindowFrame(), h.app.Find("id:turn-100").WindowFrame()
	if math.Abs(float64(turn.Origin.Y-(viewport.Origin.Y+22))) > 1 {
		t.Fatalf("turn 100 at %v, want where it was read, 22 points into the viewport at %v", turn.Origin.Y, viewport.Origin.Y)
	}
}

// A page of older turns too short to leave the start's zone asks for the next, as the transcript's height changed while it stayed there.
func TestConversationLoadsAgainAfterAShortPage(t *testing.T) {
	h := startHistory(t)
	h.onLoad = func() { h.prependTurns(1) }
	// The user lands at the top in one move and stays there.
	h.app.Post(func() { h.state.Scroll().ScrollTo(core.Point{}, false) })
	h.app.Settle()
	// Each page of one turn and its gap moves the anchored transcript 208 points down, so the fourth leaves the 600-point zone.
	if h.loads != 3 {
		t.Fatalf("%d loads, want 3: one at the top and one per page that left the transcript within a viewport of its start", h.loads)
	}
	if got := h.scroll().Offset.Y; got <= 600 {
		t.Fatalf("offset %v, want past the zone once the loads stopped", got)
	}
}

// A transcript that still fits asks for older turns again as each page arrives, though it does not scroll.
func TestConversationLoadsAgainWhileItFits(t *testing.T) {
	loads := 0
	var turns *core.Signal[[]int]
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		state := NewConversationState(cx)
		turns = core.NewSignalFunc(cx, []int{100}, nil)
		each := core.Each(turns.Get, func(n int) int { return n }, func(cx *core.Scope, n func() int, _ func() int) core.Node {
			return core.View{TestID: "turn-" + strconv.Itoa(n()), Style: core.Style{Height: core.Pt(60)}}
		})
		return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{Conversation{State: state, JumpLabel: "Latest", TestID: "transcript",
			OnLoadMoreAtStart: func() {
				loads++
				if loads < 3 {
					turns.Update(func(t []int) []int { return append([]int{t[0] - 1}, t...) })
				}
			}, Children: []core.Node{each}}}}
	})
	app.Settle()
	if loads != 3 || !app.Exists("id:turn-98") {
		t.Fatalf("%d loads with %v, want 3: one as it opened fitting and one per page that left it fitting", loads, turns.GetUntracked())
	}
}

// Turns prepended while the user reads in the middle leave the turn read in place.
func TestConversationKeepsTheTurnReadAsOlderTurnsArrive(t *testing.T) {
	h := startHistory(t)
	h.app.Scroll("id:transcript", -1000)
	read := ""
	viewport := h.scroll().WindowFrame()
	for n := 100; n < 120; n++ {
		if b := h.app.Find("id:turn-" + strconv.Itoa(n)).WindowFrame(); b.Origin.Y >= viewport.Origin.Y {
			read = "id:turn-" + strconv.Itoa(n)
			break
		}
	}
	before := h.app.Find(read).WindowFrame()
	h.app.Post(func() {
		h.turns.Update(func(turns []int) []int { return append([]int{90, 91, 92, 93, 94}, turns...) })
	})
	h.app.Settle()
	if got := h.app.Find(read).WindowFrame(); math.Abs(float64(got.Origin.Y-before.Origin.Y)) > 1 {
		t.Fatalf("%s moved from %v to %v as older turns arrived", read, before.Origin.Y, got.Origin.Y)
	}
}

// A transcript that follows its end stays there as what is below it, such as a composer, grows and shrinks, and one the user scrolled up keeps its place.
func TestConversationKeepsTheEndAsItsViewportChanges(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func(s *ConversationState, turns []core.Node) core.Node
	}{
		{"plain", func(s *ConversationState, turns []core.Node) core.Node {
			return Conversation{State: s, JumpLabel: "Latest", TestID: "transcript", Children: turns}
		}},
		{"floating", func(s *ConversationState, turns []core.Node) core.Node {
			return FloatingConversation{State: s, JumpLabel: "Latest", TestID: "transcript", Children: turns}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var state *ConversationState
			var dock *core.Signal[core.Points]
			app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
				state, dock = NewConversationState(cx), core.NewSignal(cx, core.Points(80))
				turns := make([]core.Node, 20)
				for i := range turns {
					turns[i] = core.View{TestID: "turn-" + strconv.Itoa(i), Style: core.Style{Height: core.Pt(160)}}
				}
				return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{
					tc.build(state, turns),
					core.View{Style: core.Style{FlexShrink: core.NoShrink}, StyleFunc: func() core.Style { return core.Style{Height: core.Pt(dock.Get())} }},
				}}
			})
			below := func() core.Points {
				last, viewport := app.Find("id:turn-19").WindowFrame(), app.Find("id:transcript").WindowFrame()
				return viewport.Origin.Y + viewport.Size.Height - last.Origin.Y - last.Size.Height
			}
			resize := func(height core.Points) {
				app.Post(func() { dock.Set(height) })
				app.Settle()
			}
			room := below()
			if room < 0 {
				t.Fatalf("the last turn ends %v below the viewport as the transcript opens", -room)
			}
			for _, height := range []core.Points{240, 400, 80} {
				resize(height)
				if got := below(); math.Abs(float64(got-room)) > 1 || !state.AtLatest() {
					t.Fatalf("with %v below the transcript its last turn has %v of room, want %v; at the latest turn: %v", height, got, room, state.AtLatest())
				}
			}
			app.Scroll("id:transcript", -900)
			top := app.Find("id:turn-10").WindowFrame().Origin.Y
			resize(240)
			if got := app.Find("id:turn-10").WindowFrame().Origin.Y; math.Abs(float64(got-top)) > 1 || state.AtLatest() {
				t.Fatalf("a transcript scrolled up moved from %v to %v; at the latest turn: %v", top, got, state.AtLatest())
			}
		})
	}
}

// After StopFollowing, a turn revealed while a reply streams stays in view as the reply grows, and the jump button shows.
func TestConversationStopFollowingKeepsARevealedTurn(t *testing.T) {
	h := startHistory(t)
	h.app.Post(func() { h.reply.Set(400) })
	h.app.Settle()
	if !h.state.AtLatest() {
		t.Fatal("the transcript stopped following as the reply grew")
	}
	h.app.Post(func() {
		h.state.StopFollowing()
		h.refs[105].Reveal(core.RevealOptions{Vertical: core.ScrollAlignStart})
	})
	h.app.Settle()
	for _, height := range []core.Points{800, 1600} {
		h.app.Post(func() { h.reply.Set(height) })
		h.app.Settle()
	}
	viewport, turn := h.scroll().WindowFrame(), h.app.Find("id:turn-105").WindowFrame()
	if turn.Origin.Y < viewport.Origin.Y-1 || turn.Origin.Y+turn.Size.Height > viewport.Origin.Y+viewport.Size.Height+1 {
		t.Fatalf("turn 105 at %v left the viewport %v as the reply grew", turn, viewport)
	}
	if !h.app.Exists("label:Latest") {
		t.Fatal("the jump button does not show")
	}
}

// TestActivityDetailFollowsContent: an expanded running activity
// whose app rebuilds its Activity (same ID) with new Content shows
// the new content, as its header does, without a close/reopen.
func TestActivityDetailFollowsContent(t *testing.T) {
	var out *core.Signal[string]
	var mono *core.Signal[bool]
	var maxH *core.Signal[core.Points]
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		out = core.NewSignal(cx, "Output1")
		mono = core.NewSignal(cx, false)
		maxH = core.NewSignal(cx, core.Points(0))
		state := NewConversationState(cx)
		return Turn{Status: func() Status { return Running }, Conversation: state,
			HasFinal: func() bool { return false },
			Steps: func() []Step {
				txt, m, h := out.Get(), mono.Get(), maxH.Get()
				return []Step{{ID: "work", Title: "Ran it", Activities: []Activity{{ID: "read", Action: "Read", Detail: "main.go", Status: Running, Mono: m, MaxHeight: h,
					Content: func(*core.Scope) core.Node {
						if txt == "TALL" {
							kids := make([]core.Node, 0, 41)
							for range 40 {
								kids = append(kids, core.Text{Content: "x"})
							}
							return core.View{Children: append(kids, core.Text{Content: "tail"})}
						}
						return core.Text{Content: txt}
					}}}}}
			}}
	})
	app.Press("role:button Read main.go")
	app.Find("text:Output1")
	out.Set("Output2")
	app.Settle()
	if app.Exists("text:Output1") || !app.Exists("text:Output2") {
		t.Fatalf("expanded detail stale: Output1 exists=%v Output2 exists=%v, want only Output2",
			app.Exists("text:Output1"), app.Exists("text:Output2"))
	}
	// A Mono-only swap (same content) reaches the detail's style.
	mono.Set(true)
	app.Settle()
	if f := app.Find("text:Output2").TextStyle.Font; f.Family != core.FontMonospace || f.Size != 12 {
		t.Fatalf("detail font after Mono swap = %+v, want monospace 12", f)
	}
	// With tall content the scroll view sits at the 400 default;
	// a MaxHeight-only swap then bounds it to exactly that height.
	scrollHeight := func() core.Points {
		v := app.Find("text:tail")
		for v != nil && v.Kind != nsgotest.KindScroll {
			v = v.Parent
		}
		if v == nil {
			t.Fatal("no scroll ancestor for the detail content")
		}
		return v.Bounds().Size.Height
	}
	out.Set("TALL")
	app.Settle()
	if h := scrollHeight(); h <= 90 {
		t.Fatalf("tall detail scroll height = %v, want above the coming 90 bound", h)
	}
	maxH.Set(90)
	app.Settle()
	if h := scrollHeight(); h != 90 {
		t.Fatalf("detail scroll height after MaxHeight swap = %v, want 90", h)
	}
	// Reverting Mono restores the default body font.
	mono.Set(false)
	app.Settle()
	if f := app.Find("text:tail").TextStyle.Font; f.Family == core.FontMonospace || f.Size != ui.TypeBody.FontSize {
		t.Fatalf("detail font after Mono cleared = %+v, want non-monospace size %v", f, ui.TypeBody.FontSize)
	}
}

// TestActivityDetailDisposesOnUpdateNilAndRemoval verifies that an open
// activity detail disposes its previous content scope on replacement, closes
// cleanly when Content becomes nil, and disposes cleanly when its activity is
// removed while another open activity stays intact.
func TestActivityDetailDisposesOnUpdateNilAndRemoval(t *testing.T) {
	var activities *core.Signal[[]Activity]
	cleanups := 0
	makeContent := func(label string) View {
		return func(cx *core.Scope) core.Node {
			cx.Cleanup(func() { cleanups++ })
			return core.Text{Content: label}
		}
	}
	app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		activities = core.NewSignalFunc(cx, []Activity{
			{ID: "a1", Action: "Read", Detail: "one.go", Status: Running, Content: makeContent("First-1")},
			{ID: "a2", Action: "Read", Detail: "two.go", Status: Running, Content: makeContent("Second-1")},
		}, nil)
		state := NewConversationState(cx)
		return Turn{Status: func() Status { return Running }, Conversation: state,
			HasFinal: func() bool { return false },
			Steps: func() []Step {
				return []Step{{ID: "work", Title: "Ran it", Activities: activities.Get()}}
			}}
	})
	app.Press("role:button Read one.go")
	app.Press("role:button Read two.go")
	app.Find("text:First-1")
	app.Find("text:Second-1")
	if cleanups != 0 {
		t.Fatalf("cleanups after opening = %d, want 0", cleanups)
	}
	// Updating a1 disposes its previous content scope before mounting the new one.
	activities.Set([]Activity{
		{ID: "a1", Action: "Read", Detail: "one.go", Status: Running, Content: makeContent("First-2")},
		{ID: "a2", Action: "Read", Detail: "two.go", Status: Running, Content: makeContent("Second-1")},
	})
	app.Settle()
	if app.Exists("text:First-1") || !app.Exists("text:First-2") || !app.Exists("text:Second-1") {
		t.Fatalf("after update: First-1=%v First-2=%v Second-1=%v",
			app.Exists("text:First-1"), app.Exists("text:First-2"), app.Exists("text:Second-1"))
	}
	if cleanups != 2 {
		t.Fatalf("cleanups after replacing both activities = %d, want 2", cleanups)
	}
	// Clearing a1's Content closes its detail and disposes its content scope.
	activities.Set([]Activity{
		{ID: "a1", Action: "Read", Detail: "one.go", Status: Completed, Content: nil},
		{ID: "a2", Action: "Read", Detail: "two.go", Status: Running, Content: makeContent("Second-2")},
	})
	app.Settle()
	if app.Exists("text:First-2") || !app.Exists("text:Second-2") {
		t.Fatalf("after clearing a1 Content: First-2=%v Second-2=%v",
			app.Exists("text:First-2"), app.Exists("text:Second-2"))
	}
	if cleanups != 4 {
		t.Fatalf("cleanups after clearing a1 Content = %d, want 4", cleanups)
	}
	// Removing a2 while its detail is open disposes it with no stale content.
	activities.Set([]Activity{
		{ID: "a1", Action: "Read", Detail: "one.go", Status: Completed, Content: nil},
	})
	app.Settle()
	if app.Exists("text:Second-2") {
		t.Fatal("removed activity detail still present")
	}
	if cleanups != 5 {
		t.Fatalf("cleanups after removing a2 = %d, want 5", cleanups)
	}
}
