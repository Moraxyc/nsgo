package apk

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Widget declares one kind of Android App Widget. Localized names and
// descriptions share the app's string table; "" is the default language.
type Widget struct {
	Kind                string
	Names, Descriptions map[string]string
	Families            []string
	// Parameters are what the user picks for each widget of the kind, in the runtime's WidgetConfigure, from the options the app writes.
	Parameters []WidgetParameter
}

// WidgetParameter is a parameter of a kind of widgets, with its title by language, "" the default.
type WidgetParameter struct {
	Name   string            `json:"name"`
	Titles map[string]string `json:"title"`
}

const (
	widgetComponentPrefix = "dev.oneo.nsgo.widgets.K"
	// widgetConfigure is the runtime's activity configuring widgets whose kind has parameters.
	widgetConfigure = "dev.oneo.nsgo.WidgetConfigure"
)

// widgetActions are the broadcasts each provider hears: the launcher's updates, and what changes its timeline's current entry.
var widgetActions = []string{"android.appwidget.action.APPWIDGET_UPDATE", "android.intent.action.BOOT_COMPLETED", "android.intent.action.MY_PACKAGE_REPLACED", "android.intent.action.TIME_SET", "android.intent.action.TIMEZONE_CHANGED", "android.intent.action.LOCALE_CHANGED"}

func widgetComponent(kind string) string {
	sum := sha256.Sum256([]byte(kind))
	return widgetComponentPrefix + hex.EncodeToString(sum[:16])
}

func widgetResourceName(index int) string { return fmt.Sprintf("nsgo_widget_%d", index) }

func (m Manifest) widgetXMLResources() []xmlResource {
	var out []xmlResource
	for i, w := range m.Widgets {
		name := widgetResourceName(i)
		out = append(out, xmlResource{name, "res/xml/" + name + ".xml", func() *node { return widgetProviderInfo(m, w, i) }})
	}
	return out
}

func layoutResourceID(m Manifest) uint32 {
	id := xmlResourceID(m)
	if len(m.xmlResources()) > 0 {
		id += 1 << 16
	}
	return id
}

func widgetProviderInfo(m Manifest, w Widget, index int) *node {
	n := &node{name: xml.Name{Local: "appwidget-provider"}}
	for _, attr := range widgetProviderAttrs(w, fmt.Sprintf("@0x%08x", layoutResourceID(m)), fmt.Sprintf("@0x%08x", nameResourceID(m.Icon != nil)+uint32(index*2+2)), false) {
		setAttr(n, androidNS, attr[0], attr[1])
	}
	return n
}

// widgetProviderAttrs is w's provider's metadata, given its layout and description: an APK's compiled values, or the source values aapt2 compiles from a library.
func widgetProviderAttrs(w Widget, layout, description string, source bool) [][2]string {
	resize, category, features := "3", "1", "1"
	if source {
		resize, category, features = "horizontal|vertical", "home_screen", "reconfigurable"
	}
	columns, rows := widgetCells(w.Families)
	// 70n-30 dp for n cells, in Android's sizing guidance.
	dp := func(cells int) string { return strconv.Itoa(70*cells-30) + "dp" }
	attrs := [][2]string{
		{"minWidth", dp(columns)}, {"minHeight", dp(rows)}, {"updatePeriodMillis", "1800000"},
		{"initialLayout", layout}, {"resizeMode", resize},
		{"widgetCategory", category}, {"targetCellWidth", strconv.Itoa(columns)}, {"targetCellHeight", strconv.Itoa(rows)},
		{"description", description},
	}
	if len(w.Parameters) > 0 {
		// reconfigurable: from Android 12, the launcher opens the activity again for a placed widget.
		attrs = append(attrs, [2]string{"configure", widgetConfigure}, [2]string{"widgetFeatures", features})
	}
	return attrs
}

// widgetCells is the cells a widget of families takes at least, and as
// it is placed: those of its smallest home screen family, which the
// runtime draws from 240dp in width for medium and in both for large
// (WidgetFamilies.java), so that the launcher offers no size the kind
// draws no family for. extra_large takes large's, which a phone can fit.
func widgetCells(families []string) (columns, rows int) {
	switch {
	case slices.Contains(families, "small"):
		return 2, 2
	case slices.Contains(families, "medium"):
		return 4, 2
	case slices.Contains(families, "large"), slices.Contains(families, "extra_large"):
		return 4, 4
	}
	return 2, 2
}

