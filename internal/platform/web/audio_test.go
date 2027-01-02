//go:build js && wasm && nsgotest

package web

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

//go:embed testdata/audio/tone.m4a
var aacTone []byte

//go:embed testdata/audio/tone.mp3
var mp3Tone []byte

func audioWAV(duration time.Duration) []byte {
	const sampleRate = 8000
	n := int(duration.Seconds() * sampleRate)
	data := make([]byte, 44+2*n)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], sampleRate)
	binary.LittleEndian.PutUint32(data[28:], 2*sampleRate)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(2*n))
	for i := range n {
		tone := int16(6000 * math.Sin(2*math.Pi*440*float64(i)/sampleRate))
		binary.LittleEndian.PutUint16(data[44+2*i:], uint16(tone))
	}
	return data
}

func audioWait(t *testing.T, what string, ready func() bool) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); !ready(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func pressAudio(t *testing.T, doc js.Value, a *webAudio, play func()) {
	t.Helper()
	control := doc.Call("createElement", "button")
	control.Set("textContent", "Play")
	control.Set("style", "position:fixed;top:0;left:0;width:60px;height:60px;z-index:1000")
	doc.Get("body").Call("appendChild", control)
	defer control.Call("remove")
	var ls listeners
	defer ls.release()
	ls.on(control, "pointerdown", func(e js.Value) {
		if e.Get("isTrusted").Bool() {
			a.activate()
		}
	})
	ls.on(control, "click", func(js.Value) { play() })
	host := &testSurface{}
	if err := host.do(map[string]any{"op": "press", "x": 30, "y": 30, "hold": 0}); err != nil {
		t.Fatal(err)
	}
}

func TestWebAudioSounds(t *testing.T) {
	doc := js.Global().Get("document")
	reports := map[uint32]driver.AudioEvent{}
	a := newWebAudio(doc, func(e driver.Event) { reports[e.Count] = *e.Data.(*driver.AudioEvent) }, false)
	defer a.close()
	if !webAudioAvailable() || a.output.Truthy() {
		t.Fatal("the browser must support audio without opening the output")
	}
	if a.sourceURL("asset:/audio/tone.wav") == "" || a.sourceURL("asset:/audio/../tone.wav") != "" {
		t.Fatal("the browser did not validate audio asset paths")
	}
	wav := audioWAV(600 * time.Millisecond)
	load := func(id uint32, src driver.ImageSource, bytes int64) driver.AudioEvent {
		t.Helper()
		a.handle(id, &driver.AudioRequest{Command: driver.AudioLoad, Source: src, MaxBytes: bytes, MaxDuration: driver.MaxSoundDuration})
		audioWait(t, "sound load", func() bool { _, ok := reports[id]; return ok })
		return reports[id]
	}
	for i, data := range [][]byte{wav, aacTone, mp3Tone} {
		if e := load(uint32(i+1), driver.ImageSource{Data: data}, driver.MaxSoundBytes); e.Phase != driver.AudioLoaded ||
			e.Duration < 550*time.Millisecond || e.Duration > 700*time.Millisecond || e.Bytes <= 0 {
			t.Fatalf("sound %d: %+v", i, e)
		}
	}
	url := js.Global().Get("URL")
	blob := js.Global().Get("Blob").New([]any{audioBytes(wav)}, map[string]any{"type": "audio/wav"})
	uri := url.Call("createObjectURL", blob).String()
	defer url.Call("revokeObjectURL", uri)
	if e := load(4, driver.ImageSource{URI: uri}, driver.MaxSoundBytes); e.Phase != driver.AudioLoaded {
		t.Fatalf("sound from URL: %+v", e)
	}
	if e := load(5, driver.ImageSource{URI: uri}, 100); e.Error != driver.AudioQuotaExceeded {
		t.Fatalf("sound beyond the encoded limit: %+v", e)
	}
	if e := load(6, driver.ImageSource{Data: []byte("not audio")}, driver.MaxSoundBytes); e.Error != driver.AudioDecode {
		t.Fatalf("undecodable sound: %+v", e)
	}
	if e := load(7, driver.ImageSource{Data: audioWAV(6 * time.Second)}, driver.MaxSoundBytes); !e.Cut || a.sounds[7].buffer.Truthy() {
		t.Fatalf("sound beyond the duration limit: %+v", e)
	}
	a.handle(8, &driver.AudioRequest{Command: driver.AudioLoad, Source: driver.ImageSource{Data: wav}, MaxBytes: driver.MaxSoundBytes,
		MaxDecodedBytes: 1024, MaxDuration: driver.MaxSoundDuration})
	audioWait(t, "sound load", func() bool { _, ok := reports[8]; return ok })
	if e := reports[8]; e.Error != driver.AudioQuotaExceeded || a.sounds[8] != nil {
		t.Fatalf("sound beyond the decoded size limit: %+v", e)
	}
	a.handle(9, &driver.AudioRequest{Command: driver.AudioLoad, Source: driver.ImageSource{Data: audioWAV(6 * time.Second)}, MaxBytes: driver.MaxSoundBytes,
		MaxDuration: 10 * time.Second})
	audioWait(t, "sound load", func() bool { _, ok := reports[9]; return ok })
	if e := reports[9]; e.Phase != driver.AudioLoaded || e.Cut || !a.sounds[9].buffer.Truthy() {
		t.Fatalf("sound within a raised duration limit: %+v", e)
	}

	a.play(1, &driver.AudioRequest{Volume: 1, Rate: 1, Playback: 900})
	if a.output.Truthy() || len(a.voices) != 0 {
		t.Fatal("sound opened the playback output before a gesture")
	}
	if e := reports[1]; e.Phase != driver.AudioPlaybackEnded || e.Playback != 900 {
		t.Fatalf("a blocked playback stayed active: %+v", e)
	}
	var started time.Time
	var analyser js.Value
	pressAudio(t, doc, a, func() {
		started = time.Now()
		a.play(1, &driver.AudioRequest{Volume: 0.8, Rate: 1})
		if len(a.voices) == 1 {
			analyser = a.output.Call("createAnalyser")
			analyser.Set("fftSize", 256)
			a.voices[0].gain.Call("connect", analyser)
		}
	})
	if !analyser.Truthy() {
		t.Fatal("the first trusted gesture dropped sound playback")
	}
	samples := js.Global().Get("Float32Array").New(256)
	audioWait(t, "a rendered audio sample", func() bool {
		analyser.Call("getFloatTimeDomainData", samples)
		for i := range samples.Length() {
			if math.Abs(samples.Index(i).Float()) > 0.005 {
				return true
			}
		}
		return false
	})
	t.Logf("first Play to rendered audio signal: %s", time.Since(started).Round(time.Millisecond))
	analyser.Call("disconnect")
	a.stop(1)

	// A looping voice outlives its 600 ms buffer until its sound stops.
	a.play(1, &driver.AudioRequest{Volume: 0.5, Rate: 2, Loop: true})
	looping := a.voices[len(a.voices)-1]
	if !looping.source.Get("loop").Bool() {
		t.Fatal("a looping voice played its buffer once")
	}
	time.Sleep(700 * time.Millisecond)
	if !slices.Contains(a.voices, looping) {
		t.Fatal("a looping voice ended on its own")
	}
	a.stop(1)
	if len(a.voices) != 0 {
		t.Fatal("stopping the sound kept its looping voice")
	}

	a.play(2, &driver.AudioRequest{Volume: 1, Rate: 1, Playback: 901})
	oldest := a.voices[0]
	for range driver.MaxSoundVoices {
		a.play(1, &driver.AudioRequest{Volume: 0.5, Rate: 1.2, Pan: -0.5})
	}
	if panner := a.voices[len(a.voices)-1].panner; !panner.Truthy() || math.Abs(panner.Get("pan").Get("value").Float()+0.5) > 1e-6 {
		t.Fatal("a panned voice played without its stereo panner")
	}
	if len(a.voices) != driver.MaxSoundVoices || a.voices[0] == oldest {
		t.Fatal("the oldest voice survived the overlap limit")
	}
	if e := reports[2]; e.Phase != driver.AudioPlaybackEnded || e.Playback != 901 {
		t.Fatalf("the evicted playback stayed active: %+v", e)
	}
	// A raised engine limit keeps more voices, while restricted playbacks stay within the default cap among themselves.
	const raised = driver.MaxSoundVoices + 8
	for range raised {
		a.play(1, &driver.AudioRequest{Volume: 0.1, Rate: 1, MaxPlaybacks: raised})
	}
	if len(a.voices) != raised {
		t.Fatalf("voices at a raised limit = %d, want %d", len(a.voices), raised)
	}
	for range driver.MaxSoundVoices + 1 {
		a.play(1, &driver.AudioRequest{Volume: 0.1, Rate: 1, MaxPlaybacks: raised * 2, Restricted: true})
	}
	restricted := 0
	for _, v := range a.voices {
		if v.restricted {
			restricted++
		}
	}
	if restricted != driver.MaxSoundVoices || len(a.voices) != raised+driver.MaxSoundVoices {
		t.Fatalf("restricted voices = %d of %d, want %d of %d", restricted, len(a.voices), driver.MaxSoundVoices, raised+driver.MaxSoundVoices)
	}
	a.play(1, &driver.AudioRequest{Volume: 0.1, Rate: 1, MaxPlaybacks: 4})
	if len(a.voices) != 4 {
		t.Fatalf("voices after lowering the limit = %d, want 4", len(a.voices))
	}
	a.play(2, &driver.AudioRequest{Volume: 1, Rate: 1, Playback: 901})
	a.stop(1)
	if len(a.voices) != 1 || a.voices[0].sound != 2 {
		t.Fatal("stopping one sound interrupted a different sound")
	}
	audioWait(t, "natural voice completion", func() bool { return len(a.voices) == 0 })
	if _, err := await(a.output.Call("close")); err != nil {
		t.Fatal(err)
	}
	a.play(1, &driver.AudioRequest{Volume: 1, Rate: 1, Playback: 902})
	audioWait(t, "refused output resume", func() bool {
		e := reports[1]
		return e.Phase == driver.AudioPlaybackEnded && e.Playback == 902 && len(a.voices) == 0
	})
	a.unload(2)
	if a.sounds[2] != nil {
		t.Fatal("unload left a decoded sound")
	}
}

// TestWebAudioPlaysLouderAboveUnity plays one sound at volume 1 and at 1.3 together and checks, from what each voice renders, that the louder one peaks 1.3 times as high: a GainNode amplifies past 1.
func TestWebAudioPlaysLouderAboveUnity(t *testing.T) {
	doc := js.Global().Get("document")
	loaded := false
	a := newWebAudio(doc, func(e driver.Event) { loaded = loaded || e.Data.(*driver.AudioEvent).Phase == driver.AudioLoaded }, false)
	defer a.close()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioLoad, Source: driver.ImageSource{Data: audioWAV(2 * time.Second)},
		MaxBytes: driver.MaxSoundBytes, MaxDuration: driver.MaxSoundDuration})
	audioWait(t, "sound load", func() bool { return loaded })
	var analysers []js.Value
	pressAudio(t, doc, a, func() {
		for _, volume := range []float32{1, 1.3} {
			a.play(1, &driver.AudioRequest{Volume: volume, Rate: 1})
			if len(a.voices) == 0 {
				return
			}
			analyser := a.output.Call("createAnalyser")
			analyser.Set("fftSize", 2048)
			a.voices[len(a.voices)-1].gain.Call("connect", analyser)
			analysers = append(analysers, analyser)
		}
	})
	if len(analysers) != 2 {
		t.Fatal("the trusted gesture played no sound")
	}
	defer a.stop(1)
	// peaks are the voices' highest samples over the reads so far; each read holds 2048 frames, several periods of the 440 Hz tone, so its highest sample is the tone's amplitude times the voice's gain.
	peaks := make([]float64, len(analysers))
	samples := js.Global().Get("Float32Array").New(2048)
	read := func() {
		for i, analyser := range analysers {
			analyser.Call("getFloatTimeDomainData", samples)
			for j := range samples.Length() {
				peaks[i] = max(peaks[i], math.Abs(samples.Index(j).Float()))
			}
		}
	}
	audioWait(t, "both voices to render", func() bool { read(); return peaks[0] > 0.1 && peaks[1] > 0.1 })
	for until := time.Now().Add(200 * time.Millisecond); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		read()
	}
	t.Logf("peaks at volume 1 %.4f and 1.3 %.4f", peaks[0], peaks[1])
	if ratio := peaks[1] / peaks[0]; math.Abs(ratio-1.3) > 0.02 {
		t.Fatalf("the voice at volume 1.3 peaked %.3f times as high as at 1, want 1.3", ratio)
	}
}

