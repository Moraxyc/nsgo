//go:build windows

package windows

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/syswait"
)

// TestWASAPIGUIDs verifies every WASAPI class and interface ID against Windows' CLSIDFromString using the canonical strings from mmdeviceapi.h, audioclient.h and ksmedia.h.
func TestWASAPIGUIDs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		id         *guid
		documented string
	}{
		{"CLSID_MMDeviceEnumerator", &clsidMMDeviceEnumerator, "{BCDE0395-E52F-467C-8E3D-C4579291692E}"},
		{"IID_IMMDeviceEnumerator", &iidMMDeviceEnumerator, "{A95664D2-9614-4F35-A746-DE8DB63617E6}"},
		{"IID_IMMNotificationClient", &iidMMNotificationClient, "{7991EEC9-7E89-4D85-8390-6C703CEC60C0}"},
		{"IID_IAudioClient", &iidAudioClient, "{1CB9AD4C-DBFA-4C32-B178-C2F568A703B2}"},
		{"IID_IAudioRenderClient", &iidAudioRenderClient, "{F294ACFC-3146-4483-A7BF-ADDCA7C260E2}"},
		{"IID_IAudioClock", &iidAudioClock, "{CD63314F-3FBA-4A1B-812C-EF96358728E7}"},
	} {
		var want guid
		if hr, _, _ := clsidFromString.Call(uintptr(unsafe.Pointer(wide(tc.documented))), uintptr(unsafe.Pointer(&want))); failed(hr) {
			t.Fatalf("CLSIDFromString(%s): HRESULT %#x", tc.documented, uint32(hr))
		}
		if *tc.id != want {
			t.Errorf("%s is %s, want %s", tc.name, formatGUID(*tc.id), tc.documented)
		}
	}
	var wantFloat guid
	if hr, _, _ := clsidFromString.Call(uintptr(unsafe.Pointer(wide("{00000003-0000-0010-8000-00AA00389B71}"))), uintptr(unsafe.Pointer(&wantFloat))); failed(hr) {
		t.Fatalf("CLSIDFromString(KSDATAFORMAT_SUBTYPE_IEEE_FLOAT): HRESULT %#x", uint32(hr))
	}
	gotFloat := guid{
		a: ksDataFormatSubtypeIEEEFloat.a,
		b: ksDataFormatSubtypeIEEEFloat.b,
		c: ksDataFormatSubtypeIEEEFloat.c,
		d: ksDataFormatSubtypeIEEEFloat.d,
	}
	if gotFloat != wantFloat {
		t.Errorf("KSDATAFORMAT_SUBTYPE_IEEE_FLOAT is %s, want {00000003-0000-0010-8000-00AA00389B71}", formatGUID(gotFloat))
	}
}

func TestWASAPIOutputPositionZeroAllocsAndNoRPC(t *testing.T) {
	anchor := time.Now()
	o := &wasapiOutput{
		cmdCh: make(chan wasapiCmd, 1),
		done:  make(chan struct{}),
		pos:   newWASAPIPosition(anchor),
	}
	o.active.Store(true)

	wantAt := anchor.Add(25 * time.Millisecond)
	o.pos.store(1200, wantAt)

	if f, at := o.Position(); f != 1200 || !at.Equal(wantAt) {
		t.Fatalf("Position() = (%d, %v), want (1200, %v)", f, at, wantAt)
	}
	if len(o.cmdCh) != 0 {
		t.Fatalf("Position() queued %d RPC commands, want 0", len(o.cmdCh))
	}

	allocs := testing.AllocsPerRun(500, func() {
		f, at := o.Position()
		if f != 1200 || at.IsZero() {
			t.Fatalf("unexpected Position() = (%d, %v)", f, at)
		}
	})
	if allocs != 0 {
		t.Fatalf("wasapiOutput.Position allocated %.2f allocs/op, want 0", allocs)
	}
	if len(o.cmdCh) != 0 {
		t.Fatalf("Position() queued %d RPC commands after 500 calls, want 0", len(o.cmdCh))
	}
}

