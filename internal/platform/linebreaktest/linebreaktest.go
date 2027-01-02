// Package linebreaktest holds the texts, widths and lines every engine's tests share for driver.LineBreak, so the backends and the headless engine break alike.
package linebreaktest

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Case is a text in a column and the lines it takes.
type Case struct {
	Name, Text string
	LineBreak  driver.LineBreak
	// Fits is a text whose width the column has, so the case holds for any
	// font; with none it is a point wide.
	Fits string
	RTL  bool
	// Want is each line, without the white space it hangs.
	Want []string
}

const family = "👨\u200d👩\u200d👧"

// Cases are the texts. Those whose characters break apart repeat one character, or digits, which fonts give one width.
var Cases = []Case{
	{Name: "option", Text: "git status --short", LineBreak: driver.LineBreakSpaces, Fits: "git status --", Want: []string{"git status", "--short"}},
	{Name: "path", Text: "cd /usr/lib", LineBreak: driver.LineBreakSpaces, Fits: "cd /usr/", Want: []string{"cd", "/usr/lib"}},
	{Name: "slashes", Text: "open a/b/c/d now", LineBreak: driver.LineBreakSpaces, Fits: "open a/b/", Want: []string{"open", "a/b/c/d", "now"}},
	{Name: "closing brace", Text: "aaa bbb } ccc", LineBreak: driver.LineBreakSpaces, Fits: "aaa bbb", Want: []string{"aaa bbb", "} ccc"}},
	{Name: "opening parenthesis", Text: "aaa ( bbb", LineBreak: driver.LineBreakSpaces, Fits: "aaa (", Want: []string{"aaa (", "bbb"}},
	{Name: "word wider than the line", Text: "go 012345678901 x", LineBreak: driver.LineBreakSpaces, Fits: "01234567", Want: []string{"go", "01234567", "8901 x"}},
	{Name: "hyphen in a word wider than the line", Text: "0000-00000000", LineBreak: driver.LineBreakSpaces, Fits: "0000-000", Want: []string{"0000-000", "00000"}},
	{Name: "characters of a word wider than the line", Text: strings.Repeat("e\u0301", 5), LineBreak: driver.LineBreakSpaces, Fits: strings.Repeat("e\u0301", 2),
		Want: []string{"e\u0301e\u0301", "e\u0301e\u0301", "e\u0301"}},
	{Name: "Chinese", Text: "中文字符 测试文本", LineBreak: driver.LineBreakSpaces, Fits: "中文字符 测试", Want: []string{"中文字符", "测试文本"}},
	{Name: "no-break space", Text: "xxxxx aaa\u00a0bbb", LineBreak: driver.LineBreakSpaces, Fits: "xxxxx aaa", Want: []string{"xxxxx", "aaa\u00a0bbb"}},
	{Name: "several spaces", Text: "000    000", LineBreak: driver.LineBreakSpaces, Fits: "000", Want: []string{"000", "000"}},
	{Name: "line breaks", Text: "git -a\n\ngit --bb", LineBreak: driver.LineBreakSpaces, Fits: "git -a", Want: []string{"git -a", "", "git", "--bb"}},
	{Name: "attachment", Text: "000 \uFFFC000 000", LineBreak: driver.LineBreakSpaces, Fits: "000 \uFFFC", Want: []string{"000", "\uFFFC000", "000"}},
	{Name: "Hebrew", Text: "שלום עולם-טוב יום", LineBreak: driver.LineBreakSpaces, Fits: "שלום עולם-", RTL: true, Want: []string{"שלום", "עולם-טוב", "יום"}},
	{Name: "option", Text: "git status --short", LineBreak: driver.LineBreakAnywhere, Fits: "git status --", Want: []string{"git status --", "short"}},
	{Name: "hash", Text: "01234567890123456789", LineBreak: driver.LineBreakAnywhere, Fits: "01234567", Want: []string{"01234567", "89012345", "6789"}},
	{Name: "hanging space", Text: "0000 0000", LineBreak: driver.LineBreakAnywhere, Fits: "0000", Want: []string{"0000", "0000"}},
	{Name: "Japanese full stop", Text: "あああ。ああ", LineBreak: driver.LineBreakAnywhere, Fits: "あああ", Want: []string{"あああ", "。ああ"}},
	{Name: "accents", Text: strings.Repeat("e\u0301", 5), LineBreak: driver.LineBreakAnywhere, Fits: strings.Repeat("e\u0301", 2),
		Want: []string{"e\u0301e\u0301", "e\u0301e\u0301", "e\u0301"}},
	{Name: "emoji", Text: strings.Repeat(family, 3), LineBreak: driver.LineBreakAnywhere, Fits: family, Want: []string{family, family, family}},
	{Name: "narrower than a character", Text: "000", LineBreak: driver.LineBreakAnywhere, Want: []string{"0", "0", "0"}},
	{Name: "word joiner", Text: "000\u20600000", LineBreak: driver.LineBreakAnywhere, Fits: "000", Want: []string{"00", "0\u206000", "00"}},
	{Name: "attachment", Text: "000\uFFFC\uFFFC000", LineBreak: driver.LineBreakAnywhere, Fits: "000\uFFFC", Want: []string{"000\uFFFC", "\uFFFC000"}},
	{Name: "padding before a span", Text: "000\uFFFC\u206000", LineBreak: driver.LineBreakAnywhere, Fits: "000\uFFFC", Want: []string{"000", "\uFFFC\u206000"}},
	{Name: "padding after a span", Text: "000\u2060\uFFFC00", LineBreak: driver.LineBreakAnywhere, Fits: "000", Want: []string{"00", "0\u2060\uFFFC", "00"}},
	{Name: "line breaks", Text: "0000\n00", LineBreak: driver.LineBreakAnywhere, Fits: "000", Want: []string{"000", "0", "00"}},
	{Name: "Hebrew", Text: strings.Repeat("א", 8), LineBreak: driver.LineBreakAnywhere, Fits: "אאא", RTL: true, Want: []string{"אאא", "אאא", "אא"}},
}

