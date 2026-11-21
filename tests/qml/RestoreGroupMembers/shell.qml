// A group conversation restored at startup (Service.uiState.activeId,
// from before the panel was last destroyed) must load its own members
// for the @-mention picker the same way opening it fresh does: a
// report found _restore() skipping that call entirely, leaving the
// picker empty until the chat was closed and reopened.
import QtQuick
import Quickshell
import "ui/controllers"
import "Check.js" as Check

ShellRoot {
  id: root

  property var membersRequests: []

  QtObject {
    id: service

    property string status: "ready"
    property var uiState: ({ activeId: "g1", pane: "conversation" })
    property var accounts: []

    signal event(string name, var data)

    function request(method: string, params: var, callback: var): void {
      if (method === "conversations.members") {
        root.membersRequests.push(params.conversationId);
        callback(null, { members: [{ id: "u1", name: "Alice" }] });
        return;
      }
      if (method === "messages.list") {
        callback(null, { hasMore: false, messages: [] });
        return;
      }
      callback(null, {});
    }
  }

  QtObject {
    id: listController

    function findConversation(id: string): var {
      return id === "g1" ? { id: "g1", kind: "group", title: "Team", members: 3 } : null;
    }
  }

  ConversationController {
    id: conversationController
    service: service
    listController: listController
  }

  function run(): void {
    // service is bound at creation, so onServiceChanged and
    // Component.onCompleted both fire _restore() once each here (an
    // existing, unrelated duplication); only that conversations.members
    // was asked for g1 at all is this test's own concern.
    if (!root.membersRequests.includes("g1"))
      return Check.fail("a restored group conversation did not load its members: " + JSON.stringify(root.membersRequests));
    if (conversationController.groupMembers.length !== 1 || conversationController.groupMembers[0].name !== "Alice")
      return Check.fail("groupMembers was not populated from the restored load: " + JSON.stringify(conversationController.groupMembers));

    console.log("PASS RestoreGroupMembers");
    Qt.exit(0);
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.run()
  }
}
