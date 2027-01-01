package sequence

import (
	"math"
	"sync/atomic"
)

type playlist struct {
	current, next *Track
	overlap       int64
}

// Mixer renders a current track and an optional next track for a stereo
// audio.Output. Its zero value is ready to use. Set may run concurrently with
// Render. The output must be paused when calling ResetClock.
type Mixer struct {
	plan atomic.Pointer[playlist]

	applied  *playlist
	current  *Track
	next     *Track
	frame    int64
	last     int64
	fadeStep float64 // radians per paired frame; zero outside a crossfade
	faded    int64
	fadeOut  float32
}

// Set publishes a pair of tracks. Zero overlap joins them sample-contiguously
// when the next track is ready. A positive overlap is an equal-power fade
// measured in frames, capped at half of each track's length when known. It
// begins once the next track is available within the overlap window, even when
// the overlap exceeds BufferFrames. If the next reader stalls mid-fade, the
// current track keeps its last gain until more samples arrive. A current track
// with Source.Frames == 0 silently turns a crossfade into a gapless join. The
// caller closes tracks removed from a plan. The same next track can be published as
// current after it takes over without resetting its position.
func (m *Mixer) Set(current, next *Track, overlap int64) {
	if current == next {
		next = nil
	}
	m.plan.Store(&playlist{current: current, next: next, overlap: max(0, overlap)})
}

// ResetClock aligns the render clock with audio.Output.Position after pausing
// and discarding buffered frames. Supply newly prepared tracks before resuming.
func (m *Mixer) ResetClock(played int64) {
	m.frame, m.last = played, played
}

func (m *Mixer) apply(plan *playlist) {
	if plan == m.applied || plan == nil {
		return
	}
	if m.applied == nil || plan.current != m.applied.current {
		m.current = plan.current
	}
	if plan.next != m.next || m.applied == nil || plan.overlap != m.applied.overlap || plan.current != m.applied.current {
		m.fadeStep, m.faded = 0, 0
	}
	m.next = plan.next
	if m.next == m.current {
		m.next = nil
	}
	m.applied = plan
}

