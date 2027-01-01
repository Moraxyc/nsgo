//go:build darwin

package apple

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The delegate's class registers once: asking for the permission, showing notifications and launching each set the delegate, and a second registration would panic.
func TestNotificationDelegateRegistersOnce(t *testing.T) {
	first, second := notificationDelegate(), notificationDelegate()
	if first == 0 || first != second {
		t.Fatalf("notificationDelegate() = %#x then %#x, want one delegate", first, second)
	}
	if !MsgBool(first, sel("respondsToSelector:"), uintptr(sel("userNotificationCenter:didReceiveNotificationResponse:withCompletionHandler:"))) {
		t.Fatal("the delegate does not answer notification presses")
	}
}

// Whoever shows or closes a notification goes on at once, also while the system's notification service answers nothing, and the calls still reach it in order.
func TestNotificationCallsWaitForNoOne(t *testing.T) {
	var q callQueue
	stuck, done := make(chan struct{}), make(chan int, 3)
	q.do(func() { <-stuck; done <- 1 })
	q.do(func() { done <- 2 })
	q.do(func() { done <- 3 })
	select {
	case n := <-done:
		t.Fatalf("call %d ran before the one that is stuck", n)
	default:
	}
	close(stuck)
	for want := 1; want <= 3; want++ {
		if got := <-done; got != want {
			t.Fatalf("call %d ran in place of %d", got, want)
		}
	}
	q.do(func() { done <- 4 })
	if got := <-done; got != 4 {
		t.Fatalf("call %d ran after the queue was empty", got)
	}
}

// testBadges gets what a center of testBadgeCenter is told to show.
var testBadges = make(chan int, 1)

// testBadgeCenter makes a notification center that only sets badges. Its class registers once, however often the test runs.
var testBadgeCenter = sync.OnceValue(func() objc.ID {
	return objc.ID(RegisterClass("NsgoTestBadgeCenter", Class("NSObject"), nil, []objc.MethodDef{
		{Cmd: sel("setBadgeCount:withCompletionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, count int, _ objc.ID) { testBadges <- count }},
	})).Send(sel("new"))
})

// The badge waits its turn behind a call that is stuck, and whoever sets it goes on at once.
func TestCenterBadgeWaitsForNoOne(t *testing.T) {
	real := notificationCenter()
	notificationCenterVal = testBadgeCenter()
	defer func() { notificationCenterVal = real }()

	stuck := make(chan struct{})
	notificationCalls.do(func() { <-stuck })
	if !SetCenterBadge(3) {
		t.Error("the center can set a badge, and SetCenterBadge says it cannot")
	}
	select {
	case <-testBadges:
		t.Error("the badge was set ahead of the call that is stuck")
	default:
	}
	close(stuck)
	select {
	case got := <-testBadges:
		if got != 3 {
			t.Errorf("the badge is %d, want 3", got)
		}
	case <-time.After(10 * time.Second):
		t.Error("the badge was never set")
	}
}

func TestStageNotificationImage(t *testing.T) {
	ctx := context.Background()

	// Pixels -> staged PNG file.
	pix := image.NewRGBA(image.Rect(0, 0, 4, 4))
	pix.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	WithPool(func() {
		p := stageNotificationImage(ctx, driver.ImageSource{Pixels: pix})
		if p == "" || !strings.HasSuffix(p, ".png") {
			t.Fatalf("Pixels staged path = %q, want *.png", p)
		}
		defer os.Remove(p)
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if driver.SniffImage(data) != "image/png" {
			t.Fatalf("staged Pixels format = %q, want image/png", driver.SniffImage(data))
		}
	})

	// JPEG bytes -> staged .jpg file.
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, pix, nil); err != nil {
		t.Fatal(err)
	}
	WithPool(func() {
		p := stageNotificationImage(ctx, driver.ImageSource{Data: jpgBuf.Bytes()})
		if p == "" || !strings.HasSuffix(p, ".jpg") {
			t.Fatalf("JPEG staged path = %q, want *.jpg", p)
		}
		defer os.Remove(p)
		got, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(got, jpgBuf.Bytes()) {
			t.Fatalf("staged JPEG mismatch: err=%v len=%d want %d", err, len(got), jpgBuf.Len())
		}
	})

	// Local file -> copied to temp path so UNNotificationAttachment does not move the caller's file.
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, pix); err != nil {
		t.Fatal(err)
	}
	orig := filepath.Join(t.TempDir(), "avatar.png")
	if err := os.WriteFile(orig, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	WithPool(func() {
		p := stageNotificationImage(ctx, driver.ImageSource{URI: orig})
		if p == "" || p == orig || !strings.HasSuffix(p, ".png") {
			t.Fatalf("local file staged path = %q (orig=%q), want distinct *.png", p, orig)
		}
		defer os.Remove(p)
		if _, err := os.Stat(orig); err != nil {
			t.Fatalf("original file missing after staging: %v", err)
		}
	})

	// SVG -> rasterized to staged .png file.
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="#00ff00"/></svg>`)
	WithPool(func() {
		p := stageNotificationImage(ctx, driver.ImageSource{Data: svg})
		if p == "" || !strings.HasSuffix(p, ".png") {
			t.Fatalf("SVG staged path = %q, want *.png", p)
		}
		defer os.Remove(p)
		data, err := os.ReadFile(p)
		if err != nil || driver.SniffImage(data) != "image/png" {
			t.Fatalf("staged SVG format = %q err=%v, want image/png", driver.SniffImage(data), err)
		}
	})

	// Empty and invalid data -> "".
	WithPool(func() {
		if p := stageNotificationImage(ctx, driver.ImageSource{}); p != "" {
			_ = os.Remove(p)
			t.Fatalf("empty source staged %q, want empty", p)
		}
		if p := stageNotificationImage(ctx, driver.ImageSource{Data: []byte("not an image")}); p != "" {
			_ = os.Remove(p)
			t.Fatalf("invalid source staged %q, want empty", p)
		}
	})

	// Unsupported file type given to notificationAttachment is rejected and removed cleanly.
	if _, err := loadOptional(notificationsPath); err == nil && Class("UNNotificationAttachment") != 0 {
		bad := filepath.Join(t.TempDir(), "bad.txt")
		if err := os.WriteFile(bad, []byte("not an image"), 0o600); err != nil {
			t.Fatal(err)
		}
		WithPool(func() {
			if att := notificationAttachment(bad); att != 0 {
				t.Fatalf("notificationAttachment(bad) = %#x, want 0", att)
			}
		})
		if _, err := os.Stat(bad); !os.IsNotExist(err) {
			t.Fatalf("bad temp file not removed on attachment error: err=%v", err)
		}
	}
}

func TestNotificationAttached(t *testing.T) {
	icon := driver.ImageSource{URI: "asset:/icon.png"}
	img := driver.ImageSource{URI: "asset:/photo.jpg"}
	if got := notificationAttached(driver.Notification{Icon: icon, Image: img}); got.URI != img.URI {
		t.Errorf("both set: got %q, want %q", got.URI, img.URI)
	}
	if got := notificationAttached(driver.Notification{Icon: icon}); got.URI != icon.URI {
		t.Errorf("icon only: got %q, want %q", got.URI, icon.URI)
	}
	if got := notificationAttached(driver.Notification{}); !got.Empty() {
		t.Errorf("neither set: got %+v, want empty", got)
	}
}