func (c Case) String() string {
	return fmt.Sprintf("%s %s", map[driver.LineBreak]string{driver.LineBreakSpaces: "spaces", driver.LineBreakAnywhere: "anywhere"}[c.LineBreak], c.Name)
}

// attributed is s in style, each attachment rune in it 10 points wide: padding beside a word joiner, a view otherwise.
func attributed(s string, style driver.TextStyle) driver.AttributedText {
	t := driver.AttributedText{Text: s, Style: style}
	for i, r := range s {
		if r == driver.AttachmentRune {
			end := i + len(string(r))
			opens, closes := strings.HasPrefix(s[end:], driver.PaddingGlue), strings.HasSuffix(s[:i], driver.PaddingGlue)
			t.Attachments = append(t.Attachments, driver.TextAttachment{Offset: i, Size: driver.Size{Width: 10, Height: 4}, Spacer: opens || closes})
			// Padding is at an end of its span, as core puts it.
			if opens {
				t.Spans = append(t.Spans, driver.TextSpan{Start: i, End: len(s), Style: style})
			} else if closes {
				t.Spans = append(t.Spans, driver.TextSpan{Start: 0, End: end, Style: style})
			}
		}
	}
	return t
}

// Style is the case's text style in font.
func (c Case) Style(font driver.Font) driver.TextStyle {
	return driver.TextStyle{Font: font, Color: 0x000000ff, Align: driver.TextAlignStart, LineBreak: c.LineBreak, RTL: c.RTL}
}

// Width is the case's column under e.
func (c Case) Width(e driver.TextEngine, font driver.Font) driver.Points {
	if c.Fits == "" {
		return 1
	}
	return measure(e, attributed(c.Fits, c.Style(font)), driver.Auto).Width + 0.5
}

func measure(e driver.TextEngine, t driver.AttributedText, width driver.Points) driver.Size {
	p := e.Prepare(&t)
	defer p.Release()
	return p.Measure(width)
}