// onsetTap posts the context frame of every sample above the threshold that follows at least options.silence quiet frames; a tone's zero crossings are much shorter. An unconnected input renders no channels and counts as one quiet render quantum.
const onsetTap = `registerProcessor("nsgo-onset-tap", class extends AudioWorkletProcessor {
	constructor(options) {
		super();
		this.silence = options.processorOptions.silence;
		this.quiet = 0;
	}
	process(inputs, outputs) {
		const samples = inputs[0][0];
		if (!samples) {
			this.quiet += outputs[0][0]?.length ?? 128;
			return true;
		}
		for (let i = 0; i < samples.length; i++) {
			if (Math.abs(samples[i]) < 0.01) {
				this.quiet++;
				continue;
			}
			if (this.quiet > this.silence) this.port.postMessage(currentFrame + i);
			this.quiet = 0;
		}
		return true;
	}
});`

// TestWebAudioSchedulesStarts measures two voices scheduled 500 ms apart, in different turns, in the samples the output context renders.
func TestWebAudioSchedulesStarts(t *testing.T) {
	doc := js.Global().Get("document")
	reports := map[uint32]driver.AudioEvent{}
	a := newWebAudio(doc, func(e driver.Event) { reports[e.Count] = *e.Data.(*driver.AudioEvent) }, false)
	defer a.close()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioReadLatency})
	if e, ok := reports[1]; !ok || e.Phase != driver.AudioLatency || e.Latency != 0 {
		t.Fatalf("latency without an output: %+v", e)
	}
	a.handle(2, &driver.AudioRequest{Command: driver.AudioLoad, Source: driver.ImageSource{Data: audioWAV(100 * time.Millisecond)},
		MaxBytes: driver.MaxSoundBytes, MaxDuration: driver.MaxSoundDuration})
	audioWait(t, "sound load", func() bool { _, ok := reports[2]; return ok })
	if e := reports[2]; e.Phase != driver.AudioLoaded {
		t.Fatalf("sound load: %+v", e)
	}
	pressAudio(t, doc, a, a.resumeOutput)
	if !a.output.Truthy() {
		t.Fatal("the gesture did not open the output")
	}
	audioWait(t, "a running output", func() bool { return a.output.Get("state").String() == "running" })
	a.handle(3, &driver.AudioRequest{Command: driver.AudioReadLatency})
	if e := reports[3]; e.Phase != driver.AudioLatency || e.Latency < 0 {
		t.Fatalf("latency of the running output: %+v", e)
	}
	t.Logf("output latency %v", reports[3].Latency)
	worklet := a.output.Get("audioWorklet")
	if !worklet.Truthy() {
		t.Skip("the browser has no AudioWorklet to record its output")
	}
	// The tap finds onsets on the audio thread and reports them as frames of the context's own timeline, where source.start is sample accurate. A ScriptProcessorNode's playbackTime is read on the main thread when its event runs, so a busy main thread shifts it by whole render quanta (Chromium's ScriptProcessorHandler::FireProcessEvent), and it may drop a buffer altogether.
	module := js.Global().Get("Blob").New([]any{onsetTap}, map[string]any{"type": "text/javascript"})
	moduleURL := js.Global().Get("URL").Call("createObjectURL", module)
	defer js.Global().Get("URL").Call("revokeObjectURL", moduleURL)
	if _, err := await(worklet.Call("addModule", moduleURL)); err != nil {
		t.Fatalf("load the onset tap: %v", err)
	}
	rate := a.output.Get("sampleRate").Float()
	tap := js.Global().Get("AudioWorkletNode").New(a.output, "nsgo-onset-tap", map[string]any{"processorOptions": map[string]any{"silence": int(rate / 50)}})
	tap.Call("connect", a.output.Get("destination"))
	defer tap.Call("disconnect")
	var onsets []float64
	report := js.FuncOf(func(_ js.Value, args []js.Value) any {
		onsets = append(onsets, args[0].Get("data").Float()/rate)
		return nil
	})
	defer report.Release()
	tap.Get("port").Set("onmessage", report)
	defer tap.Get("port").Set("onmessage", js.Null())
	// starts schedules two voices 500 ms apart, the second in a later turn after between, and measures their spacing in the output.
	starts := func(what string, before, between func()) {
		t.Helper()
		from := len(onsets)
		before()
		first := time.Now().Add(600 * time.Millisecond)
		a.play(2, &driver.AudioRequest{Volume: 1, Rate: 1, StartAt: first})
		a.voices[len(a.voices)-1].gain.Call("connect", tap)
		between()
		a.play(2, &driver.AudioRequest{Volume: 1, Rate: 1, StartAt: first.Add(500 * time.Millisecond)})
		a.voices[len(a.voices)-1].gain.Call("connect", tap)
		audioWait(t, what, func() bool { return len(onsets) >= from+2 })
		if gap := onsets[from+1] - onsets[from]; math.Abs(gap-0.5) > 0.001 {
			t.Fatalf("%s %.4fs apart in the output, want 0.5s within 1ms", what, gap)
		}
	}
	currentTime := func() float64 { return a.output.Get("currentTime").Float() }
	// The second voice is scheduled after the context's clock moved on. Chrome may not have rendered when the first is, as it starts rendering once a source plays, while the context already reports running.
	starts("scheduled starts", func() {}, func() { time.Sleep(70 * time.Millisecond) })
	// The first voice is scheduled on a suspended clock that then stays stopped for over 150 ms, past the 100 ms the anchor lets currentTime fall behind: both starts still land on the Go clock once it runs. Playing resumes the output, which would end the stop: a resume of the context's own that does nothing holds it. Suspending again right after that resume instead leaves Chrome's context reporting running, now and then, while its clock stands still.
	hold := js.FuncOf(func(js.Value, []js.Value) any { return js.Global().Get("Promise").Call("resolve") })
	defer hold.Release()
	starts("starts scheduled on a stopped clock", func() {
		if _, err := await(a.output.Call("suspend")); err != nil {
			t.Fatalf("suspend the output: %v", err)
		}
		a.output.Set("resume", hold)
	}, func() {
		a.output.Delete("resume")
		stopped := currentTime()
		time.Sleep(150 * time.Millisecond)
		if _, err := await(a.output.Call("resume")); err != nil {
			t.Fatalf("resume the output: %v", err)
		}
		audioWait(t, "the clock to run again", func() bool { return currentTime() > stopped })
	})
}

