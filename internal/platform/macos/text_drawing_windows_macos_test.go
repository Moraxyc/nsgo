//go:build darwin && !ios

package macos

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestMenuItemSFSymbolAndIconFallback(t *testing.T) {
	onMain(func() {
		loadAppKit()
		newItem := func() objc.ID {
			return objc.ID(apple.Class("NSMenuItem")).Send(selAlloc).Send(sel("initWithTitle:action:keyEquivalent:"),
				apple.NSString("Test"), objc.SEL(0), apple.NSString(""))
		}

		// Known SF Symbol sets image on NSMenuItem.
		it := newItem()
		defer it.Send(selRelease)
		applyMenuImage(it, "star.fill", driver.MenuIcon{})
		if it.Send(sel("image")) == 0 {
			t.Fatal("known SF Symbol star.fill did not set NSMenuItem image")
		}

		// Unknown SF Symbol with no icon leaves image nil.
		itUnknown := newItem()
		defer itUnknown.Send(selRelease)
		applyMenuImage(itUnknown, "nsgo.nonexistent.symbol.xyz", driver.MenuIcon{})
		if itUnknown.Send(sel("image")) != 0 {
			t.Fatal("unknown SF Symbol without fallback icon should leave image nil")
		}

		// Unknown SF Symbol falls back to MenuIcon when MenuIcon is enabled.
		menuIcons.Enable(setMenuIcon)
		svgIcon, err := driver.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="currentColor"/></svg>`))
		if err != nil {
			t.Fatalf("ParseSVG: %v", err)
		}
		itFallback := newItem()
		defer itFallback.Send(selRelease)
		applyMenuImage(itFallback, "nsgo.nonexistent.symbol.xyz", driver.MenuIcon{SVG: svgIcon})
		if itFallback.Send(sel("image")) == 0 {
			t.Fatal("unknown SF Symbol did not fall back to MenuIcon")
		}
	})
}

func TestMultilineInputKeepsTextKit2(t *testing.T) {
	onMain(func() {
		loadAppKit()
		registerInput()
		scroll, tv := newMultilineEditor()
		defer scroll.Send(selRelease)
		if textKit2(tv) == 0 {
			t.Fatal("NsgoTextView fell back from TextKit 2 to TextKit 1")
		}
		placeholder := newPlaceholder()
		defer placeholder.Send(selRelease)
		if textKit2(placeholder) == 0 {
			t.Fatal("NsgoPlaceholder fell back from TextKit 2 to TextKit 1")
		}
	})
}
