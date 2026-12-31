// Checks BlockConfirm names the chat it acts on: a review found the
// question could act on the chat under the list cursor while a
// different chat was open on screen, and a spam report has no undo.
import QtQuick
import Quickshell
import qs.Commons
import "ui/components"
import "Check.js" as Check

ShellRoot {
  id: root

  FloatingWindow {
    id: win
    implicitWidth: Style.space(500)
    implicitHeight: Style.space(400)
    visible: true

    BlockConfirm {
      id: dialog
      open: true
      kind: "spam"
      conversationTitle: "Alice Smith"
    }
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.checkTitleNamesTheChat()
  }

  // checkTitleNamesTheChat confirms both wordings show the chat's name.
  function checkTitleNamesTheChat(): void {
    const title = Check.find(dialog, "blockQuestion");
    if (!title) return Check.fail("no blockQuestion title found");
    if (title.text !== "Report Alice Smith as spam?")
      return Check.fail("the spam question does not name the chat: " + JSON.stringify(title.text));

    dialog.kind = "block";
    if (title.text !== "Block Alice Smith?")
      return Check.fail("the block question does not name the chat: " + JSON.stringify(title.text));

    console.log("PASS BlockConfirm");
    Qt.exit(0);
  }
}
