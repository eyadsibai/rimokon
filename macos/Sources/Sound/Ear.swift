import Foundation

/// Knows how long there has been nothing but silence. A tap can go deaf: it gives only zeros while the Mac plays,
/// after a change of output, say, or when the person has only just allowed it. That's like a Mac that plays
/// nothing, so after some silence the tap is made anew, which then costs nothing.
struct Ear {
    static let patience = 15.0 // seconds

    private var since: Double

    init(at now: Double) { since = now }

    mutating func hears(_ sound: Data, at now: Double) {
        if sound.contains(where: { $0 != 0 }) { since = now }
    }

    /// Whether it's time to make the tap anew, which then gets as long to be heard.
    mutating func isDeaf(at now: Double) -> Bool {
        guard now - since >= Self.patience else { return false }
        since = now
        return true
    }
}
