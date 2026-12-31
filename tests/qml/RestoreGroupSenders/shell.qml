// A group chat restored when the panel is recreated loads its messages
// before the conversation list says it is a group. Its sender names must
// still show once the list arrives, whichever of the two lands first:
// a review found them hidden, so one member's message read as another's.
import QtQuick
import Quickshell
import "ui/controllers"
import "Check.js" as Check

ShellRoot {
  id: root

  // FakeList is a conversation list that knows g1 only once loaded.
  component FakeList: QtObject {
    property bool loaded: false

    signal railItemsChanged()

    function findConversation(id: string): var {
      return loaded && id === "g1" ? { id: "g1", kind: "group", title: "Team", members: 3 } : null;
    }

    function load(): void {
      loaded = true;
      railItemsChanged();
    }
  }

  // FakeService answers messages.list with two members' messages, at once
  // or only when release() is called.
  component FakeService: QtObject {
    property string status: "ready"
    property var uiState: ({ activeId: "g1", pane: "conversation" })
    property var accounts: []
    property bool deferPage: false
    property var pending: []

    signal event(string name, var data)

    function request(method: string, params: var, callback: var): void {
      if (method !== "messages.list") return callback(null, { members: [] });

      const page = { hasMore: false, messages: [root.message("m2", "bob", 2), root.message("m1", "alice", 1)] };
      if (deferPage) pending.push(() => callback(null, page));
      else callback(null, page);
    }

    function release(): void {
      for (const send of pending.splice(0)) send();
    }
  }

  // message is one incoming group message from sender.
  function message(id: string, sender: string, minute: int): var {
    return { id: id, conversationId: "g1", senderId: sender, senderName: sender, text: id, outgoing: false, status: "received", created: 1_800_000_000_000 + minute * 60_000 };
  }

  FakeList { id: listFirstPage }
  FakeService { id: pageFirstService }
  ConversationController { id: pageFirst; service: pageFirstService; listController: listFirstPage }

  FakeList { id: listFirstList }
  FakeService { id: listFirstService; deferPage: true }
  ConversationController { id: listFirst; service: listFirstService; listController: listFirstList }

  // namesShown fails unless both loaded rows show their sender.
  function namesShown(controller: var, label: string): bool {
    const shown = controller.annotations.map((a) => !!(a && a.showSender));
    if (shown.length === 2 && shown[0] && shown[1]) return true;

    Check.fail(label + ": sender names shown = " + JSON.stringify(shown) + ", want [true,true]");
    return false;
  }

  function run(): void {
    listFirstPage.load();
    if (!root.namesShown(pageFirst, "page loaded before the list")) return;

    listFirstList.load();
    listFirstService.release();
    if (!root.namesShown(listFirst, "list loaded before the page")) return;

    console.log("PASS RestoreGroupSenders");
    Qt.exit(0);
  }

  Timer {
    running: true
    interval: 50
    onTriggered: root.run()
  }
}
