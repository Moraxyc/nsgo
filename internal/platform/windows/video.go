//go:build windows

package windows

// Videos, as NSH's native/video.rs: Media Foundation's media engine in frame server mode, through COM over syscall.
//
// The engine decodes on the window's Direct3D device, shared through a DXGI device manager; Direct3D's multithread protection is on, since Media Foundation's threads use the device too. While a video plays, a frame client of the window (onFrame) asks the engine for a new frame at every display frame (OnVideoStreamTick) and copies it into a texture Direct2D draws as a bitmap (TransferVideoFrame): the picture is ordinary view content, clipped, transformed and covered like any other.
//
// Every call of the engine runs on a thread of its own in the multithreaded apartment, never on the window's (mediaengine.go, #4862). The engine reports to a notify object on its own threads; each notification is posted to the main thread and finds its video again by node ID, with the serial of the source it was opened for, so a late notification of a replaced source is dropped.
//
// Events follow core's Video: EventLoadStart when a source opens, EventLoad with its duration and size once its metadata is known, EventProgress every ProgressInterval while playing, EventBuffer, EventEnd (not for a repeating video: the engine loops without ending), EventError. Controls draws a control bar of the window's own (play and pause, a scrubber, the time, mute and fullscreen) that drives the engine directly, as the platforms' controls do.
//
// A local file that declares alpha (videoalpha) reports EventError, with VideoErrorAlphaUnsupported, instead of playing. What Media Foundation's decoders output for VP8's and VP9's alpha stream and HEVC's alpha layer has not been checked on a Windows machine: the bitmap is drawn with its alpha ignored, so a decoder that drops it would show the video opaque, and drawing the frames premultiplied would rest on the unchecked assumption that it keeps it. Until a machine has checked it, such a clip goes through the app's own decoder (#107).

import (
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/videoalpha"
	"github.com/nsgo-dev/nsgo/internal/platform/videoplay"
)

var (
	mfplat                    = syscall.NewLazyDLL("mfplat.dll")
	mfStartup                 = mfplat.NewProc("MFStartup")
	mfCreateDXGIDeviceManager = mfplat.NewProc("MFCreateDXGIDeviceManager")
	mfCreateAttributes        = mfplat.NewProc("MFCreateAttributes")
	coCreateInstance          = ole32.NewProc("CoCreateInstance")
	oleaut32                  = syscall.NewLazyDLL("oleaut32.dll")
	sysAllocString            = oleaut32.NewProc("SysAllocString")
	sysFreeString             = oleaut32.NewProc("SysFreeString")
)

var (
	clsidMediaEngineClassFactory = parseGUID("b44392da-499b-446b-a4cb-005fead0e6d5")
	iidMediaEngineClassFactory   = parseGUID("4d645ace-26aa-4688-9be1-df3516990b93")
	iidMediaEngineNotify         = parseGUID("fee7c112-e776-42b5-9bbf-0048524e2bd5")
	mfMediaEngineDXGIManager     = parseGUID("065702da-1094-486d-8617-ee7cc4ee4648")
	mfMediaEngineCallback        = parseGUID("c60381b8-83a4-41f8-a3d0-de05076849a9")
	mfMediaEngineOutputFormat    = parseGUID("5066893c-8cf9-42bc-8b8a-472212e52726")
)

// Vtable indexes, from mfmediaengine.h, mfobjects.h and d3d11.h.
const (
	// IMFMediaEngine
	meSetSource              = 6
	meCanPlayType            = 13
	meGetCurrentTime         = 16
	meSetCurrentTime         = 17
	meGetDuration            = 19
	meIsPaused               = 20
	meSetDefaultPlaybackRate = 22
	meSetPlaybackRate        = 24
	meIsEnded                = 27
	meSetLoop                = 31
	mePlay                   = 32
	mePause                  = 33
	meSetMuted               = 35
	meSetVolume              = 37
	meGetNativeVideoSize     = 40
	meShutdown               = 42
	meTransferVideoFrame     = 43
	meOnVideoStreamTick      = 44

	// IMFMediaEngineClassFactory
	factoryCreateInstance = 3

	// IMFDXGIDeviceManager
	managerResetDevice = 7

	// IMFAttributes
	attributesSetUINT32  = 21
	attributesSetUnknown = 27

	// ID3D11Device
	d3dCreateTexture2D = 5
)

// MF_MEDIA_ENGINE_EVENT
const (
	mediaError          = 5
	mediaPlay           = 8
	mediaPause          = 9
	mediaLoadedMetadata = 10
	mediaWaiting        = 12
	mediaPlaying        = 13
	mediaCanPlay        = 14
	mediaSeeked         = 17
	mediaEnded          = 19
	mediaBufferStarted  = 1005
	mediaBufferEnded    = 1006
	mediaFirstFrame     = 1009
)

const (
	mfVersion          = 0x00020070 // MF_VERSION
	mfStartupFull      = 0
	clsctxInprocServer = 1
	d3dBindShader      = 0x8
	d3dBindTarget      = 0x20

	// videoFrameWait is how long a paused video waits for the frame it
	// asked for (a seek, the first frame) before its frame client stops.
	videoFrameWait = 3 * time.Second
)

