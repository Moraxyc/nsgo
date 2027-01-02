//go:build linux && !android

package linux

// GtkMediaFile loops with a seek at the end of the track, which drops the output for a moment. A looping player decodes its whole track instead, within driver.MaxGaplessLoopBytes and driver.MaxGaplessLoopDuration, and plays it through the sound mixer, queuing sample-contiguous pieces that wrap from the loop end, the end of the track unless LoopEnd comes before it, to the loop start; once it has the track it plays every pass from it. A track over those limits streams through a decoder of its own instead (audiostream.go), and one GStreamer cannot read at all loops through GtkMediaFile.

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/mp3tag"
)

// trackPiece is the size of the pieces a track voice queues.
const trackPiece = soundRate / 20

// trackRestartAfter is how long a track voice plays before a closed mixer restarts it in a new one rather than failing the player.
const trackRestartAfter = time.Second

// trackVoice plays a player's decoded track through the mixer, from where it started on.
// Its GStreamer elements are touched exclusively on mixer's OS thread; its
// playback cursor fields are owned by linuxPlayer on the GTK thread.
type trackVoice struct {
	mixer                         *soundMixer
	bin, src, pad, appsrc, volume uintptr
	// started is when, on the Go clock, the voice's first frame reaches the mixer, kept in step with the mixer's clock by sync; base is that time in the mixer's running time; queued counts the frames queued since.
	started time.Time
	base    time.Duration
	queued  int64
	// next is the track's frame the voice queues next.
	next int
	// pieces are the queued pieces whose start has not played yet, and the one playing first; played counts those whose start played.
	pieces []trackVoicePiece
	played int
	// eos says the voice queued the end of the track; lap that the next piece it queues starts a lap.
	eos, lap bool
	// gone says the mixer closed or removed the voice; failed that an async appsrc push failed.
	gone, failed atomic.Bool
}

// trackVoicePiece is a queued piece of a track: frames from the track's frame from, at frame at of the voice, the first of a lap when lap.
type trackVoicePiece struct {
	at          int64
	from, count int
	lap         bool
}

// startTrackAsync creates a track voice on the mixer's OS thread and passes it
// (or nil if the mixer is not playing or linking failed) to done. Never blocks.
func (m *soundMixer) startTrackAsync(volume float32, done func(*trackVoice)) {
	if !m.send(func() {
		done(m.startTrackOnThread(volume))
	}) {
		done(nil)
	}
}

func (m *soundMixer) startTrackOnThread(volume float32) *trackVoice {
	if !m.playingOnThread() {
		return nil
	}
	desc := "appsrc name=voice is-live=true format=time min-latency=0 max-latency=0 caps=\"" + soundCaps + "\" ! volume name=volume" +
		fmt.Sprintf(" volume=%g", volume)
	v := &trackVoice{mixer: m}
	var gerr uintptr
	v.bin = gstParseBin(cstr(desc), 1, &gerr)
	if gerr != 0 || v.bin == 0 {
		if v.bin != 0 {
			gstObjectUnref(v.bin)
		}
		logging.Errorf("nsgo: audio player: %v", soundError(gerr))
		return nil
	}
	if gstBinAdd(m.pipeline, v.bin) == 0 {
		gstObjectUnref(v.bin)
		return nil
	}
	v.src, v.pad = gstElementGetStaticPad(v.bin, cstr("src")), gstElementGetRequestPad(m.mixer, cstr("sink_%u"))
	v.appsrc, v.volume = gstBinGetByName(v.bin, cstr("voice")), gstBinGetByName(v.bin, cstr("volume"))
	start := gstElementRunningTime(m.pipeline)
	const lead = 20 * time.Millisecond
	if v.src == 0 || v.pad == 0 || v.appsrc == 0 || v.volume == 0 || start == math.MaxUint64 {
		m.removeTrackOnThread(v)
		return nil
	}
	gstPadSetOffset(v.src, int64(start)+int64(lead))
	if gstPadLink(v.src, v.pad) != 0 || gstElementSyncState(v.bin) == 0 {
		m.removeTrackOnThread(v)
		return nil
	}
	now := time.Now()
	v.started, v.base = now.Add(lead), time.Duration(start)+lead
	m.tracks = append(m.tracks, v)
	m.clockMu.Lock()
	m.clockRun = start
	m.clockAt = now
	m.clockMu.Unlock()
	return v
}

