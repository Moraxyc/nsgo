package harmony

import (
	"strings"
	"testing"
)

// TestHostWiresSelectionAndCaretColors checks that Index.ets reads input
// caret/selection colors from op "in" and text selectability/selection colors
// from op "vp", wiring caretColor, selectedBackgroundColor and copyOption on
// TextInput, plain Text and SpanTextView with resets to system defaults.
func TestHostWiresSelectionAndCaretColors(t *testing.T) {
	data, err := templates.ReadFile("templates/entry/src/main/ets/pages/Index.ets")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	for _, want := range []string{
		"v.caretColor = o.length > 27 ? (o[27] as string) : '';",
		"v.inputSelBg = o.length > 28 ? (o[28] as string) : '';",
		"v.textSelBg = o.length > 12 ? (o[12] as string) : '';",
		"v.textSelHandle = o.length > 13 ? (o[13] as string) : '';",
		".copyOption(this.selectable ? CopyOptions.LocalDevice : CopyOptions.None)",
		".caretColor(this.selHandle !== '' ? this.selHandle : $r('sys.color.brand'))",
		".selectedBackgroundColor(this.selBg !== '' ? this.selBg : $r('sys.color.ohos_id_color_text_highlight_bg'))",
		".copyOption(v.selectable ? CopyOptions.LocalDevice : CopyOptions.None)",
		".caretColor(v.textSelHandle !== '' ? v.textSelHandle : $r('sys.color.brand'))",
		".selectedBackgroundColor(v.textSelBg !== '' ? v.textSelBg : $r('sys.color.ohos_id_color_text_highlight_bg'))",
		"a.caretColor(v.caretColor !== '' ? v.caretColor : $r('sys.color.brand'))",
		".selectedBackgroundColor(v.inputSelBg !== '' ? v.inputSelBg : $r('sys.color.ohos_id_color_text_highlight_bg'))",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Index.ets missing selection/caret color wiring %q", want)
		}
	}
}
