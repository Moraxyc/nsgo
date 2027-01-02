//go:build windows

package windows

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// inkRows returns the pixel rows at which ink begins and ends in what draw draws, 320 by 240 points large.
func inkRows(t *testing.T, w *window, draw func(p *painter)) (rows []int) {
	t.Helper()
	pix := drawnPicture(t, w, draw)
	width := int(320 * w.scale)
	inked := false
	for y := range len(pix) / (width * 4) {
		row := pix[y*width*4 : (y+1)*width*4]
		if ink := slices.ContainsFunc(row, func(b byte) bool { return b < 128 }); ink != inked {
			rows, inked = append(rows, y), ink
		}
	}
	return rows
}

// lineHeightField starts a window with a multiline input of a LineHeight over nothing, and a Text of the same words and style, and calls fn with both on the window's thread.
func lineHeightField(t *testing.T, title string, in core.Input, fn func(w *window, in *textInput, text *view)) (hwnd uintptr) {
	t.Helper()
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	in.Multiline = true
	box := core.Style{Position: core.Absolute}
	hwnd = startApp(t, title, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, Children: []core.Node{
			core.View{Style: box, Children: []core.Node{in}},
			core.View{Style: box, Children: []core.Node{core.Text{Content: in.DefaultValue, Style: in.Style}}},
		}}
	}, 320, 240)
	windows[hwnd].engine.Sync()
	onMain(t, hwnd, func(w *window) {
		w.applyBatches()
		var field *textInput
		var text *view
		for _, v := range w.views {
			switch {
			case v == nil:
			case v.field != nil:
				field = v.field
			case v.text != nil:
				text = v
			}
		}
		if field == nil || text == nil || field.ensureRichEdit() == nil {
			t.Error("no input with a RichEdit beside its text")
			return
		}
		fn(w, field, text)
	})
	return hwnd
}

// TestMultilineInputFollowsItsLineHeight checks that a multiline input is as tall as its lines at their LineHeight, and draws each where a Text does (#6810).
func TestMultilineInputFollowsItsLineHeight(t *testing.T) {
	for _, c := range []struct {
		family       string
		size, height core.Points
	}{
		{"", 14, 18}, {"", 16, 40}, {"", 24, 30}, {"Microsoft YaHei UI", 14, 24}, {"Consolas", 16, 24}, {"Times New Roman", 24, 60},
	} {
		t.Run(fmt.Sprintf("%s %v in %v", c.family, c.size, c.height), func(t *testing.T) {
			style := core.Style{Width: core.Pt(280), FontFamily: c.family, FontSize: c.size, LineHeight: c.height}
			lineHeightField(t, "nsgo-line-height", core.Input{DefaultValue: "Hxg\nHxg\nHxg", Style: style}, func(w *window, in *textInput, text *view) {
				if want := float32(3 * c.height); in.height < want-0.5 || in.height > want+0.5 {
					t.Errorf("the input is %v tall, want %v", in.height, want)
				}
				started := w.scale
				defer func() {
					w.scale = started
					w.rescaleEditors()
				}()
				for _, scale := range []float64{1, 1.5, 2} {
					w.scale = scale
					w.rescaleEditors()
					got := inkRows(t, w, func(p *painter) { in.draw(p, identity) })
					want := inkRows(t, w, func(p *painter) {
						text.text.draw(p, float32(text.content.Origin.X), float32(text.content.Origin.Y))
					})
					near := len(got) == len(want)
					for i := range got {
						near = near && max(got[i]-want[i], want[i]-got[i]) <= 1
					}
					if !near || len(got) == 0 {
						t.Errorf("at %v: ink begins and ends at rows %v, a Text's at %v", scale, got, want)
					}
				}
			})
		})
	}
}

