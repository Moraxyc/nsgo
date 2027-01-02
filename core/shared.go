package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// The values apps share with the platforms. core/driver, the platform
// protocol, defines them; core aliases them so apps import core alone.

type (
	// DisplayInfo describes a display reported by Env.Display and Env.Displays.
	DisplayInfo = driver.DisplayInfo
	// CameraDevice is a camera Env.Cameras lists and CameraPreview.Device names by its ID.
	CameraDevice = driver.CameraDevice
	// CameraPreviewError is what CameraPreview's component emits as "error", which a test reports with nsgotest's App.Emit and the preview turns into the error OnError receives.
	CameraPreviewError = driver.CameraPreviewError
	// CanvasBackend names the 2D graphics API the platform plays canvases into, which Env.CanvasBackend reports.
	CanvasBackend = driver.CanvasBackend
	// FrontmostAppInfo is the application in front on the desktop, which Scope.FrontmostApp returns: the core's part of desktop.FrontmostAppInfo.
	FrontmostAppInfo = driver.FrontmostAppInfo
	// AndroidEventMapper is implemented by an Android component that
	// receives the listener callbacks of its view itself.
	AndroidEventMapper = driver.AndroidEventMapper
	// AndroidPropMapper is implemented by an Android component that chooses
	// the setter calls a prop makes, in order.
	AndroidPropMapper = driver.AndroidPropMapper
	// AndroidViewProp is one setter call on a component's view:
	// set<Name>(Value), Name's first letter upper-cased.
	AndroidViewProp = driver.AndroidViewProp
	// AccessibilityAction is an action assistive technology offers on an
	// element; OnAccessibilityAction receives its Name.
	AccessibilityAction = driver.AccessibilityAction
	// AccessibilityValue is a range's or a textual element's value
	// (accessibilityValue).
	AccessibilityValue = driver.AccessibilityValue
	// AccessibilityPosition is where a view is among the rows or items
	// around it, rendered or not (View.AccessibilityPosition).
	AccessibilityPosition = driver.AccessibilityPosition
	// Accessible says whether a view is one element for assistive technology.
	Accessible = driver.Accessible
	// AlertAction is one button of an alert.
	AlertAction = driver.AlertAction
	// AlertConfig is a native alert: a title, a message and its buttons.
	// When Actions is empty, Scope.ShowAlert supplies one localized dismissal
	// button in the app's language (from desktop/locales), makes the alert
	// cancelable, and calls done with -1 when that button is pressed or the
	// alert is dismissed.
	AlertConfig = driver.AlertConfig
	// AlertInput is the text field of an alert (AlertConfig.Input), whose
	// Value Scope.ShowAlert sets to the text the user left in it before it
	// calls done.
	AlertInput = driver.AlertInput
	// AlertRole says what an alert's button does.
	AlertRole = driver.AlertRole
	// Animation is a description of how values move: Timing, Spring and Decay
	// move one value, and Sequence, Parallel, Stagger, Delay and Loop compose
	// them. Set KeepTime to keep its timing under reduced motion.
	Animation = driver.Animation
	// AnimationKind is what an Animation does.
	AnimationKind = driver.AnimationKind
	// AutoCapitalize is a field's automatic capitalization; sentences are the
	// default.
	AutoCapitalize = driver.AutoCapitalize
	// AutoComplete says what a field holds, for the system's autofill and
	// suggestions: React Native's autoComplete, which iOS maps to its
	// textContentType.
	AutoComplete = driver.AutoComplete
	// AudioSession is what a video's sound does to the rest of the
	// device's audio while it plays.
	AudioSession = driver.AudioSession
	// AnimatedPropSetter is implemented by a native component that takes
	// its animated props as numbers and colors.
	AnimatedPropSetter = driver.AnimatedPropSetter
	// Bounds is a rectangle: its origin relative to the parent's and its size.
	Bounds = driver.Bounds
	// Color is an sRGB color packed as 0xRRGGBBAA, the wire form of mount
	// items.
	Color = driver.Color
	// Cursor is the pointer's look over a view (cursor).
	Cursor = driver.Cursor
	// CustomCursor describes an image-based pointer cursor on desktops and the web (Style.CursorImage).
	CustomCursor = driver.CustomCursor
	// Curve is an easing curve: CSS's cubic Bézier from (0,0) to (1,1) through
	// two control points.
	Curve = driver.Curve
	// DecayConfig slows a value from Velocity (units per second; the value's
	// current velocity when 0) by Deceleration per millisecond (0.998 when 0).
	DecayConfig = driver.DecayConfig
	// AtlasSprite is a recorded source rectangle, transform and multiply color.
	AtlasSprite = driver.AtlasSprite
	// AtlasSprites is the sprite list recorded by a DrawAtlas operation.
	AtlasSprites = driver.AtlasSprites
	// AtlasTransform is a 2×3 affine transform for one DrawAtlas sprite.
	AtlasTransform = driver.AtlasTransform
	// DrawKind is a drawing operation.
	DrawKind = driver.DrawKind
	// DrawOp is one operation; Kind says which fields it uses.
	DrawOp = driver.DrawOp
	// ShaderPaint is a compiled program with its uniforms and images, which
	// Drawing.DrawShader and Drawing.SetShader shade with
	// (ShaderProgram.Paint).
	ShaderPaint = driver.ShaderPaint
	// Drawing is a recording of 2D drawing operations, modeled on the web's
	// CanvasRenderingContext2D: a current path, fill and stroke settings, and a
	// transform, saved and restored as a stack.
	Drawing = driver.Drawing
	// CanvasVertex is a corner of a triangle drawn by Drawing.DrawVertices.
	CanvasVertex = driver.CanvasVertex
	// EaseMode applies a curve as is, mirrored, or both halves.
	EaseMode = driver.EaseMode
	// Easing is how a timing animation or an interpolation segment progresses:
	// a cubic Bézier, or one of React Native's curves.
	Easing = driver.Easing
	// EasingKind is an easing's shape.
	EasingKind = driver.EasingKind
	// StepPosition is where a steps easing jumps, as CSS's step positions.
	StepPosition = driver.StepPosition
	// EdgeColors is a color for each side of a box.
	EdgeColors = driver.EdgeColors
	// Edges holds a length per side.
	Edges = driver.Edges
	// EllipsizeMode is where a text cut by its line limit loses the rest.
	EllipsizeMode = driver.EllipsizeMode
	// Environment is what the platform reports about where the app runs.
	Environment = driver.Environment
	// Extrapolate is what an interpolation does outside its input range; 0
	// clamps.
	Extrapolate = driver.Extrapolate
	// Font is what a text engine needs to pick a font.
	Font = driver.Font
	// FontWeight is a CSS font weight from 100 to 900; 0 is unset.
	FontWeight = driver.FontWeight
	// HeaderSystemItem is a button iOS draws in a navigation bar in
	// UIKit's own look, its symbol or label.
	HeaderSystemItem = driver.HeaderSystemItem
	// FontVariant is a set of OpenType features, as CSS's
	// font-variant-caps and font-variant-numeric set them; the values
	// combine.
	FontVariant = driver.FontVariant
	// GesturePhase is where a gesture is in its course.
	GesturePhase = driver.GesturePhase
	// CanvasGradient is a linear, radial or conic color gradient that a
	// Drawing fills and strokes with.
	CanvasGradient = driver.CanvasGradient
	// CanvasNode is a named part of a drawing, which assistive technology
	// and tests see as a child of the canvas.
	CanvasNode = driver.CanvasNode
	// CanvasAction is a bitmask of assistive-technology actions a CanvasNode offers.
	CanvasAction = driver.CanvasAction
	// CheckedState is the tri-state checked state of a checkable CanvasNode.
	CheckedState = driver.CheckedState
	// ExpandedState is whether an expandable CanvasNode is collapsed or expanded.
	ExpandedState = driver.ExpandedState
	// CompositeOp is how drawing mixes with what a canvas holds, as the
	// web's globalCompositeOperation.
	CompositeOp = driver.CompositeOp
	// CompositionClause is a part of a Composition that the input method
	// styles on its own: the line under it and its colors.
	CompositionClause = driver.CompositionClause
	// CompositionUnderline is the line under a CompositionClause.
	CompositionUnderline = driver.CompositionUnderline
	// DrawArg is an argument of a DrawOp that Drawing.Bind binds to an
	// animated node.
	DrawArg = driver.DrawArg
	// DrawSlot binds an argument of a drawing's operation to an animated
	// node.
	DrawSlot = driver.DrawSlot
	// AnimatedArg is an animated node a drawing binds an argument to.
	AnimatedArg = driver.AnimatedArg
	// FillRule is how a fill or a clip decides what is inside a path.
	FillRule = driver.FillRule
	// LineDash is the lengths of a stroke's dashes and gaps in turn.
	LineDash = driver.LineDash
	// Path is a path to fill, stroke or clip with, as the web's Path2D.
	Path = driver.Path
	// PathSegment is a piece of a path, as Path.Segments reads it.
	PathSegment = driver.PathSegment
	// PathSegmentKind is what a PathSegment draws.
	PathSegmentKind = driver.PathSegmentKind
	// Paint is what Fill and Stroke paint with: a color, nothing or the
	// text color. The zero Paint is unset, so the property inherits.
	Paint = driver.Paint
	// PaintStyle is the SVG paint properties a canvas view inherits.
	PaintStyle = driver.PaintStyle
	// ViewPaint is an op of a drawing whose value is its view's paint.
	ViewPaint = driver.ViewPaint
	// ViewPaintKind is the paint property a ViewPaint takes.
	ViewPaintKind = driver.ViewPaintKind
	// Caret is a caret position in a text: a UTF-16 offset and the side it
	// is on.
	Caret = driver.Caret
	// Affinity says which line a caret offset is on where one offset is two
	// places on screen: the end of a wrapped line and the start of the
	// next.
	Affinity = driver.Affinity
	// TextBaseline is the line of a canvas text that the point it is drawn
	// at sits on.
	TextBaseline = driver.TextBaseline
	// TextRendering is how a canvas text places its glyphs.
	TextRendering = driver.TextRendering
	// TextMetrics are a text's measurements in a font.
	TextMetrics = driver.TextMetrics
	// GradientSpread is how a CanvasGradient paints beyond offsets 0 and 1.
	GradientSpread = driver.GradientSpread
	// GradientStop is a color at an offset of a Gradient.
	GradientStop = driver.GradientStop
	// Idiom is the kind of device, which decides how components present.
	Idiom = driver.Idiom
	// Pointer is the precision of the primary pointing device, matching CSS's pointer media feature: Env.Pointer.
	Pointer = driver.Pointer
	// PointerKind is the kind of pointing device behind an event.
	PointerKind = driver.PointerKind
	// PointerState is what a pointing device reports beside where it is:
	// its kind, how hard it presses, a pen's tilt, eraser end and barrel
	// button, as the DOM's PointerEvent does.
	PointerState = driver.PointerState
	// PointerSample is one sample a platform merged into a later move
	// (Touch.Coalesced, MouseEvent.Coalesced).
	PointerSample = driver.PointerSample
	// Lifecycle is whether the app is in use: Env.Lifecycle.
	Lifecycle = driver.Lifecycle
	// ThermalState is the thermal pressure the system reports.
	ThermalState = driver.ThermalState
	// LowPowerMode is the system's energy-saving setting.
	LowPowerMode = driver.LowPowerMode
	// MemoryPressure is the severity of a system memory pressure event (Scope.OnMemoryPressure).
	MemoryPressure = driver.MemoryPressure
	// Battery is the device's charge and charging state: Env.Battery.
	Battery = driver.Battery
	// BatteryState says whether the device draws power from its battery.
	BatteryState = driver.BatteryState
	// DynamicColors is the system's color scheme taken from the wallpaper, in both appearances: Env.DynamicColors.
	DynamicColors = driver.DynamicColors
	// ColorScheme is Material 3's color roles in one appearance, as DynamicColors holds them.
	ColorScheme = driver.ColorScheme
	// Geometry is how a fold or hinge divides a surface: Env.Geometry.
	Geometry = driver.Geometry
	// Region is a part of a surface an app can lay out in.
	Region = driver.Region
	// Obstruction is a fold or a hinge on a surface.
	Obstruction = driver.Obstruction
	// HingeState is how far a fold or hinge is open.
	HingeState = driver.HingeState
	// VerticalBarEdge is the edge where the system places a vertical bar: Env.VerticalBarEdge.
	VerticalBarEdge = driver.VerticalBarEdge
	// LocaleSettings are the user's regional preferences:
	// Env.LocaleSettings.
	LocaleSettings = driver.LocaleSettings
	// ImageScales is a set of ImageScaleValues: the variants an image asset
	// ships in.
	ImageScales = driver.ImageScales
	// CompressedFormat identifies the block-compressed layout of a CompressedImage.
	CompressedFormat = driver.CompressedFormat
	// CompressedLevel holds one mipmap level of a CompressedImage.
	CompressedLevel = driver.CompressedLevel
	// CompressedImage holds a GPU block-compressed 2D texture (BC1/BC3/BC4/BC5/BC6H/BC7, ETC2, EAC, or ASTC 4x4) for ImageSource.Compressed.
	CompressedImage = driver.CompressedImage
	// ImageSource is where an image comes from: a URI (https, file path, file:, data:), optional HTTP request Headers for remote URIs, bytes, such as a file embedded with go:embed (including KTX2), a GPU block-compressed texture (Compressed), pixels the app draws (Pixels and Version), or a retained offscreen canvas drawing (Offscreen).
	ImageSource = driver.ImageSource
	// OffscreenCanvas is a recorded 2D drawing snapshot attached to an ImageSource by OffscreenImage.Source.
	OffscreenCanvas = driver.OffscreenCanvas
	// ImageSampling selects the filter used when scaling raster images.
	ImageSampling = driver.ImageSampling
	// ImageColorSpace selects the color space of an image source's pixels or a canvas image draw.
	ImageColorSpace = driver.ImageColorSpace
	// Interpolation maps a node through piecewise-linear ranges.
	Interpolation = driver.Interpolation
	// KeyboardAppearance is the look of iOS's keyboard; the default follows the
	// app's appearance.
	KeyboardAppearance = driver.KeyboardAppearance
	// KeyboardDismissMode is whether dragging a scroll view dismisses the
	// software keyboard.
	KeyboardDismissMode = driver.KeyboardDismissMode
	// KeyboardTaps is what a tap in a scroll view does while the software
	// keyboard shows.
	KeyboardTaps = driver.KeyboardTaps
	// KeyboardType picks a software keyboard.
	KeyboardType = driver.KeyboardType
	// LayoutAnimation animates the frame changes, insertions and removals of one commit in an element on the platform, as React Native's LayoutAnimation does (Ref.AnimateLayout).
	LayoutAnimation = driver.LayoutAnimation
	// LayoutCurve is how a layout change progresses.
	LayoutCurve = driver.LayoutCurve
	// LayoutProperty is what appearing and disappearing views animate.
	LayoutProperty = driver.LayoutProperty
	// LayoutTransition is how one kind of change animates.
	LayoutTransition = driver.LayoutTransition
	// Length is a style's length.
	Length = driver.Length
	// LineBreak is where the lines of a text that wraps may break.
	LineBreak = driver.LineBreak
	// WritingMode sets how a text's lines run and stack.
	WritingMode = driver.WritingMode
	// LineCap ends open strokes.
	LineCap = driver.LineCap
	// LineJoin joins stroke segments.
	LineJoin = driver.LineJoin
	// AccessibilityOrientation is the axis an element runs along for screen
	// readers (aria-orientation), as a slider's track.
	AccessibilityOrientation = driver.AccessibilityOrientation
	// AccessibilityCurrent marks the current item of a set for screen readers (ARIA's aria-current): a pagination's page, a wizard's step.
	AccessibilityCurrent = driver.AccessibilityCurrent
	// LiveRegion says how screen readers announce changes of a view's label and
	// text (accessibilityLiveRegion).
	LiveRegion = driver.LiveRegion
	// MenuIcon is core's part of desktop.MenuIcon, an icon shown beside a native menu item on macOS, Windows, Linux, iOS and Android 10 and later.
	MenuIcon = driver.MenuIcon
	// MenuRole is a standard menu item the platform carries out, labelling it
	// and giving it its usual shortcut when the item has none of its own.
	MenuRole = driver.MenuRole
	// ModalAnimation is how a modal appears.
	ModalAnimation = driver.ModalAnimation
	// ScreenAnimation is how a screen of a stack enters and leaves.
	ScreenAnimation = driver.ScreenAnimation
	// ModalPresentation is how a modal covers the screen on iOS.
	ModalPresentation = driver.ModalPresentation
	// Modifiers are the modifier keys held during an event.
	Modifiers = driver.Modifiers
	// MouseButton is a button of the mouse held in a MouseEvent.
	MouseButton = driver.MouseButton
	// NativeComponent is one Native element's platform view.
	NativeComponent = driver.NativeComponent
	// NativeFocuser is implemented by a component whose own controls take
	// the keyboard focus.
	NativeFocuser = driver.NativeFocuser
	// NativeFocusDirection is how the keyboard focus came to a native
	// component's view.
	NativeFocusDirection = driver.NativeFocusDirection
	// NativeComponents are the components an app registers with its platform,
	// by name.
	NativeComponents = driver.NativeComponents
	// NativeContext is how a component talks back to its element.
	NativeContext = driver.NativeContext
	// NativeFactory makes a component's view for one Native element, on the
	// platform's main thread; nil leaves the box empty.
	NativeFactory = driver.NativeFactory
	// TerminalCell is one cell drawn by a terminal native component
	// (TerminalRenderer).
	TerminalCell = driver.TerminalCell
	// TerminalGrid is the cell area a terminal native component draws into.
	TerminalGrid = driver.TerminalGrid
	// TerminalRenderer is implemented by a NativeComponent (or returned by its
	// View method) on the terminal backend (nsgotui) to draw cells.
	TerminalRenderer = driver.TerminalRenderer
	// NodeID identifies a view of one tree.
	NodeID = driver.NodeID
	// OS names the operating system the app runs on.
	OS = driver.OS
	// ObjectPosition is where an image sits in its view once its ResizeMode has
	// sized it, as CSS's object-position places it.
	ObjectPosition = driver.ObjectPosition
	// Orientation is a set of interface orientations.
	Orientation = driver.Orientation
	// PanActivation decides on the main thread when a drag on a view becomes
	// its pan, so it can share touches with the scroll views around it, as
	// react-native-gesture-handler's offsets do.
	PanActivation = driver.PanActivation
	// WheelActivation restricts which wheel or touchpad scroll gestures a
	// view's OnWheel claims before enclosing scroll views (View.WheelActivation).
	WheelActivation = driver.WheelActivation
	// WheelSource selects which scroll input devices a view's OnWheel considers.
	WheelSource = driver.WheelSource
	// PasteBehavior says whether an input inserts the text the user pastes.
	PasteBehavior = driver.PasteBehavior
	// WebDownload is a download of a web view, which OnDownload follows.
	WebDownload = driver.WebDownload
	// WebDownloadState is how far a WebDownload got.
	WebDownloadState = driver.WebDownloadState
	// WebDownloadRequest describes a download a web view is about to start,
	// before its body is written (WebView.OnDownloadStart).
	WebDownloadRequest = driver.WebDownloadRequest
	// WebInput is input a web view's page takes as the user's own (Ref.SendInput): WebClick, WebText, WebKey, WebMove, WebDown, WebUp or WebWheel, whose Button, Clicks and Modifiers say more.
	WebInput = driver.WebInput
	// WebInputKind is what a WebInput gives.
	WebInputKind = driver.WebInputKind
	// WebInputFeatures are the trusted input an Environment's web views take beyond a primary click, text and a key, which Env.CanSendWebInput checks.
	WebInputFeatures = driver.WebInputFeatures
	// WebSubresources is what a web view's pages may load besides the top-level page (WebView.Subresources): the http, https, ws and wss URLs of Hosts, patterns as Access.WebHosts writes them, and the URLs of Schemes, such as "data" and "blob".
	WebSubresources = driver.WebSubresources
	// WebProxy routes a web view's network traffic through an HTTP, HTTPS or SOCKS5 proxy server (WebView.Proxy), with optional hosts or domain patterns to bypass.
	WebProxy = driver.WebProxy
	// WebSnapshot is what Ref.Snapshot renders of a web view's page.
	WebSnapshot = driver.WebSnapshot
	// WebFind is the text Ref.Find looks for in a web view's page.
	WebFind = driver.WebFind
	// WebFindResult is what Ref.Find found.
	WebFindResult = driver.WebFindResult
	// PasteEvent is what the user pasted into an input, read from the clipboard as they pasted: its HTML when the clipboard holds it, its plain text (empty without any), files with their bytes, such as an image copied in another app, and the file: URLs of local files copied in a file manager, which FileFromURL opens, or DirectoryFromURL for a folder.
	PasteEvent = driver.PasteEvent
	// PastedFile is a file the clipboard held: its name when it has one, its
	// MIME type and its bytes.
	PastedFile = driver.PastedFile
	// Point is a position in points.
	Point = driver.Point
	// PointerEvents says which of a view and its children take touches and the
	// pointer.
	PointerEvents = driver.PointerEvents
	// Points is a length in platform-independent points (iOS points, Android
	// dp, CSS pixels at a zoom of 1).
	Points = driver.Points
	// PositionAxis is an ObjectPosition along one axis: Offset from the start
	// edge (left, top), or from the end edge (right, bottom) when FromEnd.
	PositionAxis = driver.PositionAxis
	// ResizeMode fits an image or a video into its view.
	ResizeMode = driver.ResizeMode
	// ReturnKeyType labels the software keyboard's return key.
	ReturnKeyType = driver.ReturnKeyType
	// Ripple is Android's ripple over a pressed view (AndroidViewProps).
	Ripple = driver.Ripple
	// Role is a view's accessibility role.
	Role = driver.Role
	// SVG is a parsed SVG document: vector shapes that stay sharp at any size.
	SVG = driver.SVG
	// ScrollBehavior is how a scroll view scrolls, as NSH's Scrollable props
	// (React Native's ScrollView props) say: Scroll's Behavior.
	ScrollBehavior = driver.ScrollBehavior
	// FadingEdge sets how far a scroll view's content fades at the start
	// and end of its scroll axis when more content lies past each edge.
	FadingEdge = driver.FadingEdge
	// Selectable says whether the user can select a text.
	Selectable = driver.Selectable
	// SelectionAction is a custom action added to a selection area's native selection menu;
	// OnSelectionAction receives its Name.
	SelectionAction = driver.SelectionAction
	// Size is a width and a height in points.
	Size = driver.Size
	// SnapAlignment is where a snapped item sits in the viewport.
	SnapAlignment = driver.SnapAlignment
	// SpringConfig is a damped spring's: Stiffness 100, Damping 10 and Mass 1
	// when 0.
	SpringConfig = driver.SpringConfig
	// StatusBarStyle is the color of a phone's status bar content.
	StatusBarStyle = driver.StatusBarStyle
	// SubmitBehavior is what Return does in a text field.
	SubmitBehavior = driver.SubmitBehavior
	// TextAlign aligns lines of text.
	TextAlign = driver.TextAlign
	// TextDecoration draws lines on text; the values combine.
	TextDecoration = driver.TextDecoration
	// TextDecorationStyle is how a text's decoration lines are drawn; the zero
	// value is solid.
	TextDecorationStyle = driver.TextDecorationStyle
	// TextEngine shapes, measures and lays out text: a platform's, or
	// ApproxTextEngine's without one. PreparedText is what it shapes from
	// an AttributedText, a TextLayout what it lays out to draw.
	TextEngine     = driver.TextEngine
	PreparedText   = driver.PreparedText
	TextLayout     = driver.TextLayout
	AttributedText = driver.AttributedText
	// TextAttachment is a view inside a text, which FontExtent's font
	// around it places on its line.
	TextAttachment = driver.TextAttachment
	FontExtent     = driver.FontExtent
	// TextShadow is a shadow behind a text's glyphs.
	TextShadow = driver.TextShadow
	// TextStyle is a text's resolved style, TextSpan a byte range of it
	// styled over it, and TextBackground what a span draws behind its
	// characters.
	TextStyle      = driver.TextStyle
	TextSpan       = driver.TextSpan
	TextBackground = driver.TextBackground
	// TextLine is a line of laid-out text, as Text.OnTextLayout reports it.
	TextLine = driver.TextLine
	// TextRange is a selection in a text field, in UTF-16 units as the
	// platforms' text APIs count; Start equals End for a caret.
	TextRange = driver.TextRange
	// TimingConfig is a timing animation's: Duration (500 ms when 0) along
	// Easing, after Delay.
	TimingConfig = driver.TimingConfig
	// TitleBarStyle is whether the system draws the window's title bar.
	TitleBarStyle = driver.TitleBarStyle
	// Touch is one finger of a TouchEvent.
	Touch = driver.Touch
	// Transform moves, scales and rotates a view without changing its layout,
	// around its center: translate, then rotate, then scale.
	Transform = driver.Transform
	// Transition animates a view's look when its style changes: the platform
	// runs it on the main thread, with no work for the engine per frame.
	Transition = driver.Transition
	// TransitionProperty is a set of animatable properties.
	TransitionProperty = driver.TransitionProperty
	// VerticalAlign is where an attachment sits in its line, as CSS's
	// vertical-align places a replaced inline box, against the font of the text
	// around it.
	VerticalAlign = driver.VerticalAlign
	// WebSchemeRequest is a request for a URL of a scheme the app serves (Scope.ServeSchemeRequest).
	WebSchemeRequest = driver.WebSchemeRequest
	// WebSchemeResponse is what a scheme handler answers: its status, headers and body.
	WebSchemeResponse = driver.WebSchemeResponse
	// WebSchemeHandler answers a request for a URL of a scheme the app serves.
	WebSchemeHandler = driver.WebSchemeHandler
	// WebNavigation is a web view's page and history.
	WebNavigation = driver.WebNavigation
	// WebSource is what a web view shows: the page at Src, or HTML, whose relative links resolve against BaseURL, instead when it is set. With neither Src nor HTML it loads about:blank and reports the usual load and navigation events, clearing any previous page.
	WebSource = driver.WebSource
	// WebViewCapabilities describes what WebView storage, navigation, subresource, custom-scheme and proxy boundaries this platform host enforces.
	WebViewCapabilities = driver.WebViewCapabilities
	// WindowCapabilities describes what desktop windows and panels the app opens can do on this platform and session: the core's part of desktop.WindowCapabilities, which apps use.
	WindowCapabilities = driver.WindowCapabilities
	// WindowFrame is where a window moves and how large it becomes, in
	// points from the main screen's top left.
	WindowFrame = driver.WindowFrame
	// WindowLevel is where a window stacks among the others.
	WindowLevel = driver.WindowLevel
	// NativeHandle is a desktop window's identity on its platform: the core's part of desktop.NativeHandle, which apps use.
	NativeHandle = driver.NativeHandle
	// NativeHandleKind names the platform handle a NativeHandle holds: the core's part of desktop.NativeHandleKind, which apps use.
	NativeHandleKind = driver.NativeHandleKind
	// WindowWorkspaces are the workspaces a window shows on.
	WindowWorkspaces = driver.WindowWorkspaces
	// WindowPointerEvents is where a desktop window takes the pointer: the core's part of desktop.WindowPointerEvents, which apps use.
	WindowPointerEvents = driver.WindowPointerEvents
	// WindowConstraints limit a window's size and what the user may do
	// to it.
	WindowConstraints = driver.WindowConstraints
	// WindowControls is how a hidden title bar shows the system's window controls: hidden, or macOS's traffic lights or Windows' and Linux's caption buttons moved.
	WindowControls = driver.WindowControls
	// WindowControlsStyle chooses the appearance of the caption buttons NSGo draws on Windows and Linux.
	WindowControlsStyle = driver.WindowControlsStyle
	// MenuBarMode says when Windows and Linux show the menu bar.
	MenuBarMode = driver.MenuBarMode
	// Appearance is the light or dark appearance an app asks for, or the
	// system's.
	Appearance = driver.Appearance
	// ClipboardImage is an image read from the clipboard: a PNG and its
	// size in pixels.
	ClipboardImage = driver.ClipboardImage
	// ClipboardItem holds the native representations of one clipboard item.
	ClipboardItem = driver.ClipboardItem
	// ClipboardRepresentation holds a native format name and its bytes.
	ClipboardRepresentation = driver.ClipboardRepresentation
	// OSVersion is an operating system's version.
	OSVersion = driver.OSVersion
	// PickFormat says which formats picked images come in.
	PickFormat = driver.PickFormat
	// PickedFile is an image the user picked: its name, type, bytes, size
	// in pixels and modification time.
	PickedFile = driver.PickedFile
	// File is a file the user picked: its name, type, size, modification
	// time and where it is on disk.
	File = driver.File
	// Directory is a folder the user picked, or dropped and DirectoryFromURL opened, read as an fs.FS: its name, and where it is on disk where it has a path. A file's fs.FileInfo.Size is -1 when nobody knows it, as on Android when the file's provider does not say; an empty file's is 0. One picked with PickDirectoriesOptions.Write is Writable, and its Create, Mkdir, Rename and Remove write into it.
	Directory = driver.Directory
	// SharedFile is a file the app hands another app, with OpenFile or
	// Share: its path on disk (or, for Share, its bytes in Data), and the
	// name the other app sees and its type, which Path's name and
	// extension say when empty.
	SharedFile = driver.SharedFile
	// SaveFilter is an entry of the save dialog's type menu (SaveOptions.Filters).
	SaveFilter = driver.SaveFilter
	// WindowPlacement is the side of a screen rectangle where a panel goes.
	WindowPlacement = driver.WindowPlacement
	// WindowDrag marks a view as a handle that moves the desktop window, or
	// keeps a view inside such a handle clickable.
	WindowDrag = driver.WindowDrag
	// WindowMaterial is a translucent material behind a desktop window's
	// content, where the app draws nothing opaque.
	WindowMaterial = driver.WindowMaterial
)

