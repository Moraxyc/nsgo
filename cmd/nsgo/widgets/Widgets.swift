// The widget extension that nsgo build puts into apps with widgets: it
// draws, with SwiftUI, the timelines the app writes with package widget,
// one directory per kind, timeline.json and its images, in the container
// of the app group they share (NSGoAppGroup in the Info.plist), or on
// macOS in a directory of the user's home (NSGoWidgetsPath), which the
// extension's sandbox lets it read. It runs none of the app's code.
// Kinds.swift, which nsgo build writes, declares the kinds of nsgo.yaml.

import AppIntents
import CryptoKit
import ImageIO
import SwiftUI
import WidgetKit

// MARK: The timeline, as package widget writes it

final class WColor: Decodable {
    let r, g, b, a: Double
    let name: String?
    let dark: WColor?

    func color(_ scheme: ColorScheme) -> Color {
        if scheme == .dark, let dark { return dark.color(.light) }
        switch name {
        case "primary": return .primary
        case "secondary": return .secondary
        case "accent": return .accentColor
        case "clear": return .clear
        default: return Color(.sRGB, red: r, green: g, blue: b, opacity: a)
        }
    }
}

struct WFont: Decodable {
    let size: Double?
    let style: String?
    let weight: Int?
    let design: String?
    let italic: Bool?
    let digits: Bool?
    let smallCaps: Bool?

    var font: Font {
        let design: Font.Design
        switch self.design {
        case "rounded": design = .rounded
        case "serif": design = .serif
        case "monospaced": design = .monospaced
        default: design = .default
        }
        var font: Font
        if let size {
            font = .system(size: size, weight: fontWeight ?? .regular, design: design)
        } else {
            font = .system(textStyle, design: design)
            if let w = fontWeight { font = font.weight(w) }
        }
        if italic == true { font = font.italic() }
        if digits == true { font = font.monospacedDigit() }
        if smallCaps == true { font = font.smallCaps() }
        return font
    }

    var textStyle: Font.TextStyle {
        switch style {
        case "largeTitle": return .largeTitle
        case "title": return .title
        case "title2": return .title2
        case "title3": return .title3
        case "headline": return .headline
        case "subheadline": return .subheadline
        case "callout": return .callout
        case "footnote": return .footnote
        case "caption": return .caption
        case "caption2": return .caption2
        default: return .body
        }
    }

    var fontWeight: Font.Weight? {
        guard let weight else { return nil }
        switch weight {
        case ..<150: return .ultraLight
        case ..<250: return .thin
        case ..<350: return .light
        case ..<450: return .regular
        case ..<550: return .medium
        case ..<650: return .semibold
        case ..<750: return .bold
        case ..<850: return .heavy
        default: return .black
        }
    }
}

final class WNode: Decodable {
    let t: String
    let text, symbol, image, darkImage: String?
    let cover: Bool?
    let accentedRendering: String?
    let date: Double?
    let dateStyle: String?
    let effect, transition: String?
    let value, start, end: Double?
    let children: [WNode]?
    let gap: Double?
    let items, justify: String?
    let font: WFont?
    let color, bg: WColor?
    let padding: [Double]?
    let width, height: Double?
    let fillW, fillH: Bool?
    let radius: Double?
    let link: String?
    let maxLines: Int?
    let minScale: Double?
    let textAlign: String?
    let accent: Bool?
    let action: String?

    func imageName(for scheme: ColorScheme) -> String? {
        (scheme == .dark ? darkImage : nil) ?? image
    }
}

struct WEntry: Decodable {
    let date: Double
    let view: WNode?
    let families: [String: WNode]?
    let bg: WNode?
    let familyBgs: [String: WNode]?
    let url: String?

    func background(for family: String) -> WNode? {
        familyBgs?[family] ?? bg
    }
}

struct WTimeline: Decodable {
    let v: Int
    let entries: [WEntry]
}

/// The version of timelines this extension reads.
let timelineVersion = 1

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

// MARK: Configurations

