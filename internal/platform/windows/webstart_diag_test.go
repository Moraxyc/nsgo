//go:build windows

package windows

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWebStartTracePhasesAndSummary(t *testing.T) {
	base := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	tr := &webStartTrace{viewID: 7, created: base}
	if got := tr.summary(base.Add(250 * time.Millisecond)); !strings.Contains(got, "phase=waiting-env-start") || !strings.Contains(got, "env=unstarted(250ms)") {
		t.Fatalf("unstarted summary = %q", got)
	}

	tr.envBegin = base.Add(10 * time.Millisecond)
	if got := tr.summary(base.Add(510 * time.Millisecond)); !strings.Contains(got, "phase=starting-env") || !strings.Contains(got, "env=pending(500ms)") {
		t.Fatalf("starting-env summary = %q", got)
	}

	tr.envPosted = base.Add(110 * time.Millisecond)
	if got := tr.summary(base.Add(1510 * time.Millisecond)); !strings.Contains(got, "phase=waiting-env") || !strings.Contains(got, "env=pending(1.5s)(call=100ms)") {
		t.Fatalf("waiting-env summary = %q", got)
	}

	tr.envReady = base.Add(4010 * time.Millisecond)
	tr.controllerStart = tr.envReady
	if got := tr.summary(base.Add(6010 * time.Millisecond)); !strings.Contains(got, "phase=waiting-controller") || !strings.Contains(got, "env=4s(call=100ms)") || !strings.Contains(got, "ctrl=pending(2s)") {
		t.Fatalf("waiting-controller summary = %q", got)
	}

	tr.controllerReady = base.Add(7010 * time.Millisecond)
	if got := tr.summary(base.Add(7210 * time.Millisecond)); !strings.Contains(got, "phase=waiting-scripts") || !strings.Contains(got, "ctrl=3s") || !strings.Contains(got, "scripts=pending(200ms)") {
		t.Fatalf("waiting-scripts summary = %q", got)
	}

	tr.navigateCalled = base.Add(7160 * time.Millisecond)
	tr.navStarting = base.Add(7200 * time.Millisecond)
	tr.navCompleted = base.Add(7900 * time.Millisecond)
	tr.navCompletedOK = true
	if got := tr.summary(base.Add(8100 * time.Millisecond)); !strings.Contains(got, "phase=waiting-history") || !strings.Contains(got, "history=pending(200ms)") {
		t.Fatalf("waiting-history summary = %q", got)
	}

	tr.firstLoad = base.Add(8050 * time.Millisecond)
	got := tr.summary(tr.firstLoad)
	for _, want := range []string{
		"view=7",
		"phase=loaded",
		"elapsed=8.05s",
		"env=4s(call=100ms)",
		"ctrl=3s",
		"scripts=150ms",
		"navStart=40ms",
		"navComplete=700ms",
		"history=150ms",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("loaded summary %q missing %q", got, want)
		}
	}
}

func TestWebStartTraceNilAndFailure(t *testing.T) {
	var nilTrace *webStartTrace
	nilTrace.noteEnvCached()
	nilTrace.noteEnvStart(time.Now(), time.Now())
	nilTrace.noteEnvReady(time.Now(), time.Now(), nil)
	nilTrace.noteControllerStart()
	nilTrace.noteControllerReady()
	nilTrace.noteControllerErr(errors.New("boom"))
	nilTrace.noteNavigate()
	nilTrace.noteNavStarting()
	nilTrace.noteNavCompleted(false, 5)
	nilTrace.noteFirstLoad()
	nilTrace.noteStartFailed(errors.New("boom"))
	if got := nilTrace.summary(time.Now()); got != "" {
		t.Fatalf("nil summary = %q, want empty", got)
	}

	w := &window{}
	tr := newWebStartTrace(w, 4)
	defer tr.unregister(w)
	if got := webStartDiagnostic(w, nil); !strings.Contains(got, "view=4") {
		t.Fatalf("webStartDiagnostic = %q, want view=4", got)
	}
	tr.noteStartFailed(errors.New("runtime missing"))
	if got := webStartDiagnostic(w, nil); !strings.Contains(got, "phase=failed") || !strings.Contains(got, "runtime missing") {
		t.Fatalf("failed diagnostic = %q", got)
	}
	tr.unregister(w)
	if got := webStartDiagnostic(w, nil); got != "" {
		t.Fatalf("unregistered diagnostic = %q, want empty", got)
	}
}

func TestWebStartTraceCachedEnvAndChildWindowDiagnostic(t *testing.T) {
	base := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	tr := &webStartTrace{
		viewID:          9,
		created:         base,
		envCached:       true,
		envReady:        base,
		controllerStart: base,
		controllerReady: base.Add(30 * time.Millisecond),
		navigateCalled:  base.Add(80 * time.Millisecond),
		navStarting:     base.Add(85 * time.Millisecond),
		navCompleted:    base.Add(180 * time.Millisecond),
		navCompletedOK:  false,
		navStatus:       5,
	}
	got := tr.summary(base.Add(180 * time.Millisecond))
	for _, want := range []string{"view=9", "phase=nav-failed(5)", "env=cached", "ctrl=30ms", "scripts=50ms", "navComplete=95ms(status=5)"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary %q missing %q", got, want)
		}
	}

	open := &testOpen{}
	root := &window{opts: Options{test: open}}
	child := &window{opts: Options{test: open}}
	other := &window{opts: Options{test: &testOpen{}}}
	tChild := newWebStartTrace(child, 11)
	defer tChild.unregister(child)
	tOther := newWebStartTrace(other, 12)
	defer tOther.unregister(other)

	diag := webStartDiagnostic(root, open)
	if !strings.Contains(diag, "view=11") || strings.Contains(diag, "view=12") {
		t.Fatalf("webStartDiagnostic = %q; want view=11 only", diag)
	}
}
