package nsgotest_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestReadAssetWithProgressKnownAndUnknownTotal(t *testing.T) {
	type sample struct{ loaded, total int64 }

	t.Run("known total streams incrementally and updates UI", func(t *testing.T) {
		chunk1Sent := make(chan struct{})
		releaseChunk2 := make(chan struct{})

		var mu sync.Mutex
		var samples []sample
		var order []string

		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			status := core.NewSignal(cx, "idle")
			cx.ReadAssetWith("asset:models/hero.glb", core.ReadAssetOptions{
				OnProgress: func(loaded, total int64) {
					mu.Lock()
					samples = append(samples, sample{loaded, total})
					order = append(order, "progress")
					mu.Unlock()
					status.Set(fmt.Sprintf("loading %d/%d", loaded, total))
				},
			}, func(data []byte, err error) {
				mu.Lock()
				order = append(order, "done")
				mu.Unlock()
				if err != nil {
					status.Set("err:" + err.Error())
					return
				}
				status.Set("ready:" + string(data))
			})
			return core.Text{ContentFunc: status.Get}
		}, nsgotest.AssetReader(func(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
			if path != "models/hero.glb" {
				return nil, fs.ErrNotExist
			}
			progress(4, 10)
			close(chunk1Sent)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-releaseChunk2:
			}
			progress(10, 10)
			return []byte("0123456789"), nil
		}))

		<-chunk1Sent
		app.WaitFor("text:loading 4/10", time.Second)
		close(releaseChunk2)
		app.WaitFor("text:ready:0123456789", time.Second)

		mu.Lock()
		defer mu.Unlock()
		wantSamples := []sample{{4, 10}, {10, 10}}
		if !slices.Equal(samples, wantSamples) {
			t.Fatalf("progress = %v, want %v", samples, wantSamples)
		}
		if wantOrder := []string{"progress", "progress", "done"}; !slices.Equal(order, wantOrder) {
			t.Fatalf("order = %v, want %v", order, wantOrder)
		}
	})

	t.Run("unknown total emits final completion progress before done", func(t *testing.T) {
		var mu sync.Mutex
		var samples []sample
		var order []string

		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			status := core.NewSignal(cx, "idle")
			cx.ReadAssetWith("asset:audio/bank.bin", core.ReadAssetOptions{
				OnProgress: func(loaded, total int64) {
					mu.Lock()
					samples = append(samples, sample{loaded, total})
					order = append(order, "progress")
					mu.Unlock()
				},
			}, func(data []byte, err error) {
				mu.Lock()
				order = append(order, "done")
				mu.Unlock()
				if err == nil {
					status.Set("done:" + string(data))
				}
			})
			return core.Text{ContentFunc: status.Get}
		}, nsgotest.AssetReader(func(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
			progress(3, 0)
			progress(8, 0)
			return []byte("audiobnk"), nil
		}))

		app.WaitFor("text:done:audiobnk", time.Second)

		mu.Lock()
		defer mu.Unlock()
		wantSamples := []sample{{3, 0}, {8, 0}, {8, 8}}
		if !slices.Equal(samples, wantSamples) {
			t.Fatalf("progress = %v, want %v", samples, wantSamples)
		}
		if wantOrder := []string{"progress", "progress", "progress", "done"}; !slices.Equal(order, wantOrder) {
			t.Fatalf("order = %v, want %v", order, wantOrder)
		}
	})
}