func (m Manifest) layoutResources() []xmlResource {
	if len(m.Widgets) == 0 {
		return nil
	}
	out := []xmlResource{{"nsgo_widget", "res/layout/nsgo_widget.xml", widgetLayout}}
	for _, t := range widgetTimers() {
		out = append(out, xmlResource{t.name, "res/layout/" + t.name + ".xml", t.layout})
	}
	return out
}

// widgetTimer is the font of a native timer. RemoteViews can set a Chronometer's size and color but not its typeface, so each font is a layout of its own.
type widgetTimer struct {
	name, family string
	weight       int
	italic       bool
}

// widgetTimers are the timers of every design, weight and italics a widget's style has, by the names the runtime finds them by (WidgetFont.java).
func widgetTimers() []widgetTimer {
	var out []widgetTimer
	for _, design := range [][2]string{{"", "sans-serif"}, {"_rounded", "sans-serif-rounded"}, {"_serif", "serif"}, {"_monospaced", "monospace"}} {
		for weight := 100; weight <= 900; weight += 100 {
			name := "nsgo_widget_timer" + design[0]
			if weight != 400 {
				name += "_" + strconv.Itoa(weight)
			}
			out = append(out, widgetTimer{name, design[1], weight, false}, widgetTimer{name + "_italic", design[1], weight, true})
		}
	}
	return out
}

// The same layout draws the complete bitmap and transparent link overlays.
// Framework IDs avoid a separate app ID resource type.
func widgetLayout() *node {
	root := &node{name: xml.Name{Local: "FrameLayout"}}
	image := &node{name: xml.Name{Local: "ImageView"}}
	for _, n := range []*node{root, image} {
		setAttr(n, androidNS, "layout_width", "-1")
		setAttr(n, androidNS, "layout_height", "-1")
	}
	setAttr(root, androidNS, "id", "@0x01020002")  // android.R.id.content
	setAttr(image, androidNS, "id", "@0x01020006") // android.R.id.icon
	setAttr(image, androidNS, "scaleType", "1")    // FIT_XY
	overlay := &node{name: xml.Name{Local: "FrameLayout"}}
	setAttr(overlay, androidNS, "id", "@0x01020004") // android.R.id.empty
	setAttr(overlay, androidNS, "layout_width", "-1")
	setAttr(overlay, androidNS, "layout_height", "-1")
	root.kids = []*node{image, overlay}
	return root
}

// layout holds the timer in a container whose gravity aligns it, as a launcher before Android 12 cannot set a TextView's.
func (t widgetTimer) layout() *node {
	root := &node{name: xml.Name{Local: "LinearLayout"}}
	setAttr(root, androidNS, "id", "@0x01020002") // android.R.id.content
	setAttr(root, androidNS, "layout_width", "-1")
	setAttr(root, androidNS, "layout_height", "-1")
	timer := &node{name: xml.Name{Local: "Chronometer"}}
	setAttr(timer, androidNS, "id", "@0x01020014") // android.R.id.text1
	setAttr(timer, androidNS, "layout_width", "-2")
	setAttr(timer, androidNS, "layout_height", "-2")
	setAttr(timer, androidNS, "includeFontPadding", "false")
	setAttr(timer, androidNS, "fontFamily", t.family)
	setAttr(timer, androidNS, "textFontWeight", strconv.Itoa(t.weight))
	if t.italic {
		setAttr(timer, androidNS, "textStyle", "2")
	}
	root.kids = []*node{timer}
	return root
}