// The kinds of NativeHandle: the core's part of desktop.NativeHandleAppKit and the others, which apps use.
const (
	NativeFocusProgrammatic = driver.NativeFocusProgrammatic
	NativeFocusForward      = driver.NativeFocusForward
	NativeFocusBackward     = driver.NativeFocusBackward
)

const (
	NativeHandleNone   = driver.NativeHandleNone
	NativeHandleAppKit = driver.NativeHandleAppKit
	NativeHandleWin32  = driver.NativeHandleWin32
	NativeHandleX11    = driver.NativeHandleX11
)

const (
	OSMacOS   = driver.OSMacOS
	OSIOS     = driver.OSIOS
	OSAndroid = driver.OSAndroid
	OSWindows = driver.OSWindows
	OSLinux   = driver.OSLinux
	OSWeb     = driver.OSWeb
)

const (
	CanvasBackendCanvas2D     = driver.CanvasBackendCanvas2D
	CanvasBackendCoreGraphics = driver.CanvasBackendCoreGraphics
	CanvasBackendDirect2D     = driver.CanvasBackendDirect2D
	CanvasBackendCairo        = driver.CanvasBackendCairo
	CanvasBackendSkia         = driver.CanvasBackendSkia
	CanvasBackendTerminal     = driver.CanvasBackendTerminal
)

