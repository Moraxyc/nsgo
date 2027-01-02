//go:build linux && !android

package linux

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

type linuxSound struct {
	owner  *window
	cancel context.CancelFunc
	pcm    []byte
}

// linuxAudio is one engine's audio service, on the GTK thread.
type linuxAudio struct {
	root    *window
	sounds  map[uint32]*linuxSound
	players map[uint32]*linuxPlayer
	mixer   *soundMixer
	timer   uint32
	// latencyReads wait for the mixer to reach PLAYING, which configures its latency.
	latencyReads []latencyRead
	mono         bool
	// device is the output audio.SetOutputDevice chose, "" for the default one; deviceGone says the mixer broke as that output was unplugged, so mixers take the default until another is chosen or plugged in.
	device     string
	deviceGone bool
	// deviceMonitor watches GStreamer's Audio/Sink device provider for route changes.
	deviceMonitor uintptr
	monitorBus    uintptr
	monitorWatch  uint32
	// monitorAsked is closed once gst_device_monitor_start returned, and monitorReady by monitorBegan, once the monitor started or failed to; the goroutine that stops it waits for both.
	monitorAsked chan struct{}
	monitorReady chan struct{}
	monitorBegan func()
}

type latencyRead struct {
	owner *window
	id    uint32
	until time.Time
}

func (w *window) audioRoot() *window {
	for w.opener != nil {
		w = w.opener
	}
	return w
}

func (w *window) audioCommand(id uint32, req *driver.AudioRequest) {
	if w.closing.Load() || req == nil {
		return
	}
	if !loadSound() {
		switch req.Command {
		case driver.AudioLoad, driver.AudioOpen:
			w.audioReport(id, driver.AudioEvent{Phase: driver.AudioFailure, Error: driver.AudioUnavailable})
		case driver.AudioReadLatency:
			w.audioReport(id, driver.AudioEvent{Phase: driver.AudioLatency})
		case driver.AudioPlay:
			w.audioReport(id, driver.AudioEvent{Phase: driver.AudioPlaybackEnded, Playback: req.Playback})
		}
		return
	}
	root := w.audioRoot()
	if root.closing.Load() {
		return
	}
	if root.audio == nil {
		root.audio = &linuxAudio{root: root, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}}
	}
	a := root.audio
	switch req.Command {
	case driver.AudioSetMono:
		a.setMono(req.Mono)
	case driver.AudioSetOutputDevice:
		a.setDevice(req.Device)
	case driver.AudioObserve:
		a.watchRoute()
	case driver.AudioLoad:
		a.load(w, id, *req)
	case driver.AudioPlay:
		a.play(id, req)
	case driver.AudioPlaybackSet, driver.AudioPlaybackStop, driver.AudioPlaybackPause, driver.AudioPlaybackResume:
		if a.mixer != nil {
			a.mixer.control(id, req)
		}
	case driver.AudioReadLatency:
		a.readLatency(w, id)
	case driver.AudioStop:
		if a.mixer != nil {
			a.mixer.sweep(time.Now(), id)
		}
	case driver.AudioUnload:
		a.unload(id)
	case driver.AudioOpen:
		a.players[id] = &linuxPlayer{owner: w, audio: a, id: id, source: req.Source, interval: req.ProgressInterval,
			volume: req.Volume, loop: req.Loop, loopStart: req.LoopStart, loopEnd: req.LoopEnd, position: req.Position, pendingSeek: req.Position > 0}
		warnAudioRate(req.Rate)
	case driver.AudioClose:
		if p := a.players[id]; p != nil {
			delete(a.players, id)
			p.close()
		}
	default:
		if p := a.players[id]; p != nil {
			p.command(req)
			a.ensureTick()
		}
	}
}

func (w *window) audioReport(id uint32, r driver.AudioEvent) {
	w.engine.Dispatch(driver.Event{Kind: driver.EventAudio, Count: id, Data: &r})
}

