package harmony

import (
	"strings"
	"testing"

	"github.com/evanw/esbuild/pkg/api"
	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/jsvm"
)

// arkStub stands in for the ArkUI the Renderer writes to: FrameNodes that keep the attributes they were given, and touch, a port of arkui_ace_engine's FrameNode::TouchTest (hit test modes, enabled, sibling and descendant blocking) that returns the views whose onClick a tap reaches, innermost first; ArkUI's exclusive recognizer group gives the tap to the first.
const arkStub = `
const names = (o) => new Proxy(o, { get: (t, k) => k in t ? t[k] : String(k) });
const HitTestMode = names({}), Color = names({}), Visibility = names({}), Alignment = names({}), TextAlign = names({}),
  TextOverflow = names({}), InputType = names({}), FontStyle = names({}), ScrollDirection = names({}), BarState = names({}), Curve = names({}),
  TextDecorationType = names({}), TextDecorationStyle = names({}), CopyOptions = names({});
const curves = { springMotion: (response, dampingFraction) => ({ kind: 'springMotion', response, dampingFraction }) };
const $r = (s) => '$r(' + s + ')';
const KIND_TEXT = 2, KIND_INPUT = 3, KIND_SCROLL = 4, KIND_IMAGE = 5, KIND_MODAL = 6, KIND_CANVAS = 7, KIND_WEB = 8, KIND_VIDEO = 9, KIND_NATIVE = 10;
const vp2px = (n) => n, fontFeatureOf = (own) => own ? 'own' : 'system', clipPathCommands = (c) => c.join(','), setViewPixels = () => {}, viewPixels = new Map();
const canInsertInput = () => true, fitOf = (f) => f, interpolationOf = (n) => n;
class PathShape { constructor(o) { this.o = o; } }
class FakeNode {
  constructor(type) {
    this.type = type; this.kids = []; this.attrs = {}; this.handlers = {};
    const self = this;
    this.commonAttribute = new Proxy({}, { get: (t, k) => (...a) => {
      if (typeof a[0] === 'function') self.handlers[k] = a[0]; else self.attrs[k] = a[0];
      return self.commonAttribute;
    } });
  }
  initialize(...a) { this.inits = (this.inits || []).concat([a]); if (this.type === 'Scroll') { this.scroller = a[0]; } }
  appendChild(c) { this.kids.push(c); c.parent = this; }
  getParent() { return this.parent || null; }
  getPreviousSibling() { const k = this.parent.kids, i = k.indexOf(this); return i > 0 ? k[i - 1] : null; }
  removeChild(c) { this.kids = this.kids.filter((k) => k !== c); }
  getChild(i) { return i < this.kids.length ? this.kids[i] : null; }
  getChildrenCount() { return this.kids.length; }
  insertChildAfter(c, after) { c.parent = this; this.kids.splice(after === null ? 0 : this.kids.indexOf(after) + 1, 0, c); }
}
const typeNode = { createNode: (ui, type) => new FakeNode(type), getAttribute: (n) => n.commonAttribute };
class Scroller {
  constructor() { this.x = 0; this.y = 0; this.calls = []; }
  currentOffset() { return { xOffset: this.x, yOffset: this.y }; }
  scrollTo(o) { this.calls.push(o); this.x = o.xOffset; this.y = o.yOffset; }
}
class TextInputController { setTextSelection() {} caretPosition() {} }
const sent = [];
const host = { send: (...a) => sent.push(a), scrolled() {}, zoomed() {} };
function touch(n, x, y, out) {
  const a = n.attrs, mode = a.hitTestBehavior || 'Default';
  if (a.enabled === false || a.visibility === 'Hidden') return 'out';
  const p = a.position || { x: 0, y: 0 }, lx = x - p.x, ly = y - p.y;
  const inside = lx >= 0 && ly >= 0 && lx < a.width && ly < a.height;
  if (a.clip === true && !inside) return 'out';
  let consumed = false, stop = false;
  if (mode !== 'Block' && mode !== 'BLOCK_DESCENDANTS') {
    const o = n.scroller ? n.scroller.currentOffset() : { xOffset: 0, yOffset: 0 };
    for (let i = n.kids.length - 1; i >= 0; i--) {
      const c = n.kids[i], r = touch(c, lx + o.xOffset, ly + o.yOffset, out), cm = c.attrs.hitTestBehavior || 'Default';
      if (r === 'out') continue;
      consumed = true;
      if (r === 'stop') { stop = true; if (cm === 'Block' || cm === 'Default') break; }
      if (r === 'bubble' && cm === 'Default') break;
    }
  }
  let result = consumed ? (stop ? 'stop' : 'bubble') : mode === 'Block' ? 'stop' : mode === 'BLOCK_DESCENDANTS' ? 'bubble' : 'out';
  if (!stop && mode !== 'None' && mode !== 'BLOCK_DESCENDANTS' && inside) {
    if (n.handlers.onClick) out.push(() => n.handlers.onClick({ x: lx, y: ly }));
    if (result === 'out') result = 'bubble';
  }
  return result;
}
`

