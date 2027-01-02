package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/jsvm"
	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
	"github.com/nsgo-dev/nsgo/toolplugin"
)

func TestOpenMiniProgramRefreshesWeChatProject(t *testing.T) {
	wechat, _ := miniProgramPlatformOf("miniprogram_wechat")
	var commands [][]string
	runMiniProgramCommand = func(_ context.Context, name string, args ...string) error {
		commands = append(commands, append([]string{name}, args...))
		if len(commands) == 1 {
			return os.ErrNotExist
		}
		return nil
	}
	t.Cleanup(func() { runMiniProgramCommand = run })
	if err := openMiniProgramAt(t.Context(), wechat, "/tmp/project", "/tmp/wechat-cli"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"/tmp/wechat-cli", "close", "--project", "/tmp/project"},
		{"/tmp/wechat-cli", "auto", "--project", "/tmp/project"},
	}
	if !slices.EqualFunc(commands, want, func(a, b []string) bool { return slices.Equal(a, b) }) {
		t.Fatalf("commands = %#v, want %#v", commands, want)
	}
}

func TestMiniProgramSessionReopensOnlyWeChat(t *testing.T) {
	var opened []string
	openMiniProgramProject = func(_ context.Context, mp miniProgramPlatform, _ string) error {
		opened = append(opened, mp.name)
		return nil
	}
	t.Cleanup(func() { openMiniProgramProject = openMiniProgram })
	p := &project{Dir: t.TempDir()}
	for _, target := range []string{"miniprogram_wechat", "miniprogram_alipay"} {
		mp, _ := miniProgramPlatformOf(target)
		s := miniprogramSession(mp, devOptions{})
		for range 3 {
			if _, err := s.start(t.Context(), p); err != nil {
				t.Fatal(err)
			}
		}
	}
	if want := []string{"wechat", "wechat", "wechat", "alipay"}; !slices.Equal(opened, want) {
		t.Fatalf("opened = %v, want %v", opened, want)
	}
}

func runMiniProgramModule(t *testing.T, name string) *jsvm.Runtime {
	t.Helper()
	src, err := miniprogramRuntime.ReadFile("miniprogram/common/nsgo/" + name)
	if err != nil {
		t.Fatal(err)
	}
	vm := jsvm.New()
	module := vm.NewObject()
	vm.Set("module", module)
	if _, err := vm.RunString(string(src)); err != nil {
		t.Fatal(err)
	}
	return vm
}

func TestMiniProgramUpdateManagerLifecycle(t *testing.T) {
	vm := runMiniProgramModule(t, "updates.js")
	updateManager := vm.Get("module").ToObject(vm).Get("exports").ToObject(vm).Get("updateManager")
	src, err := os.ReadFile("testdata/miniprogram_updates_test.js")
	if err != nil {
		t.Fatal(err)
	}
	testModule := vm.NewObject()
	vm.Set("module", testModule)
	if _, err := vm.RunString(string(src)); err != nil {
		t.Fatal(err)
	}
	fn, ok := jsvm.AssertFunction(testModule.Get("exports"))
	if !ok {
		t.Fatal("update lifecycle fixture did not export a function")
	}
	if _, err := fn(jsvm.Undefined(), updateManager); err != nil {
		t.Fatal(err)
	}
}

// runTree runs the runtime's tree.js on moejs and returns a function that
// applies a batch of operations (JSON) and returns the page's setData
// object as JSON.
func runTree(t *testing.T) func(ops string) string {
	t.Helper()
	vm := runMiniProgramModule(t, "tree.js")
	if _, err := vm.RunString(`const tree = new module.exports.Tree()
function apply(ops) { tree.add(JSON.parse(ops)); return JSON.stringify(tree.take()) }`); err != nil {
		t.Fatal(err)
	}
	var apply func(string) string
	if err := vm.ExportTo(vm.Get("apply"), &apply); err != nil {
		t.Fatal(err)
	}
	return apply
}

func keys(t *testing.T, data string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatal(err)
	}
	out := slices.Sorted(maps.Keys(m))
	return strings.Join(out, " ")
}

func TestMiniProgramTreeSendsWhatChanged(t *testing.T) {
	apply := runTree(t)
	first := apply(`[["c",1,"view"],["root",1],["c",2,"view"],["c",3,"text"],["i",1,2,null],["i",2,3,null],
		["f",2,0,0,10,10],["s",3,"color:red;"]]`)
	if k := keys(t, first); k != "root" {
		t.Fatalf("first batch sends %s", k)
	}
	if !strings.Contains(first, `"s":"color:red;"`) {
		t.Fatalf("root = %s", first)
	}
	// A field changes by its path; a new child sends its parent's
	// children, which hold its fields.
	if k := keys(t, apply(`[["f",3,1,2,3,4]]`)); k != "root.c[0].c[0].f" {
		t.Fatalf("frame sends %s", k)
	}
	if k := keys(t, apply(`[["c",4,"view"],["i",2,4,3],["s",4,"x"],["s",3,"y"]]`)); k != "root.c[0].c" {
		t.Fatalf("insert sends %s", k)
	}
	// Modals show over the root, by their path there.
	if k := keys(t, apply(`[["c",5,"modal"],["i",3,5,null]]`)); k != "ov" {
		t.Fatalf("modal sends %s", k)
	}
	if k := keys(t, apply(`[["c",6,"view"],["i",5,6,null],["bk",0,true]]`)); k != "back ov[0].c" {
		t.Fatalf("modal child sends %s", k)
	}
	if k := keys(t, apply(`[["d",4]]`)); k != "root.c[0].c" {
		t.Fatalf("delete sends %s", k)
	}
}

