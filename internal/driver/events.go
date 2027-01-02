package driver

import (
	"math"
	"time"
)

// EventKind is what a platform reports about a view or the application.
type EventKind uint8

// View-subscribable event kinds: each has its own bit (1 << k) in EventMask (1..63).
const (
	// EventPress is a completed press: tap, click or accessibility action.
	EventPress EventKind = iota + 1
	// EventPressDown and EventPressUp bracket a press as it happens.
	EventPressDown
	EventPressUp
	// EventLongPress is a press held past the platform's delay.
	//
	// The four press events carry the position in the view (Point) and in
	// its root view (Page), the Modifiers held when the press began and
	// the click count (Count), where the platform knows them.
	EventLongPress
	// EventMouseEnter and EventMouseLeave follow a pointer over a view:
	// Point, Page, Modifiers and Button as EventMouseMove's, where the
	// platform knows them.
	EventMouseEnter
	EventMouseLeave
	// EventMouseMove is the mouse moving over the view, with or without a
	// button down, or a modifier key changing while it rests there with
	// none down: Point, Page and Modifiers as EventContextMenu's, and
	// Button. Android's runtime numbers it EVENT_HOVER_MOVE.
	EventMouseMove
	// EventMouseDown reports a mouse button going down on view ID (Button, Count the consecutive click count, Point in the view, Page in its root view, Modifiers the keys held), or with ID 0 when no view under the pointer hears mouse buttons and the surface asked for held mouse buttons (MountItem.HeldMouseButtons). Its bit in a view's mask means the view hears mouse buttons, going down and coming up (EventMouseUp).
	EventMouseDown
	// EventFocus and EventBlur follow keyboard focus.
	EventFocus
	EventBlur
	// EventKeyDown reports a key going down on view ID, which has the keyboard focus, before the keymap matches it: Text is the key's name as NormalizeKey writes it without modifiers ("k", "space", "f5", or "shift", "ctrl", "alt" and "meta" for a modifier pressed alone), Modifiers the keys held, the pressed one included, and Repeat whether it is a held key's auto-repeat. Its bit in a view's mask means the view hears keys, going down and coming up (EventKeyUp). The platform asks the engine synchronously (Engine.DispatchKeyDown) and takes the key from the keymap and the view when the view's handler consumes it. Where no view that hears keys has the focus and the surface asked for held keys (MountItem.HeldKeys), it reports the down asynchronously with ID 0 and consumes nothing.
	EventKeyDown
	// EventChangeText carries a text field's text after a user edit
	// (Text) and the edit's number (Count).
	EventChangeText
	// EventSubmitEditing is Return in a text field (Text).
	EventSubmitEditing
	// EventScroll carries a scroll view's or multiline input's offset (Point), the ItemScrollTo and ItemScrollBy items it applied since it was made (Count), its zoom scale (Value) when it zooms, and for a multiline input optionally its scrollable content size relative to its frame (Size).
	EventScroll
	// EventLoadStart, EventProgress (Loaded, Total), EventLoad (Size, the source's pixels), EventError (Text) and EventLoadEnd follow an image view's loading. A web view reports EventLoadStart and EventLoad with its Navigation, and EventError with the URL in Navigation and a *WebFailure in Data when the platform supplies a domain and code. A video reports EventLoadStart, EventLoad (Duration and Size, in points), EventProgress (Time and Duration) and EventError, with why it failed in Index (VideoErrorOther, ...).
	EventLoadStart
	EventProgress
	EventLoad
	EventError
	EventLoadEnd
	// EventPressOutside is a press starting outside the overlay ID, at
	// Point in surface points.
	EventPressOutside
	// EventContextMenu is a secondary click (right click, control click)
	// on ID at Point in the view's coordinates and Page in its root
	// view's, with the Modifiers held. On a text field whose mask has it,
	// it replaces the platform's own menu: the secondary click, the menu
	// key, and the touch edit menu a long press or a tap on the selection
	// opens; Count is then the EditAction bits the field can run as it
	// reports it (Cut and Copy with a selection, Paste with text on the
	// clipboard, Undo and Redo as its history has them, Select All with
	// text). With Keyboard, the platform's menu key or shortcut asked for
	// it on the focused view ID, whatever its mask, once nothing took the
	// key: a field gives Point and Page at its caret, and the engine finds
	// the place, and the view around it that listens, for any other.
	EventContextMenu
	// EventPan follows an active pan: its phase (Phase), translation
	// (Point), velocity (Velocity) and initiating device (PointerKind).
	EventPan
	// EventPinch and EventRotation follow a pinch's scale and a rotation's
	// angle in radians (Value) with their phase (Phase) and velocity
	// (Velocity.X).
	EventPinch
	EventRotation
	// EventMessage carries what a web view's page posted (Text), with the Origin and URL of the frame that posted it and whether that frame is the page's top one (MainFrame).
	EventMessage
	// EventNavigationStateChange is a web view's page or history changing
	// (Navigation).
	EventNavigationStateChange
	// EventEnd is a video reaching its end, also when it repeats.
	EventEnd
	// EventBuffer is a video starting or stopping waiting for data
	// (Buffering).
	EventBuffer
	// EventVideoPause reports that the platform paused video ID, not the app's Paused: Index is why (VideoPauseInterruption, ...).
	EventVideoPause
	// EventVideoPlay reports that the platform played video ID, not the app's Paused.
	EventVideoPlay
	// EventWebOpenWindow carries a WebWindowRequest in Data for a web view.
	EventWebOpenWindow
	// EventFileDragEnter and EventFileDragLeave follow files dragged over
	// the view that would receive them, and EventFileDrop delivers them
	// (URIs).
	EventFileDragEnter
	EventFileDragLeave
	EventFileDrop
	// EventDragFilesEnd reports that a drag of files out of the app, which a press on view ID started from its ViewProps.DragFiles, ended: Index is the DragOperation the destination took, DragOperationNone when the drag was cancelled or dropped where nothing took the files. Its bit in a view's mask means a drag on the view carries files out.
	EventDragFilesEnd
	// EventNative is an event a native view's component emitted: its
	// name (Text) and Data.
	EventNative
	// EventNativeSize is the size a native view's component asks for
	// (Size).
	EventNativeSize
	// EventScrollDragStart and EventScrollDragEnd bracket the user
	// dragging a scroll view, its content or its scroll bar, and
	// EventMomentumStart and EventMomentumEnd the glide or snap after;
	// each carries the offset (Point), the scrolls applied (Count) and
	// zoom scale (Value) as EventScroll does.
	EventScrollDragStart
	EventScrollDragEnd
	EventMomentumStart
	EventMomentumEnd
	// EventScrollEnd says a scroll view came to rest: a drag that set
	// nothing in motion ended, or a glide, a snap, an animated scroll or
	// the wheel's turns did; with the offset as EventScroll's.
	EventScrollEnd
	// EventRefresh is the user pulling a refreshable scroll view past
	// its top; the platform shows its spinner until a config says else.
	EventRefresh
	// EventSelectionChange carries a text field's selection after the user moved it: Index to Count, in UTF-16 units. On a selection area it carries the selected text as a copy gives it (Text) and the box of the texts its selection touches, in the area (Point and Size), no Text and no Size for no selection; the platform sends it again when either changes, or when the ranges do. Ranges is what each text of the area has selected, in document order, nil on a platform that does not report them.
	EventSelectionChange
	// EventKeyPress is a key typed in a text field (Text: what it enters,
	// "Backspace" or "Enter").
	EventKeyPress
	// EventCompositionChange follows an input method's composition in a
	// text field: the text being composed (Text) as it starts and
	// changes, then its end (Finished), after the EventChangeText of the
	// text it commits.
	EventCompositionChange
	// EventAccessibilityAction is an action assistive technology
	// performed on ID, by name (Text). For a canvas node action,
	// CanvasNode names the node's ID (and Value/HasValue carry an
	// optional target value).
	EventAccessibilityAction
	// EventDownload reports a download of a web view that asked for them
	// (Data, a *WebDownload).
	EventDownload
	// EventTouch reports the fingers on the surface (Touches, with their
	// PagePosition and Changed) as one goes down (Phase GestureBegan),
	// moves (GestureChanged), lifts (GestureEnded) or the system takes
	// them (GestureCancelled), at Time. Platforms send it while a view's
	// mask has it, with no ID, or with the ID of the view a finger went
	// down on, which then starts its path; a mouse is finger 0.
	EventTouch
	// EventCaretMove is where a focused input's caret is: Point and Size
	// in the input's view.
	EventCaretMove
	// EventPaste is what the user pasted into an input (Data, a
	// *PasteEvent), before the text it inserts is reported.
	EventPaste
	// EventWheel is a mouse wheel's turn or a touchpad's scroll over a
	// view at Point, moving the content by Delta, with the Modifiers held.
	// Precise marks a touch surface's, whose gesture reports its Phase;
	// a wheel's turns are GestureChanged. A gesture let go where the
	// platform has no momentum of its own ends with its Velocity.
	EventWheel
	// EventFirstFrame reports that video ID's first video frame is ready to
	// display, once per source after EventLoad.
	EventFirstFrame
	// EventViewDrag marks an in-window drag source. A native drag interaction reports its source ID, gesture Phase and surface Point. The value never leaves the engine.
	EventViewDrag
	// EventAuxClick reports a click of a mouse button other than the
	// primary one (Button, Count the platform's number of a
	// MouseButtonOther), pressed and released within PressSlop with no
	// action of the platform's taking either, after the release's
	// EventMouseUp: ID is the innermost view under the release, Index the
	// innermost view under the press, Page the release in the root view
	// and Modifiers the keys held. Platforms send it while a view around
	// the press has the bit (AuxClicks follows the press); the core hands
	// it to the views that listen from the innermost one both share out.
	EventAuxClick
	// EventWebFullScreen reports that web view ID's page put an element in full screen (Finished true) or left it (false).
	EventWebFullScreen

	// eventMaskEnd is one past the last view-subscribable EventKind; it
	// must stay <= 64 so every maskable kind has its own bit in EventMask.
	eventMaskEnd
)

