package ui

import (
	"slices"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// NavPage returns p, a page of a base.Nav, on the page's background under header, a NavHeader whose title and ends default to p's, unless p has a Header of its own. On iOS and Android a page's own Header becomes the system header's title view, filling the room between its ends when its views grow or take a percentage width and taking its content's size otherwise; it takes precedence over HeaderTitle and keeps p's left and right views, and only header's Scroll is used. Otherwise header supplies the title and ends. The system's back button pops the page, and the transparent header lies over the page, which scrolls under it with a progressive blur. A Select among the header's views takes p's HeaderStyle.TintColor, as header's Symbols do. Elsewhere the page's own Header, or NavHeader, is drawn above the page.
func NavPage(cx *core.Scope, p base.NavPage, header NavHeader) base.NavPage {
	p.Style = core.Style{Background: core.ColorBackground}.Merge(p.Style)
	search := p.Search
	if search == nil {
		search = header.Search
	}
	if systemHeader(cx) {
		p.Search = search
		header.Search = nil
		if p.Header != nil {
			p.HeaderTitle = p.Header
			header = NavHeader{Scroll: header.Scroll, ScrollFunc: header.ScrollFunc}
		}
		return systemNavPage(cx, p, header)
	}
	if nativeHeaderSearch(cx) {
		p.Search = search
		header.Search = nil
	} else if p.Header == nil {
		header.Search = search
		p.Search = nil
	}
	if p.Header == nil {
		if header.Title == "" {
			header.Title = p.Title
		}
		if header.TitleFunc == nil {
			header.TitleFunc = p.TitleFunc
		}
		if header.Leading == nil && p.HeaderLeft != nil {
			header.Leading = []core.Node{p.HeaderLeft}
		}
		if header.Trailing == nil && p.HeaderRight != nil {
			header.Trailing = []core.Node{p.HeaderRight}
		}
		p.Header = header
	}
	return p
}

// systemNavPage shows header in the system's header. On iOS and Android it is transparent over p, with a bar under it that blurs the page's scroll view as far as the header reaches, the blur's tail included. A search field stands in the header's last points, where the tail would leave the content sharp behind its words, so the tail starts below it.
func systemNavPage(cx *core.Scope, p base.NavPage, header NavHeader) base.NavPage {
	p.Header = nil
	transparent := transparentHeader(cx)
	hdr := core.Style{Color: core.ColorText, TintColor: core.ColorText}
	if !transparent {
		hdr.Background = core.ColorSurface
	}
	p.HeaderStyle = hdr.Merge(p.HeaderStyle)
	style, styleFunc := p.HeaderStyle, p.HeaderStyleFunc
	tint := func() core.Color {
		if styleFunc == nil {
			return style.TintColor
		}
		return style.Merge(styleFunc()).TintColor
	}
	if header.Title != "" {
		p.Title = header.Title
	}
	if header.TitleFunc != nil {
		p.TitleFunc = header.TitleFunc
	}
	if len(header.Leading) > 0 {
		p.HeaderLeft = navItems(header.Leading, tint)
	}
	if len(header.Trailing) > 0 {
		p.HeaderRight = navTrailing{header.Trailing, tint}
		p.IOS.HeaderRightSymbols = header.Symbols
	}
	if !transparent {
		return p
	}
	p.HeaderTransparent = true
	scroll := header.ScrollFunc
	if scroll == nil {
		scroll = func() *core.Ref { return header.Scroll }
	}
	tail := navEdgeTail
	if p.Search != nil {
		tail = 0
	}
	bar := core.Dynamic(func(cx *core.Scope) core.Node {
		return core.View{EdgeBar: core.EdgeBar{Scroll: scroll(), Side: core.SideTop}, PointerEvents: core.PointerEventsNone,
			Style:     core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Left: core.Pt(0)},
			StyleFunc: func() core.Style { return core.Style{Height: core.Pt(max(0, core.Insets(cx).Top-tail))} }}
	})
	p.Children = append(slices.Clip(p.Children), bar)
	return p
}

// navTrailing are the views at the end of the system header: in a row, or one by one where the system's bar has a button for each, so that one with its own background, such as a filled Button, stands beside the others' glass rather than in it.
type navTrailing struct {
	children []core.Node
	tint     func() core.Color
}

// Render implements core.Node.
func (n navTrailing) Render(*core.Scope) core.Node { return navItems(n.children, n.tint) }

// HeaderItems implements the row of core's Screen.HeaderRight.
func (n navTrailing) HeaderItems() []core.Node {
	items := make([]core.Node, len(n.children))
	for i, v := range n.children {
		items[i] = navItems([]core.Node{v}, n.tint)
	}
	return items
}

// navItems lays out views of the system header, whose tint is tint, in a row.
func navItems(children []core.Node, tint func() core.Color) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		barKey.Provide(cx, tint)
		return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter}, Children: children}
	})
}
