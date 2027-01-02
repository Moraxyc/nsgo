package nsgotest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// fingerSurface records what the steps ask of the platform.
type fingerSurface struct {
	noSurface
	sent *[]string
}

func (fingerSurface) Sync() {}

func (s fingerSurface) Finger(phase driver.GesturePhase, index int, fingers []testhost.Finger, after time.Duration) error {
	line := fmt.Sprintf("%v of %d", phase, index)
	for _, f := range fingers {
		line += fmt.Sprintf(" %d@%v,%v", f.ID, f.X, f.Y)
	}
	if phase == driver.GestureChanged {
		line += fmt.Sprintf(" after %dms", after.Milliseconds())
	}
	*s.sent = append(*s.sent, line)
	return nil
}

func (s fingerSurface) ChooseEditAction(action driver.EditAction, clip driver.PasteEvent) error {
	*s.sent = append(*s.sent, fmt.Sprintf("choose %d %q", action, clip.Text))
	return nil
}

// On a target Touch puts a finger down through the platform and holds it between steps, beside the others down, and the test's end takes those left (#6946).
func TestTargetHoldsFingersBetweenSteps(t *testing.T) {
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "pad", OnTouch: func(core.TouchEvent) {}, Style: core.Style{Width: core.Pt(200), Height: core.Pt(200)}}
	}, Size(300, 400))
	var sent []string
	app.target = &target{a: app, surface: fingerSurface{sent: &sent}}
	defer func() { app.target = nil }()
	first := app.Touch("id:pad", core.Point{X: 10, Y: 20})
	first.Hold(100 * time.Millisecond)
	first.Move(core.Point{X: 15, Y: 20})
	second := app.Touch("id:pad", core.Point{X: 50, Y: 60})
	first.Lift()
	third := app.Touch("id:pad", core.Point{X: 70, Y: 80})
	if first.ID() != 0 || second.ID() != 1 || third.ID() != 0 {
		t.Errorf("the fingers are %d, %d and %d, want the lowest numbers free", first.ID(), second.ID(), third.ID())
	}
	log := fails(t, func(tb testing.TB) {
		old := app.t
		app.t = tb
		defer func() { app.t = old }()
		first.Move(core.Point{})
	})
	if !strings.Contains(log, "the finger is no longer down") {
		t.Errorf("moving a lifted finger logs %q", log)
	}
	app.target.releaseHeld()
	began, changed, ended, cancelled := driver.GestureBegan, driver.GestureChanged, driver.GestureEnded, driver.GestureCancelled
	want := []string{
		fmt.Sprintf("%v of 0 0@10,20", began),
		fmt.Sprintf("%v of 0 0@15,20 after 116ms", changed),
		fmt.Sprintf("%v of 1 0@15,20 1@50,60", began),
		fmt.Sprintf("%v of 0 0@15,20 1@50,60", ended),
		fmt.Sprintf("%v of 1 1@50,60 0@70,80", began),
		fmt.Sprintf("%v of -1 1@50,60 0@70,80", cancelled),
	}
	if !slices.Equal(sent, want) {
		t.Errorf("sent\n%s\nwant\n%s", strings.Join(sent, "\n"), strings.Join(want, "\n"))
	}
}

// On a target ChooseEditAction chooses in the platform's menu, with the test's clipboard for Paste.
func TestTargetChoosesInTheEditMenu(t *testing.T) {
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	app := Start(t, func(*core.Scope) core.Node { return core.Input{TestID: "field"} })
	var sent []string
	app.target = &target{a: app, surface: fingerSurface{sent: &sent}}
	defer func() { app.target = nil }()
	app.Clipboard = "clip"
	for _, action := range []core.EditAction{core.EditCopy, core.EditPaste} {
		app.EditMenu = &EditMenu{Input: app.Find("id:field"), Actions: core.EditCopy | core.EditPaste}
		app.ChooseEditAction(action)
	}
	if want := []string{fmt.Sprintf("choose %d %q", core.EditCopy, ""), fmt.Sprintf("choose %d %q", core.EditPaste, "clip")}; !slices.Equal(sent, want) || app.EditMenu != nil {
		t.Errorf("chose %q, the menu open: %v, want %q", sent, app.EditMenu != nil, want)
	}
}