const (
	IdiomPhone   = driver.IdiomPhone
	IdiomTablet  = driver.IdiomTablet
	IdiomDesktop = driver.IdiomDesktop
	IdiomMac     = driver.IdiomMac
	IdiomTV      = driver.IdiomTV
	IdiomWatch   = driver.IdiomWatch
)

const (
	PointerUnspecified = driver.PointerUnspecified
	PointerFine        = driver.PointerFine
	PointerCoarse      = driver.PointerCoarse
	PointerNone        = driver.PointerNone
)

const (
	WebInputClick = driver.WebInputClick
	WebInputText  = driver.WebInputText
	WebInputKey   = driver.WebInputKey
	WebInputMove  = driver.WebInputMove
	WebInputDown  = driver.WebInputDown
	WebInputUp    = driver.WebInputUp
	WebInputWheel = driver.WebInputWheel
)

const (
	WebInputFeatureButtons          = driver.WebInputFeatureButtons
	WebInputFeatureMultiClick       = driver.WebInputFeatureMultiClick
	WebInputFeatureKeyModifiers     = driver.WebInputFeatureKeyModifiers
	WebInputFeaturePointerModifiers = driver.WebInputFeaturePointerModifiers
	WebInputFeatureHover            = driver.WebInputFeatureHover
	WebInputFeatureDrag             = driver.WebInputFeatureDrag
	WebInputFeatureWheel            = driver.WebInputFeatureWheel
	WebInputFeaturesAll             = driver.WebInputFeaturesAll
)

