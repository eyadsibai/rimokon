import AVFAudio

/// Makes what Rimokon reads, at the rate that it wants, of what Core Audio gives, at whatever rate that comes.
final class Converter {
    /// What the Mac plays: 16-bit stereo at 48 kHz.
    static let wanted = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 48_000, channels: 2, interleaved: true)!
    /// What a TV that listens takes: 16-bit, 8 kHz, one channel.
    static let voice = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 8000, channels: 1, interleaved: true)!

    let from: AVAudioFormat
    private let to: AVAudioFormat
    private let converter: AVAudioConverter
    private var next: AVAudioPCMBuffer? // what that gets when it asks

    /// nil for a format that it can't convert.
    init?(from: AVAudioFormat, to: AVAudioFormat = Converter.wanted) {
        guard from.sampleRate > 0, let converter = AVAudioConverter(from: from, to: to) else { return nil }
        // One channel is made of both of a stereo microphone. Of more than two it's the first ones: the others may be
        // anything. That has to be said, as by their layouts none of a device's numbered channels is a left one, or the only
        // one, and everything would be silent
        converter.downmix = to.channelCount == 1 && from.channelCount == 2
        if from.channelCount > 2 { converter.channelMap = (0..<Int(to.channelCount)).map { NSNumber(value: $0) } }
        // At its usual quality macOS takes a quarter off a voice of 440 Hz when it makes 8 kHz of 96
        converter.sampleRateConverterQuality = AVAudioQuality.max.rawValue
        self.from = from
        self.to = to
        self.converter = converter
    }

    /// The format of a device that describes its sound so, or nil for one that macOS can't use. With more than two
    /// channels it also wants to know which is where. That doesn't matter here, so they're only numbered.
    static func format(_ description: AudioStreamBasicDescription) -> AVAudioFormat? {
        var description = description
        let channels = description.mChannelsPerFrame
        return AVAudioFormat(streamDescription: &description,
                             channelLayout: channels > 2 ? AVAudioChannelLayout(layoutTag: kAudioChannelLayoutTag_DiscreteInOrder | channels) : nil)
    }

    /// nil when there's nothing in it. At another rate the last few samples come with the next.
    func convert(_ list: UnsafePointer<AudioBufferList>) -> Data? {
        guard let sound = AVAudioPCMBuffer(pcmFormat: from, bufferListNoCopy: list), sound.frameLength > 0 else { return nil }
        let room = AVAudioFrameCount(Double(sound.frameLength) * to.sampleRate / from.sampleRate) + 1024
        guard let made = AVAudioPCMBuffer(pcmFormat: to, frameCapacity: room) else { return nil }
        next = sound
        var error: NSError?
        converter.convert(to: made, error: &error) { [self] _, status in
            defer { next = nil }
            status.pointee = next == nil ? .noDataNow : .haveData
            return next
        }
        guard error == nil, made.frameLength > 0, let samples = made.int16ChannelData else { return nil }
        return Data(bytes: samples[0], count: Int(made.frameLength) * Int(to.streamDescription.pointee.mBytesPerFrame))
    }
}
