// Checks OpenRiskyConfirm names the file it is actually about to open:
// a security review found a sender's long, multi-word file name (up to
// 255 bytes; spaces survive the helper's own cap) could fill every one
// of the description's 8 visible lines, pushing the real type and the
// warning sentence off the bottom - Qt elides wrapped text only with
// ElideRight, so ElideMiddle just drops the lines past the eighth. The
// fix mirrors LinkOpenConfirm: the real type now shows in
// emphasisText, the line that is never elided, while target (the
// sender's own claimed name) is bounded in ui/lib before it ever
// reaches the dialog, so it can never grow large enough to matter
// either way.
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

    OpenRiskyConfirm {
      id: dialog
      open: true
      // The review's own shape: about nine words of roughly 27
      // characters each, 255 bytes in total, engineered to fill the
      // card's 8 visible lines on its own.
      target: "Sent as: invoice_2026_Q3_final signed copy from the accounting department for review archive bundle complete final version two.pdf"
      opensAs: "Opens as: a web page (.html)"
    }
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.checkTypeLineStaysVisible()
  }

  // checkTypeLineStaysVisible confirms the real type shows in full, in
  // the emphasis line, even with a file name long enough to fill every
  // visible line of the description below it.
  function checkTypeLineStaysVisible(): void {
    const emphasis = Check.find(dialog, "dialogEmphasis");
    if (!emphasis) return Check.fail("no dialogEmphasis line found");
    if (!emphasis.visible) return Check.fail("the emphasis line is not visible");
    if (emphasis.text.indexOf("Opens as: a web page (.html)") < 0)
      return Check.fail("the emphasis line does not name the real type: " + JSON.stringify(emphasis.text));
    if (emphasis.elide !== Text.ElideNone)
      return Check.fail("the emphasis line elides instead of showing the type in full: elide = " + emphasis.elide);

    root.checkNameShowsAndElides();
  }

  // checkNameShowsAndElides confirms the sender's claimed name still
  // shows in the description, and that a very long one elides rather
  // than growing the card or overflowing it.
  function checkNameShowsAndElides(): void {
    const description = Check.find(dialog, "dialogDescription");
    if (!description) return Check.fail("no dialogDescription line found");
    if (description.textFormat !== Text.PlainText)
      return Check.fail("the file name is not shown as plain text: textFormat = " + description.textFormat);
    if (description.text.indexOf("Sent as: invoice") < 0)
      return Check.fail("the description does not show the claimed name: " + JSON.stringify(description.text));

    dialog.target = "Sent as: " + "a".repeat(2000) + ".pdf";
    if (description.elide !== Text.ElideMiddle)
      return Check.fail("a long file name does not elide: elide = " + description.elide);

    console.log("PASS OpenRiskyConfirm");
    Qt.exit(0);
  }
}