type lineLayout interface{ TextLines() []driver.TextLine }

// Lines lays t out in width and returns its lines, trimmed as a Case's are, its height as measured, and the reach of its characters' boxes, 0 where the engine has none.
func Lines(tb testing.TB, e driver.TextEngine, t driver.AttributedText, width driver.Points) (lines []string, height, right driver.Points) {
	tb.Helper()
	p := e.Prepare(&t)
	defer p.Release()
	size := p.Measure(width)
	l := p.Layout(driver.Size{Width: width, Height: size.Height})
	defer l.Release()
	ll, ok := l.(lineLayout)
	if !ok {
		tb.Fatalf("%T reports no lines", l)
	}
	for _, line := range ll.TextLines() {
		end := min(line.End, len(t.Text))
		lines = append(lines, strings.TrimRight(t.Text[min(line.Start, end):end], " \n"))
	}
	if h, ok := l.(driver.TextHitTester); ok {
		for _, b := range h.RangeRects(0, driver.UTF16Len(t.Text), nil) {
			right = max(right, b.Origin.X+b.Size.Width)
		}
	}
	return lines, size.Height, right
}

// Check lays every case out with e in font: plain, in spans, one of which asks for the other line break, and cut to one line fewer than it takes. skip names the cases the engine's fonts or cells cannot show.
func Check(t *testing.T, e driver.TextEngine, font driver.Font, skip ...string) {
	t.Run("justified", func(t *testing.T) { checkJustified(t, e, font) })
	for _, c := range Cases {
		t.Run(c.String(), func(t *testing.T) {
			if slices.Contains(skip, c.Name) {
				t.Skip("the engine cannot show it")
			}
			width := c.Width(e, font)
			text := attributed(c.Text, c.Style(font))
			line := measure(e, driver.AttributedText{Text: "0", Style: c.Style(font)}, driver.Auto).Height
			space := measure(e, driver.AttributedText{Text: "0 0", Style: c.Style(font)}, driver.Auto).Width
			check := func(what string, text driver.AttributedText, want []string) {
				t.Helper()
				got, height, right := Lines(t, e, text, width)
				if !slices.Equal(got, want) {
					t.Errorf("%s: lines %q in %.2f points, want %q", what, got, width, want)
				}
				// Fallback fonts are taller than the font; a line more or fewer is not hidden by that in ASCII.
				if ascii(c.Text) && math.Abs(float64(height-line*driver.Points(len(want)))) > float64(line)/3 {
					t.Errorf("%s: measured %.2f points tall, want %d lines of %.2f", what, height, len(want), line)
				}
				if c.Fits != "" && right > width+4*space {
					t.Errorf("%s: characters reach %.2f in a column of %.2f", what, right, width)
				}
			}
			check("plain", text, c.Want)
			// Views are laid out as wide as their text measured, rounded up.
			own := min(width, driver.Points(math.Ceil(float64(measure(e, text, width).Width)*2)/2))
			if got, _, _ := Lines(t, e, text, own); !slices.Equal(got, c.Want) {
				t.Errorf("as wide as it measured: lines %q in %.2f points, want %q", got, own, c.Want)
			}

			// Half the text in a span whose own line break is the other.
			spanned := text
			half := strings.IndexRune(c.Text, []rune(c.Text)[len([]rune(c.Text))/2])
			other := text.Style
			other.Color = 0xff0000ff
			other.LineBreak = driver.LineBreakSpaces + driver.LineBreakAnywhere - c.LineBreak
			if c.Name != "emoji" && len(text.Attachments) == 0 && half > 0 {
				spanned.Spans = []driver.TextSpan{{Start: half, End: len(c.Text), Style: other}}
				check("a span", spanned, c.Want)
			}

			if !ascii(c.Text) {
				return
			}
			if c.Fits != "" {
				spaced := text
				spaced.Style.LetterSpacing = 2
				fits := measure(e, driver.AttributedText{Text: c.Fits, Style: spaced.Style}, driver.Auto).Width + 0.5
				if got, _, _ := Lines(t, e, spaced, fits); !slices.Equal(got, c.Want) {
					t.Errorf("letter spacing: lines %q in %.2f points, want %q", got, fits, c.Want)
				}
			}
			for name, mode := range map[string]driver.EllipsizeMode{"tail": driver.EllipsizeTail, "head": driver.EllipsizeHead, "middle": driver.EllipsizeMiddle, "clip": driver.EllipsizeClip} {
				limited := text
				limited.MaxLines, limited.Ellipsize = len(c.Want)-1, mode
				if c.Fits == "" || limited.MaxLines == 0 {
					continue
				}
				got, height, _ := Lines(t, e, limited, width)
				if mode == driver.EllipsizeClip && len(got) > limited.MaxLines {
					got = got[:limited.MaxLines] // Android lays a clipped text out whole and draws what shows.
				}
				// Engines that cut a head or middle themselves count the lines in the cut text.
				own := mode == driver.EllipsizeHead || mode == driver.EllipsizeMiddle
				if len(got) != limited.MaxLines || !own && !slices.Equal(got[:len(got)-1], c.Want[:len(got)-1]) || own && len(got) > 1 && !strings.HasPrefix(got[0], c.Want[0]) {
					t.Errorf("cut at its %s: lines %q, want %d, all but the last of %q", name, got, limited.MaxLines, c.Want)
				}
				if math.Abs(float64(height-line*driver.Points(limited.MaxLines))) > float64(line)/3 {
					t.Errorf("cut at its %s: measured %.2f points tall, want %d lines of %.2f", name, height, limited.MaxLines, line)
				}
			}
		})
	}
}

