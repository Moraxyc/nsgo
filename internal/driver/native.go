package driver

// NativeConfig is what ItemNative sends: the component's name and the
// props that changed since the last item, nil for one removed. The first
// item of a view carries all of them.
type NativeConfig struct {
	Component string
	Props     map[string]any
	// Bindings, when Bind is set, replace the props animated nodes drive,
	// which the platform's Animator hands the component on the frames
	// they change.
	Bind     bool
	Bindings []NativeBinding
}

// TabBadge is the mark on a native tab. Text takes precedence over Dot.
type TabBadge struct {
	Dot  bool   `json:"dot,omitempty"`
	Text string `json:"text,omitempty"`
}

// TabBadges is the tab bar's independently updated badge prop. Language is the app's language, for the platform's badge announcements.
type TabBadges struct {
	Items    []TabBadge
	Language string
}

// NativeBinding binds a component's prop Name to animated node Node;
// Color says the node outputs a color.
type NativeBinding struct {
	Name  string
	Node  uint32
	Color bool
}

// AnimatedPropSetter is implemented by a component that takes its
// animated props as numbers and colors, on the main thread on the frames
// they change; without it SetProp receives them, a number as a float64
// and a color as a Color.
type AnimatedPropSetter interface {
	SetAnimatedNumber(name string, v float64)
	SetAnimatedColor(name string, c Color)
}

// SetAnimatedProp hands component c an animated prop's value, as
// ChangedNatives reports it.
func SetAnimatedProp(c NativeComponent, b NativeBinding, num float64, col Color) {
	if c == nil {
		return
	}
	if s, ok := c.(AnimatedPropSetter); ok {
		if b.Color {
			s.SetAnimatedColor(b.Name, col)
		} else {
			s.SetAnimatedNumber(b.Name, num)
		}
		return
	}
	if b.Color {
		c.SetProp(b.Name, col)
	} else {
		c.SetProp(b.Name, num)
	}
}

// NativeComponents are the components an app registers with its
// platform, by name.
type NativeComponents map[string]NativeFactory

// NativeFactory makes a component's view for one Native element, on the
// platform's main thread; nil leaves the box empty.
type NativeFactory func(cx *NativeContext) NativeComponent

// NativeComponent is one Native element's platform view. Its methods run
// on the main thread.
type NativeComponent interface {
	// View is the view that fills the box: an NSView or UIView pointer as
	// a uintptr on Apple platforms, a child HWND on Windows, a GtkWidget
	// pointer on Linux, a DOM element (syscall/js.Value) on the web, the
	// name of a View class the runtime builds by reflection on Android, or
	// a TerminalRenderer on the terminal backend (nsgotui; the component
	// itself may also implement TerminalRenderer directly and return nil).
	View() any
	// SetProp sets a prop; nil removes it.
	SetProp(name string, value any)
	// Command runs a command Ref.Command sent.
	Command(name string, args any)
	// Close releases the component when its element goes.
	Close()
}

// NativeFocusDirection is how the keyboard focus came to a native component's
// view (NativeFocuser.Focus).
type NativeFocusDirection uint8

const (
	// NativeFocusProgrammatic is focus Ref.Focus or a press gave.
	NativeFocusProgrammatic NativeFocusDirection = iota
	// NativeFocusForward is Tab's: the component focuses its first control.
	NativeFocusForward
	// NativeFocusBackward is Shift+Tab's: the component focuses its last control.
	NativeFocusBackward
)

// String returns "programmatic", "forward" or "backward".
func (d NativeFocusDirection) String() string {
	switch d {
	case NativeFocusForward:
		return "forward"
	case NativeFocusBackward:
		return "backward"
	}
	return "programmatic"
}

// NativeFocuser is implemented by a component whose own controls take the
// keyboard focus. Its element is a Tab stop only when it is Focusable.
// Focus runs on the main thread when the keyboard focus lands on the
// component's view, from direction; it reports whether the component
// moved the platform's focus into a view of its own, which keeps the
// element focused until the focus leaves them all. Blur runs when the
// focus has left the component's view and the views in it, or the element
// goes. Without it the component's view keeps the focus. A component
// whose own controls take Tab hands the focus on with
// NativeContext.FocusNext and FocusPrevious from its first and last.
type NativeFocuser interface {
	Focus(direction NativeFocusDirection) bool
	Blur()
}

// NativeContext is how a component talks back to its element. Its
// methods may be called from any goroutine.
type NativeContext struct {
	emit func(name string, data any)
	size func(Size)
	// beside moves the focus to the stop after, or with backward before, the component's view; nil where the platform has no keyboard focus for components.
	beside func(backward bool)
}

