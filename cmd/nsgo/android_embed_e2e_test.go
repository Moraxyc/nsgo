package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	embedHostID       = "dev.oneo.nsgo.embedhost"
	embedHostActivity = embedHostID + "/.SharedEngineActivity"
)

// testAndroidSharedEngine drives examples/embed-android's SharedEngineActivity, whose foreground service holds the one NsgoEngine: the app's process, its signals and its views through the activity's recreation, a second view and a second activity at once, the service alone, and the engine's end.
func testAndroidSharedEngine(t *testing.T) {
	h := newEmbedHost(t, "examples/embedded", "", "")

	// The first view starts the app.
	h.run("shell", "am", "start", "-W", "-n", embedHostActivity)
	h.waitFor("the app in its first view", h.shows(1, "0 messages · No message from the host yet."))
	h.press("Send")
	h.press("Send")
	h.press("Tell the host")
	h.waitFor("the host's messages and component", h.shows(1, "2 messages · Message 2", "Badge 1"))
	pid := h.appProcess()

	// The system destroys the activity and creates another, whose new view takes the app over.
	dark := h.night == "yes"
	recreate := func() {
		t.Helper()
		dark = !dark
		mode := "no"
		if dark {
			mode = "yes"
		}
		created := h.activityEvents("wm_on_create_called")
		h.run("shell", "cmd", "uimode", "night", mode)
		h.waitFor("a recreated activity", func() bool { return h.activityEvents("wm_on_create_called") > created })
	}
	recreate()
	h.waitFor("the signals in the recreated activity", h.shows(1, "2 messages · Message 2", "Badge 1"))
	h.press("Send")
	h.waitFor("a message to the recreated activity's view", h.shows(1, "3 messages · Message 3"))
	h.sameProcess(pid)
	h.holds(1)

	// A second view in the same activity: one process, shared signals, a tree of its own.
	h.press("Second view")
	h.waitFor("two views", h.shows(2, "3 messages · Message 3", "Badge 1"))
	h.press("Send")
	h.waitFor("the message in both views", h.shows(2, "4 messages · Message 4"))
	h.pressAt("Open order 42", 1)
	h.waitFor("the opened link in the second view alone", h.opened(2, 1))
	h.press("Star")
	h.waitFor("the value one view stored in both", h.shows(2, "Starred", "4 messages · Message 4"))
	h.sameProcess(pid)

	// Recreated, the activity shows both surfaces again, each with its own state.
	recreate()
	h.waitFor("the second view's own state in the recreated activity", h.opened(2, 1))
	h.waitFor("what the views share in the recreated activity", h.shows(2, "4 messages · Message 4", "Badge 1", "Starred"))
	h.pressAt("Starred", 1)
	h.waitFor("the value the second view stored in both", h.shows(2, "Star"))
	h.sameProcess(pid)
	h.holds(1)
	h.press("Second view")
	h.waitFor("the first view after destroySurface", func() bool {
		return h.shows(1, "4 messages · Message 4", "Badge 1")() && len(namedNodes(h.ui, "opened: true")) == 0
	})
	h.press("Open order 42")
	h.waitFor("the opened link in the first view", h.shows(1, "opened: true"))
	h.press("Send")
	h.waitFor("a message to the view left", h.shows(1, "5 messages · Message 5"))

	// A second activity shows the app while the first still does, then goes.
	h.press("New activity")
	h.waitFor("the app in a second activity", func() bool {
		return h.shows(1, "5 messages · Message 5")() && !h.shows(1, "opened: true")()
	})
	h.press("Send")
	h.waitFor("a message from the second activity", h.shows(1, "6 messages · Message 1"))
	h.press("Open order 42")
	h.waitFor("the opened link in the second activity", h.shows(1, "opened: true"))
	recreate()
	h.waitFor("the second activity's own surface after its recreation", h.shows(1, "6 messages · Message 1", "opened: true"))
	h.sameProcess(pid)
	h.run("shell", "input", "keyevent", "BACK")
	h.waitFor("the first activity's own tree", h.shows(1, "6 messages · Message 1", "opened: true"))
	h.holds(1)

	// No activity at all: the service keeps the process, and nothing keeps the activity or a view.
	h.run("shell", "input", "keyevent", "BACK")
	h.holds(0)
	h.sameProcess(pid)
	if services := h.output("shell", "dumpsys", "activity", "services", embedHostID); !strings.Contains(services, "isForeground=true") {
		t.Fatalf("the foreground service does not run:\n%s", services)
	}
	h.run("shell", "am", "start", "-W", "-n", embedHostActivity)
	h.waitFor("the signals in a new activity", h.shows(1, "6 messages · Message 1", "Badge 1", "opened: true"))
	h.press("Send")
	h.waitFor("a message to the new activity's view", h.shows(1, "7 messages · Message 1"))
	h.press("Star")
	h.waitFor("the stored value", h.shows(1, "Starred"))
	h.sameProcess(pid)

	// Ending the service destroys the engine, once.
	h.press("End")
	h.waitFor("the app's process to end", func() bool { return len(h.appProcesses()) == 0 })
	h.waitFor("the service to end", func() bool {
		return !strings.Contains(h.output("shell", "dumpsys", "activity", "services", embedHostID), "ServiceRecord{")
	})
	logs := h.output("logcat", "-d", "-v", "brief", "-s", "embedhost:V", "AndroidRuntime:E")
	if n := strings.Count(logs, "destroying the engine"); n != 1 || strings.Contains(logs, "FATAL EXCEPTION") || strings.Contains(logs, "the app stopped") {
		t.Fatalf("the engine was destroyed %d times, want once and no failure:\n%s", n, logs)
	}
	h.run("shell", "am", "start", "-W", "-n", embedHostActivity)
	h.waitFor("a new app with what the last one stored", h.shows(1, "0 messages · No message from the host yet.", "Starred"))
	if next := h.appProcess(); next == pid {
		t.Fatalf("the app still runs in process %s after destroy", pid)
	}

	// An activity opened while the system still ends the service gets an engine of its own, which that service's end leaves alone.
	h.press("Send")
	h.waitFor("a message to the new app", h.shows(1, "1 messages · Message 1"))
	pid = h.appProcess()
	finished := h.activityEvents("wm_finish_activity")
	h.press("End")
	// A start before the activity finishes would only bring it to the front.
	h.waitFor("the activity to finish", func() bool { return h.activityEvents("wm_finish_activity") > finished })
	h.run("shell", "am", "start", "-W", "-n", embedHostActivity)
	h.waitFor("a new app right after the end", h.shows(1, "0 messages · No message from the host yet."))
	next := h.appProcess()
	if next == pid {
		t.Fatalf("the app still runs in process %s after destroy", pid)
	}
	h.press("Send")
	h.waitFor("a message to the app that came right after", h.shows(1, "1 messages · Message 1"))
	h.sameProcess(next)
	if services := h.output("shell", "dumpsys", "activity", "services", embedHostID); !strings.Contains(services, "isForeground=true") {
		t.Fatalf("the foreground service does not run after a restart:\n%s", services)
	}
}

