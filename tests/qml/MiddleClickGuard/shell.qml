// Checks MiddleClickGuard.qml, the shared child every editable field
// drops in to swallow a middle-click's unbounded Wayland
// primary-selection paste (see docs/decisions.md).
//
// A security review found the guard's own MouseArea closes only a
// plain middle click: pressing left first inside a field, so the
// field itself grabs the mouse, then middle while left is still held
// sends that chorded press and release straight to the field - Qt's
// own hit-test stacking is bypassed entirely for a point a field
// already holds the grab on, so a sibling MouseArea like the guard's
// own is never reached. The fix adds middleTap, a PointHandler whose
// `parent` is reassigned to the guarded field itself rather than left
// on the guard: an attached handler of the field is still part of the
// field's own event handling even while the field holds the grab, so
// it keeps seeing a middle press and flips the field read-only for as
// long as the button stays down, whatever the pointer does meanwhile
// - unlike a TapHandler, which cancels (and restores writability) the
// moment the pointer passes the drag threshold, even with the button
// still physically held.
//
// The offscreen platform has no primary selection to paste (Qt
// reports supportsSelection() as false there) and this harness's own
// synthetic mouse events cannot represent two mouse buttons held at
// once at all - QtQuickTest's TestCase.mousePress loses the first
// button's state as soon as a second one is pressed, confirmed by
// hand against this same build (see docs/decisions.md) - so the
// chorded press itself cannot be driven here. What this test checks
// instead: middleTap is wired to the field, not the guard, which is
// the one property that decides whether it is still reachable once a
// field holds the grab; with the guard's own MouseArea disabled - the
// same thing a field's grab does to it in the chorded case - a middle
// press and release still flips the field read-only and back, exactly
// as it must when that MouseArea is bypassed for real, including
// through a drag past the threshold and outside the field's own
// bounds; and that a plain middle click and normal left-click
// selection and typing are all unaffected by the fix. A real Wayland
// session is the only place the chorded case itself can be confirmed
// (see docs/decisions.md).
import QtQuick
import QtQuick.Controls
import QtTest
import Quickshell
import "ui/components"
import "Check.js" as Check

ShellRoot {
  id: root

  FloatingWindow {
    id: win
    implicitWidth: 300
    implicitHeight: 100
    visible: true

    TextField {
      id: field
      objectName: "field"
      anchors.fill: parent
      selectByMouse: true
      text: "hello world"

      MiddleClickGuard {}
    }
  }

  TestCase {
    id: t
    when: false
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.run()
  }

  // run checks the guard's wiring, normal left-click selection and
  // typing, a plain middle click, then the read-only toggle once the
  // guard's own MouseArea is disabled - the same gap a field's own
  // grab leaves open in the chorded case.
  function run(): void {
    const tap = Check.find(field, "middleTap");
    if (!tap) return Check.fail("MiddleClickGuard's PointHandler was not found (give it objectName: \"middleTap\")");
    if (tap.parent !== field) return Check.fail("middleTap is attached to the guard, not the field - it would stop seeing a middle press the moment the field holds the grab");

    field.forceActiveFocus();
    t.mousePress(field, 5, 15, Qt.LeftButton);
    t.mouseMove(field, 80, 15);
    t.mouseRelease(field, 80, 15, Qt.LeftButton);
    if (field.selectedText !== "hello world") return Check.fail("left-click drag selection no longer works: " + JSON.stringify(field.selectedText));

    t.keyClick(Qt.Key_A);
    if (field.text !== "a") return Check.fail("typing over a selection no longer works: " + JSON.stringify(field.text));

    const before = field.text;
    t.mouseClick(field, 40, 15, Qt.MiddleButton);
    if (field.text !== before) return Check.fail("a plain middle click changed the field's text: " + JSON.stringify(field.text));
    if (field.readOnly) return Check.fail("the field is still read-only after a plain middle click");

    const guardArea = Check.find(field, "middleClickArea");
    if (!guardArea) return Check.fail("MiddleClickGuard's own MouseArea was not found");
    guardArea.enabled = false;

    t.mousePress(field, 40, 15, Qt.MiddleButton);
    if (!field.readOnly) return Check.fail("the field is not read-only while the middle button is down once the guard's MouseArea is bypassed - the paste it blocks would still run");
    t.mouseRelease(field, 40, 15, Qt.MiddleButton);
    if (!field.readOnly) return Check.fail("the field stopped being read-only before the release it was meant to guard was delivered");

    Qt.callLater(() => {
      if (field.readOnly) return Check.fail("the field never went back to writable after the middle release");
      root._checkDrag(guardArea);
    });
  }

  // _checkDrag presses middle, moves past the drag threshold and well
  // outside the field's own bounds, and checks read-only holds the
  // whole time - the gap a cancel-on-drag TapHandler used to leave open.
  function _checkDrag(guardArea): void {
    t.mousePress(field, 40, 15, Qt.MiddleButton);
    t.mouseMove(field, 80, 15);
    // The restore a cancelled tap triggers runs via Qt.callLater, not
    // synchronously, so give the event loop a turn before checking -
    // the same deferral the bug relies on to slip past the button
    // still being held.
    Qt.callLater(() => root._checkDragStillHeld(guardArea));
  }

  function _checkDragStillHeld(guardArea): void {
    if (!field.readOnly) return Check.fail("moving past the drag threshold while middle is held made the field writable again");

    t.mouseMove(field, 500, 500);
    Qt.callLater(() => root._checkDragOutsideBounds(guardArea));
  }

  function _checkDragOutsideBounds(guardArea): void {
    if (!field.readOnly) return Check.fail("moving the pointer outside the field's bounds while middle is held made the field writable again");

    t.mouseRelease(field, 500, 500, Qt.MiddleButton);
    Qt.callLater(() => {
      if (field.readOnly) return Check.fail("the field never went back to writable after a dragged middle release");
      guardArea.enabled = true;
      const beforeType = field.text;
      t.keyClick(Qt.Key_B);
      if (field.text !== beforeType + "b") return Check.fail("typing no longer works after a dragged middle release: " + JSON.stringify(field.text));
      root.pass();
    });
  }

  function pass(): void {
    console.log("PASS MiddleClickGuard");
    Qt.exit(0);
  }
}