// SetNativeFocusBeside gives c what moves the keyboard focus past its
// component (NativeContext.FocusNext and FocusPrevious), on platforms
// where components take part in the keyboard focus. fn runs on any
// goroutine.
func SetNativeFocusBeside(c *NativeContext, fn func(backward bool)) { c.beside = fn }

// FocusNext moves the keyboard focus to the stop after the component's
// view, as Tab from it does: for a component whose own controls take Tab,
// once its last control passes it on. It does nothing on platforms where
// components take no keyboard focus.
func (c *NativeContext) FocusNext() {
	if c.beside != nil {
		c.beside(false)
	}
}

// FocusPrevious moves the keyboard focus to the stop before the
// component's view, as Shift+Tab from it does, once its first control
// passes it back.
func (c *NativeContext) FocusPrevious() {
	if c.beside != nil {
		c.beside(true)
	}
}

// NewNativeContext returns the context a platform hands a factory: emit
// reports an event, size the size the component asks for.
func NewNativeContext(emit func(name string, data any), size func(Size)) *NativeContext {
	return &NativeContext{emit: emit, size: size}
}

// Emit sends an event to the element's OnEvent.
func (c *NativeContext) Emit(name string, data any) { c.emit(name, data) }

// SetSize asks for a size: the element measures to it where its style
// leaves a dimension open, as an image does to its natural size. A
// dimension of 0 asks for the other alone.
func (c *NativeContext) SetSize(s Size) { c.size(s) }

// AndroidViewProp is one setter call on a component's view: set<Name>(Value),
// Name's first letter upper-cased.
type AndroidViewProp struct {
	Name  string
	Value any
}

// AndroidPropMapper is implemented by an Android component that chooses the
// setter calls a prop makes, in order; without it each prop calls its own
// setter with its value.
type AndroidPropMapper interface {
	ViewProps(name string, value any) []AndroidViewProp
}

// AndroidEventMapper is implemented by an Android component that receives the
// listener callbacks of its view itself, to emit what it likes; without
// it each callback is emitted as is.
type AndroidEventMapper interface {
	ViewEvent(name string, args []any)
}

// TerminalCell is one cell drawn by a terminal native component
// (TerminalRenderer). Text is one grapheme; empty or " " leaves a blank cell.
// Foreground and Background are RGBA colors; 0 keeps the terminal's default.
type TerminalCell struct {
	Text       string
	Foreground Color
	Background Color
	Bold       bool
	Italic     bool
	Underline  bool
	Strike     bool
	Reverse    bool
	Dim        bool
}

// TerminalGrid is the cell area a terminal native component draws into
// (0..Width()-1 by 0..Height()-1, clipped to its view and ancestors).
type TerminalGrid struct {
	width, height int
	set           func(x, y int, cell TerminalCell)
	write         func(x, y int, text string, style TerminalCell) int
}

// NewTerminalGrid returns a TerminalGrid of width by height cells backed by
// set and write.
func NewTerminalGrid(width, height int, set func(x, y int, cell TerminalCell), write func(x, y int, text string, style TerminalCell) int) *TerminalGrid {
	return &TerminalGrid{width: max(width, 0), height: max(height, 0), set: set, write: write}
}

// Width returns the component's width in terminal cells.
func (g *TerminalGrid) Width() int { return g.width }

// Height returns the component's height in terminal cells.
func (g *TerminalGrid) Height() int { return g.height }

// Set draws cell at (x, y) within the component's cell area.
func (g *TerminalGrid) Set(x, y int, cell TerminalCell) {
	if g == nil || g.set == nil || x < 0 || y < 0 || x >= g.width || y >= g.height {
		return
	}
	g.set(x, y, cell)
}

// Write draws text starting at (x, y) using style's colors and attributes
// (ignoring style.Text), advancing by each grapheme's cell width, and returns
// the column after the last drawn grapheme.
func (g *TerminalGrid) Write(x, y int, text string, style TerminalCell) int {
	if g == nil || g.write == nil || y < 0 || y >= g.height {
		return x
	}
	return g.write(x, y, text, style)
}

// TerminalRenderer is implemented by a NativeComponent (or returned by
// NativeComponent.View) on the terminal backend (nsgotui) to draw cells into
// its assigned area on each frame.
type TerminalRenderer interface {
	Render(g *TerminalGrid)
}

