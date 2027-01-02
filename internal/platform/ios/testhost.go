//go:build ios && nsgotest

package ios

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// The test host: nsgo test -target ios_simulator runs each test in the
// app, launched in a simulator, and drives it through testSurface
// (testsurface.go).

func init() { testhost.Register(host{}) }

type host struct{}

func (host) Main(run func() int) {
	useMainBundleResources()
	sceneReady = make(chan struct{})
	// devicectl on an iPhone and simctl in a simulator bridge the app's output but not its exit code: the tool's token marks where this run's output starts and what it exits with, as Android's host marks its log, even when the app ends before simctl attaches to it.
	token := os.Getenv("NSGO_TEST_RUN")
	if token == "" {
		// Launched outside nsgo test (such as from the home screen if a test build was left behind): show a short notice instead of running the suite behind a blank window.
		runner = newSurface(testBuildNotice, Options{ID: "dev.nsgo.test"})
		scenes = []*surface{runner}
		runUIKit(Options{})
		return
	}
	runner = newSurface(nil, Options{ID: "dev.nsgo.test"})
	scenes = []*surface{runner}
	testInputFilter = scriptedTestInputAllowed
	fmt.Printf("nsgo-test-start %s\n", token)
	go func() {
		code := run()
		fmt.Printf("nsgo-test-exit %s %d\n", token, code)
		os.Exit(code)
	}()
	runUIKit(Options{})
}

func testBuildNotice(cx *core.Scope) core.Node {
	env := cx.Env()
	return core.View{
		StyleFunc: func() core.Style {
			bg, fg := core.RGB(0xffffff), core.RGB(0x1c1c1e)
			if env.Dark() {
				bg, fg = core.RGB(0x000000), core.RGB(0xf2f2f7)
			}
			return core.Style{
				FlexGrow:       1,
				JustifyContent: core.JustifyCenter,
				AlignItems:     core.AlignCenter,
				Padding:        core.All(24),
				Background:     bg,
				Color:          fg,
			}
		},
		Children: []core.Node{
			core.Text{
				Content: "NSGo test build, run it with nsgo test",
				Style: core.Style{
					FontSize:  16,
					TextAlign: core.TextAlignCenter,
				},
			},
		},
	}
}

func (host) Open(root func(cx *core.Scope) core.Node, o testhost.Options) (testhost.Surface, error) {
	select {
	case <-sceneReady:
	case <-time.After(30 * time.Second):
		return nil, errors.New("the scene did not connect")
	}
	test := &testOpen{options: o}
	if o.Cleanup != nil {
		// Register before startEngine so LIFO cleanup runs after engine
		// teardown, draining any final queued batches before clearing.
		o.Cleanup(func() {
			onMainSync(func() {
				runner.applyQueued()
				if clear, ok := nowPlayingClears.Get(); ok {
					clear(runner)
				}
			})
		})
	}
	onMainSync(func() {
		// The tests run unattended, often minutes after the build began: Auto-Lock would lock a device and suspend the app mid-test.
		pinAwake()
		// A previous test may have resized its window. Each test starts with the scene's actual size again.
		space := runner.window.Send(sel("windowScene")).Send(sel("coordinateSpace"))
		runner.window.Send(selSetFrame, objc.Send[apple.CGRect](space, selBounds))
		runner.window.Send(sel("layoutIfNeeded"))
		runner.native.Send(sel("layoutIfNeeded"))
		runner.app = root
		runner.startEngine(test)
	})
	if err := loadHID(); err != nil {
		return nil, err
	}
	if err := awaitActive(); err != nil {
		return nil, err
	}
	surface := &testSurface{s: runner, test: test}
	if onTV() {
		return surface, nil
	}
	if err := detachHardwareKeyboard(); err != nil {
		return nil, err
	}
	return &touchTestSurface{surface}, nil
}

// awaitActive waits for an Apple TV app to become active, as it does a
// moment after launching: only then does UIKit give a view the focus.
func awaitActive() error {
	if !onTV() {
		return nil
	}
	for range 100 {
		var active bool
		onMainSync(func() {
			const stateActive = 0
			app := objc.ID(apple.Class("UIApplication")).Send(sel("sharedApplication"))
			active = objc.Send[int](app, sel("applicationState")) == stateActive
		})
		if active {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("the app did not become active")
}

// Several implements testhost.Host: it shows one app at a time.
func (host) Several() bool { return false }

// detachHardwareKeyboard tells the system no hardware keyboard is connected, as a newly booted simulator has none, so that a focused field shows the software keyboard in every test, whatever the ones before it pressed. The keys a test presses on a simulator are IOHID keyboard events, and once UIKit takes one it counts a hardware keyboard as connected for as long as the simulator runs, in every app launched after it too, so focus shows no software keyboard and leaves the inset at 0. On a physical device it does nothing: a real keyboard is the user's.
func detachHardwareKeyboard() error {
	if !runningOnSimulator() {
		return nil
	}
	gs, err := purego.Dlopen("/System/Library/PrivateFrameworks/GraphicsServices.framework/GraphicsServices", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	sym, err := purego.Dlsym(gs, "GSEventSetHardwareKeyboardAttached")
	if err != nil {
		return err
	}
	var setAttached func(attached bool, layout uint32)
	purego.RegisterFunc(&setAttached, sym)
	onMainSync(func() { setAttached(false, 0) })
	return nil
}
