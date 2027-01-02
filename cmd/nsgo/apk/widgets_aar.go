package apk

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// LibraryWidgets is what an AAR carries for its host's Gradle build to merge an app's App Widgets: the same receivers, component names and resources an APK has, as sources the host's aapt2 compiles.
type LibraryWidgets struct {
	// Receivers are the manifest's elements inside <application>.
	Receivers string
	// Resources are res/ files: providers' metadata, layouts and strings.
	Resources []File
	// Classes are a provider class per kind, extending the runtime's AppWidgets, for classes.jar.
	Classes []File
	// Symbols is R.txt, listing Resources.
	Symbols []byte
}

// widgetBaseClass is the runtime's provider each kind's class extends.
const widgetBaseClass = "dev/oneo/nsgo/AppWidgets"

// AARWidgets returns the library form of widgets. A kind keeps the component name its APK gives it, so moving an app between an APK and an embedded host keeps the widgets users placed.
func AARWidgets(widgets []Widget) LibraryWidgets {
	var out LibraryWidgets
	if len(widgets) == 0 {
		return out
	}
	var receivers strings.Builder
	symbols := map[string][]string{"layout": {"nsgo_widget"}}
	for i, w := range widgets {
		name := widgetResourceName(i)
		component := widgetComponent(w.Kind)
		fmt.Fprintf(&receivers, `
        <receiver android:name="%s" android:exported="false" android:label="@string/%s_name">
            <intent-filter>`, component, name)
		for _, action := range widgetActions {
			fmt.Fprintf(&receivers, `
                <action android:name="%s" />`, action)
		}
		fmt.Fprintf(&receivers, `
            </intent-filter>
            <meta-data android:name="android.appwidget.provider" android:resource="@xml/%[1]s" />
            <meta-data android:name="dev.oneo.nsgo.widget.kind" android:value="%[2]s" />
            <meta-data android:name="dev.oneo.nsgo.widget.description" android:resource="@string/%[1]s_description" />
            <meta-data android:name="dev.oneo.nsgo.widget.families" android:value="%[3]s" />`, name, xmlAttrText(w.Kind), xmlAttrText(strings.Join(w.Families, ",")))
		if len(w.Parameters) > 0 {
			params, _ := json.Marshal(w.Parameters)
			fmt.Fprintf(&receivers, `
            <meta-data android:name="dev.oneo.nsgo.widget.parameters" android:value="%s" />`, xmlAttrText(string(params)))
		}
		receivers.WriteString("\n        </receiver>")
		var provider strings.Builder
		provider.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n" + `<appwidget-provider xmlns:android="http://schemas.android.com/apk/res/android"`)
		for _, attr := range widgetProviderAttrs(w, "@layout/nsgo_widget", "@string/"+name+"_description", true) {
			fmt.Fprintf(&provider, "\n    android:%s=\"%s\"", attr[0], attr[1])
		}
		provider.WriteString(" />\n")
		out.Resources = append(out.Resources, File{Name: "res/xml/" + name + ".xml", Data: []byte(provider.String())})
		symbols["xml"] = append(symbols["xml"], name)
		out.Classes = append(out.Classes, File{Name: strings.ReplaceAll(component, ".", "/") + ".class", Data: providerClass(strings.ReplaceAll(component, ".", "/"))})
	}
	if slices.ContainsFunc(widgets, func(w Widget) bool { return len(w.Parameters) > 0 }) {
		fmt.Fprintf(&receivers, `
        <activity android:name="%s" android:exported="true" android:excludeFromRecents="true">
            <intent-filter>
                <action android:name="android.appwidget.action.APPWIDGET_CONFIGURE" />
            </intent-filter>
        </activity>`, widgetConfigure)
	}
	out.Receivers = receivers.String()
	// The runtime finds the layouts by name, which a host's resource shrinker does not see as a use, so a keep file names them.
	out.Resources = append(out.Resources,
		File{Name: "res/layout/nsgo_widget.xml", Data: []byte(widgetLayoutSource)},
		File{Name: "res/raw/nsgo_widgets_keep.xml", Data: []byte(widgetKeepSource)})
	for _, t := range widgetTimers() {
		out.Resources = append(out.Resources, File{Name: "res/layout/" + t.name + ".xml", Data: []byte(t.layoutSource())})
		symbols["layout"] = append(symbols["layout"], t.name)
	}
	symbols["raw"] = []string{"nsgo_widgets_keep"}
	// Strings go in values/ and a b+ qualified directory per language, as aapt2 names the configurations an APK's table holds.
	files := map[string]*strings.Builder{}
	for _, res := range widgetStrings(widgets) {
		symbols["string"] = append(symbols["string"], res.name)
		for lang, value := range res.values {
			dir := "values"
			if lang != "" {
				if localeConfig(lang) == nil {
					continue
				}
				dir += "-b+" + strings.ReplaceAll(lang, "-", "+")
			}
			b := files[dir]
			if b == nil {
				b = &strings.Builder{}
				files[dir] = b
			}
			fmt.Fprintf(b, "    <string name=\"%s\" formatted=\"false\">%s</string>\n", res.name, stringResourceText(value))
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(files)) {
		data := `<?xml version="1.0" encoding="utf-8"?>` + "\n<resources>\n" + files[dir].String() + "</resources>\n"
		out.Resources = append(out.Resources, File{Name: "res/" + dir + "/nsgo_widgets.xml", Data: []byte(data)})
	}
	// R.txt's IDs are placeholders: the host's build numbers the merged resources itself.
	var r strings.Builder
	for typ, kind := range []string{"layout", "raw", "string", "xml"} {
		for entry, name := range symbols[kind] {
			fmt.Fprintf(&r, "int %s %s 0x7f%02x%04x\n", kind, name, typ+1, entry)
		}
	}
	out.Symbols = []byte(r.String())
	return out
}

// The source form of widgetLayout, and the shrinker's keep file for it and the timers'.
const (
	widgetKeepSource = `<?xml version="1.0" encoding="utf-8"?>
<resources xmlns:tools="http://schemas.android.com/tools"
    tools:keep="@layout/nsgo_widget,@layout/nsgo_widget_timer*" />
`
	widgetLayoutSource = `<?xml version="1.0" encoding="utf-8"?>
<FrameLayout xmlns:android="http://schemas.android.com/apk/res/android"
    android:id="@android:id/content"
    android:layout_width="match_parent"
    android:layout_height="match_parent">
    <ImageView
        android:id="@android:id/icon"
        android:layout_width="match_parent"
        android:layout_height="match_parent"
        android:scaleType="fitXY" />
    <FrameLayout
        android:id="@android:id/empty"
        android:layout_width="match_parent"
        android:layout_height="match_parent" />
</FrameLayout>
`
)

// layoutSource is the source form of layout.
func (t widgetTimer) layoutSource() string {
	style := ""
	if t.italic {
		style = "\n        android:textStyle=\"italic\""
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<LinearLayout xmlns:android="http://schemas.android.com/apk/res/android"
    android:id="@android:id/content"
    android:layout_width="match_parent"
    android:layout_height="match_parent">
    <Chronometer
        android:id="@android:id/text1"
        android:layout_width="wrap_content"
        android:layout_height="wrap_content"
        android:includeFontPadding="false"
        android:fontFamily="%s"
        android:textFontWeight="%d"%s />
</LinearLayout>
`, t.family, t.weight, style)
}

var xmlAttr = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

func xmlAttrText(s string) string { return xmlAttr.Replace(s) }

// stringResourceText escapes a value as aapt2 reads a string resource's source: its own escapes for quotes, backslashes, newlines and a leading @ or ?, then XML's.
func stringResourceText(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "'", `\'`, "\n", `\n`, "\t", `\t`).Replace(s)
	if strings.HasPrefix(s, "@") || strings.HasPrefix(s, "?") {
		s = `\` + s
	}
	s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	// Quoting keeps leading, trailing and repeated spaces, which aapt2 otherwise collapses.
	return `"` + s + `"`
}

// providerClass is a Java class file, version 52, of
//
//	public final class <name> extends dev.oneo.nsgo.AppWidgets {
//		public <name>() { super(); }
//	}
//
// so a library's manifest names each kind's provider without a component factory, which a host's own (such as AndroidX's) would conflict with. The host's D8 dexes it with the runtime's classes.
func providerClass(name string) []byte {
	var b []byte
	u2 := func(v ...uint16) {
		for _, v := range v {
			b = binary.BigEndian.AppendUint16(b, v)
		}
	}
	utf8 := func(s string) { b = append(b, 1); u2(uint16(len(s))); b = append(b, s...) }
	ref := func(tag byte, v ...uint16) { b = append(b, tag); u2(v...) }
	b = binary.BigEndian.AppendUint32(b, 0xcafebabe)
	// Java 8, whose verifier needs no stack map for a method without branches.
	u2(0, 52)
	u2(10) // the constant pool's entries are 1 to 9
	utf8(name)
	ref(7, 1) // 2: this class
	utf8(widgetBaseClass)
	ref(7, 3) // 4: its superclass
	utf8("<init>")
	utf8("()V")
	ref(12, 5, 6) // 7: <init>()V
	ref(10, 4, 7) // 8: AppWidgets.<init>()V
	utf8("Code")
	const public, final, super = 0x0001, 0x0010, 0x0020
	u2(public|final|super, 2, 4)
	u2(0, 0, 1) // no interfaces or fields; one method
	u2(public, 5, 6, 1, 9)
	code := []byte{0x2a, 0xb7, 0x00, 0x08, 0xb1} // aload_0; invokespecial #8; return
	b = binary.BigEndian.AppendUint32(b, uint32(2+2+4+len(code)+2+2))
	u2(1, 1) // max stack and locals
	b = binary.BigEndian.AppendUint32(b, uint32(len(code)))
	b = append(b, code...)
	u2(0, 0, 0) // no exception table, code attributes or class attributes
	return b
}

// CheckWidgetRuntime reports whether a runtime's classes.jar lets a library's providers extend AppWidgets, which the runtimes before embedded widgets made final.
func CheckWidgetRuntime(jar []byte) error {
	z, err := zip.NewReader(bytes.NewReader(jar), int64(len(jar)))
	if err != nil {
		return err
	}
	f, err := z.Open(widgetBaseClass + ".class")
	if err != nil {
		return errors.New("the runtime has no AppWidgets")
	}
	defer f.Close()
	class, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	at, err := classAccessOffset(class)
	if err != nil {
		return err
	}
	if binary.BigEndian.Uint16(class[at:])&0x0010 != 0 {
		return errors.New("the runtime's AppWidgets is final")
	}
	return nil
}

// CheckWidgetConfigureRuntime reports whether a runtime's classes.jar carries WidgetConfigure for configurable widgets.
func CheckWidgetConfigureRuntime(jar []byte) error {
	z, err := zip.NewReader(bytes.NewReader(jar), int64(len(jar)))
	if err != nil {
		return err
	}
	f, err := z.Open(strings.ReplaceAll(widgetConfigure, ".", "/") + ".class")
	if err != nil {
		return errors.New("the runtime has no WidgetConfigure")
	}
	return f.Close()
}

// classAccessOffset is where a class file's access flags are, after its constant pool.
func classAccessOffset(class []byte) (int, error) {
	errShort := errors.New("truncated class file")
	if len(class) < 10 || binary.BigEndian.Uint32(class) != 0xcafebabe {
		return 0, errors.New("not a class file")
	}
	count := int(binary.BigEndian.Uint16(class[8:]))
	at := 10
	for i := 1; i < count; i++ {
		if at >= len(class) {
			return 0, errShort
		}
		tag := class[at]
		at++
		switch tag {
		case 1: // Utf8
			if at+2 > len(class) {
				return 0, errShort
			}
			at += 2 + int(binary.BigEndian.Uint16(class[at:]))
		case 7, 8, 16, 19, 20: // Class, String, MethodType, Module, Package
			at += 2
		case 15: // MethodHandle
			at += 3
		case 3, 4, 9, 10, 11, 12, 17, 18: // Integer, Float, refs, NameAndType, dynamics
			at += 4
		case 5, 6: // Long, Double take two entries
			at += 8
			i++
		default:
			return 0, fmt.Errorf("constant pool tag %d", tag)
		}
	}
	if at+2 > len(class) {
		return 0, errShort
	}
	return at, nil
}

// AppendJar returns jar with files added after its own entries.
func AppendJar(jar []byte, files []File) ([]byte, error) {
	if len(files) == 0 {
		return jar, nil
	}
	z, err := zip.NewReader(bytes.NewReader(jar), int64(len(jar)))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range z.File {
		if err := w.Copy(f); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		e, err := w.Create(f.Name)
		if err == nil {
			_, err = e.Write(f.Data)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