// TestMiniProgramHitSlop draws the element that takes the presses in a view's hit slop, in each branch of a plain view.
func TestMiniProgramHitSlop(t *testing.T) {
	apply := runTree(t)
	apply(`[["c",1,"view"],["root",1]]`)
	if got, want := apply(`[["hs",1,"top:-8px;"]]`), `{"root.hs":"top:-8px;"}`; got != want {
		t.Errorf("a hit slop sends %s, want %s", got, want)
	}
	if got, want := apply(`[["hs",1,null]]`), `{"root.hs":""}`; got != want {
		t.Errorf("a cleared hit slop sends %s, want %s", got, want)
	}
	if got, want := apply(`[["cl",1,"overflow:hidden;"]]`), `{"root.cl":"overflow:hidden;"}`; got != want {
		t.Errorf("a clip wrapper sends %s, want %s", got, want)
	}
	if got, want := apply(`[["cl",1,null]]`), `{"root.cl":""}`; got != want {
		t.Errorf("a cleared clip wrapper sends %s, want %s", got, want)
	}
	for file, want := range map[string]int{"wechat/components/nsgo-node/index.wxml": 1, "alipay/components/nsgo-node/index.axml": 2} {
		src, err := miniprogramRuntime.ReadFile("miniprogram/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(src), `if="{{node.hs}}" class="slop" style="{{node.hs}}"`); got != want {
			t.Errorf("%s draws the slop %d times, want %d", file, got, want)
		}
		if got := strings.Count(string(src), `<view class="clip" style="{{node.cl}}">`); got != want {
			t.Errorf("%s draws the clip wrapper %d times, want %d", file, got, want)
		}
	}
	for _, file := range []string{"wechat/components/nsgo-node/index.wxss", "alipay/components/nsgo-node/index.acss"} {
		src, err := miniprogramRuntime.ReadFile("miniprogram/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), ".clip {\n") || !strings.Contains(string(src), "border-radius: inherit;") {
			t.Errorf("%s lacks the clip wrapper style", file)
		}
	}
}

func TestMiniProgramTreeAccessibilityUpdates(t *testing.T) {
	apply := runTree(t)
	_ = apply(`[["c",1,"view"],["root",1],["c",2,"input"],["i",1,2,null]]`)
	first := apply(`[["ax",2,{"l":"Email","d":true,"inv":true}]]`)
	if k := keys(t, first); k != "root.c[0].ax" {
		t.Fatalf("ax update sends %s, want root.c[0].ax", k)
	}
	if !strings.Contains(first, `"l":"Email"`) || !strings.Contains(first, `"d":true`) || !strings.Contains(first, `"inv":true`) {
		t.Fatalf("ax payload = %s", first)
	}
	cleared := apply(`[["ax",2,null]]`)
	if k := keys(t, cleared); k != "root.c[0].ax" || !strings.Contains(cleared, `null`) {
		t.Fatalf("ax clear = %s", cleared)
	}
	for _, file := range []string{
		"miniprogram/wechat/components/nsgo-node/index.wxml",
		"miniprogram/alipay/components/nsgo-node/index.axml",
	} {
		src, err := miniprogramRuntime.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, attr := range []string{"aria-label=", "aria-description=", "aria-disabled=", "aria-invalid=", "aria-current=", "aria-hidden=", "aria-role="} {
			if !strings.Contains(string(src), attr) {
				t.Errorf("%s missing %s", file, attr)
			}
		}
	}
}

func TestMiniProgramProject(t *testing.T) {
	wechat, _ := miniProgramPlatformOf("miniprogram_wechat")
	dir := t.TempDir()
	p := &project{Dir: t.TempDir(), Name: "Demo", ID: "dev.demo"}
	p.MiniProgram.CustomNavigation = true
	module := []byte("\x00asm module")
	var compressed bytes.Buffer
	w := brotli.NewWriter(&compressed)
	w.Write(module)
	w.Close()
	if err := writeMiniProgram(p, wechat, dir, compressed.Bytes()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.js", "pages/index/index.wxml", "components/nsgo-node/index.wxml", "components/nsgo-node/index.wxs", "nsgo/runtime.js",
		"nsgo/api.js", "nsgo/random.js",
		"nsgo/tree.js", "nsgo/wasm_exec.js", "nsgo/config.js", "nsgo-app/index.js", "sitemap.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %s", name)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "nsgo-app", "app.wasm.br"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(brotli.NewReader(bytes.NewReader(data))); !bytes.Equal(got, module) {
		t.Fatalf("module = %q", got)
	}
	var app struct {
		Window      map[string]string `json:"window"`
		SubPackages []struct {
			Root string `json:"root"`
		} `json:"subPackages"`
	}
	data, _ = os.ReadFile(filepath.Join(dir, "app.json"))
	if err := json.Unmarshal(data, &app); err != nil {
		t.Fatal(err)
	}
	if app.Window["navigationStyle"] != "custom" || len(app.SubPackages) != 1 || app.SubPackages[0].Root != miniprogramSubpackage {
		t.Fatalf("app.json = %s", data)
	}
	// An AppID DevTools wrote stays.
	os.WriteFile(filepath.Join(dir, "project.config.json"), []byte(`{"appid":"wx123"}`), 0o644)
	if err := writeMiniProgram(p, wechat, dir, compressed.Bytes()); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "project.config.json"))
	if !strings.Contains(string(data), `"appid": "wx123"`) {
		t.Fatalf("project.config.json = %s", data)
	}
	exec, _ := os.ReadFile(filepath.Join(dir, "nsgo", "wasm_exec.js"))
	if !strings.HasPrefix(string(exec), "// Go's wasm_exec.js") || !strings.Contains(string(exec), "module.exports = function (globalThis") {
		t.Fatalf("wasm_exec.js starts %q", exec[:min(len(exec), 200)])
	}
}

func TestMiniProgramPlatforms(t *testing.T) {
	for _, mp := range miniProgramPlatforms {
		t.Run(mp.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &project{Dir: t.TempDir(), Name: "Demo", ID: "dev.demo"}
			p.MiniProgram.AppID = map[string]string{mp.name: "id-" + mp.name}
			if err := writeMiniProgram(p, mp, dir, []byte("module")); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"app.js", "app." + mp.style, "app.json", mp.project, "pages/index/index.js",
				"pages/index/index." + mp.markup, "pages/index/index." + mp.style, "components/nsgo-node/index.js",
				"components/nsgo-node/index." + mp.markup, "components/nsgo-node/index." + mp.style,
				"components/nsgo-node/index." + mp.script, "nsgo-app/index." + mp.markup} {
				if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
					t.Errorf("missing %s", name)
				}
			}
			config, _ := os.ReadFile(filepath.Join(dir, "nsgo", "config.js"))
			if !strings.Contains(string(config), `"platform": "`+mp.name+`"`) {
				t.Errorf("config.js = %s", config)
			}
			if mp.name != "wechat" {
				filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
					if ext := filepath.Ext(path); ext == ".wxml" || ext == ".wxss" || ext == ".wxs" {
						t.Errorf("%s holds WeChat's %s", mp.name, rel(path))
					}
					return nil
				})
				markup, _ := os.ReadFile(filepath.Join(dir, "components", "nsgo-node", "index."+mp.markup))
				if strings.Contains(string(markup), "wx:") || strings.Contains(string(markup), "<wxs") {
					t.Errorf("%s's markup keeps WeChat's directives", mp.name)
				}
			}
			project, _ := os.ReadFile(filepath.Join(dir, mp.project))
			if mp.name != "alipay" && !strings.Contains(string(project), `"appid": "id-`+mp.name+`"`) {
				t.Errorf("%s = %s", mp.project, project)
			}
		})
	}
}

// runAPI runs the runtime's api.js on moejs over the platform's global
// object, written in JavaScript, and returns the VM with api, the result.
func runAPI(t *testing.T, platform, global string) *jsvm.Runtime {
	t.Helper()
	vm := runMiniProgramModule(t, "api.js")
	if _, err := vm.RunString("const base = " + global + "\nconst api = module.exports.apiOf('" + platform + "', base)"); err != nil {
		t.Fatal(err)
	}
	return vm
}

