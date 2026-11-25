// message.open (Enter) on the highlighted message used to fall
// straight into MediaController.openMedia for a link preview or a
// poll, trying media.fetch plus an external open on media neither
// kind actually has a file for. A link preview now opens its own real
// link the same way a click on the card does; a poll does nothing,
// the same as a click on the bubble itself does nothing without
// picking a specific option.
import QtQuick
import Quickshell
import "ui/controllers"
import "Check.js" as Check

ShellRoot {
  id: root

  property var mediaFetchCalls: []
  property var openedLinks: []

  QtObject {
    id: service

    property string status: "ready"
    property var uiState: ({})
    property var accounts: []

    signal event(string name, var data)

    function request(method: string, params: var, callback: var): void {
      if (method === "messages.list") {
        callback(null, { hasMore: false, messages: [root.currentMessage] });
        return;
      }
      if (method === "media.fetch") {
        root.mediaFetchCalls.push(params.messageId);
        callback({ code: -32603, message: "internal error" }, null);
        return;
      }
      callback(null, {});
    }
  }

  // currentMessage is swapped between checks; messages.list above
  // always answers with whatever it currently holds. The preview's own
  // url names the same page as the text's own link with its query
  // reordered, the reported bug's exact shape: Enter must still open
  // the text's own link (see Links.previewTarget), not the preview's.
  property var currentMessage: ({
    id: "m1", conversationId: "c1", senderId: "s1", senderName: "Alex",
    text: "see https://example.com/page?a=1&b=2",
    outgoing: false, status: "received", created: 0,
    media: { kind: "link", url: "https://example.com/page?b=2&a=1", title: "A page" }
  })

  ConversationController {
    id: conversationController
    service: service

    onLinksRequested: (urls) => { root.openedLinks = urls; }
  }

  function run(): void {
    conversationController.open({ id: "c1", title: "Alex" });
    stepper.retry(root.waitForLinkMessageLoaded);
  }

  function waitForLinkMessageLoaded(): void {
    if (conversationController.messages.count !== 1) {
      stepper.attempts++;
      if (stepper.attempts >= 50) return Check.fail("the link-preview message never loaded");
      return stepper.retry(root.waitForLinkMessageLoaded);
    }
    root.checkEnterOpensTheLinkPreview();
  }

  function checkEnterOpensTheLinkPreview(): void {
    if (conversationController.highlightedId !== "m1") return Check.fail("setup: m1 is not highlighted");

    conversationController.run("message.open");
    if (JSON.stringify(root.openedLinks.map((u) => u.url)) !== '["https://example.com/page?a=1&b=2"]')
      return Check.fail("message.open on a link preview did not open the message's own link: " + JSON.stringify(root.openedLinks));
    if (root.openedLinks[0].suspicious)
      return Check.fail("message.open flagged the message's own link suspicious: " + JSON.stringify(root.openedLinks));
    if (root.mediaFetchCalls.length !== 0)
      return Check.fail("message.open on a link preview called media.fetch: " + JSON.stringify(root.mediaFetchCalls));

    root.checkEnterOnAPollDoesNothing();
  }

  function checkEnterOnAPollDoesNothing(): void {
    root.currentMessage = {
      id: "m2", conversationId: "c1", senderId: "s1", senderName: "Alex", text: "[Poll]",
      outgoing: false, status: "received", created: 1,
      media: { kind: "poll", poll: { question: "Pizza?", options: [{ id: "a", text: "Yes", votes: 0 }] } }
    };
    conversationController.open({ id: "c1", title: "Alex" });
    stepper.attempts = 0;
    root.waitForPollMessageLoaded();
  }

  function waitForPollMessageLoaded(): void {
    const m = conversationController.messages.get(0);
    if (!m || m.id !== "m2") {
      stepper.attempts++;
      if (stepper.attempts >= 50) return Check.fail("the poll message never loaded");
      return stepper.retry(root.waitForPollMessageLoaded);
    }

    root.openedLinks = [];
    conversationController.run("message.open");
    if (root.openedLinks.length !== 0)
      return Check.fail("message.open on a poll opened a link: " + JSON.stringify(root.openedLinks));
    if (root.mediaFetchCalls.length !== 0)
      return Check.fail("message.open on a poll called media.fetch: " + JSON.stringify(root.mediaFetchCalls));

    console.log("PASS OpenHighlightedMedia");
    Qt.exit(0);
  }

  Stepper {
    id: stepper
    name: "OpenHighlightedMedia"
    intervalMs: 50
    deadlineMs: 10000
    onTimeout: () => Check.fail("timed out before the checks finished")
    startFn: root.run
  }
}