// Compile-time check that every view-subscribable EventKind fits in EventMask (bits 1..63).
const _ = uint(64 - int(eventMaskEnd))

// Non-mask event kinds: answers to service items, surface/window/app events,
// modal and screen reports, and view events enabled by another kind's bit or a
// view config. Numbered from 64 so none can share a bit with EventMask.
const (
	// EventBack is Escape, the back button or gesture, or the browser's
	// back; the engine routes it to the topmost overlay, modal or stack.
	// With the ID of a screen it is that screen's header's back button or
	// swipe, which goes to the screen's stack while the screen is on top.
	// Count, when set, is the view whose stacks alone take it, after the
	// overlays, modals and back handlers: the column a collapsed split shows.
	// When Phase is GestureEnded (Android 14+ predictive back completion),
	// Index is BackEdgeLeft or BackEdgeRight and Value is 1.
	// Text is "escape" for an Escape key Android's own back does not
	// answer, which never leaves the app: without ItemBackUnhandled.
	EventBack EventKind = 64 + iota
	// EventBackStarted says a back gesture began, before its EventBack or
	// EventBackCancelled: the engine answers with ItemBackPreview and lays
	// the screen it would uncover out under the one it pops. When Phase is
	// GestureBegan (Android 14+ predictive back), Index is BackEdgeLeft or
	// BackEdgeRight and Value is the initial normalized progress in [0, 1].
	EventBackStarted
	// EventBackCancelled says the back gesture EventBackStarted announced
	// was given up.
	EventBackCancelled
	// EventAlert answers ItemAlert Count with the button at Index, or -1, and, when Finished, the text its field (AlertConfig.Input) held in Text: Finished is false where the platform showed no field.
	EventAlert
	// EventClipboard answers ItemReadClipboard Count with what it read:
	// the Text, the image in Data (a *ClipboardImage, nil for none), the
	// files' URIs, or whether the clipboard has text or an image
	// (Finished).
	EventClipboard
	// EventKey is a key press matching a binding of the keymap, Count the ID of the binding FindKey chose (KeyBinding.ID): the engine runs that binding if it still lives and may fire, and no other in its place.
	EventKey
	// EventMenu is an application menu item chosen (Count, its ID).
	EventMenu
	// EventAnimation reports an animation's end or a value read (Count,
	// the request), with Finished and the value's Value.
	EventAnimation
	// EventImageInfo answers ItemImageInfo Count with the image's Size in
	// pixels, or the error in Text.
	EventImageInfo
	// EventRequestClose asks to close the modal ID for the reason Text
	// ("swipe" for an iOS sheet); Finished says the platform closed it.
	EventRequestClose
	// EventModalSize is the Size and Insets of a modal the platform
	// presents at a size of its own, such as an iOS sheet.
	EventModalSize
	// EventModalShown and EventModalDismissed report that the platform
	// finished presenting modal ID and taking it away, where it says so.
	EventModalShown
	EventModalDismissed
	// EventScreenHeader is the height of a screen's system header bar (Value), its large title shown, as the platform measured it; the status bar above it is the core's to add. Size.Width, when positive, is the room the bar leaves for its TitleView between its ends.
	EventScreenHeader
	// EventScreenInsets reports what covers screen ID's content (Insets):
	// its header and the system's bars, where the platform measures them.
	EventScreenInsets
	// EventOpenURL answers ItemOpenURL Count with whether the URL opened
	// (Finished).
	EventOpenURL
	// EventPick answers ItemPickImages or ItemTakePhoto Count with the files picked or the photo taken (Data, a []PickedFile), none when the user cancelled, and ItemScanCode Count with the code read (Data, a *ScannedCode), none when the user closed the scanner; a photo or a scan that failed says why in Text. Index is how many images the user chose where the platform left some out of Data for the request's limit.
	EventPick
	// EventMenuClosed answers ItemPopupMenu Count once its menu closed,
	// or view ID's ItemViewMenu (with Count == 0), after the EventMenu of an item chosen.
	EventMenuClosed
	// EventFiles answers ItemPickFiles Count with the files picked (Data,
	// a []File), ItemPickDirectories Count with the folders picked (a
	// []Directory), none when the user cancelled, ItemOpenDirectory Count
	// with the reopened folder (a Directory), ItemReleaseDirectory Count
	// with Text empty on success, ItemSaveFile Count
	// with whether the file was saved (Finished) and, on desktops, the
	// path it was saved at (a string), ItemOpenFile Count with
	// whether an app opened the file, ItemShare Count with whether the
	// share sheet showed, ItemInstallPackage Count with whether Linux
	// installed the package or Android opened the installer,
	// ItemCanInstallPackages Count with whether the
	// app may install packages and ItemInstallSettings Count with whether
	// the setting opened (all Finished). ItemCapture returns the PNG in Data ([]byte), and ItemRenderDrawing returns the rendered *image.RGBA in Data; Text is what failed. For a pick, Index is how many the user chose where the platform left some out of Data for the request's limit.
	EventFiles
	// EventWindowClose reports that the user asked to close the surface's
	// window; the core closes it unless the app keeps it. Surface and app
	// events handled by core's surfaceEvent stay at or above EventWindowClose.
	EventWindowClose
	// EventWindowHidden reports that the platform hid the surface's
	// window, as a panel hides when it loses the focus.
	EventWindowHidden
	// EventReopen reports that the user opened the app again while it
	// ran: from the Dock, or by launching it a second time.
	EventReopen
	// EventOpenFiles reports files the system asks the app to open (Data,
	// a []string of paths): from the Finder, or named when it launched.
	EventOpenFiles
	// EventTray reports a click on tray icon Count: Index 0 for the
	// primary button, 1 for the secondary. Data is the icon's Bounds in
	// desktop screen points when the system supplies them, nil otherwise.
	EventTray
	// EventHotKey reports the global shortcut whose ID is Count.
	EventHotKey
	// EventLaunchAtLogin answers ItemLaunchAtLogin Count with whether the
	// system starts the app at login (Finished).
	EventLaunchAtLogin
	// EventSpeech reports speech session Count (Data, a *SpeechEvent).
	EventSpeech
	// EventUpdate answers ItemCheckForUpdates Count: Finished when the
	// platform's own updater showed what it found, else Data, an *Update.
	EventUpdate
	// EventInputModality reports what the user gave the surface input
	// with last (Count, ModalityKeyboard or ModalityPointer), before the
	// focus moves it causes: the core shows the focus (focus-visible:) by
	// it.
	EventInputModality
	// EventNotification answers ItemNotificationPermission and
	// ItemShowNotification Count.
	EventNotification
	// EventNotificationPress reports that the user pressed the notification whose ID is Text, the one that started the app included, or chose one of its actions: then Data is a *NotificationResponse.
	EventNotificationPress
	// EventBiometric answers an ItemBiometricAvailability or
	// ItemBiometricAuthenticate request: Index is a kind or result.
	EventBiometric
	// EventQuitRequest delivers a user or system quit request. Count identifies the request the app answers with ItemQuitResponse. Forced marks a system session ending, which does not wait for the answer.
	EventQuitRequest
	// EventOverlayPermission answers ItemOverlayPermission Count with the permission as Index.
	EventOverlayPermission
	// EventWindowEnded reports that the platform ended the surface's window itself, for the reason Index (OverlayEndDenied, ...), as Android ends an overlay it refuses or removes and iOS a scene the system discards: the core closes it, and OnClosing has no say.
	EventWindowEnded
	// EventPermission answers ItemPermission Count: Index is the permission's status (PermissionNotAsked, ...), and Finished says whether PermissionOpenSettings opened the settings.
	EventPermission
	// EventAudio reports sound or player Count (Data, an *AudioEvent).
	EventAudio
	// EventWindowPlacementFailed reports that a panel could not be placed at the requested screen rectangle. Text explains the platform reason.
	EventWindowPlacementFailed
	// EventHotKeyState answers global shortcut Count of the latest ItemHotKeys with its registration state, a HotKeyState, in Index.
	EventHotKeyState
	// EventAuthSession reports auth session Count (Data, an *AuthEvent).
	EventAuthSession
	// EventOpenLinks reports links of the app's own URL schemes the system asks the app to open (Data, a []string of URLs): clicked elsewhere, or the one it launched to open. The browser reports address traversals as *PageAddressChange through the same application hand-off.
	EventOpenLinks
	// EventSignInWithApple answers ItemSignInWithApple or ItemAppleCredentialState Count: Data an *AppleCredential or Index a credential's state, else Text why it failed (AppleSignInCancelled, ...).
	EventSignInWithApple
	// EventDockMenu reports the app icon menu's item Count chosen.
	EventDockMenu
	// EventSpeak reports utterance Count's end, or answers ItemSpeak Count's SpeakVoices (Data, a *SpeakEvent).
	EventSpeak
	// EventSensor delivers a SensorReport or a coalesced SensorPacket.
	EventSensor
	// EventPurchase answers ItemPurchase Count with Data, a *PurchaseAnswer.
	EventPurchase
	// EventPurchaseUpdate reports a transaction the store made or changed outside a purchase the app asked for (Data, a *Transaction): a renewal, a purchase approved after Ask to Buy, one made on another device or a refund, and at launch those the app has not finished.
	EventPurchaseUpdate
	// EventWebCookies answers ItemWebCookies Count, Text why it failed (NoWebCookieStore where the platform has no store) and Data the []WebCookie a WebCookiesList picked.
	EventWebCookies
	// EventOpenScene reports that the platform connected a scene beyond the ones the app shows, which it numbers Count, as iPadOS connects one for each window the user opens: the core opens a SurfaceScene showing the main view, whose ItemOpenSurface names Count as its Scene for the platform to attach.
	EventOpenScene
	// EventKeyUp reports a key coming up that went down while view ID had the keyboard focus, or with ID 0 one that went down while no view hearing keys had it, after its EventKeyDown: Text is the name the down reported, Modifiers the keys still held, the released one not among them, and Repeat false. The platform reports it asynchronously (Engine.Dispatch), as an up cannot be consumed, for each down it reported, wherever the focus has gone since, and an up for every key still held when the window loses the focus. It names a view but is never in a mask: a view that hears keys has EventKeyDown's bit.
	EventKeyUp

	// EventMouseUp reports a mouse button coming up (Button, Count the consecutive click count, Point in the view, Page in its root view, Modifiers the keys held) on the view its down went to (ID), or with ID 0 when no view hearing mouse buttons was under the pointer, and for every held button when the window loses focus (with zero Count and Modifiers). Like EventKeyUp, it is never in a mask: a view that hears mouse buttons has EventMouseDown's bit.
	EventMouseUp
	// EventGPU reports a GPU view lifecycle, resize, error, or readback event for view ID (Data, a *GPUEvent). It is never in an EventMask.
	EventGPU
	// EventSavePreflight asks the app to check the save destination in Text
	// for ItemSaveFile Count. ItemSavePreflightAnswer allows or refuses it.
	EventSavePreflight
	// EventDiskSpace answers ItemDiskSpace Count with a DiskSpaceResult in Data. It is never used in an EventMask.
	EventDiskSpace
	// EventDiscovery reports local service operation Count with a *DiscoveryReply in Data.
	EventDiscovery
	// EventShared reports one share received from another app (Data, []SharedItem or SharedDelivery). It names no view.
	EventShared
	// EventCursorPoint answers ItemCursorPoint Count. Finished reports availability, and Point is in desktop screen coordinates.
	EventCursorPoint
	// EventPointerDelta carries a PointerDelta from the lock numbered Count.
	EventPointerDelta
	// EventPointerUnlocked says the lock numbered Count was released or refused.
	EventPointerUnlocked
	// EventEditAction carries one EditAction in Count for input ID, from
	// ItemEditMenu (Cut, Copy or Select All) or ReportHistory (Undo or Redo).
	// Paste runs EventPaste. This event has no EventMask bit.
	EventEditAction
	// EventMiniProgramSignIn answers ItemMiniProgramSignIn Count, Data a *MiniProgramCredential, or Text a stable failure code.
	EventMiniProgramSignIn
	// EventMediaCommand carries a MediaCommand in Data for publication Count. It has no EventMask bit.
	EventMediaCommand
	// EventTrayVisible reports whether tray icon Count can be seen (Finished), as the platform finds it changed: an icon the menu bar has no room for before macOS 27, such as one behind a MacBook's notch, cannot. A platform that never sends it leaves every icon it shows visible. It has no EventMask bit.
	EventTrayVisible
	// EventIdleTime answers ItemIdleTime Count. Finished reports availability, and Duration is the time since the user's last input in any app. It has no EventMask bit.
	EventIdleTime
	// EventTextCommand carries a platform text-editing command name (such as a Cocoa NSResponder selector like "moveToBeginningOfParagraph:" or "deleteToEndOfParagraph:") in Text for input ID whose InputConfig.ReportTextCommands is set. It has no EventMask bit.
	EventTextCommand
	// EventSelectionAction is a custom action chosen from a selection area's native selection menu (Text is the SelectionAction's Name). It has no EventMask bit.
	EventSelectionAction
	// EventOverlayArea gives the area the surface's anchored overlays are shown in past its window, in the root view's coordinates: Point its origin and Size its size, the desktops' work area of the window's display, where they show them in popup windows of their own; Index is OverlayAreaNone to keep them in the window, OverlayArea to have the core place them in it, or OverlayPlacedByPlatform to have the core lay them out in Size, place each on its side of its anchor as if nothing were in the way and hear where the platform put it (EventOverlayPlaced), where only the platform knows the screen, as on Wayland. The core marks each overlay so placed ViewProps.BeyondWindow. It names no view and has no EventMask bit.
	EventOverlayArea
	// EventOverlayPlaced says where a platform that places overlays itself (OverlayPlacedByPlatform) put overlay ID: Point its origin in the root view, Index the side of its anchor it went on (OverlaySideBottom, ...) and Size its size there, less than the overlay's where the screen had no room for it, which the core then lays it out in. It has no EventMask bit.
	EventOverlayPlaced
	// EventAgeRange answers ItemAgeRange Count with Data, an *AgeRangeAnswer. It has no EventMask bit.
	EventAgeRange
	// EventFullScreenError reports that a WindowSetFullScreen or WindowToggleFullScreen request failed: Index is ScreenErrorFailed, ScreenErrorNotAllowed or ScreenErrorUnsupported, and Text explains the platform reason. It has no EventMask bit.
	EventFullScreenError
	// EventOrientationError reports that an ItemOrientation lock request failed: Index is ScreenErrorFailed, ScreenErrorNotAllowed or ScreenErrorUnsupported, and Text explains the platform reason. It has no EventMask bit.
	EventOrientationError
	// EventCaretDrag follows a keyboard's caret control, such as iOS's trackpad on a held space bar, on input ID whose InputConfig.ReportCaretDrag is set: Phase as it begins, moves and ends, and Point its offset from where it began, in points. It has no EventMask bit.
	EventCaretDrag
	// EventPointerWatch carries a global pointer event observed outside the app's windows (Data, a *PointerEvent). It names no view and has no EventMask bit.
	EventPointerWatch
	// EventMemoryPressure reports system memory pressure: Index is a MemoryPressure level (MemoryPressureWarning or MemoryPressureCritical). It names no view and has no EventMask bit.
	EventMemoryPressure
	// EventVirtualScroll reports that the user dragged a scroll view's
	// scroll bar over its virtual range (ScrollConfig.VirtualTotal > 0),
	// asking for the logical offset in VirtualOffset. It has no EventMask bit.
	EventVirtualScroll
	// EventScreenSearch reports an interaction with screen ID's native header
	// search field: Index is ScreenSearchChange (Text is the query),
	// ScreenSearchSubmit (Text is the submitted query), ScreenSearchCancel,
	// or ScreenSearchScope (Count is the selected scope index). It has no
	// EventMask bit.
	EventScreenSearch
	// EventValueDragEnter, EventValueDragMove and EventValueDragLeave follow a
	// desktop value drag moving over view ID: Text is the payload's Type, Data
	// is a *ValueDragPayload (carrying SessionID, offered Actions, negotiated
	// Operation, and in-process Data bytes), Point is in the view's local
	// coordinates and Page is in its root view's. They have no EventMask bits;
	// ViewProps.AcceptsValueDrop enables value drops.
	EventValueDragEnter
	EventValueDragMove
	EventValueDragLeave
	// EventValueDrop delivers a desktop value drag dropped on view ID: Text is
	// the payload's Type, Data is a *ValueDragPayload (with Data bytes), Point
	// is in the view's local coordinates and Page is in its root view's. It has
	// no EventMask bit.
	EventValueDrop
	// EventDragSessionEnd reports that an explicit desktop drag session started
	// by ItemStartDrag ended: Data is a *DragSessionEnd carrying SessionID, the
	// negotiated Operation and Reason. It names no view and has no EventMask
	// bit.
	EventDragSessionEnd
	// EventBackProgress reports a predictive back gesture's progress move on
	// Android 14 and later: Phase is GestureChanged, Index is BackEdgeLeft
	// or BackEdgeRight, and Value is the normalized progress in [0, 1]. It
	// has no EventMask bit.
	EventBackProgress
	// EventSystemWake reports that the system woke from sleep. It names no
	// view and has no EventMask bit.
	EventSystemWake
	// EventLaunchData delivers app-defined launch payload bytes produced by
	// nsgo.LaunchData (Data, a []byte) on first launch and desktop
	// single-instance handoffs. It names no view and has no EventMask bit.
	EventLaunchData
	// EventKeyScroll reports a scroll key on scroll view ID: Index is a
	// KeyMoveKind (KeyMovePoints, KeyMovePages, KeyMoveStart, KeyMoveEnd) and
	// Value is the signed distance in points or pages. Native desktops send
	// vertical Home and End before moving a non-zooming scroll view so the core
	// can mount the destination edge and move the offset in one batch; other
	// keys and the web report after moving so lists can follow or release their
	// target. It has no EventMask bit.
	EventKeyScroll
	// EventWebDownloadStart asks the engine where to save (or whether to cancel)
	// a download starting in web view ID whose WebConfig.DownloadStart is set
	// (Data, a *WebDownloadRequest), answered by ItemWebCommand(WebDecideDownload).
	// It has no EventMask bit.
	EventWebDownloadStart
	// EventBackgroundTimeExpired reports that the system refused ItemHoldBackgroundTime Count or took its time back. It names no view and has no EventMask bit.
	EventBackgroundTimeExpired
	// EventForward is the desktop forward navigation gesture, mouse forward
	// button, or Cmd-] / Option-Right shortcut. It names no view and has no
	// EventMask bit.
	EventForward
	// EventSwipeNav reports continuous progress for a desktop trackpad
	// horizontal navigation swipe: Phase is GestureBegan/Changed/Ended/Cancelled,
	// Index is 0 (back / left edge) or 1 (forward / right edge), Value is
	// normalized progress in [0, 1] (>= 1.0 armed), and Finished is true on
	// GestureEnded when committed. It names no view and has no EventMask bit.
	EventSwipeNav
	// EventIdleWatch reports for ItemWatchIdle Count that the user went idle (Finished) or made an input again. It names no view and has no EventMask bit.
	EventIdleWatch
	// EventSignInWithGoogle answers ItemSignInWithGoogle Count with Data, a *GoogleSignInAnswer. It has no EventMask bit.
	EventSignInWithGoogle
)

