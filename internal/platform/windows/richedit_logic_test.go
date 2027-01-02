package windows

import (
	"math"
	"testing"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
)

func TestTransparentTextDoesNotPaint(t *testing.T) {
	// core.Transparent is 0x00000100: set, alpha 0. COLORREF would paint it black.
	if textColorPaints(0x00000100) {
		t.Fatal("transparent text would paint through RichEdit")
	}
	if !textColorPaints(0x000000ff) {
		t.Fatal("opaque black should paint")
	}
}

func TestRichEditGUIDStrings(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"IID_ITextServices", iidTextServicesStr, "8d33f740-cf58-11ce-a89d-00aa006cadc5"},
		{"IID_ITextServices2", iidTextServices2Str, "8d33f741-cf58-11ce-a89d-00aa006cadc5"},
		{"IID_ITextHost", iidTextHostStr, "13e670f4-1a5a-11cf-abeb-00aa00b65ea1"},
		{"IID_ITextHost2", iidTextHost2Str, "13e670f5-1a5a-11cf-abeb-00aa00b65ea1"},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

func TestRichEditVtableLayout(t *testing.T) {
	// ITextServices (IUnknown 0..2 + 18 methods = 21 slots) and ITextServices2 (TxGetNaturalSize2 at 21, TxDrawD2D at 22 = 23 slots).
	if tsTxSendMessage != 3 || tsTxDraw != 4 || tsTxGetHScroll != 5 || tsTxGetVScroll != 6 ||
		tsOnTxSetCursor != 7 || tsTxQueryHitPoint != 8 || tsOnTxInPlaceActivate != 9 ||
		tsOnTxInPlaceDeactivate != 10 || tsOnTxUIActivate != 11 || tsOnTxUIDeactivate != 12 ||
		tsTxGetText != 13 || tsTxSetText != 14 || tsTxGetCurTargetX != 15 ||
		tsTxGetBaseLinePos != 16 || tsTxGetNaturalSize != 17 || tsTxGetDropTarget != 18 ||
		tsOnTxPropertyBitsChange != 19 || tsTxGetCachedSize != 20 || tsVtblSize != 21 {
		t.Fatalf("ITextServices vtable slots drifted: size=%d", tsVtblSize)
	}
	if ts2TxGetNaturalSize2 != 21 || ts2TxDrawD2D != 22 || ts2VtblSize != 23 {
		t.Fatalf("ITextServices2 vtable slots drifted: nat2=%d drawD2D=%d size=%d",
			ts2TxGetNaturalSize2, ts2TxDrawD2D, ts2VtblSize)
	}

	// ITextHost (IUnknown 0..2 + 39 methods = 42 slots) and ITextHost2 (12 methods 42..53 = 54 slots).
	if thQueryInterface != 0 || thAddRef != 1 || thRelease != 2 ||
		thTxGetDC != 3 || thTxReleaseDC != 4 || thTxShowScrollBar != 5 ||
		thTxCreateCaret != 11 || thTxShowCaret != 12 || thTxSetCaretPos != 13 ||
		thTxSetTimer != 14 || thTxKillTimer != 15 || thTxSetCapture != 17 ||
		thTxSetFocus != 18 || thTxGetClientRect != 24 || thTxGetCharFormat != 26 ||
		thTxGetParaFormat != 27 || thTxGetSysColor != 28 || thTxGetBackStyle != 29 ||
		thTxGetMaxLength != 30 || thTxGetScrollBars != 31 || thTxGetPasswordChar != 32 ||
		thTxGetPropertyBits != 37 || thTxNotify != 38 || thTxImmGetContext != 39 ||
		thTxImmReleaseContext != 40 || thTxGetSelectionBarWidth != 41 || thVtblSize != 42 {
		t.Fatalf("ITextHost vtable slots drifted: size=%d", thVtblSize)
	}
	if th2TxIsDoubleClickPending != 42 || th2TxGetWindow != 43 || th2TxSetForegroundWindow != 44 ||
		th2TxGetPalette != 45 || th2TxGetEastAsianFlags != 46 || th2TxSetCursor2 != 47 ||
		th2TxFreeTextServicesNotification != 48 || th2TxGetEditStyle != 49 ||
		th2TxGetWindowStyles != 50 || th2TxShowDropCaret != 51 ||
		th2TxDestroyCaret != 52 || th2TxGetHorzExtent != 53 || th2VtblSize != 54 {
		t.Fatalf("ITextHost2 vtable slots drifted: size=%d", th2VtblSize)
	}
}

