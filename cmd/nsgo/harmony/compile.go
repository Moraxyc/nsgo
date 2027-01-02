package harmony

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// ErrNoSDK reports that the machine has no OpenHarmony SDK to build a host
// with. A caller that only wants the exact bundle name falls back to the
// committed host.
var ErrNoSDK = errors.New("no OpenHarmony SDK")

// compileMu keeps two builds of the same host from writing one cache
// directory at once.
var compileMu sync.Mutex

// sdkAvailable reports whether hvigorw and an SDK are here, as host/build.sh
// needs them.
func sdkAvailable() error {
	if _, err := exec.LookPath("hvigorw"); err != nil {
		return fmt.Errorf("%w: hvigorw is not on PATH", ErrNoSDK)
	}
	root := os.Getenv("OHOS_BASE_SDK_HOME")
	if root == "" {
		return fmt.Errorf("%w: OHOS_BASE_SDK_HOME is not set", ErrNoSDK)
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return fmt.Errorf("%w: OHOS_BASE_SDK_HOME %q is not a directory", ErrNoSDK, root)
	}
	return nil
}

// runHvigor builds the project in dir, and is a variable so a test can
// stand in for the SDK.
var runHvigor = func(ctx context.Context, dir string) error {
	cmd := exec.CommandContext(ctx, "hvigorw",
		"--mode", "module", "-p", "product=default", "-p", "module=entry@default",
		"-p", "buildMode=debug", "assembleHap", "--no-daemon")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("hvigorw assembleHap: %w\n%s\n(the OpenHarmony SDK's license may need accepting in DevEco Studio)", err, out)
	}
	return nil
}

// CompileHost builds a host for bundle with the SDK and returns the directory
// holding its files, from the user's cache once it is there. It returns
// ErrNoSDK when the machine cannot build one.
func CompileHost(ctx context.Context, bundle string, opts Options) (string, error) {
	if err := validateOptions(opts); err != nil {
		return "", err
	}
	if err := sdkAvailable(); err != nil {
		return "", err
	}
	key, err := hostKey(bundle, opts)
	if err != nil {
		return "", err
	}
	root, err := cacheRoot()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, key)
	if hostComplete(dir) {
		return dir, nil
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	if hostComplete(dir) {
		return dir, nil
	}
	if err := buildHost(ctx, bundle, opts, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// cacheRoot is where compiled hosts wait between builds.
func cacheRoot() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "nsgo", "harmony-host"), nil
}

// hostComplete reports whether dir holds a host PackageWithHost can use.
func hostComplete(dir string) bool {
	for _, name := range []string{"module.json", "pack.info", "ets/modules.abc"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			return false
		}
	}
	return true
}

// hostKey names a cached host by the bundle, options, templates and SDK, so a
// change to any of them builds afresh.
func hostKey(bundle string, opts Options) (string, error) {
	h := sha256.New()
	io.WriteString(h, "harmony-host-v1\x00")
	io.WriteString(h, bundle)
	io.WriteString(h, "\x00")
	if opts.MinSDK > harmonyRuntimeMinSDK {
		io.WriteString(h, "min_sdk="+strconv.Itoa(opts.MinSDK)+"\x00")
	}
	if opts.Orientation != "" {
		io.WriteString(h, "orientation="+opts.Orientation+"\x00")
	}
	if opts.LaunchScreen != nil && !opts.LaunchScreen.isEmpty() {
		io.WriteString(h, "launch.light.bg="+strings.ToLower(opts.LaunchScreen.Light.Background)+"\x00")
		io.WriteString(h, "launch.dark.bg="+strings.ToLower(opts.LaunchScreen.Dark.Background)+"\x00")
		io.WriteString(h, "launch.light.img=")
		h.Write(opts.LaunchScreen.Light.Image)
		io.WriteString(h, "\x00launch.dark.img=")
		h.Write(opts.LaunchScreen.Dark.Image)
		io.WriteString(h, "\x00")
	}
	err := fs.WalkDir(templates, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := templates.ReadFile(p)
		if err != nil {
			return err
		}
		io.WriteString(h, p)
		io.WriteString(h, "\x00")
		h.Write(data)
		io.WriteString(h, "\x00")
		return nil
	})
	if err != nil {
		return "", err
	}
	io.WriteString(h, sdkStamp())
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}

// sdkStamp identifies the SDK a host was built with, so an upgrade does not
// reuse an older host.
func sdkStamp() string {
	root := os.Getenv("OHOS_BASE_SDK_HOME")
	matches, _ := filepath.Glob(filepath.Join(root, "*", "ets", "oh-uni-package.json"))
	slices.Sort(matches)
	for _, m := range matches {
		if data, err := os.ReadFile(m); err == nil {
			return string(data)
		}
	}
	return root
}

