package nsgotest

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func TestRequestRestartReportsRestartKind(t *testing.T) {
	var restart, forced []bool
	cancel := false
	app := Start(t, func(cx *core.Scope) core.Node {
		desktop.OnQuitRequest(cx, func(q *desktop.QuitRequest) {
			restart = append(restart, q.Restart())
			forced = append(forced, q.Forced())
			if cancel {
				q.Cancel()
			}
		})
		return core.View{}
	}, Environment(core.Environment{OS: core.OSMacOS}))

	app.RequestQuit(false)
	if app.Quits != 1 || app.Restarts != 0 {
		t.Fatalf("user quit: quits=%d restarts=%d", app.Quits, app.Restarts)
	}
	cancel = true
	app.RequestRestart()
	if app.Quits != 1 || app.Restarts != 0 {
		t.Fatalf("canceled restart: quits=%d restarts=%d", app.Quits, app.Restarts)
	}
	cancel = false
	app.RequestRestart()
	if app.Quits != 2 || app.Restarts != 1 {
		t.Fatalf("approved restart: quits=%d restarts=%d", app.Quits, app.Restarts)
	}
	if !slices.Equal(restart, []bool{false, true, true}) || !slices.Equal(forced, []bool{false, false, false}) {
		t.Fatalf("handler saw restart=%v forced=%v", restart, forced)
	}
}