func TestWebAudioPlayer(t *testing.T) {
	doc := js.Global().Get("document")
	var reports []driver.AudioEvent
	a := newWebAudio(doc, func(e driver.Event) { reports = append(reports, *e.Data.(*driver.AudioEvent)) }, false)
	defer a.close()
	send := func(command driver.AudioCommand) {
		a.handle(1, &driver.AudioRequest{Command: command})
	}
	wait := func(phase driver.AudioPhase, check func(e driver.AudioEvent) bool) driver.AudioEvent {
		t.Helper()
		var last driver.AudioEvent
		audioWait(t, "player report", func() bool {
			for _, r := range reports {
				if r.Phase == phase && (check == nil || check(r)) {
					last = r
					return true
				}
			}
			return false
		})
		return last
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: 1,
		ProgressInterval: 20 * time.Millisecond, Source: driver.ImageSource{Data: audioWAV(700 * time.Millisecond)}})
	p := a.players[1]
	if p.el.Truthy() || a.output.Truthy() {
		t.Fatal("opening a player before preload created an output")
	}
	send(driver.AudioPreload)
	if e := wait(driver.AudioOpened, nil); e.Duration != 700*time.Millisecond {
		t.Fatalf("unexpected preload report: %+v", e)
	}
	send(driver.AudioResume)
	if e := wait(driver.AudioFailure, nil); e.Error != driver.AudioNotAllowed {
		t.Fatalf("play before activation: %+v", e)
	}
	reports = nil
	pressAudio(t, doc, a, func() { send(driver.AudioResume) })
	wait(driver.AudioPlaying, nil)
	send(driver.AudioPause)
	wait(driver.AudioPaused, nil)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioSeek, Position: 350 * time.Millisecond})
	wait(driver.AudioProgress, func(e driver.AudioEvent) bool { return e.Position == 350*time.Millisecond && e.Seeks == 1 })
	a.handle(1, &driver.AudioRequest{Command: driver.AudioSet, Volume: 0.25, Rate: 2, Loop: true})
	reports = nil
	send(driver.AudioResume)
	wait(driver.AudioPlaying, nil)
	wait(driver.AudioProgress, func(e driver.AudioEvent) bool { return e.Laps > 0 })
	for _, e := range reports {
		if e.Phase == driver.AudioEnded {
			t.Fatal("a looping player emitted an end event")
		}
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioSet, Volume: 0.4, Rate: 2})
	wait(driver.AudioEnded, nil)
	reports = nil
	send(driver.AudioResume)
	wait(driver.AudioPlaying, nil)
	wait(driver.AudioProgress, func(e driver.AudioEvent) bool { return e.Position < 350*time.Millisecond })
	send(driver.AudioClose)
	if p.el.Truthy() || p.node.Truthy() || p.track.Truthy() || p.timer.Truthy() || p.objectURL != "" {
		t.Fatal("closing left player resources")
	}

	// A loop with a start plays its intro once and then repeats from LoopStart, never ending.
	const loopStart = 400 * time.Millisecond
	reports = nil
	a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 0.25, Rate: 1, Loop: true, LoopStart: loopStart,
		ProgressInterval: 20 * time.Millisecond, Source: driver.ImageSource{Data: audioWAV(700 * time.Millisecond)}})
	p = a.players[1]
	send(driver.AudioPreload)
	if e := wait(driver.AudioOpened, nil); e.Duration != 700*time.Millisecond {
		t.Fatalf("unexpected decoded duration: %+v", e)
	}
	if p.el.Truthy() || !p.track.Truthy() {
		t.Fatal("a looping player streamed its track instead of decoding it")
	}
	pressAudio(t, doc, a, func() { send(driver.AudioResume) })
	wait(driver.AudioPlaying, nil)
	wait(driver.AudioProgress, func(e driver.AudioEvent) bool { return e.Laps == 1 })
	wait(driver.AudioProgress, func(e driver.AudioEvent) bool { return e.Laps == 2 })
	lapped := false
	for _, e := range reports {
		if e.Phase == driver.AudioEnded {
			t.Fatal("a player looping from its start emitted an end event")
		}
		if e.Phase == driver.AudioProgress && e.Laps > 0 {
			lapped = true
		}
		if lapped && e.Phase == driver.AudioProgress && e.Position < loopStart-50*time.Millisecond {
			t.Fatalf("a repeat went back into the intro: %+v", e)
		}
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioSet, Volume: 0.25, Rate: 1})
	wait(driver.AudioEnded, nil)
	send(driver.AudioClose)

	// A track longer than a gapless loop decodes streams through the element, whose own loop repeats it.
	reports = nil
	a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: 1, Loop: true,
		Source: driver.ImageSource{Data: audioWAV(driver.MaxGaplessLoopDuration + time.Second)}})
	p = a.players[1]
	send(driver.AudioPreload)
	if e := wait(driver.AudioOpened, nil); e.Duration <= driver.MaxGaplessLoopDuration {
		t.Fatalf("unexpected long track: %+v", e)
	}
	if !p.noTrack || p.track.Truthy() || !p.el.Get("loop").Bool() {
		t.Fatal("a track too long to decode did not loop through the element")
	}
	send(driver.AudioClose)

	for _, data := range [][]byte{aacTone, mp3Tone, []byte("not audio")} {
		reports = nil
		a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: 1, Source: driver.ImageSource{Data: data}})
		send(driver.AudioPreload)
		if driver.AudioType(data) == "application/octet-stream" {
			if e := wait(driver.AudioFailure, nil); e.Error != driver.AudioDecode {
				t.Fatalf("undecodable player media: %+v", e)
			}
		} else if e := wait(driver.AudioOpened, nil); e.Duration < 550*time.Millisecond || e.Duration > 700*time.Millisecond {
			t.Fatalf("unexpected encoded player duration: %+v", e)
		}
		send(driver.AudioClose)
	}
}

