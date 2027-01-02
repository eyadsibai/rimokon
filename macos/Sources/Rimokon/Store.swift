import Foundation
import SwiftUI

struct Scene: Identifiable, Hashable {
    let name: String
    let description: String
    var id: String { name }
    var title: String { name.prefix(1).uppercased() + name.dropFirst().replacingOccurrences(of: "_", with: " ") }
    var symbol: String {
        switch name {
        case "off": return "power"
        case "night": return "moon.stars"
        case "movie": return "film"
        default: return "play.circle"
        }
    }
}

/// An app and a saved name can have the same label or even the same ID.
struct AppButton: Identifiable, Hashable {
    let id: String
    let label: String
    var show: String?
    var room = ""
    var service = ""
    var appOnly = false

    var hint: String {
        show == nil ? "Open \(label)" : "Open \(label) in \(service)"
    }
}

struct TVEntry: Identifiable, Hashable {
    let id: String
    let kind: String
    let host: String
    let current: Bool
    var controlOnly = false
    /// It takes no video, but its own YouTube app opens a link that's cast to several TVs
    var opensYouTube = false
    var title: String { id.replacingOccurrences(of: "_", with: " ").capitalized }
}

/// The LG target actually reached by a status or pipe connection. The saved
/// name alone cannot identify it when an environment override changes.
struct TVAudioTarget: Equatable {
    let id: String
    let endpoint: String
}

/// Why the TV can't be controlled, by the reason in `rimokon status --json`.
enum WhyNot: String, CaseIterable {
    case off, unreachable, searching, other   // other: also one that this app doesn't know
    case anotherDevice = "another_device"
    case notPaired = "not_paired"
    case pairingRefused = "pairing_refused"

    /// The status line for it, in English and in Arabic
    var lines: (english: String, arabic: String) {
        switch self {
        case .off: return ("Off", "مطفأ")
        case .unreachable: return ("Can't reach the TV. It may be off", "يتعذّر الوصول إلى التلفاز. قد يكون مطفأ")
        case .searching: return ("Looking for the TV on the network…", "جارٍ البحث عن التلفاز على الشبكة…")
        case .anotherDevice: return ("Another device has the TV's address: run rimokon setup", "جهاز آخر يستخدم عنوان التلفاز: شغّل rimokon setup")
        case .notPaired: return ("Not paired: run rimokon pair", "غير مقترن: شغّل rimokon pair")
        case .pairingRefused: return ("No longer paired with this Mac: run rimokon pair", "لم يعد مقترنًا بجهاز Mac هذا: شغّل rimokon pair")
        case .other: return ("Can't check the TV: run rimokon status", "تعذّر التحقق من التلفاز: شغّل rimokon status")
        }
    }

    var line: String { localized(lines.english, lines.arabic) }
}

/// A line in the Mac's language
func localized(_ english: String, _ arabic: String) -> String {
    Locale.current.language.languageCode?.identifier == "ar" ? arabic : english
}

/// Why a press failed, as its command or the TV's pipe says it. A dropped one is said in the same
/// words everywhere; of a speaker's, nothing about a TV: there may be none.
let lateReason = "not sent, the TV is taking too long"
func pressFailed(_ why: String, speaker: String? = nil) -> String {
    guard why.hasSuffix(lateReason) else { return why }
    guard let speaker else { return localized("Not sent, the TV is taking too long", "لم يُرسَل، التلفاز يتأخر في الاستجابة") }
    if speaker.isEmpty { return localized("The speaker didn't answer", "لم تستجب السماعة") }
    return localized("\(speaker) didn't answer", "لم يستجب \(speaker)")
}

/// What `rimokon status --json` says, and the actions the panel and windows take.
/// The same commands the Omarchy bar widget runs.
@MainActor
final class Store: ObservableObject {
    @Published var missingCLI = Shell.which("rimokon") == nil
    @Published var configured = true
    @Published var tvID = ""
    @Published var tvKind = ""
    @Published var controlOnly = false
    @Published private var volumeSteps = false
    @Published var reachable = false
    @Published private(set) var why: WhyNot?   // why the TV can't be controlled; nil when it can be
    @Published var tvOn = false
    @Published var power = ""
    @Published var screenOff = false  // an LG TV in Screen Off: on, the panel dark (the switch turns it off)
    @Published var app = ""
    @Published var appName = ""     // what rimokon calls the app on screen
    @Published var apps: [AppButton] = []
    @Published var hasSonos = false   // a speaker plays the TV's sound
    @Published var speakerBrand = ""
    @Published private var speakerLevels = true   // that one takes a level: a receiver's goes by steps
    @Published private var level = VolumeLevel(0)
    var volume: Double {
        get { level.percent ?? 0 }
        set { level = VolumeLevel(newValue) }
    }
    @Published var muted = false
    @Published var volumeReachable = false
    /// The level as it reads
    var volumeText: String { volumeReachable ? level.text : "—" }
    @Published var scenes: [Scene] = []
    @Published var tvs: [TVEntry] = []
    @Published private(set) var speakers: [SpeakerEntry] = []
    @Published private(set) var selectedSpeakerID: String?
    @Published private(set) var speakerOutput: SpeakerOutput?
    private var selectionRevision = 0
    // Only set for the new, explicitly confirmed speaker-to-TV handoff in a
    // Remote. The panel's existing TV selector still uses the saved default.
    private(set) var boundTVID: String?
    var mayWakeOnPipeOpen: Bool { boundTVID == nil }
    /// The TV that the remote was last connected to for somebody: on opening it, going back to the TV in it or picking
    /// another TV. One that isn't paired may ask about this Mac then. It doesn't for what the remote opens by itself.
    var askedToPair: String?
    func tvArgs(_ words: [String]) -> [String] { pinned(words, to: boundTVID ?? "") }

