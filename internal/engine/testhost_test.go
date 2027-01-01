package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func testhostOptions(observe func(uint32, *driver.MountBatch)) testhost.Options {
	return testhost.Options{Observe: observe}
}

func TestUseTestKeepsCommitChecksPerEngine(t *testing.T) {
	for _, checked := range []bool{false, true, false, true} {
		name := "measured"
		if checked {
			name = "normal"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := Options{CheckCommits: !checked}
			o.UseTest(testhost.Options{CheckCommits: checked}, &TestPin{})
			if o.DataDir != "" {
				t.Cleanup(func() { os.RemoveAll(filepath.Dir(o.DataDir)) })
			}
			if o.CheckCommits != checked {
				t.Fatalf("test host did not give its engine independent checks: %t", o.CheckCommits)
			}
		})
	}
}

func TestUseTestObservesFrameRates(t *testing.T) {
	var mu sync.Mutex
	seen := map[uint32]core.FrameRateRange{}
	var opts Options
	opts.Windows = &core.WindowOptions{}
	opts.UseTest(testhost.Options{
		FrameRate: func(surface uint32, rate core.FrameRateRange) {
			mu.Lock()
			seen[surface] = rate
			mu.Unlock()
		},
	}, &TestPin{})
	if opts.DataDir != "" {
		t.Cleanup(func() { os.RemoveAll(filepath.Dir(opts.DataDir)) })
	}

	app := &recorder{mounted: make(chan struct{}, 1)}
	var winID uint32
	e := Start(app, func(cx *core.Scope) core.Node {
		cx.SetPreferredFrameRate(core.FrameRateRange{Preferred: 60})
		cx.OpenWindow(core.WindowOptions{}, func(w *core.Scope) core.Node {
			w.SetPreferredFrameRate(core.FrameRateRange{Minimum: 24, Maximum: 120, Preferred: 30})
			return core.View{}
		})
		return nil
	}, opts)
	defer e.Close()
	e.Sync()

	for _, b := range app.batches {
		for _, item := range b.Items {
			if item.Kind == driver.ItemOpenSurface {
				winID = item.Surface().ID
			}
		}
	}
	if winID == 0 {
		t.Fatal("window did not open")
	}

	mu.Lock()
	defer mu.Unlock()
	if got, want := seen[0], (core.FrameRateRange{Minimum: 60, Maximum: 60, Preferred: 60}); got != want {
		t.Errorf("surface 0 frame rate = %+v, want %+v", got, want)
	}
	if got, want := seen[winID], (core.FrameRateRange{Minimum: 24, Maximum: 120, Preferred: 30}); got != want {
		t.Errorf("window surface %d frame rate = %+v, want %+v", winID, got, want)
	}
}

func TestUseTestRemovesTempDirAfterCleanup(t *testing.T) {
	var (
		dataDir  string
		tempRoot string
		writeErr error
		cleaned  bool
	)
	t.Run("subtest", func(t *testing.T) {
		var opts Options
		opts.UseTest(testhost.Options{Cleanup: t.Cleanup}, &TestPin{})
		tempRoot = opts.TestTempDir
		if tempRoot == "" {
			t.Fatal("UseTest did not record TestTempDir")
		}
		app := &recorder{mounted: make(chan struct{}, 1)}
		e := Start(app, func(cx *core.Scope) core.Node {
			dataDir = cx.DataDir()
			cx.Cleanup(func() {
				cleaned = true
				// Shutdown cleanup must still be able to write into DataDir before removal.
				writeErr = os.WriteFile(filepath.Join(dataDir, "shutdown.txt"), []byte("ok"), 0o600)
			})
			return core.View{}
		}, opts)
		e.Sync()
		if _, err := os.Stat(tempRoot); err != nil {
			t.Fatalf("temp dir %q missing while app runs: %v", tempRoot, err)
		}
	})
	if !cleaned {
		t.Fatal("app cleanup did not run on subtest teardown")
	}
	if writeErr != nil {
		t.Fatalf("writing DataDir during shutdown raced temp dir removal: %v", writeErr)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatalf("DataDir %q still exists after subtest cleanup: %v", dataDir, err)
	}
	if _, err := os.Stat(tempRoot); !os.IsNotExist(err) {
		t.Fatalf("nsgo-test temp root %q still exists after subtest cleanup: %v", tempRoot, err)
	}
}

func TestUseTestRemovesTempDirOnEngineClose(t *testing.T) {
	var opts Options
	opts.UseTest(testhost.Options{}, &TestPin{})
	tempRoot := opts.TestTempDir
	if tempRoot == "" {
		t.Fatal("UseTest did not record TestTempDir")
	}
	var (
		dataDir  string
		writeErr error
		cleaned  bool
	)
	app := &recorder{mounted: make(chan struct{}, 1)}
	e := Start(app, func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		cx.Cleanup(func() {
			cleaned = true
			writeErr = os.WriteFile(filepath.Join(dataDir, "close.txt"), []byte("ok"), 0o600)
		})
		return core.View{}
	}, opts)
	e.Sync()
	e.Close()
	if !cleaned {
		t.Fatal("app cleanup did not run on engine Close")
	}
	if writeErr != nil {
		t.Fatalf("writing DataDir during Close raced temp dir removal: %v", writeErr)
	}
	if _, err := os.Stat(tempRoot); !os.IsNotExist(err) {
		t.Fatalf("nsgo-test temp root %q still exists after Close: %v", tempRoot, err)
	}
}

// An app on a target starts with the whole updater snapshot of its test, as a headless one does.
func TestUseTestKeepsTheUpdaterSnapshot(t *testing.T) {
	want := core.UpdaterState{Managed: core.UpdaterSelf, ReadsManifest: true, Checking: true, Phase: core.UpdateDownloading, Loaded: 420, Total: 1000}
	var opts Options
	opts.UseTest(testhost.Options{Updater: want}, &TestPin{})
	if opts.DataDir != "" {
		t.Cleanup(func() { os.RemoveAll(filepath.Dir(opts.DataDir)) })
	}
	app := &recorder{mounted: make(chan struct{}, 1)}
	got := make(chan core.UpdaterState, 1)
	e := Start(app, func(cx *core.Scope) core.Node {
		got <- core.UpdaterStatus(cx)
		return core.View{}
	}, opts)
	defer e.Close()
	if s := <-got; !reflect.DeepEqual(s, want) {
		t.Errorf("the app starts with %+v, want %+v", s, want)
	}
}
