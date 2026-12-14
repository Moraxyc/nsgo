//go:build js && wasm

package harmonyos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

type testPlatform struct {
	core.ApproxTextEngine
	mounted chan struct{}
}

func (p *testPlatform) Mount(*driver.MountBatch) {
	select {
	case p.mounted <- struct{}{}:
	default:
	}
}

func (*testPlatform) RequestFrame()             {}
func (*testPlatform) SubmitGPU(driver.GPUFrame) {}

func installTestLocalStorage(t *testing.T) map[string]string {
	t.Helper()
	g := js.Global()
	had := g.Get("Reflect").Call("has", g, "localStorage").Bool()
	prev := js.Undefined()
	if had {
		prev = g.Get("Reflect").Call("get", g, "localStorage")
	}
	t.Cleanup(func() {
		if had {
			g.Set("localStorage", prev)
		} else {
			g.Delete("localStorage")
		}
	})

	data := map[string]string{}
	keys := func() []string {
		out := make([]string, 0, len(data))
		for k := range data {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}

	ls := g.Get("Object").New()
	var funcs []js.Func
	addFn := func(name string, fn func(js.Value, []js.Value) any) {
		f := js.FuncOf(fn)
		funcs = append(funcs, f)
		ls.Set(name, f)
	}
	t.Cleanup(func() {
		for _, f := range funcs {
			f.Release()
		}
	})
	addFn("getItem", func(_ js.Value, args []js.Value) any {
		v, ok := data[args[0].String()]
		if !ok {
			return nil
		}
		return v
	})
	addFn("setItem", func(_ js.Value, args []js.Value) any {
		data[args[0].String()] = args[1].String()
		ls.Set("length", len(data))
		return nil
	})
	addFn("removeItem", func(_ js.Value, args []js.Value) any {
		delete(data, args[0].String())
		ls.Set("length", len(data))
		return nil
	})
	addFn("key", func(_ js.Value, args []js.Value) any {
		ks := keys()
		i := args[0].Int()
		if i < 0 || i >= len(ks) {
			return nil
		}
		return ks[i]
	})
	ls.Set("length", 0)
	g.Set("localStorage", ls)
	return data
}

func TestConfigureStorageWithSandboxPaths(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "files")
	cacheDir := filepath.Join(root, "cache")

	global := js.Global().Get("Object").New()
	paths := js.Global().Get("Object").New()
	paths.Set("data", dataDir)
	paths.Set("cache", cacheDir)
	paths.Set("temp", filepath.Join(root, "temp"))
	global.Set("nsgoSandboxPaths", paths)

	opts := engine.Options{Size: driver.Size{Width: 100, Height: 100}}
	configureStorage(&opts, "dev.example.harmony", global)

	if opts.DataDir != dataDir || opts.CacheDir != cacheDir || opts.LogsDir != filepath.Join(dataDir, "logs") || opts.ConfigDir != dataDir {
		t.Fatalf("dirs = (%q, %q, %q, %q), want (%q, %q, %q, %q)", opts.DataDir, opts.CacheDir, opts.LogsDir, opts.ConfigDir, dataDir, cacheDir, filepath.Join(dataDir, "logs"), dataDir)
	}
	if opts.Storage == nil {
		t.Fatal("configureStorage left engineOpts.Storage nil when nsgoSandboxPaths.data is set")
	}

	p1 := &testPlatform{mounted: make(chan struct{}, 4)}
	e1 := engine.Start(p1, func(cx *core.Scope) core.Node {
		store := cx.Storage()
		if err := store.SetItem("theme", "light"); err != nil {
			t.Errorf("SetItem theme: %v", err)
		}
		if err := store.SetItem("obsolete", "yes"); err != nil {
			t.Errorf("SetItem obsolete: %v", err)
		}
		return core.View{}
	}, opts)
	<-p1.mounted
	e1.Close()
	engine.SyncStorage()

	// Perform a second write + removal so storage.json is atomically replaced
	// over an existing file.
	p2 := &testPlatform{mounted: make(chan struct{}, 4)}
	e2 := engine.Start(p2, func(cx *core.Scope) core.Node {
		store := cx.Storage()
		if err := store.SetItem("theme", "dark"); err != nil {
			t.Errorf("overwrite theme: %v", err)
		}
		if err := store.SetItem("count", "42"); err != nil {
			t.Errorf("SetItem count: %v", err)
		}
		store.RemoveItem("obsolete")
		return core.View{}
	}, opts)
	<-p2.mounted
	e2.Close()
	engine.SyncStorage()

	storageFile := filepath.Join(dataDir, "storage.json")
	raw, err := os.ReadFile(storageFile)
	if err != nil {
		t.Fatalf("read %s: %v", storageFile, err)
	}
	var onDisk map[string]string
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("parse %s: %v", storageFile, err)
	}
	if onDisk["theme"] != "dark" || onDisk["count"] != "42" || len(onDisk) != 2 {
		t.Fatalf("on-disk storage.json = %v, want {theme:dark count:42}", onDisk)
	}
	if _, err := os.Stat(storageFile + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("leftover temp file: %v", err)
	}

	// Copy storage.json into a fresh directory and restart engine.Start to verify
	// cold-start reload from disk (bypassing the in-process OpenFileStorage cache).
	restartedDir := filepath.Join(t.TempDir(), "files")
	if err := os.MkdirAll(restartedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restartedDir, "storage.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	paths.Set("data", restartedDir)
	restartedOpts := engine.Options{Size: driver.Size{Width: 100, Height: 100}}
	configureStorage(&restartedOpts, "dev.example.harmony", global)

	var gotTheme, gotCount string
	var okTheme, okCount, okObsolete bool
	p3 := &testPlatform{mounted: make(chan struct{}, 4)}
	e3 := engine.Start(p3, func(cx *core.Scope) core.Node {
		store := cx.Storage()
		gotTheme, okTheme = store.GetItem("theme")
		gotCount, okCount = store.GetItem("count")
		_, okObsolete = store.GetItem("obsolete")
		return core.View{}
	}, restartedOpts)
	<-p3.mounted
	e3.Close()

	if !okTheme || gotTheme != "dark" || !okCount || gotCount != "42" || okObsolete {
		t.Fatalf("restarted store: theme=%q(%v) count=%q(%v) obsolete=%v", gotTheme, okTheme, gotCount, okCount, okObsolete)
	}
}

