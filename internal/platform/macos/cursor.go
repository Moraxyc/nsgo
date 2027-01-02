//go:build darwin && !ios

package macos

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/customcursor"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// appCursors is the app's custom cursors and the animated one playing, on the main thread: every surface shares the one pointer. playingSurface is the one it plays over.
var (
	appCursors     customcursor.Cursors[objc.ID]
	playingSurface *surface
)

func init() {
	appCursors.Free = func(c objc.ID) { c.Send(selRelease) }
	appCursors.Post = apple.OnMain
	appCursors.Step = func(c, was objc.ID) bool {
		// The app hears of no move onto another app's window above, nor of a system cursor taking over, such as a resize over the window's edge.
		if playingSurface == nil || !playingSurface.showsCursor(was) {
			return false
		}
		apple.Msg(c, selSetCursor)
		return true
	}
}

// appIsActive reports whether the app's cursors show; tests replace it, as their process is not the active app.
var appIsActive = func() bool { return objc.Send[bool](nsApp(), sel("isActive")) }

// currentCursor is the cursor the app set last.
func currentCursor() objc.ID {
	return objc.ID(apple.Msg(objc.ID(apple.Class("NSCursor")), selCurrentCursor))
}

// showsCursor reports whether the pointer is over the surface's content and shows c.
func (s *surface) showsCursor(c objc.ID) bool {
	if s.closed || s.window == 0 || !appIsActive() || currentCursor() != c {
		return false
	}
	loc := s.windowMouseLocation()
	return s.hitAt(loc) != 0 && s.windowVisibleAt(loc)
}

// followCursorPlay stops the animated cursor showing as the app is no longer active or a lock hides the pointer, and plays it again under a still pointer after.
func (s *surface) followCursorPlay() {
	load, ok := customCursors.Get()
	switch {
	case !ok || s.closed:
	case lockedPointer.owner == nil && appIsActive():
		s.pickHere()
	default:
		load(s, nil)
	}
}

func isRemoteURI(uri string) bool {
	return strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://")
}

// customNSCursor returns the NSCursor to show for cc under the pointer, an
// animated one's frame, which it plays, creating it synchronously for
// local/embedded/pixel sources or loading asynchronously for remote URLs.
// Returns 0 while loading or if cc is empty/invalid. A nil cc stops the
// animated cursor playing over s, as the pointer shows another or none.
func (s *surface) customNSCursor(cc *driver.CustomCursor) objc.ID {
	if cc.Empty() {
		if playingSurface == s {
			appCursors.Stop()
			playingSurface = nil
		}
		return 0
	}
	// An animated cursor is made of one density's frames, a still one of every density.
	_, density := cc.SelectSource(s.env.PixelRatio)
	key := fmt.Sprintf("%s|%dx", cc.Key(), density)
	cursor, ok := appCursors.Get(key)
	if !ok {
		images := driver.CursorImages(cc)
		if slices.ContainsFunc(images[:], func(src *driver.ImageSource) bool { return isRemoteURI(src.URI) }) {
			if !appCursors.Loading(key) {
				spec := *cc
				go func() {
					images, frames := loadCursor(&spec, density)
					apple.OnMain(func() {
						appCursors.Put(key, makeCursor(&spec, density, images, frames))
						if !s.closed && s.window != 0 {
							s.pickHere()
						}
					})
				}()
			}
			return 0
		}
		decoded, frames := loadCursor(cc, density)
		cursor = makeCursor(cc, density, decoded, frames)
		appCursors.Put(key, cursor)
	}
	c, _ := appCursors.Show(cursor, lockedPointer.owner == nil)
	playingSurface = nil
	if appCursors.Playing() {
		playingSurface = s
	}
	return c
}

// cursorImages are the decoded images of a cursor, by density from 1x.
type cursorImages [3]*apple.StillRGBA

