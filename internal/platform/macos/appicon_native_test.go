//go:build darwin && !ios && nsgotest

package macos

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// The Dock's icon takes a PNG, keeps it when handed one AppKit cannot read, and returns to the packaged icon when cleared, as AppKit's applicationIconImage says; a Dock tile showing task progress takes the new icon too.
func TestAppIconNative(t *testing.T) {
	onMain(func() {
		loadAppKit()
		app := nsApp()
		size := func() apple.CGSize {
			return objc.Send[apple.CGSize](app.Send(sel("applicationIconImage")), sel("size"))
		}
		packaged := size()
		if !setAppIcon(appIconPNG(t, 37, color.NRGBA{R: 255, A: 255})) {
			t.Fatal("AppKit refused a PNG")
		}
		if got := size(); got.Width != 37 || got.Height != 37 {
			t.Fatalf("icon %vx%v after the first image, want 37x37", got.Width, got.Height)
		}
		if !setAppIcon(appIconPNG(t, 41, color.NRGBA{B: 255, A: 255})) {
			t.Fatal("AppKit refused the second PNG")
		}
		if got := size(); got.Width != 41 {
			t.Fatalf("icon %v wide after the second image, want 41", got.Width)
		}
		if setAppIcon([]byte("not an image")) {
			t.Fatal("AppKit took bytes that are no image")
		}
		if got := size(); got.Width != 41 {
			t.Fatalf("an unreadable image changed the icon to %v wide", got.Width)
		}
		if !setAppIcon(appIconPNG(t, 1024, color.NRGBA{R: 255, A: 255})) {
			t.Fatal("AppKit refused a 1024 point PNG")
		}
		if got := size(); got.Width != 128 || got.Height != 128 {
			t.Fatalf("icon %vx%v after a 1024 point image, want 128x128", got.Width, got.Height)
		}
		if !setAppIcon(appIconPNGSize(t, 1024, 512, color.NRGBA{G: 255, A: 255})) {
			t.Fatal("AppKit refused a 1024x512 PNG")
		}
		if got := size(); got.Width != 128 || got.Height != 64 {
			t.Fatalf("icon %vx%v after a 1024x512 image, want 128x64", got.Width, got.Height)
		}
		dockProgressCall = 0
		setDockProgress(driver.TaskProgress{State: driver.TaskProgressNormal, Value: .5, Call: 1})
		setAppIcon(appIconPNG(t, 43, color.NRGBA{G: 255, A: 255}))
		if got := objc.Send[apple.CGSize](dockProgressIcon.Send(sel("image")), sel("size")); got.Width != 43 {
			t.Errorf("the progress tile shows an icon %v wide, want the new one", got.Width)
		}
		setDockProgress(driver.TaskProgress{State: driver.TaskProgressNone, Call: 2})
		if !setAppIcon(nil) {
			t.Fatal("resetting the icon failed")
		}
		if got := size(); got != packaged {
			t.Fatalf("icon %v after the reset, want the packaged %v", got, packaged)
		}
	})
}

func appIconPNG(t *testing.T, side int, c color.NRGBA) []byte {
	t.Helper()
	return appIconPNGSize(t, side, side, c)
}

func appIconPNGSize(t *testing.T, width, height int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