func (a *linuxAudio) load(w *window, id uint32, req driver.AudioRequest) {
	ctx, cancel := context.WithCancel(context.Background())
	sound := &linuxSound{owner: w, cancel: cancel}
	a.sounds[id] = sound
	go func() {
		defer cancel()
		b, code, message := readSoundBytes(ctx, req.Source, req.MaxBytes)
		var pcm []byte
		var cut, large bool
		if code == "" {
			pcm, cut, large, message = decodeSound(ctx, b, req.MaxDuration, cmp.Or(req.MaxDecodedBytes, driver.MaxDecodedBytes))
			switch {
			case large:
				code, message = driver.AudioQuotaExceeded, "the sound exceeds its decoded size limit"
			case message != "":
				code = driver.AudioDecode
			}
		}
		if ctx.Err() != nil {
			return
		}
		w.post(func() {
			if a.sounds[id] != sound {
				return
			}
			sound.cancel = nil
			if code != "" {
				delete(a.sounds, id)
				w.audioReport(id, driver.AudioEvent{Phase: driver.AudioFailure, Error: code, Message: message})
				return
			}
			if !cut {
				sound.pcm = pcm
			}
			w.audioReport(id, driver.AudioEvent{Phase: driver.AudioLoaded, Duration: soundDuration(pcm),
				Bytes: int64(len(pcm)), Cut: cut})
		})
	}()
}

func readSoundBytes(owner context.Context, src driver.ImageSource, maxBytes int64) ([]byte, string, string) {
	ctx, cancel := context.WithCancel(owner)
	defer cancel()
	var large atomic.Bool
	progress := func(loaded, total int64) {
		if loaded > maxBytes || total > maxBytes {
			large.Store(true)
			cancel()
		}
	}
	data, err := soundSourceBytes(ctx, src, maxBytes, progress)
	if large.Load() || int64(len(data)) > maxBytes {
		return nil, driver.AudioQuotaExceeded, fmt.Sprintf("the sound exceeds its limit of %d encoded bytes", maxBytes)
	}
	if err != nil {
		code := driver.AudioNotSupported
		if remoteAudio(src.URI) {
			code = driver.AudioNetwork
		}
		return nil, code, err.Error()
	}
	return data, "", ""
}

func soundSourceBytes(ctx context.Context, src driver.ImageSource, limit int64, progress imageload.Progress) ([]byte, error) {
	if len(src.Data) != 0 || remoteAudio(src.URI) || strings.HasPrefix(src.URI, "data:") {
		return imageload.Load(ctx, src, progress)
	}
	if strings.ContainsRune(src.URI, 0) {
		return nil, errors.New("the audio source contains a NUL")
	}
	file := videoFile(src.URI)
	path := filePath(file)
	gObjectUnref(file)
	if path == "" {
		return nil, errors.New("the audio source has no local file")
	}
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	return io.ReadAll(io.LimitReader(in, limit+1))
}

func remoteAudio(uri string) bool {
	scheme, _, ok := strings.Cut(uri, "://")
	return ok && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https"))
}

func (a *linuxAudio) setMono(on bool) {
	if a.mono == on {
		return
	}
	a.mono = on
	if a.mixer != nil {
		a.mixer.setMono(on)
	}
	for _, p := range a.players {
		p.setMono(on)
	}
}

func (a *linuxAudio) openMixer() *soundMixer {
	if a.mixer == nil || a.mixer.isClosed() {
		a.mixer = nil
		device := a.device
		if a.deviceGone {
			device = ""
		}
		a.mixer = newSoundMixer(device, a.playbackEnded)
		if a.mixer != nil && a.mono {
			a.mixer.setMono(true)
		}
	}
	return a.mixer
}

func (a *linuxAudio) play(id uint32, req *driver.AudioRequest) {
	sound := a.sounds[id]
	if sound == nil || len(sound.pcm) == 0 {
		a.playbackEnded(id, req.Playback)
		return
	}
	total := len(sound.pcm) / soundFrameBytes
	from, to := driver.AudioLoopFrames(req.LoopStart, req.LoopEnd, total, soundRate)
	if !req.Loop {
		from, to = 0, total
	}
	start, ok := driver.AudioStartFrame(req.Position, req.Loop, from, to, total, soundRate)
	if !ok {
		a.playbackEnded(id, req.Playback)
		return
	}
	a.checkOutput()
	if mixer := a.openMixer(); mixer != nil {
		play := soundPlayback{id: id, playback: req.Playback, pcm: sound.pcm, volume: req.Volume, rate: req.Rate, pan: req.Pan, startAt: req.StartAt, loop: req.Loop,
			loopFrom: from, loopTo: to, limit: req.MaxPlaybacks, restricted: req.Restricted, fade: driver.SoundFadeFrames(req.FadeIn, soundRate, req.Rate)}
		// A looping playback's first copy starts at its offset; one that plays once drops the frames before it.
		if req.Loop {
			play.skip = start
		} else {
			play.pcm = sound.pcm[start*soundFrameBytes:]
		}
		mixer.play(play)
		a.ensureTick()
	} else {
		a.playbackEnded(id, req.Playback)
	}
}

