import AppKit
import SwiftUI

/// The caster: your videos with thumbnails on the left (this Mac's, or a Jellyfin or
/// Plex library's); what's playing, the controls and the queue on the right.
struct CastView: View {
    @EnvironmentObject var store: Store
    @EnvironmentObject var caster: Caster
    @State private var query = ""

    private var matches: [Video] {
        // The server searched; rows for an older query aren't shown (or played) while it does
        if !caster.source.isEmpty { return isLink || !libCurrent ? [] : caster.libItems }
        let words = query.lowercased().split(separator: " ").map(String.init)
        guard !words.isEmpty else { return caster.videos }
        return caster.videos.filter { v in
            let hay = (v.name + " " + v.folder).lowercased()
            return words.allSatisfy { hay.contains($0) }
        }
    }

    private var link: PastedLink { PastedLink.kind(query) }
    private var isLink: Bool { link != .notLink }
    private var trimmedQuery: String { query.trimmingCharacters(in: .whitespaces) }
    /// The library's answer is for what's in the search box now
    private var libCurrent: Bool { caster.libQuery == trimmedQuery }

    var body: some View {
        HStack(spacing: 0) {
            library
                .frame(minWidth: 420)
            Divider()
            nowPlaying
                .frame(width: 340)
        }
        .onAppear { caster.watch(true); caster.loadVideos(); caster.loadLibraries(); store.watching += 1 }
        // A library search once typing pauses (a new keystroke cancels the wait)
        .task(id: "\(caster.source)\n\(query)\n\(caster.browsingDLNA)") {
            guard !caster.source.isEmpty, !isLink else { return }
            try? await Task.sleep(nanoseconds: 350_000_000)
            // Return may have asked already, and had its answer
            if !Task.isCancelled && !(libCurrent && caster.libError.isEmpty && !caster.libBusy) {
                caster.searchLibrary(query)
            }
        }
        // A YouTube link can go to more TVs than a video can
        .onChange(of: link == .youtube) { youTube in
            caster.offer(tvs(forYouTube: youTube).map(\.id), insteadOf: tvs(forYouTube: !youTube).map(\.id))
        }
        .onDisappear { caster.watch(false); store.watching -= 1 }
        .alert("Change the speakers?", isPresented: Binding(get: { caster.question != nil }, set: { if !$0 { caster.question = nil } }),
               presenting: caster.question) { question in
            Button("Go on") { caster.goOn(question) }
            Button("Leave it as it is", role: .cancel) {}
        } message: { question in
            Text(question.text)
        }
    }

    // MARK: library

