import Foundation

// A video may wait until somebody chooses an account on the TV, as YouTube asks who's watching (#152). The remote
// and the Cast window say so, by the line that rimokon youtube prints then, also when it says first why it chose
// none itself. TestMacApp writes that line into the file "waiting", as the program has it.

extension AppTests {
    @MainActor
    static func namesTheAccounts() async throws {
        let waiting = try String(contentsOfFile: Fake.home + "/waiting", encoding: .utf8)
        let hint = "Waiting for YouTube on the TV: if it asks who's watching, pick an account"
        let store = try await opened(polls: false)
        let session = RemoteSession()
        session.store = store
        let caster = Caster(store: store)
        defer { try? youtubeSays("") }
        for why in ["", "YouTube on the TV has only 2 accounts, and youtube_account is 3; "] {
            try youtubeSays(why + waiting)
            Fake.hold("youtube")
            session.playYouTube("dQw4w9WgXcQ")
            try await until("the remote to name the accounts") { session.ytStatus == hint }
            Fake.letGo("youtube")
            try await until("the remote's video") { session.ytStatus.isEmpty }
            Fake.hold("youtube")
            caster.playYouTube("https://youtu.be/dQw4w9WgXcQ")
            try await until("the Cast window to name the accounts") { caster.ytStatus == hint }
            Fake.letGo("youtube")
            try await until("the Cast window's video") { caster.ytStatus.isEmpty }
        }
        // With an account in the TV's settings there's nobody to ask
        try youtubeSays("chose account 2 in YouTube on the TV\n")
        Fake.hold("youtube")
        session.playYouTube("dQw4w9WgXcQ")
        try await until("the video to be on its way") { Fake.held("youtube") }
        try check(session.ytStatus == "Starting it on the TV…", "it says \(session.ytStatus)")
        Fake.letGo("youtube")
        try await until("the video") { session.ytStatus.isEmpty }
    }

    /// What rimokon youtube prints before it ends, or waits for Fake.letGo.
    static func youtubeSays(_ line: String) throws {
        try Data(line.utf8).write(to: URL(fileURLWithPath: Fake.home + "/youtube-says"), options: .atomic)
    }
}
