// Host.swift: the SwiftUI app an Apple Watch runs an NSGo app in, which
// nsgo links into the app's Go executable for watchOS. watchOS has no
// public UIKit or Core Animation, so the views the engine mounts are
// SwiftUI's: Go's main runs the app here with nsgo_watch_main, applies
// each commit to the Node tree through nsgo_watch_apply and draws each
// node's look and content with Core Graphics into its Canvas; this file
// places them, scrolls, edits text and shows alerts, and reports touches,
// sizes and scrolls back to Go.

import SwiftUI
import Observation
import ImageIO
import AuthenticationServices
import AVFAudio
import EventKit
import CoreBluetooth
import WatchKit

// MARK: The bridge

/// What Go gives the host as nsgo_watch_connect's table, in this order.
struct Bridge {
	/// The surface's size, scale, safe area and traits.
	var size: @convention(c) (Double, Double, Double, Double, Double, Double, Double, UInt32) -> Void
	/// A touch: its phase (0 began, 1 moved, 2 ended, 3 cancelled), where
	/// it is on the surface and when, in seconds.
	var touch: @convention(c) (UInt8, Double, Double, Double) -> Void
	/// Draws node id's look and content into a context w by h, its y down.
	var draw: @convention(c) (UInt32, UnsafeMutableRawPointer, Double, Double) -> Void
	/// A scroll view's offset, and its phase (0 offset alone, 1 dragging,
	/// 2 gliding, 3 at rest, 4 animating).
	var scroll: @convention(c) (UInt32, Double, Double, UInt8) -> Void
	/// A display frame began, at seconds.
	var frame: @convention(c) (Double) -> Void
	/// A field's text changed (0), was submitted (1), took the focus (2)
	/// or lost it (3).
	var text: @convention(c) (UInt32, UInt8, UnsafePointer<UInt8>?, Int) -> Void
	/// Alert id was answered with the action at index, whether it showed a
	/// text field (finished != 0), and the field's UTF-8 text.
	var alert: @convention(c) (UInt32, Int32, UInt8, UnsafePointer<UInt8>?, Int) -> Void
	/// The app became active (0), inactive (1) or went to the background (2).
	var lifecycle: @convention(c) (UInt8) -> Void
	/// The PNG nsgo_watch_snapshot rendered.
	var snapshot: @convention(c) (UnsafePointer<UInt8>?, Int) -> Void
	/// Authentication session id ended: callback (0), cancelled (1), failed (2) or unavailable (3), with a callback URL or error in UTF-8.
	var auth: @convention(c) (UInt32, UInt8, UnsafePointer<UInt8>?, Int) -> Void
	/// Permission request id answered with driver.Permission* status code.
	var permission: @convention(c) (UInt32, UInt8) -> Void
	/// Digital Crown rotation: phase (0 began, 1 changed, 2 ended/idle),
	/// delta in crown units since the last report, and velocity in units/sec.
	var crown: @convention(c) (UInt8, Double, Double) -> Void
	/// A WKApplicationRefreshBackgroundTask started for runID.
	var bgRefresh: @convention(c) (UInt64) -> Void
	/// The system expired the WKApplicationRefreshBackgroundTask for runID.
	var bgRefreshStop: @convention(c) (UInt64) -> Void
}

var bridge: Bridge?

/// nsgo_watch_connect takes the bridge: n function pointers in Bridge's
/// order.
@_cdecl("nsgo_watch_connect")
public func nsgoWatchConnect(_ fns: UnsafePointer<UnsafeRawPointer>, _ n: Int) {
	guard n >= 14 else { return }
	bridge = Bridge(
		size: unsafeBitCast(fns[0], to: (@convention(c) (Double, Double, Double, Double, Double, Double, Double, UInt32) -> Void).self),
		touch: unsafeBitCast(fns[1], to: (@convention(c) (UInt8, Double, Double, Double) -> Void).self),
		draw: unsafeBitCast(fns[2], to: (@convention(c) (UInt32, UnsafeMutableRawPointer, Double, Double) -> Void).self),
		scroll: unsafeBitCast(fns[3], to: (@convention(c) (UInt32, Double, Double, UInt8) -> Void).self),
		frame: unsafeBitCast(fns[4], to: (@convention(c) (Double) -> Void).self),
		text: unsafeBitCast(fns[5], to: (@convention(c) (UInt32, UInt8, UnsafePointer<UInt8>?, Int) -> Void).self),
		alert: unsafeBitCast(fns[6], to: (@convention(c) (UInt32, Int32, UInt8, UnsafePointer<UInt8>?, Int) -> Void).self),
		lifecycle: unsafeBitCast(fns[7], to: (@convention(c) (UInt8) -> Void).self),
		snapshot: unsafeBitCast(fns[8], to: (@convention(c) (UnsafePointer<UInt8>?, Int) -> Void).self),
		auth: unsafeBitCast(fns[9], to: (@convention(c) (UInt32, UInt8, UnsafePointer<UInt8>?, Int) -> Void).self),
		permission: unsafeBitCast(fns[10], to: (@convention(c) (UInt32, UInt8) -> Void).self),
		crown: unsafeBitCast(fns[11], to: (@convention(c) (UInt8, Double, Double) -> Void).self),
		bgRefresh: unsafeBitCast(fns[12], to: (@convention(c) (UInt64) -> Void).self),
		bgRefreshStop: unsafeBitCast(fns[13], to: (@convention(c) (UInt64) -> Void).self))
	Store.shared.onAlertAnswer = { id, index, finished, text in
		var text = text
		text.withUTF8 { b in bridge?.alert(id, index, finished ? 1 : 0, b.baseAddress, b.count) }
	}
}

/// nsgo_watch_main runs the app on the calling thread, the main thread,
/// once Go connected the bridge. It does not return.
@_cdecl("nsgo_watch_main")
public func nsgoWatchMain() {
	NSGoWatchApp.main()
}

/// nsgo_watch_apply applies a batch of ops Go wrote (Store.apply), on the
/// main thread.
@_cdecl("nsgo_watch_apply")
public func nsgoWatchApply(_ data: UnsafePointer<UInt8>?, _ n: Int) {
	guard let data, n > 0 else { return }
	Store.shared.apply(Reader(base: data, count: n))
}

/// nsgo_watch_snapshot renders the surface and hands Go the PNG, for
/// tests' screenshots.
@MainActor @_cdecl("nsgo_watch_snapshot")
public func nsgoWatchSnapshot() {
	let store = Store.shared
	let renderer = ImageRenderer(content: ZStack(alignment: .topLeading) {
		Color.black
		if let root = store.root { NodeView(node: root) }
	}
	.frame(width: store.size.width, height: store.size.height, alignment: .topLeading)
	.environment(\.snapshotting, true))
	renderer.scale = store.scale
	guard let image = renderer.cgImage else { return }
	let data = NSMutableData()
	guard let dest = CGImageDestinationCreateWithData(data, "public.png" as CFString, 1, nil) else { return }
	CGImageDestinationAddImage(dest, image, nil)
	guard CGImageDestinationFinalize(dest) else { return }
	bridge?.snapshot(data.bytes.assumingMemoryBound(to: UInt8.self), data.length)
}

/// nsgo_watch_tick starts the display frames (on 1) or stops them.
@_cdecl("nsgo_watch_tick")
public func nsgoWatchTick(_ on: UInt8) {
	Store.shared.ticking = on != 0
}

func sendText(_ id: UInt32, _ kind: UInt8, _ s: String) {
	var s = s
	s.withUTF8 { b in bridge?.text(id, kind, b.baseAddress, b.count) }
}

// MARK: Authentication

/// The framework presents the watch's authentication UI itself. It has no presentationContextProvider on watchOS; the SwiftUI host owns its lifetime.
final class AuthSessions {
	private final class Entry { var session: ASWebAuthenticationSession? }
	private var sessions: [UInt32: Entry] = [:]