// sync moves the voice's start on the Go clock to where the mixer's running time puts it at now,
// using the clock sample recorded on the mixer's thread without calling GStreamer on GTK's thread.
func (v *trackVoice) sync(m *soundMixer, now time.Time) {
	if running, at := m.clockSample(); running != math.MaxUint64 && !at.IsZero() {
		v.started = at.Add(v.base - time.Duration(running))
	}
}

func (m *soundMixer) removeTrack(v *trackVoice) {
	if v == nil {
		return
	}
	v.gone.Store(true)
	m.send(func() { m.removeTrackOnThread(v) })
}

func (m *soundMixer) removeTrackOnThread(v *trackVoice) {
	v.gone.Store(true)
	for i, t := range m.tracks {
		if t == v {
			m.tracks = append(m.tracks[:i], m.tracks[i+1:]...)
			break
		}
	}
	if v.bin == 0 {
		return
	}
	gstElementSetState(v.bin, gstStateNull)
	if v.src != 0 && v.pad != 0 {
		gstPadUnlink(v.src, v.pad)
	}
	for _, o := range []uintptr{v.src, v.appsrc, v.volume} {
		if o != 0 {
			gstObjectUnref(o)
		}
	}
	if v.pad != 0 {
		gstElementReleasePad(m.mixer, v.pad)
		gstObjectUnref(v.pad)
	}
	gstBinRemove(m.pipeline, v.bin)
	v.bin, v.src, v.pad, v.appsrc, v.volume = 0, 0, 0, 0, 0
}

func (v *trackVoice) setVolume(volume float32) {
	if v == nil || v.mixer == nil || v.gone.Load() {
		return
	}
	v.mixer.send(func() {
		if v.volume == 0 || v.gone.Load() {
			return
		}
		var value gValue
		gValueInit(&value, gTypeDouble)
		gValueSetDouble(&value, float64(volume))
		gObjectSetProperty(v.volume, cstr("volume"), &value)
		gValueUnset(&value)
	})
}

func (v *trackVoice) pushBuffer(pcm []byte, start uint64, duration time.Duration) bool {
	if v.failed.Load() || v.gone.Load() || v.mixer == nil {
		return false
	}
	return v.mixer.send(func() {
		if v.appsrc == 0 || v.gone.Load() {
			return
		}
		if !pushSoundBuffer(v.appsrc, pcm, start, duration) {
			v.pushFailedOnThread()
		}
	})
}

func (v *trackVoice) pushEOS() bool {
	if v.failed.Load() || v.gone.Load() || v.mixer == nil {
		return false
	}
	return v.mixer.send(func() {
		if v.appsrc == 0 || v.gone.Load() {
			return
		}
		if gstAppSrcEndOfStream(v.appsrc) != 0 {
			v.pushFailedOnThread()
		}
	})
}

// pushFailedOnThread blames the voice only when the mixer itself is healthy; an output error or a closed mixer tears the mixer down so tickTrack can restart the player in a new one.
func (v *trackVoice) pushFailedOnThread() {
	m := v.mixer
	if m == nil || m.isClosed() || m.broken.Load() {
		return
	}
	if m.bus != 0 {
		if msg := m.checkOutputOnThread(); msg != "" {
			m.fail(msg)
			return
		}
	}
	v.failed.Store(true)
}

// trackTime is the time of n frames at the mixer's rate.
func trackTime(n int64) time.Duration {
	return time.Duration(n * int64(time.Second) / soundRate)
}