// texture2DDesc is D3D11_TEXTURE2D_DESC.
type texture2DDesc struct {
	width, height, mipLevels, arraySize, format uint32
	sampleCount, sampleQuality                  uint32
	usage, bindFlags, cpuAccess, misc           uint32
}

// video is a video view's media engine and the picture it shows.
type video struct {
	w      *window
	v      *view
	engine *mediaEngine
	// serial names the source opened: notifications for another are
	// stale.
	serial uint64
	// What the engine reported so far, and whether playing was asked for,
	// applied again once the metadata is known.
	loaded, failed, buffering, playing bool
	firstFrameReady, firstFrame        bool

	playback videoplay.State

	config       driver.VideoConfig
	configured   bool
	frame        *videoFrame
	natural      [2]uint32 // the picture's size in pixels
	pumping      bool
	wantFrame    time.Time // a paused video waits for a frame until then
	progressAt   time.Time
	scrubbing    bool
	controlPause bool
	// muted is the control bar's own mute state: its volume button drives
	// the engine directly, and configure keeps it unless the app changes
	// Muted itself.
	muted bool
	// shown is what the control bar draws, sampled from the engine outside painting, so a paint never waits for the engine's thread.
	shown videoShown
	// enteredFullScreen records whether entering video fullscreen put the
	// window into fullscreen, so leaving it restores an app-owned
	// fullscreen window untouched.
	enteredFullScreen bool
}

// videoShown is a sample of the engine's state: whether it plays, and the position and duration in seconds, 0 when unknown.
type videoShown struct {
	playing        bool
	time, duration float64
}

// videoFrame is a frame in a texture shared with Direct2D.
type videoFrame struct {
	texture, bitmap *comObject
	width, height   uint32
	generation      uint64
	filled          bool
}

func (f *videoFrame) release() {
	if f != nil {
		releaseAll(&f.bitmap, &f.texture)
	}
}

// videoSerials numbers the sources opened, across views: node IDs are
// reused.
var videoSerials uint64

func (vd *video) report(e driver.Event) {
	if vd.v.events.Has(e.Kind) {
		e.ID = vd.v.id
		vd.w.engine.Dispatch(e)
	}
}

// configure applies c, opening its source when it changed.
func (vd *video) configure(c *driver.VideoConfig) {
	old := vd.config
	reopen := !vd.configured || c.Source != vd.config.Source
	vd.config, vd.configured = *c, true
	if reopen {
		vd.open()
	}
	// The media thread may have paused before its posted event reaches us.
	if !reopen && c.Paused == old.Paused && vd.loaded {
		vd.playbackChanged()
	}
	apply := vd.playback.Configure(reopen || c.Paused != old.Paused)
	if apply {
		vd.controlPause = false
		vd.playing = !c.Paused && !vd.failed
	}
	// The control bar's volume button drives the engine directly and
	// records its state in vd.muted; keep that state unless the app
	// changed Muted itself (or the source reopened).
	if reopen || c.Muted != old.Muted {
		vd.muted = c.Muted
	}
	if e := vd.engine; e != nil {
		if apply && vd.playing && vd.playback.Completed {
			e.callDouble(meSetCurrentTime, 0)
			vd.playback.Completed = false
		}
		e.call(meSetMuted, boolArg(vd.muted))
		e.callDouble(meSetVolume, float64(min(max(c.Volume, 0), 1)))
		e.call(meSetLoop, boolArg(c.Repeat))
		e.callDouble(meSetDefaultPlaybackRate, float64(c.Rate))
		e.callDouble(meSetPlaybackRate, float64(c.Rate))
		if apply {
			vd.playback.Applied(vd.playing)
			if vd.playing {
				e.call(mePlay)
			} else {
				e.call(mePause)
			}
		}
		vd.setBuffering(vd.playing && !vd.loaded && !vd.failed)
		if vd.playing {
			vd.pump()
		}
	}
	vd.redraw()
}

// open opens the source, or nothing.
func (vd *video) open() {
	vd.stop()
	if vd.fullscreen() {
		vd.setFullscreen(false) // a new source plays in place, not fullscreen
	}
	source := vd.config.Source
	if source == "" {
		return
	}
	location, ok := videoURL(source, imageload.ResourceRoot)
	if !ok {
		vd.failed = true
		vd.report(driver.Event{Kind: driver.EventError, Text: source + ": cannot resolve the video's location"})
		return
	}
	if c := videoalpha.Source(source, imageload.ResourceRoot); c != videoalpha.None {
		vd.failed = true
		vd.report(driver.Event{Kind: driver.EventError, Text: source + ": " + alphaRefused(c), Index: driver.VideoErrorAlphaUnsupported})
		return
	}
	engine, err := newMediaEngine(vd.w, vd.v.id, vd.serial)
	if err != nil {
		vd.failed = true
		vd.report(driver.Event{Kind: driver.EventError, Text: "cannot play videos: " + err.Error()})
		return
	}
	vd.report(driver.Event{Kind: driver.EventLoadStart})
	engine.onStuck = func() {
		vd.w.post(func() {
			if vd.engine == engine {
				vd.engineStuck()
			}
		})
	}
	hr := mediaEngineHung
	engine.do(func(o *comObject) {
		bstr, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(location))))
		hr = o.call(meSetSource, bstr)
		sysFreeString.Call(bstr)
	})
	if failed(hr) {
		vd.failed = true
		vd.report(driver.Event{Kind: driver.EventError, Text: source + ": " + hresultError("cannot open it", hr).Error()})
	}
	vd.engine = engine
	vd.wantFrame = time.Now().Add(videoFrameWait)
}

