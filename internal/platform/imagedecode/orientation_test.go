//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
)

// TestUpright holds everything that tells an image's size or gives its pixels to the same upright picture.
func TestUpright(t *testing.T) {
	want := driver.Size{Width: exiftest.Width, Height: exiftest.Height}
	for _, format := range exiftest.Formats {
		for turn := 1; turn <= 8; turn++ {
			data := exiftest.Encode(format, turn)
			for _, layout := range []Layout{RGBA, BGRA} {
				img, err := Decode(data, Options{Layout: layout, Straight: layout == RGBA})
				if err != nil {
					t.Fatalf("%s %d: %v", format, turn, err)
				}
				if layout == BGRA {
					swapRB(img.Frames[0].Pix)
				}
				if bad := exiftest.Check(rgbaOf(img)); bad != "" || img.Size != want {
					t.Errorf("%s %d: Decode's picture of %v: %s", format, turn, img.Size, bad)
				}
			}
			if got, err := Size(data); err != nil || got != want {
				t.Errorf("%s %d: Size = %v, %v, want %v", format, turn, got, err, want)
			}
			path := filepath.Join(t.TempDir(), "image")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := SizeFile(path); err != nil || got != want {
				t.Errorf("%s %d: SizeFile = %v, %v, want %v", format, turn, got, err, want)
			}

			// What other programs get shows upright whether they read EXIF or not.
			out := Upright(data)
			if turn == 1 && !bytes.Equal(out, data) {
				t.Errorf("%s: Upright rewrote an image that is upright", format)
			}
			m, err := Decode(out, Options{Layout: RGBA})
			if err != nil {
				t.Fatal(err)
			}
			if bad := exiftest.Check(rgbaOf(m)); bad != "" || turn > 1 && Sniff(out) != PNG {
				t.Errorf("%s %d: Upright's picture: %s", format, turn, bad)
			}
			if staged, ext := NotificationEncoded(driver.ImageSource{Data: data}, func(s driver.ImageSource) ([]byte, error) { return s.Data, nil }, true); !bytes.Equal(staged, out) || turn > 1 && ext != ".png" {
				t.Errorf("%s %d: a notification's image is not Upright's", format, turn)
			}
		}
	}
}

// TestUprightAnimation turns every frame of an animated PNG.
func TestUprightAnimation(t *testing.T) {
	data := goldenAPNG(t)
	stored, err := Decode(data, Options{Layout: RGBA})
	if err != nil {
		t.Fatal(err)
	}
	img, err := Decode(exiftest.WithOrientation(data, 6), Options{Layout: RGBA})
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Frames) < 2 || len(img.Frames) != len(stored.Frames) || img.Plays != stored.Plays || img.Width != stored.Height || img.Height != stored.Width {
		t.Fatalf("%d frames of %d×%d turned to %d of %d×%d", len(stored.Frames), stored.Width, stored.Height, len(img.Frames), img.Width, img.Height)
	}
	for i := range img.Frames {
		if img.Frames[i].Delay != stored.Frames[i].Delay {
			t.Errorf("frame %d: delay %v, want %v", i, img.Frames[i].Delay, stored.Frames[i].Delay)
		}
		for y := range img.Height {
			for x := range img.Width {
				// A quarter turn clockwise: the top row was the left column.
				got, want := img.Frames[i].Pix[(y*img.Width+x)*4:][:4], stored.Frames[i].Pix[((stored.Height-1-x)*stored.Width+y)*4:][:4]
				if !bytes.Equal(got, want) {
					t.Fatalf("frame %d at %d,%d is %v, want %v", i, x, y, got, want)
				}
			}
		}
	}
}

func rgbaOf(img *Image) *image.RGBA {
	return &image.RGBA{Pix: img.Frames[0].Pix, Stride: img.Width * 4, Rect: image.Rect(0, 0, img.Width, img.Height)}
}

// TestSizeFileReadsHeadOnce holds the orientation's reader to what the size's did not read.
func TestSizeFileReadsHeadOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image")
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r := &headReader{f: f}
	if n, err := r.Read(make([]byte, 6)); n != 6 || err != nil {
		t.Fatal(n, err)
	}
	past := make([]byte, 4)
	if n, err := r.ReadAt(past, 5); n != 4 || err != nil || string(past) != "5678" {
		t.Errorf("past the head: %q, %v", past[:n], err)
	}
	f.Close()
	head := make([]byte, 4)
	if n, err := r.ReadAt(head, 2); n != 4 || err != nil || string(head) != "2345" {
		t.Errorf("the head, with the file gone: %q, %v", head[:n], err)
	}
}
