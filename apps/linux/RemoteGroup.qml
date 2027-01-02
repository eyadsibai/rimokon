import QtQuick
import QtQuick.Layouts
import qs.Rimokon

// Who plays along with the speaker that the remote is on, once its button asked for them: those that do are
// marked, and a press has one join or leave. What they say after that is shown, so while it's on its way
// nothing here takes a press.
ColumnLayout {
  id: group

  required property var remote   // the RemoteWindow it's in
  readonly property var svc: remote.svc
  readonly property var strings: remote.strings
  readonly property var speakers: svc.group ? svc.group.speakers : []
  readonly property var others: svc.group ? svc.group.others : []
  readonly property string name: svc.speakerLabel(svc.pickedSpeaker)

  visible: !!svc.group
  enabled: !svc.groupWaits
  opacity: enabled ? 1 : 0.5
  spacing: Style.space(6)

  Text {
    Layout.fillWidth: true
    textFormat: Text.PlainText
    text: strings.t("remote.group.with").arg(group.name)
    color: remote.dim
    font.family: remote.fontFamily
    font.pixelSize: Style.font.bodySmall
    horizontalAlignment: Text.AlignLeft
    elide: Text.ElideRight
  }
  Flow {
    Layout.fillWidth: true
    spacing: Style.space(4)
    Repeater {
      model: group.speakers
      Button {
        required property var modelData
        text: svc.speakerLabel(modelData.id)
        iconText: modelData.with ? "󰄬" : "󰐕"
        selected: modelData.with === true
        bordered: true
        foreground: remote.foreground
        fontFamily: remote.fontFamily
        onClicked: svc.playAlong(modelData.id, !modelData.with)
      }
    }
    Button {
      visible: group.others.length > 0 || group.speakers.some(function(s) { return s.with })
      text: strings.t("remote.group.leave").arg(group.name)
      iconText: "󰍴"
      bordered: true
      foreground: remote.foreground
      fontFamily: remote.fontFamily
      onClicked: svc.playAlong(svc.pickedSpeaker, false)
    }
  }
  Text {
    visible: group.others.length > 0
    Layout.fillWidth: true
    textFormat: Text.PlainText
    text: strings.t("remote.group.others").arg(group.others.map(I18n.apart).join(I18n.rightToLeft ? "، " : ", "))
    color: remote.dim
    font.family: remote.fontFamily
    font.pixelSize: Style.font.bodySmall
    horizontalAlignment: Text.AlignLeft
    wrapMode: Text.Wrap
  }
}