/// configurationDirectory names the directory of a configuration's timeline in its kind's, as package widget does: "" for no parameter picked, else c- and the first half of the SHA-256 of each picked parameter by name, in byte order, as its name and ID, each its length in UTF-8 bytes, ':' and its bytes.
func configurationDirectory(_ values: [String: String]) -> String {
    let picked = values.filter { !$0.value.isEmpty }.sorted { $0.key.utf8.lexicographicallyPrecedes($1.key.utf8) }
    if picked.isEmpty { return "" }
    var data = Data()
    for (name, id) in picked {
        for s in [name, id] {
            data.append(contentsOf: Array("\(s.utf8.count):".utf8))
            data.append(contentsOf: Array(s.utf8))
        }
    }
    return "c-" + SHA256.hash(data: data).prefix(16).map { String(format: "%02x", $0) }.joined()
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

/// NSGoIntentProvider gives the widgets of a kind with parameters the timeline of their configuration.
@available(iOS 17.0, macOS 14.0, *)
struct NSGoIntentProvider<I: NSGoConfigurationIntent>: AppIntentTimelineProvider {
    typealias Intent = I
    let kind: String

    func placeholder(in context: Context) -> NSGoEntry { NSGoProvider(kind: kind).current() }

    func snapshot(for configuration: I, in context: Context) async -> NSGoEntry {
        NSGoProvider(kind: kind, configuration: configuration.values).current()
    }

    func timeline(for configuration: I, in context: Context) async -> Timeline<NSGoEntry> {
        NSGoProvider(kind: kind, configuration: configuration.values).timeline()
    }
}

// MARK: Timelines

struct NSGoEntry: TimelineEntry {
    let date: Date
    let entry: WEntry?
    let dir: URL?
}

struct NSGoProvider: TimelineProvider {
    let kind: String
    /// configuration is what the user picked for the kind's parameters; its timeline, when the app wrote one, takes the kind's place.
    var configuration: [String: String] = [:]

    func load() -> [NSGoEntry] {
        guard let kindDir = kindDirectory(kind) else { return [] }
        let sub = configurationDirectory(configuration)
        for dir in sub.isEmpty ? [kindDir] : [kindDir.appendingPathComponent(sub, isDirectory: true), kindDir] {
            if let data = try? Data(contentsOf: dir.appendingPathComponent("timeline.json")),
               let timeline = try? JSONDecoder().decode(WTimeline.self, from: data),
               timeline.v <= timelineVersion {
                return timeline.entries.map { NSGoEntry(date: Date(timeIntervalSince1970: $0.date), entry: $0, dir: dir) }
            }
        }
        return []
    }

    /// current is the entry showing now: the last whose date passed.
    func current() -> NSGoEntry {
        let entries = load()
        let now = Date()
        return entries.last(where: { $0.date <= now }) ?? entries.first ?? NSGoEntry(date: now, entry: nil, dir: nil)
    }

    func placeholder(in context: Context) -> NSGoEntry { current() }

    func getSnapshot(in context: Context, completion: @escaping (NSGoEntry) -> Void) {
        completion(current())
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<NSGoEntry>) -> Void) {
        completion(timeline())
    }

    func timeline() -> Timeline<NSGoEntry> {
        let entries = load()
        // The app reloads the timeline as it writes another.
        return Timeline(entries: entries.isEmpty ? [NSGoEntry(date: Date(), entry: nil, dir: nil)] : entries, policy: .never)
    }
}

// MARK: Views

func familyName(_ family: WidgetFamily) -> String {
    switch family {
    case .systemSmall: return "small"
    case .systemMedium: return "medium"
    case .systemLarge: return "large"
    default:
        break
    }
    if #available(iOS 15.0, macOS 14.0, *), family == .systemExtraLarge { return "extra_large" }
    #if os(iOS)
    if #available(iOS 16.0, *) {
        switch family {
        case .accessoryCircular: return "circular"
        case .accessoryRectangular: return "rectangular"
        case .accessoryInline: return "inline"
        default: break
        }
    }
    #endif
    return ""
}

