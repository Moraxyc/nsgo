package harmony

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/evanw/esbuild/pkg/api"
	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/jsvm"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func loadHostBridge(t *testing.T) *jsvm.Runtime {
	t.Helper()
	source, err := templates.ReadFile("templates/entry/src/main/ets/pages/HostBridge.ets")
	if err != nil {
		t.Fatal(err)
	}
	js := api.Transform(string(source), api.TransformOptions{
		Loader:     api.LoaderTS,
		Format:     api.FormatIIFE,
		GlobalName: "hostbridge",
	})
	if len(js.Errors) > 0 {
		t.Fatal(js.Errors)
	}
	vm := jsvm.New()
	if _, err := vm.RunString(string(js.Code)); err != nil {
		t.Fatal(err)
	}
	return vm
}

// TestHostMeasureText runs the actual ArkTS measureTextJSON helper to verify
// fontFamily forwarding, monospace vs proportional width differences, the
// single-call fast path when unwrapped text (including explicit newlines) fits
// width, and wrapped measurement when text exceeds width.
func TestHostMeasureText(t *testing.T) {
	vm := loadHostBridge(t)
	script := `
	(function() {
		var density = 3;
		var pxToVp = function(px) { return px / density; };
		function makeMeasurer() {
			var calls = [];
			function measureFn(opts) {
				calls.push({
					textContent: opts.textContent,
					fontSize: opts.fontSize,
					fontWeight: opts.fontWeight,
					italic: opts.italic,
					hasFamily: Object.prototype.hasOwnProperty.call(opts, 'fontFamily'),
					fontFamily: opts.fontFamily,
					hasConstraint: Object.prototype.hasOwnProperty.call(opts, 'constraintWidth'),
					constraintWidth: opts.constraintWidth,
					hasIndent: Object.prototype.hasOwnProperty.call(opts, 'textIndent'),
					textIndent: opts.textIndent
				});
				var charVp = opts.fontFamily === 'monospace' ? 10 : 5;
				var lineH = opts.fontSize * 1.25;
				var explicitLines = opts.textContent.split('\n');
				if (opts.constraintWidth === undefined) {
					var maxW = 0;
					for (var i = 0; i < explicitLines.length; i++) {
						var lw = explicitLines[i].length * charVp;
						if (lw > maxW) maxW = lw;
					}
					return { width: maxW * density, height: explicitLines.length * lineH * density };
				}
				var cw = opts.constraintWidth;
				var totalLines = 0;
				for (var j = 0; j < explicitLines.length; j++) {
					var lenW = explicitLines[j].length * charVp;
					totalLines += Math.max(1, Math.ceil(lenW / cw));
				}
				// Mirror @ohos.measure: constrained width reports constraintWidth.
				return { width: cw * density, height: totalLines * lineH * density };
			}
			return { calls: calls, fn: measureFn };
		}

		// 1. Default font omits fontFamily; monospace forwards fontFamily and measures wider.
		var m1 = makeMeasurer();
		var prop = JSON.parse(hostbridge.measureTextJSON('iiii', 16, 400, false, '', 0, 0, pxToVp, m1.fn));
		var mono = JSON.parse(hostbridge.measureTextJSON('iiii', 16, 400, true, 'monospace', 0, 0, pxToVp, m1.fn));
		if (m1.calls.length !== 2) return 'expected 2 calls, got ' + m1.calls.length;
		if (m1.calls[0].hasFamily) return 'empty family should omit fontFamily';
		if (!m1.calls[1].hasFamily || m1.calls[1].fontFamily !== 'monospace') return 'monospace fontFamily not forwarded';
		if (m1.calls[1].italic !== true) return 'italic not forwarded';
		if (!(mono[0] > prop[0])) return 'expected monospace width ' + mono[0] + ' > proportional ' + prop[0];

		// 2. Bounded width that fits unwrapped text skips the redundant second call.
		var m2 = makeMeasurer();
		var fits = JSON.parse(hostbridge.measureTextJSON('iiii', 16, 400, false, 'monospace', 100, 0, pxToVp, m2.fn));
		if (m2.calls.length !== 1) return 'fitting bounded text should make 1 call, got ' + m2.calls.length;
		if (m2.calls[0].hasConstraint) return 'first call should be unconstrained';
		if (m2.calls[0].fontFamily !== 'monospace') return 'fitting bounded text lost fontFamily';
		if (fits[0] !== 40 || fits[1] !== 20) return 'unexpected fitting size ' + JSON.stringify(fits);

		// 3. Explicit newlines whose longest line fits width also take the 1-call fast path with exact multi-line height.
		var m3 = makeMeasurer();
		var multiFit = JSON.parse(hostbridge.measureTextJSON('hi\nworld', 16, 400, false, 'monospace', 60, 0, pxToVp, m3.fn));
		if (m3.calls.length !== 1) return 'fitting multiline text should make 1 call, got ' + m3.calls.length;
		if (multiFit[0] !== 50 || multiFit[1] !== 40) return 'unexpected multiline fitting size ' + JSON.stringify(multiFit);

		// 4. Bounded width narrower than unwrapped width makes the second constrained call and forwards fontFamily.
		var m4 = makeMeasurer();
		var wrapped = JSON.parse(hostbridge.measureTextJSON('abcdefghij', 16, 400, false, 'monospace', 40, 0, pxToVp, m4.fn));
		if (m4.calls.length !== 2) return 'wrapping text should make 2 calls, got ' + m4.calls.length;
		if (m4.calls[0].hasConstraint) return 'first call must be unconstrained';
		if (!m4.calls[1].hasConstraint || m4.calls[1].constraintWidth !== 40) return 'second call missing constraintWidth=40';
		if (m4.calls[0].fontFamily !== 'monospace' || m4.calls[1].fontFamily !== 'monospace') return 'wrapped calls lost fontFamily';
		if (wrapped[0] !== 40 || wrapped[1] !== 60) return 'unexpected wrapped size ' + JSON.stringify(wrapped);
		if (m4.calls[0].hasIndent || m4.calls[1].hasIndent) return 'no indent should omit textIndent';

		// 5. A text indent reaches both measurements.
		var m5 = makeMeasurer();
		hostbridge.measureTextJSON('abcdefghij', 16, 400, false, 'monospace', 40, 12, pxToVp, m5.fn);
		if (m5.calls.length !== 2 || m5.calls[0].textIndent !== 12 || m5.calls[1].textIndent !== 12) return 'textIndent not forwarded: ' + JSON.stringify(m5.calls);

		return 'ok';
	})()
	`
	res, err := vm.RunString(script)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.String(); got != "ok" {
		t.Fatalf("measureTextJSON test failed: %s", got)
	}
}

