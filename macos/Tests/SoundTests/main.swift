// Rimokon Sound (Sources/Sound) without the two parts that macOS asks the person about, its Tap and its Microphone.
// Built and run by macos/test-shell.sh. Started with a socket's path, as the app is, it's that app with a tone for a
// source, or with what somebody says: that's how Go tests have the real rimokon and macOS's own `open` start it
// (core/internal/contract/rimokonsound_darwin.go).
import Foundation
#if canImport(AVFAudio)
import AVFAudio
#endif

/// Says what it's told to, and how often it was started and stopped.
final class Made: Source {
    var starts = 0, stops = 0
    private let sounds: [Data], why: String?

    init(_ sounds: [Data] = [], why: String? = nil) { (self.sounds, self.why) = (sounds, why) }

    func start(heard: @escaping (Data) -> Void, failed: @escaping (String) -> Void) {
        starts += 1
        sounds.forEach(heard)
        if let why { failed(why) }
    }

    func stop() { stops += 1 }
}

/// Gives the same sample, which is easy to find again, in real time.
final class Tone: Source {
    static let sample = Data([0x34, 0x12, 0x78, 0x56])
    private let clock = DispatchSource.makeTimerSource(queue: DispatchQueue(label: "tone"))

    func start(heard: @escaping (Data) -> Void, failed: @escaping (String) -> Void) {
        let part = Data((0..<2400).flatMap { _ in Self.sample }) // 50 ms
        clock.schedule(deadline: .now(), repeating: 0.05)
        clock.setEventHandler { heard(part) }
        clock.resume()
    }

    func stop() { clock.cancel() }
}

/// Says all that lies in the app for it, a little at a time as a microphone gives it, and then nothing.
final class Words: Source {
    func start(heard: @escaping (Data) -> Void, failed: @escaping (String) -> Void) {
        guard let file = Bundle.main.url(forResource: "said", withExtension: "pcm"), let said = try? Data(contentsOf: file) else {
            return failed("there's nothing to say")
        }
        for start in stride(from: 0, to: said.count, by: 320) { heard(said[start..<min(start + 320, said.count)]) }
    }

    func stop() {}
}

if CommandLine.arguments.count == 3 { exit(serve(CommandLine.arguments, Words())) }
if CommandLine.arguments.count == 2 { exit(serve(CommandLine.arguments, Tone())) }

// A test that waits for something that never comes ends here, and not after an hour
Thread.detachNewThread { Thread.sleep(forTimeInterval: 60); print("FAIL it hangs"); exit(1) }

var failures = 0
func check<T: Equatable>(_ got: T, _ want: T, _ what: String) {
    if got == want { print("ok   \(what)"); return }
    print("FAIL \(what): \(got), want \(want)")
    failures += 1
}

// What's sent: core/internal/shared/macsound reads it
check([UInt8](part("s", Data([7, 8, 9]))), [0x73, 0, 0, 0, 3, 7, 8, 9], "a part")
check([UInt8](part("e", Data("no".utf8))), [0x65, 0, 0, 0, 2, 0x6e, 0x6f], "why there's none")
check(part("s", Data(count: 70_000)).prefix(5), Data([0x73, 0, 1, 0x11, 0x70]), "a long one")

// What waits to be sent
func bytes(_ n: UInt8) -> Data { Data([n, n]) }
let out = Outbox(most: 6)
(1...5).forEach { out.add(bytes($0)) }
check([out.next(), out.next(), out.next()], [bytes(3), bytes(4), bytes(5)], "the oldest goes, and the rest is in order")
out.add(Data(count: 9))
check(out.next()?.count, 9, "one that's too long alone goes all the same")
Thread.detachNewThread { Thread.sleep(forTimeInterval: 0.05); out.add(bytes(6)) }
check(out.next(), bytes(6), "the next is waited for")
Thread.detachNewThread { Thread.sleep(forTimeInterval: 0.05); out.close() }
check(out.next(), nil, "until it's closed")
out.add(bytes(7))
check(out.next(), nil, "and then there are no more")

// When the tap is made anew
var ear = Ear(at: 100)
check(ear.isDeaf(at: 114.9), false, "nothing for a while")
check(ear.isDeaf(at: 115), true, "nothing for long")
check(ear.isDeaf(at: 116), false, "the next tap gets as long")
ear.hears(Data([0, 0, 1, 0]), at: 129)
check(ear.isDeaf(at: 140), false, "a sound")
ear.hears(Data(count: 400), at: 143)
check(ear.isDeaf(at: 144), true, "silence is none")

/// Rimokon's end: it listens, as core/internal/shared/macsound does.
final class Rimokon {
    let path = NSTemporaryDirectory() + "s\(UInt32.random(in: 0...UInt32.max))"
    private let door: Int32
    private var fd: Int32 = -1

