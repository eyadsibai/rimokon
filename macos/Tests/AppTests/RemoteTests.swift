import AppKit
import SwiftUI

// The remote's keys and what its buttons say of them, a TV that takes its volume in steps, and how long an error and a list of
// apps last (#792).

extension AppTests {
    /// The list of the keys opens with ? and with the round i, whatever the TV, and Esc closes it. The key i is the TV's own
    /// Info: it's in the list, and is sent, where the TV has something for it.
    @MainActor
    static func keysListed() async throws {
        let menu = try await opened()
        for info in [true, false] {
            Fake.pipeSays(["ready": true, "info": info, "hold_keys": info ? ["VOICE"] : [String]()])
            let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
            defer { shown.close() }
            let session = try await connected(shown)
            try await until("the TV's word on Info and its microphone") { session.tvInfo == info && session.listens == info }
            for round in [false, true] {
                if round { try await press("Keyboard shortcuts (?)", in: shown) } else { shown.keyboard("?", 44) }
                try await until("the list", in: shown) { shown.says("Touchpad without holding a button") }
                try check(shown.says("TV info") == info, "of a TV \(info ? "with" : "without") Info it lists \(shown.said())")
                try check(shown.has("v") == info, "of a TV that \(info ? "listens" : "doesn't listen") it lists \(shown.said())")
                shown.keyboard("\u{1B}", 53)
                try await until("the list to close", in: shown) { !shown.says("Touchpad without holding a button") }
            }
            let before = Fake.sent().count
            shown.keyboard("i", 34)
            shown.keyboard("h", 4)
            try await until("Home") { Fake.sent().count > before && Fake.sent().last == "key HOME" }
            let sent = Array(Fake.sent().dropFirst(before))
            try check(sent == (info ? ["key INFO", "key HOME"] : ["key HOME"]), "the keys i and h sent \(sent)")
        }
        // While there's no connection the key i does nothing, and isn't in the list
        Fake.hold("pipe")
        defer { Fake.letGo("pipe") }
        let waits = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
        defer { waits.close() }
        try await until("a connection that takes a while", in: waits) { Fake.held("pipe") && waits.says("Connecting…") }
        waits.keyboard("?", 44)
        try await until("the list", in: waits) { waits.says("Touchpad without holding a button") }
        try check(!waits.says("TV info"), "without a connection it lists \(waits.said())")
    }

    /// The remote of the living room's LG, connected, with its Store and its session.
    @MainActor
    static func remote() async throws -> (Shown, Store, RemoteSession) {
        Fake.pipeSays(["volume": 12, "muted": false])   // as rimokon status has it
        let menu = try await opened()
        let store = try await opened(polls: false)
        let shown = Shown(RemoteView(menuStore: menu).environmentObject(store).environmentObject(Caster(store: menu)))
        return (shown, store, try await connected(shown))
    }

    /// The tip of a button names the key of the keyboard that does the same, and that key does. The TV's own volume has none.
    @MainActor
    static func keysNamed() async throws {
        let (shown, store, _) = try await remote()
        defer { shown.close() }
        let keys: [(tip: String, characters: String, code: UInt16, sends: String)] = [
            ("Up (↑)", "\u{F700}", 126, "key UP"), ("Down (↓)", "\u{F701}", 125, "key DOWN"),
            ("Left (←)", "\u{F702}", 123, "key LEFT"), ("Right (→)", "\u{F703}", 124, "key RIGHT"),
            ("OK (Return)", "\r", 36, "key ENTER"), ("Home (h)", "h", 4, "key HOME"), ("Back (Delete)", "\u{7F}", 51, "key BACK"),
        ]
        for key in keys {
            let before = Fake.sent().count
            try await press(key.tip, in: shown)
            shown.keyboard(key.characters, key.code)
            try await until("the button \(key.tip) and its key") { Fake.sent().count >= before + 2 }
            let sent = Array(Fake.sent().dropFirst(before))
            try check(sent == [key.sends, key.sends], "the button \(key.tip) and its key sent \(sent)")
        }
        for (tip, sends) in [("TV volume down", "key VOLUMEDOWN"), ("Mute the TV", "key MUTE"), ("TV volume up", "key VOLUMEUP")] {
            try await press(tip, in: shown)
            try await until(tip) { Fake.sent().last == sends }
        }
        // These two say what the next press does
        try await press("Pause (Space)", in: shown)
        try await until("the pause") { Fake.sent().last == "key PAUSE" }
        try await until("Play (Space)", in: shown) { shown.takes("Play (Space)") == true }
        shown.keyboard(" ", 49)
        try await until("the film to go on") { Fake.sent().last == "key PLAY" }
        for (tip, does) in [("Mute (m)", "mute"), ("Unmute (m)", "unmute")] {
            try await until(tip, in: shown) { shown.takes(tip) == true }
            Fake.answer(volume: 12, muted: does == "mute")   // as the TV has it after that
            if does == "mute" { try check(shown.press(tip), "\(tip) takes no press") } else { shown.keyboard("m", 46) }
            try await until(does) { Fake.actions().last == "-t =living " + does && settled(store) }
        }
    }

    /// The switch and the slider name their keys too.
    @MainActor
    static func keysOfSwitchAndSlider() async throws {
        let (shown, store, _) = try await remote()
        defer { shown.close() }
        for (tip, sends) in [("Turn the TV off (p)", "tv off"), ("Turn the TV on (p)", "tv on")] {
            try await until(tip, in: shown) { shown.says(tip) }
            shown.keyboard("p", 35)
            try await until(sends) { Fake.actions().last == sends && settled(store) }
        }
        try await until("the volume's tip", in: shown) { shown.says("Volume (+ / −)") }
        for (key, code, step) in [("+", UInt16(24), 5.0), ("-", UInt16(27), -5.0)] {
            let sends = "-t =living vol \(Int(store.volume + step))"
            shown.keyboard(key, code)
            try await until("the volume by " + key) { Fake.actions().last == sends && settled(store) }
        }
    }

    /// A Roku takes its volume in steps and has no level to show. Nothing is cast to it, and its screen can't be seen from here.
    @MainActor
    static func volumeInSteps() async throws {
        try Fake.withARoku()
        let menu = try await opened()
        let store = try await opened(polls: false)
        let caster = Caster(store: menu)
        for (what, view, its) in [
            ("the panel", AnyView(PanelView().environmentObject(menu).environmentObject(caster)), menu),
            ("the remote", AnyView(RemoteView(menuStore: menu).environmentObject(store).environmentObject(caster)), store),
        ] {
            let shown = Shown(view)
            defer { shown.close() }
            Fake.clear()
            try await press("Volume up", in: shown)
            try await until("a step up in " + what) { Fake.actions() == ["-t =living vol up"] && settled(its) }
            try await press("Volume down", in: shown)
            try await until("a step down in " + what) { Fake.actions() == ["-t =living vol up", "-t =living vol down"] && settled(its) }
            try check(shown.all(NSSlider.self).isEmpty, "\(what) has a level to set")
            try check(!shown.says("See the TV's screen"), "\(what) offers a look at the TV's screen")
        }
        let cast = Shown(CastView().environmentObject(menu).environmentObject(caster), size: NSSize(width: 860, height: 560))
        defer { cast.close() }
        try await until("the TVs to cast to") { caster.castable == ["den", "attic"] }
    }

    /// The remote's window says why its TV can't be controlled. Where the status doesn't know why, the connection's own words say more.
    @MainActor
    static func whyInTheWindow() async throws {
        let menu = try await opened()
        Fake.pipeFails("rimokon: the adapter is in use")
        for (why, says) in [("not_paired", WhyNot.notPaired.line), ("other", "rimokon: the adapter is in use")] {
            Fake.says(tv: Fake.den(volume: nil, why: why))
            let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
            defer { shown.close() }
            try await until(says, in: shown) { shown.says(says) }
        }
    }

    /// Why an action failed is said until the next one begins, whichever that is.
    @MainActor
    static func errorsEnd() async throws {
        let (shown, store, session) = try await remote()
        defer { shown.close() }
        let caster = Caster(store: store)
        let why = "the app isn't on this TV"
        let next: [(String, () -> Void)] = [
            ("a key", { session.key("HOME") }),
            ("a search", { session.searchYouTube("ferries") }),
            ("a search on the TV", { session.searchYouTubeOnTV("ferries") }),
            ("a video", { session.playYouTube("dQw4w9WgXcQ") }),
            ("a link", { session.playLink("https://example.com/ferries.mp4") }),
            ("a link without a video", { session.playLink("https://www.youtube.com/@ferries") }),
            ("a button of the cast", { caster.command(["next"]) }),
            ("a file", { caster.cast(["play"], ["/films/ferries.mp4"]) }),
            ("a file that can't be cast", { caster.cast(["play"], ["/films/fer\nries.mp4"]) }),
            ("a video from the Cast window", { caster.playYouTube("https://youtu.be/dQw4w9WgXcQ") }),
        ]
        for (what, begins) in next {
            store.actionError.failed(why)
            try check(session.line(store) == why, "before \(what) it says \(session.line(store))")
            begins()
            try check(store.actionError.shown().isEmpty, "\(what) leaves the error of the action before")
        }
        store.actionError.failed(why)
        try await until("the error", in: shown) { shown.says(why) }
        try await press("See the TV's screen", in: shown)
        try await until("the TV's screen") { Fake.actions().contains("tv peek") }
        try check(store.actionError.shown().isEmpty, "a look at the TV's screen leaves the error of the action before")
        try await until("the error's end", in: shown) { !shown.says(why) }
    }

    /// While a TV doesn't answer nobody can tell which apps it has. They're asked for again once it does, and not with each
    /// status after that. A list asked for while another is made comes after it, as that one may be the old one.
    @MainActor
    static func appsAskedAgain() async throws {
        let list = { (apps: [String]) in
            let rows: [[String: Any]] = apps.map { ["id": $0, "label": $0, "available": true] }
            Fake.write("apps.json", ["checked": false, "apps": rows] as [String: Any])
        }
        let asks = { Fake.calls().filter { $0 == "-t =living apps --json" }.count }
        list(["Netflix"])
        Fake.says(tv: Fake.den(volume: nil, why: "unreachable"))
        let store = try await opened(polls: false)
        store.watching += 1
        defer { store.watching -= 1 }
        try await until("the apps without the TV") { store.apps.map(\.label) == ["Netflix"] }
        for _ in 0..<3 { try await asked(store) }
        try await Task.sleep(nanoseconds: 300_000_000)
        try check(asks() == 1, "a TV that doesn't answer is asked for its apps \(asks()) times")

        list(["Netflix", "Plex"])
        Fake.says(tv: Fake.den(volume: 12))
        try await asked(store)
        try await until("the apps with the TV") { store.apps.map(\.label) == ["Netflix", "Plex"] }
        for _ in 0..<3 { try await asked(store) }
        try await Task.sleep(nanoseconds: 300_000_000)
        try check(asks() == 2, "a TV that answers and doesn't list its apps is asked for them \(asks() - 1) times")

        Fake.hold("apps")
        defer { Fake.letGo("apps") }
        store.refreshApps(force: true)
        try await until("another list to be made") { Fake.held("apps") }
        store.refreshApps(force: true)
        store.refreshApps(force: true)
        Fake.letGo("apps")
        try await until("the one asked for meanwhile") { asks() == 4 }
        try await Task.sleep(nanoseconds: 300_000_000)
        try check(asks() == 4, "asked for twice meanwhile, the list is made \(asks() - 3) times")
    }
}

extension Fake {
    /// What rimokon status says that a kind of TV can do, of the TV and in the list of the TVs: as the program has it, in a file
    /// that TestMacApp puts there.
    static func kind(_ kind: String) throws -> (tv: [String: Any], row: [String: Any]) {
        for line in read("kinds").split(separator: "\n") {
            if let says = JSON.object(String(line)), says.obj("tv").str("backend") == kind { return (says.obj("tv"), says.obj("row")) }
        }
        throw AppTests.failure("rimokon knows no kind of TV called \(kind)")
    }

    /// A home with a Roku, the current TV, and two LGs.
    static func withARoku() throws {
        let roku = try kind("roku"), lg = try kind("lg")
        let tvs: [[String: Any]] = [("living", roku.row), ("den", lg.row), ("attic", lg.row)].map { id, row in
            row.merging(["id": id, "host": id, "current": id == "living"]) { $1 }
        }
        let tv = roku.tv.merging(["id": "living", "reachable": true, "on": true, "volume": NSNull(), "muted": false]) { $1 }
        write("status.json", ["setup": ["configured": true], "tv": tv, "speaker": [String: Any](), "tvs": tvs,
                              "speakers": [String](), "scenes": [String]()] as [String: Any])
    }
}
