//go:build linux && !android

package linux

import (
	"os"
	"os/exec"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

func TestLineBreaks(t *testing.T) {
	linebreaktest.Check(t, PlatformTextEngine(), driver.Font{Size: 14})
}

func TestLineBreaksKeepWords(t *testing.T) {
	linebreaktest.CheckWords(t, PlatformTextEngine(), driver.Font{Size: 14})
}

func TestLineBreaksFillColumns(t *testing.T) {
	linebreaktest.CheckColumns(t, PlatformTextEngine(), driver.Font{Size: 14})
}

// TestLineBreaksKeepTheText selects all of a text broken into lines, as a copy takes it, and finds the text by its name on the AT-SPI bus, where a screen reader reads it.
func TestLineBreaksKeepTheText(t *testing.T) {
	if os.Getenv("NSGO_TEST_ACCESS_WANT") != "" {
		node, _, _, _ := findAccessTestNode(t)
		gObjectUnref(node)
		return
	}
	if os.Getenv("NSGO_TEST_ACCESS_PROCESS") != t.Name() {
		bus, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("needs dbus-run-session")
		}
		cmd := exec.Command(bus, "--", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=45s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACCESS_PROCESS="+t.Name(), "GTK_A11Y=atspi")
		runAccessibilityProcess(t, cmd)
		return
	}
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetTitle("line-breaks|ready")
		return core.View{Selectable: true, Style: core.Style{Width: core.Pt(200), Height: core.Pt(300), AlignItems: core.AlignStart}, Children: []core.Node{
			core.Text{Content: accessTestLabel, Style: core.Style{Width: core.Pt(60), FontSize: 16, LineBreak: core.LineBreakAnywhere}},
		}}
	}, Options{Title: "line-breaks", Width: 200, Height: 300})
	waitForTitle(t, w, "line-breaks|ready")
	w.onLoop(t, func() {
		for _, v := range w.views {
			if v == nil || v.kind != driver.KindText || v.plain != accessTestLabel {
				continue
			}
			b, _ := w.surfaceBounds(v)
			if b.Size.Height < 16*4 {
				t.Errorf("the text is %v high: its lines did not break", b.Size.Height)
			}
			at := driver.Point{X: b.Origin.X + 5, Y: b.Origin.Y + 5}
			w.pointerDown(at, 1, 0, 0, 1)
			w.pointerUp(at)
			w.selectKey('a', gdkControl)
			if w.selecting == nil {
				t.Error("nothing is selected")
			} else if got := w.selecting.Model.Text(w.selecting); got != accessTestLabel {
				t.Errorf("the selection is %q", got)
			}
			return
		}
		t.Error("the text was not drawn")
	})
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=15s")
	cmd.Env = append(os.Environ(), "NSGO_TEST_ACCESS_WANT=true")
	runAccessibilityProcess(t, cmd)
}
