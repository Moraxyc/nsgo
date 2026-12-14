package driver

import (
	"strings"
	"testing"
)

func TestParseWebSVGMetaAndNormalization(t *testing.T) {
	lucideSearch := `<svg
  xmlns="http://www.w3.org/2000/svg"
  width="24"
  height="24"
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width="2"
  stroke-linecap="round"
  stroke-linejoin="round"
>
  <circle cx="11" cy="11" r="8" />
  <path d="m21 21-4.3-4.3" />
</svg>`

	doc, err := parseWebSVG([]byte(lucideSearch))
	if err != nil {
		t.Fatalf("parseWebSVG(lucideSearch): %v", err)
	}
	if doc.width != 24 || doc.height != 24 {
		t.Fatalf("size = (%v, %v), want (24, 24)", doc.width, doc.height)
	}
	if doc.box != (svgBox{0, 0, 24, 24}) {
		t.Fatalf("box = %+v, want {0 0 24 24}", doc.box)
	}
	if !doc.hasCurrentColor || doc.hasRootColor || doc.hasText {
		t.Fatalf("flags: currentColor=%v rootColor=%v text=%v", doc.hasCurrentColor, doc.hasRootColor, doc.hasText)
	}
	out := string(prepareWebSVG(doc, RGB(0x112233)))
	if !strings.Contains(out, `<style>:where(:root){color:#112233}</style>`) {
		t.Errorf("prepared opaque currentColor SVG missing style rule: %s", out)
	}
	if !strings.Contains(out, `xmlns="http://www.w3.org/2000/svg"`) || !strings.Contains(out, `preserveAspectRatio="none"`) {
		t.Errorf("prepared SVG missing normalized attrs: %s", out)
	}
	alphaOut := string(prepareWebSVG(doc, RGBA(0x112233, 0.5)))
	if !strings.Contains(alphaOut, `<style>:where(:root){color:rgba(17,34,51,`) {
		t.Errorf("prepared translucent currentColor SVG missing rgba rule: %s", alphaOut)
	}
	zeroOut := string(prepareWebSVG(doc, 0))
	if !strings.Contains(zeroOut, `<style>:where(:root){color:#000000}</style>`) {
		t.Errorf("zero color should resolve to black: %s", zeroOut)
	}
}

func TestParseWebSVGFixedColorAndRootColor(t *testing.T) {
	flag := `<?xml version="1.0" encoding="UTF-8"?>
<!-- Tricolor flag -->
<svg viewBox="0 0 30 20">
  <rect width="10" height="20" fill="#0055a4"/>
  <rect x="10" width="10" height="20" fill="#ffffff"/>
  <rect x="20" width="10" height="20" fill="#ef4135"/>
</svg>`
	doc, err := parseWebSVG([]byte("\xef\xbb\xbf" + flag))
	if err != nil {
		t.Fatalf("parseWebSVG(flag): %v", err)
	}
	if doc.width != 30 || doc.height != 20 {
		t.Fatalf("flag size = (%v, %v), want (30, 20)", doc.width, doc.height)
	}
	if doc.hasCurrentColor {
		t.Fatal("flag should not report hasCurrentColor")
	}
	out := string(prepareWebSVG(doc, RGB(0x00ff00)))
	if strings.Contains(out, "<style>") {
		t.Errorf("fixed-color flag should not inject style rule: %s", out)
	}
	if !strings.HasPrefix(out, "<svg ") || !strings.Contains(out, `xmlns="http://www.w3.org/2000/svg"`) {
		t.Errorf("missing injected xmlns: %s", out)
	}

	rootColored := `<svg viewBox="0 0 10 10" color="#ff0000"><rect width="10" height="10" fill="currentColor"/></svg>`
	doc2, err := parseWebSVG([]byte(rootColored))
	if err != nil {
		t.Fatal(err)
	}
	if !doc2.hasRootColor {
		t.Fatal("root color=#ff0000 should set hasRootColor")
	}
	if out2 := string(prepareWebSVG(doc2, RGB(0x00ff00))); strings.Contains(out2, "<style>") {
		t.Errorf("fixed root color should not be overridden: %s", out2)
	}

	rootCurrent := `<svg viewBox="0 0 10 10" color="currentColor"><rect width="10" height="10" fill="currentColor"/></svg>`
	doc3, err := parseWebSVG([]byte(rootCurrent))
	if err != nil {
		t.Fatal(err)
	}
	if doc3.hasRootColor {
		t.Fatal("color=currentColor should not block caller color injection")
	}
	if out3 := string(prepareWebSVG(doc3, RGB(0x00ff00))); !strings.Contains(out3, "#00ff00") {
		t.Errorf("color=currentColor should receive caller color: %s", out3)
	}
}

