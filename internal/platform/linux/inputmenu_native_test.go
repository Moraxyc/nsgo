//go:build linux && !android

package linux

import (
	"fmt"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestInputMenuKeepsTheThemesPadding opens each editor's own context menu and checks that the CSS that strips the editor leaves the menu the theme's box.
func TestInputMenuKeepsTheThemesPadding(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprintf("multiline=%t", multiline), func(t *testing.T) {
			title := fmt.Sprintf("input-menu-%t", multiline)
			w := startTestWindow(t, func(cx *core.Scope) core.Node {
				cx.SetTitle(title)
				return core.View{Children: []core.Node{core.Input{
					DefaultValue: "text", Multiline: multiline, AutoFocus: true,
					Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(60)},
				}}}
			}, Options{Title: title, Width: 360, Height: 240})
			waitForTitle(t, w, title)
			var popoverType func() uintptr
			var getCSSName func(uintptr) uintptr
			var getPadding func(context uintptr, border *[4]int16)
			var editor uintptr
			w.onLoop(t, func() {
				purego.RegisterLibFunc(&popoverType, gtkLib, "gtk_popover_get_type")
				purego.RegisterLibFunc(&getCSSName, gtkLib, "gtk_widget_get_css_name")
				purego.RegisterLibFunc(&getPadding, gtkLib, "gtk_style_context_get_padding")
			})
			for deadline := time.Now().Add(5 * time.Second); editor == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				w.onLoop(t, func() {
					for _, v := range w.entries {
						if v.kind != driver.KindInput || v.entry == 0 || gtkWidgetGetMapped(v.entry) == 0 {
							continue
						}
						if editor = v.textView; editor == 0 {
							editor = gtkEditableGetDelegate(v.entry)
						}
						break
					}
				})
			}
			if editor == 0 {
				t.Fatal("the editor did not show")
			}
			w.onLoop(t, func() {
				if gtkWidgetActivateAction(editor, cstr("menu.popup"), 0) == 0 {
					t.Error("the editor has no menu.popup action")
				}
			})
			var padding [4]int16
			found := false
			for deadline := time.Now().Add(5 * time.Second); !found && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				w.onLoop(t, func() {
					for c := gtkWidgetGetFirstChild(editor); c != 0; c = gtkWidgetGetNextSibling(c) {
						if gTypeIsA(c, popoverType()) == 0 || gtkWidgetGetMapped(c) == 0 {
							continue
						}
						for p := gtkWidgetGetFirstChild(c); p != 0; p = gtkWidgetGetNextSibling(p) {
							if goString(getCSSName(p)) == "contents" {
								found = true
								getPadding(gtkWidgetGetStyleContext(p), &padding)
							}
						}
					}
				})
			}
			if !found {
				t.Fatal("the editor's menu did not open")
			}
			if padding == ([4]int16{}) {
				t.Fatal("the editor's CSS took the menu's padding")
			}
		})
	}
}
