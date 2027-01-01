package core

import (
	"errors"
	"fmt"
	goruntime "runtime"
	"slices"
	"testing"
	"time"
	"weak"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// replaceHost is a host whose platform addresses playbacks, with what Replace tests ask of it.
type replaceHost struct {
	*host
	t  *testing.T
	cx *Scope
}

func newReplaceHost(t *testing.T) *replaceHost {
	r := &replaceHost{t: t}
	r.host = newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { r.cx = c; return View{} })
	r.tree.SetEnvironment(Environment{Audio: true, AudioPlaybackControls: true})
	r.commit()
	return r
}

// loaded reports sound id decoded, one byte a microsecond.
func (r *replaceHost) loaded(id uint32, d time.Duration) {
	reportAudio(r.host, id, driver.AudioEvent{Phase: driver.AudioLoaded, Duration: d, Bytes: d.Microseconds()})
}

func (r *replaceHost) ended(id uint32, p *Playback) {
	reportAudio(r.host, id, driver.AudioEvent{Phase: driver.AudioPlaybackEnded, Playback: p.id})
}

// loadID is the sound the turn's one audio command asks the platform to load.
func (r *replaceHost) loadID() uint32 {
	r.t.Helper()
	for _, it := range audioItems(r.commit()) {
		if it.Audio().Command == driver.AudioLoad {
			return it.Count
		}
	}
	r.t.Fatal("nothing was loaded")
	return 0
}

// load loads src for owner with a length of d, returning the sound and its ID.
func (r *replaceHost) load(owner *Scope, src AudioSource, d time.Duration) (*Sound, uint32) {
	r.t.Helper()
	var sound *Sound
	owner.LoadSound(src, func(s *Sound, err error) {
		if err != nil {
			r.t.Fatalf("load: %v", err)
		}
		sound = s
	})
	id := r.loadID()
	r.loaded(id, d)
	return sound, id
}

func (r *replaceHost) want(when string, commands ...string) {
	r.t.Helper()
	if got := audioCommands(r.commit()); !slices.Equal(got, commands) {
		r.t.Fatalf("%s: commands %v, want %v", when, got, commands)
	}
}

// holds checks what the engine counts against its limits.
func (r *replaceHost) holds(when string, sounds int, decoded, restricted int64) {
	r.t.Helper()
	st := r.cx.rt.audioState()
	if len(st.sounds) != sounds || st.decoded != decoded || st.restrictedDecoded != restricted {
		r.t.Fatalf("%s: %d sounds, %d bytes decoded, %d restricted; want %d, %d, %d", when, len(st.sounds), st.decoded, st.restrictedDecoded, sounds, decoded, restricted)
	}
}

// answers records a Replace's done.
type answers []error

func (a *answers) done(err error) { *a = append(*a, err) }

func (a answers) want(t *testing.T, when string, errs ...error) {
	t.Helper()
	if !slices.EqualFunc(a, errs, func(got, want error) bool { return got == want || errors.Is(got, want) }) {
		t.Fatalf("%s: done received %v, want %v", when, []error(a), errs)
	}
}

func cmd(id uint32, c string) string { return fmt.Sprint(id, " ", c) }

