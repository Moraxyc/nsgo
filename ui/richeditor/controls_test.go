package richeditor_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
	uirich "github.com/nsgo-dev/nsgo/ui/richeditor"
)

func controlsApp(t *testing.T, markdown string, env core.Environment, content func(s *richeditor.Session) []core.Node) (*richeditor.Session, *nsgotest.App) {
	t.Helper()
	s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: richeditor.StarterKit(richeditor.StarterOptions{}), Markdown: markdown})
	if err != nil {
		t.Fatal(err)
	}
	env.OS, env.Idiom = core.OSLinux, core.IdiomDesktop
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		return core.View{Style: core.Style{Width: core.Pt(500), Padding: core.All(20), Gap: 12}, Children: content(s)}
	}, nsgotest.Environment(env))
	app.Settle()
	return s, app
}

func appearances(t *testing.T, fn func(t *testing.T, env core.Environment)) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) { fn(t, core.Environment{Dark: dark}) })
	}
}

// checkMarks are the canvases under v.
func checkMarks(v *nsgotest.View) (out []*nsgotest.View) {
	if v.Kind == nsgotest.KindCanvas {
		out = append(out, v)
	}
	for _, c := range v.Children {
		out = append(out, checkMarks(c)...)
	}
	return out
}

// TestTaskCheckboxIsCheckbox compares a task's box with ui.Checkbox's.
func TestTaskCheckboxIsCheckbox(t *testing.T) {
	appearances(t, func(t *testing.T, env core.Environment) {
		_, app := controlsApp(t, "- [x] done\n- [ ] open\n", env, func(s *richeditor.Session) []core.Node {
			return []core.Node{
				ui.Checkbox{TestID: "on", Checked: func() bool { return true }},
				ui.Checkbox{TestID: "off", Checked: func() bool { return false }},
				uirich.View{Editor: s},
			}
		})
		for i, id := range []string{"on", "off"} {
			want, got := app.Find("id:" + id).Children[0], app.Query("id:rich-editor-task-checkbox")[i]
			w, g := want.Style, got.Style
			if got.Frame.Size != want.Frame.Size || g.Background != w.Background || g.BorderColor != w.BorderColor || g.BorderWidth != w.BorderWidth ||
				g.CornerRadius != w.CornerRadius || g.Transition != w.Transition {
				t.Errorf("a task that is %s: %+v %+v, want the checkbox's %+v %+v", id, got.Frame.Size, g, want.Frame.Size, w)
			}
			marks := checkMarks(got)
			if len(marks) != 1-i {
				t.Fatalf("a task that is %s has %d marks", id, len(marks))
			}
			if i == 0 && marks[0].Frame.Size != checkMarks(want)[0].Frame.Size {
				t.Errorf("the mark is %v, the checkbox's %v", marks[0].Frame.Size, checkMarks(want)[0].Frame.Size)
			}
		}
	})
}

func boldButton(id string, style core.Style) core.Node {
	return uirich.ToolbarButton{Command: "toggleBold", Active: "bold", Icon: lucide.Bold, Label: "Bold", TestID: id, Style: style}
}

// TestBubbleMenuIsOnThePopupSurface compares the bubble menu's surface with
// ui.Popover's, and its toolbar with one above the editor.
func TestBubbleMenuIsOnThePopupSurface(t *testing.T) {
	appearances(t, func(t *testing.T, env core.Environment) {
		_, app := controlsApp(t, "text\n", env, func(s *richeditor.Session) []core.Node {
			return []core.Node{
				ui.Popover{Open: func() bool { return true }, Trigger: ui.Button{Text: "Open"}, Children: []core.Node{core.Text{Content: "popover"}}},
				uirich.Toolbar{Editor: s, TestID: "bar", Children: []core.Node{boldButton("bar-bold", core.Style{})}},
				ui.Toolbar{TestID: "ui-bar", Children: []core.Node{ui.IconButton{Icon: lucide.Bold, Label: "Bold", TestID: "ui-bold", Selected: func() bool { return false }}}},
				uirich.View{Editor: s, BubbleMenu: func() core.Node {
					return uirich.Toolbar{TestID: "menu-bar", Children: []core.Node{boldButton("menu-bold", core.Style{})}}
				}},
			}
		})
		app.Advance(time.Second)
		w, g := app.Find("text:popover").Parent.Style, app.Find("id:rich-editor-bubble-menu").Style
		if g.Background == 0 || g.Background != w.Background || g.BorderColor != w.BorderColor || g.BorderWidth != w.BorderWidth || g.CornerRadius != w.CornerRadius ||
			!g.Effects.Equal(w.Effects) || g.Effects == nil {
			t.Errorf("the bubble menu's surface is %+v, want the popover's %+v", g, w)
		}
		if !g.Animation.Active() || g.Animation.Duration != w.Transition.Duration {
			t.Errorf("the bubble menu comes in by %+v", g.Animation)
		}
		if st := app.Find("id:menu-bar").Style; st.Background != 0 || st.BorderWidth != 0 || st.Effects != nil {
			t.Errorf("the menu's toolbar draws a panel of its own: %+v", st)
		}
		if got, want := app.Find("id:bar"), app.Find("id:ui-bar"); got.Style.Background != want.Style.Background || got.Style.CornerRadius != want.Style.CornerRadius || got.Frame.Size != want.Frame.Size {
			t.Errorf("the toolbar is %+v, want ui.Toolbar's %+v", got.Style, want.Style)
		}
		if got, want := app.Find("id:bar-bold"), app.Find("id:ui-bold"); got.Style.CornerRadius != want.Style.CornerRadius || got.Frame.Size != want.Frame.Size {
			t.Errorf("the button is %+v, want ui.IconButton's %+v", got.Style, want.Style)
		}
	})
}

