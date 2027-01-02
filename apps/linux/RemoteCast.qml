import QtQuick
import QtQuick.Layouts
import qs.Rimokon

// What's being cast, in both tabs: name, place in the queue, subtitles, progress (drag to seek),
// ten seconds back and forward, play/pause, next, stop. A cast on another TV than the remote's says
// which, and its buttons are for that TV; in the Remote tab that one has no bar, as it isn't what's
// on here. That tab has a button to the queue, which is in the Cast window.
ColumnLayout {
  id: cast

  required property var remote   // the RemoteWindow it's in
  property bool brief: false     // in the Remote tab
  property real room: Infinity   // how high it may be: where that's too little a second line gives way, and then the bar
  function takes(lines, withBar) { return title.implicitHeight + Style.space(1) + lines * oneLine.implicitHeight + (withBar ? spacing + bar.implicitHeight : 0) }
  readonly property bool tight: room < takes(1, place.wanted)
  readonly property var strings: remote.strings
  readonly property var svc: remote.svc

  readonly property bool shown: svc.casting || svc.castState === "failed"

  visible: shown
  spacing: Style.space(6)

  RowLayout {
    Layout.fillWidth: true
    spacing: Style.space(8)
    Text {
      textFormat: Text.PlainText
      text: svc.castState === "paused" ? "󰏤" : (svc.castState === "starting" ? "󰑓" : "󰐊")
      color: remote.foreground
      font.family: remote.fontFamily
      font.pixelSize: Style.font.icon
      Layout.alignment: Qt.AlignVCenter
    }
    ColumnLayout {
      Layout.fillWidth: true
      spacing: Style.space(1)
      Text {
        id: title
        textFormat: Text.PlainText
        Layout.fillWidth: true
        text: svc.castName
        color: remote.foreground
        font.family: remote.fontFamily
        font.pixelSize: Style.font.body
        elide: Text.ElideMiddle
        horizontalAlignment: Text.AlignLeft   // the window's side, whatever language the title is in
      }
      Text {
        id: said
        textFormat: Text.PlainText
        Layout.fillWidth: true
        text: {
          var s = svc
          var how = s.castState === "starting" ? (I18n.apart(s.castMessage) || strings.t("remote.cast.starting"))
            : s.castState === "paused" ? strings.t("remote.cast.paused")
            : s.castState === "failed" ? (I18n.apart(s.castMessage) || strings.t("remote.cast.failed"))
            : s.castBluetooth !== "" ? strings.t("cast.bluetooth").arg(I18n.apart(s.castBluetooth))
            : strings.t("remote.cast.playing")
          var parts = [how]
          if (s.castPlace !== "" && s.castBluetooth === "")
            parts = s.castState === "failed" ? [s.castPlace, how]
              : s.castState === "playing" ? [strings.t("remote.cast.on").arg(s.castPlace)] : [strings.t("remote.cast.on").arg(s.castPlace), how]
          if (s.cs.jump_waits && s.castState === "paused") parts.push(strings.t("cast.jumpWaits").arg(s.formatTime(s.castPosition)))   // the TV takes none meanwhile
          if (s.castMessage && (s.castState === "playing" || s.castState === "paused")) parts.push(I18n.apart(s.castMessage))   // a jump the TV refused, say
          if (s.cs.live === true && s.casting) parts.push(strings.t("cast.live"))
          if (s.queueLength > 1)
            parts.push(strings.t("remote.cast.position")
              .arg(I18n.formatNumber(s.cs.index + 1)).arg(I18n.formatNumber(s.queueLength)))
          if (s.castSubtitles) parts.push(strings.t("remote.cast.subtitles"))
          return parts.join(" · ")
        }
        color: remote.dim
        font.family: remote.fontFamily
        font.pixelSize: Style.font.caption
        wrapMode: Text.Wrap
        maximumLineCount: cast.room < cast.takes(2, place.wanted && !cast.tight) ? 1 : 2
        elide: Text.ElideRight
        Text { id: oneLine; visible: false; textFormat: Text.PlainText; text: said.text; font: said.font }
      }
    }
    IconButton {
      visible: svc.casting && !svc.castOnlyStops
      iconText: svc.castState === "playing" ? "󰏤" : "󰐊"
      tooltipText: svc.castState === "playing" ? strings.t("remote.cast.pause") : strings.t("remote.cast.play")
      foreground: remote.foreground
      fontFamily: remote.fontFamily
      onClicked: svc.toggleCast()
    }
    IconButton {
      visible: svc.casting && svc.hasNext
      iconText: "󰒭"
      tooltipText: strings.t("remote.cast.next")
      foreground: remote.foreground
      fontFamily: remote.fontFamily
      onClicked: svc.nextCast()
    }
    IconButton {
      visible: svc.casting
      iconText: "󰓛"
      tooltipText: strings.t("remote.cast.stop")
      foreground: remote.foreground
      fontFamily: remote.fontFamily
      onClicked: svc.stopCast()
    }
    IconButton {
      visible: cast.brief && svc.queueLength > 1
      iconText: "󰐑"
      tooltipText: strings.t("remote.cast.queue")
      foreground: remote.foreground
      fontFamily: remote.fontFamily
      onClicked: remote.openCasterRequested()
    }
  }
  RowLayout {
    id: place
    readonly property int buttonSize: Style.space(22) - 1 | 1   // no taller than the bar: the smallest window has no room for more
    readonly property bool wanted: svc.castCanSeek && !(cast.brief && svc.castPlace !== "")
    visible: wanted && !cast.tight
    Layout.alignment: Qt.AlignHCenter
    Layout.fillWidth: svc.castDuration > 0
    LayoutMirroring.enabled: false
    LayoutMirroring.childrenInherit: true
    spacing: Style.space(8)
    IconButton {
      size: place.buttonSize
      iconText: "󰴪"
      tooltipText: strings.t("remote.cast.back10")
      foreground: remote.foreground
      fontFamily: remote.fontFamily
      onClicked: svc.jumpCast("-10")
    }
    Text {
      textFormat: Text.PlainText
      text: svc.formatTime(svc.castPosition)
      color: remote.dim
      font.family: remote.fontFamily
      font.pixelSize: Style.font.caption
    }
    LevelSlider {
      id: bar
      visible: svc.castDuration > 0
      Layout.fillWidth: true
      minimum: 0
      maximum: Math.max(1, svc.castDuration)
      step: 5
      integer: true
      value: Math.max(0, svc.castPosition)
      onReleased: function(v) { svc.seekCast(v) }
    }
    Text {
      visible: svc.castDuration > 0
      textFormat: Text.PlainText
      text: svc.formatTime(svc.castDuration)
      color: remote.dim
      font.family: remote.fontFamily
      font.pixelSize: Style.font.caption
    }
    IconButton {
      size: place.buttonSize
      iconText: "󰵱"
      tooltipText: strings.t("remote.cast.forward10")
      foreground: remote.foreground
      fontFamily: remote.fontFamily
      onClicked: svc.jumpCast("+10")
    }
  }
}