func TestReplaceMovesASoundToNewAudio(t *testing.T) {
	r := newReplaceHost(t)
	src := AudioSource{URI: "/game/hit.wav"}
	sound, old := r.load(r.cx, src, 100*time.Millisecond)

	// The same URI is read again, past the caches, and the sound plays what it had until that decoded.
	var got answers
	sound.Replace(src, got.done)
	items := audioItems(r.commit())
	if len(items) != 1 || items[0].Audio().Command != driver.AudioLoad || !driver.ImageSourceReread(items[0].Audio().Source) {
		t.Fatalf("replacing a URI with itself did not read it again: %v", items)
	}
	next := items[0].Count
	before := sound.Play(SoundVoice{})
	r.want("a play before the new audio decoded", cmd(old, "play"))
	r.ended(old, before)
	got.want(t, "before the platform answered")
	r.holds("while the new audio decodes", 2, 100_000, 0)

	r.loaded(next, 250*time.Millisecond)
	got.want(t, "decoded", nil)
	if sound.Duration() != 250*time.Millisecond {
		t.Fatalf("duration %v", sound.Duration())
	}
	r.want("after the swap", cmd(old, "unload"))
	r.holds("after the swap", 1, 250_000, 0)
	sound.Play(SoundVoice{})
	r.want("a play after the swap", cmd(next, "play"))

	// A later load of the URI shares what was read last.
	var shared *Sound
	r.cx.LoadSound(src, func(s *Sound, _ error) { shared = s })
	r.drain()
	r.want("loading the URI again")
	if shared == nil || shared.buffer != sound.buffer {
		t.Fatal("a load after the swap did not share the new audio")
	}

	shared.Close()
	sound.Close()
	r.want("after the closes", cmd(next, "unload"))
	r.holds("after the closes", 0, 0, 0)
	r.drain()
	got.want(t, "in the end", nil)
}

func TestReplaceLetsRunningPlaybacksFinish(t *testing.T) {
	r := newReplaceHost(t)
	sound, old := r.load(r.cx, AudioSource{URI: "asset:a.wav"}, 100*time.Millisecond)
	once, loop, paused := sound.Play(SoundVoice{}), sound.Play(SoundVoice{Loop: true}), sound.Play(SoundVoice{})
	paused.Pause()
	r.commit()

	swap := func(d time.Duration) uint32 {
		t.Helper()
		var got answers
		sound.Replace(AudioSource{URI: "asset:a.wav"}, got.done)
		id := r.loadID()
		r.loaded(id, d)
		got.want(t, "decoded", nil)
		return id
	}
	next := swap(200 * time.Millisecond)
	r.want("the swap stops nothing")
	if once.Ended() || loop.Ended() || paused.Ended() || !paused.Paused() {
		t.Fatal("the swap ended a running playback")
	}
	r.holds("while old playbacks run", 2, 300_000, 0)

	// The old playbacks still answer their handles, and the new ones play the new audio.
	loop.SetVolume(0.5)
	paused.Resume()
	fresh := sound.Play(SoundVoice{})
	r.want("handles", cmd(old, "playback-set"), cmd(old, "playback-resume"), cmd(next, "play"))
	r.ended(old, once)
	r.ended(old, paused)
	r.want("while the loop still runs")
	loop.Stop()
	r.want("after the last old playback", cmd(old, "playback-stop"), cmd(old, "unload"))
	r.holds("after the last old playback", 1, 200_000, 0)
	if fresh.Ended() || len(sound.retired) != 0 {
		t.Fatal("the old audio's end reached the new")
	}

	// Two more swaps leave two older loops, which Stop ends with the new audio's own.
	second := sound.Play(SoundVoice{Loop: true})
	r.commit()
	last := swap(300 * time.Millisecond)
	third := sound.Play(SoundVoice{Loop: true})
	r.commit()
	final := swap(400 * time.Millisecond)
	r.holds("two retired", 3, 900_000, 0)
	r.commit()
	sound.Stop()
	if !second.Ended() || !third.Ended() || !fresh.Ended() {
		t.Fatal("Stop left an older playback running")
	}
	got := audioCommands(r.commit())
	slices.Sort(got)
	want := []string{cmd(final, "stop"), cmd(next, "playback-stop"), cmd(next, "playback-stop"), cmd(next, "unload"), cmd(last, "playback-stop"), cmd(last, "unload")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("Stop: commands %v, want %v", got, want)
	}
	r.holds("after Stop", 1, 400_000, 0)

	// Close ends what still plays the audio it was replaced from.
	loop = sound.Play(SoundVoice{Loop: true})
	r.commit()
	end := swap(500 * time.Millisecond)
	sound.Close()
	if !loop.Ended() {
		t.Fatal("Close left an older loop running")
	}
	r.want("after Close", cmd(final, "unload"), cmd(end, "unload"))
	r.holds("after Close", 0, 0, 0)
}