// TestBubbleMenuStandsOffTheTextAsAPopover has the gap of ui.Popover, or the
// app's own, and goes as it does.
func TestBubbleMenuStandsOffTheTextAsAPopover(t *testing.T) {
	for offset, want := range map[core.Points]core.Points{0: 4, 1: 1, 9: 9} {
		s, app := controlsApp(t, "text\n", core.Environment{}, func(s *richeditor.Session) []core.Node {
			return []core.Node{core.View{Style: core.Style{Height: core.Pt(100)}},
				uirich.View{Editor: s, BubbleMenuOffset: offset, BubbleMenu: func() core.Node { return core.Text{Content: "menu"} }}}
		})
		app.Advance(time.Second)
		menu := app.Find("id:rich-editor-bubble-menu")
		line, ok := coordsIn(app, s.PageCoordsAtPos, 1, 1)
		if !ok {
			t.Fatal("no line")
		}
		if gap := core.Points(line.Y) - menu.Frame.Origin.Y - menu.Frame.Size.Height; gap < want-0.6 || gap > want+0.6 {
			t.Errorf("an offset of %v leaves %v, want %v", offset, gap, want)
		}
		if tr := menu.Style.Transition; tr.Duration != 140*time.Millisecond || tr.Properties&core.TransitionOpacity == 0 {
			t.Errorf("the menu fades by %+v", tr)
		}
	}
}

func TestBubbleMenuHonorsReducedMotion(t *testing.T) {
	_, app := controlsApp(t, "text\n", core.Environment{ReduceMotion: true}, func(s *richeditor.Session) []core.Node {
		return []core.Node{uirich.View{Editor: s, BubbleMenu: func() core.Node { return core.Text{Content: "menu"} }}}
	})
	if app.Find("id:rich-editor-bubble-menu").Style.Animation.Active() {
		t.Fatal("the bubble menu moves under reduced motion")
	}
}

// TestAppStylesWinOverTheLook styles the parts of the app's.
func TestAppStylesWinOverTheLook(t *testing.T) {
	red, green := core.RGB(0xcc2200), core.RGB(0x118833)
	for _, dynamic := range []bool{false, true} {
		styles := richeditor.Styles{
			BubbleMenu:   core.Style{Background: red, CornerRadius: 3},
			TaskCheckbox: core.Style{CornerRadius: 8, Selected: &core.Style{Background: green}},
		}
		_, app := controlsApp(t, "- [x] **text**\n", core.Environment{}, func(s *richeditor.Session) []core.Node {
			v := uirich.View{Editor: s, BubbleMenu: func() core.Node { return core.Text{Content: "menu"} }, Styles: styles}
			if dynamic {
				v.Styles, v.StylesFunc = richeditor.Styles{}, func() richeditor.Styles { return styles }
			}
			return []core.Node{
				uirich.Toolbar{Editor: s, TestID: "bar", Style: core.Style{Background: green}, Children: []core.Node{
					boldButton("bold", core.Style{CornerRadius: 2, Selected: &core.Style{Background: red}}),
				}},
				v,
			}
		})
		menu, box, bar, bold := app.Find("id:rich-editor-bubble-menu").Style, app.Find("id:rich-editor-task-checkbox").Style, app.Find("id:bar").Style, app.Find("id:bold").Style
		if menu.Background != red || menu.CornerRadius != 3 || menu.BorderWidth != 1 {
			t.Errorf("the menu is %+v", menu)
		}
		if box.Background != green || box.CornerRadius != 8 || box.BorderWidth != 1 {
			t.Errorf("the box is %+v", box)
		}
		if bar.Background != green || bar.CornerRadius == 0 || bold.CornerRadius != 2 {
			t.Errorf("the bar is %+v, its button %+v", bar, bold)
		}
	}
}

// TestToolbarButtonIsAnIconButton follows the session with an icon button.
func TestToolbarButtonIsAnIconButton(t *testing.T) {
	s, app := controlsApp(t, "**text**\n", core.Environment{}, func(s *richeditor.Session) []core.Node {
		return []core.Node{
			uirich.Toolbar{Editor: s, Children: []core.Node{
				boldButton("bold", core.Style{}),
				uirich.ToolbarButton{Command: "undo", Icon: lucide.Undo2, Label: "Undo", Shortcut: "mod+z", TestID: "undo"},
			}},
			uirich.View{Editor: s},
		}
	})
	app.Post(func() { s.Run(richeditor.SelectAll) })
	app.Settle()
	if bold, undo := app.Find("id:bold").Props, app.Find("id:undo").Props; !bold.Selected || bold.Label != "Bold" || !undo.Disabled {
		t.Fatalf("bold %+v, undo %+v", bold, undo)
	}
	app.Press("id:bold")
	app.Settle()
	if app.Find("id:bold").Props.Selected || app.Find("id:undo").Props.Disabled || !app.Find("role:textbox").Focused {
		t.Fatal("the press did not run the command and go back to the editor")
	}
}

