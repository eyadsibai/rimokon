import AppKit

// Talking to a TV from the remote (#188): the microphone key, or v, is held for it, as in the Linux remote, which has the
// same tests (core/internal/contract/linuxapp/voice_test.go). The pipe is a stand-in, so nothing is recorded here, and
// macOS has nothing to ask about.

extension AppTests {
    /// What the pipe of a TV that listens says. Without Info, the test sees when it was taken.
    static let listens: [String: Any] = ["ready": true, "hold_keys": ["UP", "VOICE"], "info": false]

    /// A remote for a TV whose pipe says this, with its keys in their places.
    @MainActor
    static func remote(pipe says: [String: Any]) async throws -> (Shown, RemoteSession) {
        Fake.answer(kind: "androidtv", volume: 12)
        Fake.pipeSays(says)
        let menu = try await opened()
        let (shown, session) = try await remoteWithHolds(menu)
        try await Task.sleep(nanoseconds: 500_000_000)
        return (shown, session)
    }

    @MainActor
    static func shows(_ session: RemoteSession) -> String { "the remote shows \(session.talk?.text ?? "nothing")" }

    /// The key goes down and up again.
    @MainActor
    static func tap(_ session: RemoteSession) throws {
        guard let id = session.press("VOICE") else { throw failure("the key was refused") }
        session.release(id)
    }

