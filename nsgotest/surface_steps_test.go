package nsgotest

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

type surfaceStepState struct {
	value                                        *core.Signal[string]
	disabled                                     *core.Signal[bool]
	presses, entered, left, context, dragEntered int
	drops                                        []string
}

func surfaceStepForm(name string, state *surfaceStepState) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		state.value, state.disabled = core.NewSignal(cx, "start"), core.NewSignal(cx, false)
		return core.View{TestID: "form", Style: core.Style{FlexGrow: 1, Gap: 4}, Children: []core.Node{
			core.Text{TestID: "title", Content: name, Style: core.Style{Height: core.Pt(20)}},
			core.Input{TestID: "field", Value: state.value.Get, OnChange: state.value.Set, Style: core.Style{Height: core.Pt(28)}},
			core.View{TestID: "action", Role: core.RoleButton, Label: "Apply", Disabled: state.disabled.Get,
				Style:        core.Style{Height: core.Pt(28)},
				OnPress:      func(core.PressEvent) { state.presses++; state.disabled.Set(true) },
				OnMouseEnter: func(core.MouseEvent) { state.entered++ }, OnMouseLeave: func(core.MouseEvent) { state.left++ },
				OnContextMenu: func(core.ContextMenuEvent) { state.context++ }, Children: []core.Node{core.Text{Content: "Apply"}}},
			core.Text{TestID: "status", ContentFunc: func() string { return name + " " + state.value.Get() }, Style: core.Style{Height: core.Pt(20)}},
			core.View{TestID: "drop", Style: core.Style{Height: core.Pt(24)},
				OnFileDragEnter: func() { state.dragEntered++ }, OnFileDrop: func(uris []string) { state.drops = slices.Clone(uris) }},
		}}
	}
}

func startSurfaceSteps(t testing.TB, os core.OS, nested bool) (*App, *surfaceStepState, *surfaceStepState, *desktop.Window) {
	mainState, inspectorState := &surfaceStepState{}, &surfaceStepState{}
	var inspector *desktop.Window
	app := StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(surfaceStepForm("Main", mainState))
		inspector = desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Inspector", Width: 220, Height: 220}, surfaceStepForm("Inspector", inspectorState))
		if nested {
			desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Child", Width: 180, Height: 160, Parent: inspector}, surfaceStepForm("Child", &surfaceStepState{}))
		}
	}, Environment(core.Environment{OS: os, Idiom: core.IdiomDesktop}), Size(320, 220))
	return app, mainState, inspectorState, inspector
}

func TestSurfaceLocalStepsAcrossWindows(t *testing.T) {
	platforms := []core.OS{core.OSMacOS, core.OSWindows, core.OSLinux}
	if target := Target(); target != "" {
		switch target {
		case "macos":
			platforms = []core.OS{core.OSMacOS}
		case "windows":
			platforms = []core.OS{core.OSWindows}
		case "linux":
			platforms = []core.OS{core.OSLinux}
		default:
			t.Skip("requires native app windows")
		}
	}
	for _, os := range platforms {
		t.Run(map[core.OS]string{core.OSMacOS: "macos", core.OSWindows: "windows", core.OSLinux: "linux"}[os], func(t *testing.T) {
			app, mainState, inspectorState, _ := startSurfaceSteps(t, os, false)
			main, inspector := app.Surface("index:0"), app.Surface("title:Inspector")
			if !inspector.Exists("text:Inspector") || inspector.Exists("text:Main") || !slices.Contains(inspector.Texts(), "Inspector") {
				t.Fatal("surface queries crossed windows")
			}
			if len(inspector.QueryMounted("id:field")) != 1 || !inspector.Enabled("id:action") {
				t.Fatal("surface mounted or enabled query lost its view")
			}
			inspector.Hover("id:action")
			inspector.HoverOut()
			inspector.RightClick("id:action")
			if inspectorState.entered == 0 || inspectorState.left == 0 || inspectorState.context != 1 || mainState.entered != 0 || mainState.context != 0 {
				t.Fatalf("pointer routes: main=%+v inspector=%+v", mainState, inspectorState)
			}
			inspector.Clear("id:field")
			inspector.Type("id:field", "settings")
			inspector.Focus("id:field")
			if !inspector.Find("id:field").Focused || inspector.Find("id:field").Text != "settings" || main.Find("id:field").Text != "start" {
				t.Fatal("editing or focus crossed surfaces")
			}
			inspector.Focus("id:action")
			inspector.Key("Return")
			if inspectorState.presses != 1 || mainState.presses != 0 || inspector.Enabled("id:action") || !main.Enabled("id:action") {
				t.Fatal("keyboard activation or disabled state crossed surfaces")
			}
			mainSize := main.Find("id:form").Frame.Size
			inspector.Resize(260, 180)
			if got := inspector.Find("id:form").Frame.Size; got != (core.Size{Width: 260, Height: 180}) || main.Find("id:form").Frame.Size != mainSize {
				t.Fatalf("resize changed the wrong surface: inspector=%v main=%v", got, main.Find("id:form").Frame.Size)
			}
			posted := make(chan struct{})
			go func() { inspector.Post(func() { inspectorState.value.Set("queued") }); close(posted) }()
			<-posted
			inspector.WaitFor(`text:"Inspector queued"`, time.Second)
			if main.Find("id:status").Text != "Main start" {
				t.Fatal("queued post changed the main window")
			}
			inspector.Post(func() { inspectorState.value.Set("done") })
			inspector.WaitForGone(`text:"Inspector queued"`, time.Second)
			inspector.WaitUntil(time.Second, func() bool { return inspector.Find("id:status").Text == "Inspector done" })
		})
	}
}