func TestRichEditStructABI(t *testing.T) {
	if got := unsafe.Sizeof(charFormatW{}); got != 92 {
		t.Fatalf("sizeof(charFormatW) = %d, want 92", got)
	}
	var cf2 charFormat2W
	if got := unsafe.Sizeof(cf2); got != 116 {
		t.Fatalf("sizeof(charFormat2W) = %d, want 116", got)
	}
	if got := unsafe.Offsetof(cf2.weight); got != 92 {
		t.Fatalf("offsetof(charFormat2W.weight) = %d, want 92 (MSVC C++ CHARFORMAT2W)", got)
	}
	if got := unsafe.Offsetof(cf2.spacing); got != 94 {
		t.Fatalf("offsetof(charFormat2W.spacing) = %d, want 94", got)
	}
	if got := unsafe.Offsetof(cf2.backColor); got != 96 {
		t.Fatalf("offsetof(charFormat2W.backColor) = %d, want 96", got)
	}
	if got := unsafe.Offsetof(cf2.underlineColor); got != 115 {
		t.Fatalf("offsetof(charFormat2W.underlineColor) = %d, want 115", got)
	}

	var pf2 paraFormat2
	if got := unsafe.Sizeof(pf2); got != 188 {
		t.Fatalf("sizeof(paraFormat2) = %d, want 188", got)
	}
	if got := unsafe.Offsetof(pf2.alignment); got != 24 {
		t.Fatalf("offsetof(paraFormat2.alignment) = %d, want 24", got)
	}
	if got := unsafe.Offsetof(pf2.lineSpacing); got != 164 {
		t.Fatalf("offsetof(paraFormat2.lineSpacing) = %d, want 164", got)
	}
	if got := unsafe.Offsetof(pf2.lineSpacingRule); got != 170 {
		t.Fatalf("offsetof(paraFormat2.lineSpacingRule) = %d, want 170", got)
	}

	if got := unsafe.Sizeof(charRange{}); got != 8 {
		t.Fatalf("sizeof(charRange) = %d, want 8", got)
	}
	if got := unsafe.Sizeof(setTextEx{}); got != 8 {
		t.Fatalf("sizeof(setTextEx) = %d, want 8", got)
	}
	if got := unsafe.Sizeof(getTextLengthEx{}); got != 8 {
		t.Fatalf("sizeof(getTextLengthEx) = %d, want 8", got)
	}
	if got := unsafe.Sizeof(sizeL{}); got != 8 {
		t.Fatalf("sizeof(sizeL) = %d, want 8", got)
	}
}

func TestRichEditPropertyBitsAndStyles(t *testing.T) {
	// Default editable single-line input: D2D/DWrite, TSF + spell checking, single-line ex style.
	base := driver.InputConfig{}
	bits := richEditPropertyBits(base)
	if bits&txtBitD2DDWrite == 0 {
		t.Error("expected TXTBIT_D2DDWRITE")
	}
	if bits&(txtBitMultiline|txtBitWordWrap|txtBitReadOnly|txtBitUsePassword|txtBitRichText|txtBitAllowBeep) != 0 {
		t.Errorf("unexpected bits on default single-line input: %#x", bits)
	}
	es, _ := richEditEditStyle(base)
	if es&(sesUseCTF|sesCTFAllowProofing|sesLogicalCaret) != (sesUseCTF | sesCTFAllowProofing | sesLogicalCaret) {
		t.Errorf("default edit style = %#x, want TSF + proofing + logical caret", es)
	}
	if es&sesNoIME != 0 {
		t.Errorf("default edit style unexpectedly disabled IME: %#x", es)
	}
	esx, _ := richEditEditStyleEx(base)
	if esx&sesExUseSingleLine == 0 || esx&sesExNoTable == 0 || esx&sesExNoMath == 0 {
		t.Errorf("default edit style ex = %#x", esx)
	}
	if opts := richEditLangOptions(base); opts&imfSpellChecking == 0 {
		t.Errorf("default lang options = %#x, want IMF_SPELLCHECKING", opts)
	}
	if sb := richEditScrollBars(base); sb != esAutoHScroll {
		t.Errorf("single-line scrollbars = %#x, want %#x", sb, esAutoHScroll)
	}
	if lim := richEditMaxLength(base); lim != richEditUnlimitedLength {
		t.Errorf("default maxLength = %#x, want %#x", lim, richEditUnlimitedLength)
	}

	// Password field: masks with bullet, disables IME and spell checking.
	pw := driver.InputConfig{Masked: true, MaxLength: 32}
	if bits := richEditPropertyBits(pw); bits&txtBitUsePassword == 0 {
		t.Errorf("password bits = %#x, want TXTBIT_USEPASSWORD", bits)
	}
	if ch := richEditPasswordChar(pw); ch != richEditBullet {
		t.Errorf("password char = %#x, want %#x", ch, richEditBullet)
	}
	if es, _ := richEditEditStyle(pw); es&sesNoIME == 0 || es&sesCTFAllowProofing != 0 {
		t.Errorf("password edit style = %#x, want SES_NOIME without proofing", es)
	}
	if opts := richEditLangOptions(pw); opts&imfSpellChecking != 0 {
		t.Errorf("password lang options = %#x, must not spellcheck", opts)
	}
	if lim := richEditMaxLength(pw); lim != 32 {
		t.Errorf("password maxLength = %d, want 32", lim)
	}

	// Multiline + Masked ignores masking (matching all other NSGo backends).
	mlMasked := driver.InputConfig{Multiline: true, Masked: true, NoAutoCorrect: true}
	if bits := richEditPropertyBits(mlMasked); bits&(txtBitMultiline|txtBitWordWrap) != (txtBitMultiline|txtBitWordWrap) || bits&txtBitUsePassword != 0 {
		t.Errorf("multiline+masked bits = %#x", bits)
	}
	if ch := richEditPasswordChar(mlMasked); ch != 0 {
		t.Errorf("multiline+masked password char = %#x, want 0", ch)
	}
	if opts := richEditLangOptions(mlMasked); opts&imfSpellChecking != 0 {
		t.Errorf("NoAutoCorrect lang options = %#x, must not spellcheck", opts)
	}
	if esx, _ := richEditEditStyleEx(mlMasked); esx&sesExUseSingleLine != 0 {
		t.Errorf("multiline edit style ex = %#x, must not set SES_EX_USESINGLELINE", esx)
	}
	if sb := richEditScrollBars(mlMasked); sb != wsVScroll|esAutoVScroll {
		t.Errorf("multiline scrollbars = %#x, want %#x", sb, wsVScroll|esAutoVScroll)
	}

	// Readonly & Disabled disable edits, IME, and spell checking.
	for _, cfg := range []driver.InputConfig{{Readonly: true}, {Disabled: true}} {
		if bits := richEditPropertyBits(cfg); bits&txtBitReadOnly == 0 {
			t.Errorf("non-editable bits = %#x, want TXTBIT_READONLY", bits)
		}
		if es, _ := richEditEditStyle(cfg); es&sesNoIME == 0 {
			t.Errorf("non-editable edit style = %#x, want SES_NOIME", es)
		}
		if opts := richEditLangOptions(cfg); opts&imfSpellChecking != 0 {
			t.Errorf("non-editable lang options = %#x, must not spellcheck", opts)
		}
	}

	// HideCaret invisible sink disables spell checking and proofing while keeping IME active.
	hidden := driver.InputConfig{HideCaret: true}
	if es, _ := richEditEditStyle(hidden); es&sesUseCTF == 0 || es&sesNoIME != 0 || es&sesCTFAllowProofing != 0 {
		t.Errorf("HideCaret edit style = %#x, want TSF IME without proofing", es)
	}
	if opts := richEditLangOptions(hidden); opts&imfSpellChecking != 0 {
		t.Errorf("HideCaret lang options = %#x, must not spellcheck", opts)
	}
}