/// families returns the families of nsgo.yaml this system has.
func families(_ names: [String]) -> [WidgetFamily] {
    var out: [WidgetFamily] = []
    for name in names {
        switch name {
        case "small": out.append(.systemSmall)
        case "medium": out.append(.systemMedium)
        case "large": out.append(.systemLarge)
        case "extra_large":
            if #available(iOS 15.0, macOS 14.0, *) { out.append(.systemExtraLarge) }
        default:
            #if os(iOS)
            if #available(iOS 16.0, *) {
                switch name {
                case "circular": out.append(.accessoryCircular)
                case "rectangular": out.append(.accessoryRectangular)
                case "inline": out.append(.accessoryInline)
                default: break
                }
            }
            #endif
        }
    }
    return out
}

/// legacyFamilies are the families of a kind with parameters before iOS 17 and macOS 14, whose widgets have none, and none after, where its configurable form takes its place.
func legacyFamilies(_ names: [String]) -> [WidgetFamily] {
    if #available(iOS 17.0, macOS 14.0, *) { return [] }
    return families(names)
}

struct NSGoEntryView: View {
    let entry: NSGoEntry
    let name: Text
    let description: Text
    let hasDescription: Bool
    @Environment(\.widgetFamily) var family
    @Environment(\.colorScheme) var scheme

    var body: some View {
        let bg = entry.entry?.background(for: familyName(family))
        content
            .widgetBackground(bg.map { NodeView(node: $0, dir: entry.dir) })
            .widgetURL(entry.entry?.url.flatMap { URL(string: $0) })
    }

