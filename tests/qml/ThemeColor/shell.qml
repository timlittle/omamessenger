// Checks Theme.senderColor and Theme.accountColor spread across their
// own palette even when Omarchy's own accent colour is achromatic
// (grey, hslHue -1): rotating a negative hue with plain "%" stays
// negative in JavaScript, and Qt.hsla clamps a negative hue to 0, so
// every index used to land on the same muted red. This test's own
// root environment's default accent (Commons/Color.qml's "#cacccc")
// is already grey, so no fake colour needs to be set up for it.
import QtQuick
import Quickshell
import "ui/theme"
import "Check.js" as Check

ShellRoot {
  id: root

  function run(): void {
    const senderHues = [];
    for (let i = 0; i < Theme.senderPaletteSize; i++) {
      senderHues.push(Theme.senderColor(i).hslHue);
    }
    const distinctSenderHues = new Set(senderHues.map((h) => h.toFixed(3)));
    if (distinctSenderHues.size < Theme.senderPaletteSize)
      return Check.fail("senderColor gave only " + distinctSenderHues.size + " distinct hues across " + Theme.senderPaletteSize + " indices: " + JSON.stringify(senderHues));

    const accountHues = [];
    for (let i = 0; i < Theme.accountPaletteSize; i++) {
      accountHues.push(Theme.accountColor(i).hslHue);
    }
    const distinctAccountHues = new Set(accountHues.map((h) => h.toFixed(3)));
    if (distinctAccountHues.size < Theme.accountPaletteSize)
      return Check.fail("accountColor gave only " + distinctAccountHues.size + " distinct hues across " + Theme.accountPaletteSize + " indices: " + JSON.stringify(accountHues));

    console.log("PASS ThemeColor");
    Qt.exit(0);
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.run()
  }
}
