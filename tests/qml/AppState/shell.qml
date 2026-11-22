// applyAccountUpdated must update an existing account in place, not
// move it to the end of the list: a report found every account.updated
// (a rename, a reconnect, a detail change) reordering the rail. It must
// also queue instead of applying before the first accounts.list reply
// (setInitialAccounts) lands: the server starts serving before the
// connectors start (see main.go), so an account settling early can
// otherwise jump the front of the list before that reply even arrives.
import QtQuick
import Quickshell
import "ui/service" as Service
import "Check.js" as Check

ShellRoot {
  id: root

  Service.AppState {
    id: appState
  }

  function run(): void {
    // An account.updated that arrives before the first accounts.list
    // reply must not jump ahead of it.
    appState.applyAccountUpdated({ id: "c", service: "signal", name: "C", status: "connected" });
    if (appState.accounts.length !== 0)
      return Check.fail("applyAccountUpdated applied before setInitialAccounts: " + JSON.stringify(appState.accounts));

    appState.setInitialAccounts([
      { id: "a", service: "whatsapp", name: "A", status: "connected" },
      { id: "b", service: "telegram", name: "B", status: "connected" },
      { id: "c", service: "signal", name: "C", status: "connecting" }
    ]);

    const loadedIds = appState.accounts.map((a) => a.id);
    if (JSON.stringify(loadedIds) !== '["a","b","c"]')
      return Check.fail("setInitialAccounts did not take the reply's own order: " + JSON.stringify(loadedIds));

    const queuedApplied = appState.accounts.find((a) => a.id === "c");
    if (!queuedApplied || queuedApplied.status !== "connected")
      return Check.fail("setInitialAccounts did not replay the queued update: " + JSON.stringify(queuedApplied));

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
