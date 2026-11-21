// Quit must record ui.setWindowOpen before stopping the helper.
import QtQuick
import Quickshell
import "ui/controllers"
import "Check.js" as Check

ShellRoot {
  id: root

  property var callOrder: []

  QtObject {
    id: service

    property bool windowShown: true
    property var uiState: ({})

    signal event(string name, var data)

    function request(method: string, params: var, callback: var): void {
      if (method === "ui.setWindowOpen" && params.open === false) root.callOrder.push("setWindowOpenFalse");
      callback(null, {});
    }

    function markWindowClosed(): void {
      service.windowShown = false;
      service.request("ui.setWindowOpen", { open: false }, function() {});
    }

    function quit(): void {
      root.callOrder.push("quit");
    }
  }

  WindowController {
    id: windowController
    service: service
  }

  function run(): void {
    windowController.quit();

    if (JSON.stringify(root.callOrder) !== '["setWindowOpenFalse","quit"]')
      return Check.fail("quit's own call order was " + JSON.stringify(root.callOrder) + ", want the window-closed record sent before the helper is stopped");

    console.log("PASS QuitRecordsWindowClosed");
    Qt.exit(0);
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.run()
  }
}