func TestParseWebSVGSizingAspectNamespacesAndText(t *testing.T) {
	// Width/height mismatch with viewBox: intrinsic size keeps authored width/height,
	// normalized viewport matches viewBox aspect ratio to prevent double-letterboxing.
	doc, err := parseWebSVG([]byte(`<svg width="30" height="30" viewBox="0 0 3 1" preserveAspectRatio="xMaxYMax slice"><rect width="3" height="1" fill="red"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if doc.width != 30 || doc.height != 30 {
		t.Errorf("size = (%v, %v), want (30, 30)", doc.width, doc.height)
	}
	if doc.aspectAX != 1 || doc.aspectAY != 1 || !doc.aspectUniform || !doc.aspectSlice {
		t.Errorf("aspect = (%v, %v, uniform=%v, slice=%v)", doc.aspectAX, doc.aspectAY, doc.aspectUniform, doc.aspectSlice)
	}
	out := string(prepareWebSVG(doc, 0))
	if !strings.Contains(out, `viewBox="0 0 3 1" width="3" height="1" preserveAspectRatio="none"`) {
		t.Errorf("normalized viewport = %s", out)
	}

	// Illustrator entity xmlns + xlink:href + DOCTYPE + inline style size + <text>.
	ai := `<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
<svg xmlns="&ns_svg;" style="width: 40px; height: 20px"><use xlink:href="#a"/><text x="1" y="10">Hi</text></svg>`
	docAI, err := parseWebSVG([]byte(ai))
	if err != nil {
		t.Fatalf("parseWebSVG(ai): %v", err)
	}
	if docAI.width != 40 || docAI.height != 20 {
		t.Errorf("style size = (%v, %v), want (40, 20)", docAI.width, docAI.height)
	}
	if !docAI.hasText {
		t.Error("expected hasText=true")
	}
	outAI := string(prepareWebSVG(docAI, 0))
	if !strings.Contains(outAI, `xmlns="http://www.w3.org/2000/svg"`) || !strings.Contains(outAI, `xmlns:xlink="http://www.w3.org/1999/xlink"`) {
		t.Errorf("expected repaired xmlns and xmlns:xlink: %s", outAI)
	}

	// Tiny fractional viewBox scales up to >= 1 so naturalWidth/naturalHeight stay positive.
	tiny, err := parseWebSVG([]byte(`<svg viewBox="0 0 0.5 0.25"><rect width="0.5" height="0.25"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if outTiny := string(prepareWebSVG(tiny, 0)); !strings.Contains(outTiny, `width="2" height="1"`) {
		t.Errorf("tiny viewport = %s, want width=2 height=1", outTiny)
	}

	// <textbox> is not <text>.
	notText, err := parseWebSVG([]byte(`<svg viewBox="0 0 10 10"><textbox/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if notText.hasText {
		t.Error("<textbox/> should not set hasText")
	}
}

func TestParseWebSVGRejectsInvalidDocuments(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"<not-svg/>",
		`<svg xmlns="http://example.com" viewBox="0 0 10 10"/>`,
		`<svg></svg>`,
		`<svg viewBox="0 0 -10 10"/>`,
		`<svg viewBox="0 0 10"/>`,
		`<svg width="abc" height="10"/>`,
		`<!-- unterminated`,
		`<svg viewBox="0 0 10 10"`,
	}
	for _, src := range bad {
		if _, err := parseWebSVG([]byte(src)); err == nil {
			t.Errorf("parseWebSVG(%q) succeeded, want error", src)
		}
	}
}

func TestUnescapeXMLAttrCharacterReferences(t *testing.T) {
	for in, want := range map[string]string{
		"&#65;&#x42;":   "AB",
		"&#x10FFFF;":    "\U0010FFFF",
		"&#x110000;":    "�",
		"&#xFFFFFFFF;":  "�",
		"&#x1FFFFFFFF;": "&#x1FFFFFFFF;",
	} {
		if got := unescapeXMLAttr(in); got != want {
			t.Errorf("unescapeXMLAttr(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWebSVGReparseMatchesVector(t *testing.T) {
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 10" preserveAspectRatio="xMinYMax slice"><rect width="20" height="10" fill="currentColor"/></svg>`)
	doc, err := parseWebSVG(src)
	if err != nil {
		t.Fatal(err)
	}
	v, err := parseSVGVector([]byte(doc.openTag + doc.rest))
	if err != nil {
		t.Fatal(err)
	}
	v.box = doc.box
	v.aspectAX, v.aspectAY, v.aspectUniform, v.aspectSlice = doc.aspectAX, doc.aspectAY, doc.aspectUniform, doc.aspectSlice
	var d Drawing
	v.drawAt(&d, 0, 0, 40, 40, RGB(0x112233))
	if len(d.Ops) == 0 {
		t.Fatal("reparsed web SVG produced no draw ops")
	}
	if !v.aspectSlice || v.aspectAX != 0 || v.aspectAY != 1 {
		t.Fatalf("aspect = (%v,%v,slice=%v), want (0,1,slice=true)", v.aspectAX, v.aspectAY, v.aspectSlice)
	}
}