func TestRichEditFormatsAndRTL(t *testing.T) {
	cfg := driver.InputConfig{
		Multiline: true,
		Style: driver.TextStyle{
			Font: driver.Font{
				Size:   16,
				Weight: 700,
				Italic: true,
			},
			Color:         driver.RGB(0x123456),
			Align:         driver.TextAlignStart,
			LineHeight:    24,
			LetterSpacing: 2,
			Decoration:    driver.TextDecorationUnderline | driver.TextDecorationLineThrough,
			RTL:           true,
		},
	}

	cf := buildCharFormat2W(cfg, "Segoe UI", 0)
	if cf.cbSize != 116 {
		t.Fatalf("cbSize = %d, want 116", cf.cbSize)
	}
	if cf.charSet != ansiCharSet {
		t.Errorf("charSet = %d, want ANSI_CHARSET (%d)", cf.charSet, ansiCharSet)
	}
	if cf.mask&cfmLCID != 0 {
		t.Errorf("zero LCID unexpectedly set CFM_LCID: mask=%#x", cf.mask)
	}
	if cf.yHeight != 240 { // 16 DIPs * 15 twips/DIP
		t.Errorf("yHeight = %d, want 240", cf.yHeight)
	}
	if cf.weight != 700 {
		t.Errorf("weight = %d, want 700", cf.weight)
	}
	if cf.spacing != 30 { // 2 DIPs * 15 twips/DIP
		t.Errorf("spacing = %d, want 30", cf.spacing)
	}
	if wantColor := uint32(0x00563412); cf.textColor != wantColor {
		t.Errorf("textColor = %#x, want %#x", cf.textColor, wantColor)
	}
	wantEffects := cfeBold | cfeItalic | cfeUnderline | cfeStrikeOut
	if cf.effects != wantEffects {
		t.Errorf("effects = %#x, want %#x", cf.effects, wantEffects)
	}
	face := string(utf16.Decode(cf.faceName[:8]))
	if face != "Segoe UI" {
		t.Errorf("faceName = %q, want %q", face, "Segoe UI")
	}

	// Long font family name truncates safely with trailing NUL.
	longCF := buildCharFormat2W(cfg, "AVeryLongFontFamilyNameThatExceedsThirtyTwoChars", 0x0804)
	if longCF.faceName[31] != 0 {
		t.Errorf("long faceName not NUL-terminated: last=%#x", longCF.faceName[31])
	}
	if longCF.mask&cfmLCID == 0 || longCF.lcid != 0x0804 || longCF.charSet != ansiCharSet {
		t.Errorf("CJK LCID format = (mask=%#x, lcid=%#x, charSet=%d), want CFM_LCID, 0x0804, ANSI_CHARSET",
			longCF.mask, longCF.lcid, longCF.charSet)
	}

	// Only a multiline input with a LineHeight is in rich text mode, with plain text mode's fallback fonts.
	plain := cfg
	plain.Style.LineHeight = 0
	if richEditPropertyBits(cfg)&txtBitRichText == 0 || richEditLangOptions(cfg)&imfUIFonts == 0 {
		t.Error("a multiline input with a LineHeight is in plain text mode")
	}
	if richEditPropertyBits(plain)&txtBitRichText != 0 || richEditLangOptions(plain)&imfUIFonts != 0 {
		t.Error("a multiline input without a LineHeight is in rich text mode")
	}

	pf := buildParaFormat2(cfg)
	if pf.cbSize != 188 {
		t.Fatalf("pf.cbSize = %d, want 188", pf.cbSize)
	}
	if pf.alignment != pfaRight {
		t.Errorf("RTL Start alignment = %d, want PFA_RIGHT (%d)", pf.alignment, pfaRight)
	}
	if pf.effects&pfeRTLPara == 0 {
		t.Errorf("RTL effects = %#x, want PFE_RTLPARA", pf.effects)
	}
	if pf.mask&pfmLineSpacing == 0 || pf.lineSpacing != 360 || pf.lineSpacingRule != pfLineSpacingExact {
		t.Errorf("line spacing = (mask=%#x, dy=%d, rule=%d), want exact 360", pf.mask, pf.lineSpacing, pf.lineSpacingRule)
	}

	// Window styles reflect RTL reading order and multiline flags.
	style, exStyle := richEditWindowStyles(cfg)
	if style&(esMultiline|esRight|wsVScroll) != (esMultiline | esRight | wsVScroll) {
		t.Errorf("window style = %#x", style)
	}
	if exStyle&(wsExRTLRead|wsExRight) != (wsExRTLRead | wsExRight) {
		t.Errorf("window exStyle = %#x", exStyle)
	}
	if es, _ := richEditEditStyle(cfg); es&sesBidi == 0 {
		t.Errorf("RTL edit style = %#x, want SES_BIDI", es)
	}
}