// Render fills the output's interleaved stereo buffer without blocking or
// allocating. It returns the number of source frames written. The output
// supplies silence for an underrun. Those frames still count on its clock.
// After the last track finishes, Render returns zero frames and every
// subsequent render counts as an output underrun until the app pauses the
// output or sets another track.
func (m *Mixer) Render(out []float32) int {
	m.apply(m.plan.Load())
	n := len(out) / 2
	for i := 0; i < n; {
		if !m.ready() {
			m.frame += int64(n)
			return i
		}
		// Fast path: bulk-render contiguous buffered frames outside a crossfade.
		if m.fadeStep == 0 {
			a := m.current
			chunk := min(len(a.data)/2, n-i)
			if m.next != nil && m.applied != nil && m.applied.overlap > 0 && a.length > 0 {
				window := min(m.applied.overlap, a.length/2)
				if m.next.length > 0 {
					window = min(window, m.next.length/2)
				}
				beforeFade := (a.length - a.consumed) - window
				if beforeFade <= 0 {
					chunk = 0
				} else if beforeFade < int64(chunk) {
					chunk = int(beforeFade)
				}
			}
			if chunk > 0 {
				if !a.hasEntered {
					a.entered.CompareAndSwap(0, m.frame+int64(i)+1)
					a.hasEntered = true
				}
				samples := chunk * 2
				src := a.data[:samples]
				dst := out[i*2 : i*2+samples]
				_ = dst[samples-1]
				if gain := a.gain; gain == 1 {
					j := 0
					for ; j+3 < samples; j += 4 {
						s := src[j : j+4 : j+4]
						d := dst[j : j+4 : j+4]
						d[0] = limitSample(s[0])
						d[1] = limitSample(s[1])
						d[2] = limitSample(s[2])
						d[3] = limitSample(s[3])
					}
					for ; j < samples; j++ {
						dst[j] = limitSample(src[j])
					}
				} else {
					j := 0
					for ; j+3 < samples; j += 4 {
						s := src[j : j+4 : j+4]
						d := dst[j : j+4 : j+4]
						d[0] = limitSample(s[0] * gain)
						d[1] = limitSample(s[1] * gain)
						d[2] = limitSample(s[2] * gain)
						d[3] = limitSample(s[3] * gain)
					}
					for ; j < samples; j++ {
						dst[j] = limitSample(src[j] * gain)
					}
				}
				a.data = a.data[samples:]
				a.consumed += int64(chunk)
				i += chunk
				m.last = m.frame + int64(i)
				continue
			}
		} else if b := m.next; b != nil && b.available() {
			a := m.current
			chunk := min(len(a.data)/2, len(b.data)/2, n-i)
			if chunk > 0 {
				if !a.hasEntered {
					a.entered.CompareAndSwap(0, m.frame+int64(i)+1)
					a.hasEntered = true
				}
				samples := chunk * 2
				aSrc := a.data[:samples]
				bSrc := b.data[:samples]
				dst := out[i*2 : i*2+samples]
				_ = dst[samples-1]
				aGain, bGain := a.gain, b.gain
				fadeStep := m.fadeStep
				faded := m.faded
				var fadeOut float32
				for k := range chunk {
					faded++
					in, outGain := math.Sincos(float64(faded) * fadeStep)
					fadeOut = float32(outGain)
					fadeIn := float32(in)
					dst[2*k] = limitSample(aSrc[2*k]*aGain*fadeOut + bSrc[2*k]*bGain*fadeIn)
					dst[2*k+1] = limitSample(aSrc[2*k+1]*aGain*fadeOut + bSrc[2*k+1]*bGain*fadeIn)
				}
				m.faded = faded
				m.fadeOut = fadeOut
				a.data = a.data[samples:]
				a.consumed += int64(chunk)
				b.data = b.data[samples:]
				b.consumed += int64(chunk)
				i += chunk
				m.last = m.frame + int64(i)
				continue
			}
		}
		frame := m.frame + int64(i) + 1
		if !m.current.hasEntered {
			m.current.entered.CompareAndSwap(0, frame)
			m.current.hasEntered = true
		}
		left, right := m.mix()
		out[2*i], out[2*i+1] = limitSample(left), limitSample(right)
		m.last = frame
		i++
	}
	if n > 0 && m.current.hasEntered && m.current.ended() {
		m.current.left.CompareAndSwap(0, m.last)
	}
	m.frame += int64(n)
	return n
}

func (m *Mixer) ready() bool {
	if m.current == nil {
		return false
	}
	if m.current.available() {
		return true
	}
	if !(m.current.length > 0 && m.current.consumed >= m.current.length) && !m.current.closed.Load() {
		if !m.current.complete.Load() {
			return false
		}
		// The producer may have enqueued its final packet between the first
		// read and our noticing that it completed.
		if m.current.available() {
			return true
		}
	}
	if m.current.entered.Load() != 0 {
		m.current.left.CompareAndSwap(0, m.last)
	}
	if m.next == nil || !m.next.available() {
		return false
	}
	m.current, m.next = m.next, nil
	m.fadeStep, m.faded = 0, 0
	return true
}

func (m *Mixer) mix() (float32, float32) {
	a, b := m.current, m.next
	if b != nil && m.fadeStep == 0 && m.applied.overlap > 0 && a.length > 0 {
		window := min(m.applied.overlap, a.length/2)
		if b.length > 0 {
			window = min(window, b.length/2)
		}
		remaining := a.length - a.consumed
		if remaining > 0 && remaining <= window && b.available() {
			m.fadeStep = (math.Pi / 2) / (float64(remaining) + 1)
			m.fadeOut = 1
		}
	}
	left, right := a.take()
	if m.fadeStep == 0 {
		return left, right
	}
	if !b.available() {
		return left * m.fadeOut, right * m.fadeOut
	}
	m.faded++
	in, out := math.Sincos(float64(m.faded) * m.fadeStep)
	m.fadeOut = float32(out)
	x, y := b.take()
	return left*m.fadeOut + x*float32(in), right*m.fadeOut + y*float32(in)
}

func limitSample(value float32) float32 {
	if value != value {
		return 0
	}
	if value > 1 {
		return 1
	}
	if value < -1 {
		return -1
	}
	return value
}
