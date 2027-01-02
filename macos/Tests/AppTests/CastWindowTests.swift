import AppKit
import SwiftUI

// The Cast window: jumps in what's on, a media server's folders, the files of this Mac, and what it gives rimokon (#792).

extension AppTests {
    /// The window, once it has asked for the videos and the libraries.
    @MainActor
    static func castWindow() async throws -> (Shown, Caster) {
        let store = try await opened()
        let caster = Caster(store: store)
        let shown = Shown(CastView().environmentObject(store).environmentObject(caster), size: NSSize(width: 860, height: 560))
        try await until("the Cast window's questions") {
            Fake.calls().contains("cast videos") && Fake.calls().contains("library list --json")
        }
        Fake.clear()
        return (shown, caster)
    }

    /// A paused film has a bar to jump in, and buttons for 10 seconds. The caster refuses a jump in a queue that only waits,
    /// which is paused too (#819), and in a live cast: the window offers none there. Nor is there a next one after the last.
    @MainActor
    static func jumpsOffered() async throws {
        let (shown, caster) = try await castWindow()
        defer { shown.close() }
        let kinds: [(String, [String: Any])] = [("a paused film", [:]), ("a queue that waits", ["waiting": true]), ("a live cast", ["live": true])]
        let film: [String: Any] = ["state": "paused", "title": "Ferries", "position": 60, "duration": 600,
                                   "queue": [["title": "Ferries"], ["title": "Boats"]], "index": 0]   // Next needs one to go on to
        for (what, more) in kinds {
            let jumps = more.isEmpty
            Fake.cast(film.merging(more) { $1 })
            try await until(what) { caster.active && caster.status.waiting == more.bool("waiting") && caster.status.live == more.bool("live") }
            try await until("the bar of " + what) { shown.all(NSSlider.self).count == (jumps ? 1 : 0) }
            Fake.clear()
            for (button, jump) in [("Back 10 seconds", "cast seek -10"), ("Forward 10 seconds", "cast seek +10")] {
                try await until("\(button) in \(what)", in: shown) { shown.takes(button) == jumps }
                try check(shown.press(button) == jumps, "\(button) in \(what) takes a press")
                if jumps { try await until(jump) { Fake.actions().last == jump } }
            }
            try await press("Next", in: shown)
            let wanted = (jumps ? ["cast seek -10", "cast seek +10"] : []) + ["cast next"]
            try await until("the next one in the queue") { Fake.actions().last == "cast next" }
            try check(Fake.actions() == wanted, "in \(what) it ran \(Fake.actions())")
        }
        Fake.cast(film.merging(["title": "Boats", "index": 1]) { $1 })
        try await until("the last film", in: shown) { caster.index == 1 && shown.takes("Next") == false }
    }

    /// Why a cast failed is in the window, also before there's a title, and so is what the TV doesn't do while it plays. Each of
    /// several TVs has its own reason. The caster says its line again and again: that leaves why something asked for here didn't
    /// work, and another cast that begins ends it (#903).
    @MainActor
    static func whyACastFailed() async throws {
        let (shown, caster) = try await castWindow()
        defer { shown.close() }
        for (title, why) in [("", "Lost the TV"), ("Ferries", "The TV refused the video")] {
            Fake.cast(["state": "error", "title": title, "message": why])
            try await until("why a cast failed", in: shown) { caster.title == title && shown.reads(why) }
        }
        Fake.cast(["state": "playing", "title": "Ferries", "message": "The TV shows no subtitles"])
        try await until("what the TV doesn't do", in: shown) { shown.reads("The TV shows no subtitles") }
        let group = [["name": "den", "state": "error", "message": "It's turned off"], ["name": "attic", "state": "error", "message": "It's full"]]
        Fake.cast(["state": "error", "message": "No TV could play it", "group": group])
        for why in ["No TV could play it", "It's turned off", "It's full"] {
            try await until("why it failed on each TV", in: shown) { shown.reads(why) }
        }

        let says = { (state: String, position: Int) in Fake.cast(["state": state, "title": "Boats", "position": position, "duration": 600]) }
        says("playing", 1)
        try await until("another film") { caster.position == 1 }
        caster.cast(["play"], ["/films/Ferr\nies.mp4"])
        let refused = caster.error
        says("playing", 2)
        try await until("the caster's next line") { caster.position == 2 }
        try check(!refused.isEmpty && caster.error == refused, "with the caster's next line it says \(caster.error), and not \(refused)")
        try await until("why it isn't cast", in: shown) { shown.reads(refused) }
        says("preparing", 3)
        try await until("another cast") { caster.position == 3 }
        try check(caster.error.isEmpty, "another cast leaves \(caster.error)")
        caster.cast(["add"], ["/films/Ferr\nies.mp4"])
        says("preparing", 4)
        try await until("how far that is") { caster.position == 4 }
        try check(caster.error == refused, "while a cast begins it says \(caster.error), and not \(refused)")
    }

