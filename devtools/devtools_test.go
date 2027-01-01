package devtools_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/devtools"
	idev "github.com/nsgo-dev/nsgo/internal/devtools"
	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func resetPanel(t *testing.T, opts ...devtools.Option) {
	t.Helper()
	devtools.ActivateDock("elements")
	devtools.Close()
	devtools.ClearLogs()
	devtools.ClearMessages()
	all := append([]devtools.Option{
		devtools.Shortcut(devtools.DefaultShortcut),
		devtools.PaletteShortcut(devtools.DefaultPaletteShortcut),
		devtools.WithVisibility(devtools.VisibilityNormal),
	}, opts...)
	devtools.Install(all...)
	t.Cleanup(func() {
		devtools.Close()
		devtools.ClearLogs()
		devtools.ClearMessages()
		devtools.Install(
			devtools.Shortcut(devtools.DefaultShortcut),
			devtools.PaletteShortcut(devtools.DefaultPaletteShortcut),
			devtools.WithVisibility(devtools.VisibilityNormal),
		)
	})
}

func TestFloatingDockPillOpensAndClosesPanel(t *testing.T) {
	resetPanel(t)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			TestID: "app-root",
			Children: []core.Node{
				core.Text{TestID: "app-hello", Content: "Hello App"},
			},
		}
	}, nsgotest.Size(960, 640))

	if !app.Exists("id:nsgo-devtools-pill") || !app.Exists("id:nsgo-devtools-fab") {
		t.Fatal("floating dock pill did not mount")
	}
	if app.Exists("id:nsgo-devtools-panel") {
		t.Fatal("debug panel should start closed by default")
	}

	app.Press("id:nsgo-devtools-fab")
	if !app.Exists("id:nsgo-devtools-panel") {
		t.Fatal("debug panel did not open after pressing floating dock button")
	}
	if !devtools.IsOpen() {
		t.Fatal("IsOpen() = false after opening")
	}

	app.Press("id:nsgo-devtools-close")
	if app.Exists("id:nsgo-devtools-panel") {
		t.Fatal("debug panel remained open after pressing close")
	}
	if devtools.IsOpen() {
		t.Fatal("IsOpen() = true after closing")
	}
}

func TestVisibilityHiddenAndProgrammaticToggle(t *testing.T) {
	resetPanel(t, devtools.WithVisibility(devtools.VisibilityHidden))

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "root"}
	}, nsgotest.Size(900, 600))

	if app.Exists("id:nsgo-devtools-panel") {
		t.Fatal("panel should start closed")
	}
	if app.Exists("id:nsgo-devtools-fab") {
		t.Fatal("VisibilityHidden should hide floating dock pill until revealed")
	}

	devtools.Open()
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:nsgo-devtools-panel") })

	devtools.Close()
	app.WaitUntil(2*time.Second, func() bool { return !app.Exists("id:nsgo-devtools-panel") })
	// Once revealed, the floating pill stays accessible for the session.
	if !app.Exists("id:nsgo-devtools-fab") {
		t.Fatal("floating dock pill should stay visible once revealed")
	}
}

func TestElementsExcludesSelfAndInspectsAppView(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			TestID: "app-shell",
			Style:  core.Style{Width: core.Pt(300), Height: core.Pt(200)},
			Children: []core.Node{
				core.Text{TestID: "greeting-text", Content: "Welcome"},
			},
		}
	}, nsgotest.Size(960, 640))

	// Elements tree populates asynchronously after app mount and must list app views only.
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists(`text:greeting-text`)
	})
	if app.Exists(`text:nsgo-devtools-panel`) || app.Exists(`text:nsgo-devtools-fab`) {
		t.Fatal("Elements dock leaked DevTools' own panel nodes")
	}

	app.Press(`text:greeting-text`)
	if !app.Exists(`text:"id:greeting-text"`) {
		t.Fatal("Elements details did not show the selected view's test selector")
	}
	if !app.Exists("id:nsgo-devtools-clear-inspect") {
		t.Fatal("Clear outline button did not appear after selecting a view")
	}
	app.Press("id:nsgo-devtools-clear-inspect")
	if app.Exists("id:nsgo-devtools-clear-inspect") {
		t.Fatal("Clear outline button did not disappear after clearing selection")
	}
}

