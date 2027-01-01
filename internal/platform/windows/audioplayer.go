//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

const (
	mfMediaAudioOnly = 1
	meSetPreload     = 10
	meIsSeeking      = 15
	meHasAudio       = 39
	meSetByteStream  = 45 // IMFMediaEngineEx::SetSourceFromByteStream
	mePreloadAuto    = 4
)

var iidMediaEngineEx = parseGUID("83015ead-b1e6-40d0-a98a-37145ffe1ad1")

// winAudioPlayer owns an audio-only Media Foundation engine. Its events
// and timers take one hop to the window thread before reading native state.
type winAudioPlayer struct {
	a                   *windowAudio
	id                  uint32
	source              driver.ImageSource
	media               *mediaEngine
	serial              uint64
	cancel              context.CancelFunc
	loadTimer, ticker   *time.Timer
	volume, rate        float32
	loop, opened, ended bool
	wanted, playing     bool
	playSent, buffering bool
	seekQueued, seeking bool
	seeks, laps         uint32
	position, duration  time.Duration
	interval            time.Duration
	// loopStart is where a loop starts over once a pass ends, at loopEnd or the end of the track (driver.AudioLoopEnd).
	loopStart, loopEnd time.Duration
	// ticked is when the ticker last reported progress, or started.
	ticked time.Time
	// downmix is the engine's audio effect that mixes it down to mono while the surface's output is, nil in an engine opened while it was not.
	downmix *monoTransform
	// reopening says that the source loads again, in an engine with a downmix.
	reopening bool
}

func (p *winAudioPlayer) apply(r *driver.AudioRequest) {
	switch r.Command {
	case driver.AudioPreload:
		p.preload()
	case driver.AudioResume:
		p.wanted = true
		if p.opened {
			p.start()
		} else {
			p.preload()
		}
	case driver.AudioPause:
		p.pause()
	case driver.AudioSeek:
		p.seeks++
		p.seekQueued, p.ended, p.position = true, false, r.Position
		p.seek()
	case driver.AudioSet:
		moved := r.Rate != p.rate || r.Loop != p.loop
		p.volume, p.rate, p.loop = r.Volume, r.Rate, r.Loop
		p.applySettings()
		// A new rate or loop moves when a loop end comes.
		if moved && p.ticker != nil {
			p.tickLater()
		}
	}
}

func (p *winAudioPlayer) preload() {
	if p.media != nil || p.cancel != nil {
		return
	}
	p.serial++
	serial := p.serial
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.loadTimer = time.AfterFunc(time.Minute, func() {
		p.a.w.post(func() {
			if p.serial == serial && !p.opened {
				p.fail(p.sourceError(), "timed out opening the audio source")
			}
		})
	})
	go func(src driver.ImageSource) {
		uri, data, err := prepareAudioInput(ctx, src)
		if ctx.Err() != nil {
			return
		}
		p.a.w.post(func() {
			if p.serial != serial {
				return
			}
			if err != nil {
				p.fail(driver.AudioNotSupported, err.Error())
				return
			}
			p.open(uri, data, serial)
		})
	}(p.source)
}

// prepareAudioInput resolves local paths like video and leaves remote
// sources to Media Foundation so it can stream them. In-memory sources
// get a file name for Media Foundation's byte-stream handlers.
func prepareAudioInput(ctx context.Context, src driver.ImageSource) (string, []byte, error) {
	if len(src.Data) > 0 || strings.HasPrefix(src.URI, "data:") {
		data, err := imageload.Load(ctx, src, nil)
		if err != nil {
			return "", nil, err
		}
		if len(data) == 0 {
			return "", nil, errors.New("the audio source is empty")
		}
		return "file:///nsgo-audio" + audioExtension(data, src.URI), data, nil
	}
	if src.URI == "" || !utf8.ValidString(src.URI) || strings.ContainsRune(src.URI, 0) {
		return "", nil, errors.New("the audio location is invalid")
	}
	if remoteAudio(src.URI) {
		return src.URI, nil, nil
	}
	uri := src.URI
	if !strings.HasPrefix(strings.ToLower(uri), "file:") {
		var ok bool
		uri, ok = videoURL(uri, imageload.ResourceRoot)
		if !ok {
			return "", nil, errors.New("cannot resolve the audio location")
		}
	}
	u, err := url.Parse(uri)
	if err != nil {
		return "", nil, err
	}
	path, err := driver.FileURLPath(u, true)
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return "", nil, err
	}
	return uri, nil, nil
}