// videoURL returns the URL Media Foundation opens source at: "asset:"
// paths under root, a URL when it has a scheme, else a file path. ok is
// false for an asset without a root or an invalid/escaping asset path.
func videoURL(source, root string) (location string, ok bool) {
	path := source
	if driver.HasSchemePrefix(source, "asset") {
		p, err := driver.ResolveAssetPath(root, source)
		if err != nil {
			return "", false
		}
		path = p
	} else if strings.Contains(source, "://") {
		return source, true
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path)}).String(), true
}

// alphaRefused says why a video whose file declares alpha c does not play: whether Media Foundation's decoders keep the alpha of VP8 and VP9 (a stream in the blocks' additions) and of HEVC (an alpha layer) has not been checked on Windows, so NSGo does not draw them rather than risk an opaque picture.
func alphaRefused(c videoalpha.Codec) string {
	return "NSGo does not play " + c.String() + " on Windows yet, as Media Foundation's alpha output is unchecked; decode the clip in the app to keep its alpha."
}

// stop shuts the engine down and forgets the source; the last frame
// stays.
func (vd *video) stop() {
	videoSerials++
	vd.serial = videoSerials
	vd.engine.close()
	vd.engine = nil
	vd.loaded, vd.failed, vd.buffering, vd.controlPause = false, false, false, false
	vd.firstFrameReady, vd.firstFrame = false, false
	vd.playback = videoplay.State{}
	vd.natural = [2]uint32{}
	vd.wantFrame, vd.progressAt = time.Time{}, time.Time{}
}

// engineStuck gives up an engine that stopped answering (#4862): the video fails, and the window goes on.
func (vd *video) engineStuck() {
	vd.stop()
	vd.failed = true
	vd.report(driver.Event{Kind: driver.EventError, Text: vd.config.Source + ": Media Foundation stopped responding"})
	vd.redraw()
}

// close lets the video go with its view.
func (vd *video) close() {
	vd.stop()
	vd.frame.release()
	vd.frame = nil
	if vd.w.barVideo == vd {
		vd.w.barVideo = nil
		if vd.w.hwnd != 0 {
			releaseCapture.Call()
		}
	}
	if vd.fullscreen() {
		vd.setFullscreen(false) // the view is gone: leave fullscreen behind
	}
}

// seek jumps to position.
func (vd *video) seek(position time.Duration) {
	vd.seekTo(max(position.Seconds(), 0), false)
}

// seekTo jumps to t seconds and waits for its frame: in frame server mode
// a seek completes as frames are asked for.
func (vd *video) seekTo(t float64, controls bool) {
	if vd.engine == nil {
		return
	}
	vd.engine.callDouble(meSetCurrentTime, t)
	if vd.playback.Completed && t < finite(vd.engine.getDouble(meGetDuration)) {
		vd.playback.Completed, vd.playing = false, !vd.config.Paused
		if vd.playing {
			if !controls {
				vd.playback.Applied(true)
			}
			vd.engine.call(mePlay)
		}
	}
	vd.wantFrame = time.Now().Add(videoFrameWait)
	vd.pump()
}

func (vd *video) setBuffering(buffering bool) {
	if vd.buffering != buffering {
		vd.buffering = buffering
		vd.report(driver.Event{Kind: driver.EventBuffer, Buffering: buffering})
	}
}

// notified handles a notification of the engine, on the main thread.
func (vd *video) notified(serial uint64, event uint32, param1 uintptr, param2 uint32) {
	e := vd.engine
	if serial != vd.serial || e == nil {
		return
	}
	switch event {
	case mediaLoadedMetadata:
		if vd.loaded || vd.failed {
			return
		}
		vd.loaded = true
		vd.natural[0], vd.natural[1] = e.nativeSize()
		duration := finite(e.getDouble(meGetDuration))
		// Playing asked for before the source was ready.
		if vd.playing && e.isTrue(meIsPaused) {
			e.call(mePlay)
		}
		vd.setBuffering(false)
		vd.report(driver.Event{Kind: driver.EventLoad, Duration: seconds(duration), RateChangeable: true,
			Size: driver.Size{Width: driver.Points(vd.natural[0]), Height: driver.Points(vd.natural[1])}})
		vd.emitFirstFrame()
		vd.wantFrame = time.Now().Add(videoFrameWait)
		vd.pump()
	case mediaPlay:
		// A play with its data at hand, such as the bar's after its own pause, fires Play without Playing.
		vd.playbackChanged()
		vd.pump()
	case mediaPlaying:
		vd.playbackChanged()
		if vd.loaded {
			vd.setBuffering(false)
		}
		vd.pump()
	case mediaCanPlay, mediaBufferEnded:
		if vd.loaded {
			vd.setBuffering(false)
		}
	case mediaWaiting, mediaBufferStarted:
		if vd.playing && !vd.failed {
			vd.setBuffering(true)
		}
	case mediaFirstFrame:
		vd.wantFrame = time.Now().Add(videoFrameWait)
		if e.streamTick() && vd.transfer() {
			vd.wantFrame = time.Time{}
			vd.markFirstFrame()
			vd.redraw()
		} else {
			vd.pump()
		}
	case mediaSeeked:
		vd.wantFrame = time.Now().Add(videoFrameWait)
		vd.pump()
	case mediaPause:
		vd.playbackChanged()
		vd.progress()
		vd.redraw()
	case mediaEnded:
		if !vd.config.Repeat {
			vd.playback.Ended(false, seconds(finite(e.getDouble(meGetCurrentTime))))
			vd.playing = false
			vd.report(driver.Event{Kind: driver.EventEnd})
		}
		vd.redraw()
	case mediaError:
		if vd.failed {
			return
		}
		vd.failed = true
		vd.setBuffering(false)
		vd.report(driver.Event{Kind: driver.EventError, Text: mediaErrorText(uint16(param1), int32(param2))})
	}
}