// fill queues the track from v.next until soundLoopAhead past now, wrapping to loopFrom at loopEnd, or at the end of the track when loopEnd is -1, while loop, or queuing the end of the stream otherwise. A streamed track may have no frames ready yet, as after its seek back to the loop start: the voice queues them on a later tick, from what it already queued.
func (v *trackVoice) fill(now time.Time, track trackFrames, loop bool, loopFrom, loopEnd func() int) bool {
	if v.failed.Load() {
		return false
	}
	for !v.eos && trackTime(v.queued) < now.Sub(v.started)+soundLoopAhead {
		n, end := trackPiece, false
		if loop {
			if to := loopEnd(); to >= 0 {
				n, end = min(n, to-v.next), v.next >= to
			}
		}
		var pcm []byte
		if !end {
			var ok bool
			if pcm, end, ok = track.frames(v.next, n); !ok {
				return false
			}
		}
		if end {
			if !loop {
				v.eos = true
				return v.pushEOS() || !v.failed.Load()
			}
			if v.lap {
				// The loop has no frames past its start.
				return true
			}
			v.next, v.lap = loopFrom(), true
			continue
		}
		n = len(pcm) / soundFrameBytes
		if n == 0 {
			return true
		}
		start := trackTime(v.queued)
		if !v.pushBuffer(pcm, uint64(start), trackTime(v.queued+int64(n))-start) {
			// A mixer that closes takes no more, which is no failure of the voice: the next tick plays on in a new one.
			return !v.failed.Load()
		}
		v.pieces = append(v.pieces, trackVoicePiece{at: v.queued, from: v.next, count: n, lap: v.lap})
		v.queued += int64(n)
		v.next += n
		v.lap = false
	}
	return true
}

// advance is the track's frame the voice plays at now, the laps it started since the last call, and whether it played the end of a track it does not loop.
func (v *trackVoice) advance(now time.Time) (frame int, laps uint32, done bool) {
	elapsed := max(0, int64(now.Sub(v.started))*soundRate/int64(time.Second))
	for v.played < len(v.pieces) && v.pieces[v.played].at <= elapsed {
		if v.pieces[v.played].lap {
			laps++
		}
		v.played++
	}
	if v.played > 1 {
		v.pieces = v.pieces[v.played-1:]
		v.played = 1
	}
	if v.played == 0 {
		if len(v.pieces) == 0 {
			return v.next, laps, v.eos
		}
		return v.pieces[0].from, laps, false
	}
	p := v.pieces[0]
	return p.from + int(max(0, min(elapsed-p.at, int64(p.count)))), laps, v.eos && elapsed >= v.queued
}

// lapAhead says the voice queued a lap that has not started playing.
func (v *trackVoice) lapAhead() bool {
	for _, p := range v.pieces[v.played:] {
		if p.lap {
			return true
		}
	}
	return false
}

// fromTrack says the player plays its decoded track through the mixer, or waits for the track it decodes instead of opening GtkMediaFile.
func (p *linuxPlayer) fromTrack() bool {
	return p.track != nil || p.stream == 0 && !p.loading && (p.decoding != nil || p.loop && !p.noTrack)
}

// trackDecodeLimit is the longest track a looping player decodes whole; a longer one streams.
var trackDecodeLimit = driver.MaxGaplessLoopDuration