func (a *linuxAudio) playbackEnded(sound, playback uint32) {
	if playback == 0 {
		return
	}
	a.root.post(func() {
		if !a.root.closing.Load() {
			a.root.audioReport(sound, driver.AudioEvent{Phase: driver.AudioPlaybackEnded, Playback: playback})
		}
	})
}

// readLatency answers with the output pipeline's latency once it plays. A read opens the output as a play does.
func (a *linuxAudio) readLatency(w *window, id uint32) {
	a.checkOutput()
	if a.openMixer() == nil {
		w.audioReport(id, driver.AudioEvent{Phase: driver.AudioLatency})
		return
	}
	now := time.Now()
	a.latencyReads = append(a.latencyReads, latencyRead{owner: w, id: id, until: now.Add(time.Second)})
	a.answerLatency(now)
	a.ensureTick()
}

// answerLatency answers the reads the mixer can answer: all of them once it plays, the late ones unknown, and all of them unknown without a mixer.
func (a *linuxAudio) answerLatency(now time.Time) {
	if len(a.latencyReads) == 0 {
		return
	}
	var latency time.Duration
	playing := a.mixer != nil && a.mixer.playing()
	if playing {
		latency = a.mixer.latency()
	}
	a.latencyReads = slices.DeleteFunc(a.latencyReads, func(r latencyRead) bool {
		if playing || a.mixer == nil || now.After(r.until) {
			r.owner.audioReport(r.id, driver.AudioEvent{Phase: driver.AudioLatency, Latency: latency})
			return true
		}
		return false
	})
}

func (a *linuxAudio) checkOutput() {
	if a.mixer != nil {
		if message := a.mixer.checkOutput(); message != "" {
			logging.Errorf("nsgo: sound output: %v", message)
			a.mixer.close()
			a.mixer = nil
			a.checkDevice()
		}
	}
}

func (a *linuxAudio) unload(id uint32) {
	if sound := a.sounds[id]; sound != nil {
		delete(a.sounds, id)
		if sound.cancel != nil {
			sound.cancel()
		}
	}
	if a.mixer != nil {
		a.mixer.sweep(time.Now(), id)
	}
}

var (
	audioTickOnce  sync.Once
	audioTickCB    uintptr
	audioRouteOnce sync.Once
	audioRouteCB   uintptr
)

func audioRouteCallback() uintptr {
	audioRouteOnce.Do(func() { audioRouteCB = purego.NewCallback(audioRouteBusMessage) })
	return audioRouteCB
}

func audioRouteBusMessage(_, msg, handle uintptr) int32 {
	root := windowOf(handle)
	if root == nil || root.audio == nil || msg == 0 {
		return 0
	}
	kind := (*gstMessageHeader)(cPointer(msg)).kind
	if kind == gstMessageDeviceMonitorStarted {
		if began := root.audio.monitorBegan; began != nil {
			began()
		}
		return 1
	}
	if root.closing.Load() {
		return 0
	}
	switch kind {
	case gstMessageDeviceAdded, gstMessageDeviceChanged:
		root.audio.deviceGone = false
		root.audioReport(0, driver.AudioEvent{Phase: driver.AudioRouteChanged, RouteChange: driver.AudioRouteNewDevice})
		root.audioReport(0, driver.AudioEvent{Phase: driver.AudioOutputDevicesChanged})
	case gstMessageDeviceRemoved:
		root.audioReport(0, driver.AudioEvent{Phase: driver.AudioRouteChanged, RouteChange: driver.AudioRouteDeviceUnavailable})
		root.audioReport(0, driver.AudioEvent{Phase: driver.AudioOutputDevicesChanged})
	}
	return 1
}