// playbackChanged reads current state rather than a possibly queued notification. A natural end reports EventEnd, and app commands were recorded before the call.
func (vd *video) playbackChanged() {
	if vd.engine == nil || vd.failed {
		return
	}
	if vd.engine.isTrue(meIsEnded) {
		vd.controlPause = false
		vd.playback.Ended(vd.config.Repeat, seconds(finite(vd.engine.getDouble(meGetCurrentTime))))
		vd.playing = false
		return
	}
	playing := vd.playingNow()
	if !playing && !vd.config.Paused && !vd.controlPause {
		// Media Foundation delivers MF_MEDIA_ENGINE_EVENT_PAUSE right before
		// MF_MEDIA_ENGINE_EVENT_ENDED at natural EOF while IsEnded is still 0;
		// do not report that spontaneous pause as a control-bar pause.
		return
	}
	vd.controlPause = false
	vd.playing = playing
	if ev, ok := vd.playback.Changed(vd.playing, vd.config.Paused, driver.VideoPauseControls); ok {
		vd.report(ev)
	}
}

// progress reports the position and duration, once the source loaded.
func (vd *video) progress() {
	if vd.loaded && vd.engine != nil && vd.v.events.Has(driver.EventProgress) {
		t, d := vd.times()
		vd.report(driver.Event{Kind: driver.EventProgress, Time: seconds(t), Duration: seconds(d)})
	}
}

// pump runs the frame client, once, while the video plays or waits for a
// frame.
func (vd *video) pump() {
	if vd.pumping {
		return
	}
	vd.pumping = true
	vd.w.onFrame(func(now time.Time) bool {
		keep := !vd.v.deleted && vd.tick(now)
		if !keep {
			vd.pumping = false
		}
		return keep
	})
}

// tick is one display frame while pumping: it copies a new frame and
// reports progress, and reports whether there is more to do.
func (vd *video) tick(now time.Time) bool {
	e := vd.engine
	if e == nil {
		return false
	}
	fresh := e.streamTick() && vd.transfer()
	vd.sample()
	if fresh {
		vd.wantFrame = time.Time{}
		vd.markFirstFrame()
		vd.w.redrawAll()
	}
	playing := vd.shown.playing
	if playing && vd.loaded && now.Sub(vd.progressAt) >= vd.config.ProgressInterval {
		vd.progressAt = now
		vd.progress()
		// The control bar's time and scrubber move with it.
		if vd.config.Controls {
			vd.w.redrawAll()
		}
	}
	return playing || !vd.wantFrame.IsZero() && now.Before(vd.wantFrame)
}

// transfer copies the engine's current frame into the texture, made again
// for a new size or devices.
func (vd *video) transfer() bool {
	w, h := vd.engine.nativeSize()
	if w == 0 || h == 0 {
		return false
	}
	vd.natural = [2]uint32{w, h}
	g, err := devices()
	if err != nil {
		return false
	}
	if _, err := deviceManager(g); err != nil {
		return false
	}
	if f := vd.frame; f == nil || f.width != w || f.height != h || f.generation != gfxGeneration {
		vd.frame.release()
		if vd.frame, err = makeVideoFrame(g, w, h); err != nil {
			return false
		}
	}
	// The engine's thread holds the texture, as the call may outlive the wait.
	texture := vd.frame.texture
	texture.addRef()
	hr := mediaEngineHung
	vd.engine.do(func(o *comObject) {
		r := rect{0, 0, int32(w), int32(h)}
		black := uint32(0xff000000) // MFARGB: blue, green, red, alpha
		hr = o.call(meTransferVideoFrame, texture.ptr(), 0, uintptr(unsafe.Pointer(&r)), uintptr(unsafe.Pointer(&black)))
		texture.release()
	})
	if failed(hr) {
		return false
	}
	vd.frame.filled = true
	return true
}

func (vd *video) markFirstFrame() {
	if vd.failed || vd.firstFrame {
		return
	}
	vd.firstFrameReady = true
	vd.emitFirstFrame()
}

func (vd *video) emitFirstFrame() {
	if !vd.loaded || vd.failed || !vd.firstFrameReady || vd.firstFrame {
		return
	}
	vd.firstFrame = true
	vd.report(driver.Event{Kind: driver.EventFirstFrame})
}