// loadCursor loads the frames of cc's image of density, not decoded yet, when it is animated, and otherwise every image of cc.
func loadCursor(cc *driver.CustomCursor, density int) (images cursorImages, frames *customcursor.Frames) {
	for i, image := range driver.CursorImages(cc) {
		src := *image
		if i == density-1 && src.Pixels == nil {
			data, err := imageload.Load(context.Background(), src, nil)
			if err != nil {
				continue
			}
			if frames = customcursor.Open(data); frames != nil {
				return cursorImages{}, frames
			}
			src.Data = data // not loaded again
		}
		images[i] = decodeCursorSource(src, float32(i+1))
	}
	return images, nil
}

// makeCursor makes cc's cursor of its images, or of its animation's frames of density.
func makeCursor(cc *driver.CustomCursor, density int, images cursorImages, frames *customcursor.Frames) *customcursor.Cursor[objc.ID] {
	if frames == nil {
		return customcursor.Still(buildNSCursor(cc, images))
	}
	return customcursor.Animated(frames, func(pix []byte) objc.ID {
		var frame cursorImages
		frame[density-1] = &apple.StillRGBA{Pix: pix, Width: frames.Width, Height: frames.Height}
		return buildNSCursor(cc, frame)
	})
}

func decodeCursorSource(src driver.ImageSource, scale float32) *apple.StillRGBA {
	if src.Empty() {
		return nil
	}
	if src.Pixels != nil && !src.Pixels.Rect.Empty() {
		pix, w, h := svgdecode.CopyPixels(src.Pixels)
		return &apple.StillRGBA{Pix: pix, Width: w, Height: h, Size: driver.Size{Width: driver.Points(w), Height: driver.Points(h)}}
	}
	data, err := imageload.Load(context.Background(), src, nil)
	if err != nil || len(data) == 0 {
		return nil
	}
	img, err := apple.DecodeStillRGBA(data, 0, scale)
	if err != nil || img == nil || len(img.Pix) == 0 || img.Width <= 0 || img.Height <= 0 {
		return nil
	}
	return img
}

// buildNSCursor constructs a retained NSCursor whose NSImage has an
// NSBitmapImageRep of each density in images, of which AppKit shows the one
// that suits the display.
func buildNSCursor(cc *driver.CustomCursor, images cursorImages) objc.ID {
	first := slices.IndexFunc(images[:], func(img *apple.StillRGBA) bool { return img != nil })
	if first < 0 {
		return 0
	}
	img, src := images[first], driver.CursorImages(cc)[first]
	var logical driver.Size
	switch {
	case src.Size.Width > 0 && src.Size.Height > 0:
		logical = src.Size
	case img.IsSVG && img.Size.Width > 0 && img.Size.Height > 0:
		logical = img.Size
	default:
		d := float32(first + 1)
		if first == 0 && src.Density() > 0 {
			d = src.Density()
		}
		logical = driver.Size{
			Width:  max(driver.Points(1), driver.Points(img.Width)/driver.Points(d)),
			Height: max(driver.Points(1), driver.Points(img.Height)/driver.Points(d)),
		}
	}
	if logical.Width <= 0 || logical.Height <= 0 {
		return 0
	}
	nsSize := apple.CGSize{Width: float64(logical.Width), Height: float64(logical.Height)}
	nsImg := objc.ID(apple.Class("NSImage")).Send(selAlloc).Send(sel("initWithSize:"), nsSize)
	if nsImg == 0 {
		return 0
	}
	defer nsImg.Send(selRelease)

	added := false
	addRep := func(img *apple.StillRGBA) {
		if img == nil || len(img.Pix) == 0 || img.Width <= 0 || img.Height <= 0 {
			return
		}
		cg := apple.RGBAImage(img.Pix, img.Width, img.Height)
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
	for _, img := range images {
		addRep(img)
	}
	if !added {
		return 0
	}

	hot := driver.ClampHotspot(cc.Hotspot, logical)
	return objc.ID(apple.Class("NSCursor")).Send(selAlloc).Send(
		sel("initWithImage:hotSpot:"),
		nsImg,
		apple.CGPoint{X: float64(hot.X), Y: float64(hot.Y)},
	)
}
