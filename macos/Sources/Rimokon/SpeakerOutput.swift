import Foundation

struct SpeakerEntry: Identifiable, Hashable {
    let id: String
    let kind: String
    /// What people call its kind, as rimokon says it
    let brand: String
    /// A cast can play its sound there
    let canCast: Bool

    var title: String { id.replacingOccurrences(of: "_", with: " ").capitalized }
    var label: String { brand.isEmpty ? title : title + " · " + brand }

    init(_ row: [String: Any]) {
        id = row.str("id").isEmpty ? row.str("name") : row.str("id")
        kind = row.str("kind")
        brand = row.str("kind_name")
        canCast = row.bool("can_cast")
    }
}

/// A level, as a status has it: from 0 to 100, or a receiver's own, in dB. One that nobody said isn't 0.
struct VolumeLevel {
    let percent: Double?
    let text: String

    init(_ percent: Double) {
        self.percent = percent
        text = "\(Int(percent))"
    }

    init(_ row: [String: Any]) {
        percent = (row["volume"] as? NSNumber)?.doubleValue
        let own = (row["volume_db"] as? NSNumber).map { String(format: "%.1f dB", $0.doubleValue) }
        text = percent.map { "\(Int($0))" } ?? (row.bool("volume_minimum") ? "Min" : own ?? "—")
    }
}

/// A selected independent speaker, from the speaker object in rimokon status --json.
struct SpeakerOutput {
    let entry: SpeakerEntry
    let reachable: Bool
    let level: VolumeLevel
    /// A receiver's goes by steps only
    let takesLevel: Bool
    let muted: Bool
    let playback: String
    let canPlayPause: Bool
    /// Another speaker is set up that it could play along with
    let canGroup: Bool

    init(_ row: [String: Any]) {
        entry = SpeakerEntry(row)
        reachable = row.bool("reachable")
        level = VolumeLevel(row)
        takesLevel = row.can("level")
        muted = row.bool("muted")
        playback = row.str("playback")
        canPlayPause = row.bool("can_play_pause")
        canGroup = row.bool("can_group")
    }

    func args(_ words: [String]) -> [String] { ["-s", "=" + entry.id] + words }

    func transportArgs(_ action: String) -> [String]? {
        guard canPlayPause, ["play", "pause"].contains(action) else { return nil }
        return args(["sonos", action])
    }

    static func statusArgs(_ selected: String?) -> [String] {
        (selected.map { ["-s", "=" + $0] } ?? []) + ["status", "--json"]
    }

    static func initialSelection(_ selected: String?, hasTVs: Bool,
                                 speakers: [SpeakerEntry], reported: SpeakerOutput) -> String? {
        if let selected { return selected }
        guard !hasTVs else { return nil }
        return speakers.first(where: { $0.id == reported.entry.id })?.id ?? speakers.first?.id
    }
}

/// Who plays along with a speaker, from `rimokon speaker group --json`: the speakers set up here that could,
/// and the names of the others that do.
struct SpeakerGroup {
    struct Mate: Identifiable {
        let id: String
        let title: String
        let with: Bool
    }

    let mates: [Mate]
    let others: [String]

    var anyone: Bool { !others.isEmpty || mates.contains(where: \.with) }

    init(_ said: [String: Any]) {
        mates = said.list("speakers").filter { $0.bool("can_join") }.map {
            Mate(id: $0.str("id"), title: SpeakerEntry($0).title, with: $0.bool("with"))
        }
        others = said["others"] as? [String] ?? []
    }
}