const arkDriver = `
host.tree = new Tree();
const renderer = new Renderer();
renderer.host = host;
host.renderer = renderer;
const rootNode = new FakeNode('Stack');
rootNode.commonAttribute.width(400).height(800);
const animateCalls = [];
renderer.attach({
  getFocusController: () => ({ requestFocus() {}, clearFocus() {} }),
  animateTo: (param, fn) => { animateCalls.push(param); fn(); }
}, rootNode);
const batch = (...ops) => { renderer.apply(JSON.stringify(ops)); };
const errors = [];
// view is the ops of a view at a frame under parent, pressable when press.
const view = (id, parent, x, y, w, h, press, kind) => {
  const ops = [['c', id, kind || 1], ['f', id, x, y, w, h]];
  if (press) ops.push(['e', id, true, false]);
  ops.push(parent ? ['i', id, parent, 0] : ['root', id]);
  return ops;
};
const pointer = (id, mode, disabled) => ['vp', id, '', mode, '', '', !!disabled, 'auto', false];
// tap returns the id the engine hears a press on, 0 for none.
const tap = (x, y) => {
  sent.length = 0;
  const out = [];
  touch(rootNode, x, y, out);
  if (out.length > 0) out[0]();
  const t = sent.find((s) => s[0] === 'tap');
  return t ? t[1] : 0;
};
`

// arkRenderer runs Index.ets's own VNode, Tree, Renderer and Styled classes over arkStub.
func arkRenderer(t *testing.T) *jsvm.Runtime {
	t.Helper()
	data, err := templates.ReadFile("templates/entry/src/main/ets/pages/Index.ets")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	cut := func(from, to string) string {
		i := strings.Index(src, from)
		if i < 0 {
			t.Fatalf("Index.ets has no %q", from)
		}
		j := strings.Index(src[i:], to)
		if j < 0 {
			t.Fatalf("Index.ets has no %q after %q", to, from)
		}
		return src[i : i+j]
	}
	code := arkStub + cut("\nclass VNode {", "\n// Bridge is what") + cut("\nfunction layoutCurve(", "\n// RenderController gives") + arkDriver
	js := api.Transform(code, api.TransformOptions{Loader: api.LoaderTS})
	if len(js.Errors) > 0 {
		t.Fatal(js.Errors)
	}
	vm := jsvm.New()
	if _, err := vm.RunString("var console = { error: (m) => { throw new Error(m) }, info() {}, warn() {} };\n" + string(js.Code)); err != nil {
		t.Fatal(err)
	}
	return vm
}

