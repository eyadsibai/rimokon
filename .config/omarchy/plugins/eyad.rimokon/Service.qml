import QtQuick
import Quickshell
import Quickshell.Io
import qs.Commons as Commons

// What the widget on the bar knows and does. Omarchy makes one of this however many monitors there are, and the
// widget on each bar shows it (Panel.qml). Everything goes through the `rimokon` command, so it follows the default
// TV and the speaker in the settings (rimokon settings) like the terminal does. The remote and the caster are
// Rimokon's own app (apps/linux), which rimokon remote --window opens.
Item {
  id: root

  property var shell: null          // Omarchy's, which hands itself over
  property var settings: ({})       // the widget's on the bar, which hands them over
  property bool unseen: false       // the screen is locked or the bar is hidden: nothing is asked for

  Commons.Translations { id: strings; directory: Qt.resolvedUrl("i18n") }

  property bool loaded: false
  property var tv: ({})
  // The speaker linked to the TV, from rimokon status's "speaker"
  property var sonos: ({})
  property var screen: ({})
  property var scenes: []
  property var shows: []
  property string lastError: ""
  property string heldError: ""   // the failure holdError says, which its timer may clear
  property string heldWarning: ""   // what holdWarning says: the command did its work, so that's no failure
  readonly property bool warns: lastError !== "" && lastError === heldWarning
  property string actionStatus: ""
  // The `rimokon` command isn't on PATH (the plugin was installed without the program).
  property bool missingCli: false
  // A rimokon from before this widget: its status doesn't say what a TV can do
  property bool tooOld: false
  // The other way round: the settings are still where an older rimokon kept them
  property bool oldFolder: false
  // No device has been set up yet (`rimokon setup` never ran).
  readonly property bool needsSetup: loaded && setup.configured === false
  property var setup: ({})
  // Every TV set up (`rimokon tvs`), for switching between them when there's more than one
  property var tvs: []

  // Optimistic values so controls react immediately; -1 / "" means "follow
  // the last status".
  property int _volume: -1
  property int _muted: -1
  property int _tvPower: -1
  property int _screenActive: -1

  readonly property bool tvReachable: tv.reachable === true
  // A speaker-only home is configured, but has no target for TV commands.
  // A saved standby TV or a reachable explicit host is still a valid target.
  readonly property bool canControlTV: loaded && !missingCli && (target ? tvs.some(function(t) { return t.id === target }) : tvReachable)
  readonly property bool tvOn: _tvPower === -1 ? tv.on === true : _tvPower === 1
  // An LG TV in Screen Off: on, the sound playing, the panel dark. The power switch shows
  // it on, and turns the TV off; the panel's screen row (and a button in the remote)
  // turns the screen back on, as rimokon tv on does.
  readonly property bool tvScreenOff: tvOn && _tvPower === -1 && tv.screen_off === true
  readonly property bool sonosReachable: sonos.reachable === true
  readonly property bool sonosMuted: sonos.muted === true
  // Volume is the speaker's when one is linked, else the TV's own speakers,
  // the same as `rimokon vol`.
  readonly property bool hasSonos: !!sonos.host
  // What to call it: its kind's own name, from the status
  readonly property string speakerBrand: String(sonos.kind_name || "")
  // An AV receiver goes on and off, and counts in dB
  readonly property bool receiver: hasSonos && sonos.power !== undefined
  // A speaker picked, or the only kind of device there is, is pinned just as a TV is.
  readonly property string standaloneSpeaker: pickedSpeaker || (!target && hasSonos ? String(sonos.id || "") : "")
  readonly property bool canControlAudio: standaloneSpeaker !== "" ? loaded && !missingCli && !speakerGone : canControlTV
  readonly property bool volumeReachable: hasSonos ? sonosReachable : tvOn
  readonly property bool muted: _muted >= 0 ? _muted === 1 : (hasSonos ? sonosMuted : tv.muted === true)
  readonly property var _reportedVolume: hasSonos ? sonos.volume : tv.volume
  readonly property int volume: _volume >= 0 ? _volume : (_reportedVolume === undefined || _reportedVolume === null ? 0 : _reportedVolume)
  readonly property bool volumeKnown: _volume >= 0 || _reportedVolume !== undefined && _reportedVolume !== null
  // What the TV can do, as Rimokon says it
  function tvCan(what) { return tv["can_" + what] === true }
  readonly property bool tvCasts: tvCan("cast")
  // A TV over HDMI-CEC reports a level only through an audio system (a soundbar or receiver);
  // without one, the volume can only step up and down, as a receiver's does.
  readonly property bool volumeLevel: hasSonos ? sonos.can_level === true : tvCan("level") || (tv.volume !== undefined && tv.volume !== null)
  // The level as it reads: a receiver says its own, in dB. "" when nobody said one, which isn't 0
  readonly property string volumeText: !volumeReachable ? "" : volumeKnown ? Commons.I18n.formatNumber(volume)
      : sonos.volume_minimum === true ? strings.t("service.volumeMin")
      : typeof sonos.volume_db === "number" ? strings.t("service.volumeDb").arg(Commons.I18n.formatNumber(sonos.volume_db, 1)) : ""
  // Whose volume it is: what is said above the slider is what it moves
  readonly property string outputName: speakerMode ? speakerLabel(pickedSpeaker) : hasSonos ? tvLabel(sonos.id) || speakerBrand : strings.t("service.tvSpeakers")
  readonly property bool screenActive: _screenActive === -1 ? screen.active === true : _screenActive === 1
  readonly property string screenMode: String(screen.mode || "")
  readonly property string screenOutput: String(screen.output || "")
  // "extend" (the TV is an extra monitor with its own workspaces) or "mirror" (it shows this screen)
  readonly property string screenLayout: String(screen.layout || "")
  readonly property bool screenStreaming: screen.streaming === true
  readonly property string screenSummary: !screenActive ? ""
      : screenMode === "headless" ? strings.t("service.screen.virtual")
      : screenLayout === "mirror" ? strings.t(screenStreaming ? "service.screen.mirroring" : "service.screen.mirroringConnecting")
      : strings.t(screenStreaming ? "service.screen.extended" : "service.screen.extendedConnecting")
  // The sleep timer (`rimokon tv off --in 45m`): when the TV turns off, in ms since the epoch,
  // or 0. A clock ticks while somebody looks, so the minutes left stay right between polls.
  property real sleepEnd: 0
  property real now: Date.now()
  readonly property bool sleeping: sleepEnd > now
  readonly property int sleepMinutes: sleeping ? Math.max(1, Math.ceil((sleepEnd - now) / 60000)) : 0
  readonly property string sleepSummary: sleepMinutes > 0
      ? strings.tn("service.sleep", sleepMinutes).arg(Commons.I18n.formatNumber(sleepMinutes)) : ""
  readonly property string sleepClock: sleeping ? clockText(new Date(sleepEnd)) : ""
  function clockText(d) {
    var m = d.getMinutes()
    return Commons.I18n.formatNumber(d.getHours()) + ":" + (m < 10 ? Commons.I18n.formatNumber(0) : "") + Commons.I18n.formatNumber(m)
  }
  // What `rimokon schedule` does next to the TV or speaker the panel controls: "Next: turn off · tomorrow 23:00"
  readonly property var nextSchedule: (speakerMode ? sonos : tv).schedule || null
  readonly property string scheduleSummary: nextSchedule ? scheduleText(nextSchedule, new Date(now)) : ""
  function scheduleText(next, today) {
    var at = new Date(next.at)
    if (isNaN(at)) return ""
    var clock = clockText(at), dayKey = "service.schedule.day." + at.getDay()
    // By the calendar: a day is 23 or 25 hours long when the clocks change
    var days = Math.round((new Date(at.getFullYear(), at.getMonth(), at.getDate()) - new Date(today.getFullYear(), today.getMonth(), today.getDate())) / 86400000)
    var time = days < 1 ? clock : days === 1 ? strings.t("service.schedule.tomorrow").arg(clock)
      : strings.t("service.schedule.onDay").arg(strings.t(dayKey)).arg(clock)
    var known = ["on", "off", "mute", "unmute", "play", "pause", "stop", "vol", "app", "wait-tv", "message"]
    var what = next.scene ? strings.t("service.schedule.scene").arg(next.scene.replace(/_/g, " "))
      : known.indexOf(next.command) < 0 ? String(next.command)
      : strings.t("service.schedule." + next.command)
    if (next.command === "vol") what = what.arg(Commons.I18n.formatNumber(next.level))
    else if (next.command === "app") what = what.arg(next.app)
    return strings.t("service.schedule").arg(what).arg(time)
  }
  Timer {
    interval: root.track && !root.track.paused && root.track.position !== null ? 1000 : 15000
    repeat: true
    running: root.fastPolling && (root.sleepEnd > 0 || !!root.track)
    onTriggered: root.now = Date.now()
  }
  // While the TV is one of this computer's displays, and for a cast when that's wanted (it goes on behind a lock screen)
  readonly property bool staysAwake: screenActive && !(settings && settings.stayAwake === false)
      || !!casting && casting.state === "playing" && !!settings && settings.stayAwakeCasting === true
  readonly property bool anyReachable: tvReachable || sonosReachable || screenActive
  readonly property bool deviceOn: speakerMode ? sonosReachable : tvOn
  // What to call the app on screen: rimokon names it (`rimokon status --json`), the same as on
  // the Mac; a webOS screen that isn't an app (Live TV, Home, ...) comes translated.
  readonly property string appName: tv.app_builtin ? strings.t("service.app." + tv.app_builtin)
      : String(tv.app_name || (tv.app && tv.app !== "?" ? tv.app : ""))
  // What plays, by its title, when the TV says (an Android TV with network debugging)
  // Any app on the TV sets it, and the bar's tooltip reads markup: no angle brackets
  readonly property string nowTitle: tv.playing && tv.playing.title ? String(tv.playing.title).replace(/</g, "‹").replace(/>/g, "›") : ""
  // What this computer casts, and to which TV (rimokon status's "cast")
  property var casting: null
  property real statusAt: 0   // when that was said
  // What plays on what the panel controls, null for nothing known: a cast of this computer's, what an app on the TV
  // says it plays, or the speaker picked. paused is how it is; first and last are a cast's place among its videos.
  readonly property var track: {
    if (!loaded) return null
    if (speakerMode) return canPlayPause ? { from: "speaker", title: "", paused: !canPause, unsure: canPlay && canPause,
      stopped: playback === "STOPPED", position: null, duration: null, several: false } : null
    if (!canControlTV) return null
    if (casting && casting.tv && casting.tv === target) return {
      from: "cast", title: casting.kind === "desktop" ? strings.t("service.computerSound") : casting.artist ? row([titleOf(casting.title), String(casting.artist)]) : titleOf(casting.title), song: !!casting.artist,
      paused: casting.state === "paused", starting: casting.state !== "playing" && casting.state !== "paused", stopOnly: casting.stop_only === true,
      jumpWaits: casting.state === "paused" && casting.jump_waits === true,
      position: casting.live ? null : casting.position, duration: casting.live ? null : casting.duration,
      several: casting.count > 1, first: casting.index <= 0, last: casting.index >= casting.count - 1 }
    if (tvOn && nowTitle) {
      let state = tv.playing.state, ad = state === "ad", at = function(n) { return typeof n === "number" && !ad ? n : null }   // an ad's place isn't the video's
      return { from: "tv", title: String(tv.playing.title), paused: ["playing", "buffering", "ad"].indexOf(state) < 0, loading: state === "buffering", ad: ad,
        position: at(tv.playing.position), duration: at(tv.playing.duration), several: false }
    }
    return null
  }
  // A video is called by its name, without what kind of file it is
  function titleOf(name) { return String(name || "").replace(/\.(mkv|mp4|m4v|mov|avi|webm|m?ts|m2ts|mpe?g|wmv|flv|ogv|mp3|flac|m4a|ogg|opus|wav|jpe?g|png|gif|webp|heic)$/i, "") }
  // Where it is now: on from where the last status had it, unless it's paused
  readonly property int trackAt: {
    if (!track || track.position === null) return -1
    var at = track.position + (track.paused || track.starting || track.loading ? 0 : Math.max(0, now - statusAt) / 1000)
    return Math.floor(track.duration > 0 ? Math.min(at, track.duration) : at)
  }
  function timeText(seconds) {
    var s = Math.max(0, Math.floor(seconds)), two = function(n) { return (n < 10 ? Commons.I18n.formatNumber(0) : "") + Commons.I18n.formatNumber(n) }
    var h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60
    return (h > 0 ? Commons.I18n.formatNumber(h) + ":" + two(m) : Commons.I18n.formatNumber(m)) + ":" + two(s % 60)
  }
  // How it is, and how far along. A TV may take no jump while it's paused: then that's where it goes on from
  readonly property var trackState: !track || track.unsure ? []
      : [strings.t(track.starting ? "service.on.starting" : track.stopped ? "service.on.stopped" : track.paused ? "service.on.paused" : track.loading ? "service.on.loading"
         : track.ad ? "service.on.ad" : "service.on.playing"),
         track.jumpWaits ? strings.t("service.on.jumpWaits").arg(timeText(trackAt))
           : trackAt < 0 ? "" : timeText(trackAt) + (track.duration > 0 ? " / " + timeText(track.duration) : "")]
  // What `rimokon move` can take to another TV: a cast, or an app; not a channel, an input or the TV's own home screen,
  // nor a live stream, such as this computer's sound
  readonly property bool movable: !speakerMode && (castsHere ? !(casting && casting.live) : tvOn && appName !== "" && !tv.app_builtin && !/hdmi|externalinput/i.test(String(tv.app)))
  // The buttons show at once what was pressed; the next status says how it is
  function playPause() {
    var on = track, waits = busy
    if (!on) { if (canControlAudio) flash("󰝛", [strings.t("service.nothingPlays"), deviceLabel]); else notify(summary); return }
    if (on.stopOnly) {   // stopped by this key, the sound would go on out loud from this computer
      actionStatus = strings.t("service.pauseInApp")
      statusClear.restart()
      notify(actionStatus)
      return
    }
    if (on.from === "speaker") speakerPlay(on.paused)
    else run(on.from === "cast" ? ["cast", on.paused ? "resume" : "pause"] : [on.paused ? "play" : "pause"],
             strings.t(on.paused ? "service.play" : "service.pause"), "play", on.from === "cast")
    if (waits) return   // something else still runs, and run() said so
    flash(on.paused ? "media-play" : "media-pause", [titleOf(on.title) || deviceLabel])
    if (on.from === "speaker") return
    now = Date.now()
    if (on.from === "cast") casting = Object.assign({}, casting, { state: on.paused ? "playing" : "paused", position: Math.max(0, trackAt), jump_waits: false })
    else tv = Object.assign({}, tv, { playing: Object.assign({}, tv.playing, { state: on.paused ? "playing" : "paused" }) })
    statusAt = now
  }
  // For a cast that can't be paused
  function stopCast() {
    if (run(["cast", "stop"], strings.t("service.stop"), "play", true)) casting = null
  }
  function playNext() {
    if (track && track.several && !track.last && run(["cast", "next"], strings.t("service.next"), "play", true)) flash("media-next", [deviceLabel])
  }
  // Back to the start once it has gone on for a while, as any player does; before that, the one before
  readonly property bool restarts: !!track && track.several && trackAt > 10
  function playPrevious() {
    if (!track || !track.several || track.first && !restarts) return
    if (run(["cast", restarts ? "restart" : "prev"], strings.t(restarts ? "service.restart" : "service.previous"), "play", true)) flash("media-previous", [deviceLabel])
  }
  readonly property bool busy: actionProcess.running
  // Long enough to be worth a word: what's done at once shows as done
  property bool slow: false
  Timer { interval: 400; running: root.busy; onTriggered: root.slow = true }
  onBusyChanged: if (!busy) slow = false
  readonly property string said: busy && !slow ? "" : actionStatus
  readonly property bool playing: playback === "PLAYING"
  property string runningLabel: ""
  // What the running action is, for showing a spinner in the right place:
  // "power", "screen", "scene", "key", or "" when nothing runs.
  property string actionKind: ""

  readonly property int refreshIntervalSec: {
    var n = parseInt(String(settings && settings.refreshIntervalSec !== undefined ? settings.refreshIntervalSec : 30), 10)
    return isFinite(n) ? Math.max(10, Math.min(600, n)) : 30
  }

  // `rimokon mpris`: TV playback and casting as a desktop media player, so the media keys
  // and Omarchy's player widget control them. It only shows up while something plays
  // on the TV. Off with the "Media keys" setting.
  readonly property bool mediaKeys: !(settings && settings.mediaKeys === false)
  property int mprisFailures: 0
  property bool mprisWaiting: false
  Process {
    id: mprisProcess
    command: ["rimokon", "mpris"]
    running: root.mediaKeys && !root.missingCli && !root.tooOld && !root.mprisWaiting && root.mprisFailures < 6
    stderr: SplitParser { onRead: function(line) { console.log("eyad.rimokon: " + line) } }
    onExited: function(code) {
      if (code !== 0) root.logFailure(command, code, "")
      // 0: another copy already runs it, or it was told to stop. Otherwise try again,
      // waiting longer each time, and give up after 6 failures.
      if (code === 0) return
      root.mprisWaiting = true   // first: the count alone would start it again at once
      root.mprisFailures++
      mprisRetry.interval = Math.min(600, 15 * Math.pow(2, root.mprisFailures)) * 1000
      mprisRetry.restart()
    }
  }
  Timer {
    id: mprisRetry
    onTriggered: root.mprisWaiting = false
  }

  // Several things in one line. In Arabic it's read from the right, also when it begins with a name in Latin letters,
  // and each of them keeps its own order. The Linux app has the same row()
  function row(bits) {
    bits = bits.filter(Boolean)
    return Commons.I18n.rightToLeft ? "\u200f" + bits.map(function(bit) { return "\u2068" + bit + "\u2069" }).join(" · ") : bits.join(" · ")
  }
  // Why the TV can't be controlled, in words: `rimokon status` says which reason it is. While a speaker answers or the
  // TV is this computer's screen, the network is there, so one that doesn't answer is off
  readonly property string tvWhy: strings.t(tv.reason === "unreachable" && (sonosReachable || screenActive) ? "service.off" : "service.why." + tv.reason, strings.t("service.why.other"))
  // How the TV is: On and YouTube, Off, Not paired, ... One just picked wasn't asked yet
  readonly property bool castsHere: !!track && track.from === "cast"
  readonly property var tvState: !loaded || tv.reachable === undefined ? [strings.t("service.checking")]
      : (tv.reason || !tvReachable) && _tvPower === -1 ? [tvWhy]
      : tvScreenOff ? [strings.t("service.screenOff")]
      : !tvOn ? [strings.t(_tvPower === 0 ? "service.off" : "service.standby")]
      : [strings.t("service.on"), castsHere ? strings.t("service.casting") : appName]
  // What's under the name of what the panel controls: what it is, and how
  readonly property var deviceState: {
    if (missingCli) return [strings.t("panel.notInstalled")]
    if (oldFolder) return [strings.t("panel.oldFolder")]
    if (!loaded) return lastError ? [] : [strings.t("service.checking")]
    if (tooOld) return [strings.t("panel.tooOld")]
    if (needsSetup) return [strings.t("panel.noTv")]
    if (!speakerMode) return [String(tv.kind_name || "")].concat(canControlTV ? tvState : [])
    return [speakerBrand].concat(!sonosReachable ? [speakerState]
      : receiver ? [strings.t(sonos.power === "on" ? "service.on" : "service.standby"), sonos.power === "on" ? String(sonos.input || "") : ""]
      : trackState)
  }

  // All of it in one line, for the tooltip
  readonly property string summary: {
    if (missingCli) return strings.t("service.missingCli")
    if (oldFolder) return strings.t("service.oldFolder")
    if (!loaded) return lastError || strings.t("service.checking")
    if (tooOld) return strings.t("service.tooOld")
    if (needsSetup) return strings.t("service.needsSetup")
    var parts = speakerMode ? [speakerLabel(pickedSpeaker)] : canControlTV ? [targetLabel || strings.t("service.tv")].concat(tvState) : []
    if (track && track.title) parts.push(track.title.replace(/</g, "‹").replace(/>/g, "›"))
    if (speakerMode && !sonosReachable) parts.push(speakerState)
    else if (hasSonos && !sonosReachable) parts.push(strings.t("service.speakerNotFound").arg(outputName))
    // Whose volume, and how loud: what the wheel over the icon changes
    else if (volumeReachable && (muted || volumeText)) {
      let level = muted ? strings.t("service.muted") : volumeText
      parts.push(speakerMode ? level : strings.t("service.speakerVolume").arg(outputName).arg(level))
    }
    if (screenActive) parts.push(strings.t("service.screen").arg(screenSummary))
    if (sleeping) parts.push(sleepSummary)
    return row(parts)
  }

  // ---- which TV: the panel controls the TV picked in it, apart from the saved default ----
  // It starts on the default (rimokon status names it) and follows it until a TV is picked.
  // Picking one changes only what the panel controls; Make default (rimokon use) is its own
  // action. Every command names the TV it is for, so one the user started for a TV goes to
  // that TV even if another is picked before it runs.
  property string selected: ""
  readonly property string target: selected || String(tv.id || "")
  readonly property string defaultTv: String((tvs.filter(function(t) { return t.default === true })[0] || {}).id || "")
  readonly property bool canMakeDefault: target !== "" && defaultTv !== "" && target !== defaultTv
  function targetedFor(name, args) { return name ? ["-t", "=" + name].concat(args) : args }
  function targeted(args) { return targetedFor(target, args) }
  // What to call a TV on screen: its name, with spaces for _. Names are [a-z0-9_], so no two
  // TVs read the same. The Linux app's copy is the same.
  function tvLabel(id) { return String(id || "").replace(/_/g, " ") }
  readonly property string targetLabel: tvLabel(target)

  // ---- which speaker: picked here, apart from the terminal's and the TV's own ----
  // "" while this controls a TV. With no TV set up it's the first speaker that status names. It stays
  // on that speaker even once it's out of the settings: no other one gets what was meant for it.
  property var speakers: []
  property string pickedSpeaker: ""
  property bool speakerChosen: false   // by a person: a TV set up later doesn't take its place
  property bool speakerGone: false     // out of the settings
  readonly property bool speakerMode: pickedSpeaker !== ""
  readonly property string playback: String(sonos.playback || "")
  readonly property bool canPlayPause: speakerMode && canControlAudio && sonosReachable && sonos.can_play_pause === true
  // Both buttons while it doesn't say which it is
  readonly property bool canPlay: canPlayPause && playback !== "PLAYING"
  readonly property bool canPause: canPlayPause && playback !== "PAUSED_PLAYBACK" && playback !== "STOPPED"
  readonly property string speakerState: !loaded || sonos.reachable === undefined ? strings.t("service.checking")
      : speakerGone ? strings.t("service.speakerGone")
      : sonosReachable ? strings.t("service.speaker") : strings.t("service.speakerNotAnswering")
  // What to call a speaker: as a TV, with its brand when a TV has the same name
  function speakerLabel(id) {
    var here = speakers.filter(function(s) { return s.id === id })[0] || sonos
    return tvLabel(id) + (here.kind_name && tvs.some(function(t) { return t.id === id }) ? " · " + here.kind_name : "")
  }
  // What there is to pick from: the TVs, then the speakers
  readonly property var devices: {
    var out = tvs.map(function(t) {
      return { type: "tv", id: t.id, label: tvLabel(t.id), about: t.kind + " · " + t.host, current: !speakerMode && t.id === target }
    })
    // A TV given by its address alone has no name, and is still the way back from a speaker
    if (out.length === 0 && tvReachable) out.push({ type: "tv", id: "", label: strings.t("service.tv"), about: "", current: !speakerMode })
    var list = speakers.some(function(s) { return s.id === pickedSpeaker }) || !speakerMode ? speakers : speakers.concat([{ id: pickedSpeaker }])
    return out.concat(list.map(function(s) {
      var here = s.id === pickedSpeaker, gone = here && speakerGone
      return { type: "speaker", id: s.id, label: gone ? strings.t("service.unavailable").arg(speakerLabel(s.id)) : speakerLabel(s.id),
               about: s.host ? s.kind_name + " · " + s.host : "", current: here }
    }))
  }
  // The speaker a status told of. While one is picked, only word of that one counts.
  function takeSpeaker(said, known) {
    var onTv = !!tv.id || tvReachable, was = speakerGone, before = pickedSpeaker
    speakers = known || []
    if (setup.configured === false || !speakerChosen && onTv) pickedSpeaker = ""
    else if (!pickedSpeaker && !onTv) pickedSpeaker = String(said.id || "")
    if (!pickedSpeaker) {
      speakerChosen = false
      speakerGone = false
      sonos = before ? ({}) : said
      if (before) _refreshAgain = true   // the TV may have another speaker: that one's word is asked for at once
      return
    }
    speakerGone = !!known && !known.some(function(s) { return s.id === pickedSpeaker })
    if (!speakerGone && String(said.id || "") === pickedSpeaker) { sonos = said; return }
    sonos = Object.assign({}, sonos, { reachable: false, can_play_pause: false, playback: "" })
    if (was && !speakerGone) _refreshAgain = true   // it's back in the settings: ask for it by name
  }
  // One that's gone isn't asked for: the answer would be an error, with no word of the others
  function askedSpeaker() { return pickedSpeaker && !speakerGone ? ["-s", "=" + pickedSpeaker] : [] }
  function speakerPlay(on) {
    if (on ? canPlay : canPause) run(["-s", "=" + pickedSpeaker, "sonos", on ? "play" : "pause"], strings.t(on ? "service.play" : "service.pause"), "speaker", true)
  }
  // ---- who plays along with it, by the speakers' own word (rimokon speaker group): asked for by a press, and
  // again after each change. The status only says whether there's another one that could ----
  readonly property bool canGroup: speakerMode && canControlAudio && sonosReachable && sonos.can_group === true
  onCanGroupChanged: closeGroup()
  onPickedSpeakerChanged: closeGroup()
  property var group: null   // { speakers: [{ id, with, can_join }], others: [name] }, while it's shown
  readonly property bool groupWaits: groupProcess.running || actionKind === "group"
  function closeGroup() { group = null; groupProcess.wanted = false }
  function toggleGroup() { if (group || groupProcess.wanted) closeGroup(); else if (canGroup) askGroup() }
  function askGroup() {
    groupProcess.wanted = true
    if (groupProcess.running) return   // the answer to an earlier press, let go since
    groupProcess.speaker = pickedSpeaker
    groupProcess.command = ["rimokon", "-s", "=" + pickedSpeaker, "speaker", "group", "--json"]
    groupProcess.running = true
  }
  function playAlong(id, along) {
    if (canGroup && !groupWaits)
      run(["-s", "=" + id, "speaker"].concat(along ? ["join", "=" + pickedSpeaker] : ["leave"]),
          strings.t(along ? "service.action.join" : "service.action.leave").arg(speakerLabel(id)), "group", true)
  }
  function selectTv(id) {
    if (id === target ? !pickedSpeaker : !id) return
    // A level still waiting to be sent goes to the TV it was set for, before it is forgotten
    if (volumeDebounce.running) {
      volumeDebounce.stop()
      runVolume(["vol", String(_volume)], _volumeFor, _volumeSpeakerFor)
    }
    // Nothing known of the old TV may show under the new one's name
    if (id !== target) { tv = ({ id: id }); shows = [] }
    selected = id
    pickedSpeaker = ""
    speakerChosen = false
    speakerGone = false
    _steps = []
    sonos = ({})
    _volume = -1
    _muted = -1
    _tvPower = -1
    sleepEnd = 0
    powerSettle.stop()
    refresh()
  }
  // A speaker on its own. The TV stays the one the TV's shortcuts go to.
  function selectSpeaker(id) {
    if (!id) return
    if (id === pickedSpeaker) { speakerChosen = true; return }
    if (volumeDebounce.running) {
      volumeDebounce.stop()
      runVolume(["vol", String(_volume)], _volumeFor, _volumeSpeakerFor)
    }
    pickedSpeaker = id
    speakerChosen = true
    speakerGone = false
    _steps = []
    // Its host says that there's a speaker, so no level of the TV's shows for it
    sonos = Object.assign({ id: id, host: id }, speakers.filter(function(s) { return s.id === id })[0])
    _volume = -1
    _muted = -1
    refresh()
  }
  function makeDefault() {
    if (!canMakeDefault) return
    run(["use", "=" + target], strings.t("service.action.useTv").arg(tvLabel(target)), "use", true)
  }

  function refresh() {
    if (statusProcess.running) {
      if (statusProcess.forSelected !== selected || statusProcess.forSpeaker !== pickedSpeaker) _refreshAgain = true
      return
    }
    statusProcess.forSelected = selected
    statusProcess.forSpeaker = pickedSpeaker
    statusProcess.command = ["rimokon"].concat(targetedFor(selected, askedSpeaker().concat(["status", "--json"])))
    statusProcess.exited = false
    statusProcess.running = true
  }
  property bool _refreshAgain: false
  // A command that couldn't even start: rimokon is gone, and the next status says so
  function notThere() {
    actionStatus = ""
    actionKind = ""
    _tvPower = -1
    _screenActive = -1
    _volume = -1
    _muted = -1
    _waiting = []
    _steps = []
    refresh()
  }

  // Somebody looks at the icon: what it says is asked for again when it's older than this, so the wheel starts from
  // the level there is
  function lookedAt() {
    now = Date.now()
    if (!missingCli && now - statusAt > 5000) refresh()
  }

  // Said in the widget's own words: what rimokon wrote may name what nobody else should see
  function statusFailure(code, why) {
    if (code === 2) {
      loaded = false
      tooOld = false
    }
    oldFolder = code === 2 && /\brimokon settings move\b/.test(String(why || ""))
    lastError = oldFolder ? "" : strings.t(code === 2 ? "service.settingsWrong" : "service.statusFailed")
  }

  function applyStatus(text) {
    var parsed
    try { parsed = JSON.parse(text) } catch (e) {
      lastError = strings.t("service.statusUnreadable")
      log("ERROR", "rimokon status --json: an answer that isn't JSON (" + e + ")")
      return
    }
    tv = parsed.tv || {}
    setup = parsed.setup || {}
    tvs = parsed.tvs || []
    takeSpeaker(parsed.speaker || {}, parsed.speakers)
    screen = parsed.screen || {}
    scenes = parsed.scenes || []
    shows = parsed.shows || []
    casting = parsed.cast || null
    tooOld = tv.can_cast === undefined
    oldFolder = false
    now = Date.now()
    statusAt = now
    // sleep_at is the deadline itself; sleep_in was sampled before the TV answered
    var at = tv.sleep_at ? Date.parse(tv.sleep_at) : NaN
    sleepEnd = !isNaN(at) ? at : typeof tv.sleep_in === "number" ? now + tv.sleep_in * 1000 : 0
    loaded = true
    if (_volume >= 0 && !volumeProcess.running && !volumeDebounce.running) _volume = -1
    if (_muted >= 0 && !volumeProcess.running) _muted = -1
    if (_tvPower !== -1 && (tv.on === true) === (_tvPower === 1)) _tvPower = -1
    if (_screenActive !== -1 && (screen.active === true) === (_screenActive === 1)) _screenActive = -1
    // An action's failure stays said for a while (holdError): the status doesn't clear it
    if (!actionProcess.running && !volumeProcess.running && !errorHold.running) lastError = ""
    // Nothing answered: ask less and less often (see the poll timer), from home or not.
    missedPolls = anyReachable ? 0 : Math.min(missedPolls + 1, 5)
  }

  // Long-running actions (power, scenes, playback): one at a time. Returns whether it
  // started, so a caller shows its result early only for an action that's really running.
  function run(args, label, kind, untargeted) {
    let forTv = !untargeted || kind === "use"   // and not for a receiver, which has its own power
    if (forTv && !canControlTV && ["power", "screen", "app", "key", "sleep", "use"].indexOf(kind) >= 0) { notify(summary); return false }
    if (actionProcess.running) {
      actionStatus = strings.t("service.stillRunning").arg(runningLabel)
      statusClear.restart()
      flash("󰔟", [actionStatus])
      return false
    }
    runningLabel = label || args.join(" ")
    actionKind = kind || ""
    actionStatus = strings.t("service.running").arg(runningLabel)
    if (kind !== "play" && kind !== "speaker") flash("󰔂", [actionStatus, untargeted ? "" : targetLabel])   // what plays is said by who asks
    lastError = ""
    errorHold.stop()
    // Play and Pause are presses of a key, on the TV or a speaker. What the caster does may take longer than a press may wait
    actionProcess.environment = pressedAt(kind === "speaker" || kind === "play" && !untargeted ? Date.now() : undefined)
    actionProcess.command = ["rimokon"].concat(untargeted ? args : targeted(args))
    actionProcess.began = false
    actionProcess.running = true
    return true
  }

  // The optimistic state below is set only once run() has started the action: while
  // another one runs, run() turns this one away, and nothing would ever undo it.
  function setTvPower(on) {
    if (!run(["tv", on ? "on" : "off"], strings.t(on ? "service.action.tvOn" : "service.action.tvOff"), "power")) return
    _tvPower = on ? 1 : 0
    if (!on) sleepEnd = 0   // rimokon tv off cancels the sleep timer
    powerSettle.restart()
  }
  function toggleTvPower() { setTvPower(!tvOn) }
  function setScreen(on) {
    if (!run(["screen", on ? "on" : "off"], strings.t(on ? "service.action.screenOn" : "service.action.screenOff"), "screen")) return
    _screenActive = on ? 1 : 0
    screenSettle.restart()
  }
  function toggleScreen() { setScreen(!screenActive) }
  // Start in, or switch a running stream to, "extend" or "mirror"
  function setScreenLayout(layout) {
    if (!run(["screen", layout], strings.t(layout === "mirror" ? "service.action.mirror" : "service.action.extend"), "screen")) return
    _screenActive = 1
    screenSettle.restart()
  }
  function toggleHeadless() {
    // Decide before _screenActive changes: screenActive follows it at once.
    var on = !screenActive
    if (!run(["headless", on ? "on" : "off"], strings.t(on ? "service.action.headlessOn" : "service.action.headlessOff"), "screen")) return
    _screenActive = on ? 1 : 0
    screenSettle.restart()
  }
  // ---- move what's on this TV to another one (rimokon move); this one goes on until the other plays ----
  readonly property var moveTargets: canControlTV && !speakerMode && target !== "" && (tvOn || tv.on !== false) ? tvs.filter(function(t) { return t.id !== target }) : []
  property string moveSaid: ""        // while one runs, and how it went for a while: too long for one line
  property bool moveFailed: false
  property string movesCast: ""       // where a cast is moving to: our own words say that it plays there
  function moveTo(id) {
    if (!moveTargets.some(function(t) { return t.id === id })) return
    if (!run(["move", "=" + id], strings.t("service.action.move").arg(tvLabel(id)), "move")) return
    moveClear.stop()
    moveFailed = false
    movesCast = castsHere ? tvLabel(id) : ""
    moveSaid = strings.t("service.moving").arg(targetLabel)
  }
  function moveEnded(code, said, warned) {
    var lines = String(said || "").trim().split("\n")
    moveFailed = code !== 0
    moveSaid = !moveFailed && movesCast !== "" ? strings.t("service.moved").arg(movesCast)
      : lines[lines.length - 1].replace(/^rimokon: /, "") || (moveFailed ? strings.t("service.failed").arg(runningLabel) : "")
    if (warned) moveSaid += "\n" + warned
    moveClear.restart()
  }
  Timer { id: moveClear; interval: 20000; onTriggered: root.moveSaid = "" }

  function openShow(name) {
    if (tv.id && canControlTV && !speakerMode)
      run(targetedFor(tv.id, ["show", name]), tvLabel(name), "show", true)
  }
  function runScene(name) { run([name], strings.t("service.action.scene").arg(name.replace(/_/g, " ")), "scene") }
  // An AV receiver goes on and off by itself
  function setReceiverPower(on) {
    if (speakerMode && receiver && canControlAudio)
      run(["-s", "=" + pickedSpeaker, "speaker", "power", on ? "on" : "off"], strings.t(on ? "service.action.receiverOn" : "service.action.receiverOff").arg(speakerLabel(pickedSpeaker)), "power", true)
  }
  // Screen Off: the picture back, the sound as it was (rimokon tv screen on, LG)
  function screenOnTv() { run(["tv", "screen", "on"], strings.t("service.action.tvScreenOn"), "power") }
  function cancelSleep() {
    if (run(["tv", "off", "--cancel"], strings.t("service.action.cancelSleep"), "sleep")) sleepEnd = 0
  }
  // For a command that's run for a press made then: once that's too late, the command does nothing and says so
  function pressedAt(made) { return made === undefined ? ({}) : ({ RIMOKON_PRESS: (Date.now() - made) + "x1" }) }

  // Volume/mute have their own process so they work while a scene runs.
  // Each goes to the TV it was set for, even when another is picked before it's sent.
  function setVolume(v) {
    if (!canControlAudio) return
    _volume = Math.max(0, Math.min(100, Math.round(v)))
    _volumeFor = target
    _volumeSpeakerFor = standaloneSpeaker
    volumeDebounce.restart()
  }
  property string _volumeFor: ""
  property string _volumeSpeakerFor: ""
  // going: one of many, from a wheel or a key held down
  function nudgeVolume(delta, going) {
    if (!canControlAudio) { notify(summary); return }
    // From a level nobody said, 0 would be the start: a step then
    if (volumeLevel && volumeKnown) { setVolume(volume + delta); flash(deviceIcon, [volumeText, deviceLabel]); return }
    flash(delta > 0 ? "󰝝" : "󰝞", [deviceLabel])
    // No level to set (HDMI-CEC, a Roku or a receiver): a step for every press, one at a time. A wheel's don't wait
    // for each other: they'd go on after it stopped
    if (volumeProcess.running) { if (!going) _steps.push({ up: delta > 0, at: Date.now(), turn: _turn++ }) }
    else pressVolume(["vol", delta > 0 ? "up" : "down"], Date.now())
  }
  // The next of what was asked for while a command was on its way, in that order. A step that has waited over
  // a second is dropped, and that's said: late, they'd all go on long after it. False: there's none.
  function nextStep(failed) {
    if (!canControlAudio) _steps = []
    let late = 0
    while (late < _steps.length && Date.now() - _steps[late].at > 1000) late++
    let step = _steps[late], other = _waiting[0]
    if (step && other && other.turn < step.turn) step = undefined
    _steps = _steps.slice(step ? late + 1 : late)
    if (step) pressVolume(["vol", step.up ? "up" : "down"], step.at)
    else if (other) {
      _waiting = _waiting.slice(1)
      runVolume(other.args, other.target, other.speaker, other.made)
    }
    if (late > 0 && !failed) holdError(dropped(hasSonos))
    return step !== undefined || other !== undefined
  }
  property int _turn: 0       // the next one's place in that order: two may come in one moment
  property var _steps: []     // { up, at, turn }, when there's no level to set; another TV gets none of them
  property var _waiting: []   // { args, target, speaker, made, turn }: levels, mute and unmute
  function toggleMute() {
    if (!canControlAudio) { notify(summary); return }
    // A TV that never says its level (HDMI-CEC, a Roku) doesn't say either whether it's muted. Its own key goes both ways
    if (!muted && !hasSonos && !volumeLevel && tv.can_level === false) {
      pressVolume(["tv", "key", "MUTE"], Date.now())
      flash("volume-muted", [deviceLabel])
      return
    }
    var next = !muted
    _muted = next ? 1 : 0
    pressVolume([next ? "mute" : "unmute"], Date.now())
    if (next) flash("volume-muted", [strings.t("service.muted"), deviceLabel])
    else flash(deviceIcon, [volumeText || strings.t("service.soundOn"), deviceLabel])
  }

  // ---- what a key did, while no panel is open to show it ----
  // On Omarchy's on-screen display, as for the computer's own keys. What was done comes first: a long name is cut at
  // its end. A key that's held down does more than can be shown: the last of it is
  readonly property string deviceIcon: speakerMode || hasSonos ? "󰓃" : "󰔂"
  readonly property string deviceLabel: speakerMode ? speakerLabel(pickedSpeaker) : targetLabel
  function flash(icon, bits) {
    if (panels > 0) return
    flashing.next = ["omarchy-osd", "-i", icon, "-m", row(bits)]
    flashing.go()
  }
  Process {
    id: flashing
    property var next: null
    function go() {
      if (running || !next) return
      command = next
      next = null
      running = true
    }
    onExited: function(code) { if (code !== 0) root.logFailure(command, code, "") }
    onRunningChanged: if (!running) Qt.callLater(go)
  }
  // Why it couldn't takes longer to read, so that's a notification: once, however often the key is pressed. No markup
  // in it: a name may look like some
  property string notified: ""
  Timer { id: notifiedFor; interval: 10000; onTriggered: root.notified = "" }
  function notify(text) {
    if (panels > 0 || text === notified) return
    notified = text
    notifiedFor.restart()
    Quickshell.execDetached(["omarchy-notification-send", "-g", "󰔂", strings.t("panel.title"), text.replace(/</g, "‹").replace(/>/g, "›")])
  }
  // The remote sends the TV's own volume over local IPC. Never use it for
  // another picked TV or for the linked speaker's displayed level and mute.
  function applyTvVolume(name, level, isMuted) {
    if (!canControlTV || !name || name !== target || name !== tv.id ||
        !Number.isInteger(level) || level < 0 || level > 100) return
    tv = Object.assign({}, tv, { volume: level, muted: isMuted })
  }
  function rollbackVolume(args, name, speaker) {
    if (name !== target || speaker !== standaloneSpeaker) return
    if (_waiting.some(function(w) { return sameVolume(w, { args: args, target: name, speaker: speaker }) })) return
    if (args[0] !== "vol") _muted = -1
    else if (!volumeDebounce.running || _volumeFor !== name || _volumeSpeakerFor !== speaker) _volume = -1
  }
  // Whether both are a level, or both mute or unmute, for one TV or speaker: then only the later one counts. Each press
  // of the TV's own mute key counts
  function sameVolume(a, b) {
    return a.args[0] !== "tv" && b.args[0] !== "tv" && (a.args[0] === "vol") === (b.args[0] === "vol") && a.target === b.target && a.speaker === b.speaker
  }
  // For a press made then, a step or mute. A level is no press: the last one counts, whenever it comes
  function pressVolume(args, made) { runVolume(args, target, standaloneSpeaker, made) }
  function runVolume(args, forTarget, forSpeaker, made) {
    lastError = ""   // the next action clears an earlier one's failure
    errorHold.stop()
    if (volumeProcess.running) {
      let next = { args: args, target: forTarget, speaker: forSpeaker, made: made, turn: _turn++ }
      _waiting = _waiting.filter(function(w) { return !sameVolume(w, next) }).concat([next])
      return
    }
    volumeProcess.forTarget = forTarget
    volumeProcess.forSpeaker = forSpeaker
    volumeProcess.args = args
    volumeProcess.command = ["rimokon"].concat(forSpeaker ? ["-s", "=" + forSpeaker].concat(args) : targetedFor(forTarget, args))
    volumeProcess.environment = pressedAt(made)
    volumeProcess.began = false
    volumeProcess.running = true
  }

  // ---- Rimokon's log (rimokon logs) ----
  // A process the plugin ran failed: the words of its command that are plainly command words
  // (never a file, a link, a search or anything that went on its stdin), its exit code and
  // the last line it said on stderr, as a plugin line in the log. rimokon's own commands log
  // themselves too; this says the bar ran it, and catches what isn't rimokon.
  // Words Rimokon recognizes as commands: only these are named; anything else (a title,
  // a word of a search) is "…"
  readonly property var knownWords: [
    "activity", "picture-mode", "sound-mode",
    "--all", "--audio", "--extend", "--help", "--json", "--library", "--mirror", "--mode",
    "--no-audio", "--pos", "--scale", "--stdin", "--version", "-f", "-h", "-n", "adapters", "adb", "add", "agents", "alert", "app", "apps",
    "audio", "cast", "clear", "close", "daemon", "demo", "devmode", "discover", "doctor", "explain", "extend",
    "fetch", "ff", "find", "firewall", "foreground", "forget", "gridtype", "group", "gui", "headless",
    "help", "host", "input", "install", "jump", "key", "library", "link", "list", "log", "logs",
    "mcp", "menu", "message", "mirror", "moonlight", "move", "mpris", "mqtt", "mute", "next", "notify", "off", "omarchy",
    "on", "open", "pair", "palette", "pause", "peek", "pipe", "play", "playback", "playing", "plex", "present", "prev",
    "quit", "recent", "relative_volume", "remote", "remove", "renew", "restart", "resume",
    "resync", "rew", "scenes", "schedule", "screen", "search", "seek", "set", "setup", "settings", "shot", "show", "shows", "sonos",
    "speaker", "speakers", "status", "stop", "test-screen", "thumbs", "toggle", "tv", "tvs", "type", "unmute", "use",
    "version", "videos", "voice", "vol", "volume", "wait-tv", "watch", "web", "youtube", "ytsearch", "browse"
  ]
  function commandWords(command) {
    var args = command || [], words = [String(args[0] || "").replace(/^.*\//, "")]
    for (let i = 1; i < args.length && words.length < 3; i++) {
      let a = String(args[i])
      if (a === "-t" || a === "-s") { i++; continue }
      if (knownWords.indexOf(a) < 0) { words.push("…"); break }
      words.push(a)
    }
    return words.join(" ")
  }
  function logFailure(command, code, stderr) {
    var lines = String(stderr || "").trim().split("\n")
    log("WARN", commandWords(command) + ": exit " + code + (lines[lines.length - 1] ? ": " + lines[lines.length - 1] : ""))
  }
  // A line in the log, through `rimokon log` (the message on its stdin, never its arguments;
  // rimokon redacts it). The same line again within a minute isn't sent: it's counted, and the
  // count goes in once a different line comes.
  property string lastLogged: ""
  property real lastLoggedAt: 0
  property int logRepeats: 0
  function log(level, message) {
    var text = String(message).slice(0, 1000), key = level + " " + text, now = Date.now()
    if (key === lastLogged && now - lastLoggedAt < 60000) { logRepeats++; return }
    if (logRepeats > 0) {
      sendLog(lastLogged.split(" ")[0], "the last line was repeated " + logRepeats + " more times")
      logRepeats = 0
    }
    lastLogged = key
    lastLoggedAt = now
    sendLog(level, text)
  }
  // At most two `rimokon log`s run at once, and each gets 5 s: a log that blocks or fails over
  // and over can't pile up processes while the polling goes on. Lines that come while both are
  // busy are counted, and the count goes in with the next line that gets through.
  property int logJobs: 0
  property int logDropped: 0
  function sendLog(level, text) {
    if (logJobs >= 2) { logDropped++; return }
    if (logDropped > 0) {
      text = "(" + logDropped + " earlier lines weren't logged: the log was busy) " + text
      logDropped = 0
    }
    var job = logJob.createObject(root, { level: level, input: text })
    if (!job) return
    logJobs++
    job.running = true
  }
  Component {
    id: logJob
    Process {
      id: job
      property string level: "INFO"
      property string input: ""
      property bool began: false
      property bool done: false
      function finish() {
        if (done) return
        done = true
        root.logJobs = Math.max(0, root.logJobs - 1)
        destroy()
      }
      command: ["rimokon", "log", "plugin", level, "--stdin"]
      stdinEnabled: true
      onStarted: { began = true; write(input.replace(/[\r\n]+/g, " ") + "\n"); stdinEnabled = false }
      onExited: finish()   // never logged itself: a log that can't be written stays quiet
      onRunningChanged: if (!running && !began) finish()
      property Timer deadline: Timer {
        interval: 5000
        running: true
        onTriggered: { job.running = false; job.finish() }
      }
    }
  }

  // Polls in a row where neither the TV, the speaker nor the screen answered (at most 5).
  property int missedPolls: 0
  // Every refreshIntervalSec while something answers; while nothing does (the TV is
  // unplugged, or this laptop is away from home), twice as long after each miss, up
  // to 5 minutes. Opening the panel polls every 5s (the remote app polls on its own).
  // Behind a lock screen or with the bar away, nothing is asked.
  readonly property int pollIntervalSec: fastPolling ? 5
      : Math.min(Math.max(refreshIntervalSec, 300), refreshIntervalSec * Math.pow(2, missedPolls))

  Timer {
    interval: root.pollIntervalSec * 1000
    repeat: true
    running: !root.missingCli && (!root.unseen || root.fastPolling)
    triggeredOnStart: true
    onTriggered: root.refresh()
  }

  Timer {
    id: volumeDebounce
    interval: 150
    onTriggered: root.runVolume(["vol", String(root._volume)], root._volumeFor, root._volumeSpeakerFor)
  }

  // The TV takes a while to wake or sleep; stop pretending after 45s.
  Timer {
    id: powerSettle
    interval: 45000
    onTriggered: { root._tvPower = -1; root.refresh() }
  }
  Timer {
    id: screenSettle
    interval: 45000
    onTriggered: { root._screenActive = -1; root.refresh() }
  }

  Timer { id: statusClear; interval: 3000; onTriggered: root.actionStatus = "" }
  Timer { id: delayedRefresh; interval: 1500; onTriggered: root.refresh() }

  // What a command said last, without who says it: that's plain here
  function lastLine(text) { return String(text || "").trim().split("\n").pop().replace(/^rimokon: /, "") }
  // Why an action failed (an app that didn't open), said until the next action or for 8 s, and
  // longer when it takes longer to read: the status that follows it doesn't clear it (#303)
  function holdError(text) {
    text = lastLine(text)
    lastError = heldError = text
    errorHold.restart()
    notify(text)
  }
  // What a saved show printed, without what it waited for: that's over once it's open (youtube.WithoutWaits)
  function withoutWaits(text) { return String(text || "").split("\n").filter(function(it) { return !/: turning it on$|, pick an account$/.test(it) }).join("\n").trim() }

  // What a command that did its work warns of (an app is open, but without its startup volume), a
  // line for each. It's said where a failure is, and as long
  function warnings(text) { return (String(text || "").match(/: warning: .+/g) || []).map(function(it) { return it.slice(11) }).join("\n") }
  function holdWarning(text) {
    if (text === "") return
    lastError = heldError = heldWarning = text
    errorHold.restart()
    notify(text)
  }
  // What's said of a press that was dropped. Of a speaker's, nothing about a TV: there may be none
  function dropped(speaker) { return speaker ? strings.t("service.speakerNoAnswer").arg(outputName) : strings.t("service.keyLate") }
  // Why a press failed, as its command says it
  function reason(why, speaker) { return /not sent, the TV is taking too long$/.test(why) ? dropped(speaker) : why }
  Timer { id: errorHold; interval: Math.max(8000, 70 * root.lastError.length); onTriggered: if (!actionProcess.running && root.lastError === root.heldError) root.lastError = "" }

  Process {
    id: statusProcess
    property bool exited: false
    property string forSelected: ""   // the pick it asked about: a reply for an earlier one is dropped
    property string forSpeaker: ""
    command: ["rimokon", "status", "--json"]
    stdout: StdioCollector { id: statusOut; waitForEnd: true }
    stderr: StdioCollector { id: statusErr; waitForEnd: true }
    onRunningChanged: {
      if (running) return
      root.asked = false
      // A command that isn't on PATH never starts, so it never emits onExited.
      if (!exited) Qt.callLater(function() {
        if (!statusProcess.exited) root.missingCli = true
      })
    }
    onExited: function(code) {
      if (code !== 0) root.logFailure(command, code, "")
      exited = true
      root.missingCli = false
      if (forSelected !== root.selected || forSpeaker !== root.pickedSpeaker) {
        root._refreshAgain = false
        Qt.callLater(root.refresh)
        return
      }
      if (code === 0) root.applyStatus(statusOut.text)
      else if (code === 2 && root.selected !== "" && /^rimokon: no TV called /m.test(String(statusErr.text || ""))) {
        // The TV picked is no longer set up (rimokon forget): back to the default. Exit 2 is
        // also settings rimokon can't read; the pick stays through that, and it is said.
        root.loaded = false
        root.tv = ({})
        root.sonos = ({})
        root.selected = ""
        root._steps = []
        Qt.callLater(root.refresh)
        return
      }
      else if (code === 2 && root.pickedSpeaker !== "" && !root.speakerGone && /^rimokon: no speaker called /m.test(String(statusErr.text || ""))) {
        // The speaker picked is no longer set up: it stays picked, with nothing to press
        root.takeSpeaker({}, root.speakers.filter(function(s) { return s.id !== root.pickedSpeaker }))
        Qt.callLater(root.refresh)
        return
      }
      else root.statusFailure(code, statusErr.text)
      if (root._refreshAgain) { root._refreshAgain = false; Qt.callLater(root.refresh) }
    }
  }

  // Somebody asks for it: how everything is, and whether the program is there by now. What they see says so meanwhile.
  property bool asked: false
  function recheck() {
    asked = true
    refresh()
  }

  // ---- the panel: Omarchy opens the one on the screen in use, and closes it ----
  property int panels: 0   // how many are open: one, or for a moment two
  readonly property bool fastPolling: panels > 0
  function panelOpened(opened) {
    panels = Math.max(0, panels + (opened ? 1 : -1))
    if (!opened) {
      if (panels === 0) {
        closeGroup()   // by the next time others may play along
        openProblem = ""
      }
      return
    }
    refresh()
    checkWindows()
    checkWidget()
  }
  function open() { if (shell) shell.summon("eyad.rimokon", "") }
  function close() { if (shell) shell.hide("eyad.rimokon") }

  // ---- installing, setting up and pairing, each in a terminal ----
  function inTerminal(command) {
    root.close()
    Quickshell.execDetached(["omarchy-launch-floating-terminal-with-presentation", command])
  }
  // The widget added before Rimokon itself, or Rimokon older than it: Install Rimokon or Update Rimokon runs this in a
  // terminal. Omarchy is Arch, so the AUR package (rimokon-bin) with yay or paru; elsewhere Nix or Homebrew when there, else
  // the install guide. One that's from Nix already is upgraded there: Nix doesn't install what's there again.
  // Fixed text: nothing from outside goes into it.
  readonly property string installCommand: "case \"$(readlink -f \"$(command -v rimokon)\")\" in /nix/store/*) nix profile upgrade rimokon;;"
    + " *) if command -v pacman >/dev/null; then"
    + " if command -v yay >/dev/null; then yay -S --needed rimokon-bin;"
    + " elif command -v paru >/dev/null; then paru -S --needed rimokon-bin;"
    + " else echo 'Install rimokon-bin from the AUR: https://aur.archlinux.org/packages/rimokon-bin'; false; fi;"
    + " elif command -v nix >/dev/null; then nix profile install github:eyadsibai/rimokon;"
    + " elif command -v brew >/dev/null; then brew install eyadsibai/tap/rimokon;"
    + " else echo 'See https://github.com/eyadsibai/rimokon#install'; false; fi;; esac"
  function runInstall() {
    inTerminal(root.installCommand)
    installDone.fastTries = 30
    // Only while rimokon is missing: restart() would start the timer even when it's there
    if (root.missingCli) installDone.restart()
    else watchTerminal()
  }
  // While rimokon is missing, look for it on the PATH: every 20 s for 10 minutes after Install
  // Rimokon, else every 2 minutes (installed some other way, or a slow install). A side process
  // looks, so the panel stays on Install Rimokon until it's there.
  Timer {
    id: installDone
    property int fastTries: 0
    interval: fastTries > 0 ? 20000 : 120000
    repeat: true
    running: root.missingCli && !root.unseen
    onTriggered: {
      if (fastTries > 0) fastTries--
      if (!installProbe.running) installProbe.running = true
    }
  }
  Process {
    id: installProbe
    command: ["sh", "-c", "command -v rimokon >/dev/null"]
    onExited: function(code) { if (code === 0 && root.missingCli) root.recheck() }   // 1 is "not yet": an answer, not a failure
  }
  // These need a terminal: setup lists what it finds and asks which one, and pairing says what to do at the TV
  function runSetup() { inTerminal("rimokon setup"); watchTerminal() }
  function runPair() { if (target) { inTerminal("rimokon -t =" + target + " pair"); watchTerminal() } }
  function runMove() { inTerminal("rimokon settings move"); watchTerminal() }

  // ---- a newer widget ----
  // A computer's updates bring a new Rimokon, but not the widget that goes with it. Rimokon knows which one that is, and
  // is asked when the panel opens, four times a day at most. Renewing it starts Omarchy's shell anew, and this with it.
  property bool widgetOld: false
  property double widgetAsked: 0
  function checkWidget() {
    if (missingCli || tooOld || widgetCheck.running || Date.now() - widgetAsked < 21600000) return
    widgetAsked = Date.now()
    widgetCheck.running = true
  }
  Process {
    id: widgetCheck
    command: ["rimokon", "omarchy", "status", "widget"]
    stdout: StdioCollector { id: widgetSays; waitForEnd: true }
    stderr: StdioCollector { id: widgetErr; waitForEnd: true }
    onExited: function(code) {
      root.widgetOld = code === 1 && widgetSays.text !== ""   // a failure says nothing there
      if (code !== 0 && !root.widgetOld) root.logFailure(command, code, widgetErr.text)
    }
  }
  function renewWidget() { inTerminal("rimokon omarchy install widget") }
  // Look how it went once the terminal has had time to finish, for up to 5 minutes.
  function watchTerminal() { terminalDone.tries = 0; terminalDone.restart() }
  Timer {
    id: terminalDone
    property int tries: 0
    interval: 20000; repeat: true
    onTriggered: { root.refresh(); if (root.needs === "" || ++tries >= 15) stop() }
  }

  // ---- the windows ----
  // The remote and the caster: Rimokon's app, which rimokon opens (or shows, when it's running).
  // First a check that the app and Quickshell are there; without them, a line in the panel says
  // what to do.
  property string windowProblem: ""     // "", or what stops the windows opening
  property string openProblem: ""       // and why one didn't come up although it could, while the panel shows it
  // Which rimokon said yes last: its real path and mtime (a Nix store path changes with each
  // update, where every mtime is 1). Only a yes is kept, so a no is asked again each time.
  property string windowStamp: ""
  // A request made while the check is pending waits for its answer
  property string requestedWindow: ""
  property bool requestedToggle: false
  property bool checkingWindows: false
  property bool openingWindow: false
  // Fixed text; $1 is the last stamp. Exit 10: the same rimokon, the yes stands.
  readonly property string windowCheckScript: "r=$(command -v rimokon) || exit 0;"
    + " t=$(stat -Lc %Y \"$r\" 2>/dev/null || stat -Lf %m \"$r\" 2>/dev/null) || t=;"
    + " t=\"$(readlink -f \"$r\" 2>/dev/null || echo \"$r\") $t\";"
    + " echo \"stamp $t\"; [ \"$t\" = \"$1\" ] && exit 10;"
    + " exec rimokon remote --window --check"
  function checkWindows() {
    if (root.missingCli || checkingWindows || windowCheck.running) return
    checkingWindows = true
    windowCheck.began = false
    windowCheck.running = true
  }
  function problemFor(code, err) {
    if (code === 0) return ""
    if (code === 5) return strings.t("panel.reinstall")
    if (code === 4) return strings.t("panel.needsQuickshell")
    return root.lastLine(err) || strings.t("panel.windowFailed")
  }
  Process {
    id: windowCheck
    property bool began: false
    onStarted: began = true
    onRunningChanged: if (!running && !began && root.checkingWindows) {
      root.checkingWindows = false
      root.windowStamp = ""
      root.windowProblem = strings.t("panel.windowFailed")
      root.openCheckedWindow()
    }
    // While something's wrong, no stamp: asked afresh (Quickshell installed, Rimokon updated)
    command: ["sh", "-c", root.windowCheckScript, "sh", root.windowProblem ? "" : root.windowStamp]
    stdout: StdioCollector { id: windowCheckOut; waitForEnd: true }
    stderr: StdioCollector { id: windowCheckErr; waitForEnd: true }
    onExited: function(code) {
      root.checkingWindows = false
      if (code !== 10) {
        if (code !== 0) root.logFailure(["rimokon", "remote", "--window", "--check"], code, windowCheckErr.text)
        let m = /^stamp (.*)$/m.exec(windowCheckOut.text)
        root.windowStamp = code === 0 && m ? m[1] : ""
        root.windowProblem = root.problemFor(code, windowCheckErr.text)
      }
      root.openCheckedWindow()
    }
  }
  // Opening: when it fails (Rimokon or Quickshell changed since the check), the panel comes
  // back and says why, rather than nothing happening
  Process {
    id: windowOpen
    property bool began: false
    onStarted: began = true
    onRunningChanged: if (!running && !began && root.openingWindow) {
      root.openingWindow = false
      root.windowStamp = ""
      root.openProblem = strings.t("panel.windowFailed")
      root.open()
    }
    stderr: StdioCollector { id: windowOpenErr; waitForEnd: true }
    onExited: function(code) {
      root.openingWindow = false
      if (code === 0) return
      root.logFailure(command, code, windowOpenErr.text)
      root.openProblem = root.problemFor(code, windowOpenErr.text)
      root.windowStamp = ""
      root.open()
    }
  }
  function canOpen(window) { return window === "remote" && root.speakerMode ? root.canControlAudio : root.canControlTV && (window === "remote" || root.tvCasts) }
  function openWindow(window, toggle) {
    if (!root.canOpen(window) || root.openingWindow || windowOpen.running) return
    root.requestedWindow = window
    root.requestedToggle = toggle
    root.checkWindows()
  }
  function openCheckedWindow() {
    let window = root.requestedWindow, toggle = root.requestedToggle
    root.requestedWindow = ""
    if (!window) return
    if (root.windowProblem || !root.windowStamp || !root.canOpen(window)) { root.open(); return }
    root.close()
    root.openingWindow = true
    windowOpen.began = false
    // The window opens on what the panel controls, and asks before moving one that runs
    let words = [window, "--window"].concat(toggle ? ["--toggle"] : [])
    windowOpen.command = ["rimokon"].concat(window === "remote" && root.speakerMode ? ["-s", "=" + root.pickedSpeaker].concat(words) : root.targeted(words))
    windowOpen.running = true
  }
  function openCaster() { openWindow("cast", false) }
  function openRemote() { openWindow("remote", false) }
  function toggleRemote() { openWindow("remote", true) }
  // Enter in the panel: whatever is needed first, else the remote.
  readonly property string needs: missingCli ? "install" : tooOld ? "update" : oldFolder ? "rename" : needsSetup ? "setup" : loaded && !speakerMode && tv.paired === false ? "pair" : ""
  function primaryAction() {
    if (root.needs === "install" || root.needs === "update") root.runInstall()
    else if (root.needs === "rename") root.runMove()
    else if (root.needs === "setup") root.runSetup()
    else if (root.needs === "pair") root.runPair()
    else root.openRemote()
  }

  // ---- what other programs and key bindings ask: omarchy-shell eyad.rimokon togglePower ----
  Commons.ShellIpc {
    target: "eyad.rimokon"
    function open(): void { root.open() }
    function close(): void { root.close() }
    function show(): void { root.open() }
    function hide(): void { root.close() }
    function toggle(): void { if (root.shell) root.shell.toggle("eyad.rimokon", "") }
    function remote(): void { root.toggleRemote() }
    function caster(): void { root.openCaster() }
    function refresh(): string { root.refresh(); return "ok" }
    function status(): string { return root.summary }
    function setup(): void { root.runSetup() }
    function install(): void { root.runInstall() }
    function scene(name: string): string { root.runScene(name); return "ok" }
    function tvVolume(name: string, level: int, muted: bool): void { root.applyTvVolume(name, level, muted) }
    function volumeUp(): void { root.nudgeVolume(5) }
    function volumeDown(): void { root.nudgeVolume(-5) }
    function toggleMute(): void { root.toggleMute() }
    function playPause(): void { root.playPause() }
    function next(): void { root.playNext() }
    function previous(): void { root.playPrevious() }
    function togglePower(): void { root.toggleTvPower() }
    function toggleScreen(): void { root.toggleScreen() }
    function toggleHeadless(): void { root.toggleHeadless() }
    function mirrorScreen(): void { root.setScreenLayout("mirror") }
    function extendScreen(): void { root.setScreenLayout("extend") }
  }

  Process {
    id: actionProcess
    property bool began: false
    onStarted: began = true
    onRunningChanged: if (!running && !began) root.notThere()
    stdout: StdioCollector { id: actionOut; waitForEnd: true }
    stderr: StdioCollector { id: actionErr; waitForEnd: true }
    onExited: function(code) {
      if (code !== 0) root.logFailure(command, code, actionErr.text)
      let warned = code === 0 ? root.warnings(actionErr.text) : ""
      if (root.actionKind === "move") {
        root.moveEnded(code, code === 0 ? actionOut.text : actionErr.text, warned)
        root.actionStatus = ""
      } else if (code === 0) {
        root.holdWarning(warned)
        root.actionStatus = root.actionKind === "show" ? root.withoutWaits(actionOut.text) : ""
        if (root.actionStatus) statusClear.restart()
      } else {
        root.holdError(root.reason(root.lastLine(actionErr.text), root.actionKind === "speaker") || strings.t("service.failed").arg(root.runningLabel))
        root.actionStatus = ""
        root._tvPower = -1
        root._screenActive = -1
      }
      if (root.actionKind === "group" && root.group) root.askGroup()   // part of it may be done, though it failed
      root.actionKind = ""
      delayedRefresh.restart()
    }
  }

  Process {
    id: groupProcess
    property string speaker: ""
    property bool wanted: false   // false once the list is closed: a late answer isn't shown
    stdout: StdioCollector { id: groupOut; waitForEnd: true }
    stderr: StdioCollector { id: groupErr; waitForEnd: true }
    onExited: function(code) {
      if (code !== 0) root.logFailure(command, code, "")
      if (!wanted) return
      if (speaker !== root.pickedSpeaker) { Qt.callLater(root.askGroup); return }
      let said = null
      try { said = JSON.parse(groupOut.text) } catch (e) {}
      let there = code === 0 && said && Array.isArray(said.speakers) ? said.speakers.filter(function(s) { return s && s.can_join === true }) : []
      let others = said && Array.isArray(said.others) ? said.others : []
      if (there.length || others.length) { root.group = { speakers: there, others: others }; return }
      root.closeGroup()
      root.holdError(code !== 0 && String(groupErr.text || "").trim().split("\n").pop() || strings.t("service.nobodyAlong"))
    }
  }

  Process {
    id: volumeProcess
    property bool began: false
    onStarted: began = true
    onRunningChanged: if (!running && !began) root.notThere()
    property string forTarget: ""
    property string forSpeaker: ""
    property var args: []
    stderr: StdioCollector { id: volumeErr; waitForEnd: true }
    onExited: function(code) {
      if (code !== 0) root.logFailure(command, code, volumeErr.text)
      if (code !== 0) {
        root.holdError(root.reason(root.lastLine(volumeErr.text), root.hasSonos) || (root.hasSonos ? strings.t("service.speakerNoAnswer").arg(root.outputName) : strings.t("service.tvNoAnswer")))
        root.rollbackVolume(volumeProcess.args, volumeProcess.forTarget, volumeProcess.forSpeaker)
      }
      if (!root.nextStep(code !== 0)) delayedRefresh.restart()
    }
  }
}
