import QtQuick
import "../lib/Links.js" as Links

// Asks before opening a link whose visible text does not match where
// it actually goes. Cancel, not Open, is the Enter-reachable default.
// A link Links.isAllowed refuses outright shows a fixed refusal with
// no host and no Open/Copy choice, so a disguised or malformed URL
// can never compute a misleading host. An allowed host is shown
// through Links.hostForDisplay so a lookalike Unicode domain can't
// hide behind a normal-looking glyph. A tg: or mailto: link whose own
// destination is too long to show in full the same way drops Open
// too, leaving only Copy and Cancel: there is no safe cut point left
// to show, and nothing is ever opened unseen.
ChoiceDialog {
  id: root

  // target is the link's own, real destination, shown in full so the
  // question answers exactly what a hover or a status line would.
  property string target: ""

  // _allowed is false when Links.isAllowed refuses target outright.
  readonly property bool _allowed: Links.isAllowed(root.target)

  // _summary is where target really goes, bounded and never elided
  // (see Links.linkDestinationSummary), or null if there is nothing
  // meaningful to show.
  readonly property var _summary: root._allowed ? Links.linkDestinationSummary(root.target) : null

  // _tooLong is true once a tg: or mailto: target's own destination
  // summary is too long to show in full: there is then no safe cut
  // point left to show, so Open must come off the choices entirely
  // (see Links.cannotOpenSafely, checked again where "y" is wired).
  readonly property bool _tooLong: root._summary !== null && root._summary.tooLong === true

  // confirmedOpen opens target anyway.
  signal confirmedOpen()
  // copied puts target on the clipboard instead of opening it.
  signal copied()
  // cancelled leaves target unopened.
  signal cancelled()

  objectName: "linkOpenConfirm"
  titleObjectName: "linkOpenQuestion"
  title: root._allowed ? "This link's text does not match where it goes" : "This link was not opened"
  // Guarantees the real host stays visible even if the description
  // below gets elided (see docs/decisions.md). Hidden once _tooLong:
  // there is nothing short and complete left to put here.
  emphasisText: (root._summary !== null && !root._tooLong) ? root._summary.label + ": " + root._summary.value : ""
  description: !root._allowed ? Links.REFUSED_LINK_MESSAGE
    : root._tooLong ? Links.TOO_LONG_LINK_MESSAGE
    : "It will open:\n" + root.target
  descriptionElide: Text.ElideMiddle
  choices: !root._allowed ? [
    { objectName: "cancelButton", text: "n  Close", selected: true, value: "cancel" }
  ] : root._tooLong ? [
    { objectName: "cancelButton", text: "n  Cancel", selected: true, value: "cancel" },
    { objectName: "copyButton", text: "c  Copy link", selected: false, value: "copy" }
  ] : [
    { objectName: "cancelButton", text: "n  Cancel", selected: true, value: "cancel" },
    { objectName: "copyButton", text: "c  Copy link", selected: false, value: "copy" },
    { objectName: "openButton", text: "y  Open anyway", selected: false, value: "open" }
  ]

  onPicked: value => {
    if (value === "copy") root.copied();
    else if (value === "open") root.confirmedOpen();
    else root.cancelled();
  }
}