    var speakerMode: Bool { selectedSpeakerID != nil }
    var currentTV: TVEntry? { tvs.first(where: \.current) }
    var deviceSelection: String {
        if let selectedSpeakerID { return "speaker:" + selectedSpeakerID }
        return "tv:" + (currentTV?.id ?? "")
    }
    /// What was picked in a Remote, until the question about it is answered.
    @Published var picked: String?
    var speakerTitle: String {
        speakers.first(where: { $0.id == selectedSpeakerID })?.title
            ?? selectedSpeakerID?.replacingOccurrences(of: "_", with: " ").capitalized ?? "Speaker"
    }
    @Published var busy = ""          // what's being done, shown under the TV's name
    @Published var lastError = ""
    /// What a move to another TV is doing, or for a while how it went. It's too long for the status line.
    @Published private(set) var moveSaid = ""
    @Published private(set) var moveFailed = false
    @Published private(set) var moving = false
    private var moveClear: Timer?
    /// The TVs that what's on this one can go on on.
    var moveTargets: [TVEntry] { speakerMode || tvID.isEmpty ? [] : tvs.filter { $0.id != tvID } }
    @Published private var showNotice = ""
    private var showNoticeClear: Timer?
    /// Why the last action failed, for a while (ActionError); apply() leaves it be
    @Published var actionError = ActionError()
    private var actionErrorClear: Timer?
    @Published var loaded = false
    /// When the sleep timer (`rimokon tv off --in 45m`) turns the TV off, or nil
    @Published var sleepEnd: Date?
    /// What a schedule does next to the TV or the speaker that's shown, or nil
    @Published private(set) var comingUp: ComingUp?
    /// What fits what's on the TV. A Remote's Store asks for it, the panel's doesn't.
    @Published private(set) var strip = TVStrip()
    /// The TV's inputs, once asked for (toggleInputs), until something else is on
    @Published private(set) var inputs: [TVInput] = []
    private var inputsAsked: UUID?
    /// Who plays along with the speaker, once asked for (toggleGroup), by the speakers' own word
    @Published private(set) var group: SpeakerGroup?
    /// The speakers are being asked, or one joins or leaves
    @Published private(set) var groupWaits = false
    private var groupAsked: UUID?
    // While something here changes what's on, its keys are gone, and a status asked for before or
    // during that doesn't bring them back. The next one says what's on.
    private var changing = Set<UUID>()
    private var changes = 0

    /// Poll every 5 s while open. The panel also polls once a minute when closed.
    var watching = 0 { didSet { schedule() } }
    private var timer: Timer?
    private let pollWhenIdle: Bool
    private var volumeTask: Task<Void, Never>?
    private var pendingVolumeTarget: TVAudioTarget?
    @Published private(set) var tvEndpoint = ""
    @Published private(set) var audioSnapshotRevision = 0
    private(set) var pipeTargetSupported = false
    private(set) var wakeTarget = ""
    private var asks: [Ask] = []              // those that wait, in order
    private var underWay: [String: Ask] = [:] // by Ask.line
    /// How long a press may wait: later than that it's dropped, and that's said (#760)
    var pressLasts: TimeInterval = 1
    private var audioHolds = 0   // moves on when a level or mute asked for before no longer says what's shown
    private var tvAudioRevision = 0
    private var powerHold: Date?    // after a power press, trust it over the TV for a while

    var tvAudioTarget: TVAudioTarget? {
        guard loaded, !speakerMode, tvKind == "lg", !tvEndpoint.isEmpty else { return nil }
        return TVAudioTarget(id: tvID, endpoint: tvEndpoint)
    }

    var volumeChangePending: Bool { volumeTask != nil || holds(.level, on: nil) }
    var tvMuteInFlight: Bool {
        guard !hasSonos, let target = tvAudioTarget else { return false }
        return holds(.mute, on: target)
    }
    /// A command for the volume or a key is on its way, or waits
    var pressing: Bool { !asks.isEmpty || !underWay.isEmpty }