func TestReplaceThatFailsKeepsTheOldAudio(t *testing.T) {
	r := newReplaceHost(t)
	src := AudioSource{URI: "/game/hit.wav"}
	sound, old := r.load(r.cx, src, 100*time.Millisecond)
	still := func(when string) {
		t.Helper()
		if sound.Duration() != 100*time.Millisecond || sound.replacing != nil {
			t.Fatalf("%s: the sound changed", when)
		}
		r.commit()
		p := sound.Play(SoundVoice{})
		r.want(when, cmd(old, "play"))
		r.ended(old, p)
		r.holds(when, 1, 100_000, 0)
		// A load of the same URI still shares the audio that works.
		var again *Sound
		r.cx.LoadSound(src, func(s *Sound, _ error) { again = s })
		r.drain()
		r.want(when + ", loading the URI")
		again.Close()
	}

	for _, c := range []struct {
		name string
		ev   driver.AudioEvent
		want error
	}{
		{"decode", driver.AudioEvent{Phase: driver.AudioFailure, Error: driver.AudioDecode, Message: "bad"}, AudioDecode},
		{"network", driver.AudioEvent{Phase: driver.AudioFailure, Error: driver.AudioNetwork}, AudioNetwork},
		{"too long", driver.AudioEvent{Phase: driver.AudioLoaded, Duration: 5 * time.Second, Cut: true}, AudioQuotaExceeded},
		{"too large", driver.AudioEvent{Phase: driver.AudioLoaded, Duration: time.Second, Bytes: driver.MaxDecodedBytes - 99_999}, AudioQuotaExceeded},
	} {
		var got answers
		sound.Replace(src, got.done)
		id := r.loadID()
		reportAudio(r.host, id, c.ev)
		reportAudio(r.host, id, c.ev)
		r.drain()
		got.want(t, c.name, c.want)
		still(c.name)
	}

	// Refused before the platform is asked: done still runs in a later turn, once.
	for _, c := range []struct {
		name string
		src  AudioSource
		want error
	}{
		{"no source", AudioSource{}, AudioNotSupported},
		{"too many bytes", AudioSource{Data: make([]byte, driver.MaxSoundBytes+1)}, AudioQuotaExceeded},
	} {
		var got answers
		sound.Replace(c.src, got.done)
		got.want(t, c.name+" in the same turn")
		r.drain()
		got.want(t, c.name, c.want)
		still(c.name)
	}
	sound.Replace(AudioSource{}, nil)
	r.drain()

	// What fails to replace nothing the sound held can be replaced after.
	var got answers
	sound.Replace(src, got.done)
	next := r.loadID()
	r.loaded(next, 200*time.Millisecond)
	got.want(t, "after the failures", nil)
}

func TestReplaceOfAClosedSound(t *testing.T) {
	r := newReplaceHost(t)
	sound, old := r.load(r.cx, AudioSource{URI: "asset:a.wav"}, 100*time.Millisecond)
	var got answers
	sound.Replace(AudioSource{URI: "asset:b.wav"}, got.done)
	next := r.loadID()
	sound.Close()
	got.want(t, "in the turn that closed it")
	r.want("closing while the new audio loads", cmd(next, "unload"), cmd(old, "unload"))
	r.loaded(next, time.Second)
	r.drain()
	got.want(t, "closed while loading", AudioClosed)
	r.holds("closed while loading", 0, 0, 0)

	sound.Replace(AudioSource{URI: "asset:b.wav"}, got.done)
	r.want("replacing a closed sound")
	r.drain()
	got.want(t, "closed before", AudioClosed, AudioClosed)
	(*Sound)(nil).Replace(AudioSource{URI: "asset:b.wav"}, got.done)

	// The owner going ends it silently, as it does a load.
	owner := r.cx.Child()
	sound, old = r.load(owner, AudioSource{URI: "asset:a.wav"}, 100*time.Millisecond)
	got = nil
	sound.Replace(AudioSource{URI: "asset:b.wav"}, got.done)
	next = r.loadID()
	owner.Dispose()
	r.want("the owner went", cmd(next, "unload"), cmd(old, "unload"))
	r.loaded(next, time.Second)
	r.drain()
	got.want(t, "the owner went")
	r.holds("the owner went", 0, 0, 0)
}

