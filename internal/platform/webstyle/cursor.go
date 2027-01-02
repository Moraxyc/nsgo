package webstyle

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var cursorURLEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\a `)

func cursorCSSURL(u string) string { return `url("` + cursorURLEscape.Replace(u) + `")` }

// DataURL encodes image bytes into a data: URL with the sniffed media type
// (SVG, PNG, JPEG, GIF, WebP, defaulting to image/png).
func DataURL(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	mime := driver.SniffImage(data)
	if mime == "" {
		if head := data[:min(len(data), 512)]; bytes.Contains(head, []byte("<svg")) {
			mime = "image/svg+xml"
		} else {
			mime = "image/png"
		}
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// CustomCursorDeclarations returns the CSS cursor property values for a view's
// named and custom cursors, urls being the custom one's images by density from
// 1x, in progressive-enhancement order: a universal url() declaration, then
// -webkit-image-set() and image-set() when there is a 2x or 3x image, so HiDPI
// displays show the closest. The plain url() stays 1x, as it draws a pixel a
// point. Returns nil when no cursor property should be emitted.
func CustomCursorDeclarations(named driver.Cursor, custom *driver.CustomCursor, urls [3]string) []string {
	if custom == nil {
		if named == driver.CursorAuto {
			return nil
		}
		return []string{named.Name()}
	}
	first, sets := "", ""
	for i, u := range urls {
		if u == "" {
			continue
		}
		u = cursorCSSURL(u)
		if first == "" {
			first = u
		} else {
			sets += ", "
		}
		sets += fmt.Sprintf("%s %dx", u, i+1)
	}
	if first == "" {
		fb := custom.EffectiveFallback(named)
		if fb == driver.CursorAuto {
			return nil
		}
		return []string{fb.Name()}
	}
	x, y, kw := cursorPlace(named, custom)
	decls := []string{fmt.Sprintf("%s %d %d, %s", first, x, y, kw)}
	if urls[1] != "" || urls[2] != "" {
		for _, set := range []string{"-webkit-image-set", "image-set"} {
			decls = append(decls, fmt.Sprintf("%s(%s) %d %d, %s", set, sets, x, y, kw))
		}
	}
	return decls
}

// CursorFrameValue returns the CSS cursor property value that shows an
// animation's frame at u, of density, in place of the one at was, which covers
// the time the browser takes to load u. set is the image-set function the
// browser has, which a density over 1 needs.
func CursorFrameValue(named driver.Cursor, custom *driver.CustomCursor, u, was string, density int, set string) string {
	x, y, kw := cursorPlace(named, custom)
	image := func(u string) string {
		if density == 1 {
			return fmt.Sprintf("%s %d %d", cursorCSSURL(u), x, y)
		}
		return fmt.Sprintf("%s(%s %dx) %d %d", set, cursorCSSURL(u), density, x, y)
	}
	if was == "" || was == u {
		return image(u) + ", " + kw
	}
	return image(u) + ", " + image(was) + ", " + kw
}

// cursorPlace returns custom's hotspot and the keyword CSS needs after its images.
func cursorPlace(named driver.Cursor, custom *driver.CustomCursor) (x, y int, keyword string) {
	hot := driver.ClampHotspot(custom.Hotspot, custom.LogicalSize())
	fb := custom.EffectiveFallback(named)
	if fb == driver.CursorAuto {
		fb = driver.CursorDefault
	}
	return int(math.Round(float64(hot.X))), int(math.Round(float64(hot.Y))), fb.Name()
}