// CheckWords compares the lines a text gets by asking for breaks at spaces with those e gives it by itself, where both break alike: a text of words must not move, whatever its alignment, line height, indent, font or attachments. skip names texts e does not show alike.
func CheckWords(t *testing.T, e driver.TextEngine, font driver.Font, skip ...string) {
	const words = "one two three four five six seven eight\n\nnine ten eleven twelve\nthirteen"
	big := driver.TextStyle{Font: font, LetterSpacing: 1}
	big.Font.Size = font.Size * 1.5
	for name, text := range map[string]driver.AttributedText{
		"plain":              {Text: words},
		"trailing":           {Text: words + "\n"},
		"center":             {Text: words, Style: driver.TextStyle{Align: driver.TextAlignCenter}},
		"end":                {Text: words, Style: driver.TextStyle{Align: driver.TextAlignEnd}},
		"justify":            {Text: words, Style: driver.TextStyle{Align: driver.TextAlignJustify}},
		"indent":             {Text: words, Style: driver.TextStyle{Indent: 20}},
		"line height":        {Text: words, Style: driver.TextStyle{LineHeight: 31}},
		"spacing":            {Text: words, Style: driver.TextStyle{LetterSpacing: 1.5}},
		"tabs":               {Text: "a\tb cc\tdd ee\tff gg\thh"},
		"tabs at the end":    {Text: "one\n\ta\tb\tc"},
		"tabs cut":           {Text: "one\none\t\ta b c d e f g", MaxLines: 2},
		"limited":            {Text: words, MaxLines: 3},
		"clipped":            {Text: words, MaxLines: 2, Ellipsize: driver.EllipsizeClip},
		"span":               {Text: words, Spans: []driver.TextSpan{{Start: 8, End: 23, Style: big}}},
		"hidden":             {Text: words, Spans: []driver.TextSpan{{Start: 8, End: 23, Style: big, Hidden: true}}},
		"fallback":           {Text: "one 中 two 한 three ไ four न five"},
		"Hebrew":             {Text: "אחת שתיים שלוש ארבע חמש שש שבע שמונה", Style: driver.TextStyle{RTL: true}},
		"Hebrew and English": {Text: "one אחת שתיים two 12 שלוש, three (ארבע) four", Style: driver.TextStyle{RTL: true}},
		"English and Hebrew": {Text: "one אחת שתיים two 12 שלוש, three (ארבע) four"},
		"attachment": {Text: "one two \uFFFC three four five", Attachments: []driver.TextAttachment{
			{Offset: 8, Size: driver.Size{Width: 20, Height: 40}}}},
	} {
		t.Run(name, func(t *testing.T) {
			if slices.Contains(skip, name) {
				t.Skip("the engine shows it otherwise")
			}
			widths := []driver.Points{9}
			if strings.HasPrefix(name, "tabs ") {
				// The last paragraph is one line, whole or cut.
				for width := driver.Points(7.5); width < 13; width += 0.25 {
					widths = append(widths, width)
				}
			}
			for i := range 4 * len(widths) {
				scale := []driver.Points{0.8, 1, 1.25, 2}[i%4]
				text := text
				text.Spans = slices.Clone(text.Spans)
				text.Style.Font, text.Style.Color = font, 0x000000ff
				text.Style.Font.Size *= scale
				for i := range text.Spans {
					text.Spans[i].Style.Font.Size *= scale
				}
				width := font.Size * scale * widths[i/4]
				lay := func(b driver.LineBreak) (driver.Size, []driver.TextLine, []driver.Bounds) {
					text := text
					text.Style.LineBreak = b
					p := e.Prepare(&text)
					defer p.Release()
					size := p.Measure(width)
					l := p.Layout(driver.Size{Width: width, Height: size.Height})
					defer l.Release()
					var boxes []driver.Bounds
					if h, ok := l.(driver.TextHitTester); ok {
						boxes = h.RangeRects(0, driver.UTF16Len(text.Text), nil)
					}
					return size, l.(lineLayout).TextLines(), boxes
				}
				near := func(a, b driver.Points) bool { return math.Abs(float64(a-b)) < 0.6 }
				same := func(a, b driver.Bounds) bool {
					return near(a.Origin.X, b.Origin.X) && near(a.Origin.Y, b.Origin.Y) && near(a.Size.Width, b.Size.Width) && near(a.Size.Height, b.Size.Height)
				}
				wantSize, wantLines, wantBoxes := lay(0)
				size, lines, boxes := lay(driver.LineBreakSpaces)
				// DirectWrite's own width counts the space its widest line hangs, larger in a larger span.
				space := measure(e, driver.AttributedText{Text: "0 0", Style: text.Style}, driver.Auto).Width - measure(e, driver.AttributedText{Text: "00", Style: text.Style}, driver.Auto).Width
				if size.Width > wantSize.Width+0.6 || size.Width < wantSize.Width-3*space-0.6 || !near(size.Height, wantSize.Height) {
					t.Errorf("%.1f times: measured %v, by itself %v", scale, size, wantSize)
				}
				if !slices.EqualFunc(lines, wantLines, func(a, b driver.TextLine) bool {
					return a.Start == b.Start && a.End == b.End && same(a.Bounds, b.Bounds)
				}) {
					t.Errorf("%.1f times: lines\n%+v, by itself\n%+v", scale, lines, wantLines)
				}
				if !slices.EqualFunc(boxes, wantBoxes, same) {
					t.Errorf("%.1f times: boxes\n%v, by itself\n%v", scale, boxes, wantBoxes)
				}
			}
		})
	}
}