	func open(_ id: UInt32, url: String, scheme: String, host: String, path: String, ephemeral: Bool) {
		cancel(id)
		guard let url = URL(string: url), ["http", "https"].contains(url.scheme?.lowercased() ?? "") else {
			report(id, 2, "ASWebAuthenticationSession needs an HTTP or HTTPS authorization URL")
			return
		}
		let entry = Entry()
		let completed: ASWebAuthenticationSession.CompletionHandler = { [weak self, weak entry] callback, error in
			DispatchQueue.main.async {
				guard let self, let entry, self.sessions[id] === entry else { return }
				self.sessions.removeValue(forKey: id)
				if let callback {
					self.report(id, 0, callback.absoluteString)
				} else if let error = error as? ASWebAuthenticationSessionError, error.code == .canceledLogin {
					self.report(id, 1, "")
				} else {
					self.report(id, 2, error?.localizedDescription ?? "ASWebAuthenticationSession returned no callback")
				}
			}
		}
		let session: ASWebAuthenticationSession
		if scheme.lowercased() == "https" {
			if #available(watchOS 10.4, *) {
				session = ASWebAuthenticationSession(url: url, callback: .https(host: host, path: path), completionHandler: completed)
			} else {
				report(id, 3, "HTTPS authentication callbacks need watchOS 10.4")
				return
			}
		} else {
			session = ASWebAuthenticationSession(url: url, callbackURLScheme: scheme, completionHandler: completed)
		}
		entry.session = session
		sessions[id] = entry
		session.prefersEphemeralWebBrowserSession = ephemeral
		if !session.start(), sessions[id] === entry {
			sessions.removeValue(forKey: id)
			report(id, 2, "ASWebAuthenticationSession did not start")
		}
	}

	func cancel(_ id: UInt32) {
		let entry = sessions.removeValue(forKey: id)
		entry?.session?.cancel()
	}

	private func report(_ id: UInt32, _ outcome: UInt8, _ value: String) {
		var value = value
		value.withUTF8 { bytes in bridge?.auth(id, outcome, bytes.baseAddress, bytes.count) }
	}
}

// MARK: Permissions

/// Permissions queries and requests watchOS microphone, calendar, reminder and
/// Bluetooth authorization on the main thread, verifying the app's Info.plist
/// usage descriptions before prompting so the system never terminates the app.
final class Permissions: NSObject, CBCentralManagerDelegate {
	// Driver PermissionStatus values (internal/driver/permissions.go).
	private static let notAsked: UInt8 = 0
	private static let granted: UInt8 = 1
	private static let denied: UInt8 = 2
	private static let unknown: UInt8 = 3
	private static let unavailable: UInt8 = 5

	// Host permission kinds (internal/platform/watchos/permissions.go).
	private static let kindMicrophone: UInt8 = 1
	private static let kindCalendars: UInt8 = 2
	private static let kindReminders: UInt8 = 3
	private static let kindBluetooth: UInt8 = 4

	private var eventStore: EKEventStore?
	private var centralManager: CBCentralManager?
	private var bluetoothWaiters: [UInt32] = []
	private var bluetoothTimer: Timer?
	private var bluetoothDeadline: Date?

	func handle(_ id: UInt32, kind: UInt8, ask: Bool) {
		let current = status(for: kind)
		if !ask || current != Self.notAsked {
			report(id, current)
			return
		}
		switch kind {
		case Self.kindMicrophone:
			guard checkUsage(name: "microphone", key: "NSMicrophoneUsageDescription") else {
				report(id, Self.unavailable)
				return
			}
			requestMicrophone(id)
		case Self.kindCalendars:
			requestEventKit(id, entity: .event, name: "calendars")
		case Self.kindReminders:
			requestEventKit(id, entity: .reminder, name: "reminders")
		case Self.kindBluetooth:
			guard checkUsage(name: "bluetooth", key: "NSBluetoothAlwaysUsageDescription") else {
				report(id, Self.unavailable)
				return
			}
			requestBluetooth(id)
		default:
			report(id, Self.unavailable)
		}
	}

	private func status(for kind: UInt8) -> UInt8 {
		switch kind {
		case Self.kindMicrophone:
			return microphoneStatus()
		case Self.kindCalendars:
			return eventKitStatus(.event)
		case Self.kindReminders:
			return eventKitStatus(.reminder)
		case Self.kindBluetooth:
			return bluetoothStatus()
		default:
			return Self.unavailable
		}
	}

	private func microphoneStatus() -> UInt8 {
		if #available(watchOS 10.0, *) {
			switch AVAudioApplication.shared.recordPermission {
			case .undetermined: return Self.notAsked
			case .granted: return Self.granted
			case .denied: return Self.denied
			@unknown default: return Self.unknown
			}
		} else {
			switch AVAudioSession.sharedInstance().recordPermission {
			case .undetermined: return Self.notAsked
			case .granted: return Self.granted
			case .denied: return Self.denied
			@unknown default: return Self.unknown
			}
		}
	}

	private func requestMicrophone(_ id: UInt32) {
		if #available(watchOS 10.0, *) {
			AVAudioApplication.requestRecordPermission { [weak self] _ in
				DispatchQueue.main.async {
					guard let self else { return }
					self.report(id, self.microphoneStatus())
				}
			}
		} else {
			AVAudioSession.sharedInstance().requestRecordPermission { [weak self] _ in
				DispatchQueue.main.async {
					guard let self else { return }
					self.report(id, self.microphoneStatus())
				}
			}
		}
	}

	private func eventKitStatus(_ entity: EKEntityType) -> UInt8 {
		switch EKEventStore.authorizationStatus(for: entity) {
		case .notDetermined: return Self.notAsked
		case .fullAccess: return Self.granted
		case .restricted, .denied, .writeOnly: return Self.denied
		@unknown default: return Self.unknown
		}
	}

	private func sharedEventStore() -> EKEventStore {
		if let store = eventStore { return store }
		let store = EKEventStore()
		eventStore = store
		return store
	}

	private func requestEventKit(_ id: UInt32, entity: EKEntityType, name: String) {
		if #available(watchOS 10.0, *) {
			let key = entity == .reminder ? "NSRemindersFullAccessUsageDescription" : "NSCalendarsFullAccessUsageDescription"
			guard checkUsage(name: name, key: key) else {
				report(id, Self.unavailable)
				return
			}
			let store = sharedEventStore()
			let done: EKEventStoreRequestAccessCompletionHandler = { [weak self] _, _ in
				DispatchQueue.main.async {
					guard let self else { return }
					self.report(id, self.eventKitStatus(entity))
				}
			}
			if entity == .reminder {
				store.requestFullAccessToReminders(completion: done)
			} else {
				store.requestFullAccessToEvents(completion: done)
			}
		} else {
			let key = entity == .reminder ? "NSRemindersUsageDescription" : "NSCalendarsUsageDescription"
			guard checkUsage(name: name, key: key) else {
				report(id, Self.unavailable)
				return
			}
			sharedEventStore().requestAccess(to: entity) { [weak self] _, _ in
				DispatchQueue.main.async {
					guard let self else { return }
					self.report(id, self.eventKitStatus(entity))
				}
			}
		}
	}

	private func bluetoothStatus() -> UInt8 {
		switch CBManager.authorization {
		case .notDetermined: return Self.notAsked
		case .allowedAlways: return Self.granted
		case .restricted, .denied: return Self.denied
		@unknown default: return Self.unknown
		}
	}

	private func requestBluetooth(_ id: UInt32) {
		bluetoothWaiters.append(id)
		if centralManager == nil {
			centralManager = CBCentralManager(delegate: self, queue: .main, options: [CBCentralManagerOptionShowPowerAlertKey: false])
		}
		bluetoothDeadline = Date().addingTimeInterval(600)
		if bluetoothTimer == nil {
			bluetoothTimer = Timer.scheduledTimer(withTimeInterval: 0.25, repeats: true) { [weak self] _ in
				self?.finishBluetoothIfReady()
			}
		}
		finishBluetoothIfReady()
	}

	func centralManagerDidUpdateState(_ central: CBCentralManager) {
		finishBluetoothIfReady()
	}

	private func finishBluetoothIfReady() {
		guard !bluetoothWaiters.isEmpty else { return }
		let st = bluetoothStatus()
		let expired = bluetoothDeadline.map { Date() >= $0 } ?? false
		guard st != Self.notAsked || expired else { return }
		let waiters = bluetoothWaiters
		bluetoothWaiters.removeAll()
		bluetoothTimer?.invalidate()
		bluetoothTimer = nil
		bluetoothDeadline = nil
		centralManager?.delegate = nil
		centralManager = nil
		for id in waiters {
			report(id, st)
		}
	}

	private func checkUsage(name: String, key: String) -> Bool {
		if let value = Bundle.main.object(forInfoDictionaryKey: key) {
			if let text = value as? String {
				if !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
					return true
				}
			} else {
				return true
			}
		}
		NSLog("nsgo: requesting %@ needs %@ in the app's Info.plist (nsgo.yaml's apple.info)", name, key)
		return false
	}

	private func report(_ id: UInt32, _ status: UInt8) {
		bridge?.permission(id, status)
	}
}