func (p *winAudioPlayer) open(uri string, data []byte, serial uint64) {
	media, err := p.makeEngine(serial)
	if err != nil {
		p.fail(driver.AudioUnavailable, err.Error())
		return
	}
	p.media = media
	media.call(meSetPreload, mePreloadAuto)
	p.applySettings()
	if p.a.mono {
		p.insertDownmix()
	}
	if err := setAudioSource(media, uri, data); err != nil {
		p.fail(p.sourceError(), err.Error())
	}
}

func (p *winAudioPlayer) makeEngine(serial uint64) (*mediaEngine, error) {
	audioOutputOpens.Add(1)
	if err := mfStarted(); err != nil {
		return nil, err
	}
	notify := newNotify(&iidMediaEngineNotify, func(event, param1, param2 uintptr) {
		p.a.w.post(func() {
			if p.serial == serial && p.media != nil {
				p.notified(uint32(event), param1, param2)
			}
		})
	})
	defer notify.release()
	var attributes *comObject
	if hr, _, _ := mfCreateAttributes.Call(uintptr(unsafe.Pointer(&attributes)), 1); failed(hr) || attributes == nil {
		return nil, hresultError("no audio media attributes", hr)
	}
	defer attributes.release()
	if hr := attributes.call(attributesSetUnknown, uintptr(unsafe.Pointer(&mfMediaEngineCallback)), notify.ptr()); failed(hr) {
		return nil, hresultError("cannot observe the audio player", hr)
	}
	media, err := newMediaEngineOn(mfMediaAudioOnly, attributes, mediaCallWait)
	if err != nil {
		return nil, err
	}
	media.onStuck = func() {
		p.a.w.post(func() {
			if p.media == media {
				p.fail(driver.AudioFailed, "Media Foundation stopped responding")
			}
		})
	}
	return media, nil
}

// insertDownmix gives the engine the effect that mixes it down to mono, before the source loads, as the engine applies effects as it loads one. The effect is optional, so a format it cannot pass still plays, in stereo.
func (p *winAudioPlayer) insertDownmix() {
	t := newMonoTransform(p.a.mono)
	// The engine's thread holds the effect, as the call may outlive the wait.
	t.addRef()
	inserted := false
	p.media.do(func(o *comObject) {
		defer t.release()
		ext := o.query(&iidMediaEngineEx)
		if ext == nil {
			return
		}
		defer ext.release()
		inserted = !failed(ext.call(meInsertAudioEffect, t.ptr(), 1))
	})
	if !inserted {
		t.release()
		return
	}
	p.downmix = t
}

// setMono mixes the player down to mono, or not: from its next buffer with a downmix, and otherwise, as an engine takes effects only before its source, in a new engine from where the player is.
func (p *winAudioPlayer) setMono(on bool) {
	if p.downmix != nil {
		p.downmix.mono.Store(on)
	} else if on && p.media != nil {
		p.reopen()
	}
}

// reopen opens the player's source again in a new engine, from where it is. A source that cannot seek, such as a live one, starts over.
func (p *winAudioPlayer) reopen() {
	if p.opened {
		if !p.seekQueued && !p.seeking && !p.ended {
			p.position = max(0, seconds(finite(p.media.getDouble(meGetCurrentTime))))
		}
		p.seekQueued = !p.ended && (p.seekQueued || p.seeking || p.position > 0)
		p.reopening = true
	}
	p.dropEngine()
	p.setBuffering(p.wanted)
	p.preload()
}

func setAudioSource(media *mediaEngine, uri string, data []byte) error {
	err := hresultError("cannot open the audio source", mediaEngineHung)
	media.do(func(o *comObject) { err = setAudioSourceOn(o, uri, data) })
	return err
}

// setAudioSourceOn opens uri, or data named uri, on the engine's thread.
func setAudioSourceOn(media *comObject, uri string, data []byte) error {
	name, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(uri))))
	if name == 0 {
		return errors.New("cannot allocate the audio source name")
	}
	defer sysFreeString.Call(name)
	var hr uintptr
	if len(data) == 0 {
		hr = media.call(meSetSource, name)
	} else {
		stream, err := mediaByteStream(data, uri)
		if err != nil {
			return err
		}
		defer stream.release()
		ext := media.query(&iidMediaEngineEx)
		if ext == nil {
			return errors.New("the media engine cannot read audio from a byte stream")
		}
		defer ext.release()
		hr = ext.call(meSetByteStream, stream.ptr(), name)
	}
	if failed(hr) {
		return hresultError("cannot open the audio source", hr)
	}
	return nil
}

