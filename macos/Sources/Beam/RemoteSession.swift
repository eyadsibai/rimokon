import Foundation
import CoreFoundation

struct YouTubeResult: Identifiable, Hashable {
    let id: String
    let title: String
    let channel: String
}

/// JSONSerialization bridges both numbers and booleans as NSNumber, so
/// distinguish their actual types before applying the TV's audio event.
struct TVPipeVolume {
    let level: Double
    let muted: Bool

    init?(_ m: [String: Any]) {
        guard let volume = m["volume"] as? NSNumber, CFGetTypeID(volume) != CFBooleanGetTypeID(),
              let mute = m["muted"] as? NSNumber, CFGetTypeID(mute) == CFBooleanGetTypeID() else { return nil }
        let number = volume.doubleValue
        guard number.isFinite, (0...100).contains(number), number.rounded() == number else { return nil }
        level = number
        muted = mute.boolValue
    }
}

/// The remote's connection to the TV: one `rimokon tv pipe` held open while the
/// window is, so pointer moves don't start a process each. Lines in are keys,
/// pointer moves and text; lines out say whether it's ready, what plays and the TV's audio.
/// One that ends by itself is opened again a little later, for as long as the window is there.
@MainActor
final class RemoteSession: ObservableObject {
    @Published var connected = false
    @Published var tvKeyboard = false
    @Published private(set) var typingNeedsFreshStart = false
    /// Whether the TV acts on Info: the pipe's ready line says "info": false for one that has
    /// nothing for it (HDMI-CEC), and the key greys out
    @Published var tvInfo = true
    /// What the pipe said last about a command the TV refused, while it went on, for a while
    @Published var keyError = ""
    private var keyErrorClear: Timer?
    @Published var error = ""
    /// What the remote's window says under the TV's name: why the TV can't be controlled (#884, #185) before the
    /// pipe's own error, which says less. Where rimokon status doesn't know why either, the error says more
    func line(_ store: Store) -> String {
        if turnsOn(store) { return localized("Turning the TV on…", "جارٍ تشغيل التلفاز…") }
        if !connected, let why = store.why, why != .other || error.isEmpty { return store.statusLine }
        return !error.isEmpty ? error : !keyError.isEmpty ? keyError : connected ? store.statusLine : "Connecting…"
    }
    /// Opening the remote turned the TV on, which takes it a while
    func turnsOn(_ store: Store) -> Bool { waking && mayComeOn(store) }
    /// One that can't be controlled for another reason isn't coming
    private func mayComeOn(_ store: Store) -> Bool {
        !store.tvOn && (store.why == nil || store.why == .off || store.why == .unreachable)
    }
    @Published private var waking = false
    private var wakeGiveUp: Timer?
    @Published var playingTitle = ""
    /// Where the video is and how long it is, in seconds. No length, as in an ad: there's nothing to jump in
    @Published private(set) var playingAt: Double = 0
    @Published private(set) var playingLength: Double = 0
    /// "pointer": the touchpad moves the TV's pointer (LG). "dpad": a TV without one (Android
    /// TV), where `rimokon tv pipe` turns swipes into arrow keys, a click into OK, scrolling into rows.
    @Published var padKind = "pointer"
    @Published var paused = false
    @Published var lit = ""                 // the key that lights up for a moment
    @Published var speed: Double = 1
    @Published var ytResults: [YouTubeResult] = []
    @Published var ytStatus = ""

    let speeds: [Double] = [0.6, 1, 1.5, 2.2, 3]
    private var pipe: LineProcess?
    private var search: LineProcess?
    private var youtube: LineProcess?
    private var linkRun = 0                 // the current video or link: older ones' ends are ignored
    private var videoChange: UUID?          // while a video starts, the Store's word for it
    /// The TV's kind (rimokon status's backend), from the view: whether it has a YouTube app
    var tvKind = ""
    weak var store: Store?
    weak var menuStore: Store?
    private var pendingX: Double = 0
    private var pendingY: Double = 0
    private var flush: Timer?
    private var sentText = ""
    private var wanted = false
    private var again: Timer?   // the next try, after the pipe ended by itself
    static var tryAgainAfter: TimeInterval = 3   // the tests don't wait that long
    private var power = ""      // the TV's, as this pipe said it last
    // Whether to wake the TV is decided once per opening, on its first power report, or as the first
    // pipe ends. After that a TV turned off with the remote open stays off, and isn't woken again and again.
    private var wakeDecided = false

