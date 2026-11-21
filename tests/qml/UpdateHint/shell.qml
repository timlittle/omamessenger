// Checks the fix for a reconnect switching the one-time update hint
// back off: Service._checkWhatsNew used to assign
// appState.showUpdateHint = WhatsNew.shouldShowHint(...) outright, so
// asking the helper again after a reconnect - which by then has
// already recorded the running version as seen - overwrote an
// already-showing hint with false, although AppState's and
// WindowController's own comments say it "stays true until the next
// restart". Uses the real demo helper, started by Service itself;
// XDG_DATA_HOME is set by the test runner, so this never touches real
// data.
import QtQuick
import Quickshell
import "ui"
import "Check.js" as Check

ShellRoot {
  id: root

  property int _attempts: 0

  Service {
    id: service

    onStatusChanged: {
      if (service.status === "ready") root.onReady();
    }
  }

  // onReady waits out Service's own real hello-time _checkWhatsNew
  // call (the demo's fresh install has no seen version, so that one
  // leaves the hint off and records the running version as seen)
  // before this test seeds its own old seen version, so the two never
  // race over the same store row.
  function onReady(): void {
    startupSettleTimer.restart();
  }

  // _seedOldSeenVersion runs once Service's own hello-time check has
  // settled, so the first _checkWhatsNew call below has something
  // real to raise the hint for: a fresh install's own empty seen
  // version never shows it at all (see WhatsNew.shouldShowHint).
  function _seedOldSeenVersion(): void {
    service.request("whatsNew.setSeenVersion", { version: "0.0.1" }, function(error) {
      if (error) return Check.fail("setup: whatsNew.setSeenVersion failed: " + JSON.stringify(error));
      root.checkFirstCheckRaisesTheHint();
    });
  }

  // checkFirstCheckRaisesTheHint runs the real post-hello check once
  // more, against the old seen version just seeded, and waits for the
  // hint to come up.
  function checkFirstCheckRaisesTheHint(): void {
    service._checkWhatsNew();
    root._attempts = 0;
    root._pollFirstCheck();
  }

  function _pollFirstCheck(): void {
    if (service.showUpdateHint) return root.checkReconnectKeepsTheHint();

    root._attempts++;
    if (root._attempts >= 100) return Check.fail("the update hint never came up for an older seen version");

    pollTimer.restart();
  }

  // checkReconnectKeepsTheHint simulates the reconnect this bug is
  // about: _checkWhatsNew runs again, now against the version it just
  // recorded as seen (itself), so shouldShowHint alone would say no -
  // but the hint must stay up regardless, since it is already showing.
  // reconnectSettleTimer gives its round trip time to land before the
  // final check, so this catches the callback flipping the flag back
  // off, not just its value at the instant the call was made.
  function checkReconnectKeepsTheHint(): void {
    service._checkWhatsNew();
    reconnectSettleTimer.restart();
  }

  function _finish(): void {
    if (!service.showUpdateHint) return Check.fail("a reconnect's own check switched the update hint back off");

    console.log("PASS UpdateHint");
    Qt.exit(0);
  }

  Timer {
    id: startupSettleTimer
    interval: 300
    onTriggered: root._seedOldSeenVersion()
  }

  Timer {
    id: pollTimer
    interval: 20
    onTriggered: root._pollFirstCheck()
  }

  Timer {
    id: reconnectSettleTimer
    interval: 300
    onTriggered: root._finish()
  }

  Timer {
    running: true
    interval: 20000
    onTriggered: Check.fail("timed out before the update hint check finished")
  }
}
