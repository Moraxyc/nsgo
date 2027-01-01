//go:build darwin && !ios && nsgotest

package macos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestTestSurfaceMenuKeyItems(t *testing.T) {
	onMain(func() {
		loadAppKit()
		bar := mainMenu("en")
		defer bar.Send(selRelease)

		undoChars, undoIgnor := testEventChars(keyCodes["z"], flagCommand, "z", "z")
		undoItem := keyItem(bar, undoIgnor, flagCommand)
		if undoItem == 0 || objc.Send[objc.SEL](undoItem, sel("action")) != sel("undo:") {
			t.Fatalf("keyItem for Cmd+Z (%q, %q) = %#x, want undo:", undoChars, undoIgnor, undoItem)
		}

		redoChars, redoIgnor := testEventChars(keyCodes["z"], flagCommand|flagShift, "z", "z")
		if redoChars != "Z" || redoIgnor != "Z" {
			t.Fatalf("testEventChars for Cmd+Shift+Z = (%q, %q), want (\"Z\", \"Z\")", redoChars, redoIgnor)
		}
		redoItem := keyItem(bar, redoIgnor, flagCommand|flagShift)
		if redoItem == 0 || objc.Send[objc.SEL](redoItem, sel("action")) != sel("redo:") {
			t.Fatalf("keyItem for Cmd+Shift+Z = %#x, want redo:", redoItem)
		}
		if redoItem == undoItem {
			t.Fatal("Cmd+Shift+Z matched the Undo menu item instead of Redo")
		}
	})
}