    init() {
        door = socket(AF_UNIX, SOCK_STREAM, 0)
        var address = sockaddr_un()
        address.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: path.utf8) }
        let bound = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(door, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        precondition(bound == 0 && listen(door, 1) == 0, "no socket at \(path): \(errno)")
    }

    func connected() { fd = accept(door, nil, nil) }

    func read(_ count: Int) -> Data {
        var got = Data(), chunk = [UInt8](repeating: 0, count: 65_536)
        while got.count < count {
            let n = recv(fd, &chunk, min(chunk.count, count - got.count), 0)
            guard n > 0 else { break }
            got += chunk[..<n]
        }
        return got
    }

    /// Wants no more, and still reads the rest: that's how a talk ends (core/internal/shared/microphone).
    func isDone() { shutdown(fd, SHUT_WR) }

    func hangUp() {
        close(fd)
        close(door)
        unlink(path)
    }
}

/// Runs serve beside what the closure does to it, and gives its exit code.
func serving(_ source: Source, as arguments: [String] = [], longestTalk: Int = 35, _ meanwhile: @escaping (Rimokon) -> Void) -> Int32 {
    let rimokon = Rimokon(), done = DispatchSemaphore(value: 0)
    Thread.detachNewThread {
        rimokon.connected()
        meanwhile(rimokon)
        done.signal()
    }
    let code = serve(["Rimokon Sound"] + arguments + [rimokon.path], source, longestTalk: longestTalk)
    done.wait()
    return code
}

let unused = Made()
check(serve(["Rimokon Sound"], unused), 2, "without a socket")
check(serve(["Rimokon Sound", "a", "b"], unused), 2, "with more than that")
check(serve(["Rimokon Sound", "/nowhere/s"], unused), 1, "nobody listens there")
check(serve(["Rimokon Sound", "/" + String(repeating: "s", count: 300)], unused), 1, "a path that no socket can have")
check(serve(["Rimokon Sound", "--microphone", "/nowhere/s"], unused), 1, "nobody waits for what's said")
check(unused.starts, 0, "and nothing was listened to")

let made = Made([bytes(1), bytes(2)], why: "it broke")
let code = serving(made) { rimokon in
    check(rimokon.read(21), part("s", bytes(1)) + part("s", bytes(2)) + part("e", Data("it broke".utf8)).prefix(7), "what it hears, and why it can't go on")
    check(rimokon.read(6), Data(" broke".utf8), "to the end")
    check(made.stops, 0, "it goes on until Rimokon hangs up")
    rimokon.hangUp()
}
check([code, Int32(made.starts), Int32(made.stops)], [0, 1, 1], "then it stops")

// A paused TV takes nothing in. What's too old by then is gone, and hanging up still ends it
let second = Data(repeating: 1, count: 48_000 * 4)
let long = Made((0..<20).map { _ in second })
let after = serving(long) { rimokon in
    check(rimokon.read(5), Data([0x73, 0, 2, 0xee, 0]), "a second of sound")
    rimokon.hangUp()
}
check([after, Int32(long.stops)], [0, 1], "it ends in the middle of a part")

// Of what somebody says nothing goes, and the last word still comes when they're done
let said = Made((0..<4).map { _ in second })
let talked = serving(said, as: ["--microphone"]) { rimokon in
    rimokon.isDone()
    check(rimokon.read(.max).count, 4 * (5 + second.count), "every word of a talk, and then the end")
    rimokon.hangUp()
}
check([talked, Int32(said.starts), Int32(said.stops)], [0, 1, 1], "the microphone is off then")
// A Rimokon that was stopped, with Ctrl-Z say, doesn't say that they're done
let forgotten = Made()
let ended = serving(forgotten, as: ["--microphone"], longestTalk: 1) { rimokon in
    check(rimokon.read(1).count, 0, "a talk ends by itself after a while")
    rimokon.hangUp()
}
check([ended, Int32(forgotten.starts), Int32(forgotten.stops)], [0, 1, 1], "and the microphone is off")