func (p *winAudioPlayer) applySettings() {
	if p.media != nil {
		p.media.callDouble(meSetVolume, float64(p.volume))
		p.media.callDouble(meSetDefaultPlaybackRate, float64(p.rate))
		p.media.callDouble(meSetPlaybackRate, float64(p.rate))
	}
}

func (p *winAudioPlayer) start() {
	if p.ended {
		p.ended, p.seekQueued, p.position = false, true, 0
		p.seek()
	}
	if p.playing && !p.buffering {
		p.report(driver.AudioEvent{Phase: driver.AudioPlaying})
		return
	}
	if p.playSent {
		return
	}
	p.applySettings()
	if hr := p.media.call(mePlay); failed(hr) {
		p.fail(driver.AudioFailed, hresultError("cannot start audio playback", hr).Error())
		return
	}
	p.playSent = true
}

func (p *winAudioPlayer) pause() {
	p.wanted, p.playSent, p.playing = false, false, false
	if p.media != nil {
		p.media.call(mePause)
	}
	p.stopTicker()
	p.setBuffering(false)
	if p.opened && !p.seekQueued && !p.seeking {
		p.position = max(0, seconds(finite(p.media.getDouble(meGetCurrentTime))))
	}
	p.report(driver.AudioEvent{Phase: driver.AudioPaused, PauseReason: driver.AudioPauseApp, Position: p.position, Duration: p.duration, Seeks: p.seeks, Laps: p.laps})
}

func (p *winAudioPlayer) seek() {
	if !p.opened || !p.seekQueued {
		return
	}
	if p.duration > 0 {
		p.position = min(p.position, p.duration)
	}
	p.seekQueued = false
	hr := p.media.callDouble(meSetCurrentTime, p.position.Seconds())
	p.seeking = !failed(hr) && p.media.isTrue(meIsSeeking)
	if !p.seeking {
		p.reportPosition(driver.AudioProgress)
	}
}

func (p *winAudioPlayer) notified(event uint32, param1, param2 uintptr) {
	switch event {
	case mediaLoadedMetadata:
		if p.opened {
			return
		}
		if !p.media.isTrue(meHasAudio) {
			p.fail(driver.AudioDecode, "the source has no audio")
			return
		}
		p.opened = true
		p.stopLoading()
		p.duration = max(0, seconds(finite(p.media.getDouble(meGetDuration))))
		if !p.reopening {
			p.report(driver.AudioEvent{Phase: driver.AudioOpened, Duration: p.duration})
			p.seekQueued = p.seekQueued || p.position > 0
		}
		p.reopening = false
		p.seek()
		if p.wanted {
			p.start()
		}
	case mediaPlaying:
		if p.wanted && p.playSent {
			starts := !p.playing
			p.playing = true
			if starts {
				p.tickLater()
			}
			p.report(driver.AudioEvent{Phase: driver.AudioPlaying})
		}
		p.setBuffering(false)
	case mediaCanPlay, mediaBufferEnded:
		p.setBuffering(false)
	case mediaWaiting, mediaBufferStarted:
		if p.wanted {
			p.setBuffering(true)
		}
	case mediaSeeked:
		if p.seeking && !p.media.isTrue(meIsSeeking) {
			p.seeking = false
			p.reportPosition(driver.AudioProgress)
			// The ticker waits for the loop end from the new position.
			if p.ticker != nil {
				p.tickLater()
			}
		}
	case mediaEnded:
		if p.wanted && p.media.isTrue(meIsEnded) {
			p.finished()
		}
	case mediaError:
		code := driver.AudioFailed
		if !p.opened {
			code = p.sourceError()
		}
		switch param1 {
		case 2:
			code = driver.AudioNetwork
		case 3, 4:
			code = driver.AudioDecode
		case 5:
			code = driver.AudioNotSupported
		}
		p.fail(code, fmt.Sprintf("audio playback failed (Media Foundation error %d, HRESULT 0x%08X)", param1, uint32(param2)))
	}
}

