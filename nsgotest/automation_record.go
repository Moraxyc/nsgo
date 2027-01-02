package nsgotest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/automation"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The lines the agent answers each step with: the step as nsgotest calls on a test's app, named app as nsgo init's test names it, which nsgo mcp records and exports as a test (docs/architecture/tool.md, Automation). A step given a view:<ref>, which names a node of this run only, is written with the most stable selector that names that view alone.

// stableSelector returns selector as a test that starts the app afresh can use, and what it could not keep. A selector without a view:<ref> part is the test's as it is. One with such a part becomes the first of the view's test ID, role and name, label and whole text that names it alone among what resolve finds, else the first that names it among others by its place (>> nth=), else stays as it is with a note. ok is false when selector names no single view, the selector then unchanged.
func stableSelector(selector string, resolve func(*selector) []*View) (sel, note string, ok bool) {
	parsed, err := parseSelector(selector)
	if err != nil || !slices.ContainsFunc(parsed.parts, func(p part) bool { return p.kind == "view" }) {
		return selector, "", true
	}
	found := appViews(resolve(parsed))
	if len(found) != 1 {
		return selector, fmt.Sprintf("%s names no single view shown, so the exported test keeps this run's ref", selector), false
	}
	v := found[0]
	candidates := selectorCandidates(v)
	if len(candidates) == 0 {
		return selector, fmt.Sprintf("view:%d has no test ID, role, label or text: the exported test names it by this run's ref; give it a test ID", v.ID), true
	}
	matches := make([][]*View, len(candidates))
	for i, c := range candidates {
		if s, err := parseSelector(c); err == nil {
			matches[i] = appViews(resolve(s))
		}
		if len(matches[i]) == 1 && matches[i][0] == v {
			return c, "", true
		}
	}
	for i, c := range candidates {
		if at := slices.Index(matches[i], v); at >= 0 {
			return fmt.Sprintf("%s >> nth=%d", c, at), fmt.Sprintf("no selector names view:%d alone: recorded by its place among %s's matches", v.ID, c), true
		}
	}
	return selector, fmt.Sprintf("no selector names view:%d: the exported test names it by this run's ref; give it a test ID", v.ID), true
}

// appViews is views without DevTools' own, which a test's app never shows.
func appViews(views []*View) []*View {
	return slices.DeleteFunc(slices.Clone(views), devtoolsOwn)
}

// selectorCandidates are the selectors that may name v, the most stable first, as DevTools' recorder orders them (core's selectorFor): its test ID, its role and name, its label, and the whole text it shows. A field's text is what the user typed, so never one of them.
func selectorCandidates(v *View) []string {
	var out []string
	add := func(s string) {
		// A selector splits at " >> ", so a value holding it cannot be written as one.
		if !strings.Contains(s, " >> ") && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	id := v.Props.TestID
	if id == "" && v.Node != nil {
		id = v.Node.ID
	}
	// A selector's part loses the spaces around it, so an ID with them cannot be named.
	if id != "" && strings.TrimSpace(id) == id {
		add("id:" + id)
	}
	// A text's role says no more than text: does.
	if role := roleName(v.Props.Role); role != "" && v.Kind != KindText {
		name := strings.TrimSpace(v.Props.Label)
		if name == "" {
			name = strings.TrimSpace(v.textWithin())
		}
		if name == "" {
			add("role:" + role)
		} else {
			// Unquoted a name matches the texts within it in part, quoted only whole.
			add("role:" + role + " " + selectorText(name))
			add("role:" + role + ` "` + name + `"`)
		}
	}
	if label := strings.TrimSpace(v.Props.Label); label != "" {
		add("label:" + selectorText(label))
	}
	var text string
	switch {
	case v.Node != nil:
		text = strings.TrimSpace(v.Node.Label)
	case v.Kind == KindText:
		text = strings.TrimSpace(driver.VisibleText(v.Text, v.Spans))
	}
	if text != "" {
		add(`text:"` + text + `"`)
	}
	return out
}

// selectorText is s as a selector's text that reads it as s whole: in quotes when it starts as a regular expression or a quoted text does, which parseText would read as one.
func selectorText(s string) string {
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, `"`) {
		return `"` + s + `"`
	}
	return s
}

// goString is s as a Go string literal: raw when it holds quotes and a raw literal keeps it as it is, else interpreted, so nothing an app shows can end the literal.
func goString(s string) string {
	if strings.Contains(s, `"`) && strconv.CanBackquote(s) {
		return "`" + s + "`"
	}
	return strconv.Quote(s)
}

// goPoints is a float32 distance or coordinate as a Go constant that converts back to it.
func goPoints(v driver.Points) string { return strconv.FormatFloat(float64(v), 'g', -1, 32) }

