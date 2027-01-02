import AppKit
import Darwin
import Foundation
import SwiftUI

// What the app does (#864): its real Store, menu panel, remote and Cast window, with a rimokon that writes
// down each command it gets and answers what the test says. The commands and the controls that are
// there count, not how the source is written. core/internal/contract/frontend/mac_app_darwin_test.go
// builds and runs it.

// These two are in RimokonApp.swift, whose own @main can't be here too.
func bringForward() {}
func closePanel() {}

@main
struct AppTests {
    @MainActor
    static func main() {
        // Never the user's own rimokon
        let env = ProcessInfo.processInfo.environment
        guard env["RIMOKON_NO_DISCOVERY"] == "1", let home = env["HOME"],
              Shell.which("rimokon") == home + "/bin/rimokon" else { fatalError("isolated rimokon required") }
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        Task { @MainActor in
            var failed = false
            for (name, test) in tests {
                say("START " + name)
                do {
                    Fake.reset()
                    try await test()
                    say("PASS " + name)
                } catch {
                    failed = true
                    say("FAIL " + name + ": " + error.localizedDescription)
                }
            }
            exit(failed ? 1 : 0)
        }
        app.run()
    }

    static let tests: [(String, @MainActor () async throws -> Void)] = [
        ("a TV's mute and volume", muteAndVolumeOfATV),
        ("a TV without a pipe target", muteOfAnotherTV),
        ("the last level asked for", lastLevel),
        ("steps and keys one at a time", oneAtATime),
        ("a press that waited too long", waitedTooLong),
        ("a press that the TV didn't take in time", notTaken),
        ("a key that the pipe dropped", droppedByThePipe),
        ("what a remote says without its TV", lostAndBack),
        ("a remote without rimokon", withoutRimokon),
        ("a speaker's mute, volume and playback", speakerControls),
        ("a receiver's own level", receiver),
        ("a Fire TV", fireTV),
        ("a level that nobody said", levelUnsaid),
        ("a TV that isn't paired", notPaired),
        ("why a TV can't be controlled", whyNot),
        ("who plays along with a speaker", playingAlong),
        ("a group that changes, and a speaker that goes", lateGroup),
        ("choosing a speaker and going back", choosing),
        ("a speaker that's gone", speakerGone),
        ("a speaker and no TV", speakerAlone),
        ("a TV's apps and a speaker", appsOfATVOnly),
        ("choosing a speaker while the TV answers", choosingMeanwhile),
        ("another speaker's answer", anotherSpeakersAnswer),
        ("another TV's answer", anotherTVsAnswer),
        ("what a schedule does next", comingUp),
        ("a key for what's on the TV", whatsOn),
        ("a saved show beside an app changes the TV", savedButton),
        ("a late answer from the app before", lateAnswer),
        ("a video that starts", videoStarting),
        ("a video that waits for an account", namesTheAccounts),
        ("the TV's inputs", inputs),
        ("a cast on another TV", castElsewhere),
        ("a cast on several TVs", castOnSeveral),
        ("the TVs for what's typed", castFollowsWhatsTyped),
        ("a cast on speakers, which asks first", castOnSpeakers),
        ("a cast in a home without a TV", castWithoutATV),
        ("moving to another TV", move),
        ("the panel for a TV and for a speaker", panel),
        ("the remote window for a speaker", remoteForASpeaker),
        ("the remote window for a TV", remoteForATV),
        ("a TV that's at another address", anotherAddress),
        ("a TV that isn't on, and its remote", wakes),
        ("saved shows take room from the pad", fullAppRows),
        ("what plays moves no key", whatPlaysMovesNoKey),
        ("a jump in what the TV plays", jumpInTheVideo),
        ("everything in the smallest remote", smallestRemote),
        ("a TV's status from another address", statusFromElsewhere),
        ("a pipe that isn't ready yet", pipeNotReady),
        ("a pipe that doesn't name its TV", pipeWithoutItsTV),
        ("a remote that lost its TV", connectsAgain),
        ("a remote whose TV can't be checked for a moment", backByItself),
        ("another TV picked with the remote open", pickedElsewhere),
        ("a TV that its remote turns on", turnsOn),
        ("a TV that comes on with its remote open", comesOn),
        ("a key held as the remote stops", heldAtTheEnd),
        ("the outputs in the panel", outputsInThePanel),
        ("the outputs in a remote, which asks first", outputsInARemote),
        ("a question that's open as the TV answers", pickedBeforeTheTVAnswers),
        ("a remote that leaves its TV", leavingATV),
        ("what ends a held key", lettingGo),
        ("a key held on the keyboard", heldOnTheKeyboard),
        ("a click in the text box ends a held key", typingEndsAHold),
        ("the list of keys", keysListed),
        ("the keys that the buttons name", keysNamed),
        ("the keys of the switch and the slider", keysOfSwitchAndSlider),
        ("a TV that takes its volume in steps", volumeInSteps),
        ("why, in the remote's window", whyInTheWindow),
        ("an error until the next action", errorsEnd),
        ("the apps asked for again", appsAskedAgain),
        ("a jump where there can be one", jumpsOffered),
        ("why a cast failed", whyACastFailed),
        ("a media server's folders", foldersOfAServer),
        ("the file chooser", filesChosen),
        ("a YouTube link for a Roku", linkForARoku),
        ("what goes on stdin", givenOnStdin),
        ("a cast that fails", castFails),
        ("a jump that waits", jumpWaits),
        ("talking to a TV", talking),
        ("what's said after talking", afterTalking),
        ("what comes late of talking", lateOfTalking),
        ("a TV that stops listening", stopsListening),
        ("a TV that doesn't listen", doesntListen),
        ("the last words as the remote closes", lastWords),
    ]

    // MARK: the Store

    @MainActor
    static func muteAndVolumeOfATV() async throws {
        let store = try await opened()
        try check(store.volume == 12 && !store.muted, "the volume isn't the TV's")
        Fake.answer(volume: 12, muted: true) // as the TV has it after that
        store.toggleMute()
        try check(store.muted, "mute doesn't show at once")
        try await until("mute to be sent and confirmed") { Fake.actions() == ["-t =living mute"] && settled(store) }
        try check(store.muted, "mute isn't shown any more")
        Fake.answer(volume: 12, muted: false)
        store.toggleMute()
        try await until("unmute") { Fake.actions() == ["-t =living mute", "-t =living unmute"] && settled(store) }
        try check(!store.muted, "unmute isn't shown")
        Fake.answer(volume: 49)
        store.setVolume(49)
        try await until("the level") { Fake.actions().last == "-t =living vol 49" && settled(store) }
        try check(store.volume == 49, "the level isn't shown")
    }

    @MainActor
    static func muteOfAnotherTV() async throws {
        Fake.answer(kind: "androidtv", volume: 12)
        let store = try await opened()
        Fake.answer(kind: "androidtv", volume: 12, muted: true) // as the TV has it after that
        store.toggleMute()
        try await until("mute") { Fake.actions() == ["-t =living mute"] && settled(store) }
        store.toggleMute()
        try await until("unmute") { Fake.actions() == ["-t =living mute", "-t =living unmute"] }
    }

    // MARK: presses (#760)

    static let notSent = "Not sent, the TV is taking too long"

    /// A TV without a level to set: every press is a step.
    static func stepsOnly() {
        Fake.says(tv: Fake.den(volume: nil).merging(["backend": "roku", "can_level": false]) { $1 })
    }

    /// An earlier level that's still on its way can't come after it, and those between aren't sent.
    @MainActor
    static func lastLevel() async throws {
        let store = try await opened()
        Fake.hold("vol")
        defer { Fake.letGo("vol") }
        store.setVolume(30)
        try await until("the first level to be on its way") { Fake.held("vol") }
        store.setVolume(40)
        try await Task.sleep(nanoseconds: 300_000_000)
        store.setVolume(49)
        try await Task.sleep(nanoseconds: 400_000_000)
        try check(Fake.actions() == ["-t =living vol 30"], "beside the first one it ran \(Fake.actions())")
        try check(store.volume == 49 && store.volumeChangePending, "the level asked for isn't shown: \(store.volume)")
        Fake.answer(volume: 49)
        Fake.letGo("vol")
        try await until("the last level") { Fake.actions().count == 2 && settled(store) }
        try check(Fake.actions() == ["-t =living vol 30", "-t =living vol 49"], "it ran \(Fake.actions())")
        try check(store.volume == 49, "the level is \(store.volume)")
        try check(Fake.presses().isEmpty, "a level isn't a press, which could be too late: \(Fake.presses())")
    }

    @MainActor
    static func oneAtATime() async throws {
        stepsOnly()
        let store = try await opened()
        try check(store.stepVolumeOnly, "it has a level to set")
        store.pressLasts = 30 // it's about their order: none may be too late on a slow Mac
        Fake.hold("vol")
        defer { Fake.letGo("vol"); Fake.letGo("key") }
        store.nudgeVolume(5)
        try await until("the first step") { Fake.held("vol") }
        store.nudgeVolume(-5)
        store.nudgeVolume(5)
        try await Task.sleep(nanoseconds: 200_000_000)
        try check(Fake.actions() == ["-t =living vol up"], "beside the first one it ran \(Fake.actions())")
        Fake.letGo("vol")
        try await until("the others") { Fake.actions().count == 3 && settled(store) }
        try check(Fake.actions() == ["-t =living vol up", "-t =living vol down", "-t =living vol up"], "it ran \(Fake.actions())")
        try check(Fake.presses().count == 3, "they aren't said to be presses: \(Fake.presses())")

        Fake.clear()
        Fake.hold("key")
        store.tvKey("rew")
        try await until("the first key") { Fake.held("key") }
        store.tvKey("ff")
        try await Task.sleep(nanoseconds: 200_000_000)
        try check(Fake.actions() == ["tv rew"], "beside the first key it ran \(Fake.actions())")
        Fake.letGo("key")
        try await until("the second key") { Fake.actions() == ["tv rew", "tv ff"] }
        try check(store.actionError.shown().isEmpty, "it says \(store.statusLine)")
    }

    /// It's said while the one before is still on its way, and then it isn't sent.
    @MainActor
    static func waitedTooLong() async throws {
        stepsOnly()
        let store = try await opened()
        Fake.hold("vol")
        defer { Fake.letGo("vol") }
        store.nudgeVolume(5)
        try await until("the first step") { Fake.held("vol") }
        store.nudgeVolume(5)
        store.toggleMute()
        try await until("the dropped steps to be said") { store.statusLine == notSent }
        try check(Fake.held("vol"), "it was said only once the first one had ended")
        Fake.letGo("vol")
        try await until("the first step's end") { settled(store) }
        try await Task.sleep(nanoseconds: 300_000_000)
        try check(Fake.actions() == ["-t =living vol up"], "a late one was sent: \(Fake.actions())")
        try check(store.statusLine == notSent, "it says \(store.statusLine)")
    }

    @MainActor
    static func notTaken() async throws {
        let store = try await opened()
        Fake.late(true)
        store.toggleMute()
        try await until("the mute to be said to be dropped") { store.statusLine == notSent && settled(store) }
        try check(!store.muted, "it's shown as muted")
        store.newAction()
        store.tvKey("rew")
        try await until("the key to be said to be dropped") { store.statusLine == notSent }
        try check(Fake.presses().count == 2, "they aren't said to be presses: \(Fake.presses())")

        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        let kitchen = try await opened(speaker: "kitchen")
        kitchen.toggleMute()
        try await until("the speaker's mute to be said to be dropped") { kitchen.speakerStatusLine == "Sonos didn't answer" && settled(kitchen) }
        try check(!kitchen.muted, "the speaker is shown as muted")
    }

    /// In the same place as the others.
    @MainActor
    static func droppedByThePipe() async throws {
        Fake.pipeDrops("rimokon: pipe: key: not sent, the TV is taking too long\n")
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("the dropped key to be said") { session.connected && session.line(store) == notSent }
        try await until("the TV's own line again") { session.line(store) == store.statusLine }
    }