// KeyMoveKind describes how a scroll key moves along a scroll view's axis
// (EventKeyScroll.Index).
const (
	KeyMovePoints = iota
	KeyMovePages
	KeyMoveStart
	KeyMoveEnd
)

// BackEdge values carried in Index of predictive back events
// (EventBackStarted, EventBackProgress, EventBackCancelled and
// gesture-finished EventBack).
const (
	BackEdgeLeft  = 0
	BackEdgeRight = 1
)

// EventScreenSearch Index values.
const (
	ScreenSearchChange = iota
	ScreenSearchSubmit
	ScreenSearchCancel
	ScreenSearchScope
)

// EventFullScreenError and EventOrientationError Index values.
const (
	ScreenErrorFailed = iota
	ScreenErrorNotAllowed
	ScreenErrorUnsupported
)

// EventOverlayArea's Index.
const (
	OverlayAreaNone = iota
	OverlayArea
	OverlayPlacedByPlatform
)

// The side of its anchor an overlay goes on: ViewProps.OverlaySide and EventOverlayPlaced's Index, as core's Placement.
const (
	OverlaySideBottom = iota + 1
	OverlaySideTop
	OverlaySideLeft
	OverlaySideRight
)

// SharedItem is text or a file copied from an incoming share. Subject carries
// the sender's subject (Android Intent.EXTRA_SUBJECT) for shared text, or "".
type SharedItem struct {
	Text, Subject, Path, Name, MIME string
}