// sample takes the state the control bar draws from the engine.
func (vd *video) sample() {
	var paused, ended uintptr
	var t, d float64
	if !vd.engine.do(func(o *comObject) {
		paused, ended = o.call(meIsPaused), o.call(meIsEnded)
		t, d = o.getDouble(meGetCurrentTime), o.getDouble(meGetDuration)
	}) {
		vd.shown = videoShown{}
		return
	}
	vd.shown = videoShown{playing: uint32(paused) == 0 && uint32(ended) == 0, time: finite(t), duration: finite(d)}
}

// redraw samples the engine and paints the window again.
func (vd *video) redraw() {
	vd.sample()
	vd.w.redrawAll()
}

// times returns the position and duration in seconds, 0 when unknown.
func (vd *video) times() (t, d float64) {
	if vd.engine == nil {
		return 0, 0
	}
	return finite(vd.engine.getDouble(meGetCurrentTime)), finite(vd.engine.getDouble(meGetDuration))
}

// playingNow reports whether the engine plays now.
func (vd *video) playingNow() bool {
	e := vd.engine
	return e != nil && !e.stuck && !e.isTrue(meIsPaused) && !e.isTrue(meIsEnded)
}

// barAt reports whether x, y in the view's points of a width by height
// view are on the control bar, which alone takes the pointer.
func (vd *video) barAt(x, y, width, height float32) bool {
	return vd.config.Controls && videoplay.FitsBar(width, height) && x >= 0 && x < width && y >= height-videoplay.BarHeight && y < height
}

// press handles a press on the bar at x, y: the play button plays or
// pauses, the volume button mutes or unmutes, the fullscreen button
// enters or leaves the video's fullscreen, and the track at the bottom
// scrubs. The bar's blank areas take the press and do nothing, as the
// browsers' bars do.
func (vd *video) press(x, y, width, height float32) {
	switch videoplay.Hit(x, y, width, height) {
	case videoplay.ZonePlay:
		vd.togglePlay()
	case videoplay.ZoneVolume:
		if e := vd.engine; e != nil {
			vd.muted = !vd.muted
			e.call(meSetMuted, boolArg(vd.muted))
		}
	case videoplay.ZoneFullscreen:
		vd.setFullscreen(!vd.fullscreen())
	case videoplay.ZoneTrack:
		vd.scrubbing = true
		vd.scrub(x, width)
	default:
		// Blank. The bar's blank areas stay inert, as the browsers' bars
		// do. Above the bar in fullscreen, the picture is the playback
		// surface (a press toggles play, as in a browser) and the blank
		// around it leaves fullscreen — the lightbox's
		// click-blank-to-close idiom.
		if !vd.fullscreen() || y >= height-videoplay.BarHeight {
			break
		}
		if f := vd.frame; f != nil && f.filled {
			px, py, pw, ph := videoFit(driver.Contain, float32(f.width), float32(f.height), width, height)
			if x >= px && x < px+pw && y >= py && y < py+ph {
				vd.togglePlay()
				break
			}
		}
		vd.setFullscreen(false)
	}
	vd.redraw()
}

// togglePlay plays a paused or ended video and pauses a playing one.
func (vd *video) togglePlay() {
	if e := vd.engine; e != nil {
		if vd.playingNow() {
			vd.controlPause = true
			e.call(mePause)
		} else {
			vd.controlPause = false
			if e.isTrue(meIsEnded) {
				vd.seekTo(0, true)
			}
			e.call(mePlay)
		}
	}
}

// drag follows a drag on the bar to x.
func (vd *video) drag(x, width float32) {
	if vd.scrubbing {
		vd.scrub(x, width)
		vd.redraw()
	}
}

func (vd *video) released() {
	vd.scrubbing = false
	vd.redraw()
}

// scrub seeks to the fraction of the duration x falls at on the track.
func (vd *video) scrub(x, width float32) {
	_, d := vd.times()
	if vd.engine != nil && d > 0 {
		vd.seekTo(videoplay.TrackFraction(x, width)*d, true)
	}
}

// fullscreen reports whether this video is in fullscreen now.
func (vd *video) fullscreen() bool { return vd.w.fullscreenVideo == vd }

// setFullscreen enters or leaves the video's fullscreen: the window goes
// fullscreen with it (unless already fullscreen or embedded), and the
// video's picture and bar cover the whole window until it leaves (the
// button again, clicking blank space, or Escape). One video at a time; a
// source change leaves it.
func (vd *video) setFullscreen(on bool) {
	if on {
		if vd.w.fullscreenVideo != nil {
			return // already fullscreen, or another video owns fullscreen
		}
		vd.w.fullscreenVideo = vd
		if !vd.w.embedded && !vd.w.chrome.fullScreen {
			vd.enteredFullScreen = true
			vd.w.setFullScreen(true, "")
		}
	} else {
		if !vd.fullscreen() {
			return
		}
		vd.w.fullscreenVideo = nil
		if vd.enteredFullScreen {
			vd.enteredFullScreen = false
			vd.w.setFullScreen(false, "")
		}
	}
	vd.w.refreshCursor()
	vd.redraw()
}

// videoFit returns where a picture of natural size goes in a box of size,
// as x, y, width and height.
func videoFit(mode driver.ResizeMode, nw, nh, w, h float32) (x, y, fw, fh float32) {
	b := mode.Fit(driver.Size{Width: driver.Points(nw), Height: driver.Points(nh)},
		driver.Size{Width: driver.Points(w), Height: driver.Points(h)}, driver.ObjectPosition{})
	return float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
}