// TestHostClipPathCommands runs the actual ArkTS clipPathCommands helper:
// a rounded rectangle in px, and for none a rectangle that clips nothing.
func TestHostClipPathCommands(t *testing.T) {
	vm := loadHostBridge(t)
	res, err := vm.RunString(`hostbridge.clipPathCommands([10, 4, 90, 36, 6, 0, 2, 0], function(vp) { return vp * 2; }) + '|' +
		hostbridge.clipPathCommands([], function(vp) { return vp * 2; })`)
	if err != nil {
		t.Fatal(err)
	}
	want := "M32 8 H200 V76 A4 4 0 0 1 196 80 H20 V20 A12 12 0 0 1 32 8 Z|M-100000 -100000 H100000 V100000 H-100000 Z"
	if got := res.String(); got != want {
		t.Fatalf("clipPathCommands = %q, want %q", got, want)
	}
}

// TestHostTextShear runs the actual ArkTS textShear helper: 1/1024 of a
// device pixel across, around the ink's middle, whatever the context's
// scale and the screen's density, and nothing for a degenerate transform.
func TestHostTextShear(t *testing.T) {
	vm := loadHostBridge(t)
	res, err := vm.RunString(`JSON.stringify([
		hostbridge.textShear(1, 0, 0, 1, 2, 10, 0, 100),
		hostbridge.textShear(2, 0, 0, 2, 1, 10, -4, 96),
		hostbridge.textShear(1, 0, 0, 1, 2, 10, NaN, NaN),
		hostbridge.textShear(0, 0, 0, 1, 2, 10, 0, 100),
		hostbridge.TEXT_SHEAR])`)
	if err != nil {
		t.Fatal(err)
	}
	var got [][]float64
	var shear float64
	var raw []json.RawMessage
	if err := json.Unmarshal([]byte(res.String()), &raw); err != nil {
		t.Fatal(err)
	}
	for _, r := range raw[:4] {
		var v []float64
		if err := json.Unmarshal(r, &v); err != nil {
			t.Fatal(err)
		}
		got = append(got, v)
	}
	if err := json.Unmarshal(raw[4], &shear); err != nil {
		t.Fatal(err)
	}
	if shear != 1.0/1024 {
		t.Errorf("TEXT_SHEAR = %v, want 1/1024", shear)
	}
	e := 1.0 / 2048
	want := [][]float64{{e, -e * 60}, {e, -e * 60}, {e, -e * 10}, {}}
	for i := range want {
		if len(got[i]) != len(want[i]) {
			t.Errorf("case %d: textShear = %v, want %v", i, got[i], want[i])
			continue
		}
		for j := range want[i] {
			if math.Abs(got[i][j]-want[i][j]) > 1e-12 {
				t.Errorf("case %d: textShear = %v, want %v", i, got[i], want[i])
			}
		}
	}
}