func TestTheLaterReplaceWins(t *testing.T) {
	r := newReplaceHost(t)
	sound, old := r.load(r.cx, AudioSource{URI: "asset:a.wav"}, 100*time.Millisecond)
	for _, earlierFirst := range []bool{true, false} {
		var first, second answers
		sound.Replace(AudioSource{URI: "asset:b.wav"}, first.done)
		b := r.loadID()
		sound.Replace(AudioSource{URI: "asset:c.wav"}, second.done)
		first.want(t, "in the turn that superseded it")
		items := audioItems(r.commit())
		if len(items) != 2 || items[0].Count != b || items[0].Audio().Command != driver.AudioUnload {
			t.Fatalf("superseding: %v", items)
		}
		c := items[1].Count
		if earlierFirst {
			r.loaded(b, time.Second)
			r.loaded(c, 200*time.Millisecond)
		} else {
			r.loaded(c, 200*time.Millisecond)
			r.loaded(b, time.Second)
		}
		r.drain()
		first.want(t, "the earlier", AudioSuperseded)
		second.want(t, "the later", nil)
		if sound.Duration() != 200*time.Millisecond {
			t.Fatalf("the earlier Replace won: %v", sound.Duration())
		}
		r.want("the swap", cmd(old, "unload"))
		r.holds("the swap", 1, 200_000, 0)
		old = c
	}

	// A later one whose bytes the engine holds wins at once; the one that loads finds no one.
	held, _ := r.load(r.cx, AudioSource{Data: []byte("held")}, 300*time.Millisecond)
	var first, second answers
	sound.Replace(AudioSource{URI: "asset:b.wav"}, first.done)
	b := r.loadID()
	sound.Replace(AudioSource{Data: []byte("held")}, second.done)
	r.want("held bytes", cmd(b, "unload"), cmd(old, "unload"))
	r.loaded(b, time.Second)
	r.drain()
	first.want(t, "the earlier", AudioSuperseded)
	second.want(t, "the later", nil)
	if sound.buffer != held.buffer {
		t.Fatal("equal bytes were not shared")
	}
	r.holds("held bytes", 1, 300_000, 0)

	// done may replace the sound again.
	var chained answers
	sound.Replace(AudioSource{URI: "asset:d.wav"}, func(error) { sound.Replace(AudioSource{URI: "asset:e.wav"}, chained.done) })
	r.loaded(r.loadID(), 400*time.Millisecond)
	r.loaded(r.loadID(), 500*time.Millisecond)
	chained.want(t, "chained", nil)
	if sound.Duration() != 500*time.Millisecond {
		t.Fatalf("chained: %v", sound.Duration())
	}
}