    /// The TV is asked as the key goes down, and the remote says how it goes until the key is up. VoiceOver only presses
    /// it, and once more at the end.
    @MainActor
    static func talking() async throws {
        let pipe = try Later()
        defer { pipe.end() }
        let (shown, session) = try await remote(pipe: listens)
        defer { shown.close() }
        guard let key = shown.key("VOICE") else { throw failure("no key to talk with among \(shown.keys())") }
        let tip = RemoteSession.Talk.help + " (v)"
        try await until("what the key is for", in: shown) { shown.takes(tip) == true }
        let middle = key.convert(NSPoint(x: key.bounds.midX, y: key.bounds.midY), to: nil)
        let mouse = { (kind: NSEvent.EventType) -> NSEvent in
            NSEvent.mouseEvent(with: kind, location: middle, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                               windowNumber: shown.number, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)!
        }
        let v = { (kind: NSEvent.EventType, again: Bool) in
            NSApp.sendEvent(NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                             windowNumber: shown.number, context: nil, characters: "v",
                                             charactersIgnoringModifiers: "v", isARepeat: again, keyCode: 9)!)
        }
        let ways: [(String, () -> Void, () -> Void)] = [
            ("the key", { key.mouseDown(with: mouse(.leftMouseDown)) }, { key.mouseUp(with: mouse(.leftMouseUp)) }),
            ("v", { v(.keyDown, false); v(.keyDown, true) }, { v(.keyUp, false) }),
            ("VoiceOver", { _ = shown.press(tip) }, { _ = shown.press(tip) }),
        ]
        for (what, begin, end) in ways {
            let before = Fake.sent().count
            begin()
            try await until("the TV to be asked, with " + what) {
                session.talk == .waiting && Fake.sent().dropFirst(before) == ["hold VOICE"]
            }
            try pipe.says("listening")
            try await until("the TV to listen, with " + what) { session.talk == .listening }
            try await until("that it's said, with " + what, in: shown) { shown.says(RemoteSession.Talk.listening.text) }
            end()
            try await until("the end, with " + what) { Fake.sent().dropFirst(before) == ["hold VOICE", "release VOICE"] }
            try check(session.talk == nil, "after \(what), \(shows(session))")
        }
    }

    /// Why it's over stays there until anything else is done. No key moves for it.
    @MainActor
    static func afterTalking() async throws {
        let pipe = try Later()
        defer { pipe.end() }
        let (shown, session) = try await remote(pipe: listens)
        defer { shown.close() }
        let keys = shown.keys(), pad = shown.pad()
        try tap(session)
        try check(session.talk == nil, "let go, \(shows(session))")
        try pipe.says("tapped")
        try await until("the tap") { session.talk == .tapped }
        if let id = session.press("UP") { session.release(id) }
        try check(session.talk == nil, "after the next key, \(shows(session))")

        let why = "the TV refused to listen. Is another remote talking to it?"
        guard let id = session.press("VOICE") else { throw failure("the key was refused") }
        try pipe.refuses("voice", why)
        try await until("the reason") { session.talk == .failed(why) }
        try await Task.sleep(nanoseconds: 300_000_000)
        try check(shown.keys() == keys && shown.pad() == pad, "the keys move from \(keys) to \(shown.keys()), or the touchpad changes")
        try pipe.says("over") // which comes another way, and may be there later than the reason
        try await pipe.heard(by: session)
        session.release(id)
        try check(session.talk == .failed(why) && session.keyError.isEmpty, "\(shows(session)) and \(session.keyError)")
        session.click()
        try check(session.talk == nil, "after a click on the touchpad, \(shows(session))")
        try pipe.refuses("voice", why)
        try await until("the reason once more") { session.talk == .failed(why) }
        session.move(dx: 40, dy: 0, pxPerMs: 0)
        try await until("the swipe") { Fake.sent().last == "move 36 0" }
        try check(session.talk == nil, "after a swipe on the touchpad, \(shows(session))")

        try pipe.refuses("key", "the TV refused that key")
        try await until("another key's trouble") { session.keyError == "the TV refused that key" }
        try check(session.talk == nil, "for another key's trouble, \(shows(session))")
        let sent = ["hold VOICE", "release VOICE", "key UP", "hold VOICE", "release VOICE", "click", "move 36 0"]
        try await until("all that was pressed") { Fake.sent().count >= sent.count }
        try check(Fake.sent() == sent, "it was sent \(Fake.sent())")
    }

    /// What the pipe says of a press comes a moment later. By then the key may be up, or down again, or the TV gone.
    @MainActor
    static func lateOfTalking() async throws {
        let pipe = try Later()
        defer { pipe.end() }
        let (shown, session) = try await remote(pipe: listens)
        defer { shown.close() }
        try tap(session)
        for how in ["listening", "over"] {
            try pipe.says(how)
            try await pipe.heard(by: session)
            try check(session.talk == nil, "\(how), and the key is up: \(shows(session))")
        }
        try tap(session)
        try check(session.press("VOICE") != nil, "the key was refused")
        try pipe.says("tapped")
        try await pipe.heard(by: session)
        try check(session.talk == .waiting, "tapped, and pressed again: \(shows(session))")
        try pipe.refuses("voice", "no microphone")
        try await until("the reason") { session.talk == .failed("no microphone") }
        guard let pid = Fake.pipe() else { throw failure("no pipe") }
        kill(pid, SIGKILL)
        try await until("the TV to be gone") { !session.connected }
        try check(session.talk == nil, "without its TV, \(shows(session))")
    }

    /// The TV may have heard enough before the key is up. One that's stuck is let go after half a minute. Either is said,
    /// and goes by itself once there was time to read it.
    @MainActor
    static func stopsListening() async throws {
        try check(RemoteSession.longestTalk == 30, "the key may be down for \(RemoteSession.longestTalk) s")
        let pipe = try Later()
        defer { pipe.end(); RemoteSession.longestTalk = 30 }
        let (shown, session) = try await remote(pipe: listens)
        defer { shown.close() }
        guard let id = session.press("VOICE") else { throw failure("the key was refused") }
        for (how, talk) in [("listening", RemoteSession.Talk.listening), ("over", RemoteSession.Talk.over)] {
            try pipe.says(how)
            try await until(how) { session.talk == talk }
        }
        session.release(id)
        try check(session.talk == .over, "let go after that, \(shows(session))")

        RemoteSession.longestTalk = 3
        try check(session.press("VOICE") != nil && session.talk == .waiting, "pressed again, \(shows(session))")
        try pipe.says("listening")
        try await until("the TV to listen") { session.talk == .listening }
        try await until("the stuck key's end") { session.talk == .over }
        try await until("the TV to be told") { Fake.sent() == ["hold VOICE", "release VOICE", "hold VOICE", "release VOICE"] }
        try await until("that to go") { session.talk == nil }

        // VoiceOver never lets go of the key. Its next press after the end is a new one all the same
        RemoteSession.longestTalk = 30
        session.toggleTalk()
        try pipe.says("over")
        try await until("the end, with VoiceOver") { session.talk == .over }
        session.toggleTalk()
        try check(session.talk == .waiting, "pressed again with VoiceOver, \(shows(session))")
        session.toggleTalk()
        try check(session.talk == nil, "and once more, \(shows(session))")
        try await until("the TV to be told of both") { Fake.sent().dropFirst(4) == ["hold VOICE", "release VOICE", "hold VOICE", "release VOICE"] }
    }

    /// A TV that doesn't has no key for it. The others are where they always are.
    @MainActor
    static func doesntListen() async throws {
        var places: [[String: NSRect]] = []
        for (says, there) in [(holds, false), (listens, true)] {
            let (shown, session) = try await remote(pipe: says)
            defer { shown.close() }
            try check(session.listens == there, "its pipe says \(says), and the TV listens: \(session.listens)")
            if !there { try check(session.press("VOICE") == nil && session.talk == nil, "without a TV that listens, \(shows(session))") }
            places.append(shown.keys())
        }
        var keys = places[1]
        guard let key = keys.removeValue(forKey: "VOICE"), let home = keys["HOME"], let ok = keys["ENTER"] else {
            throw failure("no key to talk with among \(keys)")
        }
        try check(keys == places[0], "the key for it moves the others from \(places[0]) to \(keys)")
        try check(abs(key.midX - home.midX) < 1 && abs(key.midY - ok.midY) < 1, "it's at \(key), and not under Home at \(home)")
        try check(Fake.sent().isEmpty, "it was sent \(Fake.sent())")
    }

    /// A remote that closes lets the TV hear what was said last: its pipe has 5 seconds to end, and this one takes 3.
    @MainActor
    static func lastWords() async throws {
        let pipe = try Later()
        defer { pipe.end() }
        try pipe.endsSlowly()
        let (shown, session) = try await remote(pipe: listens)
        defer { shown.close() }
        try check(session.press("VOICE") != nil, "the key was refused")
        try await until("the TV to be asked") { Fake.sent() == ["hold VOICE"] }
        shown.close()
        try await until("the last words") { Fake.sent() == ["hold VOICE", "release VOICE", "it had time"] }
    }
}