// TestWebAudioPlayerHandsOverToTrack turns a player's loop on after its element started: on one still loading, the loop decodes the track once the metadata loads; on one playing, the element plays on and the decoded track takes over at its end.
func TestWebAudioPlayerHandsOverToTrack(t *testing.T) {
	doc := js.Global().Get("document")
	var reports []driver.AudioEvent
	a := newWebAudio(doc, func(e driver.Event) { reports = append(reports, *e.Data.(*driver.AudioEvent)) }, false)
	defer a.close()
	const loopStart = 400 * time.Millisecond
	open := func() *webAudioPlayer {
		reports = nil
		a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: 1, LoopStart: loopStart,
			ProgressInterval: 20 * time.Millisecond, Source: driver.ImageSource{Data: audioWAV(700 * time.Millisecond)}})
		return a.players[1]
	}
	loop := &driver.AudioRequest{Command: driver.AudioSet, Volume: 1, Rate: 1, Loop: true}

	p := open()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPreload})
	if p.loaded {
		t.Fatal("the element loaded before the test could turn the loop on")
	}
	a.handle(1, loop)
	audioWait(t, "the track decoded once the element loaded", func() bool { return p.track.Truthy() })
	a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})

	p = open()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPreload})
	audioWait(t, "the element to load", func() bool { return p.loaded })
	pressAudio(t, doc, a, func() { a.handle(1, &driver.AudioRequest{Command: driver.AudioResume}) })
	audioWait(t, "the element to play", func() bool { return p.playing })
	a.handle(1, loop)
	audioWait(t, "the decoded track", func() bool { return p.track.Truthy() })
	if !p.el.Truthy() || p.node.Truthy() {
		t.Fatal("the decoded track took over before the element's end")
	}
	audioWait(t, "two repeats", func() bool { return len(reports) > 0 && reports[len(reports)-1].Laps >= 2 })
	if p.el.Truthy() || !p.node.Truthy() {
		t.Fatal("the decoded track did not take over the loop")
	}
	if want := mediaTime(p.track.Get("duration")); p.duration != want {
		t.Fatalf("the player kept the element's duration %v, want the track's %v", p.duration, want)
	}
	lapped := false
	for _, e := range reports {
		if e.Phase == driver.AudioEnded || e.Phase == driver.AudioFailure {
			t.Fatalf("the handover reported %+v", e)
		}
		if e.Phase == driver.AudioProgress && e.Laps > 0 {
			lapped = true
		}
		if lapped && e.Phase == driver.AudioProgress && e.Position < loopStart-50*time.Millisecond {
			t.Fatalf("a repeat after the handover went back into the intro: %+v", e)
		}
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})
}

func TestWebAudioThroughApp(t *testing.T) {
	doc := js.Global().Get("document")
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-audio-test")
	setStyle(mount, map[string]string{"width": "200px", "height": "200px"})
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")

	var sound *core.Sound
	var playback *core.Playback
	var scope *core.Scope
	var loadErr, playErr error
	var loadedPlayer, played bool
	s := open(func(cx *core.Scope) core.Node {
		scope = cx
		wav := audioWAV(2 * time.Second)
		cx.LoadSound(core.AudioSource{Data: wav}, func(loaded *core.Sound, err error) {
			sound, loadErr = loaded, err
		})
		player := cx.NewAudioPlayer(core.AudioSource{Data: wav}, core.AudioPlayerOptions{
			OnLoad: func(time.Duration) { loadedPlayer = true },
		})
		player.Preload()
		return core.View{
			Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)},
			OnPress: func(core.PressEvent) {
				if sound != nil {
					first := sound.Play(core.SoundVoice{Muted: true})
					playback = sound.Play(core.SoundVoice{Muted: true})
					// 2.52 is a cue 16 semitones up, past the players' 0.5 to 2.
					playback.SetRate(2.52)
					first.Stop()
				}
				player.Play(func(err error) { played, playErr = true, err })
			},
		}
	}, Options{Mount: "#nsgo-audio-test"}, nil)
	defer s.engine.Close()
	audioWait(t, "the app's sound and player to load", func() bool { return sound != nil && loadedPlayer || loadErr != nil })
	if loadErr != nil || !s.env.Audio || s.audio.output.Truthy() {
		t.Fatalf("preload through the app: availability %t, error %v", s.env.Audio, loadErr)
	}
	host := &testSurface{s: s}
	if err := host.Press(driver.Point{X: 20, Y: 20}, 0, driver.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	audioWait(t, "the app's audio to start", func() bool { return len(s.audio.voices) == 1 && played })
	if playErr != nil {
		t.Fatal(playErr)
	}
	if playback == nil || playback.Ended() {
		t.Fatal("the app's independent sound playback did not stay active")
	}
	voice := s.audio.voices[0]
	if voice.gain.Get("gain").Get("value").Float() != 0 || voice.source.Get("playbackRate").Get("value").Float() != float64(float32(2.52)) {
		t.Fatal("the muted playback did not keep its live rate")
	}
	scope.Post(func() {
		// 1.3, a cue boosted over the others, passes unity gain.
		playback.SetVolume(1.3)
		playback.SetRate(1)
	})
	audioWait(t, "live playback controls", func() bool {
		return voice.gain.Get("gain").Get("value").Float() == float64(float32(1.3)) && voice.source.Get("playbackRate").Get("value").Float() == 1
	})
	audioWait(t, "the app's playback completion", playback.Ended)
	if len(s.audio.voices) != 0 {
		t.Fatal("a completed playback kept its audio nodes")
	}
	a := s.audio
	js.Global().Call("dispatchEvent", js.Global().Get("PageTransitionEvent").New("pagehide"))
	if s.audio != nil || a.output.Truthy() || len(a.sounds) != 0 || len(a.voices) != 0 || len(a.players) != 0 {
		t.Fatal("leaving the page kept audio resources")
	}
}

// wavLevel is a stretch of a levelWAV: a level from -1 to 1 held for d.
type wavLevel struct {
	d     time.Duration
	level float64
}

// levelWAV is 16-bit mono PCM at rate holding each level in turn.
func levelWAV(rate int, levels ...wavLevel) []byte {
	n := 0
	for _, l := range levels {
		n += int(l.d.Seconds() * float64(rate))
	}
	data := make([]byte, 44+2*n)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], uint32(rate))
	binary.LittleEndian.PutUint32(data[28:], uint32(2*rate))
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(2*n))
	at := 44
	for _, l := range levels {
		for range int(l.d.Seconds() * float64(rate)) {
			binary.LittleEndian.PutUint16(data[at:], uint16(int16(l.level*32767)))
			at += 2
		}
	}
	return data
}