    /// Whether a level or mute asked for here is what's shown, whatever that LG, or the TV or speaker shown, says.
    private func holds(_ kind: Ask.Kind, on target: TVAudioTarget?) -> Bool {
        let here = { [self] (to: TVAudioTarget?) in hasSonos || target == nil || to == target }
        return (kind == .level && volumeTask != nil && here(pendingVolumeTarget))
            || (asks + underWay.values).contains { $0.kind == kind && $0.holds == audioHolds && here($0.target) }
    }

    init(initialSpeakerID: String? = nil, pollWhenIdle: Bool = true) {
        self.pollWhenIdle = pollWhenIdle
        selectedSpeakerID = initialSpeakerID
        schedule()
        refresh()
    }

    var tvTitle: String {
        tvID.isEmpty ? "TV" : tvID.replacingOccurrences(of: "_", with: " ").capitalized
    }

    /// What plays, by its title, when the TV says (an Android TV with network debugging)
    @Published var nowTitle = ""

    /// Whole minutes until the sleep timer turns the TV off (at least 1), or nil without one
    var sleepMinutes: Int? {
        guard let end = sleepEnd, end > Date() else { return nil }
        return max(1, Int((end.timeIntervalSinceNow / 60).rounded(.up)))
    }

    /// Whether the status line is a failure: an action's, or the status's own
    var failing: Bool { !actionError.shown().isEmpty || !lastError.isEmpty }

    var statusLine: String {
        if missingCLI { return "The rimokon command isn't installed" }
        if !busy.isEmpty { return busy }
        if !actionError.shown().isEmpty { return actionError.shown() }
        if !lastError.isEmpty { return lastError }
        if !showNotice.isEmpty { return showNotice }
        if !loaded { return "Looking for the TV…" }
        if let why { return why.line }
        if !reachable { return "Can't reach the TV" }
        if !tvOn { return "Off" }
        if screenOff { return "On · screen off" }
        let what = nowTitle.isEmpty ? appName : nowTitle
        return what.isEmpty ? "On" : "On · \(what)"
    }

    var speakerStatusLine: String {
        if !busy.isEmpty { return busy }
        if !actionError.shown().isEmpty { return actionError.shown() }
        if !lastError.isEmpty { return lastError }
        guard let speakerOutput else { return "Looking for the speaker…" }
        if !speakerOutput.reachable { return "Can't reach the speaker" }
        switch speakerOutput.playback {
        case "PLAYING": return "Playing"
        case "PAUSED_PLAYBACK", "PAUSED": return "Paused"
        case "STOPPED": return "Stopped"
        default: return "Ready"
        }
    }