func TestTestSurfaceRedoAndUndoGrouping(t *testing.T) {
	if os.Getenv("NSGO_TEST_SURFACE_UNDO_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_SURFACE_UNDO_PROCESS="+t.Name(), "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}

	done := make(chan error, 1)
	onMain(func() {
		app := startApp(Options{Title: "NSGo test", HideDock: true}, nil)
		testInputFilter = scripted.contains

		pb := generalPasteboard()
		var prevItems []driver.ClipboardItem
		if items, err := readClipboardItems(pb); err == nil {
			prevItems = items
		}
		restorePasteboard := func() {
			pb.Send(sel("clearContents"))
			if len(prevItems) > 0 {
				_ = writeClipboardItems(pb, prevItems)
			}
		}

		go func() {
			err := runTestSurfaceRedoAndUndoChecks()
			onMainSync(func() {
				restorePasteboard()
				finish()
			})
			done <- err
		}()

		app.Send(sel("run"))
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func runTestSurfaceRedoAndUndoChecks() error {
	for _, multiline := range []bool{false, true} {
		kind := "single-line"
		if multiline {
			kind = "multiline"
		}
		if err := checkTestSurfaceUndoKind(kind, multiline); err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
	}
	return nil
}

func checkTestSurfaceUndoKind(kind string, multiline bool) error {
	var (
		mu             sync.Mutex
		rootScope      *core.Scope
		editorRef      core.Ref
		padRef         core.Ref
		overrideAlways atomic.Bool
		consumePadKey  atomic.Bool
		alwaysCalls    atomic.Int32
		autoCalls      atomic.Int32
		padEvents      []string
		editorFocused  atomic.Bool
		padFocused     atomic.Bool
		currentText    atomic.Value
	)
	currentText.Store("")

	h := &host{}
	surf, err := h.Open(core.AppRoot(func(cx *core.Scope) {
		cx.SetMainView(func(cx *core.Scope) core.Node {
			rootScope = cx
			showAlways := core.NewSignal(cx, false)
			cx.OnKey("mod+shift+z", func() { autoCalls.Add(1) })
			cx.OnKeyWith("mod+9", core.KeyOptions{When: core.KeyAlways}, func() {
				showAlways.Set(overrideAlways.Load())
			})
			return core.View{
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(220), Padding: core.All(16)},
				Children: []core.Node{
					core.Show{When: showAlways.Get, Then: func(cx *core.Scope) core.Node {
						cx.OnKeyWith("mod+shift+z", core.KeyOptions{When: core.KeyAlways}, func() {
							alwaysCalls.Add(1)
						})
						return core.Group{}
					}},
					core.Input{
						TestID:    "editor",
						Ref:       &editorRef,
						Multiline: multiline,
						AutoFocus: true,
						Style:     core.Style{Width: core.Pt(360), Height: core.Pt(60)},
						OnFocus:   func() { editorFocused.Store(true) },
						OnBlur:    func() { editorFocused.Store(false) },
						OnChange:  func(s string) { currentText.Store(s) },
					},
					core.View{
						TestID:    "pad",
						Ref:       &padRef,
						Focusable: func() bool { return true },
						Style:     core.Style{Width: core.Pt(120), Height: core.Pt(40)},
						OnFocus:   func() { padFocused.Store(true) },
						OnBlur:    func() { padFocused.Store(false) },
						OnKeyDown: func(e core.KeyEvent) bool {
							mu.Lock()
							padEvents = append(padEvents, "d:"+e.Shortcut())
							mu.Unlock()
							return consumePadKey.Load()
						},
						OnKeyUp: func(e core.KeyEvent) {
							mu.Lock()
							padEvents = append(padEvents, "u:"+e.Key)
							mu.Unlock()
						},
					},
				},
			}
		})
	}), testhost.Options{Size: driver.Size{Width: 400, Height: 220}})
	if err != nil {
		return err
	}
	ts := surf.(*testSurface)
	defer func() {
		onMainSync(func() {
			for s := range surfaces {
				if s.test == ts.test && !s.closed {
					s.destroy()
				}
			}
		})
	}()

	settle := func() error {
		ts.Sync()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return ts.WaitApplied(ctx)
	}
	waitFor := func(desc string, cond func() bool) error {
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			_ = settle()
			if cond() {
				return nil
			}
		}
		return fmt.Errorf("timed out waiting for %s (text=%q)", desc, currentText.Load())
	}
	post := func(fn func()) error {
		done := make(chan struct{})
		rootScope.Post(func() {
			fn()
			close(done)
		})
		<-done
		return settle()
	}
	setClip := func(text string) {
		onMainSync(func() {
			setClipboardText(generalPasteboard(), text)
		})
	}
	nativeText := func() (got string) {
		ts.follow()
		onMainSync(func() {
			if r := ts.s.firstResponder(); r != 0 && objc.Send[bool](r, sel("isKindOfClass:"), apple.Class("NSText")) {
				got = apple.GoString(r.Send(sel("string")))
			}
		})
		return got
	}
	expectText := func(step, want string) error {
		if err := settle(); err != nil {
			return fmt.Errorf("%s settle: %w", step, err)
		}
		if got := nativeText(); got != want {
			return fmt.Errorf("%s: native editor text = %q, want %q", step, got, want)
		}
		if err := waitFor(step+" OnChange "+want, func() bool { return currentText.Load() == want }); err != nil {
			var known, inTxt string
			onMainSync(func() {
				for _, v := range ts.s.views {
					if v != nil && v.input != nil {
						known, inTxt = v.input.fs.Known(), v.input.text()
					}
				}
			})
			return fmt.Errorf("%w (native=%q in.text=%q fs.Known=%q)", err, nativeText(), inTxt, known)
		}
		return nil
	}

	if err := waitFor(kind+" initial focus", editorFocused.Load); err != nil {
		return err
	}

	// 1. Bug 1: Compose + Commit + mod+v, then mod+z (Undo) and mod+shift+z (Redo).
	if err := ts.Compose("he"); err != nil {
		return err
	}
	if err := ts.Commit("hello"); err != nil {
		return err
	}
	if err := expectText("after Commit", "hello"); err != nil {
		return err
	}
	setClip(" world")
	if err := ts.Key("mod+v"); err != nil {
		return err
	}
	if err := expectText("after first mod+v", "hello world"); err != nil {
		return err
	}
	if err := ts.Key("mod+z"); err != nil {
		return err
	}
	if err := expectText("after mod+z", "hello"); err != nil {
		return err
	}
	if err := ts.Key("mod+shift+z"); err != nil {
		return err
	}
	if err := expectText("after mod+shift+z", "hello world"); err != nil {
		return err
	}
	if autoCalls.Load() != 0 {
		return fmt.Errorf("KeyAuto mod+shift+z fired %d times while editing, want 0", autoCalls.Load())
	}

	// Held Shift + mod+z also triggers Redo.
	if err := ts.Key("mod+z"); err != nil {
		return err
	}
	if err := expectText("after second mod+z", "hello"); err != nil {
		return err
	}
	if err := ts.KeyDown("shift"); err != nil {
		return err
	}
	if err := ts.Key("mod+z"); err != nil {
		return err
	}
	if err := ts.KeyUp("shift"); err != nil {
		return err
	}
	if err := expectText("after KeyDown(shift)+Key(mod+z)", "hello world"); err != nil {
		return err
	}

	// 2. App keymap override (KeyAlways) and OnKeyDown interception of mod+shift+z.
	if err := ts.Key("mod+z"); err != nil {
		return err
	}
	if err := expectText("before KeyAlways override", "hello"); err != nil {
		return err
	}
	overrideAlways.Store(true)
	if err := ts.Key("mod+9"); err != nil {
		return err
	}
	if err := settle(); err != nil {
		return err
	}
	if err := ts.Key("mod+shift+z"); err != nil {
		return err
	}
	if err := waitFor("KeyAlways mod+shift+z", func() bool { return alwaysCalls.Load() == 1 }); err != nil {
		return err
	}
	if got := nativeText(); got != "hello" {
		return fmt.Errorf("KeyAlways mod+shift+z ran native Redo: text = %q, want %q", got, "hello")
	}
	var heldCount int
	onMainSync(func() { heldCount = len(ts.s.keysHeld) })
	if heldCount != 0 {
		return fmt.Errorf("keysHeld = %d after intercepted mod+shift+z, want 0", heldCount)
	}

	// Removing KeyAlways restores native Redo in the focused editor.
	overrideAlways.Store(false)
	if err := ts.Key("mod+9"); err != nil {
		return err
	}
	if err := settle(); err != nil {
		return err
	}
	if err := ts.Key("mod+shift+z"); err != nil {
		return err
	}
	if err := expectText("after removing KeyAlways", "hello world"); err != nil {
		return err
	}

	// With a non-text view focused, KeyAuto mod+shift+z fires unless OnKeyDown consumes it.
	if err := post(padRef.Focus); err != nil {
		return err
	}
	if err := waitFor("pad focused", padFocused.Load); err != nil {
		return err
	}
	if err := ts.Key("mod+shift+z"); err != nil {
		return err
	}
	if err := waitFor("KeyAuto mod+shift+z on pad", func() bool { return autoCalls.Load() == 1 }); err != nil {
		return err
	}
	consumePadKey.Store(true)
	mu.Lock()
	padEvents = nil
	mu.Unlock()
	if err := ts.Key("mod+shift+z"); err != nil {
		return err
	}
	if err := settle(); err != nil {
		return err
	}
	if autoCalls.Load() != 1 {
		return fmt.Errorf("OnKeyDown-consumed mod+shift+z still ran KeyAuto binding (%d)", autoCalls.Load())
	}
	mu.Lock()
	gotPad := fmt.Sprint(padEvents)
	mu.Unlock()
	if gotPad != "[d:shift+meta+z u:z]" {
		return fmt.Errorf("pad key events = %s, want [d:shift+meta+z u:z]", gotPad)
	}
	consumePadKey.Store(false)

	// Return focus to the editor.
	if err := post(editorRef.Focus); err != nil {
		return err
	}
	if err := waitFor("editor refocused", editorFocused.Load); err != nil {
		return err
	}

	// 3. Bug 2: Consecutive mod+v pastes with NO intervening key or sleep undo one paste at a time.
	if err := ts.Key("mod+a"); err != nil {
		return err
	}
	setClip("BASE")
	if err := ts.Key("mod+v"); err != nil {
		return err
	}
	setClip("_ONE")
	if err := ts.Key("mod+v"); err != nil {
		return err
	}
	setClip("_TWO")
	if err := ts.Key("mod+v"); err != nil {
		return err
	}
	if err := expectText("after three consecutive pastes", "BASE_ONE_TWO"); err != nil {
		return err
	}
	if err := ts.Key("mod+z"); err != nil {
		return err
	}
	if err := expectText("undo second paste only", "BASE_ONE"); err != nil {
		return err
	}
	if err := ts.Key("mod+z"); err != nil {
		return err
	}
	if err := expectText("undo first paste only", "BASE"); err != nil {
		return err
	}
	if err := ts.Key("mod+shift+z"); err != nil {
		return err
	}
	if err := expectText("redo first paste", "BASE_ONE"); err != nil {
		return err
	}
	if err := ts.Key("mod+shift+z"); err != nil {
		return err
	}
	if err := expectText("redo second paste", "BASE_ONE_TWO"); err != nil {
		return err
	}

	// 4. Consecutive Ref.InsertText calls followed by mod+v stay in distinct undo steps.
	if err := post(func() { editorRef.InsertText("_INS1") }); err != nil {
		return err
	}
	if err := post(func() { editorRef.InsertText("_INS2") }); err != nil {
		return err
	}
	setClip("_PASTE")
	if err := ts.Key("mod+v"); err != nil {
		return err
	}
	if err := expectText("after InsertText + mod+v", "BASE_ONE_TWO_INS1_INS2_PASTE"); err != nil {
		return err
	}
	for _, step := range []struct {
		key  string
		want string
	}{
		{"mod+z", "BASE_ONE_TWO_INS1_INS2"},
		{"mod+z", "BASE_ONE_TWO_INS1"},
		{"mod+z", "BASE_ONE_TWO"},
		{"mod+shift+z", "BASE_ONE_TWO_INS1"},
		{"mod+shift+z", "BASE_ONE_TWO_INS1_INS2"},
		{"mod+shift+z", "BASE_ONE_TWO_INS1_INS2_PASTE"},
	} {
		if err := ts.Key(step.key); err != nil {
			return err
		}
		if err := expectText(step.key+" -> "+step.want, step.want); err != nil {
			return err
		}
	}

	// 5. Shifted letter Key / KeyDown+Key types uppercase ASCII letters.
	if err := ts.Key("mod+a"); err != nil {
		return err
	}
	if err := ts.Key("shift+a"); err != nil {
		return err
	}
	if err := ts.KeyDown("shift"); err != nil {
		return err
	}
	if err := ts.Key("b"); err != nil {
		return err
	}
	if err := ts.KeyUp("shift"); err != nil {
		return err
	}
	return expectText("shifted ASCII letters", "AB")
}

func TestMenuItemIgnoresForeignTag(t *testing.T) {
	onMain(func() {
		loadAppKit()
		menu := objc.ID(apple.Class("NSMenu")).Send(selNew)
		defer menu.Send(selRelease)

		// AppKit can add a Writing Tools command with the same tag as an application action.
		const id = 11
		foreign := menu.Send(sel("addItemWithTitle:action:keyEquivalent:"), apple.NSString("System command"), sel("copy:"), apple.NSString(""))
		foreign.Send(sel("setTag:"), id)
		if got, parent := menuItem(menu, id); got != 0 || parent != 0 {
			t.Errorf("a system command matched action %d", id)
		}

		command := (&surface{}).item(driver.MenuEntry{ID: id, Label: "Command Center"})
		defer command.Send(selRelease)
		menu.Send(sel("addItem:"), command)
		if got, parent := menuItem(menu, id); got != command || parent != menu {
			t.Errorf("lookup returned (%#x, %#x), want (%#x, %#x)", got, parent, command, menu)
		}
	})
}