// SharedDelivery keeps a durable incoming share until an app handler has received it. Acknowledge runs on the engine goroutine after the callback; a backend must schedule any disk I/O elsewhere.
type SharedDelivery struct {
	Items       []SharedItem
	Acknowledge func()
}

// What the destination of a drag of files out of the app did with them, in EventDragFilesEnd's Index, as core.DragOperation.
const (
	DragOperationNone = iota
	DragOperationCopy
	DragOperationMove
	DragOperationLink
)

// Why EventVideoPause says a video paused, as core.VideoPauseReason.
const (
	VideoPauseInterruption = iota
	VideoPauseRouteLost
	VideoPauseControls
)

// Why a video's EventError says it failed, in Index, as core.MediaErrorReason.
const (
	// VideoErrorOther is any failure without a reason of its own.
	VideoErrorOther = iota
	// VideoErrorAlphaUnsupported is a local file that declares an alpha channel the platform's player cannot keep.
	VideoErrorAlphaUnsupported
	// VideoErrorNoPlayer is a platform whose media player is missing a part it needs, as Linux's GStreamer is without playbin3.
	VideoErrorNoPlayer
)

// What EventInputModality reports.
const (
	// ModalityKeyboard is a key pressed, not a modifier alone nor a
	// shortcut (Modifiers.HoldsShortcut): Tab, an arrow or typing, from a
	// hardware keyboard or a remote.
	ModalityKeyboard uint32 = iota + 1
	// ModalityPointer is a mouse button, a pen or a finger going down.
	ModalityPointer
)