func TestRichEditTextNormalizationAndUnits(t *testing.T) {
	if got := richEditToNSGoText("one\rtwo\r\nthree\nfour"); got != "one\ntwo\nthree\nfour" {
		t.Errorf("richEditToNSGoText = %q", got)
	}
	if got := nsgoToRichEditText("one\ntwo\r\nthree"); got != "one\rtwo\rthree" {
		t.Errorf("nsgoToRichEditText = %q", got)
	}
	// Round-trip preserves exact UTF-16 length for multiline text with emoji.
	orig := "a😀\nb\nc"
	reText := nsgoToRichEditText(orig)
	if len(utf16.Encode([]rune(reText))) != len(utf16.Encode([]rune(orig))) {
		t.Fatalf("UTF-16 length changed across conversion: %q -> %q", orig, reText)
	}
	if back := richEditToNSGoText(reText); back != orig {
		t.Fatalf("round-trip mismatch: got %q, want %q", back, orig)
	}

	if got := dipsToHimetric(96); got != 2540 {
		t.Errorf("dipsToHimetric(96) = %d, want 2540", got)
	}
	if got := dipsToHimetric(0); got != 0 {
		t.Errorf("dipsToHimetric(0) = %d, want 0", got)
	}
	if got := richEditSingleLineYOffset(32, 20); got != 6 {
		t.Errorf("richEditSingleLineYOffset(32, 20) = %v, want 6", got)
	}
	if got := richEditSingleLineYOffset(16, 20); got != 0 {
		t.Errorf("richEditSingleLineYOffset(16, 20) = %v, want 0", got)
	}
}

func TestRichEditYOffsetAndClientHeight(t *testing.T) {
	// Multiline without a LineHeight only cancels a per-font line0Top inset (#3261).
	if got := richEditYOffset(true, 64, 0, 19.34, 16); got != -16 {
		t.Errorf("multiline Sarasa yOffset = %v, want -16", got)
	}
	// With one, the editor is in rich text mode, which leaves all of the leading above the glyphs and rounds the descent up (#6810).
	if got := richTextYOffset(40, 21.28, 4.02, 1, 0); got < -8.39 || got > -8.37 {
		t.Errorf("rich text Segoe UI yOffset = %v, want ~-8.38", got)
	}
	if got := richTextYOffset(40, 21.28, 4.02, 2, 16); got < -24.89 || got > -24.87 {
		t.Errorf("rich text yOffset at 200 %% with an inset = %v, want ~-24.88", got)
	}
	// Single-line centers the line box, adds half-leading, and cancels line0Top.
	if got := richEditYOffset(false, 32, 20, 17.29, 0); got < 7.35 || got > 7.36 {
		t.Errorf("single-line Segoe UI yOffset = %v, want ~7.355", got)
	}
	if got := richEditYOffset(false, 32, 20, 15.72, 13); got < -4.87 || got > -4.85 {
		t.Errorf("single-line Sarasa yOffset = %v, want ~-4.86", got)
	}
	// Single-line without LineHeight centers fontHeight and cancels line0Top.
	if got := richEditYOffset(false, 32, 0, 15.72, 13); got < -4.87 || got > -4.85 {
		t.Errorf("single-line Sarasa (no LineHeight) yOffset = %v, want ~-4.86", got)
	}
	// Virtual client height expands only when yOffset is negative so shifted lines are not clipped.
	if got := richEditClientHeight(32, 6); got != 32 {
		t.Errorf("richEditClientHeight(32, 6) = %v, want 32", got)
	}
	if got := richEditClientHeight(32, -13.5); got != 45.5 {
		t.Errorf("richEditClientHeight(32, -13.5) = %v, want 45.5", got)
	}
}

