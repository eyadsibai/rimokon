import SwiftUI

/// A speaker and a TV may have the same name. Their picker tags keep them distinct.
struct DevicePicker: View {
    @EnvironmentObject var store: Store
    private let confirmSwitch: Bool
    @State private var pendingSelection = ""
    @State private var showingConfirmation = false

    init(confirmSwitch: Bool = false) {
        self.confirmSwitch = confirmSwitch
    }

    var body: some View {
        let unavailable = store.speakerMode && !store.speakers.contains(where: { $0.id == store.selectedSpeakerID })
        if store.speakers.count + (store.currentTV == nil ? 0 : 1) + (unavailable ? 1 : 0) > 1 {
            Picker("Device", selection: Binding(get: { store.deviceSelection }, set: choose)) {
                if let tv = store.currentTV {
                    Label(tv.title, systemImage: "tv").tag("tv:" + tv.id)
                }
                if unavailable, let id = store.selectedSpeakerID {
                    Text("\(store.speakerTitle) · unavailable").tag("speaker:" + id)
                }
                ForEach(store.speakers) { speaker in
                    Label(speaker.label, systemImage: "speaker.wave.2")
                        .tag("speaker:" + speaker.id)
                }
            }
            .alert("Switch remote?", isPresented: $showingConfirmation) {
                Button("Switch") { store.selectDevice(pendingSelection) }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("Control \(pendingTitle) instead?")
            }
        }
    }

    private var pendingTitle: String {
        store.speakers.first(where: { "speaker:" + $0.id == pendingSelection })?.title
            ?? store.currentTV?.title ?? "TV"
    }

    private func choose(_ selection: String) {
        guard selection != store.deviceSelection else { return }
        if confirmSwitch {
            pendingSelection = selection
            showingConfirmation = true
        } else {
            store.selectDevice(selection)
        }
    }
}

/// Independent output controls, shared by the menu-bar panel and Remote.
struct SpeakerControls: View {
    @EnvironmentObject var store: Store

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 12) {
                Image(systemName: "speaker.wave.2.fill")
                    .font(.system(size: 26))
                    .foregroundStyle(store.volumeReachable ? Color.accentColor : .secondary)
                VStack(alignment: .leading, spacing: 2) {
                    Text(store.speakerTitle).font(.headline)
                    Text(store.speakerStatusLine)
                        .font(.caption)
                        .foregroundStyle(store.busy.isEmpty && store.failing ? Color.red : Color.secondary)
                }
                Spacer()
            }
            HStack(spacing: 10) {
                Button { store.toggleMute() } label: {
                    Image(systemName: store.muted ? "speaker.slash.fill" : "speaker.wave.2.fill")
                        .frame(width: 20)
                }
                .buttonStyle(.borderless)
                .help(store.muted ? "Unmute \(store.speakerTitle)" : "Mute \(store.speakerTitle)")
                if store.stepVolumeOnly {
                    Button { store.nudgeVolume(-1) } label: { Image(systemName: "speaker.minus") }
                        .accessibilityLabel("Volume down")
                    Button { store.nudgeVolume(1) } label: { Image(systemName: "speaker.plus") }
                        .accessibilityLabel("Volume up")
                    ReceiverLevel()
                } else {
                    Slider(value: Binding(get: { store.volume }, set: { store.setVolume($0) }), in: 0...100)
                        .opacity(store.muted ? 0.5 : 1)
                        .help("Volume of \(store.speakerTitle)")
                    Text(store.volumeText)
                        .font(.caption.monospacedDigit())
                        .frame(width: 26, alignment: .trailing)
                }
            }
            .disabled(!store.volumeReachable)
            if store.speakerOutput?.canPlayPause == true || store.canGroup {
                HStack {
                    if store.speakerOutput?.canPlayPause == true {
                        Button { store.playSpeaker("play") } label: {
                            Label("Play", systemImage: "play.fill").frame(maxWidth: .infinity)
                        }
                        Button { store.playSpeaker("pause") } label: {
                            Label("Pause", systemImage: "pause.fill").frame(maxWidth: .infinity)
                        }
                    }
                    if store.canGroup {
                        Toggle(isOn: Binding(get: { store.group != nil }, set: { _ in store.toggleGroup() })) {
                            Label("Group", systemImage: "hifispeaker.2").frame(maxWidth: .infinity)
                        }
                        .toggleStyle(.button)
                    }
                }
                .disabled(store.speakerOutput?.reachable != true || !store.busy.isEmpty)
            }
            if let group = store.group { SpeakerGroupList(group: group) }
        }
    }
}

/// Who plays along with the speaker: a press has one join or leave.
private struct SpeakerGroupList: View {
    @EnvironmentObject var store: Store
    let group: SpeakerGroup

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Play along with \(store.speakerTitle)").font(.caption).foregroundStyle(.secondary)
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 100), spacing: 6)], spacing: 6) {
                ForEach(group.mates) { mate in
                    Toggle(isOn: Binding(get: { mate.with }, set: { store.playAlong(mate.id, $0) })) {
                        Label(mate.title, systemImage: mate.with ? "checkmark" : "plus").lineLimit(1).frame(maxWidth: .infinity)
                    }
                    .toggleStyle(.button)
                }
            }
            if group.anyone, let id = store.selectedSpeakerID {
                Button { store.playAlong(id, false) } label: {
                    Label("Take \(store.speakerTitle) out of the group", systemImage: "minus").frame(maxWidth: .infinity)
                }
            }
            if !group.others.isEmpty {
                Text("Also playing along: " + group.others.joined(separator: ", ")).font(.caption).foregroundStyle(.secondary)
            }
        }
        .disabled(store.groupWaits || !store.busy.isEmpty)
    }
}

/// What a speaker without a level to set says of it, beside the buttons that step it: "-34.5 dB".
struct ReceiverLevel: View {
    @EnvironmentObject var store: Store

    var body: some View {
        if store.speakerMode || store.hasSonos {
            Text(store.volumeText)
                .font(.caption.monospacedDigit())
                .frame(maxWidth: .infinity, alignment: .trailing)
        }
    }
}