// EventMask is a set of view-subscribable event kinds (1..63).
type EventMask uint64

// Has reports whether m holds k.
func (m EventMask) Has(k EventKind) bool { return k > 0 && k < eventMaskEnd && m&(1<<k) != 0 }

// SelectionGeometry is what a platform measures of a selection area's selection itself, in the area: Range the box of the selected lines and Focus the zero-width caret where the selection ends as the user moved it.
type SelectionGeometry struct {
	Range, Focus Bounds
}

// Event is one report from the platform to the engine.
type Event struct {
	Kind  EventKind
	ID    NodeID
	Text  string
	Count uint32
	Point Point
	// Page is a pointer's position in the root view, the surface or the
	// modal, and Modifiers the keys held.
	Page      Point
	Modifiers Modifiers
	// Button is the mouse button a mouse event holds down.
	Button MouseButton
	Size   Size
	// Bounds carries a surface-coordinate rectangle when an event reports one
	// alongside Point/Page (for example an input's selection bounds on
	// EventContextMenu, or with Keyboard the canvas node it is asked on).
	Bounds Bounds
	// Loaded and Total are an image's bytes loaded and expected.
	Loaded, Total int64
	Index         int
	// Phase, Velocity and Value are a gesture's.
	Phase    GesturePhase
	Velocity Point
	Value    float32
	// PointerState is the device behind a pointer event: the kind that
	// started a pan (EventPan), and the kind, pressure, tilt and pen
	// buttons of a mouse event's pointer (EventMouse*).
	PointerState
	// Coalesced are the samples a platform merged into EventMouseMove,
	// oldest first, before Page.
	Coalesced []PointerSample
	// Position, PagePosition and ScreenPosition are the current point of a
	// pan in its view, page and desktop screen coordinates (primary screen's
	// top left, y growing down, matching WindowFrame). Point remains the
	// pan's translation.
	Position, PagePosition, ScreenPosition Point
	// Navigation is a web view's state.
	Navigation *WebNavigation
	// Origin is the origin of the frame that posted a web view's message, as WebOrigin writes it, URL that frame's URL, and MainFrame whether that frame is the page's top one. A backend that cannot tell a frame's origin delivers the top frame's messages alone.
	Origin    string
	URL       string
	MainFrame bool
	// Time, Duration, Buffering and RateChangeable are a video's.
	Time, Duration time.Duration
	Buffering      bool
	RateChangeable bool
	// URIs are the file: URLs of dropped files.
	URIs []string
	// Data is what a native component emitted.
	Data any
	// Ranges are what each text of a selection area has selected, in
	// document order (EventSelectionChange), nil on a platform that
	// does not report them.
	Ranges []SelectedRange
	// SelectionFocus is where EventSelectionChange's selection ends as
	// the user moved it, zero when the platform does not report it.
	SelectionFocus SelectedCaret
	// SelectionGeometry is the selection's geometry as the platform
	// measured it, nil to have the core measure it from Ranges and
	// SelectionFocus.
	SelectionGeometry *SelectionGeometry

	// Shown is the text a text field showed as the user edited it (EventChangeText), moved its selection (EventSelectionChange) or started composing (EventCompositionChange), nil on a platform that does not say. It is not the app's value while one the app set is on its way.
	Shown *string
	// Repeat is whether EventKeyDown's key is a held key's auto-repeat.
	Repeat bool
	// Keyboard is whether a key or assistive technology, on ID's element, asked for EventContextMenu.
	Keyboard bool
	// Composing is whether an input method is actively composing during an EventKeyDown or EventKeyUp.
	Composing bool
	// KeyCode is the physical position of an EventKeyDown or EventKeyUp, named as KeyboardEvent.code. It is empty when the position is unknown.
	KeyCode string
	// Forced is whether EventQuitRequest was issued by the system to end its session.
	Forced bool
	// Finished is whether an animation ran to its end, or the platform
	// closed a modal.
	Finished bool
	// Clauses are how the input method styles EventCompositionChange's
	// text, nil where it says nothing.
	Clauses []CompositionClause
	// CompositionSelection is the caret or selected range within
	// EventCompositionChange's text, in UTF-16 units, when
	// HasCompositionSelection is true.
	CompositionSelection    TextRange
	HasCompositionSelection bool
	// CompositionReplacement is the nonempty UTF-16 range replaced at
	// composition start in the field's original text, or zero if unspecified.
	CompositionReplacement TextRange
	// Insets are what system UI covers of a modal (EventModalSize).
	Insets Edges
	// Touches are EventTouch's fingers.
	Touches []Touch
	// TouchGeometry is the platform's presentation snapshot for these touches. Without one, core uses the committed layout and static transforms.
	TouchGeometry *TouchGeometry
	// Values are the values a pan moves as it begins and ends
	// (Animator.Gesture).
	Values Point
	// Delta and Precise are a wheel's (EventWheel).
	Delta   Point
	Precise bool
	// CanvasNode is the target CanvasNode's ID for EventAccessibilityAction
	// on a canvas view; empty for actions on the view itself. HasValue is
	// set when Value carries an explicit target value for the action.
	CanvasNode string
	HasValue   bool
	// VirtualOffset is EventVirtualScroll's requested logical scroll offset
	// along the scroll view's axis, in content points.
	VirtualOffset float64
}