func TestReplaceChangesOneSoundOfASharedSource(t *testing.T) {
	r := newReplaceHost(t)
	src := AudioSource{URI: "asset:a.wav"}
	a, old := r.load(r.cx, src, 100*time.Millisecond)
	var b *Sound
	r.cx.LoadSound(src, func(s *Sound, _ error) { b = s })
	r.drain()
	fromA, fromB := a.Play(SoundVoice{Loop: true}), b.Play(SoundVoice{Loop: true})
	r.commit()

	var got answers
	a.Replace(src, got.done)
	next := r.loadID()
	r.loaded(next, 200*time.Millisecond)
	got.want(t, "decoded", nil)
	if a.Duration() != 200*time.Millisecond || b.Duration() != 100*time.Millisecond {
		t.Fatalf("durations %v and %v", a.Duration(), b.Duration())
	}
	again := b.Play(SoundVoice{Loop: true})
	r.want("the other's play", cmd(old, "play"))

	// Stop on the replaced one ends its own older playback, not the other's.
	a.Stop()
	if !fromA.Ended() || fromB.Ended() || again.Ended() {
		t.Fatalf("Stop on the replaced sound: %v %v %v", fromA.Ended(), fromB.Ended(), again.Ended())
	}
	r.want("Stop", cmd(next, "stop"), cmd(old, "playback-stop"))
	a.Close()
	r.want("closing the replaced one", cmd(next, "unload"))
	if fromB.Ended() {
		t.Fatal("closing the replaced sound ended the other's playback")
	}

	// Both gone from the source: the last to go lets it go, and stops what the closed one left.
	var c *Sound
	r.cx.LoadSound(AudioSource{URI: "asset:c.wav"}, func(s *Sound, _ error) { c = s })
	r.loaded(r.loadID(), time.Second)
	c.Close()
	r.commit()
	var d *Sound
	b.Replace(AudioSource{URI: "asset:d.wav"}, nil)
	r.loaded(r.loadID(), 300*time.Millisecond)
	r.cx.LoadSound(AudioSource{URI: "asset:d.wav"}, func(s *Sound, _ error) { d = s })
	r.drain()
	r.holds("retired by the last", 2, 400_000, 0)
	b.Stop()
	if !fromB.Ended() || !again.Ended() {
		t.Fatal("Stop left the sound's older playbacks")
	}
	r.holds("stopped", 1, 300_000, 0)
	left := d.Play(SoundVoice{Loop: true})
	d.Close()
	b.Replace(AudioSource{URI: "asset:e.wav"}, nil)
	r.loaded(r.loadID(), 100*time.Millisecond)
	if left.Ended() {
		t.Fatal("the swap ended a playback")
	}
	b.Stop()
	if !left.Ended() {
		t.Fatal("a closed sound's playback outlived Stop with no handle to stop it")
	}
	r.holds("stopped again", 1, 100_000, 0)
}

func TestReplaceWithTheSameBytes(t *testing.T) {
	r := newReplaceHost(t)
	first, second := AudioSource{Data: []byte("first")}, AudioSource{Data: []byte("second")}
	sound, old := r.load(r.cx, first, 100*time.Millisecond)
	loop := sound.Play(SoundVoice{Loop: true})
	r.commit()
	var got answers
	sound.Replace(first, got.done)
	r.want("the bytes it has")
	r.drain()
	got.want(t, "the bytes it has", nil)

	// There and back again while its loop runs on.
	sound.Replace(second, got.done)
	next := r.loadID()
	r.loaded(next, 200*time.Millisecond)
	sound.Replace(first, got.done)
	r.drain()
	r.want("back", cmd(next, "unload"))
	got.want(t, "back", nil, nil, nil)
	r.ended(old, loop)
	r.want("the loop's end")
	sound.Play(SoundVoice{})
	r.want("a play of the first bytes", cmd(old, "play"))
	r.holds("back", 1, 100_000, 0)
	sound.Close()
	r.want("closed", cmd(old, "unload"))
	r.holds("closed", 0, 0, 0)
}

// A platform that cannot say when a playback ends has the replaced audio unloaded at once, which stops what plays it, rather than kept for good.
func TestReplaceWithoutPlaybackControls(t *testing.T) {
	r := newReplaceHost(t)
	r.tree.SetEnvironment(Environment{Audio: true})
	r.commit()
	sound, old := r.load(r.cx, AudioSource{URI: "asset:a.wav"}, 100*time.Millisecond)
	sound.Play(SoundVoice{Loop: true})
	r.commit()
	var got answers
	sound.Replace(AudioSource{URI: "asset:a.wav"}, got.done)
	r.loaded(r.loadID(), 200*time.Millisecond)
	got.want(t, "decoded", nil)
	r.want("the swap", cmd(old, "unload"))
	r.holds("the swap", 1, 200_000, 0)
}

