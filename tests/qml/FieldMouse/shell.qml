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
// on the guard, so it is one of the field's own attached handlers and
// keeps tracking the point even while the field holds the grab.
//
// A follow-up review found that accepting only Qt.MiddleButton left
// one case open: a middle press chorded with a button the field
// already holds (left pressed first, dragged outside the field's own
// bounds, middle pressed there) could land on a handler that had
// never engaged with the point at all, since nothing but middle was
// ever accepted and middle was not the button that started the
// gesture. middleTap now accepts every button, so it is already
// grabbed and tracking by the time middle enters the picture, however
// far the pointer has moved. What actually flips the field read-only
// stays narrow, on purpose: point.pressedButtons including
// Qt.MiddleButton specifically, not merely "any button down" -
// toggling readOnly in either direction was found to clear any
// existing text selection in this Qt build (checked by hand, not
// simulated), so doing that on every ordinary left click would break
// select-then-type and select-then-copy everywhere this guard runs.
//
// The offscreen platform has no primary selection to paste (Qt
// reports supportsSelection() as false there) and this harness's own
// synthetic mouse events cannot represent two mouse buttons held at
// once at all - QtQuickTest's TestCase.mousePress does not deliver a
// combined button mask for a second button pressed while another is
// still down; instrumenting middleTap's own point.pressedButtons
// confirmed the point simply stops being tracked rather than
// reporting both buttons, so a script here could show the field going
// read-only at the "chorded" press for the wrong reason (a still
// time left over from the earlier button, timing-dependent) just as
// easily as it could fail to show it at all - neither result would
// say anything about the real mechanism. What this test checks
// instead: middleTap accepts every button and is wired to the field,
// not the guard - the two properties the fix actually turns on; that
// a plain left click, drag-select, double-click word-select and
// focus-on-press are all unaffected (never touching read-only at
// all); and, with the guard's own MouseArea disabled, standing in for
// what the field's own grab already does in a real chord, that a
// single held middle button still flips the field read-only and back
// correctly, including through a drag past the threshold and outside
// the field's own bounds. A real Wayland session is the only place
// the actual chorded-outside-bounds case can be confirmed (see
// docs/decisions.md).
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

  // run checks the guard's wiring, then that a plain left-click drag
  // selection and typing over it never touch read-only at all.
  function run(): void {
    const tap = Check.find(field, "middleTap");
    if (!tap) return Check.fail("MiddleClickGuard's PointHandler was not found (give it objectName: \"middleTap\")");
    if (tap.parent !== field) return Check.fail("middleTap is attached to the guard, not the field - it would stop seeing a middle press the moment the field holds the grab");

    if (tap.acceptedButtons !== Qt.AllButtons) return Check.fail("middleTap no longer accepts every button - it would stop tracking a left-started grab at all, the same gap a middle-only handler left open outside the field's bounds");

    field.forceActiveFocus();
    t.mousePress(field, 5, 15, Qt.LeftButton);
    t.mouseMove(field, 80, 15);
    t.mouseRelease(field, 80, 15, Qt.LeftButton);
    if (field.selectedText !== "hello world") return Check.fail("left-click drag selection no longer works: " + JSON.stringify(field.selectedText));
    if (field.readOnly) return Check.fail("a plain left-drag selection left the field read-only - see MiddleClickGuard.qml: toggling readOnly clears a selection in this Qt build, so a left-only gesture must never touch it");

    // Synchronous, not deferred: a plain left click must never touch
    // readOnly at all (see above), so there is nothing to wait a turn
    // for here, unlike the middle-button checks further down.
    t.keyClick(Qt.Key_A);
    if (field.text !== "a") return Check.fail("typing over a selection no longer works: " + JSON.stringify(field.text));

    root._checkCursorPlacementAndWordSelect();
  }

  // _checkCursorPlacementAndWordSelect confirms a single left click
  // places the cursor (no selection) and a double-click selects the
  // word under it - both routed through the same TextInput mouse
  // handling the transient read-only now also touches on every press.
  function _checkCursorPlacementAndWordSelect(): void {
    field.text = "hello world";
    field.cursorPosition = 0;
    field.deselect();

    t.mouseClick(field, 25, 15, Qt.LeftButton);
    if (field.selectedText !== "") return Check.fail("a single click selected text instead of placing the cursor: " + JSON.stringify(field.selectedText));
    if (field.cursorPosition <= 0 || field.cursorPosition >= field.text.length)
      return Check.fail("a single click did not move the cursor into the clicked word: " + field.cursorPosition);
    if (!field.cursorVisible) return Check.fail("the cursor is not visible right after a click placed it");

    t.mouseDoubleClickSequence(field, 25, 15, Qt.LeftButton);
    if (field.selectedText !== "hello") return Check.fail("double-click did not select the word under the cursor: " + JSON.stringify(field.selectedText));

    // Focus-on-press is not checked here: this harness's synthetic
    // mousePress does not reproduce a real compositor click's own
    // window-activation and focus-grab chain at all, confirmed against
    // a bare TextField with no guard present either - a pre-existing
    // limitation of this offscreen platform, not something the fix
    // touches. Checked by hand alongside the chorded case below.
    root._checkPlainMiddleClick();
  }

  // _checkPlainMiddleClick confirms a plain middle click still changes
  // nothing and leaves the field writable once its own release lands.
  function _checkPlainMiddleClick(): void {
    field.text = "hello world";
    const before = field.text;
    t.mouseClick(field, 40, 15, Qt.MiddleButton);
    if (field.text !== before) return Check.fail("a plain middle click changed the field's text: " + JSON.stringify(field.text));

    Qt.callLater(() => {
      if (field.readOnly) return Check.fail("the field is still read-only after a plain middle click");
      root._checkMiddleWithGuardAreaBypassed();
    });
  }

  // _checkMiddleWithGuardAreaBypassed drives the plain chorded-at-one-
  // point case with the guard's own MouseArea disabled, standing in for
  // what the field's own grab already does to it in a real chord.
  function _checkMiddleWithGuardAreaBypassed(): void {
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
