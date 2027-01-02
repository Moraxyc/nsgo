package driver

import "sync/atomic"

// WidgetTest is the test backend for the widget package's process-wide
// services. Its type parameters keep widget's values out of the driver.
type WidgetTest[Entry, Option, Activity, Content, Options, Dismissal any] struct {
	// Update publishes a kind's timeline, for the widgets the user configured as config, or for every widget of the kind when config is empty.
	Update     func(kind string, config map[string]string, entries []Entry) error
	SetOptions func(kind, parameter string, options []Option) error
	Available  func() bool
	Placements func() ([]WidgetPlacement, error)

	StartActivity     func(Activity, Content, Options) error
	UpdateActivity    func(Activity, Content, *ActivityAlert) error
	EndActivity       func(Activity, *Content, Dismissal) error
	Activities        func() []Activity
	ActivitiesEnabled func() bool
}

// WidgetPlacement is a widget the user placed and the option IDs they picked by parameter, as the platforms list them in JSON.
type WidgetPlacement struct {
	Kind          string            `json:"kind"`
	Configuration map[string]string `json:"configuration"`
}

// ActivityAlert is the alert that accompanies a Live Activity update.
type ActivityAlert struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

var widgetTest atomic.Pointer[any]

// ConnectWidgetTest installs host until the returned function disconnects it.
// The second result is false while a test already owns the widget services.
func ConnectWidgetTest[E, P, A, C, O, D any](host *WidgetTest[E, P, A, C, O, D]) (func(), bool) {
	var value any = host
	if !widgetTest.CompareAndSwap(nil, &value) {
		return nil, false
	}
	return func() { widgetTest.CompareAndSwap(&value, nil) }, true
}

// CurrentWidgetTest is the test backend for these widget types, or nil.
func CurrentWidgetTest[E, P, A, C, O, D any]() *WidgetTest[E, P, A, C, O, D] {
	if value := widgetTest.Load(); value != nil {
		return (*value).(*WidgetTest[E, P, A, C, O, D])
	}
	return nil
}
