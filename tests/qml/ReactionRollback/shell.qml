// A failed messages.react must roll back the optimistic chip update
// react() applied before the helper's reply came back, the same
// pattern Commands.EditMessage already uses for a failed edit: show
// the change at once, undo it if the service refuses, rather than
// leaving a chip on screen the service never actually recorded.
import QtQuick
import Quickshell
import "ui/controllers"
import "Check.js" as Check

ShellRoot {
  id: root

  QtObject {
    id: service

    property string status: "ready"
    property var uiState: ({})
    property var accounts: []
    property var reactPending: null

    signal event(string name, var data)

    function request(method: string, params: var, callback: var): void {
      if (method === "messages.list") {
        callback(null, { hasMore: false, messages: [
          { id: "m1", conversationId: "c1", senderId: "s1", senderName: "Alex", text: "hi",
            outgoing: false, status: "received", created: 0, reactions: [{ emoji: "👍", count: 1, mine: false }] }
        ] });
        return;
      }
      if (method === "messages.react") {
        service.reactPending = callback;
        return;
      }
      callback(null, {});
    }
  }

  ConversationController {
    id: conversationController
    service: service
  }

  ReactionsController {
    id: reactionsController
    service: service
    conversation: conversationController
  }

  function run(): void {
    conversationController.open({ id: "c1", title: "Alex" });
    stepper.retry(root.waitForLoaded);
  }

  function waitForLoaded(): void {
    const m = conversationController.messages.get(0);
    if (!m || m.id !== "m1") {
      stepper.attempts++;
      if (stepper.attempts >= 50) return Check.fail("the message never loaded");
      return stepper.retry(root.waitForLoaded);
    }
    root.checkRollback();
  }

  function checkRollback(): void {
    const before = conversationController.messages.get(0).reactions;

    reactionsController.react("m1", "❤️");
    const optimistic = conversationController.messages.get(0).reactions;
    if (optimistic === before) return Check.fail("react() did not apply an optimistic update at all");

    if (!service.reactPending) return Check.fail("messages.react was never called");
    service.reactPending({ code: -32603, message: "internal error" }, null);

    const after = conversationController.messages.get(0).reactions;
    if (after !== before)
      return Check.fail("a failed messages.react left the optimistic chip update in place: before=" + before + " after=" + after);
    if (!reactionsController.lastError) return Check.fail("a failed messages.react did not report lastError");

    console.log("PASS ReactionRollback");
    Qt.exit(0);
  }

  Stepper {
    id: stepper
    name: "ReactionRollback"
    intervalMs: 50
    deadlineMs: 10000
    onTimeout: () => Check.fail("timed out before the checks finished")
    startFn: root.run
  }
}