func TestReplaceHoldsRegionsToTheNewAudio(t *testing.T) {
	r := newReplaceHost(t)
	sound, old := r.load(r.cx, AudioSource{URI: "asset:a.wav"}, time.Second)
	cue := SoundVoice{Offset: 600 * time.Millisecond}
	if sound.Play(cue).Ended() {
		t.Fatal("an offset inside the sound ended")
	}
	sound.Replace(AudioSource{URI: "asset:b.wav"}, nil)
	r.loaded(r.loadID(), 500*time.Millisecond)
	r.commit()
	// Past the new end a cue that does not loop is over at once, and a loop's region is the platform's to hold to the buffer.
	if !sound.Play(cue).Ended() {
		t.Fatal("an offset past the new end plays")
	}
	r.want("an offset past the new end")
	sound.Play(SoundVoice{Loop: true, Offset: cue.Offset, LoopStart: 700 * time.Millisecond, LoopEnd: 900 * time.Millisecond})
	items := audioItems(r.commit())
	if len(items) != 1 || items[0].Count == old || items[0].Audio().LoopStart != 700*time.Millisecond {
		t.Fatalf("a loop past the new end: %v", items)
	}
	if from, to := driver.AudioLoopFrames(700*time.Millisecond, 900*time.Millisecond, 500, 1000); from != 0 || to != 500 {
		t.Fatalf("a region past the end is %d to %d, want the whole sound", from, to)
	}
	// Growing it back brings the cue back.
	sound.Replace(AudioSource{URI: "asset:c.wav"}, nil)
	r.loaded(r.loadID(), 2*time.Second)
	if sound.Play(cue).Ended() {
		t.Fatal("an offset inside the longer audio ended")
	}
}

func TestReplaceCountsBothSoundsAgainstTheLimits(t *testing.T) {
	r := newReplaceHost(t)
	if err := r.cx.SetSoundLimits(SoundLimits{MaxSounds: 2, MaxDecodedBytes: 300_000}); err != nil {
		t.Fatal(err)
	}
	src := AudioSource{URI: "asset:a.wav"}
	sound, _ := r.load(r.cx, src, 200*time.Millisecond)
	var got answers
	sound.Replace(src, got.done)
	r.loaded(r.loadID(), 101*time.Millisecond)
	got.want(t, "both past the limit together", AudioQuotaExceeded)
	r.holds("refused", 1, 200_000, 0)
	sound.Replace(src, got.done)
	r.loaded(r.loadID(), 100*time.Millisecond)
	got.want(t, "both within it", AudioQuotaExceeded, nil)
	r.holds("swapped", 1, 100_000, 0)

	// A retired sound still counts: with the count full, neither a load nor a Replace gets in until its loop stops.
	loop := sound.Play(SoundVoice{Loop: true})
	sound.Replace(src, nil)
	r.loaded(r.loadID(), 50*time.Millisecond)
	r.commit()
	r.holds("retired", 2, 150_000, 0)
	got = nil
	sound.Replace(src, got.done)
	r.cx.LoadSound(AudioSource{URI: "asset:other.wav"}, func(_ *Sound, err error) { got.done(err) })
	r.want("past the count")
	r.drain()
	got.want(t, "past the count", AudioQuotaExceeded, AudioQuotaExceeded)
	loop.Stop()
	r.holds("the loop stopped", 1, 50_000, 0)

	// A restricted scope's sound keeps to its own count and bytes through the swap.
	restricted := r.cx.Child()
	restricted.ProvideAccess(audioAccess{audio: true})
	held, _ := r.load(restricted, src, 100*time.Millisecond)
	r.holds("restricted", 2, 150_000, 100_000)
	r.cx.SetSoundLimits(SoundLimits{})
	loop = held.Play(SoundVoice{Loop: true})
	got = nil
	held.Replace(src, got.done)
	r.loaded(r.loadID(), 10*time.Millisecond)
	got.want(t, "restricted", nil)
	if st := r.cx.rt.audioState(); st.restrictedSounds != 2 {
		t.Fatalf("%d restricted sounds", st.restrictedSounds)
	}
	r.holds("restricted, both held", 3, 160_000, 110_000)
	loop.Stop()
	r.holds("restricted, swapped", 2, 60_000, 10_000)
	held.Replace(AudioSource{URI: "https://evil.io/a.wav"}, got.done)
	r.drain()
	got.want(t, "refused by Access", nil, AudioNotAllowed)
	held.Close()
	if st := r.cx.rt.audioState(); st.restrictedSounds != 0 {
		t.Fatalf("%d restricted sounds after the close", st.restrictedSounds)
	}
	r.holds("restricted, closed", 1, 50_000, 0)
}

