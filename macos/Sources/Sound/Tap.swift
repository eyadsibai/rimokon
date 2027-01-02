// What this Mac plays, by Core Audio's process taps: a tap of every app's sound, which is the input of a device
// made for it. It's as in Apple's "Capturing system audio with Core Audio taps", for macOS 14.2 or later:
// https://developer.apple.com/documentation/coreaudio/capturing-system-audio-with-core-audio-taps
// The first time, macOS asks the person whether this app may record the system's audio, and shows
// NSAudioCaptureUsageDescription (macos/build-app.sh). ScreenCaptureKit gives the sound too, from macOS 13 on
// (SCStreamConfiguration.capturesAudio), but for that macOS asks for a recording of the whole screen.
import AVFAudio
import CoreAudio
import Foundation

/// What Core Audio answered, and to what.
struct Refusal: Error, CustomStringConvertible {
    let step: String
    let status: OSStatus
    var description: String { "\(step) said \(status)" }
}

@available(macOS 14.2, *)
final class Tap: Source {
    private let own = DispatchQueue(label: "dev.rimokon.sound") // for everything here but what follows
    private let io = DispatchQueue(label: "dev.rimokon.sound.io", qos: .userInteractive)
    private var converter: Converter? // io's

    private var tap = AudioObjectID(kAudioObjectUnknown)
    private var device = AudioObjectID(kAudioObjectUnknown)
    private var reader: AudioDeviceIOProcID?
    private var output = AudioObjectID(kAudioObjectUnknown) // where the Mac played when they were made
    private var ear = Ear(at: 0)
    private var refusals: Int? = 0 // since the start, nil once there was a tap
    private var clock: DispatchSourceTimer?

    func start(heard: @escaping (Data) -> Void, failed: @escaping (String) -> Void) {
        let clock = DispatchSource.makeTimerSource(queue: own)
        clock.schedule(deadline: .now(), repeating: 1) // nothing says that a tap has gone deaf, so it's looked at
        clock.setEventHandler { [self] in
            do {
                if reader == nil || ear.isDeaf(at: uptime()) || output != playsOn() {
                    unmake()
                    try make(heard)
                    (ear, refusals) = (Ear(at: uptime()), nil)
                } else {
                    try adapt()
                }
            } catch {
                unmake() // and it's tried again in a second
                guard let before = refusals else { return }
                refusals = before + 1
                if before + 1 == 5 { failed("\(error)") }
            }
        }
        self.clock = clock
        clock.resume()
    }

    func stop() {
        let done = DispatchSemaphore(value: 0)
        own.async { [self] in
            clock?.cancel()
            unmake()
            done.signal()
        }
        _ = done.wait(timeout: .now() + 2) // it may still wait for the person's answer
    }

    private func make(_ heard: @escaping (Data) -> Void) throws {
        output = playsOn()
        let sound = CATapDescription(stereoGlobalTapButExcludeProcesses: [])
        sound.name = "Rimokon"
        sound.isPrivate = true // and not muted: the Mac goes on playing it
        try check("AudioHardwareCreateProcessTap", AudioHardwareCreateProcessTap(sound, &tap))
        // Its identifier is another each time, as one that's left behind would be in its way
        let parts: [String: Any] = [
            kAudioAggregateDeviceNameKey: "Rimokon",
            kAudioAggregateDeviceUIDKey: UUID().uuidString,
            kAudioAggregateDeviceIsPrivateKey: true,
            kAudioAggregateDeviceTapAutoStartKey: false,
            kAudioAggregateDeviceTapListKey: [
                [kAudioSubTapUIDKey: sound.uuid.uuidString, kAudioSubTapDriftCompensationKey: true] as [String: Any],
            ],
        ]
        try check("AudioHardwareCreateAggregateDevice", AudioHardwareCreateAggregateDevice(parts as CFDictionary, &device))
        try adapt()
        try check("AudioDeviceCreateIOProcIDWithBlock", AudioDeviceCreateIOProcIDWithBlock(&reader, device, io) { [weak self] _, list, _, _, _ in
            guard let self, let sound = self.converter?.convert(list) else { return }
            heard(sound)
            own.async { self.ear.hears(sound, at: uptime()) }
        })
        try check("AudioDeviceStart", AudioDeviceStart(device, reader))
    }

    /// Goes by the format that the sound has now: with other headphones, say, it can become another.
    private func adapt() throws {
        var stream = AudioObjectID(kAudioObjectUnknown), description = AudioStreamBasicDescription()
        // The device's own, as Apple's sample does it, or else the tap's
        if !read(device, kAudioDevicePropertyStreams, kAudioObjectPropertyScopeInput, into: &stream, MemoryLayout<AudioObjectID>.size)
            || !read(stream, kAudioStreamPropertyVirtualFormat, into: &description, MemoryLayout<AudioStreamBasicDescription>.size) {
            _ = read(tap, kAudioTapPropertyFormat, into: &description, MemoryLayout<AudioStreamBasicDescription>.size)
        }
        let format = AVAudioFormat(streamDescription: &description)
        if let format, format == io.sync(execute: { converter?.from }) { return }
        guard let format, let made = Converter(from: format) else {
            throw Refusal(step: "kAudioTapPropertyFormat", status: kAudioHardwareUnsupportedOperationError)
        }
        io.sync { converter = made }
    }

    private func unmake() {
        if let reader {
            AudioDeviceStop(device, reader)
            AudioDeviceDestroyIOProcID(device, reader)
        }
        if device != kAudioObjectUnknown { AudioHardwareDestroyAggregateDevice(device) }
        if tap != kAudioObjectUnknown { AudioHardwareDestroyProcessTap(tap) }
        (reader, device, tap) = (nil, AudioObjectID(kAudioObjectUnknown), AudioObjectID(kAudioObjectUnknown))
        io.sync { converter = nil } // it has the end of what came before
    }

    private func check(_ step: String, _ status: OSStatus) throws {
        guard status == noErr else { throw Refusal(step: step, status: status) }
    }

    private func playsOn() -> AudioObjectID {
        var output = AudioObjectID(kAudioObjectUnknown)
        _ = read(AudioObjectID(kAudioObjectSystemObject), kAudioHardwarePropertyDefaultOutputDevice, into: &output, MemoryLayout<AudioObjectID>.size)
        return output
    }

    /// Reads a property of this size, and says whether it's there.
    private func read(_ object: AudioObjectID, _ selector: AudioObjectPropertySelector, _ scope: AudioObjectPropertyScope = kAudioObjectPropertyScopeGlobal,
                      into value: UnsafeMutableRawPointer, _ size: Int) -> Bool {
        var address = AudioObjectPropertyAddress(mSelector: selector, mScope: scope, mElement: kAudioObjectPropertyElementMain)
        var size = UInt32(size)
        return AudioObjectGetPropertyData(object, &address, 0, nil, &size, value) == noErr
    }
}

private func uptime() -> Double { ProcessInfo.processInfo.systemUptime }