func TestReadAssetWithErrorAndDisposal(t *testing.T) {
	t.Run("missing asset reports ErrAssetNotFound with no progress", func(t *testing.T) {
		var progressCalled bool
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			status := core.NewSignal(cx, "loading")
			cx.ReadAssetWith("asset:missing.glb", core.ReadAssetOptions{
				OnProgress: func(int64, int64) { progressCalled = true },
			}, func(data []byte, err error) {
				if errors.Is(err, core.ErrAssetNotFound) {
					status.Set("not-found")
				}
			})
			return core.Text{ContentFunc: status.Get}
		}, nsgotest.AssetReader(func(context.Context, string, func(int64, int64)) ([]byte, error) {
			return nil, fs.ErrNotExist
		}))

		app.WaitFor("text:not-found", time.Second)
		if progressCalled {
			t.Fatal("OnProgress fired for missing asset")
		}
	})

	t.Run("disposing owner drops further progress and done", func(t *testing.T) {
		started := make(chan struct{})
		canceled := make(chan struct{})
		release := make(chan struct{})

		var mu sync.Mutex
		var progressCount int
		var doneCalled bool
		var show *core.Signal[bool]

		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			show = core.NewSignal(cx, true)
			return core.Show{When: show.Get, Then: func(child *core.Scope) core.Node {
				child.ReadAssetWith("asset:large.glb", core.ReadAssetOptions{
					OnProgress: func(loaded, total int64) {
						mu.Lock()
						progressCount++
						mu.Unlock()
					},
				}, func([]byte, error) {
					mu.Lock()
					doneCalled = true
					mu.Unlock()
				})
				return core.Text{Content: "child"}
			}}
		}, nsgotest.AssetReader(func(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
			progress(2, 10)
			close(started)
			select {
			case <-ctx.Done():
				close(canceled)
				return nil, ctx.Err()
			case <-release:
				progress(10, 10)
				return []byte("0123456789"), nil
			}
		}))

		<-started
		app.Settle()
		app.Post(func() { show.Set(false) })
		app.Settle()

		select {
		case <-canceled:
		case <-time.After(3 * time.Second):
			t.Fatal("disposing owner did not cancel asset read context")
		}
		close(release)
		app.Settle()

		mu.Lock()
		defer mu.Unlock()
		if doneCalled {
			t.Fatal("disposed owner received done callback")
		}
		if progressCount > 1 {
			t.Fatalf("disposed owner received %d progress callbacks after dispose", progressCount)
		}
	})
}

func TestReadAssetWithDiskResources(t *testing.T) {
	if runtime.GOOS == "js" || nsgotest.Target() != "" {
		t.Skip("uses NSGO_TEST_RESOURCES on local headless filesystem")
	}
	resDir := t.TempDir()
	content := []byte("level-pack-data")
	if err := os.WriteFile(filepath.Join(resDir, "level.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NSGO_TEST_RESOURCES", resDir)

	var mu sync.Mutex
	var lastLoaded, lastTotal int64
	var progressCount int
	var progressBeforeDone bool

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		status := core.NewSignal(cx, "loading")
		cx.ReadAssetWith("asset:level.bin", core.ReadAssetOptions{
			OnProgress: func(loaded, total int64) {
				mu.Lock()
				progressCount++
				lastLoaded, lastTotal = loaded, total
				mu.Unlock()
			},
		}, func(data []byte, err error) {
			mu.Lock()
			progressBeforeDone = progressCount > 0 && lastLoaded == lastTotal && lastLoaded == int64(len(content))
			mu.Unlock()
			if err == nil {
				status.Set("loaded:" + string(data))
			}
		})
		return core.Text{ContentFunc: status.Get}
	})

	app.WaitFor("text:loaded:level-pack-data", time.Second)
	mu.Lock()
	defer mu.Unlock()
	if !progressBeforeDone {
		t.Fatalf("progress before done failed: count=%d last=(%d, %d)", progressCount, lastLoaded, lastTotal)
	}
}

func TestReadAssetFromSharedResources(t *testing.T) {
	if runtime.GOOS == "js" || nsgotest.Target() != "" {
		t.Skip("reads resources from the local headless filesystem")
	}
	dir := t.TempDir()
	app, shared := filepath.Join(dir, "app"), filepath.Join(dir, "shared", "resources")
	for name, data := range map[string]string{
		filepath.Join(app, "nsgo.yaml"):              "name: App\nresources: [resources, ../shared/resources]\n",
		filepath.Join(app, "resources", "own.txt"):   "own",
		filepath.Join(shared, "sounds", "chime.wav"): "chime",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(t *testing.T) {
		t.Helper()
		var scope *core.Scope
		nsgotest.Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			return core.Text{}
		})
		for name, want := range map[string]string{"own.txt": "own", "sounds/chime.wav": "chime"} {
			f, err := scope.OpenAsset(t.Context(), "asset:"+name)
			if err != nil {
				t.Errorf("OpenAsset(%s) = %v", name, err)
				continue
			}
			if got, err := io.ReadAll(f); err != nil || string(got) != want {
				t.Errorf("%s = %q, %v; want %q", name, got, err, want)
			}
			f.Close()
		}
		if _, err := scope.OpenAsset(t.Context(), "asset:none"); !errors.Is(err, core.ErrAssetNotFound) {
			t.Errorf("OpenAsset(none) = %v, want ErrAssetNotFound", err)
		}
	}
	t.Run("nsgo test", func(t *testing.T) {
		t.Setenv("NSGO_TEST_RESOURCES", filepath.Join(app, "resources")+"\n"+shared)
		read(t)
	})
	t.Run("go test", func(t *testing.T) {
		t.Setenv("NSGO_TEST_RESOURCES", "")
		t.Chdir(app)
		read(t)
	})
}
