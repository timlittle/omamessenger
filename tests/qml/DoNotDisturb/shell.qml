// Checks the fix for DoNotDisturb.check answering a second, concurrent
// call with a synchronous "false" instead of waiting on the one query
// already in flight: two notification.sound events landing within
// timeoutMs of each other used to have the second one skip the real
// check entirely, so a sound could play under do-not-disturb just
// because another notification's own check was still running. This
// never calls the real omarchy-shell (the query itself fails or times
// out in this sandbox, which is fine: the fix is about whether the
// second caller waits for the first's real answer, not what that
// answer is).
import QtQuick
import Quickshell
import "ui/service"
import "Check.js" as Check

ShellRoot {
  id: root

  property var calls: []

  DoNotDisturb {
    id: dnd
    timeoutMs: 100
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.start()
  }

  function start(): void {
    dnd.check((active) => root.calls.push(["cb1", active]));
    dnd.check((active) => root.calls.push(["cb2", active]));

    // The whole point of the fix: a second check() call made while
    // the first is still in flight must not be answered synchronously,
    // right here, before either callback has had a chance to run.
    if (root.calls.length !== 0)
      return Check.fail("the second check() was answered synchronously instead of waiting: " + JSON.stringify(root.calls));

    root._attempts = 0;
    root._poll();
  }

  property int _attempts: 0

  function _poll(): void {
    if (root.calls.length >= 2) return root._finish();

    root._attempts++;
    if (root._attempts >= 100) return Check.fail("the queued checks never both answered: " + JSON.stringify(root.calls));

    pollTimer.restart();
  }

  function _finish(): void {
    if (root.calls[0][1] !== root.calls[1][1])
      return Check.fail("the two checks got different answers for the same query: " + JSON.stringify(root.calls));

    console.log("PASS DoNotDisturb");
    Qt.exit(0);
  }

  Timer {
    id: pollTimer
    interval: 10
    onTriggered: root._poll()
  }

  Timer {
    running: true
    interval: 5000
    onTriggered: Check.fail("timed out: " + JSON.stringify(root.calls))
  }
}
