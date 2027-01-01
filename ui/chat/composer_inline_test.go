package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// near reports whether two lengths are the same but for rounding: a phone's screen has no whole number of pixels in a point, so borders and rows, each rounded to a pixel, add up to most of a point more or less.
func near(a, b core.Points) bool { return max(a-b, b-a) < 1 }

// inlineSlot is a 26-point control of a ComposerInline, as an IconAction is.
func inlineSlot(id string) View {
	return func(*core.Scope) core.Node {
		return core.View{TestID: id, Style: core.Style{Width: core.Pt(26), Height: core.Pt(26)}}
	}
}

// startInline runs a ComposerInline 320 points wide, over a plain draft or a token one.
func startInline(t *testing.T, e core.Environment, tokens bool, c Composer) (*nsgotest.App, func(string)) {
	t.Helper()
	var set func(string)
	app := start(t, e, func(cx *core.Scope) core.Node {
		c.Variant, c.TestID, c.Label, c.SendLabel, c.StopLabel = ComposerInline, "c", "Message", "Send", "Stop"
		if tokens {
			draft := core.NewSignalFunc(cx, Draft{}, Draft.Equal)
			c.Tokens, c.OnTokensChange = draft.Get, draft.Set
			set = func(s string) { draft.Set(DraftText(s)) }
		} else {
			draft := core.NewSignal(cx, "")
			c.Draft, c.OnDraftChange = draft.Get, draft.Set
			set = draft.Set
		}
		return core.View{Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{c}}
	})
	return app, func(s string) {
		app.Post(func() { set(s) })
		app.Settle()
	}
}

// TestComposerInlineGrowsWithItsDraft checks the one row at rest, and that it grows by lines up to MaxLines with the controls beside the last one, and shrinks back.
func TestComposerInlineGrowsWithItsDraft(t *testing.T) {
	for _, tokens := range []bool{false, true} {
		t.Run(map[bool]string{false: "text", true: "tokens"}[tokens], func(t *testing.T) {
			each(t, func(t *testing.T, e core.Environment) {
				app, set := startInline(t, e, tokens, Composer{MaxLines: 4, Accessory: inlineSlot("accessory"), Trailing: inlineSlot("trailing")})
				for _, tc := range []struct {
					name, draft string
					min, max    core.Points
				}{
					{"empty", "", 40, 40},
					{"one line", "Hello", 40, 40},
					{"two lines", "Hello\nthere", 60, 60},
					{"a line just broken", "Hello\n", 60, 60},
					{"many lines", strings.Repeat("line\n", 30), 100, 100},
					{"a long word", strings.Repeat("w", 60), 60, 100},
					{"CJK", strings.Repeat("输入一条消息", 6), 60, 100},
					{"emptied", "", 40, 40},
				} {
					set(tc.draft)
					card := app.Find("id:c").Bounds()
					if h := card.Size.Height; h <= tc.min-1 || h >= tc.max+1 {
						t.Errorf("%s: %v high, want %v to %v", tc.name, h, tc.min, tc.max)
					}
					input := app.Find("id:c-input")
					if tokens {
						// The input is a hidden one at the caret, inside the editor.
						input = input.Parent
					}
					editor, send := input.Bounds(), app.Find("role:button Send").Bounds()
					bottom := card.Origin.Y + card.Size.Height - 7
					if got := editor.Origin.Y + editor.Size.Height; !near(got, bottom) {
						t.Errorf("%s: the editor ends at %v, want %v", tc.name, got, bottom)
					}
					left := card.Origin.X
					for _, f := range []core.Bounds{app.Find("id:accessory").Bounds(), editor, app.Find("id:trailing").Bounds(), send} {
						if f.Origin.X <= left-1 {
							t.Errorf("%s: a control starts at %v, over what ends at %v", tc.name, f.Origin.X, left)
						}
						left = f.Origin.X + f.Size.Width
						if f != editor && !near(f.Origin.Y+f.Size.Height, bottom) {
							t.Errorf("%s: a control ends at %v, want %v", tc.name, f.Origin.Y+f.Size.Height, bottom)
						}
					}
					if want := card.Origin.X + card.Size.Width - 7; !near(left, want) {
						t.Errorf("%s: Send ends at %v, want %v", tc.name, left, want)
					}
				}
			})
		})
	}
}

// TestComposerMaxLines caps both variants' editors, at ten lines by default.
func TestComposerMaxLines(t *testing.T) {
	for _, tc := range []struct {
		variant ComposerVariant
		most    int
		want    core.Points
	}{{ComposerStacked, 0, 202}, {ComposerStacked, 3, 62}, {ComposerInline, 0, 206}, {ComposerInline, 3, 66}, {ComposerInline, 1, 26}} {
		t.Run(fmt.Sprintf("%d-%d", tc.variant, tc.most), func(t *testing.T) {
			app := start(t, desktopEnv, func(*core.Scope) core.Node {
				return Composer{Variant: tc.variant, MaxLines: tc.most, Draft: func() string { return strings.Repeat("line\n", 30) }, Label: "Message", SendLabel: "Send"}
			})
			if got := app.Find("id:composer").Frame.Size.Height; !near(got, tc.want) {
				t.Errorf("variant %v with MaxLines %v: the editor is %v high, want %v", tc.variant, tc.most, got, tc.want)
			}
		})
	}
}