// Mergeable reports whether a later event of the same kind and view
// replaces this one before the engine handles it: scrolls, progress and
// mouse moves and a gesture's moves, never its first or last report.
func (e Event) Mergeable() bool {
	switch e.Kind {
	case EventScroll, EventVirtualScroll, EventProgress, EventMouseMove, EventCaretMove, EventValueDragMove:
		return true
	case EventPan, EventPinch, EventRotation, EventTouch, EventBackProgress, EventSwipeNav:
		return e.Phase == GestureChanged
	case EventPointerWatch:
		if p, ok := e.Data.(*PointerEvent); ok && p != nil {
			return p.Kind == PointerMove || p.Kind == PointerDrag
		}
	}
	return false
}

// Modifiers are the modifier keys held during an event.
type Modifiers struct {
	Control, Alt, Shift bool
	// Platform is Command on Apple platforms, the Windows or Super key
	// elsewhere.
	Platform bool
	// AltGraph is the AltGr / level-3 shift modifier when reported by the
	// platform (such as DOM getModifierState("AltGraph")).
	AltGraph bool
}

// HoldsShortcut reports whether a key pressed with m is a shortcut rather
// than the keyboard navigating or typing: Control, Alt or Platform is held
// and the key does not type from the layout's AltGr level (altGraph or
// m.AltGraph). Such a key reports no ModalityKeyboard, so a shortcut leaves
// focus-visible as the last pointer or key decided, as browsers'
// :focus-visible does. Shift alone is navigation, as Shift+Tab and
// Shift+arrows are.
func (m Modifiers) HoldsShortcut(altGraph bool) bool {
	return (m.Control || m.Alt || m.Platform) && !altGraph && !m.AltGraph
}

// MouseButton is a button of the mouse; the zero value is none.
type MouseButton uint8

const (
	MouseButtonNone MouseButton = iota
	MouseButtonLeft
	MouseButtonRight
	MouseButtonMiddle
	MouseButtonBack
	MouseButtonForward
	// MouseButtonOther is a button beyond those, which only an aux click
	// reports (EventAuxClick), with the platform's number for it.
	MouseButtonOther
)