func TestWASAPIOutputBufferEventAndPosition1kHzStress(t *testing.T) {
	wakeEvent, _, err := wasapiCreateEventW.Call(0, 0, 0, 0)
	if wakeEvent == 0 {
		t.Fatalf("CreateEventW(wake): %v", err)
	}
	defer closeHandle.Call(wakeEvent)

	bufferEvent, _, err := wasapiCreateEventW.Call(0, 0, 0, 0)
	if bufferEvent == 0 {
		t.Fatalf("CreateEventW(buffer): %v", err)
	}
	defer closeHandle.Call(bufferEvent)

	o := &wasapiOutput{
		wakeEvent:   wakeEvent,
		bufferEvent: bufferEvent,
		cmdCh:       make(chan wasapiCmd, 1),
		done:        make(chan struct{}),
		pos:         newWASAPIPosition(time.Now()),
	}
	o.active.Store(true)

	const (
		totalQuantums    = 60
		framesPerQuantum = 480
	)
	renderedCh := make(chan struct{}, totalQuantums)
	var renders atomic.Int64
	var startCmds atomic.Int64

	handles := [2]uintptr{o.wakeEvent, o.bufferEvent}
	go func() {
		defer close(o.done)
		runWASAPILoop(wasapiLoopOps{
			active:         &o.active,
			deviceSwitched: &o.deviceSwitched,
			cmdCh:          o.cmdCh,
			wait: func(active bool) uintptr {
				count := uintptr(1)
				timeout := uintptr(waitInfinite)
				if active {
					count = 2
					timeout = 500
				}
				res, _, _ := wasapiWaitForMultipleObjects.Call(count, uintptr(unsafe.Pointer(&handles[0])), 0, timeout)
				// Deterministic reproduction on first quantum: enqueue a command right
				// after auto-reset bufferEvent is consumed by WaitForMultipleObjects.
				if res == waitObject0+1 && renders.Load() == 0 && len(o.cmdCh) == 0 {
					o.cmdCh <- wasapiCmd{kind: wasapiCmdStart, reply: make(chan wasapiReply, 1)}
				}
				return res
			},
			handleCmd: func(cmd wasapiCmd) (bool, bool) {
				switch cmd.kind {
				case wasapiCmdStart:
					startCmds.Add(1)
					cmd.reply <- wasapiReply{}
					return false, false
				case wasapiCmdClose:
					o.active.Store(false)
					cmd.reply <- wasapiReply{}
					return true, true
				}
				return false, false
			},
			render: func() error {
				n := renders.Add(1)
				o.pos.store(n*framesPerQuantum, time.Now())
				renderedCh <- struct{}{}
				return nil
			},
			interrupt: func(error) { o.active.Store(false) },
			errDevice: errWASAPIDeviceChanged,
			errWait:   errWASAPIWaitFailed,
		})
	}()

	// Poll o.Position() at >= 1 kHz concurrently across two goroutines.
	var stopPoll atomic.Bool
	var pollWG sync.WaitGroup
	var pollCount atomic.Int64
	for range 2 {
		pollWG.Go(func() {
			var lastFrames int64
			var lastAt time.Time
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
			for !stopPoll.Load() {
				f, at := o.Position()
				pollCount.Add(1)
				if f < lastFrames {
					t.Errorf("Position frames regressed: %d < %d", f, lastFrames)
					return
				}
				if !lastAt.IsZero() && !at.IsZero() && at.Before(lastAt) {
					t.Errorf("Position timestamp regressed: %v < %v", at, lastAt)
					return
				}
				lastFrames, lastAt = f, at
				<-ticker.C
			}
		})
	}

	// Signal auto-reset bufferEvent for each quantum and assert none is dropped.
	for i := range totalQuantums {
		if i > 0 && i%5 == 0 {
			// Also interleave concurrent no-op Start commands while active.
			reply := make(chan wasapiReply, 1)
			o.cmdCh <- wasapiCmd{kind: wasapiCmdStart, reply: reply}
			wasapiSetEvent.Call(o.wakeEvent)
			wasapiSetEvent.Call(o.bufferEvent)
			<-reply
		} else {
			wasapiSetEvent.Call(o.bufferEvent)
		}
		select {
		case <-renderedCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("quantum %d: auto-reset bufferEvent render was dropped (rendered %d/%d)", i, renders.Load(), totalQuantums)
		}
	}

	stopPoll.Store(true)
	pollWG.Wait()

	closeReply := make(chan wasapiReply, 1)
	o.cmdCh <- wasapiCmd{kind: wasapiCmdClose, reply: closeReply}
	wasapiSetEvent.Call(o.wakeEvent)
	<-closeReply
	<-o.done

	if got := renders.Load(); got != totalQuantums {
		t.Fatalf("renders = %d, want %d", got, totalQuantums)
	}
	if startCmds.Load() == 0 {
		t.Fatal("expected concurrent Start commands to be exercised")
	}
	if f, at := o.Position(); f != totalQuantums*framesPerQuantum || at.IsZero() {
		t.Fatalf("final Position() = (%d, %v), want (%d, non-zero)", f, at, totalQuantums*framesPerQuantum)
	}
	if pollCount.Load() == 0 {
		t.Fatal("Position() 1 kHz poller did not run")
	}
}

// TestQuittingEndsTheWaitForAnAudioOutput checks that a window gives up on its outputs once its app is to end, whatever WASAPI does.
func TestQuittingEndsTheWaitForAnAudioOutput(t *testing.T) {
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	eng.Close()
	w := &window{}
	w.engine = eng
	o, err := w.OpenAudioOutput(driver.AudioOutputConfig{SampleRate: 48000, Channels: 2, Render: func([]float32) int { return 0 }})
	if o != nil || !errors.Is(err, syswait.ErrQuitting) {
		t.Fatalf("OpenAudioOutput = %v, %v, want it to end with the app", o, err)
	}
}