// MARK: The tree

/// Reader reads what Go's writer wrote: little-endian numbers and
/// length-prefixed UTF-8. Every read checks bounds against count and throws
/// Truncated on a short or malformed buffer.
struct Reader {
	struct Truncated: Error {}

	let base: UnsafePointer<UInt8>
	let count: Int
	var at = 0

	init(base: UnsafePointer<UInt8>, count: Int) {
		self.base = base
		self.count = max(count, 0)
	}

	var remaining: Int { count - at }
	var more: Bool { at < count }

	private mutating func take(_ n: Int) throws -> UnsafePointer<UInt8> {
		guard n >= 0, n <= count - at else { throw Truncated() }
		let p = base + at
		at += n
		return p
	}

	mutating func u8() throws -> UInt8 {
		return try take(1).pointee
	}

	mutating func u32() throws -> UInt32 {
		let p = try take(4)
		var v: UInt32 = 0
		memcpy(&v, p, 4)
		return UInt32(littleEndian: v)
	}

	mutating func f64() throws -> Double {
		let p = try take(8)
		var v: UInt64 = 0
		memcpy(&v, p, 8)
		return Double(bitPattern: UInt64(littleEndian: v))
	}

	mutating func rect() throws -> CGRect {
		try CGRect(x: f64(), y: f64(), width: f64(), height: f64())
	}

	mutating func string() throws -> String {
		guard let n = Int(exactly: try u32()) else { throw Truncated() }
		if n == 0 { return "" }
		let p = try take(n)
		return String(decoding: UnsafeBufferPointer(start: p, count: n), as: UTF8.self)
	}
}

/// The kinds of node Go makes, as driver.ViewKind numbers them.
enum Kind: UInt8 {
	case view = 1, text, input, scroll, image, modal, canvas
}

/// StickyCell is one sticky view's effective main-axis travel in its scroll
/// view (opStickyCells), matching driver.StickyCell.StickyShift. When pinned
/// is true, it pins to the viewport on both axes across all offsets.
struct StickyCell: Equatable {
	let cell: UInt32
	let start: Double
	let end: Double
	let pinned: Bool

	func shift(at offset: Double) -> Double {
		if pinned { return offset }
		let travel = end - start
		if travel.isNaN { return 0 }
		return min(max(offset - start, min(travel, 0)), max(travel, 0))
	}
}

/// Symbol is the SF Symbol core.Icon's Symbol shows: driver.SymbolConfig
/// with the size UIKit measured its image at.
struct Symbol: Equatable {
	let name: String
	/// mode, scale and effect are driver's numbers.
	let mode: UInt8
	/// colors are 0xRRGGBBAA, at least one.
	let colors: [UInt32]
	let size: Double
	let weight: UInt32
	let scale: UInt8
	let variable: Bool
	let value: Double
	let effect: UInt8
	let natural: CGSize

	var fontWeight: Font.Weight {
		switch weight {
		case ..<150: .ultraLight
		case ..<250: .thin
		case ..<350: .light
		case ..<450: .regular
		case ..<550: .medium
		case ..<650: .semibold
		case ..<750: .bold
		case ..<850: .heavy
		default: .black
		}
	}

	var imageScale: Image.Scale {
		switch scale {
		case 1: .small
		case 2: .large
		default: .medium
		}
	}

	func color(_ i: Int) -> Color {
		let v = colors.isEmpty ? 0x000000ff : colors[min(i, colors.count - 1)]
		return Color(.sRGB, red: Double(v >> 24 & 0xff) / 255, green: Double(v >> 16 & 0xff) / 255,
			blue: Double(v >> 8 & 0xff) / 255, opacity: Double(v & 0xff) / 255)
	}
}

/// PathClip is a clip path's rectangle and corners, in the node's box.
struct PathClip: Shape, Equatable {
	let rect: CGRect
	let radii: RectangleCornerRadii

	func path(in box: CGRect) -> Path {
		UnevenRoundedRectangle(cornerRadii: radii).path(in: rect.offsetBy(dx: box.minX, dy: box.minY))
	}
}

/// Node is one view the engine mounted.
@Observable final class Node: Identifiable {
	let id: UInt32
	let kind: Kind
	var children: [Node] = []
	@ObservationIgnored weak var parent: Node?

	var frame = CGRect.zero
	var opacity = 1.0
	var hidden = false
	/// leaving is set while a deleted view animates out on the host, so it
	/// takes no touches, text input, scrolling or VoiceOver focus.
	var leaving = false
	/// clips says the children show only inside the box, rounded by radii
	/// (top left, top right, bottom right, bottom left).
	var clips = false
	var radii = RectangleCornerRadii()
	/// inset is how far the clip stands inside the box: the border's
	/// widths, as CSS clips overflow to the padding box.
	var inset = EdgeInsets()
	/// transform moves the node from its own top left corner.
	var transform = CGAffineTransform.identity
	/// clipPath cuts the node, what it draws and its children to a
	/// rounded rectangle in its box (Style.ClipPath); blur blurs them
	/// before it, by the widest of its blur filters.
	var clipPath: PathClip?
	var blur = 0.0
	/// draws says Go draws the node's look into ink, a rectangle in the
	/// node's own coordinates; version changes each time it draws again.
	var draws = false
	/// culled says the node is too far from what shows to be made.
	var culled = false
	var ink = CGRect.zero
	var version = 0

	// A scroll view's.
	var horizontal = false
	var indicator = true
	/// barInset keeps the indicator clear of bars floating over the content (ScrollBehavior.ScrollbarInset).
	var barInset = EdgeInsets()
	var content = CGSize.zero
	var locked = false
	var position = ScrollPosition()
	/// offset is where the scroll view last reported it was, from where its content rests.
	@ObservationIgnored var offset = CGPoint.zero
	/// stickyCells are the sticky views pinned within this scroll view.
	@ObservationIgnored var stickyCells: [StickyCell] = []

	// Sticky placement on a pinned cell (opStickyCells).
	var sticky = false
	var stickyShift = CGPoint.zero
	@ObservationIgnored weak var stickyOwner: Node?

	// A text field's.
	var text = ""
	var placeholder = ""
	var secure = false
	var disabled = false
	var focused = false

	// Accessibility (opAccess).
	var a11yFlags: UInt8 = 0
	var a11yTraits: UInt32 = 0
	var a11yLabel = ""
	var a11yHint = ""
	var a11yValue = ""

	// An SF Symbol's (opSymbol), and how many times each one-shot effect
	// played (opPlaySymbol), indexed by its driver.SymbolEffect number.
	// symbolRenamed tells whether the last animated change gave it a new name, which plays the replace transition rather than the automatic one.
	var symbol: Symbol?
	var symbolRenamed = false
	var symbolPlays = [Int](repeating: 0, count: 7)