    /// A media server's folder has a name to open it by, and nothing to play: it opens, a page at a time, and the way back goes
    /// to the page that it's on. All that's in it is cast where somebody asks for that. Nor does such a server say what's new.
    @MainActor
    static func foldersOfAServer() async throws {
        let row = { (title: String, folder: Bool) -> [String: Any] in
            ["id": "nas:" + title, "src": folder ? "" : "library:nas:" + title, "library": "nas", "server": "dlna",
             "type": folder ? "container" : "movie", "title": title]
        }
        Fake.write("page-0-0.json", ["items": [row("Arrival", false)], "next_offset": 50] as [String: Any])
        Fake.write("page-0-50.json", ["items": [row("Films", true)], "next_offset": NSNull()] as [String: Any])
        Fake.write("page-Films-0.json", ["items": [row("Ferries", false)], "next_offset": NSNull()] as [String: Any])
        Fake.write("libraries.json", [["name": "nas", "kind": "dlna"], ["name": "films", "kind": "jellyfin"]])
        defer { Fake.write("libraries.json", "[]") }
        let (shown, caster) = try await castWindow()
        defer { shown.close() }
        try await until("both libraries") { caster.libraries == ["nas", "films"] }

        /// A page with this title, and whether there's one before it, one after it and a folder around it
        func page(_ title: String, before: Bool, after: Bool, around: Bool) async throws {
            try await until(title) { caster.libItems.map(\.title) == [title] && !caster.libBusy }
            try await until("the page of " + title, in: shown) {
                shown.takes("Previous") == before && shown.takes("Next") == after && shown.takes("Up") == around
                    && shown.says("nas / Films") == around
            }
        }
        caster.source = "nas"   // as its picker does
        try await page("Arrival", before: false, after: true, around: false)
        try await press("Next", in: shown)
        try await page("Films", before: true, after: false, around: false)
        let films = caster.libItems[0]
        caster.play(films)   // as two clicks on it do
        try await page("Ferries", before: false, after: false, around: true)
        try await press("Up", in: shown)
        try await page("Films", before: true, after: false, around: false)
        try await press("Previous", in: shown)
        try await page("Arrival", before: false, after: true, around: false)
        let asked = Fake.calls().filter { $0.hasPrefix("library ") }
        try check(asked == [("0", 0), ("0", 50), ("nas:Films", 0), ("0", 50), ("0", 0)].map {
            "library browse --json --library nas --container \($0) --offset \($1)"
        }, "it ran \(asked)")

        caster.play(films, folder: true)
        try await until("all that's in the folder") { Fake.actions() == ["cast play --folder --stdin"] && Fake.given() == "library:nas:Films\n" }
        caster.source = "films"   // another kind of library does say what's new
        try await until("what's new there") { Fake.calls().contains { $0.hasPrefix("library recent ") && $0.hasSuffix(" --library films") } }
    }

    /// Music goes to the TV as videos do (#279), and the file chooser says so. A broadcast plays one file: the chooser takes one
    /// then, and no folder.
    @MainActor
    static func filesChosen() async throws {
        let store = try await opened()
        let caster = Caster(store: store)
        caster.castable = ["living", "den"]
        for (to, runs) in [([], "cast play --stdin"), (["living", "den"], "cast play --all --stdin")] as [([String], String)] {
            caster.castTo = to
            let chooser = try answering(["/music/Ferries.mp3"]) { caster.openFiles() }
            let says = chooser.message ?? ""
            try check(says.contains("video") && says.contains("song"), "the file chooser says \(says)")
            try check(chooser.allowsMultipleSelection == to.isEmpty && chooser.canChooseDirectories == to.isEmpty,
                      "for \(runs) it takes several files: \(chooser.allowsMultipleSelection), folders: \(chooser.canChooseDirectories)")
            try await until("the song") { Fake.actions().last == runs && Fake.given() == "/music/Ferries.mp3\n" }
        }
    }

