package terminal

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestColors reads the colors in effect as programs and the theme change them.
func TestColors(t *testing.T) {
	term := newTerminal(t, Options{Conn: newRecordingConn()})
	ref := &Ref{}
	light, dark := LightTheme(), DarkTheme()
	dark.Cursor = core.RGB(0xabcdef)
	var theme *core.Signal[*Theme]
	reads := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		theme = core.NewSignal(cx, light)
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				return View{Terminal: term, Ref: ref, Theme: theme.Get(), DarkTheme: theme.Get(), NoKeyBar: true,
					Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
			}),
			core.View{StyleFunc: func() core.Style {
				reads++
				return core.Style{Position: core.Absolute, Width: core.Pt(4), Height: core.Pt(4), Background: ref.Colors().Background}
			}},
		}}
	}, nsgotest.Size(320, 246))
	app.Settle()
	feed := func(s string) func() { return func() { term.Feed([]byte(s)) } }
	want := func(th *Theme) Colors {
		c := Colors{Foreground: th.Foreground, Background: th.Background, Cursor: th.Cursor}
		if c.Cursor == 0 {
			c.Cursor = th.Foreground
		}
		for i, p := range th.palette() {
			c.Palette[i] = color(p)
		}
		return c
	}
	at := want(light)
	if at.Palette[16] != core.RGB(0) || at.Palette[21] != core.RGB(0x0000ff) || at.Palette[255] != core.RGB(0xeeeeee) {
		t.Fatalf("the palette past the theme's is %v", at.Palette[16:])
	}
	for _, step := range []struct {
		name   string
		do     func()
		change func()
	}{
		{"mounted", func() {}, func() {}},
		{"plain output", feed("text\r\n\x1b[31mred\x1b[m"), func() {}},
		{"foreground", feed("\x1b]10;#102030\a"), func() { at.Foreground, at.Cursor = core.RGB(0x102030), core.RGB(0x102030) }},
		{"background", feed("\x1b]11;#fedcba\a"), func() { at.Background = core.RGB(0xfedcba) }},
		{"cursor", feed("\x1b]12;#ff0000\a"), func() { at.Cursor = core.RGB(0xff0000) }},
		{"palette", feed("\x1b]4;1;#0000ff;200;#008000\a"), func() { at.Palette[1], at.Palette[200] = core.RGB(0x0000ff), core.RGB(0x008000) }},
		{"alternate screen", feed("\x1b[?1049h"), func() {}},
		{"palette there", feed("\x1b]4;2;#010203\a"), func() { at.Palette[2] = core.RGB(0x010203) }},
		{"main screen", feed("\x1b[?1049l"), func() {}},
		{"palette reset", feed("\x1b]104\a"), func() { at.Palette = want(light).Palette }},
		{"held", feed("\x1b[?2026h\x1b]110\a"), func() {}},
		{"shown", feed("\x1b[?2026l"), func() { at.Foreground = light.Foreground }},
		{"the rest reset", feed("\x1b]111\a\x1b]112\a"), func() { at = want(light) }},
		{"theme", func() { theme.Set(dark) }, func() { at = want(dark) }},
		{"over the theme", feed("\x1b]11;#000001\a"), func() { at.Background = core.RGB(1) }},
		{"theme under a program's color", func() { theme.Set(light) }, func() { at = want(light); at.Background = core.RGB(1) }},
		{"the background reset", feed("\x1b]111\a"), func() { at = want(light) }},
	} {
		before, was := reads, at
		app.Post(step.do)
		app.Settle()
		step.change()
		got := ref.Colors()
		if got != at {
			t.Fatalf("%s: the colors are %v, %v, %v and %v, want %v, %v, %v and %v", step.name,
				got.Foreground, got.Background, got.Cursor, got.Palette[:3], at.Foreground, at.Background, at.Cursor, at.Palette[:3])
		}
		if at == was && reads != before {
			t.Errorf("%s: the same colors were read again", step.name)
		}
		if at.Background != was.Background && reads == before {
			t.Errorf("%s: a style did not follow the background", step.name)
		}
	}
	// A mirror reads a change the view has not drawn yet, and a synchronized
	// update then has the view draw it without reading the terminal itself.
	m, err := term.NewMirror()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Frame()
	app.Post(func() {
		term.Feed([]byte("\x1b]11;#030201\a"))
		m.Frame()
		term.Feed([]byte("\x1b[?2026h"))
	})
	app.Settle()
	term.Feed([]byte("\x1b[?2026l"))
	app.Settle()
	if got := ref.Colors().Background; got != core.RGB(0x030201) {
		t.Errorf("the background is %v once a mirror read it first", got)
	}
	if got := (&Ref{}).Colors(); got != (Colors{}) {
		t.Errorf("a view not mounted has the colors %+v", got)
	}
}
