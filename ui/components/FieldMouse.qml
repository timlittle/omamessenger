import QtQuick

// FieldMouse drives every mouse interaction a text field needs - click,
// drag-select, double- and triple-click, shift-click, scrolling past
// an edge - itself, through the field's own public API, rather than
// letting the field's own TextInput/TextEdit mouse handling run at
// all. That handling is where Qt 6 pastes the Wayland primary
// selection on a middle-button release: an unbounded, in-process
// clipboard read with no size or time limit of its own (see
// docs/decisions.md). A child MouseArea here, accepting every button,
// is hit-tested before the field no matter which button is pressed
// first or held alongside another - Qt Quick only consults stacking
// order on a fresh press, and once this MouseArea has the grab for a
// point every later press, move and release for it comes straight
// here too - so the field's own mousePressEvent/mouseReleaseEvent
// never run for any button, chorded or not, and native middle-click
// paste can never start. Drop as a direct child of the field it
// drives; left and right clicks keep working, mapped onto the field's
// own selection API, and the mouse wheel is left untouched so
// scrolling still passes through to whatever scrolls the field.
Item {
  id: root

  anchors.fill: parent

  // field is the TextInput/TextEdit (or a subclass: Ui.TextField,
  // TextArea) this drives. A plain var: they share positionAt, select,
  // selectWord, selectAll, moveCursorSelection and cursorPosition, but
  // have no common QML type to declare a typed property against.
  property var field: root.parent

  // rightClicked reports a right press's character position, for a
  // caller with its own right-click behaviour (the composer's own
  // spelling picker); nothing else happens on a right click.
  signal rightClicked(int position)

  // _selectCharacters and _selectWords are moveCursorSelection's own
  // mode values, as plain ints: TextInput and TextEdit each declare an
  // identically-valued enum under a different type name, and naming
  // either one here would tie this file to whichever field it guards.
  readonly property int _selectCharacters: 0
  readonly property int _selectWords: 1

  // _multiline is true for a TextEdit (TextArea): only TextEdit reports
  // lineCount, which is what a triple click's "select the line" below
  // needs to tell a multi-line field from a single-line one.
  readonly property bool _multiline: root.field && root.field.lineCount !== undefined

  // _clickCount is how many left presses have landed close together in
  // place and time so far: 1 places the caret, 2 selects a word, 3 (or
  // more) selects a line, or the whole field on a single-line one.
  property int _clickCount: 0
  property real _lastPressX: 0
  property real _lastPressY: 0
  property real _lastPressAt: 0
  // _anchor is the left press's own character position: a drag extends
  // the selection from here to wherever the pointer moves, whichever
  // way that is, by resetting the cursor there before every extension.
  property int _anchor: 0

  // _doubleClickIntervalMs and _clickDistance are fixed stand-ins for
  // Qt.styleHints.mouseDoubleClickInterval/startDragDistance: qmllint
  // cannot see either member on the plain QObject it types styleHints
  // as, so reading them live would fail the project's zero-warning
  // gate. Qt's own platform defaults sit well inside these.
  readonly property int _doubleClickIntervalMs: 500
  readonly property real _clickDistance: 10

  // _isSameGesture says whether a new press at (x, y) continues the
  // same multi-click as the last one, by timing and distance, so a
  // slow or far-apart pair of clicks counts as two separate single
  // clicks instead of a double-click.
  function _isSameGesture(x: real, y: real): bool {
    const elapsed = Date.now() - root._lastPressAt
    return elapsed <= root._doubleClickIntervalMs
      && Math.abs(x - root._lastPressX) < root._clickDistance
      && Math.abs(y - root._lastPressY) < root._clickDistance
  }

  // _lineRange returns [start, end) of the line pos sits in, for a
  // triple click's "select the line" on a multi-line field.
  function _lineRange(pos: int): var {
    const text = root.field.text
    const start = text.lastIndexOf("\n", pos - 1) + 1
    const lineBreak = text.indexOf("\n", pos)
    return [start, lineBreak === -1 ? text.length : lineBreak]
  }

  // _selectForClick applies what count left clicks at pos select: a
  // caret and nothing else (1), the word under it (2), or a line - the
  // whole field on a single-line one - (3 or more).
  function _selectForClick(count: int, pos: int): void {
    if (count <= 1) {
      root.field.cursorPosition = pos
      return
    }
    if (count === 2) {
      root.field.cursorPosition = pos
      root.field.selectWord()
      return
    }
    if (root._multiline) {
      const range = root._lineRange(pos)
      root.field.select(range[0], range[1])
      return
    }
    root.field.selectAll()
  }

  // _flickableAncestor finds the nearest ancestor that behaves like a
  // Flickable (a contentY to scroll and a contentHeight to scroll
  // within), walking up from the field itself; null outside one. Duck-
  // typed on those two properties, not a QtQuick.Flickable type check,
  // since a TextArea inside a ScrollView sits inside that control's own
  // implicit Flickable, not a Flickable this file ever declares itself.
  function _flickableAncestor(): var {
    let item = root.field.parent
    while (item) {
      if (item.contentY !== undefined && item.contentHeight !== undefined) return item
      item = item.parent
    }
    return null
  }

  // _updateAutoScroll starts or stops autoScrollTimer depending on
  // whether localY, a drag's current position in the field's own
  // coordinates, now sits within edgeBand of the top or bottom of a
  // scrollable ancestor - the same "keep scrolling while the pointer
  // stays past the edge" a native drag-to-select gives for free.
  function _updateAutoScroll(localY: real): void {
    const flickable = root._multiline ? root._flickableAncestor() : null
    if (!flickable) { autoScrollTimer.stop(); return }

    // Compare against the visible viewport, not the field: a tall field
    // inside a scroller is taller than what shows of it.
    const viewY = root.mapToItem(flickable, 0, localY).y
    const edgeBand = 16
    if (viewY < edgeBand) {
      autoScrollTimer.flickable = flickable
      autoScrollTimer.step = -4
      autoScrollTimer.start()
    } else if (viewY > flickable.height - edgeBand) {
      autoScrollTimer.flickable = flickable
      autoScrollTimer.step = 4
      autoScrollTimer.start()
    } else {
      autoScrollTimer.stop()
    }
  }

  // autoScrollTimer nudges flickable's contentY by step on every tick
  // while a drag stays past the field's own top or bottom edge.
  Timer {
    id: autoScrollTimer
    interval: 16
    repeat: true
    property var flickable: null
    property real step: 0

    onTriggered: {
      if (!autoScrollTimer.flickable) { autoScrollTimer.stop(); return }
      const max = Math.max(0, autoScrollTimer.flickable.contentHeight - autoScrollTimer.flickable.height)
      autoScrollTimer.flickable.contentY = Math.max(0, Math.min(max, autoScrollTimer.flickable.contentY + autoScrollTimer.step))
    }
  }

  MouseArea {
    id: area
    objectName: "fieldMouseArea"
    anchors.fill: parent
    acceptedButtons: Qt.AllButtons
    hoverEnabled: true
    cursorShape: Qt.IBeamCursor
    preventStealing: true

    onPressed: mouse => {
      if (mouse.button === Qt.RightButton) {
        root.rightClicked(root.field.positionAt(mouse.x, mouse.y))
        return
      }
      if (mouse.button !== Qt.LeftButton) return // middle, and anything else: swallowed, nothing happens

      root.field.forceActiveFocus()
      const pos = root.field.positionAt(mouse.x, mouse.y)

      if (mouse.modifiers & Qt.ShiftModifier) {
        root._anchor = root.field.cursorPosition
        root.field.moveCursorSelection(pos, root._selectCharacters)
        root._clickCount = 0
        return
      }

      root._clickCount = root._isSameGesture(mouse.x, mouse.y) ? Math.min(root._clickCount + 1, 3) : 1
      root._lastPressX = mouse.x
      root._lastPressY = mouse.y
      root._lastPressAt = Date.now()
      root._anchor = pos
      root._selectForClick(root._clickCount, pos)
    }

    onPositionChanged: mouse => {
      if (!(mouse.buttons & Qt.LeftButton)) return

      const pos = root.field.positionAt(mouse.x, mouse.y)
      root.field.cursorPosition = root._anchor
      root.field.moveCursorSelection(pos, root._selectCharacters)
      root._updateAutoScroll(mouse.y)
    }

    onReleased: autoScrollTimer.stop()
    onCanceled: autoScrollTimer.stop()
  }
}
