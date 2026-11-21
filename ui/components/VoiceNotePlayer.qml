import QtQuick
import QtQuick.Layouts
import qs.Commons
import qs.Ui as Ui
import "../theme"
import "../lib/Format.js" as Format

// A voice note or an ordinary audio message in a message: a label
// (never just the play glyph, which names nothing on its own), a
// play/pause button, a progress bar and an elapsed/total time label.
// A voice note's label is the fixed "Voice message"; an audio message
// (media.kind "audio") shows its own file name instead, the same name
// FileView would, since both play through this one player once
// media.fetch says they are safe to (see _isVoiceNote). Reads playback
// state (playing, positionMs, durationMs) as plain data, the same way
// PhotoView reads a download's path, rather than calling a controller
// itself; the caller owns starting, pausing and downloading. When
// available is false (the optional QtMultimedia module this needs
// could not be loaded), this shows the same plain "open externally" row
// FileView uses instead, so the rest of the timeline never breaks over a
// dependency not every Omarchy install has.
Item {
  id: root

  // media is the message's voice or audio media: kind, duration and
  // fileName.
  required property var media
  // path is where the voice note was downloaded, or "" until then.
  property string path: ""
  // failed is true once a fetch for this voice note has failed outright.
  property bool failed: false
  // failedReason is that fetch's safe reason category (see
  // server/errors.go), "" when failed is false or the helper gave none.
  property string failedReason: ""
  // available is false when in-window playback cannot work at all.
  property bool available: true
  // playable is the helper's own verdict, once path is known, on
  // whether this voice note's downloaded bytes are safe to decode in
  // place (see media.fetch's playable in docs/api.md); never read
  // from the message's claimed file name or kind. Defaults true so
  // this never shows a false "will open externally" hint before a
  // fetch has even run.
  property bool playable: true
  // playKnown is true once a play fetch has actually answered for this
  // voice note (see MessageTimeline.mediaPlayKnown): playable stays
  // false, its own safe default, for every ordinary auto-download
  // before that answer lands, which must never read as "this opens
  // externally" on its own.
  property bool playKnown: false
  // preparing is true while a play fetch for this voice note is in
  // flight, shown as a "Preparing…" tooltip.
  property bool preparing: false
  // playing is true while this particular voice note is the one making
  // sound; a different note playing, or this one paused, is false.
  property bool playing: false
  // positionMs/durationMs are this note's playback position and length,
  // read from the controller while it is the one loaded, 0 otherwise.
  property real positionMs: 0
  property real durationMs: 0

  // wanted asks for the full voice note to be downloaded.
  signal wanted()
  // opened asks for this voice note to be played, paused, or (with no
  // in-window player available) opened in the user's own application.
  signal opened()

  // _knownDurationMs is the file's real length once the controller
  // reports one, else the duration the message's own metadata already
  // carried, so the total shown never starts blank.
  readonly property real _knownDurationMs: root.durationMs > 0 ? root.durationMs : (root.media.duration || 0) * 1000
  // _fraction is how far through playback is, 0 when nothing is known yet.
  readonly property real _fraction: root._knownDurationMs > 0 ? Math.min(1, root.positionMs / root._knownDurationMs) : 0
  // _tooLargeAuto is true once the automatic fetch this voice note's
  // own visibility asked for was refused only for being over its own,
  // small cap: never a permanent failure, so the play button still
  // asks for it, deliberately, rather than refusing forever.
  readonly property bool _tooLargeAuto: root.failedReason === "too-large" && !root.path
  // _unplayable is true once a fetch is known to have failed for good
  // and there is still no downloaded copy to play, so the button and
  // label say so instead of offering to play nothing.
  readonly property bool _unplayable: root.failed && !root.path && !root._tooLargeAuto
  // _unavailableHint is a short, safe phrase for failedReason's category
  // ("connection problem", "took too long", …), or "" when there is none
  // to show, so the play button's tooltip can say why without ever
  // showing the error itself.
  readonly property string _unavailableHint: Format.mediaFailureReason(root.failedReason)
  // _opensExternally is true once a play fetch has actually answered
  // and said this file's bytes are not safe to decode in place: the
  // button still works, but opened() falls through to the gated
  // external-open path instead of in-window playback (see
  // MediaController._selectOrOpenVoice). Gated on playKnown, not just
  // path and playable, since an ordinary auto-download sets path
  // long before any play fetch has run, with playable still at its
  // own safe-default false - which must read as "not decided yet",
  // never as "will open externally".
  readonly property bool _opensExternally: root.playKnown && !!root.path && !root.playable
  // _isVoiceNote is true for a push-to-talk voice note, false for an
  // ordinary audio message (media.kind "audio"): both play through
  // this one player once media.fetch says they are safe to, but only a
  // voice note gets the generic "Voice message" label below.
  readonly property bool _isVoiceNote: root.media.kind !== "audio"
  // _label is this player's top line: a voice note's fixed name, or
  // an audio file's own name, falling back to a generic one if the
  // message somehow carries none.
  readonly property string _label: root._isVoiceNote ? "Voice message" : (root.media.fileName || "Audio message")
  // _noun is the lower-case phrase the play button's own tooltip names
  // ("Play voice message" / "Play audio message"), kept apart from
  // _label, which is a title rather than a sentence fragment.
  readonly property string _noun: root._isVoiceNote ? "voice message" : "audio message"

  implicitWidth: Style.space(280)
  implicitHeight: available ? playerRow.implicitHeight : fallbackRow.implicitHeight

  // A voice note is small, so it is fetched as soon as it is shown,
  // exactly like a photo's own thumbnail-to-full-image fetch; rows are
  // recycled as the list scrolls, so this follows what is on screen.
  Component.onCompleted: if (root.visible && !root.path) root.wanted()
  onVisibleChanged: if (root.visible && !root.path) root.wanted()

  RowLayout {
    id: playerRow
    objectName: "voicePlayerRow"
    visible: root.available
    anchors { left: parent.left; right: parent.right }
    spacing: Theme.spacing.sm

    Ui.Button {
      objectName: "voicePlayButton"
      text: root.preparing ? "…" : root.playing ? "⏸" : "▶"
      tooltipText: root._unplayable
        ? ("Unavailable" + (root._unavailableHint ? " — " + root._unavailableHint : ""))
        : root._tooLargeAuto ? "Tap to load"
        : root.preparing ? "Preparing…"
        : root._opensExternally ? "Open in your own application"
        : (root.playing ? ("Pause " + root._noun) : ("Play " + root._noun))
      enabled: !root._unplayable
      focusable: true
      onClicked: root.opened()
    }

    ColumnLayout {
      Layout.fillWidth: true
      spacing: Theme.spacing.xxs

      Text {
        objectName: "voiceAccessibleLabel"
        Layout.fillWidth: true
        text: root._label
        textFormat: Text.PlainText
        elide: Text.ElideRight
        color: Theme.foreground
        font { family: Theme.font.family; pixelSize: Theme.font.bodySmall; weight: Font.DemiBold }
      }

      Item {
        id: track
        Layout.fillWidth: true
        implicitHeight: Style.space(4)

        Rectangle {
          anchors.fill: parent
          radius: height / 2
          color: Util.alpha(Theme.foreground, 0.15)
        }

        Rectangle {
          objectName: "voiceProgressFill"
          anchors { left: parent.left; top: parent.top; bottom: parent.bottom }
          width: track.width * root._fraction
          radius: height / 2
          color: Theme.accent
        }
      }

      Text {
        objectName: "voiceTimeLabel"
        text: root._unplayable
          ? "Unavailable"
          : Format.elapsed(Math.floor(root.positionMs / 1000)) + " / " + Format.elapsed(Math.floor(root._knownDurationMs / 1000))
        textFormat: Text.PlainText
        color: Util.alpha(Theme.foreground, 0.6)
        font { family: Theme.font.family; pixelSize: Theme.font.caption }
      }
    }
  }

  RowLayout {
    id: fallbackRow
    objectName: "voiceFallbackRow"
    visible: !root.available
    anchors { left: parent.left; right: parent.right }
    spacing: Theme.spacing.sm

    Rectangle {
      Layout.preferredWidth: Style.space(40)
      Layout.preferredHeight: Style.space(40)
      radius: Style.cornerRadius
      color: Util.alpha(Theme.accent, 0.22)

      Text {
        anchors.centerIn: parent
        text: "▶"
        textFormat: Text.PlainText
        color: Theme.accent
        font { family: Theme.font.family; pixelSize: Theme.font.body }
      }
    }

    ColumnLayout {
      Layout.fillWidth: true
      spacing: 0

      Text {
        Layout.fillWidth: true
        text: root._label + " · open"
        textFormat: Text.PlainText
        color: Theme.foreground
        font { family: Theme.font.family; pixelSize: Theme.font.bodySmall; weight: Font.DemiBold }
      }

      Text {
        Layout.fillWidth: true
        visible: text !== ""
        text: Format.duration(root.media.duration)
        textFormat: Text.PlainText
        color: Util.alpha(Theme.foreground, 0.6)
        font { family: Theme.font.family; pixelSize: Theme.font.caption }
      }
    }
  }

  MouseArea {
    anchors.fill: fallbackRow
    visible: !root.available
    cursorShape: Qt.PointingHandCursor
    onClicked: root.opened()
  }
}