func TestSurfaceFileDropsAndModelPostsStayLocal(t *testing.T) {
	if Target() != "" {
		t.Skip("headless platform reports")
	}
	app, mainState, inspectorState, _ := startSurfaceSteps(t, core.OSMacOS, false)
	inspector := app.Surface("title:Inspector")
	inspector.DropFiles("id:drop", "file:///settings.txt")
	if inspectorState.dragEntered != 1 || !slices.Equal(inspectorState.drops, []string{"file:///settings.txt"}) || mainState.dragEntered != 0 || len(mainState.drops) != 0 {
		t.Fatal("file drops crossed surfaces")
	}
	// The partial App model also schedules through its owner, never a private undrained queue.
	inspector.model.Post(func() { inspectorState.value.Set("model post") })
	inspector.Settle()
	if inspector.Find("id:field").Text != "model post" || app.Find("id:field").Text != "start" {
		t.Fatal("model post was lost or routed to the main window")
	}
}

func TestSurfacePostsAndNestedWindowLifetimes(t *testing.T) {
	if target := Target(); target != "" && target != "macos" && target != "windows" && target != "linux" {
		t.Skip("requires native app windows")
	}
	app, _, state, window := startSurfaceSteps(t, core.OSMacOS, true)
	inspector, child := app.Surface("title:Inspector"), app.Surface("title:Child")
	calls := 0
	child.Post(func() { calls++; state.value.Set("before close") })
	inspector.Settle()
	if calls != 1 || inspector.Find("id:field").Text != "before close" {
		t.Fatal("child's queued post did not use the shared graph")
	}
	app.Post(window.Close)
	app.Settle()
	if len(app.Surfaces()) != 1 || !inspector.closed || !child.closed || app.Find("id:field").Text != "start" {
		t.Fatal("closing a parent left its child open or affected the main window")
	}
}

func TestSurfaceClosedQueriesAndPostsNameTheirWindow(t *testing.T) {
	if Target() != "" {
		t.Skip("checks failure diagnostics in the headless model")
	}
	for _, queuedClose := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "queued close"}[queuedClose], func(t *testing.T) {
			ran := false
			message := fails(t, func(tb testing.TB) {
				app, _, _, window := startSurfaceSteps(tb, core.OSMacOS, true)
				child := app.Surface("title:Child")
				if queuedClose {
					app.Post(window.Close)
				} else {
					app.Surface("title:Inspector").Close()
				}
				child.Post(func() { ran = true })
				app.Settle()
			})
			if ran || !strings.Contains(message, `surface "Child" is closed`) {
				t.Fatalf("closed post ran=%v, message=%q", ran, message)
			}
		})
	}
	message := fails(t, func(tb testing.TB) {
		app, _, _, _ := startSurfaceSteps(tb, core.OSMacOS, false)
		window := app.Surface("title:Inspector")
		window.Close()
		window.Exists("id:field")
	})
	if !strings.Contains(message, `surface "Inspector" is closed`) {
		t.Fatalf("closed query = %q", message)
	}
}