// String names the mouse button for logs and diagnostics.
func (b MouseButton) String() string {
	switch b {
	case MouseButtonNone:
		return "none"
	case MouseButtonLeft:
		return "left"
	case MouseButtonRight:
		return "right"
	case MouseButtonMiddle:
		return "middle"
	case MouseButtonBack:
		return "back"
	case MouseButtonForward:
		return "forward"
	case MouseButtonOther:
		return "other"
	default:
		return "unknown"
	}
}

// PointerEvents says which of a view and its children take touches and
// the pointer.
type PointerEvents uint8

const (
	// PointerEventsAuto lets the view and its children take them.
	PointerEventsAuto PointerEvents = iota
	// PointerEventsNone lets neither take them: they reach what is below.
	PointerEventsNone
	// PointerEventsBoxNone lets only the children take them.
	PointerEventsBoxNone
	// PointerEventsBoxOnly lets only the view take them, never its
	// children.
	PointerEventsBoxOnly
	// PointerEventsOn is auto in a style, where 0 is unset: it stops a
	// none the view inherits. The core sends it as PointerEventsAuto.
	PointerEventsOn
)

// Reach reports what a point p, in the coordinates of a view's parent's
// content, may reach of a view at frame with props: the view itself, by
// its bounds and HitSlop, and its children, by its bounds and area, the
// one ItemOverflow gave it. Platforms that hit-test their own views ask
// it on the way down.
func Reach(frame Bounds, props *ViewProps, area Bounds, p Point) (self, children bool) {
	pe, slop := PointerEventsAuto, Edges{}
	if props != nil {
		pe, slop = props.PointerEvents, props.HitSlop
	}
	if pe == PointerEventsNone {
		return false, false
	}
	in := frame.Contains(p)
	if pe != PointerEventsBoxNone {
		self = in || slop != (Edges{}) && Bounds{
			Origin: Point{X: frame.Origin.X - slop.Left, Y: frame.Origin.Y - slop.Top},
			Size:   Size{Width: frame.Size.Width + slop.Horizontal(), Height: frame.Size.Height + slop.Vertical()},
		}.Contains(p)
	}
	if pe != PointerEventsBoxOnly {
		children = in || area.Size.Width > 0 && area.Size.Height > 0 && Bounds{
			Origin: Point{X: frame.Origin.X + area.Origin.X, Y: frame.Origin.Y + area.Origin.Y}, Size: area.Size,
		}.Contains(p)
	}
	return self, children
}

// ViewDragExit in EventViewDrag.Index marks a GestureChanged outside the source surface. A later change inside resumes the same session.
const ViewDragExit = 1

// ViewDragProposal is what the tree proposes for a native view drag at its
// current point, answered by engine.Engine.DispatchViewDrag and
// DispatchViewDragAsync.
type ViewDragProposal uint8

const (
	// ViewDragCancel proposes cancelling the drop because no target under the pointer takes the value.
	ViewDragCancel ViewDragProposal = iota
	// ViewDragForbidden proposes forbidding the drop because a target under the pointer refused the value.
	ViewDragForbidden
	// ViewDragAccept proposes accepting the drop because a target under the pointer takes the value.
	ViewDragAccept
)

// GesturePhase is where a gesture is in its course.
type GesturePhase uint8

const (
	// GestureBegan is the first report, once the platform recognized it.
	GestureBegan GesturePhase = iota + 1
	// GestureChanged follows each move.
	GestureChanged
	// GestureEnded is the last report of a gesture that completed.
	GestureEnded
	// GestureCancelled is the last report of one the system took away,
	// such as by a scroll view or an incoming call.
	GestureCancelled
)

// PointerKind is the kind of pointing device that started a gesture.
type PointerKind uint8

const (
	// PointerUnknown means the platform did not report the kind of device.
	PointerUnknown PointerKind = iota
	// PointerMouse is a mouse button drag.
	PointerMouse
	// PointerTouch is a finger on a touchscreen.
	PointerTouch
	// PointerPen is a stylus or pen.
	PointerPen
	// PointerTouchpad is a trackpad or touchpad gesture.
	PointerTouchpad
)

// PanActivation decides on the main thread when a drag on a view becomes
// its pan, so it can share touches with the scroll views around it, as
// react-native-gesture-handler's offsets do. A fail offset passed first
// leaves the touch to others; an active offset passed activates the pan.
// With no active offset the pan activates after 10 points either way.
// Zero fields are unset.
type PanActivation struct {
	ActiveOffsetX, ActiveOffsetY Points
	FailOffsetX, FailOffsetY     Points
}

// DefaultPanSlop is the distance a drag moves before it activates a pan
// without active offsets.
const DefaultPanSlop Points = 10

// Decide returns whether a drag translated by d activates the pan (1),
// fails it (-1) or is undecided (0). Platforms call it on each move until
// it decides.
func (a PanActivation) Decide(d Point) int {
	past := func(v, limit Points) bool { return limit != 0 && abs(v) >= abs(limit) }
	if past(d.X, a.FailOffsetX) || past(d.Y, a.FailOffsetY) {
		return -1
	}
	if a.ActiveOffsetX == 0 && a.ActiveOffsetY == 0 {
		if abs(d.X) >= DefaultPanSlop || abs(d.Y) >= DefaultPanSlop {
			return 1
		}
		return 0
	}
	if past(d.X, a.ActiveOffsetX) || past(d.Y, a.ActiveOffsetY) {
		return 1
	}
	return 0
}

func abs(v Points) Points {
	if v < 0 {
		return -v
	}
	return v
}

// WheelSource selects which scroll input devices a view's OnWheel considers.
type WheelSource uint8

const (
	// WheelAny considers both discrete mouse-wheel notches and continuous
	// touchpad scrolls.
	WheelAny WheelSource = iota
	// WheelNotches considers only discrete mouse-wheel notches; continuous
	// touchpad gestures pass on to enclosing scroll views.
	WheelNotches
	// WheelTouchpad considers only continuous touchpad gestures; discrete
	// mouse-wheel notches pass on to enclosing scroll views.
	WheelTouchpad
)

// WheelActivation restricts which wheel or touchpad scroll gestures a view's
// OnWheel claims before enclosing scroll views. Zero value claims every wheel
// and touchpad scroll.
type WheelActivation struct {
	// Source selects whether OnWheel considers every scroll, discrete
	// mouse-wheel notches only, or continuous touchpad gestures only.
	Source WheelSource
	// MinHorizontalRatio, when > 0, claims a gesture only when horizontal
	// movement is at least MinHorizontalRatio times vertical movement
	// (|dx| >= MinHorizontalRatio * |dy|). Steeper gestures pass through to
	// enclosing scroll views.
	MinHorizontalRatio float32
}