// TestWebAudioPlayerLoopsWithoutGap records a looping player's output: a 300 ms intro at one level, then a 300 ms body at another that repeats from the loop start, with no silence at the repeats and no intro after the first pass.
func TestWebAudioPlayerLoopsWithoutGap(t *testing.T) {
	doc := js.Global().Get("document")
	var reports []driver.AudioEvent
	a := newWebAudio(doc, func(e driver.Event) { reports = append(reports, *e.Data.(*driver.AudioEvent)) }, false)
	defer a.close()
	const loopStart = 300 * time.Millisecond
	track := levelWAV(48000, wavLevel{loopStart, 0.5}, wavLevel{300 * time.Millisecond, 0.25})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: 1, Loop: true, LoopStart: loopStart,
		ProgressInterval: 20 * time.Millisecond, Source: driver.ImageSource{Data: track}})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPreload})
	audioWait(t, "the decoded track", func() bool { return a.players[1].track.Truthy() })
	p := a.players[1]
	pressAudio(t, doc, a, func() { a.handle(1, &driver.AudioRequest{Command: driver.AudioResume}) })
	if !p.node.Truthy() {
		t.Fatal("the looping player did not play its decoded track")
	}
	if a.output.Get("createScriptProcessor").Type() != js.TypeFunction {
		t.Skip("the browser has no ScriptProcessorNode to record its output")
	}
	const block = 1024
	tap := a.output.Call("createScriptProcessor", block, 1, 1)
	tap.Call("connect", a.output.Get("destination"))
	defer tap.Call("disconnect")
	rate := a.output.Get("sampleRate").Float()
	// Each run is a stretch of contiguous blocks: a block the page did not process in time starts a new one.
	var runs [][]float32
	next := -1.0
	var data []byte
	process := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		at := e.Get("playbackTime").Float()
		samples := e.Get("inputBuffer").Call("getChannelData", 0)
		bytes := js.Global().Get("Uint8Array").New(samples.Get("buffer"), samples.Get("byteOffset"), samples.Get("byteLength"))
		data = slices.Grow(data[:0], bytes.Length())[:bytes.Length()]
		js.CopyBytesToGo(data, bytes)
		if len(runs) == 0 || math.Abs(at-next) > 0.5/rate {
			runs = append(runs, nil)
		}
		next = at + block/rate
		for i := 0; i+4 <= len(data); i += 4 {
			runs[len(runs)-1] = append(runs[len(runs)-1], math.Float32frombits(binary.LittleEndian.Uint32(data[i:])))
		}
		return nil
	})
	defer process.Release()
	tap.Set("onaudioprocess", process)
	p.gain.Call("connect", tap)
	audioWait(t, "four repeats", func() bool {
		return len(reports) > 0 && reports[len(reports)-1].Laps >= 4
	})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPause})
	tap.Set("onaudioprocess", js.Null())

	// The longest silence between the first and the last sound of a run, and whether the intro's level came back after the body's.
	var longest, recorded int
	introAgain := false
	for _, run := range runs {
		first, last := -1, -1
		for i, v := range run {
			if math.Abs(float64(v)) > 0.05 {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		if first < 0 {
			continue
		}
		recorded += last - first
		quiet, body := 0, 0
		for _, v := range run[first : last+1] {
			level := math.Abs(float64(v))
			switch {
			case level <= 0.05:
				quiet++
				longest = max(longest, quiet)
				continue
			case level < 0.35:
				body++
			case body > int(rate/100):
				// 10 ms of the body went by, so this is the intro again.
				introAgain = true
			}
			quiet = 0
		}
	}
	t.Logf("recorded %.0f ms of the loop, longest silence %.2f ms", float64(recorded)/rate*1000, float64(longest)/rate*1000)
	if float64(recorded) < 0.9*rate {
		t.Fatalf("recorded %d samples of the loop, want at least 0.9 s", recorded)
	}
	if gap := float64(longest) / rate; gap >= 0.005 {
		t.Fatalf("the loop fell silent for %.2f ms, want under 5 ms", gap*1000)
	}
	if introAgain {
		t.Fatal("a repeat played the intro again instead of starting at the loop start")
	}
}

// TestWebAudioPlayerLoopKeepsPitch plays a looping player at a rate other than 1 through the element, whose playbackRate keeps the pitch where a buffer source node's shifts it, and hands it back to the decoded track at rate 1.
func TestWebAudioPlayerLoopKeepsPitch(t *testing.T) {
	doc := js.Global().Get("document")
	var reports []driver.AudioEvent
	a := newWebAudio(doc, func(e driver.Event) { reports = append(reports, *e.Data.(*driver.AudioEvent)) }, false)
	defer a.close()
	set := func(rate float32) {
		a.handle(1, &driver.AudioRequest{Command: driver.AudioSet, Volume: 1, Rate: rate, Loop: true})
	}
	open := func(rate float32) *webAudioPlayer {
		reports = nil
		a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: rate, Loop: true,
			ProgressInterval: 20 * time.Millisecond, Source: driver.ImageSource{Data: audioWAV(400 * time.Millisecond)}})
		return a.players[1]
	}
	keepsPitch := func(p *webAudioPlayer, rate float64) {
		t.Helper()
		if p.node.Truthy() || !p.el.Truthy() {
			t.Fatalf("a looping player at %v played from a buffer source node, which shifts the pitch", rate)
		}
		if got := p.el.Get("playbackRate").Float(); math.Abs(got-rate) > 1e-6 {
			t.Fatalf("the element plays at %v, want %v", got, rate)
		}
		if p.el.Get("preservesPitch").Type() == js.TypeBoolean && !p.el.Get("preservesPitch").Bool() {
			t.Fatal("the element does not keep the pitch")
		}
	}

	// A player opened at 1.5 plays through the element though its track decoded.
	p := open(1.5)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPreload})
	audioWait(t, "the decoded track", func() bool { return p.track.Truthy() })
	pressAudio(t, doc, a, func() { a.handle(1, &driver.AudioRequest{Command: driver.AudioResume}) })
	audioWait(t, "the element to play", func() bool { return p.playing })
	keepsPitch(p, 1.5)
	// Back at 1 the decoded track takes over at the element's end.
	set(1)
	audioWait(t, "the decoded track to take over", func() bool { return p.node.Truthy() })
	if p.el.Truthy() {
		t.Fatal("the element kept playing beside the decoded track")
	}
	// Away from 1 again, the element takes over from the node's position.
	set(0.75)
	if p.node.Truthy() || !p.el.Truthy() {
		t.Fatal("the node kept playing at 0.75")
	}
	audioWait(t, "the element to play again", func() bool { return p.playing })
	keepsPitch(p, 0.75)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPause})
	for _, e := range reports {
		if e.Phase == driver.AudioEnded || e.Phase == driver.AudioFailure {
			t.Fatalf("changing the rate reported %+v", e)
		}
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})

	// A player paused on its track resumes at 1.5 through the element.
	p = open(1)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPreload})
	audioWait(t, "the decoded track", func() bool { return p.track.Truthy() && p.loaded })
	set(1.5)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioResume})
	audioWait(t, "the element to play", func() bool { return p.playing })
	keepsPitch(p, 1.5)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})
}

// TestWebAudioPlayerLoopsAtLoopEnd loops a track from 0 to a LoopEnd before its end, as music an encoder padded loops at its musical end: the decoded track's node repeats at LoopEnd, as does the element at a rate other than 1, and a LoopEnd past the track loops at the track's end.
func TestWebAudioPlayerLoopsAtLoopEnd(t *testing.T) {
	doc := js.Global().Get("document")
	var reports []driver.AudioEvent
	a := newWebAudio(doc, func(e driver.Event) { reports = append(reports, *e.Data.(*driver.AudioEvent)) }, false)
	defer a.close()
	const loopEnd = 250 * time.Millisecond
	open := func(rate float32, end time.Duration) *webAudioPlayer {
		reports = nil
		a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: rate, Loop: true, LoopEnd: end,
			ProgressInterval: 20 * time.Millisecond, Source: driver.ImageSource{Data: audioWAV(400 * time.Millisecond)}})
		p := a.players[1]
		a.handle(1, &driver.AudioRequest{Command: driver.AudioPreload})
		audioWait(t, "the decoded track", func() bool { return p.track.Truthy() && p.loaded })
		return p
	}
	// repeats plays two passes and checks that none went past the loop end by more than within, nor ended.
	repeats := func(what string, within time.Duration) {
		t.Helper()
		audioWait(t, what+" to repeat twice", func() bool {
			return len(reports) > 0 && reports[len(reports)-1].Laps >= 2
		})
		a.handle(1, &driver.AudioRequest{Command: driver.AudioPause})
		for _, e := range reports {
			if e.Phase == driver.AudioEnded || e.Phase == driver.AudioFailure {
				t.Fatalf("%s reported %+v", what, e)
			}
			if e.Phase == driver.AudioProgress && e.Position > loopEnd+within {
				t.Fatalf("%s played on to %s, past its loop end %s", what, e.Position, loopEnd)
			}
		}
		a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})
	}

	p := open(1, loopEnd)
	pressAudio(t, doc, a, func() { a.handle(1, &driver.AudioRequest{Command: driver.AudioResume}) })
	if !p.node.Truthy() {
		t.Fatal("the looping player did not play its decoded track")
	}
	if got := p.node.Get("loopEnd").Float(); math.Abs(got-loopEnd.Seconds()) > 1e-6 {
		t.Fatalf("the node loops at %v s, want the loop end %v s", got, loopEnd.Seconds())
	}
	if got := p.node.Get("loopStart").Float(); got != 0 {
		t.Fatalf("the node loops from %v s, want 0", got)
	}
	repeats("the node", 0)

	// The element keeps the pitch at 1.5, and its own loop knows only the track's end.
	p = open(1.5, loopEnd)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioResume})
	audioWait(t, "the element to play", func() bool { return p.playing })
	if p.node.Truthy() || !p.el.Truthy() || p.el.Get("loop").Bool() {
		t.Fatal("the element plays the loop with its own loop, which repeats at the track's end")
	}
	repeats("the element", 50*time.Millisecond)

	p = open(1, 2*time.Second)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioResume})
	audioWait(t, "the node to play", func() bool { return p.node.Truthy() })
	if got, want := p.node.Get("loopEnd").Float(), p.track.Get("duration").Float(); got != want {
		t.Fatalf("a loop end past the track loops at %v s, want the track's end %v s", got, want)
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})

	// A loop that plays from past its loop end starts over at the loop start as a lap, else core would drop the position going back.
	p = open(1, loopEnd)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioSeek, Position: 300 * time.Millisecond})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioResume})
	audioWait(t, "the node to play from the loop start", func() bool { return p.node.Truthy() && p.position < loopEnd })
	if p.laps == 0 {
		t.Fatalf("the loop went back from 300ms to %s without counting a lap", p.position)
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})
}

