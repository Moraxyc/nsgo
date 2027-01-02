//go:build windows

package windows

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// webStartTrace records the milestones of a WebView2 view's first startup and
// navigation so a timeout diagnostic can name which step was still running and
// how long earlier steps took. All fields are guarded by mu so diagnostic
// readers never block on the window's UI thread.
type webStartTrace struct {
	mu              sync.Mutex
	viewID          driver.NodeID
	created         time.Time
	envBegin        time.Time
	envPosted       time.Time
	envCached       bool
	envReady        time.Time
	envErr          string
	controllerStart time.Time
	controllerReady time.Time
	controllerErr   string
	navigateCalled  time.Time
	navStarting     time.Time
	navCompleted    time.Time
	navCompletedOK  bool
	navStatus       int32
	firstLoad       time.Time
	startFailed     string
}

var (
	webStartMu       sync.Mutex
	webStartByWindow = map[*window][]*webStartTrace{}
)

func newWebStartTrace(w *window, viewID driver.NodeID) *webStartTrace {
	tr := &webStartTrace{viewID: viewID, created: time.Now()}
	if w != nil {
		webStartMu.Lock()
		webStartByWindow[w] = append(webStartByWindow[w], tr)
		webStartMu.Unlock()
	}
	return tr
}

func (tr *webStartTrace) unregister(w *window) {
	if tr == nil || w == nil {
		return
	}
	webStartMu.Lock()
	list := webStartByWindow[w]
	for i, item := range list {
		if item == tr {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(webStartByWindow, w)
	} else {
		webStartByWindow[w] = list
	}
	webStartMu.Unlock()
}

func (tr *webStartTrace) noteEnvCached() {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	tr.envCached = true
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteEnvStart(begin, posted time.Time) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.envBegin.IsZero() && !begin.IsZero() {
		tr.envBegin = begin
	}
	if tr.envPosted.IsZero() && !posted.IsZero() {
		tr.envPosted = posted
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteEnvReady(begin, posted time.Time, err error) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.envBegin.IsZero() && !begin.IsZero() {
		tr.envBegin = begin
	}
	if tr.envPosted.IsZero() && !posted.IsZero() {
		tr.envPosted = posted
	}
	if tr.envReady.IsZero() {
		tr.envReady = time.Now()
	}
	if err != nil && tr.envErr == "" {
		tr.envErr = err.Error()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteControllerStart() {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.controllerStart.IsZero() {
		tr.controllerStart = time.Now()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteControllerReady() {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.controllerReady.IsZero() {
		tr.controllerReady = time.Now()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteControllerErr(err error) {
	if tr == nil || err == nil {
		return
	}
	tr.mu.Lock()
	if tr.controllerErr == "" {
		tr.controllerErr = err.Error()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteNavigate() {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.navigateCalled.IsZero() {
		tr.navigateCalled = time.Now()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteNavStarting() {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.navStarting.IsZero() {
		tr.navStarting = time.Now()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteNavCompleted(ok bool, status int32) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.navCompleted.IsZero() {
		tr.navCompleted = time.Now()
		tr.navCompletedOK = ok
		tr.navStatus = status
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteFirstLoad() {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	if tr.firstLoad.IsZero() {
		tr.firstLoad = time.Now()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) noteStartFailed(err error) {
	if tr == nil || err == nil {
		return
	}
	tr.mu.Lock()
	if tr.startFailed == "" {
		tr.startFailed = err.Error()
	}
	tr.mu.Unlock()
}

func (tr *webStartTrace) summary(now time.Time) string {
	if tr == nil {
		return ""
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.summaryLocked(now)
}

func formatStartDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	return d.Round(time.Millisecond).String()
}

func (tr *webStartTrace) summaryLocked(now time.Time) string {
	var b strings.Builder
	elapsed := now.Sub(tr.created)
	phase := tr.phaseLocked()
	fmt.Fprintf(&b, "webview2: view=%d phase=%s elapsed=%s", tr.viewID, phase, formatStartDuration(elapsed))
	switch {
	case tr.envCached:
		b.WriteString(" env=cached")
	case !tr.envReady.IsZero():
		envBase := tr.envBegin
		if envBase.IsZero() {
			envBase = tr.created
		}
		fmt.Fprintf(&b, " env=%s", formatStartDuration(tr.envReady.Sub(envBase)))
		if !tr.envBegin.IsZero() && !tr.envPosted.IsZero() {
			fmt.Fprintf(&b, "(call=%s)", formatStartDuration(tr.envPosted.Sub(tr.envBegin)))
		}
	case !tr.envBegin.IsZero():
		fmt.Fprintf(&b, " env=pending(%s)", formatStartDuration(now.Sub(tr.envBegin)))
		if !tr.envPosted.IsZero() {
			fmt.Fprintf(&b, "(call=%s)", formatStartDuration(tr.envPosted.Sub(tr.envBegin)))
		}
	default:
		fmt.Fprintf(&b, " env=unstarted(%s)", formatStartDuration(elapsed))
	}
	if !tr.controllerReady.IsZero() {
		ctrlBase := tr.controllerStart
		if ctrlBase.IsZero() {
			ctrlBase = tr.envReady
		}
		fmt.Fprintf(&b, " ctrl=%s", formatStartDuration(tr.controllerReady.Sub(ctrlBase)))
	} else if !tr.controllerStart.IsZero() {
		fmt.Fprintf(&b, " ctrl=pending(%s)", formatStartDuration(now.Sub(tr.controllerStart)))
	}
	if !tr.navigateCalled.IsZero() {
		if !tr.controllerReady.IsZero() {
			fmt.Fprintf(&b, " scripts=%s", formatStartDuration(tr.navigateCalled.Sub(tr.controllerReady)))
		}
	} else if !tr.controllerReady.IsZero() && tr.startFailed == "" && tr.controllerErr == "" {
		fmt.Fprintf(&b, " scripts=pending(%s)", formatStartDuration(now.Sub(tr.controllerReady)))
	}
	if !tr.navStarting.IsZero() {
		if !tr.navigateCalled.IsZero() {
			fmt.Fprintf(&b, " navStart=%s", formatStartDuration(tr.navStarting.Sub(tr.navigateCalled)))
		}
	} else if !tr.navigateCalled.IsZero() {
		fmt.Fprintf(&b, " navStart=pending(%s)", formatStartDuration(now.Sub(tr.navigateCalled)))
	}
	if !tr.navCompleted.IsZero() {
		if !tr.navStarting.IsZero() {
			fmt.Fprintf(&b, " navComplete=%s", formatStartDuration(tr.navCompleted.Sub(tr.navStarting)))
		}
		if !tr.navCompletedOK {
			fmt.Fprintf(&b, "(status=%d)", tr.navStatus)
		}
	} else if !tr.navStarting.IsZero() {
		fmt.Fprintf(&b, " navComplete=pending(%s)", formatStartDuration(now.Sub(tr.navStarting)))
	}
	if !tr.firstLoad.IsZero() {
		if !tr.navCompleted.IsZero() {
			fmt.Fprintf(&b, " history=%s", formatStartDuration(tr.firstLoad.Sub(tr.navCompleted)))
		}
	} else if !tr.navCompleted.IsZero() && tr.navCompletedOK {
		fmt.Fprintf(&b, " history=pending(%s)", formatStartDuration(now.Sub(tr.navCompleted)))
	}
	if tr.startFailed != "" {
		fmt.Fprintf(&b, " err=%q", tr.startFailed)
	}
	return b.String()
}

func (tr *webStartTrace) phaseLocked() string {
	switch {
	case tr.startFailed != "":
		return "failed"
	case !tr.firstLoad.IsZero():
		return "loaded"
	case !tr.navCompleted.IsZero():
		if !tr.navCompletedOK {
			return fmt.Sprintf("nav-failed(%d)", tr.navStatus)
		}
		return "waiting-history"
	case !tr.navStarting.IsZero():
		return "waiting-nav-complete"
	case !tr.navigateCalled.IsZero():
		return "waiting-nav-start"
	case !tr.controllerReady.IsZero():
		return "waiting-scripts"
	case !tr.controllerStart.IsZero():
		return "waiting-controller"
	case !tr.envReady.IsZero():
		return "env-ready"
	case !tr.envPosted.IsZero():
		return "waiting-env"
	case !tr.envBegin.IsZero():
		return "starting-env"
	default:
		return "waiting-env-start"
	}
}

func webStartDiagnostic(root *window, test *testOpen) string {
	now := time.Now()
	webStartMu.Lock()
	var traces []*webStartTrace
	for w, list := range webStartByWindow {
		if w == root || (test != nil && w != nil && w.opts.test == test) {
			traces = append(traces, list...)
		}
	}
	webStartMu.Unlock()
	if len(traces) == 0 {
		return ""
	}
	lines := make([]string, 0, len(traces))
	for _, tr := range traces {
		lines = append(lines, tr.summary(now))
	}
	return strings.Join(lines, "\n")
}