// pictureHit reports whether the video takes the pointer at p of its view in a painted window by its picture (HitTestAlpha): anywhere in the fitted frame, as the frames are drawn with their alpha ignored and local clips that declare alpha are refused, so there is no alpha to read back from the GPU. A video with controls or without a frame yet takes it in its whole view.
func (vd *video) pictureHit(style *driver.ViewStyle, size driver.Size, p driver.Point) bool {
	f := vd.frame
	if vd.config.Controls || f == nil || !f.filled || driver.Painted(driver.KindView, style, 0, 0) {
		return true
	}
	fit := vd.config.ResizeMode.Fit(driver.Size{Width: driver.Points(f.width), Height: driver.Points(f.height)}, size, driver.ObjectPosition{})
	return driver.Bounds{Size: size}.Contains(p) && fit.Contains(p)
}

// drawVideo paints vd's last frame in a view of width by height points,
// fitted by its resize mode, and its control bar.
func (p *painter) drawVideo(vd *video, width, height float32) {
	p.drawVideoPicture(vd, vd.config.ResizeMode, width, height)
	if vd.config.Controls {
		p.drawVideoBar(vd, width, height)
	}
}

// drawVideoPicture paints the frame alone, fitted by mode;
// the fullscreen overlay draws it contained in the whole window.
func (p *painter) drawVideoPicture(vd *video, mode driver.ResizeMode, width, height float32) {
	if f := vd.frame; f != nil && f.filled && f.generation == gfxGeneration {
		x, y, fw, fh := videoFit(mode, float32(f.width), float32(f.height), width, height)
		d := rectF{x, y, x + fw, y + fh}
		p.dc.callF(rtDrawBitmap, 0b100, f.bitmap.ptr(), uintptr(unsafe.Pointer(&d)), f32(1), d2dInterpolationLinear, 0)
	}
}

// drawVideoBar paints the control bar along the bottom of a view of
// width by height points, laid out as the browsers' bars are: a thin
// track across the bottom, and above it a row — the round play button,
// the time, then volume and fullscreen at the right. The layout's
// geometry lives in videoplay (bar_layout.go), which the pointer's hit
// test reads too.
func (p *painter) drawVideoBar(vd *video, w, h float32) {
	if !videoplay.FitsBar(w, h) {
		return
	}
	p.fillRect(rectF{0, h - videoplay.BarHeight, w, h}, driver.Color(0x0000008c))
	white := driver.RGB(0xffffff)
	rowTop := h - videoplay.BarHeight
	rowBottom := h - videoplay.TrackH
	rowMid := (rowTop + rowBottom) / 2

	// The round play button: a translucent disc, the pause bars or the
	// play triangle inside.
	pcx, pr := float32(videoplay.BarPad+videoplay.PlaySize/2), float32(videoplay.PlaySize/2)
	disc := ellipse{pointF{pcx, rowMid}, pr, pr}
	p.dc.call(rtFillEllipse, uintptr(unsafe.Pointer(&disc)), p.solid(driver.Color(0xffffff40)).ptr())
	if vd.shown.playing {
		for _, dx := range []float32{-4.5, 1} {
			p.fillRounded(rectF{pcx + dx, rowMid - 7, pcx + dx + 3.5, rowMid + 7}, 1, white)
		}
	} else if tri := p.polygon([]pointF{{pcx - 4, rowMid - 8}, {pcx + 8, rowMid}, {pcx - 4, rowMid + 8}}); tri != nil {
		p.fillGeometry(tri, white)
		tri.release()
	}

	// The time, beside the play button on the left as the browsers put it.
	t, d := vd.shown.time, vd.shown.duration
	if videoplay.ShowTime(w) {
		if format := videoTimeFormat(); format != nil {
			text := utf16.Encode([]rune(clock(t) + " / " + clock(d)))
			r := rectF{videoplay.BarPad + videoplay.PlaySize + videoplay.RowGap, rowTop,
				videoplay.BarPad + videoplay.PlaySize + videoplay.RowGap + videoplay.TimeWidth, rowBottom}
			p.dc.call(rtDrawText, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), format.ptr(),
				uintptr(unsafe.Pointer(&r)), p.solid(white).ptr(), 0, 0)
		}
	}

	// The track across the bottom: a dim slot, the played span, and the
	// knob, which grows while scrubbing.
	fraction := 0.0
	if d > 0 {
		fraction = min(max(t/d, 0), 1)
	}
	knob := videoplay.TrackX(fraction, w)
	trackY := h - videoplay.TrackH/2
	p.fillRounded(rectF{videoplay.BarPad, trackY - 1.5, w - videoplay.BarPad, trackY + 1.5}, 1.5, driver.Color(0xffffff40))
	p.fillRounded(rectF{videoplay.BarPad, trackY - 1.5, max(knob, videoplay.BarPad), trackY + 1.5}, 1.5, white)
	r := float32(4)
	if vd.scrubbing {
		r = 5
	}
	k := ellipse{pointF{knob, trackY}, r, r}
	p.dc.call(rtFillEllipse, uintptr(unsafe.Pointer(&k)), p.solid(white).ptr())

	// Volume to the left of the fullscreen button: the horn, then a
	// slash when muted or a wave bar when not.
	vx := w - videoplay.BarPad - videoplay.IconSize - videoplay.RowGap - videoplay.IconSize/2
	p.fillRect(rectF{vx - 7, rowMid - 3, vx - 3, rowMid + 3}, white)
	if horn := p.polygon([]pointF{{vx - 3, rowMid - 3}, {vx + 2, rowMid - 3}, {vx + 7, rowMid - 8},
		{vx + 7, rowMid + 8}, {vx + 2, rowMid + 3}, {vx - 3, rowMid + 3}}); horn != nil {
		p.fillGeometry(horn, white)
		horn.release()
	}
	if vd.muted {
		if slash := p.polygon([]pointF{{vx - 8, rowMid + 7}, {vx - 5, rowMid + 7}, {vx + 9, rowMid - 7},
			{vx + 6, rowMid - 7}}); slash != nil {
			p.fillGeometry(slash, white)
			slash.release()
		}
	} else {
		p.fillRounded(rectF{vx + 10, rowMid - 4, vx + 12.5, rowMid + 4}, 1.25, white)
	}

	// Fullscreen at the far right: four outward corner brackets to enter
	// fullscreen, or four inward corner brackets while fullscreen.
	fx := w - videoplay.BarPad - videoplay.IconSize/2
	var brackets [8]rectF
	if vd.fullscreen() {
		// Inward corners at (fx±2, rowMid±2) with legs reaching (fx±8, rowMid±8).
		brackets = [8]rectF{
			{fx - 8, rowMid - 4, fx - 2, rowMid - 2}, // top-left: across
			{fx - 4, rowMid - 8, fx - 2, rowMid - 2}, //           up
			{fx + 2, rowMid - 4, fx + 8, rowMid - 2}, // top-right
			{fx + 2, rowMid - 8, fx + 4, rowMid - 2},
			{fx - 8, rowMid + 2, fx - 2, rowMid + 4}, // bottom-left
			{fx - 4, rowMid + 2, fx - 2, rowMid + 8},
			{fx + 2, rowMid + 2, fx + 8, rowMid + 4}, // bottom-right
			{fx + 2, rowMid + 2, fx + 4, rowMid + 8},
		}
	} else {
		const outer = float32(8)
		brackets = [8]rectF{
			{fx - outer, rowMid - outer, fx - outer + 6, rowMid - outer + 2}, // top-left: across
			{fx - outer, rowMid - outer, fx - outer + 2, rowMid - outer + 6}, //          down
			{fx + outer - 6, rowMid - outer, fx + outer, rowMid - outer + 2}, // top-right
			{fx + outer - 2, rowMid - outer, fx + outer, rowMid - outer + 6},
			{fx - outer, rowMid + outer - 2, fx - outer + 6, rowMid + outer}, // bottom-left
			{fx - outer, rowMid + outer - 6, fx - outer + 2, rowMid + outer},
			{fx + outer - 6, rowMid + outer - 2, fx + outer, rowMid + outer}, // bottom-right
			{fx + outer - 2, rowMid + outer - 6, fx + outer, rowMid + outer},
		}
	}
	for _, b := range brackets {
		p.fillRect(b, white)
	}
}