    /// It says so and comes back by itself, without waking the TV or having it ask to pair again.
    @MainActor
    static func lostAndBack() async throws {
        RemoteSession.tryAgainAfter = 1
        defer { RemoteSession.tryAgainAfter = 3 }
        let lost = "rimokon: lost the connection to the TV"
        Fake.answer(volume: 12, wake: "token")
        Fake.pipeFails(lost)
        defer { Fake.letGo("pipe") }
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("the loss to be said") { session.line(store) == lost }
        try check(session.press("UP") == nil, "it takes a key")
        Fake.hold("pipe") // the next one takes its time
        Fake.pipeFails("")
        try await until("another try") { Fake.held("pipe") }
        try check(!session.connected && session.line(store) == lost, "meanwhile it says \(session.line(store))")
        Fake.letGo("pipe")
        try await until("the TV again") { session.connected }
        guard let pid = Fake.pipe() else { throw failure("no pipe") }
        kill(pid, SIGKILL)
        try await until("the second loss") { !session.connected }
        try check(session.line(store) == "Lost the TV", "it says \(session.line(store))")
        try await until("the TV once more") { session.connected && Fake.pipe() != pid }
        try check(session.error.isEmpty && Fake.sent().isEmpty, "it says \(session.error), and the TV got \(Fake.sent())")
        let pipes = Fake.pipes()
        try check(pipes.count >= 3 && pipes.filter { $0.contains("--wake-on-open") } == [pipes[0]], "the pipes are \(pipes)")
        try check(Fake.asks() == ["asks"] + Array(repeating: "1", count: pipes.count - 1), "they may have the TV ask: \(Fake.asks())")

        Fake.pipeFails(lost)
        kill(Fake.pipe()!, SIGKILL)
        try await until("the last loss") { !session.connected }
        session.stop()
        let before = Fake.pipes().count
        try await Task.sleep(nanoseconds: 2_000_000_000)
        try check(Fake.pipes().count == before, "a closed remote goes on trying")
    }

    /// There's nothing to try then. Opening the remote asks again.
    @MainActor
    static func withoutRimokon() async throws {
        RemoteSession.tryAgainAfter = 0.2
        defer { RemoteSession.tryAgainAfter = 3 }
        let missing = "env: rimokon: No such file or directory"
        Fake.pipeFails(missing, code: 127)
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("the reason") { session.line(store) == missing }
        try await Task.sleep(nanoseconds: 1_500_000_000)
        try check(Fake.pipes().count == 1 && session.line(store) == missing, "it says \(session.line(store)) and ran \(Fake.pipes())")
        Fake.pipeFails("")
        session.start()
        try await until("the remote to be connected") { session.connected }
    }

