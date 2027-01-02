import AppKit
import Foundation
import SwiftUI

// A Fire TV can't be cast to. A stick doesn't say how loud it is, as the TV that it's plugged into plays the sound, but it
// does say whether it's muted. A TV set with Fire OS says its level. Both have a box to type in, and a touchpad that moves
// the focus, as an Android TV has.

extension AppTests {
    @MainActor
    static func fireTV() async throws {
        func says(volume: Int? = nil, muted: Bool) {
            Fake.answer(kind: "firetv", volume: volume, muted: muted, can: ["cast": false, "level": false, "type": true])
        }
        says(muted: false)
        Fake.pipeSays(["ready": true, "keyboard": true, "pad": "dpad"])
        let menu = try await opened()
        try check(menu.controlOnly && menu.tvs.allSatisfy(\.controlOnly), "a cast is offered")
        try check(menu.volumeReachable && menu.stepVolumeOnly && !menu.muted, "its volume isn't steps")
        menu.nudgeVolume(5)
        try await until("a step") { Fake.actions() == ["-t =living vol up"] && settled(menu) }
        says(muted: true)
        menu.toggleMute()
        try await until("mute") { Fake.actions().last == "-t =living mute" && settled(menu) && menu.muted }
        says(muted: false)
        menu.toggleMute()
        try await until("unmute") { Fake.actions().last == "-t =living unmute" && settled(menu) && !menu.muted }

        let shown = Shown(RemoteWindow(initialSpeakerID: nil, menuStore: menu).environmentObject(Caster(store: menu)))
        defer { shown.close() }
        try await until("the remote, with no level to set") {
            shown.levels().isEmpty && shown.all(PadView.self).first?.session?.padKind == "dpad"
        }
        try check(shown.all(NSTextField.self).contains(where: \.isEditable), "no box to type in")
        for on in [true, false] { // c has the mouse move the focus without a button, and ends that
            NSApp.sendEvent(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                             windowNumber: shown.number, context: nil, characters: "c",
                                             charactersIgnoringModifiers: "c", isARepeat: false, keyCode: 8)!)
            try await until("the touchpad to be \(on ? "on" : "off")") { shown.all(PadView.self).first?.padOn == on }
        }

        says(volume: 12, muted: false)
        let set = try await opened()
        try check(!set.stepVolumeOnly && set.volume == 12, "the level of a TV set is \(set.volumeText)")
        Fake.clear()
        says(volume: 20, muted: false)
        set.setVolume(20)
        try await until("the level") { Fake.actions() == ["-t =living vol 20"] && settled(set) && set.volume == 20 }
    }
}