// drawFullscreenVideo paints the window's fullscreen video over
// everything: a black backdrop, the picture contained in the window, and
// its control bar across it. The frame loop calls it after the view
// tree's draws and before the overlays, so the page below takes nothing
// of the picture, and the pointer's barAt routes every press to the bar.
func (p *painter) drawFullscreenVideo(size driver.Size) {
	vd := p.w.fullscreenVideo
	if vd == nil {
		return
	}
	// The tree draw leaves the painter's transform at the last view's
	// world matrix; the overlays draw in window coordinates, so identity
	// first — as drawScanner and drawAlert do.
	p.setTransform(identity)
	w, h := float32(size.Width), float32(size.Height)
	p.fillRect(rectF{0, 0, w, h}, driver.RGB(0x000000))
	p.drawVideoPicture(vd, driver.Contain, w, h)
	p.drawVideoBar(vd, w, h)
}

// videoTimeFormat is the control bar's time format, made once.
func videoTimeFormat() *comObject {
	if timeFormat == nil {
		f := textFormat(driver.Font{Size: 12, Weight: driver.FontWeightNormal})
		if f == nil {
			return nil
		}
		f.call(formatSetTextAlignment, dwAlignLeading)
		f.call(formatSetParagraphAlignment, dwParagraphCenter)
		timeFormat = f
	}
	return timeFormat
}

var timeFormat *comObject

// clock formats a time for the control bar: m:ss, h:mm:ss from an hour
// on.
func clock(seconds float64) string {
	total := 0
	if !math.IsInf(seconds, 0) && !math.IsNaN(seconds) && seconds > 0 {
		total = int(seconds)
	}
	h, m, s := total/3600, total/60%60, total%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// finite is x, or 0 when it is not a finite number: live streams have no
// duration.
func finite(x float64) float64 {
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return 0
	}
	return x
}

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// mediaErrorText is what a media engine error means, for apps.
func mediaErrorText(code uint16, hr int32) string {
	what := "The video cannot be played."
	switch code {
	case 1:
		what = "Loading was aborted."
	case 2:
		what = "A network error stopped the download."
	case 3:
		what = "The video cannot be decoded."
	case 4:
		what = "The source cannot be played (unsupported format, or not found)."
	case 5:
		what = "The video is encrypted."
	}
	if hr == 0 {
		return what
	}
	return fmt.Sprintf("%s (0x%08X)", what, uint32(hr))
}

