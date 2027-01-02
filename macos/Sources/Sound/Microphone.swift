// What's said to this Mac, for a TV that listens: by AVFoundation, with the microphone that System Settings > Sound
// has. The first time, macOS asks the person whether this app may use it, and shows NSMicrophoneUsageDescription
// (macos/build-app.sh). The tests go without this file, as nobody would be there to answer.
import AVFoundation

final class Microphone: NSObject, Source, AVCaptureAudioDataOutputSampleBufferDelegate {
    private let session = AVCaptureSession()
    private let io = DispatchQueue(label: "dev.rimokon.sound.microphone", qos: .userInteractive)
    private var clock: DispatchSourceTimer?
    private let question = DispatchGroup() // macOS's to the person, until it's answered

    // io's, once the microphone is on
    private var converter: Converter?
    private var heard: (Data) -> Void = { _ in }
    private var failed: (String) -> Void = { _ in }

    func start(heard: @escaping (Data) -> Void, failed: @escaping (String) -> Void) {
        self.heard = heard
        self.failed = failed
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized:
            if let why = record() { failed(why) }
        case .notDetermined:
            question.enter()
            AVCaptureDevice.requestAccess(for: .audio) { [question] _ in question.leave() }
            // They can't answer that and go on talking, so this time is over
            failed("macOS asks whether Rimokon Sound may use the microphone. Allow it, then talk again")
        case .restricted:
            failed("Rimokon Sound may not use the microphone: Screen Time or an administrator of this Mac forbids it")
        default:
            failed("Rimokon Sound may not use the microphone. Allow it in System Settings > Privacy & Security > Microphone, then talk again")
        }
    }

    func stop() {
        clock?.cancel()
        session.stopRunning()
        _ = question.wait(timeout: .now() + 300) // it was this program that asked, so it's there for the answer
    }

    /// Turns the microphone on, or says why it can't.
    private func record() -> String? {
        guard let device = AVCaptureDevice.default(for: .audio) else { return "this Mac has no microphone. Connect one, then talk again" }
        let output = AVCaptureAudioDataOutput()
        guard let input = try? AVCaptureDeviceInput(device: device), session.canAddInput(input), session.canAddOutput(output) else {
            return "macOS didn't give Rimokon Sound the microphone. Try again"
        }
        session.addInput(input)
        session.addOutput(output)
        output.setSampleBufferDelegate(self, queue: io)
        session.startRunning()
        let clock = DispatchSource.makeTimerSource(queue: io) // a microphone that's pulled out just gives nothing more
        clock.schedule(deadline: .now() + 0.5, repeating: 0.5)
        clock.setEventHandler { [self] in
            if !device.isConnected {
                failed("the microphone was disconnected")
            } else if !session.isRunning {
                failed("macOS turned the microphone off. Try again")
            }
        }
        clock.resume()
        self.clock = clock
        return nil
    }

    func captureOutput(_ output: AVCaptureOutput, didOutput sound: CMSampleBuffer, from connection: AVCaptureConnection) {
        guard let description = sound.formatDescription?.audioStreamBasicDescription, let format = Converter.format(description) else { return }
        if converter?.from != format { // it's the first, or a headset has changed over
            converter = Converter(from: format, to: Converter.voice)
            if converter == nil { failed("this microphone's sound can't be used. Choose another in System Settings > Sound") }
        }
        if let made = try? sound.withAudioBufferList(body: { list, _ in converter?.convert(list.unsafePointer) }) { heard(made) }
    }
}