func (a *linuxAudio) watchRoute() {
	if a.deviceMonitor != 0 || gstDeviceMonitorNew == nil {
		return
	}
	mon := gstDeviceMonitorNew()
	if mon == 0 {
		return
	}
	gstDeviceMonitorAddFilter(mon, cstr("Audio/Sink"), 0)
	bus := gstDeviceMonitorGetBus(mon)
	if bus == 0 {
		gstObjectUnref(mon)
		return
	}
	asked, ready := make(chan struct{}), make(chan struct{})
	began := sync.OnceFunc(func() { close(ready) })
	a.deviceMonitor, a.monitorBus, a.monitorAsked, a.monitorReady, a.monitorBegan = mon, bus, asked, ready, began
	a.monitorWatch = gstBusAddWatch(bus, audioRouteCallback(), a.root.handle)
	// Before 1.28 starting waits for the sound server to list its devices, and one that hangs would hold the GTK thread. Since then it only begins that, and a message says once it is done.
	go func() {
		defer close(asked)
		if gstDeviceMonitorStart(mon) == 0 {
			began()
			a.root.post(func() {
				if a.monitorReady == ready {
					a.stopRouteWatch()
				}
			})
		} else if !gstDeviceMonitorAsync {
			began()
		}
	}()
}

// stopRouteWatch ends the watch, and lets its monitor go off the GTK thread, once it has started: GStreamer 1.28 frees the monitor's providers twice when it is stopped before.
func (a *linuxAudio) stopRouteWatch() {
	if a.monitorWatch != 0 {
		gSourceRemove(a.monitorWatch)
		a.monitorWatch = 0
	}
	if mon, bus, asked, ready := a.deviceMonitor, a.monitorBus, a.monitorAsked, a.monitorReady; mon != 0 {
		go func() {
			<-asked
			select {
			case <-ready:
			default:
				// Nothing else takes the monitor's messages now, and only the one that it started is left to wait for.
				for started := false; !started; {
					msg := gstBusTimedPopFiltered(bus, gstClockTimeNone, gstMessageAny)
					started = msg == 0 || (*gstMessageHeader)(cPointer(msg)).kind == gstMessageDeviceMonitorStarted
					if msg != 0 {
						gstMiniObjectUnref(msg)
					}
				}
			}
			gstDeviceMonitorStop(mon)
			gstObjectUnref(mon)
			gstObjectUnref(bus)
		}()
		a.deviceMonitor, a.monitorBus, a.monitorAsked, a.monitorReady, a.monitorBegan = 0, 0, nil, nil, nil
	}
}

func audioTickCallback() uintptr {
	audioTickOnce.Do(func() { audioTickCB = purego.NewCallback(audioTick) })
	return audioTickCB
}

func (a *linuxAudio) ensureTick() {
	if a.timer == 0 {
		a.timer = gTimeoutAdd(16, audioTickCallback(), a.root.handle)
	}
}

func audioTick(handle uintptr) int32 {
	root := windowOf(handle)
	if root == nil || root.closing.Load() || root.audio == nil {
		return 0
	}
	a := root.audio
	now := time.Now()
	a.checkOutput()
	a.answerLatency(now)
	// The mixer stays open between plays on its own thread; the GTK tick stops
	// once nothing is active, pending latency read, or playing.
	active := (a.mixer != nil && a.mixer.hasWork()) || len(a.latencyReads) > 0
	for _, p := range a.players {
		if p.tick(now) {
			active = true
		}
	}
	if active {
		return 1
	}
	a.timer = 0
	return 0
}

func (w *window) closeAudio() {
	root := w.audioRoot()
	a := root.audio
	if a == nil {
		return
	}
	for id, sound := range a.sounds {
		if w == root || sound.owner == w {
			a.unload(id)
		}
	}
	for id, p := range a.players {
		if w == root || p.owner == w {
			delete(a.players, id)
			p.close()
		}
	}
	a.latencyReads = slices.DeleteFunc(a.latencyReads, func(r latencyRead) bool { return w == root || r.owner == w })
	if w == root {
		a.stopRouteWatch()
		if a.timer != 0 {
			gSourceRemove(a.timer)
		}
		if a.mixer != nil {
			a.mixer.close()
		}
		root.audio = nil
	}
}