// mfStarted reports whether Media Foundation started, which it does once
// for the process and never shuts down.
var (
	mfStartedOnce sync.Once
	mfStartedVal  error
)

func mfStarted() error {
	mfStartedOnce.Do(func() {
		mfStartedVal = func() error {
			if err := mfStartup.Find(); err != nil {
				return err
			}
			if hr, _, _ := mfStartup.Call(mfVersion, mfStartupFull); failed(hr) {
				return hresultError("Media Foundation could not start", hr)
			}
			return nil
		}()
	})
	return mfStartedVal
}

// The device manager media engines decode with: the main thread's
// Direct3D device, its reset token, and the device generation it holds.
var (
	mfManager           *comObject
	mfManagerToken      uint32
	mfManagerGeneration uint64
)

// deviceManager returns the DXGI device manager, holding the current
// device.
func deviceManager(g *gfx) (*comObject, error) {
	if mfManager == nil {
		if hr, _, _ := mfCreateDXGIDeviceManager.Call(uintptr(unsafe.Pointer(&mfManagerToken)),
			uintptr(unsafe.Pointer(&mfManager))); failed(hr) || mfManager == nil {
			mfManager = nil
			return nil, hresultError("no DXGI device manager", hr)
		}
	}
	if mfManagerGeneration != gfxGeneration {
		if hr := mfManager.call(managerResetDevice, g.d3d.ptr(), uintptr(mfManagerToken)); failed(hr) {
			return nil, hresultError("the device manager took no device", hr)
		}
		mfManagerGeneration = gfxGeneration
	}
	return mfManager, nil
}

// newMediaEngine makes a media engine reporting to w for video id, source
// serial.
func newMediaEngine(w *window, id driver.NodeID, serial uint64) (*mediaEngine, error) {
	if err := mfStarted(); err != nil {
		return nil, err
	}
	g, err := devices()
	if err != nil {
		return nil, err
	}
	manager, err := deviceManager(g)
	if err != nil {
		return nil, err
	}
	// EventNotify comes on Media Foundation's threads.
	notify := newNotify(&iidMediaEngineNotify, func(event, param1, param2 uintptr) {
		w.post(func() {
			if v := w.view(id); v != nil && v.video != nil {
				v.video.notified(serial, uint32(event), param1, uint32(param2))
			}
		})
	})
	defer notify.release()
	var attributes *comObject
	if hr, _, _ := mfCreateAttributes.Call(uintptr(unsafe.Pointer(&attributes)), 3); failed(hr) || attributes == nil {
		return nil, hresultError("no media attributes", hr)
	}
	defer attributes.release()
	attributes.call(attributesSetUnknown, uintptr(unsafe.Pointer(&mfMediaEngineDXGIManager)), manager.ptr())
	attributes.call(attributesSetUnknown, uintptr(unsafe.Pointer(&mfMediaEngineCallback)), notify.ptr())
	attributes.call(attributesSetUINT32, uintptr(unsafe.Pointer(&mfMediaEngineOutputFormat)), dxgiFormatBGRA)
	return newMediaEngineOn(0, attributes, mediaCallWait)
}

func createMediaEngine(flags uintptr, attributes *comObject) (*comObject, error) {
	var factory *comObject
	if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMediaEngineClassFactory)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidMediaEngineClassFactory)), uintptr(unsafe.Pointer(&factory))); failed(hr) || factory == nil {
		return nil, hresultError("no media engine factory", hr)
	}
	defer factory.release()
	var engine *comObject
	if hr := factory.call(factoryCreateInstance, flags, attributes.ptr(), uintptr(unsafe.Pointer(&engine))); failed(hr) || engine == nil {
		return nil, hresultError("no media engine", hr)
	}
	return engine, nil
}

// makeVideoFrame makes a BGRA texture of width by height pixels and the
// Direct2D bitmap on it.
func makeVideoFrame(g *gfx, width, height uint32) (*videoFrame, error) {
	desc := texture2DDesc{width: width, height: height, mipLevels: 1, arraySize: 1, format: dxgiFormatBGRA,
		sampleCount: 1, bindFlags: d3dBindTarget | d3dBindShader}
	f := &videoFrame{width: width, height: height, generation: gfxGeneration}
	if hr := g.d3d.call(d3dCreateTexture2D, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&f.texture))); failed(hr) {
		return nil, hresultError("no frame texture", hr)
	}
	surface := f.texture.query(&iidDXGISurface)
	if surface == nil {
		f.release()
		return nil, hresultError("no frame surface", eNoInterface)
	}
	defer surface.release()
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaIgnore, dpiX: 96, dpiY: 96}
	if hr := g.dc.call(dcCreateBitmapFromDxgiSurface, surface.ptr(), uintptr(unsafe.Pointer(&props)),
		uintptr(unsafe.Pointer(&f.bitmap))); failed(hr) {
		f.bitmap = nil
		f.release()
		return nil, hresultError("no frame bitmap", hr)
	}
	return f, nil
}
