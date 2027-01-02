//go:build darwin && !ios && !nsgo_steam && !nsgo_noupdates

package macos

import (
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// packagedIconSize is the side in pixels that the icon is read at: the update window shows it at 64 points.
const packagedIconSize = 128

// bundleIcon is the icon of the app bundle at path as Finder shows it, as a PNG. It is nil for a bundle that names none, where AppKit would answer its generic icon.
func bundleIcon(path string) []byte {
	var image uintptr
	apple.OnMainSync(func() {
		apple.WithPool(func() {
			bundle := objc.ID(apple.Class("NSBundle")).Send(sel("bundleWithPath:"), apple.NSString(path))
			if bundle == 0 {
				return
			}
			named := false
			for _, key := range []string{"CFBundleIconFile", "CFBundleIconName"} {
				named = named || bundle.Send(sel("objectForInfoDictionaryKey:"), apple.NSString(key)) != 0
			}
			if !named {
				return
			}
			icon := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace")).Send(sel("iconForFile:"), apple.NSString(path))
			rect := apple.Rect(0, 0, packagedIconSize, packagedIconSize)
			if cg := uintptr(icon.Send(sel("CGImageForProposedRect:context:hints:"), unsafe.Pointer(&rect), objc.ID(0), objc.ID(0))); cg != 0 {
				image = apple.Retain(cg)
			}
		})
	})
	if image == 0 {
		return nil
	}
	defer apple.Release(image)
	data, err := apple.PNGImage(image)
	if err != nil {
		logging.Warnf("nsgo: updates: the app's icon: %v", err)
		return nil
	}
	return data
}