func (p *winAudioPlayer) finished() {
	p.playing, p.playSent, p.ended = false, false, true
	p.stopTicker()
	p.setBuffering(false)
	if p.loop {
		// A loop starts over at its LoopStart, with the short gap of a seek.
		p.laps++
		p.ended, p.seekQueued, p.position = false, true, p.loopFrom()
		p.seek()
		p.start()
		return
	}
	p.wanted = false
	p.report(driver.AudioEvent{Phase: driver.AudioEnded})
}

// loopFrom is where a looping player starts over: loopStart inside a known duration, else 0.
func (p *winAudioPlayer) loopFrom() time.Duration {
	return driver.AudioLoopStart(p.loopStart, p.duration)
}

// untilLoopEnd is how long a playing loop takes at its rate to reach a loop end before the track's end, which Media Foundation plays past, and whether it has one.
func (p *winAudioPlayer) untilLoopEnd() (time.Duration, bool) {
	end := driver.AudioLoopEnd(p.loopFrom(), p.loopEnd, p.duration)
	if !p.loop || !p.playing || end >= p.duration || p.seekQueued || p.seeking {
		return 0, false
	}
	position := max(0, seconds(finite(p.media.getDouble(meGetCurrentTime))))
	return time.Duration(float64(end-position) / float64(max(p.rate, 0.5))), true
}

// tickLater reports progress every interval and wakes at a loop end before the track's end to start the loop over there, with the short gap of a seek, as at the track's end. A ticker that runs keeps its cadence, so that restarting it for a loop end does not put the next report off.
func (p *winAudioPlayer) tickLater() {
	interval := max(p.interval, 16*time.Millisecond)
	if p.interval <= 0 {
		interval = 250 * time.Millisecond
	}
	delay := interval
	if p.ticker != nil {
		delay = max(interval-time.Since(p.ticked), time.Millisecond)
	} else {
		p.ticked = time.Now()
	}
	p.stopTicker()
	if left, ok := p.untilLoopEnd(); ok {
		delay = max(min(delay, left), time.Millisecond)
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		p.a.w.post(func() {
			if p.ticker != timer {
				return
			}
			if left, ok := p.untilLoopEnd(); ok && left <= time.Millisecond {
				p.laps++
				p.seekQueued, p.position = true, p.loopFrom()
				p.seek()
			} else if now := time.Now(); now.Sub(p.ticked) >= interval-time.Millisecond {
				p.ticked = now
				p.reportPosition(driver.AudioProgress)
			}
			p.tickLater()
		})
	})
	p.ticker = timer
}

func (p *winAudioPlayer) reportPosition(phase driver.AudioPhase) {
	if p.opened && !p.seekQueued && !p.seeking {
		p.position = max(0, seconds(finite(p.media.getDouble(meGetCurrentTime))))
	}
	p.report(driver.AudioEvent{Phase: phase, Position: p.position, Duration: p.duration, Seeks: p.seeks, Laps: p.laps})
}

func (p *winAudioPlayer) report(ev driver.AudioEvent) { p.a.report(p.id, ev) }

func (p *winAudioPlayer) setBuffering(waiting bool) {
	if p.buffering != waiting {
		p.buffering = waiting
		p.report(driver.AudioEvent{Phase: driver.AudioBuffer, Buffering: waiting})
	}
}

func (p *winAudioPlayer) sourceError() string {
	if remoteAudio(p.source.URI) {
		return driver.AudioNetwork
	}
	return driver.AudioDecode
}

func (p *winAudioPlayer) fail(code, message string) {
	p.close()
	p.report(audioFailure(code, message))
}

func (p *winAudioPlayer) stopLoading() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	if p.loadTimer != nil {
		p.loadTimer.Stop()
		p.loadTimer = nil
	}
}

func (p *winAudioPlayer) stopTicker() {
	if p.ticker != nil {
		p.ticker.Stop()
		p.ticker = nil
	}
}

func (p *winAudioPlayer) close() {
	p.dropEngine()
	p.wanted, p.buffering, p.reopening = false, false, false
}

// dropEngine closes the engine, or stops loading its source, and keeps what the app asked of the player.
func (p *winAudioPlayer) dropEngine() {
	p.serial++
	p.stopLoading()
	p.stopTicker()
	p.media.close()
	p.media = nil
	if p.downmix != nil {
		p.downmix.release()
		p.downmix = nil
	}
	p.opened, p.playing, p.playSent, p.seeking = false, false, false, false
}