// TestToolbarButtonsHaveOneName holds that a button's label, which its tooltip shows too, names it once.
func TestToolbarButtonsHaveOneName(t *testing.T) {
	bold := uirich.ToolbarButton{Command: "toggleBold", Active: "bold", Icon: lucide.Bold, Label: "Bold"}
	_, app := controlsApp(t, "words\n", core.Environment{}, func(s *richeditor.Session) []core.Node {
		return []core.Node{
			uirich.Toolbar{Editor: s, TestID: "bar", Children: []core.Node{bold}},
			uirich.View{Editor: s, BubbleMenu: func() core.Node { return uirich.Toolbar{Children: []core.Node{bold}} }},
		}
	})
	for _, bar := range []string{"id:bar", "id:rich-editor-bubble-menu"} {
		if p := app.Find(bar + " >> role:button").Props; p.Label != "Bold" || p.Description != "" {
			t.Errorf("the button in %s is named %q and described %q, want Bold alone", bar, p.Label, p.Description)
		}
	}
}

// TestDialogFromAToolbarKeepsTheSelection opens an app's dialog, as one for a link, from a button: it takes the typing, and the editor has its selection and the focus back after.
func TestDialogFromAToolbarKeepsTheSelection(t *testing.T) {
	for _, from := range []string{"bar", "menu"} {
		t.Run(from, func(t *testing.T) {
			var open *core.Signal[bool]
			address := ""
			s, app := controlsApp(t, "some words\n", core.Environment{}, func(s *richeditor.Session) []core.Node {
				return []core.Node{core.Func(func(cx *core.Scope) core.Node {
					open = core.NewSignal(cx, false)
					link := func(id string) core.Node {
						return uirich.ToolbarButton{TestID: id, Icon: lucide.Link, Label: "Link", Run: func(_ *richeditor.State, dispatch func(*richeditor.Transaction)) bool {
							if dispatch != nil {
								open.Set(true)
							}
							return true
						}}
					}
					return core.Group{
						uirich.Toolbar{Editor: s, Children: []core.Node{link("bar")}},
						uirich.View{Editor: s, BubbleMenu: func() core.Node { return uirich.Toolbar{Children: []core.Node{link("menu")}} }},
						ui.Dialog{Open: open.Get, OnClose: func() { open.Set(false) }, Title: "Link", Children: []core.Node{
							ui.Input{Label: "Address", OnChange: func(v string) { address = v }}}},
					}
				})}
			})
			app.Press("id:rich-editor-content >> text:some words")
			app.Key("home")
			app.Key("shift+end")
			want := s.State().Selection
			app.Press("id:" + from)
			app.Settle()
			app.Key("x")
			if got := s.State().Selection; address != "x" || s.Markdown() != "some words\n" || got.From() != want.From() || got.To() != want.To() {
				t.Fatalf("typed %q in the dialog, the document is %q with %d-%d selected, want %d-%d", address, s.Markdown(), got.From(), got.To(), want.From(), want.To())
			}
			app.Key("escape")
			app.Settle()
			app.Key("y")
			if s.Markdown() != "y\n" {
				t.Fatalf("after the dialog, typing over the selection gives %q", s.Markdown())
			}
		})
	}
}

// TestToolbarButtonsMoveAsIconButtons has a button above the editor and one in its bubble menu change state as any ui.IconButton does, and at once under ReduceMotion.
func TestToolbarButtonsMoveAsIconButtons(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		bold := uirich.ToolbarButton{Command: "toggleBold", Active: "bold", Icon: lucide.Bold, Label: "Bold"}
		_, app := controlsApp(t, "words\n", core.Environment{ReduceMotion: reduced}, func(s *richeditor.Session) []core.Node {
			return []core.Node{
				ui.IconButton{Icon: lucide.Bold, Label: "Bold", TestID: "plain"},
				uirich.Toolbar{Editor: s, TestID: "bar", Children: []core.Node{bold}},
				uirich.View{Editor: s, BubbleMenu: func() core.Node { return uirich.Toolbar{Children: []core.Node{bold}} }},
			}
		})
		want := app.Find("id:plain").Style.Transition
		if (want == core.Transition{}) != reduced {
			t.Fatalf("with reduced motion %v an icon button's transition is %+v", reduced, want)
		}
		for _, bar := range []string{"id:bar", "id:rich-editor-bubble-menu"} {
			if got := app.Find(bar + " >> role:button").Style.Transition; got != want {
				t.Errorf("with reduced motion %v the button in %s has transition %+v, want %+v", reduced, bar, got, want)
			}
		}
	}
}
