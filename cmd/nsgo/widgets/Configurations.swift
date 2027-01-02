// What a kind's parameters are picked from and what was picked, in both the widget extension, whose configuration intents list and read them, and the app's library, which reads the placed widgets' intents: WidgetKit gives an app a widget's configuration only as the intent type the extension declares. KindIntents.swift, which nsgo build writes, declares the intents.

import AppIntents
import Foundation

/// The directory of a kind's timeline.
func kindDirectory(_ kind: String) -> URL? {
    let info = Bundle.main.infoDictionary ?? [:]
    var dir: URL
    if let group = info["NSGoAppGroup"] as? String {
        guard let container = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: group) else { return nil }
        dir = container.appendingPathComponent("NSGoWidgets", isDirectory: true)
    } else if let path = info["NSGoWidgetsPath"] as? String, let pw = getpwuid(getuid()) {
        // The user's home, not the sandbox's, which is the container.
        dir = URL(fileURLWithPath: String(cString: pw.pointee.pw_dir), isDirectory: true).appendingPathComponent(path, isDirectory: true)
    } else {
        return nil
    }
    return dir.appendingPathComponent(kind, isDirectory: true)
}

struct WOption: Decodable {
    let id: String
    let title: String
}

struct WOptions: Decodable {
    let v: Int
    let options: [WOption]
}

/// The version of options files this extension reads.
let optionsVersion = 1

/// widgetOptions are the options the app set for a parameter of a kind (widget.SetOptions), in its order.
func widgetOptions(kind: String, parameter: String) -> [WOption] {
    guard let dir = kindDirectory(kind),
          let data = try? Data(contentsOf: dir.appendingPathComponent("options-\(parameter).json")),
          let options = try? JSONDecoder().decode(WOptions.self, from: data),
          options.v <= optionsVersion
    else { return [] }
    return options.options
}

/// NSGoConfigurationIntent is the intent of a kind with parameters, which Kinds.swift declares: values are the IDs the user picked by parameter.
@available(iOS 17.0, macOS 14.0, *)
protocol NSGoConfigurationIntent: WidgetConfigurationIntent {
    var values: [String: String] { get }
}
