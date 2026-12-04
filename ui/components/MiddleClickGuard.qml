import QtQuick

// MiddleClickGuard swallows a middle-click's unbounded Wayland
// primary-selection paste, which Ctrl+V's own routing cannot
// intercept (see docs/decisions.md). Drop as a direct child of the
// field it guards; left and right clicks pass through untouched.
//
// A plain middle click is swallowed below by a MouseArea, the
// topmost item over the field. That MouseArea is never reached for a
// middle click chorded with a button the field already holds (left
// pressed first, then middle): once a field grabs the mouse for its
// own button, Qt delivers every later press and release for that
// grab straight to the field, bypassing stacking order and this
// guard's own MouseArea entirely. middleTap closes that gap: its
// `parent` is set to the field, not left as this guard's own child,
// so it is one of the field's own attached handlers and still sees
// the button while the field holds the grab. It flips the field
// read-only for as long as the middle button is physically down,
// whatever the pointer does meanwhile - the one condition Qt's own
// native primary-selection paste checks before it runs - then
// restores it once the real release has been delivered.
Item {
  id: root

  anchors.fill: parent

  // _field is the guarded field itself, read as var since Item has no
  // readOnly property for qmllint to check members against (the same
  // reason AccountSetup.qml's own Loader.item properties are var).
  property var _field: root.parent
  // _wasReadOnly is the field's own readOnly value, restored once the
  // release that triggered the block has finished being handled.
  property bool _wasReadOnly: false

  // _restore puts the field's own readOnly value back, deferred so it
  // still reads true for the native release handling the press
  // blocked, not only up to the moment this handler fires.
  function _restore(): void {
    if (root._field) root._field.readOnly = root._wasReadOnly;
  }

  MouseArea {
    objectName: "middleClickArea"
    anchors.fill: parent
    acceptedButtons: Qt.MiddleButton
    onPressed: (mouse) => { mouse.accepted = true; }
  }

  // middleTap used to be a TapHandler, but TapHandler's default
  // gesturePolicy cancels the tap - pressed goes false, restoring
  // writability - the moment the pointer passes the drag threshold,
  // while the middle button is still physically down. PointHandler
  // has no such gesture recognition: its point tracks press/release
  // regardless of movement or leaving the field's bounds, which is
  // exactly what guarding a still-held button needs.
  //
  // acceptedButtons is Qt.AllButtons, not just the middle one: a
  // middle press chorded with a button the field already holds can
  // land outside the field's own bounds - the pointer carried there
  // by an earlier left-drag before middle ever went down - and a
  // handler that only accepts the middle button is never given the
  // chance to engage with the point at all until it already holds a
  // grab on it, which (unlike the already-grabbed-field case the
  // first fix covered) it does not yet have the first time a button
  // other than middle starts the gesture. Accepting every button lets
  // this handler's own point start tracking on the very first press,
  // always made inside the field the ordinary way, so it is already
  // grabbed and kept informed of every later press or release of
  // another button, wherever the pointer ends up, by the time middle
  // comes into it.
  //
  // What actually sets the field read-only is narrower than "any
  // button down", on purpose: toggling readOnly, in either direction,
  // clears any text selection a plain left-drag just made (checked by
  // hand against this exact Qt build - not merely moving the cursor;
  // the selection itself is gone), so doing that on every ordinary
  // click would break select-then-type and select-then-copy for every
  // field this guard protects. point.pressedButtons - the buttons
  // actually down on the point right now, independent of which one
  // the handler itself was first grabbed by - decides it instead:
  // read-only turns on only once Qt.MiddleButton joins the held set,
  // and off again once it leaves it, leaving a left-only (or right-
  // only) gesture untouched throughout.
  PointHandler {
    id: middleTap
    objectName: "middleTap"
    parent: root.parent
    target: null
    acceptedButtons: Qt.AllButtons
    acceptedDevices: PointerDevice.Mouse

    // _middleHeld is whether Qt.MiddleButton was part of the point's
    // own pressedButtons the last time this ran, so a change is acted
    // on exactly once rather than on every unrelated point update.
    property bool _middleHeld: false

    // _setMiddleHeld applies a new middleHeld reading: sets the field
    // read-only the instant middle joins the held set, and restores it
    // once it leaves - covering both a real release and the point
    // simply ending (losing its grab) while middle was still down.
    function _setMiddleHeld(middleHeld: bool): void {
      if (middleHeld === middleTap._middleHeld) return;

      middleTap._middleHeld = middleHeld;
      if (!root._field) return;
      if (middleHeld) {
        root._wasReadOnly = root._field.readOnly;
        root._field.readOnly = true;
        return;
      }
      Qt.callLater(root._restore);
    }

    onPointChanged: middleTap._setMiddleHeld((point.pressedButtons & Qt.MiddleButton) !== 0)
    onActiveChanged: {
      if (!active) middleTap._setMiddleHeld(false);
    }
  }
}