func TestMiniProgramAlipayAPI(t *testing.T) {
	vm := runAPI(t, "alipay", `{
		store: {},
		getStorageSync(o) { return { data: this.store[o.key] } },
		setStorageSync(o) { this.store[o.key] = o.data },
		removeStorageSync(o) { delete this.store[o.key] },
		getStorageInfoSync() { return { keys: Object.keys(this.store) } },
		confirm(o) { o.success({ confirm: o.confirmButtonText === 'Yes' }) },
		alert(o) { o.success({}) },
		prompt(o) { this.lastPrompt = o; o.success(o.okButtonText === 'Save' ? { ok: true, inputValue: 'Holiday' } : { ok: false }) },
		showActionSheet(o) { o.success({ index: o.items.length - 1 }) },
		getClipboard(o) { o.success({ text: 'copied' }) },
		chooseImage(o) { o.success({ apFilePaths: ['a.png', 'b.png'] }) },
		loadFontFace(o) { this.lastFont = o; o.success({ status: 'loaded' }) },
		createVideoContext(id) { return { id } },
		getFileSystemManager() { return { readFileSync(o) { return { data: o.filePath + ':' + (o.encoding || 'bin') } }, writeFileSync() {} } },
		request(o) {
			this.lastReq = o
			o.success({ status: 201, headers: { 'X-Ok': '1' }, data: 'hello' })
			return { aborted: false, abort() { this.aborted = true } }
		},
	}`)
	for _, c := range []struct{ script, want string }{
		{"api.setStorageSync('k', 'v'); api.getStorageSync('k')", "v"},
		{"api.getStorageInfoSync().keys.join()", "k"},
		{"api.removeStorageSync('k'); String(api.getStorageSync('k'))", "undefined"},
		{"let r; api.showModal({ showCancel: true, confirmText: 'Yes', success: (x) => (r = x.confirm) }); String(r)", "true"},
		{"api.showModal({ showCancel: true, confirmText: 'No', success: (x) => (r = x.confirm) }); String(r)", "false"},
		{"api.showModal({ showCancel: false, confirmText: 'OK', success: (x) => (r = x.confirm) }); String(r)", "true"},
		{"let p; api.showModal({ title: 'Rename', editable: true, placeholderText: 'Name', showCancel: true, confirmText: 'Save', cancelText: 'Cancel', success: (x) => (p = x) }); [p.confirm, p.cancel, p.content, base.lastPrompt.placeholder, base.lastPrompt.okButtonText, base.lastPrompt.cancelButtonText].join(',')", "true,false,Holiday,Name,Save,Cancel"},
		{"api.showModal({ title: 'Rename', editable: true, placeholderText: 'Name', showCancel: true, confirmText: 'Discard', cancelText: 'Cancel', success: (x) => (p = x) }); [p.confirm, p.cancel, typeof p.content].join(',')", "false,true,undefined"},
		{"api.showActionSheet({ itemList: ['a', 'b'], success: (x) => (r = x.tapIndex) }); String(r)", "1"},
		{"api.getClipboardData({ success: (x) => (r = x.data) }); r", "copied"},
		{"api.chooseMedia({ count: 2, success: (x) => (r = x.tempFiles.map((f) => f.tempFilePath).join()) }); r", "a.png,b.png"},
		{"typeof api.chooseMessageFile", "undefined"},
		{"typeof api.getStorageInfoSync", "function"},
		{"let s; api.loadFontFace({ family: 'Demo', source: 'url(\"data:font/ttf;base64,AA==\")', global: true, desc: { style: 'normal', weight: '400' }, success: (x) => (s = x.status) }); [s, base.lastFont.family, base.lastFont.desc.weight, 'global' in base.lastFont].join(',')", "loaded,Demo,400,false"},
		{"api.createVideoContext('nsgo-vd-7', {}).id", "nsgo-vd-7"},
		{"api.getFileSystemManager().readFileSync('resources/a.ttf', 'base64')", "resources/a.ttf:base64"},
		{"let res; const t = api.request({ url: 'http://127.0.0.1:8080/_nsgo/events', method: 'GET', header: { 'X-NSGo-Token': 'tok' }, responseType: 'arraybuffer', enableChunked: true, success: (x) => (res = x) }); t.abort(); [base.lastReq.headers['X-NSGo-Token'], base.lastReq.dataType, base.lastReq.enableChunked, res.statusCode, res.header['X-Ok'], res.data, t.aborted].join(',')", "tok,arraybuffer,true,201,1,hello,true"},
	} {
		v, err := vm.RunString(c.script)
		if err != nil {
			t.Fatalf("%s: %v", c.script, err)
		}
		if got := v.String(); got != c.want {
			t.Errorf("%s = %q, want %q", c.script, got, c.want)
		}
	}
}

func TestMiniProgramAPIChoosesImages(t *testing.T) {
	vm := runAPI(t, "douyin", `{ chooseImage(o) { o.success({ tempFilePaths: ['x.jpg'] }) } }`)
	v, err := vm.RunString("let r; api.chooseMedia({ count: 1, success: (x) => (r = x.tempFiles[0].tempFilePath) }); r")
	if err != nil || v.String() != "x.jpg" {
		t.Fatalf("chooseMedia = %v, %v", v, err)
	}
	vm = runAPI(t, "wechat", `{ chooseMedia() {} }`)
	if v, _ := vm.RunString("api === base"); !v.ToBoolean() {
		t.Error("WeChat's APIs are not its own")
	}
}

func TestMiniProgramPixelFramesKeepTheirCanvas(t *testing.T) {
	vm := runMiniProgramModule(t, "pixels.js")
	const script = `
function equal(got, want) {
  if (got !== want) throw new Error("got " + got + ", want " + want);
}
const pixels = module.exports;
const painted = [];
let allocations = 0;
const ctx = {
  createImageData(width, height) {
    allocations++;
    return { width, height, data: new Uint8ClampedArray(width * height * 4) };
  },
  putImageData(data) { painted.push(data.data.join()); },
};
const canvas = { getContext: () => ctx };
const bytes = pixels.buffer(42, 4);
bytes.set([128, 0, 0, 128]);
pixels.show(42, 1, 1);
equal(painted.length, 0);
equal(pixels.attach(42, canvas), true);
equal(painted[0], "255,0,0,128");
equal(pixels.buffer(42, 4), bytes);
bytes.set([0, 255, 0, 255]);
pixels.show(42, 1, 1);
equal(painted[1], "0,255,0,255");
equal(allocations, 1);
// Two source changes in one setData turn can leave the mounted canvas intact.
pixels.release(42);
pixels.buffer(42, 4).set([0, 0, 255, 255]);
pixels.show(42, 1, 1);
equal(painted[2], "0,0,255,255");
// Tinting recolors opaque pixels and multiplies alpha.
pixels.show(42, 1, 1, [200, 100, 50, 128]);
equal(painted[3], "200,100,50,128");
equal(allocations, 1);
pixels.detach(42, canvas);
pixels.show(42, 1, 1);
equal(painted.length, 4);
equal(pixels.offscreen({ createOffscreenCanvas: () => canvas }, bytes, 1, 1), canvas);
equal(painted[4], "0,255,0,255");
`
	if _, err := vm.RunString(script); err != nil {
		t.Fatal(err)
	}
}

