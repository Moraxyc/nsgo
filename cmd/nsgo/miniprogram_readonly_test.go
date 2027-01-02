package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/jsvm"
)

// runNodeComponent runs a host's nsgo-node component with Component and require
// stubbed. When allowSetData is false, calling setData fails the test (used to
// verify WeChat single-line inputs revert synchronously without setData). When
// allowSetData is true, setData updates self.data synchronously, records each
// patch in setDataLog, and queues callbacks in pendingCallbacks (flushed via
// flushSetData() or flushOneSetData()).
func runNodeComponent(t *testing.T, host, node string, allowSetData bool) *jsvm.Runtime {
	t.Helper()
	src, err := miniprogramRuntime.ReadFile("miniprogram/" + host + "/components/nsgo-node/index.js")
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := "miniprogram/" + host + "/components/nsgo-node/index.wxs"
	if host == "alipay" {
		scriptFile = "miniprogram/" + host + "/components/nsgo-node/index.sjs"
	}
	scriptSrc, err := miniprogramRuntime.ReadFile(scriptFile)
	if err != nil {
		t.Fatal(err)
	}
	vm := jsvm.New()
	if _, err := vm.RunString(`var def; function Component(d) { def = d }; function require() { return { run() {} } }`); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(string(src)); err != nil {
		t.Fatal(err)
	}
	helperSrc := string(scriptSrc)
	if host == "alipay" {
		helperSrc = strings.Replace(helperSrc, "export default ", "var helperMod = ", 1)
	} else {
		helperSrc = "var module = { exports: {} };\n" + helperSrc + "\nvar helperMod = module.exports;"
	}
	if _, err := vm.RunString(helperSrc); err != nil {
		t.Fatal(err)
	}
	setDataBody := `throw new Error('unexpected setData')`
	if allowSetData {
		setDataBody = `setDataLog.push(Object.assign({}, patch))
    Object.assign(this.data, patch)
    if (typeof cb === 'function') pendingCallbacks.push(cb)`
	}
	setup := fmt.Sprintf(`
var sent = [], setDataLog = [], pendingCallbacks = []
var node = %s
var initData = Object.assign({}, def.data || {}, { node: node })
var self = Object.assign({
  data: initData,
  props: { node: node, onNsgo: function (d) { sent.push(d) } },
  sent: sent,
  triggerEvent: function (_, detail) { sent.push(detail) },
  setData: function (patch, cb) { %s },
}, def.methods)
self.send = function (...detail) { sent.push(detail) }
if (def.lifetimes && def.lifetimes.ready) def.lifetimes.ready.call(self)
if (def.didMount) def.didMount.call(self)
function renderedValue() {
  var n = %q === 'alipay' ? self.props.node : self.data.node
  return helperMod.fieldValue(n, self.data.roVal)
}
function flushOneSetData() {
  var cb = pendingCallbacks.shift()
  if (cb) cb()
}
function flushSetData() {
  while (pendingCallbacks.length > 0) pendingCallbacks.shift()()
}
function updateNode(next) {
  if (%q === 'alipay') {
    self.props = Object.assign({}, self.props, { node: next })
    if (def.didUpdate) def.didUpdate.call(self)
  } else {
    self.data.node = next
    var obs = def.observers && def.observers['node.v, node.fd.ro, node.fd.ml, node.id']
    if (obs) obs.call(self)
  }
}
function unmount() {
  if (%q === 'alipay') {
    if (def.didUnmount) def.didUnmount.call(self)
  } else if (def.lifetimes && def.lifetimes.detached) {
    def.lifetimes.detached.call(self)
  }
}
`, node, setDataBody, host, host, host)
	if _, err := vm.RunString(setup); err != nil {
		t.Fatal(err)
	}
	return vm
}