// CheckColumns lays texts with tabs, and one with an indent, out in columns of many widths, at several sizes: a tab ends where the line puts it, so every line is held to what its text takes on a line of its own. None is wider than the column, unless it is one word or character, and none ends before the next fits.
func CheckColumns(t *testing.T, e driver.TextEngine, font driver.Font, skip ...string) {
	for name, text := range map[string]string{
		"at the start":           "\taa bb\n\t\tcc dd ee",
		"in the middle":          "a\tb cc\tdd ee\tff gg\thh",
		"at a wrap":              "aaaa\tbbbb\tcccc\tdddd",
		"beside a hanging space": "aaa \tbbb\t ccc \t ddd\t\teee ",
		"after a line's word":    "\ta\tbb\t\tc dd\te ff\t\t\tg\thhh ii\tj",
		"indented":               "aaa i bbb ii cccc i dd i eeeee",
		"digits":                 "00\t000 0\t0000\t00 00\t000",
	} {
		t.Run(name, func(t *testing.T) {
			if slices.Contains(skip, name) {
				t.Skip("the engine cannot show it")
			}
			for _, b := range []driver.LineBreak{driver.LineBreakSpaces, driver.LineBreakAnywhere} {
				for _, scale := range []driver.Points{0.8, 1, 1.25} {
					style := driver.TextStyle{Font: font, Color: 0x000000ff, LineBreak: b}
					style.Font.Size *= scale
					wide := func(s string) driver.Points {
						return measure(e, driver.AttributedText{Text: s, Style: style}, driver.Auto).Width
					}
					em := wide("0")
					laid := driver.AttributedText{Text: text, Style: style}
					if name == "indented" {
						laid.Style.Indent = 2 * em
					}
					for width := 4 * em; width < 26*em; width += em * 0.7 {
						checkColumn(t, e, laid, width, wide)
					}
				}
			}
		})
	}
}

