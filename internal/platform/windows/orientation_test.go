//go:build windows

package windows

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

func localImage(t testing.TB, data []byte) imageload.LocalFile {
	t.Helper()
	path := filepath.Join(t.TempDir(), "image")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	lf, ok, err := imageload.ResolveLocalFile(context.Background(), driver.ImageSource{URI: path})
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	return lf
}

// TestImagesDecodeUpright decodes each orientation from bytes and a file, whole and shrunk to a view, whose sides are the upright picture's, with WIC and without.
func TestImagesDecodeUpright(t *testing.T) {
	const scale = 8
	want := driver.Size{Width: exiftest.Width * scale, Height: exiftest.Height * scale}
	for _, wic := range []string{"1", "0"} {
		t.Setenv("NSGO_WIC", wic)
		for _, format := range []string{"jpeg", "png"} {
			for turn := 1; turn <= 8; turn++ {
				data := exiftest.WithOrientation(exiftest.EncodeStored(format, exiftest.Width*scale, exiftest.Height*scale, turn), turn)
				lf := localImage(t, data)
				for _, r := range []struct {
					request imageDecodeRequest
					height  int
				}{
					{imageDecodeRequest{}, exiftest.Height * scale},
					{imageDecodeRequest{limit: 60}, 60},
					// Contain in a wide view: only the upright picture is bound by its height.
					{imageDecodeRequest{mode: driver.Contain, view: driver.Size{Width: 400, Height: 90}, scale: 1}, 90},
				} {
					for _, from := range []string{"bytes", "file"} {
						name := fmt.Sprintf("NSGO_WIC=%s: %s %d from %s at %d", wic, format, turn, from, r.height)
						var pic *picture
						var err error
						if from == "file" {
							pic, err = decodeImageFileRequest(t.Context(), lf, r.request, nil)
						} else {
							pic, err = decodeRequestedImage(t.Context(), data, r.request)
						}
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						if w, h := pic.sourceSize(); pic.height != r.height || w != int(want.Width) || h != int(want.Height) {
							t.Errorf("%s: %d×%d pixels of a source of %d×%d", name, pic.width, pic.height, w, h)
						}
						rgba := image.NewRGBA(image.Rect(0, 0, pic.width, pic.height))
						for i := 0; i < len(rgba.Pix); i += 4 {
							p := pic.frames[0].Pix[i:]
							rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3] = p[2], p[1], p[0], p[3]
						}
						if bad := exiftest.Check(rgba); bad != "" {
							t.Errorf("%s: %s", name, bad)
						}
						pic.free()
					}
				}
				if got, err := imageSizeFile(lf); err != nil || got != want {
					t.Errorf("%s %d: a file's size is %v, %v, want %v", format, turn, got, err, want)
				}
				if got, err := wicImageSize(data); err != nil || got != want {
					t.Errorf("%s %d: the size is %v, %v, want %v", format, turn, got, err, want)
				}
			}
		}
	}
}

// BenchmarkPhoto decodes a camera's 12-megapixel JPEG for a view and whole.
func BenchmarkPhoto(b *testing.B) {
	for _, turn := range []int{0, 1, 6} {
		data := exiftest.EncodeStored("jpeg", 3000, 4000, max(turn, 1))
		if turn > 0 {
			data = exiftest.WithOrientation(data, turn)
		}
		lf := localImage(b, data)
		for _, r := range []imageDecodeRequest{{mode: driver.Contain, view: driver.Size{Width: 400, Height: 400}, scale: 2}, {}} {
			name := fmt.Sprintf("orientation=%d/view=%v", turn, r.scale > 0)
			b.Run(name, func(b *testing.B) {
				for b.Loop() {
					pic, err := decodeImageFileRequest(b.Context(), lf, r, nil)
					if err != nil {
						b.Fatal(err)
					}
					pic.free()
				}
			})
		}
	}
}
