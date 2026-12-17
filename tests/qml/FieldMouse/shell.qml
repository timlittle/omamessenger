// Checks FieldMouse.qml, the shared child every editable field drops
// in so a mouse press or release is never delivered to the field's
// own TextInput/TextEdit mouse handling - the handling where Qt 6
// pastes the Wayland primary selection on a middle-button release
// (see docs/decisions.md). The previous design (MiddleClickGuard)
// toggled the field's own readOnly for as long as middle was held;
// a security review found that toggling readOnly back off makes Qt
// re-check canPaste(), itself another unbounded, in-process read of
// the clipboard offer - the same class of problem the toggle existed
// to stop. FieldMouse never touches readOnly at all: it is a plain
// MouseArea, a child of the field, accepting every button, that
// implements click, drag, double- and triple-click and shift-click
// itself through the field's own public API (positionAt,
// cursorPosition, select, selectWord, selectAll, moveCursorSelection),
// so the field's own mousePressEvent/mouseReleaseEvent never run for
// any button at all - not just middle, and not just the chorded case
// the old design needed three follow-up fixes to close.
//
// What this checks: a plain click places the cursor with no
// selection; a left-drag selects the dragged range; a double-click
// selects the word under it; shift+click extends the selection from
// the caret; typing right after a click still works; a plain middle
// press and release changes neither the text nor readOnly; and
// readOnly - watched throughout every one of those, with a spy - never
// changes at all, for any of them, since FieldMouse has no code path
// that writes it.
//
// What this cannot check offscreen: the offscreen platform has no
// primary selection to paste in the first place, and this harness's
// synthetic mouse events cannot hold two buttons down at once (see the
// git history's own earlier notes on this limitation) - both already
// true of every paste-related test in this project. What replaces
// that here is structural, not behavioural: FieldMouse's own
// MouseArea accepts every button (not just middle), which is what
// actually keeps the field from ever grabbing the mouse for any
// button in the first place, closing the three chorded-case gaps the
// old PointHandler design needed separate fixes for, by construction
// rather than by tracking each one by hand.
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
    implicitHeight: 160
    visible: true

    Column {
      anchors.fill: parent

      TextField {
        id: field
        objectName: "field"
        width: 300
        height: 40
        text: "hello world"

        FieldMouse {}
      }

      TextArea {
        id: area
        objectName: "area"
        width: 300
        height: 80
        text: "first line\nsecond line"

        FieldMouse {}
      }

      // scroller holds a tall TextArea in a short viewport, the shape of
      // the composer, so a drag past its bottom edge has to auto-scroll.
      Flickable {
        id: scroller
        objectName: "scroller"
        width: 300
        height: 40
        clip: true
        contentWidth: width
        contentHeight: tall.height

        TextArea {
          id: tall
          width: 300
          text: "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten"

          FieldMouse {}
        }
      }
    }
  }

  TestCase {
    id: t
    when: false
  }

  // _readOnlyChanges counts every readOnlyChanged signal field fires,
  // from the moment this test starts - FieldMouse must never trigger one.
  property int _readOnlyChanges: 0
  Connections {
    target: field
    function onReadOnlyChanged() { root._readOnlyChanges++ }
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.run()
  }

  // run checks the shared pieces first (that FieldMouse exists and
  // owns every button), then each interaction in turn.
  function run(): void {
    const fm = Check.find(field, "fieldMouseArea")
    if (!fm) return Check.fail("FieldMouse's own MouseArea was not found (give it objectName: \"fieldMouseArea\")")
    if (fm.acceptedButtons !== Qt.AllButtons) return Check.fail("fieldMouseArea does not accept every button - a middle press chorded with another button could still reach the field")

    root._checkClickPlacesCursor()
  }

  // _checkClickPlacesCursor confirms a plain click moves the cursor
  // into the clicked word with no selection.
  function _checkClickPlacesCursor(): void {
    field.text = "hello world"
    field.cursorPosition = 0
    field.deselect()

    t.mouseClick(field, 25, 20, Qt.LeftButton)
    if (field.selectedText !== "") return Check.fail("a single click selected text instead of placing the cursor: " + JSON.stringify(field.selectedText))
    if (field.cursorPosition <= 0 || field.cursorPosition >= field.text.length)
      return Check.fail("a single click did not move the cursor into the clicked word: " + field.cursorPosition)

    root._checkDragSelects()
  }

  // _checkDragSelects confirms a left-press-drag-release selects the
  // dragged range.
  function _checkDragSelects(): void {
    field.text = "hello world"
    field.deselect()

    // Drag to the end of the text itself, not a fixed x: font metrics
    // differ between machines.
    const endX = field.positionToRectangle(field.text.length).x + 2
    t.mousePress(field, 5, 20, Qt.LeftButton)
    t.mouseMove(field, endX, 20)
    t.mouseRelease(field, endX, 20, Qt.LeftButton)
    if (field.selectedText !== "hello world") return Check.fail("left-click drag selection did not select the dragged range: " + JSON.stringify(field.selectedText))

    root._checkTypingAfterClick()
  }

  // _checkTypingAfterClick confirms typing right after a click (which
  // left a selection) replaces that selection, the same way it always did.
  function _checkTypingAfterClick(): void {
    field.forceActiveFocus()
    t.keyClick(Qt.Key_A)
    if (field.text !== "a") return Check.fail("typing over a selection no longer works: " + JSON.stringify(field.text))

    root._checkDoubleClickSelectsWord()
  }

  // _checkDoubleClickSelectsWord confirms a double-click selects the
  // word under the pointer.
  function _checkDoubleClickSelectsWord(): void {
    field.text = "hello world"
    field.deselect()

    t.mouseDoubleClickSequence(field, 25, 20, Qt.LeftButton)
    if (field.selectedText !== "hello") return Check.fail("double-click did not select the word under the cursor: " + JSON.stringify(field.selectedText))

    root._checkShiftClickExtends()
  }

  // _checkShiftClickExtends confirms shift+click extends the selection
  // from the caret to the clicked point, rather than starting a new one.
  function _checkShiftClickExtends(): void {
    field.text = "hello world"
    field.cursorPosition = 0
    field.deselect()

    t.mouseClick(field, 5, 20, Qt.LeftButton)
    const before = field.cursorPosition
    t.mouseClick(field, 80, 20, Qt.LeftButton, Qt.ShiftModifier)
    if (field.selectionStart !== Math.min(before, field.cursorPosition) || field.selectionEnd !== Math.max(before, field.cursorPosition))
      return Check.fail("shift+click did not extend the selection from the caret: " + JSON.stringify(field.selectedText))

    root._checkTripleClickSelectsLine()
  }

  // _checkTripleClickSelectsLine confirms a triple click on the
  // multi-line field selects only the clicked line, not the whole text.
  function _checkTripleClickSelectsLine(): void {
    area.text = "first line\nsecond line"
    area.cursorPosition = 0
    area.deselect()

    t.mouseClick(area, 20, 10, Qt.LeftButton)
    t.mouseClick(area, 20, 10, Qt.LeftButton)
    t.mouseClick(area, 20, 10, Qt.LeftButton)
    if (area.selectedText !== "first line") return Check.fail("a triple click on a multi-line field selected " + JSON.stringify(area.selectedText) + ", want the clicked line only")

    root._checkDragPastEdgeScrolls()
  }

  // _checkDragPastEdgeScrolls drags from the top of a scrolled field to
  // just past its viewport's bottom edge and holds there: the viewport
  // must scroll on its own, the way a native drag-select does.
  function _checkDragPastEdgeScrolls(): void {
    scroller.contentY = 0
    t.mousePress(tall, 10, 5, Qt.LeftButton)
    t.mouseMove(tall, 10, scroller.height - 2)
    root._dragScrollWaits = 0
    root._waitForDragScroll()
  }

  // _dragScrollWaits counts polls while the auto-scroll timer runs.
  property int _dragScrollWaits: 0

  // _waitForDragScroll polls until the viewport has scrolled, then
  // releases the drag.
  function _waitForDragScroll(): void {
    if (scroller.contentY > 0) {
      t.mouseRelease(tall, 10, scroller.height - 2, Qt.LeftButton)
      return root._checkPlainMiddleClick()
    }
    if (++root._dragScrollWaits >= 50) {
      t.mouseRelease(tall, 10, scroller.height - 2, Qt.LeftButton)
      return Check.fail("dragging to the viewport's bottom edge never scrolled it")
    }
    dragScrollPoll.start()
  }

  Timer {
    id: dragScrollPoll
    interval: 20
    onTriggered: root._waitForDragScroll()
  }

  // _checkPlainMiddleClick confirms a plain middle press and release
  // changes neither the field's text nor its readOnly value.
  function _checkPlainMiddleClick(): void {
    field.text = "hello world"
    const before = field.text

    t.mousePress(field, 40, 20, Qt.MiddleButton)
    if (field.readOnly) return Check.fail("a middle press set readOnly - FieldMouse must never touch it, see the file comment above")
    t.mouseRelease(field, 40, 20, Qt.MiddleButton)
    if (field.text !== before) return Check.fail("a plain middle click changed the field's text: " + JSON.stringify(field.text))
    if (field.readOnly) return Check.fail("a middle release left the field read-only")

    root._checkReadOnlyNeverChanged()
  }

  // _checkReadOnlyNeverChanged confirms readOnlyChanged never fired at
  // all across every check above - the strongest form of "FieldMouse
  // never toggles it", stronger than sampling the value at a few points.
  function _checkReadOnlyNeverChanged(): void {
    if (root._readOnlyChanges !== 0) return Check.fail("readOnly changed " + root._readOnlyChanges + " time(s) across the checks above; FieldMouse must never write it at all")

    root.pass()
  }

  function pass(): void {
    console.log("PASS FieldMouse")
    Qt.exit(0)
  }
}