func TestRendererAppliesOps(t *testing.T) {
	for _, tc := range []struct{ name, script, want string }{
		{"control: a press reaches the front view", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,100,true), ...view(3,1,0,0,100,100,true)); tap(50,50) + ',' + tap(200,50)`, "3,2"},
		{"control: a plain view covers what is behind", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,100,true), ...view(3,1,0,0,100,100)); '' + tap(50,50)`, "0"},
		{"pointer events none keeps children from presses", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,100,true), ...view(3,1,0,0,400,100), ...view(4,3,0,0,100,100,true), pointer(3,1)); '' + tap(50,50)`, "2"},
		{"box-none takes no press itself", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,100,true), ...view(3,1,0,0,400,100,true), pointer(3,2)); '' + tap(50,50)`, "2"},
		{"box-only takes its children's presses", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,100,true), ...view(3,2,0,0,100,100,true), pointer(2,3)); '' + tap(50,50)`, "2"},
		{"pointer events go back to auto", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,100,true), pointer(2,1)); batch(pointer(2,0)); '' + tap(50,50)`, "2"},
		{"a sticky cell pins at its scroll view's top", `renderer.safeTop = 38; batch(...view(1,0,0,0,400,800), ...view(2,1,0,100,400,600,false,4), ['ss',2,400,2000], ...view(3,2,0,0,400,40)); batch(['sticky',2,'[{"c":3,"s":0,"e":1000}]']); renderer.scrollers.get(2).y = 100; renderer.pinSticky(2); '' + renderer.nodes.get(3).attrs.position.y`, "100"},
		{"a sticky cell pins below the status bar", `renderer.safeTop = 38; batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,600,false,4), ['ss',2,400,2000], ...view(3,2,0,0,400,40)); batch(['sticky',2,'[{"c":3,"s":0,"e":1000}]']); renderer.scrollers.get(2).y = 100; renderer.pinSticky(2); '' + renderer.nodes.get(3).attrs.position.y`, "138"},
		{"zoomed content keeps its size", `batch(...view(1,0,0,0,400,800,false,4), ['ss',1,400,2000], ['sc',1,false,false,false,false,64,1,3,1,true]); batch(['zoom',1,2,0,0]); batch(['sc',1,false,true,false,false,64,1,3,1,true]); '' + renderer.contents.get(1).attrs.height`, "4000"},
		{"a changed placeholder is shown", `const ph = (s) => ['in',2,s,16,400,'','',false,false,0,0,400,40,false,false,0,0,0,0,0,'',false,0,0]; batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,40,false,3), ph('one'), ['iv',2,'']); batch(ph('two')); const n = renderer.nodes.get(2); '' + n.inits[n.inits.length-1][0].placeholder`, "two"},
		{"a plain text that gains spans shows them", `renderer.leaf = (v) => { renderer.leaves.set(v.id, { update() {}, dispose() {} }); return new FakeNode('Leaf'); };
			batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,40,false,2), ...view(3,1,0,0,400,40), ['t',2,'ab',16,400,false,'','#000',0,0,0,0]); batch(['t',2,'new',16,400,false,'','#000',0,0,0,0], ['tr',2,'[{"t":"new"}]']); renderer.nodes.get(1).kids.map((n) => n.type).join(',')`, "Leaf,Stack"},
		{"an image that turns from a URL to bytes shows them", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,40,40,false,5), ['im',2,'https://a/b.png','cover','',false]); let made = 0; renderer.leaf = () => { made++; return new FakeNode('Stack'); }; batch(['im',2,'','cover','AAAA',false]); '' + (made > 0 || renderer.leaves.has(2))`, "true"},
		{"a pinch takes the front scroll view", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,800,false,4), ...view(3,1,0,0,400,800,false,6), ...view(4,3,0,0,400,400,false,4)); '' + host.tree.scrollNodeAt(1,100,100,0) + ',' + host.tree.scrollNodeAt(1,100,500,0)`, "4,0"},
		{"a plain text takes its family, slant and line height", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,40,false,2), ['t',2,'ab',16,400,true,'Serif','#000',24,0,0,0]); const a = renderer.nodes.get(2).attrs; [a.fontFamily, a.fontStyle, a.lineHeight, a.maxLines].join(',')`, "Serif,Italic,24,Infinity"},
		{"a text and an input draw their font's own Han forms until they no longer do", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,40,false,2), ...view(3,1,0,40,400,40,false,3), ['t',2,'ab',16,400,false,'JP','#000',0,0,0,0,0,0,'',0,true], ['in',3,'ph',16,400,'#000','',false,false,0,0,400,40,false,false,0,0,0,0,false,'JP',true,0,0,0,0,true]); const f = () => [2,3].map((id) => renderer.nodes.get(id).attrs.fontFeature).join(); const own = f(), ph = renderer.nodes.get(3).attrs.placeholderFont; batch(['t',2,'ab',16,400,false,'JP','#000',0,0,0,0,0,0,'',0,false], ['in',3,'ph',16,400,'#000','',false,false,0,0,400,40,false,false,0,0,0,0,false,'JP',true,0,0,0,0,false]); [own, ph.family, ph.style, f()].join()`, "own,own,JP,Italic,system,system"},
		{"a plain text forwards decoration style, color, thickness and clear", `batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,40,false,2), ['t',2,'ab',14,400,false,'','#111',0,0,0,0,1,5,'rgba(255,0,0,1)',2]); const d1 = JSON.stringify(renderer.nodes.get(2).attrs.decoration); batch(['t',2,'ab',14,400,false,'','#111',0,0,0,0,2,2,'',0]); const d2 = JSON.stringify(renderer.nodes.get(2).attrs.decoration); batch(['t',2,'ab',14,400,false,'','#111',0,0,0,0,0,0,'',0]); d1 + '|' + d2 + '|' + renderer.nodes.get(2).attrs.decoration.type`, `{"type":"Underline","color":"rgba(255,0,0,1)","style":"WAVY","thicknessScale":2}|{"type":"LineThrough","color":"#111","style":"DOUBLE","thicknessScale":1}|None`},
		{"a scroll view takes its behavior", `batch(...view(1,0,0,0,400,800,false,4), ['sc',1,false,false,false,false,64,1,1,1,true,true,true], ['so',1,0,50,true]); const n = renderer.nodes.get(1); [n.attrs.enableScrollInteraction, n.attrs.enablePaging, renderer.scrollers.get(1).calls[0].animation].join(',')`, "false,true,true"},
		{"an input applies caret and selection highlight colors and resets to defaults", `const inp = (caret, sel) => ['in',2,'ph',16,400,'#000','',false,false,0,0,400,40,false,false,0,0,0,0,false,'',false,0,0,0,0,false,caret,sel];
			batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,40,false,3), inp('rgba(255,0,0,1)','rgba(37,99,235,0.2)'), ['vp',2,'field',0,'','',false,'auto',false,false,0,false,'','']);
			const a = renderer.nodes.get(2).attrs;
			const first = a.caretColor + '|' + a.selectedBackgroundColor;
			batch(inp('rgba(0,0,1,0)','rgba(0,0,1,0)'));
			const hidden = a.caretColor + '|' + a.selectedBackgroundColor;
			batch(inp('',''));
			first + ';' + hidden + ';' + a.caretColor + '|' + a.selectedBackgroundColor`, `rgba(255,0,0,1)|rgba(37,99,235,0.2);rgba(0,0,1,0)|rgba(0,0,1,0);$r(sys.color.brand)|$r(sys.color.ohos_id_color_text_highlight_bg)`},
		{"a selectable text applies copyOption and selection colors, follows areas and responders, and resets", `const vp = (id, area, mode, resp, bg, handle) => ['vp',id,'',0,'','',false,'auto',false,area,mode,resp,bg,handle];
			batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,400,200), ...view(3,2,0,0,400,40,false,2), ['t',3,'hello',16,400,false,'','#000',0,0,0,0], ...view(4,2,0,40,400,40,false,2), ['t',4,'off',16,400,false,'','#000',0,0,0,0], vp(2,true,0,false,'',''), vp(3,false,0,false,'rgba(37,99,235,0.2)','rgba(37,99,235,1)'), vp(4,false,2,false,'',''));
			const a3 = renderer.nodes.get(3).attrs, a4 = renderer.nodes.get(4).attrs;
			const s1 = [a3.copyOption, a3.selectedBackgroundColor, a3.caretColor, a4.copyOption].join('|');
			batch(vp(2,true,0,true,'',''));
			const s2 = a3.copyOption;
			batch(vp(2,false,0,false,'',''), vp(3,false,1,false,'rgba(0,0,1,0)','rgba(0,0,1,0)'));
			const s3 = [a3.copyOption, a3.selectedBackgroundColor, a3.caretColor].join('|');
			batch(vp(3,false,0,false,'',''));
			const s4 = [a3.copyOption, a3.selectedBackgroundColor, a3.caretColor].join('|');
			[s1, s2, s3, s4].join(';')`, `LocalDevice|rgba(37,99,235,0.2)|rgba(37,99,235,1)|None;None;LocalDevice|rgba(0,0,1,0)|rgba(0,0,1,0);None|$r(sys.color.ohos_id_color_text_highlight_bg)|$r(sys.color.brand)`},
		{"per-corner radii and per-side borders apply, update and reset cleanly", `
			const st = (id, r, bw, bc, clip) => ['s',id,'',r,bw,bc,1,false,!!clip,0,0,1,1,0,0,false];
			batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,200,100), st(2,[12,12,0,0],[0,0,1,0],['','','rgba(200,200,200,1)',''],true));
			const a = renderer.nodes.get(2).attrs;
			const s1 = JSON.stringify([a.borderRadius, a.border, a.clip]);
			batch(st(2,[2,4,6,8],[1,2,3,4],['#f00','#0f0','#00f','#ff0'],true));
			const s2 = JSON.stringify([a.borderRadius, a.border]);
			batch(st(2,[2,4,6,8],2,['#f00','#0f0','#00f','#ff0'],true));
			const s3 = JSON.stringify(a.border);
			batch(st(2,8,[1,0,0,0],'#111',false));
			const s4 = JSON.stringify([a.borderRadius, a.border, a.clip]);
			batch(st(2,0,0,'',false));
			const s5 = JSON.stringify([a.borderRadius, a.border]);
			[s1, s2, s3, s4, s5].join('|')`,
			`[{"topLeft":12,"topRight":12,"bottomRight":0,"bottomLeft":0},{"width":{"top":0,"right":0,"bottom":1,"left":0},"color":{"top":"Transparent","right":"Transparent","bottom":"rgba(200,200,200,1)","left":"Transparent"}},true]|[{"topLeft":2,"topRight":4,"bottomRight":6,"bottomLeft":8},{"width":{"top":1,"right":2,"bottom":3,"left":4},"color":{"top":"#f00","right":"#0f0","bottom":"#00f","left":"#ff0"}}]|{"width":2,"color":{"top":"#f00","right":"#0f0","bottom":"#00f","left":"#ff0"}}|[8,{"width":{"top":1,"right":0,"bottom":0,"left":0},"color":"#111"},false]|[0,{"width":0,"color":"Transparent"}]`},
		{"a text input applies per-corner radii, per-side borders, per-side padding and resets", `
			const st = (id, r, bw, bc) => ['s',id,'#fff',r,bw,bc,1,false,false,0,0,1,1,0,0,false];
			const inp = (id) => ['in',id,'ph',16,400,'#000','',false,false,10,8,176,22,false,false,0,0,0,0,false,'',false,0,0,0,0,false,'',''];
			batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,200,40,false,3), inp(2), st(2,[8,8,0,0],[1,2,3,4],['#f00','#0f0','#00f','#ff0']));
			const a = renderer.nodes.get(2).attrs;
			const s1 = JSON.stringify([a.borderRadius, a.border, a.padding]);
			batch(st(2,0,[0,0,2,0],['','','#333','']));
			const s2 = JSON.stringify([a.borderRadius, a.border, a.padding]);
			batch(st(2,6,0,''));
			const s3 = JSON.stringify([a.borderRadius, a.border, a.padding]);
			[s1, s2, s3].join('|')`,
			`[{"topLeft":8,"topRight":8,"bottomRight":0,"bottomLeft":0},{"width":{"top":1,"right":2,"bottom":3,"left":4},"color":{"top":"#f00","right":"#0f0","bottom":"#00f","left":"#ff0"}},{"top":7,"left":6,"right":12,"bottom":7}]|[0,{"width":{"top":0,"right":0,"bottom":2,"left":0},"color":{"top":"Transparent","right":"Transparent","bottom":"#333","left":"Transparent"}},{"top":8,"left":10,"right":14,"bottom":8}]|[6,{"width":0,"color":"Transparent"},{"top":8,"left":10,"right":14,"bottom":10}]`},
		{"unchanged per-corner radii and per-side borders skip redundant attribute writes", `
			const st = (id, r, bw, bc) => ['s',id,'',r,bw,bc,1,false,false,0,0,1,1,0,0,false];
			batch(...view(1,0,0,0,400,800), ...view(2,1,0,0,100,50), st(2,[4,8,12,16],[1,2,3,4],['#1','#2','#3','#4']));
			const n = renderer.nodes.get(2);
			let rWrites = 0, bWrites = 0;
			const orig = n.commonAttribute;
			n.commonAttribute = new Proxy(orig, { get: (t, k) => (...args) => {
				if (k === 'borderRadius') rWrites++;
				if (k === 'border') bWrites++;
				return orig[k](...args);
			} });
			batch(st(2,[4,8,12,16],[1,2,3,4],['#1','#2','#3','#4']));
			const same = rWrites + ',' + bWrites;
			batch(st(2,[4,8,12,0],[1,2,3,4],['#1','#2','#3','#4']));
			const oneCorner = rWrites + ',' + bWrites;
			batch(st(2,[4,8,12,0],[1,2,3,4],['#1','#2','#3','#5']));
			const oneColor = rWrites + ',' + bWrites;
			[same, oneCorner, oneColor].join('|')`, `0,0|1,0|1,1`},
		{"LayoutSpring maps to curves.springMotion with response and dampingFraction instead of Curve.Friction", `
			batch(...view(1,0,0,0,400,800), ...view(2,1,10,20,100,50));
			animateCalls.length = 0;
			batch(['la',0,400,4,0.35,0.65], ['c',3,1], ['f',3,200,300,150,80], ['i',3,1,0], ['match',3,2], ['d',2]);
			const springAnim = JSON.stringify(animateCalls[0]);
			animateCalls.length = 0;
			batch(['la',0,250,2], ['c',4,1], ['f',4,50,60,120,40], ['i',4,1,0], ['match',4,3], ['d',3]);
			const easeAnim = JSON.stringify(animateCalls[0]);
			const defSpring = JSON.stringify(layoutCurve(4));
			[springAnim, easeAnim, defSpring].join('|')`,
			`{"curve":{"kind":"springMotion","response":0.35,"dampingFraction":0.65}}|{"duration":250,"curve":"EaseOut"}|{"kind":"springMotion","response":0.5,"dampingFraction":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := arkRenderer(t)
			got, err := vm.RunString(tc.script)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != tc.want {
				t.Errorf("got %s, want %s", got.String(), tc.want)
			}
		})
	}
}
