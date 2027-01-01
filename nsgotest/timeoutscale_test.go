package nsgotest

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestTimeoutScaleGivesWaitsMoreRealTime(t *testing.T) {
	root := func(*core.Scope) core.Node { return core.View{} }
	for _, tt := range []struct {
		name string
		opts []Option
	}{{"headless", nil}, {"ManualFrames", []Option{ManualFrames()}}} {
		t.Run(tt.name, func(t *testing.T) {
			// wait has a goroutine make the condition hold after 150ms and waits 50ms for it.
			wait := func(tb testing.TB) {
				app := Start(tb, root, tt.opts...)
				var done atomic.Bool
				time.AfterFunc(150*time.Millisecond, func() { done.Store(true) })
				began := app.Clock.Now()
				app.WaitUntil(50*time.Millisecond, done.Load)
				if took := app.Clock.Now().Sub(began); took > 50*time.Millisecond {
					tb.Errorf("the wait took %v of the clock, past its own 50ms", took)
				}
			}
			t.Setenv(timeoutScaleEnv, "")
			if msg := fails(t, wait); !strings.Contains(msg, "did not hold after 50ms") || strings.Contains(msg, timeoutScaleEnv) {
				t.Fatalf("without a scale the wait failed with %q", msg)
			}
			t.Setenv(timeoutScaleEnv, "40")
			wait(t)
			t.Setenv(timeoutScaleEnv, "1.5")
			for _, wait := range []func(app *App){
				func(app *App) { app.WaitUntil(20*time.Millisecond, func() bool { return false }) },
				func(app *App) { app.WaitFor("id:none", 20*time.Millisecond) },
			} {
				msg := fails(t, func(tb testing.TB) { wait(Start(tb, root, tt.opts...)) })
				if want := "after 20ms (30ms of real time, as NSGO_TEST_TIMEOUT_SCALE is 1.5)"; !strings.Contains(msg, want) {
					t.Errorf("the wait failed with %q, want it to say %q", msg, want)
				}
			}
		})
	}
}

// A condition that holds takes no longer for the scale.
func TestTimeoutScaleKeepsQuickWaitsQuick(t *testing.T) {
	t.Setenv(timeoutScaleEnv, "10")
	app := Start(t, func(*core.Scope) core.Node { return core.View{TestID: "here", Style: core.Style{Height: core.Pt(40)}} })
	began := time.Now()
	app.WaitFor("id:here", 6*time.Second)
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("the wait took %v", took)
	}
}

// A step on a target waits for an engine that answers late, for as long as the scale says.
func TestTimeoutScaleGivesTargetsMoreRealTime(t *testing.T) {
	a := &App{t: t, timeoutScale: 0.01}
	tg := &target{a: a, surface: settlingSurface{sync: func() { time.Sleep(300 * time.Millisecond) }}}
	if limit := a.realTime(settleWait); limit != 50*time.Millisecond {
		t.Fatalf("settleWait is %v at a hundredth, want 50ms", limit)
	}
	if tg.settle(); tg.quiet {
		t.Fatal("the step did not give up at its limit")
	}
	window := &App{t: t, owner: a}
	if limit := window.realTime(settleWait); limit != 50*time.Millisecond {
		t.Fatalf("a window's limit is %v, want its app's 50ms", limit)
	}
	a.timeoutScale = 1e300
	if limit := a.realTime(settleWait); limit <= 0 || !time.Now().Add(limit).After(time.Now()) {
		t.Fatalf("a huge scale gives %v", limit)
	}
}

func TestTimeoutScaleRefusesWhatIsNoPositiveNumber(t *testing.T) {
	for _, value := range []string{"0", "-1", "fast", "NaN", "Inf", "4x"} {
		t.Setenv(timeoutScaleEnv, value)
		msg := fails(t, func(tb testing.TB) { Start(tb, func(*core.Scope) core.Node { return core.View{} }) })
		if !strings.Contains(msg, timeoutScaleEnv) || !strings.Contains(msg, `"`+value+`", not a positive number`) {
			t.Errorf("%q failed with %q", value, msg)
		}
	}
}
