package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestWidgetActionIntent executes the shipping intent, including a press received before Go installs its callback and the updates it must await. A real widget click remains a separate system-host acceptance check.
func TestWidgetActionIntent(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs Xcode and macOS App Intents")
	}
	if err := exec.Command("xcrun", "--find", "swiftc").Run(); err != nil {
		t.Skip("needs Xcode's swiftc")
	}
	dir := t.TempDir()
	source, err := widgetSources.ReadFile("widgets/Actions.swift")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Actions.swift"), source, 0o600); err != nil {
		t.Fatal(err)
	}
	const harness = `import Foundation

enum Receipt {
    static let lock = NSLock()
    static var presses: [String] = []
    static var updated = false
}

@main struct Verify {
    static func main() async throws {
        let early = Task { try await NSGoActionIntent(activity: "", action: "widget").perform() }
        let deadline = Date().addingTimeInterval(3)
        while Presses.lock.withLock({ Presses.waiting.isEmpty }) && Date() < deadline {
            try await Task.sleep(nanoseconds: 1_000_000)
        }
        precondition(Presses.lock.withLock { Presses.waiting.count == 1 })
        precondition(Receipt.lock.withLock { Receipt.presses.isEmpty })
        nsgoActivityListen { event, id, action in
            precondition(event == 1)
            Receipt.lock.withLock {
                Receipt.presses.append(String(cString: id) + ":" + String(cString: action))
            }
            Presses.run {
                try? await Task.sleep(nanoseconds: 50_000_000)
                Receipt.lock.withLock { Receipt.updated = true }
            }
        }
        _ = try await early.value
        precondition(Receipt.lock.withLock { Receipt.presses == [":widget"] && Receipt.updated })
        _ = try await NSGoActionIntent(activity: "activity-id", action: "activity").perform()
        precondition(Receipt.lock.withLock { Receipt.presses == [":widget", "activity-id:activity"] })
        print("widget and activity intents reached the callback and awaited updates")
    }
}
`
	if err := os.WriteFile(filepath.Join(dir, "Verify.swift"), []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "verify")
	cmd := exec.CommandContext(t.Context(), "xcrun", "--sdk", "macosx", "swiftc", "-parse-as-library", "-swift-version", "5", "-DNSGO_APP", filepath.Join(dir, "Actions.swift"), filepath.Join(dir, "Verify.swift"), "-o", program)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile native intent: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), program).CombinedOutput(); err != nil {
		t.Fatalf("run native intent: %v\n%s", err, out)
	}
}

