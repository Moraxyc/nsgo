//go:build linux && !android

package linux

import (
	"image"
	"image/color"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

type mprisTestPlatform struct {
	core.ApproxTextEngine
	onMount func(batch *driver.MountBatch)
}

func (p *mprisTestPlatform) Mount(batch *driver.MountBatch) {
	if p.onMount != nil {
		p.onMount(batch)
	}
}
func (*mprisTestPlatform) RequestFrame()             {}
func (*mprisTestPlatform) SubmitGPU(driver.GPUFrame) {}

// TestLinuxMPRISNowPlayingEndToEnd exercises MPRIS 2 publication, metadata,
// artwork temp-file lifecycle, PropertiesChanged and Seeked signals, transport
// method calls, and clean release/unexport against a private dbus-run-session.
func TestLinuxMPRISNowPlayingEndToEnd(t *testing.T) {
	if os.Getenv("NSGO_TEST_MPRIS") == "" {
		if _, err := exec.LookPath("dbus-run-session"); err != nil {
			t.Skip(err)
		}
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("dbus-run-session", "--", executable, "-test.run=^TestLinuxMPRISNowPlayingEndToEnd$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_MPRIS=1", "GIO_USE_VFS=local")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("private MPRIS session: %v\n%s", err, out)
		}
		if strings.Contains(string(out), "--- SKIP") {
			t.Skipf("native libraries unavailable: %s", out)
		}
		return
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	if !mprisAvailable() {
		t.Fatal("mprisAvailable() = false inside dbus-run-session")
	}

	mprisBind()
	bindPermissions()

	var (
		scopeCh = make(chan *core.Scope, 1)
		cmdsCh  = make(chan core.MediaCommand, 16)
		w       *window
	)
	w = &window{
		opts: Options{ID: "dev.nsgo.mpristest", Title: "NSGo MPRIS Test"},
	}
	w.handle = registerWindow(w)
	plat := &mprisTestPlatform{
		onMount: func(batch *driver.MountBatch) {
			for i := range batch.Items {
				it := &batch.Items[i]
				if it.Kind == driver.ItemNowPlaying {
					rev := it.Count
					upd := it.NowPlaying()
					w.post(func() { w.setNowPlaying(rev, upd) })
				}
			}
		},
	}
	e := engine.Start(plat, func(cx *core.Scope) core.Node {
		if !cx.Env().CanShowNowPlaying() {
			t.Error("Env.CanShowNowPlaying() = false")
		}
		cx.OnMediaCommand(func(cmd core.MediaCommand) {
			cmdsCh <- cmd
		})
		scopeCh <- cx
		return core.View{}
	}, engine.Options{
		Environment: driver.Environment{
			OS:         driver.OSLinux,
			Idiom:      driver.IdiomDesktop,
			NowPlaying: mprisAvailable(),
		},
	})
	w.engine = e
	defer func() {
		w.clearNowPlaying()
		w.closeTasks()
		windowHandles.Delete(w.handle)
		e.Close()
	}()

	cx := <-scopeCh

	// Create a separate client D-Bus connection to observe and control our player.
	client := trayConnection()
	if client == 0 {
		t.Fatal("could not open client D-Bus connection")
	}
	defer closeTrayConnection(client)

	wait := func(desc string, cond func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
			for gMainContextIteration(0, 0) != 0 {
			}
			if cond() {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s", desc)
			}
		}
	}

	str := func(s string) uintptr { return gVariantNewString(cstr(s)) }
	nameHasOwner := func(busName string) bool {
		reply := dbusCall(client, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "NameHasOwner", str(busName))
		if reply == 0 {
			return false
		}
		defer gVariantUnref(reply)
		child := gVariantGetChildValue(reply, 0)
		defer gVariantUnref(child)
		return permVariantGetBool(child) != 0
	}
	getProp := func(busName, iface, prop string) uintptr {
		t.Helper()
		var reply uintptr
		done := make(chan struct{})
		go func() {
			defer close(done)
			reply = dbusCall(client, busName, mprisObjectPath, "org.freedesktop.DBus.Properties", "Get", str(iface), str(prop))
		}()
		wait("Properties.Get("+iface+"."+prop+")", func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		if reply == 0 {
			t.Fatalf("Properties.Get(%s.%s) failed", iface, prop)
		}
		defer gVariantUnref(reply)
		outer := gVariantGetChildValue(reply, 0)
		defer gVariantUnref(outer)
		return gVariantGetVariant(outer)
	}

	// Subscribe to PropertiesChanged and Seeked signals on the client bus.
	var propChangedCount atomic.Int32
	var seekedCount atomic.Int32
	var lastSeekedUS atomic.Int64
	cbProp := newCallback(func(conn, sender, path, iface, signal, params, data uintptr) {
		propChangedCount.Add(1)
	})
	cbSeeked := newCallback(func(conn, sender, path, iface, signal, params, data uintptr) {
		if params != 0 && gVariantNChildren(params) >= 1 {
			v := gVariantGetChildValue(params, 0)
			lastSeekedUS.Store(gVariantGetInt64(v))
			gVariantUnref(v)
		}
		seekedCount.Add(1)
	})
	propSub := gDBusConnectionSignalSubscribe(client, nil, cstr("org.freedesktop.DBus.Properties"), cstr("PropertiesChanged"), cstr(mprisObjectPath), nil, 0, cbProp, 0, 0)
	seekSub := gDBusConnectionSignalSubscribe(client, nil, cstr(mprisPlayerInterface), cstr("Seeked"), cstr(mprisObjectPath), nil, 0, cbSeeked, 0, 0)
	defer func() {
		gDBusConnectionSignalUnsubscribe(client, propSub)
		gDBusConnectionSignalUnsubscribe(client, seekSub)
	}()
	awaitSubscriptions(t, client)

	// 1. Publish a track with pixel artwork and full transport commands.
	art1 := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			art1.SetRGBA(x, y, color.RGBA{R: 20, G: 120, B: 240, A: 255})
		}
	}
	cx.Post(func() {
		cx.SetNowPlaying(core.NowPlaying{
			Title:    "Midnight Express",
			Artist:   "NSGo Ensemble",
			Album:    "Native Sessions",
			Artwork:  &core.ImageSource{Pixels: art1},
			Duration: 3 * time.Minute,
			Position: 30 * time.Second,
			Rate:     1,
			Commands: []core.MediaCommandKind{
				core.MediaPlay,
				core.MediaPause,
				core.MediaTogglePlayPause,
				core.MediaStop,
				core.MediaNext,
				core.MediaPrevious,
				core.MediaSeek,
			},
		})
	})

	var busName string
	wait("MPRIS bus name and artwork file", func() bool {
		if w.nowPlaying == nil || w.nowPlaying.artURL == "" || w.nowPlaying.artFile == "" {
			return false
		}
		busName = w.nowPlaying.name
		return nameHasOwner(busName)
	})
	art1File := w.nowPlaying.artFile
	if _, err := os.Stat(art1File); err != nil {
		t.Fatalf("artwork file %q missing: %v", art1File, err)
	}
	wait("PropertiesChanged signal", func() bool { return propChangedCount.Load() > 0 })

	// 2. Verify org.mpris.MediaPlayer2 root properties.
	v := getProp(busName, mprisRootInterface, "Identity")
	if got := goString(gVariantGetString(v, 0)); got != "NSGo MPRIS Test" {
		t.Errorf("Identity = %q, want %q", got, "NSGo MPRIS Test")
	}
	gVariantUnref(v)

	v = getProp(busName, mprisRootInterface, "DesktopEntry")
	if got := goString(gVariantGetString(v, 0)); got != "dev.nsgo.mpristest" {
		t.Errorf("DesktopEntry = %q, want %q", got, "dev.nsgo.mpristest")
	}
	gVariantUnref(v)

	// 3. Verify org.mpris.MediaPlayer2.Player properties and Metadata.
	v = getProp(busName, mprisPlayerInterface, "PlaybackStatus")
	if got := goString(gVariantGetString(v, 0)); got != "Playing" {
		t.Errorf("PlaybackStatus = %q, want Playing", got)
	}
	gVariantUnref(v)

	v = getProp(busName, mprisPlayerInterface, "Position")
	if posUS := gVariantGetInt64(v); posUS < 30_000_000 || posUS > 40_000_000 {
		t.Errorf("Position = %d us, want around 30s", posUS)
	}
	gVariantUnref(v)

	for _, prop := range []string{"CanControl", "CanPlay", "CanPause", "CanGoNext", "CanGoPrevious", "CanSeek"} {
		b := getProp(busName, mprisPlayerInterface, prop)
		if permVariantGetBool(b) == 0 {
			t.Errorf("%s = false, want true", prop)
		}
		gVariantUnref(b)
	}

	meta := getProp(busName, mprisPlayerInterface, "Metadata")
	trackVal := gVariantLookupValue(meta, cstr("mpris:trackid"), 0)
	if trackVal == 0 {
		t.Fatal("Metadata missing mpris:trackid")
	}
	trackID := goString(gVariantGetString(trackVal, 0))
	gVariantUnref(trackVal)
	if !strings.HasPrefix(trackID, mprisTrackPrefix) {
		t.Errorf("mpris:trackid = %q, want prefix %q", trackID, mprisTrackPrefix)
	}
	if titleVal := gVariantLookupValue(meta, cstr("xesam:title"), 0); titleVal != 0 {
		if got := goString(gVariantGetString(titleVal, 0)); got != "Midnight Express" {
			t.Errorf("xesam:title = %q, want Midnight Express", got)
		}
		gVariantUnref(titleVal)
	} else {
		t.Error("Metadata missing xesam:title")
	}
	if artistVal := gVariantLookupValue(meta, cstr("xesam:artist"), 0); artistVal != 0 {
		artists := variantStringArray(artistVal)
		gVariantUnref(artistVal)
		if len(artists) != 1 || artists[0] != "NSGo Ensemble" {
			t.Errorf("xesam:artist = %v, want [NSGo Ensemble]", artists)
		}
	} else {
		t.Error("Metadata missing xesam:artist")
	}
	if albumVal := gVariantLookupValue(meta, cstr("xesam:album"), 0); albumVal != 0 {
		if got := goString(gVariantGetString(albumVal, 0)); got != "Native Sessions" {
			t.Errorf("xesam:album = %q, want Native Sessions", got)
		}
		gVariantUnref(albumVal)
	} else {
		t.Error("Metadata missing xesam:album")
	}
	if lenVal := gVariantLookupValue(meta, cstr("mpris:length"), 0); lenVal != 0 {
		if got := gVariantGetInt64(lenVal); got != (3 * time.Minute).Microseconds() {
			t.Errorf("mpris:length = %d, want %d", got, (3 * time.Minute).Microseconds())
		}
		gVariantUnref(lenVal)
	} else {
		t.Error("Metadata missing mpris:length")
	}
	if artVal := gVariantLookupValue(meta, cstr("mpris:artUrl"), 0); artVal != 0 {
		gotURL := goString(gVariantGetString(artVal, 0))
		gVariantUnref(artVal)
		parsed, err := url.Parse(gotURL)
		if err != nil || parsed.Scheme != "file" || parsed.Path != art1File {
			t.Errorf("mpris:artUrl = %q, want file://%s", gotURL, art1File)
		}
	} else {
		t.Error("Metadata missing mpris:artUrl")
	}
	gVariantUnref(meta)

	// 4. Invoke transport commands over D-Bus and verify delivery to OnMediaCommand.
	callPlayer := func(method string, args ...uintptr) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			reply := dbusCall(client, busName, mprisObjectPath, mprisPlayerInterface, method, args...)
			if reply == 0 {
				t.Errorf("MPRIS %s call failed", method)
				return
			}
			gVariantUnref(reply)
		}()
		wait("MPRIS "+method+" reply", func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
	}
	expectCmd := func(wantKind core.MediaCommandKind) core.MediaCommand {
		t.Helper()
		var got core.MediaCommand
		wait("media command", func() bool {
			select {
			case got = <-cmdsCh:
				return true
			default:
				return false
			}
		})
		if got.Kind != wantKind {
			t.Fatalf("command kind = %v, want %v", got.Kind, wantKind)
		}
		return got
	}

	callPlayer("Pause")
	expectCmd(core.MediaPause)

	callPlayer("Play")
	expectCmd(core.MediaPlay)

	callPlayer("PlayPause")
	expectCmd(core.MediaTogglePlayPause)

	callPlayer("Next")
	expectCmd(core.MediaNext)

	callPlayer("Previous")
	expectCmd(core.MediaPrevious)

	callPlayer("Stop")
	expectCmd(core.MediaStop)

	callPlayer("SetPosition", gVariantNewObjectPath(cstr("/wrong/track")), gVariantNewInt64(5_000_000))
	callPlayer("SetPosition", gVariantNewObjectPath(cstr(trackID)), gVariantNewInt64((45 * time.Second).Microseconds()))
	if cmd := expectCmd(core.MediaSeek); cmd.Position != 45*time.Second {
		t.Errorf("SetPosition delivered %v, want 45s", cmd.Position)
	}

	callPlayer("Seek", gVariantNewInt64((10 * time.Second).Microseconds()))
	if cmd := expectCmd(core.MediaSeek); cmd.Position < 39*time.Second || cmd.Position > 50*time.Second {
		t.Errorf("Seek(+10s) delivered %v, want ~40s", cmd.Position)
	}

	// 5. Update same track with a seek jump and new artwork: verify Seeked signal and old artwork cleanup.
	art2 := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			art2.SetRGBA(x, y, color.RGBA{R: 220, G: 80, B: 40, A: 255})
		}
	}
	cx.Post(func() {
		cx.SetNowPlaying(core.NowPlaying{
			Title:    "Midnight Express",
			Artist:   "NSGo Ensemble",
			Album:    "Native Sessions",
			Artwork:  &core.ImageSource{Pixels: art2},
			Duration: 3 * time.Minute,
			Position: 90 * time.Second,
			Rate:     0,
			Commands: []core.MediaCommandKind{core.MediaPlay},
		})
	})
	wait("Seeked signal and replaced artwork", func() bool {
		return seekedCount.Load() > 0 && w.nowPlaying != nil && w.nowPlaying.artFile != "" && w.nowPlaying.artFile != art1File
	})
	if got := lastSeekedUS.Load(); got != (90 * time.Second).Microseconds() {
		t.Errorf("Seeked position = %d us, want %d", got, (90 * time.Second).Microseconds())
	}
	if _, err := os.Stat(art1File); !os.IsNotExist(err) {
		t.Errorf("replaced artwork file %q still exists (err=%v)", art1File, err)
	}
	artDir := w.nowPlaying.artDir

	// 6. Clear Now Playing: bus name must drop and staged artwork dir must be removed.
	cx.Post(cx.ClearNowPlaying)
	wait("MPRIS clear and bus release", func() bool {
		return w.nowPlaying == nil && !nameHasOwner(busName)
	})
	if _, err := os.Stat(artDir); !os.IsNotExist(err) {
		t.Errorf("artwork dir %q still exists after ClearNowPlaying (err=%v)", artDir, err)
	}
}
