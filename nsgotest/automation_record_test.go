package nsgotest

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/internal/automation"
	"github.com/nsgo-dev/nsgo/internal/devtools"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/ui"
)

// recordFixture has views named every way a selector can name them, and some no selector names alone.
func recordFixture(cx *core.Scope) core.Node {
	shown := core.NewSignal(cx, true)
	sized := core.Style{Width: core.Pt(40), Height: core.Pt(20)}
	button := func(label string) core.Node {
		return core.View{Role: core.RoleButton, OnPress: func(core.PressEvent) {}, Children: []core.Node{core.Text{Content: label}}}
	}
	rows := make([]core.Node, 40)
	for i := range rows {
		rows[i] = core.Text{Content: fmt.Sprintf("Row %d", i), Style: core.Style{Height: core.Pt(20)}}
	}
	return core.View{Children: []core.Node{
		core.View{TestID: "panel", Children: []core.Node{button("Save")}},
		button("Twin"),
		button("Twin"),
		core.View{Label: "Close", Style: sized},
		core.Text{Content: "/slash"},
		core.View{TestID: "box", Children: []core.Node{core.View{Style: sized}}},
		core.Show{When: shown.Get, Then: func(cx *core.Scope) core.Node {
			return core.View{Role: core.RoleButton, OnPress: func(core.PressEvent) { shown.Set(false) }, Children: []core.Node{core.Text{Content: "Vanish"}}}
		}},
		core.View{Role: core.RoleButton, TestID: "menu", OnPress: func(core.PressEvent) {}, OnLongPress: func(core.PressEvent) {},
			OnContextMenu: func(core.ContextMenuEvent) {
				desktop.PopupMenu(cx, []desktop.MenuItem{{Label: "Copy", OnSelect: func() {}}}, core.Point{}, nil)
			}, Children: []core.Node{core.Text{Content: "Menu"}}},
		core.Scroll{TestID: "list", Style: core.Style{Height: core.Pt(100)}, Children: rows},
	}}
}