// TestHostTouchDeviceJSON runs the actual ArkTS touchDeviceJSON helper and
// checks that the host numbers pointer kinds as the driver does.
func TestHostTouchDeviceJSON(t *testing.T) {
	vm := loadHostBridge(t)
	res, err := vm.RunString(`hostbridge.touchDeviceJSON(hostbridge.POINTER_PEN, 0.75, -20, 35) + '|' +
		hostbridge.touchDeviceJSON(hostbridge.POINTER_TOUCH, NaN, Infinity, 0) + '|' +
		hostbridge.POINTER_TOUCH + ',' + hostbridge.POINTER_PEN`)
	if err != nil {
		t.Fatal(err)
	}
	want := `,"k":3,"p":0.75,"tx":-20,"ty":35|,"k":2,"p":0,"tx":0,"ty":0|` +
		strconv.Itoa(int(driver.PointerTouch)) + "," + strconv.Itoa(int(driver.PointerPen))
	if got := res.String(); got != want {
		t.Fatalf("touchDeviceJSON = %q, want %q", got, want)
	}
}

// TestHostCoalescingDispatcher runs the actual ArkTS CoalescingDispatcher under
// simulated 120 Hz TouchMove, scroll, and zoom storms with slow runJavaScript
// promises, checking bounded in-flight/pending counts, causal ordering around
// Down/Up/Cancel and scrollend, multi-scroll independence, and error recovery.
func TestHostCoalescingDispatcher(t *testing.T) {
	vm := loadHostBridge(t)
	script := `
	(function() {
		function makeRunner() {
			var pending = [];
			var delivered = [];
			var maxInFlight = 0;
			function run(js) {
				var entry = { script: js, resolve: null, reject: null };
				var p = new Promise(function(resolve, reject) {
					entry.resolve = resolve;
					entry.reject = reject;
				});
				pending.push(entry);
				if (pending.length > maxInFlight) maxInFlight = pending.length;
				return p;
			}
			function resolveNext() {
				if (pending.length === 0) return false;
				var item = pending.shift();
				delivered.push(item.script);
				item.resolve('');
				return true;
			}
			function rejectNext(err) {
				if (pending.length === 0) return false;
				var item = pending.shift();
				delivered.push('ERR:' + item.script);
				item.reject(err);
				return true;
			}
			return {
				run: run,
				pending: pending,
				delivered: delivered,
				getMaxInFlight: function() { return maxInFlight; },
				resolveNext: resolveNext,
				rejectNext: rejectNext
			};
		}

		// Expose helper to step microtasks from Go between Promise settlements.
		globalThis.__test = { makeRunner: makeRunner };
		return 'ready';
	})()
	`
	if _, err := vm.RunString(script); err != nil {
		t.Fatal(err)
	}

	// Each RunString drains the microtask queue at script completion in moejs,
	// so settling one pending Promise per RunString deterministically advances
	// the async chain.
	run := func(code string) string {
		t.Helper()
		v, err := vm.RunString(code)
		if err != nil {
			t.Fatalf("JS error in %s: %v", code, err)
		}
		return v.String()
	}

	// Scenario 1: 120 Hz TouchMove storm between Down and Up with slow runJavaScript.
	if got := run(`
		(function() {
			var r = __test.makeRunner();
			var d = new hostbridge.CoalescingDispatcher(r.run);
			globalThis.__s1 = { r: r, d: d };
			d.enqueue('Down(0,0)');
			for (var i = 1; i <= 120; i++) {
				d.enqueueCoalesced('touchmove', 'Move(' + i + ',' + (i * 2) + ')');
				if (d.pendingCount() > 1) return 'pending exceeded 1 during move burst: ' + d.pendingCount();
				if (r.pending.length !== 1) return 'in-flight exceeded 1 during move burst: ' + r.pending.length;
			}
			d.enqueue('Up(120,240)');
			if (d.pendingCount() !== 2) return 'expected [Move(120), Up] pending=2, got ' + d.pendingCount();
			if (r.pending.length !== 1) return 'expected 1 in flight before resolve, got ' + r.pending.length;
			return 'ok';
		})()
	`); got != "ok" {
		t.Fatalf("scenario 1 setup: %s", got)
	}
	for range 3 {
		run(`__s1.r.resolveNext()`)
	}
	if got := run(`
		(function() {
			var r = __s1.r, d = __s1.d;
			if (d.isInFlight() || d.pendingCount() !== 0) return 'dispatcher not idle';
			if (r.getMaxInFlight() !== 1) return 'maxInFlight=' + r.getMaxInFlight();
			var want = JSON.stringify(['Down(0,0)', 'Move(120,240)', 'Up(120,240)']);
			var got = JSON.stringify(r.delivered);
			return got === want ? 'ok' : 'got ' + got + ' want ' + want;
		})()
	`); got != "ok" {
		t.Fatalf("scenario 1 drain: %s", got)
	}

	// Scenario 2: 120 Hz scroll burst + scrollend and two independent scroll views.
	if got := run(`
		(function() {
			var r = __test.makeRunner();
			var d = new hostbridge.CoalescingDispatcher(r.run);
			globalThis.__s2 = { r: r, d: d };
			// First scroll starts immediately (in-flight).
			d.enqueueCoalesced('scroll:10', 'scroll(10,0,1)');
			for (var i = 2; i <= 120; i++) {
				d.enqueueCoalesced('scroll:10', 'scroll(10,0,' + i + ')');
				if (d.pendingCount() > 1) return 'scroll pending exceeded 1: ' + d.pendingCount();
			}
			// Concurrent scroll view 20 coalesces independently without overwriting 10.
			d.enqueueCoalesced('scroll:20', 'scroll(20,5,0)');
			d.enqueueCoalesced('scroll:20', 'scroll(20,15,0)');
			if (d.pendingCount() !== 2) return 'expected 2 pending (scroll:10 + scroll:20), got ' + d.pendingCount();
			// scrollend acts as a barrier after scroll(10,0,120).
			d.enqueue('scrollend(10)');
			// A subsequent scroll after scrollend must not merge before scrollend.
			d.enqueueCoalesced('scroll:10', 'scroll(10,0,125)');
			d.enqueueCoalesced('scroll:10', 'scroll(10,0,130)');
			return 'ok';
		})()
	`); got != "ok" {
		t.Fatalf("scenario 2 setup: %s", got)
	}
	for range 5 {
		run(`__s2.r.resolveNext()`)
	}
	if got := run(`
		(function() {
			var r = __s2.r, d = __s2.d;
			if (d.isInFlight() || d.pendingCount() !== 0) return 'dispatcher not idle';
			if (r.getMaxInFlight() !== 1) return 'maxInFlight=' + r.getMaxInFlight();
			var want = JSON.stringify([
				'scroll(10,0,1)',
				'scroll(10,0,120)',
				'scroll(20,15,0)',
				'scrollend(10)',
				'scroll(10,0,130)'
			]);
			var got = JSON.stringify(r.delivered);
			return got === want ? 'ok' : 'got ' + got + ' want ' + want;
		})()
	`); got != "ok" {
		t.Fatalf("scenario 2 drain: %s", got)
	}

	// Scenario 3: Multi-gesture Down/Move/Up/Cancel and zoom coalescing.
	if got := run(`
		(function() {
			var r = __test.makeRunner();
			var d = new hostbridge.CoalescingDispatcher(r.run);
			globalThis.__s3 = { r: r, d: d };
			d.enqueue('Down1');
			d.enqueueCoalesced('touchmove', 'Move1a');
			d.enqueueCoalesced('touchmove', 'Move1b');
			d.enqueue('Up1');
			d.enqueue('Down2');
			d.enqueueCoalesced('touchmove', 'Move2a');
			d.enqueueCoalesced('zoom:7', 'zoom(7,1.2)');
			d.enqueueCoalesced('touchmove', 'Move2b');
			d.enqueueCoalesced('zoom:7', 'zoom(7,2.0)');
			d.enqueue('Cancel2');
			return 'ok';
		})()
	`); got != "ok" {
		t.Fatalf("scenario 3 setup: %s", got)
	}
	for range 7 {
		run(`__s3.r.resolveNext()`)
	}
	if got := run(`
		(function() {
			var r = __s3.r, d = __s3.d;
			if (d.isInFlight() || d.pendingCount() !== 0) return 'dispatcher not idle';
			var want = JSON.stringify([
				'Down1', 'Move1b', 'Up1',
				'Down2', 'Move2b', 'zoom(7,2.0)', 'Cancel2'
			]);
			var got = JSON.stringify(r.delivered);
			return got === want ? 'ok' : 'got ' + got + ' want ' + want;
		})()
	`); got != "ok" {
		t.Fatalf("scenario 3 drain: %s", got)
	}

	// Scenario 4: Rejected Promise and synchronous throw do not wedge the queue.
	if got := run(`
		(function() {
			var r = __test.makeRunner();
			var calls = 0;
			var d = new hostbridge.CoalescingDispatcher(function(js) {
				calls++;
				if (js === 'THROW') throw new Error('boom');
				return r.run(js);
			});
			globalThis.__s4 = { r: r, d: d };
			d.enqueue('FAIL_ASYNC');
			d.enqueue('THROW');
			d.enqueue('RECOVERED');
			return 'ok';
		})()
	`); got != "ok" {
		t.Fatalf("scenario 4 setup: %s", got)
	}
	run(`__s4.r.rejectNext(new Error('js eval failed'))`)
	run(`__s4.r.resolveNext()`)
	if got := run(`
		(function() {
			var r = __s4.r, d = __s4.d;
			if (d.isInFlight() || d.pendingCount() !== 0) return 'dispatcher wedged after error';
			var want = JSON.stringify(['ERR:FAIL_ASYNC', 'RECOVERED']);
			var got = JSON.stringify(r.delivered);
			return got === want ? 'ok' : 'got ' + got + ' want ' + want;
		})()
	`); got != "ok" {
		t.Fatalf("scenario 4 drain: %s", got)
	}
}