	var a11yElement: Bool { a11yFlags & 1 != 0 }
	var a11yHidden: Bool { a11yFlags & 2 != 0 }
	var a11yDisabled: Bool { a11yFlags & 4 != 0 }
	var a11yModal: Bool { a11yFlags & 8 != 0 }

	var swiftTraits: AccessibilityTraits {
		var t: AccessibilityTraits = []
		if a11yTraits & (1 << 0) != 0 { _ = t.insert(.isButton) }
		if a11yTraits & (1 << 1) != 0 { _ = t.insert(.isLink) }
		if a11yTraits & (1 << 2) != 0 { _ = t.insert(.isHeader) }
		if a11yTraits & (1 << 3) != 0 { _ = t.insert(.isImage) }
		if a11yTraits & (1 << 4) != 0 { _ = t.insert(.isStaticText) }
		if a11yTraits & (1 << 5) != 0 { _ = t.insert(.isSelected) }
		if a11yTraits & (1 << 6) != 0 { _ = t.insert(.isSearchField) }
		if a11yTraits & (1 << 7) != 0 { _ = t.insert(.updatesFrequently) }
		if a11yTraits & (1 << 8) != 0 { _ = t.insert(.isTabBar) }
		if a11yModal { _ = t.insert(.isModal) }
		return t
	}

	init(id: UInt32, kind: Kind) {
		self.id = id
		self.kind = kind
	}
}

/// The text field an alert carries.
struct AlertInput {
	let value: String
	let placeholder: String
	let required: Bool
	let secure: Bool
}

/// An alert the app shows.
struct Alert: Identifiable {
	let id: UInt32
	let title: String
	let message: String
	let actions: [(String, UInt8)]
	let input: AlertInput?
}

@Observable final class Store {
	static let shared = Store()

	@ObservationIgnored var nodes: [UInt32: Node] = [:]
	@ObservationIgnored private var authSessions = AuthSessions()
	@ObservationIgnored private var permissions = Permissions()
	var root: Node?
	var ticking = false
	var alert: Alert?
	var alertText = ""
	@ObservationIgnored var alertHasInput = false
	@ObservationIgnored var alertQueue: [Alert] = []
	@ObservationIgnored var alertAnsweredID: UInt32?
	@ObservationIgnored var alertPendingDismissID: UInt32?
	@ObservationIgnored var alertDismissing = false
	@ObservationIgnored var alertPresentDelay: TimeInterval = 0.35
	@ObservationIgnored private var alertDismissGen: UInt64 = 0
	@ObservationIgnored var onAlertAnswer: (UInt32, Int32, Bool, String) -> Void = { _, _, _, _ in }
	/// crownMode is 0 when SwiftUI's ScrollViews own the Digital Crown, 1 for
	/// continuous wheel/pan views, and 2 for detent value-turning views.
	var crownMode: UInt8 = 0
	/// focusedField is the host ID of the TextField/SecureField currently
	/// holding SwiftUI keyboard focus, or 0 when none is focused.
	var focusedField: UInt32 = 0
	/// The surface's size and pixels a point, for snapshots.
	@ObservationIgnored var size = CGSize.zero
	@ObservationIgnored var scale = 2.0

	/// The ops Go writes, as watchos.go's op constants number them.
	enum Op: UInt8 {
		case create = 1, insert, remove, delete, frame, look, ink, redraw, scroll, scrollTo, input, focus, blur,
			alert, root, lock, dismiss, cull, access, authSession, permission, stickyCells, retire, crown, symbol, playSymbol
	}

	func apply(_ r: Reader) {
		var r = r
		do {
			while r.more {
				guard let op = Op(rawValue: try r.u8()) else { return }
				switch op {
				case .create:
					let id = try r.u32()
					let kind = Kind(rawValue: try r.u8()) ?? .view
					nodes[id] = Node(id: id, kind: kind)
				case .insert:
					let id = try r.u32(), parent = try r.u32(), before = try r.u32()
					guard let n = nodes[id], let p = nodes[parent] else { continue }
					detach(n)
					// Before is the sibling n goes under; 0 puts it on top.
					if before != 0, let i = p.children.firstIndex(where: { $0.id == before }) {
						p.children.insert(n, at: i)
					} else {
						p.children.append(n)
					}
					n.parent = p
				case .remove:
					let id = try r.u32()
					if let n = nodes[id] { detach(n) }
				case .delete:
					let id = try r.u32()
					if focusedField == id { focusedField = 0 }
					if let n = nodes.removeValue(forKey: id) {
						clearSticky(n)
						detach(n)
					}
				case .frame:
					let id = try r.u32(), f = try r.rect()
					if let n = nodes[id], n.frame != f { n.frame = f }
				case .look:
					let id = try r.u32()
					let opacity = try r.f64(), hidden = try r.u8() != 0, clips = try r.u8() != 0
					let radii = try RectangleCornerRadii(topLeading: r.f64(), bottomLeading: r.f64(), bottomTrailing: r.f64(), topTrailing: r.f64())
					let inset = try EdgeInsets(top: r.f64(), leading: r.f64(), bottom: r.f64(), trailing: r.f64())
					let t = try CGAffineTransform(a: r.f64(), b: r.f64(), c: r.f64(), d: r.f64(), tx: r.f64(), ty: r.f64())
					let clipPath = try r.u8() != 0
					let pathRect = try CGRect(x: r.f64(), y: r.f64(), width: r.f64(), height: r.f64())
					let pathRadii = try RectangleCornerRadii(topLeading: r.f64(), bottomLeading: r.f64(), bottomTrailing: r.f64(), topTrailing: r.f64())
					let blur = try r.f64()
					let path: PathClip? = clipPath ? PathClip(rect: pathRect, radii: pathRadii) : nil
					guard let n = nodes[id] else { continue }
					if n.opacity != opacity { n.opacity = opacity }
					if n.hidden != hidden { n.hidden = hidden }
					if n.clips != clips { n.clips = clips }
					if n.radii != radii { n.radii = radii }
					if n.inset != inset { n.inset = inset }
					if n.transform != t { n.transform = t }
					if n.clipPath != path { n.clipPath = path }
					if n.blur != blur { n.blur = blur }
				case .ink:
					let id = try r.u32(), draws = try r.u8() != 0, ink = try r.rect()
					guard let n = nodes[id] else { continue }
					if n.draws != draws { n.draws = draws }
					if n.ink != ink { n.ink = ink }
					n.version += 1
				case .redraw:
					let id = try r.u32()
					nodes[id]?.version += 1
				case .scroll:
					let id = try r.u32(), horizontal = try r.u8() != 0, indicator = try r.u8() != 0
					let content = try CGSize(width: r.f64(), height: r.f64())
					let barInset = try EdgeInsets(top: r.f64(), leading: r.f64(), bottom: r.f64(), trailing: r.f64())
					guard let n = nodes[id] else { continue }
					let axisChanged = n.horizontal != horizontal
					if axisChanged { n.horizontal = horizontal }
					if n.indicator != indicator { n.indicator = indicator }
					if n.content != content { n.content = content }
					if n.barInset != barInset { n.barInset = barInset }
					if axisChanged && !n.stickyCells.isEmpty { pinSticky(n) }
				case .scrollTo:
					let id = try r.u32(), x = try r.f64(), y = try r.f64(), animated = try r.u8() != 0
					guard let n = nodes[id] else { continue }
					let pt = CGPoint(x: x, y: y)
					// ScrollPosition measures a point from where the content rests, as Go does.
					if animated {
						withAnimation { n.position.scrollTo(point: pt) }
					} else {
						n.position.scrollTo(point: pt)
						n.offset = pt
						if !n.stickyCells.isEmpty { pinSticky(n) }
					}
				case .input:
					let id = try r.u32(), placeholder = try r.string(), secure = try r.u8() != 0, disabled = try r.u8() != 0, text = try r.string()
					guard let n = nodes[id] else { continue }
					n.placeholder = placeholder
					n.secure = secure
					n.disabled = disabled
					if n.text != text { n.text = text }
				case .focus:
					let id = try r.u32()
					if let n = nodes[id] {
						n.focused = true
						if n.kind == .input { focusedField = id }
					}
				case .blur:
					let id = try r.u32()
					if let n = nodes[id] {
						n.focused = false
					}
					if focusedField == id { focusedField = 0 }
				case .alert:
					let id = try r.u32(), title = try r.string(), message = try r.string()
					guard let count = Int(exactly: try r.u32()), r.remaining >= 1, count <= (r.remaining - 1) / 5 else { return }
					var actions: [(String, UInt8)] = []
					actions.reserveCapacity(count)
					for _ in 0..<count { actions.append((try r.string(), try r.u8())) }
					var input: AlertInput?
					if try r.u8() != 0 {
						input = try AlertInput(value: r.string(), placeholder: r.string(), required: r.u8() != 0, secure: r.u8() != 0)
					}
					enqueueAlert(Alert(id: id, title: title, message: message, actions: actions, input: input))
				case .root:
					let n = nodes[try r.u32()]
					if root !== n { root = n }
				case .cull:
					let id = try r.u32(), culled = try r.u8() != 0
					if let n = nodes[id], n.culled != culled { n.culled = culled }
				case .dismiss:
					let id = try r.u32()
					dismissAlert(id)
				case .lock:
					let id = try r.u32(), locked = try r.u8() != 0
					if let n = nodes[id], n.locked != locked { n.locked = locked }
				case .access:
					let id = try r.u32(), flags = try r.u8(), traits = try r.u32()
					let label = try r.string(), hint = try r.string(), value = try r.string()
					guard let n = nodes[id] else { continue }
					if n.a11yFlags != flags { n.a11yFlags = flags }
					if n.a11yTraits != traits { n.a11yTraits = traits }
					if n.a11yLabel != label { n.a11yLabel = label }
					if n.a11yHint != hint { n.a11yHint = hint }
					if n.a11yValue != value { n.a11yValue = value }
				case .authSession:
					let id = try r.u32(), command = try r.u8()
					if command == 1 {
						let url = try r.string(), scheme = try r.string(), host = try r.string(), path = try r.string(), ephemeral = try r.u8() != 0
						authSessions.open(id, url: url, scheme: scheme, host: host, path: path, ephemeral: ephemeral)
					} else if command == 2 {
						authSessions.cancel(id)
					} else {
						return
					}
				case .permission:
					let id = try r.u32(), kind = try r.u8(), ask = try r.u8() != 0
					permissions.handle(id, kind: kind, ask: ask)
				case .stickyCells:
					let id = try r.u32()
					guard let count = Int(exactly: try r.u32()), count <= r.remaining / 21 else { return }
					var cells: [StickyCell] = []
					cells.reserveCapacity(count)
					for _ in 0..<count {
						cells.append(try StickyCell(cell: r.u32(), start: r.f64(), end: r.f64(), pinned: r.u8() != 0))
					}
					guard let n = nodes[id] else { continue }
					setSticky(n, cells: cells)
				case .retire:
					let id = try r.u32()
					if focusedField == id { focusedField = 0 }
					if let n = nodes[id] {
						n.leaving = true
						n.focused = false
						n.locked = true
					}
				case .crown:
					let mode = try r.u8()
					if crownMode != mode { crownMode = mode }
				case .symbol:
					let id = try r.u32(), name = try r.string(), mode = try r.u8()
					guard let count = Int(exactly: try r.u32()), count <= r.remaining / 4 else { return }
					var colors: [UInt32] = []
					colors.reserveCapacity(count)
					for _ in 0..<count { colors.append(try r.u32()) }
					let sym = try Symbol(name: name, mode: mode, colors: colors, size: r.f64(), weight: r.u32(), scale: r.u8(),
						variable: r.u8() != 0, value: r.f64(), effect: r.u8(), natural: CGSize(width: r.f64(), height: r.f64()))
					guard let n = nodes[id], n.symbol != sym else { continue }
					// A new name replaces the symbol with the system's replace transition, and a new variable value moves to it with the automatic one, as apple.SymbolView does.
					if let old = n.symbol, old.name != sym.name || old.value != sym.value || old.variable != sym.variable {
						withAnimation {
							n.symbolRenamed = old.name != sym.name
							n.symbol = sym
						}
					} else {
						n.symbol = sym
					}
				case .playSymbol:
					let id = try r.u32(), effect = Int(try r.u8())
					if let n = nodes[id], effect < n.symbolPlays.count { n.symbolPlays[effect] += 1 }
				}
			}
		} catch {
			return
		}
	}

