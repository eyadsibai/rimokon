// What Rimokon Sound does, whatever it hears this Mac with. Rimokon starts it with the path of a socket, for what
// this Mac plays (rimokon cast --audio desktop), or with --microphone and that path, for what's said to it (rimokon
// voice). It sends what it hears there, and ends when Rimokon closes that (core/internal/shared/macsound). Nothing of
// it goes to a file. This needs nothing of Core Audio, so the tests run it with a sound of their own
// (macos/Tests/SoundTests).
import Foundation

/// What hears the Mac: Tap, Microphone, or a test's.
protocol Source: AnyObject {
    /// Gives what it hears, as Rimokon reads it (Converter), from any thread, or says why it can't.
    func start(heard: @escaping (Data) -> Void, failed: @escaping (String) -> Void)
    func stop()
}

/// A part of what's sent: a letter, its length in four bytes, and itself. An "s" is sound, an "e" is why there's none.
func part(_ kind: String, _ body: Data) -> Data {
    withUnsafeBytes(of: UInt32(body.count).bigEndian) { Data(kind.utf8) + $0 } + body
}

/// Runs for one cast or one talk, and gives the program's exit code. A talk is over after this many seconds at most,
/// whatever Rimokon does: nobody is listened to because that hangs, or was stopped with Ctrl-Z.
func serve(_ arguments: [String], _ source: Source, longestTalk: Int = 35) -> Int32 {
    let talk = arguments.count == 3 && arguments[1] == "--microphone"
    guard talk || arguments.count == 2 else {
        FileHandle.standardError.write(Data("Rimokon Sound is started by: rimokon cast --audio desktop, or rimokon voice\n".utf8))
        return 2
    }
    signal(SIGPIPE, SIG_IGN) // what's sent to nobody says so itself
    guard let line = Line(to: arguments.last!, endsAfter: talk ? longestTalk : 0) else { return 1 } // it was over before this was up
    let out = Outbox(most: talk ? .max : 2 * 48_000 * 4) // two seconds of a cast, and every word of a talk
    let sent = DispatchSemaphore(value: 0)
    Thread.detachNewThread {
        while let next = out.next(), line.send(next) {}
        sent.signal()
    }
    source.start(heard: { out.add(part("s", $0)) }, failed: { out.add(part("e", Data($0.utf8))) })
    line.waitForEnd()
    out.close()
    _ = sent.wait(timeout: .now() + 1) // what was said last. Nothing more goes where Rimokon has closed it
    line.hangUp()
    source.stop()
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
        guard !closed else { return }
        parts.append(part)
        size += part.count
        while size > most, parts.count > 1 { size -= parts.removeFirst().count }
        changed.signal()
    }

    /// The next part, once there is one, or nil once it's closed and there are no more.
    func next() -> Data? {
        changed.lock()
        defer { changed.unlock() }
        while parts.isEmpty, !closed { changed.wait() }
        guard !parts.isEmpty else { return nil }
        let part = parts.removeFirst()
        size -= part.count
        return part
    }

    /// Nothing more comes in.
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

    /// nil when nobody listens there. waitForEnd doesn't wait for longer than these seconds, unless they're 0.
    init?(to path: String, endsAfter seconds: Int = 0) {
        fd = socket(AF_UNIX, SOCK_STREAM, 0)
        var address = sockaddr_un()
        address.sun_family = sa_family_t(AF_UNIX)
        guard fd >= 0, path.utf8.count < MemoryLayout.size(ofValue: address.sun_path) else { return nil }
        withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: path.utf8) }
        let refused = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard refused == 0 else { return nil }
        var longest = timeval(tv_sec: seconds, tv_usec: 0)
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &longest, socklen_t(MemoryLayout<timeval>.size))
    }

    deinit { close(fd) }

    /// Tells Rimokon that this was all.
    func hangUp() { shutdown(fd, SHUT_RDWR) }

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

    /// Rimokon sends nothing: what it does is close it, or only its own side, to be sent the rest.
    func waitForEnd() {
        var byte: UInt8 = 0
        while true {
            let n = read(fd, &byte, 1)
            if n == 0 || n < 0 && errno != EINTR { return }
        }
    }
}