    @MainActor
    static func speakerControls() async throws {
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        let store = try await opened(speaker: "kitchen")
        try check(Fake.calls().first == "-s =kitchen status --json --target", "it asks about \(Fake.calls().first ?? "nothing")")
        try check(store.speakerMode && store.volumeReachable && store.volume == 20, "the level isn't the speaker's")
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20, muted: true))
        store.toggleMute()
        try await until("mute") { Fake.actions() == ["-s =kitchen mute"] && settled(store) }
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        store.toggleMute()
        try await until("unmute") { Fake.actions().last == "-s =kitchen unmute" && settled(store) }
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 35))
        store.setVolume(35)
        try await until("the level") { Fake.actions().last == "-s =kitchen vol 35" && settled(store) }
        store.playSpeaker("play")
        try await until("play") { Fake.actions().last == "-s =kitchen sonos play" && settled(store) }
        try check(!Fake.calls().contains { $0.hasPrefix("-t") }, "a TV got a command")
    }

    /// A receiver's level is in dB: it's shown as said, and goes by steps, as there's none to set.
    @MainActor
    static func receiver() async throws {
        let wanted: [(String?, String)] = [(nil, "-t =living"), ("hall", "-s =hall")]   // linked to the TV, or chosen
        for (speaker, to) in wanted {
            Fake.says(tv: Fake.den(volume: 12), speaker: Fake.receiver(db: -34.5))
            let store = try await opened(speaker: speaker)
            try check(store.volumeReachable && store.stepVolumeOnly && store.volumeText == "-34.5 dB", "its level is \(store.volumeText)")
            let brand = store.speakerOutput?.entry.brand ?? store.speakerBrand
            try check(brand == "Denon/Marantz", "it's called \(brand)")
            Fake.clear()
            store.nudgeVolume(5)
            try await until("a step") { Fake.actions() == [to + " vol up"] && settled(store) }
            store.toggleMute()
            try await until("mute") { Fake.actions() == [to + " vol up", to + " mute"] && settled(store) }
        }
        Fake.says(tv: Fake.den(volume: 12), speaker: Fake.receiver(db: nil, lowest: true))
        let store = try await opened()
        try check(store.volumeText == "Min", "at its lowest it's at \(store.volumeText)")
    }

    /// Nobody said it, so it isn't 0.
    @MainActor
    static func levelUnsaid() async throws {
        for (tv, speaker) in [(Fake.den(volume: nil), [:]), (Fake.den(volume: 12), Fake.receiver(db: nil))] {
            Fake.says(tv: tv, speaker: speaker)
            let store = try await opened()
            try check(store.volumeReachable && store.volumeText == "—", "the level is \(store.volumeText)")
            store.setVolume(30)
            try check(store.volumeText == "30", "the level being set is \(store.volumeText)")
            try await until("the level") { settled(store) && store.volumeText == "—" }
        }
    }

    /// It's said to be that (#884) in the panel, and in the remote's window, whose pipe's own error says less.
    /// Once it's paired, the remote connects by itself (#185).
    @MainActor
    static func notPaired() async throws {
        Fake.says(tv: Fake.den(volume: nil, why: "not_paired"))
        Fake.pipeFails("rimokon: pairing refused: 403 User denied access")
        defer { Fake.pipeFails("") }
        RemoteSession.tryAgainAfter = 1
        defer { RemoteSession.tryAgainAfter = 3 }
        let store = try await opened(polls: false)
        try check(store.statusLine == "Not paired: run rimokon pair", "the panel says \(store.statusLine)")
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("the pipe to fail") { !session.error.isEmpty }
        try check(session.line(store) == store.statusLine, "the remote says \(session.line(store))")
        Fake.says(tv: Fake.den(volume: 12))
        try await asked(store)
        try check(store.why == nil && session.line(store) == session.error, "the remote still says \(session.line(store))")
        Fake.pipeFails("")
        try await until("the remote to connect") { session.connected }
        try check(session.line(store) == "On", "the remote says \(session.line(store))")
    }

    /// The panel and the remote's window have words of their own for each reason in rimokon status, in English and in
    /// Arabic (#185). A TV that doesn't answer isn't said to be off.
    @MainActor
    static func whyNot() async throws {
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        try check(store.why == nil && store.statusLine == "On", "of a TV that's on it says \(store.statusLine)")
        var said = Set<String>()
        for why in WhyNot.allCases {
            Fake.says(tv: Fake.den(volume: nil, why: why.rawValue))
            try await asked(store)
            try check(store.statusLine == why.line && session.line(store) == why.line,
                      "\(why.rawValue): the panel says \(store.statusLine), the remote \(session.line(store))")
            for line in [why.lines.english, why.lines.arabic] {
                try check(said.insert(line).inserted, "\(why.rawValue) has the words of another reason or language: \(line)")
            }
        }
        Fake.says(tv: Fake.den(volume: nil, why: "one of a later version"))
        try await asked(store)
        try check(store.statusLine == WhyNot.other.line, "of a reason it doesn't know it says \(store.statusLine)")

        // Where the status doesn't know why, the connection's own words say more. Elsewhere they say less.
        Fake.pipeFails("rimokon: the adapter is in use")
        defer { Fake.pipeFails("") }
        session.start()
        defer { session.stop() }
        try await until("the connection's own words") { session.line(store) == "rimokon: the adapter is in use" }
        Fake.says(tv: Fake.den(volume: nil, why: "another_device"))
        try await asked(store)
        try check(session.line(store) == WhyNot.anotherDevice.line, "the remote says \(session.line(store))")
    }

    /// Asked for by a press, and again after each change, as the speakers have it (#264).
    @MainActor
    static func playingAlong() async throws {
        Fake.says(tv: Fake.den(volume: 12), speaker: Fake.receiver(db: -34.5))
        let hall = try await opened(speaker: "hall")
        hall.toggleGroup()
        try check(!hall.canGroup && !hall.groupWaits && !Fake.calls().contains { $0.contains("speaker group") }, "a speaker without groups is asked for one")

        Fake.answer(volume: 12, speaker: Fake.grouping("kitchen"))
        Fake.group([("den", true, true), ("guest_room", false, true), ("attic", false, false)], others: ["Bath", "Hall"])
        let store = try await opened(speaker: "kitchen")
        try check(store.canGroup && !Fake.calls().contains { $0.contains("speaker group") }, "the group is asked for before anyone pressed")
        Fake.clear()
        store.toggleGroup()
        try await until("who plays along") { store.group != nil }
        try check(Fake.calls() == ["-s =kitchen speaker group --json"], "it ran \(Fake.calls())")
        try check(store.group?.mates.map { $0.title + ($0.with ? " along" : "") } == ["Den along", "Guest Room"] && store.group?.others == ["Bath", "Hall"],
                  "the group is \(String(describing: store.group))")

        // One joins: nothing more can be asked until the speakers say how it went
        Fake.clear()
        Fake.hold("change")
        store.playAlong("guest_room", true)
        try await until("the change") { Fake.held("change") }
        try check(store.groupWaits && store.speakerStatusLine == "Adding Guest Room to the group…", "it says \(store.speakerStatusLine)")
        store.playAlong("den", false)
        Fake.group([("den", true, true), ("guest_room", true, true)])
        Fake.letGo("change")
        try await until("both along") { store.group?.mates.filter(\.with).count == 2 && !store.groupWaits && settled(store) }
        try check(Fake.actions() == ["-s =guest_room speaker join =kitchen"], "it ran \(Fake.actions())")
        try check(Fake.calls().contains("-s =kitchen speaker group --json") && store.group?.others == [], "the speakers weren't asked again")

        // The speaker itself leaves, then one that fails: its own words, and what came of it
        Fake.group([("den", false, true), ("guest_room", false, true)])
        store.playAlong("kitchen", false)
        try await until("nobody along") { store.group?.anyone == false && settled(store) }
        try check(Fake.actions().last == "-s =kitchen speaker leave", "it ran \(Fake.actions())")
        Fake.changeFails("den said yes, and it still isn't with kitchen")
        defer { Fake.changeFails("") }
        Fake.clear()
        store.playAlong("den", true)
        try await until("the refusal") { !store.groupWaits && !Fake.actions().isEmpty && settled(store) }
        try check(store.speakerStatusLine == "den said yes, and it still isn't with kitchen", "it says \(store.speakerStatusLine)")
        try check(Fake.calls().contains("-s =kitchen speaker group --json") && store.group != nil, "after a failure the speakers aren't asked")
        store.toggleGroup()
        try check(store.group == nil, "a second press doesn't close the list")

        Fake.group([("attic", false, false)])
        store.toggleGroup()
        try await until("that nobody's there") { !store.groupWaits }
        try check(store.group == nil && store.speakerStatusLine == "No other speaker is there to play along", "it says \(store.speakerStatusLine)")
    }

    /// A list that's closed, or another speaker's, isn't shown by a late answer.
    @MainActor
    static func lateGroup() async throws {
        Fake.answer(volume: 12, speaker: Fake.grouping("kitchen"))
        Fake.group([("den", true, true)])
        let store = try await opened(speaker: "kitchen")
        func late(_ what: String, _ goes: () async throws -> Void) async throws {
            Fake.hold("group")
            store.toggleGroup()
            try await until("the speaker to be asked") { Fake.held("group") }
            try await goes()
            Fake.letGo("group")
            try await Task.sleep(nanoseconds: 500_000_000)
            try check(store.group == nil && !store.groupWaits, what)
        }
        try await late("a closed list is back") { store.toggleGroup() }
        try await late("a speaker that stopped answering has a group") {
            Fake.answer(volume: 12, speaker: Fake.grouping("kitchen", reachable: false))
            try await asked(store)
        }
        Fake.answer(volume: 12, speaker: Fake.grouping("kitchen"))
        try await asked(store)
        Fake.hold("change")
        store.toggleGroup()
        try await until("who plays along") { store.group != nil }
        store.playAlong("den", false)
        try await until("the change") { Fake.held("change") }
        store.toggleGroup()
        Fake.letGo("change")
        try await until("the change to end") { store.busy.isEmpty && settled(store) }
        try check(store.group == nil && !store.groupWaits, "a change opened the closed list again")
        try await late("another device has the speaker's group") { store.selectDevice("tv:living") }
    }

    /// Which TV is the current one is only changed by the TV picker (rimokon use).
    @MainActor
    static func choosing() async throws {
        let menu = try await opened()
        let remote = try await opened(polls: false)
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        remote.selectDevice("speaker:kitchen")
        try await until("the speaker") { settled(remote) && remote.volume == 20 }
        try check(remote.speakerMode && !menu.speakerMode && menu.volume == 12, "the panel changed with the remote")
        Fake.clear()
        Fake.answer(volume: 14)
        remote.selectDevice("tv:living")
        try check(!remote.speakerMode && !remote.loaded, "the TV's controls are there before it answers")
        try await until("the TV") { settled(remote) && remote.loaded && remote.volume == 14 }
        let asked = Fake.calls().first(where: { $0.contains("status") })
        try check(asked == "-t =living status --json --target --remote-controls", "a remote that went back to a TV isn't tied to it: \(Fake.calls())")
        remote.setPower(true)
        try await until("power") { Fake.actions() == ["-t =living tv on"] && settled(remote) }

        menu.selectDevice("speaker:kitchen")
        menu.selectDevice("tv:living")
        try await until("the panel's TV") { settled(menu) && menu.loaded }
        try check(!Fake.calls().contains { $0.hasPrefix("use ") }, "choosing an output changed the current TV")
        menu.useTV(menu.tvs[0])
        try await until("the TV picker") { Fake.actions().last == "use living" && settled(menu) }
    }

    /// The choice stays, with nothing to control, until the user makes another.
    @MainActor
    static func speakerGone() async throws {
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        let store = try await opened(speaker: "kitchen")
        Fake.fail(2, speakers: [["id": "den", "kind": "heos"]])
        store.refresh()
        try await until("the speaker to be gone") { settled(store) && store.lastError.contains("no longer configured") }
        try check(!Fake.calls().contains { $0.hasPrefix("status") }, "it asked about another output")
        try await nothingToControl(store)
        try check(store.speakers.map(\.id) == ["den"], "the speakers there are aren't offered")
    }

    /// Without a TV, the speaker is what there is to control.
    @MainActor
    static func speakerAlone() async throws {
        Fake.answer(volume: 0, speaker: Fake.kitchen(volume: 20), withTV: false)
        let store = try await opened()
        try check(store.selectedSpeakerID == "kitchen" && store.volume == 20, "the speaker isn't chosen")
    }

    @MainActor
    static func appsOfATVOnly() async throws {
        Fake.buttonList([])
        let store = try await opened()
        try await until("the TV's apps") { !store.apps.isEmpty }
        Fake.hold("apps")
        store.refreshApps(force: true)
        try await until("the apps to be asked for") { Fake.held("apps") }
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        store.selectDevice("speaker:kitchen")
        try await until("the speaker") { settled(store) && store.volume == 20 }
        Fake.letGo("apps")
        try await Task.sleep(nanoseconds: 500_000_000)
        try check(store.apps.isEmpty, "a late answer put the TV's apps beside a speaker")
        Fake.clear()
        store.refreshApps(force: true)
        try await Task.sleep(nanoseconds: 500_000_000)
        try check(Fake.calls().isEmpty, "it asked for apps for a speaker: \(Fake.calls())")
    }

    /// The TV's late answer doesn't count, and the speaker is asked next.
    @MainActor
    static func choosingMeanwhile() async throws {
        let store = try await opened()
        Fake.hold("status")
        store.refresh()
        try await until("the TV to be asked") { Fake.held("status") }
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        store.selectDevice("speaker:kitchen")
        Fake.letGo("status")
        try await until("the speaker's answer") { settled(store) && store.volume == 20 }
        try check(store.speakerMode && store.volumeReachable && store.lastError.isEmpty, "it says \(store.lastError)")
    }

    @MainActor
    static func anotherSpeakersAnswer() async throws {
        Fake.answer(volume: 12, speaker: Fake.speaker("den", volume: 77))
        let store = try await opened(speaker: "kitchen")
        try check(store.lastError.contains("Couldn't verify"), "it says \(store.lastError)")
        try await nothingToControl(store)
    }

    @MainActor
    static func nothingToControl(_ store: Store) async throws {
        try check(store.speakerMode && store.selectedSpeakerID == "kitchen", "another output was chosen")
        try check(!store.volumeReachable && store.speakerOutput == nil, "the speaker's controls work")
        Fake.clear()
        store.toggleMute()
        store.setVolume(50)
        store.playSpeaker("play")
        try check(!store.volumeChangePending && store.busy.isEmpty, "a command is on its way")
        try await Task.sleep(nanoseconds: 300_000_000)
        try check(Fake.actions().isEmpty, "a command was sent: \(Fake.actions())")
    }

    @MainActor
    static func anotherTVsAnswer() async throws {
        let remote = try await opened(polls: false)
        remote.selectDevice("speaker:kitchen")
        try await until("the speaker") { settled(remote) }
        Fake.answer(tv: "bedroom", volume: 14)
        remote.selectDevice("tv:living")
        try await until("the other TV's answer") { settled(remote) && !remote.lastError.isEmpty }
        try check(!remote.loaded && remote.volume != 14, "another TV's answer was taken for the one chosen")
    }

    /// The TV's, or the chosen speaker's, and never another device's.
    @MainActor
    static func comingUp() async throws {
        let store = try await opened()
        try check(store.comingUp == nil, "something is coming up without a schedule")
        Fake.answer(volume: 12, schedule: ["id": "1", "at": "2026-12-25T23:00:00Z", "command": "off"])
        store.refresh()
        try await until("the TV's schedule") { store.comingUp?.what == "turn off" }
        var kitchen = Fake.kitchen(volume: 20)
        kitchen["schedule"] = ["id": "2", "at": "2026-12-25T08:00:00Z", "command": "vol", "level": 20] as [String: Any]
        Fake.answer(volume: 12, speaker: kitchen, schedule: ["id": "1", "at": "2026-12-25T23:00:00Z", "command": "off"])
        store.selectDevice("speaker:kitchen")
        try check(store.comingUp == nil, "the TV's schedule is still shown for the speaker")
        try await until("the speaker's schedule") { settled(store) && store.comingUp?.what == "volume 20" }
        Fake.answer(volume: 12)
        store.refresh()
        try await until("another device's answer") { settled(store) && !store.lastError.isEmpty }
        try check(store.comingUp == nil, "a schedule is shown for a speaker that didn't answer")
    }

    // MARK: what's on the TV

    /// Only the remote asks, and only what the TV says counts.
    @MainActor
    static func whatsOn() async throws {
        Fake.answer(volume: 12, app: "youtube.leanback.v4", strip: Fake.youtube)
        _ = try await opened()
        try check(!Fake.calls().contains { $0.contains("--remote-controls") }, "the panel asks for a remote's keys")
        let remote = try await opened(polls: false)
        try check(remote.offers("search_youtube") && !remote.offers("inputs"), "YouTube has no search: \(remote.strip)")
        Fake.answer(volume: 12, app: "hdmi2", strip: Fake.hdmi)
        try await asked(remote)
        try check(remote.offers("inputs") && !remote.offers("search_youtube"), "an input has no inputs: \(remote.strip)")
        Fake.answer(volume: 12, app: "com.webos.app.btspeakerapp", strip: Fake.basic,
                    screenName: "Sound Share (Bluetooth speaker)", builtin: "soundShare")
        try await asked(remote)
        let share = Locale.current.language.languageCode?.identifier == "ar"
            ? "مشاركة الصوت (مكبّر صوت بلوتوث)" : "Sound Share (Bluetooth speaker)"
        try check(remote.statusLine.contains(share), "missing screen label")
        Fake.answer(volume: 12, app: "netflix", strip: Fake.basic)
        try await asked(remote)
        try check(!remote.statusLine.contains(share), "the last screen stayed after an app change")
        try check(!remote.offers("inputs") && !remote.offers("search_youtube"), "the keys of what was on before are there")
        Fake.answer(volume: 12, app: "youtube.leanback.v4") // an older rimokon doesn't say
        try await asked(remote)
        try check(!remote.offers("search_youtube"), "a key without word of what's on")
        var another = Fake.youtube
        another["target"] = "den"
        Fake.answer(volume: 12, app: "youtube.leanback.v4", strip: another)
        try await asked(remote)
        try check(!remote.offers("search_youtube"), "another TV's key")
    }

    @MainActor
    static func savedButton() async throws {
        Fake.answer(volume: 12, app: "youtube.leanback.v4", strip: Fake.youtube)
        Fake.buttonList([["name": "family_night", "service": "Netflix", "app_only": true],
                         ["name": "news", "service": "Netflix", "app_only": false]])
        let store = try await opened(polls: false)
        try check(store.offers("search_youtube"), "there was no old strip key to clear")
        store.refreshApps(force: true)
        try await until("a favourite and both saved buttons") { store.apps.count == 3 }
        let cards = store.apps
        try check(cards.map(\.label) == ["Netflix", "family night", "news"], "title labels missing")
        try check(Set(cards.map(\.id)).count == 3, "service or app ID used as a saved button key")
        Fake.clear()
        var old = cards[1]
        old.room = "previous/lg"
        store.openApp(old)
        try check(store.busy.isEmpty, "a button from the old room was sent")
        Fake.hold("show")
        defer { Fake.letGo("show") }
        store.openApp(cards[1])
        store.openApp(cards[1])   // two quick clicks
        try await until("saved show to be asked for") { Fake.held("show") }
        try await Task.sleep(nanoseconds: 300_000_000)   // a second one would have been noted by then
        try check(Fake.actions() == ["-t =living show family_night"], "the wrong TV or something besides the name was passed")
        try check(!store.offers("search_youtube"), "an old strip key survived a show launch")
        store.refresh()
        try await until("a status during launch") { !store.refreshing }
        try check(!store.offers("search_youtube"), "a poll brought search back during launch")
        Fake.letGo("show")
        try await until("the show command to finish") { store.busy.isEmpty }
        try check(store.statusLine.contains("Netflix") && (store.statusLine.contains("only") || store.statusLine.contains("فقط")), "the fallback wasn't explained")
        Fake.clear()
        Fake.hold("app")
        defer { Fake.letGo("app") }
        store.openApp(cards[0])
        try await until("the app button to be pressed") { Fake.held("app") }
        Fake.letGo("app")
        try await until("Netflix to open") { store.busy.isEmpty }
        try check(!store.statusLine.contains("only") && !store.statusLine.contains("فقط"),
                  "the app-only notice stuck to another press")
        try check(Fake.actions() == ["-t =living tv app family_night"], "an app turned into a show")
    }

    /// Asked for before another app was opened, or while it opens.
    @MainActor
    static func lateAnswer() async throws {
        Fake.answer(volume: 12, app: "youtube.leanback.v4", strip: Fake.youtube)
        let store = try await opened(polls: false)
        try check(store.offers("search_youtube"), "YouTube has no search")
        Fake.hold("status")
        store.refresh()
        try await until("the status to be asked for") { Fake.held("status") }
        store.openApp(AppButton(id: "netflix", label: "Netflix"))
        try check(!store.offers("search_youtube"), "the key of the app before is still there")
        try await until("the app to open") { store.busy.isEmpty }
        Fake.letGo("status")
        try await until("the late answer") { settled(store) }
        try check(!store.offers("search_youtube"), "a late answer brought the key back")
        try await asked(store)
        try check(store.offers("search_youtube"), "the next answer doesn't count")

        Fake.hold("app")
        store.openApp(AppButton(id: "netflix", label: "Netflix"))
        try await until("the app to be on its way") { Fake.held("app") }
        store.refresh()
        try await until("an answer meanwhile") { !store.refreshing }
        try check(!store.offers("search_youtube"), "an answer from while it opens brought the key back")
        Fake.answer(volume: 12, app: "netflix", strip: Fake.basic)
        Fake.letGo("app")
        try await until("the app to open") { settled(store) }
        try check(!store.offers("search_youtube"), "the key is back")
    }

    @MainActor
    static func videoStarting() async throws {
        Fake.answer(volume: 12, app: "hdmi2", strip: Fake.hdmi)
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        Fake.hold("youtube")
        session.playYouTube("dQw4w9WgXcQ")
        try check(!store.offers("inputs"), "the input's key is still there")
        try await until("the video to be on its way") { Fake.held("youtube") }
        try await asked(store)
        try check(!store.offers("inputs"), "an answer from while it starts brought the key back")
        Fake.answer(volume: 12, app: "youtube.leanback.v4", strip: Fake.youtube)
        Fake.letGo("youtube")
        try await until("the video") { session.ytStatus.isEmpty }
        try await asked(store)
        try check(store.offers("search_youtube"), "YouTube has no search once the video plays")
    }

    @MainActor
    static func inputs() async throws {
        Fake.answer(volume: 12, app: "hdmi2", strip: Fake.hdmi)
        let store = try await opened(polls: false)
        store.toggleInputs()
        try await until("the inputs") { !store.inputs.isEmpty }
        try check(Fake.actions().isEmpty && Fake.calls().last == "-t =living tv input --json", "it ran \(Fake.calls())")
        try check(store.inputs.map(\.title) == ["Console", "HDMI_2 (nothing connected)"], "the inputs are \(store.inputs.map(\.title))")
        store.toggleInputs()
        try check(store.inputs.isEmpty, "a second press doesn't close the list")

        store.toggleInputs()
        try await until("the inputs again") { !store.inputs.isEmpty }
        try await asked(store)
        try check(!store.inputs.isEmpty, "the same answer closed the list")
        Fake.answer(volume: 12, app: "hdmi1", strip: Fake.hdmi)
        try await asked(store)
        try check(store.inputs.isEmpty, "the list is still there on another input")

        Fake.hold("inputs")
        store.toggleInputs()
        try await until("the inputs to be asked for") { Fake.held("inputs") }
        Fake.answer(volume: 12, app: "netflix", strip: Fake.basic)
        try await asked(store)
        Fake.letGo("inputs")
        try await Task.sleep(nanoseconds: 500_000_000)
        try check(store.inputs.isEmpty, "a late list of inputs shows over an app")

        Fake.answer(volume: 12, app: "hdmi1", strip: Fake.hdmi)
        try await asked(store)
        store.toggleInputs()
        try await until("the inputs once more") { !store.inputs.isEmpty }
        store.chooseInput(store.inputs[0])
        try check(store.inputs.isEmpty && !store.offers("inputs"), "the list stays while the TV switches")
        try await until("the input") { Fake.actions() == ["-t =living tv input --exact HDMI_1"] && settled(store) }
    }

    /// Its buttons in the remote name the TV that has it, while that's in the settings.
    @MainActor
    static func castElsewhere() async throws {
        Fake.answer(volume: 12, others: ["den"])
        let menu = try await opened()
        let caster = Caster(store: menu)
        Fake.cast(["state": "playing", "title": "a", "tv": "den"])
        caster.watch(true)
        defer { caster.watch(false) }
        try await until("the cast") { caster.active }
        caster.control(["next"])
        try await until("next") { Fake.actions() == ["-t =den cast next"] }
        Fake.answer(volume: 12) // the den's TV is taken out: rimokon refuses its name now
        try await asked(menu)
        caster.control(["stop"])
        try await until("stop") { Fake.actions() == ["-t =den cast next", "cast stop"] }
        Fake.cast(["state": "paused", "title": "a"]) // an older service doesn't say which TV
        try await until("the older line") { caster.state == "paused" }
        caster.control(["toggle"])
        try await until("play") { Fake.actions() == ["-t =den cast next", "cast stop", "cast toggle"] }
    }

    /// Those picked go by their whole names, and all of them as that. A library's film goes to one TV. Re-sync lines them up.
    @MainActor
    static func castOnSeveral() async throws {
        let caster = Caster(store: try await opened())
        let link = "https://example.com/a.mp4"
        caster.castable = ["den", "living", "living_2"]
        caster.castTo = ["living", "den"]
        caster.playLink(link)
        try await until("the two picked") { Fake.actions() == ["cast play --to =living,=den --stdin"] }
        caster.castTo = ["den", "living_2", "living"]
        caster.playLink(link)
        try await until("all of them") { Fake.actions().last == "cast play --all --stdin" }
        caster.libraries = ["films"]
        caster.source = "films"
        caster.playLink(link)
        try await until("one TV") { Fake.actions().last == "cast play --stdin" }
        caster.source = ""
        caster.command(["resync"])
        try await until("re-sync") { Fake.actions().last == "cast resync" }
        try check(Fake.actions().count == 4, "it ran \(Fake.actions())")
    }

    /// A YouTube link can go to a TV that takes no video. What's picked follows what's typed.
    @MainActor
    static func castFollowsWhatsTyped() async throws {
        let caster = Caster(store: try await opened())
        let films = ["den", "living"], youTube = ["den", "living", "roku"]
        caster.offer(youTube, insteadOf: films)
        try check(caster.castTo.isEmpty && caster.castable == youTube, "it picked \(caster.castTo)")
        caster.castTo = ["roku", "den"]
        caster.offer(films, insteadOf: youTube)
        try check(caster.castTo == ["den"], "the Roku is still picked: \(caster.castTo)")
        caster.castTo = films // all of them
        caster.offer(youTube, insteadOf: films)
        try check(caster.castTo == youTube, "all TVs are \(caster.castTo)")
        caster.castTo = ["old", "den"] // the first is gone from the settings: cast says so
        caster.offer(films, insteadOf: youTube)
        try check(caster.castTo == ["old", "den"], "it forgot one: \(caster.castTo)")
        caster.offer(["living"], insteadOf: films) // nothing to pick from any more
        try check(caster.castTo.isEmpty, "\(caster.castTo) are picked and nothing shows it")
    }

    /// Nothing changes in the speakers without a yes, which is for just what was asked.
    @MainActor
    static func castOnSpeakers() async throws {
        Fake.casts(["kitchen", "guest_bath"])
        let store = try await opened()
        let caster = Caster(store: store)
        let shown = Shown(CastView().environmentObject(store).environmentObject(caster), size: NSSize(width: 860, height: 560))
        defer { shown.close() }
        caster.castTo = ["living"]
        caster.castOn = ["kitchen", "guest_bath"]
        try check(caster.castTo.isEmpty && !caster.broadcasting, "it plays on TVs and on speakers")
        Fake.asks("guest_bath leaves office, which goes on without it.", key: "0a1b2c")
        let play = "cast play --speakers =kitchen,=guest_bath --stdin --json"
        caster.playLink("https://radio.example/listen")
        try await until("the question") { shown.button("Go on") != nil }
        try check(caster.question?.text == "guest bath leaves office, which goes on without it.", "it asks \(caster.question?.text ?? "nothing")")
        try check(caster.error.isEmpty, "the question is an error too: \(caster.error)")
        shown.button("Leave it as it is")?.performClick(nil)
        try await until("the question to go") { caster.question == nil && shown.button("Go on") == nil }
        caster.playLink("https://radio.example/listen")
        try await until("the question again") { shown.button("Go on") != nil }
        try check(Fake.calls().filter { $0.hasPrefix(play) } == [play, play], "it ran \(Fake.calls())")
        shown.button("Go on")?.performClick(nil)
        try await until("the cast") { Fake.calls().contains(play + " --yes=0a1b2c") }

        // A queue of theirs asks as well when it goes on, and no other command does
        Fake.cast(["state": "stopped", "title": "a", "speakers": ["kitchen", "guest_bath"]])
        try await until("the queue of the speakers") { caster.status.speakers.count == 2 }
        caster.command(["toggle"])
        try await until("the question before it goes on") { caster.question?.args == ["toggle"] }
        caster.command(["vol", "up"])
        try await until("the volume") { Fake.calls().contains("cast vol up") }
    }

    /// It plays on the speaker that the app is for, until somebody picks others.
    @MainActor
    static func castWithoutATV() async throws {
        Fake.casts(["kitchen", "guest_bath"], withTV: false)
        let store = try await opened()
        let caster = Caster(store: store)
        try await until("the speaker that the app is for") { caster.speakers == ["kitchen"] }
        caster.playLink("https://radio.example/listen")
        try await until("the cast there") { Fake.calls().contains("cast play --speakers =kitchen --stdin --json") }
        caster.castOn = ["guest_bath"]
        caster.playLink("https://radio.example/listen")
        try await until("the cast on the other") { Fake.calls().contains("cast play --speakers =guest_bath --stdin --json") }
    }

    // MARK: the panel and the window

    @MainActor
    static func panel() async throws {
        let store = try await opened()
        let shown = Shown(PanelView().environmentObject(store).environmentObject(Caster(store: store)))
        defer { shown.close() }
        try await until("the TV's power switch and volume") {
            shown.all(NSSwitch.self).first?.state == .on && shown.level() == 12
        }
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        store.selectDevice("speaker:kitchen")
        try await until("the speaker's volume, and no power switch") {
            shown.all(NSSwitch.self).isEmpty && shown.level() == 20
        }
    }

    @MainActor
    static func remoteForASpeaker() async throws {
        let menu = try await opened()
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        let shown = Shown(RemoteWindow(initialSpeakerID: "kitchen", menuStore: menu).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        try await until("the speaker's volume") { shown.level() == 20 }
        try check(!Fake.calls().contains { $0.contains("tv pipe") }, "a remote for a speaker opened the TV's pipe")
        try check(!menu.speakerMode, "the panel changed with the remote")
    }

    @MainActor
    static func remoteForATV() async throws {
        let menu = try await opened()
        let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        try await until("the TV's pipe") { Fake.pipe() != nil }
        try check(Fake.calls().contains { $0.hasPrefix("-t =living tv pipe --target") }, "the pipe isn't tied to its TV: \(Fake.calls())")
        // The pipe says 32 and muted; rimokon status still says 12
        try await until("the panel to follow the pipe") { menu.volume == 32 && menu.muted }
        let pid = Fake.pipe()!
        // Held past the end, or the pipe would end just because nothing has its session any more
        guard let session = shown.all(PadView.self).first?.session else { throw failure("no touchpad with a session") }
        shown.close()
        try await until("the pipe to end with the window") { kill(pid, 0) != 0 }
        withExtendedLifetime(session) {}
    }

    /// The pipe is opened again when rimokon status reaches the TV at another address.
    @MainActor
    static func anotherAddress() async throws {
        let menu = try await opened()
        let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        try await until("the pipe") { menu.volume == 32 }
        let before = Fake.pipes()
        Fake.answer(volume: 12, endpoint: "receiver-b:3001")
        try await until("another pipe") { Fake.pipes().count > before.count }
        try check(Fake.pipes().allSatisfy { $0.hasPrefix("-t =living ") }, "it ran \(Fake.pipes())")
    }

    /// Opening a remote wakes its TV, but not for one that went back to a TV from a speaker.
    @MainActor
    static func wakes() async throws {
        Fake.pipeSays(["power": "Standby"])
        for (kind, wake, open, tied) in [
            ("androidtv", "", "tv pipe", "-t =living tv pipe"),
            ("lg", "token", "-t =living tv pipe --target --wake-on-open --wake-target=token", "-t =living tv pipe --target"),
        ] {
            Fake.clear()
            Fake.answer(kind: kind, volume: 12, wake: wake)
            let store = try await opened(polls: false)
            let first = RemoteSession()
            first.store = store
            first.start()
            defer { first.stop() }
            try await until("the pipe") { first.connected }
            if kind == "lg" { // its pipe does it
                try await Task.sleep(nanoseconds: 500_000_000)
                try check(Fake.actions().isEmpty, "it ran \(Fake.actions())")
            } else {
                try await until("the TV to be turned on") { Fake.actions() == ["tv on"] }
            }
            try check(Fake.pipes() == [open], "\(kind): the pipe is \(Fake.pipes())")
            first.stop()

            Fake.answer(kind: kind, volume: 12, speaker: Fake.kitchen(volume: 20), wake: wake)
            store.selectDevice("speaker:kitchen")
            try await until("the speaker") { settled(store) && store.volume == 20 }
            Fake.answer(kind: kind, volume: 12, wake: wake)
            store.selectDevice("tv:living")
            try await until("the TV") { settled(store) && store.loaded }
            Fake.clear()
            let second = RemoteSession()
            second.store = store
            second.start()
            defer { second.stop() }
            try await until("the pipe of a remote that went back") { second.connected }
            try await Task.sleep(nanoseconds: 500_000_000)
            try check(Fake.pipes() == [tied] && Fake.actions().isEmpty, "\(kind), back from a speaker: it ran \(Fake.calls())")
            second.playYouTube("dQw4w9WgXcQ")
            try await until("the video on its TV") { Fake.actions() == ["-t =living tv youtube --stdin"] }
        }
    }

    /// Even at the smallest size the fifth and ninth buttons get their own rows.
    @MainActor
    static func fullAppRows() async throws {
        let menu = try await opened()
        let store = try await opened(polls: false)
        let favourites: [[String: Any]] = ["Netflix", "Prime", "Plex", "YouTube"].map {
            ["id": $0, "label": $0, "available": true]
        }
        let names = ["news", "family_night", "series", "sport", "سهرة_العائلة_في_نهاية_الأسبوع_بعد_العشاء"]
        Fake.buttonList([], apps: favourites)
        let shown = Shown(RemoteView(menuStore: menu).environmentObject(store).environmentObject(Caster(store: menu)),
                          size: NSSize(width: 380, height: 640))
        defer { shown.close() }
        try await until("four favourites") {
            store.apps.count == 4 && shown.keys().count == 9 && shown.pad() > 0 && Fake.pipe() != nil
        }
        try await Task.sleep(nanoseconds: 500_000_000)
        let keys = shown.keys()
        guard let volume = shown.all(NSSlider.self).first else { throw failure("no TV volume slider") }
        let volumeFrame = volume.convert(volume.bounds, to: nil)
        var pad = shown.pad()
        for count in [1, 5] {
            let titles: [[String: Any]] = names.prefix(count).map {
                ["name": $0, "service": "Netflix", "app_only": false]
            }
            Fake.buttonList(titles, apps: favourites)
            store.refreshApps(force: true)
            try await until("another row of shows") { store.apps.count == 4 + count && shown.pad() < pad }
            try check(shown.pad() > 0 && shown.keys() == keys, "with \(count) shows the pad disappeared or keys moved")
            try check(volume.convert(volume.bounds, to: nil) == volumeFrame, "adding shows moved the volume slider")
            pad = shown.pad()
        }
    }

    /// What's on and what's cast come and go in the touchpad's own room.
    @MainActor
    static func whatPlaysMovesNoKey() async throws {
        let menu = try await opened()
        let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        try await until("the remote's keys") { shown.keys().count == 9 && shown.pad() > 0 && Fake.pipe() != nil }
        try await Task.sleep(nanoseconds: 500_000_000)
        let keys = shown.keys(), pad = shown.pad()

        func same(_ what: String) throws {
            let now = shown.keys()
            for (name, place) in keys {
                try check(now[name] == place, "\(what) moves \(name) from \(place) to \(now[name] ?? .zero)")
            }
        }
        Fake.cast(["state": "playing", "title": "a", "tv": "living", "position": 60, "duration": 600])
        try await until("the cast and its bar") { shown.all(NSSlider.self).count == 2 && shown.pad() < pad }
        try same("a cast")
        let withBar = shown.pad()
        Fake.cast(["state": "playing", "title": "a", "tv": "den", "position": 60, "duration": 600])
        try await until("a cast on another TV, without a bar") { shown.all(NSSlider.self).count == 1 && shown.pad() > withBar && shown.pad() < pad }
        try same("a cast on another TV")
        Fake.cast(["state": "idle"])
        try await until("the touchpad's own size") { shown.pad() == pad }
        try same("the end of a cast")

        for (what, strip) in [("YouTube", Fake.youtube), ("an input", Fake.hdmi)] {
            Fake.answer(volume: 12, app: what, strip: strip)
            Fake.clear()
            try await until(what) { Fake.calls().contains { $0.contains("--remote-controls") } }
            try await Task.sleep(nanoseconds: 500_000_000)
            try same(what)
            try check(shown.pad() == pad, "\(what) changes the touchpad")
        }
    }

    /// What YouTube plays on an LG, by the pipe's word: its title, and a bar to jump in it, but not in an ad.
    /// Each of them takes its room from the touchpad.
    @MainActor
    static func jumpInTheVideo() async throws {
        Fake.answer(volume: 12, app: "youtube", strip: Fake.youtube)
        let menu = try await opened()
        func video(_ state: String) -> [String: Any] {
            ["app": "YouTube", "id": "f1", "title": "Ferries", "channel": "Boats", "state": state, "position": 60, "duration": 300]
        }
        // By the sliders' places, 0 to 100: the volume's, and the bar's
        let steps: [(String, Any, [Double])] = [("nothing", NSNull(), [12]), ("an ad", video("ad"), [12]), ("a video", video("paused"), [12, 20])]
        var keys: [String: NSRect] = [:]
        var room = CGFloat.infinity
        for (what, playing, levels) in steps {
            Fake.pipeSays(["playing": playing])
            let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
            defer { shown.close() }
            try await until("the remote with \(what)") {
                shown.keys().count == 9 && shown.pad() > 0 && shown.pad() < room && shown.levels().sorted() == levels
            }
            try await Task.sleep(nanoseconds: 500_000_000)
            try check(shown.levels().sorted() == levels, "\(what): the sliders are at \(shown.levels())")
            if keys.isEmpty { keys = shown.keys() }
            try check(shown.keys() == keys, "\(what) moves the keys from \(keys) to \(shown.keys())")
            room = shown.pad()

            guard let session = shown.all(PadView.self).first?.session else { throw failure("no touchpad with a session") }
            session.seek(to: 150) // no bar: nothing to jump in
            if levels.count == 2 {
                try await until("the bar after a jump") { shown.levels().sorted() == [12, 50] }
                try await until("the jump") { !Fake.sent().isEmpty }
            }
        }
        try check(Fake.sent() == ["seek 150"], "it was sent \(Fake.sent())")
    }

    /// Nine app buttons, a cast and the TV's inputs in the smallest window: they share the touchpad's
    /// room and never leave it. A list of inputs that needs it all scrolls, and the cast waits for it.
    @MainActor
    static func smallestRemote() async throws {
        Fake.buttonList([], apps: (1...9).map { ["id": "app\($0)", "label": "App \($0)", "available": true] })
        Fake.answer(volume: 12, app: "hdmi2", strip: Fake.hdmi)
        let menu = try await opened()
        let store = try await opened(polls: false)
        let shown = Shown(RemoteView(menuStore: menu).environmentObject(store).environmentObject(Caster(store: menu)),
                          size: NSSize(width: 380, height: 640))
        defer { shown.close() }
        try await until("nine apps and the keys") {
            store.apps.count == 9 && store.offers("inputs") && shown.keys().count == 9 && shown.pad() > 0 && Fake.pipe() != nil
        }
        try await Task.sleep(nanoseconds: 500_000_000)
        let keys = shown.keys(), room = shown.frames(PadView.self)[0]
        guard let volume = shown.frames(NSSlider.self).first else { throw failure("no TV volume slider") }

        func fits(_ what: String) throws {
            try check(shown.keys() == keys && shown.frames(NSSlider.self).contains(volume), "\(what) moves the keys or the volume")
            let parts = shown.frames(NSSlider.self).filter { $0 != volume } + shown.frames(NSScrollView.self)
                + shown.frames(PadView.self).filter { $0.height > 0 }
            for (i, part) in parts.enumerated() {
                try check(room.insetBy(dx: -1, dy: -1).contains(part), "\(what): \(part) is outside the room of \(room)")
                try check(!parts[..<i].contains { $0.insetBy(dx: 1, dy: 1).intersects(part) }, "\(what): two of \(parts) overlap")
            }
        }
        func settle(_ what: String, _ done: () -> Bool) async throws {
            try await until(what) { done() }
            try await Task.sleep(nanoseconds: 300_000_000)
            try fits(what)
        }
        Fake.cast(["state": "playing", "title": "a", "tv": "living", "position": 60, "duration": 600])
        try await settle("a cast") { shown.all(NSSlider.self).count == 2 }
        // Its title and its line are between the two
        let bar = shown.frames(NSSlider.self).first { $0 != volume } ?? .zero, pad = shown.frames(PadView.self)[0]
        try check(pad.minY - bar.maxY > 30, "the touchpad \(pad) covers the title of the cast with its bar at \(bar)")

        store.toggleInputs()
        try await settle("two inputs and a cast") { !store.inputs.isEmpty && shown.pad() < pad.height }
        try check(shown.all(NSSlider.self).count == 2, "a short list of inputs hides the cast in \(room)")
        store.toggleInputs()
        try await settle("the list's end") { shown.pad() == pad.height }

        Fake.inputs(30)
        store.toggleInputs()
        try await settle("thirty inputs in place of the cast") {
            shown.all(NSSlider.self).count == 1 && shown.all(NSScrollView.self).count == 1
        }
        store.toggleInputs()
        try await settle("the cast after the list") { shown.all(NSSlider.self).count == 2 && shown.pad() == pad.height }
    }

    // MARK: one TV's pipe and no other's

    /// Its level counts, also when the pipe to the address before said one meanwhile; a mute that
    /// waited there holds nothing back any more.
    @MainActor
    static func statusFromElsewhere() async throws {
        let store = try await opened(polls: false)
        guard let before = store.tvAudioTarget, let event = TVPipeVolume(["volume": 33, "muted": false]) else {
            throw failure("no LG to hear from")
        }
        Fake.answer(volume: 40, endpoint: "receiver-b:3001")
        Fake.hold("status")
        store.refresh()
        try await until("the status to be asked for") { Fake.held("status") }
        store.applyTVVolume(event, from: before)
        try check(store.volume == 33, "the pipe's level isn't shown")
        Fake.letGo("status")
        try await until("the TV's answer") { settled(store) }
        try check(store.volume == 40, "the level of the address before stays: \(store.volume)")

        Fake.hold("mute")
        defer { Fake.letGo("mute") }
        store.toggleMute()
        try await until("the mute to be on its way") { Fake.held("mute") && store.tvMuteInFlight }
        for endpoint in ["receiver-c:3001", "receiver-b:3001"] {
            Fake.answer(volume: 40, endpoint: endpoint)
            store.refresh()
            try await until(endpoint) { !store.refreshing && store.tvAudioTarget?.endpoint == endpoint }
        }
        try check(!store.tvMuteInFlight, "a mute from before the TV was elsewhere still counts")
    }

    /// It has said which TV it has, and nothing goes out or counts before it's ready.
    @MainActor
    static func pipeNotReady() async throws {
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        Fake.pipeNames([["target": ["id": "living", "endpoint": "receiver-a:3001"]], ["volume": 40, "muted": true]])
        Fake.hold("pipe")
        defer { Fake.letGo("pipe") }
        session.start()
        defer { session.stop() }
        try await until("the pipe") { Fake.held("pipe") }
        try await Task.sleep(nanoseconds: 300_000_000)
        session.rebindAudio(to: store.tvAudioTarget) // as after each status
        session.key("HOME")
        try check(!session.connected && session.error.isEmpty, "it's connected, or says \(session.error)")
        try check(store.volume == 12 && !store.muted, "a level from before it was ready was taken")
        Fake.letGo("pipe")
        try await until("the pipe to be ready") { session.connected }
        session.key("BACK")
        try await until("a key") { Fake.sent().contains("key BACK") }
        try check(Fake.sent() == ["key BACK"], "it was sent \(Fake.sent())")
    }

    /// The TV that the pipe before had doesn't count for it.
    @MainActor
    static func pipeWithoutItsTV() async throws {
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("the first pipe") { session.connected }
        session.stop()
        Fake.pipeNames([])
        session.start()
        try await until("the second pipe") { session.pipeReady }
        try check(!session.connected && session.error.contains("Can't verify"), "a pipe to no TV in particular is used; it says \(session.error)")
    }

    /// The remote's own session, once it's connected.
    @MainActor
    static func connected(_ shown: Shown) async throws -> RemoteSession {
        try await until("the remote to be connected") { shown.all(PadView.self).first?.session?.connected == true }
        guard let session = shown.all(PadView.self).first?.session else { throw failure("no touchpad with a session") }
        return session
    }

    /// Its pipe ends by itself, and the TV is gone for a while: the open window connects again without a press (#185).
    /// Only its opening wakes the TV, or has it ask about this Mac. A window that's closed has given up.
    @MainActor
    static func connectsAgain() async throws {
        try check(RemoteSession.tryAgainAfter == 3, "it tries again after \(RemoteSession.tryAgainAfter) s")
        RemoteSession.tryAgainAfter = 1
        defer { RemoteSession.tryAgainAfter = 3 }
        Fake.answer(volume: 12, wake: "token")
        let menu = try await opened()
        let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        let session = try await connected(shown)
        try await until("the first pipe's process") { Fake.pipe() != nil }
        let first = Fake.pipe()!

        Fake.says(tv: Fake.den(volume: nil, why: "unreachable"))
        Fake.pipeFails("rimokon: the TV doesn't answer")
        kill(first, SIGKILL)
        try await until("the end of the pipe") { !session.connected }
        try await until("another try, and one more") { Fake.pipes().count >= 3 }
        try check(!session.connected, "it's connected to a TV that's gone")
        Fake.answer(volume: 12, wake: "token")
        Fake.pipeFails("")
        try await until("the remote to be connected again") { session.connected && Fake.pipe() != first }
        try check(session.error.isEmpty, "it still says \(session.error)")
        let pipes = Fake.pipes(), asks = Fake.asks()
        try check(pipes[0].contains("--wake-on-open") && !pipes.dropFirst().contains { $0.contains("--wake-on-open") },
                  "the pipes are \(pipes)")
        try check(asks[0] == "asks" && asks.count == pipes.count && asks.dropFirst().allSatisfy { $0 == "1" },
                  "of \(pipes.count) pipes these may have the TV ask: \(asks)")
        try check(Fake.actions().isEmpty, "it ran \(Fake.actions())")
        session.key("BACK")
        try await until("a key") { Fake.sent().last == "key BACK" }

        Fake.pipeFails("rimokon: the TV doesn't answer")
        kill(Fake.pipe()!, SIGKILL)
        try await until("the end of that one") { !session.connected }
        shown.close()
        let last = Fake.pipes().count
        try await Task.sleep(nanoseconds: 2_000_000_000)
        try check(Fake.pipes().count == last, "the closed window went on: \(Fake.pipes())")
        withExtendedLifetime(session) {} // or the tries would end just because nothing has it any more
    }

    /// A remote that went back to its TV closes that TV's controls while rimokon status can't tell which one it is,
    /// and opens them again. Nobody asked for that, so the TV doesn't ask either.
    @MainActor
    static func backByItself() async throws {
        let menu = try await opened()
        let store = try await opened(polls: false)
        let shown = Shown(RemoteView(menuStore: menu).environmentObject(store).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        _ = try await connected(shown)
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        store.selectDevice("speaker:kitchen")
        try await until("the speaker") { settled(store) && store.speakerMode && store.volume == 20 && shown.pad() == 0 }
        Fake.answer(volume: 12)
        store.selectDevice("tv:living")
        _ = try await connected(shown)
        try check(Fake.asks() == ["asks", "asks"], "going back to the TV is asking for it: \(Fake.asks())")
        Fake.fail(1, speakers: [])
        try await asked(store)
        try await until("the TV's controls to go") { !store.loaded && shown.pad() == 0 }
        Fake.answer(volume: 12)
        try await asked(store)
        _ = try await connected(shown)
        try check(Fake.asks() == ["asks", "asks", "1"], "the pipes may have the TV ask: \(Fake.asks())")
    }

    /// Somebody who picks another TV in the panel wants that one, so it may ask, as on Linux. It doesn't again when it
    /// only gets another address.
    @MainActor
    static func pickedElsewhere() async throws {
        Fake.answer(volume: 12, others: ["den"])
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("the remote to be connected") { session.connected }
        for (endpoint, pipes) in [("receiver-b:3001", 2), ("receiver-c:3001", 3)] {
            Fake.answer(tv: "den", volume: 12, others: ["den"], endpoint: endpoint)
            Fake.pipeNames([["target": ["id": "den", "endpoint": endpoint]]])
            try await asked(store)
            session.rebindAudio(to: store.tvAudioTarget) // the window does it
            try await until("pipe \(pipes)") { Fake.asks().count == pipes && session.connected }
        }
        try check(Fake.asks() == ["asks", "asks", "1"], "the pipes may have the TV ask: \(Fake.asks())")
    }

    /// A TV that's off is turned on as its remote opens, and the window says that, and not that the TV can't be
    /// reached. A TV that can't be controlled for another reason isn't said to be coming.
    @MainActor
    static func turnsOn() async throws {
        var off = Fake.den(volume: nil, why: "unreachable"), unpaired = Fake.den(volume: nil, why: "not_paired")
        off["wake_target"] = "token"
        unpaired["wake_target"] = "token"
        Fake.says(tv: off)
        Fake.pipeFails("rimokon: the TV doesn't answer")
        defer { Fake.pipeFails("") }
        RemoteSession.tryAgainAfter = 1
        defer { RemoteSession.tryAgainAfter = 3 }
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("another try") { Fake.pipes().count >= 2 }
        try check(session.turnsOn(store) && session.line(store) == "Turning the TV on…", "it says \(session.line(store))")
        Fake.says(tv: unpaired)
        try await asked(store)
        try check(!session.turnsOn(store) && session.line(store) == WhyNot.notPaired.line, "it says \(session.line(store))")
        Fake.answer(volume: 12, wake: "token")
        Fake.pipeFails("")
        try await until("the TV") { session.connected && settled(store) && store.tvOn }
        try check(session.line(store) == "On", "once it's there it says \(session.line(store))")
        session.stop()
        Fake.says(tv: Fake.den(volume: nil, why: "unreachable"))
        try await asked(store)
        session.start()
        try check(!session.turnsOn(store) && session.line(store) == WhyNot.unreachable.line,
                  "of a TV that it can't turn on it says \(session.line(store))")
        session.stop()

        // A TV that isn't an LG keeps its connection as it comes on. The window doesn't say Off until the next status
        var box = Fake.den(volume: nil, why: "off")
        box["backend"] = "androidtv"
        Fake.says(tv: box)
        try await asked(store)
        let before = Fake.statuses()
        Fake.pipeSaysOnce([["power": "Standby"], ["power": "Active"]])
        session.start()
        try await until("a status as it connects, and one as the TV is on") { Fake.statuses() == before + 2 }
        session.stop()

        // One that's silent from the start is turned on too, but not if another device is there
        for (why, turnedOn) in [("another_device", []), ("unreachable", ["tv on"])] {
            box["reason"] = why
            Fake.says(tv: box)
            try await asked(store)
            Fake.clear()
            Fake.pipeFails("rimokon: the TV doesn't answer")
            session.start()
            try await until("two more tries") { Fake.pipes().count >= 3 }
            try check(Fake.actions() == turnedOn && session.turnsOn(store) == !turnedOn.isEmpty,
                      "\(why): it ran \(Fake.actions()), and says \(session.line(store))")
            session.stop()
            try check(session.error.isEmpty, "a closed remote still says \(session.error)")
        }
        Fake.turningOnFails("rimokon: no MAC address saved yet")
        session.start()
        try await until("the command to fail, and the window to say so") {
            Fake.actions().count == 2 && !session.turnsOn(store) && session.line(store) == WhyNot.unreachable.line
        }
        session.stop()
    }

    /// An LG takes no keys from a pipe that was opened in standby once it's on, so it gets another one.
    @MainActor
    static func comesOn() async throws {
        Fake.pipeSaysOnce([["power": "Active Standby"], ["power": "Active"]])
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("another pipe") { Fake.pipes().count == 2 && session.connected }
        try await Task.sleep(nanoseconds: 500_000_000)
        try check(Fake.pipes().count == 2 && session.connected, "it ran \(Fake.pipes())")
        try check(Fake.asks() == ["asks", "1"], "the pipes may have the TV ask: \(Fake.asks())")
    }

    // MARK: a key that the TV holds itself

    /// What a pipe says for a TV with its own holds. Without Info, the test sees when it was taken.
    static let holds: [String: Any] = ["ready": true, "hold_keys": ["UP"], "info": false]

    @MainActor
    static func heldAtTheEnd() async throws {
        Fake.answer(kind: "androidtv", volume: 12)
        Fake.pipeSays(holds)
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        session.start()
        defer { session.stop() }
        try await until("the pipe") { session.connected && !session.tvInfo }
        try check(session.press("UP") != nil, "the key was refused")
        try await until("the hold") { Fake.sent() == ["hold UP"] }
        session.stop()
        try await until("its end") { Fake.sent() == ["hold UP", "release UP"] }
    }

    @MainActor
    static func remoteWithHolds(_ menu: Store) async throws -> (Shown, RemoteSession) {
        let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
        try await until("the remote's pipe") {
            guard let session = shown.all(PadView.self).first?.session else { return false }
            return session.connected && !session.tvInfo
        }
        guard let session = shown.all(PadView.self).first?.session else { throw failure("no touchpad with a session") }
        return (shown, session)
    }

    @MainActor
    static func lettingGo() async throws {
        Fake.answer(kind: "androidtv", volume: 12)
        Fake.pipeSays(holds)
        let menu = try await opened()
        let (shown, session) = try await remoteWithHolds(menu)
        defer { shown.close() }
        guard let up = shown.key("UP") else { throw failure("no UP key") }
        let middle = up.convert(NSPoint(x: up.bounds.midX, y: up.bounds.midY), to: nil)
        let mouse = { (kind: NSEvent.EventType, place: NSPoint) -> NSEvent in
            NSEvent.mouseEvent(with: kind, location: place, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                               windowNumber: shown.number, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)!
        }
        let click = { up.mouseDown(with: mouse(.leftMouseDown, middle)) }
        let press = { _ = session.press("UP") }
        let ways: [(String, () -> Void, () -> Void)] = [
            ("the mouse button", click, { up.mouseUp(with: mouse(.leftMouseUp, middle)) }),
            ("the mouse off the key", click, { up.mouseDragged(with: mouse(.leftMouseDragged, NSPoint(x: -50, y: -50))) }),
            ("another window", press, { NotificationCenter.default.post(name: NSWindow.didResignKeyNotification, object: nil) }),
            ("the app's end", press, { NotificationCenter.default.post(name: NSApplication.willTerminateNotification, object: nil) }),
        ]
        for (what, begin, end) in ways {
            let before = Fake.sent().count
            begin()
            try await until("a hold, for " + what) { Fake.sent().dropFirst(before) == ["hold UP"] }
            end()
            try await until(what + " to end it") { Fake.sent().dropFirst(before) == ["hold UP", "release UP"] }
        }
    }

    @MainActor
    static func heldOnTheKeyboard() async throws {
        Fake.answer(kind: "androidtv", volume: 12)
        Fake.pipeSays(holds)
        let menu = try await opened()
        let (shown, session) = try await remoteWithHolds(menu)
        defer { shown.close() }
        let arrow = { (kind: NSEvent.EventType, again: Bool) in
            NSApp.sendEvent(NSEvent.keyEvent(with: kind, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                             windowNumber: shown.number, context: nil, characters: "\u{F700}",
                                             charactersIgnoringModifiers: "\u{F700}", isARepeat: again, keyCode: 126)!)
        }
        arrow(.keyDown, false)
        try await until("the hold") { Fake.sent() == ["hold UP"] }
        arrow(.keyDown, true)
        try await Task.sleep(nanoseconds: 600_000_000)
        try check(Fake.sent() == ["hold UP"], "a repeat sent \(Fake.sent())")
        arrow(.keyUp, false)
        try await until("its end") { Fake.sent() == ["hold UP", "release UP"] }
        try await Task.sleep(nanoseconds: 600_000_000)
        try check(Fake.sent() == ["hold UP", "release UP"], "the key's end sent \(Fake.sent())")
        withExtendedLifetime(session) {}
    }

    @MainActor
    static func typingEndsAHold() async throws {
        Fake.answer(kind: "androidtv", volume: 12)
        Fake.pipeSays(holds)
        let menu = try await opened()
        let (shown, session) = try await remoteWithHolds(menu)
        defer { shown.close() }
        try check(session.press("UP") != nil, "the key was refused")
        try await until("the hold") { Fake.sent() == ["hold UP"] }
        try check(shown.clickInTheTextBox(), "no text box to type in")
        try await until("its end") { Fake.sent() == ["hold UP", "release UP"] }
    }

    // MARK: choosing an output

    /// The current TV and the speakers: another TV is the TV picker's.
    @MainActor
    static func offers(_ shown: Shown, _ what: String) async throws {
        do {
            try await until(what) { shown.outputs() == ["Living", "Kitchen · Sonos"] }
        } catch {
            throw failure("\(what) offers \(shown.menus())")
        }
    }

    @MainActor
    static func outputsInThePanel() async throws {
        Fake.answer(volume: 12, others: ["den"])
        let store = try await opened()
        let shown = Shown(PanelView().environmentObject(store).environmentObject(Caster(store: store)))
        defer { shown.close() }
        try await offers(shown, "the panel for a TV")
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20), others: ["den"])
        shown.choose("Kitchen · Sonos")
        try await until("the speaker, at once") { store.speakerMode && settled(store) }
        try await offers(shown, "the panel for a speaker")
        shown.choose("Living")
        try await until("the TV") { !store.speakerMode && settled(store) && store.loaded }
    }

    @MainActor
    static func outputsInARemote() async throws {
        Fake.answer(volume: 12, others: ["den"])
        let menu = try await opened()
        let store = try await opened(polls: false)
        let shown = Shown(RemoteView(menuStore: menu).environmentObject(store).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        func choose(_ title: String, _ answer: String) async throws {
            let now = store.deviceSelection, shows = shown.output()
            shown.choose(title)
            try await until("the question before \(title)") { shown.button(answer) != nil }
            try check(store.deviceSelection == now, "it went to \(title) without an answer")
            shown.button(answer)?.performClick(nil)
            try await until("the question to go") { shown.button(answer) == nil }
            guard answer == "Cancel" else { return }
            try check(store.deviceSelection == now, "it went to \(title) after all")
            try await until("the picker to show \(shows ?? "nothing") again") { shown.output() == shows }
        }
        try await offers(shown, "a TV's remote")
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20), others: ["den"])
        try await choose("Kitchen · Sonos", "Cancel")
        try await choose("Kitchen · Sonos", "Switch")
        try await until("the speaker") { store.speakerMode && settled(store) && shown.pad() == 0 }
        try await offers(shown, "a speaker's remote")
        Fake.hold("status")
        defer { Fake.letGo("status") }
        try await choose("Living", "Switch")
        try check(!store.speakerMode && !store.loaded, "the TV's controls are there before it answers")
        // The next press is on the picker that comes now, not on the speaker's, which goes
        try await until("the speaker's controls to go") { shown.all(NSSlider.self).isEmpty }
        try await offers(shown, "a remote whose TV hasn't answered")
        try await choose("Kitchen · Sonos", "Cancel")
        Fake.letGo("status")
        try await until("the TV") { settled(store) && store.loaded }
    }

    /// The TV's answer puts its own remote in the window, and what was picked before it still waits for a word.
    @MainActor
    static func pickedBeforeTheTVAnswers() async throws {
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        let menu = try await opened()
        let store = try await opened(speaker: "kitchen", polls: false)
        let shown = Shown(RemoteView(menuStore: menu).environmentObject(store).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        try await until("the speaker's remote") { shown.level() == 20 && settled(store) }
        Fake.hold("status")
        defer { Fake.letGo("status") }
        store.selectDevice("tv:living")
        try await until("the remote of a TV that hasn't answered") { Fake.held("status") && shown.all(NSSlider.self).isEmpty }
        try await offers(shown, "a remote whose TV hasn't answered")
        shown.choose("Kitchen · Sonos")
        try await until("the question") { shown.button("Switch") != nil }
        Fake.letGo("status")
        try await until("the TV's own remote") { store.loaded && shown.pad() > 0 }
        try await Task.sleep(nanoseconds: 500_000_000)   // a question that goes is off the screen by then
        try check(shown.button("Switch") != nil && !store.speakerMode, "the TV's answer took the question away")
        shown.button("Switch")?.performClick(nil)
        try await until("the speaker that was picked") { store.speakerMode && settled(store) && shown.level() == 20 }
    }

    /// Its pipe ends, and nothing of that time is there when it comes back.
    @MainActor
    static func leavingATV() async throws {
        let menu = try await opened()
        let store = try await opened(polls: false)
        let shown = Shown(RemoteView(menuStore: menu).environmentObject(store).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        try await until("the TV's pipe and touchpad") { Fake.pipe() != nil && shown.pad() > 0 }
        let pid = Fake.pipe()!
        guard let session = shown.all(PadView.self).first?.session else { throw failure("no touchpad with a session") }
        session.ytStatus = "Nothing found"
        try await until("a search in place of the touchpad") { shown.all(PadView.self).isEmpty }
        Fake.answer(volume: 12, speaker: Fake.kitchen(volume: 20))
        store.selectDevice("speaker:kitchen")
        try await until("the pipe to end with the TV's remote") { kill(pid, 0) != 0 }
        try await until("the speaker") { settled(store) && store.volume == 20 }
        Fake.answer(volume: 12)
        store.selectDevice("tv:living")
        try await until("the touchpad, without the search") { shown.pad() > 0 }
        withExtendedLifetime(session) {}
    }

    /// The other TVs are offered, and all that the move said is shown.
    @MainActor
    static func move() async throws {
        Fake.answer(volume: 12)
        let alone = try await opened()
        try check(alone.moveTargets.isEmpty, "a move is offered with one TV")
        Fake.answer(volume: 12, others: ["den", "guest_room"])
        let store = try await opened()
        try check(store.moveTargets.map(\.id) == ["den", "guest_room"], "it offers \(store.moveTargets.map(\.id))")
        Fake.move(0, "Moving playback from living to den…\nNetflix is open on den. living is paused.\n")
        store.moveTo(store.tvs[0])
        store.moveTo(store.moveTargets[0])
        try check(store.moving && store.moveSaid == "Moving to Den… Living goes on until it plays there.", "it says \(store.moveSaid)")
        store.moveTo(store.moveTargets[1]) // one at a time
        try await until("the move") { !store.moving }
        try check(Fake.actions() == ["-t =living move =den"], "it ran \(Fake.actions())")
        try check(store.moveSaid == "Netflix is open on den. living is paused." && !store.moveFailed, "it says \(store.moveSaid)")
        Fake.move(1, "")
        store.moveTo(store.moveTargets[1])
        try await until("the refusal") { !store.moving }
        try check(store.moveFailed && store.moveSaid == "exited with 1", "it says \(store.moveSaid)")
    }

    // MARK: helpers

    /// A whole question and its answer from here on.
    @MainActor
    static func asked(_ store: Store) async throws {
        try await until("the status before") { settled(store) }
        store.refresh()
        try await until("the status") { settled(store) }
    }

    @MainActor
    static func opened(speaker: String? = nil, polls: Bool = true) async throws -> Store {
        let store = Store(initialSpeakerID: speaker, pollWhenIdle: polls)
        try await until("the first status") { settled(store) && store.loaded }
        return store
    }

    @MainActor
    static func settled(_ store: Store) -> Bool {
        !store.refreshing && store.busy.isEmpty && !store.tvMuteInFlight && !store.volumeChangePending && !store.pressing
    }

    @MainActor
    static func until(_ what: String, _ condition: () -> Bool) async throws {
        let end = Date().addingTimeInterval(10)
        while !condition() {
            if Date() > end { throw failure("still waiting for " + what + "; it ran \(Fake.calls())") }
            try await Task.sleep(nanoseconds: 30_000_000)
        }
    }

    static func check(_ condition: Bool, _ message: String) throws {
        if !condition { throw failure(message) }
    }

    static func failure(_ message: String) -> NSError {
        NSError(domain: "AppTests", code: 1, userInfo: [NSLocalizedDescriptionKey: message])
    }

    static func say(_ line: String) {
        FileHandle.standardOutput.write(Data((line + "\n").utf8))
    }
}

/// A view on screen, as a window has it.
@MainActor
final class Shown {
    private final class Switch: ObservableObject { @Published var on = true }

    private struct Frame: View {
        @ObservedObject var open: Switch
        let content: AnyView
        var body: some View {
            if open.on { content }
        }
    }

    private let window: NSWindow
    private let open = Switch()

    init<Content: View>(_ content: Content, size: NSSize = NSSize(width: 400, height: 720)) {
        window = NSWindow(contentRect: NSRect(origin: .zero, size: size), styleMask: [.titled],
                          backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        // The size is the content's too: a window goes down to the least that a hosting view needs
        window.contentView = NSHostingView(rootView: Frame(open: open, content: AnyView(content.frame(width: size.width, height: size.height))))
        window.orderFrontRegardless()
    }

    func close() {
        open.on = false
        window.orderOut(nil)
    }

    /// The controls of one kind. SwiftUI's sliders, switches and menus are AppKit's on a Mac.
    func all<Control: NSView>(_ kind: Control.Type) -> [Control] { window.contentView.map { Shown.all(kind, in: $0) } ?? [] }

    private static func all<Control: NSView>(_ kind: Control.Type, in view: NSView) -> [Control] {
        var found: [Control] = []
        var left = [view]
        while let view = left.popLast() {
            if let control = view as? Control { found.append(control) }
            left += view.subviews
        }
        return found
    }

    var number: Int { window.windowNumber }

    /// A key that can be held.
    func key(_ name: String) -> NSView? {
        all(NSView.self).first { view in
            String(describing: type(of: view)) == "PadButton"
                && Mirror(reflecting: view).children.contains { $0.label == "key" && $0.value as? String == name }
        }
    }

    /// The text box gets the keyboard, as with a click in it.
    func clickInTheTextBox() -> Bool { all(NSTextField.self).first(where: \.isEditable).map { window.makeFirstResponder($0) } ?? false }

    /// What each menu in the window offers.
    func menus() -> [[String]] { all(NSPopUpButton.self).map(\.itemTitles) }

    private var devices: NSPopUpButton? {
        all(NSPopUpButton.self).first { $0.itemTitles.contains { $0.hasPrefix("Kitchen") } }
    }

    /// What can be controlled, in the picker that has the speaker.
    func outputs() -> [String] { devices?.itemTitles ?? [] }

    /// The one it shows.
    func output() -> String? { devices?.titleOfSelectedItem }

    func choose(_ title: String) {
        guard let devices, let at = devices.itemTitles.firstIndex(of: title) else { return }
        devices.menu?.performActionForItem(at: at)
    }

    /// A button of a question about the window.
    func button(_ title: String) -> NSButton? {
        NSApp.windows.filter { $0 !== window && $0.isVisible }.compactMap(\.contentView)
            .flatMap { Shown.all(NSButton.self, in: $0) }.first { $0.title == title }
    }


    /// Where the keys that can be held are, by name.
    func keys() -> [String: NSRect] {
        var found: [String: NSRect] = [:]
        for view in all(NSView.self) where String(describing: type(of: view)) == "PadButton" {
            if let name = Mirror(reflecting: view).children.first(where: { $0.label == "key" })?.value as? String {
                found[name] = view.convert(view.bounds, to: nil)
            }
        }
        return found
    }

    /// Where the controls of one kind are in the window.
    func frames<Control: NSView>(_ kind: Control.Type) -> [NSRect] { all(kind).map { $0.convert($0.bounds, to: nil) } }

    /// How tall the touchpad is.
    func pad() -> CGFloat { all(PadView.self).first?.bounds.height ?? 0 }

    /// Where each slider is, 0 to 100.
    func levels() -> [Double] {
        all(NSSlider.self).filter { $0.maxValue > $0.minValue }.map { slider in
            ((slider.doubleValue - slider.minValue) / (slider.maxValue - slider.minValue) * 100).rounded()
        }
    }

    /// Where the volume slider is, when there's just one.
    func level() -> Double? {
        let found = levels()
        return found.count == 1 ? found[0] : nil
    }
}

/// The stand-in rimokon (in mac_app_darwin_test.go): files in the test's home hold its answers and
/// the commands it got.
enum Fake {
    static let home = ProcessInfo.processInfo.environment["HOME"] ?? "/nonexistent"

    static func reset() {
        clear()
        try? FileManager.default.removeItem(atPath: home + "/apps.json")
        try? FileManager.default.removeItem(atPath: home + "/pipe.pid")
        try? FileManager.default.removeItem(atPath: home + "/pipe-says")
        try? FileManager.default.removeItem(atPath: home + "/pipe-says-once")
        try? FileManager.default.removeItem(atPath: home + "/pipe-names")
        write("pipe-got", "")
        write("pipe-asks", "")
        pipeFails("")
        pipeDrops("")
        turningOnFails("")
        castFails("")
        late(false)
        for what in ["status", "inputs", "app", "apps", "youtube", "show", "mute", "vol", "key", "pipe", "group", "change"] { letGo(what) }
        answer(volume: 12)
        cast(["state": "idle"])
        try? FileManager.default.removeItem(atPath: home + "/ask.json")
        let rows: [[String: Any]] = [["id": "HDMI_1", "label": "Console", "connected": true], ["id": "HDMI_2", "connected": false]]
        write("inputs.json", rows)
    }

    // The app ID deliberately coincides with a saved button's name.
    static func buttonList(_ shows: [[String: Any]], apps: [[String: Any]] = [
        ["id": "family_night", "available": true, "label": "Netflix"]
    ]) {
        write("apps.json", ["apps": apps, "shows": shows])
    }

    /// The next answer waits, as it is when it's asked for, until letGo.
    static func hold(_ what: String) { write("hold-" + what, "") }
    static func held(_ what: String) -> Bool { FileManager.default.fileExists(atPath: home + "/held-" + what) }
    static func letGo(_ what: String) {
        for name in ["held-", "hold-"] { try? FileManager.default.removeItem(atPath: home + "/" + name + what) }
    }

    static func inputs(_ count: Int) {
        write("inputs.json", (1...count).map { ["id": "HDMI_\($0)", "label": "Input \($0)", "connected": true] as [String: Any] })
    }

    /// What `cast watch` says from now on.
    static func cast(_ state: [String: Any]) {
        let line = (try? JSONSerialization.data(withJSONObject: state)).map { String(decoding: $0, as: UTF8.self) } ?? ""
        write("cast.json", line + "\n")
    }

    /// `contextual` in rimokon status --json --remote-controls
    static let basic: [String: Any] = ["mode": "basic", "target": "living", "route": "tv", "controls": [[String: Any]]()]
    static let youtube: [String: Any] = ["mode": "youtube", "target": "living", "route": "tv",
                                         "controls": [["action": "search_youtube", "enabled": true] as [String: Any]]]
    static let hdmi: [String: Any] = ["mode": "hdmi", "target": "living", "route": "tv",
                                      "controls": [["action": "inputs", "enabled": true] as [String: Any]]]

    static func clear() { write("calls", ""); write("presses", "") }

    static func calls() -> [String] { read("calls").split(separator: "\n").map(String.init) }

    /// The commands that do something, without the questions.
    static func actions() -> [String] { calls().filter { !$0.contains(" --json") && !$0.contains("tv pipe") } }

    /// The commands that were run for a press, each after its age in ms and how many presses it's for.
    static func presses() -> [String] { read("presses").split(separator: "\n").map(String.init) }

    /// Whether the TV is too slow for presses from now on.
    static func late(_ on: Bool) {
        if on { write("late", "") } else { try? FileManager.default.removeItem(atPath: home + "/late") }
    }

    /// What the next pipes say on stderr once they're ready, and go on.
    static func pipeDrops(_ says: String) { write("pipe-drops", says) }

    /// The pipes that were opened.
    static func pipes() -> [String] { calls().filter { $0.contains("tv pipe") } }

    /// How often the status was asked for.
    static func statuses() -> Int { calls().filter { $0.contains("status --json") }.count }

    /// Whether each pipe may have the TV ask about this Mac: "asks", or "1" for one that may not.
    static func asks() -> [String] { read("pipe-asks").split(separator: "\n").map(String.init) }

    /// What the pipe says once it's ready, in place of a volume.
    static func pipeSays(_ says: [String: Any]) {
        write("pipe-says", line(says))
    }

    /// What the next pipe says then, and no other.
    static func pipeSaysOnce(_ says: [[String: Any]]) {
        write("pipe-says-once", says.map { line($0) }.joined())
    }

    private static func line(_ value: [String: Any]) -> String {
        ((try? JSONSerialization.data(withJSONObject: value)).map { String(decoding: $0, as: UTF8.self) } ?? "") + "\n"
    }

    /// What it says before it's ready, in place of its TV.
    static func pipeNames(_ lines: [[String: Any]]) {
        write("pipe-names", lines.map { line($0) }.joined())
    }

    /// The lines that the pipes were sent.
    static func sent() -> [String] { read("pipe-got").split(separator: "\n").map(String.init) }

    /// The running pipe's process.
    static func pipe() -> pid_t? { pid_t(read("pipe.pid").trimmingCharacters(in: .whitespacesAndNewlines)) }

    static func speaker(_ id: String, volume: Int, muted: Bool = false) -> [String: Any] {
        ["id": id, "kind": "sonos", "kind_name": "Sonos", "host": "speaker", "reachable": true, "volume": volume, "muted": muted,
         "playback": "PLAYING", "can_play_pause": true]
    }

    /// A speaker that another one could play along with
    static func grouping(_ id: String, reachable: Bool = true) -> [String: Any] {
        speaker(id, volume: 20).merging(["can_group": true, "reachable": reachable]) { $1 }
    }

    /// Who rimokon speaker group says plays along: the name, whether it does, and whether it could.
    static func group(_ mates: [(String, Bool, Bool)], others: [String] = []) {
        let rows: [[String: Any]] = mates.map { ["id": $0.0, "with": $0.1, "can_join": $0.2] }
        write("group.json", ["speaker": "kitchen", "kind": "sonos", "speakers": rows, "others": others] as [String: Any])
    }

    /// The next joins and leaves fail, saying this; "": they don't.
    static func changeFails(_ says: String) { write("change-says", says) }

    static func kitchen(volume: Int, muted: Bool = false) -> [String: Any] { speaker("kitchen", volume: volume, muted: muted) }

    /// What rimokon status says from now on. The living room's TV is the current one, and the speaker,
    /// if any, isn't linked to it.
    static func answer(tv: String = "living", kind: String = "lg", volume: Int?, muted: Bool = false,
                       speaker: [String: Any] = [:], schedule: [String: Any] = [:], app: String = "", strip: [String: Any] = [:],
                       screenName: String = "", builtin: String = "", others: [String] = [],
                       endpoint: String = "receiver-a:3001", wake: String = "", withTV: Bool = true, can: [String: Bool] = [:]) {
        var set: [String: Any] = ["id": tv, "backend": kind, "reachable": true, "on": true, "power": "Active",
                                  "volume": volume ?? NSNull(), "muted": muted]
        for (what, does) in can { set["can_" + what] = does }
        if kind == "lg" {
            set["endpoint"] = endpoint
            set["wake_target"] = wake
        }
        if !schedule.isEmpty { set["schedule"] = schedule }
        if !app.isEmpty { set["app"] = app }
        if !screenName.isEmpty { set["app_name"] = screenName; set["app_builtin"] = builtin }
        let casts = can["cast"] ?? true
        let tvs: [[String: Any]] = [["id": "living", "kind": kind, "host": "tv", "current": true, "can_cast": casts]]
            + others.map { id -> [String: Any] in ["id": id, "kind": kind, "host": id, "current": false, "can_cast": casts] }
        let speakers: [[String: Any]] = [["id": "kitchen", "kind": "sonos", "kind_name": "Sonos"]]
        var status: [String: Any] = ["setup": ["configured": true] as [String: Any], "tv": withTV ? set : [:], "speaker": speaker,
                                     "tvs": withTV ? tvs : [], "speakers": speakers, "scenes": [String]()]
        if !strip.isEmpty { status["contextual"] = strip }
        write("status.json", status)
        write("status-code", "0")
    }

    /// From now on rimokon status has these speakers, which a cast can play on. Without a TV, the kitchen's is the chosen one.
    static func casts(_ ids: [String], withTV: Bool = true) {
        answer(volume: 12, speaker: withTV ? [:] : kitchen(volume: 20), withTV: withTV)
        var status = (try? JSONSerialization.jsonObject(with: Data(read("status.json").utf8))) as? [String: Any] ?? [:]
        status["speakers"] = ids.map { ["id": $0, "kind": "sonos", "kind_name": "Sonos", "can_cast": true] as [String: Any] }
        write("status.json", status)
    }

    /// From now on a cast on speakers asks this first, until it comes with a yes.
    static func asks(_ line: String, key: String) { write("ask.json", ["lines": [line], "key": key] as [String: Any]) }

    /// The living room's LG, as rimokon status has it. why: the reason that it can't be controlled.
    static func den(volume: Int?, why: String = "") -> [String: Any] {
        var tv: [String: Any] = ["id": "living", "backend": "lg", "reachable": why.isEmpty, "on": why.isEmpty, "volume": volume ?? NSNull(),
                                 "can_level": true, "endpoint": "receiver-a:3001", "wake_target": ""]
        if !why.isEmpty { tv["reason"] = why }
        return tv
    }

    /// A receiver has no volume from 0 to 100: what it says is in dB, or that it's at its lowest.
    static func receiver(db: Double?, lowest: Bool = false) -> [String: Any] {
        ["id": "hall", "kind": "denon-avr", "kind_name": "Denon/Marantz", "host": "receiver", "reachable": true, "volume": NSNull(),
         "can_level": false, "volume_db": db ?? NSNull(), "volume_minimum": lowest, "muted": false, "playback": "", "can_play_pause": false]
    }

    /// What rimokon status says from now on, of a TV and its speaker or the chosen one.
    static func says(tv: [String: Any], speaker: [String: Any] = [:]) {
        let tvs: [[String: Any]] = [["id": "living", "kind": "lg", "host": "tv", "current": true]]
        let speakers: [[String: Any]] = [["id": "hall", "kind": "denon-avr", "kind_name": "Denon/Marantz"]]
        let status: [String: Any] = ["setup": ["configured": true] as [String: Any], "tv": tv, "speaker": speaker,
                                     "tvs": tvs, "speakers": speakers, "scenes": [String]()]
        write("status.json", status)
        write("status-code", "0")
    }

    /// The pipe ends at once from now on, saying this; "": it's the TV's again.
    static func pipeFails(_ says: String, code: Int = 1) {
        write("pipe-code", String(code))
        write("pipe-fails", says)
    }

    /// The TV can't be turned on, and the command says this; "": it can.
    static func turningOnFails(_ says: String) { write("on-fails", says) }

    /// The commands for the cast fail from now on, saying this; "": they don't.
    static func castFails(_ says: String) { write("cast-fails", says) }

    /// How the next moves go: the exit code, and what's said.
    static func move(_ code: Int, _ says: String) {
        write("move-says", says)
        write("move-code", String(code))
    }

    /// rimokon status fails from now on, as for a speaker that was removed.
    static func fail(_ code: Int, speakers: [[String: Any]]) {
        write("speakers.json", speakers)
        let tvs: [[String: Any]] = [["id": "living", "kind": "lg", "host": "tv", "current": true]]
        write("tvs.json", tvs)
        write("status-code", String(code))
    }

    static func read(_ name: String) -> String {
        (try? String(contentsOfFile: home + "/" + name, encoding: .utf8)) ?? ""
    }

    static func write(_ name: String, _ value: Any) {
        let data = (value as? String).map { Data($0.utf8) } ?? (try? JSONSerialization.data(withJSONObject: value))
        do {
            guard let data else { throw CocoaError(.coderInvalidValue) }
            try data.write(to: URL(fileURLWithPath: home + "/" + name), options: .atomic)
        } catch {
            fatalError("can't write \(name): \(error)")
        }
    }
}