const (
	LifecycleActive     = driver.LifecycleActive
	LifecycleInactive   = driver.LifecycleInactive
	LifecycleBackground = driver.LifecycleBackground

	ThermalUnknown  = driver.ThermalUnknown
	ThermalNominal  = driver.ThermalNominal
	ThermalFair     = driver.ThermalFair
	ThermalSerious  = driver.ThermalSerious
	ThermalCritical = driver.ThermalCritical

	LowPowerUnknown = driver.LowPowerUnknown
	LowPowerOff     = driver.LowPowerOff
	LowPowerOn      = driver.LowPowerOn

	MemoryPressureWarning  = driver.MemoryPressureWarning
	MemoryPressureCritical = driver.MemoryPressureCritical

	BatteryUnknown   = driver.BatteryUnknown
	BatteryUnplugged = driver.BatteryUnplugged
	BatteryCharging  = driver.BatteryCharging
	BatteryFull      = driver.BatteryFull
)

const (
	HingeUnknown  = driver.HingeUnknown
	HingeClosed   = driver.HingeClosed
	HingeHalfOpen = driver.HingeHalfOpen
	HingeOpen     = driver.HingeOpen
)

const (
	VerticalBarUnspecified = driver.VerticalBarUnspecified
	VerticalBarLeading     = driver.VerticalBarLeading
	VerticalBarTrailing    = driver.VerticalBarTrailing
)

