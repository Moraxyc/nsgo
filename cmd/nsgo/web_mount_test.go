package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

var pageModuleScript = regexp.MustCompile(`<script type="module" src="([^"]+)"></script>`)

// pageModules returns the contents of the module scripts index.html in dir runs, by name.
func pageModules(t *testing.T, dir string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]string{}
	for _, m := range pageModuleScript.FindAllStringSubmatch(string(raw), -1) {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(m[1])))
		if err != nil {
			t.Fatalf("index.html runs %s: %v", m[1], err)
		}
		modules[m[1]] = string(data)
	}
	return modules
}

// TestWebMountManualBuild checks that web.mount: manual leaves out every module that mounts the app, in release and dev builds, while nsgo.json still describes the app, and that the default page still mounts it.
func TestWebMountManualBuild(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", goFlagsWith())
	for _, mount := range []string{"", "manual"} {
		dir := t.TempDir()
		yaml := "name: Portal Game\n"
		if mount != "" {
			yaml += "web:\n  mount: " + mount + "\n"
		}
		writeFiles(t, dir, map[string]string{
			"go.mod":    "module example.com/webmount\n\ngo 1.27.5\n",
			"main.go":   "package main\n\nfunc main() {}\n",
			"nsgo.yaml": yaml,
		})
		p, err := load(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, dev := range []bool{false, true} {
			name := "auto"
			if mount != "" {
				name = mount
			}
			if dev {
				name += "/dev"
			} else {
				name += "/release"
			}
			t.Run(name, func(t *testing.T) {
				out := t.TempDir()
				if err := buildWeb(t.Context(), p, out, dev); err != nil {
					t.Fatal(err)
				}
				var app webApp
				raw, err := os.ReadFile(filepath.Join(out, "nsgo.json"))
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(raw, &app); err != nil {
					t.Fatal(err)
				}
				if app.Loader == "" || app.Exec == "" || app.Wasm == "" {
					t.Fatalf("nsgo.json = %s, want the loader, exec and wasm named", raw)
				}
				for _, f := range []string{app.Loader, app.Exec, app.Wasm} {
					if _, err := os.Stat(filepath.Join(out, f)); err != nil {
						t.Errorf("nsgo.json names %s: %v", f, err)
					}
				}
				modules := pageModules(t, out)
				if len(modules) != 1 {
					t.Fatalf("index.html runs modules %v, want one", modules)
				}
				mounts := 0
				for src, js := range modules {
					if strings.Contains(js, "mount(") || strings.Contains(js, app.Loader) {
						mounts++
					}
					if !strings.Contains(js, `"gesturestart"`) {
						t.Errorf("%s no longer holds off the page's pinch:\n%s", src, js)
					}
				}
				entries, err := os.ReadDir(out)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					if strings.HasPrefix(e.Name(), "mount.") && mount == "manual" {
						t.Errorf("web.mount: manual wrote %s", e.Name())
					}
				}
				if want := map[string]int{"": 1, "manual": 0}[mount]; mounts != want {
					t.Errorf("index.html runs %d modules that mount the app, want %d: %v", mounts, want, modules)
				}
			})
		}
	}
}

// TestWebMountManualHostMounts builds an app with web.mount: manual and runs it in a browser, where only the app's own module, a web.head script from public/, mounts it with nsgo.json, after doing its own work first.
func TestWebMountManualHostMounts(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds a web app and runs a headless browser")
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	keyOnNSGo(t, "js/wasm")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	appDir := t.TempDir()
	writeFiles(t, appDir, map[string]string{
		"go.mod": "module example.com/manualmount\n\ngo 1.27.5\n\nrequire github.com/nsgo-dev/nsgo v0.0.0\n\nreplace github.com/nsgo-dev/nsgo => " + root + "\n",
		"go.sum": string(sum),
		"nsgo.yaml": `name: Manual Mount
id: com.example.manualmount
web:
  mount: manual
  head:
    - script:
        src: boot.js
        type: module
`,
		// The host's module does its own work before it mounts the app, with nsgo.json as the generated page would, and hosts it.
		"public/boot.js": `window.bootSteps = ["before"];
const url = new URL("nsgo.json", document.baseURI);
const config = await (await fetch(url)).json();
const { mount } = await import(new URL(config.loader, url).href);
window.bootSteps.push("mount");
const host = { call(name) { throw new Error("no host function " + name); } };
await mount(null, url.href, { config, host, params: { user: "Ada" } });
window.bootSteps.push("mounted");
`,
		"main.go": `package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	nsgo.Run(func(cx *core.Scope) core.Node {
		return core.Text{Content: fmt.Sprintf("Mounted for %v", cx.HostParams()["user"])}
	})
}
`,
	})
	t.Setenv("GOFLAGS", goFlagsWith("-mod=mod"))
	t.Setenv("GOWORK", "off")
	p, err := load(appDir)
	if err != nil {
		t.Fatal(err)
	}
	p.Release = true
	siteDir := t.TempDir()
	if err := buildWeb(ctx, p, siteDir, false); err != nil {
		t.Fatal(err)
	}
	siteServer := httptest.NewServer(webFiles(siteDir))
	defer siteServer.Close()

	browser, err := startBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer browser.close()
	var console strings.Builder
	page, closePage, err := openWebPage(browser, webPageOptions{url: siteServer.URL + "/", width: 640, height: 480, out: &console})
	if err != nil {
		t.Fatal(err)
	}
	defer closePage()
	eval := func(expr string) any {
		t.Helper()
		raw, err := page.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true})
		if err != nil {
			t.Fatal(err)
		}
		var result struct{ Result struct{ Value any } }
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		return result.Result.Value
	}
	deadline := time.Now().Add(30 * time.Second)
	for eval(`document.body?.innerText?.includes("Mounted for Ada")`) != true {
		if time.Now().After(deadline) {
			t.Fatalf("app never rendered; body=%v console=%s", eval(`document.body?.innerText`), console.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	for eval(`window.bootSteps?.join(",")`) != "before,mount,mounted" {
		if time.Now().After(deadline) {
			t.Fatalf("bootSteps = %v, want before,mount,mounted (console=%s)", eval(`window.bootSteps`), console.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	// mount runs the app once: a second mount of the whole page would draw a second surface.
	if got := eval(`document.body.innerText.split("Mounted for Ada").length - 1`); got != float64(1) {
		t.Fatalf("the app shows %v times, want once; body=%v", got, eval(`document.body?.innerText`))
	}
	if got := eval(`document.querySelector("pre")?.textContent ?? ""`); got != "" {
		t.Fatalf("the page shows %q", got)
	}
	// The host's mount of the whole page takes the page's launch screen away, as the generated one does.
	for eval(`document.querySelector("body > .nsgo-launch") === null`) != true {
		if time.Now().After(deadline) {
			t.Fatal("the launch screen stays after the host's mount")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