#if canImport(AVFAudio)
/// Has the converter make this of channels that differ, 480 samples at a time, as Core Audio gives them.
func converted(_ rate: Double, interleaved: Bool, _ channels: [[Float]], to wanted: AVAudioFormat = Converter.wanted) -> [Int16] {
    var flags: AudioFormatFlags = kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked
    if !interleaved { flags |= kAudioFormatFlagIsNonInterleaved }
    let size = UInt32(interleaved ? 4 * channels.count : 4)
    let format = Converter.format(AudioStreamBasicDescription(
        mSampleRate: rate, mFormatID: kAudioFormatLinearPCM, mFormatFlags: flags, mBytesPerPacket: size, mFramesPerPacket: 1,
        mBytesPerFrame: size, mChannelsPerFrame: UInt32(channels.count), mBitsPerChannel: 32, mReserved: 0))!
    let converter = Converter(from: format, to: wanted)!
    var made = Data()
    for start in stride(from: 0, to: channels[0].count, by: 480) {
        let sound = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 480)!
        sound.frameLength = AVAudioFrameCount(min(480, channels[0].count - start))
        for (channel, samples) in channels.enumerated() {
            for i in 0..<Int(sound.frameLength) { sound.floatChannelData![channel][i * sound.stride] = samples[start + i] }
        }
        made += converter.convert(sound.audioBufferList) ?? Data()
    }
    return made.withUnsafeBytes { Array($0.bindMemory(to: Int16.self)) }
}

/// A second of this many Hz, half as loud as it can be, and how many waves there are in such a one.
func tone(_ rate: Double, of hertz: Double = 440) -> [Float] { (0..<Int(rate)).map { Float(sin(2 * .pi * hertz * Double($0) / rate)) / 2 } }
func waves(_ samples: [Int]) -> Int { zip(samples, samples.dropFirst()).filter { $0 < 0 && $1 >= 0 }.count }

let steps: [Float] = (0..<960).map { Float($0 % 5) / 8 }, silence = [Float](repeating: 0, count: 960)
for interleaved in [true, false] {
    let same = converted(48_000, interleaved: interleaved, [steps, silence]), how = interleaved ? "interleaved" : "apart"
    check(same.count, 1920, "48 kHz, \(how): as many samples")
    check(stride(from: 0, to: same.count, by: 2).allSatisfy { abs(Float(same[$0]) - steps[$0 / 2] * 32_768) <= 2 }, true, "48 kHz, \(how): the left ones")
    check(stride(from: 1, to: same.count, by: 2).allSatisfy { same[$0] == 0 }, true, "48 kHz, \(how): the right ones")
}
// A Mac that plays on four loudspeakers: the first two are left and right
let four = converted(48_000, interleaved: true, [steps, silence, silence, silence])
check(four.count, 1920, "48 kHz, four channels: as many samples")
check(stride(from: 0, to: four.count, by: 2).allSatisfy { abs(Float(four[$0]) - steps[$0 / 2] * 32_768) <= 2 }, true, "48 kHz, four channels: the left ones")
check(stride(from: 1, to: four.count, by: 2).allSatisfy { four[$0] == 0 }, true, "48 kHz, four channels: the right ones")
for rate in [44_100.0, 96_000] {
    let wave = tone(rate)
    let second = converted(rate, interleaved: true, [wave, [Float](repeating: 0, count: wave.count)])
    check(abs(second.count / 2 - 48_000) < 600, true, "\(rate) Hz: a second stays one, \(second.count / 2) samples")
    let left = stride(from: 0, to: second.count, by: 2).map { Int(second[$0]) }
    check(abs((left.max() ?? 0) - 16_384) < 400, true, "\(rate) Hz: as loud")
    check(abs(waves(left) - 440) <= 6, true, "\(rate) Hz: as high, \(waves(left)) Hz")
}
// A TV that listens gets one channel, whatever the microphone has
for rate in [16_000.0, 44_100, 48_000, 96_000] {
    let wave = tone(rate), none = [Float](repeating: 0, count: wave.count)
    for (channels, which) in [([wave], "one channel"), ([none, wave], "the second of two"), ([wave, none, none, none], "the first of four")] {
        let voice = converted(rate, interleaved: true, channels, to: Converter.voice).map { Int($0) }, what = "\(rate) Hz, \(which)"
        check(abs(voice.count - 8000) < 200, true, "\(what): a second stays one, \(voice.count) samples")
        check((7_000...17_000).contains(voice.max() ?? 0), true, "\(what): loud enough, \(voice.max() ?? 0)")
        check(abs(waves(voice) - 440) <= 6, true, "\(what): as high, \(waves(voice)) Hz")
    }
    // An s and a t are this high, and words are hard to tell apart without them. Of 96 kHz macOS makes it a little quieter
    // (11,601 of 16,384), which is still loud enough
    let hiss = converted(rate, interleaved: true, [tone(rate, of: 3000)], to: Converter.voice).map { Int($0) }
    check((10_000...17_500).contains(hiss.max() ?? 0), true, "\(rate) Hz: a high one is loud enough, \(hiss.max() ?? 0)")
}
#endif

print(failures == 0 ? "all passed" : "\(failures) failed")
exit(failures == 0 ? 0 : 1)
