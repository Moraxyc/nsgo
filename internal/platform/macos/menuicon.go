//go:build darwin && !ios

package macos

import (
	"container/list"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

const (
	menuIconPoints = 16
	maxMenuIcons   = 64
)

type menuIconEntry struct {
	key   string
	image objc.ID // retained NSImage, or 0 on decode failure
}

// menuIconCache keeps decoded menu NSImages on the main thread, bounded by maxMenuIcons, releasing evicted images so menu rebuilds never leak.
var menuIconCache = struct {
	order   *list.List
	entries map[string]*list.Element
}{
	order:   list.New(),
	entries: map[string]*list.Element{},
}

func menuIconGet(key string) (objc.ID, bool) {
	if el, ok := menuIconCache.entries[key]; ok {
		menuIconCache.order.MoveToFront(el)
		return el.Value.(*menuIconEntry).image, true
	}
	return 0, false
}

func menuIconPut(key string, img objc.ID) {
	if el, ok := menuIconCache.entries[key]; ok {
		ent := el.Value.(*menuIconEntry)
		if ent.image != 0 && ent.image != img {
			ent.image.Send(selRelease)
		}
		ent.image = img
		menuIconCache.order.MoveToFront(el)
		return
	}
	el := menuIconCache.order.PushFront(&menuIconEntry{key: key, image: img})
	menuIconCache.entries[key] = el
	for menuIconCache.order.Len() > maxMenuIcons {
		back := menuIconCache.order.Back()
		ent := back.Value.(*menuIconEntry)
		menuIconCache.order.Remove(back)
		delete(menuIconCache.entries, ent.key)
		if ent.image != 0 {
			ent.image.Send(selRelease)
		}
	}
}

func clearMenuIconCache() {
	for el := menuIconCache.order.Front(); el != nil; el = el.Next() {
		if img := el.Value.(*menuIconEntry).image; img != 0 {
			img.Send(selRelease)
		}
	}
	menuIconCache.order.Init()
	clear(menuIconCache.entries)
}

// setMenuIcon attaches icon to an NSMenuItem when icon is non-empty and decodes cleanly.
func setMenuIcon(it objc.ID, icon driver.MenuIcon) {
	if img := menuIconNSImage(icon); img != 0 {
		it.Send(sel("setImage:"), img)
		// AppKit 27’s automatic policy can hide an assigned image.
		if objc.Send[bool](it, sel("respondsToSelector:"), sel("setPreferredImageVisibility:")) {
			it.Send(sel("setPreferredImageVisibility:"), 1) // NSMenuItemImageVisibilityVisible
		}
	}
}

// menuIconNSImage returns a cached 16×16pt NSImage for icon, or 0 when empty or invalid. The cache retains ownership; callers attach it with setImage:, which takes its own retain.
func menuIconNSImage(icon driver.MenuIcon) objc.ID {
	if icon.Empty() {
		return 0
	}
	key := icon.Key()
	if img, ok := menuIconGet(key); ok {
		return img
	}
	img := buildMenuNSImage(icon)
	menuIconPut(key, img)
	return img
}

func buildMenuNSImage(icon driver.MenuIcon) objc.ID {
	nsSize := apple.CGSize{Width: menuIconPoints, Height: menuIconPoints}
	nsImg := objc.ID(apple.Class("NSImage")).Send(selAlloc).Send(sel("initWithSize:"), nsSize)
	if nsImg == 0 {
		return 0
	}
	added := false
	addRep := func(pix []byte, w, h int) {
		if w <= 0 || h <= 0 || len(pix) < w*h*4 {
			return
		}
		cg := apple.RGBAImage(pix, w, h)
		if cg == 0 {
			return
		}
		defer apple.Release(cg)
		rep := objc.ID(apple.Class("NSBitmapImageRep")).Send(selAlloc).Send(sel("initWithCGImage:"), objc.ID(cg))
		if rep == 0 {
			return
		}
		defer rep.Send(selRelease)
		rep.Send(sel("setSize:"), nsSize)
		nsImg.Send(sel("addRepresentation:"), rep)
		added = true
	}

	if icon.SVG != nil {
		if pix1x, err := svgdecode.Rasterize(icon.SVG, menuIconPoints, menuIconPoints, driver.RGB(0x000000)); err == nil && len(pix1x) > 0 {
			addRep(pix1x, menuIconPoints, menuIconPoints)
		}
		if pix2x, err := svgdecode.Rasterize(icon.SVG, menuIconPoints*2, menuIconPoints*2, driver.RGB(0x000000)); err == nil && len(pix2x) > 0 {
			addRep(pix2x, menuIconPoints*2, menuIconPoints*2)
		}
	} else if dec := apple.DecodeMenuIcon(icon, menuIconPoints*2); dec != nil && len(dec.Pix) > 0 && dec.Width > 0 && dec.Height > 0 {
		pix, w, h := dec.Pix, dec.Width, dec.Height
		if w != h || w > menuIconPoints*2 {
			target := menuIconPoints * 2
			if max(w, h) <= menuIconPoints {
				target = menuIconPoints
			}
			pix = svgdecode.FitPremultiplied(pix, w, h, target, target)
			w, h = target, target
		}
		addRep(pix, w, h)
	}

	if !added {
		nsImg.Send(selRelease)
		return 0
	}
	nsImg.Send(sel("setTemplate:"), icon.IsTemplate())
	return nsImg
}