func TestStateDockEditsAppSignalLive(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	var count *core.Signal[int]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		count = core.NewSignal(cx, 7)
		return core.View{
			Children: []core.Node{
				core.Text{
					TestID:      "counter-readout",
					ContentFunc: func() string { return fmt.Sprintf("count=%d", count.Get()) },
				},
			},
		}
	}, nsgotest.Size(960, 640))

	app.Press("id:nsgo-devtools-tab-state")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:"7"`) })
	if app.Exists(`text:devtools/panel.go`) || app.Exists(`text:flatElement`) {
		t.Fatal("State dock leaked DevTools' own panel signals")
	}
	if app.Exists(`text:core.newEnv`) || app.Exists(`text:core.NewRoot`) {
		t.Fatal("State dock should hide internal core framework signals by default")
	}
	app.Press(`text:"7"`)
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:nsgo-devtools-signal-editor") })

	app.Clear("id:nsgo-devtools-signal-editor")
	app.Type("id:nsgo-devtools-signal-editor", "42")
	app.Press("id:nsgo-devtools-signal-apply")

	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:"count=42"`) })
	if got := count.GetUntracked(); got != 42 {
		t.Fatalf("signal value = %d, want 42", got)
	}
}

func TestLogsDockCapturesInternalAndCustomAndShowsErrorBadge(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "app"}
	}, nsgotest.Size(960, 640))

	app.Press("id:nsgo-devtools-tab-logs")
	devtools.Log(devtools.LogError, "custom-boom-err")
	logging.Warnf("internal-warn-msg")

	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists(`text:"custom-boom-err"`) && app.Exists(`text:"internal-warn-msg"`)
	})

	// Filter to Error only.
	app.Press("id:nsgo-devtools-log-level-error")
	if !app.Exists(`text:"custom-boom-err"`) {
		t.Fatal("error log disappeared under Error filter")
	}
	if app.Exists(`text:"internal-warn-msg"`) {
		t.Fatal("warn log should be hidden under Error filter")
	}

	app.Press("id:nsgo-devtools-clear")
	if app.Exists(`text:"custom-boom-err"`) {
		t.Fatal("Clear did not remove logs")
	}
}