// recording starts recordFixture headless and an agent answering for it as window 1.
func recording(t *testing.T) (*agent, *App) {
	app := Start(t, recordFixture, PendingAlerts(), Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	g := newAgent()
	t.Cleanup(g.close)
	g.serve(1, app, "Record")
	return g, app
}

// step has g take a step and returns its line and note.
func stepLine(t *testing.T, g *agent, method string, params any) (string, string) {
	t.Helper()
	var r struct{ Line, Note string }
	result(t, g, method, params, &r)
	return r.Line, r.Note
}

func TestAgentStepLines(t *testing.T) {
	g, app, _ := serving(t)
	yes := 0
	for _, c := range []struct {
		method string
		params any
		want   string
	}{
		{automation.Press, automation.PressParams{Selector: "id:add"}, `app.Press("id:add")`},
		{automation.Press, automation.PressParams{Selector: "id:add", Mode: "tap", At: &automation.Point{X: 4, Y: 2.5}}, `app.PressAt("id:add", core.Point{X: 4, Y: 2.5})`},
		{automation.Type, automation.TypeParams{Selector: "id:name", Text: "Ada"}, `app.Type("id:name", "Ada")`},
		{automation.Type, automation.TypeParams{Selector: "id:name", Clear: true, Text: `say "hi" \ 日本`, Submit: true},
			"app.Clear(\"id:name\")\napp.Type(\"id:name\", `say \"hi\" \\ 日本`)\napp.Submit(\"id:name\")"},
		{automation.Type, automation.TypeParams{Selector: "id:name"}, `app.Focus("id:name")`},
		{automation.Key, automation.KeyParams{Selector: "id:name", Key: "mod+a"}, `app.KeyPress("id:name", "mod+a")`},
		{automation.Key, automation.KeyParams{Key: "Escape"}, `app.Key("Escape")`},
		{automation.Hover, automation.HoverParams{Selector: "id:add"}, `app.Hover("id:add")`},
		{automation.Drag, automation.DragParams{Selector: "id:add", Path: []automation.Point{{X: 60}, {X: 60, Y: -1.5}}},
			`app.Drag("id:add", core.Point{X: 60, Y: 0}, core.Point{X: 60, Y: -1.5})`},
		{automation.Drag, automation.DragParams{Selector: "id:add", At: &automation.Point{X: 2, Y: 3}, Path: []automation.Point{{X: 10}}},
			`app.DragAt("id:add", core.Point{X: 2, Y: 3}, core.Point{X: 10, Y: 0})`},
		{automation.Menu, automation.MenuParams{Path: []string{"Actions", "Reset"}}, `app.ChooseMenu("Actions", "Reset")`},
		{automation.Menu, automation.MenuParams{Dock: true, Path: []string{"New Window"}}, `app.ChooseDockMenu("New Window")`},
		{automation.Wait, automation.WaitParams{Selector: `text:"Count: 1"`}, "app.WaitFor(`text:\"Count: 1\"`, 5*time.Second)"},
		{automation.Wait, automation.WaitParams{Selector: "role:button", TimeoutMS: 1500}, `app.WaitUntil(1500*time.Millisecond, func() bool { return app.Exists("role:button") })`},
		{automation.Wait, automation.WaitParams{Selector: "text:Count: 9", Gone: true, TimeoutMS: 2000}, `app.WaitForGone("text:Count: 9", 2*time.Second)`},
		{automation.Find, automation.FindParams{Selector: "id:add"}, `app.Find("id:add")`},
		{automation.Find, automation.FindParams{Selector: "role:button"}, "if !app.Exists(\"role:button\") {\n\tt.Errorf(\"no view matches %q\", \"role:button\")\n}"},
		{automation.Find, automation.FindParams{Selector: "id:off", Mounted: true}, "if len(app.QueryMounted(\"id:off\")) == 0 {\n\tt.Errorf(\"no view mounted matches %q\", \"id:off\")\n}"},
		{automation.Press, automation.PressParams{Selector: "id:ask"}, `app.Press("id:ask")`},
		{automation.Alert, automation.AlertParams{Answer: &yes}, `app.Answer(0)`},
	} {
		if c.method == automation.Wait && strings.Contains(c.want, "Count: 1") {
			app.ChooseMenu("Actions", "Reset")
			app.Press("id:add")
		}
		line, note := stepLine(t, g, c.method, c.params)
		if line != c.want || note != "" {
			t.Errorf("%s %+v: line\n%s\nnote %q, want\n%s", c.method, c.params, line, note, c.want)
		}
	}
	// A listing is no step.
	if line, _ := stepLine(t, g, automation.Alert, automation.AlertParams{}); line != "" {
		t.Errorf("listing alerts answered %q", line)
	}
}

func TestAgentRecordsScrollsAndMenus(t *testing.T) {
	g, _ := recording(t)
	if line, _ := stepLine(t, g, automation.Scroll, automation.ScrollParams{Selector: "id:list", By: 30}); line != `app.Scroll("id:list", 30)` {
		t.Errorf("scroll by: %s", line)
	}
	// To an offset is the distance scrolled to it.
	to := 100.0
	if line, _ := stepLine(t, g, automation.Scroll, automation.ScrollParams{Selector: "id:list", To: &to}); line != `app.Scroll("id:list", 70)` {
		t.Errorf("scroll to: %s", line)
	}
	if line, _ := stepLine(t, g, automation.Press, automation.PressParams{Selector: "id:menu", Mode: "long", At: &automation.Point{X: 4, Y: 4}}); line != `app.LongPress("id:menu")` {
		t.Errorf("long press: %s", line)
	}
	if line, _ := stepLine(t, g, automation.Press, automation.PressParams{Selector: "id:menu", Mode: "right"}); line != `app.RightClick("id:menu")` {
		t.Errorf("right click: %s", line)
	}
	if line, _ := stepLine(t, g, automation.Menu, automation.MenuParams{Popup: true, Path: []string{"Copy"}}); line != `app.ChoosePopup("Copy")` {
		t.Errorf("popup: %s", line)
	}
}

// An agent opens the system's context menu of a ui.ContextMenu under Adapt.System on iOS and chooses from it, as from any other menu of the system.
func TestAgentUsesTheSystemContextMenu(t *testing.T) {
	chosen := ""
	app := Start(t, func(cx *core.Scope) core.Node {
		ui.SetAdapt(cx, ui.Adapt{System: ui.SystemAuto})
		return ui.ContextMenu{TestID: "row", Trigger: core.Text{Content: "report.pdf"}, Children: []core.Node{
			ui.MenuItem{Text: "Rename", OnSelect: func() { chosen = "rename" }},
			ui.Submenu{Text: "Move to", Children: []core.Node{ui.MenuItem{Text: "Archive", OnSelect: func() { chosen = "archive" }}}},
		}}
	}, Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	g := newAgent()
	t.Cleanup(g.close)
	g.serve(1, app, "Files")
	if line, _ := stepLine(t, g, automation.Press, automation.PressParams{Selector: "id:row", Mode: "long"}); line != `app.LongPress("id:row")` {
		t.Errorf("long press: %s", line)
	}
	if len(app.PopupMenu) != 2 || app.Exists("role:menuitem") {
		t.Fatalf("the long press opened %+v, ui's own menu %v", app.PopupMenu, app.Exists("role:menuitem"))
	}
	if line, _ := stepLine(t, g, automation.Menu, automation.MenuParams{Popup: true, Path: []string{"Move to", "Archive"}}); line != `app.ChoosePopup("Move to", "Archive")` {
		t.Errorf("popup: %s", line)
	}
	if chosen != "archive" || app.PopupMenu != nil {
		t.Errorf("chose %q, menu %+v", chosen, app.PopupMenu)
	}
}

func TestAgentStableSelectors(t *testing.T) {
	g, app := recording(t)
	ref := func(selector string, at int) string {
		t.Helper()
		var found automation.FindResult
		result(t, g, automation.Find, automation.FindParams{Selector: selector}, &found)
		return found.Elements[at].Ref
	}
	save, twin, closeRef, slash := ref("role:button Save", 0), ref("role:button Twin", 1), ref("label:Close", 0), ref(`text:"/slash"`, 0)
	anonymous := fmt.Sprintf("view:%d", app.Find("id:box").Children[0].ID)
	for _, c := range []struct {
		selector, want, note string
	}{
		{"id:panel", `app.Hover("id:panel")`, ""},
		{ref("id:menu", 0), `app.Hover("id:menu")`, ""},
		{save, `app.Hover("role:button Save")`, ""},
		{"id:panel >> " + save, `app.Hover("role:button Save")`, ""},
		{twin, `app.Hover("role:button Twin >> nth=1")`, "no selector names " + twin + " alone: recorded by its place among role:button Twin's matches"},
		{closeRef, `app.Hover("label:Close")`, ""},
		{slash, "app.Hover(`text:\"/slash\"`)", ""},
		{anonymous, fmt.Sprintf("app.Hover(%q)", anonymous), anonymous + " has no test ID, role, label or text: the exported test names it by this run's ref; give it a test ID"},
	} {
		line, note := stepLine(t, g, automation.Hover, automation.HoverParams{Selector: c.selector})
		if line != c.want || note != c.note {
			t.Errorf("%s: %s, note %q; want %s, note %q", c.selector, line, note, c.want, c.note)
		}
	}
	// A press that removes what it names records the view as it was.
	vanish := ref("role:button Vanish", 0)
	if line, _ := stepLine(t, g, automation.Press, automation.PressParams{Selector: vanish}); line != `app.Press("role:button Vanish")` {
		t.Errorf("pressing a view away: %s", line)
	}
	if app.Exists("role:button Vanish") {
		t.Fatal("the press left the view")
	}
	// A ref no longer shown names no view to find a selector for.
	line, note := stepLine(t, g, automation.Wait, automation.WaitParams{Selector: vanish, Gone: true})
	if line != fmt.Sprintf("app.WaitForGone(%q, 5*time.Second)", vanish) || note != vanish+" names no single view shown, so the exported test keeps this run's ref" {
		t.Errorf("waiting for a ref to go: %s, %q", line, note)
	}
	if line, note := stepLine(t, g, automation.Find, automation.FindParams{Selector: save}); line != `app.Find("role:button Save")` || note != "" {
		t.Errorf("find by ref: %s, %q", line, note)
	}
}

func TestAgentSelectorCandidates(t *testing.T) {
	for _, c := range []struct {
		v    *View
		want []string
	}{
		{&View{Props: ViewProps{TestID: "add", Role: driver.RoleButton, Label: "Add"}}, []string{"id:add", "role:button Add", `role:button "Add"`, "label:Add"}},
		{&View{Kind: KindText, Text: "  /a/  "}, []string{`text:"/a/"`}},
		{&View{Props: ViewProps{Label: `"quoted"`}}, []string{`label:""quoted""`}},
		{&View{Props: ViewProps{TestID: " spaced", Label: "a >> b"}}, nil},
		{&View{Props: ViewProps{Role: driver.RoleButton}}, []string{"role:button"}},
		{&View{Kind: KindInput, Text: "typed"}, nil},
		{&View{Node: &driver.CanvasNode{ID: "node", Label: "Node"}}, []string{"id:node", `text:"Node"`}},
	} {
		if got := selectorCandidates(c.v); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%+v: %q, want %q", c.v.Props, got, c.want)
		}
	}
	// Every candidate reads back as the value it was made of.
	for _, label := range []string{"/a/", `"q"`, "plain", `a "b" c`} {
		sel, err := parseSelector("label:" + selectorText(label))
		if err != nil || !sel.parts[0].text.matches(label) || sel.parts[0].text.re != nil {
			t.Errorf("label %q: %+v, %v", label, sel, err)
		}
	}
}

func TestGoLiterals(t *testing.T) {
	for in, want := range map[string]string{
		"plain":        `"plain"`,
		`say "hi"`:     "`say \"hi\"`",
		"a\"b\\c\nd":   `"a\"b\\c\nd"`,
		"日本":           `"日本"`,
		"tick`\"":      "\"tick`\\\"\"",
		"\x00\"ctrl\"": `"\x00\"ctrl\""`,
	} {
		if got := goString(in); got != want {
			t.Errorf("goString(%q) = %s, want %s", in, got, want)
		}
	}
	for d, want := range map[time.Duration]string{5 * time.Second: "5*time.Second", 1500 * time.Millisecond: "1500*time.Millisecond", time.Minute: "60*time.Second"} {
		if got := goDuration(d); got != want {
			t.Errorf("goDuration(%v) = %s, want %s", d, got, want)
		}
	}
	if got := goPoint(driver.Point{X: 0.1, Y: -3}); got != "core.Point{X: 0.1, Y: -3}" {
		t.Errorf("goPoint = %s", got)
	}
}

func TestAgentRecordNotes(t *testing.T) {
	answered := new(int)
	first := Start(t, fixture(answered), PendingAlerts())
	second := Start(t, fixture(answered), PendingAlerts())
	g := newAgent()
	t.Cleanup(g.close)
	g.serve(1, first, "Main")
	g.serve(2, second, "Other")
	// The default window is the newest, which an exported test does not act on.
	if _, note := stepLine(t, g, automation.Press, automation.PressParams{Selector: "id:ask"}); note != "the exported test acts on the app's main window, not window 2" {
		t.Errorf("a step in another window noted %q", note)
	}
	if _, note := stepLine(t, g, automation.Press, automation.PressParams{Window: 1, Selector: "id:ask"}); note != "" {
		t.Errorf("a step in the main window noted %q", note)
	}
	// Window 2's alert showed first, so it is the oldest, as a test's single app answers alerts in the order they showed, though window 1 is the older window.
	var alerts automation.AlertResult
	result(t, g, automation.Alert, automation.AlertParams{}, &alerts)
	if len(alerts.Alerts) != 2 || alerts.Alerts[0].Window != 2 {
		t.Fatalf("alerts, the one shown first first: %+v", alerts)
	}
	no := 1
	w := uint32(1)
	line, note := stepLine(t, g, automation.Alert, automation.AlertParams{Window: &w, Answer: &no})
	if line != "app.Answer(1)" || !strings.HasPrefix(note, "nsgotest's Answer answers the oldest alert, not alert ") {
		t.Errorf("answering a newer alert: %s, %q", line, note)
	}
	if line, note := stepLine(t, g, automation.Alert, automation.AlertParams{Answer: &no}); line != "app.Answer(1)" || note != "" {
		t.Errorf("answering the oldest alert: %s, %q", line, note)
	}
	if len(second.Alerts()) != 0 {
		t.Errorf("window 2's alert was left: %+v", second.Alerts())
	}
}

// A wait counts the app's views alone, as find does: DevTools' overlay is no view of the app a test starts.
func TestAgentWaitLeavesOutDevTools(t *testing.T) {
	app := Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.Text{Content: "App"},
			core.View{TestID: devtools.OverlayTestID, Children: []core.Node{core.Text{Content: "Overlay"}}},
		}}
	})
	g := newAgent()
	t.Cleanup(g.close)
	g.serve(1, app, "Main")
	if c := code(t, g, automation.Wait, automation.WaitParams{Selector: `text:"Overlay"`, TimeoutMS: 50}); c != automation.Timeout {
		t.Errorf("waiting for DevTools' view: %v", c)
	}
	if line, _ := stepLine(t, g, automation.Wait, automation.WaitParams{Selector: `text:"Overlay"`, Gone: true, TimeoutMS: 50}); line != "app.WaitForGone(`text:\"Overlay\"`, 50*time.Millisecond)" {
		t.Errorf("waiting for DevTools' view to go: %s", line)
	}
}
