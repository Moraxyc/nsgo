package cldr

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestFormatDate compares FormatDate with what ICU writes through Intl
// (testdata/golden.html, run in Chrome), in the Gregorian calendar, UTC.
func TestFormatDate(t *testing.T) {
	data, err := os.ReadFile("testdata/dates.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Locale, Options, Want string
		Time                  int64
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	styles := map[string]Style{"short": ShortStyle, "medium": MediumStyle, "long": LongStyle, "full": FullStyle}
	failed := 0
	for _, c := range cases {
		var o DateOptions
		for kv := range strings.SplitSeq(c.Options, ",") {
			k, v, _ := strings.Cut(kv, "=")
			switch k {
			case "date":
				o.Date = styles[v]
			case "time":
				o.Time = styles[v]
			case "skeleton":
				o.Skeleton = v
			}
		}
		if known(c.Locale, o) {
			continue
		}
		got := FormatDate(c.Locale, time.UnixMilli(c.Time).UTC(), o)
		if got != c.Want {
			failed++
			if failed <= 60 {
				t.Errorf("%s %s %s: got %q, want %q (%s)", c.Locale, time.UnixMilli(c.Time).UTC().Format(time.DateTime), c.Options, got, c.Want, Pattern(c.Locale, o))
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d cases differ", failed, len(cases))
	}
}

// known reports the cases where Chrome differs from CLDR 48 on purpose
// or by its data: Thai's skeletons of times are "HH:mm น." in CLDR 48,
// "HH:mm" in Chrome's older data, and V8 writes Traditional Chinese's
// skeletons of times with AM and PM (下午7:45) where CLDR's patterns have
// flexible day periods (晚上7:45), as its time styles keep.
func known(locale string, o DateOptions) bool {
	hour := strings.ContainsAny(o.Skeleton, "jhH")
	switch locale {
	case "th":
		return hour
	case "zh-Hant", "zh-TW":
		return hour && !strings.Contains(o.Skeleton, "H")
	}
	return false
}

// TestFormatDateHourCycle compares times in a -u-hc- other than the
// locale's own with what ICU writes through Intl (Node 22).
func TestFormatDateHourCycle(t *testing.T) {
	at := time.UnixMilli(1767618429000).UTC()
	midnight := time.Date(2026, 1, 5, 0, 7, 9, 0, time.UTC)
	short := DateOptions{Time: ShortStyle}
	for _, c := range []struct {
		locale string
		tm     time.Time
		o      DateOptions
		want   string
	}{
		{"zh-CN-u-hc-h12", at, short, "下午1:07"},
		{"zh-CN-u-hc-h11", at, short, "下午1:07"},
		{"zh-CN-u-hc-h11", midnight, short, "上午0:07"},
		{"zh-CN-u-hc-h12", midnight, short, "上午12:07"},
		{"zh-CN-u-hc-h12", at, DateOptions{Time: MediumStyle}, "下午1:07:09"},
		{"zh-CN-u-hc-h12", at, DateOptions{Date: FullStyle, Time: ShortStyle}, "2026年1月5日星期一 下午1:07"},
		{"zh-CN-u-hc-h12", at, DateOptions{Skeleton: "ms"}, "07:09"},
		{"zh-CN-u-hc-h12", at, DateOptions{Skeleton: "H"}, "下午1时"},
		{"ja-u-hc-h12", at, short, "午後1:07"},
		{"ja-u-hc-h12", at, DateOptions{Time: FullStyle}, "午後1:07:09 GMT"},
		{"fr-CA-u-hc-h12", at, DateOptions{Time: MediumStyle}, "1 h 07 min 09 s p.m."},
		{"fr-CA-u-hc-h12", at, DateOptions{Time: LongStyle}, "1 h 07 min 09 s p.m. UTC"},
		{"th-u-hc-h12", at, DateOptions{Time: FullStyle}, "1:07:09 PM GMT"},
		{"de-u-hc-h12", at, short, "1:07 PM"},
		{"fr-u-hc-h12", at, short, "1:07 PM"},
		{"hu-u-hc-h12", at, short, "du. 1:07"},
		{"ko-u-hc-h23", at, short, "13:07"},
		{"ko-u-hc-h23", at, DateOptions{Date: FullStyle, Time: MediumStyle}, "2026년 1월 5일 월요일 13:07:09"},
		{"en-u-hc-h23", at, short, "13:07"},
		{"en-u-hc-h24", midnight, short, "24:07"},
	} {
		if got := FormatDate(c.locale, c.tm, c.o); got != c.want {
			t.Errorf("FormatDate(%q, %+v) = %q, want %q", c.locale, c.o, got, c.want)
		}
	}
}

func TestParsePatternEscapedQuotes(t *testing.T) {
	for _, c := range []struct {
		pattern string
		want    []item
	}{
		{
			pattern: "'d''avril' 'a''b''c'",
			want:    []item{{text: "d'avril a'b'c"}},
		},
		{
			pattern: "''",
			want:    []item{{text: "'"}},
		},
		{
			pattern: "d 'd''avril' y",
			want:    []item{{letter: 'd', n: 1}, {text: " d'avril "}, {letter: 'y', n: 1}},
		},
		{
			pattern: "y''M",
			want:    []item{{letter: 'y', n: 1}, {text: "'"}, {letter: 'M', n: 1}},
		},
	} {
		got := parsePattern(c.pattern)
		if !slices.Equal(got, c.want) {
			t.Errorf("parsePattern(%q) = %+v, want %+v", c.pattern, got, c.want)
		}
	}

	// quote and parsePattern round-trip any literal string verbatim.
	for _, lit := range []string{"d'avril", "a'b'c", "'", "''", "'a'", "'a", "a'", " ' ", "de", " "} {
		q := quote(lit)
		items := parsePattern(q)
		if len(items) != 1 || items[0].letter != 0 || items[0].text != lit {
			t.Errorf("parsePattern(quote(%q) = %q) = %+v, want literal %q", lit, q, items, lit)
		}
	}

	// cycled preserves escaped apostrophes inside quoted literals.
	gotCycled := cycled(dataAt(find("fr-FR")), "d 'd''avril' h:mm a", "fr-FR-u-hc-h23")
	wantItems := []item{
		{letter: 'd', n: 1},
		{text: " d'avril "},
		{letter: 'H', n: 2},
		{text: ":"},
		{letter: 'm', n: 2},
	}
	if got := parsePattern(gotCycled); !slices.Equal(got, wantItems) {
		t.Errorf("parsePattern(cycled = %q) = %+v, want %+v", gotCycled, got, wantItems)
	}
}

func TestYearFields(t *testing.T) {
	formatPattern := func(locale, pat string, tm time.Time) string {
		f := &formatter{data: dataAt(find(locale)), items: parsePattern(pat)}
		return f.format(tm)
	}

	// Year-of-era ('y') maps nonpositive Go years to 1-based BC years before padding or 2-digit truncation.
	for _, c := range []struct {
		locale  string
		year    int
		pattern string
		want    string
	}{
		{"en", 2026, "y G", "2026 AD"},
		{"en", 2026, "yy G", "26 AD"},
		{"en", 2026, "yyyy G", "2026 AD"},
		{"en", 1, "y G", "1 AD"},
		{"en", 1, "yy G", "01 AD"},
		{"en", 1, "yyyy G", "0001 AD"},
		{"en", 0, "y G", "1 BC"},
		{"en", 0, "yy G", "01 BC"},
		{"en", 0, "yyyy G", "0001 BC"},
		{"en", -1, "y G", "2 BC"},
		{"en", -1, "yy G", "02 BC"},
		{"en", -1, "yyyy G", "0002 BC"},
		{"en", -43, "yy G", "44 BC"},
		{"en", -99, "yy G", "00 BC"},
		{"en", -100, "yy G", "01 BC"},
		{"ar-EG", 1, "yyyy G", "٠٠٠١ م"},
		{"ar-EG", 0, "yyyy G", "٠٠٠١ ق.م"},
		{"ar-EG", -1, "yyyy G", "٠٠٠٢ ق.م"},
		// Extended year ('u') keeps signed astronomical years, pads after '-', and never truncates at uu.
		{"en", 2026, "u", "2026"},
		{"en", 2026, "uu", "2026"},
		{"en", 2026, "uuuu", "2026"},
		{"en", 1, "u", "1"},
		{"en", 1, "uu", "01"},
		{"en", 1, "uuuu", "0001"},
		{"en", 0, "u", "0"},
		{"en", 0, "uu", "00"},
		{"en", 0, "uuuu", "0000"},
		{"en", -1, "u", "-1"},
		{"en", -1, "uu", "-01"},
		{"en", -1, "uuuu", "-0001"},
		{"ar-EG", -1, "uuuu", "-٠٠٠١"},
		// Week-numbering year ('Y') places '-' before zero padding on negative years.
		{"en", -1, "Y", "-1"},
		{"en", -1, "YY", "-01"},
		{"en", -1, "YYYY", "-0001"},
	} {
		tm := time.Date(c.year, 6, 15, 12, 0, 0, 0, time.UTC)
		if got := formatPattern(c.locale, c.pattern, tm); got != c.want {
			t.Errorf("%s pattern %q for year %d = %q, want %q", c.locale, c.pattern, c.year, got, c.want)
		}
	}
}