// buildHost writes a host for bundle into dir through a temporary tree, so a
// failed build leaves no half-written cache entry.
func buildHost(ctx context.Context, bundle string, opts Options, dir string) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, "build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	work := filepath.Join(tmp, "project")
	if err := materialize(work, bundle, opts); err != nil {
		return err
	}
	if err := runHvigor(ctx, work); err != nil {
		return err
	}
	hap := filepath.Join(work, "entry", "build", "default", "outputs", "default", "entry-default-unsigned.hap")
	out := filepath.Join(tmp, "host")
	if err := unzipHAP(hap, out); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(out, dir)
}

// materialize writes the templates to dst with the host's placeholders filled
// in, as host/build.sh does, and applies any SDK minimum or launch orientation.
func materialize(dst, bundle string, opts Options) error {
	if err := validateOptions(opts); err != nil {
		return err
	}
	err := fs.WalkDir(templates, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := templates.ReadFile(p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, "templates"), "/")
		switch filepath.Ext(rel) {
		case ".json5", ".json", ".ts", ".ets":
			data = []byte(strings.NewReplacer(
				"{{name}}", "NSGo",
				"{{bundle}}", bundle,
				"{{version}}", "0.0.0",
				"{{code}}", "1",
			).Replace(string(data)))
		}
		switch rel {
		case "build-profile.json5":
			if opts.MinSDK > 0 {
				const old = `"compatibleSdkVersion": 20`
				s := string(data)
				if !strings.Contains(s, old) {
					return errors.New("harmonyos: build-profile.json5 has no default compatibleSdkVersion")
				}
				data = []byte(strings.Replace(s, old, `"compatibleSdkVersion": `+strconv.Itoa(opts.MinSDK), 1))
			}
		case "entry/src/main/module.json5":
			if opts.Orientation != "" {
				const old = `"name": "EntryAbility",`
				s := string(data)
				if !strings.Contains(s, old) {
					return errors.New("harmonyos: module.json5 has no EntryAbility")
				}
				data = []byte(strings.Replace(s, old, old+"\n        \"orientation\": "+jsonString(opts.Orientation)+",", 1))
			}
			if opts.LaunchScreen != nil && len(opts.LaunchScreen.Light.Image) > 0 {
				const old = `"startWindowIcon": "$media:app_icon"`
				s := string(data)
				if !strings.Contains(s, old) {
					return errors.New("harmonyos: module.json5 has no default startWindowIcon")
				}
				data = []byte(strings.Replace(s, old, `"startWindowIcon": "$media:`+launchIconName+`"`, 1))
			}
		case "entry/src/main/resources/base/element/color.json":
			if opts.LaunchScreen != nil && opts.LaunchScreen.Light.Background != "" {
				data, err = launchColorJSON(opts.LaunchScreen.Light.Background)
				if err != nil {
					return err
				}
			}
		}
		out := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	})
	if err != nil {
		return err
	}
	if opts.LaunchScreen != nil && !opts.LaunchScreen.isEmpty() {
		writeRes := func(rel string, data []byte) error {
			out := filepath.Join(dst, "entry", "src", "main", filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			return os.WriteFile(out, data, 0o644)
		}
		if opts.LaunchScreen.Dark.Background != "" {
			darkColor, err := launchColorJSON(opts.LaunchScreen.Dark.Background)
			if err != nil {
				return err
			}
			if err := writeRes("resources/dark/element/color.json", darkColor); err != nil {
				return err
			}
		}
		if len(opts.LaunchScreen.Light.Image) > 0 {
			if err := writeRes(launchBaseImageFile, opts.LaunchScreen.Light.Image); err != nil {
				return err
			}
		}
		if len(opts.LaunchScreen.Dark.Image) > 0 {
			if err := writeRes(launchDarkImageFile, opts.LaunchScreen.Dark.Image); err != nil {
				return err
			}
		}
	}
	web := filepath.Join(dst, "entry", "src", "main", "resources", "rawfile", "web")
	if err := os.MkdirAll(web, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(web, "index.html"), []byte("<!doctype html>\n"), 0o644)
}

// unzipHAP writes the host files of a HAP to dst, leaving out what the
// committed host leaves out.
func unzipHAP(src, dst string) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") || f.Name == "ets/sourceMaps.map" ||
			strings.HasPrefix(f.Name, "resources/rawfile/") {
			continue
		}
		if !filepath.IsLocal(f.Name) {
			return fmt.Errorf("%s: %q leaves the archive", src, f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		out := filepath.Join(dst, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