// IsZero reports whether no wheel filter is configured.
func (a WheelActivation) IsZero() bool {
	return a.Source == WheelAny && a.MinHorizontalRatio <= 0
}

// TakesSource reports whether a considers a touchpad gesture (when touchpad is
// true) or a discrete mouse-wheel turn (when touchpad is false).
func (a WheelActivation) TakesSource(touchpad bool) bool {
	switch a.Source {
	case WheelNotches:
		return !touchpad
	case WheelTouchpad:
		return touchpad
	default:
		return true
	}
}

// Matches reports whether a wheel or touchpad scroll with delta (dx, dy)
// satisfies a.
func (a WheelActivation) Matches(touchpad bool, dx, dy float64) bool {
	if !a.TakesSource(touchpad) {
		return false
	}
	if a.MinHorizontalRatio > 0 {
		adx, ady := math.Abs(dx), math.Abs(dy)
		return adx > 0 && adx >= float64(a.MinHorizontalRatio)*ady
	}
	return true
}

// Touch is one finger of a TouchEvent, or a pen or the mouse a platform
// reports as one.
type Touch struct {
	// ID tells the finger while it is down.
	ID int
	// Position is in the view hearing the event, PagePosition in the
	// surface.
	Position     Point
	PagePosition Point
	// Changed says the event is about this finger: it went down, moved
	// or lifted.
	Changed bool
	// PointerState is the device: a finger, a pen or the mouse, how hard
	// it presses, a pen's tilt and its buttons.
	PointerState
	// coalesced are Coalesced's samples, held by pointer so touches stay
	// comparable.
	coalesced *[]PointerSample
}

// Coalesced returns the samples the platform merged into this move, oldest
// first, before PagePosition: a pen moves at 120–240 Hz, and a slow frame
// hands over only its latest position. Empty when nothing was merged.
func (t Touch) Coalesced() []PointerSample { return SamplesOf(t.coalesced) }

// SetCoalesced sets what Coalesced returns; a platform reports merged
// samples with it.
func (t *Touch) SetCoalesced(samples []PointerSample) { t.coalesced = SamplesRef(samples) }

// SamplesOf is the samples ref holds, nil for none.
func SamplesOf(ref *[]PointerSample) []PointerSample {
	if ref == nil {
		return nil
	}
	return *ref
}

// SamplesRef holds samples for an event that stays comparable, nil for
// none.
func SamplesRef(samples []PointerSample) *[]PointerSample {
	if len(samples) == 0 {
		return nil
	}
	return &samples
}

// PointerState is what a pointing device reports beside where it is, as
// the DOM's PointerEvent does.
type PointerState struct {
	// Pointer is the kind of device; PointerUnknown when the platform did
	// not say.
	Pointer PointerKind
	// Pressure is how hard it presses, from 0 to 1, as the DOM's
	// PointerEvent.pressure: a device that does not sense pressure
	// reports 0.5 while it is down and 0 once it is up.
	Pressure float32
	// TiltX and TiltY are a pen's tilt toward the right and the bottom of
	// the surface, in degrees from -90 to 90 (the DOM's tiltX and tiltY);
	// 0 for a finger, the mouse, or a pen that does not report them.
	TiltX, TiltY float32
	// Eraser is a pen used with its eraser end, or in the platform's
	// eraser mode; Pointer stays PointerPen.
	Eraser bool
	// Barrel is a pen's barrel (side) button held.
	Barrel bool
}

// PointerSample is one sample of a pointer a platform merged into a later
// event (Touch.Coalesced, a mouse move's Coalesced).
type PointerSample struct {
	// Position is in the view hearing the event, PagePosition in its
	// page.
	Position, PagePosition Point
	// Pressure, TiltX and TiltY are as PointerState's.
	Pressure     float32
	TiltX, TiltY float32
	// Time is when the device took the sample, in the clock of the
	// event's time; zero where the platform does not time it.
	Time time.Duration
}

// DefaultPressure is the pressure of a device that does not sense it, as
// the DOM gives it: 0.5 while down and 0 once up.
func DefaultPressure(down bool) float32 {
	if down {
		return 0.5
	}
	return 0
}

// SensedPressure is a pressure a platform reports from 0 to 1, clamped,
// where 0 or less while down means the device senses none and reports
// DefaultPressure; 0 once up.
func SensedPressure(pressure float64, down bool) float32 {
	if !down {
		return 0
	}
	if !(pressure > 0) {
		return DefaultPressure(true)
	}
	return float32(min(pressure, 1))
}

// Sample is s at page point page and time t; the core places its
// Position in the view hearing it.
func (s PointerState) Sample(page Point, t time.Duration) PointerSample {
	return PointerSample{PagePosition: page, Pressure: s.Pressure, TiltX: s.TiltX, TiltY: s.TiltY, Time: t}
}

// TiltFromAngles converts a pen's altitude (radians from the surface, π/2
// upright) and azimuth (radians clockwise from the surface's right, with y
// growing down) to the DOM's tiltX and tiltY in degrees.
func TiltFromAngles(altitude, azimuth float64) (tiltX, tiltY float32) {
	if altitude >= math.Pi/2-1e-6 {
		return 0, 0
	}
	if altitude <= 1e-6 {
		// Flat on the surface: the tilt is ±90 along the nearest axis.
		c, s := math.Cos(azimuth), math.Sin(azimuth)
		deg := func(v float64) float32 {
			switch {
			case v > 1e-6:
				return 90
			case v < -1e-6:
				return -90
			}
			return 0
		}
		return deg(c), deg(s)
	}
	t := math.Tan(altitude)
	x := math.Atan(math.Cos(azimuth)/t) * 180 / math.Pi
	y := math.Atan(math.Sin(azimuth)/t) * 180 / math.Pi
	return float32(x), float32(y)
}

// PasteEvent is what the user pasted into an input, read from the clipboard as they pasted: its HTML when the clipboard holds it, its plain text (empty without any), files with their bytes, such as an image copied in another app, and the file: URLs of local files copied in a file manager.
type PasteEvent struct {
	// HTML is the same content with its formatting when the clipboard holds it (public.html on macOS and iOS, CF_HTML on Windows, text/html on Linux and the web, ClipData.Item.getHtmlText on Android).
	HTML  string
	Text  string
	Files []PastedFile
	URIs  []string
}

// PastedFile is a file the clipboard held: its name when it has one, its
// MIME type and its bytes.
type PastedFile struct {
	Name string
	MIME string
	Data []byte
}

// PasteBehavior says whether an input inserts the text the user pastes.
type PasteBehavior uint8

const (
	// PasteInsert inserts it, as inputs do.
	PasteInsert PasteBehavior = iota
	// PasteReport only reports it with OnPaste, for the app to handle.
	PasteReport
)
