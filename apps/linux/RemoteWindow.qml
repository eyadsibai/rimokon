import QtQuick
import QtQuick.Layouts
import Quickshell
import qs.Rimokon

// The living-room remote: TV power, speaker volume, scenes, then two tabs. Remote
// is a touchpad for the TV's pointer, remote buttons, a text box that types
// into the TV's keyboard, and a playbar while YouTube plays. Cast is what's
// being cast and the video library.
//
// A window of Rimokon's remote app (shell.qml): move it by dragging its header (or with
// Super+drag on Hyprland); Esc, or the desktop's close, closes it.
//
// It holds one `rimokon tv pipe` connection open while shown, so pointer moves
// don't start a process each (RemotePipe). What's been typed on the TV is RemoteTyping's, and
// YouTube's searches RemoteYouTube's. What's shown is in RemoteHeader, TvMenu, RemoteTab (with
// RemotePad, RemoteResults, RemoteDpad, RemotePlaybar and RemotePills), RemoteCastTab, RemoteCast
// (in both tabs) and RemoteHelp. The window itself keeps its size, the keys, and which of these is shown.
FloatingWindow {
  id: win
  title: strings.t("remote.windowTitle")
  color: background
  implicitWidth: 460
  implicitHeight: speakerMode ? speakerHeight : tvHeight
  minimumSize: Qt.size(400, speakerMode ? speakerHeight : tvLeast)

  required property var svc       // the app's Service: TV and speaker state, casting

  readonly property Translations strings: Translations { directory: Qt.resolvedUrl("i18n") }
  signal closeRequested()
  signal openCasterRequested()

  // Super+W (or any close by the compositor) hides the window; let the app unload it.
  onVisibleChanged: if (!visible) { endHold(); padOn = false; youtube.closeYouTube(); closeRequested() }

  // ---- its height ----
  // A TV's controls fill 780, or what a low screen has beside a desktop's bar and a little room round
  // the window. A speaker's few get a window that fits them, also when the picker moves between the
  // two. Quickshell takes implicitHeight only until the window shows; after that its limits size it
  // (Hyprland goes by a floating window's limits, not by a size it asks for). A height that wasn't
  // asked for here is a tile's, or the user's: it stays, with the controls in the middle.
  readonly property int screenHeight: screen ? screen.height : 0   // in points; the first screen's until the window shows
  readonly property int tvHeight: Math.max(tvLeast, Math.min(tvMost, screenHeight - 66))
  readonly property int tvLeast: 680
  readonly property int tvMost: 780
  // Keep room for the touchpad and three rows of shortcuts in a short window.
  readonly property int remoteGap: Style.space(!speakerMode && height < tvMost ? 4 : 10)
  readonly property int noLimit: 16777215
  // What a speaker's controls need: the most of it since the remote went to one, so a speaker that
  // stops answering, say, doesn't move the window. The question, who plays along and the keys come and go
  property int speakerNeeds: 0
  readonly property int promptNeeds: switchPrompt.visible ? Math.ceil(switchPrompt.implicitHeight + card.spacing) : 0
  readonly property int groupNeeds: group.visible ? Math.ceil(group.implicitHeight + card.spacing) : 0
  // The next to nothing that growth() gives a space is no point of its own
  readonly property int cardNeeds: Math.ceil(card.implicitHeight + 2 * card.anchors.margins - 0.01) - promptNeeds - groupNeeds
  readonly property int keysNeed: helpShown ? Math.ceil(help.needs) : 0
  readonly property int speakerHeight: Math.max(Math.max(speakerNeeds, cardNeeds) + promptNeeds + groupNeeds, keysNeed)
  readonly property bool speakerSaid: svc.speakerSaid
  property var asked: []        // the heights that are ours
  property bool sizeDue: true   // to be done after the next frame, when the controls have their places
  // Frames until the limits go again: the first may have been under way before they were set, and
  // takes them to no desktop; the next one does
  property int loosen: 0
  onSpeakerHeightChanged: sizeLater()
  onSpeakerSaidChanged: sizeLater()
  onTvHeightChanged: sizeLater()
  onHeightChanged: if (isOurs()) sizeLater()
  // The picker's lines are known once it's laid out: until the window shows, it takes that height too
  onImplicitHeightChanged: if (!scope.Window.window || !scope.Window.window.visible) asked = [tvHeight, implicitHeight]
  // At a scale like 1.5 a desktop rounds: a point more or less is what was asked for
  function near(one, other) { return Math.abs(one - other) <= 1 }
  function isOurs() { return asked.some(function(one) { return near(one, height) }) }
  function sizeLater() { sizeDue = true; if (scope.Window.window) scope.Window.window.update() }
  // Which of two spaces in a column grows first. Qt before 6.5 has no word for that. It goes by the height that each
  // would like to have: one that would like next to nothing gets next to nothing until the other is full
  function growth(space, factor) {
    if (space.Layout.verticalStretchFactor !== undefined) space.Layout.verticalStretchFactor = factor
    else if (factor === 0) space.Layout.preferredHeight = 0.001
  }
  function limit(least, most) {
    if (least > maximumSize.height) maximumSize = Qt.size(noLimit, most)
    minimumSize = Qt.size(400, least)
    maximumSize = Qt.size(noLimit, most)
  }
  function fitHeight() {
    if (speakerMode && !speakerSaid) return   // there's more to show once it has said what it can do
    speakerNeeds = speakerMode ? Math.max(speakerNeeds, cardNeeds) : 0
    let wanted = speakerMode ? speakerHeight : tvHeight
    if (!isOurs()) {
      loosen = 0
      limit(Math.min(speakerMode ? wanted : tvLeast, height), noLimit)
    } else if (speakerMode || !near(height, wanted)) {
      asked = [tvHeight, wanted]
      loosen = speakerMode ? 0 : 2
      limit(wanted, wanted)
    } else if (loosen === 0) limit(tvLeast, noLimit)
  }
  Connections {
    target: scope.Window.window
    enabled: win.sizeDue || win.loosen > 0
    function onFrameSwapped() {
      if (win.sizeDue) { win.sizeDue = false; win.fitHeight() }
      else if (--win.loosen === 0) win.limit(win.tvLeast, win.noLimit)
      if (win.loosen > 0) scope.Window.window.update()
    }
  }

  readonly property color foreground: Style.foreground
  readonly property color background: Style.background
  readonly property color accent: Style.accent
  // A switch to another TV is being asked about here (the tests read it)
  readonly property bool promptShown: switchPrompt.visible
  readonly property color urgent: Style.urgent
  readonly property color dim: Style.quietFor(foreground, 1.55)
  readonly property color faint: Qt.rgba(foreground.r, foreground.g, foreground.b, 0.12)
  readonly property string fontFamily: Style.font.family

  property string tab: "remote"   // "remote" or "cast"
  property bool helpShown: false  // the ? overlay: every key, and the touchpad
  onTabChanged: { endHold(); helpShown = false }
  onHelpShownChanged: endHold()

  // A speaker on its own: its level and playback, and none of the TV's controls. Nothing here
  // goes to the TV then: no key, no pipe, no wake.
  readonly property bool speakerMode: svc.speakerMode
  readonly property bool onTv: svc.canControlTV && !speakerMode
  onSpeakerModeChanged: { if (speakerMode) { tab = "remote"; padOn = false; leaveTextBox() } sizeLater() }

  // A TV controlled over HDMI-CEC, through the cable: power, volume and its keys, but no
  // pointer, typing, apps, screenshots or casting, so those are hidden. One that's away from
  // home (can_link) takes no cast from here either, but does the rest as at home.
  readonly property bool away: svc.tv.can_link === true
  readonly property bool keysOnly: !svc.tvCasts && !svc.tvTypes && !away
  // One that takes no cast has only the first tab; it may still type (a Roku), and its touchpad may
  // move its focus (a Fire TV)
  readonly property bool remoteOnly: !svc.tvCasts
  readonly property bool focusPad: remoteOnly && !keysOnly && padMovesFocus
  onRemoteOnlyChanged: if (remoteOnly) { tab = "remote"; padOn = false }
  readonly property var keysOnlyHidden: ["remote.help.type", "remote.help.touchpad", "remote.help.speed", "remote.help.toCast"]
  // Only an LG TV's YouTube app takes a search to show on the TV itself (Shift+Enter in the
  // type box, which its hint line says)
  readonly property bool searchesOnTv: svc.tvSearchesYouTube
  readonly property var helpKeys: speakerMode ? speakerKeys : tab !== "remote" ? castKeys
      : away || focusPad ? remoteKeys.filter(function(k) { return k[1] !== "remote.help.toCast" })
      : remoteOnly ? remoteKeys.filter(function(k) { return keysOnlyHidden.indexOf(k[1]) < 0 || k[1] === "remote.help.type" && !keysOnly }) : remoteKeys

  // [key cap, what it does] for the ? overlay
  readonly property var remoteKeys: [
    ["← ↑ ↓ →", "remote.help.arrows"], ["⏎", "remote.help.ok"], ["⌫", "remote.help.back"],
    ["h", "remote.help.home"], ["Space", "remote.help.playPause"], ["/  t", "remote.help.type"],
    ["c", "remote.help.touchpad"], ["[  ]", "remote.help.speed"], ["+  −", "remote.help.volume"],
    ["m", "remote.help.mute"], ["p", "remote.help.power"], ["Tab", "remote.help.toCast"],
    ["Esc", "remote.help.close"]
  ].concat(pipe.connected && pipe.tvInfo ? [["i", "remote.key.info"]] : []).concat(pipe.listens ? [["v", "remote.help.voice"]] : [])
  readonly property var speakerKeys: (svc.canPlayPause ? [["Space", "remote.help.playPause"]] : [])
    .concat([["+  −", "remote.help.volume"], ["m", "remote.help.mute"], ["Esc", "remote.help.close"]])
  readonly property var castKeys: [
    ["/  t", "remote.help.search"], ["⏎", "remote.help.castFirst"], ["+  −", "remote.help.volume"],
    ["m", "remote.help.mute"], ["p", "remote.help.power"], ["Tab", "remote.help.toRemote"],
    ["Esc", "remote.help.close"]
  ]

  // The boxes and the pad, which the keys and a switch to another TV reach
  property alias typeBox: remoteTab.box
  property alias pad: remoteTab.pad
  property alias videoSearch: castTab.search
  readonly property RemotePipe pipe: RemotePipe { remote: win }
  readonly property RemoteTyping typing: RemoteTyping { remote: win; child: pipe; box: typeBox }
  readonly property RemoteYouTube youtube: RemoteYouTube { remote: win }
  // With the touchpad on (c), plain mouse movement over it moves the TV's
  // pointer; no button needs holding. Off, it moves only while dragging.
  property bool padOn: false
  onPadOnChanged: pad.primed = false
  readonly property bool padMovesFocus: pipe.padKind === "dpad"

  // Pointer moves are summed and flushed every 30 ms. Slow drags move the
  // pointer about 1:1 for small targets; fast flicks cross the screen. The
  // speed ([ and ]) scales both; the app keeps it between openings.
  property real pendingX: 0
  property real pendingY: 0
  readonly property var speeds: [0.6, 1, 1.5, 2.2, 3]
  property real speed: 1
  function stepSpeed(dir) {
    var i = speeds.indexOf(speed)
    if (i < 0) i = 1
    speed = speeds[Math.max(0, Math.min(speeds.length - 1, i + dir))]
  }
  function pointerGain(pxPerMs) { return speed * (0.9 + 2.4 * Math.min(pxPerMs, 1.5)) }

  // A pasted link plays on the TV instead of being typed into it or searched for, from
  // either box: a YouTube video in the TV's YouTube app, any other link cast (yt-dlp).
  readonly property string typed: typeBox.text.trim()
  readonly property string typedLink: linkKind(typed)
  readonly property bool typedIsLink: typedLink !== ""
  readonly property bool typedIsYouTube: typedLink === "youtube" || typedLink === "youtubeNoVideo"
  readonly property string castQuery: videoSearch.text.trim()
  readonly property string castLink: linkKind(castQuery)
  // What a box holds: "" (not a link), "web", "youtube" or "youtubeNoVideo" (Service.linkKind)
  function linkKind(text) { return svc.linkKind(text) }
  // The TV's YouTube app, where it has one: a TV that only takes casting gets the link cast
  readonly property bool hasYouTubeApp: svc.tvYouTube
  function linkHint(kind, text) {
    return kind === "youtubeNoVideo" ? I18n.marked("󰗃", svc.youTubeNoVideoMessage(text))
         : kind === "youtube" && hasYouTubeApp ? I18n.marked("󰗃", strings.t("remote.link.youtube"))
         : I18n.marked("󰌹", strings.t("remote.link.other"))
  }

  function run(args) { if (onTv) Quickshell.execDetached(args) }
  // Runs a shell script that is beside this file
  function runScript(name, args) {
    run(["sh", decodeURIComponent(String(Qt.resolvedUrl(name)).replace(/^file:\/\//, ""))].concat(args))
  }
  function takeShot() { runScript("shot.sh", [strings.t("remote.shot"), svc.target ? "=" + svc.target : ""]) }
  function playLink(add) {
    if (!typedIsLink) return
    playLinkText(typed, add)
    typing.fieldCleared()
    typeBox.text = ""
  }
  // The cast search's box: a link pasted there plays too, rather than matching no video
  function playCastLink(add) {
    if (castLink === "") return
    playLinkText(castQuery, add)
    videoSearch.text = ""
  }
  function playLinkText(link, add) {
    var kind = linkKind(link)
    if (kind === "youtubeNoVideo") {
      youtube.sayFailed(svc.youTubeNoVideoMessage(link))
    } else if (kind === "youtube" && !add && hasYouTubeApp) {
      youtube.startYouTube(link, strings.t("remote.yt.startingLink"))
    } else if (kind !== "") {
      svc.castInput([add ? "add" : "play"], [link])
    }
  }

  // Focusing the scope alone would hand focus straight back to a text box,
  // its remembered focus child.
  function leaveTextBox() {
    typeBox.focus = false
    videoSearch.focus = false
    scope.forceActiveFocus()
  }
  // Key names stay in their physical keyboard order in right-to-left tooltips.
  function shortcutTip(label, shortcut) {
    return label + " \u2066(" + shortcut + ")\u2069"
  }
  function toggleHelp() {
    leaveTextBox()
    typing.backspaceDeletes = false
    helpShown = !helpShown
  }
  // Videos matching the cast search, newest first. Every word must appear in the name or folder.
  readonly property var videoMatches: {
    if (castLink !== "") return []   // a link: it plays (the row under the box)
    var words = videoSearch.text.toLowerCase().split(/\s+/).filter(function(w) { return w !== "" })
    var out = []
    var all = svc.videos || []
    for (let i = 0; i < all.length && out.length < 40; i++) {
      let v = all[i]
      let hay = (String(v.name) + " " + String(v.folder)).toLowerCase()
      if (words.every(function(w) { return hay.indexOf(w) >= 0 })) out.push(v)
    }
    return out
  }

  readonly property string volumeGlyph: svc.muted ? "󰝟" : !svc.volumeKnown ? "󰕾" : (svc.volume < 34 ? "󰕿" : (svc.volume < 67 ? "󰖀" : "󰕾"))

  function send(line) { endHold(); talk = ""; write(line) }
  function write(line) {
    // While it rebinds to another TV nothing is sent: not to the old one, nor to the new
    // one before its pipe says it is ready
    if (svc.canControlTV && pipe.running && !pipe.rebinding) pipe.write(line + "\n")
  }
  // With a speaker, the keys that mean something for one; Space plays or pauses it. False: done here
  function speakerKey(event) {
    if (event.key === Qt.Key_Space) { if (svc.canPlay) svc.speakerPlay(true); else svc.speakerPlay(false); return false }
    return event.key === Qt.Key_Escape || event.text !== "" && "?m+=-".indexOf(event.text) >= 0
  }
  function key(name) { light(name); send("key " + name) }

  // A TV without a level to set (HDMI-CEC, Roku) takes the volume as keys, from the keyboard as from the buttons below.
  // A command of its own would wait for an HDMI-CEC adapter, which this connection keeps for seconds after each key.
  // With a speaker for its sound the volume is the speaker's, whether that has a level or not.
  readonly property bool volumeKeys: !svc.hasSonos && !svc.volumeLevel && pipe.running && !pipe.rebinding
  function stepVolume(up, going) {
    if (!volumeKeys) svc.nudgeVolume(up ? 5 : -5, going)
    else if (!going) press(up ? "VOLUMEUP" : "VOLUMEDOWN", "volume")
  }
  function toggleMute() { if (volumeKeys) key("MUTE"); else svc.toggleMute() }

  // Holding a key, as the Mac's Remote does (#189). Where the TV takes a long press of it (holdKeys,
  // as the pipe says), it's held down on the TV, and let go here; let go sooner, it was a tap. Any
  // other key goes as it's pressed, and an arrow or a volume key again and again while it's held:
  // single presses, each within the volume limits. Whatever else happens ends it (endHold).
  readonly property var repeatKeys: ["UP", "DOWN", "LEFT", "RIGHT", "VOLUMEUP", "VOLUMEDOWN"]
  property var pressing: null   // { name, by: the button or the keyboard's key, longPress, held: on the TV, since, last }
  function press(name, by) {
    endHold()
    light(name)
    let longPress = pipe.connected && pipe.holdKeys.indexOf(name) >= 0, talks = name === "VOICE"
    talk = talks && longPress ? "waiting" : ""
    if (talks && longPress) write("hold VOICE")
    else if (!longPress && !talks) write("key " + name)
    if (!pipe.connected || !longPress && repeatKeys.indexOf(name) < 0) return
    pressing = { name: name, by: by, longPress: longPress, held: talks, since: Date.now(), last: Date.now() }
    holdTimer.interval = 400
    holdTimer.restart()
  }
  function letGo(by) {
    let p = pressing
    if (!p || p.by !== by) return
    let tap = p.longPress && !p.held && Date.now() - p.since < 1000
    endHold()
    if (tap) write("key " + p.name)
  }
  function endHold() {
    let p = pressing
    if (!p) return
    pressing = null
    holdTimer.stop()
    if (p.held && pipe.running) pipe.write("release " + p.name + "\n")
    if (talk === "waiting" || talk === "listening") talk = ""
  }
  Timer {
    id: holdTimer
    repeat: true
    onTriggered: {
      let p = win.pressing, now = Date.now()
      // 30 seconds at most. And this window stood still for over a second: maybe it was let go meanwhile
      if (!p || !win.svc.canControlTV || now - p.since >= 30000 || !p.held && now - p.last > 1000) {
        let listened = win.talk === "listening"
        win.endHold()
        if (listened) win.talk = "over"
        return
      }
      p.last = now
      interval = 150
      if (!p.longPress) win.write("key " + p.name)
      else if (!p.held) { p.held = true; win.write("hold " + p.name) }
    }
  }

  // Talking to the TV while the microphone's key or v is held (#188). That's held from the start, as what's said
  // at once counts too. How it goes: "waiting" for the TV, "listening", and then for a while why it's over, if the
  // key wasn't let go: "over", "tapped" (too short for a word) or "failed" (talkError). "" is no talk.
  property string talk: ""
  property string talkError: ""
  readonly property string talkText: talk === "" ? "" : talk === "failed" ? strings.t("remote.talk.failed").arg(talkError) : strings.t("remote.talk." + talk)
  onTalkChanged: {
    talkOff.stop()
    if (talk === "over" || talk === "tapped" || talk === "failed") { talkOff.interval = talk === "failed" ? 8000 : 5000; talkOff.start() }
  }
  Timer { id: talkOff; onTriggered: win.talk = "" }
  function hearTalk(how, why) {
    let down = pressing !== null && pressing.name === "VOICE"
    if (down ? how === "tapped" : how === "listening" || how === "over") return   // that was the press before
    if (how === "over" && talk === "failed") return
    talkError = why
    talk = how
  }

  // The on-screen key lights up for a moment when its keyboard key is pressed
  property string lit: ""
  function light(name) { lit = name; litOff.restart() }
  Timer { id: litOff; interval: 160; onTriggered: win.lit = "" }

  // One play/pause button. Only YouTube says whether it's playing (`playing`
  // below), and then this follows it. For other apps it remembers the last one
  // sent; if it guesses wrong, a second press fixes it.
  property bool paused: false
  function playPause() { key(paused ? "PLAY" : "PAUSE"); light("PLAYPAUSE"); paused = !paused }

  // What the TV's YouTube app is playing, from the pipe, or null: { title,
  // channel, state, position, duration }, the last two in seconds. The TV
  // doesn't say this for its apps; YouTube's own service does, so the playbar
  // is YouTube's alone.
  property var playing: null
  readonly property string playState: playing ? playing.state : ""
  readonly property int playPosition: playing ? playing.position || 0 : 0
  readonly property int playDuration: playing ? playing.duration : 0
  property int seekPreview: -1    // where the playbar is being dragged to
  function hearPlaying(now) {
    // On a change only: the line that comes each second would otherwise
    // undo a press of play/pause until the TV has caught up with it
    if (now && now.state !== playState) paused = now.state === "paused"
    playing = now
  }
  function seekTo(secs) {
    seekPreview = -1
    if (!playing) return
    // Put the bar there now; the pipe's next line says where the TV really is
    playing = Object.assign({}, playing, { position: secs })
    send("seek " + secs)
  }

  Component.onCompleted: {
    // From here on fitHeight sets these, not what the controls need at any moment
    asked = [tvHeight, implicitHeight]
    minimumSize = Qt.size(400, minimumSize.height)
    svc.refreshVideos()
    if (held) pipe.waitForAnswer()
    else svc.refreshApps(true)   // picks up a changed apps list in config.toml
    Qt.callLater(function() { scope.forceActiveFocus() })
  }

  // Opened by a request for another TV that isn't answered yet (shell.qml): nothing runs for
  // the TV the app is on. Accepted, the pipe starts on the new TV; declined, on this one; no
  // wake either way.
  property bool held: false
  onHeldChanged: if (!held) svc.refreshApps(true)
  Connections {
    target: win.svc
    function onRetargeted() { win.rebind() }
  }
  // The app moved to another TV (a switch accepted): let go of whatever was held or half-typed
  // for the old one, and have the pipe start over on the new one.
  function rebind() {
    endHold()
    talk = ""
    pendingX = 0
    pendingY = 0
    // Nothing held carries over: pointer mode ends, and a press on the pad when the TV
    // changed isn't a click on the new one when it's let go
    padOn = false
    pad.primed = false
    pad.travelled = 1000
    lit = ""
    typing.changeTv()
    playing = null
    paused = false
    seekPreview = -1
    pipe.startOver()
  }

  Timer {
    id: moveFlush
    interval: 30
    repeat: true
    running: win.pendingX !== 0 || win.pendingY !== 0
    onTriggered: {
      var dx = Math.round(win.pendingX), dy = Math.round(win.pendingY)
      if (dx !== 0 || dy !== 0) win.send("move " + dx + " " + dy)
      win.pendingX -= dx
      win.pendingY -= dy
    }
  }

  // ---- the card ----
  Rectangle {
    anchors.fill: parent
    color: win.background

    FocusScope {
      id: scope
      anchors.fill: parent
      focus: true

      readonly property bool windowActive: Window.active
      onWindowActiveChanged: if (!windowActive) win.endHold()

      // Keys while no text box has focus act like the remote.
      Keys.onPressed: function(event) { keyDown(event) }
      Keys.onReleased: function(event) {
        if (event.isAutoRepeat) return
        win.letGo(event.key)
        win.letGo("volume")   // any key's release: + comes up as = once Shift is let go
      }
      // The keyboard's own repeats would come too fast for a TV, and power, mute or play would flip
      // back and forth: only the volume, letters deleted and the list of results follow them
      function repeats(event) {
        return "+=-".indexOf(event.text || " ") >= 0 || event.key === Qt.Key_Backspace && typing.backspaceDeletes && typeBox.text !== ""
          || (event.key === Qt.Key_Up || event.key === Qt.Key_Down) && youtube.ytShown && youtube.ytResults.length > 0
      }
      function keyDown(event) {
        if (event.isAutoRepeat && !repeats(event)) { event.accepted = true; return }
        if (!event.isAutoRepeat) win.endHold()
        var k = event.key
        if (k === Qt.Key_Backspace && typing.backspaceDeletes && typeBox.text !== "") {
          typeBox.text = typeBox.text.slice(0, -1)
          event.accepted = true
          return
        }
        typing.backspaceDeletes = false
        if (win.speakerMode && !win.speakerKey(event)) { event.accepted = true; return }
        if (event.text === "?") { win.toggleHelp(); event.accepted = true; return }
        if (win.helpShown && k === Qt.Key_Escape) { win.helpShown = false; event.accepted = true; return }
        // Any other key closes the help and does what it does, so / or t never type behind it
        if (win.helpShown) win.helpShown = false
        if (k === Qt.Key_Tab) { if (!win.remoteOnly) win.tab = win.tab === "remote" ? "cast" : "remote"; event.accepted = true; return }
        if (k === Qt.Key_Escape) {
          if (youtube.ytShown) youtube.closeYouTube()
          else if (win.padOn) win.padOn = false
          else win.closeRequested()
          event.accepted = true
          return
        }
        if (event.text === "p") { pipe.togglePower(); event.accepted = true; return }
        if (event.text === "m") { win.toggleMute(); event.accepted = true; return }
        if (event.text === "+" || event.text === "=") { win.stepVolume(true, event.isAutoRepeat); event.accepted = true; return }
        if (event.text === "-") { win.stepVolume(false, event.isAutoRepeat); event.accepted = true; return }
        if (win.tab === "cast") {
          if (event.text === "/" || event.text === "t") { videoSearch.forceActiveFocus(); event.accepted = true }
          return
        }
        var map = {}
        map[Qt.Key_Up] = "UP"; map[Qt.Key_Down] = "DOWN"; map[Qt.Key_Left] = "LEFT"; map[Qt.Key_Right] = "RIGHT"
        map[Qt.Key_Return] = "ENTER"; map[Qt.Key_Enter] = "ENTER"; map[Qt.Key_Backspace] = "BACK"
        map[Qt.Key_Home] = "HOME"
        if (youtube.ytShown) {  // the results take arrows and Enter
          let n = youtube.ytResults.length
          if (k === Qt.Key_Down && n) { youtube.ytIndex = Math.min(n - 1, youtube.ytIndex + 1); event.accepted = true; return }
          if (k === Qt.Key_Up && n) { youtube.ytIndex = Math.max(0, youtube.ytIndex - 1); event.accepted = true; return }
          if ((k === Qt.Key_Return || k === Qt.Key_Enter) && n) { youtube.playYouTube(youtube.ytResults[youtube.ytIndex]); event.accepted = true; return }
        }
        if (k === Qt.Key_Space) { win.playPause(); event.accepted = true }
        else if (win.remoteOnly && !win.away && !win.focusPad && event.text === "c") { event.accepted = true }
        else if (win.keysOnly && ["c", "/", "t", "[", "]"].indexOf(event.text) >= 0) { event.accepted = true }  // no pointer or typing
        else if (event.text === "c") { win.padOn = !win.padOn; event.accepted = true }
        else if (map[k] !== undefined) { win.press(map[k], k); event.accepted = true }
        else if (event.text === "/" || event.text === "t") { typeBox.forceActiveFocus(); event.accepted = true }
        else if (event.text === "h") { win.press("HOME", k); event.accepted = true }
        else if (event.text === "i" && pipe.connected && pipe.tvInfo) { win.key("INFO"); event.accepted = true }
        else if (event.text === "v" && pipe.listens) { win.press("VOICE", k); event.accepted = true }
        else if (event.text === "]") { win.stepSpeed(1); event.accepted = true }
        else if (event.text === "[") { win.stepSpeed(-1); event.accepted = true }
      }

      ColumnLayout {
        id: card
        anchors.fill: parent
        anchors.margins: Style.space(18)
        spacing: win.remoteGap
        // A speaker's controls, in a window larger than they need: together, as wide as a hand moves
        readonly property real most: win.speakerMode ? Style.space(460) : Number.POSITIVE_INFINITY
        // Right-to-left languages mirror the card; the D-pad, touchpad, playback
        // buttons and seek bars below opt out, since they stand for the TV's own
        // directions.
        LayoutMirroring.enabled: I18n.rightToLeft
        LayoutMirroring.childrenInherit: true

        RemoteHeader { remote: win }

        // In a taller window they're in the middle, where neither the question nor a status moves them
        Item {
          visible: win.speakerMode
          Layout.fillHeight: true
          Layout.maximumHeight: Math.max(0, (win.height - Math.max(win.speakerNeeds, win.cardNeeds)) / 2)
          Component.onCompleted: win.growth(this, 1)
        }

        // ---- more than one TV or speaker: ask for another. It asks first, as a command does ----
        TvMenu {
          remote: win
          visible: win.svc.devices.length > 1
          Layout.fillWidth: true
          Layout.maximumWidth: card.most
          Layout.alignment: Qt.AlignHCenter
        }

        // ---- asked to move to another TV: until answered, it stays on this one ----
        SwitchPrompt {
          id: switchPrompt
          visible: !!win.svc.pendingSwitch
          Layout.fillWidth: true
          Layout.maximumWidth: card.most
          Layout.alignment: Qt.AlignHCenter
          text: win.svc.pendingSwitch ? strings.t("remote.switch.ask").arg(strings.t(win.svc.pendingSwitch.window === "cast" ? "remote.switch.cast" : "remote.switch.remote"))
            .arg(win.svc.pendingSwitch.fromLabel).arg(win.svc.pendingSwitch.toLabel) : ""
          acceptText: win.svc.pendingSwitch ? strings.t("remote.switch.accept").arg(win.svc.pendingSwitch.toLabel) : ""
          declineText: win.svc.pendingSwitch ? strings.t("remote.switch.decline").arg(win.svc.pendingSwitch.fromLabel) : ""
          foreground: win.foreground
          accent: win.accent
          fontFamily: win.fontFamily
          onAccepted: win.svc.answerSwitch(win.svc.pendingSwitch.id, true)
          onDeclined: win.svc.answerSwitch(win.svc.pendingSwitch.id, false)
        }

        // ---- Volume: the speaker when one is set up, else the TV's own ----
        RowLayout {
          Layout.fillWidth: true
          Layout.maximumWidth: card.most
          Layout.alignment: Qt.AlignHCenter
          spacing: Style.space(10)
          enabled: win.svc.volumeReachable
          opacity: enabled ? 1.0 : 0.5
          IconButton {
            iconText: win.volumeGlyph
            tooltipText: win.svc.hasSonos ? strings.t(win.svc.muted ? "remote.speakerUnmute" : "remote.speakerMute").arg(win.svc.speakerBrand) : strings.t(win.svc.muted ? "remote.tvUnmute" : "remote.tvMute")
            foreground: win.foreground
            fontFamily: win.fontFamily
            Layout.alignment: Qt.AlignVCenter
            onClicked: win.toggleMute()
          }
          LevelSlider {
            id: volumeSlider
            visible: win.svc.volumeLevel
            Layout.fillWidth: true
            minimum: 0
            maximum: 100
            step: 2
            integer: true
            value: win.svc.volume
            opacity: win.svc.muted || !win.svc.volumeKnown ? 0.5 : 1.0
            onReleased: function(v) { win.svc.setVolume(v) }
            onRightClicked: win.svc.toggleMute()
            HoverHandler { id: volumeHover }
            Tip {
              visible: volumeHover.hovered && !volumeSlider.dragging
              text: win.shortcutTip(strings.t("remote.help.volume"), "+  −")
              fontFamily: win.fontFamily
            }
          }
          // No level to set: a receiver is stepped here, and a TV by the keys below
          IconButton {
            visible: !win.svc.volumeLevel && win.svc.hasSonos
            iconText: "󰝞"
            tooltipText: strings.t("remote.volumeDown")
            foreground: win.foreground
            fontFamily: win.fontFamily
            Layout.alignment: Qt.AlignVCenter
            onClicked: win.svc.nudgeVolume(-1)
          }
          IconButton {
            visible: !win.svc.volumeLevel && win.svc.hasSonos
            iconText: "󰝝"
            tooltipText: strings.t("remote.volumeUp")
            foreground: win.foreground
            fontFamily: win.fontFamily
            Layout.alignment: Qt.AlignVCenter
            onClicked: win.svc.nudgeVolume(1)
          }
          Item { visible: !win.svc.volumeLevel; Layout.fillWidth: true }
          Text {
            textFormat: Text.PlainText
            text: win.svc.volumeText
            color: win.foreground
            font.family: win.fontFamily
            font.pixelSize: Style.font.bodySmall
            horizontalAlignment: Text.AlignRight
            Layout.preferredWidth: Math.max(Style.space(26), implicitWidth)
            Layout.alignment: Qt.AlignVCenter
          }
        }

        // ---- a speaker's playback, where it takes that, and who plays along, where its kind has that ----
        RowLayout {
          visible: win.svc.canPlayPause || win.svc.canGroup
          Layout.fillWidth: true
          Layout.maximumWidth: card.most
          Layout.alignment: Qt.AlignHCenter
          spacing: Style.space(10)
          Button {
            visible: win.svc.canPlay
            Layout.fillWidth: true
            Layout.preferredWidth: 1
            text: strings.t("service.play")
            iconText: "󰐊"
            bordered: true
            foreground: win.foreground
            fontFamily: win.fontFamily
            onClicked: win.svc.speakerPlay(true)
          }
          Button {
            visible: win.svc.canPause
            Layout.fillWidth: true
            Layout.preferredWidth: 1
            text: strings.t("service.pause")
            iconText: "󰏤"
            bordered: true
            foreground: win.foreground
            fontFamily: win.fontFamily
            onClicked: win.svc.speakerPlay(false)
          }
          Button {
            visible: win.svc.canGroup
            Layout.fillWidth: true
            Layout.preferredWidth: 1
            text: strings.t("remote.group")
            iconText: "󰴸"
            selected: group.visible
            bordered: true
            foreground: win.foreground
            fontFamily: win.fontFamily
            onClicked: win.svc.toggleGroup()
          }
          Button {
            visible: win.speakerMode && win.svc.castableSpeakers.some(function(s) { return s.id === win.svc.pickedSpeaker })
            Layout.fillWidth: true
            Layout.preferredWidth: 1
            text: strings.t("remote.cast.caster")
            iconText: "󰐾"
            tooltipText: strings.t("remote.cast.casterTooltip")
            bordered: true
            foreground: win.foreground
            fontFamily: win.fontFamily
            onClicked: win.openCasterRequested()
          }
        }
        RemoteGroup {
          id: group
          remote: win
          Layout.fillWidth: true
          Layout.maximumWidth: card.most
          Layout.alignment: Qt.AlignHCenter
        }
        Item { visible: win.speakerMode; Layout.fillHeight: true; Component.onCompleted: win.growth(this, 0) }

        // ---- scenes ----
        RowLayout {
          visible: win.svc.scenes.length > 0 && !win.speakerMode
          Layout.fillWidth: true
          spacing: Style.space(4)
          Repeater {
            model: win.svc.scenes
            Button {
              required property var modelData
              Layout.fillWidth: true
              Layout.preferredWidth: 1
              text: modelData.name.charAt(0).toUpperCase() + modelData.name.slice(1).replace(/_/g, " ")
              iconText: modelData.name === "off" ? "󰐥" : (modelData.name === "night" ? "󰖔" : (modelData.name === "movie" ? "󰿎" : "󰐊"))
              tooltipText: modelData.description || ""
              bordered: true
              foreground: win.foreground
              fontFamily: win.fontFamily
              onClicked: win.svc.runScene(modelData.name)
            }
          }
        }

        // ---- tabs ----
        RowLayout {
          visible: !win.remoteOnly && !win.speakerMode
          Layout.fillWidth: true
          spacing: Style.space(4)
          Repeater {
            model: [
              { id: "remote", label: "remote.tab.remote", glyph: "󰑔" },
              { id: "cast", label: "remote.tab.cast", glyph: "󰐾" }
            ]
            Button {
              required property var modelData
              Layout.fillWidth: true
              Layout.preferredWidth: 1
              text: strings.t(modelData.label)
              iconText: modelData.glyph
              tooltipText: strings.t("remote.tab.tooltip")
              selected: win.tab === modelData.id
              foreground: win.foreground
              fontFamily: win.fontFamily
              onClicked: { win.tab = modelData.id; win.leaveTextBox() }
            }
          }
        }

        RemoteTab { id: remoteTab; remote: win }
        RemoteCastTab { id: castTab; remote: win }
      }

      RemoteHelp { id: help; remote: win }
    }
  }
}