// lineTops returns the tops of the lines at the given UTF-16 offsets, in pixels from the first's.
func lineTops(h *richEditHost, at ...int) (tops []int32) {
	var first point
	for i, c := range at {
		var pt point
		h.sendMessage(emPosFromChar, uintptr(unsafe.Pointer(&pt)), uintptr(c))
		if i == 0 {
			first = pt
		}
		tops = append(tops, pt.Y-first.Y)
	}
	return tops
}

// TestLineHeightChangesOnAFieldInUse checks that a new LineHeight reaches every line of a field, and that one it gains or loses, which takes another RichEdit, leaves its text, selection and focus.
func TestLineHeightChangesOnAFieldInUse(t *testing.T) {
	lineHeightField(t, "nsgo-line-height-change", core.Input{DefaultValue: "a\nb\nc", AutoFocus: true, Style: core.Style{Width: core.Pt(200), FontSize: 16, LineHeight: 30}}, func(w *window, in *textInput, _ *view) {
		w.setFocus(in)
		in.insertText("x") // into "xa\nb\nc" or at its end
		text := in.model.text
		in.re.setSel(0, 1)
		in.syncFromRichEdit()
		for _, height := range []driver.Points{30, 44, 0, 36} {
			old := in.re
			c := in.config
			c.Style.LineHeight = height
			in.configure(&c)
			if (old == in.re) != (height == 44 || height == 30) {
				t.Errorf("a LineHeight of %v kept its RichEdit: %v", height, old == in.re)
			}
			if s, e := in.re.getSel(); s != 0 || e != 1 || in.re.getText() != text {
				t.Errorf("a LineHeight of %v left %q selected from %d to %d, want %q from 0 to 1", height, in.re.getText(), s, e, text)
			}
			if in.focused && !w.inactive && !in.re.focused {
				t.Errorf("a LineHeight of %v took the focus", height)
			}
			second := strings.Index(text, "\n") + 1
			tops := lineTops(in.re, 0, second, second+2)
			pitch := int32(math.Round(float64(height) * w.scale))
			want := []int32{0, pitch, 2 * pitch}
			if height == 0 {
				natural := tops[1] // the font's own
				if want = []int32{0, natural, tops[2]}; natural < 15 || natural > 25 || tops[2] > 2*natural+1 {
					t.Errorf("lines of the font's own height are at %v", tops)
				}
			}
			if !slices.Equal(tops, want) {
				t.Errorf("at a LineHeight of %v lines are at %v, want %v", height, tops, want)
			}
			if height == 44 {
				c.Style.Align = driver.TextAlignEnd
				in.configure(&c)
				in.re.selectAll()
				if got := selectedPara(in.re); got.mask&(pfmAlignment|pfmLineSpacing) != pfmAlignment|pfmLineSpacing || got.alignment != pfaRight || got.lineSpacing != dipsToTwips(44) {
					t.Errorf("aligned to the end, the paragraphs' formats are %+v", got)
				}
				in.re.setSel(0, 1)
			}
		}
	})
}

// TestLineHeightFieldTakesRTFAsText checks that text that looks like RTF stays as it is in a field whose RichEdit is in rich text mode, set and inserted.
func TestLineHeightFieldTakesRTFAsText(t *testing.T) {
	const source = `{\rtf1\ansi {\b bold} text}`
	style := core.Style{Width: core.Pt(280), FontSize: 16, LineHeight: 30}
	for _, readonly := range []bool{false, true} {
		t.Run(fmt.Sprintf("read-only %v", readonly), func(t *testing.T) {
			lineHeightField(t, "nsgo-rtf-source", core.Input{DefaultValue: source + "\nb", Readonly: readonly, Style: style}, func(_ *window, in *textInput, _ *view) {
				if got := in.re.getText(); got != source+"\nb" {
					t.Errorf("a value reads %q", got)
				}
				for _, text := range []string{source, `{\urtf1 a}`, "a\n", "\n", "", "plain"} {
					in.setText(text)
					if got := in.re.getText(); got != text {
						t.Errorf("set to %q, it reads %q", text, got)
					}
				}
				if readonly {
					return
				}
				in.re.setSel(2, 5)
				in.syncFromRichEdit()
				in.insertText(source)
				if got := in.re.getText(); got != "pl"+source {
					t.Errorf("inserted, it reads %q", got)
				}
				in.re.undo()
				if got := in.re.getText(); got != "plain" {
					t.Errorf("undone, it reads %q", got)
				}
			})
		})
	}
}