	func setSticky(_ scroll: Node, cells: [StickyCell]) {
		let nextIDs = Set(cells.map(\.cell))
		for old in scroll.stickyCells where !nextIDs.contains(old.cell) {
			if let cell = nodes[old.cell], cell.stickyOwner === scroll {
				cell.stickyOwner = nil
				if cell.sticky { cell.sticky = false }
				if cell.stickyShift != .zero { cell.stickyShift = .zero }
			}
		}
		scroll.stickyCells = cells
		pinSticky(scroll)
	}

	func clearSticky(_ scroll: Node) {
		guard !scroll.stickyCells.isEmpty else { return }
		for old in scroll.stickyCells {
			if let cell = nodes[old.cell], cell.stickyOwner === scroll {
				cell.stickyOwner = nil
				if cell.sticky { cell.sticky = false }
				if cell.stickyShift != .zero { cell.stickyShift = .zero }
			}
		}
		scroll.stickyCells = []
	}

	func pinSticky(_ scroll: Node) {
		guard !scroll.stickyCells.isEmpty else { return }
		let axis = scroll.horizontal ? scroll.offset.x : scroll.offset.y
		for entry in scroll.stickyCells {
			guard let cell = nodes[entry.cell] else { continue }
			let shift: CGPoint
			if entry.pinned {
				shift = scroll.offset
			} else {
				let d = entry.shift(at: axis)
				shift = scroll.horizontal ? CGPoint(x: d, y: 0) : CGPoint(x: 0, y: d)
			}
			cell.stickyOwner = scroll
			if !cell.sticky { cell.sticky = true }
			if cell.stickyShift != shift { cell.stickyShift = shift }
		}
	}

	func detach(_ n: Node) {
		if let p = n.parent {
			p.children.removeAll { $0 === n }
			n.parent = nil
		}
	}

	/// enqueueAlert presents next immediately when idle, or queues it behind
	/// the currently showing or dismissing alert so every alert runs its callback.
	func enqueueAlert(_ next: Alert) {
		if alert == nil && !alertDismissing {
			alertAnsweredID = nil
			alertPendingDismissID = nil
			alertText = next.input?.value ?? ""
			alertHasInput = next.input != nil
			alert = next
		} else {
			alertQueue.append(next)
		}
	}

	/// answerAlert reports the chosen button index (or -1 for the default OK)
	/// once and schedules the next queued alert after dismissal settles.
	func answerAlert(_ id: UInt32, index: Int32) {
		guard alert?.id == id || alertPendingDismissID == id, alertAnsweredID != id else { return }
		let hasInput = alertHasInput
		let text = hasInput ? alertText : ""
		alertAnsweredID = id
		alertPendingDismissID = nil
		alertDismissing = true
		alertText = ""
		alertHasInput = false
		if alert?.id == id { alert = nil }
		onAlertAnswer(id, index, hasInput, text)
		scheduleNextAlert()
	}

	/// dismissedAlert handles SwiftUI clearing isPresented. It defers reporting
	/// -1 to the next main-queue turn so a button action firing in the same
	/// event tick still wins over an implicit dismissal.
	func dismissedAlert() {
		guard let current = alert else { return }
		let id = current.id
		alert = nil
		guard alertAnsweredID != id else { return }
		alertPendingDismissID = id
		alertDismissing = true
		DispatchQueue.main.async { [self] in
			finishPendingDismiss(id)
		}
	}