// TestComposerInlineSharesItsWidth keeps room for the text beside an Accessory too wide for the row, and gives the text the whole row without one.
func TestComposerInlineSharesItsWidth(t *testing.T) {
	wide := func(*core.Scope) core.Node {
		return core.View{TestID: "wide", Style: core.Style{Width: core.Pt(400), Height: core.Pt(20), FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}}
	}
	t.Run("wide", func(t *testing.T) {
		app, _ := startInline(t, desktopEnv, false, Composer{Accessory: wide})
		if got := app.Find("id:c-input").Frame.Size.Width; !near(got, 96) {
			t.Errorf("the editor is %v wide beside a wide Accessory, want 96", got)
		}
		card, chip := app.Find("id:c").Bounds(), app.Find("id:wide").Bounds()
		if got, want := chip.Origin.Y+chip.Size.Height/2, card.Origin.Y+card.Size.Height/2; !near(got, want) {
			t.Errorf("a 20-point control is centered at %v, want the row's %v", got, want)
		}
	})
	t.Run("none", func(t *testing.T) {
		app, _ := startInline(t, desktopEnv, false, Composer{})
		if got, want := app.Find("id:c-input").Bounds().Origin.X, app.Find("id:c").Bounds().Origin.X+1; !near(got, want) {
			t.Errorf("the editor starts at %v, want the card's %v", got, want)
		}
	})
}

// TestComposerInlineSendsAndStops keeps Send, Stop and Return as ComposerStacked has them.
func TestComposerInlineSendsAndStops(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var sent []string
		stops := 0
		app := start(t, e, func(cx *core.Scope) core.Node {
			draft := core.NewSignal(cx, "")
			return Composer{Variant: ComposerInline, Draft: draft.Get, OnDraftChange: draft.Set, Label: "Message", SendLabel: "Send", StopLabel: "Stop",
				Running: func() bool { return true }, OnStop: func() { stops++ },
				OnSend: func() { sent = append(sent, draft.GetUntracked()); draft.Set("") }}
		})
		app.Press("role:button Stop")
		app.Type("id:composer", "Hello")
		app.Press("role:button Send")
		if stops != 1 || len(sent) != 1 || sent[0] != "Hello" {
			t.Fatalf("stopped %d times and sent %q", stops, sent)
		}
		app.Find("role:button Stop")
	})
}

// TestComposerInlineAttachments shows attachments above the row, which keeps its height.
func TestComposerInlineAttachments(t *testing.T) {
	app, _ := startInline(t, desktopEnv, false, Composer{HasAttachments: func() bool { return true }, Attachments: inlineSlot("file")})
	card, file, editor := app.Find("id:c").Bounds(), app.Find("id:file").Bounds(), app.Find("id:c-input").Bounds()
	if file.Origin.Y+file.Size.Height > editor.Origin.Y || !near(editor.Size.Height, 26) || !near(card.Size.Height, 40+10+26+2) {
		t.Fatalf("card %v, attachment %v, editor %v", card, file, editor)
	}
}

// TestFloatingEdgeFollowsTheVariant takes the edge's blur to the middle of the card at rest in either variant, also for a composer that mounts with a draft over a state another variant measured.
func TestFloatingEdgeFollowsTheVariant(t *testing.T) {
	for _, text := range []string{"", "one\ntwo\nthree"} {
		t.Run(fmt.Sprintf("%d", len(text)), func(t *testing.T) {
			var variant *core.Signal[ComposerVariant]
			app := start(t, desktopEnv, func(cx *core.Scope) core.Node {
				variant = core.NewSignal(cx, ComposerStacked)
				state := NewConversationState(cx)
				return FloatingConversation{State: state, JumpLabel: "Latest", Children: []core.Node{core.Text{Content: "Done"}},
					Composer: []core.Node{core.Dynamic(func(*core.Scope) core.Node {
						return Composer{Variant: variant.Get(), Draft: func() string { return text }, Label: "Message", SendLabel: "Send", Glass: true, State: state,
							Footer: func(*core.Scope) core.Node { return core.View{} }}
					})}}
			})
			for _, tc := range []struct {
				variant ComposerVariant
				card    core.Points
			}{{ComposerStacked, chatRestingCard}, {ComposerInline, chatInlineCard}, {ComposerStacked, chatRestingCard}} {
				app.Post(func() { variant.Set(tc.variant) })
				app.Settle()
				if got, want := app.Find("id:chat-edge").Frame.Size.Height, chatFloatMargin+FooterHeight+tc.card/2-chatEdgeFade; !near(got, want) {
					t.Errorf("draft %q, variant %v: the edge is %v high, want %v", text, tc.variant, got, want)
				}
			}
		})
	}
}