// TestWebAudioPlayerTrackLengthTimesOut loops a track whose metadata does not load in time through the element instead of waiting for it.
func TestWebAudioPlayerTrackLengthTimesOut(t *testing.T) {
	defer func(wait time.Duration) { trackLengthWait = wait }(trackLengthWait)
	trackLengthWait = time.Nanosecond
	doc := js.Global().Get("document")
	var reports []driver.AudioEvent
	a := newWebAudio(doc, func(e driver.Event) { reports = append(reports, *e.Data.(*driver.AudioEvent)) }, false)
	defer a.close()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: 1, Loop: true,
		Source: driver.ImageSource{Data: audioWAV(400 * time.Millisecond)}})
	p := a.players[1]
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPreload})
	audioWait(t, "the element to load", func() bool { return p.loaded })
	if !p.noTrack || p.track.Truthy() || p.decode != nil || !p.el.Truthy() {
		t.Fatal("a track whose length did not load in time did not loop through the element")
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioClose})
}

func TestWebAudioPlaybackPauseResumeAndMono(t *testing.T) {
	doc := js.Global().Get("document")
	ended := map[uint32]bool{}
	loaded := false
	a := newWebAudio(doc, func(e driver.Event) {
		ev := *e.Data.(*driver.AudioEvent)
		if ev.Phase == driver.AudioLoaded {
			loaded = true
		}
		if ev.Phase == driver.AudioPlaybackEnded {
			ended[ev.Playback] = true
		}
	}, false)
	defer a.close()

	a.handle(1, &driver.AudioRequest{
		Command:     driver.AudioLoad,
		Source:      driver.ImageSource{Data: audioWAV(600 * time.Millisecond)},
		MaxBytes:    driver.MaxSoundBytes,
		MaxDuration: driver.MaxSoundDuration,
	})
	audioWait(t, "sound load", func() bool { return loaded })

	pressAudio(t, doc, a, func() {
		a.handle(0, &driver.AudioRequest{Command: driver.AudioSetMono, Mono: true})
		a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 1, Volume: 0.5, Rate: 1, Pan: -1})
	})
	if !a.master.Truthy() || a.master.Get("channelCount").Int() != 1 || a.master.Get("channelCountMode").String() != "explicit" {
		t.Fatalf("mono master node not configured: channelCount=%v mode=%v", a.master.Get("channelCount"), a.master.Get("channelCountMode"))
	}
	if len(a.voices) != 1 || (a.voices[0].panner.Truthy() && a.voices[0].panner.Get("pan").Get("value").Float() != 0) {
		t.Fatal("mono voice did not ignore pan")
	}

	time.Sleep(150 * time.Millisecond)
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: 1})
	if len(a.voices) != 1 || !a.voices[0].paused {
		t.Fatal("web voice did not pause")
	}
	// Hold paused past the 600ms duration; must not end.
	time.Sleep(700 * time.Millisecond)
	if ended[1] {
		t.Fatal("paused web voice ended while paused")
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackResume, Playback: 1})
	audioWait(t, "resumed web playback end", func() bool { return ended[1] })

	// Stop on a paused playback ends it.
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 2, Volume: 0.5, Rate: 1})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: 2})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackStop, Playback: 2})
	if !ended[2] {
		t.Fatal("stopping paused web voice did not end it")
	}

	// Eviction prefers playing voices over paused voices.
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 3, Volume: 0.5, Rate: 1, MaxPlaybacks: 2})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: 3})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 4, Volume: 0.5, Rate: 1, MaxPlaybacks: 2})
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 5, Volume: 0.5, Rate: 1, MaxPlaybacks: 2})
	if ended[3] || !ended[4] {
		t.Fatalf("eviction: paused 3 ended=%v, playing 4 ended=%v", ended[3], ended[4])
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioStop})
}

func TestWebAudioAllowedAfterTrustedClickAndInterruption(t *testing.T) {
	doc := js.Global().Get("document")
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-audio-allowed-test")
	setStyle(mount, map[string]string{"width": "200px", "height": "200px"})
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")

	var (
		scope       *core.Scope
		allowedRuns int
		allowedLog  []bool
	)
	s := open(func(cx *core.Scope) core.Node {
		scope = cx
		cx.Effect(func() {
			allowedLog = append(allowedLog, cx.AudioAllowed())
		})
		cx.OnAudioAllowed(func() {
			allowedRuns++
		})
		return core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}
	}, Options{Mount: "#nsgo-audio-allowed-test"}, nil)
	defer s.engine.Close()

	host := &testSurface{s: s}
	host.Sync()
	var allowedNow bool
	scope.Post(func() { allowedNow = scope.AudioAllowed() })
	host.Sync()
	if allowedNow || allowedRuns != 0 {
		t.Fatalf("before gesture: allowed=%v runs=%d, want false and 0", allowedNow, allowedRuns)
	}

	// An untrusted synthetic click must not unlock audio.
	mount.Call("click")
	host.Sync()
	scope.Post(func() { allowedNow = scope.AudioAllowed() })
	host.Sync()
	if allowedNow || allowedRuns != 0 {
		t.Fatalf("untrusted click unlocked audio: allowed=%v runs=%d", allowedNow, allowedRuns)
	}

	// A synthesized trusted click unlocks audio and runs OnAllowed exactly once.
	if err := host.Press(driver.Point{X: 20, Y: 20}, 0, driver.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	audioWait(t, "audio allowed after trusted click", func() bool {
		host.Sync()
		return allowedRuns == 1
	})
	scope.Post(func() { allowedNow = scope.AudioAllowed() })
	host.Sync()
	if !allowedNow || allowedRuns != 1 {
		t.Fatalf("after first trusted click: allowed=%v runs=%d, want true and 1", allowedNow, allowedRuns)
	}

	// A second trusted click must not run OnAllowed again.
	if err := host.Press(driver.Point{X: 20, Y: 20}, 0, driver.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	host.Sync()
	if allowedRuns != 1 {
		t.Fatalf("after second trusted click: runs=%d, want 1", allowedRuns)
	}
	if want := []bool{false, true}; !slices.Equal(allowedLog, want) {
		t.Fatalf("allowedLog = %v, want %v", allowedLog, want)
	}

	// AudioContext statechange to "interrupted" pauses playing players as system and reports Began/Ended.
	var events []driver.AudioEvent
	a := newWebAudio(doc, func(e driver.Event) { events = append(events, *e.Data.(*driver.AudioEvent)) }, true)
	defer a.close()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioOpen, Volume: 1, Rate: 1,
		Source: driver.ImageSource{Data: audioWAV(time.Second)}})
	a.players[1].playing = true
	a.players[1].wanted = true
	a.handleOutputState("interrupted")
	a.handleOutputState("running")
	var gotPaused driver.AudioPauseReason
	var interruptions []driver.AudioInterruption
	for _, ev := range events {
		switch ev.Phase {
		case driver.AudioPaused:
			gotPaused = ev.PauseReason
		case driver.AudioInterrupted:
			interruptions = append(interruptions, ev.Interruption)
		}
	}
	if gotPaused != driver.AudioPauseSystem {
		t.Fatalf("interrupted player pause reason = %v, want system", gotPaused)
	}
	wantInt := []driver.AudioInterruption{
		{Kind: driver.AudioInterruptionBegan},
		{Kind: driver.AudioInterruptionEnded, ShouldResume: true},
	}
	if !slices.Equal(interruptions, wantInt) {
		t.Fatalf("interruptions = %+v, want %+v", interruptions, wantInt)
	}
}