const (
	WindowLevelNormal      = driver.WindowLevelNormal
	WindowLevelFloating    = driver.WindowLevelFloating
	WindowLevelDesktop     = driver.WindowLevelDesktop
	WindowLevelScreenSaver = driver.WindowLevelScreenSaver
)

const (
	WindowWorkspacesCurrent = driver.WindowWorkspacesCurrent
	WindowWorkspacesAll     = driver.WindowWorkspacesAll
)

const (
	WindowPointerAuto    = driver.WindowPointerAuto
	WindowPointerNone    = driver.WindowPointerNone
	WindowPointerPainted = driver.WindowPointerPainted
)

const (
	WheelAny      = driver.WheelAny
	WheelNotches  = driver.WheelNotches
	WheelTouchpad = driver.WheelTouchpad
)

const (
	MenuBarShown    = driver.MenuBarShown
	MenuBarAutoHide = driver.MenuBarAutoHide
)

const (
	AppearanceSystem = driver.AppearanceSystem
	AppearanceLight  = driver.AppearanceLight
	AppearanceDark   = driver.AppearanceDark
)

const (
	PickCompatible = driver.PickCompatible
	PickCurrent    = driver.PickCurrent
)

// MaxPicked is the most images PickImages answers with when
// PickOptions.Limit is 0. The other pickers have no limit of their own.
const MaxPicked = driver.MaxPicked

// MaxClipboardImage is the most bytes of a PNG ReadClipboardImage gives.
const MaxClipboardImage = driver.MaxClipboardImage

const (
	SubmitBehaviorDefault       = driver.SubmitBehaviorDefault
	SubmitBehaviorSubmit        = driver.SubmitBehaviorSubmit
	SubmitBehaviorBlurAndSubmit = driver.SubmitBehaviorBlurAndSubmit
	SubmitBehaviorNewline       = driver.SubmitBehaviorNewline
)

const (
	ReturnKeyDefault = driver.ReturnKeyDefault
	ReturnKeyDone    = driver.ReturnKeyDone
	ReturnKeyGo      = driver.ReturnKeyGo
	ReturnKeyNext    = driver.ReturnKeyNext
	ReturnKeySearch  = driver.ReturnKeySearch
	ReturnKeySend    = driver.ReturnKeySend
)

const (
	AutoCapitalizeSentences  = driver.AutoCapitalizeSentences
	AutoCapitalizeNone       = driver.AutoCapitalizeNone
	AutoCapitalizeWords      = driver.AutoCapitalizeWords
	AutoCapitalizeCharacters = driver.AutoCapitalizeCharacters
)

const (
	AutoCompleteDefault                = driver.AutoCompleteDefault
	AutoCompleteOff                    = driver.AutoCompleteOff
	AutoCompleteUsername               = driver.AutoCompleteUsername
	AutoCompletePassword               = driver.AutoCompletePassword
	AutoCompleteNewPassword            = driver.AutoCompleteNewPassword
	AutoCompleteOneTimeCode            = driver.AutoCompleteOneTimeCode
	AutoCompleteEmail                  = driver.AutoCompleteEmail
	AutoCompleteTel                    = driver.AutoCompleteTel
	AutoCompleteName                   = driver.AutoCompleteName
	AutoCompleteGivenName              = driver.AutoCompleteGivenName
	AutoCompleteFamilyName             = driver.AutoCompleteFamilyName
	AutoCompleteMiddleName             = driver.AutoCompleteMiddleName
	AutoCompleteNickname               = driver.AutoCompleteNickname
	AutoCompleteOrganization           = driver.AutoCompleteOrganization
	AutoCompleteStreetAddress          = driver.AutoCompleteStreetAddress
	AutoCompleteAddressLine1           = driver.AutoCompleteAddressLine1
	AutoCompleteAddressLine2           = driver.AutoCompleteAddressLine2
	AutoCompleteCity                   = driver.AutoCompleteCity
	AutoCompleteRegion                 = driver.AutoCompleteRegion
	AutoCompletePostalCode             = driver.AutoCompletePostalCode
	AutoCompleteCountry                = driver.AutoCompleteCountry
	AutoCompleteCreditCardNumber       = driver.AutoCompleteCreditCardNumber
	AutoCompleteCreditCardExpiration   = driver.AutoCompleteCreditCardExpiration
	AutoCompleteCreditCardSecurityCode = driver.AutoCompleteCreditCardSecurityCode
	AutoCompleteCreditCardName         = driver.AutoCompleteCreditCardName
	AutoCompleteURL                    = driver.AutoCompleteURL
	AutoCompleteBirthdate              = driver.AutoCompleteBirthdate
)

const (
	DrawSave           = driver.DrawSave
	DrawRestore        = driver.DrawRestore
	DrawTranslate      = driver.DrawTranslate
	DrawScale          = driver.DrawScale
	DrawRotate         = driver.DrawRotate
	DrawBeginPath      = driver.DrawBeginPath
	DrawMoveTo         = driver.DrawMoveTo
	DrawLineTo         = driver.DrawLineTo
	DrawQuadTo         = driver.DrawQuadTo
	DrawCubicTo        = driver.DrawCubicTo
	DrawArc            = driver.DrawArc
	DrawRect           = driver.DrawRect
	DrawRoundRect      = driver.DrawRoundRect
	DrawEllipse        = driver.DrawEllipse
	DrawClosePath      = driver.DrawClosePath
	DrawFill           = driver.DrawFill
	DrawStroke         = driver.DrawStroke
	DrawClip           = driver.DrawClip
	DrawFillColor      = driver.DrawFillColor
	DrawStrokeColor    = driver.DrawStrokeColor
	DrawLineWidth      = driver.DrawLineWidth
	DrawLineCap        = driver.DrawLineCap
	DrawLineJoin       = driver.DrawLineJoin
	DrawAlpha          = driver.DrawAlpha
	DrawFillText       = driver.DrawFillText
	DrawClear          = driver.DrawClear
	DrawFillGradient   = driver.DrawFillGradient
	DrawStrokeGradient = driver.DrawStrokeGradient
	DrawTransform      = driver.DrawTransform
	DrawSetTransform   = driver.DrawSetTransform
	DrawComposite      = driver.DrawComposite
	DrawLineDash       = driver.DrawLineDash
	DrawLineDashOffset = driver.DrawLineDashOffset
	DrawMiterLimit     = driver.DrawMiterLimit
	DrawShadow         = driver.DrawShadow
	DrawStrokeText     = driver.DrawStrokeText
	DrawImage          = driver.DrawImage
	DrawTextAlign      = driver.DrawTextAlign
	DrawTextBaseline   = driver.DrawTextBaseline
	DrawVertices       = driver.DrawVertices
	DrawAtlas          = driver.DrawAtlas
	DrawShader         = driver.DrawShader
)

const (
	ArgX     = driver.ArgX
	ArgY     = driver.ArgY
	ArgX1    = driver.ArgX1
	ArgY1    = driver.ArgY1
	ArgX2    = driver.ArgX2
	ArgY2    = driver.ArgY2
	ArgW     = driver.ArgW
	ArgH     = driver.ArgH
	ArgR     = driver.ArgR
	ArgA     = driver.ArgA
	ArgA0    = driver.ArgA0
	ArgA1    = driver.ArgA1
	ArgRY    = driver.ArgRY
	ArgColor = driver.ArgColor
)

const (
	CompositionUnderlineSolid  = driver.CompositionUnderlineSolid
	CompositionUnderlineDotted = driver.CompositionUnderlineDotted
	CompositionUnderlineDashed = driver.CompositionUnderlineDashed
	CompositionUnderlineWavy   = driver.CompositionUnderlineWavy
	CompositionUnderlineNone   = driver.CompositionUnderlineNone
)

const (
	CompositeSourceOver      = driver.CompositeSourceOver
	CompositeSourceIn        = driver.CompositeSourceIn
	CompositeSourceOut       = driver.CompositeSourceOut
	CompositeSourceAtop      = driver.CompositeSourceAtop
	CompositeDestinationOver = driver.CompositeDestinationOver
	CompositeDestinationIn   = driver.CompositeDestinationIn
	CompositeDestinationOut  = driver.CompositeDestinationOut
	CompositeDestinationAtop = driver.CompositeDestinationAtop
	CompositeLighter         = driver.CompositeLighter
	CompositeCopy            = driver.CompositeCopy
	CompositeXor             = driver.CompositeXor
	CompositeMultiply        = driver.CompositeMultiply
	CompositeScreen          = driver.CompositeScreen
	CompositeOverlay         = driver.CompositeOverlay
	CompositeDarken          = driver.CompositeDarken
	CompositeLighten         = driver.CompositeLighten
	CompositeColorDodge      = driver.CompositeColorDodge
	CompositeColorBurn       = driver.CompositeColorBurn
	CompositeHardLight       = driver.CompositeHardLight
	CompositeSoftLight       = driver.CompositeSoftLight
	CompositeDifference      = driver.CompositeDifference
	CompositeExclusion       = driver.CompositeExclusion
	CompositeHue             = driver.CompositeHue
	CompositeSaturation      = driver.CompositeSaturation
	CompositeColor           = driver.CompositeColor
	CompositeLuminosity      = driver.CompositeLuminosity
)