// TestHostWiresMeasureAndCoalescing checks that Index.ets delegates
// Bridge.measure and touch/scroll/zoom/send dispatch to HostBridge.ets.
func TestHostWiresMeasureAndCoalescing(t *testing.T) {
	srcBytes, err := templates.ReadFile("templates/entry/src/main/ets/pages/Index.ets")
	if err != nil {
		t.Fatal(err)
	}
	src := string(srcBytes)
	for _, want := range []string{
		"from './HostBridge'",
		"measureTextJSON(",
		"mo.fontFamily = req.fontFamily;",
		"mo.constraintWidth = req.constraintWidth;",
		"mo.textIndent = req.textIndent;",
		"clipPathCommands(v.clipPath,",
		"textShear(m.scaleX ?? 1, m.rotateY ?? 0, m.rotateX ?? 0, m.scaleY ?? 1, vp2px(1),",
		"touchDeviceJSON(kind, e.pressure, e.tiltX, e.tiltY)",
		"new CoalescingDispatcher(",
		"this.dispatcher().enqueueCoalesced('touchmove', script);",
		"this.dispatcher().enqueue(script);",
		"this.dispatcher().enqueueCoalesced('scroll:' + id,",
		"this.dispatcher().enqueueCoalesced('zoom:' + id,",
		"this.dispatcher().enqueue(js);",
		"setClipboardWith(",
		"writeClipboardData<pasteboard.PasteData>(",
		"clipset(text: string, id: number, html?: string): void {",
		"pasteboard.MIMETYPE_TEXT_PLAIN",
		"data.addRecord(pasteboard.MIMETYPE_TEXT_HTML, markup);",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Index.ets missing HostBridge wiring %q", want)
		}
	}
}