    private func schedule() {
        timer?.invalidate()
        timer = nil
        guard pollWhenIdle || watching > 0 else { return }
        let interval: TimeInterval = watching > 0 ? 5 : 60
        timer = Timer.scheduledTimer(withTimeInterval: interval, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.refresh() }
        }
        if watching > 0 { refresh() }
    }

    private(set) var refreshing = false
    private var refreshQueued = false
    func refresh(reconcile: Bool = false) {
        missingCLI = Shell.which("rimokon") == nil
        guard !missingCLI else { return }
        if refreshing {
            if reconcile { refreshQueued = true }
            return
        }
        refreshing = true
        let revision = selectionRevision
        let audioRevision = tvAudioRevision
        let selected = selectedSpeakerID
        let asked = changes
        let args = tvArgs(SpeakerOutput.statusArgs(selected) + ["--target"]) + (pollWhenIdle || speakerMode ? [] : ["--remote-controls"])
        Task {
            defer {
                refreshing = false
                if refreshQueued {
                    refreshQueued = false
                    refresh()
                }
            }
            let r = await Shell.run("rimokon", args, timeout: 20)
            if r.status == 2, let selected, revision == selectionRevision {
                // Refresh available choices without selecting another output.
                async let speakerList = Shell.run("rimokon", ["speakers", "--json"], timeout: 20)
                async let tvList = Shell.run("rimokon", ["tvs", "--json"], timeout: 20)
                let (speakerRows, tvRows) = await (speakerList, tvList)
                if speakerRows.ok, tvRows.ok, revision == selectionRevision {
                    let speakers = JSON.array(speakerRows.out)
                    let tvs = JSON.array(tvRows.out)
                    unavailableSpeaker(["speakers": speakers, "tvs": tvs,
                                        "setup": ["configured": !speakers.isEmpty || !tvs.isEmpty]],
                                       selected: selected)
                    return
                }
            }
            guard revision == selectionRevision else { refreshQueued = true; return }
            guard r.ok, let s = JSON.object(r.out) else {
                tvEndpoint = ""
                wakeTarget = ""
                strip = TVStrip()
                closeInputs()
                clearTVAudioHolds()
                audioSnapshotRevision += 1
                if !r.ok {
                    if selected != nil || boundTVID != nil {
                        clearSelection()
                        if boundTVID != nil { loaded = false }
                    }
                    lastError = r.reason
                }
                return
            }
            if let boundTVID, s.obj("tv").str("id") != boundTVID {
                clearSelection()
                loaded = false
                lastError = "Couldn't verify the selected TV"
                return
            }
            if let selected {
                let reported = SpeakerOutput(s.obj("speaker"))
                if reported.entry.id != selected || !s.list("speakers").contains(where: { $0.str("id") == selected }) {
                    unavailableSpeaker(s, selected: selected)
                    return
                }
            }
            let before = source
            apply(s, audioRevision: audioRevision)
            if !canGroup { closeGroup() }
            strip = asked == changes && changing.isEmpty && !speakerMode ? TVStrip(s.obj("contextual")) : TVStrip()
            if source != before { closeInputs() }
            audioSnapshotRevision += 1
        }
    }

    private func inventory(_ s: [String: Any]) {
        configured = s.obj("setup")["configured"] as? Bool ?? true
        tvs = s.list("tvs").map {
            TVEntry(id: $0.str("id").isEmpty ? $0.str("name") : $0.str("id"),
                    kind: $0.str("kind"), host: $0.str("host"), current: $0.bool("current"),
                    controlOnly: !$0.can("cast"), opensYouTube: $0.bool("can_cast_youtube"))
        }
        speakers = s.list("speakers").map(SpeakerEntry.init).filter { !$0.id.isEmpty }
    }

    private func unavailableSpeaker(_ s: [String: Any], selected: String) {
        clearSelection()
        inventory(s)
        loaded = true
        lastError = speakers.contains(where: { $0.id == selected })
            ? "Couldn't verify \(speakerTitle)"
            : "\(speakerTitle) is no longer configured. Choose another output."
    }

    private func apply(_ s: [String: Any], audioRevision: Int) {
        let previousAudioTarget = tvAudioTarget
        let previouslyLinked = hasSonos
        loaded = true
        lastError = ""
        inventory(s)
        let tv = s.obj("tv")
        tvID = tv.str("id")
        tvKind = tv.str("backend")
        controlOnly = !tv.can("cast")
        // One that says a level all the same can go to one: a TV set with Fire OS, not a stick. Over HDMI-CEC one may come later
        volumeSteps = !tv.can("level") && tv.str("backend") != "cec" && (tv["volume"] as? NSNumber) == nil
        pipeTargetSupported = tv.keys.contains("endpoint") && tv.keys.contains("wake_target")
        tvEndpoint = tv.str("endpoint")
        wakeTarget = tv.str("wake_target")
        reachable = tv.bool("reachable")
        why = tv.str("reason").isEmpty ? nil : WhyNot(rawValue: tv.str("reason")) ?? WhyNot.other
        power = tv.str("power")
        screenOff = tv.bool("screen_off")
        // sleep_at is the deadline itself; sleep_in was sampled before the TV answered
        sleepEnd = ISO8601DateFormatter().date(from: tv.str("sleep_at"))
            ?? (tv["sleep_in"] as? NSNumber).map { Date().addingTimeInterval($0.doubleValue) }
        app = tv.str("app")
        // rimokon names the app on screen, the same as on Omarchy; the bare id if it doesn't
        if tv.str("app_builtin") == "soundShare" && Locale.current.language.languageCode?.identifier == "ar" {
            appName = "مشاركة الصوت (مكبّر صوت بلوتوث)"
        } else {
            appName = tv.str("app_name").isEmpty ? (app == "?" ? "" : app) : tv.str("app_name")
        }
        nowTitle = tv.obj("playing").str("title")
        if let hold = powerHold, hold > Date() {
            // keep the switch where the user put it until the TV catches up
        } else {
            powerHold = nil
            tvOn = tv.bool("on")
        }
        let sonos = s.obj("speaker")
        let reported = SpeakerOutput(sonos)
        selectedSpeakerID = SpeakerOutput.initialSelection(selectedSpeakerID, hasTVs: !tvs.isEmpty,
                                                            speakers: speakers, reported: reported)
        let shown: [String: Any] = !speakerMode ? tv : selectedSpeakerID == reported.entry.id ? sonos : [:]
        comingUp = ComingUp(shown.obj("schedule"))
        if speakerMode {
            if previousAudioTarget != nil { clearTVAudioHolds() }
            speakerOutput = selectedSpeakerID == reported.entry.id ? reported : nil
            if !volumeChangePending {
                level = speakerOutput?.level ?? VolumeLevel(0)
                volumeReachable = speakerOutput?.reachable ?? false
            }
            if !holds(.mute, on: nil) { muted = speakerOutput?.muted ?? false }
            apps = []
            return
        }
        speakerOutput = nil
        hasSonos = !sonos.str("host").isEmpty
        speakerBrand = reported.entry.brand
        speakerLevels = reported.takesLevel
        // A status request can have sampled the volume before a newer pipe
        // notification. Its other fields remain useful, and another TV's
        // status should still populate its own level.
        let audioTarget = tvAudioTarget
        if audioTarget != previousAudioTarget || hasSonos != previouslyLinked { clearTVAudioHolds() }
        let audioIsCurrent = audioTarget == nil || audioTarget != previousAudioTarget || audioRevision == tvAudioRevision
        if !holds(.level, on: audioTarget) {
            let holdingMute = holds(.mute, on: audioTarget)
            if hasSonos, sonos.bool("reachable") {
                level = reported.level
                if !holdingMute { muted = reported.muted }
                volumeReachable = true
            } else if audioIsCurrent {
                if reachable && stepVolumeOnly {
                    volumeReachable = true
                    muted = tv.bool("muted") // never for a Roku, which doesn't say it
                } else if reachable, tv["volume"] != nil {
                    level = VolumeLevel(tv)
                    if !holdingMute { muted = tv.bool("muted") }
                    volumeReachable = true
                } else {
                    volumeReachable = false
                }
            }
        }
        scenes = s.list("scenes").map { Scene(name: $0.str("name"), description: $0.str("description")) }
        refreshApps()
    }

    /// The LG pipe reports the TV's own audio, immediately. The menu and
    /// remote may be on different TVs or speakers. Keep each local action's
    /// optimistic level or mute bit until its command ends.
    func applyTVVolume(_ event: TVPipeVolume, from target: TVAudioTarget) {
        guard tvAudioTarget == target, !hasSonos else { return }
        tvAudioRevision += 1
        if !holds(.level, on: target) { volume = event.level }
        if !tvMuteInFlight { muted = event.muted }
        volumeReachable = true
    }

    // MARK: app buttons

    private var appsFor = ""           // the TV the buttons are for
    private var appsAt = Date.distantPast
    private var appsChecked = false
    private var loadingApps = false
    private var appsMadeReachable = false   // the TV answered when the list was made
    private var forcePending = false        // asked for while one ran (RIMOKON_APPS may have changed)

    /// Your favourites (RIMOKON_APPS) the TV can open. Asked again when the TV changes, and while
    /// a window or the panel is open, when the TV answers after a list made without it or at
    /// most once a minute (rimokon keeps the TV's own list for 10 minutes). force: now, e.g.
    /// when the remote opens.
    func refreshApps(force: Bool = false) {
        guard !speakerMode else { return }
        let key = tvID + "/" + tvKind
        if key != appsFor { apps = [] }   // another TV: none of the old buttons may apply
        guard !missingCLI else { return }
        guard !loadingApps else { if force { forcePending = true }; return }
        // Once a minute; at once when a list made while the TV was away can now be checked
        // (not again and again for a TV that answers but won't list its apps)
        let stale = watching > 0 && (Date().timeIntervalSince(appsAt) > 60
                                     || (!appsChecked && reachable && !appsMadeReachable))
        guard force || key != appsFor || stale else { return }
        loadingApps = true
        let madeReachable = reachable
        // Pinned to the TV the status named, so a switch in the meantime can't answer for another
        let args = pinned(["apps", "--json"], to: tvID)
        Task {
            let r = await Shell.run("rimokon", args, timeout: 40)
            loadingApps = false
            let again = forcePending
            forcePending = false
            // The TV changed while this ran: its buttons are for the old one. Ask for the new one.
            guard !speakerMode else { return }
            guard key == tvID + "/" + tvKind else { refreshApps(force: true); return }
            defer { if again { refreshApps(force: true) } }
            appsFor = key
            appsAt = Date()
            appsMadeReachable = madeReachable
            guard r.ok, let s = JSON.object(r.out) else { return }
            appsChecked = s.bool("checked")
            let favourites: [AppButton] = s.list("apps").compactMap { a in
                guard a.bool("available"), !a.str("id").isEmpty else { return nil }
                return AppButton(id: a.str("id"), label: a.str("label").isEmpty ? a.str("name") : a.str("label"))
            }
            let shows: [AppButton] = s.list("shows").compactMap { item in
                let name = item.str("name"), service = item.str("service")
                guard !name.isEmpty, !service.isEmpty else { return nil }
                return AppButton(id: "show:\(name)", label: name.replacingOccurrences(of: "_", with: " "),
                                 show: name, room: key, service: service, appOnly: item.bool("app_only"))
            }
            apps = favourites + shows
        }
    }

    // MARK: what's on the TV

    /// Whether the TV said that this fits what's on it: "search_youtube" or "inputs"
    func offers(_ action: String) -> Bool {
        loaded && !speakerMode && !tvID.isEmpty && strip.target == tvID && strip.actions.contains(action)
    }

    private struct Source: Equatable {
        let tv: String, kind: String, app: String, strip: TVStrip
    }

    /// Another app, input or TV is another source, and what was asked of the one before is dropped.
    private var source: Source { Source(tv: tvID, kind: tvKind, app: app, strip: strip) }

    /// Something here begins to change what's on, until endChange
    func beginChange() -> UUID {
        let id = UUID()
        changing.insert(id)
        changes += 1
        strip = TVStrip()
        closeInputs()
        return id
    }

    func endChange(_ id: UUID) {
        guard changing.remove(id) != nil else { return }
        changes += 1
    }

    private func closeInputs() {
        inputs = []
        inputsAsked = nil
    }

    func toggleInputs() {
        if !inputs.isEmpty || inputsAsked != nil { closeInputs(); return }
        guard offers("inputs") else { return }
        newAction()
        let id = UUID()
        inputsAsked = id
        let args = pinned(["tv", "input", "--json"], to: tvID)
        Task {
            let r = await Shell.run("rimokon", args, timeout: 40)
            guard inputsAsked == id else { return }   // closed, or something else is on
            inputsAsked = nil
            guard r.ok else { failed(r.reason); return }
            inputs = JSON.array(r.out).compactMap(TVInput.init)
            if inputs.isEmpty { failed("The TV didn't list its inputs") }
        }
    }

    func chooseInput(_ input: TVInput) {
        guard offers("inputs") else { return }
        rimokon(pinned(["tv", "input", "--exact", input.id], to: tvID), saying: "Switching to \(input.label)…", changesTV: true)
    }

    // MARK: actions

    /// Runs `rimokon args...`, saying what it does meanwhile and why it failed after. changesTV: what's
    /// on the TV is another once it's done. then: what comes after, also when it failed.
    /// pressed: it's for a press of a key, and does nothing once that's too late.
    func rimokon(_ args: [String], saying: String, changesTV: Bool = false, notice: String = "", pressed: Date? = nil,
              then: @escaping () -> Void = {}) {
        busy = saying
        lastError = ""
        newAction()
        let revision = selectionRevision
        let change = changesTV ? beginChange() : nil
        Task {
            let r = await Shell.run("rimokon", args, timeout: Shell.longest, pressed: pressed)
            if let change { endChange(change) }
            guard revision == selectionRevision else { return }
            busy = ""
            if !r.ok {
                failed(pressFailed(r.reason, speaker: speakerOutput?.entry.brand))
            } else if !notice.isEmpty {
                showNotice = notice
                showNoticeClear = Timer.scheduledTimer(withTimeInterval: 3, repeats: false) { [weak self] _ in
                    Task { @MainActor in self?.showNotice = "" }
                }
            }
            then()
            refresh()
        }
    }

    /// An action begins: an earlier one's failure is no longer said.
    func newAction() {
        showNotice = ""
        showNoticeClear?.invalidate()
        actionError.clear()
        actionErrorClear?.invalidate()
    }

    /// Says why an action failed until the next one, or for ActionError.lasts seconds.
    private func failed(_ why: String) {
        actionError.failed(why)
        actionErrorClear?.invalidate()
        actionErrorClear = Timer.scheduledTimer(withTimeInterval: ActionError.lasts, repeats: false) { [weak self] _ in
            Task { @MainActor in self?.actionError.clear() }
        }
    }

    func setPower(_ on: Bool) {
        tvOn = on
        screenOff = false
        if !on { sleepEnd = nil }   // rimokon tv off cancels the sleep timer
        powerHold = Date().addingTimeInterval(45)
        rimokon(tvArgs(["tv", on ? "on" : "off"]), saying: on ? "Turning the TV on…" : "Turning the TV off…", changesTV: true)
    }

    func setVolume(_ value: Double) {
        guard !speakerMode || (speakerOutput?.reachable == true && volumeReachable) else { return }
        newAction()
        if tvAudioTarget != nil && !hasSonos { tvAudioRevision += 1 }
        volume = value.rounded()
        let next = volumeAsk(.level, ["vol", String(Int(volume))])
        volumeTask?.cancel()
        pendingVolumeTarget = next.target
        volumeTask = Task {
            try? await Task.sleep(nanoseconds: 150_000_000)
            guard !Task.isCancelled else { return }
            volumeTask = nil
            pendingVolumeTarget = nil
            ask(next)
        }
    }

    // MARK: presses, one at a time (#760)

    /// A command for the volume or a key. Those for one TV or speaker run one at a time, in the order they were
    /// asked for. A press that waited too long is dropped; a level is no press, as the last one counts, whenever
    /// it comes.
    private struct Ask {
        enum Kind { case level, mute, press }
        let id = UUID()
        let made = Date()
        let kind: Kind
        let args: [String]
        let line: String             // one at a time for each of these
        var target: TVAudioTarget?   // the LG it's for
        var speaker: String?         // the brand, when it's for a speaker
        let holds: Int
        let selection: Int
    }

    private static let keys = "keys"   // Ask.line for the TV's keys

    private func volumeAsk(_ kind: Ask.Kind, _ words: [String]) -> Ask {
        let to = speakerOutput?.args([]) ?? pinned([], to: tvID)
        return Ask(kind: kind, args: to + words, line: to.joined(separator: " "), target: hasSonos ? nil : tvAudioTarget,
                   speaker: hasSonos ? speakerBrand : speakerOutput?.entry.brand, holds: audioHolds, selection: selectionRevision)
    }

    private func ask(_ next: Ask) {
        // Of the levels that wait, and of mute and unmute, only the last one counts
        if next.kind != .press { asks.removeAll { $0.kind == next.kind && $0.line == next.line } }
        asks.append(next)
        runNext(next.line)
        guard next.kind != .level, asks.contains(where: { $0.id == next.id }) else { return }
        Task {
            try? await Task.sleep(nanoseconds: UInt64(pressLasts * 1_000_000_000))
            dropLate()
        }
    }

    private func runNext(_ line: String) {
        guard underWay[line] == nil else { return }
        dropLate()
        guard let at = asks.firstIndex(where: { $0.line == line }) else { return }
        let now = asks.remove(at: at)
        underWay[line] = now
        Task {
            let r = await Shell.run("rimokon", now.args, timeout: 20, pressed: now.kind == .level ? nil : now.made)
            underWay[line] = nil
            let replaced = now.kind != .press && asks.contains { $0.kind == now.kind && $0.line == line }
            if !r.ok, !replaced, now.selection == selectionRevision { failed(pressFailed(r.reason, speaker: now.speaker)) }
            runNext(line)
            if underWay[line] == nil && line != Store.keys { refresh(reconcile: true) }
        }
    }

    private func dropLate() {
        let late = asks.filter { $0.kind != .level && -$0.made.timeIntervalSinceNow >= pressLasts }
        guard let last = late.last else { return }
        asks.removeAll { ask in late.contains { $0.id == ask.id } }
        if last.selection == selectionRevision { failed(pressFailed(lateReason, speaker: last.speaker)) }
    }

    // ECP has volume keys but no level, and a receiver's is in dB. Any other speaker keeps its own slider.
    var stepVolumeOnly: Bool { speakerMode ? speakerOutput?.takesLevel == false : hasSonos ? !speakerLevels : volumeSteps }

    func nudgeVolume(_ delta: Double) {
        if stepVolumeOnly {
            guard volumeReachable, delta != 0 else { return }
            newAction()
            ask(volumeAsk(.press, ["vol", delta > 0 ? "up" : "down"]))
        } else {
            setVolume(min(100, max(0, volume + delta)))
        }
    }

    func toggleMute() {
        guard !speakerMode || (speakerOutput?.reachable == true && volumeReachable) else { return }
        if stepVolumeOnly && !speakerMode && !hasSonos {   // a Roku doesn't say whether it's muted, and its mute goes both ways: every press counts
            guard volumeReachable else { return }
            newAction()
            ask(volumeAsk(.press, [muted ? "unmute" : "mute"]))
            return
        }
        newAction()
        muted.toggle()
        if tvAudioTarget != nil && !hasSonos { tvAudioRevision += 1 }
        ask(volumeAsk(.mute, [muted ? "mute" : "unmute"]))
    }

    /// Screen Off (LG): the picture back, the sound as it was
    func screenOn() {
        screenOff = false
        rimokon(tvArgs(["tv", "screen", "on"]), saying: "Turning the TV screen on…")
    }

    func cancelSleep() {
        sleepEnd = nil
        rimokon(tvArgs(["tv", "off", "--cancel"]), saying: "Cancelling the sleep timer…")
    }

    func runScene(_ scene: Scene) { rimokon(tvArgs([scene.name]), saying: "\(scene.title)…", changesTV: true) }
    /// The independent speaker picker can return to the current TV. Changing the
    /// CLI's TV default remains the existing, separate TV selector.
    func selectDevice(_ selection: String) {
        guard selection != deviceSelection else { return }
        if let speaker = speakers.first(where: { "speaker:" + $0.id == selection }) {
            clearSelection()
            selectedSpeakerID = speaker.id
            boundTVID = nil
            refresh()
        } else if let tv = currentTV, selection == "tv:" + tv.id {
            clearSelection()
            selectedSpeakerID = nil
            if !pollWhenIdle { boundTVID = tv.id }
            askedToPair = nil
            loaded = false
            refresh()
        }
    }

    private func clearTVAudioHolds() {
        audioHolds += 1
        if pendingVolumeTarget != nil {
            volumeTask?.cancel()
            volumeTask = nil
            pendingVolumeTarget = nil
        }
    }

    private func clearSelection() {
        clearTVAudioHolds()
        asks.removeAll { $0.kind == .press }   // a level or mute still goes where it was asked for
        selectionRevision += 1
        volumeTask?.cancel()
        volumeTask = nil
        pendingVolumeTarget = nil
        volumeReachable = false
        speakerOutput = nil
        comingUp = nil
        closeGroup()
        strip = TVStrip()
        closeInputs()
        changing.removeAll()   // a remote that's gone doesn't say when its video has started
        changes += 1
        busy = ""
        lastError = ""
        newAction()
    }

    func useTV(_ tv: TVEntry) { rimokon(["use", tv.id], saying: "Switching to \(tv.title)…", changesTV: true) }

    /// Go on watching on another TV (rimokon move). This one plays on until the other one does.
    func moveTo(_ tv: TVEntry) {
        guard !moving, moveTargets.contains(tv) else { return }
        moving = true
        moveFailed = false
        moveClear?.invalidate()
        moveSaid = "Moving to \(tv.title)… \(tvTitle) goes on until it plays there."
        let args = pinned(["move", "=" + tv.id], to: tvID)
        Task {
            let r = await Shell.run("rimokon", args, timeout: 240)
            moving = false
            moveFailed = !r.ok
            moveSaid = r.ok ? r.out.split(separator: "\n").last.map(String.init) ?? "" : r.reason
            moveClear = Timer.scheduledTimer(withTimeInterval: 20, repeats: false) { [weak self] _ in
                Task { @MainActor in self?.moveSaid = "" }
            }
            refresh()
        }
    }

    func playSpeaker(_ action: String) {
        guard let args = speakerOutput?.transportArgs(action), speakerMode else { return }
        rimokon(args, saying: action == "play" ? "Playing…" : "Pausing…", pressed: Date())
    }

    // MARK: who plays along with the speaker

    var canGroup: Bool { speakerOutput.map { $0.reachable && $0.canGroup } ?? false }

    func toggleGroup() {
        if group != nil || groupAsked != nil { closeGroup(); return }
        guard canGroup else { return }
        newAction()
        askGroup()
    }

    /// Has a speaker play along with this one, or on its own. Meanwhile nothing else joins or leaves.
    func playAlong(_ id: String, _ along: Bool) {
        guard let speaker = speakerOutput, group != nil, !groupWaits, busy.isEmpty else { return }
        groupWaits = true
        let title = SpeakerEntry(["id": id]).title
        rimokon(["-s", "=" + id, "speaker"] + (along ? ["join", "=" + speaker.entry.id] : ["leave"]),
             saying: along ? "Adding \(title) to the group…" : "Taking \(title) out of the group…",
             then: { [self] in if group != nil { askGroup() } })   // part of it may be done, though it failed
    }

    private func askGroup() {
        guard let speaker = speakerOutput else { return }
        let id = UUID()
        groupAsked = id
        groupWaits = true
        Task {
            let r = await Shell.run("rimokon", speaker.args(["speaker", "group", "--json"]), timeout: 40)
            guard groupAsked == id else { return }   // closed, or another device is on
            groupAsked = nil
            groupWaits = false
            let said = SpeakerGroup(JSON.object(r.out) ?? [:])
            group = r.ok && (said.anyone || !said.mates.isEmpty) ? said : nil
            if group == nil { failed(r.ok ? "No other speaker is there to play along" : r.reason) }
        }
    }

    private func closeGroup() {
        group = nil
        groupAsked = nil
        groupWaits = false
    }

    /// On the TV its button was listed for (refreshApps pins the list the same way), saying
    /// why when it can't
    func openApp(_ app: AppButton) {
        if let name = app.show {
            guard !speakerMode, !tvID.isEmpty, app.room == appsFor, appsFor == tvID + "/" + tvKind,
                  apps.contains(app) else { return }
            let saying = "Opening \(app.label)…"
            guard busy != saying else { return }   // two quick clicks: it's being opened
            let notice = app.appOnly ? (Locale.current.language.languageCode?.identifier == "ar"
                ? "يفتح تطبيق \(app.service) فقط. اختر العرض من داخله."
                : "Opening only \(app.service). Choose the show there.") : ""
            rimokon(pinned(["show", name], to: tvID), saying: saying, changesTV: true, notice: notice)
            return
        }
        rimokon(pinned(["tv", "app", app.id], to: tvID), saying: "Opening \(app.label)…", changesTV: true)
    }
    func tvKey(_ action: String) {
        newAction()
        ask(Ask(kind: .press, args: tvArgs(["tv", action]), line: Store.keys, holds: audioHolds, selection: selectionRevision))
    }
    func setup() { Shell.inTerminal("rimokon setup") }
}
