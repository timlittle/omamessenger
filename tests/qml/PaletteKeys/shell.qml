// Checks the fix for the command palette losing keys once it is
// summoned over another overlay: Navigation.js's keyContext used to
// check the photo viewer (and account setup, the health check report,
// "What's new") before the palette, so once both were open the context
// stayed "viewer" and Escape closed the viewer instead of the palette
// that was actually on top and listening. This drives real key events
// through the same routeKey dispatch Panel.qml uses (Navigation.
// buildState, Keymap.match, then whichever controller owns the
// action), wired to the real WindowController and PhotoViewerController
// against a scripted fake service, so it proves the wiring, not
// Navigation.js's own precedence table (covered exhaustively in
// tests/unit/navigation.test.cjs).
import QtQuick
import QtTest
import Quickshell
import "ui/controllers"
import "ui/lib/Keymap.js" as Keymap
import "ui/lib/Navigation.js" as Navigation
import "Check.js" as Check

ShellRoot {
  id: root

  QtObject {
    id: service

    property var accounts: []
    property var services: []
    property var uiState: ({})
    property var pendingAuth: null
    property string status: "ready"
    property string detail: ""
    property int unreadTotal: 0

    function start(): void {}
    function installHelper(): void {}
    function quit(): void {}

    // request answers conversations.list with the one chat this test
    // needs, so the palette's "conversations" mode has something to
    // list, and messages.list with its one photo message so the viewer
    // has something to show.
    function request(method: string, params: var, callback: var): void {
      if (method === "conversations.list") {
        callback(null, { conversations: [{ id: "c1", title: "Alex", service: "whatsapp", lastActivity: 100, unread: 0 }] });
        return;
      }

      if (method === "messages.list") {
        callback(null, { hasMore: false, messages: [
          { id: "m1", conversationId: "c1", senderId: "s1", senderName: "Alex", text: "[Photo]",
            outgoing: false, status: "received", created: Date.now(), media: { kind: "photo", width: 400, height: 300 } }
        ] });
        return;
      }

      callback(null, {});
    }
  }

  ListController {
    id: listController
    service: service
  }

  ConversationController {
    id: conversationController
    service: service
    listController: listController
    photoViewer: photoViewerController
  }

  PhotoViewerController {
    id: photoViewerController
    conversation: conversationController
  }

  WindowController {
    id: windowController
    service: service
    listController: listController
    conversationController: conversationController
    photoViewerController: photoViewerController
  }

  // routeKey is the same dispatch Panel.qml's own routeKey runs: compute
  // the context from the real controllers' state, match the key, then
  // let whichever controller owns the action run it.
  function routeKey(key: int, modifiers: int, text: string): bool {
    const state = Navigation.buildState({
      service: service, windowController: windowController, photoViewerController: photoViewerController,
      listController: listController, conversationController: conversationController
    });
    const context = Navigation.keyContext(state);
    const action = Keymap.match(context, key, modifiers, text);
    if (!action) return false;

    const controllers = [conversationController, windowController];
    const owner = controllers.find((c) => c.handles(action));
    if (!owner) return false;

    owner.run(action);
    return true;
  }

  FloatingWindow {
    id: win
    implicitWidth: 500
    implicitHeight: 400
    visible: true

    Item {
      id: keyArea
      anchors.fill: parent
      focus: true

      Keys.onPressed: event => {
        if (root.routeKey(event.key, event.modifiers, event.text)) event.accepted = true
      }
    }
  }

  TestCase {
    id: t
    when: false
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.start()
  }

  function start(): void {
    conversationController.open({ id: "c1", accountId: "a1", service: "whatsapp", remoteId: "r1",
      kind: "direct", title: "Alex", members: 0, preview: "", muted: false, unread: 0, lastActivity: Date.now() });
    photoViewerController.show("m1");
    if (!photoViewerController.viewerOpen) return Check.fail("setup: the photo viewer did not open");

    root.checkCtrlKOpensThePaletteOverTheViewer();
  }

  // checkCtrlKOpensThePaletteOverTheViewer confirms the palette can
  // still be summoned while the viewer is open (this part already
  // worked, since palette.conversations is a global action).
  function checkCtrlKOpensThePaletteOverTheViewer(): void {
    t.keyClick(Qt.Key_K, Qt.ControlModifier);
    if (!windowController.paletteOpen) return Check.fail("Ctrl+K did not open the palette over the viewer");
    if (!photoViewerController.viewerOpen) return Check.fail("setup: opening the palette closed the viewer");

    root.checkEscapeClosesThePaletteNotTheViewer();
  }

  // checkEscapeClosesThePaletteNotTheViewer is the fix itself: with
  // both the palette and the viewer open, Escape must close the
  // palette, which is on top and listening, not fall through to the
  // viewer underneath it.
  function checkEscapeClosesThePaletteNotTheViewer(): void {
    t.keyClick(Qt.Key_Escape);
    if (windowController.paletteOpen) return Check.fail("Escape did not close the palette");
    if (!photoViewerController.viewerOpen) return Check.fail("Escape closed the viewer instead of just the palette");

    root.checkEscapeNowClosesTheViewer();
  }

  // checkEscapeNowClosesTheViewer confirms the palette's own close did
  // not also eat the viewer's turn: a second Escape, with the palette
  // already gone, closes the viewer as usual.
  function checkEscapeNowClosesTheViewer(): void {
    t.keyClick(Qt.Key_Escape);
    if (photoViewerController.viewerOpen) return Check.fail("a second Escape did not close the viewer once the palette was gone");

    console.log("PASS PaletteKeys");
    Qt.exit(0);
  }
}