func TestSurfaceDoublePressPanAndPinch(t *testing.T) {
	if target := Target(); target != "" && target != "macos" && target != "windows" && target != "linux" {
		t.Skip("requires native app windows")
	}
	var mainClicks, inspectorClicks []int
	var mainPan, inspectorPan core.PanEvent
	var mainPinch, inspectorPinch []core.GestureEvent
	stage := func(clicks *[]int, pan *core.PanEvent, pinch *[]core.GestureEvent) func(*core.Scope) core.Node {
		return func(*core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(40)}, Children: []core.Node{
				core.View{
					TestID:  "stage",
					Style:   core.Style{Width: core.Pt(120), Height: core.Pt(100)},
					OnPress: func(e core.PressEvent) { *clicks = append(*clicks, e.Clicks) },
					OnPan:   func(e core.PanEvent) { *pan = e },
					OnPinch: func(e core.GestureEvent) { *pinch = append(*pinch, e) },
				},
			}}
		}
	}
	app := StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(stage(&mainClicks, &mainPan, &mainPinch))
		desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Viewer", Width: 240, Height: 200}, stage(&inspectorClicks, &inspectorPan, &inspectorPinch))
	}, Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), Size(240, 200))

	viewer := app.Surface("title:Viewer")
	viewer.DoublePress("id:stage")
	if !slices.Equal(inspectorClicks, []int{1, 2}) || len(mainClicks) != 0 {
		t.Fatalf("double press clicks: viewer=%v main=%v", inspectorClicks, mainClicks)
	}
	viewer.Pan("id:stage", core.Point{X: 20, Y: 10}, core.Point{X: 36, Y: 24})
	if inspectorPan.Phase != core.GestureEnded || mainPan.Phase != 0 {
		t.Fatalf("pan phases: viewer=%+v main=%+v", inspectorPan, mainPan)
	}
	viewer.Pinch("id:stage", 1, 1.5, 2)
	if len(inspectorPinch) < 3 || inspectorPinch[0].Phase != core.GestureBegan || inspectorPinch[len(inspectorPinch)-1].Phase != core.GestureEnded || len(mainPinch) != 0 {
		t.Fatalf("pinch events: viewer=%+v main=%+v", inspectorPinch, mainPinch)
	}
}

func TestSurfacePostsObserveEarlierNativeClosures(t *testing.T) {
	for _, staleBarrier := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh barrier", true: "earlier barrier"}[staleBarrier], func(t *testing.T) {
			tg, _, _ := engineFixture(t)
			tg.windowed = true
			child := tg.a.openSurface(SurfaceConfig{ID: 7, Title: "Child"}, nil, false)
			child.model.target = &target{a: child.model, owner: tg, surface: noSurface{}}
			release := make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()
			source := tg.surface
			tg.surface = settlingSurface{sync: func() { unblock(); source.Sync() }}
			if staleBarrier {
				// A timed-out earlier step can leave a completed barrier that predates the close. It must be consumed before a fresh one.
				tg.syncing = make(chan struct{})
				close(tg.syncing)
			}
			var ran atomic.Bool
			message := fails(t, func(tb testing.TB) {
				original := tg.a.t
				tg.a.t = tb
				defer func() { tg.a.t = original }()
				tg.a.Post(func() {
					<-release
					tg.mu.Lock()
					tg.updates = append(tg.updates, targetUpdate{surface: 7, batch: &driver.MountBatch{}, closed: true})
					tg.mu.Unlock()
				})
				child.Post(func() { ran.Store(true) })
				tg.runPosts()
				// If the post missed the closure, finish both barriers so the assertion also observes any incorrectly dispatched callback.
				deadline := time.Now().Add(time.Second)
				tg.sync(deadline)
				tg.sync(deadline)
			})
			if ran.Load() || !strings.Contains(message, `surface "Child" is closed`) {
				t.Fatalf("closed native post ran=%v, message=%q", ran.Load(), message)
			}
		})
	}
}

