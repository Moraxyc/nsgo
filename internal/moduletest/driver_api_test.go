package moduletest

// allowedPublicDriverType lists the driver types the public API may
// reach. Adding an alias alone does not make a new type public.
func allowedPublicDriverType(name string) bool {
	switch name {
	// Values apps and tests build or read.
	case
		"AccessibilityAction", "AccessibilityCurrent", "AccessibilityDocument", "AccessibilityPiece", "AccessibilityRun", "AccessibilityOrientation", "AccessibilityPosition", "AccessibilityValue", "Accessible", "Affinity",
		"AgeDeclaration", "AgeRange", "AgeSupervision",
		"UpdateAction", "UpdateNotes", "UpdateOrigin", "UpdateOriginKind", "UpdatePatch",
		"AlertAction", "AlertConfig", "ClipPath", "AlertInput", "AlertRole", "AndroidEventMapper",
		"AndroidPropMapper", "AndroidViewProp", "AnimatedArg", "AnimatedProp",
		"AnimatedPropSetter", "Animation", "AnimationKind",
		"Appearance", "AtlasSprite", "AtlasSprites", "AtlasTransform", "Attester", "AttributedText", "AudioSession", "AutoCapitalize",
		"AutoComplete", "BackdropMaterial", "Battery", "BatteryState", "BlendMode", "BorderStyle",
		"BoxShadow", "CanvasAction", "CanvasBackend", "CanvasGradient", "CanvasNode",
		"Caret", "Channel", "CheckedState", "ClipboardImage", "ClipboardItem", "ClipboardRepresentation", "CodeKind",
		"ColorMatrix", "ColorScheme", "ColorStop",
		"CompositeOp", "CompositionClause", "CompositionUnderline", "CompressedFormat", "CompressedImage", "CompressedLevel", "Corners", "Cursor", "Curve",
		"CameraDevice", "CameraPreviewError", "CustomCursor", "DecayConfig", "Directory", "DisplayInfo",
		"DrawArg", "DrawKind", "DrawOp", "DrawSlot", "DynamicColors", "OffscreenCanvas", "CanvasVertex", "WebSchemeRequest", "WebSchemeResponse", "SharedItem", "DiskSpace", "RuntimeInfo", "FontRuntime", "ImageDecoder", "VideoHeaders", "GPUDeviceLostReason", "WebWindowRequest", "SelectedRange", "WebSchemeHandler", "NowPlaying", "MediaCommand", "MediaCommandKind",
		"Drawing", "EaseMode", "Easing", "EasingKind",
		"EdgeColors", "EdgeEffect", "Edges", "EditAction", "Effects",
		"EllipsizeMode", "Environment", "ExpandedState", "Extrapolate", "FadingEdge", "File",
		"FillRule", "Filter", "FilterKind", "Font",
		"FontExtent", "FontVariant", "FontWeight", "FrontmostAppInfo",
		"GameAchievement", "GameIdentityProof", "GamePlayer", "GamePlayerScope", "GameScoreEntry",
		"GameServices", "GameTimeScope", "Geometry", "GesturePhase", "GlassEffect", "Gradient",
		"GradientCorner", "GradientExtent", "GradientKind", "GradientPaint",
		"GradientSpread", "GradientStop", "HapticEvent", "HapticPattern", "HeaderSystemItem", "HingeState",
		"HotKeyState", "Idiom", "MiniProgramAPI", "ImageColorSpace", "ImageSampling", "ImageScales", "ImageSource",
		"Interpolation", "KeyboardAppearance", "KeyboardDismissMode", "KeyboardTaps",
		"KeyboardType", "Keyframe", "KeyframeAnimation", "KeyframeFill", "Keyframes", "KeyframeStep",
		"LayoutAnimation", "LayoutCurve", "LayoutProperty", "LayoutTransition",
		"Length", "Lifecycle", "LineBreak", "LineCap", "LineDash",
		"LineJoin", "LiveRegion", "LocaleSettings", "LocationFix",
		"LocationOptions", "LowPowerMode", "Matrix3D", "MemoryPressure", "MemorySecrets", "MenuBarMode",
		"MenuIcon", "MenuRole", "ModalAnimation", "ModalPresentation", "Modifiers",
		"MediaKind", "MotionOptions", "MotionSample", "MotionSensors", "MouseButton",
		"StepSample", "ActivityKinds", "ActivityConfidence", "ActivitySample",
		"PressureSample", "GeofenceRegion", "GeofenceState", "GeofenceOptions", "GeofenceSample", "BackgroundMotionOptions",
		"NativeComponent", "NativeComponents", "NativeContext", "NativeFactory", "NativeFocusDirection", "NativeFocuser", "NativeHandle", "NativeHandleKind", "Network",
		"NodeID", "OS", "OSVersion", "ObjectPosition",
		"Obstruction", "OfferPaymentMode", "OfferType", "Opacity", "Orientation", "Outline",
		"Paint", "PaintStyle", "PanActivation", "PasteBehavior",
		"PasteEvent", "PastedFile", "Path", "PathSegment", "PathSegmentKind", "PeriodUnit",
		"PickFormat", "PickedFile", "PictureInPictureState", "Pictures",
		"Pointer", "PointerEvents", "PointerKind", "PointerSample", "PointerState", "PositionAxis",
		"PreparedText", "Product", "ProductType", "PromotionalOffer",
		"Region", "RemovableStorage", "RemovableStorageChange", "RemovableStorageVolume", "RenewalState", "ResizeMode", "ReturnKeyType", "Ripple",
		"Role", "SVG", "ScannedCode", "ScreenAnimation",
		"ScrollBehavior", "ScrollEdge", "SecretAccessible", "SecretBackend", "SecretBackendKind", "SecretItem",
		"SecretStore", "Selectable", "SelectionAction", "SensorNumber", "SensorQuaternion",
		"SaveFilter", "SensorVector", "ShaderNode", "ShaderPaint", "ShaderRole", "SharedFile",
		"SnapAlignment", "SpringConfig", "StatusBarStyle",
		"StepPosition", "SubmitBehavior", "Subscription", "SubscriptionOffer", "SystemFontFamily", "SystemGestureEdge", "SystemGestureOptions",
		"SubscriptionPeriod", "SubscriptionStatus", "SymbolEffect", "SymbolMode", "SymbolScale", "TabBadge", "TerminalCell", "TerminalGrid", "TerminalRenderer", "TextAlign", "TextAttachment", "TextBackground",
		"TextBaseline", "TextDecoration", "TextDecorationStyle", "TextEngine",
		"TextLayout", "TextLine", "TextMetrics", "TextRange", "TextRendering",
		"TextShadow", "TextSpan", "TextStyle", "ThermalState", "TimingConfig",
		"TitleBarStyle", "Touch", "Transaction", "TransactionOffer", "Transform",
		"Transition", "TransitionProperty", "VerticalAlign", "VerticalBarEdge",
		"ViewPaint", "ViewPaintKind", "Voice", "WebCookie",
		"WebCookieFilter", "WebDownload", "WebDownloadRequest", "WebDownloadState", "WebFind", "WebFindResult", "WebInput",
		"WebInputFeatures", "WebInputKind", "WebMedia", "WebNavigation", "WebProxy", "WebSameSite", "WebSnapshot", "WebSubresources",
		"WebSource", "WebViewCapabilities", "WheelActivation", "WheelSource", "WindowCapabilities", "WindowConstraints", "WindowControls", "WindowControlsStyle",
		"WindowDrag", "WindowFrame", "WindowLevel", "WindowMaterial",
		"WindowPlacement", "WindowPointerEvents", "WindowWorkspaces", "WritingMode":
		return true
	// Protocol types still exported by the existing API. Move callers
	// to app-facing types as these entries are removed (#181).
	case
		"EventKind", "EventMask":
		return true
	}
	return false
}