// richData is a drag of text that carries it as RTF too.
func richData(t *testing.T, text, rtf string) *comObject {
	t.Helper()
	d := newValueDataObject(0, 0, nil, nil)
	id, err := clipboardFormatID("Rich Text Format")
	if err != nil {
		t.Fatal(err)
	}
	put := func(format uint16, data []byte) {
		f := unicodeTextFormat()
		f.format = format
		m := stgMedium{tymed: tymedHGlobal, handle: allocHGlobalBytes(data)}
		if hr := valueDataSetData(d, &f, &m, 1); hr != sOK {
			t.Fatalf("SetData: %#x", hr)
		}
	}
	units := append(utf16.Encode([]rune(text)), 0)
	put(uint16(id), append([]byte(rtf), 0))
	put(cfUnicodeText, unsafe.Slice((*byte)(unsafe.Pointer(&units[0])), 2*len(units)))
	return (*comObject)(unsafe.Pointer(d))
}

// TestLineHeightFieldDragsPlainText checks that a field in rich text mode takes the text of a drag that has RTF too, and drags its own out as text alone.
func TestLineHeightFieldDragsPlainText(t *testing.T) {
	lineHeightField(t, "nsgo-plain-drags", core.Input{DefaultValue: "ab\ncd", Style: core.Style{Width: core.Pt(280), FontSize: 16, LineHeight: 30}}, func(_ *window, in *textInput, _ *view) {
		drop := func(text, rtf string) {
			data := richData(t, text, rtf)
			defer data.release()
			target := in.dropTarget()
			if target == nil {
				t.Fatal("the field takes no drops")
			}
			defer target.release()
			at := point{200, 10}
			clientToScreen.Call(in.w.hwnd, uintptr(unsafe.Pointer(&at)))
			const leftButton = 1 // MK_LBUTTON
			for _, method := range []int{dropTargetEnter, dropTargetDrop} {
				effect := uint32(dropEffectCopy)
				target.call(method, append(append([]uintptr{data.ptr(), leftButton}, pointWords(at)...), uintptr(unsafe.Pointer(&effect)))...)
				if effect != dropEffectCopy {
					t.Errorf("a drop answers effect %d, want copy", effect)
				}
			}
		}
		before := selectedFormat(in.re)
		drop("one", `{\rtf1\ansi\b\fs60 two}`)
		if got := in.re.getText(); got != "abone\ncd" {
			t.Errorf("dropped on, the field holds %q", got)
		}
		in.re.selectAll()
		if got := selectedFormat(in.re); got.effects != before.effects || got.yHeight != before.yHeight || got.mask&cfmBold == 0 {
			t.Errorf("the dropped text has a format of its own: %+v, want %+v", got, before)
		}
		const source = `{\rtf1 three}`
		in.setText("")
		drop(source, `{\rtf1 four}`)
		if got := in.re.getText(); got != source {
			t.Errorf("text that looks like RTF drops as %q", got)
		}

		in.setText("ab\ncd")
		var data *comObject
		chars := charRange{1, 4}
		if hr := plainTextGetClipboardData(&in.re.plain, &chars, 0, (*unsafe.Pointer)(unsafe.Pointer(&data))); hr != sOK {
			t.Fatalf("GetClipboardData: %#x", hr)
		}
		defer data.release()
		if got := dragText(data); got != "b\nc" {
			t.Errorf("the field drags %q, want %q", got, "b\nc")
		}
	})
}

