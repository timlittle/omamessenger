// Checks the fix for dismissToast suppressing the update hint even
// when some other notice, not the hint, was the toast actually
// showing: WindowController.dismissToast used to set
// _updateHintDismissed unconditionally, so dismissing an unrelated
// "Copied" or account notice while the hint was not yet due (or
// already dismissed) silently used up its one chance to show later.
// Drives WindowController directly against a scripted fake service,
// since the bug is in WindowController's own dismissToast, not
// anything Service itself does.
import QtQuick
import Quickshell
import "ui/controllers"
import "ui/lib/WhatsNew.js" as WhatsNew
import "Check.js" as Check

ShellRoot {
  id: root

  QtObject {
    id: service

    property var accounts: []
    property var services: []
    property var uiState: ({})
    property var pendingAuth: null
    property string status: "ready"
    property string detail: ""
    property int unreadTotal: 0
    property string appVersion: "1.2.3"
    property bool showUpdateHint: false
    property string accountNotice: ""

    function start(): void {}
    function installHelper(): void {}
    function quit(): void {}
    function request(method: string, params: var, callback: var): void { callback(null, {}); }
    function clearAccountNotice(): void { service.accountNotice = ""; }
  }

  WindowController {
    id: windowController
    service: service
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.checkDismissingAnUnrelatedToastKeepsTheHint()
  }

  // checkDismissingAnUnrelatedToastKeepsTheHint shows and dismisses an
  // ordinary account notice while the update hint is not yet due,
  // then checks the hint still shows once it does come due.
  function checkDismissingAnUnrelatedToastKeepsTheHint(): void {
    service.accountNotice = "WhatsApp can't sync pins yet.";
    if (windowController.toastText !== "WhatsApp can't sync pins yet.")
      return Check.fail("setup: toastText = " + JSON.stringify(windowController.toastText));

    windowController.dismissToast();
    if (windowController.toastText) return Check.fail("dismissToast did not clear the account notice");

    service.showUpdateHint = true;
    const hint = WhatsNew.hintText(service.appVersion);
    if (windowController.toastText !== hint)
      return Check.fail("dismissing an unrelated toast suppressed the update hint: toastText = " + JSON.stringify(windowController.toastText));

    root.checkDismissingTheHintItselfStillSuppressesIt();
  }

  // checkDismissingTheHintItselfStillSuppressesIt confirms the other
  // half still works: dismissing the toast while the hint really is
  // the one showing still suppresses it for the rest of the run.
  function checkDismissingTheHintItselfStillSuppressesIt(): void {
    windowController.dismissToast();
    if (windowController.toastText) return Check.fail("dismissToast did not clear the showing hint");

    service.accountNotice = "";
    if (windowController.toastText) return Check.fail("the hint came back once an unrelated notice cleared");

    console.log("PASS DismissToast");
    Qt.exit(0);
  }
}
