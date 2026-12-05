pragma ComponentBehavior: Bound
import QtQuick
import qs.Commons
import qs.Ui as Ui
import "../theme"
import "../lib/Reactions.js" as Reactions

// The reaction chips under a message bubble: one per emoji with its
// count. The user's own reaction gets the accent colour, a border and a
// bolder weight, so it still reads without relying on colour alone, plus
// a tooltip saying so. A chip whose own text runs past maxChipTextWidth
// is elided and no longer clickable, with a tooltip showing the full
// text instead: a click must never re-send text the chip did not show
// in full (see Reactions.chipIsClickable). Adding a reaction is started
// from the message's hover toolbar, not from here, so this row only
// takes space when the message already has reactions.
Item {
  id: root

  // reactions are the message's chips: {emoji, count, mine}. The caller
  // may hand this null or undefined: a message with none, or a delegate
  // whose message is being torn down between recycles, so it is never
  // read directly below.
  required property var reactions
  // alignRight puts the chips under an outgoing message's right-aligned
  // bubble.
  property bool alignRight: false

  // toggled asks the caller to add or remove emoji as the user's reaction.
  signal toggled(string emoji)

  // maxChipTextWidth bounds one chip's own text, so a reaction whose
  // emoji text the sender made unreasonably long (the helper already
  // caps it; see domain.MaxReactionEmojiLength) still elides to a
  // normal chip's width rather than stretching the whole row.
  readonly property real maxChipTextWidth: Style.space(160)

  // visible guards reactions with "&&" rather than a separate normalizing
  // property: a message's reactions can be reset straight to a QML null
  // while its delegate is destroyed, bypassing whatever an intermediate
  // property's own binding would have computed, so the null must be
  // caught in the same expression that reads .length.
  visible: root.reactions && root.reactions.length > 0
  implicitWidth: row.implicitWidth
  implicitHeight: row.implicitHeight

  Row {
    id: row
    anchors.right: root.alignRight ? parent.right : undefined
    anchors.left: root.alignRight ? undefined : parent.left
    spacing: Theme.spacing.xxs

    Repeater {
      model: root.reactions ? root.reactions : []

      Rectangle {
        id: chip
        required property var modelData

        objectName: "chip-" + chip.modelData.emoji
        radius: Style.cornerRadius
        color: chip.modelData.mine ? Util.alpha(Theme.accent, Style.selectedFillAlpha)
          : chipHover.containsMouse ? Style.hoverFill : Util.alpha(Theme.foreground, 0.06)
        border.width: chip.modelData.mine ? Theme.spacing.hairline : 0
        border.color: Theme.accent
        width: chipText.width + Theme.spacing.sm * 2
        height: chipText.implicitHeight + Theme.spacing.xxs * 2

        Ui.PanelToolTip {
          text: Reactions.chipTooltip(chip.modelData, chipText.truncated)
          visible: chipHover.containsMouse && text.length > 0
        }

        Text {
          id: chipText
          anchors.centerIn: parent
          text: chip.modelData.emoji + " " + chip.modelData.count
          textFormat: Text.PlainText
          elide: Text.ElideRight
          width: Math.min(implicitWidth, root.maxChipTextWidth)
          color: Theme.foreground
          font.family: Theme.font.family
          font.pixelSize: Theme.font.caption
          font.weight: chip.modelData.mine ? Font.DemiBold : Font.Normal
        }

        MouseArea {
          id: chipHover
          objectName: "chipArea-" + chip.modelData.emoji
          anchors.fill: parent
          hoverEnabled: true
          // A cut-off chip never sends: a click must never send text the
          // user could not see in full (see Reactions.chipIsClickable).
          cursorShape: Reactions.chipIsClickable(chipText.truncated) ? Qt.PointingHandCursor : Qt.ArrowCursor
          onClicked: {
            if (Reactions.chipIsClickable(chipText.truncated)) root.toggled(chip.modelData.emoji);
          }
        }
      }
    }
  }
}