// TestWebAudioSoundLoopsARegion renders a looping voice's buffer source offline: a 100 ms intro at one level, a 200 ms body at another and 100 ms of silence after it, the padding an encoder leaves, looped from 100 to 300 ms. The output plays the intro once, then the body over and over, with no silence at the repeats; a voice that pauses past its loop end resumes inside the region.
func TestWebAudioSoundLoopsARegion(t *testing.T) {
	const rate = 8000
	const loopStart, loopEnd = 100 * time.Millisecond, 300 * time.Millisecond
	offline := js.Global().Get("OfflineAudioContext").New(1, rate*12/10, rate) // 1.2 s, five passes
	buffer := offline.Call("createBuffer", 1, rate*4/10, rate)
	samples := js.Global().Get("Float32Array").New(rate * 4 / 10)
	for i := range rate * 4 / 10 {
		switch {
		case i < rate/10:
			samples.SetIndex(i, 0.5)
		case i < rate*3/10:
			samples.SetIndex(i, 0.25)
		}
	}
	buffer.Call("copyToChannel", samples, 0)
	voice := &webSoundVoice{buffer: buffer, loop: true, rate: 1}
	voice.loopStart, voice.loopEnd, _, _ = playRegion(buffer, &driver.AudioRequest{Loop: true, LoopStart: loopStart, LoopEnd: loopEnd})
	source := offline.Call("createBufferSource")
	voice.setSource(source)
	source.Call("connect", offline.Get("destination"))
	source.Call("start")
	rendered, err := await(offline.Call("startRendering"))
	if err != nil {
		t.Fatal(err)
	}
	out := rendered.Call("getChannelData", 0)
	silence, longest, introAgain := 0, 0, false
	for i := range out.Length() {
		level := math.Abs(out.Index(i).Float())
		switch {
		case level < 0.05:
			silence++
			longest = max(longest, silence)
			continue
		case level > 0.35 && i >= rate/10:
			introAgain = true
		}
		silence = 0
	}
	if gap := time.Duration(longest) * time.Second / rate; gap >= 5*time.Millisecond {
		t.Fatalf("the loop fell silent for %v, want under 5 ms", gap)
	}
	if introAgain {
		t.Fatal("a repeat played the intro again instead of starting at the loop start")
	}

	doc := js.Global().Get("document")
	loaded := false
	a := newWebAudio(doc, func(e driver.Event) { loaded = loaded || e.Data.(*driver.AudioEvent).Phase == driver.AudioLoaded }, false)
	defer a.close()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioLoad, Source: driver.ImageSource{Data: audioWAV(600 * time.Millisecond)},
		MaxBytes: driver.MaxSoundBytes, MaxDuration: driver.MaxSoundDuration})
	audioWait(t, "sound load", func() bool { return loaded })
	pressAudio(t, doc, a, func() {
		a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 1, Volume: 0.1, Rate: 1, Loop: true, LoopStart: loopStart, LoopEnd: loopEnd})
	})
	if len(a.voices) != 1 {
		t.Fatal("the looping voice did not play")
	}
	v := a.voices[0]
	audioWait(t, "the voice to play past its loop end", func() bool { return a.output.Get("currentTime").Float()-v.startedAt > 0.4 })
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: 1})
	if v.offset < loopStart.Seconds() || v.offset >= loopEnd.Seconds() {
		t.Fatalf("the voice paused %v s in, want inside its loop of %v to %v", v.offset, loopStart, loopEnd)
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackResume, Playback: 1})
	if got := v.source.Get("loopEnd").Float(); !v.source.Get("loop").Bool() || math.Abs(got-loopEnd.Seconds()) > 1e-9 ||
		math.Abs(v.source.Get("loopStart").Float()-loopStart.Seconds()) > 1e-9 {
		t.Fatalf("the resumed voice loops from %v to %v s", v.source.Get("loopStart"), got)
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioStop})
}

// TestWebAudioSoundFadesIn renders a sound of one level played with a 10 ms FadeIn in an offline context, whose frames start where the voice does, and checks that the output rises linearly from silence to that level over 10 ms and then holds it: once, looping a sound shorter than the fade, and paused and resumed halfway through it.
func TestWebAudioSoundFadesIn(t *testing.T) {
	const sampleRate, ramp = 48000, 480 // 10 ms
	for _, tc := range []struct {
		name   string
		length time.Duration
		loop   bool
		// pauseAt pauses the voice at this frame and resumes it at once, 0 for none; the offline context suspends at render quanta of 128 frames.
		pauseAt int
	}{
		{"once", time.Second, false, 0},
		{"looping a shorter sound", 4 * time.Millisecond, true, 0},
		{"paused halfway", time.Second, false, 256},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded := false
			a := newWebAudio(js.Global().Get("document"), func(e driver.Event) { loaded = loaded || e.Data.(*driver.AudioEvent).Phase == driver.AudioLoaded }, false)
			a.handle(1, &driver.AudioRequest{Command: driver.AudioLoad, Source: driver.ImageSource{Data: levelWAV(sampleRate, wavLevel{tc.length, 0.5})},
				MaxBytes: driver.MaxSoundBytes, MaxDuration: driver.MaxSoundDuration})
			audioWait(t, "sound load", func() bool { return loaded })
			offline := js.Global().Get("OfflineAudioContext")
			output := offline.New(2, 3*ramp, sampleRate)
			// An offline context resumes only once it renders, so the voice's resumeOutput finds it resumed rather than ending it as refused.
			resolved := js.FuncOf(func(js.Value, []js.Value) any { return js.Global().Get("Promise").Call("resolve") })
			defer resolved.Release()
			output.Set("resume", resolved)
			output.Set("close", resolved)
			a.output, a.activated = output, true
			defer a.close()
			a.play(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 1, Volume: 1, Rate: 1, Loop: tc.loop, FadeIn: 10 * time.Millisecond})
			paused := false
			if tc.pauseAt > 0 {
				pause := js.FuncOf(func(js.Value, []js.Value) any {
					paused = len(a.voices) == 1 && a.voices[0].fadeDone == 0
					a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: 1})
					paused = paused && a.voices[0].paused && a.voices[0].fadeDone > 0 && a.voices[0].fadeDone < 1
					a.handle(1, &driver.AudioRequest{Command: driver.AudioPlaybackResume, Playback: 1})
					offline.Get("prototype").Get("resume").Call("call", output)
					return nil
				})
				defer pause.Release()
				output.Call("suspend", float64(tc.pauseAt)/sampleRate).Call("then", pause)
			}
			rendered, err := await(output.Call("startRendering"))
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			if tc.pauseAt > 0 && !paused {
				t.Fatal("the voice did not pause within its fade")
			}
			left := rendered.Call("getChannelData", 0)
			out := make([]float32, left.Length())
			for i := range out {
				out[i] = float32(left.Index(i).Float())
			}
			level := float64(out[2*ramp])
			if level < 0.1 {
				t.Fatalf("the voice played at %.4f", level)
			}
			for k, v := range out {
				if want := level * min(float64(k)/ramp, 1); math.Abs(float64(v)-want) > 0.01*level {
					t.Fatalf("frame %d of the fade = %.4f, want %.4f (%.4f at full level); frames: %v", k, v, want, level, out[max(k-4, 0):min(len(out), k+4)])
				}
			}
		})
	}
}

