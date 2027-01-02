import AppKit
import SwiftUI

// What the Cast window and the remote say of a cast: why it or one of its commands failed, and where a paused video goes on
// from (#782).

extension AppTests {
    private static let ferries: [String: Any] = ["state": "playing", "title": "Ferries", "tv": "living", "position": 60, "duration": 600]

    /// The Cast window and the living room's remote, with one Caster as in the app, once the film is in both.
    @MainActor
    private static func castWindowAndRemote() async throws -> (windows: [(name: String, shown: Shown)], caster: Caster) {
        let (cast, caster) = try await castWindow()
        let remote = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: try await opened()).environmentObject(caster))
        _ = try await connected(remote)
        let windows = [(name: "the Cast window", shown: cast), (name: "the remote", shown: remote)]
        Fake.cast(ferries)
        try await until("the film", in: windows) { $0.says("Ferries") }
        return (windows, caster)
    }

    /// Waits until each of these windows has it so.
    @MainActor
    private static func until(_ what: String, in windows: [(name: String, shown: Shown)], _ so: (Shown) -> Bool) async throws {
        for (name, shown) in windows { try await until("\(what) in \(name)", in: shown) { so(shown) } }
    }

    /// Why a command failed is in both windows, whichever of them it was asked for in, until another cast begins. And so is why
    /// the cast itself did, which the caster says.
    @MainActor
    static func castFails() async throws {
        let (windows, caster) = try await castWindowAndRemote()
        defer { for window in windows { window.shown.close() } }
        let asks: [(what: String, asks: () -> Bool, runs: String, why: String)] = [
            ("a jump from the Cast window", { windows[0].shown.press("Forward 10 seconds") }, "cast seek +10", "the TV didn't take the jump"),
            ("a jump from the remote", { windows[1].shown.press("Back 10 seconds") }, "-t =living cast seek -10", "the TV stopped answering"),
            ("a link", { caster.playLink("https://example.com/boats.mp4"); return true }, "cast play --stdin", "nothing there is a video"),
        ]
        for (what, ask, runs, why) in asks {
            Fake.clear()
            Fake.castFails("rimokon: a first line\nrimokon: \(why)\n")
            try await until("\(what) to be taken") { ask() }
            try await until("why \(what) failed", in: windows) { $0.reads(why) }
            try check(Fake.actions() == [runs], "for \(what) it ran \(Fake.actions())")
            Fake.castFails("")
            Fake.cast(ferries.merging(["state": "preparing", "title": "Boats"]) { $1 })
            try await until("the cast after \(what)", in: windows) { $0.says("Boats") && !$0.says(why) }
            Fake.cast(ferries)
            try await until("the film again", in: windows) { $0.says("Ferries") }
        }
        Fake.cast(ferries.merging(["state": "error", "message": "can't read Ferries.mp4"]) { $1 })
        try await until("why the film stopped", in: windows) { $0.reads("can't read Ferries.mp4") }
    }

    /// A TV may take no jump while it's paused. Both windows say then where the video goes on from, until it plays again. Of
    /// several TVs the Cast window says it at each, and the remote goes by the one that leads.
    @MainActor
    static func jumpWaits() async throws {
        let (windows, _) = try await castWindowAndRemote()
        defer { for window in windows { window.shown.close() } }
        let says = Caster.goesOn(from: 200)
        let paused = ferries.merging(["state": "paused", "position": 200]) { $1 }, waits = paused.merging(["jump_waits": true]) { $1 }
        let several = { (leads: Bool, other: Bool) -> [String: Any] in
            let rows = [("living", leads), ("den", other)].map { name, waits -> [String: Any] in
                ["name": name, "state": "paused", "position": 200].merging(waits ? ["jump_waits": true] : [:]) { $1 }
            }
            return (leads ? waits : paused).merging(["tv": "", "title": "Boats", "group": rows]) { $1 }
        }
        // Each step changes what one window says at least, so that it's seen to have read it
        let steps: [(what: String, state: [String: Any], said: [Bool])] = [
            ("a jump that waits", waits, [true, true]),
            ("a video that plays again", waits.merging(["state": "playing"]) { $1 }, [false, false]),
            ("a jump that waits on both TVs", several(true, true), [true, true]),
            ("a jump that waits on the other TV", several(false, true), [true, false]),
            ("a pause without a jump", paused, [false, false]),
            ("a jump that waits on the other TV again", several(false, true), [true, false]),
        ]
        for step in steps {
            Fake.cast(step.state)
            for (window, said) in zip(windows, step.said) {
                try await until(step.what, in: [window]) { $0.reads(says) == said }
            }
        }
    }
}