// TestHostSetClipboardWith runs the actual ArkTS setClipboardWith and
// writeClipboardData helpers for plain text, plain text + HTML, omitted/empty
// HTML, resolved and rejected pasteboard promises, synchronous createData or
// addRecord throws, and fire-and-forget writes (id == 0).
func TestHostSetClipboardWith(t *testing.T) {
	vm := loadHostBridge(t)
	if _, err := vm.RunString(`
	(function() {
		globalThis.__clip = { errors: [], replies: [], writes: [] };
		globalThis.__writePasteData = function(text, html) {
			return hostbridge.writeClipboardData(
				text,
				html,
				function(plain) { return { records: [['text/plain', plain]] }; },
				function(data, markup) { data.records.push(['text/html', markup]); },
				function(data) {
					__clip.writes.push(data.records);
					return Promise.resolve();
				}
			);
		};
	})()
	`); err != nil {
		t.Fatal(err)
	}
	run := func(code string) string {
		t.Helper()
		v, err := vm.RunString(code)
		if err != nil {
			t.Fatalf("JS error in %s: %v", code, err)
		}
		return v.String()
	}

	// 1. Plain text with empty or undefined HTML adds no HTML record; non-empty HTML adds a text/html record on the same PasteData.
	run(`
		hostbridge.setClipboardWith('hello', 12, '',
			__writePasteData,
			function(e) { __clip.errors.push(e); },
			function(id, ok, err) { __clip.replies.push([id, ok, err]); }
		);
		hostbridge.setClipboardWith('legacy', 0, undefined,
			__writePasteData,
			function(e) { __clip.errors.push(e); },
			function(id, ok, err) { __clip.replies.push([id, ok, err]); }
		);
		hostbridge.setClipboardWith('Bold', 15, '<b>Bold</b>',
			__writePasteData,
			function(e) { __clip.errors.push(e); },
			function(id, ok, err) { __clip.replies.push([id, ok, err]); }
		);
		hostbridge.setClipboardWith('SilentRich', 0, '<i>SilentRich</i>',
			__writePasteData,
			function(e) { __clip.errors.push(e); },
			function(id, ok, err) { __clip.replies.push([id, ok, err]); }
		);
		'queued';
	`)
	// 2. Rejected Promise reports BusinessError message once.
	run(`
		hostbridge.setClipboardWith('denied', 13, '<b>denied</b>',
			function(v, h) {
				if (v !== 'denied' || h !== '<b>denied</b>') return Promise.resolve();
				return Promise.reject(new Error('pasteboard service denied'));
			},
			function(e) { __clip.errors.push(e); },
			function(id, ok, err) { __clip.replies.push([id, ok, err]); }
		);
		'queued';
	`)
	// 3. Synchronous throw in createData or addRecord reports failure immediately.
	run(`
		hostbridge.setClipboardWith('too-big', 14, '',
			function() { throw new Error('payload exceeds pasteboard limit'); },
			function(e) { __clip.errors.push(e); },
			function(id, ok, err) { __clip.replies.push([id, ok, err]); }
		);
		hostbridge.setClipboardWith('bad-html', 16, '<b>bad</b>',
			function(v, h) {
				return hostbridge.writeClipboardData(
					v, h,
					function(plain) { return { records: [['text/plain', plain]] }; },
					function() { throw new Error('addRecord rejected html'); },
					function() { return Promise.resolve(); }
				);
			},
			function(e) { __clip.errors.push(e); },
			function(id, ok, err) { __clip.replies.push([id, ok, err]); }
		);
		'queued';
	`)

	wantWrites := `[[["text/plain","hello"]],[["text/plain","legacy"]],[["text/plain","Bold"],["text/html","<b>Bold</b>"]],[["text/plain","SilentRich"],["text/html","<i>SilentRich</i>"]]]`
	if got := run(`JSON.stringify(__clip.writes)`); got != wantWrites {
		t.Fatalf("writes = %s, want %s", got, wantWrites)
	}
	wantReplies := `[[12,true,""],[15,true,""],[13,false,"pasteboard service denied"],[14,false,"payload exceeds pasteboard limit"],[16,false,"addRecord rejected html"]]`
	if got := run(`JSON.stringify(__clip.replies)`); got != wantReplies {
		t.Fatalf("replies = %s, want %s", got, wantReplies)
	}
	wantErrors := `["pasteboard service denied","payload exceeds pasteboard limit","addRecord rejected html"]`
	if got := run(`JSON.stringify(__clip.errors)`); got != wantErrors {
		t.Fatalf("errors = %s, want %s", got, wantErrors)
	}
}