const (
	BaselineAlphabetic  = driver.BaselineAlphabetic
	BaselineTop         = driver.BaselineTop
	BaselineHanging     = driver.BaselineHanging
	BaselineMiddle      = driver.BaselineMiddle
	BaselineIdeographic = driver.BaselineIdeographic
	BaselineBottom      = driver.BaselineBottom
)

const (
	TextRenderingAuto               = driver.TextRenderingAuto
	TextRenderingGeometricPrecision = driver.TextRenderingGeometricPrecision
)

const (
	NonZero = driver.NonZero
	EvenOdd = driver.EvenOdd
)

const (
	PathMoveTo  = driver.PathMoveTo
	PathLineTo  = driver.PathLineTo
	PathQuadTo  = driver.PathQuadTo
	PathCubicTo = driver.PathCubicTo
	PathClose   = driver.PathClose
)

const (
	JumpEnd   = driver.JumpEnd
	JumpStart = driver.JumpStart
	JumpNone  = driver.JumpNone
	JumpBoth  = driver.JumpBoth
)

const (
	CapButt   = driver.CapButt
	CapRound  = driver.CapRound
	CapSquare = driver.CapSquare
)

const (
	JoinMiter = driver.JoinMiter
	JoinRound = driver.JoinRound
	JoinBevel = driver.JoinBevel
)

const (
	AlertDefault     = driver.AlertDefault
	AlertCancel      = driver.AlertCancel
	AlertDestructive = driver.AlertDestructive
)

const (
	KeyboardDefault = driver.KeyboardDefault
	KeyboardEmail   = driver.KeyboardEmail
	KeyboardNumber  = driver.KeyboardNumber
	KeyboardDecimal = driver.KeyboardDecimal
	KeyboardPhone   = driver.KeyboardPhone
	KeyboardURL     = driver.KeyboardURL
)

const (
	RoleNone       = driver.RoleNone
	RoleButton     = driver.RoleButton
	RoleLink       = driver.RoleLink
	RoleHeader     = driver.RoleHeader
	RoleImage      = driver.RoleImage
	RoleCheckbox   = driver.RoleCheckbox
	RoleSwitch     = driver.RoleSwitch
	RoleRadio      = driver.RoleRadio
	RoleTab        = driver.RoleTab
	RoleText       = driver.RoleText
	RoleTextField  = driver.RoleTextField
	RoleRadioGroup = driver.RoleRadioGroup
	RoleTabList    = driver.RoleTabList
	RoleMenu       = driver.RoleMenu
	RoleMenuItem   = driver.RoleMenuItem
	// RoleMenuItemCheckbox and RoleMenuItemRadio are menu items with a
	// checked state.
	RoleMenuItemCheckbox = driver.RoleMenuItemCheckbox
	RoleMenuItemRadio    = driver.RoleMenuItemRadio
	// RoleListbox holds RoleOptions the user picks from.
	RoleListbox = driver.RoleListbox
	RoleOption  = driver.RoleOption
	// RoleGroup, RoleRegion and RoleNavigation are parts of a page.
	RoleGroup      = driver.RoleGroup
	RoleRegion     = driver.RoleRegion
	RoleNavigation = driver.RoleNavigation
	// RoleTree holds RoleTreeItems.
	RoleTree     = driver.RoleTree
	RoleTreeItem = driver.RoleTreeItem
	RoleToolbar  = driver.RoleToolbar
	RoleDialog   = driver.RoleDialog
	// RoleAlertDialog is a dialog asking for an answer, a confirmation.
	RoleAlertDialog = driver.RoleAlertDialog
	RoleAlert       = driver.RoleAlert
	// RoleStatus is advisory information that changes, such as a save or upload status, and a polite live region by default.
	RoleStatus = driver.RoleStatus
	// RoleSearchField is an Input used to search or filter content.
	RoleSearchField = driver.RoleSearchField
	RoleAdjustable  = driver.RoleAdjustable
	// RoleSpinButton is a field for a number, stepped with its actions.
	RoleSpinButton = driver.RoleSpinButton
	// RoleCombobox picks a value from a list it opens.
	RoleCombobox    = driver.RoleCombobox
	RoleProgressBar = driver.RoleProgressBar
	// RoleTable and RoleGrid are a table and an interactive one, and
	// RoleTreeGrid a grid whose rows nest, around RoleRowGroup, RoleRow,
	// RoleColumnHeader, RoleRowHeader, which names its row, and RoleCell.
	RoleTable        = driver.RoleTable
	RoleGrid         = driver.RoleGrid
	RoleTreeGrid     = driver.RoleTreeGrid
	RoleRowGroup     = driver.RoleRowGroup
	RoleRow          = driver.RoleRow
	RoleColumnHeader = driver.RoleColumnHeader
	RoleRowHeader    = driver.RoleRowHeader
	RoleCell         = driver.RoleCell
	// RoleTabPanel is the content a RoleTab shows; a tab that lists it in Controls names it unless it has a Label or LabelledBy of its own.
	RoleTabPanel = driver.RoleTabPanel
	// RoleList holds RoleListItems, which screen readers announce with their count; unlike RoleListbox, its items are not picked.
	RoleList     = driver.RoleList
	RoleListItem = driver.RoleListItem
	// RoleTimer is a time that runs, such as a countdown: screen readers read it when they reach it and leave its ticks alone, unless LiveRegion says otherwise.
	RoleTimer = driver.RoleTimer
)

const (
	PasteInsert = driver.PasteInsert
	PasteReport = driver.PasteReport
)

const (
	DecelerationFast = driver.DecelerationFast
	ActionActivate   = driver.ActionActivate
	ActionIncrement  = driver.ActionIncrement
	ActionDecrement  = driver.ActionDecrement
	ActionExpand     = driver.ActionExpand
	ActionCollapse   = driver.ActionCollapse
	ActionEscape     = driver.ActionEscape
	ActionMagicTap   = driver.ActionMagicTap
	ActionScroll     = driver.ActionScroll
	ActionDismiss    = driver.ActionDismiss
	FontMonospace    = driver.FontMonospace
)

const (
	CheckedUnset = driver.CheckedUnset
	CheckedFalse = driver.CheckedFalse
	CheckedTrue  = driver.CheckedTrue
	CheckedMixed = driver.CheckedMixed
)

const (
	ExpandedUnset = driver.ExpandedUnset
	ExpandedFalse = driver.ExpandedFalse
	ExpandedTrue  = driver.ExpandedTrue
)

const (
	CanvasActionActivate  = driver.CanvasActionActivate
	CanvasActionIncrement = driver.CanvasActionIncrement
	CanvasActionDecrement = driver.CanvasActionDecrement
	CanvasActionScroll    = driver.CanvasActionScroll
	CanvasActionDismiss   = driver.CanvasActionDismiss
)

const (
	SnapStart  = driver.SnapStart
	SnapCenter = driver.SnapCenter
	SnapEnd    = driver.SnapEnd
)

const (
	KeyboardTapsNever   = driver.KeyboardTapsNever
	KeyboardTapsAlways  = driver.KeyboardTapsAlways
	KeyboardTapsHandled = driver.KeyboardTapsHandled
)

const (
	AccessibilityOrientationNone = driver.AccessibilityOrientationNone
	AccessibilityHorizontal      = driver.AccessibilityHorizontal
	AccessibilityVertical        = driver.AccessibilityVertical
)

const (
	AccessibilityCurrentNone     = driver.AccessibilityCurrentNone
	AccessibilityCurrentTrue     = driver.AccessibilityCurrentTrue
	AccessibilityCurrentPage     = driver.AccessibilityCurrentPage
	AccessibilityCurrentStep     = driver.AccessibilityCurrentStep
	AccessibilityCurrentLocation = driver.AccessibilityCurrentLocation
	AccessibilityCurrentDate     = driver.AccessibilityCurrentDate
	AccessibilityCurrentTime     = driver.AccessibilityCurrentTime
)

