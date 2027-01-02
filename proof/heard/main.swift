// Only a proof: what the microphone's own code (macos/Sources/Sound/Microphone.swift) makes of sound as AVFoundation
// hands it over. No microphone is used, and macOS isn't asked for one, as nothing calls its start: heard.sh makes a copy
// of that file which can be handed sound without it.
import AVFoundation

var failures = 0
func check(_ good: Bool, _ what: String) {
    print((good ? "ok   " : "FAIL ") + what)
    if !good { failures += 1 }
}

/// A piece of sound as AVFoundation gives it: these bytes, and how they are to be read.
func sample(_ bytes: [UInt8], _ format: CMAudioFormatDescription, frames: Int, at start: Int, rate: Double) -> CMSampleBuffer? {
    var block: CMBlockBuffer?
    CMBlockBufferCreateWithMemoryBlock(allocator: kCFAllocatorDefault, memoryBlock: nil, blockLength: bytes.count, blockAllocator: kCFAllocatorDefault,
                                       customBlockSource: nil, offsetToData: 0, dataLength: bytes.count, flags: kCMBlockBufferAssureMemoryNowFlag,
                                       blockBufferOut: &block)
    guard let block else { return nil }
    CMBlockBufferReplaceDataBytes(with: bytes, blockBuffer: block, offsetIntoDestination: 0, dataLength: bytes.count)
    var made: CMSampleBuffer?
    CMAudioSampleBufferCreateReadyWithPacketDescriptions(allocator: kCFAllocatorDefault, dataBuffer: block, formatDescription: format, sampleCount: frames,
                                                         presentationTimeStamp: CMTime(value: CMTimeValue(start), timescale: CMTimeScale(rate)),
                                                         packetDescriptions: nil, sampleBufferOut: &made)
    return made
}

/// A second of 440 Hz, half as loud as it can be, in pieces of 10 ms, from a microphone with this many channels.
func hear(bits: Int, floats: Bool, channels: Int, rate: Double) {
    let what = "\(floats ? "floats" : "whole numbers") of \(bits) bits, channels: \(channels), \(Int(rate)) Hz"
    let size = UInt32(bits / 8 * channels)
    var description = AudioStreamBasicDescription(
        mSampleRate: rate, mFormatID: kAudioFormatLinearPCM,
        mFormatFlags: (floats ? kAudioFormatFlagIsFloat : kAudioFormatFlagIsSignedInteger) | kAudioFormatFlagIsPacked,
        mBytesPerPacket: size, mFramesPerPacket: 1, mBytesPerFrame: size, mChannelsPerFrame: UInt32(channels), mBitsPerChannel: UInt32(bits), mReserved: 0)
    var format: CMAudioFormatDescription?
    CMAudioFormatDescriptionCreate(allocator: kCFAllocatorDefault, asbd: &description, layoutSize: 0, layout: nil, magicCookieSize: 0, magicCookie: nil,
                                   extensions: nil, formatDescriptionOut: &format)
    guard let format else { return check(false, "\(what): macOS doesn't know such a format") }
    let microphone = Microphone()
    var voice = Data(), why: [String] = []
    microphone.heard = { voice.append($0) }
    microphone.failed = { why.append($0) }
    let piece = Int(rate / 100)
    for start in stride(from: 0, to: Int(rate), by: piece) {
        var bytes: [UInt8] = []
        for i in start..<start + piece {
            let wave = sin(2 * .pi * 440 * Double(i) / rate) / 2
            let one: [UInt8] = floats
                ? withUnsafeBytes(of: Float(wave)) { Array($0) }
                : withUnsafeBytes(of: Int32(wave * Double(Int32.max)).littleEndian) { Array($0.suffix(bits / 8)) } // its highest bytes
            for _ in 0..<channels { bytes += one }
        }
        guard let sound = sample(bytes, format, frames: piece, at: start, rate: rate) else { return check(false, "\(what): no sample was made") }
        microphone.hears(sound)
    }
    let samples = voice.withUnsafeBytes { Array($0.bindMemory(to: Int16.self)) }.map { Int($0) }
    let waves = zip(samples, samples.dropFirst()).filter { $0 < 0 && $1 >= 0 }.count
    check(why.isEmpty && abs(samples.count - 8000) < 200, "\(what): \(samples.count) samples for a second, \(why)")
    check((7_000...17_500).contains(samples.max() ?? 0), "\(what): loud enough, \(samples.max() ?? 0)")
    check(abs(waves - 440) <= 6, "\(what): as high, \(waves) Hz")
}

// A Mac's own gives floats. One on USB may give whole numbers, and have more than two channels
hear(bits: 32, floats: true, channels: 1, rate: 48_000)
hear(bits: 32, floats: true, channels: 1, rate: 44_100)
hear(bits: 32, floats: true, channels: 2, rate: 48_000)
hear(bits: 32, floats: true, channels: 4, rate: 48_000)
for bits in [16, 24, 32] {
    for channels in [1, 2, 4] { hear(bits: bits, floats: false, channels: channels, rate: 48_000) }
}
hear(bits: 24, floats: false, channels: 2, rate: 96_000)
hear(bits: 16, floats: false, channels: 1, rate: 16_000) // as a headset on Bluetooth gives while it's talked to
print(failures == 0 ? "all passed" : "\(failures) failed")
exit(failures == 0 ? 0 : 1)