    private var library: some View {
        VStack(alignment: .leading, spacing: 10) {
            if !caster.libListError.isEmpty {
                HStack {
                    Text("Couldn't list the libraries: \(caster.libListError)")
                        .foregroundStyle(.red).font(.callout).lineLimit(2)
                    Button("Retry") { caster.loadLibraries() }
                }
            }
            if !caster.libraries.isEmpty {
                Picker("Videos from", selection: $caster.source) {
                    Label("This Mac", systemImage: "laptopcomputer").tag("")
                    ForEach(caster.libraries, id: \.self) { name in
                        Label(name, systemImage: "server.rack").tag(name)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
                .help("Videos on this Mac, or a Jellyfin, Plex or DLNA library")
            }
            if caster.browsingDLNA && trimmedQuery.isEmpty {
                HStack {
                    Button("Up") { caster.openContainer(nil) }.disabled(caster.pages.isEmpty)
                    Text(verbatim: ([caster.source] + caster.pages.map { $0.label }).joined(separator: " / "))
                        .lineLimit(1).truncationMode(.head)
                    Spacer()
                    Button("Previous") { caster.loadPage(-1) }.disabled(caster.pageOffset == 0)
                    Button("Next") { caster.loadPage(caster.nextOffset) }.disabled(caster.nextOffset == nil)
                }
                .disabled(caster.libBusy || !libCurrent)
            }
            if !severalTVs.isEmpty || !castableSpeakers.isEmpty {
                castToMenu
                if caster.broadcasting && caster.castTo.count > 1 {
                    Text(notInStep).font(.caption).foregroundStyle(.secondary)
                }
            }
            HStack {
                TextField(isLink ? "Press Return to play the link"
                          : caster.source.isEmpty ? "Search \(caster.videos.count) videos, or paste a link"
                          : "Search \(caster.source), or paste a link",
                          text: $query)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit {
                        if link == .youtubeNoVideo { caster.error = PastedLink.noVideo(trimmedQuery) }
                        else if link == .youtube && !caster.broadcasting && caster.speakers.isEmpty && PastedLink.hasYouTubeApp(store.tvKind) {
                            // A YouTube video plays in the TV's YouTube app, as from the remote
                            caster.playYouTube(trimmedQuery); query = ""
                        }
                        else if isLink { caster.playLink(trimmedQuery); query = "" }
                        else if !caster.source.isEmpty && (caster.libBusy || !libCurrent || !caster.libError.isEmpty) {
                            // the list is for another query, or the search failed: search (again), play nothing yet
                            caster.searchLibrary(query)
                        }
                        else if let first = matches.first { caster.play(first) }
                    }
                Button { caster.openFiles() } label: { Image(systemName: "folder") }
                    .help("Play files from Finder")
            }
            if !caster.ytStatus.isEmpty {   // a YouTube link starting: the TV waking, "pick an account"
                Text(caster.ytStatus).font(.callout).foregroundStyle(.secondary)
            }
            if !caster.source.isEmpty && matches.isEmpty && !isLink {
                Text(caster.libBusy || !libCurrent ? "Asking \(caster.source)…"
                     : !caster.libError.isEmpty ? caster.libError
                     : query.isEmpty && caster.browsingDLNA ? "No videos or folders on this page" : query.isEmpty ? "Nothing added to this library yet" : "Nothing in this library matches")
                    .foregroundStyle(caster.libError.isEmpty || caster.libBusy || !libCurrent ? Color.secondary : Color.red)
                    .font(.callout)
                Spacer()
            } else if caster.source.isEmpty && caster.videos.isEmpty {
                Text("No videos in ~/Videos, ~/Downloads or ~/Movies").foregroundStyle(.secondary).font(.callout)
                Spacer()
            } else {
                List(matches) { video in
                    VideoRow(video: video, playing: caster.active && video.path == caster.src,
                             play: { caster.play(video) }, add: { caster.add(video) },
                             folder: { caster.play(video, folder: true) },
                             fromStart: { caster.play(video, fromStart: true) })
                }
                .listStyle(.inset)
            }
        }
        .padding(16)
    }

    // MARK: where it plays

    /// The TVs that what's typed can go to: not one over HDMI-CEC, and one that takes no video only for a YouTube link
    private var castable: [TVEntry] { tvs(forYouTube: link == .youtube) }
    private func tvs(forYouTube: Bool) -> [TVEntry] {
        store.tvs.filter { ($0.kind != "cec" && !$0.controlOnly) || (forYouTube && $0.opensYouTube) }
    }
    /// Those to pick from for a broadcast, which plays nothing from a library
    private var severalTVs: [TVEntry] { caster.source.isEmpty && castable.count > 1 ? castable : [] }
    private var castableSpeakers: [SpeakerEntry] { store.speakers.filter(\.canCast) }

    private var notInStep: String {
        Locale.current.language.languageCode?.identifier == "ar"
            ? "أجهزة التلفاز التي تعمل معًا لا تتزامن تمامًا: قد يسبق أحدها الآخر بثانية أو ثانيتين."
            : "TVs that play together aren't in step: one can be a second or two ahead of another."
    }

    private var castToLabel: String {
        let speakers = caster.speakers
        if speakers.count > 1 && Set(speakers) == Set(castableSpeakers.map(\.id)) { return "All speakers" }
        if speakers.isEmpty && !caster.broadcasting { return store.tvs.isEmpty ? "pick a speaker" : "This TV" }
        if speakers.isEmpty && Set(caster.castTo) == Set(castable.map(\.id)) { return "All TVs" }
        return (speakers.isEmpty ? caster.castTo : speakers).map { $0.replacingOccurrences(of: "_", with: " ") }.joined(separator: ", ")
    }

    /// The current TV, several at once (a broadcast), or speakers, which play only the sound
    private var castToMenu: some View {
        Menu {
            if !store.tvs.isEmpty {
                Button("This TV") { caster.castTo = []; caster.castOn = [] }
            }
            if !severalTVs.isEmpty {
                Divider()
                ForEach(severalTVs) { tv in
                    Toggle(tv.title, isOn: Binding(
                        get: { caster.castTo.contains(tv.id) },
                        set: { on in caster.castTo = on ? caster.castTo + [tv.id] : caster.castTo.filter { $0 != tv.id } }))
                }
                Divider()
                Button("All TVs") { caster.castTo = castable.map(\.id) }
            }
            if !castableSpeakers.isEmpty {
                Divider()
                ForEach(castableSpeakers) { speaker in
                    Toggle(speaker.title, isOn: Binding(
                        get: { caster.speakers.contains(speaker.id) },
                        set: { on in caster.castOn = on ? caster.speakers + [speaker.id] : caster.speakers.filter { $0 != speaker.id } }))
                }
                if castableSpeakers.count > 1 {
                    Divider()
                    Button("All speakers") { caster.castOn = castableSpeakers.map(\.id) }
                }
            }
        } label: {
            Label("Play on: \(castToLabel)", systemImage: caster.speakers.isEmpty ? "tv" : "speaker.wave.2")
        }
        .fixedSize()
        .help(castableSpeakers.isEmpty ? "Play on several TVs at once: pick them, or All TVs"
              : "Play on several TVs at once, or only the sound on speakers: pick them")
        .task(id: castable) { caster.castable = castable.map(\.id) }
    }

    // MARK: now playing

    private var playingVideo: Video? {
        caster.videos.first { $0.path == caster.src } ?? caster.libSeen[caster.src]
    }

    /// What the caster says: the state, and why a cast failed or what the TV didn't do
    private var castLine: some View {
        Text(caster.status.line)
            .font(.caption)
            .foregroundStyle(caster.status.failed ? Color.red : Color.secondary)
    }

    private func goesOn(from position: Double) -> some View {
        Text(Caster.goesOn(from: position)).font(.caption).foregroundStyle(.secondary)
    }

    private var nowPlaying: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("NOW PLAYING").font(.caption.bold()).foregroundStyle(.secondary)
            if caster.title.isEmpty {
                Text("Nothing yet. Pick a video or paste a link.")
                    .font(.title3).foregroundStyle(.secondary)
                if caster.status.failed { castLine }
            } else {
                Thumbnail(path: playingVideo?.thumb ?? "", playing: false)
                    .frame(maxWidth: .infinity)
                    .aspectRatio(16 / 9, contentMode: .fit)
                    .clipShape(RoundedRectangle(cornerRadius: 8))
                Text(caster.title).font(.title3.bold()).lineLimit(2)
                if !caster.status.credits.isEmpty { Text(caster.status.credits).lineLimit(2) }
                castLine
                if caster.group.isEmpty, let position = caster.status.goesOnFrom { goesOn(from: position) }
            }
            // Why something asked for here didn't work: a refused file name, a jump
            if !caster.error.isEmpty {
                Text(caster.error).font(.caption).foregroundStyle(Color.red)
            }
            if !caster.group.isEmpty {  // a broadcast: each TV and what it's doing
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(caster.group, id: \.self) { tv in
                        Text(tv.line)
                            .font(.caption).lineLimit(3).help(tv.line)
                            .foregroundStyle(tv.failed ? Color.red : Color.secondary)
                        if let position = tv.goesOnFrom { goesOn(from: position) }
                    }
                }
                if caster.active {
                    Button("Re-sync") { caster.command(["resync"]) }
                        .help("Seek every TV to where the first one playing is")
                }
            }
            CastSeekBar(jump: { caster.command(["seek", String($0)]) })
            if caster.active || !caster.queue.isEmpty {
                HStack(spacing: 14) {
                    Spacer()
                    control("backward.end.fill", "Previous") { caster.command(["prev"]) }
                    control("gobackward.10", "Back 10 seconds") { caster.command(["seek", "-10"]) }
                        .disabled(!caster.canSeek)
                    Button { caster.command(["toggle"]) } label: {
                        Image(systemName: caster.playing ? "pause.circle.fill" : "play.circle.fill")
                            .font(.system(size: 40))
                    }
                    .buttonStyle(.borderless)
                    .help(caster.playing ? "Pause" : "Play")
                    control("goforward.10", "Forward 10 seconds") { caster.command(["seek", "+10"]) }
                        .disabled(!caster.canSeek)
                    control("forward.end.fill", "Next") { caster.command(["next"]) }
                        .disabled(caster.index + 1 >= caster.queue.count)
                    control("stop.fill", "Stop") { caster.command(["stop"]) }
                    Spacer()
                }
                if caster.active && !caster.status.speakers.isEmpty {  // all of them (a TV has the remote for that)
                    HStack(spacing: 14) {
                        Spacer()
                        control("speaker.minus", "Volume down") { caster.command(["vol", "down"]) }
                        control("speaker.plus", "Volume up") { caster.command(["vol", "up"]) }
                        Spacer()
                    }
                }
            }
            Divider()
            HStack {
                Text(caster.queue.isEmpty ? "QUEUE" : "QUEUE · \(caster.queue.count)")
                    .font(.caption.bold()).foregroundStyle(.secondary)
                Spacer()
                if !caster.queue.isEmpty {
                    Button("Clear") { caster.command(["clear"]) }.buttonStyle(.link)
                }
            }
            if caster.queue.isEmpty {
                Text("Queue videos with +, or play a whole folder.")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(Array(caster.queue.enumerated()), id: \.offset) { i, title in
                            HStack(spacing: 8) {
                                Text(i == caster.index ? "▶" : "\(i + 1)")
                                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary).frame(width: 18)
                                Text(title).lineLimit(1)
                                Spacer()
                            }
                            .padding(.vertical, 5).padding(.horizontal, 6)
                            .background(i == caster.index ? Color.primary.opacity(0.08) : .clear,
                                        in: RoundedRectangle(cornerRadius: 5))
                            .contentShape(Rectangle())
                            .onTapGesture { caster.command(["jump", String(i + 1)]) }
                        }
                    }
                }
            }
            Spacer()
        }
        .padding(16)
    }

    private func control(_ symbol: String, _ help: String, action: @escaping () -> Void) -> some View {
        Button(action: action) { Image(systemName: symbol).font(.title3) }
            .buttonStyle(.borderless)
            .help(help)
    }
}