func TestRichEditCaretAndScrollState(t *testing.T) {
	var c richEditCaretState
	if c.drawable() {
		t.Fatal("zero caret must not be drawable")
	}
	c.create(caretFlagNone, 1, 18)
	c.show(true)
	if c.drawable() {
		t.Fatal("caret without position must not be drawable")
	}
	c.setPos(12, 4)
	if !c.drawable() || !c.validPos() || c.x != 12 || c.y != 4 || c.w != 1 || c.h != 18 {
		t.Fatalf("caret state = %+v", c)
	}
	// Out-of-view sentinel (-32000) on either axis is not a valid on-screen position.
	c.setPos(-32000, 4)
	if c.validPos() {
		t.Fatal("off-screen X caret must not be validPos")
	}
	c.setPos(12, -32000)
	if c.validPos() {
		t.Fatal("off-screen Y caret must not be validPos")
	}
	c.setPos(12, 4)
	c.show(false)
	if c.validPos() {
		t.Fatal("hidden caret must not be validPos")
	}
	c.show(true)
	// CARET_NULL (non-empty selection) suppresses beam drawing and validPos.
	c.create(caretFlagNull, 1, 18)
	if c.drawable() || c.validPos() {
		t.Fatal("CARET_NULL caret must not be drawable or validPos")
	}
	c.create(caretFlagNone, 1, 18)
	c.destroy()
	if c.drawable() || c.created || c.visible {
		t.Fatalf("destroyed caret still active: %+v", c)
	}

	var sc richEditScrollState
	sc.showBar(sbVert, true)
	sc.setRange(sbVert, 0, 420)
	sc.setPos(sbVert, 80)
	if !sc.vShown || sc.vMin != 0 || sc.vMax != 420 || sc.vPos != 80 {
		t.Fatalf("vertical scroll state = %+v", sc)
	}
	sc.showBar(sbHorz, true)
	sc.setRange(sbHorz, 0, 300)
	sc.setPos(sbHorz, 25)
	if !sc.hShown || sc.hMin != 0 || sc.hMax != 300 || sc.hPos != 25 {
		t.Fatalf("horizontal scroll state = %+v", sc)
	}
}

func TestResolveRichEditCaretPos(t *testing.T) {
	// Normal visible line below line 0 uses EM_POSFROMCHAR directly.
	x, y, h := resolveRichEditCaretPos(true, 7, 1, 0, 5, 1, 0, 20, func(cp int) (int32, int32, bool) {
		if cp == 7 {
			return 18, 21, true
		}
		return 0, 0, false
	})
	if x != 18 || y != 21 || h != 20 {
		t.Fatalf("visible second line = (%v, %v, %v), want (18, 21, 20)", x, y, h)
	}

	// Caret scrolled out below: if EM_POSFROMCHAR(end) returns (0, 0) at buffer end,
	// fall back to end-1 on the same line.
	x, y, h = resolveRichEditCaretPos(true, 153, 30, 0, 150, 1, 0, 20, func(cp int) (int32, int32, bool) {
		if cp == 153 {
			return 0, 0, true
		}
		if cp == 152 {
			return 18, 630, true
		}
		return 0, 0, false
	})
	if x != 18 || y != 630 || h != 20 {
		t.Fatalf("end fallback to end-1 = (%v, %v, %v), want (18, 630, 20)", x, y, h)
	}

	// Caret scrolled out below: if EM_POSFROMCHAR returns (0, 0) for both end and end-1,
	// fall back to lineStart, and when all return (0, 0)/fail, estimate from (caretLine-firstVisible)*lineH.
	x, y, h = resolveRichEditCaretPos(true, 153, 30, 0, 150, 1, 0, 20, func(cp int) (int32, int32, bool) {
		if cp == 150 {
			return 0, 630, true
		}
		return 0, 0, true
	})
	if x != 0 || y != 630 || h != 20 {
		t.Fatalf("end fallback to lineStart = (%v, %v, %v), want (0, 630, 20)", x, y, h)
	}
	x, y, h = resolveRichEditCaretPos(true, 153, 30, 0, 150, 1, 0, 20, func(int) (int32, int32, bool) {
		return 0, 0, true
	})
	if x != 0 || y != 600 || h != 20 {
		t.Fatalf("scrolled out below line fallback = (%v, %v, %v), want (0, 600, 20)", x, y, h)
	}

	// Caret scrolled out above: reject bogus (0, 0) and estimate negative Y above viewport.
	x, y, h = resolveRichEditCaretPos(true, 0, 0, 27, 0, 1, 0, 20, func(int) (int32, int32, bool) {
		return 0, 0, true
	})
	if x != 0 || y != -540 || h != 20 {
		t.Fatalf("scrolled out above line fallback = (%v, %v, %v), want (0, -540, 20)", x, y, h)
	}

	// Empty trailing line (end == lineStart): do not probe end-1 on the previous line.
	var probed []int
	x, y, h = resolveRichEditCaretPos(true, 150, 30, 0, 150, 1, 0, 20, func(cp int) (int32, int32, bool) {
		probed = append(probed, cp)
		if cp == 149 {
			return 24, 609, true
		}
		return 0, 0, false
	})
	if len(probed) != 1 || probed[0] != 150 {
		t.Fatalf("empty trailing line probed %v, want only [150]", probed)
	}
	if x != 0 || y != 600 || h != 20 {
		t.Fatalf("empty trailing line fallback = (%v, %v, %v), want (0, 600, 20)", x, y, h)
	}

	// First visible line accepts (0, 0) and applies scale + yOffset.
	x, y, h = resolveRichEditCaretPos(true, 0, 0, 0, 0, 1.5, -2, 20, func(int) (int32, int32, bool) {
		return 0, 0, true
	})
	if x != 0 || y != -2 || h != 20 {
		t.Fatalf("first visible line = (%v, %v, %v), want (0, -2, 20)", x, y, h)
	}

	// Single-line field retries end-1 when EM_POSFROMCHAR(end) fails.
	x, y, h = resolveRichEditCaretPos(false, 5, -1, -1, -1, 2, 4, 18, func(cp int) (int32, int32, bool) {
		if cp == 4 {
			return 40, 2, true
		}
		return 0, 0, false
	})
	if x != 20 || y != 5 || h != 18 {
		t.Fatalf("single-line end-1 fallback = (%v, %v, %v), want (20, 5, 18)", x, y, h)
	}
}

