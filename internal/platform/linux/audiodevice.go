//go:build linux && !android

package linux

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// audio.SetOutputDevice on Linux: sounds and players play to a chosen PulseAudio sink through pulsesink, and what plays when the choice changes goes on there in a stream of its own. Writing pulsesink's device while it plays would move its stream without a gap, but PulseAudio remembers a stream moved that way and opens the app's later streams on the same device, in later runs too and with no device chosen.

// CheckAudioOutputChoice implements driver.AudioOutputChooser: GStreamer plays to a chosen output only with pulsesink, which distributions package apart.
func (*window) CheckAudioOutputChoice() error {
	if !gstFeature("pulsesink") {
		return errors.New("nsgo: audio: GStreamer has no pulsesink element, which plays to a chosen output")
	}
	return nil
}

// deviceSink describes the pulsesink that plays to device.
func deviceSink(device string) string {
	return `pulsesink device="` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(device) + `"`
}

// setDevice plays the sounds and players to device, or to the system's default output with "", those already playing from where they are.
func (a *linuxAudio) setDevice(device string) {
	if a.device == device {
		return
	}
	a.device, a.deviceGone = device, false
	now := time.Now()
	for _, p := range a.players {
		if p.voice != nil {
			p.trackPosition(now)
		}
	}
	a.checkOutput()
	a.replaceMixer()
	for _, p := range a.players {
		if p.voice != nil {
			p.startTrack()
		}
		p.reopen(device)
	}
	a.ensureTick()
}

// replaceMixer opens a new mixer on the output that now applies, and moves what the old one plays there.
func (a *linuxAudio) replaceMixer() {
	old := a.mixer
	if old == nil {
		return
	}
	a.mixer = nil
	if next := a.openMixer(); next != nil {
		old.handOver(next)
	} else {
		old.close()
	}
}

// checkDevice plays the sounds to the default output if the mixer broke as the chosen one was unplugged.
func (a *linuxAudio) checkDevice() {
	device := a.device
	if device == "" || a.deviceGone {
		return
	}
	a.root.askDeviceGone(device, func(gone bool) {
		if gone && a.device == device && a.root.audio == a {
			a.deviceGone = true
			a.replaceMixer()
		}
	})
}

// askDeviceGone tells answer, on the GTK thread, whether the sound server no longer lists device. A stream's error does not say: when its output is gone it comes from whichever element feeds the sink, as a broken source's does. A server that does not answer says nothing about the device.
func (w *window) askDeviceGone(device string, answer func(bool)) {
	go func() {
		devices, err := w.QueryAudioOutputDevices()
		gone := err == nil && !slices.ContainsFunc(devices, func(d driver.AudioOutputDevice) bool { return d.ID == device })
		w.post(func() { answer(gone) })
	}()
}

// handOver moves m's playbacks to next, which waits for them before it takes other commands, so that those find the playbacks, and closes m.
func (m *soundMixer) handOver(next *soundMixer) {
	plays, late := make(chan []soundPlayback), make(chan struct{})
	if !m.send(func() {
		now := time.Now()
		handed := m.pending
		m.pending = nil
		for len(m.voices) > 0 {
			voice := &m.voices[0]
			paused, n := voice.paused, len(m.voices)
			m.pauseVoice(0)
			if len(m.voices) < n {
				continue // it had played to its end
			}
			play := voice.play
			play.paused, play.startAt = paused, time.Time{}
			if paused {
				play.remainingDelay = voice.remainingDelay
			} else if voice.remainingDelay > 0 {
				play.startAt = now.Add(voice.remainingDelay)
			}
			handed = append(handed, play)
			m.voices = m.voices[1:]
		}
		select {
		case plays <- handed:
		case <-late:
			for _, play := range handed {
				m.endPlayback(play)
			}
		}
		m.close() // which drops what is queued, so only now
	}) {
		m.close()
		return
	}
	next.send(func() {
		defer close(late)
		select {
		case handed := <-plays:
			next.pending = append(handed, next.pending...)
			next.startPendingOnThread()
		case <-m.done:
		case <-time.After(soundStuckTimeout / 2):
			logging.Errorf("nsgo: the sounds that played did not move to the new output, as the old one does not answer")
		}
	})
}

// reopen starts the player's stream again on device, from where it is. A source that cannot seek, such as a live one, starts over.
func (p *linuxPlayer) reopen(device string) {
	if p.stream == 0 {
		return
	}
	if p.loaded {
		if !p.pendingSeek && !p.seeking {
			p.position = p.timestamp()
		}
		p.pendingSeek = !p.ended && (p.pendingSeek || p.seeking || p.position > 0)
		p.loaded, p.reopening = false, true
	}
	p.dropStream()
	p.loadDeadline = time.Now().Add(time.Minute)
	p.buffer(p.wanted)
	p.openFileOn(p.streamSource, device)
}

// failLoading fails the player, unless its stream was loading on an output that is gone: then the stream opens on the default one. It reports whether that is still to be seen.
func (p *linuxPlayer) failLoading(code, message string) bool {
	if p.loaded || p.streamDevice == "" {
		p.fail(code, message)
		return false
	}
	began := p.began
	p.judging = began
	p.owner.askDeviceGone(p.streamDevice, func(gone bool) {
		if p.closed || p.began != began {
			return
		}
		if gone {
			p.reopen("")
			p.audio.ensureTick()
		} else {
			p.fail(code, message)
		}
	})
	return true
}