struct VideoRow: View {
    let video: Video
    let playing: Bool
    let play: () -> Void
    let add: () -> Void
    let folder: () -> Void
    let fromStart: () -> Void
    @State private var hover = false

    var body: some View {
        HStack(spacing: 12) {
            Thumbnail(path: video.thumb, playing: playing)
                .frame(width: 96, height: 54)
                .clipShape(RoundedRectangle(cornerRadius: 5))
            VStack(alignment: .leading, spacing: 2) {
                Text(video.title).lineLimit(1).truncationMode(.middle)
                Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer()
            if hover {
                Button(action: play) { Image(systemName: video.container ? "folder" : "play.fill") }
                    .help(video.container ? "Open folder" : video.position > 0 ? "Resume at \(Caster.time(video.position))" : "Play now")
                if !video.container && !video.path.isEmpty {
                    if video.position > 0 {
                        Button(action: fromStart) { Image(systemName: "arrow.counterclockwise") }.help("Play from start")
                    }
                    Button(action: add) { Image(systemName: "plus") }.help("Add to the queue")
                }
                if !video.library || video.episode || video.dlna && !video.path.isEmpty {
                    Button(action: folder) { Image(systemName: "folder") }
                        .help(video.container ? "Play the videos in this folder" : video.library && !video.dlna ? "Play it, then the rest of its season" : "Play it, then the rest of its folder")
                }
            }
        }
        .buttonStyle(.borderless)
        .padding(.vertical, 3)
        .contentShape(Rectangle())
        .onHover { hover = $0 }
        .onTapGesture(count: 2, perform: play)
    }

    private var detail: String {
        var bits = video.library ? [video.folder] + (video.duration > 0 ? [Caster.time(video.duration)] : [])
                                 : [video.folder, Caster.size(video.size)]
        bits.removeAll { $0.isEmpty }
        if video.position > 0 { bits.append("continue at \(Caster.time(video.position))") }
        return bits.joined(separator: " · ")
    }
}

/// Where the cast is in its video, to drag to another place: in the Cast window and in the Remote.
struct CastSeekBar: View {
    @EnvironmentObject var caster: Caster
    let jump: (Int) -> Void