// decodeTrack decodes the player's whole track on a worker for a gapless loop, or opens a decoder that streams a track too large or too long to decode whole, unless it has the track, is decoding it or could not. A stream that plays meanwhile plays on.
func (p *linuxPlayer) decodeTrack() {
	if p.track != nil || p.decoding != nil || p.noTrack {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.decoding = cancel
	source, limit := p.source, trackDecodeLimit
	// A stream known to be longer than the limit skips decoding it whole.
	whole := p.stream == 0 || !p.loaded || p.duration <= limit
	go func() {
		var track trackFrames
		tooLarge := !whole
		if whole {
			b, code, _ := readSoundBytes(ctx, source, driver.MaxGaplessLoopBytes)
			tooLarge = code == driver.AudioQuotaExceeded
			if code == "" {
				pcm, cut, large, message := decodeSound(ctx, b, limit, trackDecodedBytes(limit))
				// A track that did not decode in time, as a long one on a slow machine, streams instead.
				tooLarge = cut || large || message == soundDecodeTimeout
				if !cut && !large && message == "" {
					track = pcmTrack(pcm)
				}
			}
		}
		if tooLarge && ctx.Err() == nil {
			if uri := p.trackSourceURI(source); uri != "" {
				if d, _ := openTrackDecoder(uri); d != nil {
					track = d
				}
			}
		}
		if ctx.Err() != nil {
			if track != nil {
				track.close()
			}
			return
		}
		if !p.owner.post(func() {
			// A closed player cancelled its decoding.
			if p.closed || ctx.Err() != nil {
				if track != nil {
					track.close()
				}
				return
			}
			cancel()
			p.decoding = nil
			if track == nil {
				// GtkMediaFile plays the track, from a seek to where the player is.
				p.noTrack = true
				if p.stream == 0 && (p.wanted || p.loadWanted) {
					p.pendingSeek = p.pendingSeek || p.position > 0
					p.prepare()
				}
			} else {
				p.adopt(track)
			}
			if p.audio != nil {
				p.audio.ensureTick()
			}
		}) {
			cancel()
			if track != nil {
				track.close()
			}
		}
	}()
}

// trackSourceURI is the URI a track decoder streams source from, staging bytes, data URLs and MP3s mp3tag copies in the player's file as playbin's are; it runs on the decoding worker.
func (p *linuxPlayer) trackSourceURI(source driver.ImageSource) string {
	path := p.file.name()
	if path == "" && len(source.Data) == 0 && !strings.HasPrefix(source.URI, "data:") {
		if path = mp3tag.Copy(localAudio(source.URI)); path == "" {
			return trackURI(source.URI)
		}
		if !p.file.hold(path) {
			return ""
		}
	}
	if path == "" {
		var code string
		if path, code, _ = stageAudioPlayer(source); code != "" || !p.file.hold(path) {
			return ""
		}
	}
	return trackURI(path)
}

// adopt takes the decoded track. A stream that plays hands over to it at its end, the next loop start; otherwise the track takes over at once from the stream's position.
func (p *linuxPlayer) adopt(track trackFrames) {
	p.track = track
	if p.stream != 0 && p.wanted {
		p.setStreamLoop()
		return
	}
	if p.stream != 0 {
		if p.loaded && !p.pendingSeek && !p.seeking {
			p.position = p.timestamp()
		}
		p.dropStream()
	}
	p.loaded, p.duration = true, p.trackDuration()
	p.position = p.clampPosition(p.position)
	sought := p.appliedSeeks != p.seeks
	p.pendingSeek, p.seeking, p.appliedSeeks = false, false, p.seeks
	if !p.opened {
		p.opened = true
		p.report(driver.AudioOpened)
	}
	if sought {
		p.report(driver.AudioProgress)
	}
	if p.wanted {
		p.buffer(true)
		p.startTrack()
	}
}

// resumeTrack plays the decoded track, or waits for it to decode.
func (p *linuxPlayer) resumeTrack() {
	if p.ended {
		p.ended, p.position = false, 0
	}
	if p.stream != 0 {
		if p.loaded && !p.pendingSeek && !p.seeking {
			p.position = p.timestamp()
		}
		p.dropStream()
	}
	p.wanted = true
	if p.track == nil {
		p.decodeTrack()
		p.buffer(true)
		return
	}
	p.loaded = true
	p.startTrack()
}

// trackDecodedBytes is the decoded size of limit of 48 kHz stereo float PCM, the bound a decoded track may reach: sounds' own MaxDecodedBytes is far below a track of the gapless limit.
func trackDecodedBytes(limit time.Duration) int64 {
	return int64(limit/time.Second+1) * 48000 * 2 * 4
}

// startTrack plays the track from the player's position in a new mixer voice, which replaces a playing one. The voice is attached asynchronously on the mixer's OS thread; tick retries while the mixer is still starting up.
func (p *linuxPlayer) startTrack() {
	p.stopTrack()
	a := p.audio
	a.checkOutput()
	mixer := a.openMixer()
	if mixer == nil {
		p.fail(driver.AudioUnavailable, "GStreamer has no audio output")
		return
	}
	if !mixer.playing() {
		p.buffer(true)
		return
	}
	p.starting = mixer
	p.buffer(true)
	gen := p.trackGen
	mixer.startTrackAsync(p.volume, func(v *trackVoice) {
		posted := p.owner.post(func() {
			if p.closed || p.trackGen != gen || !p.wanted || p.audio == nil || p.audio.mixer != mixer || mixer.isClosed() || mixer.isBroken() || p.track == nil {
				if p.trackGen == gen && p.starting == mixer {
					p.starting = nil
				}
				if v != nil {
					mixer.removeTrack(v)
				}
				return
			}
			p.starting = nil
			if v == nil || v.gone.Load() {
				p.buffer(true)
				a.ensureTick()
				return
			}
			// The track's length can differ from the stream's that played before it; the voice wraps at the track's.
			p.duration = p.trackDuration()
			from := p.clampPosition(p.position)
			// A loop that plays from past its loop end starts over at the loop start, as a lap, so core takes the position going back.
			if p.loop && p.duration > 0 && from >= p.loopTo() {
				from = p.loopFrom()
				p.laps++
			}
			v.next = int(int64(from) * soundRate / int64(time.Second))
			p.voice, p.position = v, from
			if !p.feed(time.Now()) {
				return
			}
			p.buffer(false)
			p.lastProgress = time.Now()
			if !p.playing {
				p.playing = true
				p.report(driver.AudioPlaying)
			}
			a.ensureTick()
		})
		if !posted && v != nil {
			mixer.removeTrack(v)
		}
	})
}

// trackDuration is the track's length, or the duration the player already knows while a streamed track cannot tell its own.
func (p *linuxPlayer) trackDuration() time.Duration {
	if d := p.track.length(); d > 0 {
		return d
	}
	return p.duration
}

// feed queues the voice ahead of its playback. The loop start and end are read as it queues, as a streamed track may learn its length only at its end.
func (p *linuxPlayer) feed(now time.Time) bool {
	loopFrom := func() int {
		p.duration = p.trackDuration()
		return int(int64(p.loopFrom()) * soundRate / int64(time.Second))
	}
	loopEnd := func() int {
		p.duration = p.trackDuration()
		return p.loopEndFrame()
	}
	if !p.voice.fill(now, p.track, p.loop, loopFrom, loopEnd) {
		p.fail(driver.AudioFailed, "GStreamer did not play the player's audio")
		return false
	}
	return true
}

// trackPosition reads the voice's position and counts the laps it started.
func (p *linuxPlayer) trackPosition(now time.Time) (lapped, done bool) {
	frame, laps, done := p.voice.advance(now)
	p.position = p.clampPosition(trackTime(int64(frame)))
	p.laps += laps
	return laps > 0, done
}

// clampPosition keeps a position within a known duration; a streamed track may not know its own.
func (p *linuxPlayer) clampPosition(position time.Duration) time.Duration {
	if p.duration > 0 {
		return min(position, p.duration)
	}
	return position
}

func (p *linuxPlayer) stopTrack() {
	p.trackGen++
	p.starting = nil
	if p.voice == nil {
		return
	}
	if !p.voice.gone.Load() {
		p.voice.mixer.removeTrack(p.voice)
	}
	p.voice = nil
}

// restartTrack moves a playing voice to the player's position.
func (p *linuxPlayer) restartTrack() {
	if p.voice != nil || p.wanted {
		p.startTrack()
	}
}

// needsVoiceStart reports whether a player with no active voice should ask the current mixer for one.
func (p *linuxPlayer) needsVoiceStart() bool {
	return p.wanted && p.track != nil && (p.starting == nil || p.starting != p.audio.mixer || p.starting.isClosed() || p.starting.isBroken())
}

// voiceLost reports whether the player's current voice can no longer play in the active mixer.
func (p *linuxPlayer) voiceLost() bool {
	v := p.voice
	return v != nil && (v.gone.Load() || v.mixer != p.audio.mixer || v.mixer.isClosed() || v.mixer.isBroken())
}

// tickTrack plays the decoded track on the audio tick: it starts the voice once the mixer plays, keeps it queued, and reports progress, laps and the end.
func (p *linuxPlayer) tickTrack(now time.Time) bool {
	if p.voice == nil {
		// A mixer that closed or broke before it answered never does.
		if p.needsVoiceStart() {
			p.startTrack()
		}
		return p.wanted
	}
	if p.voiceLost() {
		v := p.voice
		// The mixer closed under the voice, as when the system's output device changes. Its thread may still be stopping the pipeline, and the voice with it. A new mixer plays on from where the voice was; a voice the output closed within its first second fails, so a broken output does not restart it on every tick.
		p.trackPosition(now)
		p.voice = nil
		if now.Sub(v.started) < trackRestartAfter {
			p.fail(driver.AudioFailed, "the audio output closed")
			return false
		}
		if p.wanted {
			p.startTrack()
		}
		return p.wanted
	}
	p.voice.sync(p.voice.mixer, now)
	lapped, done := p.trackPosition(now)
	if done {
		p.stopTrack()
		p.ended, p.wanted, p.playing = true, false, false
		p.position = p.duration
		p.report(driver.AudioEnded)
		return false
	}
	if !p.feed(now) {
		return false
	}
	if lapped || now.Sub(p.lastProgress) >= max(16*time.Millisecond, p.interval) {
		p.lastProgress = now
		p.report(driver.AudioProgress)
	}
	return true
}