func TestRichEditHeldValueAfterPreedit(t *testing.T) {
	for _, end := range []string{"start", "start你好"} {
		var s field.State
		baseline := "start"
		s.Value(baseline, 0)
		s.Compose(true, "nihao", nil, nil, baseline)
		s.Value("first", 0)
		s.Value("external-sync", 0)
		// A key or selection can mirror the inline text before cancellation.
		if reportRichEditChange(&s, &baseline, "startnihao", true) || s.Count != 0 {
			t.Fatal("inline preedit was reported as an edit")
		}
		reportRichEditChange(&s, &baseline, end, false)
		value, apply := s.Compose(false, "", nil, nil, end)
		if end == "start" {
			if !apply || value != "external-sync" || s.Count != 0 {
				t.Fatalf("cancel: held value = %q, apply = %v, edits = %d", value, apply, s.Count)
			}
		} else if apply || s.Known() != end || s.Count != 1 {
			t.Fatalf("commit: value = %q, applied held value = %v, edits = %d", s.Known(), apply, s.Count)
		}
	}
}

func TestRichEditIMEFollowsCaretOnlyWhileComposing(t *testing.T) {
	for _, c := range []struct{ richEdit, composing, want bool }{
		{false, false, true},
		{false, true, true},
		{true, false, false},
		{true, true, true},
	} {
		if got := imeFollowsCaret(c.richEdit, c.composing); got != c.want {
			t.Errorf("imeFollowsCaret(richEdit %v, composing %v) = %v, want %v", c.richEdit, c.composing, got, c.want)
		}
	}
}

func TestIMEContextTrackerTransitions(t *testing.T) {
	var tr imeContextTracker
	// Initial window setup detaches the IME context once.
	if !tr.sync(false) || !tr.synced || tr.enabled {
		t.Fatalf("initial sync(false) = (%+v), want changed=true synced=true enabled=false", tr)
	}
	if tr.sync(false) {
		t.Fatal("repeated sync(false) should not call ImmAssociateContextEx again")
	}
	// Focusing the first editable field associates the default IME context.
	if !tr.sync(true) || !tr.enabled {
		t.Fatalf("sync(true) = (%+v), want changed=true enabled=true", tr)
	}
	// Switching directly to a second editable field must skip ImmAssociateContextEx
	// so Windows 10 CUAS does not steal TSF focus from the new RichEdit (#3411).
	if tr.sync(true) {
		t.Fatal("switching between two editable fields must not re-associate IME context")
	}
	// Blurring or focusing a masked/read-only field detaches the IME context.
	if !tr.sync(false) || tr.enabled {
		t.Fatalf("sync(false) after focus = (%+v), want changed=true enabled=false", tr)
	}
	// Re-focusing an editable field re-associates the IME context.
	if !tr.sync(true) || !tr.enabled {
		t.Fatalf("sync(true) after blur = (%+v), want changed=true enabled=true", tr)
	}
}

func TestHasCompositionBox(t *testing.T) {
	nan := driver.Points(math.NaN())
	for _, tc := range []struct {
		name string
		box  driver.Bounds
		want bool
	}{
		{"zero", driver.Bounds{}, false},
		{"origin-only", driver.Bounds{Origin: driver.Point{X: 10, Y: 20}}, false},
		{"cell", driver.Bounds{Size: driver.Size{Width: 9, Height: 18}}, true},
		{"zero-width-caret", driver.Bounds{Origin: driver.Point{X: 4}, Size: driver.Size{Height: 18}}, true},
		{"negative-width", driver.Bounds{Size: driver.Size{Width: -4, Height: 18}}, false},
		{"negative-height", driver.Bounds{Size: driver.Size{Width: 9, Height: -1}}, false},
		{"nan-width", driver.Bounds{Size: driver.Size{Width: nan, Height: 18}}, false},
	} {
		if got := hasCompositionBox(tc.box); got != tc.want {
			t.Errorf("%s: hasCompositionBox(%+v) = %v, want %v", tc.name, tc.box, got, tc.want)
		}
	}
}

func TestRichEditLayoutWidth(t *testing.T) {
	box := driver.Bounds{Size: driver.Size{Width: 9, Height: 18}}
	opaque := driver.TextStyle{Color: 0x000000ff}
	clear := driver.TextStyle{Color: 0xffffff00}
	for _, tc := range []struct {
		name string
		cfg  driver.InputConfig
		w    float32
		want float32
	}{
		{"plain", driver.InputConfig{Style: opaque}, 200, 200},
		{"plain-point-wide", driver.InputConfig{Style: opaque}, 1, 1},
		{"visible-wide-with-box", driver.InputConfig{Style: opaque, CompositionBox: box}, 200, 200},
		{"point-wide-with-box", driver.InputConfig{Style: opaque, CompositionBox: box}, 1, compositionBoxSinkWidth},
		{"hidden-with-box", driver.InputConfig{Style: clear, CompositionBox: box}, 120, compositionBoxSinkWidth},
		{"multiline-with-box", driver.InputConfig{Multiline: true, Style: clear, CompositionBox: box}, 1, 1},
		{"hidden-no-box", driver.InputConfig{Style: clear}, 1, 1},
	} {
		if got := richEditLayoutWidth(tc.cfg, tc.w); got != tc.want {
			t.Errorf("%s: richEditLayoutWidth(%v) = %v, want %v", tc.name, tc.w, got, tc.want)
		}
	}
}