// TabBarComponent is the native component iOS and Android register for core.TabBar: the system's tab bar. Its props are "items", a list of {"title", "icon", "drawing"} maps, where "drawing" is an optional *Drawing of the tab's SVG that iOS and Android show when "icon" names no SF Symbol or drawable, "selectedIndex", "edge" ("bottom", "leading" or "trailing"), "labelVisibility" ("visible" or "hidden"), and "tint", the selected tab's Color as a number (0: the system's); it emits "change" with the index the user chose.
const TabBarComponent = "nsgo/tab-bar"

// SplitViewComponent is the native component iOS registers for base.SplitView: a UISplitViewController whose columns are the views its props "sidebar", "content" (0 for two columns) and "detail" name (NodeIDs, from core's *Ref props), each laid out where the split's last "layout" event put it. Its other props are "visibility" ("all", "doubleColumn" or "detailOnly"), "revision", a number bumped to show "visibility" again over what the user showed, "compact", whether the split collapses into one navigation stack, "showSidebarLabel" and "hideSidebarLabel", what its sidebar button says, and "sidebarWidth" and "contentWidth", each nil or []float64{min, ideal, max} with 0 for an unset bound. It emits "layout" with a map of "sidebar", "content" and "detail" to []float64{x, y, width, height} in the view's points, "visibility" with the name of what the user or the system showed, and "compactColumn" with the index of the column the user went back to in the collapsed split (0 the sidebar).
const SplitViewComponent = "nsgo/split-view"

// SwitchComponent is the native component macOS and iOS register for
// core.SystemSwitch: NSSwitch or UISwitch. Its props are "checked",
// "disabled" and "size" ("small" or "large", which only macOS has); it
// emits "change" with the value the user chose.
const SwitchComponent = "nsgo/switch"

// ButtonComponent is the native component iOS registers for core.SystemButton: a UIButton. Its props are "title", "icon" (a MenuIcon), "variant" ("glass", "prominent" or "plain"), "tint" and, for a prominent one, "onTint" (Colors), "size" ("small" or "large"), "disabled", "busy", "popUp", "alignStart" and "fontScale", whose change has it measured again; ItemViewMenu gives it its menu. It emits "press".
const ButtonComponent = "nsgo/button"

// SegmentedComponent is the native component iOS registers for core.SystemSegmented: a UISegmentedControl. Its props are "items" ([]SegmentItem), "selectedIndex" (negative for none), "disabled" and "fontScale", as ButtonComponent's; it emits "change" with the index the user chose, an int.
const SegmentedComponent = "nsgo/segmented"

// SegmentItem is a choice of a SegmentedComponent: its Title, or without one its Icon.
type SegmentItem struct {
	Title    string
	Icon     MenuIcon
	Disabled bool
}

// ProgressComponent is the native component iOS registers for core.SystemProgress: a UIProgressView. Its props are "value", from 0 to 1, and "tint", a Color.
const ProgressComponent = "nsgo/progress"

// SpinnerComponent is the native component iOS registers for core.SystemSpinner: a UIActivityIndicatorView. Its props are "size" ("large", else the regular one) and "tint", a Color, the system's gray when 0.
const SpinnerComponent = "nsgo/spinner"

// IsSystemControl reports whether component is one of the platform's own controls the backends register for core's System elements, which say themselves whether they are disabled ("disabled") and take a press of their own.
func IsSystemControl(component string) bool {
	switch component {
	case SwitchComponent, ButtonComponent, SegmentedComponent, ProgressComponent, SpinnerComponent:
		return true
	}
	return false
}

// CameraPreviewComponent is the native component macOS registers for core.CameraPreview: an AVCaptureVideoPreviewLayer of a running AVCaptureSession, filling the view. Its props are "device", a CameraDevice's ID ("" for the system's default camera), "mirrored", a bool, and "resizeMode", "cover", "contain" or "stretch". It asks for the camera permission when it first shows and emits "error" with a CameraPreviewError when it shows nothing.
const CameraPreviewComponent = "nsgo/camera-preview"

// CameraDevice is a video capture device CameraPreviewComponent can show: ID is the platform's stable identifier (AVCaptureDevice's uniqueID on macOS) and Name what the system calls it.
type CameraDevice struct {
	ID   string
	Name string
}

// CameraPreviewError is what CameraPreviewComponent emits as "error": Reason is "denied" when the user or the app's Info.plist did not allow the camera, "not-found" when the device asked for, or any camera, is not connected, and "failed" when the capture session could not start; Message is the platform's words.
type CameraPreviewError struct {
	Reason  string
	Message string
}