// TestMiniProgramPixelImageBindings checks that WeChat, QQ, Douyin and Alipay
// all emit pixel-image canvas markup/styles, enable bridge.pixelImages when
// createSelectorQuery is present, bind each host's 2D canvas node (including
// Douyin's tt.createSelectorQuery().in(this).node() and Alipay's onReady +
// #nsgo-px-<id> + my.createSelectorQuery().node()), and paint every rewritten
// version of a pixel buffer in order.
func TestMiniProgramPixelImageBindings(t *testing.T) {
	// 1. All four platforms write pixel-canvas markup and styles.
	for _, mp := range miniProgramPlatforms {
		t.Run("project_"+mp.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &project{Dir: t.TempDir(), Name: "Demo", ID: "dev.demo"}
			if err := writeMiniProgram(p, mp, dir, []byte("module")); err != nil {
				t.Fatal(err)
			}
			markupBytes, err := os.ReadFile(filepath.Join(dir, "components", "nsgo-node", "index."+mp.markup))
			if err != nil {
				t.Fatal(err)
			}
			markup := string(markupBytes)
			styleBytes, err := os.ReadFile(filepath.Join(dir, "components", "nsgo-node", "index."+mp.style))
			if err != nil {
				t.Fatal(err)
			}
			style := string(styleBytes)
			for _, cls := range []string{".pixel-clip", ".pixel-canvas"} {
				if !strings.Contains(style, cls) {
					t.Errorf("%s style missing %s", mp.name, cls)
				}
			}
			if mp.name == "alipay" {
				wantTag := `<canvas id="nsgo-px-{{node.id}}" class="pixel-canvas" type="2d" style="{{node.px}}" onReady="onPixelReady" />`
				if got := strings.Count(markup, wantTag); got != 2 {
					t.Errorf("alipay markup has %d pixel canvas bindings, want 2 (touch-capturing and default view branches)", got)
				}
				if got := strings.Count(markup, `<view a:if="{{node.px}}" class="fill pixel-clip">`); got != 2 {
					t.Errorf("alipay markup has %d pixel-clip wrappers, want 2", got)
				}
			} else {
				wantCond := `<view ` + mp.prefix + `if="{{node.px}}" class="fill pixel-clip">`
				if !strings.Contains(markup, wantCond) {
					t.Errorf("%s markup missing %s", mp.name, wantCond)
				}
				wantCanvas := `<canvas id="pixels" class="pixel-canvas" type="2d" style="{{node.px}}" />`
				if !strings.Contains(markup, wantCanvas) {
					t.Errorf("%s markup missing %s", mp.name, wantCanvas)
				}
			}
		})
	}

	// 2. runtime.js enables bridge.pixelImages on all four platforms when createSelectorQuery exists.
	rtSrc, err := miniprogramRuntime.ReadFile("miniprogram/common/nsgo/runtime.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, mp := range miniProgramPlatforms {
		t.Run("runtime_"+mp.name, func(t *testing.T) {
			for _, hasQuery := range []bool{true, false} {
				vm := jsvm.New()
				rtMod := vm.NewObject()
				vm.Set("module", rtMod)
				vm.Set("console", map[string]any{"log": func() {}, "warn": func() {}, "error": func() {}})
				atlas, err := vm.RunString("(function () {\n" + string(atlasJS) + "\nreturn drawAtlas;\n})()")
				if err != nil {
					t.Fatal(err)
				}
				vm.Set("require", func(call jsvm.FunctionCall) jsvm.Value {
					switch call.Argument(0).String() {
					case "./config.js":
						return vm.ToValue(map[string]any{"platform": mp.name, "wasm": "/nsgo-app/app.wasm.br", "subpackage": "nsgo-app"})
					case "./tree.js":
						v, _ := vm.RunString(`({ Tree: class { add() {} take() { return {} } typed() {} scrolled() {} } })`)
						return v
					case "./pixels.js":
						return vm.ToValue(map[string]any{"buffer": func() {}, "show": func() {}, "release": func() {}, "offscreen": func() {}, "clear": func() {}})
					case "./canvases.js":
						return vm.ToValue(map[string]any{"listen": func() {}, "clear": func() {}, "node": func() any { return nil }})
					case "./signin.js":
						return vm.ToValue(map[string]any{"available": func() bool { return false }, "signIn": func() {}})
					case "./host.js":
						return vm.ToValue(map[string]any{"createHost": func() any { return map[string]any{"apis": 0} }})
					case "./speak.js":
						return vm.ToValue(map[string]any{"createSpeaker": func() any {
							return map[string]any{"available": false, "voices": func() []any { return nil }, "start": func() {}, "stop": func() {}, "close": func() {}}
						}})
					case "./updates.js":
						return vm.ToValue(map[string]any{"updateManager": func() any { return nil }})
					case "./api.js":
						return vm.ToValue(map[string]any{"globalOf": func() any { return nil }, "apiOf": func() any { return nil }})
					case "./atlas.js":
						return atlas
					case "./random.js":
						return randomModule(t, vm)
					case "./wasm_exec.js":
						v, _ := vm.RunString(`(function (g) {
							g.Go = function () {
								this.importObject = {}
								this.run = function () {
									globalThis.__pixelImages = g.nsgoMP.pixelImages
									g.nsgoMP.ready()
									return new Promise(function () {})
								}
							}
						})`)
						return v
					}
					return jsvm.Undefined()
				})
				if _, err := vm.RunString(string(rtSrc)); err != nil {
					t.Fatal(err)
				}
				apiObj := `{}`
				if hasQuery {
					apiObj = `{ createSelectorQuery() {} }`
				}
				if _, err := vm.RunString(`
var err = null, done = false
var host = {
  api: ` + apiObj + `,
  random: function (n) { return Promise.resolve(new Uint8Array(n).fill(1)) },
  loadSubpackage: function () { return Promise.resolve() },
  instantiate: function () { return Promise.resolve({ instance: {} }) },
  device: function () { return { width: 375, height: 812 } },
  measure: function () { return 0 },
  setTimeout: function () { return 1 },
  clearTimeout: function () {},
  on: function () {},
}
module.exports.start({ setData() {} }, host).then(function (app) { app.stop(); done = true }).catch(function (e) { err = e })
`); err != nil {
					t.Fatal(err)
				}
				got, err := vm.RunString(`if (err) throw err; if (!done) throw new Error('not settled'); globalThis.__pixelImages`)
				if err != nil {
					t.Fatal(err)
				}
				if got.ToBoolean() != hasQuery {
					t.Errorf("%s (hasQuery=%v): bridge.pixelImages = %v, want %v", mp.name, hasQuery, got.ToBoolean(), hasQuery)
				}
			}
		})
	}

	pixelsSrc, err := miniprogramRuntime.ReadFile("miniprogram/common/nsgo/pixels.js")
	if err != nil {
		t.Fatal(err)
	}
	apiSrc, err := miniprogramRuntime.ReadFile("miniprogram/common/nsgo/api.js")
	if err != nil {
		t.Fatal(err)
	}
	wechatCompSrc, err := miniprogramRuntime.ReadFile("miniprogram/wechat/components/nsgo-node/index.js")
	if err != nil {
		t.Fatal(err)
	}
	alipayCompSrc, err := miniprogramRuntime.ReadFile("miniprogram/alipay/components/nsgo-node/index.js")
	if err != nil {
		t.Fatal(err)
	}

	// 3. WeChat/QQ/Douyin component binds pixels via this.createSelectorQuery().fields()
	//    or fallback tt/qq.createSelectorQuery().in(this).node() and paints every version.
	for _, tc := range []struct {
		name     string
		platform string
		script   string
	}{
		{
			name:     "qq_component_fields",
			platform: "qq",
			script: `
const frames = [];
let allocs = 0;
const canvas = {
  getContext() {
    return {
      createImageData(w, h) { allocs++; return { width: w, height: h, data: new Uint8ClampedArray(w * h * 4) }; },
      putImageData(d) { frames.push(Array.from(d.data).join(',')); },
    };
  },
};
const buf = pixels.buffer(7, 4);
buf.set([1, 2, 3, 255]);
pixels.show(7, 1, 1);
let selected = '';
const comp = Object.assign({
  data: { node: { id: 7, px: 'left:0px;top:0px;width:10px;height:10px' } },
  createSelectorQuery() {
    return {
      select(sel) {
        selected = sel;
        return {
          fields(opts) {
            if (!opts || !opts.node) throw new Error('missing node:true');
            return { exec(cb) { cb([{ node: canvas }]); } };
          },
        };
      },
    };
  },
}, compDef.methods);
compDef.lifetimes.ready.call(comp);
if (selected !== '#pixels') throw new Error('selected = ' + selected);
if (frames.length !== 1 || frames[0] !== '1,2,3,255') throw new Error('initial frame = ' + JSON.stringify(frames));
for (let v = 1; v <= 60; v++) {
  pixels.buffer(7, 4).set([v, 255 - v, v * 2, 255]);
  pixels.show(7, 1, 1);
}
if (frames.length !== 61) throw new Error('frame count = ' + frames.length);
if (frames[60] !== '60,195,120,255') throw new Error('last frame = ' + frames[60]);
if (allocs !== 1) throw new Error('allocs = ' + allocs);
// Clearing px detaches so subsequent versions do not paint.
comp.data.node = { id: 7, px: '' };
compDef.observers['node.px'].call(comp);
pixels.buffer(7, 4).set([9, 9, 9, 255]);
pixels.show(7, 1, 1);
if (frames.length !== 61) throw new Error('painted after px cleared');
// Detached component ignores a late async query result.
let pendingCb = null;
const comp2 = Object.assign({
  data: { node: { id: 8, px: 'left:0px;top:0px;width:4px;height:4px' } },
  createSelectorQuery() {
    return { select() { return { fields() { return { exec(cb) { pendingCb = cb; } }; } }; } };
  },
}, compDef.methods);
pixels.buffer(8, 4).set([5, 6, 7, 255]);
pixels.show(8, 1, 1);
compDef.lifetimes.ready.call(comp2);
compDef.lifetimes.detached.call(comp2);
pendingCb([{ node: canvas }]);
if (frames.length !== 61) throw new Error('attached after detach');
`,
		},
		{
			name:     "douyin_fallback_in_this_node",
			platform: "douyin",
			script: `
const frames = [];
let allocs = 0;
let scopedComp = null;
let selected = '';
const canvas = {
  getContext() {
    return {
      createImageData(w, h) { allocs++; return { width: w, height: h, data: new Uint8ClampedArray(w * h * 4) }; },
      putImageData(d) { frames.push(Array.from(d.data).join(',')); },
    };
  },
};
globalThis.tt = {
  createSelectorQuery() {
    return {
      in(c) {
        scopedComp = c;
        return {
          select(sel) {
            selected = sel;
            return {
              node() {
                return { exec(cb) { cb([{ node: canvas }]); } };
              },
            };
          },
        };
      },
    };
  },
};
const buf = pixels.buffer(12, 4);
buf.set([10, 20, 30, 255]);
pixels.show(12, 1, 1);
const comp = Object.assign({
  data: { node: { id: 12, px: 'left:0px;top:0px;width:16px;height:16px' } },
}, compDef.methods);
compDef.lifetimes.ready.call(comp);
if (scopedComp !== comp) throw new Error('tt.createSelectorQuery().in() did not receive component');
if (selected !== '#pixels') throw new Error('selected = ' + selected);
if (frames.length !== 1 || frames[0] !== '10,20,30,255') throw new Error('initial frame = ' + JSON.stringify(frames));
for (let v = 1; v <= 60; v++) {
  pixels.buffer(12, 4).set([v, v + 1, v + 2, 255]);
  pixels.show(12, 1, 1);
}
if (frames.length !== 61 || frames[60] !== '60,61,62,255') throw new Error('frames = ' + frames.length + ' last=' + frames[60]);
if (allocs !== 1) throw new Error('allocs = ' + allocs);
compDef.lifetimes.detached.call(comp);
pixels.buffer(12, 4).set([99, 99, 99, 255]);
pixels.show(12, 1, 1);
if (frames.length !== 61) throw new Error('painted after detach');
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := jsvm.New()
			loadMod := func(src []byte) jsvm.Value {
				m := vm.NewObject()
				m.Set("exports", vm.NewObject())
				fn, err := vm.RunString("(function (module, exports) {\n" + string(src) + "\n})")
				if err != nil {
					t.Fatal(err)
				}
				call, ok := jsvm.AssertFunction(fn)
				if !ok {
					t.Fatal("module wrapper is not a function")
				}
				if _, err := call(jsvm.Undefined(), m, m.Get("exports")); err != nil {
					t.Fatal(err)
				}
				return m.Get("exports")
			}
			pixelsExp := loadMod(pixelsSrc)
			apiExp := loadMod(apiSrc)
			vm.Set("pixels", pixelsExp)
			vm.Set("require", func(call jsvm.FunctionCall) jsvm.Value {
				switch call.Argument(0).String() {
				case "../../nsgo/pixels.js":
					return pixelsExp
				case "../../nsgo/api.js":
					return apiExp
				case "../../nsgo/config.js":
					return vm.ToValue(map[string]any{"platform": tc.platform})
				default:
					return vm.ToValue(map[string]any{"attach": func() {}, "detach": func() {}, "run": func() {}})
				}
			})
			if _, err := vm.RunString("var compDef; function Component(d) { compDef = d }"); err != nil {
				t.Fatal(err)
			}
			if _, err := vm.RunString(string(wechatCompSrc)); err != nil {
				t.Fatal(err)
			}
			if _, err := vm.RunString(tc.script); err != nil {
				t.Fatal(err)
			}
		})
	}

	// 4. Alipay component binds via onReady, unique #nsgo-px-<id>, .node(),
	//    my.createSelectorQuery fallback, branch switch (tc), and paints every version.
	t.Run("alipay_component_binding", func(t *testing.T) {
		vm := jsvm.New()
		loadMod := func(src []byte) jsvm.Value {
			m := vm.NewObject()
			m.Set("exports", vm.NewObject())
			fn, err := vm.RunString("(function (module, exports) {\n" + string(src) + "\n})")
			if err != nil {
				t.Fatal(err)
			}
			call, ok := jsvm.AssertFunction(fn)
			if !ok {
				t.Fatal("module wrapper is not a function")
			}
			if _, err := call(jsvm.Undefined(), m, m.Get("exports")); err != nil {
				t.Fatal(err)
			}
			return m.Get("exports")
		}
		pixelsExp := loadMod(pixelsSrc)
		vm.Set("pixels", pixelsExp)
		vm.Set("require", func(call jsvm.FunctionCall) jsvm.Value {
			switch call.Argument(0).String() {
			case "../../nsgo/pixels.js":
				return pixelsExp
			default:
				return vm.ToValue(map[string]any{"run": func() {}})
			}
		})
		if _, err := vm.RunString("var compDef; function Component(d) { compDef = d }"); err != nil {
			t.Fatal(err)
		}
		if _, err := vm.RunString(string(alipayCompSrc)); err != nil {
			t.Fatal(err)
		}
		const script = `
function makeCanvas(log) {
  let allocs = 0;
  return {
    allocs: () => allocs,
    getContext() {
      return {
        createImageData(w, h) { allocs++; return { width: w, height: h, data: new Uint8ClampedArray(w * h * 4) }; },
        putImageData(d) { log.push(Array.from(d.data).join(',')); },
      };
    },
  };
}
const frames1 = [];
const canvas1 = makeCanvas(frames1);
const frames2 = [];
const canvas2 = makeCanvas(frames2);
let activeCanvas = null;
const selectors = [];
const comp = Object.assign({
  data: { kaStyle: '' },
  props: { node: { id: 9, tc: false, px: 'left:0px;top:0px;width:20px;height:20px' }, onNsgo() {} },
  setData() {},
  createSelectorQuery() {
    return {
      select(sel) {
        selectors.push(sel);
        return {
          node() {
            return { exec(cb) { cb(activeCanvas ? [{ node: activeCanvas }] : [null]); } };
          },
        };
      },
    };
  },
}, compDef.methods);
comp.didMount = compDef.didMount;
comp.didUpdate = compDef.didUpdate;
comp.didUnmount = compDef.didUnmount;

pixels.buffer(9, 4).set([4, 5, 6, 255]);
pixels.show(9, 1, 1);
// 1. didMount before <canvas onReady> gets null and does not crash.
comp.didMount();
if (selectors[0] !== '#nsgo-px-9') throw new Error('selector = ' + selectors[0]);
if (frames1.length !== 0) throw new Error('painted before canvas ready');

// 2. onPixelReady binds canvas1 and paints frame 0 immediately.
activeCanvas = canvas1;
comp.onPixelReady();
if (frames1.length !== 1 || frames1[0] !== '4,5,6,255') throw new Error('frame 0 = ' + JSON.stringify(frames1));

// 3. Rewriting the buffer 60 times paints every version without reallocating ImageData.
for (let v = 1; v <= 60; v++) {
  pixels.buffer(9, 4).set([v, 100 + v, 200 - v, 255]);
  pixels.show(9, 1, 1);
}
if (frames1.length !== 61 || frames1[60] !== '60,160,140,255') throw new Error('frames1 = ' + frames1.length + ' last=' + frames1[60]);
if (canvas1.allocs() !== 1) throw new Error('canvas1 allocs = ' + canvas1.allocs());

// 4. Duplicate onPixelReady for the same canvas keeps it attached with no extra repaint.
comp.onPixelReady();
if (frames1.length !== 61 || canvas1.allocs() !== 1) throw new Error('duplicate onPixelReady repainted');

// 5. Switching node.tc (AXML branch swap) unbinds canvas1 and binds canvas2 on onPixelReady.
activeCanvas = null;
comp.props = { node: { id: 9, tc: true, px: 'left:0px;top:0px;width:20px;height:20px' }, onNsgo() {} };
comp.didUpdate();
pixels.buffer(9, 4).set([77, 88, 99, 255]);
pixels.show(9, 1, 1);
if (frames1.length !== 61) throw new Error('old canvas1 painted after tc branch switch');
activeCanvas = canvas2;
comp.onPixelReady();
if (frames2.length !== 1 || frames2[0] !== '77,88,99,255') throw new Error('canvas2 frame = ' + JSON.stringify(frames2));

// 6. Unmounting detaches canvas2.
comp.didUnmount();
pixels.buffer(9, 4).set([1, 1, 1, 255]);
pixels.show(9, 1, 1);
if (frames2.length !== 1) throw new Error('canvas2 painted after unmount');

// 7. Global my.createSelectorQuery fallback when this.createSelectorQuery is absent.
const frames3 = [];
const canvas3 = makeCanvas(frames3);
let globalSel = '';
globalThis.my = {
  createSelectorQuery() {
    return {
      select(sel) {
        globalSel = sel;
        return { node() { return { exec(cb) { cb([{ node: canvas3 }]); } }; } };
      },
    };
  },
};
const comp3 = Object.assign({
  data: { kaStyle: '' },
  props: { node: { id: 11, tc: false, px: 'left:0px;top:0px;width:8px;height:8px' }, onNsgo() {} },
  setData() {},
}, compDef.methods);
comp3.didMount = compDef.didMount;
comp3.didUnmount = compDef.didUnmount;
pixels.buffer(11, 4).set([12, 34, 56, 255]);
pixels.show(11, 1, 1);
comp3.didMount();
if (globalSel !== '#nsgo-px-11') throw new Error('global selector = ' + globalSel);
if (frames3.length !== 1 || frames3[0] !== '12,34,56,255') throw new Error('frames3 = ' + JSON.stringify(frames3));
comp3.didUnmount();
`
		if _, err := vm.RunString(script); err != nil {
			t.Fatal(err)
		}
	})
}

// TestMiniProgramCanvasNodesReachGo checks that a canvas view's node, handed over by WeChat's component, is what Go draws on: the runtime hears each arrival, a component's old node leaving after its new one arrived stays put, and the template mounts the node only for a canvas that draws on one.
func TestMiniProgramCanvasNodesReachGo(t *testing.T) {
	vm := runMiniProgramModule(t, "canvases.js")
	const script = `
function equal(got, want) {
  if (got !== want) throw new Error("got " + got + ", want " + want);
}
const canvases = module.exports;
const heard = [];
canvases.listen((id) => heard.push(id));
const first = { getContext() {} };
const second = { getContext() {} };
equal(canvases.node(7), null);
equal(canvases.attach(7, {}), false);
equal(heard.length, 0);
equal(canvases.attach(7, first), true);
equal(canvases.node(7), first);
equal(canvases.attach(7, second), true);
canvases.detach(7, first);
equal(canvases.node(7), second);
equal(heard.join(), "7,7");
canvases.detach(7, second);
equal(canvases.node(7), null);
canvases.attach(8, first);
canvases.clear();
equal(canvases.node(8), null);
canvases.attach(9, first);
equal(heard.join(), "7,7,8");
`
	if _, err := vm.RunString(script); err != nil {
		t.Fatal(err)
	}
	markup, err := miniprogramRuntime.ReadFile("miniprogram/wechat/components/nsgo-node/index.wxml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(markup), `<view wx:if="{{node.cn}}" class="fill pixel-clip">`) || !strings.Contains(string(markup), `<canvas id="drawing" class="fill" type="2d" />`) {
		t.Error("WeChat's template does not mount a canvas view's node")
	}
	component, err := miniprogramRuntime.ReadFile("miniprogram/wechat/components/nsgo-node/index.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"'node.cn'", "select('#drawing')", "canvases.attach(id, canvas)", "canvases.detach(binding.id, binding.canvas)"} {
		if !strings.Contains(string(component), want) {
			t.Errorf("WeChat's component does not hand its canvas node over: missing %s", want)
		}
	}
}

// TestMiniProgramImageTakesItsSampling checks that an image's inline CSS, which carries nearest-neighbour sampling, reaches the node both templates bind to the <image>'s style.
func TestMiniProgramImageTakesItsSampling(t *testing.T) {
	apply := runTree(t)
	first := apply(`[["c",1,"image"],["root",1],["im",1,"a.png","aspectFill","image-rendering:pixelated"]]`)
	if !strings.Contains(first, `"im":{"src":"a.png","mode":"aspectFill","s":"image-rendering:pixelated"}`) {
		t.Fatalf("root = %s", first)
	}
	if got := apply(`[["im",1,"a.png","aspectFill",""]]`); !strings.Contains(got, `"s":""`) {
		t.Fatalf("smooth image sends %s", got)
	}
	for _, name := range []string{"miniprogram/wechat/components/nsgo-node/index.wxml", "miniprogram/alipay/components/nsgo-node/index.axml"} {
		src, err := miniprogramRuntime.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), `style="{{node.im.s}}"`) {
			t.Errorf("%s does not bind the image's style", name)
		}
	}
}

func TestMiniProgramRenderingOpsVideoAndTemplates(t *testing.T) {
	// 1. tree.js carries tinted image mask CSS, selection highlights/handles, video config and video commands.
	apply := runTree(t)
	first := apply(`[
		["c",1,"view"],["root",1],
		["c",2,"image"],["i",1,2,null],
		["im",2,"a.png","aspectFit","","background-color:rgba(255,0,0,1);mask-image:url(\"a.png\");"],
		["c",3,"text"],["i",1,3,null],
		["hl",3,{"c":"rgba(0,122,255,0.22)","r":[[0,0,50,12]]}],
		["sh",1,{"c":"rgba(0,122,255,1)","s":[0,0,12],"e":[50,0,12]}],
		["c",4,"video"],["i",1,4,null],
		["vd",4,{"src":"/resources/clip.mp4","ap":true,"loop":false,"muted":true,"ctrl":true,"fit":"cover"}],
		["vc",4,[1,[["rate",1.5],["seek",3],["play"]]]]
	]`)
	for _, want := range []string{
		`"t":"background-color:rgba(255,0,0,1);mask-image:url(\"a.png\");"`,
		`"hl":{"c":"rgba(0,122,255,0.22)","r":[[0,0,50,12]]}`,
		`"sh":{"c":"rgba(0,122,255,1)","s":[0,0,12],"e":[50,0,12]}`,
		`"vd":{"src":"/resources/clip.mp4","ap":true,"loop":false,"muted":true,"ctrl":true,"fit":"cover"}`,
		`"vc":[1,[["rate",1.5],["seek",3],["play"]]]`,
	} {
		if !strings.Contains(first, want) {
			t.Fatalf("tree payload missing %s in %s", want, first)
		}
	}
	rotatedSH := apply(`[["sh",1,{"c":"rgba(0,122,255,1)","s":[134,4,12,90],"e":[134,24,12,90]}]]`)
	if want := `"root.sh":{"c":"rgba(0,122,255,1)","s":[134,4,12,90],"e":[134,24,12,90]}`; !strings.Contains(rotatedSH, want) {
		t.Fatalf("tree rotated sh payload = %s, want %s", rotatedSH, want)
	}

	// Verify both WeChat index.wxs and Alipay index.sjs selHandle() omit transform
	// for 3-element tuples and emit transform:rotate(...) for 4-element tuples.
	for _, tc := range []struct {
		file    string
		replace string
	}{
		{"miniprogram/wechat/components/nsgo-node/index.wxs", "module.exports = "},
		{"miniprogram/alipay/components/nsgo-node/index.sjs", "export default "},
	} {
		src, err := miniprogramRuntime.ReadFile(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		svm := jsvm.New()
		script := strings.Replace(string(src), tc.replace, "var m = ", 1) + `
var plain = m.selHandle([20, 10, 12])
if (plain !== 'left:6px;top:-4px;width:28px;height:40px;') {
  throw new Error('plain selHandle = ' + plain)
}
var rot = m.selHandle([134, 4, 12, 90])
if (rot !== 'left:120px;top:-10px;width:28px;height:40px;transform:rotate(90deg);') {
  throw new Error('rotated selHandle = ' + rot)
}
`
		if _, err := svm.RunString(script); err != nil {
			t.Fatalf("%s selHandle check failed: %v", tc.file, err)
		}
	}

	// 2. video.js executes queued VideoContext commands in order.
	vm := jsvm.New()
	module := vm.NewObject()
	vm.Set("module", module)
	vm.Set("require", func(call jsvm.FunctionCall) jsvm.Value {
		switch call.Argument(0).String() {
		case "./config.js":
			return vm.ToValue(map[string]any{"platform": "wechat"})
		case "./api.js":
			return vm.ToValue(map[string]any{
				"globalOf": func() any { return nil },
				"apiOf":    func() any { return nil },
			})
		}
		return jsvm.Undefined()
	})
	src, err := miniprogramRuntime.ReadFile("miniprogram/common/nsgo/video.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(string(src)); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(`
		const log = [];
		const comp = { tag: 'c' };
		const api = {
			createVideoContext(id, c) {
				log.push('ctx:' + id + ':' + (c === comp));
				return {
					playbackRate(r) { log.push('rate:' + r); },
					seek(s) { log.push('seek:' + s); },
					play() { log.push('play'); },
					pause() { log.push('pause'); },
				};
			},
		};
		if (!module.exports.run(9, comp, [['rate', 1.25], ['seek', 4.5], ['play'], ['pause']], api)) {
			throw new Error('video.run returned false');
		}
		const got = log.join(',');
		if (got !== 'ctx:nsgo-vd-9:true,rate:1.25,seek:4.5,play,pause') {
			throw new Error('got ' + got);
		}
	`); err != nil {
		t.Fatal(err)
	}

	// 3. All 4 mini-program platforms emit video.js and valid tint, selection, and <video> markup.
	for _, mp := range miniProgramPlatforms {
		t.Run(mp.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &project{Dir: t.TempDir(), Name: "Demo", ID: "dev.demo"}
			if err := writeMiniProgram(p, mp, dir, []byte("module")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "nsgo", "video.js")); err != nil {
				t.Fatalf("missing nsgo/video.js: %v", err)
			}
			markupBytes, err := os.ReadFile(filepath.Join(dir, "components", "nsgo-node", "index."+mp.markup))
			if err != nil {
				t.Fatal(err)
			}
			markup := string(markupBytes)
			for _, want := range []string{"tint-mask", "node.im.t", "<video", "nsgo-vd-{{node.id}}", "sel-rect", "sel-handle", "onSelHandle", "onVideoPlay", "onVideoPause", "onVideoEnd", "onVideoTime", "onVideoError"} {
				if !strings.Contains(markup, want) {
					t.Errorf("%s markup missing %q", mp.name, want)
				}
			}
		})
	}
}

func TestMiniProgramDevBuildWiring(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":  "module mpdevprobe\n\ngo 1.26\n",
		"main.go": "package main\nfunc main() {}\n",
	})
	srv, err := startDevServer("", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.close()

	env := []string{"GOOS=js", "GOARCH=wasm"}
	t.Run("dev flags reach mini program builds", func(t *testing.T) {
		p := &project{Dir: dir, Name: "MP Probe", ID: "dev.nsgo.mpprobe", Version: "1.0.0"}
		p.Dev.Target = "miniprogram_wechat"
		opts := devOptions{
			server:    srv,
			devtools:  true,
			highlight: true,
			layout:    "bounds,grid=4",
			trace:     true,
		}
		p.prepareDev(opts)
		if _, err := sessionFor(p, opts); err != nil {
			t.Fatalf("sessionFor: %v", err)
		}
		configureMiniProgramDev(p, opts)

		cmd, done, err := goBuildCommand(t.Context(), p, filepath.Join(dir, "app.wasm"), env, buildExtra{tags: miniprogramTags}, miniProgramLdflags(p)...)
		if err != nil {
			t.Fatal(err)
		}
		defer done()

		ti := slices.Index(cmd.Args, "-tags")
		if ti < 0 {
			t.Fatalf("missing -tags in %q", cmd.Args)
		}
		tags := strings.Split(cmd.Args[ti+1], ",")
		for _, want := range []string{"nsgominiprogram", "nsgo_noshader", "nsgodev"} {
			if !slices.Contains(tags, want) {
				t.Errorf("tags %q missing %q", tags, want)
			}
		}

		li := slices.Index(cmd.Args, "-ldflags")
		if li < 0 {
			t.Fatalf("missing -ldflags in %q", cmd.Args)
		}
		ldflags := cmd.Args[li+1]
		for _, want := range []string{
			"-X 'github.com/nsgo-dev/nsgo/internal/dev.devServer=" + srv.url() + "'",
			"-X github.com/nsgo-dev/nsgo/internal/dev.devDevtools=1",
			"-X github.com/nsgo-dev/nsgo/internal/dev.devHighlight=1",
			"-X github.com/nsgo-dev/nsgo/internal/dev.devLayout=bounds,grid=4",
			"-X github.com/nsgo-dev/nsgo/internal/dev.devTrace=1",
			"-s -w",
		} {
			if !strings.Contains(ldflags, want) {
				t.Errorf("ldflags %q missing %q", ldflags, want)
			}
		}
		if strings.Contains(ldflags, "appRelease=1") {
			t.Errorf("dev mini program ldflags set appRelease=1: %q", ldflags)
		}
		if strings.Contains(strings.Join(cmd.Args, " "), srv.token) {
			t.Errorf("dev token leaked onto command line: %q", cmd.Args)
		}

		oi := slices.Index(cmd.Args, "-overlay")
		if oi < 0 {
			t.Fatalf("missing -overlay for dev token in %q", cmd.Args)
		}
		ovData, err := os.ReadFile(cmd.Args[oi+1])
		if err != nil {
			t.Fatal(err)
		}
		var ov struct {
			Replace map[string]string `json:"Replace"`
		}
		if err := json.Unmarshal(ovData, &ov); err != nil {
			t.Fatal(err)
		}
		var tokenFile string
		for dst, src := range ov.Replace {
			if filepath.Base(dst) == "zz_nsgo_devtoken.go" {
				tokenFile = src
				break
			}
		}
		if tokenFile == "" {
			t.Fatalf("overlay %v missing zz_nsgo_devtoken.go", ov.Replace)
		}
		tokenSrc, err := os.ReadFile(tokenFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(tokenSrc), srv.token) {
			t.Errorf("zz_nsgo_devtoken.go does not carry the run token")
		}
	})

	t.Run("release build omits dev client and token", func(t *testing.T) {
		p := &project{Dir: dir, Name: "MP Probe", ID: "dev.nsgo.mpprobe", Version: "1.0.0"}
		p.Dev.Target = "miniprogram_wechat"
		opts := devOptions{
			server:    srv,
			release:   true,
			devtools:  true,
			highlight: true,
			layout:    "bounds",
		}
		p.prepareDev(opts)
		configureMiniProgramDev(p, opts)

		cmd, done, err := goBuildCommand(t.Context(), p, filepath.Join(dir, "app.wasm"), env, buildExtra{tags: miniprogramTags}, miniProgramLdflags(p)...)
		if err != nil {
			t.Fatal(err)
		}
		defer done()

		ti := slices.Index(cmd.Args, "-tags")
		if ti < 0 {
			t.Fatalf("missing -tags in %q", cmd.Args)
		}
		tags := strings.Split(cmd.Args[ti+1], ",")
		if slices.Contains(tags, "nsgodev") {
			t.Errorf("release tags %q unexpectedly include nsgodev", tags)
		}
		li := slices.Index(cmd.Args, "-ldflags")
		if li < 0 {
			t.Fatalf("missing -ldflags in %q", cmd.Args)
		}
		ldflags := cmd.Args[li+1]
		if !strings.Contains(ldflags, "appRelease=1") || !strings.Contains(ldflags, "-s -w") {
			t.Errorf("release ldflags %q missing appRelease=1 or -s -w", ldflags)
		}
		for _, forbidden := range []string{"devServer", "devDevtools", "devHighlight", "devLayout", "devTrace"} {
			if strings.Contains(ldflags, forbidden) {
				t.Errorf("release ldflags %q unexpectedly include %q", ldflags, forbidden)
			}
		}
		if slices.Contains(cmd.Args, "-overlay") {
			t.Errorf("release build unexpectedly added -overlay: %q", cmd.Args)
		}
	})
}

// TestMiniProgramGameWarning checks that a game built for a mini program that shows canvases as pictures is warned, naming those platforms, and that WeChat's, which draws on canvas nodes, and apps that are no games are not.
func TestMiniProgramGameWarning(t *testing.T) {
	game := &project{Game: true}
	for _, mp := range miniProgramPlatforms {
		got := miniProgramGameWarning(game, mp)
		if mp.name == "wechat" {
			if got != "" {
				t.Errorf("WeChat warns %q", got)
			}
			continue
		}
		if !strings.Contains(got, "QQ, Alipay and Douyin mini programs show a canvas as a picture") || !strings.Contains(got, "miniprogram_"+mp.name) {
			t.Errorf("%s warns %q", mp.name, got)
		}
		if w := miniProgramGameWarning(&project{}, mp); w != "" {
			t.Errorf("%s warns an app that is no game: %q", mp.name, w)
		}
	}
}

// TestMiniProgramGameCanvasWarning checks that build and dev print miniProgramGameWarning once for each mini program a game targets that shows canvases as pictures, and never for WeChat, an app that is no game or a mini game.
func TestMiniProgramGameCanvasWarning(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	t.Setenv("GOWORK", "off")
	for _, tc := range []struct {
		name, target string
		game, dev    bool
		want         int
	}{
		{name: "game on all mini programs", target: "miniprogram", game: true, want: len(miniProgramPlatforms) - 1},
		{name: "ordinary mini program", target: "miniprogram_wechat"},
		{name: "mini game", target: "minigame_wechat", game: true},
		{name: "dev game on WeChat", target: "miniprogram_wechat", game: true, dev: true},
		{name: "dev game on QQ", target: "miniprogram_qq", game: true, dev: true, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			config := "name: Canvas Probe\nbuild:\n  targets: [" + tc.target + "]\n"
			if tc.game {
				config += "game: true\n"
			}
			writeFiles(t, dir, map[string]string{
				"nsgo.yaml": config,
				"go.mod":    "module example.com/canvasprobe\n\ngo 1.27.5\n",
				"main.go":   "package main\nfunc main() {}\n",
			})
			p, err := load(dir)
			if err != nil {
				t.Fatal(err)
			}
			out := captureStderr(t, func() {
				if tc.dev {
					mp, _ := miniProgramPlatformOf(tc.target)
					err = miniprogramSession(mp, devOptions{}).build(t.Context(), p)
				} else {
					err = buildAll(t.Context(), p)
				}
			})
			if err != nil {
				t.Fatalf("build: %v\n%s", err, out)
			}
			warnings := 0
			for line := range strings.Lines(out) {
				if !strings.Contains(line, "slideshow") {
					continue
				}
				warnings++
				for _, want := range []string{"warn", "PNG", "minigame_wechat", "minigame_douyin"} {
					if !strings.Contains(line, want) {
						t.Errorf("canvas warning %q does not mention %q", strings.TrimSpace(line), want)
					}
				}
			}
			if warnings != tc.want {
				t.Errorf("got %d canvas warnings, want %d:\n%s", warnings, tc.want, out)
			}
		})
	}
}

// A plugin that refuses a mini program, as one whose code mini programs cannot run does, ends the build with its refusal.
func TestMiniProgramBuildStopsAtAPluginRefusal(t *testing.T) {
	ctx, _ := fakePlugins(t, func(req toolplugin.Request) (toolplugin.Response, string) {
		if req.Hook == toolplugin.Build && slices.Contains(req.Tags, "nsgominiprogram") {
			return toolplugin.Response{}, "mini programs run Go apps alone"
		}
		return toolplugin.Response{}, ""
	})
	p, err := load(pluginApp(t, "", nil))
	if err != nil {
		t.Fatal(err)
	}
	p.Release = true
	wechat, _ := miniProgramPlatformOf("miniprogram_wechat")
	err = buildMiniProgram(ctx, p, wechat, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "plugin fake: mini programs run Go apps alone") {
		t.Fatalf("buildMiniProgram err = %v, want the plugin's refusal", err)
	}
}

func TestMiniProgramBuildTagUnsupportedChecks(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm", fullmatrix.Tags)
	t.Parallel()
	keyOnNSGo(t, "js/wasm")
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"shaders_nsgo_noshader", []string{"test", "-tags=nsgo_noshader", "-run", "^TestShadersReportErrUnsupported$", "./core"}},
		{"chat_effort_nsgo_noshader", []string{"test", "-tags=nsgo_noshader", "-run", "^TestEffort", "./ui/chat"}},
		{"woff_nsgo_nowoff", []string{"test", "-tags=nsgo_nowoff", "-run", "^TestWOFFIsRefusedWithoutItsDecoder$", "./internal/driver"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), "go", tc.args...)
			cmd.Dir = repoRoot
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go %s failed: %v\n%s", strings.Join(tc.args, " "), err, out)
			}
		})
	}
}
