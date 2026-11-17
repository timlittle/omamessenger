import QtQuick
import "../theme"

// The floating date pill shown over the message list while scrolling
// through older history, naming the topmost visible message's day
// (see ConversationView for when it shows and ScrollDate.js for which
// day). Never captures the mouse, so clicks on messages under it still
// land.
Item {
  id: root

  // label is the day to show, or "" to hide the pill.
  property string label: ""

  readonly property bool _shown: root.label !== ""

  implicitWidth: pillText.implicitWidth + Theme.spacing.md * 2
  implicitHeight: pillText.implicitHeight + Theme.spacing.xs * 2
  visible: opacity > 0
  opacity: root._shown ? 1 : 0

  Behavior on opacity {
    NumberAnimation { duration: 200; easing.type: Easing.OutQuad }
  }

  Rectangle {
    anchors.fill: parent
    radius: height / 2
    color: Theme.popups.background
    border.width: Theme.spacing.hairline
    border.color: Theme.popups.border
  }

  Text {
    id: pillText
    anchors.centerIn: parent
    text: root.label
    textFormat: Text.PlainText
    color: Theme.popups.text
    font.family: Theme.font.family
    font.pixelSize: Theme.font.caption
    font.weight: Font.DemiBold
  }
}
