package apk

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

func TestWidgetProvidersAndResources(t *testing.T) {
	key := testAPKKey(t)
	for _, format := range []struct {
		name, prefix string
		write        func(io.Writer, []byte, Manifest, []File, *Key) error
	}{
		{"apk", "", Write}, {"aab", "base/", WriteBundle},
	} {
		t.Run(format.name, func(t *testing.T) {
			m := Manifest{Package: "dev.nsgo.widgets", Label: "Widgets", VersionCode: 1, LoopbackCleartext: true, Game: true, Names: map[string]string{"": "Widgets"}, Widgets: []Widget{
				{Kind: "counter", Names: map[string]string{"": "Counter", "zh": "计数"}, Descriptions: map[string]string{"": "Count of items"}, Families: []string{"small", "medium"}},
				{Kind: "weather", Names: map[string]string{"": "Weather"}, Parameters: []WidgetParameter{{Name: "city", Titles: map[string]string{"": "City", "zh": "城市"}}}},
			}}
			root, err := appManifest(androidruntime.Manifest, m)
			if err != nil {
				t.Fatal(err)
			}
			app := child(root, "application")
			// Components remain stable when authors reorder or add kinds.
			found := map[string]bool{}
			for _, n := range app.kids {
				if n.name.Local != "receiver" {
					continue
				}
				for _, a := range n.attrs {
					if a.Name.Local == "name" && strings.HasPrefix(a.Value, widgetComponentPrefix) {
						found[a.Value] = true
					}
				}
			}
			if len(found) != 2 || !found[widgetComponent("counter")] || !found[widgetComponent("weather")] {
				t.Fatalf("providers %v", found)
			}
			// The kind with parameters names them for the configuration activity, which the launcher can start.
			var params string
			configures := 0
			pressJob := false
			for _, n := range app.kids {
				switch n.name.Local {
				case "service":
					// Presses of the widgets' buttons run in the background refresh service.
					pressJob = pressJob || attr(n, "name") == BackgroundRefreshService && len(n.kids) == 1 && attr(n.kids[0], "name") == "dev.oneo.nsgo.background.widgets"
				case "receiver":
					for _, k := range n.kids {
						if attr(k, "name") == "dev.oneo.nsgo.widget.parameters" {
							params = attr(k, "value")
						}
					}
				case "activity":
					if attr(n, "name") == widgetConfigure {
						configures++
						if attr(n, "exported") != "true" || len(n.kids) != 1 || attr(n.kids[0].kids[0], "name") != "android.appwidget.action.APPWIDGET_CONFIGURE" {
							t.Errorf("configuration activity %+v", n)
						}
					}
				}
			}
			if !pressJob {
				t.Error("no service runs the presses of the widgets' buttons")
			}
			if params != `[{"name":"city","title":{"":"City","zh":"城市"}}]` || configures != 1 {
				t.Errorf("parameters %q, %d configuration activities", params, configures)
			}
			var out bytes.Buffer
			if err := format.write(&out, androidruntime.Manifest, m, nil, key); err != nil {
				t.Fatal(err)
			}
			archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"res/xml/nsgo_widget_0.xml", "res/xml/nsgo_widget_1.xml", "res/layout/nsgo_widget.xml", "res/layout/nsgo_widget_timer.xml"} {
				r, err := archive.Open(format.prefix + file)
				if err != nil {
					t.Fatal(err)
				}
				data, _ := io.ReadAll(r)
				r.Close()
				if len(data) < 16 {
					t.Fatalf("empty resource %s", file)
				}
			}
			if got := layoutResourceID(m); got != 0x7f030000 {
				t.Fatalf("layout ID %#x, want %#x", got, uint32(0x7f030000))
			}
			for i, res := range m.widgetXMLResources() {
				encoded, err := encodeXML(res.node(), false)
				if err != nil {
					t.Fatal(err)
				}
				n := decodeXML(t, encoded)
				if n.root.value(t, "initialLayout") != layoutResourceID(m) || n.root.value(t, "minWidth") != 110<<8|1 || n.root.value(t, "minHeight") != 110<<8|1 {
					t.Fatalf("provider%d geometry %+v", i, n)
				}
				if configure := attr(res.node(), "configure"); (configure == widgetConfigure) != (i == 1) {
					t.Errorf("provider%d configure = %q", i, configure)
				}
				if i == 1 && n.root.value(t, "widgetFeatures") != 1 {
					t.Errorf("provider%d is not reconfigurable", i)
				}
			}
		})
	}
}