// embedHost is the installed example.
type embedHost struct {
	t *testing.T
	d device
	// night is the device's night mode, which the test's end brings back.
	night string
	// ui is the last dump of the views on screen, dumpErr why the latest attempt failed.
	ui      string
	dumpErr error
}

// newEmbedHost installs examples/embed-android with the app at project, from the repository's root, until the test ends. Its manifest also gets permissions, and services in its application.
func newEmbedHost(t *testing.T, project, permissions, services string) *embedHost {
	t.Helper()
	ctx := t.Context()
	d, err := adbDevice(ctx, os.Getenv("NSGO_ANDROID_DEVICE"))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.prepareTestScreen(ctx); err != nil {
		t.Fatal(err)
	}
	h := &embedHost{t: t, d: d}
	path := buildEmbedHost(t, d, project, permissions, services)
	h.run("install", "-r", path)
	h.run("logcat", "-c")
	h.run("logcat", "-b", "events", "-c")
	h.night = strings.TrimSpace(strings.TrimPrefix(h.output("shell", "cmd", "uimode", "night"), "Night mode: "))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if t.Failed() {
			logs, _ := d.output(ctx, "logcat", "-d", "-v", "brief", "-s", "nsgo:V", "embedhost:V", "AndroidRuntime:E", "libc:F", "DEBUG:F")
			t.Logf("last UI tree (latest dump: %v):\n%s\nlogcat:\n%s", h.dumpErr, h.ui, logs)
		}
		d.run(ctx, "shell", "cmd", "uimode", "night", h.night)
		d.run(ctx, "shell", "rm", "-f", h.tree())
		d.run(ctx, "uninstall", embedHostID)
	})
	return h
}

