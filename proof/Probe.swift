import AppKit
import ApplicationServices
import SwiftUI

// Only on this branch: what a test can see of SwiftUI's own parts of a window, asked in three ways. It fails nothing.

extension AppTests {
    @MainActor
    static func probeRemote() async throws {
        let (shown, _, _) = try await remote()
        defer { shown.close() }
        await probe("the remote")
        say("PROBE Up: " + String(describing: shown.takes("Up (↑)")) + ", pressed: \(shown.press("Up (↑)"))")
        try await Task.sleep(nanoseconds: 1_000_000_000)
        say("PROBE the TV got \(Fake.sent())")
    }

    @MainActor
    static func probeCast() async throws {
        let (shown, caster) = try await castWindow()
        defer { shown.close() }
        Fake.cast(["state": "paused", "title": "Ferries", "waiting": true, "position": 60, "duration": 600])
        try await until("the queue that waits") { caster.status.waiting }
        await probe("the Cast window with a queue that waits")
        say("PROBE Back: " + String(describing: shown.takes("Back 10 seconds")) + ", Next: " + String(describing: shown.takes("Next")))
    }

    @MainActor
    static func probe(_ what: String) async {
        try? await Task.sleep(nanoseconds: 1_000_000_000)
        walk(what + ", without being asked", all: false)
        var windows: CFTypeRef?
        let asked = AXUIElementCopyAttributeValue(AXUIElementCreateApplication(getpid()), kAXWindowsAttribute as CFString, &windows)
        say("PROBE the app's windows, asked by itself: \(asked.rawValue), \(String(describing: windows))")
        walk(what + ", asked by itself", all: true)
        let enhanced = NSAccessibility.Attribute(rawValue: "AXEnhancedUserInterface")
        NSApplication.shared.accessibilitySetValue(true, forAttribute: enhanced)
        try? await Task.sleep(nanoseconds: 1_000_000_000)
        walk(what + ", with the enhanced interface", all: true)
        NSApplication.shared.accessibilitySetValue(false, forAttribute: enhanced)
    }

    @MainActor
    static func walk(_ what: String, all: Bool) {
        var left: [NSObject] = NSApp.windows.filter(\.isVisible).compactMap(\.contentView)
        var found: [NSObject] = [], seen = Set<ObjectIdentifier>()
        while found.count < 3000, let part = left.popLast() {
            guard seen.insert(ObjectIdentifier(part)).inserted else { continue }
            found.append(part)
            let children = Selector(("accessibilityChildren"))
            if part.responds(to: children) { left += part.perform(children)?.takeUnretainedValue() as? [NSObject] ?? [] }
            if let view = part as? NSView { left += view.subviews }
        }
        say("PROBE \(what): \(found.count) parts, \(found.filter { $0 is NSView }.count) of them views")
        guard all else { return }
        for part in found {
            var says: [String] = []
            for name in ["accessibilityRole", "accessibilityLabel", "accessibilityTitle", "accessibilityValue", "accessibilityHelp", "toolTip"] {
                let question = Selector(name)
                guard part.responds(to: question), let answer = part.perform(question)?.takeUnretainedValue() else { continue }
                let text = String(describing: answer)
                if !text.isEmpty { says.append(name.replacingOccurrences(of: "accessibility", with: "") + "=" + text) }
            }
            if part.responds(to: Selector(("isAccessibilityEnabled"))) {
                says.append("enabled=\(part.value(forKey: "accessibilityEnabled") ?? "?")")
            }
            if says.contains(where: { !$0.hasPrefix("Role=") && !$0.hasPrefix("enabled=") }) {
                say("PROBE   \(type(of: part)): " + says.joined(separator: ", "))
            }
        }
    }
}
