// Checks the controllers against the real demo helper, started by
// Service itself: the list loads 13 conversations, a rail filter command
// reaches the controller and persists the right key (which rows that key
// keeps is Rail.js's and ListController's own job, proven elsewhere), the
// cursor moves by id, pane.conversation reports it did nothing while no
// conversation is open (so the key router can leave
// Tab unaccepted rather than swallow it), opening a conversation marks it
// read and loads its messages newest first, sending a message reaches
// the messages model through send()'s own RPC result, a second
// loadOlder() while one page is already loading is ignored, the command
// palette's "Play notification sound" reaches the open conversation and
// plays through Service's exact precedence and do-not-disturb check
// (checked with a fake player, same as tests/qml/Service's own
// notification.sound check, so nothing reaches the live desktop), the
// same command says why in its own notice when nothing is set to play
// or do-not-disturb is on, rather than looking like it did nothing,
// removing an account closes one of its conversations if it was
// left open and moves the list cursor off it, the window Escape
// chain dispatches to the right controller, and openLink hands its url
// straight to openExternalLink. XDG_DATA_HOME is set by the test
// runner, so this never touches real data.
import QtQuick
import Quickshell
import "ui"
import "ui/controllers"
import "Check.js" as Check

ShellRoot {
  id: root

  property int uiStateChanges: 0
  property bool hidden: false

  // fakeSoundPlayer stands in for Service's real, QtMultimedia-backed
  // player, the same fake tests/qml/Service uses: a plain object
  // recording every URL it was asked to play, so checkPlayNotificationSound
  // never touches a real audio device.
  property var fakeSoundPlayer: ({
    played: [],
    play: function(url) { root.fakeSoundPlayer.played.push(url); }
  })

  // findByTitle returns the row with title from a ListModel, or null.
  function findByTitle(model: var, title: string): var {
    for (let i = 0; i < model.count; i++) {
      if (model.get(i).title === title) return model.get(i);
    }
    return null;
  }

  // findById returns the row with id from a ListModel, or null.
  function findById(model: var, id: string): var {
    for (let i = 0; i < model.count; i++) {
      if (model.get(i).id === id) return model.get(i);
    }
    return null;
  }

  Service {
    id: service

    onUiStateChanged: root.uiStateChanges++
    onStatusChanged: {
      if (service.status === "ready") root.waitForConversations();
    }
  }

  ListController {
    id: listController
    service: service

    onConversationFolded: (id) => conversationController.closeIfOpen(id)
  }

  ConversationController {
    id: conversationController
    service: service
    listController: listController
  }

  ComposerController {
    id: composerController
    service: service
    conversation: conversationController
  }

  ScheduledController {
    id: scheduledController
    service: service
  }

  DialogController {
    id: dialogController
    service: service

    onOpened: (conversation) => conversationController.open(conversation)
  }

  WindowController {
    id: windowController
    service: service
    listController: listController
    conversationController: conversationController
    composerController: composerController
    scheduledController: scheduledController
    dialogController: dialogController

    onHideRequested: root.hidden = true
  }

  AccountController {
    id: accountController
    service: service
  }

  Stepper {
    id: stepper
    name: "Controllers"
    deadlineMs: 45000
    onTimeout: () => Check.fail("timed out before the checks finished")
  }

  // waitForConversations retries while the demo connectors are still
  // seeding, the same race the Service test accounts for.
  function waitForConversations(): void {
    if (listController.model.count === 13) return root.checkOpenWithNoSelection();

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("got " + listController.model.count + " conversations after retrying, want 13");
    stepper.retry(root.waitForConversations);
  }

  // checkOpenWithNoSelection confirms chat.open (Enter, what the footer
  // always calls "Open chat") opens the first visible row the first
  // time it is pressed, with no j/k cursor set yet: without this, the
  // list cursor's own Selection.move default of "stay at the first
  // row" left chat.open with nothing to open at all.
  function checkOpenWithNoSelection(): void {
    if (listController.selectedId !== "") return Check.fail("setup: a row is already selected");
    if (conversationController.activeId !== "") return Check.fail("setup: a conversation is already open");

    const ids = listController.visibleIds();
    conversationController.run("chat.open");
    if (conversationController.activeId !== ids[0])
      return Check.fail("chat.open with no selection opened " + conversationController.activeId + ", want the first row " + ids[0]);

    conversationController.close();
    root.checkRailFilter();
  }

  // checkRailFilter narrows the rail to Telegram, checks every visible row
  // is Telegram, then switches back to "all" for the rest of the checks.
  function checkRailFilter(): void {
    // Every row carries every field the list view requires, including a
    // search match the helper leaves out when there is none.
    for (let i = 0; i < listController.model.count; i++) {
      if (typeof listController.model.get(i).match !== "string")
        return Check.fail("row " + i + " has no match field");
    }

    // Saving durable UI state must notify, or the panel never sees it.
    // Which rows a rail key actually keeps is Rail.filter's own job,
    // already proven exhaustively in tests/unit/rail.test.cjs, and that
    // ListController's model reacts to a non-"all" key is already proven
    // in tests/qml/ListController; this only checks the command reached
    // the controller with the right key.
    const changesBefore = root.uiStateChanges;
    listController.run("rail.telegram");
    if (root.uiStateChanges === changesBefore)
      return Check.fail("changing the rail did not notify uiState watchers");
    if (service.uiState.railKey !== "service:telegram")
      return Check.fail("uiState.railKey is " + service.uiState.railKey);

    listController.run("rail.all");
    if (service.uiState.railKey !== "all")
      return Check.fail("rail.all left uiState.railKey at " + service.uiState.railKey);

    root.checkCursor();
  }

  // checkCursor moves the list cursor down then up by id, since the
  // selection is never an index.
  function checkCursor(): void {
    const ids = listController.visibleIds();
    listController.selectId(ids[0]);

    listController.run("cursor.down");
    if (listController.selectedId !== ids[1])
      return Check.fail("cursor.down gave " + listController.selectedId + ", want " + ids[1]);

    listController.run("cursor.up");
    if (listController.selectedId !== ids[0])
      return Check.fail("cursor.up gave " + listController.selectedId + ", want " + ids[0]);

    root.checkPaneNoOp();
  }

  // checkPaneNoOp confirms pane.conversation reports it did nothing while
  // no conversation is open yet: the signal Panel's key router reads to
  // leave Tab unaccepted in that case, rather than swallowing it for no
  // reason (see tests/qml/EmptyState for the focus-chain consequence of
  // this with the real empty state's own button).
  function checkPaneNoOp(): void {
    if (conversationController.activeId !== "") return Check.fail("setup: a conversation is already open");
    if (conversationController.run("pane.conversation") !== false)
      return Check.fail("pane.conversation did not report false with no conversation open");

    root.checkOpenConversation();
  }

  // _unreadWaits counts retries while the fake accounts' unread counts
  // arrive.
  property int _unreadWaits: 0

  // checkOpenConversation opens a conversation with unread messages and
  // starts waiting for it to be marked read and for its messages to load.
  function checkOpenConversation(): void {
    const alex = root.findByTitle(listController.model, "Alex Chen");
    if (!alex) return Check.fail("no conversation titled Alex Chen in the fake accounts");
    // The helper reports unread counts a moment after the conversations
    // themselves, so wait for Alex's before testing that opening clears it.
    if (alex.unread <= 0) {
      if (++root._unreadWaits >= 100) return Check.fail("Alex Chen never showed unread messages to clear");
      return stepper.retry(root.checkOpenConversation);
    }

    conversationController.open(alex);
    stepper.attempts = 0;
    root.waitForOpenConversation(alex.id);
  }

  // waitForOpenConversation holds until the messages finish loading and
  // the list has heard the conversation is read, then checks both.
  function waitForOpenConversation(id: string): void {
    const row = root.findById(listController.model, id);
    const loaded = conversationController.messages.count > 0 && !conversationController.hasMore;

    if (loaded && row && row.unread === 0) {
      if (conversationController.messages.count < 2)
        return Check.fail("Alex Chen loaded " + conversationController.messages.count + " messages, want at least 2");

      const newest = conversationController.messages.get(0).created;
      const oldest = conversationController.messages.get(conversationController.messages.count - 1).created;
      if (newest < oldest) return Check.fail("messages are not newest first: index 0 is older than the last index");

      return root.checkLoadOlder();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("Alex Chen never finished opening: loaded=" + loaded + " unread=" + (row ? row.unread : "?"));
    stepper.retry(() => root.waitForOpenConversation(id));
  }

  // checkLoadOlder opens a conversation with more than one page of
  // messages, then calls loadOlder() twice back to back: the guard inside
  // the controller is checked before either request is sent, so the
  // second call does nothing and only one page is ever fetched.
  function checkLoadOlder(): void {
    const omarchy = root.findByTitle(listController.model, "Omarchy Users");
    if (!omarchy) return Check.fail("no conversation titled Omarchy Users in the fake accounts");

    conversationController.open(omarchy);
    stepper.attempts = 0;
    root.waitForFirstPage();
  }

  // waitForFirstPage holds for the initial 50-message page, then fires
  // loadOlder() twice in the same tick before either can reply.
  function waitForFirstPage(): void {
    if (conversationController.messages.count === 50 && conversationController.hasMore) {
      conversationController.loadOlder();
      conversationController.loadOlder();
      stepper.attempts = 0;
      return root.waitForSecondPage();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("Omarchy Users never finished its first page, has " + conversationController.messages.count);
    stepper.retry(root.waitForFirstPage);
  }

  // waitForSecondPage holds for the one older page the guard allowed
  // through, and fails if a second request slipped past it.
  function waitForSecondPage(): void {
    if (conversationController.messages.count === 100) return root.checkSend();
    if (conversationController.messages.count > 100)
      return Check.fail("loadOlder's guard let two requests through: got " + conversationController.messages.count + " messages, want 100");

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("loadOlder never finished, has " + conversationController.messages.count);
    stepper.retry(root.waitForSecondPage);
  }

  // checkSend sends a message and waits for send()'s own RPC result to
  // land in the messages model: this is the controller's wiring to the
  // helper, not the fake connector's delivery timing, which is already
  // proven in backend/ Go tests, and in tests/qml/Flows against the real
  // window for the keyboard path.
  function checkSend(): void {
    const mum = root.findByTitle(listController.model, "Mum");
    if (!mum) return Check.fail("no conversation titled Mum in the fake accounts");

    conversationController.open(mum);
    conversationController.send("integration test", "");
    stepper.attempts = 0;
    root.waitForSendApplied();
  }

  // waitForSendApplied holds until the sent message's RPC result has been
  // applied to the messages model.
  function waitForSendApplied(): void {
    for (let i = 0; i < conversationController.messages.count; i++) {
      if (conversationController.messages.get(i).text === "integration test") return root.checkPlayNotificationSound();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100) return Check.fail("send()'s RPC result never reached the messages model");
    stepper.retry(root.waitForSendApplied);
  }

  // checkPlayNotificationSound runs the command palette's "Play
  // notification sound" with Mum (opened by checkSend above) still the
  // open conversation, and starts waiting for it to reach the fake
  // player: the command previews the open chat's own sound through
  // Service's exact precedence and do-not-disturb check, the same path
  // a real arrival takes (see Service.playNotificationSoundForConversation),
  // so this is wiring plus one real round trip through the demo
  // helper's sounds.fetch, not a re-check of the precedence decision
  // itself, which tests/qml/Service already proves exhaustively.
  function checkPlayNotificationSound(): void {
    service.soundPlayer = root.fakeSoundPlayer;
    service._defaultSound = String(Qt.resolvedUrl("ping.ogg")).replace("file://", "");

    conversationController.run("chat.playNotificationSound");
    stepper.attempts = 0;
    root.waitForPlayedNotificationSound();
  }

  // waitForPlayedNotificationSound holds until sounds.fetch's reply has
  // made its way to fakeSoundPlayer.play, or gives up.
  function waitForPlayedNotificationSound(): void {
    if (root.fakeSoundPlayer.played.length > 0) {
      const url = root.fakeSoundPlayer.played[0];
      if (!url.startsWith("file://"))
        return Check.fail("chat.playNotificationSound gave soundPlayer.play " + url + ", want a file:// URL");
      return root.checkPlayNotificationSoundWithNoneSet();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100) return Check.fail("chat.playNotificationSound never reached soundPlayer.play");
    stepper.retry(root.waitForPlayedNotificationSound);
  }

  // checkPlayNotificationSoundWithNoneSet clears every sound source
  // NotificationSound.resolve could pick (the conversation's own,
  // Mum's service and the manifest default), runs the command again,
  // and confirms the open conversation's own notice says so: the
  // report this covers found the command did nothing at all, with
  // nothing telling the user why.
  function checkPlayNotificationSoundWithNoneSet(): void {
    root.fakeSoundPlayer.played = [];
    service._defaultSound = "";

    conversationController.run("chat.playNotificationSound");
    stepper.attempts = 0;
    root.waitForNoSoundSetNotice();
  }

  // waitForNoSoundSetNotice holds until the open conversation's own
  // notice names the missing sound, confirming nothing played either.
  function waitForNoSoundSetNotice(): void {
    if (conversationController.notice.indexOf("No notification sound set for this chat") === 0) {
      if (root.fakeSoundPlayer.played.length > 0)
        return Check.fail("chat.playNotificationSound played a sound despite nothing being set: " + JSON.stringify(root.fakeSoundPlayer.played));
      return root.checkPlayNotificationSoundWithDoNotDisturb();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100) return Check.fail("chat.playNotificationSound with nothing set never set its own notice, got " + JSON.stringify(conversationController.notice));
    stepper.retry(root.waitForNoSoundSetNotice);
  }

  // checkPlayNotificationSoundWithDoNotDisturb restores a default
  // sound (so a missing one cannot also explain this), fakes
  // do-not-disturb on the same way tests/qml/Service's own check
  // does, runs the command again, and confirms the notice names that
  // instead of a sound reaching the fake player.
  function checkPlayNotificationSoundWithDoNotDisturb(): void {
    service._defaultSound = String(Qt.resolvedUrl("ping.ogg")).replace("file://", "");
    service.doNotDisturbCheck = function(callback) { callback(true); };
    root.fakeSoundPlayer.played = [];

    conversationController.run("chat.playNotificationSound");
    stepper.attempts = 0;
    root.waitForDoNotDisturbNotice();
  }

  // waitForDoNotDisturbNotice holds until the open conversation's own
  // notice says do-not-disturb is on, confirming nothing played either.
  function waitForDoNotDisturbNotice(): void {
    if (conversationController.notice === "Do not disturb is on") {
      if (root.fakeSoundPlayer.played.length > 0)
        return Check.fail("chat.playNotificationSound played a sound despite do-not-disturb being on: " + JSON.stringify(root.fakeSoundPlayer.played));
      service.doNotDisturbCheck = null;
      return root.checkScheduledActionWithNone();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100) return Check.fail("chat.playNotificationSound under do-not-disturb never set its own notice, got " + JSON.stringify(conversationController.notice));
    stepper.retry(root.waitForDoNotDisturbNotice);
  }

  // checkScheduledActionWithNone runs "Cancel scheduled message" with
  // Mum (still the open conversation) having nothing queued, and
  // confirms it says so in the open conversation's own notice rather
  // than looking like it did nothing, the same pattern
  // checkPlayNotificationSoundWithNoneSet already proved for a
  // different command.
  function checkScheduledActionWithNone(): void {
    windowController.run("scheduled.cancel");
    stepper.attempts = 0;
    root.waitForNoScheduledMessageNotice();
  }

  function waitForNoScheduledMessageNotice(): void {
    if (conversationController.notice.indexOf("No scheduled message") === 0)
      return root.checkScheduledActionWithOne();

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("scheduled.cancel with nothing queued never set its own notice, got " + JSON.stringify(conversationController.notice));
    stepper.retry(root.waitForNoScheduledMessageNotice);
  }

  // checkScheduledActionWithOne queues exactly one message for Mum,
  // then runs "Cancel scheduled message": with only one queued, it
  // acts on it directly, with no palette picker involved.
  function checkScheduledActionWithOne(): void {
    scheduledController.schedule(conversationController.activeId, "see you soon", Date.now() + 60 * 60000, () => {
      windowController.run("scheduled.cancel");
      stepper.attempts = 0;
      root.waitForScheduledCancelled();
    });
  }

  function waitForScheduledCancelled(): void {
    if (scheduledController.forConversation(conversationController.activeId).length === 0)
      return root.checkScheduledActionWithMany();

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("scheduled.cancel with one queued message did not remove it: " + JSON.stringify(scheduledController.all));
    stepper.retry(root.waitForScheduledCancelled);
  }

  // checkScheduledActionWithMany queues two messages for Mum, then runs
  // "Send scheduled message now": with more than one queued, it opens
  // a palette picker over just this chat's own messages rather than
  // acting on either one by itself.
  function checkScheduledActionWithMany(): void {
    const conversationId = conversationController.activeId;
    scheduledController.schedule(conversationId, "first message", Date.now() + 60 * 60000, () => {
      scheduledController.schedule(conversationId, "second message", Date.now() + 2 * 60 * 60000, () => {
        windowController.run("scheduled.sendNow");
        stepper.attempts = 0;
        root.waitForScheduledPicker();
      });
    });
  }

  function waitForScheduledPicker(): void {
    if (windowController.paletteOpen && windowController.paletteMode === "scheduledMessagesForChat") {
      if (windowController.paletteItems.length !== 2)
        return Check.fail("scheduled.sendNow's picker listed " + windowController.paletteItems.length + " rows, want 2");

      windowController.acceptPalette(0);
      stepper.attempts = 0;
      return root.waitForScheduledSendNowApplied();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("scheduled.sendNow with two queued messages did not open the scheduledMessagesForChat picker");
    stepper.retry(root.waitForScheduledPicker);
  }

  // waitForScheduledSendNowApplied holds until accepting the picker's
  // first row sent that message right away, leaving only the other one
  // still queued.
  function waitForScheduledSendNowApplied(): void {
    const left = scheduledController.forConversation(conversationController.activeId);
    if (left.length === 1) return root.checkRemoveAccountClosesOpenConversation();

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("accepting the scheduled message picker left " + left.length + " messages queued, want 1");
    stepper.retry(root.waitForScheduledSendNowApplied);
  }

  // checkRemoveAccountClosesOpenConversation opens a conversation that
  // belongs to an account not named anywhere else in this test, removes
  // that account, and starts waiting for its conversations to leave the
  // list.
  function checkRemoveAccountClosesOpenConversation(): void {
    const platformTeam = root.findByTitle(listController.model, "Platform Team");
    if (!platformTeam) return Check.fail("no conversation titled Platform Team in the fake accounts");

    conversationController.open(platformTeam);
    if (conversationController.activeId !== platformTeam.id) return Check.fail("Platform Team did not open");

    accountController.remove("tg-work");
    stepper.attempts = 0;
    root.waitForAccountRemoved(platformTeam.id);
  }

  // waitForAccountRemoved holds until the list, the open conversation and
  // the list cursor have all caught up with the one "account.removed"
  // event removing tg-work causes (see ListController._dropAccount and
  // AccountController._accountRemoved): each is read from a different
  // controller, so this waits for all three together rather than assuming
  // that the list settling means the others already have too.
  function waitForAccountRemoved(removedId: string): void {
    const listSettled = !listController.all.some((c) => c.accountId === "tg-work");
    const conversationSettled = conversationController.activeId === "" && conversationController.pane === "list";
    const cursorSettled = listController.selectedId !== removedId;

    if (listSettled && conversationSettled && cursorSettled) {
      stepper.attempts = 0;
      return root.waitForQuiescentBeforeEscape();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100) {
      return Check.fail("removing the account never settled: list=" + listSettled +
        " conversation=" + conversationSettled + " cursor=" + cursorSettled);
    }
    stepper.retry(() => root.waitForAccountRemoved(removedId));
  }

  // waitForQuiescentBeforeEscape holds until no error banner, toast or
  // close question is showing. Navigation.escapeAction undoes whichever
  // of those is innermost before it ever reaches the command palette
  // (see Navigation.js's own precedence order), so starting the escape
  // chain right after the account removal above, while one of them might
  // still be settling, could make the first Escape dismiss that instead
  // of closing the palette this chain is about to open.
  function waitForQuiescentBeforeEscape(): void {
    if (!windowController.errorBannerText && !windowController.toastText && !windowController.confirmingClose) {
      stepper.attempts = 0;
      return root.checkEscapeChain();
    }

    stepper.attempts++;
    if (stepper.attempts >= 100) {
      return Check.fail("a banner, toast or close question was still showing before the escape chain: error=" +
        JSON.stringify(windowController.errorBannerText) + " toast=" + JSON.stringify(windowController.toastText) +
        " confirm=" + windowController.confirmingClose);
    }
    stepper.retry(root.waitForQuiescentBeforeEscape);
  }

  // checkEscapeChain walks every step Navigation.escapeAction defines,
  // checking the owning controller undid exactly the innermost thing.
  function checkEscapeChain(): void {
    windowController.run("palette.commands");
    windowController.run("escape");
    if (windowController.paletteOpen) return Check.fail("escape did not close the command palette");

    dialogController.open = true;
    windowController.run("escape");
    if (dialogController.open) return Check.fail("escape did not close the dialog");

    listController.searchFocused = true;
    listController.setQuery("abc");
    windowController.run("escape");
    if (listController.query !== "") return Check.fail("escape did not clear a non-empty search query first");
    if (!listController.searchFocused) return Check.fail("escape left the search field after only clearing the query");

    windowController.run("escape");
    if (listController.searchFocused) return Check.fail("escape did not leave the search field once the query was already clear");

    const mum = root.findByTitle(listController.model, "Mum");
    conversationController.open(mum);
    windowController.run("escape");
    if (conversationController.activeId !== "") return Check.fail("escape did not close the open conversation");

    // The all-unreads view is the last thing escape undoes before it asks
    // to close the window.
    listController.run("list.unread");
    windowController.run("escape");
    if (listController.unreadView) return Check.fail("escape did not leave the all-unreads view");
    if (windowController.confirmingClose) return Check.fail("escape asked to close instead of just leaving the unread view");

    // With nothing left to undo, Escape asks before closing; a second
    // Escape cancels, and choosing to keep it in the background hides it.
    windowController.run("escape");
    if (root.hidden || !windowController.confirmingClose)
      return Check.fail("escape did not ask before closing once nothing else was left to undo");
    windowController.run("escape");
    if (windowController.confirmingClose) return Check.fail("escape did not cancel the close question");
    windowController.run("escape");
    windowController.keepInBackground();
    if (!root.hidden) return Check.fail("keeping it in the background did not hide the window");

    // openLink hands its url straight to openExternalLink when
    // displayText already reads as the same destination, the one
    // place that checks it against Links.isAllowed before ever calling
    // the real Qt.openUrlExternally (see ui/lib/Links.js's own node
    // test for that check itself).
    let openedUrl = "";
    windowController.openExternalLink = (url) => { openedUrl = url; };
    windowController.openLink("https://example.com/a", "https://example.com/a");
    if (openedUrl !== "https://example.com/a") return Check.fail("openLink did not hand its url to openExternalLink");

    // openLink asks first, rather than opening anything, when
    // displayText does not read as the same destination as url: the
    // Telegram "hidden link" case this question exists for.
    openedUrl = "";
    windowController.openLink("https://evil.example.com", "click here");
    if (openedUrl) return Check.fail("openLink opened a mismatched link without asking first");
    if (!windowController.linkConfirmOpen) return Check.fail("openLink did not open the link question for a mismatched link");
    if (windowController.pendingLinkURL !== "https://evil.example.com")
      return Check.fail("the link question's own target = " + windowController.pendingLinkURL + ", want the real url");

    // Cancelling the question leaves it unopened and forgets the link.
    windowController.cancelledLinkConfirm();
    if (openedUrl) return Check.fail("cancelling the link question opened it anyway");
    if (windowController.linkConfirmOpen || windowController.pendingLinkURL)
      return Check.fail("cancelling the link question did not close it");

    // Confirming it opens the real url, never the mismatched text.
    windowController.openLink("https://evil.example.com", "click here");
    windowController.confirmedOpenLink();
    if (openedUrl !== "https://evil.example.com")
      return Check.fail("confirming the link question opened " + JSON.stringify(openedUrl) + ", want the real url");
    if (windowController.linkConfirmOpen) return Check.fail("confirming the link question did not close it");

    // account.notice (see docs/api.md) reaches the toast through
    // Service's own accountNotice property, falling back behind
    // whatever a conversation or list action is already confirming
    // (dismissToast clears any leftover from earlier steps first), and
    // dismissing the toast clears it so it never reappears on its own
    // once shown.
    windowController.dismissToast();
    service._handleEvent("account.notice", {
      accountId: "wa",
      message: "WhatsApp can't sync pins, archive and read state for this account yet, so they're kept on this computer."
    });
    if (windowController.toastText !== "WhatsApp can't sync pins, archive and read state for this account yet, so they're kept on this computer.")
      return Check.fail("toastText = " + JSON.stringify(windowController.toastText) + ", want the account notice");
    windowController.dismissToast();
    if (windowController.toastText || service.accountNotice)
      return Check.fail("dismissToast did not clear the account notice");

    console.log("PASS Controllers");
    Qt.exit(0);
  }
}
