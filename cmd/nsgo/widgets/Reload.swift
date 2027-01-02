// The library that nsgo build puts among the frameworks of apps with
// widgets: package widget calls it through purego to reload a kind's
// widgets and to list the placed ones, as WidgetKit's WidgetCenter has no
// Objective-C interface.

import Foundation
import WidgetKit

@_cdecl("nsgo_widgets_reload")
public func nsgoWidgetsReload(_ kind: UnsafePointer<CChar>) {
    let kind = String(cString: kind)
    WidgetCenter.shared.reloadTimelines(ofKind: kind)
    // A kind with parameters draws its widgets before iOS 17 and macOS 14 under a kind of its own (Kinds.swift); reloading a kind the extension lacks does nothing.
    if #unavailable(iOS 17.0, macOS 14.0) {
        WidgetCenter.shared.reloadTimelines(ofKind: kind + ":static")
    }
}

/// PlacedWidget is a widget as package widget's decodePlacements reads it.
struct PlacedWidget: Encodable {
    let kind: String
    let configuration: [String: String]

    init(kind: String, configuration: [String: String]) {
        // Before iOS 17 and macOS 14, a kind with parameters draws its widgets under a kind of its own (Kinds.swift).
        self.kind = kind.hasSuffix(":static") ? String(kind.dropLast(":static".count)) : kind
        self.configuration = configuration
    }
}

public typealias PlacedCallback = @convention(c) (Int64, UnsafePointer<CChar>, UnsafePointer<CChar>) -> Void

/// Asks WidgetKit for the app's placed widgets and answers cb with call and their JSON, or with why WidgetKit gives none, on a queue of WidgetKit's.
@_cdecl("nsgo_widgets_placed")
public func nsgoWidgetsPlaced(_ call: Int64, _ cb: @escaping PlacedCallback) {
    WidgetCenter.shared.getCurrentConfigurations { result in
        do {
            let placed = try result.get().map { info -> PlacedWidget in
                guard #available(iOS 17.0, macOS 14.0, *) else { return PlacedWidget(kind: info.kind, configuration: [:]) }
                return PlacedWidget(kind: info.kind, configuration: kindIntent(info)?.values ?? [:])
            }
            let json = String(decoding: try JSONEncoder().encode(placed), as: UTF8.self)
            json.withCString { cb(call, $0, "") }
        } catch {
            String(describing: error).withCString { cb(call, "", $0) }
        }
    }
}
