//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// Real middle clicks must read PRIMARY, report once, and leave insertion to GTK
// only for editable fields using the default paste behavior.
func TestMiddleClickPasteReportsAndRespectsInputConfig(t *testing.T) {
	for _, multiline := range []bool{false, true} {
		name := "single-line"
		if multiline {
			name = "multiline"
		}
		t.Run(name, func(t *testing.T) {
			middle := func(y int) func(*window, *xtest) {
				return func(w *window, x *xtest) {
					w.onLoop(t, func() { w.writeClipboardText("read", "", false, true) })
					x.move(80, y)
					x.down(2)
					x.up(2)
				}
			}
			runTextSteps(t, "primary-paste-"+name, func(l *eventLog, _ *core.Scope) []core.Node {
				var nodes []core.Node
				for i, in := range []core.Input{
					{},
					{PasteBehavior: core.PasteReport},
					{Readonly: true, DefaultValue: "kept"},
					{Disabled: func() bool { return true }, DefaultValue: "kept"},
					{PasteBehavior: core.PasteReport},
					{},
				} {
					in.Multiline = multiline
					in = loggedInput(l, []string{"insert", "report", "readonly", "disabled", "quiet-report", "quiet-insert"}[i], in)
					in.OnFocus, in.OnBlur, in.OnSelectionChange, in.OnKeyPress = nil, nil, nil, nil
					in.OnChange = func(string) {} // Check the native text separately from the asynchronous paste event.
					if i >= 4 {
						in.OnPaste = nil
					}
					nodes = append(nodes, in)
				}
				return nodes
			},
				textStep{"enable primary paste", func(w *window, _ *xtest) {
					var before bool
					w.onLoop(t, func() {
						settings := gtkSettingsGetDefault()
						before = settingBool(settings, "gtk-enable-primary-paste")
						gObjectSetBool(settings, cstr("gtk-enable-primary-paste"), 1, 0)
						w.setClipboard("regular")
					})
					t.Cleanup(func() {
						w.onLoop(t, func() {
							gObjectSetBool(gtkSettingsGetDefault(), cstr("gtk-enable-primary-paste"), boolInt(before), 0)
						})
					})
				}, ""},
				textStep{"default paste", middle(15), `insert:paste("read")`},
				textStep{"report-only paste", middle(45), `report:paste("read")`},
				textStep{"report-only paste takes focus", func(w *window, _ *xtest) {
					w.onLoop(t, func() {
						if w.focus == nil || w.focus.viewProps().TestID != "report" {
							t.Error("middle click did not focus the report-only input")
						}
					})
				}, ""},
				textStep{"read-only paste", middle(75), ""},
				textStep{"disabled paste", middle(105), ""},
				textStep{"report without a listener", middle(135), ""},
				textStep{"insert without a listener", middle(165), ""},
				textStep{"keyboard paste still reads CLIPBOARD", func(_ *window, x *xtest) {
					x.click(80, 45, 1)
					x.press('v', xkControl)
				}, `report:paste("regular")`},
				textStep{"keyboard report without a listener", func(_ *window, x *xtest) {
					x.click(80, 135, 1)
					x.press('v', xkControl)
				}, ""},
				textStep{"disable primary paste", func(w *window, _ *xtest) {
					w.onLoop(t, func() { gObjectSetBool(gtkSettingsGetDefault(), cstr("gtk-enable-primary-paste"), 0, 0) })
				}, ""},
				textStep{"disabled primary-paste setting", middle(15), ""},
				textStep{"verify native text", func(w *window, _ *xtest) {
					w.onLoop(t, func() {
						want := map[string]string{"insert": "read", "report": "", "readonly": "kept", "disabled": "kept", "quiet-report": "", "quiet-insert": "read"}
						for _, v := range w.views {
							if v == nil {
								continue
							}
							if text, ok := want[v.viewProps().TestID]; ok {
								if got := w.editorText(v); got != text {
									t.Errorf("%s text = %q, want %q", v.viewProps().TestID, got, text)
								}
								delete(want, v.viewProps().TestID)
							}
						}
						if len(want) != 0 {
							t.Errorf("missing inputs: %v", want)
						}
					})
				}, ""},
			)
		})
	}
}