func TestWidgetDimensionAndLayoutValues(t *testing.T) {
	for value, want := range map[string]uint32{"0dp": 1, "158dp": 158<<8 | 1, "2048dp": 2048<<8 | 1} {
		got, err := parseDP(value)
		if err != nil || got != want {
			t.Errorf("parseDP(%s)=%#x,%v, want %#x", value, got, err, want)
		}
	}
	for _, value := range []string{"158px", "-1dp", "1.5dp", "16777216dp"} {
		if _, err := parseDP(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	for _, n := range []int{-1, -2, 0, 120} {
		got, err := parseLayoutSize(fmt.Sprint(n))
		if err != nil || int32(got) != int32(n) {
			t.Errorf("layout %d=%d,%v", n, got, err)
		}
	}
}

func attr(n *node, name string) string {
	for _, a := range n.attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// TestWidgetProviderSizes checks that a provider takes the cells of its
// kind's smallest home screen family, so the launcher offers no size the
// kind draws no family for.
func TestWidgetProviderSizes(t *testing.T) {
	for _, c := range []struct {
		families      []string
		width, height string
		columns, rows string
	}{
		{[]string{"small", "medium"}, "110dp", "110dp", "2", "2"},
		{[]string{"large", "medium"}, "250dp", "110dp", "4", "2"},
		{[]string{"large"}, "250dp", "250dp", "4", "4"},
		{[]string{"extra_large"}, "250dp", "250dp", "4", "4"},
		{[]string{"circular"}, "110dp", "110dp", "2", "2"},
	} {
		got := map[string]string{}
		for _, attr := range widgetProviderAttrs(Widget{Kind: "k", Families: c.families}, "@layout/l", "@string/d", true) {
			got[attr[0]] = attr[1]
		}
		if got["minWidth"] != c.width || got["minHeight"] != c.height || got["targetCellWidth"] != c.columns || got["targetCellHeight"] != c.rows {
			t.Errorf("%v: %v, want %s×%s in %s×%s cells", c.families, got, c.width, c.height, c.columns, c.rows)
		}
	}
}

// TestWidgetTimerFonts checks that a native timer has a layout of each design, weight and italics, as RemoteViews cannot set a typeface, in an APK and in a library alike, that leaves its alignment to the container: a launcher before Android 12 rejects a widget that sets a TextView's gravity.
func TestWidgetTimerFonts(t *testing.T) {
	sources := map[string]string{}
	for _, f := range AARWidgets([]Widget{{Kind: "timer"}}).Resources {
		sources[f.Name] = string(f.Data)
	}
	fonts := map[string]string{}
	for _, res := range (Manifest{Widgets: []Widget{{Kind: "timer"}}}).layoutResources() {
		root := res.node()
		if encoded, err := encodeXML(root, false); err != nil || len(encoded) == 0 {
			t.Fatalf("%s: %v", res.name, err)
		}
		if res.name == "nsgo_widget" {
			continue
		}
		timer := root.kids[0]
		if root.name.Local != "LinearLayout" || timer.name.Local != "Chronometer" || attr(timer, "layout_width") != "-2" {
			t.Errorf("%s: its container cannot align it: %+v", res.name, root)
		}
		font := attr(timer, "fontFamily") + " " + attr(timer, "textFontWeight") + " " + attr(timer, "textStyle")
		if other := fonts[font]; other != "" {
			t.Errorf("%s and %s are both %s", res.name, other, font)
		}
		fonts[font] = res.name
		source := sources[res.file]
		for _, want := range []string{`<LinearLayout `, `android:layout_width="wrap_content"`, `android:fontFamily="` + attr(timer, "fontFamily") + `"`, `android:textFontWeight="` + attr(timer, "textFontWeight") + `"`} {
			if !strings.Contains(source, want) {
				t.Errorf("the library's %s lacks %s:\n%s", res.file, want, source)
			}
		}
		if italic := strings.Contains(source, `android:textStyle="italic"`); italic != (attr(timer, "textStyle") == "2") {
			t.Errorf("the library's %s: italic %v", res.file, italic)
		}
	}
	for font, name := range map[string]string{
		"sans-serif 400 ": "nsgo_widget_timer", "sans-serif 600 ": "nsgo_widget_timer_600", "sans-serif 400 2": "nsgo_widget_timer_italic",
		"serif 700 2": "nsgo_widget_timer_serif_700_italic", "monospace 400 ": "nsgo_widget_timer_monospaced", "sans-serif-rounded 900 ": "nsgo_widget_timer_rounded_900",
	} {
		if fonts[font] != name {
			t.Errorf("font %s is %q, want %s", font, fonts[font], name)
		}
	}
	if len(fonts) != 4*9*2 {
		t.Errorf("%d fonts", len(fonts))
	}
}