    @ViewBuilder var content: some View {
        if let e = entry.entry, let node = e.families?[familyName(family)] ?? e.view {
            NodeView(node: node, dir: entry.dir)
        } else {
            // The placeholder, until the app writes a timeline.
            VStack(alignment: .leading, spacing: 4) {
                name.font(.headline)
                if hasDescription {
                    description.font(.caption).foregroundColor(.secondary)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }
}

extension View {
    /// widgetBackground fills the widget behind its content, past the
    /// margins the system keeps around it from iOS 17 and macOS 14, which
    /// earlier systems leave to the widget.
    @ViewBuilder func widgetBackground<B: View>(_ background: B?) -> some View {
        if #available(iOS 17.0, macOS 14.0, *) {
            if let background {
                containerBackground(for: .widget) { background }
            } else {
                containerBackground(for: .widget) { Color.clear.background(.background) }
            }
        } else {
            padding()
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(background)
        }
    }

    @ViewBuilder func modify<V: View>(_ when: Bool, _ fn: (Self) -> V) -> some View {
        if when { fn(self) } else { self }
    }
}

func alignment(_ s: String?) -> (HorizontalAlignment, VerticalAlignment) {
    switch s {
    case "start": return (.leading, .top)
    case "end": return (.trailing, .bottom)
    default: return (.center, .center)
    }
}

struct NodeView: View {
    let node: WNode
    let dir: URL?
    @Environment(\.colorScheme) var scheme
    @Environment(\.nsgoActivity) var activity

    var children: [WNode] { node.children ?? [] }
    var gap: CGFloat? { node.gap.map { CGFloat($0) } }

    /// frameAlignment places the content of a view larger than it: across
    /// and along its axis, which is a row's horizontal, else vertical.
    var frameAlignment: Alignment {
        let across = alignment(node.items), along = alignment(node.justify)
        if node.t == "row" { return Alignment(horizontal: along.0, vertical: across.1) }
        return Alignment(horizontal: across.0, vertical: along.1)
    }

    var body: some View {
        let radius = CGFloat(node.radius ?? 0)
        let p = node.padding ?? [0, 0, 0, 0]
        return content
            .modify(node.font != nil) { $0.font(node.font!.font) }
            .foregroundColor(node.color.map { $0.color(scheme) })
            .lineLimit(node.maxLines)
            .minimumScaleFactor(CGFloat(node.minScale ?? 1))
            .multilineTextAlignment(textAlignment)
            .padding(EdgeInsets(top: p[0], leading: p[3], bottom: p[2], trailing: p[1]))
            .frame(width: node.width.map { CGFloat($0) }, height: node.height.map { CGFloat($0) })
            .frame(maxWidth: node.fillW == true && node.width == nil ? .infinity : nil,
                   maxHeight: node.fillH == true && node.height == nil ? .infinity : nil,
                   alignment: frameAlignment)
            .background(node.bg.map { RoundedRectangle(cornerRadius: radius, style: .continuous).fill($0.color(scheme)) })
            .modify(radius > 0) { $0.clipShape(RoundedRectangle(cornerRadius: radius, style: .continuous)) }
            .modify(node.accent == true) { view in
                Group {
                    if #available(iOS 16.0, macOS 13.0, *) { view.widgetAccentable() } else { view }
                }
            }
            .modify(node.t == "button") { $0.pressed(activity: activity, action: node.action) }
            .linked(node.link)
    }

    var textAlignment: TextAlignment {
        switch node.textAlign {
        case "center": return .center
        case "end": return .trailing
        default: return .leading
        }
    }

    @ViewBuilder var content: some View {
        switch node.t {
        case "text":
            text(Text(node.text ?? ""))
        case "symbol":
            symbol
        case "image":
            let name = node.imageName(for: scheme)
            ImageNode(url: dir.flatMap { d in name.map { d.appendingPathComponent($0) } },
                      cover: node.cover == true,
                      accentedRendering: node.accentedRendering)
        case "date":
            text(dateText)
        case "column", "button":
            VStack(alignment: alignment(node.items).0, spacing: gap) {
                ForEach(children.indices, id: \.self) { NodeView(node: children[$0], dir: dir) }
            }
        case "row":
            HStack(alignment: alignment(node.items).1, spacing: gap) {
                ForEach(children.indices, id: \.self) { NodeView(node: children[$0], dir: dir) }
            }
        case "stack":
            ZStack(alignment: Alignment(horizontal: alignment(node.items).0, vertical: alignment(node.items).1)) {
                ForEach(children.indices, id: \.self) { NodeView(node: children[$0], dir: dir) }
            }
        case "spacer":
            Spacer(minLength: 0)
        case "divider":
            Divider()
        case "rectangle":
            RoundedRectangle(cornerRadius: CGFloat(node.radius ?? 0), style: .continuous)
                .fill(node.color?.color(scheme) ?? .clear)
        case "progress":
            progress
                .frame(height: node.height == nil ? 4 : nil)
        case "gauge":
            progress
                .frame(width: node.width == nil && node.fillW != true ? 44 : nil,
                       height: node.height == nil && node.fillH != true ? 44 : nil)
        default:
            EmptyView()
        }
    }

    @ViewBuilder func text(_ content: Text) -> some View {
        if #available(iOS 17.0, macOS 14.0, *) {
            switch node.transition {
            case "numericText": content.contentTransition(.numericText())
            case "interpolate": content.contentTransition(.interpolate)
            default: content
            }
        } else {
            content
        }
    }

    @ViewBuilder var symbol: some View {
        let name = node.symbol ?? "questionmark"
        let image = Image(systemName: name)
        if #available(iOS 17.0, macOS 14.0, *) {
            switch node.effect {
            case "pulse": image.symbolEffect(.pulse)
            case "variableColor": image.symbolEffect(.variableColor.iterative)
            case "bounce": image.symbolEffect(.bounce, value: name)
            case "replace": image.contentTransition(.symbolEffect(.replace))
            default: image
            }
        } else {
            image
        }
    }