func TestReplaceAfterMemoryPressure(t *testing.T) {
	r := newReplaceHost(t)
	src := AudioSource{URI: "asset:a.wav"}
	sound, _ := r.load(r.cx, src, 100*time.Millisecond)
	st := r.cx.rt.audioState()

	// An evicted sound is replaced without loading the old audio back, and unloaded once.
	st.trimMemory()
	r.commit()
	var got answers
	sound.Replace(src, got.done)
	next := r.loadID()
	r.loaded(next, 200*time.Millisecond)
	got.want(t, "evicted", nil)
	r.want("evicted")

	// Evicted in its turn, the new audio comes back from the caches, as a loaded sound's does, and not from its server again.
	st.trimMemory()
	r.commit()
	again := sound.Play(SoundVoice{})
	items := audioItems(r.commit())
	if len(items) != 1 || items[0].Audio().Command != driver.AudioLoad || items[0].Audio().Source.URI != src.URI || driver.ImageSourceReread(items[0].Audio().Source) {
		t.Fatalf("a play of the evicted new audio: %v", items)
	}
	next = items[0].Count
	r.loaded(next, 200*time.Millisecond)
	r.ended(next, again)
	r.commit()
	r.holds("evicted", 1, 200_000, 0)

	// A play waiting for the old audio to come back still plays it, then lets it go.
	st.trimMemory()
	p := sound.Play(SoundVoice{})
	back := r.loadID()
	sound.Replace(AudioSource{URI: "asset:b.wav"}, got.done)
	r.loaded(r.loadID(), 300*time.Millisecond)
	got.want(t, "reloading", nil, nil)
	r.loaded(back, 200*time.Millisecond)
	r.want("the old audio came back", cmd(back, "play"))
	r.holds("the old audio came back", 2, 500_000, 0)
	r.ended(back, p)
	r.want("its playback ended", cmd(back, "unload"))

	// One that cannot come back lets its playback and itself go.
	st.trimMemory()
	p = sound.Play(SoundVoice{})
	back = r.loadID()
	sound.Replace(src, got.done)
	next = r.loadID()
	r.loaded(next, 400*time.Millisecond)
	reportAudio(r.host, back, driver.AudioEvent{Phase: driver.AudioFailure, Error: driver.AudioNetwork})
	if !p.Ended() {
		t.Fatal("a playback of audio that failed to come back did not end")
	}
	r.want("the old audio failed")
	r.holds("the old audio failed", 1, 400_000, 0)

	// A retired sound's last playback gone, an unshared one is trimmed as before.
	loop := sound.Play(SoundVoice{Loop: true})
	sound.Replace(src, got.done)
	r.loaded(r.loadID(), 100*time.Millisecond)
	r.commit()
	st.trimMemory()
	if loop.Ended() {
		t.Fatal("memory pressure ended a retired loop")
	}
	r.holds("trimmed", 2, 400_000, 0)
}