    private var targetTVID = ""
    private var audioTarget: TVAudioTarget?
    private var pipeTVID = ""
    private var targetProtocol = false
    private(set) var pipeReady = false
    private var lastRebindTarget: TVAudioTarget?
    private var wakeOnOpen = true
    private func tvArgs(_ words: [String]) -> [String] { pinned(words, to: targetTVID) }
    private func pipeArgs(_ words: [String]) -> [String] { pinned(words, to: pipeTVID) }

    private var canSend: Bool {
        !targetProtocol || (wanted && pipeReady && audioTarget != nil && store?.tvAudioTarget == audioTarget)
    }

    private func updateControlReadiness() {
        connected = wanted && pipeReady && canSend
        if connected { error = "" }
        else if pipeReady && targetProtocol { error = "Can't verify the TV connection. Check the address." }
    }

    func start() {
        wanted = true
        connect()
    }

    private func connect() {
        again?.invalidate()
        again = nil
        guard wanted, !(pipe?.running ?? false) else { return }
        nativeKeys.removeAll()
        discardInput()
        pipe?.stop()
        flush?.invalidate()
        connected = false
        pipeReady = false
        power = ""
        targetTVID = store?.boundTVID ?? ""
        audioTarget = nil
        targetProtocol = store?.tvKind == "lg"
        if targetProtocol && store?.pipeTargetSupported != true {
            error = "Update Rimokon to verify this LG remote connection."
            return
        }
        pipeTVID = targetProtocol ? (store?.tvID ?? targetTVID) : targetTVID
        wakeOnOpen = store?.mayWakeOnPipeOpen ?? true
        // The TV still hears what was said last when the remote closes: the pipe takes up to 4 seconds for that
        let p = LineProcess(onLine: { [weak self] line in self?.take(line) },
                            onErrLine: { [weak self] line in self?.refused(line) }, grace: 5,
                            onExit: { [weak self] code, reason in self?.ended(code, reason) })
        pipe = p
        var args = ["tv", "pipe"]
        if targetProtocol {
            args.append("--target")
            if wakeOnOpen && !wakeDecided, let token = store?.wakeTarget, !token.isEmpty {
                args += ["--wake-on-open", "--wake-target=" + token]
                wakes()
            }
        }
        // The first one to a TV may have it ask whether to pair, once. Those after it never do.
        let tv = store?.tvID ?? "", asks = store?.askedToPair != tv
        store?.askedToPair = tv
        p.start("rimokon", pipeArgs(args), stdin: true, environment: asks ? [:] : ["RIMOKON_NO_PAIRING": "1"])
        guard p.running else { return }
        flush = Timer.scheduledTimer(withTimeInterval: 0.03, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.flushPointer() }
        }
    }

    /// An LG's pipe does it itself. A TV that it doesn't work for, such as one whose MAC address isn't saved, isn't coming.
    private func turnOn() {
        wakes()
        let args = pipeArgs(["tv", "on"])
        Task { [weak self] in
            if await !Shell.run("rimokon", args).ok { self?.waking = false }
        }
    }

    /// If the TV isn't there in 40 seconds, it isn't coming (Wake-on-LAN off in its settings, say).
    private func wakes() {
        waking = true
        wakeGiveUp?.invalidate()
        wakeGiveUp = Timer.scheduledTimer(withTimeInterval: 40, repeats: false) { [weak self] _ in
            Task { @MainActor in self?.waking = false }
        }
    }

    func stop() {
        discardInput()
        wanted = false
        again?.invalidate()
        again = nil
        wakeGiveUp?.invalidate()
        waking = false
        flush?.invalidate()
        flush = nil
        pipe?.stop()
        pipe = nil
        pipeReady = false
        audioTarget = nil
        lastRebindTarget = nil
        wakeDecided = false
        search?.stop()
        connected = false
        error = ""
    }

    /// The Store only publishes an endpoint sampled from a real status connection.
    /// Replace the old pipe after a confirmed receiver change, without waking it
    /// or replaying writes from the old connection.
    func rebindAudio(to target: TVAudioTarget?) {
        guard targetProtocol else { return }
        updateControlReadiness()
        if !canSend { discardInput() }
        guard wanted, let target, let audioTarget else { return }
        if target == audioTarget { lastRebindTarget = nil; return }
        guard target != lastRebindTarget else { return }
        lastRebindTarget = target
        replace()
    }

    /// Another pipe in place of the one that's open. It doesn't wake the TV.
    private func replace() {
        playingTitle = ""
        playingLength = 0
        pipe?.stop()
        pipe = nil
        wakeDecided = true
        connect()
    }

    /// The next pipe doesn't know what was typed through the last one, or whether it's still there.
    private func discardInput() {
        cancelHold()
        clearTalk()
        if tvKeyboard || !sentText.isEmpty { typingNeedsFreshStart = true }
        sentText = ""
        tvKeyboard = false
        pendingX = 0
        pendingY = 0
    }

    private func take(_ line: String) {
        guard let m = JSON.object(line) else { return }
        if targetProtocol, let target = m["target"] as? [String: Any],
           target.str("id") == pipeTVID, !target.str("endpoint").isEmpty {
            let connectedTarget = TVAudioTarget(id: target.str("id"), endpoint: target.str("endpoint"))
            audioTarget = connectedTarget
            if store?.tvAudioTarget != connectedTarget { store?.refresh(reconcile: true) }
            else { lastRebindTarget = nil }
            if menuStore !== store, menuStore?.speakerMode == false, menuStore?.tvID == connectedTarget.id,
               menuStore?.tvAudioTarget != connectedTarget { menuStore?.refresh(reconcile: true) }
        }
        if m["ready"] != nil {
            nativeKeys = Set(m["hold_keys"] as? [String] ?? [])
            pipeReady = true
            updateControlReadiness()
            padKind = m.str("pad").isEmpty ? "pointer" : m.str("pad")
            tvInfo = (m["info"] as? Bool) != false
            // What was said of a TV that couldn't be controlled is over now
            if store?.why != nil { store?.refresh(reconcile: true) }
        }
        if let power = m["power"] as? String {
            let before = self.power
            self.power = power
            if !wakeDecided {
                wakeDecided = true
                // With Quick Start+ an off TV still answers; opening the remote wakes it. In
                // Screen Off the TV is on with its panel dark (#131): that stays as it is
                if !targetProtocol && wakeOnOpen && power != "Active" && power != "Screen Off" {
                    turnOn()
                    pipe?.write("wake")
                }
            }
            if power == "Active" || power == "Screen Off" { waking = false }
            // It came on meanwhile. "off" is said before there's a connection
            if power == "Active" && !["", "off", "Active"].contains(before) {
                // An LG takes no keys then from a pipe that was opened in standby, or in Screen Off
                if targetProtocol { replace(); return }
                store?.refresh(reconcile: true)   // what it said last is that the TV is off
            }
        }
        if let k = m["keyboard"] as? Bool { tvKeyboard = k }
        if let how = Talk(m.str("talk")) { hear(how) }
        if wanted && pipeReady, let target = audioTarget, let event = TVPipeVolume(m) {
            store?.applyTVVolume(event, from: target)
            if menuStore !== store { menuStore?.applyTVVolume(event, from: target) }
        }
        if let playing = m["playing"] as? [String: Any] {
            var parts = [playing.str("title").isEmpty ? playing.str("app") : playing.str("title"), playing.str("channel")]
            // No length to draw a bar against (Android TV's media sessions don't say): where it is
            let position = (playing["position"] as? NSNumber)?.intValue ?? 0
            let duration = (playing["duration"] as? NSNumber)?.intValue ?? 0
            if duration == 0 && position > 0 { parts.append(RemoteSession.clock(position)) }
            playingTitle = parts.filter { !$0.isEmpty }.joined(separator: " · ")
            playingAt = Double(position)
            playingLength = playing.str("state") == "ad" ? 0 : Double(duration)
            paused = playing.str("state") == "paused"
        } else if m.keys.contains("playing") {
            playingTitle = ""
            playingLength = 0
        }
    }

    /// A command the TV refused, said on stderr as the pipe goes on: "<tool> pipe: key: <why>"
    private func refused(_ line: String) {
        if let why = pipeRefusal(line), line.hasSuffix(" pipe: voice: " + why) { hear(.failed(why)); return }
        guard let why = pipeRefusal(line) else { return }
        keyError = pressFailed(why)
        keyErrorClear?.invalidate()
        keyErrorClear = Timer.scheduledTimer(withTimeInterval: 5, repeats: false) { [weak self] _ in
            Task { @MainActor in self?.keyError = "" }
        }
    }

    static func clock(_ secs: Int) -> String {
        let h = secs / 3600, m = secs / 60 % 60, s = secs % 60
        return h > 0 ? String(format: "%d:%02d:%02d", h, m, s) : String(format: "%d:%02d", m, s)
    }

    private func ended(_ code: Int32, _ reason: String) {
        discardInput()
        connected = false
        pipeReady = false
        audioTarget = nil
        flush?.invalidate()
        flush = nil
        tvInfo = true
        keyError = ""
        playingTitle = ""
        playingLength = 0
        let first = !wakeDecided
        wakeDecided = true
        guard wanted else { return }
        if code != 0 {
            error = reason.isEmpty ? "Lost the TV" : reason
            if code == 127 { return }   // there's no rimokon to try with
            // Silent from the start: most likely off
            if first, !targetProtocol, wakeOnOpen, let store, mayComeOn(store) { turnOn() }
        }
        // The error stays until it's connected, so that the line doesn't change with every try
        again?.invalidate()
        again = Timer.scheduledTimer(withTimeInterval: Self.tryAgainAfter, repeats: false) { [weak self] _ in
            Task { @MainActor in self?.connect() }
        }
    }

    func send(_ line: String) {
        guard canSend else { return }
        cancelHold()
        clearTalk()
        store?.newAction()
        pipe?.write(line)
    }

    // A press belongs to one particular pipe, even when a later connection
    // has the same TV name. A delayed mouse-up cannot tap the new TV.
    private struct Press {
        let id = UUID()
        let began = ProcessInfo.processInfo.systemUptime
        let key: String
        let pipe: LineProcess
        let native: Bool
        var sent = false
    }
    private var held: Press?
    private var holdTask: Task<Void, Never>?
    private var nativeKeys = Set<String>()

    func press(_ key: String) -> UUID? {
        cancelHold()
        clearTalk()
        guard connected, canSend, let pipe, pipe.running else { return nil }
        if key == "VOICE" { return startTalking(over: pipe) }
        let arrow = ["UP", "DOWN", "LEFT", "RIGHT"].contains(key)
        let native = nativeKeys.contains(key) && (arrow || ["HOME", "BACK", "ENTER"].contains(key))
        var press = Press(key: key, pipe: pipe, native: native)
        guard current(press) else { return nil }
        // Only a native long press could turn this tap into another action.
        // All other keys take effect immediately. A repeat is a separate step.
        if !press.native {
            self.key(key)
            press.sent = true
        }
        held = press
        guard native || arrow || key == "VOLUMEUP" || key == "VOLUMEDOWN" else { return press.id }
        let id = press.id
        holdTask = Task { [weak self] in
            do {
                try await Task.sleep(nanoseconds: 400_000_000)
                while !Task.isCancelled && self?.holdTick(id) == true {
                    try await Task.sleep(nanoseconds: 150_000_000)
                }
            } catch { return } // released or canceled
        }
        return id
    }

    private func current(_ press: Press) -> Bool {
        connected && canSend && pipe === press.pipe && press.pipe.running &&
            (store?.boundTVID ?? "") == targetTVID
    }

    /// Only the driver can advertise a native hold. Even if a broken pipe
    /// advertises volume, use separate policy-checked steps for audio.
    private func holdTick(_ id: UUID) -> Bool {
        guard var press = held, press.id == id else { return false }
        let elapsed = ProcessInfo.processInfo.systemUptime - press.began
        guard current(press), elapsed < 30, press.sent || elapsed < 1 else {
            cancelHold()
            return false
        }
        let key = press.key
        press.sent = true
        held = press
        light(key)
        store?.newAction()
        press.pipe.write(press.native ? "hold \(key)" : "key \(key)")
        return !press.native
    }

    func release(_ id: UUID, canceled: Bool = false) {
        guard let press = held, press.id == id else { return }
        cancelHold()
        if !canceled && !press.sent && current(press) && ProcessInfo.processInfo.systemUptime - press.began < 1 {
            key(press.key)
        }
    }

    func cancelHold() {
        holdTask?.cancel()
        holdTask = nil
        if let press = held, press.native && press.sent {
            press.pipe.write("release \(press.key)")
        }
        held = nil
        if talk == .waiting || talk == .listening { talk = nil }   // it was the microphone key
    }

    func key(_ name: String) {
        guard canSend else { return }
        light(name)
        send("key \(name)")
    }

    func light(_ name: String) {
        lit = name
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.16) { [weak self] in
            if self?.lit == name { self?.lit = "" }
        }
    }

    func playPause() {
        guard canSend else { return }
        key(paused ? "PLAY" : "PAUSE")
        light("PLAYPAUSE")
        paused.toggle()
    }

    /// A jump in the video that plays. The bar is there at once; the pipe's next line says where the TV is.
    func seek(to secs: Int) {
        guard canSend, playingLength > 0 else { return }
        playingAt = Double(secs)
        send("seek \(secs)")
    }

    // MARK: pointer

    /// Slow drags move about 1:1 for small targets; fast flicks cross the screen.
    func move(dx: Double, dy: Double, pxPerMs: Double) {
        guard canSend else { return }
        let gain = speed * (0.9 + 2.4 * min(pxPerMs, 1.5))
        pendingX += dx * gain
        pendingY += dy * gain
    }

    private func flushPointer() {
        guard canSend else { pendingX = 0; pendingY = 0; return }
        let dx = pendingX.rounded(.towardZero), dy = pendingY.rounded(.towardZero)
        if dx != 0 || dy != 0 {
            cancelHold()
            clearTalk()
            pipe?.write("move \(Int(dx)) \(Int(dy))")
            pendingX -= dx
            pendingY -= dy
        }
    }

    func click() { send("click") }
    func scroll(_ steps: Int) { if steps != 0 { send("scroll \(steps)") } }

    func stepSpeed(_ dir: Int) {
        let i = speeds.firstIndex(of: speed) ?? 1
        speed = speeds[max(0, min(speeds.count - 1, i + dir))]
    }

    // MARK: typing

    /// The text box types on the TV as it changes: deletions, then what was added.
    func syncText(_ text: String) {
        guard !typingNeedsFreshStart else { return }
        guard canSend else {
            if !text.isEmpty || !sentText.isEmpty { typingNeedsFreshStart = true }
            sentText = ""
            return
        }
        let common = zip(sentText, text).prefix { $0 == $1 }.count
        let removed = sentText.count - common
        let added = String(text.dropFirst(common))
        if removed > 0 { send("del \(removed)") }
        if !added.isEmpty { send("text \(added)") }
        sentText = text
    }

    func resetText() { sentText = ""; typingNeedsFreshStart = false }

    // MARK: YouTube

    func searchYouTube(_ query: String) {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return }
        // A link isn't searched for (yt-dlp would find junk): it plays
        if PastedLink.kind(q) != .notLink { playLink(q); return }
        store?.newAction()
        ytResults = []
        ytStatus = "Searching YouTube…"
        search?.stop()
        let s = LineProcess(onLine: { [weak self] line in
            guard let self, let m = JSON.object(line), !m.str("id").isEmpty else { return }
            self.ytResults.append(YouTubeResult(id: m.str("id"), title: m.str("title"), channel: m.str("channel")))
            self.ytStatus = ""
        }, onExit: { [weak self] code, reason in
            guard let self else { return }
            if code != 0 { self.ytStatus = reason.isEmpty ? "The search failed" : reason }
            else if self.ytResults.isEmpty { self.ytStatus = "Nothing found" }
        })
        search = s
        s.start("rimokon", tvArgs(["tv", "ytsearch", "--stdin"]), input: q + "\n")  // not in the arguments: see Shell.run
    }

    /// The TV's own YouTube app searches, and its results fill the TV's screen, to pick with
    /// the arrows (an LG TV: `rimokon youtube search --on-tv`).
    func searchYouTubeOnTV(_ query: String) {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return }
        store?.newAction()
        search?.stop()
        ytResults = []
        ytStatus = "Searching in the TV's YouTube app…"
        let change = store?.beginChange()
        Task {
            // Up to about 140 s: waking the TV, YouTube starting and settling
            let r = await Shell.run("rimokon", tvArgs(["youtube", "search", "--on-tv", "--stdin"]), timeout: 180, input: q + "\n")
            if let change { store?.endChange(change) }
            // Its last line says how it went: shown, the viewer left YouTube, or not known
            let said = r.out.split(separator: "\n").last.map(String.init) ?? ""
            ytStatus = !r.ok ? r.reason
                : said.contains("wasn't sent again") ? "You left YouTube on the TV, so the search wasn't sent"
                : said.contains("didn't say what's on screen") ? "Asked YouTube on the TV to search; check the TV"
                : "The results are on the TV: pick one with the arrows"
        }
    }

    func playYouTube(_ id: String) {
        ytResults = []
        startYouTube(id, status: "Starting it on the TV…")
    }

    /// `rimokon tv youtube`, showing what holds it up as it comes (the TV turning on, "pick an
    /// account"). A newer one stops it; anything newer makes its end ignored, so an older run
    /// can't overwrite a newer status.
    private func startYouTube(_ input: String, status: String) {
        store?.newAction()
        linkRun += 1
        let run = linkRun
        ytStatus = status
        videoStarted()   // one that a newer video stops doesn't say that it ended
        videoChange = store?.beginChange()
        let p = LineProcess(onLine: { [weak self] line in
            guard let self, run == self.linkRun else { return }
            if line.contains("turning it on") {
                self.ytStatus = "The TV is off: turning it on, then starting the video…"
            } else if line.contains("who's watching") {
                self.ytStatus = "Waiting for YouTube on the TV: if it asks who's watching, pick an account"
            }
        }, onExit: { [weak self] code, reason in
            self?.videoStarted()
            guard let self, run == self.linkRun else { return }
            self.ytStatus = code == 0 ? "" : (reason.isEmpty ? "Couldn't start the video" : reason)
        })
        youtube?.stop()
        youtube = p
        p.start("rimokon", tvArgs(["tv", "youtube", "--stdin"]), input: input + "\n")  // not in the arguments: see Shell.run
    }

    private func videoStarted() {
        if let videoChange { store?.endChange(videoChange) }
        videoChange = nil
    }

    /// A pasted link: a YouTube video in the TV's YouTube app (where the TV has one: tvKind),
    /// any other link cast. It goes on stdin, never in the arguments: a link may carry a token.
    func playLink(_ text: String) {
        let link = text.trimmingCharacters(in: .whitespacesAndNewlines)
        search?.stop()
        ytResults = []
        switch PastedLink.kind(link) {
        case .notLink:
            return
        case .youtubeNoVideo:
            store?.newAction()
            linkRun += 1   // what an older run says now would hide why
            ytStatus = PastedLink.noVideo(link)
        case .youtube where PastedLink.hasYouTubeApp(tvKind):
            startYouTube(link, status: "Starting it on the TV…")
        default:
            store?.newAction()
            linkRun += 1
            let run = linkRun
            ytStatus = "Casting the link…"
            Task {
                let r = await Shell.run("rimokon", tvArgs(["cast", "play", "--stdin"]), timeout: Shell.longest, input: link + "\n")
                guard run == linkRun else { return }   // a newer link or video since
                ytStatus = r.ok ? "" : r.reason
            }
        }
    }

    func clearYouTube() {
        search?.stop()
        ytResults = []
        ytStatus = ""
    }

    // MARK: talking

    /// How talking to the TV goes (#188), in the Linux remote's words.
    enum Talk: Equatable {
        // While the microphone key is held
        case waiting, listening
        // And why it's over, if that isn't because the key was let go
        case over, tapped, failed(String)

        /// As the pipe says it
        init?(_ said: String) {
            switch said {
            case "listening": self = .listening
            case "over": self = .over
            case "tapped": self = .tapped
            default: return nil
            }
        }

        var text: String {
            switch self {
            case .waiting: return localized("Waiting for the TV to listen…", "بانتظار أن يستمع التلفاز…")
            case .listening: return localized("The TV is listening. Let go when you're done.", "التلفاز يستمع. اترك الزر عندما تنتهي.")
            case .over: return localized("The TV has stopped listening.", "توقف التلفاز عن الاستماع.")
            case .tapped: return localized("Hold it while you talk.", "واصل الضغط أثناء التحدث.")
            case .failed(let why): return localized("Couldn't talk to the TV: \(why)", "تعذّر التحدث إلى التلفاز:\n\(why)")
            }
        }

        /// What the microphone key is for
        static var help: String { localized("Hold to talk to the TV", "اضغط مطولًا للتحدث إلى التلفاز") }
    }

    /// nil: there's nothing to say
    @Published private(set) var talk: Talk?
    private var talkClear: Timer?
    static var longestTalk: TimeInterval = 30   // the tests don't wait that long
    /// There's a microphone key only for a TV that listens. Its pipe says so
    var listens: Bool { connected && nativeKeys.contains("VOICE") }

    /// The TV is asked as the key goes down, and not first after the time of a tap: what's said at once counts too.
    private func startTalking(over pipe: LineProcess) -> UUID? {
        let press = Press(key: "VOICE", pipe: pipe, native: true, sent: true)
        guard listens, current(press) else { return nil }
        held = press
        light(press.key)
        store?.newAction()
        show(.waiting)
        pipe.write("hold VOICE")
        let id = press.id, longest = Self.longestTalk
        holdTask = Task { [weak self] in
            do { try await Task.sleep(nanoseconds: UInt64(longest * 1_000_000_000)) } catch { return } // let go
            guard let self, self.held?.id == id else { return }
            let listened = self.talk == .listening
            self.cancelHold()
            if listened { self.show(.over) }
        }
        return id
    }

    /// For VoiceOver, which presses a button and can't hold it: the next press is the end, unless it's over already.
    func toggleTalk() {
        if talk == .waiting || talk == .listening { cancelHold() } else { _ = press("VOICE") }
    }

    /// What the pipe says of a press comes a moment later. By then the key may be up, or down again.
    private func hear(_ how: Talk) {
        let down = held?.key == "VOICE"
        let ofThePressBefore = down ? how == .tapped : how == .listening || how == .over
        if ofThePressBefore { return }
        if how == .over, case .failed? = talk { return }   // it's been said why
        show(how)
    }

    private func show(_ how: Talk) {
        talkClear?.invalidate()
        talk = how
        let time: TimeInterval   // to read it
        switch how {
        case .waiting, .listening: return
        case .over, .tapped: time = 5
        case .failed: time = 8
        }
        talkClear = Timer.scheduledTimer(withTimeInterval: time, repeats: false) { [weak self] _ in
            Task { @MainActor in if self?.talk == how { self?.talk = nil } }
        }
    }

    private func clearTalk() { if talk != nil { talk = nil } }
}