    var body: some View {
        if caster.canSeek && caster.duration > 0 {
            SeekBar(position: caster.position, duration: caster.duration, jump: jump)
        }
    }
}

/// A place in a video, in seconds, to drag to another one.
struct SeekBar: View {
    let position: Double
    let duration: Double
    let jump: (Int) -> Void
    @State private var seeking: Double?

    init(position: Double, duration: Double, jump: @escaping (Int) -> Void) {
        self.position = position
        self.duration = duration
        self.jump = jump
    }

    var body: some View {
        HStack {
            Text(Caster.time(seeking ?? position)).font(.caption.monospacedDigit())
            Slider(value: Binding(get: { seeking ?? position }, set: { seeking = $0 }),
                   in: 0...max(1, duration),
                   onEditingChanged: { editing in
                       if !editing, let to = seeking {
                           jump(Int(to))
                           seeking = nil
                       }
                   })
            Text(Caster.time(duration)).font(.caption.monospacedDigit())
        }
        .foregroundStyle(.secondary)
    }
}

/// A video's picture, or a film glyph until there is one.
struct Thumbnail: View {
    let path: String
    let playing: Bool

    var body: some View {
        ZStack {
            Rectangle().fill(Color.primary.opacity(0.06))
            if let image = path.isEmpty ? nil : NSImage(contentsOfFile: path) {
                Image(nsImage: image).resizable().aspectRatio(contentMode: .fill)
            } else {
                Image(systemName: "film").font(.title2).foregroundStyle(.tertiary)
            }
            if playing {
                Circle().fill(.black.opacity(0.55)).frame(width: 24, height: 24)
                Image(systemName: "play.fill").font(.caption2).foregroundStyle(.white)
            }
        }
        .overlay(RoundedRectangle(cornerRadius: 5).strokeBorder(playing ? Color.accentColor : .clear, lineWidth: 2))
    }
}
