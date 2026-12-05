// Checks the fix for an unbounded stderr line: HelperProcess.qml used
// to keep a helper's stderr line verbatim in detail and in its own
// console.info call, with no size cap, so a single huge line (the
// helper caps nothing of its own today, and SplitParser itself buffers
// a whole line before onRead ever fires, however long it is - there is
// no Quickshell-side limit either) could grow the shell's JS heap and
// its own log output without bound. ui/lib/LogLine.js's own
// truncateLogLine is proven exhaustively in
// tests/unit/logline.test.cjs; this only checks the wiring: a real
// stderr line from the real fake-build helper (its fixed
// "OmaMessenger helper <version> started" line, logged once on every
// startup) actually passes through it and lands in detail bounded to
// maxLogLineLength, set here well under that real line's own length.
import QtQuick
import Quickshell
import "ui/service" as Service
import "Check.js" as Check

ShellRoot {
  id: root

  Service.HelperProcess {
    id: helper
    // Comfortably shorter than "OmaMessenger helper <version> started",
    // so the real startup line is certain to need truncating.
    maxLogLineLength: 10
  }

  Stepper {
    id: stepper
    name: "HelperProcess"
    deadlineMs: 20000
    onTimeout: () => Check.fail("timed out waiting for the helper's startup line")
    startFn: root.waitForDetail
  }

  // waitForDetail retries until the helper's real startup line has
  // reached detail, then checks it was bounded rather than kept whole.
  function waitForDetail(): void {
    if (helper.detail === "") { stepper.retry(root.waitForDetail); return; }

    if (helper.detail.length !== 10 + " …[truncated]".length) {
      Check.fail("detail was not bounded to maxLogLineLength: length=" + helper.detail.length + " detail=" + JSON.stringify(helper.detail));
      return;
    }
    if (!helper.detail.endsWith("[truncated]")) {
      Check.fail("a truncated line did not carry the truncation marker: " + JSON.stringify(helper.detail));
      return;
    }

    stepper.pass();
  }
}