	func finishPendingDismiss(_ id: UInt32) {
		guard alertPendingDismissID == id else { return }
		alertPendingDismissID = nil
		guard alertAnsweredID != id else { return }
		let hasInput = alertHasInput
		let text = hasInput ? alertText : ""
		alertAnsweredID = id
		alertText = ""
		alertHasInput = false
		onAlertAnswer(id, -1, hasInput, text)
		scheduleNextAlert()
	}

	/// dismissAlert handles opDismiss from Go (testSurface.Answer), clearing
	/// the matching active or queued alert without answering a second time.
	func dismissAlert(_ id: UInt32) {
		if alert?.id == id || alertPendingDismissID == id {
			alertAnsweredID = id
			alertPendingDismissID = nil
			alertDismissing = true
			alertText = ""
			alertHasInput = false
			if alert?.id == id { alert = nil }
			scheduleNextAlert()
		} else {
			alertQueue.removeAll { $0.id == id }
		}
	}

	func presentNextAlert() {
		alertDismissGen &+= 1
		alertDismissing = false
		if alert == nil, !alertQueue.isEmpty {
			alertAnsweredID = nil
			alertPendingDismissID = nil
			let next = alertQueue.removeFirst()
			alertText = next.input?.value ?? ""
			alertHasInput = next.input != nil
			alert = next
		}
	}

	private func scheduleNextAlert() {
		alertDismissGen &+= 1
		let gen = alertDismissGen
		let run = { [self] in
			guard alertDismissGen == gen else { return }
			presentNextAlert()
		}
		if alertPresentDelay <= 0 {
			DispatchQueue.main.async(execute: run)
		} else {
			DispatchQueue.main.asyncAfter(deadline: .now() + alertPresentDelay, execute: run)
		}
	}
}

// MARK: The views

extension EnvironmentValues {
	/// snapshotting is set for what nsgo_watch_snapshot renders.
	@Entry var snapshotting = false
}

/// NodeView shows a node at its frame in its parent: its look under its
/// children, which it clips when it clips. A leaf is its look alone, so
/// most nodes cost SwiftUI a Canvas and their placement.
struct NodeView: View {
	let node: Node

	var body: some View {
		content
			.modifier(NodeEffects(node: node))
			.modifier(NodeAccess(node: node))
			.opacity(node.hidden ? 0 : node.opacity)
			.allowsHitTesting(!node.hidden && !node.leaving)
			.transformEffect(node.transform)
			.offset(x: node.frame.minX + node.stickyShift.x, y: node.frame.minY + node.stickyShift.y)
			.zIndex(node.sticky ? 1 : 0)
	}

	@ViewBuilder var content: some View {
		switch node.kind {
		case .scroll:
			ZStack(alignment: .topLeading) {
				look
				ScrollNode(node: node)
			}
			.frame(width: node.frame.width, height: node.frame.height, alignment: .topLeading)
		case .input:
			ZStack(alignment: .topLeading) {
				look
				FieldNode(node: node)
			}
			.frame(width: node.frame.width, height: node.frame.height, alignment: .topLeading)
		default:
			if let symbol = node.symbol {
				ZStack(alignment: .topLeading) {
					look
					SymbolNode(symbol: symbol, renamed: node.symbolRenamed, plays: node.symbolPlays, size: node.frame.size)
				}
				.frame(width: node.frame.width, height: node.frame.height, alignment: .topLeading)
			} else if node.children.isEmpty {
				look.frame(width: node.frame.width, height: node.frame.height, alignment: .topLeading)
			} else {
				ZStack(alignment: .topLeading) {
					look
					Children(node: node)
				}
				.frame(width: node.frame.width, height: node.frame.height, alignment: .topLeading)
			}
		}
	}

	@ViewBuilder var look: some View {
		if node.draws {
			Drawn(id: node.id, version: node.version)
				.frame(width: node.ink.width, height: node.ink.height)
				.offset(x: node.ink.minX, y: node.ink.minY)
				.allowsHitTesting(false)
		}
	}
}

/// NodeEffects blurs a node by its filters and cuts it to its clip path,
/// in that order, as CSS draws a filter before clip-path.
struct NodeEffects: ViewModifier {
	let node: Node

	// The blur stays on at a radius of 0, so a blur moving from none
	// keeps the node's identity; a clip path comes and goes at once.
	@ViewBuilder func body(content: Content) -> some View {
		if let clip = node.clipPath {
			content.blur(radius: node.blur).clipShape(clip)
		} else {
			content.blur(radius: node.blur)
		}
	}
}

/// NodeAccess applies opAccess to non-input nodes; FieldNode applies its own
/// accessibility modifiers directly to the underlying TextField/SecureField.
struct NodeAccess: ViewModifier {
	let node: Node

	@ViewBuilder func body(content: Content) -> some View {
		if node.kind == .input {
			content.accessibilityHidden(node.a11yHidden || node.leaving)
		} else if node.a11yElement {
			content
				.accessibilityElement(children: .ignore)
				.accessibilityLabel(Text(verbatim: node.a11yLabel))
				.accessibilityHint(Text(verbatim: node.a11yHint))
				.accessibilityValue(Text(verbatim: node.a11yValue))
				.accessibilityAddTraits(node.swiftTraits)
				.disabled(node.a11yDisabled || node.leaving)
				.accessibilityHidden(node.a11yHidden || node.leaving)
		} else {
			content
				.accessibilityAddTraits(node.swiftTraits)
				.accessibilityHidden(node.a11yHidden || node.leaving)
		}
	}
}

/// ClipBox is where a node clips: its box inset by the border's widths,
/// with the corners there.
struct ClipBox: Shape {
	let radii: RectangleCornerRadii
	let inset: EdgeInsets

	func path(in rect: CGRect) -> Path {
		let box = CGRect(x: rect.minX + inset.leading, y: rect.minY + inset.top,
			width: max(rect.width - inset.leading - inset.trailing, 0),
			height: max(rect.height - inset.top - inset.bottom, 0))
		return UnevenRoundedRectangle(cornerRadii: radii).path(in: box)
	}
}

/// Children are a node's children, each placed at its frame: in the
/// node's own stack, or in one clipped to its box when it clips.
struct Children: View {
	let node: Node

	var body: some View {
		if node.clips {
			ZStack(alignment: .topLeading) {
				ForEach(node.children.filter { !$0.culled }) { NodeView(node: $0) }
			}
			.frame(width: node.frame.width, height: node.frame.height, alignment: .topLeading)
			.clipShape(ClipBox(radii: node.radii, inset: node.inset))
		} else {
			ForEach(node.children.filter { !$0.culled }) { NodeView(node: $0) }
		}
	}
}

/// Drawn is the Canvas Go draws a node's look into; a new version draws it
/// again.
struct Drawn: View {
	let id: UInt32
	let version: Int

	var body: some View {
		Canvas { ctx, size in
			ctx.withCGContext { cg in
				bridge?.draw(id, Unmanaged.passUnretained(cg).toOpaque(), size.width, size.height)
			}
		}
	}
}

/// SymbolNode shows a Symbol as Image(systemName:), scaled to fit the
/// node's box as an image view fits its image.
struct SymbolNode: View {
	let symbol: Symbol
	let renamed: Bool
	let plays: [Int]
	let size: CGSize

	var body: some View {
		let natural = symbol.natural
		let fit = natural.width > 0 && natural.height > 0 ? min(size.width / natural.width, size.height / natural.height) : 1
		painted
			.font(.system(size: symbol.size, weight: symbol.fontWeight))
			.imageScale(symbol.imageScale)
			.contentTransition(renamed ? ContentTransition.symbolEffect(.replace.magic(fallback: .replace)) : ContentTransition.symbolEffect(.automatic))
			.modifier(SymbolEffects(effect: symbol.effect, plays: plays))
			.frame(width: natural.width > 0 ? natural.width : nil, height: natural.height > 0 ? natural.height : nil)
			.scaleEffect(fit)
			.frame(width: size.width, height: size.height)
			.allowsHitTesting(false)
			.accessibilityHidden(true)
	}