func TestSurfaceEndWebProcess(t *testing.T) {
	if Target() != "" {
		t.Skip("headless platform reports")
	}
	ref := new(core.Ref)
	var errs []error
	var evalErr error
	app := StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(func(*core.Scope) core.Node {
			return core.View{TestID: "root", Style: core.Style{Width: core.Pt(200), Height: core.Pt(120)}}
		})
		desktop.OpenWindow(cx, desktop.WindowOptions{Title: "WebChild", Width: 240, Height: 180}, func(*core.Scope) core.Node {
			return core.WebView{
				Ref:     ref,
				TestID:  "child-web",
				Source:  core.WebSrc("https://example.com/panel"),
				OnError: func(err error) { errs = append(errs, err) },
				Style:   core.Style{Width: core.Pt(200), Height: core.Pt(120)},
			}
		})
	}, Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, HasWebView: true}), Size(320, 220))
	win := app.Surface("title:WebChild")
	win.Post(func() {
		ref.Evaluate("1", func(_ string, err error) { evalErr = err })
	})
	win.EndWebProcess("id:child-web")
	var we *core.WebError
	if len(errs) != 1 || !errors.As(errs[0], &we) || !errors.Is(we, core.ErrWebProcessGone) || we.URL != "https://example.com/panel" {
		t.Fatalf("secondary surface OnError = %v, want one *WebError wrapping ErrWebProcessGone", errs)
	}
	if !errors.Is(evalErr, core.ErrWebProcessGone) {
		t.Fatalf("secondary surface pending Evaluate = %v, want ErrWebProcessGone", evalErr)
	}
}

// A YieldsToMenu binding in a window the app opened leaves its key to the menu item that takes it there: on Windows and Linux one of the window's own menu, then one of the app's own surface's, and on macOS one of the menu any surface sent last. It takes the key back as that item is disabled or its menu goes.
func TestYieldingBindingInASecondWindow(t *testing.T) {
	if Target() != "" {
		t.Skip("checks the headless menu model")
	}
	for _, os := range []core.OS{core.OSWindows, core.OSLinux, core.OSMacOS} {
		t.Run(string(os), func(t *testing.T) {
			var got []string
			var appScope, notesScope *core.Scope
			var window *desktop.Window
			menu := func(name string, change func(*desktop.MenuItem)) []desktop.MenuItem {
				item := desktop.MenuItem{Label: name, Shortcut: "mod+r", OnSelect: func() { got = append(got, name) }}
				if change != nil {
					change(&item)
				}
				return []desktop.MenuItem{{Label: "File", Items: []desktop.MenuItem{item}}}
			}
			disabled := func(item *desktop.MenuItem) { item.Disabled = true }
			app := StartApp(t, func(cx *core.Scope) {
				appScope = cx
				cx.SetMainView(func(*core.Scope) core.Node { return core.Text{Content: "main"} })
				window = desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Notes", Width: 200, Height: 100}, func(cx *core.Scope) core.Node {
					notesScope = cx
					cx.OnKeyWith("mod+r", core.KeyOptions{When: core.KeyAlways, YieldsToMenu: true}, func() { got = append(got, "binding") })
					return core.Input{TestID: "field"}
				})
			}, Environment(core.Environment{OS: os, Idiom: core.IdiomDesktop}))
			notes := app.Surface("title:Notes")
			step := func(name, want string, do func()) {
				t.Helper()
				if do != nil {
					app.Post(do)
					app.Settle()
				}
				got = nil
				notes.Key("mod+r")
				if s := strings.Join(got, " "); s != want {
					t.Fatalf("%s: mod+r ran %q, want %q", name, s, want)
				}
			}
			set := func(scope **core.Scope, items []desktop.MenuItem) func() {
				return func() { desktop.SetApplicationMenu(*scope, items) }
			}
			step("no menu", "binding", nil)
			step("the app's item", "app", set(&appScope, menu("app", nil)))
			step("the app's item disabled", "binding", set(&appScope, menu("app", disabled)))
			step("the app's item enabled again", "app", set(&appScope, menu("app", nil)))
			// What an item of the app's takes under one of the window's that does not: the Mac's menu bar shows the window's alone.
			under := "app"
			if os == core.OSMacOS {
				under = "binding"
			}
			step("the window's own item", "own", set(&notesScope, menu("own", nil)))
			step("the window's own item disabled", under, set(&notesScope, menu("own", disabled)))
			notes.Focus("id:field")
			step("the window's own item leaving the key to the field", "binding", set(&notesScope, menu("own", func(item *desktop.MenuItem) { item.When = core.MenuNotEditing })))
			step("the window's own menu gone", under, set(&notesScope, nil))
			step("the app's menu gone", "binding", set(&appScope, nil))

			// In the main window, the menu bar's item runs on the Mac, and the app's comes back as the window whose menu it was closes.
			main := func(name, want string) {
				t.Helper()
				got = nil
				app.Key("mod+r")
				if s := strings.Join(got, " "); s != want {
					t.Fatalf("%s: mod+r in the main window ran %q, want %q", name, s, want)
				}
			}
			step("the app's item again", "app", set(&appScope, menu("app", nil)))
			step("the window's own item again", "own", set(&notesScope, menu("own", nil)))
			if os == core.OSMacOS {
				main("the second window's menu last", "own")
			} else {
				main("the second window's menu last", "app")
			}
			app.Post(window.Close)
			app.Settle()
			main("the second window closed", "app")
		})
	}
}