    @ViewBuilder var progress: some View {
        if #available(iOS 16.1, macOS 13.0, *), let start = node.start, let end = node.end, start < end {
            let interval = Date(timeIntervalSince1970: start)...Date(timeIntervalSince1970: end)
            let timer = ProgressView(timerInterval: interval, countsDown: false)
                .labelsHidden()
                .tint(node.color?.color(scheme) ?? .primary)
            if node.t == "gauge" {
                timer.progressViewStyle(.circular)
            } else {
                timer.progressViewStyle(.linear)
            }
        } else if node.t == "gauge" {
            ProgressRing(value: node.value ?? 0)
        } else {
            ProgressBar(value: node.value ?? 0)
        }
    }

    var dateText: Text {
        let date = Date(timeIntervalSince1970: node.date ?? 0)
        switch node.dateStyle {
        case "date": return Text(date, style: .date)
        case "relative": return Text(date, style: .relative)
        case "offset": return Text(date, style: .offset)
        case "timer": return Text(date, style: .timer)
        default: return Text(date, style: .time)
        }
    }
}

/// ProgressBar and ProgressRing are drawn in the foreground color, which
/// shapes fill with, as SwiftUI's progress views are not drawn the same in
/// every widget.
struct ProgressBar: View {
    let value: Double

    var body: some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Capsule().opacity(0.2)
                Capsule().frame(width: g.size.width * CGFloat(min(max(value, 0), 1)))
            }
        }
    }
}

struct ProgressRing: View {
    let value: Double

    var body: some View {
        GeometryReader { g in
            let line = max(3, min(g.size.width, g.size.height) * 0.12)
            ZStack {
                Circle().stroke(lineWidth: line).opacity(0.2)
                Circle()
                    .trim(from: 0, to: CGFloat(min(max(value, 0), 1)))
                    .stroke(style: StrokeStyle(lineWidth: line, lineCap: .round))
                    .rotationEffect(.degrees(-90))
            }
            .padding(line / 2)
        }
        .aspectRatio(1, contentMode: .fit)
    }
}

/// nsgoActivity is the ID of the Live Activity a view shows in, whose
/// buttons say it to the app.
private struct ActivityKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

extension EnvironmentValues {
    var nsgoActivity: String? {
        get { self[ActivityKey.self] }
        set { self[ActivityKey.self] = newValue }
    }
}

extension View {
    /// pressed makes the view a button that runs action in the app, in a widget or Live Activity on systems with interactive widgets.
    @ViewBuilder func pressed(activity: String?, action: String?) -> some View {
        if #available(iOS 17.0, macOS 14.0, *), let action {
            Button(intent: NSGoActionIntent(activity: activity ?? "", action: action)) {
                self.contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        } else {
            self
        }
    }

    @ViewBuilder func linked(_ link: String?) -> some View {
        if let link, let url = URL(string: link) {
            Link(destination: url) { self }
        } else {
            self
        }
    }
}

/// ImageNode draws an image read at the size widgets show, which bounds
/// the memory of widgets: no larger than 1024 pixels across.
struct ImageNode: View {
    let url: URL?
    let cover: Bool
    let accentedRendering: String?

    var body: some View {
        if let image = url.flatMap(thumbnail) {
            let img = rendered(Image(decorative: image, scale: 1).resizable())
            if cover {
                Color.clear.overlay(img.scaledToFill()).clipped()
            } else {
                img.scaledToFit()
            }
        } else {
            Color.clear
        }
    }

    @ViewBuilder func rendered(_ image: Image) -> some View {
        if #available(iOS 18.0, macOS 15.0, *) {
            switch accentedRendering {
            case "accented": image.widgetAccentedRenderingMode(.accented)
            case "desaturated": image.widgetAccentedRenderingMode(.desaturated)
            case "accentedDesaturated": image.widgetAccentedRenderingMode(.accentedDesaturated)
            case "fullColor": image.widgetAccentedRenderingMode(.fullColor)
            default: image
            }
        } else {
            image
        }
    }

    func thumbnail(_ url: URL) -> CGImage? {
        guard let source = CGImageSourceCreateWithURL(url as CFURL, nil) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: 1024,
        ]
        return CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary)
    }
}