	@ViewBuilder var painted: some View {
		let image = Image(systemName: symbol.name, variableValue: symbol.variable ? symbol.value : nil)
		switch symbol.mode {
		case 1:
			image.symbolRenderingMode(.hierarchical).foregroundStyle(symbol.color(0))
		case 2:
			image.symbolRenderingMode(.palette).foregroundStyle(symbol.color(0), symbol.color(1), symbol.color(2))
		case 3:
			image.symbolRenderingMode(.multicolor).foregroundStyle(symbol.color(0))
		default:
			image.symbolRenderingMode(.monochrome).foregroundStyle(symbol.color(0))
		}
	}
}

/// SymbolEffects plays a Symbol's indefinite effect while it is set, and
/// each one-shot effect as its count of plays grows, by driver's
/// numbers: pulse 1, variable color 2, breathe 3, rotate 4, bounce 5,
/// wiggle 6, scale up 7 and down 8. watchOS 26, the floor, has them all.
struct SymbolEffects: ViewModifier {
	let effect: UInt8
	let plays: [Int]

	func body(content: Content) -> some View {
		content
			.symbolEffect(.pulse, isActive: effect == 1)
			.symbolEffect(.variableColor, isActive: effect == 2)
			.symbolEffect(.breathe, isActive: effect == 3)
			.symbolEffect(.rotate, isActive: effect == 4)
			.symbolEffect(.bounce, options: .repeat(.periodic), isActive: effect == 5)
			.symbolEffect(.wiggle, options: .repeat(.periodic), isActive: effect == 6)
			.symbolEffect(.scale.up, isActive: effect == 7)
			.symbolEffect(.scale.down, isActive: effect == 8)
			.symbolEffect(.pulse, options: .nonRepeating, value: plays[1])
			.symbolEffect(.variableColor, options: .nonRepeating, value: plays[2])
			.symbolEffect(.breathe, options: .nonRepeating, value: plays[3])
			.symbolEffect(.rotate, options: .nonRepeating, value: plays[4])
			.symbolEffect(.bounce, options: .nonRepeating, value: plays[5])
			.symbolEffect(.wiggle, options: .nonRepeating, value: plays[6])
	}
}

/// ScrollNode scrolls a scroll view's children, which Go placed in its
/// content, and reports where it is.
struct ScrollNode: View {
	@Bindable var node: Node
	@Environment(\.snapshotting) private var snapshotting

	@ViewBuilder var body: some View {
		if snapshotting {
			// ImageRenderer draws no ScrollView: the content where it is.
			ZStack(alignment: .topLeading) {
				ForEach(node.children.filter { !$0.culled }) { NodeView(node: $0) }
			}
			.offset(x: -node.offset.x, y: -node.offset.y)
			.frame(width: node.frame.width, height: node.frame.height, alignment: .topLeading)
			.clipped()
		} else {
			scroller
		}
	}

	@ViewBuilder var scroller: some View {
		let size = CGSize(width: node.horizontal ? max(node.content.width, node.frame.width) : node.frame.width,
			height: node.horizontal ? node.frame.height : max(node.content.height, node.frame.height))
		ScrollView(node.horizontal ? .horizontal : .vertical, showsIndicators: node.indicator) {
			ZStack(alignment: .topLeading) {
				ForEach(node.children.filter { !$0.culled }) { NodeView(node: $0) }
			}
			.frame(width: size.width, height: size.height, alignment: .topLeading)
		}
		.scrollPosition($node.position)
		.scrollDisabled(node.locked)
		.contentMargins(0, for: .scrollContent)
		.contentMargins(.all, node.barInset, for: .scrollIndicators)
		// A scroll view that starts within the top of the screen that is not safe extends up to the screen's edge and insets its content by as much, which leaves the content where Go put it: report where it is from there, as ScrollPosition measures it, so it rests at zero (#814).
		.onScrollGeometryChange(for: CGPoint.self) { CGPoint(x: $0.contentOffset.x + $0.contentInsets.leading, y: $0.contentOffset.y + $0.contentInsets.top) } action: { _, at in
			node.offset = at
			Store.shared.pinSticky(node)
			bridge?.scroll(node.id, at.x, at.y, 0)
		}
		.onScrollPhaseChange { _, phase in
			let code: UInt8 = switch phase {
			case .interacting, .tracking: 1
			case .decelerating: 2
			case .animating: 4
			default: 3
			}
			bridge?.scroll(node.id, .nan, .nan, code)
		}
		.frame(width: node.frame.width, height: node.frame.height)
		.clipShape(ClipBox(radii: node.radii, inset: node.inset))
	}
}

/// FieldNode is a text field: Go draws its text, and a TextField all but
/// transparent over it takes the taps that open the system's text input.
struct FieldNode: View {
	@Bindable var node: Node
	@FocusState private var focus: Bool

	var body: some View {
		ZStack(alignment: .topLeading) {
			Group {
				if node.secure {
					SecureField(node.placeholder, text: $node.text)
				} else {
					TextField(node.placeholder, text: $node.text)
				}
			}
			.focused($focus)
			.disabled(node.disabled || node.a11yDisabled || node.leaving)
			.accessibilityLabel(Text(verbatim: node.a11yLabel.isEmpty ? node.placeholder : node.a11yLabel))
			.accessibilityHint(Text(verbatim: node.a11yHint))
			.accessibilityValue(Text(verbatim: fieldValue))
			.accessibilityAddTraits(node.swiftTraits)
			.accessibilityHidden(node.a11yHidden || node.leaving)
			.opacity(0.02)
			.frame(width: node.frame.width, height: node.frame.height)
			.onChange(of: node.text) { _, text in sendText(node.id, 0, text) }
			.onSubmit { sendText(node.id, 1, node.text) }
			.onChange(of: focus) { _, on in
				node.focused = on
				if on {
					Store.shared.focusedField = node.id
				} else if Store.shared.focusedField == node.id {
					Store.shared.focusedField = 0
				}
				sendText(node.id, on ? 2 : 3, node.text)
			}
			.onChange(of: node.focused, initial: true) { _, on in
				if focus != on { focus = on }
			}
			Children(node: node)
		}
	}

	private var fieldValue: String {
		if node.secure { return node.a11yValue }
		if node.a11yValue.isEmpty { return node.text }
		if node.text.isEmpty || node.a11yValue == node.text { return node.a11yValue }
		return "\(node.text), \(node.a11yValue)"
	}
}

/// CrownReceiver attaches SwiftUI's Digital Crown rotation modifier while Go
/// has an active view that pans or turns a value, and unmounts when none is
/// active so SwiftUI's ScrollView keeps native crown scrolling.
struct CrownReceiver: View {
	let mode: UInt8
	@FocusState private var focused: Bool
	@State private var value = 0.0
	@State private var lastOffset = 0.0
	@State private var active = false

	var body: some View {
		Color.clear
			.frame(width: 1, height: 1)
			.allowsHitTesting(false)
			.accessibilityHidden(true)
			.focusable(true)
			.focused($focused)
			.digitalCrownRotation($value, onChange: { event in
				let delta = event.offset - lastOffset
				lastOffset = event.offset
				if !active {
					active = true
					bridge?.crown(0, delta, event.velocity)
				} else if delta != 0 || event.velocity != 0 {
					bridge?.crown(1, delta, event.velocity)
				}
			}, onIdle: {
				if active {
					active = false
					bridge?.crown(2, 0, 0)
				}
			})
			.onAppear { focused = true }
			.onChange(of: mode) { _, _ in
				if !focused { focused = true }
			}
			.onDisappear {
				if active {
					active = false
					bridge?.crown(2, 0, 0)
				}
			}
	}
}

/// Ticker reports a display frame while Go asks for them.
struct Ticker: View {
	var body: some View {
		TimelineView(.animation) { ctx in
			Color.clear.onChange(of: ctx.date) { _, date in
				bridge?.frame(date.timeIntervalSinceReferenceDate)
			}
		}
	}
}