const (
	LiveRegionNone      = driver.LiveRegionNone
	LiveRegionPolite    = driver.LiveRegionPolite
	LiveRegionAssertive = driver.LiveRegionAssertive
)

const (
	PointerEventsAuto    = driver.PointerEventsAuto
	PointerEventsNone    = driver.PointerEventsNone
	PointerEventsBoxNone = driver.PointerEventsBoxNone
	PointerEventsBoxOnly = driver.PointerEventsBoxOnly
	PointerEventsOn      = driver.PointerEventsOn
)

const (
	ExtrapolateClamp    = driver.ExtrapolateClamp
	ExtrapolateExtend   = driver.ExtrapolateExtend
	ExtrapolateIdentity = driver.ExtrapolateIdentity
)

const (
	EasingBezier  = driver.EasingBezier
	EasingQuad    = driver.EasingQuad
	EasingCubic   = driver.EasingCubic
	EasingPoly    = driver.EasingPoly
	EasingSin     = driver.EasingSin
	EasingCircle  = driver.EasingCircle
	EasingExp     = driver.EasingExp
	EasingElastic = driver.EasingElastic
	EasingBack    = driver.EasingBack
	EasingBounce  = driver.EasingBounce
	EasingSteps   = driver.EasingSteps
)

const (
	EaseModeIn    = driver.EaseModeIn
	EaseModeOut   = driver.EaseModeOut
	EaseModeInOut = driver.EaseModeInOut
)

const (
	AnimationTiming   = driver.AnimationTiming
	AnimationSpring   = driver.AnimationSpring
	AnimationDecay    = driver.AnimationDecay
	AnimationSequence = driver.AnimationSequence
	AnimationParallel = driver.AnimationParallel
	AnimationStagger  = driver.AnimationStagger
	AnimationDelay    = driver.AnimationDelay
	AnimationLoop     = driver.AnimationLoop
)

const (
	CursorAuto       = driver.CursorAuto
	CursorDefault    = driver.CursorDefault
	CursorPointer    = driver.CursorPointer
	CursorText       = driver.CursorText
	CursorWait       = driver.CursorWait
	CursorProgress   = driver.CursorProgress
	CursorHelp       = driver.CursorHelp
	CursorCrosshair  = driver.CursorCrosshair
	CursorMove       = driver.CursorMove
	CursorGrab       = driver.CursorGrab
	CursorGrabbing   = driver.CursorGrabbing
	CursorNotAllowed = driver.CursorNotAllowed
	CursorZoomIn     = driver.CursorZoomIn
	CursorZoomOut    = driver.CursorZoomOut
	CursorColResize  = driver.CursorColResize
	CursorRowResize  = driver.CursorRowResize
	CursorNwseResize = driver.CursorNwseResize
	CursorNeswResize = driver.CursorNeswResize
	CursorNone       = driver.CursorNone
	cursorCount      = driver.CursorCount
)

const (
	// TitleBarDefault is the system's title bar, blending with the app: in the color along the top of its content, with the system's title, window controls, dragging and menus. Content without an opaque color at its top keeps the system's colors.
	TitleBarDefault = driver.TitleBarDefault
	// TitleBarHidden lets the app fill the window up to its top edge and draw its own title bar.
	TitleBarHidden = driver.TitleBarHidden
	// TitleBarSystem is the system's opaque title bar in the system's colors, whatever the app's content shows.
	TitleBarSystem = driver.TitleBarSystem
)

const (
	// WindowControlsDefault draws NSGo's compact rounded caption buttons on Windows and Linux.
	WindowControlsDefault = driver.WindowControlsDefault
	// WindowControlsSystem draws Windows 11's full-height caption buttons, flush with the window's edge, on Windows and Linux.
	WindowControlsSystem = driver.WindowControlsSystem
)

const (
	WindowDragInherit = driver.WindowDragInherit
	WindowDragOn      = driver.WindowDragOn
	WindowDragOff     = driver.WindowDragOff
)

const (
	WindowMaterialNone         = driver.WindowMaterialNone
	WindowMaterialWindow       = driver.WindowMaterialWindow
	WindowMaterialContent      = driver.WindowMaterialContent
	WindowMaterialSidebar      = driver.WindowMaterialSidebar
	WindowMaterialHeader       = driver.WindowMaterialHeader
	WindowMaterialTitlebar     = driver.WindowMaterialTitlebar
	WindowMaterialUnderWindow  = driver.WindowMaterialUnderWindow
	WindowMaterialUnderPage    = driver.WindowMaterialUnderPage
	WindowMaterialMenu         = driver.WindowMaterialMenu
	WindowMaterialPopover      = driver.WindowMaterialPopover
	WindowMaterialHUD          = driver.WindowMaterialHUD
	WindowMaterialSheet        = driver.WindowMaterialSheet
	WindowMaterialTooltip      = driver.WindowMaterialTooltip
	WindowMaterialSelection    = driver.WindowMaterialSelection
	WindowMaterialFullScreenUI = driver.WindowMaterialFullScreenUI
	WindowMaterialMica         = driver.WindowMaterialMica
	WindowMaterialAcrylic      = driver.WindowMaterialAcrylic
	WindowMaterialTabbed       = driver.WindowMaterialTabbed
)

const (
	MenuRoleNone           = driver.MenuRoleNone
	MenuAbout              = driver.MenuAbout
	MenuHide               = driver.MenuHide
	MenuHideOthers         = driver.MenuHideOthers
	MenuShowAll            = driver.MenuShowAll
	MenuQuit               = driver.MenuQuit
	MenuUndo               = driver.MenuUndo
	MenuRedo               = driver.MenuRedo
	MenuCut                = driver.MenuCut
	MenuCopy               = driver.MenuCopy
	MenuPaste              = driver.MenuPaste
	MenuSelectAll          = driver.MenuSelectAll
	MenuMinimize           = driver.MenuMinimize
	MenuZoom               = driver.MenuZoom
	MenuToggleFullScreen   = driver.MenuToggleFullScreen
	MenuClose              = driver.MenuClose
	MenuPasteAndMatchStyle = driver.MenuPasteAndMatchStyle
	MenuDelete             = driver.MenuDelete
	MenuStartSpeaking      = driver.MenuStartSpeaking
	MenuStopSpeaking       = driver.MenuStopSpeaking
	MenuBringAllToFront    = driver.MenuBringAllToFront
	MenuServices           = driver.MenuServices
	MenuWindowMenu         = driver.MenuWindowMenu
	MenuHelpMenu           = driver.MenuHelpMenu
)

const (
	SelectableAuto = driver.SelectableAuto
	SelectableOn   = driver.SelectableOn
	SelectableOff  = driver.SelectableOff
)

const (
	AudioSessionDefault       = driver.AudioSessionDefault
	AudioSessionPlayback      = driver.AudioSessionPlayback
	AudioSessionMixWithOthers = driver.AudioSessionMixWithOthers
	AudioSessionVoiceChat     = driver.AudioSessionVoiceChat
)

const (
	Cover     = driver.Cover
	Contain   = driver.Contain
	Stretch   = driver.Stretch
	Center    = driver.Center
	ScaleDown = driver.ScaleDown
)

const (
	ModalFullScreen = driver.ModalFullScreen
	ModalPageSheet  = driver.ModalPageSheet
	ModalFormSheet  = driver.ModalFormSheet
)

const (
	OrientationPortrait           = driver.OrientationPortrait
	OrientationPortraitUpsideDown = driver.OrientationPortraitUpsideDown
	OrientationLandscapeLeft      = driver.OrientationLandscapeLeft
	OrientationLandscapeRight     = driver.OrientationLandscapeRight
	OrientationLandscape          = driver.OrientationLandscape
)

const (
	ScreenDefault = driver.ScreenDefault
	ScreenSlide   = driver.ScreenSlide
	ScreenFade    = driver.ScreenFade
	ScreenNone    = driver.ScreenNone
	ScreenShared  = driver.ScreenShared
	ModalSlide    = driver.ModalSlide
	ModalFade     = driver.ModalFade
	ModalNone     = driver.ModalNone
)

const (
	TransitionOpacity    = driver.TransitionOpacity
	TransitionBackground = driver.TransitionBackground
	TransitionTransform  = driver.TransitionTransform
	TransitionBorder     = driver.TransitionBorder
	TransitionShadow     = driver.TransitionShadow
	TransitionLayout     = driver.TransitionLayout
	TransitionFilter     = driver.TransitionFilter
	TransitionClipPath   = driver.TransitionClipPath
)

const (
	GestureBegan     = driver.GestureBegan
	GestureChanged   = driver.GestureChanged
	GestureEnded     = driver.GestureEnded
	GestureCancelled = driver.GestureCancelled
)

