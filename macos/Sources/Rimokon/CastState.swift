import Foundation

/// A line of `cast watch`: what the caster does, and what it says of it. Foundation only, so that
/// Tests/CastStateTests can read the caster's own lines with it. The caster's names are in Fields,
/// and a Go test holds them against those lines on Linux too.
struct CastState {
    var state = "idle"
    /// Why a cast failed, how far it is while it starts, or what the TV didn't do while it plays
    var message = ""
    /// The queue only waits, paused, for someone to go on with it: no TV has its video yet
    var waiting = false
    /// A radio station, say: there's no jumping in it
    var live = false
    var title = ""
    /// Only for a song, when its tags say so
    var artist = ""
    var album = ""
    var src = ""
    var position: Double = 0
    var duration: Double = 0
    /// A TV may take no jump while it's paused: where the video goes on from, when it has one to make then
    var goesOnFrom: Double?
    var index = -1
    var queue: [String] = []
    var group: [GroupTV] = []
    var subtitles = false
    /// The TV that has it; none for a broadcast, and from an older service
    var tv = ""
    /// The speakers that have it instead
    var speakers: [String] = []

    var failed: Bool { state == "error" }
    var active: Bool { ["preparing", "starting", "playing", "paused"].contains(state) }

    /// What's on, in one line: a song with who it's by
    var name: String { Self.joined([title, artist]) }
    /// Who a song is by, and its album
    var credits: String { Self.joined([artist, album]) }

    static func joined(_ parts: [String]) -> String { parts.filter { !$0.isEmpty }.joined(separator: " · ") }

    /// Another cast begins with this line, after one in state `last`
    func begins(after last: String) -> Bool { state == "preparing" && last != state }

    /// How it is, to show under the title, and on which speakers
    var line: String { says(speakers.isEmpty ? "" : " on " + Self.label(elsewhere(""))) }

    private func says(_ place: String) -> String {
        let name = state.prefix(1).uppercased() + state.dropFirst()
        guard ["playing", "paused"].contains(state) else { return message.isEmpty ? name : message }
        return [name + place, live ? "Live" : "", message].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private static func label(_ name: String) -> String { name.replacingOccurrences(of: "_", with: " ").capitalized }

    /// The speakers that have it, or the TVs, when the remote's isn't one of them
    func elsewhere(_ remote: String) -> String {
        guard speakers.isEmpty else { return speakers.joined(separator: ", ") }
        return remote.isEmpty || tvs.contains(remote) ? "" : tvs.joined(separator: ", ")
    }

    /// The TVs that have it. Of several, each until it's over there
    private var tvs: [String] {
        guard !group.isEmpty else { return tv.isEmpty ? [] : [tv] }
        let going = group.filter { !$0.over }
        return (going.isEmpty ? group : going).map(\.name)
    }

    /// Whether it stays on the remote's TV: nothing live can be moved to another one
    func stays(on remote: String) -> Bool { active && live && elsewhere(remote).isEmpty }

    /// How it is, in the remote of one TV: "Casting on Den · Paused · 2 of 3 · subtitles"
    func line(on remote: String) -> String {
        let other = Self.label(elsewhere(remote)), line = says("")
        var parts = [line]
        if !other.isEmpty {
            parts = failed ? [other, line]
                : state == "playing" ? ["Casting on " + other, live ? "Live" : "", message]
                : ["Casting on " + other, line]
        }
        if queue.count > 1 { parts.append("\(index + 1) of \(queue.count)") }
        if subtitles { parts.append("subtitles") }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

/// One TV in a broadcast
struct GroupTV: Hashable {
    var name = ""
    var state = ""
    var message = ""
    var goesOnFrom: Double?

    var failed: Bool { state == "error" }
    var over: Bool { ["finished", "stopped", "error", "skipped"].contains(state) }

    var line: String {
        let tv = name.replacingOccurrences(of: "_", with: " ")
        // "Starting on the TV…" says its state already
        let said = ["starting", "connecting"].contains(state) && !message.isEmpty ? [tv, message] : [tv, state, message]
        return said.filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

extension CastState: Decodable {
    enum Fields: String, CodingKey {
        case state, message, waiting, live, title, artist, album, src, position, duration, index, queue, group, name, subtitles, tv
        case speakers
        case jumpWaits = "jump_waits"
    }

    /// Nil for a line that isn't the caster's
    init?(line: String) {
        guard let read = try? JSONDecoder().decode(CastState.self, from: Data(line.utf8)) else { return nil }
        self = read
    }

    init(from decoder: Decoder) throws {
        let o = try decoder.container(keyedBy: Fields.self)
        state = o.read(.state, state)
        if state.isEmpty { state = "idle" }
        message = o.read(.message, message)
        waiting = o.read(.waiting, waiting)  // an older service doesn't say
        live = o.read(.live, live)  // only said of one that is
        title = o.read(.title, title)
        artist = o.read(.artist, artist)  // only said of a song
        album = o.read(.album, album)
        src = o.read(.src, src)
        position = o.read(.position, position)
        duration = o.read(.duration, duration)
        goesOnFrom = o.goesOnFrom(state)
        index = o.read(.index, index)
        queue = o.read(.queue, [Queued]()).map(\.name)
        group = o.read(.group, group)
        subtitles = o.read(.subtitles, subtitles)
        tv = o.read(.tv, tv)
        speakers = o.read(.speakers, speakers)
    }

    private struct Queued: Decodable {
        let name: String
        init(from decoder: Decoder) throws {
            let o = try decoder.container(keyedBy: Fields.self)
            name = CastState.joined([o.read(.title, ""), o.read(.artist, "")])
        }
    }
}

extension GroupTV: Decodable {
    init(from decoder: Decoder) throws {
        let o = try decoder.container(keyedBy: CastState.Fields.self)
        name = o.read(.name, name)
        state = o.read(.state, state)
        message = o.read(.message, message)
        goesOnFrom = o.goesOnFrom(state)
    }
}

private extension KeyedDecodingContainer where Key == CastState.Fields {
    /// Once it's to play again it's about to be there, and that isn't said any more
    func goesOnFrom(_ state: String) -> Double? { state == "paused" && read(.jumpWaits, false) ? read(.position, 0) : nil }
}

private extension KeyedDecodingContainer {
    /// A field, or what it is without it: one that's missing or odd doesn't lose the others
    func read<T: Decodable>(_ key: Key, _ without: T) -> T { (try? decode(T.self, forKey: key)) ?? without }
}