// A slower read of a URI that began earlier does not take the place of the newer one for later loads.
func TestLoadsShareTheNewestReadOfAURI(t *testing.T) {
	r := newReplaceHost(t)
	src := AudioSource{URI: "/game/hit.wav"}
	sound, _ := r.load(r.cx, AudioSource{URI: "asset:a.wav"}, 100*time.Millisecond)
	other, _ := r.load(r.cx, AudioSource{URI: "asset:b.wav"}, 100*time.Millisecond)
	sound.Replace(src, nil)
	first := r.loadID()
	other.Replace(src, nil)
	second := r.loadID()
	r.loaded(second, 300*time.Millisecond)
	r.loaded(first, 200*time.Millisecond)
	var loaded *Sound
	r.cx.LoadSound(src, func(s *Sound, _ error) { loaded = s })
	r.drain()
	if loaded == nil || loaded.Duration() != 300*time.Millisecond || sound.Duration() != 200*time.Millisecond {
		t.Fatalf("loaded %v, replaced %v", loaded, sound.Duration())
	}
}

// Loads that wait for one source each get it, though the first's callback closes its own at once.
func TestClosingInDoneLeavesTheSoundToTheOthers(t *testing.T) {
	r := newReplaceHost(t)
	sound, old := r.load(r.cx, AudioSource{URI: "asset:a.wav"}, 100*time.Millisecond)
	src := AudioSource{Data: []byte("shared")}
	r.cx.LoadSound(src, func(s *Sound, _ error) { s.Close() })
	next := r.loadID()
	var got answers
	sound.Replace(src, got.done)
	r.loaded(next, 200*time.Millisecond)
	got.want(t, "decoded", nil)
	r.want("the first closed", cmd(old, "unload"))
	sound.Play(SoundVoice{})
	r.want("a play", cmd(next, "play"))
	r.holds("the first closed", 1, 200_000, 0)
}

func TestReplacingOftenKeepsNothing(t *testing.T) {
	r := newReplaceHost(t)
	owner := r.cx.Child()
	src := AudioSource{URI: "/game/hit.wav"}
	sound, _ := r.load(owner, src, 100*time.Millisecond)
	cleanups := liveCleanupCount(owner)
	var callbacks []weak.Pointer[audioRetainPayload]
	for i := range 100 {
		p := sound.Play(SoundVoice{Loop: true})
		payload := new(audioRetainPayload)
		sound.Replace(src, func(error) { payload[0]++ })
		if i%3 == 0 {
			// Superseded by the next.
			r.commit()
			sound.Replace(src, nil)
		}
		id := uint32(0)
		for _, it := range audioItems(r.commit()) {
			if it.Audio().Command == driver.AudioLoad {
				id = it.Count
			}
		}
		if i%5 == 0 {
			reportAudio(r.host, id, driver.AudioEvent{Phase: driver.AudioFailure, Error: driver.AudioDecode})
		} else {
			r.loaded(id, 100*time.Millisecond)
		}
		r.drain()
		p.Stop()
		r.holds(fmt.Sprint("replacement ", i), 1, 100_000, 0)
		callbacks = append(callbacks, weak.Make(payload))
	}
	r.commit()
	st := r.cx.rt.audioState()
	if n := liveCleanupCount(owner); n != cleanups || len(st.buffers) != 1 || len(sound.retired) != 0 {
		t.Fatalf("after 100 replacements: %d cleanups (%d before), %d shared buffers, %d retired", n, cleanups, len(st.buffers), len(sound.retired))
	}
	if live := countLiveWeak(callbacks); live != 0 {
		t.Fatalf("%d callbacks still reachable", live)
	}
	goruntime.KeepAlive(r)
}
