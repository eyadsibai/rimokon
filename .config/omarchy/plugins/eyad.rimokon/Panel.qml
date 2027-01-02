import QtQuick
import Quickshell
import Quickshell.Wayland
import qs.Commons
import qs.Commons as Commons
import qs.Ui

// Rimokon's icon on the bar, and the panel under it. Omarchy makes one of these for the bar of each monitor; what they
// show and do is in one Service.qml for all of them. A click opens the panel, a wheel changes the volume, a middle
// click mutes, and a right click asks again how everything is.
Panel {
  id: root
  moduleName: "eyad.rimokon"
  manageIpc: false   // the service answers, for all the bars

  readonly property var media: bar && bar.shell ? bar.shell.serviceFor(moduleName) : null
  readonly property bool away: media !== null && setting("hideWhenUnreachable", false) === true && media.loaded && !media.anyReachable

  visible: !away
  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  Commons.Translations { id: strings; directory: Qt.resolvedUrl("i18n") }

  // What only the widget is told: its settings, and whether anybody can see the bar
  Binding { target: root.media; property: "settings"; value: root.settings; when: root.media !== null; restoreMode: Binding.RestoreNone }
  Binding {
    target: root.media; property: "unseen"; when: root.media !== null; restoreMode: Binding.RestoreNone
    value: root.bar !== null && (root.bar.sessionLocked === true || root.bar.barHidden === true)
  }
  // Whoever watches this computer on a TV touches nothing here: no screensaver and no lock meanwhile
  IdleInhibitor { window: root.QsWindow.window; enabled: root.media !== null && root.media.staysAwake }
  onOpenedChanged: if (media) media.panelOpened(opened)
  onMediaChanged: if (media && opened) media.panelOpened(true)
  Component.onDestruction: if (media && opened) media.panelOpened(false)

  // One glyph and no label, so it fits a vertical bar (left or right) as it fits a horizontal one. It says how things
  // are by its shape: a TV, one that plays, one crossed out for off or away, two displays while the TV is one of this
  // computer's, or a speaker. The bar's own foreground (barForeground), not the popups', so it can be read on a
  // transparent bar too.
  BarIconButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    foreground: root.barForeground
    readonly property string needs: root.media ? root.media.needs : "service"
    readonly property bool lit: needs === "" && (root.media.deviceOn || root.media.screenActive)
    text: needs !== "" && needs !== "pair" ? "󰠺" : root.media.screenActive ? "󰍺" : root.media.speakerMode ? "󰓃"
        : !root.media.tvOn ? "󰠺" : root.media.track && !root.media.track.paused ? "󰻏" : "󰔂"
    opacity: lit ? 1 : 0.55
    tooltipText: root.opened ? "" : root.media ? root.media.summary : strings.t("service.checking")
    onTooltipHoveredChanged: if (tooltipHovered && root.media) root.media.lookedAt()
    onPressed: function(b) {
      if (b === Qt.LeftButton) root.toggle()
      else if (!root.media) return
      else if (b === Qt.RightButton) root.media.recheck()
      else if (b === Qt.MiddleButton && root.media.volumeReachable) root.media.toggleMute()
    }
    // A notch of a wheel is 120, or more on some. A touchpad sends many small ones, which add up to
    // one, and 0 for sideways. Off, like the panel's slider, while the device isn't there
    property real wheelLeft: 0
    onWheelMoved: function(delta) {
      if (!root.media || !root.media.volumeReachable || delta === 0) return
      let turned = Math.max(-120, Math.min(120, delta)) + (wheelLeft * delta > 0 ? wheelLeft : 0)
      let notch = turned >= 120 ? 1 : turned <= -120 ? -1 : 0
      wheelLeft = turned - 120 * notch
      if (notch !== 0) root.media.nudgeVolume(2 * notch, true)
    }
  }

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened && root.media !== null
    focusTarget: panel.loadedContent
    padding: Style.spacing.lg
    contentWidth: panel.fittedContentWidth(Style.space(360))
    contentHeight: panel.fittedContentHeight(panel.loadedContentHeight, Style.space(680))

    content: PanelContent {
      anchors.fill: parent
      media: root.media
      bar: root.bar
      note: String(root.setting("title", ""))
      onCloseAsked: root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      // Nothing is lit when it opens: the first arrow key lights something
      readonly property bool shown: root.opened
      onShownChanged: if (shown) { at = ""; keyed = false; list = "" }
    }
  }
}
