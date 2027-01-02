// Package widget shows the app's content in widgets: on the Home Screen
// and the Lock Screen of iPhones and iPads, and on the desktop and in
// Notification Center of Macs (WidgetKit), and in Android App Widgets.
//
// The app lists the kinds of its widgets in nsgo.yaml (widgets), which
// `nsgo build` and `nsgo dev` turn into a macOS/iOS widget extension or
// Android App Widget providers, and gives each kind what to show with Update: a
// timeline of views, which the system shows whether the app runs or not.
//
//	widget.Update("counter", widget.Entry{
//		View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
//			widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
//			widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
//		}},
//	})
//
// A kind whose parameters nsgo.yaml lists lets the user pick, as they add or edit a widget, one of the options the app sets with SetOptions for each, and shows the timeline UpdateConfigured gives that configuration. Placements reports which configurations the user's widgets have.
//
// Apple extensions draw the views with SwiftUI and Android providers with the Java runtime, running none of the app's Go code: a widget shows what the app wrote last, until it writes again, and a tap outside its Buttons opens the app. Update can be called from any goroutine, before nsgo.Run too. Elsewhere than macOS, iOS and Android, and in an app not built with its widgets, it reports why it cannot show them. Like microphone, the package reaches the system directly and stands apart from the engine.
//
// The same extension draws the app's Live Activities on the Lock Screen
// and in the Dynamic Island of iPhones, which Android 16 shows as Live
// Updates: see StartActivity.
package widget

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Family is a size and place a widget shows in.
type Family string

// The families of widgets. Small, Medium and Large show on the Home
// Screen and the Mac's desktop, ExtraLarge on iPads' Home Screen and
// Macs, and Circular, Rectangular and Inline on the Lock Screen. nsgo.yaml
// lists the families each kind comes in.
const (
	Small       Family = "small"
	Medium      Family = "medium"
	Large       Family = "large"
	ExtraLarge  Family = "extra_large"
	Circular    Family = "circular"
	Rectangular Family = "rectangular"
	Inline      Family = "inline"
)

// Entry is what the widgets of a kind show from a date on.
type Entry struct {
	// Date is when the entry shows, until the next one's; the zero time
	// is the time of Update.
	Date time.Time
	// View is what the widgets show, and Families what those of a family
	// show in its place.
	View     View
	Families map[Family]View
	// Background fills the widget behind its view, past the margins the
	// system keeps around the view: a Rectangle of a color, or an Image
	// that covers. FamilyBackgrounds gives each family its own background
	// in place of Background. Without one, the widget has the system's
	// background.
	Background        View
	FamilyBackgrounds map[Family]View
	// URL opens with the app when the widget is tapped; without it, a tap
	// only opens the app.
	URL string
}

// ErrUnsupported is what Update reports where there are no widgets:
// elsewhere than macOS, iOS and Android.
var ErrUnsupported = fmt.Errorf("widget: widgets need macOS, iOS or Android: %w", errors.ErrUnsupported)

// ErrNoWidgets is what Update reports in an app that has no widget
// extension: one run with go run, or built without widgets in nsgo.yaml.
var ErrNoWidgets = errors.New("widget: the app has no widgets: list them in nsgo.yaml and build it with nsgo build or nsgo dev")

var kindPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func checkKind(kind string) error {
	if !kindPattern.MatchString(kind) {
		return fmt.Errorf("widget: %q is not a kind of widget: letters, digits, '.', '_' and '-', up to 64", kind)
	}
	return nil
}

// Update makes the widgets of a kind show a timeline of entries, from the
// one whose date passed last, and asks the system to show it at once. The
// kind is one of nsgo.yaml's widgets. Without entries, the widgets show
// their placeholder: the kind's name and description.
//
// On Apple platforms a foreground app can update as often as it likes, and a background app a few dozen times a day. Android publishes file changes at once and may defer future entries through its inexact alarms. A HarmonyOS card draws only the text of the entry current when Update runs and does not advance to later ones, and it takes any kind, as its host does not know nsgo.yaml's.
//
// A kind with parameters shows this timeline in the widgets whose configuration has none of its own: see UpdateConfigured.
func Update(kind string, entries ...Entry) error {
	return UpdateConfigured(kind, nil, entries...)
}

// Available reports whether the app has widgets that Update can update:
// whether it runs on a platform whose widgets the app built, with them.
func Available() bool {
	if host := testHost(); host != nil && host.Available != nil {
		return host.Available()
	}
	return available()
}

type widgetTest = driver.WidgetTest[Entry, Option, *Activity, ActivityContent, ActivityOptions, Dismissal]

func testHost() *widgetTest {
	return driver.CurrentWidgetTest[Entry, Option, *Activity, ActivityContent, ActivityOptions, Dismissal]()
}