func TestPluginHubDocksCommandsMessagesAndSharedState(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	var (
		cmdRan        int
		stateObserved []any
		cleanedUp     bool
	)

	unreg := devtools.Use(devtools.Plugin{
		ID:   "acme-tools",
		Name: "Acme Tools",
		Setup: func(ctx *devtools.Context) {
			sc := ctx.Scope("acme")
			sc.OnCleanup(func() { cleanedUp = true })
			sc.SubscribeState("env", func(v any) { stateObserved = append(stateObserved, v) })
			sc.SetState("env", "staging")

			sc.RegisterDock(devtools.DockEntry{
				ID:    "env",
				Title: "Env",
				TitleLocales: map[string]string{
					"zh-Hans": "环境",
				},
				Category: devtools.CategoryApp,
				Badge:    func() string { return "DEV" },
				Render: func(cx *core.Scope) core.Node {
					v, _ := sc.GetState("env")
					return core.Text{TestID: "custom-env-body", Content: fmt.Sprintf("env=%v", v)}
				},
			})
			sc.RegisterCommand(devtools.Command{
				ID:    "cache",
				Title: "Cache",
				Children: []devtools.Command{
					{
						ID:          "clear",
						Title:       "Clear cache",
						Description: "Drop local store",
						Run:         func() { cmdRan++ },
					},
				},
			})
			sc.PushMessage(devtools.Message{
				Level: devtools.LogInfo,
				Title: "Plugin",
				Text:  "Acme loaded",
			})
		},
	})
	t.Cleanup(unreg)

	if got, ok := devtools.GetState("acme:env"); !ok || got != "staging" {
		t.Fatalf("scoped shared state = (%v, %v), want (staging, true)", got, ok)
	}
	if len(stateObserved) != 1 || stateObserved[0] != "staging" {
		t.Fatalf("stateObserved = %v, want [staging]", stateObserved)
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "app"}
	}, nsgotest.Size(960, 640), nsgotest.Locale("zh-Hans"))

	// Localized title and message banner appear.
	if !app.Exists(`text:"环境"`) {
		t.Fatal("localized dock title zh-Hans did not resolve")
	}
	if !app.Exists(`text:"Plugin: Acme loaded"`) {
		t.Fatal("hub message banner did not render")
	}

	// Activate scoped dock programmatically and verify content.
	devtools.ActivateDock("acme:env")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:"env=staging"`) })

	// Open command palette, search nested command, and execute it.
	devtools.OpenCommandPalette()
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:nsgo-devtools-palette") })
	app.Type("id:nsgo-devtools-palette-input", "Clear cache")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:nsgo-devtools-cmd-acme:clear") })
	app.Press("id:nsgo-devtools-cmd-acme:clear")
	if cmdRan != 1 {
		t.Fatalf("nested plugin command ran %d times, want 1", cmdRan)
	}

	// Programmatic ExecuteCommand also works.
	if !devtools.ExecuteCommand("acme:clear") || cmdRan != 2 {
		t.Fatalf("ExecuteCommand failed: cmdRan=%d", cmdRan)
	}

	// Unregistering the plugin disposes its dock, command, subscription and cleanup.
	unreg()
	if !cleanedUp {
		t.Fatal("plugin OnCleanup did not run on unregister")
	}
	if devtools.ExecuteCommand("acme:clear") {
		t.Fatal("plugin command remained executable after unregister")
	}
	app.WaitUntil(2*time.Second, func() bool { return !app.Exists("id:nsgo-devtools-tab-acme:env") })
}

func TestProfilerRecordsAppCommitsAndSkipsSelf(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		n := core.NewSignal(cx, 0)
		return core.View{
			Children: []core.Node{
				core.View{
					TestID:  "bump-btn",
					OnPress: func(core.PressEvent) { n.Set(n.GetUntracked() + 1) },
					Children: []core.Node{
						core.Text{ContentFunc: func() string { return fmt.Sprintf("n=%d", n.Get()) }},
					},
				},
			},
		}
	}, nsgotest.Size(960, 640))

	app.Press("id:nsgo-devtools-tab-profiler")
	app.Press("id:nsgo-devtools-clear")

	// Trigger a real app commit.
	app.Press("id:bump-btn")
	app.WaitUntil(2*time.Second, func() bool { return !app.Exists(`text:"No commits recorded yet."`) })

	// Switching docks inside DevTools (DevOnly commits) after Clear must not record fake app commits.
	app.Press("id:nsgo-devtools-clear")
	app.Press("id:nsgo-devtools-tab-logs")
	app.Press("id:nsgo-devtools-tab-profiler")
	if !app.Exists(`text:"No commits recorded yet."`) {
		t.Fatal("DevTools panel's own dock switches were mistakenly recorded as app commits")
	}
}

func TestProfilerDistinguishesAndFiltersMultipleGraphs(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	before := idev.Surfaces()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		n := core.NewSignal(cx, 0)
		return core.View{
			Children: []core.Node{
				core.View{
					TestID:  "bump-main-btn",
					OnPress: func(core.PressEvent) { n.Set(n.GetUntracked() + 1) },
					Children: []core.Node{
						core.Text{ContentFunc: func() string { return fmt.Sprintf("main=%d", n.Get()) }},
					},
				},
			},
		}
	}, nsgotest.Size(960, 640))

	mainGraph := 0
	for _, s := range idev.Surfaces() {
		if !slices.Contains(before, s) && s.Graph() > 0 {
			mainGraph = s.Graph()
			break
		}
	}
	if mainGraph <= 0 {
		t.Fatal("failed to resolve main app graph ID")
	}

	app.Press("id:nsgo-devtools-tab-profiler")
	app.Press("id:nsgo-devtools-clear")

	// Trigger a commit on the main app graph (local surface 0).
	app.Press("id:bump-main-btn")

	// Start a second independent embedded root (also local surface 0) and commit.
	newEmbedded := func() (*core.Scope, *core.Tree) {
		r := core.NewRoot(core.RootOptions{})
		tr := core.NewTree(r, core.ApproxTextEngine{})
		tr.Resize(core.Size{Width: 40, Height: 40}, core.Geometry{})
		tr.Mount(func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(40), Height: core.Pt(40), Background: core.RGB(0x16a34a)}}
		})
		return r, tr
	}

	r2, t2 := newEmbedded()
	defer r2.Dispose()
	g2 := t2.Graph()
	if g2 <= 0 || g2 == mainGraph {
		t.Fatalf("second graph ID = %d, want distinct from main graph %d", g2, mainGraph)
	}
	t2.Commit()

	mainTag := fmt.Sprintf("g%d:s0", mainGraph)
	g2Tag := fmt.Sprintf("g%d:s0", g2)

	// Under All, both graphs' commits are shown with distinct graph:surface origin tags.
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists(`text:"`+mainTag+`"`) && app.Exists(`text:"`+g2Tag+`"`)
	})

	// Switching to Current filters out graph 2's commit despite sharing local surface ID 0.
	app.Press("id:nsgo-devtools-profiler-scope-current")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists(`text:"`+mainTag+`"`) && !app.Exists(`text:"`+g2Tag+`"`)
	})

	// Close graph 2 and open graph 3 reusing local surface ID 0; identity stays distinct.
	r2.Dispose()
	r3, t3 := newEmbedded()
	defer r3.Dispose()
	g3 := t3.Graph()
	if g3 <= 0 || g3 == mainGraph || g3 == g2 {
		t.Fatalf("third graph ID = %d, want distinct from %d and %d", g3, mainGraph, g2)
	}
	t3.Commit()
	g3Tag := fmt.Sprintf("g%d:s0", g3)

	// Switching back to All shows all three distinct graph identities.
	app.Press("id:nsgo-devtools-profiler-scope-all")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists(`text:"`+mainTag+`"`) && app.Exists(`text:"`+g2Tag+`"`) && app.Exists(`text:"`+g3Tag+`"`)
	})

	// Switching to Current keeps only mainGraph and hides both closed g2 and reopened g3.
	app.Press("id:nsgo-devtools-profiler-scope-current")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists(`text:"`+mainTag+`"`) && !app.Exists(`text:"`+g2Tag+`"`) && !app.Exists(`text:"`+g3Tag+`"`)
	})
}

func TestNarrowViewportUsesBottomDrawer(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "app"}
	}, nsgotest.Size(390, 844))

	if !app.Exists("id:nsgo-devtools-panel") {
		t.Fatal("panel did not mount on narrow viewport")
	}
	if app.Exists("id:nsgo-devtools-dock") {
		t.Fatal("dock toggle should be hidden on narrow viewports")
	}
}

func TestReplacingDockOrCommandDoesNotLetStaleUnregisterDeleteNewOne(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	unregOldDock := devtools.RegisterDock(devtools.DockEntry{
		ID:    "custom",
		Title: "Old",
		Render: func(cx *core.Scope) core.Node {
			return core.Text{Content: "old-body"}
		},
	})
	unregNewDock := devtools.RegisterDock(devtools.DockEntry{
		ID:    "custom",
		Title: "New",
		Render: func(cx *core.Scope) core.Node {
			return core.Text{Content: "new-body"}
		},
	})
	t.Cleanup(unregNewDock)

	// Disposing the replaced dock must not remove the replacement.
	unregOldDock()

	ranNew := 0
	unregOldCmd := devtools.RegisterCommand(devtools.Command{
		ID:    "run",
		Title: "Old",
		Run:   func() {},
	})
	unregNewCmd := devtools.RegisterCommand(devtools.Command{
		ID:    "run",
		Title: "New",
		Run:   func() { ranNew++ },
	})
	t.Cleanup(unregNewCmd)
	unregOldCmd()

	if !devtools.ExecuteCommand("run") || ranNew != 1 {
		t.Fatalf("stale command unregister removed replacement: ranNew=%d", ranNew)
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "app"}
	}, nsgotest.Size(960, 640))

	devtools.ActivateDock("custom")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:"new-body"`) })
}

