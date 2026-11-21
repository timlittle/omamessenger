// Checks that ConversationController tells the helper again which
// conversation is open and whether the window is active once the
// helper's status comes back to "ready": a helper that crashed and
// restarted starts over with nobody's focus recorded (see Ingest.Looked
// in backend/internal/app/ingest.go), so without this, a chat the user
// never closed stays wrongly treated as unwatched after the restart.
// Also checks the wiring between a message flood and the highlighted
// message: applyMessage moves the highlight off a row the capped
// timeline just evicted, rather than leaving it pointing at a message
// that is no longer loaded (see MessageTimeline.upsert and
// tests/unit/timeline.test.cjs for the capping decision itself). Also
// checks that a typing event's own name reaches the header subtitle
// exactly as given.
import QtQuick
import Quickshell
import "ui/controllers"
import "ui/lib/Timeline.js" as Timeline
import "Check.js" as Check

ShellRoot {
  id: root

  // fakeService records every ui.setFocus call's params, emits event()
  // the way the real service does for a typing notification, and lets
  // the test flip status to simulate the helper restarting.
  QtObject {
    id: fakeService

    property string status: "ready"
    property var focusCalls: []
    property var uiState: ({})
    property var accounts: []

    // event mirrors the real service's own signal: ConversationController
    // listens to it with a Connections block the same way it would for
    // the real helper, so the test can simulate a typing notification
    // just by emitting it directly.
    signal event(string name, var data)

    // messages.list requests are queued, not answered, so a test can
    // resolve them by hand, in whatever order it wants, to reproduce
    // a reply arriving after the conversation it was for is no longer
    // open. Every other request (marking read, …) is dropped, since
    // no other check here needs it answered at all.
    property var pendingList: []

    function request(method: string, params: var, callback: var): void {
      if (method === "ui.setFocus") fakeService.focusCalls.push(params);
      else if (method === "messages.list") fakeService.pendingList.push(callback);
    }
  }

  ConversationController {
    id: conversationController
    service: fakeService
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.run()
  }

  // run opens a conversation, then simulates the helper crashing and
  // coming back, and checks the controller told it again who is looking.
  function run(): void {
    conversationController.open({ id: "chat-1" });
    conversationController.setWindowActive(true);
    fakeService.focusCalls = [];

    fakeService.status = "starting";
    fakeService.status = "ready";

    if (fakeService.focusCalls.length === 0) {
      Check.fail("ui.setFocus was not resent once the helper came back to ready");
      return;
    }

    const last = fakeService.focusCalls[fakeService.focusCalls.length - 1];
    if (last.conversationId !== "chat-1" || last.windowActive !== true) {
      Check.fail("ui.setFocus after restart carried " + JSON.stringify(last) + ", want chat-1/true");
      return;
    }

    if (!root.checkFloodMovesHighlightOffAnEvictedRow()) return;
    if (!root.checkTypingNameRendersPlainly()) return;
    if (!root.checkReconnectReloadDropsStaleReply()) return;
    if (!root.checkRemovingTheHighlightedMessageMovesTheHighlight()) return;

    console.log("PASS ConversationController");
    Qt.exit(0);
  }

  // checkRemovingTheHighlightedMessageMovesTheHighlight reproduces
  // deleting the one message the keyboard highlight was sitting on:
  // without moving the highlight off it, nothing stays highlighted at
  // all, and r/e/d/Enter do nothing until the next j/k. Returns false,
  // having already called Check.fail, on the first thing that does
  // not hold.
  function checkRemovingTheHighlightedMessageMovesTheHighlight(): bool {
    conversationController.open({ id: "chat-1" });
    conversationController.applyMessage(root.message("rm0", 0));
    conversationController.applyMessage(root.message("rm1", 1));
    conversationController.resetHighlight();
    if (conversationController.highlightedId !== "rm1") {
      return Check.fail("setup: resetHighlight did not land on the newest message: got " + conversationController.highlightedId);
    }

    fakeService.event("message.removed", { conversationId: "chat-1", messageId: "rm1" });
    if (conversationController.highlightedId === "rm1") {
      return Check.fail("removing the highlighted message left the highlight dangling on it");
    }
    if (conversationController.highlightedId !== "rm0") {
      return Check.fail("removing the highlighted message did not move it to the newest message left: got " + conversationController.highlightedId);
    }

    return true;
  }

  // checkReconnectReloadDropsStaleReply reproduces a helper restart's
  // own reload (onStatusChanged's "ready" handler) replying after the
  // conversation has since switched away: it must drop that stale
  // page, the same way opening a conversation already guards its own
  // loadInitial, rather than splicing chat-1's reload into whatever
  // conversation is open by the time it lands. Returns false, having
  // already called Check.fail, on the first thing that does not hold.
  function checkReconnectReloadDropsStaleReply(): bool {
    fakeService.pendingList = [];
    conversationController.open({ id: "chat-1" });
    fakeService.pendingList.shift()(null, { hasMore: false, messages: [root.message("c1-0", 0)] });

    fakeService.status = "starting";
    fakeService.status = "ready";
    if (fakeService.pendingList.length !== 1) {
      return Check.fail("the reconnect's own reload did not start a fresh messages.list request");
    }
    const staleReload = fakeService.pendingList.shift();

    conversationController.open({ id: "chat-2" });
    fakeService.pendingList.shift()(null, { hasMore: false, messages: [root.message("c2-0", 0)] });

    const idsBeforeStaleReply = root.idsOf(conversationController.timeline);
    staleReload(null, { hasMore: true, historyUnavailable: true, messages: [root.message("stale-1", 1)] });

    const idsAfterStaleReply = root.idsOf(conversationController.timeline);
    if (idsAfterStaleReply !== idsBeforeStaleReply) {
      return Check.fail("a stale reconnect reload for chat-1 changed chat-2's own loaded messages: " + idsAfterStaleReply);
    }
    if (conversationController.hasMore !== false || conversationController.historyUnavailable !== false) {
      return Check.fail("a stale reconnect reload overwrote hasMore/historyUnavailable for the conversation actually open");
    }

    return true;
  }

  // message is a minimal message with id and created time, for chat-1.
  function message(id: string, created: int): var {
    return { id: id, conversationId: "chat-1", senderId: "s", senderName: "S", text: id, outgoing: false, status: "received", created: created };
  }

  // idsOf joins a timeline's own loaded message ids, in order.
  function idsOf(tl: var): string {
    const out = [];
    for (let i = 0; i < tl.model.count; i++) out.push(tl.model.get(i).id);
    return out.join(",");
  }

  // checkFloodMovesHighlightOffAnEvictedRow reproduces a user's
  // highlight sitting on the one message loaded when a conversation is
  // opened, then a flood of Timeline.MAX_LOADED_ROWS further live
  // messages arriving - exactly enough to age that first message past
  // the capped timeline's own cap. applyMessage must move the highlight
  // to whatever is newest once its own row falls out, rather than leave
  // it pointing at a message that is no longer loaded. Returns false,
  // having already called Check.fail, on the first thing that does not
  // hold.
  function checkFloodMovesHighlightOffAnEvictedRow(): bool {
    conversationController.open({ id: "chat-1" });
    conversationController.applyMessage(root.message("m0", 0));
    conversationController.resetHighlight();
    if (conversationController.highlightedId !== "m0") {
      return Check.fail("setup: resetHighlight did not land on the only loaded message: got " + conversationController.highlightedId);
    }

    const cap = Timeline.MAX_LOADED_ROWS;
    for (let i = 1; i <= cap; i++) {
      conversationController.applyMessage(root.message("m" + i, i));
    }

    if (conversationController.highlightedId === "m0") {
      return Check.fail("a message flood should have aged the highlighted row out of the capped timeline and moved the highlight off it");
    }
    if (conversationController.highlightedId !== "m" + cap) {
      return Check.fail("the highlight should have moved to the newest loaded message the moment its own row fell out: got " + conversationController.highlightedId + ", want m" + cap);
    }

    return true;
  }

  // checkTypingNameRendersPlainly confirms the header subtitle shows a
  // typing indicator's own name exactly as the event gives it, even a
  // bare, self-chosen name such as a group member's own push name.
  // Returns false, having already called Check.fail, on the first
  // thing that does not hold.
  function checkTypingNameRendersPlainly(): bool {
    conversationController.open({ id: "chat-1" });

    fakeService.event("typing", { conversationId: "chat-1", name: "Mum", active: true });
    if (conversationController.subtitle !== "Mum is typing…") {
      return Check.fail("typing subtitle = " + conversationController.subtitle + ", want Mum is typing…");
    }

    fakeService.event("typing", { conversationId: "chat-1", name: "Alex", active: true });
    if (conversationController.subtitle !== "Alex is typing…") {
      return Check.fail("typing subtitle = " + conversationController.subtitle + ", want Alex is typing…");
    }

    fakeService.event("typing", { conversationId: "chat-1", name: "Alex", active: false });
    if (conversationController.subtitle === "Alex is typing…") {
      return Check.fail("typing stopped but the subtitle still shows it");
    }

    return true;
  }
}
