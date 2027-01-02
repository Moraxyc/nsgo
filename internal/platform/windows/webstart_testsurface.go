//go:build windows && (nsgotest || nsgoautomation)

package windows

import "github.com/nsgo-dev/nsgo/internal/testhost"

var _ testhost.SessionDiagnosticSurface = (*testSurface)(nil)

// SessionDiagnostic implements testhost.SessionDiagnosticSurface, reporting
// startup phase and milestone durations for any active WebView2 views when a
// test fails without blocking on the window's UI thread.
func (t *testSurface) SessionDiagnostic() string {
	if t == nil {
		return ""
	}
	return webStartDiagnostic(t.w, t.test)
}