func TestCommandShortcutEscapeAndMultibyteElementSummary(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	shortcutHits := 0
	unregCmd := devtools.RegisterCommand(devtools.Command{
		ID:       "quick-ping",
		Title:    "Quick ping",
		Shortcut: "mod+alt+shift+p",
		Run:      func() { shortcutHits++ },
	})
	t.Cleanup(unregCmd)

	longCJK := strings.Repeat("水杉开发面板测试", 8)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			TestID: "app-root",
			Children: []core.Node{
				core.Text{TestID: "cjk-label", Content: longCJK},
			},
		}
	}, nsgotest.Size(960, 640))

	// Elements truncates multibyte UTF-8 text cleanly without corrupting runes.
	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:cjk-label`) })
	for _, v := range app.QueryMounted(`text:cjk-label`) {
		if !utf8.ValidString(v.Text) {
			t.Fatalf("truncated element summary produced invalid UTF-8: %q", v.Text)
		}
	}

	// Command shortcut executes directly without opening the palette.
	app.Key("mod+alt+shift+p")
	if shortcutHits != 1 {
		t.Fatalf("command shortcut hits = %d, want 1", shortcutHits)
	}

	// Opening the command palette and pressing Escape dismisses it cleanly.
	devtools.OpenCommandPalette()
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:nsgo-devtools-palette") })
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool { return !app.Exists("id:nsgo-devtools-palette") })
}

func TestLocalizedTitleScriptMapping(t *testing.T) {
	resetPanel(t, devtools.StartOpen())

	unreg := devtools.RegisterDock(devtools.DockEntry{
		ID:    "script-test",
		Title: "Default",
		TitleLocales: map[string]string{
			"zh-Hans": "简体标题",
			"zh-Hant": "繁體標題",
		},
		Render: func(cx *core.Scope) core.Node { return core.View{} },
	})
	t.Cleanup(unreg)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "app"}
	}, nsgotest.Size(960, 640), nsgotest.Locale("zh-TW"))

	if !app.Exists(`text:"繁體標題"`) {
		t.Fatal("zh-TW did not resolve to zh-Hant title")
	}
}

func TestPanelVisualShowcase(t *testing.T) {
	resetPanel(t)

	unreg := devtools.Use(devtools.Plugin{
		ID:   "demo-env",
		Name: "Environment",
		Setup: func(ctx *devtools.Context) {
			sc := ctx.Scope("app")
			sc.RegisterDock(devtools.DockEntry{
				ID:       "env",
				Title:    "Environment",
				Category: devtools.CategoryApp,
				Badge:    func() string { return "STG" },
				Render: func(cx *core.Scope) core.Node {
					return core.Text{Content: "API: https://staging.api.example.com"}
				},
			})
			sc.RegisterCommand(devtools.Command{
				ID:    "cache",
				Title: "Cache",
				Children: []devtools.Command{
					{
						ID:          "clear",
						Title:       "Clear local cache",
						Description: "Reset persisted preferences and image cache",
						Shortcut:    "mod+alt+shift+x",
						Run:         func() {},
					},
				},
			})
		},
	})
	t.Cleanup(unreg)

	devtools.Log(devtools.LogInfo, "Session initialized (region=ap-northeast-1)")
	devtools.Log(devtools.LogWarn, "Slow layout pass: 18.4ms on feed list")
	devtools.Log(devtools.LogError, "WebSocket reconnect failed: dial tcp timeout")

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		count := core.NewSignal(cx, 12)
		username := core.NewSignal(cx, "Ada Lovelace")
		return core.View{
			TestID: "demo-page",
			Style: core.Style{
				Width:      core.Pct(100),
				Height:     core.Pct(100),
				Direction:  core.Column,
				Padding:    core.Edges{Top: 28, Bottom: 28, Left: 28, Right: 28},
				Gap:        16,
				Background: core.RGB(0xf8fafc),
			},
			Children: []core.Node{
				core.Text{
					TestID:  "demo-title",
					Content: "NSGo Sample Workspace",
					Style:   core.Style{FontSize: 22, FontWeight: core.FontWeightBold, Color: core.RGB(0x0f172a)},
				},
				core.View{
					TestID: "demo-card",
					Style: core.Style{
						Direction:    core.Column,
						Gap:          10,
						Padding:      core.Edges{Top: 16, Bottom: 16, Left: 18, Right: 18},
						Width:        core.Pt(360),
						CornerRadius: 10,
						Background:   core.RGB(0xffffff),
						BorderWidth:  1,
						BorderColor:  core.RGBA(0x0f172a, 0.12),
					},
					Children: []core.Node{
						core.Text{
							TestID:      "demo-user",
							ContentFunc: func() string { return "Signed in as " + username.Get() },
							Style:       core.Style{FontSize: 14, Color: core.RGB(0x334155)},
						},
						core.Text{
							TestID:      "demo-count",
							ContentFunc: func() string { return fmt.Sprintf("Active tasks: %d", count.Get()) },
							Style:       core.Style{FontSize: 14, FontWeight: core.FontWeightSemibold, Color: core.RGB(0x2563eb)},
						},
						core.View{
							TestID: "demo-increment-btn",
							Role:   core.RoleButton,
							Style: core.Style{
								AlignSelf:    core.AlignStart,
								Padding:      core.Edges{Top: 8, Bottom: 8, Left: 14, Right: 14},
								CornerRadius: 7,
								Background:   core.RGB(0x2563eb),
							},
							OnPress: func(core.PressEvent) { count.Set(count.GetUntracked() + 1) },
							Children: []core.Node{
								core.Text{
									Content: "Add Task",
									Style:   core.Style{Color: core.RGB(0xffffff), FontSize: 13, FontWeight: core.FontWeightSemibold},
								},
							},
						},
					},
				},
			},
		}
	}, nsgotest.Size(960, 620))

	// 1. Collapsed floating dock pill at bottom edge.
	app.Screenshot("01-floating-pill")

	// 2. Open hub panel on Elements and inspect the primary button.
	app.Press("id:nsgo-devtools-fab")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:demo-increment-btn`) })
	app.Press(`text:demo-increment-btn`)
	app.Screenshot("02-elements-inspect")

	// 3. Switch to State dock and open inline editor for count.
	app.Press("id:nsgo-devtools-tab-state")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:"12"`) })
	app.Press(`text:"12"`)
	app.Screenshot("03-state-edit")

	// 4. Switch to Logs dock to show segmented level filters and status dots.
	app.Press("id:nsgo-devtools-tab-logs")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists(`text:WebSocket reconnect failed`) })
	app.Screenshot("04-logs")

	// 5. Open Command Palette.
	devtools.OpenCommandPalette()
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:nsgo-devtools-palette") })
	app.Screenshot("05-command-palette")
}

func TestReleaseBuildOmitsPanelAndDevtoolsTagIncludesIt(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a test binary twice")
	}
	if runtime.GOOS == "js" {
		t.Skip("no go tool inside wasm")
	}

	tmp := t.TempDir()
	mainFile := filepath.Join(tmp, "main.go")
	src := `package main

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	_ "github.com/nsgo-dev/nsgo/devtools"
)

