// Checks StickerView only asks media.fetch for a sticker it can
// actually download: one with no fileName (a Lottie or webm sticker
// this UI can only ever show as its emoji or thumbnail) must never
// emit wanted() at all, since every such request would be answered
// with nothing, over and over, each time it scrolls into view.
import QtQuick
import Quickshell
import "ui/components"
import "Check.js" as Check

ShellRoot {
  id: root

  property int fetchableWantedCount: 0
  property int unfetchableWantedCount: 0

  StickerView {
    id: fetchable
    sticker: ({ emoji: "😀", fileName: "sticker.webp" })
    onWanted: root.fetchableWantedCount++
  }

  StickerView {
    id: unfetchable
    sticker: ({ emoji: "😀" })
    onWanted: root.unfetchableWantedCount++
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.check()
  }

  function check(): void {
    if (root.fetchableWantedCount !== 1) {
      return Check.fail("a sticker with a fileName asked media.fetch " + root.fetchableWantedCount + " times on show, want 1");
    }
    if (root.unfetchableWantedCount !== 0) {
      return Check.fail("a sticker with no fileName asked media.fetch anyway: " + root.unfetchableWantedCount + " times");
    }

    // Toggling visibility is the real trigger in a recycled list
    // delegate (see onVisibleChanged): the unfetchable sticker must
    // stay silent every time, not just on its first show.
    unfetchable.visible = false;
    unfetchable.visible = true;
    if (root.unfetchableWantedCount !== 0) {
      return Check.fail("a sticker with no fileName asked media.fetch again on re-show: " + root.unfetchableWantedCount + " times");
    }

    console.log("PASS StickerView");
    Qt.exit(0);
  }
}