const (
	PointerUnknown  = driver.PointerUnknown
	PointerMouse    = driver.PointerMouse
	PointerTouch    = driver.PointerTouch
	PointerPen      = driver.PointerPen
	PointerTouchpad = driver.PointerTouchpad
)

const (
	DefaultPanSlop  = driver.DefaultPanSlop
	DefaultFontSize = driver.DefaultFontSize
)

const (
	StatusBarInherit = driver.StatusBarInherit
	StatusBarAuto    = driver.StatusBarAuto
	StatusBarDark    = driver.StatusBarDark
	StatusBarLight   = driver.StatusBarLight
)

const (
	FontWeightLight    = driver.FontWeightLight
	FontWeightNormal   = driver.FontWeightNormal
	FontWeightMedium   = driver.FontWeightMedium
	FontWeightSemibold = driver.FontWeightSemibold
	FontWeightBold     = driver.FontWeightBold
)

const (
	LineBreakAuto     = driver.LineBreakAuto
	LineBreakSpaces   = driver.LineBreakSpaces
	LineBreakAnywhere = driver.LineBreakAnywhere
)

const (
	WritingModeHorizontal = driver.WritingModeHorizontal
	WritingModeVerticalRL = driver.WritingModeVerticalRL
)

const (
	TextAlignStart   = driver.TextAlignStart
	TextAlignCenter  = driver.TextAlignCenter
	TextAlignEnd     = driver.TextAlignEnd
	TextAlignLeft    = driver.TextAlignLeft
	TextAlignRight   = driver.TextAlignRight
	TextAlignJustify = driver.TextAlignJustify
)

const (
	VerticalAlignBaseline   = driver.VerticalAlignBaseline
	VerticalAlignTextTop    = driver.VerticalAlignTextTop
	VerticalAlignTextBottom = driver.VerticalAlignTextBottom
	VerticalAlignMiddle     = driver.VerticalAlignMiddle
	VerticalAlignCenter     = driver.VerticalAlignCenter
	VerticalAlignSub        = driver.VerticalAlignSub
	VerticalAlignSuper      = driver.VerticalAlignSuper
)

const (
	TextDecorationNone        = driver.TextDecorationNone
	TextDecorationUnderline   = driver.TextDecorationUnderline
	TextDecorationLineThrough = driver.TextDecorationLineThrough
)

const (
	HeaderItemAdd     = driver.HeaderItemAdd
	HeaderItemDone    = driver.HeaderItemDone
	HeaderItemClose   = driver.HeaderItemClose
	HeaderItemEdit    = driver.HeaderItemEdit
	HeaderItemCompose = driver.HeaderItemCompose
	HeaderItemSearch  = driver.HeaderItemSearch
	HeaderItemShare   = driver.HeaderItemShare
	HeaderItemTrash   = driver.HeaderItemTrash
	HeaderItemSave    = driver.HeaderItemSave
	HeaderItemCancel  = driver.HeaderItemCancel
)

const (
	FontVariantNormal    = driver.FontVariantNormal
	FontSmallCaps        = driver.FontSmallCaps
	FontOldstyleNums     = driver.FontOldstyleNums
	FontLiningNums       = driver.FontLiningNums
	FontTabularNums      = driver.FontTabularNums
	FontProportionalNums = driver.FontProportionalNums
)

const (
	DecorationSolid  = driver.DecorationSolid
	DecorationDouble = driver.DecorationDouble
	DecorationDotted = driver.DecorationDotted
	DecorationDashed = driver.DecorationDashed
	DecorationWavy   = driver.DecorationWavy
	DecorationZigzag = driver.DecorationZigzag
)

const (
	EllipsizeTail   = driver.EllipsizeTail
	EllipsizeHead   = driver.EllipsizeHead
	EllipsizeMiddle = driver.EllipsizeMiddle
	EllipsizeClip   = driver.EllipsizeClip
)

const (
	AccessibleAuto = driver.AccessibleAuto
	AccessibleYes  = driver.AccessibleYes
	AccessibleNo   = driver.AccessibleNo
)

const (
	SpreadPad     = driver.SpreadPad
	SpreadReflect = driver.SpreadReflect
	SpreadRepeat  = driver.SpreadRepeat
)

const (
	LayoutLinear        = driver.LayoutLinear
	LayoutEaseIn        = driver.LayoutEaseIn
	LayoutEaseOut       = driver.LayoutEaseOut
	LayoutEaseInEaseOut = driver.LayoutEaseInEaseOut
	LayoutSpring        = driver.LayoutSpring
	LayoutKeyboard      = driver.LayoutKeyboard
)

const (
	LayoutOpacity = driver.LayoutOpacity
	LayoutScale   = driver.LayoutScale
)

const (
	Downstream = driver.Downstream
	Upstream   = driver.Upstream
)

var (
	Linear    = driver.Linear
	Ease      = driver.Ease
	EaseIn    = driver.EaseIn
	EaseOut   = driver.EaseOut
	EaseInOut = driver.EaseInOut
	Auto      = driver.Auto
	// PaintNone paints nothing; PaintCurrentColor paints with the text
	// color.
	PaintNone         = driver.PaintNone
	PaintCurrentColor = driver.PaintCurrentColor
)

// PaintColor paints with c.
func PaintColor(c Color) Paint { return driver.PaintColor(c) }

// UTF16Len is the length of s in UTF-16 units.
func UTF16Len(s string) int { return driver.UTF16Len(s) }

// UTF16Offset returns the UTF-8 byte offset at units in s, clamped to a complete UTF-16 code point.
func UTF16Offset(s string, units int) int { return driver.UTF16Offset(s, units) }

// All returns edges of the same length on every side.
func All(p Points) Edges { return driver.All(p) }

// Symmetric returns edges with vertical and horizontal lengths.
func Symmetric(vertical, horizontal Points) Edges { return driver.Symmetric(vertical, horizontal) }

// Pt returns a length in points.
func Pt(p Points) Length { return driver.Pt(p) }

// Pct returns a length in percent of the containing block's size.
func Pct(percent float32) Length { return driver.Pct(percent) }

// RGB returns an opaque color from 0xRRGGBB.
func RGB(hex uint32) Color { return driver.RGB(hex) }

// RGBA returns a color from 0xRRGGBB and an alpha from 0 to 1.
func RGBA(hex uint32, alpha float32) Color { return driver.RGBA(hex, alpha) }

// ParseColor reads a CSS color into a Color: hex ("#e11d48", "#fff8"), rgb(),
// rgba(), hsl(), hsla(), oklab(), oklch(), color-mix(), a color name,
// transparent, or currentColor. Concrete colors return !c.IsDeferred();
// expressions referencing currentColor return c.IsDeferred().
func ParseColor(s string) (Color, error) { return driver.ParseColor(s) }

// AllColors returns edge colors of the same color on every side.
func AllColors(c Color) EdgeColors { return driver.AllColors(c) }

// FadingEdgeBoth returns a FadingEdge with length at both ends of a
// scroll view's axis.
func FadingEdgeBoth(length Points) FadingEdge { return driver.FadingEdgeBoth(length) }

// CanvasLinear returns a canvas gradient from (x0, y0) to (x1, y1).
func CanvasLinear(x0, y0, x1, y1 float32, stops ...GradientStop) *CanvasGradient {
	return driver.CanvasLinear(x0, y0, x1, y1, stops...)
}

// CanvasRadial returns a canvas gradient from the circle (x0, y0, r0) to
// the circle (x1, y1, r1).
func CanvasRadial(x0, y0, r0, x1, y1, r1 float32, stops ...GradientStop) *CanvasGradient {
	return driver.CanvasRadial(x0, y0, r0, x1, y1, r1, stops...)
}

// CanvasConic returns a canvas gradient around (x, y) from angle radians,
// turning clockwise.
func CanvasConic(angle, x, y float32, stops ...GradientStop) *CanvasGradient {
	return driver.CanvasConic(angle, x, y, stops...)
}

// ParsePath reads SVG path data into a Path.
func ParsePath(data string) (*Path, error) { return driver.ParsePath(data) }

// MustParsePath is ParsePath for path data that is part of the program:
// it panics when the data is in error.
func MustParsePath(data string) *Path { return driver.MustParsePath(data) }

// ParseSVG parses an SVG document.
func ParseSVG(data []byte) (*SVG, error) {
	enableIconMount()
	return driver.ParseSVG(data)
}

// ImageScaleValues are the pixel densities an image asset can ship in, as
// its file name's suffix says ("@1.5x" to "@4x"; the file without one is
// 1x), in the order of ImageScales' bits.
var ImageScaleValues = driver.ImageScaleValues