func TestConfigureStorageFallsBackToLocalStorage(t *testing.T) {
	raw := installTestLocalStorage(t)
	global := js.Global().Get("Object").New()

	opts1 := engine.Options{Size: driver.Size{Width: 100, Height: 100}}
	configureStorage(&opts1, "dev.example.legacy", global)
	if opts1.DataDir != "" || opts1.LogsDir != "" || opts1.ConfigDir != "" {
		t.Fatalf("dirs without sandbox = (%q, %q, %q), want empty", opts1.DataDir, opts1.LogsDir, opts1.ConfigDir)
	}
	if opts1.Storage == nil {
		t.Fatal("fallback storage is nil without nsgoSandboxPaths")
	}

	p1 := &testPlatform{mounted: make(chan struct{}, 4)}
	e1 := engine.Start(p1, func(cx *core.Scope) core.Node {
		if err := cx.Storage().SetItem("user", "ada"); err != nil {
			t.Errorf("SetItem: %v", err)
		}
		return core.View{}
	}, opts1)
	<-p1.mounted
	e1.Close()

	if got := raw["nsgo:dev.example.legacy:user"]; got != "ada" {
		t.Fatalf("localStorage entry = %q, want ada", got)
	}

	// Simulate an app restart with a fresh engine.Options and verify the same ID
	// reads back the persisted entry while a different ID stays isolated.
	opts2 := engine.Options{Size: driver.Size{Width: 100, Height: 100}}
	configureStorage(&opts2, "dev.example.legacy", global)
	var gotUser string
	var okUser bool
	p2 := &testPlatform{mounted: make(chan struct{}, 4)}
	e2 := engine.Start(p2, func(cx *core.Scope) core.Node {
		gotUser, okUser = cx.Storage().GetItem("user")
		return core.View{}
	}, opts2)
	<-p2.mounted
	e2.Close()
	if !okUser || gotUser != "ada" {
		t.Fatalf("restarted localStorage user = %q (%v), want ada (true)", gotUser, okUser)
	}

	// Missing data field in nsgoSandboxPaths must not produce "<undefined>" paths
	// and must still attach fallback storage.
	partialPaths := js.Global().Get("Object").New()
	partialPaths.Set("cache", "/tmp/cache")
	global.Set("nsgoSandboxPaths", partialPaths)
	opts3 := engine.Options{Size: driver.Size{Width: 100, Height: 100}}
	configureStorage(&opts3, "", global)
	if opts3.DataDir != "" || opts3.LogsDir != "" || opts3.ConfigDir != "" || opts3.CacheDir != "/tmp/cache" {
		t.Fatalf("partial sandbox dirs = (%q, %q, %q, %q)", opts3.DataDir, opts3.CacheDir, opts3.LogsDir, opts3.ConfigDir)
	}
	if opts3.Storage == nil {
		t.Fatal("partial sandbox left Storage nil")
	}
	p3 := &testPlatform{mounted: make(chan struct{}, 4)}
	e3 := engine.Start(p3, func(cx *core.Scope) core.Node {
		if _, ok := cx.Storage().GetItem("user"); ok {
			t.Error("empty ID saw entries from dev.example.legacy")
		}
		if err := cx.Storage().SetItem("k", "v"); err != nil {
			t.Errorf("SetItem: %v", err)
		}
		return core.View{}
	}, opts3)
	<-p3.mounted
	e3.Close()
	if got := raw["nsgo:default:k"]; got != "v" {
		t.Fatalf("empty ID localStorage key = %q, want v", got)
	}
}