// TestWebAudioSoundStartsAtItsOffset renders offline a buffer source started where playRegion puts a playback 150 ms into a sound of a 100 ms intro at one level and a 300 ms body at another: the output plays the body alone, for the 250 ms left of it. A looping playback past its loop's end starts inside the loop, and through the backend a playback at its offset keeps it while one past the end of its sound ends without a voice.
func TestWebAudioSoundStartsAtItsOffset(t *testing.T) {
	const rate = 8000
	offline := js.Global().Get("OfflineAudioContext").New(1, rate*4/10, rate)
	buffer := offline.Call("createBuffer", 1, rate*4/10, rate)
	samples := js.Global().Get("Float32Array").New(rate * 4 / 10)
	for i := range rate * 4 / 10 {
		samples.SetIndex(i, 0.25)
		if i < rate/10 {
			samples.SetIndex(i, 0.5)
		}
	}
	buffer.Call("copyToChannel", samples, 0)
	_, _, offset, ok := playRegion(buffer, &driver.AudioRequest{Position: 150 * time.Millisecond})
	if !ok || math.Abs(offset-0.15) > 1e-9 {
		t.Fatalf("a playback 150 ms in starts at %v s (ok %v), want 0.15", offset, ok)
	}
	voice := &webSoundVoice{buffer: buffer, rate: 1}
	source := offline.Call("createBufferSource")
	voice.setSource(source)
	source.Call("connect", offline.Get("destination"))
	source.Call("start", 0, offset)
	rendered, err := await(offline.Call("startRendering"))
	if err != nil {
		t.Fatal(err)
	}
	out := rendered.Call("getChannelData", 0)
	for i := range out.Length() {
		level := math.Abs(out.Index(i).Float())
		switch {
		case i < rate/4-rate/100 && (level < 0.2 || level > 0.3):
			t.Fatalf("the playback played level %v %v in, want the body's 0.25", level, time.Duration(i)*time.Second/rate)
		case i > rate/4+rate/100 && level > 0.05:
			t.Fatalf("the playback played level %v %v in, past the end of its sound", level, time.Duration(i)*time.Second/rate)
		}
	}
	loopStart, loopEnd, offset, ok := playRegion(buffer, &driver.AudioRequest{Loop: true, LoopStart: 100 * time.Millisecond, LoopEnd: 300 * time.Millisecond, Position: 350 * time.Millisecond})
	if !ok || math.Abs(loopStart-0.1) > 1e-9 || math.Abs(loopEnd-0.3) > 1e-9 || math.Abs(offset-0.15) > 1e-9 {
		t.Fatalf("a looping playback 350 ms in over 0.1 to 0.3 s loops from %v to %v and starts at %v (ok %v), want 0.15 s in", loopStart, loopEnd, offset, ok)
	}
	if _, _, _, ok := playRegion(buffer, &driver.AudioRequest{Position: 400 * time.Millisecond}); ok {
		t.Fatal("a playback at the end of its sound would play")
	}

	doc := js.Global().Get("document")
	loaded := false
	var ended []uint32
	a := newWebAudio(doc, func(e driver.Event) {
		switch ev := e.Data.(*driver.AudioEvent); ev.Phase {
		case driver.AudioLoaded:
			loaded = true
		case driver.AudioPlaybackEnded:
			ended = append(ended, ev.Playback)
		}
	}, false)
	defer a.close()
	a.handle(1, &driver.AudioRequest{Command: driver.AudioLoad, Source: driver.ImageSource{Data: audioWAV(600 * time.Millisecond)},
		MaxBytes: driver.MaxSoundBytes, MaxDuration: driver.MaxSoundDuration})
	audioWait(t, "sound load", func() bool { return loaded })
	pressAudio(t, doc, a, func() {
		a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 1, Volume: 0.1, Rate: 1, Position: 250 * time.Millisecond})
		a.handle(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 2, Volume: 0.1, Rate: 1, Position: 700 * time.Millisecond})
	})
	audioWait(t, "the playback past the end to end", func() bool { return slices.Contains(ended, 2) })
	if len(a.voices) != 1 || a.voices[0].playback != 1 || math.Abs(a.voices[0].offset-0.25) > 1e-3 {
		t.Fatalf("voices %+v, want playback 1 alone, 0.25 s in", a.voices)
	}
	a.handle(1, &driver.AudioRequest{Command: driver.AudioStop})
}

// A URL whose file changed plays its new audio after Replace, past the browser's HTTP cache, while a loop of the old one plays on; a hundred replacements leave one decoded sound.
func TestWebAudioReplace(t *testing.T) {
	global, doc := js.Global(), js.Global().Get("document")
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-audio-replace-test")
	setStyle(mount, map[string]string{"width": "200px", "height": "200px"})
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")

	file, status := audioWAV(time.Second), 200
	var modes []string
	fetch := global.Get("fetch")
	mock := js.FuncOf(func(_ js.Value, args []js.Value) any {
		mode := "default"
		if cache := args[1].Get("cache"); cache.Type() == js.TypeString {
			mode = cache.String()
		}
		modes = append(modes, mode)
		return global.Get("Promise").Call("resolve", global.Get("Response").New(audioBytes(file), map[string]any{"status": status}))
	})
	global.Set("fetch", mock)
	defer func() { global.Set("fetch", fetch); mock.Release() }()

	source := core.AudioSource{URI: "https://example.com/cue.wav"}
	var scope *core.Scope
	var sound *core.Sound
	var old, fresh *core.Playback
	s := open(func(cx *core.Scope) core.Node {
		scope = cx
		cx.LoadSound(source, func(loaded *core.Sound, err error) {
			if err != nil {
				t.Errorf("load: %v", err)
			}
			sound = loaded
		})
		return core.View{
			Style:   core.Style{Width: core.Pt(100), Height: core.Pt(100)},
			OnPress: func(core.PressEvent) { old = sound.Play(core.SoundVoice{Loop: true, Muted: true}) },
		}
	}, Options{Mount: "#nsgo-audio-replace-test"}, nil)
	defer s.engine.Close()
	audioWait(t, "the sound to load", func() bool { return sound != nil })
	if err := (&testSurface{s: s}).Press(driver.Point{X: 20, Y: 20}, 0, driver.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	audioWait(t, "the old loop", func() bool { return len(s.audio.voices) == 1 })
	replace := func() (err error) {
		t.Helper()
		answered := false
		scope.Post(func() { sound.Replace(source, func(e error) { answered, err = true, e }) })
		audioWait(t, "Replace to answer", func() bool { return answered })
		return err
	}

	status = 404
	if err := replace(); !errors.Is(err, core.AudioNetwork) {
		t.Fatalf("replacing with a missing file: %v", err)
	}
	status = 200
	good := file
	file = []byte("not audio")
	if err := replace(); !errors.Is(err, core.AudioDecode) {
		t.Fatalf("replacing with a broken file: %v", err)
	}
	if len(s.audio.sounds) != 1 || sound.Duration() != time.Second || old.Ended() {
		t.Fatalf("a failed replacement changed the sound: %d decoded, %v long", len(s.audio.sounds), sound.Duration())
	}
	file = audioWAV(2 * time.Second)
	if err := replace(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"default", "no-cache", "no-cache", "no-cache"}; !slices.Equal(modes, want) {
		t.Fatalf("cache modes %v, want %v", modes, want)
	}
	scope.Post(func() { fresh = sound.Play(core.SoundVoice{Loop: true, Muted: true}) })
	audioWait(t, "both loops", func() bool { return len(s.audio.voices) == 2 })
	length := func(i int) time.Duration { return mediaTime(s.audio.voices[i].buffer.Get("duration")) }
	if length(0) != time.Second || length(1) != 2*time.Second || len(s.audio.sounds) != 2 || old.Ended() {
		t.Fatalf("the loops play %v and %v of %d sounds", length(0), length(1), len(s.audio.sounds))
	}
	scope.Post(old.Stop)
	audioWait(t, "the old audio to go", func() bool { return len(s.audio.sounds) == 1 && len(s.audio.voices) == 1 })
	if fresh.Ended() {
		t.Fatal("the old loop took the new one with it")
	}

	file = good
	most := 0
	for i := range 100 {
		if err := replace(); err != nil {
			t.Fatalf("replacement %d: %v", i, err)
		}
		most = max(most, len(s.audio.sounds))
		scope.Post(func() {
			fresh.Stop()
			fresh = sound.Play(core.SoundVoice{Loop: true, Muted: true})
		})
		audioWait(t, "the old audio to go", func() bool { return len(s.audio.sounds) == 1 && len(s.audio.voices) == 1 })
	}
	t.Logf("at most %d sounds decoded over 100 replacements", most)
	if most > 2 {
		t.Fatalf("%d sounds were decoded at once, want the old and the new", most)
	}
}
