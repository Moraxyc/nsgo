package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The menus views open carry their entries' icons, submenus included, as the menus apps pop up do, each in the density the screen takes.
func TestMenuItemIconForwarded(t *testing.T) {
	vector := MenuIcon{SVG: MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect width="24" height="24" fill="currentColor"/></svg>`))}
	dense := MenuIcon{Source: ImageSource{URI: "asset:icons/tag.png", Scales: ScalesOf(1, 2, 3)}, Template: true}
	items := func() []MenuItem {
		return []MenuItem{
			{Label: "Share", Icon: vector, OnSelect: func() {}},
			{Separator: true, Icon: vector},
			{Label: "More", Icon: dense, Items: []MenuItem{{Label: "Tag", Icon: dense, OnSelect: func() {}}, {Label: "None", OnSelect: func() {}}}},
		}
	}
	for _, c := range []struct {
		name string
		os   OS
		kind driver.ItemKind
	}{{"view menu", OSIOS, driver.ItemViewMenu}, {"popup menu", OSAndroid, driver.ItemPopupMenu}} {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t, Size{Width: 100, Height: 100}, nil)
			h.tree.SetEnvironment(Environment{OS: c.os, Idiom: IdiomPhone, PixelRatio: 3})
			h.tree.Mount(func(cx *Scope) Node {
				if c.kind == driver.ItemPopupMenu {
					cx.PopupMenu(items(), Point{}, nil)
					return View{}
				}
				return View{IOS: IOSViewProps{Menu: items}}
			})
			cmd := command(h.commit(), c.kind)
			if cmd == nil {
				t.Fatal("no menu")
			}
			got := cmd.Menu()
			if len(got) != 3 || len(got[2].Items) != 2 {
				t.Fatalf("menu = %+v", got)
			}
			if got[0].Icon.SVG != vector.SVG {
				t.Errorf("Share's icon is %+v, want its vector", got[0].Icon)
			}
			for _, e := range []driver.MenuEntry{got[2], got[2].Items[0]} {
				if e.Icon.Source.URI != "asset:icons/tag@3x.png" || !e.Icon.Template {
					t.Errorf("%s's icon is %+v, want the @3x template", e.Label, e.Icon)
				}
			}
			if !got[2].Items[1].Icon.Empty() {
				t.Errorf("an entry without an icon carries %+v", got[2].Items[1].Icon)
			}
		})
	}
}