func checkColumn(t *testing.T, e driver.TextEngine, text driver.AttributedText, width driver.Points, wide func(string) driver.Points) {
	t.Helper()
	p := e.Prepare(&text)
	defer p.Release()
	l := p.Layout(driver.Size{Width: width, Height: p.Measure(width).Height})
	defer l.Release()
	lines := l.(lineLayout).TextLines()
	units := driver.LineUnits(text.Style.LineBreak, text.Text)
	for _, line := range lines {
		start, end := line.Start, min(line.End, len(text.Text))
		column := width
		if start == 0 {
			column -= text.Style.Indent
		}
		content := strings.TrimRight(text.Text[start:end], " \t\n")
		in := 0
		var next string
		for _, u := range units {
			if u[0] < start+len(content) && start < u[1] {
				in++
			}
			if u[0] >= end && next == "" && !strings.Contains(text.Text[start:u[0]], "\n") {
				next = text.Text[start:u[1]]
			}
		}
		if w := wide(content); in > 1 && w > column+0.6 {
			t.Errorf("line break %d, %.1f points in %.2f: line %q is %.2f wide", text.Style.LineBreak, text.Style.Font.Size, column, content, w)
		}
		if next != "" {
			if w := wide(next); w < column-0.6 {
				t.Errorf("line break %d, %.1f points in %.2f: line %q ends before %q, which is %.2f wide", text.Style.LineBreak, text.Style.Font.Size, column, content, next, w)
			}
		}
	}
}

// checkJustified holds e to stretch the lines of a justified text to its column, if it does those that break automatically, and to end them where it does.
func checkJustified(t *testing.T, e driver.TextEngine, font driver.Font) {
	style := driver.TextStyle{Font: font, Color: 0x000000ff, Align: driver.TextAlignJustify}
	width := measure(e, driver.AttributedText{Text: "000 000", Style: style}, driver.Auto).Width + 6
	for _, b := range []driver.LineBreak{0, driver.LineBreakSpaces, driver.LineBreakAnywhere} {
		style.LineBreak = b
		text := driver.AttributedText{Text: "000 000 000 000 00", Style: style}
		p := e.Prepare(&text)
		l := p.Layout(driver.Size{Width: width, Height: p.Measure(width).Height})
		h, ok := l.(driver.TextHitTester)
		if !ok {
			t.Skip("the engine has no character boxes")
		}
		var right driver.Points
		for _, r := range h.RangeRects(4, 7, nil) {
			right = r.Origin.X + r.Size.Width
		}
		l.Release()
		p.Release()
		if right < width-1.5 || right > width+1 {
			if b == 0 {
				t.Logf("the first line reaches %.2f of %.2f points", right, width)
				t.Skip("the engine does not justify")
			}
			t.Errorf("line break %d: the first line reaches %.2f of %.2f points", b, right, width)
		}
	}
}

func ascii(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r > '~' })
}
