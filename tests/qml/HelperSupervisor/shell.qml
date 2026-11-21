// Drives ui/service/HelperProcess.qml's own start()/stop() against the
// real fake-build helper process, checking three crash/restart bugs.
// Each check reaches the exact precondition the bug describes rather
// than racing the real process's own exit timing (which this harness's
// fake helper cannot repeat many times over without a stale-data
// quirk of its own, re-adding the same seeded accounts and crashing):
// _stopping and _startAfterStop are read directly, the only way to
// observe this supervisor's own state machine from outside it, since
// neither is surfaced any other way. Sending the helper a line that is
// not valid JSON makes it close the connection and exit 0 on its own
// (see docs/api.md), the one real "crash" this test needs for the
// restart-cancellation check.
import QtQuick
import Quickshell
import "ui/service" as Service
import "Check.js" as Check

ShellRoot {
  id: root

  Service.HelperProcess {
    id: helper
  }

  Stepper {
    id: stepper
    name: "HelperSupervisor"
    deadlineMs: 20000
    onTimeout: () => Check.fail("timed out before the checks finished")
    startFn: root.waitReady
  }

  function waitReady(): void {
    if (helper.status === "ready") return root.checkStartThenStopWhileExiting();
    stepper.retry(root.waitReady);
  }

  // checkStartThenStopWhileExiting reaches start()'s own "still
  // running" guard directly: _stopping is set as a stop() already in
  // progress would leave it, with the real process genuinely still
  // running underneath (nothing has asked it to stop yet). start()
  // then queues a restart for after that exit, exactly the bug's own
  // precondition; the real stop() that follows must cancel it.
  function checkStartThenStopWhileExiting(): void {
    helper._stopping = true;
    helper.start();
    if (helper._startAfterStop !== true)
      return Check.fail("start() while _stopping did not queue a restart, so this check no longer reaches the precondition it means to guard");

    helper.stop();
    if (helper._startAfterStop !== false)
      return Check.fail("stop() left a queued restart in place after a start() arrived mid-stop");

    // The real process is only asked to exit here, not confirmed dead
    // yet; give it a moment before the next check needs it to be
    // genuinely not running.
    waitForRealExitTimer.start();
  }

  Timer {
    id: waitForRealExitTimer
    interval: 500
    onTriggered: root.checkStopWithNoProcessRunning()
  }

  // checkStopWithNoProcessRunning: the process stopped by the previous
  // check is not running by now (nothing re-started it); stop() called
  // again here must not latch _stopping, or a later crash would be
  // mistaken for this deliberate stop and never restarted.
  function checkStopWithNoProcessRunning(): void {
    helper.stop();
    if (helper._stopping !== false)
      return Check.fail("stop() with no process running left _stopping latched, so a later crash would not restart");

    helper.start();
    root.waitReadyAgain();
  }

  function waitReadyAgain(): void {
    if (helper.status === "ready") return root.checkStopDuringBackoff();
    stepper.retry(root.waitReadyAgain);
  }

  // checkStopDuringBackoff crashes the helper, then stops it while the
  // restart timer is still counting down (the shortest delay is 1 s),
  // and waits well past every delay this policy ever uses on an early
  // crash (1 s or 3 s) to confirm the restart never fires.
  function checkStopDuringBackoff(): void {
    helper.write("not json");
    stopDuringBackoffTimer.start();
  }

  Timer {
    id: stopDuringBackoffTimer
    interval: 100
    onTriggered: {
      helper.stop();
      afterBackoffStopTimer.start();
    }
  }

  Timer {
    id: afterBackoffStopTimer
    interval: 1500
    onTriggered: root.verifyNoRestartAfterBackoffStop()
  }

  function verifyNoRestartAfterBackoffStop(): void {
    if (helper.status !== "stopped")
      return Check.fail("helper restarted after stop() during the restart backoff, status=" + helper.status);

    stepper.pass();
  }
}