// TestMiniProgramReadonlyTemplatesAndHelpers checks the emitted markup and
// template script helpers across all four mini-program hosts (WeChat, QQ,
// Douyin and Alipay): neither <textarea> nor <input> is disabled by
// node.fd.ro, <textarea> (and Alipay's <input>) binds value through
// m.fieldValue(node, roVal), and Alipay sets controlled="{{!!node.fd.ro}}".
func TestMiniProgramReadonlyTemplatesAndHelpers(t *testing.T) {
	disabled := regexp.MustCompile(`disabled="\{\{([^}]*)\}\}"`)
	valueRe := regexp.MustCompile(`value="\{\{([^}]*)\}\}"`)
	controlledRe := regexp.MustCompile(`controlled="\{\{([^}]*)\}\}"`)

	for _, mp := range miniProgramPlatforms {
		t.Run(mp.name, func(t *testing.T) {
			layer := "wechat"
			markupName := "components/nsgo-node/index.wxml"
			scriptName := "components/nsgo-node/index.wxs"
			if mp.name == "alipay" {
				layer = "alipay"
				markupName = "components/nsgo-node/index.axml"
				scriptName = "components/nsgo-node/index.sjs"
			}
			rawMarkup, err := miniprogramRuntime.ReadFile("miniprogram/" + layer + "/" + markupName)
			if err != nil {
				t.Fatal(err)
			}
			gotMarkupName, rewrittenMarkup := mp.rewrite(markupName, rawMarkup)
			if !strings.HasSuffix(gotMarkupName, "."+mp.markup) {
				t.Fatalf("rewritten markup name = %q, want suffix .%s", gotMarkupName, mp.markup)
			}
			markup := string(rewrittenMarkup)
			i, j := strings.Index(markup, "<textarea"), strings.Index(markup, "<input")
			if i < 0 || j < i {
				t.Fatalf("%s has no textarea before its input", gotMarkupName)
			}
			parts := []struct {
				name       string
				part       string
				useHelper  bool
				controlled bool
			}{
				{"textarea", markup[i:j], true, mp.name == "alipay"},
				{"input", markup[j:], mp.name == "alipay", mp.name == "alipay"},
			}
			for _, f := range parts {
				dm := disabled.FindStringSubmatch(f.part)
				if dm == nil {
					t.Fatalf("%s %s has no disabled binding", gotMarkupName, f.name)
				}
				if strings.Contains(dm[1], "node.fd.ro") {
					t.Errorf("%s %s disabled=%q must not disable read-only fields", gotMarkupName, f.name, dm[1])
				}
				if !strings.Contains(dm[1], "node.fd.off") || !strings.Contains(dm[1], "node.ax && node.ax.d") {
					t.Errorf("%s %s disabled=%q must still respect node.fd.off and aria disabled", gotMarkupName, f.name, dm[1])
				}
				vmMatch := valueRe.FindStringSubmatch(f.part)
				if vmMatch == nil {
					t.Fatalf("%s %s has no value binding", gotMarkupName, f.name)
				}
				wantVal := "node.v"
				if f.useHelper {
					wantVal = "m.fieldValue(node, roVal)"
				}
				if vmMatch[1] != wantVal {
					t.Errorf("%s %s value=%q, want %q", gotMarkupName, f.name, vmMatch[1], wantVal)
				}
				cm := controlledRe.FindStringSubmatch(f.part)
				if f.controlled {
					if cm == nil || cm[1] != "!!node.fd.ro" {
						t.Errorf("%s %s controlled=%v, want !!node.fd.ro", gotMarkupName, f.name, cm)
					}
				} else if cm != nil {
					t.Errorf("%s %s unexpected controlled=%q", gotMarkupName, f.name, cm[1])
				}
			}

			rawScript, err := miniprogramRuntime.ReadFile("miniprogram/" + layer + "/" + scriptName)
			if err != nil {
				t.Fatal(err)
			}
			gotScriptName, rewrittenScript := mp.rewrite(scriptName, rawScript)
			if !strings.HasSuffix(gotScriptName, "."+mp.script) {
				t.Fatalf("rewritten script name = %q, want suffix .%s", gotScriptName, mp.script)
			}
			vm := jsvm.New()
			src := string(rewrittenScript)
			if mp.name == "alipay" {
				src = strings.Replace(src, "export default ", "var m = ", 1)
			} else {
				src = "var module = { exports: {} };\n" + src + "\nvar m = module.exports;"
			}
			if _, err := vm.RunString(src + `
function assert(cond, msg) { if (!cond) throw new Error(msg) }
assert(m.fieldValue({ v: 'copy me', fd: { ro: true } }, null) === 'copy me', 'null roVal')
assert(m.fieldValue({ v: 'copy me', fd: { ro: true } }, undefined) === 'copy me', 'undefined roVal')
assert(m.fieldValue({ v: 'copy me', fd: { ro: true } }, 'copy meX') === 'copy meX', 'attempted roVal')
assert(m.fieldValue({ v: 'copy me', fd: { ro: true } }, '') === '', 'empty string roVal must override')
assert(m.fieldValue({ v: 'copy me', fd: { ro: false } }, 'stale') === 'copy me', 'editable ignores roVal')
assert(m.fieldValue({ fd: { ro: true } }, null) === '', 'missing node.v defaults to empty')
`); err != nil {
				t.Fatalf("%s script helper check failed: %v", gotScriptName, err)
			}
		})
	}
}

