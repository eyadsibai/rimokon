// Rimokon Sound, the small app inside Rimokon.app that hears what this Mac plays (Session.swift says for whom). It's
// an app and not a command, as macOS gives or refuses a command what the terminal around it has.
import AppKit

// macOS slows down an app that shows nothing
let busy = ProcessInfo.processInfo.beginActivity(options: [.userInitiatedAllowingIdleSystemSleep, .latencyCritical], reason: "This Mac's sound plays on a TV")
if #available(macOS 14.2, *) {
    Thread.detachNewThread { exit(serve(CommandLine.arguments, Tap())) }
} else {
    exit(1) // Rimokon says so itself, before it starts this
}
NSApplication.shared.run()
