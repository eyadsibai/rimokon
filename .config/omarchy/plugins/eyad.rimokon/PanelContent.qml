import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.Commons
import qs.Commons as Commons
import qs.Ui

// What's in the panel, made when it opens for the first time: what it controls, what plays there, the volume, and the
// way into the remote and the caster. One highlight goes through all of it: the arrow keys move it, the mouse takes
// it along, and Enter or a click presses what it's on.
PanelKeyCatcher {
  id: root

  property var media: null      // Service.qml: what there is, and all that can be done
  property var bar: null
  property string note: ""      // a word of the user's own, from the widget's settings

  // The theme's colours, each taken as far as it has to be to be read on what it's on: words to WCAG's 4.5:1, the line
  // round the highlight to 3:1, on both sides of it. Most themes need none of that, but some have a red or an accent
  // close to their paper
  readonly property color paper: Commons.Color.popups.background
  readonly property color foreground: bar ? bar.foreground : Commons.Color.popups.text
  readonly property color lit: Util.mix(paper, foreground, Style.hoverFillAlpha)
  readonly property color urgent: readable(bar ? bar.urgent : Commons.Color.urgent, paper, foreground, 4.5)
  readonly property color dim: readable(Util.mix(paper, foreground, 0.7), lit, foreground, 4.5)
  readonly property color accent: readable(Commons.Color.accent, lit, foreground, 3)
  readonly property color accentInk: readable(paper, accent, Util.luminance(accent) > 0.18 ? "black" : "white", 4.5)
  function readable(color, on, towards, least) {
    let end = Qt.color(towards), out = color
    for (let part = 0; part <= 1; part += 0.1) {
      out = Util.mix(color, end, part)
      let a = Util.luminance(out) + 0.05, b = Util.luminance(on) + 0.05
      if (Math.max(a, b) / Math.min(a, b) >= least) break
    }
    return out
  }
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family
  readonly property real pad: Style.spacing.controlPaddingX

  implicitHeight: column.implicitHeight

  Commons.Translations { id: strings; directory: Qt.resolvedUrl("i18n") }

  // ---- what there is to show ----
  readonly property string needs: media ? media.needs : ""
  readonly property bool usable: media !== null && media.loaded && (needs === "" || needs === "pair")
  readonly property bool picks: usable && media.devices.length > 1
  readonly property bool powers: usable && (media.speakerMode ? media.receiver && media.sonosReachable : media.canControlTV)
  readonly property bool powered: powers && (media.speakerMode ? media.sonos.power === "on" : media.tvOn)
  readonly property var track: usable && media.track ? media.track : null
  readonly property bool sounds: usable && !media.speakerGone && (media.hasSonos || media.tvOn && media.canControlTV)
  readonly property bool displays: usable && !media.speakerMode && media.canControlTV && (media.tvCasts || media.screenActive)
  readonly property bool moves: usable && media.movable && media.moveTargets.length > 0
  readonly property bool groups: usable && media.canGroup
  // Who could play along with the speaker, once that has been asked, and who else does
  readonly property var mates: groups && media.group ? media.group.speakers : []
  readonly property var others: groups && media.group ? media.group.others : []
  readonly property bool grouped: others.length > 0 || mates.some(function(s) { return s.with === true })
  readonly property bool remotes: usable && media.canOpen("remote")
  readonly property bool casts: usable && !media.speakerMode && media.canOpen("cast")
  readonly property bool setsUp: media !== null && (needs === "" || needs === "pair")
  // The ways to use the TV as a display; while it is one, what can be done about that
  readonly property var displayWays: !displays ? [] : !media.screenActive ? ["extend", "mirror", "virtual"]
      : media.screenMode === "headless" ? ["stop"] : ["stop", media.screenLayout === "mirror" ? "extend" : "mirror"]

  // ---- the highlight: rows of what can be pressed, from the top ----
  property string at: ""        // what it's on; "" when it's on nothing, as when the panel opens
  property int atRow: 0
  property bool keyed: false    // the keyboard put it there
  property string list: ""      // the list that's open: "device", "display", "move", or ""
  readonly property var rows: {
    var out = [], m = media
    function row() {
      var stops = Array.prototype.slice.call(arguments).filter(function(stop) { return !!stop })
      if (stops.length) out.push(stops)
    }
    if (!m) return out
    row(picks && "device", powers && "power")
    if (picks && list === "device") {
      m.devices.forEach(function(d) { row("device:" + d.type + ":" + d.id) })
      row(!m.speakerMode && m.canMakeDefault && "default")
    }
    row(needs !== "" && "needs")
    row(track && track.title && "title")
    if (track) row(track.several && !(track.first && !m.restarts) && "previous", track.stopOnly ? "stop" : !track.starting && "play", track.unsure && "pause", track.several && !track.last && "next")
    row(sounds && m.volumeReachable && "volume")
    row(groups && "group")
    mates.forEach(function(s) { row("group:" + s.id) })
    row(grouped && "leave")
    row(usable && !m.speakerMode && m.tvScreenOff && "screen")
    row(usable && !m.speakerMode && m.sleeping && "sleep")
    row(displays && "display")
    if (list === "display") displayWays.forEach(function(way) { row("display:" + way) })
    row(moves && "move")
    if (moves && list === "move") m.moveTargets.forEach(function(t) { row("move:" + t.id) })
    if (usable && !m.speakerMode && m.canControlTV) row.apply(null, m.shows.map(function(show) { return "show:" + show.name }))
    row(remotes && "remote", casts && "cast")
    row(setsUp && "setup", "refresh")
    row(m.widgetOld && "renew")
    return out
  }
  function rowOf(stop) { return rows.findIndex(function(row) { return row.indexOf(stop) >= 0 }) }
  function land(row) {
    if (rows.length === 0) return
    atRow = Math.max(0, Math.min(rows.length - 1, row))
    at = rows[atRow].indexOf("play") >= 0 ? "play" : rows[atRow][0]
  }
  // What it was on went away (a timer cancelled, a list closed): the keyboard goes on from what's there now
  onRowsChanged: if (at !== "") {
    let row = rowOf(at)
    if (row >= 0) atRow = row
    else if (keyed) land(atRow)
    else at = ""
  }
  function moveHighlight(dx, dy) {
    var row = rowOf(at), was = at
    keyed = true
    if (dy !== 0) {
      // From nowhere: down to the first thing under the name, up to the name itself
      let first = rows.findIndex(function(r) { return ["device", "power", "default"].indexOf(r[0].split(":")[0]) < 0 })
      land(row >= 0 ? row + dy : dy > 0 ? first : first - 1)
      return
    }
    if (row < 0 || was === "volume") { media.nudgeVolume(dx * 5); return }
    // dx goes along the line that's read, which in Arabic is to the left. The keys that play look the same in every language
    var along = rows[row].indexOf("play") >= 0 && LayoutMirroring.enabled ? -dx : dx
    var next = rows[row].indexOf(was) + along
    if (next >= 0 && next < rows[row].length) at = rows[row][next]
  }
  // The mouse takes the highlight along, once it really moves: what opens under a mouse that lies still doesn't take it
  property point mouse: Qt.point(-1, -1)
  function pointed(stop, where) {
    var moved = Math.abs(where.x - mouse.x) + Math.abs(where.y - mouse.y) > 1
    mouse = where
    if (!moved && keyed) return
    keyed = false
    at = stop
    atRow = rowOf(stop)
  }
  function unpointed(stop) { if (!keyed && at === stop) at = "" }

  function openList(name) {
    list = list === name ? "" : name
    if (!list || !keyed) return
    var current = name === "device" ? media.devices.filter(function(d) { return d.current })[0] : null
    at = current ? "device:" + current.type + ":" + current.id : rows[rowOf(name) + 1][0]
    atRow = rowOf(at)
  }
  function closeList() {
    var head = list
    list = ""
    if (keyed) at = head
  }
  function press(stop) {
    if (!media || rowOf(stop) < 0) return
    var cut = stop.indexOf(":"), what = cut < 0 ? "" : stop.slice(cut + 1)
    switch (cut < 0 ? stop : stop.slice(0, cut)) {
    case "device":
      if (!what) { openList("device"); break }
      closeList()
      if (what.indexOf("speaker:") === 0) media.selectSpeaker(what.slice(8))
      else media.selectTv(what.slice(3))
      break
    case "default": closeList(); media.makeDefault(); break
    case "power": if (media.speakerMode) media.setReceiverPower(!powered); else media.toggleTvPower(); break
    case "needs": media.primaryAction(); break
    case "title": if (media.castsHere) media.openCaster(); else media.openRemote(); break
    case "previous": media.playPrevious(); break
    case "play": if (track.unsure) media.speakerPlay(true); else media.playPause(); break
    case "pause": media.speakerPlay(false); break
    case "stop": media.stopCast(); break
    case "next": media.playNext(); break
    case "volume": media.toggleMute(); break
    case "group":
      if (!what) media.toggleGroup()
      else media.playAlong(what, !mates.some(function(s) { return s.id === what && s.with === true }))
      break
    case "leave": media.playAlong(media.pickedSpeaker, false); break
    case "screen": media.screenOnTv(); break
    case "sleep": media.cancelSleep(); break
    case "display":
      if (!what) { openList("display"); break }
      closeList()
      if (what === "stop") media.setScreen(false)
      else if (what === "virtual") media.toggleHeadless()
      else media.setScreenLayout(what)
      break
    case "move":
      if (!what) { openList("move"); break }
      closeList()
      media.moveTo(what)
      break
    case "show": media.openShow(what); break
    case "remote": media.openRemote(); break
    case "cast": media.openCaster(); break
    case "setup": media.runSetup(); break
    case "refresh": media.recheck(); break
    case "renew": media.renewWidget(); break
    }
  }

  // ---- the keyboard ----
  // Return says both that it was pressed and that something is to be done; Space only the second
  property bool returned: false
  signal closeAsked()
  onReturnRequested: {
    returned = true
    if (at !== "") press(at)
    else if (media) media.primaryAction()
  }
  onActivateRequested: {
    if (returned) { returned = false; return }
    if (at !== "") press(at)
    else if (track && !track.starting) media.playPause()
  }
  onMoveRequested: function(dx, dy) { if (media) moveHighlight(dx, dy) }
  onCloseRequested: {
    if (list !== "") closeList()
    else if (media && media.group) { media.closeGroup(); if (keyed) at = "group" }
    else closeAsked()
  }
  onTextKey: function(text, modifiers) {
    if (!media || modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier)) return
    var key = text.toLowerCase(), stop = ({ c: "cast", o: "remote", p: "power", r: "refresh", d: "device" })[key]
    if (stop === "device") keyed = true
    if (stop) press(stop)
    else if (key === "m") media.toggleMute()
    else if (key === "+" || key === "=") media.nudgeVolume(5)
    else if (key === "-") media.nudgeVolume(-5)
    else if (key === "s" && displays) media.toggleScreen()
  }

  // ---- what it's made of ----
  component Words: Text {
    textFormat: Text.PlainText
    color: root.foreground
    font.family: root.fontFamily
    font.pixelSize: Style.font.body
    elide: Text.ElideRight
    horizontalAlignment: Text.AlignLeft   // the side that's read first, so that a name in Latin letters is on the right in Arabic
  }
  component Lines: Words { elide: Text.ElideNone; wrapMode: Text.WordWrap; color: root.dim; font.pixelSize: Style.font.bodySmall }
  // The line round what the keyboard is on can be seen from a sofa; the mouse has its own pointer
  component Surface: CursorSurface {
    property string stop: ""
    property bool filled: false    // with the accent: the line is in it, in the colour of its words
    hasCursor: stop !== "" && root.at === stop
    foreground: root.foreground
    accent: root.accent
    opacity: enabled ? 1 : 0.4
    onHasCursorChanged: if (hasCursor && root.keyed) flick.reveal(this)
    Rectangle {
      visible: parent.hasCursor && root.keyed
      anchors { fill: parent; margins: parent.filled ? Style.space(3) : 0 }
      color: "transparent"
      radius: Math.max(0, parent.radius - anchors.margins)
      border { width: Math.max(2, Style.space(2)); color: parent.filled ? root.accentInk : root.accent }
    }
  }
  component Press: MouseArea {
    property string stop: parent.stop
    anchors.fill: parent
    hoverEnabled: true
    cursorShape: Qt.PointingHandCursor
    onEntered: root.pointed(stop, mapToItem(null, mouseX, mouseY))
    onPositionChanged: root.pointed(stop, mapToItem(null, mouseX, mouseY))
    onContainsMouseChanged: if (!containsMouse) root.unpointed(stop)
    onClicked: root.press(stop)
  }
  // One thing to press
  component Key: Surface {
    id: key
    property string glyph: ""
    property string label: ""
    property string detail: ""
    property string hint: ""       // what it does, where no words on it say so
    property string end: ""        // a word or a glyph at the end
    property bool centred: false
    property bool main: false      // what most people are here for: filled with the accent
    property bool strong: false
    property real inset: 0
    property real glyphSize: Style.font.icon
    readonly property color ink: main ? root.accentInk : root.foreground

    filled: main
    current: main
    currentFill: root.accent
    fill: main ? Util.mix(root.accent, root.accentInk, -0.1) : Style.hoverFillFor(foreground, accent)   // away from its words
    implicitWidth: inside.implicitWidth + 2 * root.pad + inset
    implicitHeight: Math.max(Style.space(30), inside.implicitHeight + Style.spacing.lg)
    scale: pressing.pressed ? 0.97 : 1
    Behavior on scale { NumberAnimation { duration: Style.duration(160); easing.type: Easing.Bezier; easing.bezierCurve: Style.easeOut } }
    Accessible.role: Accessible.Button
    Accessible.name: label || hint
    Accessible.description: detail
    Accessible.onPressAction: root.press(stop)

    Press { id: pressing }
    RowLayout {
      id: inside
      readonly property real room: key.width - (key.label ? 2 * root.pad + key.inset : 0)
      anchors.verticalCenter: parent.verticalCenter
      anchors.left: key.centred ? undefined : parent.left
      anchors.leftMargin: key.label ? root.pad + key.inset : 0
      anchors.horizontalCenter: key.centred ? parent.horizontalCenter : undefined
      width: key.centred ? Math.min(implicitWidth, room) : room
      spacing: Style.spacing.lg
      // One width for all of them, so that the words under each other line up
      Words {
        visible: text !== ""; text: key.glyph; color: key.ink; font.pixelSize: key.glyphSize; elide: Text.ElideNone
        horizontalAlignment: Text.AlignHCenter
        Layout.preferredWidth: key.label && !key.centred ? Style.space(18) : implicitWidth
      }
      ColumnLayout {
        visible: key.label !== ""
        Layout.fillWidth: true
        spacing: Style.space(1)
        Words { Layout.fillWidth: true; text: key.label; color: key.ink; font.bold: key.strong; fontSizeMode: Text.HorizontalFit; minimumPixelSize: Style.font.caption }
        Words { visible: text !== ""; Layout.fillWidth: true; text: key.detail; color: key.main ? key.ink : root.dim; font.pixelSize: Style.font.caption }
      }
      Words { visible: text !== ""; text: key.end; color: key.main ? key.ink : root.dim; font.pixelSize: Style.font.bodySmall; elide: Text.ElideNone }
    }
    PanelToolTip {
      visible: key.hint !== "" && (pressing.containsMouse || key.label === "" && key.hasCursor && root.keyed)
      y: key.label === "" ? key.height + Style.spacing.sm : -height - Style.spacing.sm   // not over the line above a round one
      text: key.hint
      fontFamily: root.fontFamily
    }
  }
  component Round: Key {
    property real size: Style.space(32)
    implicitWidth: size
    implicitHeight: size
    radius: size / 2
    centred: true
    Layout.alignment: Qt.AlignVCenter
  }
  component Rule: PanelSeparator { x: root.pad; width: column.width - 2 * root.pad; foreground: root.foreground }
  readonly property string chevron: LayoutMirroring.enabled ? "󰅁" : "󰅂"

  Flickable {
    id: flick
    anchors.fill: parent
    contentWidth: width
    contentHeight: column.implicitHeight
    clip: contentHeight > height
    boundsBehavior: Flickable.StopAtBounds
    interactive: contentHeight > height
    ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }
    function reveal(item) {
      var top = item.mapToItem(contentItem, 0, 0).y, room = Style.spacing.lg
      if (top < contentY + room) contentY = Math.max(0, top - room)
      else if (top + item.height > contentY + height - room) contentY = Math.max(0, Math.min(contentHeight - height, top + item.height + room - height))
    }

    Column {
      id: column
      width: flick.width
      spacing: Style.spacing.lg

      // ---- what the panel controls, how it is, and its power ----
      RowLayout {
        width: parent.width
        spacing: Style.spacing.lg

        Surface {
          id: device
          stop: root.picks ? "device" : ""
          Layout.fillWidth: true
          implicitHeight: names.implicitHeight + Style.spacing.xl
          Accessible.role: root.picks ? Accessible.Button : Accessible.StaticText
          Accessible.name: deviceName.text
          Accessible.description: deviceLine.text
          Accessible.onPressAction: root.press(stop)
          Press { enabled: root.picks }
          RowLayout {
            id: names
            anchors { left: parent.left; right: parent.right; verticalCenter: parent.verticalCenter; leftMargin: root.pad; rightMargin: root.pad }
            spacing: Style.spacing.xl
            Words {
              text: !root.usable ? "󰠺" : root.media.speakerMode ? "󰓃" : root.media.tvOn ? "󰔂" : "󰠺"
              font.pixelSize: Style.font.display
              elide: Text.ElideNone
              horizontalAlignment: Text.AlignHCenter
              Layout.preferredWidth: Style.heroIconSlot   // the picture is wider than its letter
              opacity: root.usable && (root.media.speakerMode ? root.media.sonosReachable : root.media.tvOn) ? 1 : 0.55
            }
            ColumnLayout {
              id: named
              Layout.fillWidth: true
              spacing: Style.space(2)
              Row {
                Layout.fillWidth: true   // or the longest name so far is the least that there is room for
                spacing: Style.spacing.sm
                // The TV or speaker it controls. A name set in the widget's settings is only a note: a fixed one
                // could say one room while the controls work another
                Words {
                  id: deviceName
                  text: !root.usable ? strings.t("panel.title") : root.media.speakerMode ? root.media.speakerLabel(root.media.pickedSpeaker)
                      : root.media.targetLabel || strings.t("service.tv")
                  font.pixelSize: Style.font.title
                  font.bold: true
                  width: Math.min(implicitWidth, named.width - (root.picks ? arrow.implicitWidth + parent.spacing : 0))
                }
                Words { id: arrow; visible: root.picks; text: root.list === "device" ? "󰅃" : "󰅀"; elide: Text.ElideNone; anchors.verticalCenter: parent.verticalCenter }
              }
              // How it is, and while something is on its way, that: in the same place, so nothing jumps
              Words {
                id: deviceLine
                Layout.fillWidth: true
                text: !root.media ? strings.t("service.checking") : root.media.said || root.media.row([root.note].concat(root.media.deviceState))
                color: root.dim
                font.pixelSize: Style.font.bodySmall
                wrapMode: Text.WordWrap   // an app's name can be long
                maximumLineCount: 2
              }
            }
          }
        }
        Round {
          visible: root.powers
          stop: "power"
          size: Style.space(36)
          glyph: "󰐥"
          hint: strings.t(root.powered ? "panel.turnOff" : "panel.turnOn")
          bordered: true
          current: root.powered
          currentFill: Style.selectedFillFor(foreground, root.accent)
          opacity: root.media && root.media.busy && root.media.actionKind === "power" ? 0.5 : 1
          Layout.rightMargin: root.pad
        }
      }
      Column {
        visible: root.picks && root.list === "device"
        width: parent.width
        Repeater {
          model: parent.visible ? root.media.devices : []
          Key {
            required property var modelData
            width: column.width
            stop: "device:" + modelData.type + ":" + modelData.id
            inset: Style.spacing.xl
            glyph: modelData.type === "speaker" ? "󰓃" : "󰔂"
            label: modelData.label
            hint: modelData.about
            end: modelData.current ? "󰄬" : ""
          }
        }
        Key {
          visible: !!root.media && !root.media.speakerMode && root.media.canMakeDefault
          width: column.width
          stop: "default"
          inset: Style.spacing.xl
          glyph: "󰓎"
          label: root.media ? strings.t("panel.makeDefault").arg(root.media.targetLabel) : ""
          detail: root.media ? strings.t("panel.makeDefaultDetail").arg(root.media.tvLabel(root.media.defaultTv)) : ""
        }
      }

      // ---- what went wrong, and what's needed first ----
      Lines {
        visible: text !== ""
        x: root.pad
        width: column.width - 2 * root.pad
        text: root.media ? root.media.lastError : ""
        color: root.media && root.media.warns ? root.dim : root.urgent
      }
      Lines {
        visible: text !== ""
        x: root.pad
        width: column.width - 2 * root.pad
        text: root.needs !== "" ? strings.t("panel." + root.needs + "Detail") : root.usable && root.media.speakerGone ? strings.t("panel.goneDetail") : ""
      }
      Key {
        visible: root.needs !== ""
        x: root.pad
        width: column.width - 2 * root.pad
        implicitHeight: Style.space(36)
        stop: "needs"
        main: true
        centred: true
        glyph: ({ install: "󰏗", update: "󰏗", rename: "󰉒", setup: "󰍉", pair: "󰌷" })[root.needs] || ""
        label: root.needs ? strings.t("panel." + root.needs) : ""
      }

      // ---- what plays ----
      Rule { visible: root.track !== null }
      Key {
        visible: root.track !== null && root.track.title !== ""
        width: column.width
        stop: "title"
        strong: true
        glyph: root.track && root.track.song ? "󰝚" : "󰎁"
        label: root.track ? root.track.title : ""
        detail: root.usable ? root.media.row(root.media.trackState) : ""
        hint: root.usable ? strings.t(root.media.castsHere ? "panel.openCast" : "panel.openRemote") : ""
        end: root.chevron
      }
      Row {
        visible: root.track !== null
        anchors.horizontalCenter: parent.horizontalCenter
        spacing: Style.spacing.huge
        LayoutMirroring.enabled: false
        LayoutMirroring.childrenInherit: true
        Round {
          visible: !!root.track && root.track.several
          anchors.verticalCenter: parent.verticalCenter
          enabled: root.rowOf("previous") >= 0
          stop: "previous"
          glyph: !!root.media && root.media.restarts ? "󰜉" : "󰒮"
          glyphSize: Style.font.iconLarge
          hint: strings.t(!!root.media && root.media.restarts ? "service.restart" : "service.previous")
        }
        Round {
          readonly property bool ends: !!root.track && root.track.stopOnly === true   // there's no pausing it
          readonly property bool plays: !!root.track && (root.track.paused || root.track.unsure === true)
          size: Style.space(40)
          enabled: ends || !!root.track && !root.track.starting
          stop: ends ? "stop" : "play"
          main: true
          glyph: ends ? "󰓛" : plays ? "󰐊" : "󰏤"
          glyphSize: Style.font.iconLarge
          hint: strings.t(ends ? "service.stop" : plays ? "service.play" : "service.pause")
        }
        // A speaker that doesn't say whether it plays gets both
        Round {
          visible: !!root.track && root.track.unsure === true
          size: Style.space(40)
          stop: "pause"
          bordered: true
          glyph: "󰏤"
          glyphSize: Style.font.iconLarge
          hint: strings.t("service.pause")
        }
        Round {
          visible: !!root.track && root.track.several
          anchors.verticalCenter: parent.verticalCenter
          enabled: root.rowOf("next") >= 0
          stop: "next"
          glyph: "󰒭"
          glyphSize: Style.font.iconLarge
          hint: strings.t("service.next")
        }
      }

      // ---- the volume, under the name of what it changes ----
      Rule { visible: root.sounds }
      Column {
        visible: root.sounds
        width: parent.width
        spacing: Style.spacing.xs
        RowLayout {
          x: root.pad
          width: column.width - 2 * root.pad
          Words {
            Layout.fillWidth: true
            text: !root.sounds ? "" : root.media.speakerMode ? strings.t("panel.volume") : root.media.outputName
            color: root.dim
            font.pixelSize: Style.font.bodySmall
          }
          Words {
            text: !root.sounds ? "" : !root.media.volumeReachable ? strings.t("service.speakerNotAnswering")
                : root.media.muted ? strings.t("service.muted")
                : slider.dragging ? Commons.I18n.formatNumber(Math.round(slider.liveValue)) : root.media.volumeText || "—"
            font.bold: true
          }
        }
        Surface {
          stop: "volume"
          width: column.width
          implicitHeight: Style.space(34)
          enabled: root.sounds && root.media.volumeReachable
          Accessible.role: Accessible.Slider
          Accessible.name: strings.t("panel.volume")
          HoverHandler {
            onHoveredChanged: if (hovered) root.pointed("volume", point.scenePosition); else root.unpointed("volume")
            onPointChanged: if (hovered) root.pointed("volume", point.scenePosition)
          }
          RowLayout {
            anchors { fill: parent; leftMargin: root.pad - Style.spacing.sm; rightMargin: root.pad - Style.spacing.sm }
            spacing: Style.spacing.sm
            PanelActionButton {
              iconText: !root.sounds || root.media.muted ? "󰝟" : !root.media.volumeKnown || root.media.volume >= 67 ? "󰕾" : root.media.volume >= 34 ? "󰖀" : "󰕿"
              tooltipText: strings.t(root.sounds && root.media.muted ? "panel.unmute" : "panel.mute")
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: root.media.toggleMute()
            }
            Item { visible: !slider.visible; Layout.fillWidth: true }
            PanelActionButton {
              iconText: "󰍴"
              tooltipText: strings.t("panel.quieter")
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: root.media.nudgeVolume(-2)
            }
            PanelSlider {
              id: slider
              visible: root.sounds && root.media.volumeLevel
              Layout.fillWidth: true
              bar: root.bar
              minimum: 0
              maximum: 100
              step: 2
              integer: true
              value: root.sounds ? root.media.volume : 0
              opacity: root.sounds && (root.media.muted || !root.media.volumeKnown) ? 0.5 : 1
              onReleased: function(v) { root.media.setVolume(v) }
              onRightClicked: root.media.toggleMute()
            }
            PanelActionButton {
              iconText: "󰐕"
              tooltipText: strings.t("panel.louder")
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: root.media.nudgeVolume(2)
            }
          }
        }
      }

      // ---- what goes on, and what else the TV can be ----
      Rule { visible: more.visible }
      Column {
        id: more
        visible: root.groups || root.displays || root.moves || next.visible || asleep.visible || dark.visible || shows.visible
        width: parent.width
        // A speaker that others can play along with: who does, by the speakers' own word
        Key {
          visible: root.groups
          width: column.width
          stop: "group"
          glyph: "󰴸"
          label: strings.t("panel.group")
          detail: visible && root.media.group ? strings.t("panel.group.with").arg(root.media.speakerLabel(root.media.pickedSpeaker)) : ""
          end: visible && root.media.group ? "󰅃" : visible && root.media.groupWaits ? "…" : root.chevron
        }
        Repeater {
          model: root.mates
          Key {
            required property var modelData
            width: column.width
            opacity: root.media.groupWaits ? 0.5 : 1
            stop: "group:" + modelData.id
            inset: Style.spacing.xl
            glyph: "󰓃"
            label: root.media.speakerLabel(modelData.id)
            end: modelData.with === true ? "󰄬" : "󰐕"
          }
        }
        Lines {
          visible: root.others.length > 0
          x: root.pad + Style.spacing.xl
          width: column.width - x - root.pad
          bottomPadding: Style.spacing.sm
          text: strings.t("panel.group.others").arg(root.others.join(Commons.I18n.rightToLeft ? "، " : ", "))
        }
        Key {
          visible: root.grouped
          width: column.width
          opacity: visible && root.media.groupWaits ? 0.5 : 1
          stop: "leave"
          inset: Style.spacing.xl
          glyph: "󰍴"
          label: visible ? strings.t("panel.group.leave").arg(root.media.speakerLabel(root.media.pickedSpeaker)) : ""
        }
        Key {
          id: dark
          visible: root.usable && !root.media.speakerMode && root.media.tvScreenOff
          width: column.width
          stop: "screen"
          glyph: "󰶐"
          label: strings.t("panel.screenOff")
          end: strings.t("panel.screenOff.on")
        }
        Key {
          id: asleep
          visible: root.usable && !root.media.speakerMode && root.media.sleeping
          width: column.width
          stop: "sleep"
          glyph: "󰖔"
          label: visible ? root.media.row([root.media.sleepSummary, root.media.sleepClock]) : ""
          end: strings.t("panel.sleep.cancel")
        }
        RowLayout {
          id: next
          visible: root.usable && root.media.scheduleSummary !== ""
          x: root.pad
          width: column.width - 2 * root.pad
          height: Style.space(30)
          spacing: Style.spacing.lg
          Words { text: "󰥔"; color: root.dim; font.pixelSize: Style.font.icon; elide: Text.ElideNone; horizontalAlignment: Text.AlignHCenter; Layout.preferredWidth: Style.space(18) }
          Words { Layout.fillWidth: true; text: root.usable ? root.media.scheduleSummary : ""; color: root.dim; fontSizeMode: Text.HorizontalFit; minimumPixelSize: Style.font.caption }
        }
        Key {
          visible: root.displays
          width: column.width
          stop: "display"
          glyph: visible && root.media.screenActive ? "󰍺" : "󰍹"
          label: !visible ? "" : !root.media.screenActive ? strings.t("panel.display")
              : root.media.screenMode === "headless" ? strings.t("panel.display.virtual")
              : root.media.screenLayout === "mirror" ? strings.t("panel.display.mirrors").arg(root.media.screenOutput || strings.t("panel.display.here"))
              : strings.t("panel.display.extended")
          detail: visible && root.media.screenActive && root.media.screenMode !== "headless" && !root.media.screenStreaming ? strings.t("panel.display.waiting") : ""
          end: root.list === "display" ? "󰅃" : root.chevron
        }
        Repeater {
          model: root.list === "display" ? root.displayWays : []
          Key {
            required property string modelData
            width: column.width
            stop: "display:" + modelData
            inset: Style.spacing.xl
            glyph: ({ extend: "󰍺", mirror: "󰍹", virtual: "󰍹", stop: "󰶐" })[modelData]
            label: strings.t("panel.display." + modelData)
            detail: modelData === "stop" ? "" : strings.t("panel.display." + modelData + "Detail")
          }
        }
        Key {
          visible: root.moves
          width: column.width
          stop: "move"
          glyph: "󰓡"
          label: strings.t("panel.move")
          end: root.list === "move" ? "󰅃" : root.chevron
        }
        Repeater {
          model: root.moves && root.list === "move" ? root.media.moveTargets : []
          Key {
            required property var modelData
            width: column.width
            stop: "move:" + modelData.id
            inset: Style.spacing.xl
            glyph: "󰔂"
            label: root.media.tvLabel(modelData.id)
          }
        }
        Lines {
          visible: text !== ""
          x: root.pad
          width: column.width - 2 * root.pad
          text: root.media ? root.media.moveSaid : ""
          color: root.media && root.media.moveFailed ? root.urgent : root.dim
        }
        Flow {
          id: shows
          visible: root.usable && !root.media.speakerMode && root.media.canControlTV && root.media.shows.length > 0
          x: root.pad
          width: column.width - 2 * root.pad
          topPadding: Style.spacing.sm
          spacing: Style.spacing.md
          Repeater {
            model: shows.visible ? root.media.shows : []
            Key {
              required property var modelData
              width: Math.min(implicitWidth, shows.width)
              stop: "show:" + modelData.name
              bordered: true
              glyph: "󰎁"
              label: root.media.tvLabel(modelData.name)
              hint: modelData.service
            }
          }
        }
      }

      // ---- the windows ----
      RowLayout {
        visible: root.remotes || root.casts
        x: root.pad
        width: column.width - 2 * root.pad
        spacing: Style.spacing.lg
        Key {
          visible: root.remotes
          Layout.fillWidth: true
          Layout.preferredWidth: 1
          implicitHeight: Style.space(36)
          stop: "remote"
          main: root.needs === ""
          bordered: !main
          centred: true
          glyph: "󰑔"
          label: strings.t("panel.remote")
        }
        Key {
          visible: root.casts
          Layout.fillWidth: true
          Layout.preferredWidth: 1
          implicitHeight: Style.space(36)
          stop: "cast"
          bordered: true
          centred: true
          glyph: "󰄘"
          label: strings.t("panel.cast")
        }
      }
      Lines {
        visible: text !== "" && (root.remotes || root.casts)
        x: root.pad
        width: column.width - 2 * root.pad
        text: root.media ? root.media.windowProblem || root.media.openProblem : ""
      }

      Rule {}
      RowLayout {
        width: parent.width
        Key { visible: root.setsUp; stop: "setup"; glyph: "󰒓"; label: strings.t("panel.setupDevices") }
        Item { Layout.fillWidth: true }
        Key { stop: "refresh"; glyph: "󰑐"; label: strings.t(root.media && root.media.asked ? "service.checking" : "panel.refresh") }
      }
      // Last, as it comes a moment after the panel has opened: nothing moves for it
      Key {
        visible: root.media !== null && root.media.widgetOld
        width: column.width
        stop: "renew"
        glyph: "󰚰"
        label: strings.t("panel.newer")
        end: strings.t("panel.newer.update")
      }
    }
  }
}