// TestMiniProgramReadonlyInputsRevertEdits verifies that read-only fields stay
// enabled and suppress edits across both host implementations (WeChat/QQ/Douyin
// and Alipay):
//   - WeChat/QQ/Douyin single-line <input> restores the held value
//     synchronously via bindinput's return value without calling setData.
//   - WeChat/QQ/Douyin multiline <textarea> and Alipay <input>/<textarea>
//     revert edits via a two-step component-local roVal setData cycle, handle
//     rapid keystrokes, deletion to empty, Go value/mode updates, blur and
//     unmount cleanly, and keep editable fields unaffected.
func TestMiniProgramReadonlyInputsRevertEdits(t *testing.T) {
	t.Run("wechat_single_line_input", func(t *testing.T) {
		const readonly = `{ id: 4, v: 'copy me', fd: { ro: true, ml: false } }`
		wechat := runNodeComponent(t, "wechat", readonly, false)
		got, err := wechat.RunString(`String(self.onInput({ detail: { value: 'copy meX' } })) + '|' + JSON.stringify(sent)`)
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "copy me|[]" {
			t.Errorf("WeChat read-only input returned and sent %s, want the held value and nothing sent", got)
		}
		if got, err = wechat.RunString(`sent.length = 0; self.onConfirm({ detail: { value: 'copy meX' } }); JSON.stringify(sent)`); err != nil {
			t.Fatal(err)
		}
		if got.String() != `[["confirm",4,"copy me"]]` {
			t.Errorf("WeChat read-only confirm sent %s, want the held value", got)
		}
		if got, err = wechat.RunString(`sent.length = 0; self.onBlur({ detail: { value: 'copy meX' } }); JSON.stringify(sent)`); err != nil {
			t.Fatal(err)
		}
		if got.String() != `[["blur",4]]` {
			t.Errorf("WeChat read-only single-line blur sent %s", got)
		}
		editable := runNodeComponent(t, "wechat", `{ id: 4, v: 'a', fd: { ro: false, ml: false } }`, false)
		if got, err = editable.RunString(`String(self.onInput({ detail: { value: 'ab' } })) + '|' + JSON.stringify(sent)`); err != nil {
			t.Fatal(err)
		}
		if got.String() != `undefined|[["input",4,"ab"]]` {
			t.Errorf("WeChat editable input returned and sent %s", got)
		}
	})

	cases := []struct {
		name      string
		host      string
		multiline bool
		wantRet   string
	}{
		{"wechat_textarea", "wechat", true, "line 1\nline 2"},
		{"alipay_input", "alipay", false, "undefined"},
		{"alipay_textarea", "alipay", true, "undefined"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nodeExpr := fmt.Sprintf(`{ id: 4, v: 'line 1\nline 2', fd: { ro: true, ml: %t } }`, tc.multiline)
			vm := runNodeComponent(t, tc.host, nodeExpr, true)
			script := fmt.Sprintf(`
function assert(cond, msg) { if (!cond) throw new Error(msg) }

// 1. Attempted edit does not reach Go and performs a two-step roVal revert.
var ret = String(self.onInput({ detail: { value: 'line 1\nline 2X' } }))
assert(ret === %q, 'onInput return = ' + ret)
assert(sent.length === 0, 'sent during readonly edit = ' + JSON.stringify(sent))
assert(JSON.stringify(setDataLog) === '[{"roVal":"line 1\\nline 2X"}]', 'step 1 setData = ' + JSON.stringify(setDataLog))
assert(renderedValue() === 'line 1\nline 2X', 'step 1 renderedValue = ' + renderedValue())
flushSetData()
assert(JSON.stringify(setDataLog) === '[{"roVal":"line 1\\nline 2X"},{"roVal":null}]', 'step 2 setData = ' + JSON.stringify(setDataLog))
assert(renderedValue() === 'line 1\nline 2', 'step 2 renderedValue = ' + renderedValue())

// 2. Rapid consecutive edits: first callback is superseded, second restores cleanly.
setDataLog.length = 0
self.onInput({ detail: { value: 'line 1\nline 2X' } })
self.onInput({ detail: { value: 'line 1\nline 2XY' } })
assert(pendingCallbacks.length === 2, 'expected 2 queued callbacks, got ' + pendingCallbacks.length)
flushOneSetData()
assert(self.data.roVal === 'line 1\nline 2XY', 'stale callback cleared roVal early: ' + self.data.roVal)
assert(setDataLog.length === 2, 'stale callback called setData: ' + JSON.stringify(setDataLog))
flushOneSetData()
assert(self.data.roVal === null, 'final callback did not clear roVal: ' + self.data.roVal)
assert(renderedValue() === 'line 1\nline 2', 'after rapid edits renderedValue = ' + renderedValue())

// 3. Deleting all text (empty string) still diffs through '' and reverts.
setDataLog.length = 0
self.onInput({ detail: { value: '' } })
assert(self.data.roVal === '', 'delete-all roVal = ' + JSON.stringify(self.data.roVal))
assert(renderedValue() === '', 'delete-all step 1 renderedValue = ' + JSON.stringify(renderedValue()))
flushSetData()
assert(self.data.roVal === null && renderedValue() === 'line 1\nline 2', 'delete-all did not revert')

// 4. No-op edit matching held value triggers no setData when idle, and cancels an in-flight revert.
setDataLog.length = 0
self.onInput({ detail: { value: 'line 1\nline 2' } })
assert(setDataLog.length === 0, 'no-op edit triggered setData: ' + JSON.stringify(setDataLog))
self.onInput({ detail: { value: 'line 1\nline 2Z' } })
self.onInput({ detail: { value: 'line 1\nline 2' } })
assert(self.data.roVal === null, 'matching edit did not clear active roVal')
flushSetData()
assert(setDataLog.length === 2, 'canceled callback still ran setData: ' + JSON.stringify(setDataLog))

// 5. Unrelated prop update (same id, v, ro, ml) preserves an in-flight revert.
setDataLog.length = 0
self.onInput({ detail: { value: 'line 1\nline 2!' } })
updateNode({ id: 4, v: 'line 1\nline 2', fd: { ro: true, ml: %t, ph: 'updated placeholder' } })
assert(self.data.roVal === 'line 1\nline 2!', 'unrelated update cleared roVal')
flushSetData()
assert(self.data.roVal === null && renderedValue() === 'line 1\nline 2', 'revert after unrelated update failed')

// 6. Go updating node.v while a revert is in flight cancels the revert and displays the new value.
setDataLog.length = 0
self.onInput({ detail: { value: 'line 1\nline 2?' } })
updateNode({ id: 4, v: 'from go', fd: { ro: true, ml: %t } })
assert(self.data.roVal === null, 'node.v update did not clear roVal')
assert(renderedValue() === 'from go', 'renderedValue after node.v update = ' + renderedValue())
flushSetData()
assert(setDataLog.length === 2, 'stale callback ran after node.v update')

// 7. Empty held value ('') still reverts typed characters back to ''.
setDataLog.length = 0
updateNode({ id: 4, v: '', fd: { ro: true, ml: %t } })
self.onInput({ detail: { value: 'a' } })
assert(renderedValue() === 'a', 'empty held step 1 = ' + renderedValue())
flushSetData()
assert(self.data.roVal === null && renderedValue() === '', 'empty held did not revert')

// 8. Confirm carries held value, and blur reverts stale native text while ignoring matching/missing blur values.
updateNode({ id: 4, v: 'held', fd: { ro: true, ml: %t } })
sent.length = 0
setDataLog.length = 0
self.onConfirm({ detail: { value: 'heldX' } })
assert(JSON.stringify(sent) === '[["confirm",4,"held"]]', 'confirm sent = ' + JSON.stringify(sent))
sent.length = 0
self.onBlur({ detail: { value: 'held' } })
assert(setDataLog.length === 0, 'matching blur triggered setData')
assert(JSON.stringify(sent) === '[["blur",4]]', 'matching blur sent = ' + JSON.stringify(sent))
sent.length = 0
self.onBlur({ detail: { value: 'heldIME' } })
assert(JSON.stringify(setDataLog) === '[{"roVal":"heldIME"}]', 'stale blur setData = ' + JSON.stringify(setDataLog))
flushSetData()
assert(self.data.roVal === null && renderedValue() === 'held', 'stale blur did not revert')
assert(JSON.stringify(sent) === '[["blur",4]]', 'stale blur sent = ' + JSON.stringify(sent))

// 9. Switching ro off cancels any in-flight revert and forwards edits to Go without touching roVal.
setDataLog.length = 0
self.onInput({ detail: { value: 'heldZ' } })
updateNode({ id: 4, v: 'held', fd: { ro: false, ml: %t } })
assert(self.data.roVal === null, 'switching ro off did not clear roVal')
flushSetData()
setDataLog.length = 0
sent.length = 0
var editRet = String(self.onInput({ detail: { value: 'held edited' } }))
assert(editRet === 'undefined', 'editable return = ' + editRet)
assert(setDataLog.length === 0, 'editable input touched setData: ' + JSON.stringify(setDataLog))
assert(JSON.stringify(sent) === '[["input",4,"held edited"]]', 'editable sent = ' + JSON.stringify(sent))

// 10. Unmounting cancels an in-flight revert without calling setData after unmount.
updateNode({ id: 4, v: 'held', fd: { ro: true, ml: %t } })
self.onInput({ detail: { value: 'heldQ' } })
unmount()
self.setData = function () { throw new Error('setData after unmount') }
flushSetData()
`, tc.wantRet, tc.multiline, tc.multiline, tc.multiline, tc.multiline, tc.multiline, tc.multiline)
			if _, err := vm.RunString(script); err != nil {
				t.Fatal(err)
			}
		})
	}
}