/// What the stand-in's pipe says once it's open, when the test has it say so (macFake in mac_app_test.go).
@MainActor
final class Later {
    private let folder = Fake.home + "/later"
    private var said: [String: Int] = [:]

    init() throws {
        try? FileManager.default.removeItem(atPath: folder)
        try FileManager.default.createDirectory(atPath: folder, withIntermediateDirectories: false)
    }

    func end() { try? FileManager.default.removeItem(atPath: folder) }

    /// How talking goes.
    func says(_ how: String) throws { try write("tv", "{\"talk\": \"\(how)\"}") }

    /// Why a command failed.
    func refuses(_ command: String, _ why: String) throws { try write("why", "rimokon: pipe: \(command): \(why)") }

    /// The remote has taken in all that the pipe said so far: it has, once it has this video too.
    func heard(by session: RemoteSession) async throws {
        let n = said["tv", default: 0]
        let title = "video \(n)"
        try write("tv", "{\"playing\": {\"title\": \"\(title)\"}}")
        try await AppTests.until("the remote to hear it all") { session.playingTitle == title }
    }

    func endsSlowly() throws { try Data().write(to: URL(fileURLWithPath: folder + "/slow")) }

    private func write(_ who: String, _ line: String) throws {
        let n = said[who, default: 0]
        said[who] = n + 1
        try Data((line + "\n").utf8).write(to: URL(fileURLWithPath: "\(folder)/\(who)-\(n)"), options: .atomic)
    }
}
