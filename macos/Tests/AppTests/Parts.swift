import AppKit
import ApplicationServices

// SwiftUI draws its own buttons, texts and tips, and AppKit has no views for most of them. VoiceOver finds and presses them
// all the same, and so do the tests.

extension Shown {
    /// What a part answers to a question that NSAccessibility has. SwiftUI's own parts answer without being of that protocol.
    private static func ask(_ part: NSObject, _ question: String) -> Any? {
        let question = Selector(question)
        return part.responds(to: question) ? part.perform(question)?.takeUnretainedValue() : nil
    }

    private static func words(of part: NSObject) -> [String] {
        ["accessibilityLabel", "accessibilityTitle", "accessibilityValue", "accessibilityHelp", "toolTip"]
            .compactMap { ask(part, $0) as? String }.filter { !$0.isEmpty }
    }

    private func parts() -> [NSObject] {
        // SwiftUI makes its parts once somebody has asked the app for its windows, as VoiceOver does. A process may ask itself,
        // without anyone's permission.
        var windows: CFTypeRef?
        _ = AXUIElementCopyAttributeValue(AXUIElementCreateApplication(getpid()), kAXWindowsAttribute as CFString, &windows)
        var found: [NSObject] = [], seen = Set<ObjectIdentifier>()
        var left: [NSObject] = all(NSView.self).reversed()
        while found.count < 5000, let part = left.popLast() {
            guard seen.insert(ObjectIdentifier(part)).inserted else { continue }
            found.append(part)
            left += (Shown.ask(part, "accessibilityChildren") as? [NSObject] ?? []).reversed()
        }
        return found
    }

    /// Whether a name, a text or a tip in the window has these words.
    func says(_ words: String) -> Bool { parts().contains { Shown.words(of: $0).contains { $0.contains(words) } } }

    /// Whether one of them has just these words.
    func has(_ words: String) -> Bool { parts().contains { Shown.words(of: $0).contains(words) } }

    private func button(called name: String) -> NSObject? {
        parts().first { Shown.ask($0, "accessibilityRole") as? String == "AXButton" && Shown.words(of: $0).contains(name) }
    }

    private static func enabled(_ button: NSObject) -> Bool {
        button.responds(to: Selector(("isAccessibilityEnabled"))) && button.value(forKey: "accessibilityEnabled") as? Bool == true
    }

    /// Whether the button with this name or tip takes a press; nil: there's no such button.
    func takes(_ name: String) -> Bool? { button(called: name).map { Shown.enabled($0) } }

    /// Presses the button with this name or tip. Returns whether it took that.
    func press(_ name: String) -> Bool {
        guard let button = button(called: name), Shown.enabled(button) else { return false }
        _ = button.perform(Selector(("accessibilityPerformPress")))
        return true
    }

    /// Whether a text in the window has these words: a tip alone doesn't count.
    func reads(_ words: String) -> Bool {
        parts().contains { part in
            ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"].contains { (Shown.ask(part, $0) as? String)?.contains(words) == true }
        }
    }

    /// What they all say, for a test that misses one.
    func said() -> String {
        let all = parts()
        return "\(all.count) parts: " + all.compactMap { part in
            let words = Shown.words(of: part)
            return words.isEmpty ? nil : "\(Shown.ask(part, "accessibilityRole") as? String ?? "?") \(words)"
        }.joined(separator: ", ")
    }

    /// A key of the keyboard, pressed and let go.
    func keyboard(_ characters: String, _ code: UInt16) {
        for kind in [NSEvent.EventType.keyDown, .keyUp] {
            NSApp.sendEvent(NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                             windowNumber: number, context: nil, characters: characters,
                                             charactersIgnoringModifiers: characters, isARepeat: false, keyCode: code)!)
        }
    }

    /// Puts this into the window's text box, as a paste does.
    func paste(_ text: String) -> Bool {
        guard clickInTheTextBox(), let box = all(NSTextField.self).first(where: \.isEditable)?.currentEditor() as? NSTextView else { return false }
        box.insertText(text, replacementRange: NSRange(location: NSNotFound, length: 0))
        return true
    }
}

extension AppTests {
    /// Waits as the other until does. One that waits for nothing says what the window has.
    @MainActor
    static func until(_ what: String, in shown: Shown, _ condition: () -> Bool) async throws {
        do {
            try await until(what, condition)
        } catch {
            throw failure("\(error.localizedDescription); the window has \(shown.said())")
        }
    }

    /// Presses the button with this name or tip, once it's there and takes that.
    @MainActor
    static func press(_ name: String, in shown: Shown) async throws {
        try await until("the button " + name, in: shown) { shown.press(name) }
    }
}