    /// The file chooser that this opens, answered at once with these files: the real one is another process's window and waits
    /// for somebody.
    @MainActor
    static func answering(_ files: [String], _ opens: () -> Void) throws -> NSOpenPanel {
        var chooser: NSOpenPanel?
        let runs: @convention(block) (NSOpenPanel) -> Int = { panel in
            chooser = panel
            return NSApplication.ModalResponse.OK.rawValue
        }
        let chosen: @convention(block) (NSOpenPanel) -> NSArray = { _ in files.map { URL(fileURLWithPath: $0) } as NSArray }
        let kind: AnyClass = type(of: NSOpenPanel())
        guard let run = class_getInstanceMethod(kind, Selector(("runModal"))), let urls = class_getInstanceMethod(kind, Selector(("URLs"))) else {
            throw failure("\(kind) has no runModal or no URLs")
        }
        let before = (run: method_setImplementation(run, imp_implementationWithBlock(unsafeBitCast(runs, to: AnyObject.self))),
                      urls: method_setImplementation(urls, imp_implementationWithBlock(unsafeBitCast(chosen, to: AnyObject.self))))
        defer {
            _ = method_setImplementation(run, before.run)
            _ = method_setImplementation(urls, before.urls)
        }
        opens()
        guard let chooser else { throw failure("no file chooser opened") }
        return chooser
    }

    /// A YouTube link opens in the TV's own app. So it can go to a Roku, which takes no video.
    @MainActor
    static func linkForARoku() async throws {
        try Fake.withARoku()
        let (shown, caster) = try await castWindow()
        defer { shown.close() }
        try await until("the TVs for a video") { caster.castable == ["den", "attic"] }
        try check(shown.paste("https://youtu.be/dQw4w9WgXcQ"), "the window has no text box")
        try await until("the TVs for a YouTube link", in: shown) { caster.castable == ["living", "den", "attic"] }
    }

    /// What's typed, pasted or chosen goes on stdin, one a line: any program on the Mac can read another's arguments. A name
    /// with a line break in it would be two there, so it isn't cast, and the window says why, also with a film on.
    @MainActor
    static func givenOnStdin() async throws {
        let (shown, caster) = try await castWindow()
        defer { shown.close() }
        caster.cast(["add"], ["/films/Ferries.mp4", "/films/Boats.mp4"])
        try await until("both files") { Fake.actions() == ["cast add --stdin"] && Fake.given() == "/films/Ferries.mp4\n/films/Boats.mp4\n" }
        caster.playLink("https://example.com/Ferries")
        try await until("the link") { Fake.actions().last == "cast play --stdin" && Fake.given() == "https://example.com/Ferries\n" }
        caster.source = "films"
        caster.searchLibrary("Ferries")
        try await until("the search") { Fake.calls().contains("library search --json --library films --stdin") && Fake.given() == "Ferries\n" }
        try check(!Fake.calls().contains { $0.contains("Ferries") }, "what was given is in \(Fake.calls())")
        caster.source = ""

        for (what, state) in [("nothing on", ["state": "idle"]), ("a film on", ["state": "playing", "title": "Boats"])] {
            Fake.cast(state)
            try await until(what) { caster.title == state["title", default: ""] }
            for name in ["/films/Ferr\nies.mp4", "/films/Ferr\r\nies.mp4"] {
                Fake.clear()
                caster.cast(["play"], [name])
                let why = caster.error
                try check(why.contains("line break"), "with \(what) it says \(why) of a name with a line break")
                try await until("why", in: shown) { shown.says(why) }
                caster.command(["next"])
                try await until("another command") { Fake.actions().contains("cast next") }
                try check(Fake.actions() == ["cast next"], "it ran \(Fake.actions())")
                try check(caster.error.isEmpty, "the next command leaves \(caster.error)")
            }
        }
    }
}

extension Fake {
    /// What the last command with --stdin got there.
    static func given() -> String { read("given") }
}
