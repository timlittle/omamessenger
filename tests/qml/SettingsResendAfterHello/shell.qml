// settings.apply is sent after every successful hello, not only when
// the bar widget's own settings change: the helper keeps settings in
// memory only, so a restarted one runs on its defaults until Service
// resends them. _sayHello is the one place every hello, including
// after a restart, runs through, so this drives it directly against
// the real demo helper rather than racing a real process restart
// (which this fake build cannot repeat safely against the same data
// directory). readReceipts is applySettings' own observable side
// effect: set synchronously from whatever _lastSettings last held,
// with no round trip to wait for.
import QtQuick
import Quickshell
import "ui"
import "Check.js" as Check

ShellRoot {
  id: root

  Service {
    id: service

    onStatusChanged: {
      if (service.status === "ready") root.onReady();
    }
  }

  function onReady(): void {
    service.applySettings({ readReceipts: false });
    if (service.readReceipts) return Check.fail("applySettings did not turn readReceipts off");

    // Simulate the drift a restarted helper (back to its own factory
    // default) would otherwise leave uncorrected: the bug this guards
    // against is _sayHello never resending the remembered settings.
    service.readReceipts = true;

    service._sayHello();
    stepper.retry(root.waitForResend);
  }

  function waitForResend(): void {
    if (!service.readReceipts) return root.succeed();

    stepper.attempts++;
    if (stepper.attempts >= stepper.maxAttempts)
      return Check.fail("settings were never resent after _sayHello: readReceipts is still " + service.readReceipts);
    stepper.retry(root.waitForResend);
  }

  function succeed(): void {
    console.log("PASS SettingsResendAfterHello");
    Qt.exit(0);
  }

  Stepper {
    id: stepper
    name: "SettingsResendAfterHello"
    intervalMs: 50
    deadlineMs: 15000
    onTimeout: () => Check.fail("timed out before the checks finished")
  }
}