func main() {
	nsgo.Run(func(*core.Scope) core.Node { return core.Text{Content: "hi"} })
}
`
	if err := os.WriteFile(mainFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	buildAndNM := func(tags string) string {
		t.Helper()
		bin := filepath.Join(tmp, "app-"+strings.ReplaceAll(tags, ",", "_"))
		cmd := exec.Command("go", "build", "-tags", tags, "-o", bin, mainFile)
		if _, err := fullmatrix.Inputs(cmd.Dir, cmd.Env, "-tags="+tags, mainFile); err != nil {
			t.Fatal(err)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build -tags %s: %v\n%s", tags, err, out)
		}
		nm, err := exec.Command("go", "tool", "nm", bin).Output()
		if err != nil {
			t.Fatalf("go tool nm (%s): %v", tags, err)
		}
		return string(nm)
	}

	relSyms := buildAndNM("nsgo_release")
	for _, sym := range []string{"devtools.renderDebugPanel", "devtools.renderElementsTab", "devtools.(*panelStore).mountPanel", "internal/devtools.RecordCommit"} {
		if strings.Contains(relSyms, sym) {
			t.Errorf("nsgo_release build unexpectedly linked %s", sym)
		}
	}

	panelSyms := buildAndNM("nsgo_release,nsgodevtools")
	for _, sym := range []string{"devtools.renderDebugPanel", "devtools.renderElementsTab", "devtools.(*panelStore).mountPanel"} {
		if !strings.Contains(panelSyms, sym) {
			t.Errorf("nsgo_release,nsgodevtools build missing %s", sym)
		}
	}
}