// TestLineHeightFieldHasNoFormattingKeys checks that RichEdit's shortcuts for formats and paragraphs do nothing to a field in rich text mode.
func TestLineHeightFieldHasNoFormattingKeys(t *testing.T) {
	lineHeightField(t, "nsgo-formatting-keys", core.Input{DefaultValue: "ab\ncd", AutoFocus: true, Style: core.Style{Width: core.Pt(280), FontSize: 16, LineHeight: 30}}, func(w *window, in *textInput, _ *view) {
		w.setFocus(in)
		in.re.selectAll()
		format, para := selectedFormat(in.re), selectedPara(in.re)
		var state, held [256]byte
		getState, setState := user32.NewProc("GetKeyboardState"), user32.NewProc("SetKeyboardState")
		getState.Call(uintptr(unsafe.Pointer(&state)))
		defer setState.Call(uintptr(unsafe.Pointer(&state)))
		for _, shift := range []bool{false, true} {
			held = state
			held[0x11], held[0x10] = 0x80, 0
			if shift {
				held[0x10] = 0x80
			}
			for _, key := range "BIUELRJ125L=AKD" {
				vk := uintptr(key)
				if key == '=' {
					vk = 0xbb // VK_OEM_PLUS
				}
				in.re.selectAll()
				setState.Call(uintptr(unsafe.Pointer(&held)))
				sendMessageW.Call(w.hwnd, wmKeyDown, vk, 1)
				setState.Call(uintptr(unsafe.Pointer(&state)))
				in.re.selectAll()
				if got := selectedFormat(in.re); got != format {
					t.Errorf("Ctrl+%c (Shift %v) changes the characters' format to %+v, want %+v", key, shift, got, format)
				}
				if got := selectedPara(in.re); got != para {
					t.Errorf("Ctrl+%c (Shift %v) changes the paragraphs' format to %+v, want %+v", key, shift, got, para)
				}
				if got := in.re.getText(); got != "ab\ncd" {
					t.Fatalf("Ctrl+%c (Shift %v) leaves %q", key, shift, got)
				}
			}
		}
	})
}

// selectedFormat returns the format of the selected characters, its mask holding what all of them share.
func selectedFormat(h *richEditHost) (cf charFormat2W) {
	cf.cbSize = uint32(unsafe.Sizeof(cf))
	h.sendMessage(emGetCharFormat, scfSelection, uintptr(unsafe.Pointer(&cf)))
	return cf
}

// selectedPara returns the format of the selected paragraphs, its mask holding what all of them share.
func selectedPara(h *richEditHost) (pf paraFormat2) {
	pf.cbSize = uint32(unsafe.Sizeof(pf))
	h.sendMessage(emGetParaFormat, 0, uintptr(unsafe.Pointer(&pf)))
	return pf
}

// dragText returns the text of a drag's data, and its other formats if it has any.
func dragText(data *comObject) string {
	d := (*valueDataObject)(unsafe.Pointer(data))
	if len(d.extras) != 1 || d.extras[0].format.format != cfUnicodeText {
		return fmt.Sprintf("other formats: %+v", d.extras)
	}
	f := unicodeTextFormat()
	var m stgMedium
	if hr := data.call(dataGetData, uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&m))); hr != sOK {
		return fmt.Sprintf("GetData: %#x", hr)
	}
	defer releaseStgMedium.Call(uintptr(unsafe.Pointer(&m)))
	p, _, _ := globalLock.Call(m.handle)
	defer globalUnlock.Call(m.handle)
	n, _, _ := globalSize.Call(m.handle)
	units := make([]uint16, n/2)
	rtlMoveMemory.Call(uintptr(unsafe.Pointer(&units[0])), p, n)
	text, _, _ := strings.Cut(string(utf16.Decode(units)), "\x00")
	return strings.ReplaceAll(text, "\r\n", "\n")
}