func (h *embedHost) tree() string { return "/data/local/tmp/" + embedHostID + ".xml" }

func (h *embedHost) run(args ...string) {
	h.t.Helper()
	if err := h.d.run(h.t.Context(), args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *embedHost) output(args ...string) string {
	h.t.Helper()
	out, err := h.d.output(h.t.Context(), args...)
	if err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *embedHost) waitFor(what string, ok func() bool) {
	h.t.Helper()
	// A cold emulator takes long to start the app and to dump its views.
	for deadline := time.Now().Add(2 * time.Minute); !ok(); time.Sleep(200 * time.Millisecond) {
		if androidErrorDialogShows(h.ui) {
			h.t.Fatalf("a system error dialog covered the app while waiting for %s", what)
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("waited two minutes for %s", what)
		}
	}
}

// uiNode is a view of uiautomator's dump.
type uiNode struct {
	Text   string   `xml:"text,attr"`
	Desc   string   `xml:"content-desc,attr"`
	Bounds string   `xml:"bounds,attr"`
	Nodes  []uiNode `xml:"node"`
}

// top is the view's upper edge in pixels, -1 when its bounds do not parse.
func (n uiNode) top() int {
	var x, y int
	if _, err := fmt.Sscanf(n.Bounds, "[%d,%d]", &x, &y); err != nil {
		return -1
	}
	return y
}

// named returns the views on screen whose text or label is name, outermost first.
func (h *embedHost) named(name string) []uiNode {
	ctx := h.t.Context()
	// A dump fails while the window animates.
	out, err := h.d.output(ctx, "shell", "uiautomator", "dump", h.tree())
	if err == nil && !strings.Contains(out, "dumped to") {
		err = errors.New(strings.TrimSpace(out))
	}
	if err != nil {
		h.dumpErr = err
		return nil
	}
	ui, err := h.d.output(ctx, "shell", "cat", h.tree())
	if h.dumpErr = err; err != nil {
		return nil
	}
	h.ui = ui
	return namedNodes(ui, name)
}

func namedNodes(ui, name string) []uiNode {
	var root uiNode
	if xml.Unmarshal([]byte(ui), &root) != nil {
		return nil
	}
	var found []uiNode
	var walk func(n uiNode)
	walk = func(n uiNode) {
		if n.Text == name || n.Desc == name {
			found = append(found, n)
			return
		}
		for _, c := range n.Nodes {
			walk(c)
		}
	}
	walk(root)
	return found
}

// shows reports whether exactly count views show each of texts.
func (h *embedHost) shows(count int, texts ...string) func() bool {
	return func() bool {
		for i, text := range texts {
			if i == 0 {
				if len(h.named(text)) != count {
					return false
				}
			} else if len(namedNodes(h.ui, text)) != count {
				return false
			}
		}
		return true
	}
}

// opened reports whether of count views only the one at index, from the top, opened its link.
func (h *embedHost) opened(count, index int) func() bool {
	return func() bool {
		texts, opens := h.named("opened: true"), namedNodes(h.ui, "Open order 42")
		if len(texts) != 1 || len(opens) != count {
			return false
		}
		y := texts[0].top()
		// A view's text is under its own button and above the next view's.
		return y > opens[index].top() && (index+1 == count || y < opens[index+1].top())
	}
}

// press taps the first view named name.
func (h *embedHost) press(name string) {
	h.t.Helper()
	h.pressAt(name, 0)
}

// pressAt taps the view named name at index, from the top.
func (h *embedHost) pressAt(name string, index int) {
	h.t.Helper()
	var at []string
	h.waitFor("the button "+name, func() bool {
		nodes := h.named(name)
		if len(nodes) <= index {
			return false
		}
		var x0, y0, x1, y1 int
		if n, _ := fmt.Sscanf(nodes[index].Bounds, "[%d,%d][%d,%d]", &x0, &y0, &x1, &y1); n != 4 || x1 <= x0 || y1 <= y0 {
			return false
		}
		at = []string{strconv.Itoa((x0 + x1) / 2), strconv.Itoa((y0 + y1) / 2)}
		return true
	})
	h.run("shell", "input", "tap", at[0], at[1])
}

// appProcesses returns the PIDs of the Go processes the host runs.
func (h *embedHost) appProcesses() []string {
	h.t.Helper()
	host := strings.TrimSpace(h.output("shell", "pidof "+embedHostID+" || true"))
	var pids []string
	for line := range strings.Lines(h.output("shell", "ps", "-A", "-o", "PID,PPID,NAME")) {
		if f := strings.Fields(line); len(f) == 3 && f[1] == host && strings.Contains(f[2], "libnsgo") {
			pids = append(pids, f[0])
		}
	}
	return pids
}

func (h *embedHost) appProcess() string {
	h.t.Helper()
	pids := h.appProcesses()
	if len(pids) != 1 {
		h.t.Fatalf("the host runs the app's processes %v, want one", pids)
	}
	return pids[0]
}

func (h *embedHost) sameProcess(pid string) {
	h.t.Helper()
	if now := h.appProcess(); now != pid {
		h.t.Fatalf("the app runs in process %s, started in %s", now, pid)
	}
}

// activityEvents counts the system's events of name for the activity since the test started.
func (h *embedHost) activityEvents(name string) int {
	h.t.Helper()
	n := 0
	for line := range strings.Lines(h.output("logcat", "-b", "events", "-d")) {
		if strings.Contains(line, name) && strings.Contains(line, "SharedEngineActivity") {
			n++
		}
	}
	return n
}

var meminfoCounts = regexp.MustCompile(`\b(Views|Activities):\s+(\d+)`)

// holds waits until the host's heap holds activities activities once collected, and no view when there is none: what the engine, the service or a static kept of a destroyed one would stay.
func (h *embedHost) holds(activities int) {
	h.t.Helper()
	pid := strings.TrimSpace(h.output("shell", "pidof", embedHostID))
	var got map[string]int
	var last string
	h.waitFor(fmt.Sprintf("%d activities in the host's heap", activities), func() bool {
		// ART collects its heap on SIGUSR1.
		h.run("shell", "run-as", embedHostID, "kill", "-10", pid)
		time.Sleep(300 * time.Millisecond)
		got = map[string]int{}
		for _, m := range meminfoCounts.FindAllStringSubmatch(h.output("shell", "dumpsys", "meminfo", embedHostID), -1) {
			got[m[1]], _ = strconv.Atoi(m[2])
		}
		if seen := fmt.Sprint(got); seen != last {
			h.t.Logf("the host's heap holds %s, want %d activities", seen, activities)
			last = seen
		}
		_, counted := got["Activities"]
		return counted && got["Activities"] == activities && (activities > 0 || got["Views"] == 0)
	})
}

// buildEmbedHost builds examples/embed-android, with permissions and services added to its manifest, against the AAR of the app at project, as its Gradle build does, with the SDK's own tools, so the test downloads nothing. The APK is debuggable, for run-as.
func buildEmbedHost(t *testing.T, d device, project, permissions, services string) string {
	t.Helper()
	ctx := t.Context()
	arch, err := d.goarch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	keyOnNSGo(t, "android/arm64", project)
	p, err := load(filepath.Join("..", "..", filepath.FromSlash(project)))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := buildAndroidAAR(ctx, p, dir, arch); err != nil {
		t.Fatal(err)
	}
	aar, err := zip.OpenReader(filepath.Join(dir, p.outputStem()+".aar"))
	if err != nil {
		t.Fatal(err)
	}
	defer aar.Close()
	entry := func(name string) []byte {
		t.Helper()
		f, err := aar.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	tool := func(name string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", filepath.Base(name), err, out)
		}
	}
	sdk := androidSDK(t)
	newest := func(pattern string) string {
		t.Helper()
		paths, _ := filepath.Glob(filepath.Join(sdk, pattern))
		if len(paths) == 0 {
			t.Fatalf("the Android SDK %s has no %s", sdk, pattern)
		}
		version := func(path string) string {
			return strings.TrimPrefix(filepath.Base(filepath.Dir(path)), "android-")
		}
		return slices.MaxFunc(paths, func(a, b string) int { return compareVersions(version(a), version(b)) })
	}
	androidJar := newest("platforms/android-*/android.jar")
	aapt2, d8, apksigner := newest("build-tools/*/aapt2"), newest("build-tools/*/d8"), newest("build-tools/*/apksigner")

	host := filepath.Join("..", "..", "examples", "embed-android")
	hostManifest, err := os.ReadFile(filepath.Join(host, "AndroidManifest.xml"))
	if err != nil {
		t.Fatal(err)
	}
	hostManifest = bytes.Replace(hostManifest, []byte("<application"), []byte(permissions+"<application"), 1)
	hostManifest = bytes.Replace(hostManifest, []byte("</application>"), []byte(services+"</application>"), 1)
	manifest := write("AndroidManifest.xml", mergeEmbedManifests(t, entry("AndroidManifest.xml"), hostManifest))
	runtimeJar := write("runtime.jar", entry("classes.jar"))
	sources, err := filepath.Glob(filepath.Join(host, "src", "dev", "oneo", "nsgo", "embedhost", "*.java"))
	if err != nil || len(sources) == 0 {
		t.Fatalf("the example's sources: %v, %v", sources, err)
	}
	for i := range sources {
		if sources[i], err = filepath.Abs(sources[i]); err != nil {
			t.Fatal(err)
		}
	}
	tool("javac", append([]string{"-nowarn", "-Xlint:-options", "--release", "17", "-classpath", androidJar + string(os.PathListSeparator) + runtimeJar, "-d", "classes"}, sources...)...)
	tool("jar", "--create", "--file", "host.jar", "-C", "classes", ".")
	tool(d8, "--lib", androidJar, "--min-api", strconv.Itoa(androidAPI), "--output", dir, "host.jar", runtimeJar)
	tool(aapt2, "link", "-I", androidJar, "--manifest", manifest, "--debug-mode", "-o", "host.apk")
	library := "lib/" + strings.TrimPrefix(embedLibrary(t, aar.File), "jni/")
	write(library, entry(embedLibrary(t, aar.File)))
	tool("jar", "--update", "--no-manifest", "--file", "host.apk", "classes.dex", library)
	tool(filepath.Join(filepath.Dir(aapt2), "zipalign"), "-p", "4", "host.apk", "aligned.apk")
	tool("keytool", "-genkeypair", "-keystore", "debug.p12", "-storepass", "android", "-alias", "debug", "-dname", "CN=Embed Host", "-keyalg", "RSA", "-validity", "30")
	tool(apksigner, "sign", "--ks", "debug.p12", "--ks-pass", "pass:android", "aligned.apk")
	return filepath.Join(dir, "aligned.apk")
}

func embedLibrary(t *testing.T, files []*zip.File) string {
	t.Helper()
	for _, f := range files {
		if strings.HasPrefix(f.Name, "jni/") && strings.HasSuffix(f.Name, "/libnsgo.so") {
			return f.Name
		}
	}
	t.Fatal("the AAR has no libnsgo.so")
	return ""
}

// mergeEmbedManifests puts the host's permissions and application into the library's manifest, as Gradle's merger does.
func mergeEmbedManifests(t *testing.T, library, host []byte) []byte {
	t.Helper()
	cut := func(data []byte, start, end string) []byte {
		t.Helper()
		_, rest, ok := bytes.Cut(data, []byte(start))
		body, _, ok2 := bytes.Cut(rest, []byte(end))
		if !ok || !ok2 {
			t.Fatalf("no %s…%s in the manifest:\n%s", start, end, data)
		}
		return body
	}
	out := string(library)
	replace := func(old, new string) {
		t.Helper()
		if strings.Count(out, old) != 1 {
			t.Fatalf("the library's manifest has %d %q, want one:\n%s", strings.Count(out, old), old, library)
		}
		out = strings.Replace(out, old, new, 1)
	}
	permissions := regexp.MustCompile(`<uses-permission [^>]*/>`).FindAll(host, -1)
	application := cut(host, "<application", "</application>")
	attributes, children, _ := bytes.Cut(application, []byte(">"))
	replace(`package="dev.oneo.nsgo"`, `package="`+embedHostID+`"`)
	replace(`<uses-sdk android:minSdkVersion="28" />`, `<uses-sdk android:minSdkVersion="28" android:targetSdkVersion="36" />`+string(bytes.Join(permissions, nil)))
	replace(`<application`, `<application android:debuggable="true"`+string(attributes))
	replace(`</application>`, string(children)+`</application>`)
	return []byte(strings.ReplaceAll(out, "${applicationId}", embedHostID))
}

// androidSDK returns the SDK whose build tools make the host's APK.
func androidSDK(t *testing.T) string {
	t.Helper()
	for _, env := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if dir := os.Getenv(env); dir != "" {
			return dir
		}
	}
	t.Fatal("the host's build needs ANDROID_HOME, an Android SDK with build-tools and a platform, and a JDK on PATH")
	return ""
}