func addWidgets(app *node, m Manifest) error {
	if len(m.Widgets) == 0 {
		return nil
	}
	setAttr(app, androidNS, "appComponentFactory", "dev.oneo.nsgo.NsgoComponents")
	first := xmlResourceID(m)
	if m.networkPolicy() {
		first++
	}
	if m.Game {
		first++
	}
	for i, w := range m.Widgets {
		receiver := &node{name: xml.Name{Local: "receiver"}}
		setAttr(receiver, androidNS, "name", widgetComponent(w.Kind))
		setAttr(receiver, androidNS, "exported", "false")
		setAttr(receiver, androidNS, "label", fmt.Sprintf("@0x%08x", nameResourceID(m.Icon != nil)+uint32(i*2+1)))
		filter := &node{name: xml.Name{Local: "intent-filter"}}
		for _, action := range widgetActions {
			a := &node{name: xml.Name{Local: "action"}}
			setAttr(a, androidNS, "name", action)
			filter.kids = append(filter.kids, a)
		}
		receiver.kids = append(receiver.kids, filter)
		metas := []widgetMeta{
			{"android.appwidget.provider", fmt.Sprintf("@0x%08x", first+uint32(i)), true},
			{"dev.oneo.nsgo.widget.kind", w.Kind, false},
			{"dev.oneo.nsgo.widget.description", fmt.Sprintf("@0x%08x", nameResourceID(m.Icon != nil)+uint32(i*2+2)), true},
			{"dev.oneo.nsgo.widget.families", strings.Join(w.Families, ","), false},
		}
		if len(w.Parameters) > 0 {
			params, err := json.Marshal(w.Parameters)
			if err != nil {
				return err
			}
			metas = append(metas, widgetMeta{"dev.oneo.nsgo.widget.parameters", string(params), false})
		}
		for _, meta := range metas {
			n := &node{name: xml.Name{Local: "meta-data"}}
			setAttr(n, androidNS, "name", meta.name)
			key := "value"
			if meta.resource {
				key = "resource"
			}
			setAttr(n, androidNS, key, meta.value)
			receiver.kids = append(receiver.kids, n)
		}
		app.kids = append(app.kids, receiver)
	}
	if slices.ContainsFunc(m.Widgets, func(w Widget) bool { return len(w.Parameters) > 0 }) {
		// The launcher starts the configuration activity of another app, so it is exported, and its filter names the launcher's action.
		activity := &node{name: xml.Name{Local: "activity"}}
		setAttr(activity, androidNS, "name", widgetConfigure)
		setAttr(activity, androidNS, "exported", "true")
		setAttr(activity, androidNS, "excludeFromRecents", "true")
		filter := &node{name: xml.Name{Local: "intent-filter"}}
		action := &node{name: xml.Name{Local: "action"}}
		setAttr(action, androidNS, "name", "android.appwidget.action.APPWIDGET_CONFIGURE")
		filter.kids = []*node{action}
		activity.kids = []*node{filter}
		app.kids = append(app.kids, activity)
	}
	return nil
}

type widgetMeta struct {
	name, value string
	resource    bool
}

type stringResource struct {
	name   string
	values map[string]string
}

func (m Manifest) stringResources() []stringResource {
	names := m.Names
	if len(names) == 0 && (len(m.Widgets) > 0 || len(m.Shortcuts) > 0) {
		names = map[string]string{"": m.Label}
	}
	if len(names) == 0 {
		return nil
	}
	out := []stringResource{{"app_name", names}}
	out = append(out, widgetStrings(m.Widgets)...)
	return append(out, m.shortcutStrings()...)
}

// widgetStrings are each widget's name, its kind by default, and description, in the order of their resources.
func widgetStrings(widgets []Widget) []stringResource {
	var out []stringResource
	for i, w := range widgets {
		names, descriptions := w.Names, w.Descriptions
		if len(names) == 0 {
			names = map[string]string{"": w.Kind}
		}
		if len(descriptions) == 0 {
			descriptions = map[string]string{"": ""}
		}
		prefix := widgetResourceName(i)
		out = append(out, stringResource{prefix + "_name", names}, stringResource{prefix + "_description", descriptions})
	}
	return out
}

func parseLayoutSize(s string) (uint32, error) {
	n, err := strconv.ParseInt(s, 10, 32)
	return uint32(n), err
}

// parseDP encodes the integral dp dimensions used by provider metadata as an
// Android complex value, with radix 23.0 and unit DIP.
func parseDP(s string) (uint32, error) {
	raw, ok := strings.CutSuffix(s, "dp")
	if !ok {
		return 0, fmt.Errorf("%q is not an integral dp dimension", s)
	}
	n, err := strconv.ParseUint(raw, 10, 23)
	if err != nil {
		return 0, err
	}
	return uint32(n)<<8 | 1, nil
}
