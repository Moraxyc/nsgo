package windows

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestToastImageFileURI(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{`C:\Users\Ada Lovelace\AppData\Local\nsgo\pic.png`, "file:///C:/Users/Ada%20Lovelace/AppData/Local/nsgo/pic.png"},
		{`\\server\share\dir\a b.jpg`, "file://server/share/dir/a%20b.jpg"},
		{"/tmp/icon.png", "file:///tmp/icon.png"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := toastImageFileURI(tc.in); got != tc.want {
			t.Errorf("toastImageFileURI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStageToastImageAndRepeatPersistence(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	pix := image.NewRGBA(image.Rect(0, 0, 4, 4))
	pix.SetRGBA(0, 0, color.RGBA{R: 12, G: 34, B: 56, A: 255})

	p1 := stageToastImage(ctx, dir, driver.ImageSource{Pixels: pix})
	if p1 == "" || !strings.HasSuffix(p1, ".png") {
		t.Fatalf("staged Pixels path = %q, want *.png", p1)
	}
	// Identical content reuses the same cached file.
	p2 := stageToastImage(ctx, dir, driver.ImageSource{Pixels: pix})
	if p2 != p1 {
		t.Errorf("second stage = %q, want content-addressed reuse %q", p2, p1)
	}

	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, pix, nil); err != nil {
		t.Fatal(err)
	}
	jp := stageToastImage(ctx, dir, driver.ImageSource{Data: jpg.Bytes()})
	if jp == "" || !strings.HasSuffix(jp, ".jpg") {
		t.Fatalf("staged JPEG path = %q, want *.jpg", jp)
	}

	// Repeating schedule persists and restores the staged icon and image URIs.
	iconURI, imgURI := toastImageFileURI(p1), toastImageFileURI(jp)
	schedPath := filepath.Join(t.TempDir(), toastScheduleName)
	var scheduled []driver.Notification
	mgr := newToastRepeatManager(schedPath, func(n driver.Notification) (time.Time, bool) {
		scheduled = append(scheduled, n)
		return n.At, true
	}, nil, nil)
	base := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	mgr.sched.Now = func() time.Time { return base }
	ok := mgr.Schedule(driver.Notification{
		ID:     "daily-avatar",
		Title:  "Morning",
		Icon:   driver.ImageSource{URI: iconURI},
		Image:  driver.ImageSource{URI: imgURI},
		At:     base.Add(time.Hour),
		Repeat: driver.NotificationDaily,
	})
	if !ok {
		t.Fatal("Schedule failed")
	}
	mgr.Stop()

	// Rearm in a new manager restores both URIs.
	var rearmed []driver.Notification
	mgr2 := newToastRepeatManager(schedPath, func(n driver.Notification) (time.Time, bool) {
		rearmed = append(rearmed, n)
		return n.At, true
	}, nil, nil)
	mgr2.sched.Now = func() time.Time { return base.Add(30 * time.Minute) }
	mgr2.Rearm()
	mgr2.Stop()
	if len(rearmed) != 1 || rearmed[0].Icon.URI != iconURI || rearmed[0].Image.URI != imgURI {
		t.Fatalf("rearmed = %+v, want Icon.URI=%q Image.URI=%q", rearmed, iconURI, imgURI)
	}

	// Pruning bounds the directory size.
	pruneDir := t.TempDir()
	for i := range 5 {
		f := filepath.Join(pruneDir, string(rune('a'+i))+".png")
		_ = os.WriteFile(f, []byte{byte(i)}, 0o600)
		ts := base.Add(time.Duration(i) * time.Second)
		_ = os.Chtimes(f, ts, ts)
	}
	pruneToastImages(pruneDir, 2)
	entries, err := os.ReadDir(pruneDir)
	if err != nil || len(entries) != 2 {
		t.Errorf("after prune: %d entries (err=%v), want 2", len(entries), err)
	}
}
