// What Rimokon Sound does, whatever it hears this Mac with. `rimokon cast --audio desktop` starts it with the
// path of a socket. It sends what it hears there, and ends when Rimokon closes that (core/internal/caster/
// mac_sound.go). Nothing of it goes to a file. This needs nothing of Core Audio, so the tests run it with a
// sound of their own (macos/Tests/SoundTests).
import Foundation

/// What hears the Mac: Tap, or a test's.
protocol Source: AnyObject {
    /// Gives what it hears, in 16-bit stereo at 48 kHz, from any thread, or says why it can't.
    func start(heard: @escaping (Data) -> Void, failed: @escaping (String) -> Void)
    func stop()
}

/// A part of what's sent: a letter, its length in four bytes, and itself. An "s" is sound, an "e" is why there's none.
func part(_ kind: String, _ body: Data) -> Data {
    withUnsafeBytes(of: UInt32(body.count).bigEndian) { Data(kind.utf8) + $0 } + body
}

/// Runs for one cast, and gives the program's exit code.
func serve(_ arguments: [String], _ source: Source) -> Int32 {
    guard arguments.count == 2 else {
        FileHandle.standardError.write(Data("Rimokon Sound is started by: rimokon cast --audio desktop\n".utf8))
        return 2
    }
    signal(SIGPIPE, SIG_IGN) // what's sent to nobody says so itself
    guard let line = Line(to: arguments[1]) else { return 1 } // the cast was stopped before this was up
    let out = Outbox(most: 2 * 48_000 * 4) // two seconds
    source.start(heard: { out.add(part("s", $0)) }, failed: { out.add(part("e", Data($0.utf8))) })
    Thread.detachNewThread { while let next = out.next(), line.send(next) {} }
    line.waitForEnd()
    source.stop()
    out.close()
    return 0
}

/// What waits to be sent, so that hearing never waits for that. While the TV is paused nothing is taken, and the
/// oldest goes.
final class Outbox {
    private let changed = NSCondition()
    private var parts: [Data] = []
    private var size = 0
    private var closed = false
    private let most: Int

    init(most: Int) { self.most = most }

    func add(_ part: Data) {
        changed.lock()
        defer { changed.unlock() }
        parts.append(part)
        size += part.count
        while size > most, parts.count > 1 { size -= parts.removeFirst().count }
        changed.signal()
    }

    /// The next part, once there is one, or nil once it's closed.
    func next() -> Data? {
        changed.lock()
        defer { changed.unlock() }
        while parts.isEmpty, !closed { changed.wait() }
        guard !closed else { return nil }
        let part = parts.removeFirst()
        size -= part.count
        return part
    }

    func close() {
        changed.lock()
        defer { changed.unlock() }
        closed = true
        changed.signal()
    }
}

/// The connection to Rimokon.
final class Line {
    private let fd: Int32

    /// nil when nobody listens there.
    init?(to path: String) {
        fd = socket(AF_UNIX, SOCK_STREAM, 0)
        var address = sockaddr_un()
        address.sun_family = sa_family_t(AF_UNIX)
        guard fd >= 0, path.utf8.count < MemoryLayout.size(ofValue: address.sun_path) else { return nil }
        withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: path.utf8) }
        let refused = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard refused == 0 else { return nil }
    }

    deinit { close(fd) }

    /// Whether all of it went: not once Rimokon has gone.
    func send(_ data: Data) -> Bool {
        data.withUnsafeBytes { bytes in
            var sent = 0
            while sent < bytes.count {
                let n = write(fd, bytes.baseAddress! + sent, bytes.count - sent)
                if n < 0, errno == EINTR { continue }
                guard n > 0 else { return false }
                sent += n
            }
            return true
        }
    }

    /// Rimokon sends nothing: what it does is close it.
    func waitForEnd() {
        var byte: UInt8 = 0
        while true {
            let n = read(fd, &byte, 1)
            if n == 0 || n < 0 && errno != EINTR { return }
        }
    }
}
