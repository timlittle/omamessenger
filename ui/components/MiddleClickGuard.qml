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
// read-only for the instant of the release - the one condition Qt's
// own native primary-selection paste checks before it runs - then
// restores it once that release has been delivered.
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

  TapHandler {
    id: middleTap
    objectName: "middleTap"
    parent: root.parent
    acceptedButtons: Qt.MiddleButton
    acceptedDevices: PointerDevice.Mouse
    onPressedChanged: {
      if (!root._field) return;
      if (pressed) {
        root._wasReadOnly = root._field.readOnly;
        root._field.readOnly = true;
        return;
      }
      Qt.callLater(root._restore);
    }
  }
}
