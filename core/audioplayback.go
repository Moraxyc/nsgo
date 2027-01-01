package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// Playback is the core's part of audio.Playback, which apps use to control one play of a Sound. Call its methods on the engine's goroutine.
type Playback struct {
	sound *soundBuffer
	// by is the Sound that started it.
	by                *Sound
	id                uint32
	ended, paused     *Signal[bool]
	volume, rate, pan float32
}

// Ended reports whether playback finished, was stopped or evicted, or could not start. Reading it tracks the state in the current reactive scope.
func (p *Playback) Ended() bool { return p == nil || p.ended == nil || p.ended.Get() }

// Paused reports whether this playback is currently paused. Reading it tracks the state in the current reactive scope.
func (p *Playback) Paused() bool { return p != nil && p.paused != nil && p.paused.Get() }

// Pause suspends this playback without ending it. Calling it on a paused or ended playback does nothing.
func (p *Playback) Pause() {
	if p == nil || p.sound == nil || p.paused == nil || p.paused.value {
		return
	}
	p.paused.Set(true)
	b := p.sound
	b.key.tree.sendAudio(b.id, driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: p.id})
}

// Resume continues a paused playback from where it paused. Calling it on a playing or ended playback does nothing.
func (p *Playback) Resume() {
	if p == nil || p.sound == nil || p.paused == nil || !p.paused.value {
		return
	}
	p.paused.Set(false)
	b := p.sound
	b.key.tree.sendAudio(b.id, driver.AudioRequest{Command: driver.AudioPlaybackResume, Playback: p.id})
}

// SetVolume changes this playback's volume from zero (silence) to driver.MaxSoundVolume, as SoundVoice.Volume. Values outside that range are clamped and NaN uses 1.
func (p *Playback) SetVolume(v float32) {
	if p == nil || p.sound == nil {
		return
	}
	if v != v {
		v = 1
	}
	p.set(min(max(v, 0), driver.MaxSoundVolume), p.rate, p.pan)
}

// SetPan changes this playback's stereo position from -1 (full left) to 1
// (full right). Values outside that range are clamped and NaN centers it.
func (p *Playback) SetPan(v float32) {
	if p != nil && p.sound != nil {
		if v != v {
			v = 0
		}
		p.set(p.volume, p.rate, min(max(v, -1), 1))
	}
}

// SetRate changes this playback's speed from 0.25 to 4, as SoundVoice.Rate. Zero uses 1.
func (p *Playback) SetRate(r float32) {
	if p != nil && p.sound != nil {
		p.set(p.volume, soundRate(r), p.pan)
	}
}

func (p *Playback) set(volume, rate, pan float32) {
	if volume == p.volume && rate == p.rate && pan == p.pan {
		return
	}
	p.volume, p.rate, p.pan = volume, rate, pan
	b := p.sound
	if b.reloading {
		return
	}
	b.key.tree.sendAudio(b.id, driver.AudioRequest{
		Command: driver.AudioPlaybackSet, Playback: p.id, Volume: volume, Rate: rate, Pan: pan,
	})
}

// Stop ends this playback and leaves other playbacks of its sound running.
func (p *Playback) Stop() {
	if p == nil || p.sound == nil {
		return
	}
	b := p.sound
	if !b.reloading {
		b.key.tree.sendAudio(b.id, driver.AudioRequest{Command: driver.AudioPlaybackStop, Playback: p.id})
	}
	p.finish()
}

func (p *Playback) finish() {
	b := p.sound
	delete(b.playbacks, p.id)
	p.sound, p.by = nil, nil
	if p.paused != nil {
		p.paused.Set(false)
	}
	p.ended.Set(true)
	b.settle()
}
