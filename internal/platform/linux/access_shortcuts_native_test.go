//go:build linux && !android

package linux

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/core"
)

// TestKeyShortcutsReachATSPI reads the keyshortcuts attribute, which Orca speaks, of a view with KeyShortcuts as they change and go. GTK gives it to AT-SPI from 4.18 on.
func TestKeyShortcutsReachATSPI(t *testing.T) {
	if want, ok := os.LookupEnv("NSGO_TEST_SHORTCUTS_WANT"); ok {
		node, _, _, clear := findAccessTestNode(t)
		defer gObjectUnref(node)
		lib, err := purego.Dlopen("libatspi.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			t.Skip("needs libatspi: ", err)
		}
		glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			t.Fatal(err)
		}
		var attributes func(uintptr, uintptr) uintptr
		var lookup func(uintptr, *byte) uintptr
		var unref func(uintptr)
		purego.RegisterLibFunc(&attributes, lib, "atspi_accessible_get_attributes")
		purego.RegisterLibFunc(&lookup, glib, "g_hash_table_lookup")
		purego.RegisterLibFunc(&unref, glib, "g_hash_table_unref")
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			clear(node)
			got := ""
			if table := attributes(node, 0); table != 0 {
				if s := lookup(table, cstr("keyshortcuts")); s != 0 {
					got = goString(s)
				}
				unref(table)
			}
			if got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("AT-SPI keyshortcuts = %q, want %q", got, want)
			}
		}
	}
	if os.Getenv("NSGO_TEST_ACCESS_PROCESS") != t.Name() {
		bus, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("needs dbus-run-session")
		}
		cmd := exec.Command(bus, "--", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=60s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACCESS_PROCESS="+t.Name(), "GTK_A11Y=atspi")
		runAccessibilityProcess(t, cmd)
		return
	}
	var set func(string)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		keys := core.NewSignal(cx, "mod+shift+k alt+up")
		set = func(v string) { cx.Post(func() { keys.Set(v) }) }
		cx.Effect(func() { cx.SetTitle("access-shortcuts|" + keys.Get()) })
		return core.View{Role: core.RoleButton, Label: accessTestLabel, KeyShortcutsFunc: keys.Get, OnPress: func(core.PressEvent) {},
			Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}
	}, Options{Title: "access-shortcuts", Width: 150, Height: 150})
	waitForTitle(t, w, "access-shortcuts|mod+shift+k alt+up")
	if gtkGetMinorVersion != nil && gtkGetMinorVersion() < 18 {
		t.Skip("GTK gives AT-SPI no shortcuts before 4.18")
	}
	for _, step := range []struct{ keys, want string }{{"mod+shift+k alt+up", "Control+Shift+K Alt+ArrowUp"}, {"3", "3"}, {"", ""}, {"mod+k", "Control+K"}} {
		set(step.keys)
		waitForTitle(t, w, "access-shortcuts|"+step.keys)
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=20s")
		cmd.Env = append(os.Environ(), fmt.Sprintf("NSGO_TEST_SHORTCUTS_WANT=%s", step.want))
		runAccessibilityProcess(t, cmd)
	}
}