// TestWidgetConfigurationNative runs the extension's reading of what package widget writes: the directory of a configuration's timeline, which widget's TestConfigurationDir pins to the same values, and the options of a parameter; and the library's writing of what package widget reads, the placed widgets and the picks of their intents.
func TestWidgetConfigurationNative(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs Xcode")
	}
	if err := exec.Command("xcrun", "--find", "swiftc").Run(); err != nil {
		t.Skip("needs Xcode's swiftc")
	}
	dir := t.TempDir()
	var files []string
	for _, name := range []string{"Widgets.swift", "Configurations.swift", "Actions.swift", "Reload.swift"} {
		source, err := widgetSources.ReadFile("widgets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, filepath.Join(dir, name))
		if err := os.WriteFile(files[len(files)-1], source, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := &project{ID: "dev.example.app", Widgets: []widgetKind{{Kind: "cluster", Parameters: []widgetParameter{{Name: "cluster"}, {Name: "view"}}}}}
	files = append(files, filepath.Join(dir, "KindIntents.swift"))
	if err := os.WriteFile(files[len(files)-1], []byte(kindIntentsSwift(p, false)), 0o600); err != nil {
		t.Fatal(err)
	}
	const harness = `import Foundation
import SwiftUI

@main struct Verify {
    static func main() throws {
        precondition(configurationDirectory([:]) == "")
        precondition(configurationDirectory(["cluster": ""]) == "")
        precondition(configurationDirectory(["cluster": "prod"]) == "c-b622f949886a8b93e69a601a66b365a3")
        precondition(configurationDirectory(["mode": "daily", "cluster": "prod-東京", "unset": ""]) == "c-a6a2bb02246deb525214ce0ad995bc69")
        let data = Data(#"{"v":1,"options":[{"id":"prod","title":"Production"},{"id":"staging","title":"staging"}]}"#.utf8)
        let options = try JSONDecoder().decode(WOptions.self, from: data)
        precondition(options.options.map(\.id) == ["prod", "staging"] && options.options[0].title == "Production")
        let timeline = Data(#"{"v":1,"entries":[{"date":1,"view":{"t":"row","children":[{"t":"symbol","symbol":"star","effect":"bounce"},{"t":"text","text":"3","transition":"numericText"},{"t":"gauge","start":0,"end":3.5,"value":0.2},{"t":"progress","value":0.4},{"t":"image","image":"img-00000000000000000000000000000001","darkImage":"img-00000000000000000000000000000002","cover":true,"accentedRendering":"accentedDesaturated"},{"t":"image","image":"img-00000000000000000000000000000003"}]},"bg":{"t":"image","image":"img-00000000000000000000000000000004","cover":true},"familyBgs":{"medium":{"t":"image","image":"img-00000000000000000000000000000005","darkImage":"img-00000000000000000000000000000006","cover":true,"accentedRendering":"fullColor"}}}]}"#.utf8)
        let decoded = try JSONDecoder().decode(WTimeline.self, from: timeline)
        precondition(decoded.v == timelineVersion)
        let entry = decoded.entries[0]
        let nodes = entry.view!.children!
        precondition(nodes[0].effect == "bounce" && nodes[1].transition == "numericText")
        precondition(nodes[2].start == 0 && nodes[2].end == 3.5 && nodes[2].value == 0.2)
        precondition(nodes[3].start == nil && nodes[3].end == nil && nodes[3].value == 0.4)
        precondition(nodes[4].imageName(for: .light) == "img-00000000000000000000000000000001")
        precondition(nodes[4].imageName(for: .dark) == "img-00000000000000000000000000000002")
        precondition(nodes[4].accentedRendering == "accentedDesaturated")
        precondition(nodes[5].imageName(for: .light) == "img-00000000000000000000000000000003")
        precondition(nodes[5].imageName(for: .dark) == "img-00000000000000000000000000000003")
        precondition(entry.background(for: "small")?.image == "img-00000000000000000000000000000004")
        precondition(entry.background(for: "medium")?.imageName(for: .light) == "img-00000000000000000000000000000005")
        precondition(entry.background(for: "medium")?.imageName(for: .dark) == "img-00000000000000000000000000000006")
        precondition(entry.background(for: "medium")?.accentedRendering == "fullColor")
        if #available(macOS 14.0, *) {
            var intent = NSGoIntent0()
            precondition(intent.values.isEmpty)
            intent.p0 = NSGoOption0_0(id: "prod-東京", title: "Production")
            precondition(intent.values == ["cluster": "prod-東京"])
            let placed = try JSONEncoder().encode([PlacedWidget(kind: "cluster", configuration: intent.values)])
            let read = try JSONSerialization.jsonObject(with: placed) as! [[String: Any]]
            precondition(read[0]["kind"] as? String == "cluster" && read[0]["configuration"] as? [String: String] == ["cluster": "prod-東京"])
        }
        precondition(PlacedWidget(kind: "cluster:static", configuration: [:]).kind == "cluster")
        print("configurations, options and timelines read as package widget writes them")
    }
}
`
	files = append(files, filepath.Join(dir, "Verify.swift"))
	if err := os.WriteFile(files[len(files)-1], []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "verify")
	args := append([]string{"--sdk", "macosx", "swiftc", "-parse-as-library", "-swift-version", "5", "-o", program}, files...)
	if out, err := exec.CommandContext(t.Context(), "xcrun", args...).CombinedOutput(); err != nil {
		t.Fatalf("compile the extension's sources: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), program).CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
}