// goPoint is p as a core.Point literal: core.Point is driver.Point, which a test cannot import.
func goPoint(p driver.Point) string {
	return fmt.Sprintf("core.Point{X: %s, Y: %s}", goPoints(p.X), goPoints(p.Y))
}

// goDuration is d as a constant expression of package time.
func goDuration(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%d*time.Second", d/time.Second)
	}
	return fmt.Sprintf("%d*time.Millisecond", d/time.Millisecond)
}

// appCall is app.method(args...) with each argument a Go string literal.
func appCall(method string, args ...string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = goString(a)
	}
	return "app." + method + "(" + strings.Join(quoted, ", ") + ")"
}

// pressLine is a press of mode at at, as the agent takes it: a long press ignores at, as LongPress has no point.
func pressLine(sel, mode string, at *automation.Point) string {
	switch mode {
	case "long":
		return appCall("LongPress", sel)
	case "right":
		return appCall("RightClick", sel)
	}
	if at != nil {
		return fmt.Sprintf("app.PressAt(%s, %s)", goString(sel), goPoint(driver.Point{X: driver.Points(at.X), Y: driver.Points(at.Y)}))
	}
	return appCall("Press", sel)
}

// maskedPlaceholder stands for the text typed into a masked input in a recorded step, as in DevTools' devtools.js: what was typed may be a real password, which must not end in a test's source.
const maskedPlaceholder = "<masked text>"

// notedMasked is step result r, which says what its line lacks when masked.
func notedMasked(r any, masked bool) any {
	if step, ok := r.(automation.StepResult); ok && masked {
		step.Note = joinNotes(step.Note, "a masked input: write what the test types into it in place of "+maskedPlaceholder)
		return step
	}
	return r
}

// focusedMasked is the masked input that has the keyboard, or nil.
func (a *App) focusedMasked() *View {
	for _, v := range a.views {
		if v.Focused && v.Kind == KindInput && v.Input.Masked {
			return v
		}
	}
	return nil
}

// typeLine is the calls a type takes, in the agent's order.
func typeLine(sel string, p *automation.TypeParams) string {
	var lines []string
	if p.Clear {
		lines = append(lines, appCall("Clear", sel))
	}
	if p.Text != "" {
		lines = append(lines, appCall("Type", sel, p.Text))
	}
	if p.Submit {
		lines = append(lines, appCall("Submit", sel))
	}
	if len(lines) == 0 {
		lines = append(lines, appCall("Focus", sel))
	}
	return strings.Join(lines, "\n")
}

// dragLine is a drag from sel, at at when given, through path.
func dragLine(sel string, at *driver.Point, path []driver.Point) string {
	args := []string{goString(sel)}
	method := "Drag"
	if at != nil {
		method = "DragAt"
		args = append(args, goPoint(*at))
	}
	for _, p := range path {
		args = append(args, goPoint(p))
	}
	return "app." + method + "(" + strings.Join(args, ", ") + ")"
}

// waitLine is a wait for sel that held with n views matching: WaitFor waits for exactly one, so several are waited for as existing.
func waitLine(sel string, gone bool, n int, timeout time.Duration) string {
	switch {
	case gone:
		return fmt.Sprintf("app.WaitForGone(%s, %s)", goString(sel), goDuration(timeout))
	case n == 1:
		return fmt.Sprintf("app.WaitFor(%s, %s)", goString(sel), goDuration(timeout))
	}
	return fmt.Sprintf("app.WaitUntil(%s, func() bool { return app.Exists(%s) })", goDuration(timeout), goString(sel))
}

// findLine asserts what a find found: that it exists, as the exported test cannot know which of its names, texts or states the agent cared about.
func findLine(sel string, mounted bool, n int) string {
	q := goString(sel)
	switch {
	case mounted:
		return fmt.Sprintf("if len(app.QueryMounted(%s)) == 0 {\n\tt.Errorf(\"no view mounted matches %%q\", %s)\n}", q, q)
	case n == 1:
		return fmt.Sprintf("app.Find(%s)", q)
	}
	return fmt.Sprintf("if !app.Exists(%s) {\n\tt.Errorf(\"no view matches %%q\", %s)\n}", q, q)
}

// joinNotes joins the notes that are not empty.
func joinNotes(notes ...string) string {
	return strings.Join(slices.DeleteFunc(notes, func(s string) bool { return s == "" }), "; ")
}

// windowNote says when id is not the main window, the oldest listed, which an exported test's steps act on.
func (g *agent) windowNote(id uint32) string {
	ws := g.windows()
	if len(ws) > 1 && ws[0].ID != id {
		return fmt.Sprintf("the exported test acts on the app's main window, not window %d", id)
	}
	return ""
}
