import AVFAudio

/// Makes what Rimokon reads, 16-bit stereo at 48 kHz, of what Core Audio gives, at whatever rate the Mac plays.
final class Converter {
    static let wanted = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 48_000, channels: 2, interleaved: true)!
    let from: AVAudioFormat
    private let converter: AVAudioConverter
    private var next: AVAudioPCMBuffer? // what that gets when it asks

    /// nil for a format that it can't convert.
    init?(from: AVAudioFormat) {
        guard from.sampleRate > 0, let converter = AVAudioConverter(from: from, to: Self.wanted) else { return nil }
        self.from = from
        self.converter = converter
    }

    /// nil when there's nothing in it. At another rate the last few samples come with the next.
    func convert(_ list: UnsafePointer<AudioBufferList>) -> Data? {
        guard let sound = AVAudioPCMBuffer(pcmFormat: from, bufferListNoCopy: list), sound.frameLength > 0 else { return nil }
        let room = AVAudioFrameCount(Double(sound.frameLength) * Self.wanted.sampleRate / from.sampleRate) + 1024
        guard let made = AVAudioPCMBuffer(pcmFormat: Self.wanted, frameCapacity: room) else { return nil }
        next = sound
        var error: NSError?
        converter.convert(to: made, error: &error) { [self] _, status in
            defer { next = nil }
            status.pointee = next == nil ? .noDataNow : .haveData
            return next
        }
        guard error == nil, made.frameLength > 0, let samples = made.int16ChannelData else { return nil }
        return Data(bytes: samples[0], count: Int(made.frameLength) * 4)
    }
}
