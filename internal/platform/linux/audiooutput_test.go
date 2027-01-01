//go:build linux && !android

package linux

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/pcmoutput"
	"github.com/nsgo-dev/nsgo/internal/syswait"
)

func TestAudioOutputThatHangsHoldsNoOtherCall(t *testing.T) {
	reached, release := hangingOutput(t)
	if !loadPulseAudio() {
		t.Skip("no PulseAudio client library")
	}
	conf := driver.AudioOutputConfig{Device: "speakers", SampleRate: 48000, Channels: 2, Render: func([]float32) int { return 0 }}
	returned := make(chan struct{}, 2)
	open := func() (driver.AudioOutput, error) {
		defer func() { returned <- struct{}{} }()
		return openPulseAudioOutput(conf)
	}
	for call := range 2 {
		start := time.Now()
		if _, err := pcmoutput.Open(300*time.Millisecond, nil, open); !errors.Is(err, syswait.ErrNoAnswer) {
			t.Fatalf("call %d = %v, want the output not to answer", call+1, err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Fatalf("call %d took %v", call+1, d)
		}
		if !reached() {
			t.Fatalf("call %d never reached the server", call+1)
		}
	}
	if len(returned) != 0 {
		t.Fatal("an open returned while its server hung")
	}
	release()
	for range 2 {
		select {
		case <-returned:
		case <-time.After(10 * time.Second):
			t.Fatal("an open outlived its server")
		}
	}
}

func TestQuittingEndsTheWaitForAnAudioOutput(t *testing.T) {
	reached, _ := hangingOutput(t)
	if !loadPulseAudio() {
		t.Skip("no PulseAudio client library")
	}
	result, quit := make(chan error, 1), make(chan struct{})
	w := &window{}
	var root *core.Scope
	eng := engine.Start(&wheelPlatform{}, func(cx *core.Scope) core.Node {
		root = cx
		cx.OnQuit(func(context.Context) { close(quit) })
		return core.View{}
	}, engine.Options{})
	w.engine = eng
	eng.Sync()
	root.Post(func() {
		_, err := w.OpenAudioOutput(driver.AudioOutputConfig{Device: "speakers", SampleRate: 48000, Channels: 2, Render: func([]float32) int { return 0 }})
		result <- err
	})
	if !reached() {
		t.Fatal("the output never reached the server")
	}
	start := time.Now()
	eng.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("quitting took %v", d)
	}
	if err := <-result; !errors.Is(err, syswait.ErrQuitting) {
		t.Fatalf("OpenAudioOutput = %v, want it to end with the app", err)
	}
	select {
	case <-quit:
	default:
		t.Fatal("OnQuit did not run")
	}
}

// audioPlatform is an engine's platform with a window's audio devices.
type audioPlatform struct {
	wheelPlatform
	w      *window
	choice error
}

func (p *audioPlatform) CheckAudioOutputChoice() error { return p.choice }

func (p *audioPlatform) QueryAudioOutputDevices() ([]driver.AudioOutputDevice, error) {
	return p.w.QueryAudioOutputDevices()
}

// startAudioDevices starts an engine whose window lists its outputs through query, waiting limit for it.
func startAudioDevices(t *testing.T, limit time.Duration, query func() ([]driver.AudioOutputDevice, error), app func(*core.Scope), with ...func(*audioPlatform)) (*engine.Engine, *core.Scope) {
	t.Helper()
	outputs := pulseOutputs
	pulseOutputs = &syswait.List[driver.AudioOutputDevice]{What: outputs.What, Limit: limit, Query: query}
	t.Cleanup(func() { pulseOutputs = outputs })
	w := &window{}
	var root *core.Scope
	platform := &audioPlatform{w: w}
	for _, f := range with {
		f(platform)
	}
	eng := engine.Start(platform, func(cx *core.Scope) core.Node {
		root = cx
		app(cx)
		return core.View{}
	}, engine.Options{Environment: driver.Environment{Audio: true}})
	w.engine = eng
	t.Cleanup(eng.Close)
	eng.Sync()
	return eng, root
}

func TestOutputDevicesHearALateServer(t *testing.T) {
	speakers := []driver.AudioOutputDevice{{ID: "speakers", Name: "Speakers", Default: true}}
	answer := make(chan struct{})
	heard := make(chan []core.AudioOutputDevice, 4)
	_, root := startAudioDevices(t, 50*time.Millisecond, func() ([]driver.AudioOutputDevice, error) {
		<-answer
		return speakers, nil
	}, func(cx *core.Scope) { cx.OnAudioOutputDevicesChange(func(d []core.AudioOutputDevice) { heard <- d }) })

	type reply struct {
		devices []core.AudioOutputDevice
		set     error
	}
	ask := func() reply {
		got := make(chan reply, 1)
		root.Post(func() {
			devices := root.AudioOutputDevices()
			got <- reply{devices, root.SetAudioOutputDevice("speakers")}
		})
		select {
		case r := <-got:
			return r
		case <-time.After(10 * time.Second):
			t.Fatal("the engine waits for the sound server")
			return reply{}
		}
	}
	if r := ask(); len(r.devices) != 0 || !errors.Is(r.set, syswait.ErrNoAnswer) {
		t.Fatalf("without an answer = %+v", r)
	}
	close(answer)
	select {
	case d := <-heard:
		if len(d) != 1 || d[0].ID != "speakers" {
			t.Fatalf("heard %+v", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no change once the server answered")
	}
	if r := ask(); len(r.devices) != 1 || r.set != nil {
		t.Fatalf("with an answer = %+v", r)
	}
}

func TestQuittingEndsTheWaitForOutputDevices(t *testing.T) {
	reached, _ := hangingOutput(t)
	if !loadPulseAudio() {
		t.Skip("no PulseAudio client library")
	}
	quit := make(chan struct{})
	eng, root := startAudioDevices(t, time.Minute, pulseOutputDevices, func(cx *core.Scope) {
		cx.OnQuit(func(context.Context) { close(quit) })
	})
	root.Post(func() { root.AudioOutputDevices() })
	if !reached() {
		t.Fatal("the list never reached the server")
	}
	eng.Close()
	select {
	case <-quit:
	default:
		t.Fatal("OnQuit did not run")
	}
}