func TestBuildLCIDFormatsKeepsANSICharSet(t *testing.T) {
	allCF, defCF := buildLCIDFormats(0x0804)
	if allCF.cbSize != 116 || allCF.mask != cfmLCID || allCF.lcid != 0x0804 {
		t.Fatalf("allCF = (cbSize=%d, mask=%#x, lcid=%#x), want (116, CFM_LCID, 0x0804)", allCF.cbSize, allCF.mask, allCF.lcid)
	}
	if allCF.mask&cfmCharSet != 0 {
		t.Fatal("allCF must not set CFM_CHARSET so existing bound CJK runs keep their charset")
	}
	if defCF.cbSize != 116 || defCF.mask != (cfmLCID|cfmCharSet) || defCF.charSet != ansiCharSet || defCF.lcid != 0x0804 {
		t.Fatalf("defCF = (cbSize=%d, mask=%#x, charSet=%d, lcid=%#x), want (116, CFM_LCID|CFM_CHARSET, ANSI_CHARSET, 0x0804)",
			defCF.cbSize, defCF.mask, defCF.charSet, defCF.lcid)
	}
}

func TestSplitRichEditTypedRuns(t *testing.T) {
	if got := splitRichEditTypedRuns(""); len(got) != 0 {
		t.Fatalf("empty input returned %+v, want nil", got)
	}
	cases := []struct {
		in   string
		want []richEditTypedRun
	}{
		{"hello café", []richEditTypedRun{{text: "hello café", ansi: true}}},
		{"诊断信息", []richEditTypedRun{{text: "诊断信息", ansi: false}}},
		{"a诊断b信c", []richEditTypedRun{
			{text: "a", ansi: true},
			{text: "诊断", ansi: false},
			{text: "b", ansi: true},
			{text: "信", ansi: false},
			{text: "c", ansi: true},
		}},
		{"hi 👍🏽!", []richEditTypedRun{
			{text: "hi ", ansi: true},
			{text: "👍🏽", ansi: false},
			{text: "!", ansi: true},
		}},
	}
	for _, tc := range cases {
		got := splitRichEditTypedRuns(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("splitRichEditTypedRuns(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("splitRichEditTypedRuns(%q)[%d] = %+v, want %+v", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}

func TestRichEditDisablesSystemBeep(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  driver.InputConfig
	}{
		{"single-line", driver.InputConfig{}},
		{"multiline", driver.InputConfig{Multiline: true}},
		{"masked", driver.InputConfig{Masked: true}},
		{"readonly", driver.InputConfig{Readonly: true}},
		{"disabled", driver.InputConfig{Disabled: true}},
		{"hide-caret", driver.InputConfig{HideCaret: true}},
	} {
		if bits := richEditPropertyBits(tc.cfg); bits&txtBitAllowBeep != 0 {
			t.Errorf("%s: richEditPropertyBits(%+v) = %#x, want TXTBIT_ALLOWBEEP (%#x) clear", tc.name, tc.cfg, bits, txtBitAllowBeep)
		}
	}
}

func TestRichEditCursorHandle(t *testing.T) {
	const (
		arrow  uintptr = 0x1001
		ibeam  uintptr = 0x1002
		selBar uintptr = 0x2001
	)
	for _, tc := range []struct {
		name       string
		hcur       uintptr
		isText     bool
		wantMargin bool
		wantHandle uintptr
	}{
		{"text-null-handle", 0, true, false, ibeam},
		{"text-explicit-handle", selBar, true, false, ibeam},
		{"selection-arrow", arrow, false, false, arrow},
		{"explicit-ibeam", ibeam, false, false, ibeam},
		{"margin-reverse-arrow", selBar, false, true, ibeam},
		{"null-non-text", 0, false, false, 0},
	} {
		if got := richEditMarginCursor(tc.hcur, tc.isText, arrow, ibeam); got != tc.wantMargin {
			t.Errorf("%s: richEditMarginCursor(%#x, %v) = %v, want %v", tc.name, tc.hcur, tc.isText, got, tc.wantMargin)
		}
		if got := richEditCursorHandle(tc.hcur, tc.isText, arrow, ibeam); got != tc.wantHandle {
			t.Errorf("%s: richEditCursorHandle(%#x, %v) = %#x, want %#x", tc.name, tc.hcur, tc.isText, got, tc.wantHandle)
		}
	}
}

func TestClampRichEditPressX(t *testing.T) {
	// LTR right-aligned text occupying [165, 240): [0, 165) is margin.
	ltrRight := func(x int32) bool { return x < 165 }
	for _, tc := range []struct {
		px         int32
		wantX      int32
		wantMargin bool
	}{
		{-10, 165, true},
		{0, 165, true},
		{80, 165, true},
		{164, 165, true},
		{165, 165, false},
		{200, 200, false},
		{245, 245, false},
	} {
		gotX, gotM := clampRichEditPressX(tc.px, 240, false, ltrRight)
		if gotX != tc.wantX || gotM != tc.wantMargin {
			t.Errorf("LTR right px=%d: got (%d, %v), want (%d, %v)", tc.px, gotX, gotM, tc.wantX, tc.wantMargin)
		}
	}

	// LTR left-aligned text occupying [0, 100): no margin inside [0, 240), only negative padding x < 0.
	ltrLeft := func(int32) bool { return false }
	if gotX, gotM := clampRichEditPressX(-8, 240, false, ltrLeft); gotX != 0 || !gotM {
		t.Errorf("LTR left negative padding: got (%d, %v), want (0, true)", gotX, gotM)
	}
	if gotX, gotM := clampRichEditPressX(50, 240, false, ltrLeft); gotX != 50 || gotM {
		t.Errorf("LTR left inside: got (%d, %v), want (50, false)", gotX, gotM)
	}

	// Empty LTR right-aligned line: entire [0, 240) is margin.
	allMargin := func(int32) bool { return true }
	if gotX, gotM := clampRichEditPressX(20, 240, false, allMargin); gotX != 240 || !gotM {
		t.Errorf("LTR empty line: got (%d, %v), want (240, true)", gotX, gotM)
	}

	// RTL left-aligned (TextAlignEnd) text occupying [0, 66): [66, 240) is margin.
	rtlEnd := func(x int32) bool { return x >= 66 }
	for _, tc := range []struct {
		px         int32
		wantX      int32
		wantMargin bool
	}{
		{-5, -5, false},
		{10, 10, false},
		{65, 65, false},
		{66, 65, true},
		{180, 65, true},
		{239, 65, true},
		{250, 65, true},
	} {
		gotX, gotM := clampRichEditPressX(tc.px, 240, true, rtlEnd)
		if gotX != tc.wantX || gotM != tc.wantMargin {
			t.Errorf("RTL end px=%d: got (%d, %v), want (%d, %v)", tc.px, gotX, gotM, tc.wantX, tc.wantMargin)
		}
	}

	// Empty RTL left-aligned line: entire [0, 240) is margin -> clamps to 0.
	if gotX, gotM := clampRichEditPressX(200, 240, true, allMargin); gotX != 0 || !gotM {
		t.Errorf("RTL empty line: got (%d, %v), want (0, true)", gotX, gotM)
	}
}

// TestRichEditZoomKeepsHalfPixels checks that RichEdit's own rounding, to twips and then to pixels, never makes a font's lines smaller than its size in the window's pixels rounds to (#7025).
func TestRichEditZoomKeepsHalfPixels(t *testing.T) {
	for _, c := range []struct {
		size           float64
		scale, started float64
		want           zoomRatio
	}{
		{13, 1, 1, zoomRatio{96, 96}},
		{13, 1.5, 1.5, zoomRatio{144, 144}},
		{13, 1, 2, zoomRatio{96, 192}},
		{13, 1.5, 1, zoomRatio{144, 96}},
		{13, 1.5, 2, zoomRatio{147, 195}},
		{13, 1.5, 1.25, zoomRatio{235, 195}},
		{14, 1.25, 2, zoomRatio{132, 210}},
	} {
		if got := richEditZoom(dipsToTwips(c.size), c.scale, c.started); got != c.want {
			t.Errorf("%v points at %v, started at %v: %v, want %v", c.size, c.scale, c.started, got, c.want)
		}
	}
	scales := []float64{1, 1.25, 1.5, 1.75, 2, 2.25, 2.5, 3}
	for _, started := range scales {
		for _, scale := range scales {
			for size := int32(8 * 15); size <= 40*15; size++ {
				z := richEditZoom(size, scale, started)
				zoomed := math.Round(float64(size) * float64(z.num) / float64(z.den))
				if z.num == z.den {
					continue
				}
				want := float64(size) * scale / 15
				if got := zoomed * started / 15; math.Ceil(got-0.5) < math.Floor(want+0.5) || math.Abs(got-want) > 1.5*started/15+1e-9 {
					t.Fatalf("%v twips at %v, started at %v: %v pixels, want %v", size, scale, started, got, want)
				}
			}
		}
	}
}

func TestRichEditTextAlphaOverSolidBackground(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fg, bg  driver.Color
		want    driver.Color
		wantRef uint32
	}{
		{"thirty percent black", 0x0000004d, 0xffffffff, 0xb2b2b2ff, 0xb2b2b2},
		{"white on dark", 0xffffff80, 0x202020ff, 0x8f8f8fff, 0x8f8f8f},
		{"colored", 0xff000080, 0x0000ffff, 0x80007fff, 0x7f0080},
		{"opaque", 0x123456ff, 0xffffffff, 0x123456ff, 0x563412},
		{"transparent sentinel", 0x00000100, 0x123456ff, 0x123456ff, 0x563412},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := blendOverOpaque(tc.fg, tc.bg)
			if got != tc.want || colorToColorRef(got) != tc.wantRef {
				t.Fatalf("blended = %08x (COLORREF %06x), want %08x (%06x)", got, colorToColorRef(got), tc.want, tc.wantRef)
			}
		})
	}
}