/// Root is the surface: the root node over the whole screen, the touches
/// on it and what it reports of its size and traits.
struct Root: View {
	@State private var store = Store.shared
	@Environment(\.displayScale) private var scale
	@Environment(\.colorScheme) private var scheme
	@Environment(\.accessibilityReduceMotion) private var reduceMotion
	@Environment(\.colorSchemeContrast) private var contrast
	@Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
	@Environment(\.accessibilityDifferentiateWithoutColor) private var differentiateWithoutColor
	@Environment(\.accessibilitySwitchControlEnabled) private var switchControl
	@Environment(\.scenePhase) private var phase
	@Environment(\.dynamicTypeSize) private var typeSize
	@State private var touching = false
	@State private var lastTouch = CGPoint.zero
	@GestureState private var gestureActive = false

	var body: some View {
		GeometryReader { geo in
			ZStack(alignment: .topLeading) {
				if store.ticking { Ticker().frame(width: 0, height: 0) }
				if store.crownMode != 0 && store.focusedField == 0 {
					CrownReceiver(mode: store.crownMode)
				}
				if let root = store.root { NodeView(node: root) }
			}
			.frame(width: geo.size.width, height: geo.size.height, alignment: .topLeading)
			.contentShape(Rectangle())
			.simultaneousGesture(
				DragGesture(minimumDistance: 0, coordinateSpace: .named("nsgo"))
					.updating($gestureActive) { _, state, _ in state = true }
					.onChanged { g in
						lastTouch = g.location
						bridge?.touch(touching ? 1 : 0, g.location.x, g.location.y, g.time.timeIntervalSinceReferenceDate)
						touching = true
					}
					.onEnded { g in
						touching = false
						lastTouch = g.location
						bridge?.touch(2, g.location.x, g.location.y, g.time.timeIntervalSinceReferenceDate)
					})
			.onChange(of: gestureActive) { _, active in
				if !active && touching {
					touching = false
					bridge?.touch(3, lastTouch.x, lastTouch.y, Date.timeIntervalSinceReferenceDate)
				}
			}
			.onAppear { report(geo) }
			.onChange(of: geo.size) { report(geo) }
			.onChange(of: scheme) { report(geo) }
			.onChange(of: reduceMotion) { report(geo) }
			.onChange(of: contrast) { report(geo) }
			.onChange(of: voiceOver) { report(geo) }
			.onChange(of: differentiateWithoutColor) { report(geo) }
			.onChange(of: switchControl) { report(geo) }
			.onChange(of: typeSize) { report(geo) }
		}
		.coordinateSpace(.named("nsgo"))
		.ignoresSafeArea()
		.alert(store.alert?.title ?? "", isPresented: Binding(get: { store.alert != nil }, set: { if !$0 { store.dismissedAlert() } }),
			presenting: store.alert) { a in
			if let input = a.input {
				if input.secure {
					SecureField(input.placeholder, text: $store.alertText)
				} else {
					TextField(input.placeholder, text: $store.alertText)
				}
			}
			if a.actions.isEmpty {
				Button("OK", role: .cancel) {
					store.answerAlert(a.id, index: -1)
				}
			} else {
				ForEach(Array(a.actions.enumerated()), id: \.offset) { i, action in
					Button(action.0, role: action.1 == 2 ? .destructive : action.1 == 1 ? .cancel : nil) {
						store.answerAlert(a.id, index: Int32(i))
					}
					.disabled(a.input?.required == true && store.alertText.isEmpty && action.1 != 1)
				}
			}
		} message: { a in
			if !a.message.isEmpty { Text(a.message) }
		}
		.onChange(of: phase, initial: true) { _, p in
			bridge?.lifecycle(p == .active ? 0 : p == .inactive ? 1 : 2)
		}
	}

	/// report sends the surface's size, scale, safe area and traits: dark
	/// (1), reduce motion (2), VoiceOver (4), contrast (8), differentiate
	/// without color (16) and switch control (32), with the text size's
	/// step from the default in the bits above 8.
	func report(_ geo: GeometryProxy) {
		store.size = geo.size
		store.scale = scale
		let insets = geo.safeAreaInsets
		var flags: UInt32 = 0
		if scheme == .dark { flags |= 1 }
		if reduceMotion { flags |= 2 }
		if contrast == .increased { flags |= 8 }
		if voiceOver { flags |= 4 }
		if differentiateWithoutColor { flags |= 16 }
		if switchControl { flags |= 32 }
		let steps: [DynamicTypeSize] = [.xSmall, .small, .medium, .large, .xLarge, .xxLarge, .xxxLarge,
			.accessibility1, .accessibility2, .accessibility3, .accessibility4, .accessibility5]
		let step = (steps.firstIndex(of: typeSize) ?? 3) - 3
		flags |= UInt32(bitPattern: Int32(step + 128)) << 8
		bridge?.size(geo.size.width, geo.size.height, scale, insets.top, insets.leading, insets.bottom, insets.trailing, flags)
	}
}

/// WatchBackgroundRefresh manages WKApplicationRefreshBackgroundTask runs
/// and reschedules periodic refreshes from UserDefaults.
final class WatchBackgroundRefresh: @unchecked Sendable {
	static let shared = WatchBackgroundRefresh()
	private static let intervalKey = "NSGoBackgroundRefreshInterval"
	private let lock = NSLock()
	private var nextID: UInt64 = 0
	private var tasks: [UInt64: WKApplicationRefreshBackgroundTask] = [:]

	func schedule(delayMs: Int64) {
		let defaults = UserDefaults.standard
		if delayMs <= 0 {
			defaults.removeObject(forKey: Self.intervalKey)
			return
		}
		let seconds = Double(delayMs) / 1000.0
		defaults.set(seconds, forKey: Self.intervalKey)
		WKApplication.shared().scheduleBackgroundRefresh(
			withPreferredDate: Date(timeIntervalSinceNow: seconds),
			userInfo: nil
		) { _ in }
	}

	func start(_ task: WKApplicationRefreshBackgroundTask) {
		lock.lock()
		nextID += 1
		let id = nextID
		tasks[id] = task
		lock.unlock()
		task.expirationHandler = {
			bridge?.bgRefreshStop(id)
		}
		if let bg = bridge?.bgRefresh {
			bg(id)
		} else {
			finish(id: id)
		}
	}

	func finish(id: UInt64) {
		lock.lock()
		let task = tasks.removeValue(forKey: id)
		lock.unlock()
		let interval = UserDefaults.standard.double(forKey: Self.intervalKey)
		if interval > 0 {
			WKApplication.shared().scheduleBackgroundRefresh(
				withPreferredDate: Date(timeIntervalSinceNow: interval),
				userInfo: nil
			) { _ in }
		}
		task?.setTaskCompletedWithSnapshot(false)
	}
}

/// nsgo_watch_schedule_refresh schedules the next WKApplicationRefreshBackgroundTask
/// delayMs milliseconds from now, or stops rescheduling when delayMs <= 0.
@_cdecl("nsgo_watch_schedule_refresh")
public func nsgoWatchScheduleRefresh(_ delayMs: Int64) {
	WatchBackgroundRefresh.shared.schedule(delayMs: delayMs)
}

/// nsgo_watch_finish_refresh completes a running WKApplicationRefreshBackgroundTask
/// and schedules the next refresh while an interval stands.
@_cdecl("nsgo_watch_finish_refresh")
public func nsgoWatchFinishRefresh(_ id: UInt64) {
	WatchBackgroundRefresh.shared.finish(id: id)
}

final class WatchDelegate: NSObject, WKApplicationDelegate {
	func handle(_ backgroundTasks: Set<WKRefreshBackgroundTask>) {
		for task in backgroundTasks {
			if let refresh = task as? WKApplicationRefreshBackgroundTask {
				WatchBackgroundRefresh.shared.start(refresh)
			} else {
				task.setTaskCompletedWithSnapshot(false)
			}
		}
	}
}

struct NSGoWatchApp: App {
	@WKApplicationDelegateAdaptor(WatchDelegate.self) private var delegate
	var body: some Scene {
		WindowGroup { Root() }
	}
}