// Each window's keys look in its own application menu on Windows and Linux, where a window without an item for the key asks the app's own surface; macOS has one menu bar for every window. A role item acts on the window the key was pressed in.
func TestMenuShortcutsInASecondWindow(t *testing.T) {
	if Target() != "" {
		t.Skip("checks the headless menu model")
	}
	for _, c := range []struct {
		os        core.OS
		main, app string // what the shortcut both windows have runs in the main window, and the app's own surface's in the second
	}{
		{core.OSWindows, "main", "app"},
		{core.OSLinux, "main", "app"},
		{core.OSMacOS, "notes", ""}, // the menu sent last
	} {
		t.Run(string(c.os), func(t *testing.T) {
			var got []string
			var mainEnv, notesEnv *core.Env
			menu := func(items ...desktop.MenuItem) []desktop.MenuItem {
				return []desktop.MenuItem{{Label: "File", Items: items}}
			}
			item := func(name, key string) desktop.MenuItem {
				return desktop.MenuItem{Label: name, Shortcut: key, OnSelect: func() { got = append(got, name) }}
			}
			app := StartApp(t, func(cx *core.Scope) {
				desktop.SetApplicationMenu(cx, menu(item("app", "mod+j"), item("app again", "mod+k")))
				cx.SetMainView(func(cx *core.Scope) core.Node {
					mainEnv = cx.Env()
					desktop.SetApplicationMenu(cx, menu(item("main", "mod+n")))
					return core.Text{Content: "main"}
				})
				desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Notes", Width: 200, Height: 100}, func(cx *core.Scope) core.Node {
					notesEnv = cx.Env()
					cx.OnKeyWith("mod+shift+n", core.KeyOptions{YieldsToMenu: true}, func() { got = append(got, "binding") })
					leaves := item("notes field", "mod+k")
					leaves.When = core.MenuNotEditing
					desktop.SetApplicationMenu(cx, menu(item("notes", "mod+n"), item("own", "mod+shift+n"), leaves,
						desktop.MenuItem{Label: "Full Screen", Role: desktop.MenuToggleFullScreen, Shortcut: "mod+f11"}, desktop.MenuItem{Label: "Close", Role: desktop.MenuClose, Shortcut: "mod+w"}))
					return core.Input{TestID: "field"}
				})
			}, Environment(core.Environment{OS: c.os, Idiom: core.IdiomDesktop}))
			notes := app.Surface("title:Notes")
			check := func(step, want string) {
				t.Helper()
				if s := strings.Join(got, " "); s != want {
					t.Fatalf("%s ran %q, want %q", step, s, want)
				}
				got = nil
			}
			app.Key("mod+n")
			check("mod+n in the main window", c.main)
			notes.Key("mod+n")
			check("mod+n in the second window", "notes")
			notes.Key("mod+j")
			check("mod+j in the second window", c.app)
			if c.os == core.OSMacOS {
				app.ChooseMenu("File", "notes")
				check("choosing from the menu bar", "notes")
				return
			}
			notes.Key("mod+shift+n")
			check("mod+shift+n in the second window", "own")
			notes.ChooseMenu("File", "own")
			check("choosing the second window's item", "own")
			app.ChooseMenu("File", "main")
			check("choosing the main window's item", "main")
			notes.Key("mod+k")
			check("mod+k in the second window", "notes field")
			notes.Focus("id:field")
			notes.Key("mod+k")
			check("mod+k in the second window's field", "")
			notes.Key("mod+f11")
			if !core.Untracked(app.root, notesEnv.FullScreen) || core.Untracked(app.root, mainEnv.FullScreen) {
				t.Fatal("Toggle Full Screen did not act on the second window alone")
			}
			notes.Key("mod+w")
			if len(app.Surfaces()) != 1 || app.Surface("index:0") != app.surfaceMain {
				t.Fatal("Close did not close the second window alone")
			}
		})
	}
}
