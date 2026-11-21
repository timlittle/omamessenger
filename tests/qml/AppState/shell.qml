// applyAccountUpdated must update an existing account in place, not
// move it to the end of the list: a report found every account.updated
// (a rename, a reconnect, a detail change) reordering the rail.
import QtQuick
import Quickshell
import "ui/service" as Service
import "Check.js" as Check

ShellRoot {
  id: root

  Service.AppState {
    id: appState
    accounts: [
      { id: "a", service: "whatsapp", name: "A", status: "connected" },
      { id: "b", service: "telegram", name: "B", status: "connected" },
      { id: "c", service: "signal", name: "C", status: "connected" }
    ]
  }

  function run(): void {
    appState.applyAccountUpdated({ id: "a", service: "whatsapp", name: "A renamed", status: "connected" });

    const ids = appState.accounts.map((a) => a.id);
    if (JSON.stringify(ids) !== '["a","b","c"]')
      return Check.fail("applyAccountUpdated reordered the accounts: " + JSON.stringify(ids));

    const updated = appState.accounts.find((a) => a.id === "a");
    if (!updated || updated.name !== "A renamed")
      return Check.fail("applyAccountUpdated did not update the account's own fields: " + JSON.stringify(updated));

    appState.applyAccountUpdated({ id: "d", service: "telegram", name: "D", status: "connected" });
    const idsWithNew = appState.accounts.map((a) => a.id);
    if (JSON.stringify(idsWithNew) !== '["a","b","c","d"]')
      return Check.fail("applyAccountUpdated did not append a brand new account: " + JSON.stringify(idsWithNew));

    console.log("PASS AppState");
    Qt.exit(0);
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.run()
  }
}
