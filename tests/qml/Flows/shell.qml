// A single smoke suite driving the whole window through real key events
// against the test helper, journey by journey, checking each one reaches
// its outcome rather than re-verifying details lower layers already prove
// (the state machines behind escape, rail filters and message delivery
// are covered in ui/lib node tests, the controller tests and backend/ Go
// tests; this suite exists to prove the real keyboard, the real Panel and
// the real helper still fit together):
// - the command palette pins the list's first two rows, then a real
//   Ctrl+Shift+Down swaps them: real keyboard coverage for both "Pin or
//   unpin chat" and chat.movePinDown
// - Ctrl+K jumps to Nadia, whose newest message is a real GIF document;
//   one click fetches it and, once the helper's own byte check confirms
//   it, InlineVideo switches from its thumbnail to a real AnimatedImage
// - search for "ticket" finds Alex Chen, Enter opens it, its unread clears
//   and the bar widget's count follows
// - a draft survives the panel being destroyed and recreated
// - Ctrl+K jumps to Sam, whose first send fails, and t retries it
// - typing a draft and pressing Ctrl+L opens "Send later…" with its
//   named suggestions already listed, and accepting one queues the
//   message, shown naming when it will send; a real click on its own
//   Cancel button then removes it from view again
// - a message arriving in Sam's chat while the window is hidden stays unread
// - Ctrl+N, cycling every account, "Ben", Enter opens a new chat with Ben
// - Ctrl+K to Mum, whose short stored history makes the helper fetch older
//   messages: her newest stays at the bottom and the unread total holds,
//   and her newest, a photo, is downloaded into the media cache
// - a file from the test's own directory is attached (as the attach
//   button's file dialog would report it) and sent to Mum with a
//   caption, and is delivered as a file attachment
// - a photo from the test's own directory is attached the same way and
//   sent to Mum, and its bubble shows the real downloaded image, not an
//   empty box, once it is delivered; once a second photo sent right
//   after it is delivered too, the first photo's timeline row has moved
//   on to its real copy in the download cache, not the outgoing copy
//   the helper already removed, and still loads
// - opening a conversation by moving the list cursor with j, j and
//   pressing Enter focuses the composer in its "writing" state (the only
//   place that checks the writing/not-writing chrome itself, since
//   Composer's own test drives the component directly, not through Panel)
// - Shift+Enter inserts a newline and grows the composer instead of
//   sending (its only coverage anywhere)
// - Ctrl+J inserts a newline too while writing, the same as Shift+Enter,
//   rather than jumping to the next unread conversation (its only
//   coverage anywhere)
// - three Escapes step back through compose, the open conversation and
//   finally ask to close the window, which Enter answers by keeping it in
//   the background, hiding it through the host's shell facade
// - reopening and narrowing the rail to Telegram with Ctrl+2 reaches the
//   filtered outcome through a real key, not just a direct controller call
// - the command palette runs "New message" and "Remove an account" by
//   name and by keyboard alone, the latter actually removing an account
//   and checking a shortcut still does something right afterward
// - every column still has width at the minimum window size
// - Ctrl+W then choosing Quit stops the helper, and reopening starts it
//   again; closing the window the way the compositor does always comes
//   back asking first
// XDG_DATA_HOME is set by the test runner, so this never touches real
// data, and the mock shell facade stands in for Omarchy's host.
import QtQuick
import QtTest
import Quickshell
import qs.Commons
import "ui"
import "Check.js" as Check

ShellRoot {
  id: root

  property string expected: ""
  property int samUnread: -1
  readonly property string testRoot: String(Qt.resolvedUrl(".")).replace("file://", "")
  // nadiaGifMessageId is Nadia's real GIF document's id, recorded once
  // her chat has loaded so the click and animation checks can find its
  // own delegate without depending on her list's exact newest position.
  property string nadiaGifMessageId: ""
  // pinIdTop and pinIdSecond are the two rows pinTopTwoChats pins, for
  // the checks either side of moving one of them.
  property string pinIdTop: ""
  property string pinIdSecond: ""
  // expectedTitle, _priorTitle, _newlineHeightBefore, _hidesBeforeChain
  // and _hidesBefore are scratch state for the keyboard-chrome journeys
  // appended after the message flows above.
  // _burstTitle is the row typeBurstInList's own burst targets, for
  // waitForBurstGuarded and the two steps that restore it afterward.
  property string _burstTitle: ""
  property string expectedTitle: ""
  property string _priorTitle: ""
  property real _newlineHeightBefore: 0
  property int _hidesBeforeChain: 0
  property int _hidesBefore: 0
  property var steps: [
    root.waitForList,
    root.pinTopTwoChats,
    root.waitPinTopTwoChats,
    root.movePinnedRowDown,
    root.waitPinnedRowsSwapped,
    root.unpinBothChats,
    root.waitBothUnpinned,
    root.typeBurstInList,
    root.waitForBurstGuarded,
    root.unmuteBurstRow,
    root.waitForBurstRowUnmuted,
    root.openNadiaGif,
    root.waitForNadiaGifLoaded,
    root.clickNadiaGif,
    root.waitForNadiaGifPlaying,
    root.closeNadia,
    root.searchTicket,
    root.waitForSearch,
    root.openMatch,
    root.waitForAlexRead,
    root.typeDraft,
    root.recreatePanel,
    root.waitForDraftRestored,
    root.openSam,
    root.waitForSamFailed,
    root.retryWithT,
    root.waitForSamDelivered,
    root.focusComposeAndTypeForSendLater,
    root.openSendLaterPalette,
    root.waitForSendLaterSuggestions,
    root.pickSendLaterSuggestion,
    root.waitForScheduledMessage,
    root.cancelScheduledMessage,
    root.waitForScheduledMessageGone,
    root.leaveComposeAfterSendLater,
    root.waitComposeLeftAfterSendLater,
    root.focusComposeEmptyForEditLast,
    root.pressUpForEditLast,
    root.waitUpEditLastLoaded,
    root.cancelEditLast,
    root.waitEditLastCancelled,
    root.pressEOnHighlightedMessage,
    root.waitEEditLoaded,
    root.focusComposeForECancel,
    root.cancelEEdit,
    root.waitEEditCancelledAndBlurred,
    root.hideWithSamOpen,
    root.messageWhileHidden,
    root.waitForSamUnread,
    root.reopen,
    root.newChatWithBen,
    root.waitForWhatsAppAccountForBen,
    root.waitForBen,
    root.openMum,
    root.waitForMumWithOlderHistory,
    root.waitForMumsPhoto,
    root.startAttachToMum,
    root.waitForAttachmentChip,
    root.sendAttachmentWithCaption,
    root.waitForAttachmentDelivered,
    root.startAttachImageToMum,
    root.waitForAttachmentChip,
    root.sendImageWithCaption,
    root.waitForImageDelivered,
    root.waitForFirstSentPhotoResolvedToCache,
    root.startAttachSecondImageToMum,
    root.waitForAttachmentChip,
    root.sendSecondImageWithCaption,
    root.waitForSecondImageDelivered,
    root.waitForSecondSentPhotoResolvedToCache,
    root.leaveComposeForListReturn,
    root.waitComposeLeftForListReturn,
    root.closeConversationForListReturn,
    root.waitConversationClosedForListReturn,
    root.openThirdByCursor,
    root.waitThirdOpenAndWriting,
    root.typeMultiline,
    root.waitShiftNewlineInserted,
    root.typeThreeAndCtrlJ,
    root.waitCtrlJInsertedNewline,
    root.leaveComposeForEscapeChain,
    root.waitComposeLeftNotWriting,
    root.closeConversationAndAskToClose,
    root.waitCloseQuestionAfterChain,
    root.chooseKeepInBackground,
    root.waitHiddenOnce,
    root.reopenAndFilterRail,
    root.waitRailFilter,
    root.checkCommandPaletteOpensNewChat,
    root.checkRemoveAccountKeyboard,
    root.waitAccountRemoved,
    root.checkMinimumSize,
    root.askToQuit,
    root.waitQuitQuestion,
    root.chooseQuit,
    root.waitReadyAgain,
    root.startCompositorClose,
    root.waitCompositorCloseQuestion
  ]

  // panel is the live Panel, which the Loader may have recreated.
  function panel(): var {
    return panelLoader.item;
  }

  // listModel is the conversation list the window shows.
  function listModel(): var {
    return Check.find(root.panel(), "conversationListView").model;
  }

  // rowIndex returns the visible row with the given title, or -1.
  function rowIndex(title: string): int {
    const model = root.listModel();
    for (let i = 0; i < model.count; i++) {
      if (model.get(i).title === title) return i;
    }
    return -1;
  }

  // messageStatus returns the status of the newest message with text, or "".
  function messageStatus(text: string): string {
    const model = Check.find(root.panel(), "messageListView").model;
    for (let i = 0; i < model.count; i++) {
      if (model.get(i).text === text) return model.get(i).status;
    }
    return "";
  }

  // title is the open conversation's header title.
  function title(): string {
    const header = Check.find(root.panel(), "conversationTitle");
    return header ? header.text : "";
  }

  // composerFocused reports whether the composer input has keyboard focus.
  function composerFocused(): bool {
    const composer = Check.find(root.panel(), "composerInput");
    return !!composer && composer.activeFocus;
  }

  // type sends each character of text as a key click.
  function type(text: string): void {
    for (const ch of text) t.keyClick(ch);
  }

  // waitForList holds until the demo helper has seeded all 11 chats.
  function waitForList(): var {
    // Each fake account stores its history before it reports connected, so
    // a search run any earlier could miss messages that are on their way.
    const accounts = helperService.accounts;
    return root.listModel().count === 13 && accounts.length === 4 && accounts.every((a) => a.status === "connected");
  }

  // pinTopTwoChats pins the list's first two rows from the keyboard,
  // through the real command palette, recording their ids first since
  // pinning the first one moves it to the top of its own pinned group
  // (where it already sits, as the only one so far) before the second
  // is pinned the same way. This is the suite's only coverage of
  // "Pin or unpin chat" and of chat.movePinUp/Down reaching a real key
  // at all - every other detail of how a move reorders the pinned
  // group is covered by ui/lib/Pin.js and the backend's own store and
  // app tests.
  function pinTopTwoChats(): var {
    root.pinIdTop = root.listModel().get(0).id;
    t.keyClick(Qt.Key_G);
    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    for (const ch of "pin or unpin") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);

    t.keyClick(Qt.Key_J);
    root.pinIdSecond = root.rowIndexId(1);
    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    for (const ch of "pin or unpin") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // rowIndexId returns the id of the row currently at index, straight
  // from the list model.
  function rowIndexId(index: int): string {
    return root.listModel().get(index).id;
  }

  // waitPinTopTwoChats holds until both rows pinTopTwoChats named are
  // pinned and sorted to the top, in the order they were pinned.
  function waitPinTopTwoChats(): var {
    const model = root.listModel();
    return model.get(0).id === root.pinIdTop && model.get(0).pinned
      && model.get(1).id === root.pinIdSecond && model.get(1).pinned;
  }

  // movePinnedRowDown selects the top pinned row with g (cursor.top)
  // and moves it down one place with the real Ctrl+Shift+Down: the
  // report this covers found neither this nor dragging actually
  // reordered anything, because every conversation pinned by an older
  // build shared pin_order's bare column default (see the migration
  // added for it), so the swap this makes had nothing to swap.
  function movePinnedRowDown(): var {
    t.keyClick(Qt.Key_G);
    t.keyClick(Qt.Key_Down, Qt.ControlModifier | Qt.ShiftModifier);
    return true;
  }

  // waitPinnedRowsSwapped holds until the move above has swapped the
  // two pinned rows' positions.
  function waitPinnedRowsSwapped(): var {
    const model = root.listModel();
    return model.get(0).id === root.pinIdSecond && model.get(1).id === root.pinIdTop;
  }

  // unpinBothChats undoes the pins above, through the same command
  // palette entry: the rest of this suite relies on recency sorting
  // the list the same way it always has, with nothing pinned ahead of
  // it, the same as every journey below already assumes.
  function unpinBothChats(): var {
    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    for (const ch of "pin or unpin") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);

    t.keyClick(Qt.Key_G);
    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    for (const ch of "pin or unpin") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitBothUnpinned holds until both rows are unpinned again.
  function waitBothUnpinned(): var {
    const model = root.listModel();
    for (let i = 0; i < model.count; i++) {
      if ((model.get(i).id === root.pinIdTop || model.get(i).id === root.pinIdSecond) && model.get(i).pinned) return false;
    }
    return true;
  }

  // typeBurstInList presses three plain keys with no pause between
  // them, in the list context with nothing open: m (mute), Shift+A
  // (chat.archiveRead) and z (bound to nothing in the list context,
  // the shape an ordinary typed letter takes). This is the one place a
  // real burst of fast keystrokes can prove TypingGuard actually
  // intercepts Panel's own real key router, the way a report found a
  // stray "a" once silently archiving a chat (see docs/decisions.md) -
  // every other detail of the burst window and which actions are
  // guarded is proved by tests/unit/typingguard.test.cjs, and the
  // wiring into ListController.guardTyping by tests/qml/ListController.
  // m, the first key, still runs (mute is guarded, but nothing came
  // before it); Shift+A is guarded and lands in the same burst as m, so
  // it must not; z matches no action at all either way.
  function typeBurstInList(): var {
    // g first, moving the cursor onto row 0: unpinBothChats leaves the
    // selection on whichever chat it last unpinned, not on row 0, once
    // both are unpinned and the list resorts by recency alone.
    t.keyClick(Qt.Key_G);
    root._burstTitle = root.listModel().get(0).title;
    t.keyClick(Qt.Key_M);
    t.keyClick(Qt.Key_A, Qt.ShiftModifier);
    t.keyClick(Qt.Key_Z);
    return true;
  }

  // waitForBurstGuarded holds until the burst above's first key (mute)
  // has taken effect, then checks the guarded one that followed it in
  // the same burst did not: the row must not be archived.
  function waitForBurstGuarded(): var {
    const idx = root.rowIndex(root._burstTitle);
    if (idx < 0) return false;

    const row = root.listModel().get(idx);
    if (!row.muted) return false;

    if (row.archived) return Check.fail("a burst of typed letters in the list archived a chat");

    return true;
  }

  // unmuteBurstRow restores the row typeBurstInList muted, through the
  // command palette, so nothing else in this suite notices it was ever
  // touched.
  function unmuteBurstRow(): var {
    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    for (const ch of "mute or unmute") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitForBurstRowUnmuted holds until the row above is unmuted again.
  function waitForBurstRowUnmuted(): var {
    const idx = root.rowIndex(root._burstTitle);
    return idx >= 0 && !root.listModel().get(idx).muted;
  }

  // openNadiaGif jumps to Nadia with Ctrl+K. Her newest seeded message
  // is a real GIF document (see backend/internal/connector/fake's own
  // placeholderGIF), so this is the one place a real click, the real
  // helper and a real AnimatedImage are proven to fit together: every
  // other detail of how InlineVideo decides to render one is already
  // proved by its own component test (tests/qml/InlineVideo).
  function openNadiaGif(): var {
    // No Escape first here, unlike openMum and openSam further down:
    // this is the suite's very first interaction, with nothing open
    // yet, so Escape would hide the window instead of clearing
    // anything (see Navigation.escapeAction's final "hide-window"
    // fallback).
    t.keyClick(Qt.Key_K, Qt.ControlModifier);
    root.type("nadia");
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitForNadiaGifLoaded holds until Nadia's chat is open and her GIF
  // message has loaded into the list, recording its id for the steps
  // below, which must find the same delegate again after a click may
  // have rebuilt it.
  function waitForNadiaGifLoaded(): var {
    if (root.title() !== "Nadia") return false;

    const id = root.messageIdFor("[GIF]");
    if (!id) return false;

    root.nadiaGifMessageId = id;
    return true;
  }

  // delegateFor returns the messageListView delegate for messageId, or
  // null when it is not built (scrolled out of view, or not loaded).
  function delegateFor(messageId: string): var {
    const items = Check.find(root.panel(), "messageListView").contentItem.children;
    for (let i = 0; i < items.length; i++) {
      if (items[i].modelData && items[i].modelData.id === messageId) return items[i];
    }
    return null;
  }

  // clickNadiaGif clicks the GIF message's own bubble: before this,
  // nothing has fetched, transcoded or decoded anything at all (see
  // InlineVideo.qml), so this single click is also what starts the
  // fetch and asks for the in-window play copy.
  function clickNadiaGif(): var {
    const delegate = root.delegateFor(root.nadiaGifMessageId);
    const video = delegate ? Check.find(delegate, "inlineVideo") : null;
    if (!video) return Check.fail("Nadia's GIF message built no inlineVideo");

    t.mouseClick(video);
    return true;
  }

  // waitForNadiaGifPlaying holds until the click above has fetched
  // the file, the helper's own sandboxed transcoder (the fake build's
  // passthrough) has prepared a play copy, and InlineVideo has
  // switched from its static thumbnail to actually decoding it.
  function waitForNadiaGifPlaying(): var {
    const delegate = root.delegateFor(root.nadiaGifMessageId);
    const loader = delegate ? Check.find(delegate, "videoRuntimeLoader") : null;
    if (!loader || !loader.active) return false;

    const thumb = Check.find(delegate, "videoThumb");
    if (thumb && thumb.visible)
      return Check.fail("a GIF video message still shows its static thumbnail once playing");
    return true;
  }

  // closeNadia returns to the list, so the rest of this suite's main
  // journey continues from the same starting point it always has.
  function closeNadia(): var {
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // searchTicket opens the unified palette with Ctrl+G and types a query,
  // the message search half of it: "ticket" matches no conversation
  // title, only a message in Alex Chen's history.
  function searchTicket(): var {
    t.keyClick(Qt.Key_G, Qt.ControlModifier);
    root.type("ticket");
    return true;
  }

  // waitForSearch holds until the palette's "Messages" section lists
  // Alex Chen's matching message, the only one "ticket" finds, once its
  // debounce and the round trip to the helper both settle.
  function waitForSearch(): var {
    const list = Check.find(root.panel(), "paletteList");
    const items = list ? list.model : [];
    return items.length === 1 && items[0].detail === "Alex Chen";
  }

  // openMatch opens the matched message with Enter, which also
  // highlights it in the conversation once it loads.
  function openMatch(): var {
    root.expected = String(helperService.unreadTotal);
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitForAlexRead holds until Alex Chen is open, its unread message is
  // read and the bar widget shows the lower total.
  function waitForAlexRead(): var {
    if (root.title() !== "Alex Chen") return false;
    if (String(helperService.unreadTotal) === root.expected) return false;

    const badge = Check.find(barWidget, "unreadBadge");
    if (badge.count !== helperService.unreadTotal)
      return "bar shows " + badge.count + ", service has " + helperService.unreadTotal;
    return true;
  }

  // typeDraft leaves unsent text in the composer.
  function typeDraft(): var {
    root.type("draft kept");
    return true;
  }

  // recreatePanel destroys the panel and builds a new one, as Omarchy does
  // each time the window is hidden and summoned.
  function recreatePanel(): var {
    panelLoader.active = false;
    panelLoader.active = true;
    root.panel().open("{}");
    return true;
  }

  // waitForDraftRestored holds until the new panel reopens Alex Chen with
  // the draft still in the composer - a controller fact, checked on
  // composerController.draft directly rather than the real text field's
  // own .text, since that field exists only while actually being
  // written into (see Composer.qml's own _writingRequested and
  // docs/decisions.md) and nothing here asks to resume writing.
  function waitForDraftRestored(): var {
    const composerController = Check.find(root.panel(), "composerController");
    return root.title() === "Alex Chen" && composerController && composerController.draft === "draft kept";
  }

  // openSam jumps to Sam's chat with Ctrl+K, the conversation switcher,
  // and sends a message there.
  function openSam(): var {
    t.keyClick(Qt.Key_Escape);
    t.keyClick(Qt.Key_K, Qt.ControlModifier);
    root.type("sam");
    t.keyClick(Qt.Key_Return);
    root.type("are you there");
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitForSamFailed holds until Sam's spotty signal fails the send.
  function waitForSamFailed(): var {
    return root.title() === "Sam (spotty signal)" && root.messageStatus("are you there") === "failed";
  }

  // retryWithT leaves the composer, which resets the highlight to the
  // newest message (the one that just failed), and retries it with t.
  function retryWithT(): var {
    t.keyClick(Qt.Key_Escape);
    t.keyClick(Qt.Key_T);
    return true;
  }

  // waitForSamDelivered holds until the retried message is delivered.
  function waitForSamDelivered(): var {
    return root.messageStatus("are you there") === "delivered";
  }

  // focusComposeAndTypeForSendLater focuses the composer and types a
  // draft, the state Ctrl+L needs something queue-able to act on: the
  // report this covers found no visible way to send later at all, and
  // the one key for it, Ctrl+L, opened an empty, suggestion-less
  // palette.
  function focusComposeAndTypeForSendLater(): var {
    t.keyClick(Qt.Key_I);
    root.type("see you at 6");
    return true;
  }

  // openSendLaterPalette opens the "Send later…" prompt with the real
  // Ctrl+L, the composer's own shortcut.
  function openSendLaterPalette(): var {
    t.keyClick(Qt.Key_L, Qt.ControlModifier);
    return true;
  }

  // waitForSendLaterSuggestions holds until the prompt lists its six
  // named quick choices, best match first with nothing typed - exactly
  // what the report found missing.
  function waitForSendLaterSuggestions(): var {
    const list = Check.find(root.panel(), "paletteList");
    const items = list ? list.model : [];
    return items.length === 6 && items[0].label === "In 5 minutes";
  }

  // pickSendLaterSuggestion accepts the first suggestion with Enter.
  function pickSendLaterSuggestion(): var {
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitForScheduledMessage holds until the queued message shows in the
  // open conversation naming when it will send, and the composer's own
  // draft has cleared, the same as a real send does. It checks the row
  // is actually inside the visible list, not just present somewhere in
  // the tree: a report this covers found it laid out below the clipped
  // viewport, invisible until the conversation was closed and reopened.
  function waitForScheduledMessage(): var {
    const composer = Check.find(root.panel(), "composerInput");
    if (!composer || composer.text !== "") return false;

    const timeline = Check.find(root.panel(), "messageListView");
    if (!timeline || !Check.texts(timeline).some((item) => item.text.indexOf("Sends at") === 0)) return false;

    const headerItem = timeline.headerItem;
    if (!headerItem || headerItem.height === 0) return false;

    const headerRect = Check.rect(headerItem, root.panel());
    const listRect = Check.rect(timeline, root.panel());
    return Check.overlapArea(headerRect, listRect, 0) > 0;
  }

  // cancelScheduledMessage clicks the queued message's own Cancel
  // button, real mouse input into the real ScheduledList this panel
  // built: the report this covers found no way back out of a message
  // once scheduled.
  function cancelScheduledMessage(): var {
    t.mouseClick(Check.find(root.panel(), "scheduledCancelButton"));
    return true;
  }

  // waitForScheduledMessageGone holds until the cancelled message has
  // left the open conversation, the queued list's own Cancel having
  // actually reached the helper and come back.
  function waitForScheduledMessageGone(): var {
    const timeline = Check.find(root.panel(), "messageListView");
    return !!timeline && !Check.texts(timeline).some((item) => item.text.indexOf("Sends at") === 0);
  }

  // leaveComposeAfterSendLater returns to the state the next journey
  // (editing the last message from an empty, focused composer) expects,
  // the same way retryWithT's own Escape already leaves it.
  function leaveComposeAfterSendLater(): var {
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // waitComposeLeftAfterSendLater holds until that Escape has taken
  // effect.
  function waitComposeLeftAfterSendLater(): var {
    return !root.composerFocused();
  }

  // focusComposeEmptyForEditLast focuses the composer with the real "i"
  // key: compose.editLast (Up means "load my last message") only fires
  // once the composer actually holds keyboard focus and is empty, which
  // retryWithT's own Escape just left it (compose.focus is not "i" by
  // accident here - it is the same key the keyboard-chrome journeys
  // below use to start writing).
  function focusComposeEmptyForEditLast(): var {
    t.keyClick(Qt.Key_I);
    return true;
  }

  // pressUpForEditLast presses the real Up key in the composer: the only
  // place a real key press reaches ComposerController.startEditFromUp,
  // rather than calling it directly the way the controller's own test
  // does. This failed before the fix: startEditFromUp read
  // timeline.model, the raw ListModel, and called Edit.js's
  // Array.prototype.find on it, which threw and left Up doing nothing.
  function pressUpForEditLast(): var {
    t.keyClick(Qt.Key_Up);
    return true;
  }

  // waitUpEditLastLoaded holds until Up loaded Sam's just-delivered
  // "are you there" into the composer for editing.
  function waitUpEditLastLoaded(): var {
    const banner = Check.find(root.panel(), "editBanner");
    const composer = Check.find(root.panel(), "composerInput");
    if (!banner || !banner.visible) return false;
    if (!composer || composer.text !== "are you there")
      return Check.fail("Up in the empty composer did not load the last sent message: composer text is \""
        + (composer ? composer.text : "?") + "\"");
    return true;
  }

  // cancelEditLast cancels the edit Up started, with Escape: the
  // composer still holds focus, so the escape chain cancels the edit
  // rather than leaving the composer (see Navigation.escapeAction).
  function cancelEditLast(): var {
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // waitEditLastCancelled holds until cancelling clears the banner and
  // restores the empty draft Up overwrote.
  function waitEditLastCancelled(): var {
    const banner = Check.find(root.panel(), "editBanner");
    const composer = Check.find(root.panel(), "composerInput");
    return (!banner || !banner.visible) && !!composer && composer.text === "";
  }

  // pressEOnHighlightedMessage leaves the composer with Escape (so the
  // highlighted message, not the composer, owns the next key), then
  // presses Shift+E, message.edit's real key: alongside Up above, the
  // other way to reach the same editing load, confirmed here by a real
  // key rather than a direct startEdit() call.
  function pressEOnHighlightedMessage(): var {
    t.keyClick(Qt.Key_Escape);
    t.keyClick(Qt.Key_E, Qt.ShiftModifier);
    return true;
  }

  // waitEEditLoaded holds until "E" loaded the same message for editing.
  // Shift+E reaches this from the conversation context (a highlighted
  // message), not from writing - the very next check in this journey
  // presses plain e for message.react, which must still reach the
  // reactions picker rather than being typed into a composer Shift+E
  // never asked to focus (see tests/qml/MessageHighlight's own
  // checkShiftEEditsHighlightedMessage) - so this checks the loaded
  // text on composerController.draft, a controller fact, rather than
  // the real text field's own .text, which does not exist here.
  function waitEEditLoaded(): var {
    const banner = Check.find(root.panel(), "editBanner");
    const composerController = Check.find(root.panel(), "composerController");
    if (!banner || !banner.visible) return false;
    if (!composerController || composerController.draft !== "are you there")
      return Check.fail("E on the highlighted message did not load it for editing: composer draft is \""
        + (composerController ? composerController.draft : "?") + "\"");
    return true;
  }

  // focusComposeForECancel focuses the composer so the next Escape
  // cancels the edit "E" started instead of closing the conversation:
  // Escape only cancels an edit in progress while the composer holds
  // focus (see Navigation.escapeAction).
  function focusComposeForECancel(): var {
    t.keyClick(Qt.Key_I);
    return true;
  }

  // cancelEEdit cancels the "E" edit the same way cancelEditLast did.
  function cancelEEdit(): var {
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // waitEEditCancelledAndBlurred holds until cancelling clears the
  // banner and the draft, then blurs the composer with a second Escape,
  // leaving Sam's conversation open and unfocused exactly as
  // hideWithSamOpen, next, expects.
  function waitEEditCancelledAndBlurred(): var {
    const banner = Check.find(root.panel(), "editBanner");
    const composer = Check.find(root.panel(), "composerInput");
    if (banner && banner.visible) return false;
    if (!composer || composer.text !== "") return false;

    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // hideWithSamOpen closes the window with Sam's chat still open and
  // keeps OmaMessenger running in the background.
  function hideWithSamOpen(): var {
    t.keyClick(Qt.Key_W, Qt.ControlModifier);
    const question = Check.find(root.panel(), "closeConfirm");
    if (!question || !question.visible) return false;

    t.keyClick(Qt.Key_Return);
    return !Check.find(root.panel(), "panelWindow").visible;
  }

  // messageWhileHidden has a demo message arrive in Sam's chat. The list
  // may still be filtered by the earlier search, so it asks the helper.
  function messageWhileHidden(): var {
    root.samUnread = -1;
    helperService.request("conversations.list", { query: "Sam (spotty" }, function(error, result) {
      helperService.request("fake.inject", { conversationId: result.conversations[0].id }, function() {});
    });
    return true;
  }

  // waitForSamUnread holds until that message counts as unread: nobody is
  // looking at a hidden window, so it must not be read on arrival.
  function waitForSamUnread(): var {
    helperService.request("conversations.list", { query: "Sam (spotty" }, function(error, result) {
      root.samUnread = result.conversations[0].unread;
    });
    return root.samUnread > 0;
  }

  // reopen shows the window again for the remaining steps.
  function reopen(): var {
    root.panel().open("{}");
    return true;
  }

  // newChatWithBen starts a chat with a WhatsApp contact, opening the
  // new-chat dialog; waitForWhatsAppAccountForBen steps it to the
  // WhatsApp account before typing, since several accounts connect at
  // the same delay and so settle in no fixed order.
  function newChatWithBen(): var {
    t.keyClick(Qt.Key_N, Qt.ControlModifier);
    root.expected = "";
    return true;
  }

  // accountService looks up accountId's service, for a dialog step that
  // needs to know which account it landed on.
  function accountService(accountId: string): string {
    const account = helperService.accounts.find((a) => a.id === accountId);
    return account ? account.service : "";
  }

  // waitForWhatsAppAccountForBen presses Ctrl+Tab until the dialog's
  // account is a WhatsApp one, bounded by the account count so it can
  // never spin forever, then types "Ben".
  function waitForWhatsAppAccountForBen(): var {
    const dialog = Check.find(root.panel(), "newChatDialog");
    if (!dialog) return false;

    if (root.accountService(dialog.accountId) === "whatsapp") {
      root.type("Ben");
      return true;
    }

    if (stepper.attempts >= helperService.accounts.length) return "no WhatsApp account found for the new-chat dialog";
    t.keyClick(Qt.Key_Tab, Qt.ControlModifier);
    return false;
  }

  // waitForBen presses Enter once Ben is listed, then holds until his
  // conversation is open.
  function waitForBen(): var {
    if (root.title() === "Ben Okafor") return true;

    const dialog = Check.find(root.panel(), "newChatDialog");
    if (root.expected === "" && dialog && dialog.contacts.length === 1 && dialog.contacts[0].name === "Ben Okafor") {
      root.expected = "sent";
      t.keyClick(Qt.Key_Return);
    }
    return false;
  }
  // openMum jumps to Mum, whose few stored messages make opening her chat
  // fetch older history from the fake service.
  function openMum(): var {
    root.expected = String(helperService.unreadTotal);
    t.keyClick(Qt.Key_Escape);
    t.keyClick(Qt.Key_K, Qt.ControlModifier);
    root.type("mum");
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitForMumWithOlderHistory holds until Mum's chat shows a full page,
  // older history included, with her newest message at the bottom and no
  // older message counted as unread.
  function waitForMumWithOlderHistory(): var {
    const model = Check.find(root.panel(), "messageListView").model;
    if (root.title() !== "Mum" || model.count < 50) return false;

    let newest = 0;
    for (let i = 0; i < model.count; i++) newest = Math.max(newest, model.get(i).created);
    if (model.get(0).created !== newest) return Check.fail("Mum's newest message is not at the bottom");
    if (String(helperService.unreadTotal) !== root.expected) {
      return Check.fail(`older history changed the unread total from ${root.expected} to ${helperService.unreadTotal}`);
    }
    return true;
  }
  // waitForMumsPhoto holds until her newest message, a photo, has been
  // downloaded through the helper into its media cache.
  function waitForMumsPhoto(): var {
    const newest = Check.find(root.panel(), "messageListView").model.get(0);
    return newest.mediaPath !== "" && newest.mediaPath.indexOf("/omamessenger/media/") >= 0;
  }

  // _pendingAttachmentName is the file name waitForAttachmentChip polls
  // for: the composer's own media.attach round trip now finishes after
  // fileAttached returns, so attaching and sending are their own steps
  // rather than one, the chip's appearance confirmed before typing a
  // caption and sending (see docs/decisions.md).
  property string _pendingAttachmentName: ""

  // startAttachToMum attaches a file from the test's own directory, the
  // way the composer's file dialog would report it having been picked.
  // Driving a real file dialog headlessly is not possible, so this
  // calls the signal the dialog's onAccepted handler would have
  // emitted; waitForAttachmentChip below holds until the helper's
  // media.attach reply actually shows it in the chip.
  function startAttachToMum(): var {
    const composer = Check.find(root.panel(), "composer");
    composer.fileAttached(root.testRoot + "/attachment.txt");
    root._pendingAttachmentName = "attachment.txt";
    return true;
  }

  // waitForAttachmentChip holds until the chip shows
  // _pendingAttachmentName, once media.attach's reply has set it: the
  // one wait step every attach-and-send pair below shares.
  function waitForAttachmentChip(): var {
    const chip = Check.find(root.panel(), "attachmentChip");
    if (!chip || !chip.visible) return false;

    const name = Check.find(root.panel(), "attachmentName");
    return !!name && name.text === root._pendingAttachmentName;
  }

  // sendAttachmentWithCaption types a caption for the file attached to
  // Mum and sends it.
  function sendAttachmentWithCaption(): var {
    root.type("see attached");
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitForAttachmentDelivered holds until Mum's chat shows the
  // attachment delivered, and the chip is gone from the composer.
  function waitForAttachmentDelivered(): var {
    const chip = Check.find(root.panel(), "attachmentChip");
    if (chip && chip.visible) return false;

    return root.messageStatus("see attached") === "sent" || root.messageStatus("see attached") === "delivered";
  }

  // startAttachImageToMum attaches a photo from the test's own
  // directory, the way the composer's file dialog would report it
  // having been picked; waitForAttachmentChip holds for its reply.
  function startAttachImageToMum(): var {
    const composer = Check.find(root.panel(), "composer");
    composer.fileAttached(root.testRoot + "/photo.png");
    root._pendingAttachmentName = "photo.png";
    return true;
  }

  // sendImageWithCaption types the first photo's caption and sends it.
  function sendImageWithCaption(): var {
    root.type("see this photo");
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // startAttachSecondImageToMum attaches the same test photo again,
  // right after the first is delivered, so both are in flight close
  // together the way sending several in a row really happens.
  function startAttachSecondImageToMum(): var {
    const composer = Check.find(root.panel(), "composer");
    composer.fileAttached(root.testRoot + "/photo.png");
    root._pendingAttachmentName = "photo.png";
    return true;
  }

  // sendSecondImageWithCaption types the second photo's caption and
  // sends it.
  function sendSecondImageWithCaption(): var {
    root.type("see this photo too");
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // messageIdFor returns the id of the newest loaded message with the
  // given text, or "" when none matches.
  function messageIdFor(text: string): var {
    const model = Check.find(root.panel(), "messageListView").model;
    for (let i = 0; i < model.count; i++) {
      if (model.get(i).text === text) return model.get(i).id;
    }
    return "";
  }

  // photoImageFor returns the "photoImage" Image inside the loaded
  // delegate for messageId, or null when that delegate is not built.
  function photoImageFor(messageId: string): var {
    const items = Check.find(root.panel(), "messageListView").contentItem.children;
    for (let i = 0; i < items.length; i++) {
      if (items[i].modelData && items[i].modelData.id === messageId) return Check.find(items[i], "photoImage");
    }
    return null;
  }

  // waitForImageDelivered holds until the first attached photo is
  // delivered and its bubble shows the real downloaded image.
  function waitForImageDelivered(): var {
    return root.waitForPhotoDelivered("see this photo");
  }

  // waitForSecondImageDelivered holds the same way for the second photo.
  function waitForSecondImageDelivered(): var {
    return root.waitForPhotoDelivered("see this photo too");
  }

  // waitForPhotoDelivered holds until caption's attached photo is
  // delivered and its bubble shows the real downloaded image: a
  // non-empty source that has finished loading, not an empty box and
  // not stuck waiting.
  function waitForPhotoDelivered(caption: string): var {
    const chip = Check.find(root.panel(), "attachmentChip");
    if (chip && chip.visible) return false;

    const status = root.messageStatus(caption);
    if (status !== "sent" && status !== "delivered") return false;

    const image = root.photoImageFor(root.messageIdFor(caption));
    if (!image) return false;
    if (String(image.source) === "") return false;
    if (image.status === Image.Error) return Check.fail(caption + "'s image failed to load");
    if (image.status !== Image.Ready) return false;

    // The real file, not just the small inline thumb, must be what
    // loaded: that is the whole point of the local copy being used. The
    // thumb shows briefly while the outgoing copy is retired to the
    // cache, so keep waiting; a bubble stuck on its thumb still fails
    // when the step times out.
    return String(image.source).indexOf("file://") === 0;
  }

  // waitForFirstSentPhotoResolvedToCache and
  // waitForSecondSentPhotoResolvedToCache hold until that photo's
  // delivery is confirmed (see retireOutgoingAttachment, the Go side) and
  // its timeline row has moved on from the outgoing copy that retiring
  // already removed to its real copy in the downloaded-media cache,
  // which still loads: reproduces sending several images in a row and
  // confirms neither is left pointing at a file that is gone.
  function waitForFirstSentPhotoResolvedToCache(): var {
    return root.waitForSentPhotoResolvedToCache("see this photo");
  }

  function waitForSecondSentPhotoResolvedToCache(): var {
    return root.waitForSentPhotoResolvedToCache("see this photo too");
  }

  // waitForSentPhotoResolvedToCache is waitForFirstSentPhotoResolvedToCache
  // and waitForSecondSentPhotoResolvedToCache's shared check for caption's
  // photo.
  function waitForSentPhotoResolvedToCache(caption: string): var {
    const id = root.messageIdFor(caption);
    if (!id) return false;

    const model = Check.find(root.panel(), "messageListView").model;
    let path = "";
    for (let i = 0; i < model.count; i++) {
      if (model.get(i).id === id) { path = model.get(i).mediaPath; break; }
    }
    if (!path) return false;
    if (path.indexOf("/omamessenger/media/outgoing/") >= 0) return false;
    if (path.indexOf("/omamessenger/media/") < 0)
      return Check.fail(caption + "'s path left the media cache entirely: " + path);

    const image = root.photoImageFor(id);
    if (!image) return false;
    if (image.status === Image.Error) return Check.fail(caption + " failed to reload from its cache copy");
    return image.status === Image.Ready;
  }

  // leaveComposeForListReturn presses Escape to blur the composer, which
  // the message flows above left focused, before the keyboard-chrome
  // journeys below need the plain list (j/k and Enter only act there).
  function leaveComposeForListReturn(): var {
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // waitComposeLeftForListReturn holds until that Escape has taken effect.
  function waitComposeLeftForListReturn(): var {
    return !root.composerFocused();
  }

  // closeConversationForListReturn presses the second Escape, closing
  // Mum's conversation so the list is the only thing showing.
  function closeConversationForListReturn(): var {
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // waitConversationClosedForListReturn holds until the header clears.
  function waitConversationClosedForListReturn(): var {
    return root.title() === "";
  }

  // openThirdByCursor reads the row at index 2 (0-based) straight from the
  // list's own model, which exists whether or not that row's delegate
  // happens to be instantiated, then drives j, j, Enter: opening a
  // conversation by moving the list cursor and pressing Enter, rather than
  // jumping to it with Ctrl+K, is real keyboard delivery this suite would
  // otherwise never exercise.
  function openThirdByCursor(): var {
    root.expectedTitle = root.listModel().get(2).title;

    t.keyClick(Qt.Key_J);
    t.keyClick(Qt.Key_J);
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitThirdOpenAndWriting holds until the header names the row j, j
  // landed on and the composer has keyboard focus, then checks the
  // composer names its "writing" state in words and shows the input and
  // Send at full contrast: the only place that checks this chrome, since
  // Composer's own test drives the component directly rather than through
  // Panel. The report this exists for: scrolling and writing looked
  // identical except for the blinking text cursor.
  function waitThirdOpenAndWriting(): var {
    const titleEl = Check.find(root.panel(), "conversationTitle");
    const composer = Check.find(root.panel(), "composerInput");
    if (!titleEl || titleEl.text !== root.expectedTitle || !composer || !composer.activeFocus) return false;

    const hint = Check.find(root.panel(), "composerModeHint");
    const send = Check.find(root.panel(), "sendButton");
    if (!hint || hint.text !== "Writing · Esc to stop")
      return Check.fail("writing hint is \"" + (hint ? hint.text : "?") + "\", want \"Writing · Esc to stop\"");
    if (Check.find(root.panel(), "composerFrame"))
      return Check.fail("the composer still has a frame object");
    if (composer.opacity !== 1.0)
      return Check.fail("composer input opacity is " + composer.opacity + " while writing, want 1.0");
    if (!send || send.opacity !== 1.0)
      return Check.fail("Send opacity is " + (send ? send.opacity : "?") + " while writing, want 1.0");

    root._newlineHeightBefore = composer.implicitHeight;
    return true;
  }

  // typeMultiline types "one", Shift+Enter, then "two": Shift+Enter is the
  // composer's only coverage for inserting a newline instead of sending.
  function typeMultiline(): var {
    for (const ch of "one") t.keyClick(ch);
    t.keyClick(Qt.Key_Return, Qt.ShiftModifier);
    for (const ch of "two") t.keyClick(ch);
    return true;
  }

  // waitShiftNewlineInserted holds until the composer's text shows the
  // typed newline, then checks nothing was sent and the composer grew.
  function waitShiftNewlineInserted(): var {
    const composer = Check.find(root.panel(), "composerInput");
    if (!composer || composer.text !== "one\ntwo") return false;

    if (root.messageStatus("one") !== "" || root.messageStatus("one\ntwo") !== "")
      return Check.fail("Shift+Enter sent a message instead of inserting a newline");
    if (composer.implicitHeight <= root._newlineHeightBefore)
      return Check.fail("the composer did not grow for a second line: was "
        + root._newlineHeightBefore + ", now " + composer.implicitHeight);

    composer.text = "";
    return true;
  }

  // typeThreeAndCtrlJ types "three", Ctrl+J, then "four": Ctrl+J now
  // means "new line" while writing, the same as Shift+Enter, rather than
  // jumping to the next unread conversation.
  function typeThreeAndCtrlJ(): var {
    root._priorTitle = root.title();
    for (const ch of "three") t.keyClick(ch);
    t.keyClick(Qt.Key_J, Qt.ControlModifier);
    for (const ch of "four") t.keyClick(ch);
    return true;
  }

  // waitCtrlJInsertedNewline holds until the composer's text shows the
  // typed newline, then checks it stayed in the same conversation,
  // kept writing mode, and sent nothing.
  function waitCtrlJInsertedNewline(): var {
    const composer = Check.find(root.panel(), "composerInput");
    if (!composer || composer.text !== "three\nfour") return false;

    if (root.title() !== root._priorTitle)
      return Check.fail("Ctrl+J jumped to another conversation instead of inserting a newline");
    if (!composer.activeFocus)
      return Check.fail("Ctrl+J left writing mode instead of inserting a newline");
    if (root.messageStatus("three") !== "" || root.messageStatus("three\nfour") !== "")
      return Check.fail("Ctrl+J sent a message instead of inserting a newline");

    composer.text = "";
    return true;
  }

  // leaveComposeForEscapeChain presses the first of three Escapes: it
  // leaves the composer asynchronously, so the next step waits for that
  // before the chain continues. It also records how many times the
  // window has already been hidden (Sam's hide-while-open journey, above,
  // hid it once already), so the chain's own hide can be told apart from
  // that earlier one.
  function leaveComposeForEscapeChain(): var {
    root._hidesBeforeChain = fakeShell.hideCalls.length;
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // waitComposeLeftNotWriting holds until the first Escape has blurred
  // the composer - which, now that the real input exists only while
  // actually being edited, destroys it outright rather than merely
  // leaving it unfocused - then checks the mode hint, the placeholder
  // that replaced it, and the frame reverted to the quiet, not-writing
  // state before the rest of the chain runs.
  function waitComposeLeftNotWriting(): var {
    const placeholder = Check.find(root.panel(), "composerPlaceholder");
    if (!placeholder || Check.find(root.panel(), "composerInput")) return false;

    const hint = Check.find(root.panel(), "composerModeHint");
    const send = Check.find(root.panel(), "sendButton");
    if (!hint || hint.text !== "i to write")
      return Check.fail("not-writing hint is \"" + (hint ? hint.text : "?") + "\", want \"i to write\"");
    if (Check.find(root.panel(), "composerFrame"))
      return Check.fail("the composer still has a frame object");
    if (placeholder.opacity === 1.0)
      return Check.fail("the composer placeholder is still at full opacity while not writing");
    if (!send || send.opacity === 1.0)
      return Check.fail("Send is still at full opacity while not writing");
    return true;
  }

  // closeConversationAndAskToClose presses two more Escapes: one closes
  // the open conversation, the next asks before closing the window, since
  // nothing is left to undo.
  function closeConversationAndAskToClose(): var {
    t.keyClick(Qt.Key_Escape);
    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // waitCloseQuestionAfterChain holds until the close question is showing.
  function waitCloseQuestionAfterChain(): var {
    const question = Check.find(root.panel(), "closeConfirm");
    return !!question && question.visible;
  }

  // chooseKeepInBackground checks the window has not already hidden
  // itself before asking, then presses Enter, which chooses the default,
  // Keep in background.
  function chooseKeepInBackground(): var {
    if (fakeShell.hideCalls.length !== root._hidesBeforeChain) return Check.fail("the window hid before asking");
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitHiddenOnce holds for the third Escape's hide to reach the shell
  // facade, since leaving the composer blurs it asynchronously, then
  // checks it was asked for exactly once more, with this plugin's own id.
  function waitHiddenOnce(): var {
    const want = root._hidesBeforeChain + 1;
    if (fakeShell.hideCalls.length < want) return false;
    if (fakeShell.hideCalls.length > want)
      return Check.fail("the escape chain called shell.hide " + (fakeShell.hideCalls.length - root._hidesBeforeChain) + " times, want 1");
    if (fakeShell.hideCalls[fakeShell.hideCalls.length - 1] !== "io.github.omamessenger")
      return Check.fail("shell.hide called with \"" + fakeShell.hideCalls[fakeShell.hideCalls.length - 1] + "\"");
    return true;
  }

  // reopenAndFilterRail reopens the window and narrows the rail to
  // Telegram with a real key: the "filtered" outcome, reached through the
  // keyboard rather than a direct controller call.
  function reopenAndFilterRail(): var {
    root.panel().open("{}");
    t.keyClick(Qt.Key_2, Qt.ControlModifier);
    return true;
  }

  // waitRailFilter holds for the Telegram-only row count the demo data
  // gives; which rows those are, and that rail.all restores the rest, is
  // ListController's own job, checked in tests/qml/Controllers.
  function waitRailFilter(): var {
    const listView = Check.find(root.panel(), "conversationListView");
    return !!listView && listView.count === 5;
  }

  // checkCommandPaletteOpensNewChat opens the command palette with
  // Ctrl+/, finds "New message" by typing part of it, and runs it with
  // Enter: fuzzy-matching and ranking the command is Palette.js's own job
  // (see tests/unit/palette.test.cjs), so this only checks the keystrokes
  // reach the command palette and running one opens the right dialog.
  // Both the palette and the dialog are destroyed outright on close (see
  // Overlays.qml), so "closed" below means gone from Check.find, not a
  // stale reference reading back not visible.
  function checkCommandPaletteOpensNewChat(): var {
    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    if (!Check.find(root.panel(), "commandPalette")?.visible) return Check.fail("Ctrl+/ did not open the command palette");

    for (const ch of "new mes") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);

    if (Check.find(root.panel(), "commandPalette")) return Check.fail("running a command left the palette open");
    const dialog = Check.find(root.panel(), "newChatDialog");
    if (!dialog || !dialog.visible) return Check.fail("running \"New message\" from the command palette did not open the new-chat dialog");

    t.keyClick(Qt.Key_Escape);
    if (Check.find(root.panel(), "newChatDialog")) return Check.fail("Escape did not close the new-chat dialog");
    return true;
  }

  // checkRemoveAccountKeyboard runs "Remove an account" from the command
  // palette, cancels once with Escape before choosing anything, then
  // opens it again and removes the first account with Down then Enter,
  // entirely from the keyboard.
  function checkRemoveAccountKeyboard(): var {
    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    for (const ch of "remove an acc") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);

    const question = Check.find(root.panel(), "removeAccount");
    if (!question || !question.visible) return Check.fail("running \"Remove an account\" from the command palette did not open the question");

    t.keyClick(Qt.Key_Escape);
    if (question.visible) return Check.fail("Escape did not cancel the removal question");

    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    for (const ch of "remove an acc") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);
    if (!question.visible) return Check.fail("reopening \"Remove an account\" after cancelling it with Escape did not work");

    t.keyClick(Qt.Key_Down);
    t.keyClick(Qt.Key_Return);
    return true;
  }

  // waitAccountRemoved holds until the removal question has closed, then
  // checks straight away that a shortcut still does something: the bug
  // this guards against left keyboard focus nowhere once an account was
  // actually removed, so Ctrl+/ did nothing until the window was closed
  // and reopened.
  function waitAccountRemoved(): var {
    const question = Check.find(root.panel(), "removeAccount");
    if (question && question.visible) return false;

    t.keyClick(Qt.Key_Slash, Qt.ControlModifier);
    const commandPalette = Check.find(root.panel(), "commandPalette");
    if (!commandPalette || !commandPalette.visible)
      return Check.fail("Ctrl+/ did nothing right after removing an account: focus was left nowhere");

    t.keyClick(Qt.Key_Escape);
    return true;
  }

  // checkMinimumSize resizes the window to the documented minimum and
  // checks every column still has real width, rather than collapsing.
  function checkMinimumSize(): var {
    const win = Check.find(root.panel(), "panelWindow");
    win.width = Style.space(760);
    win.height = Style.space(540);

    const rail = Check.find(root.panel(), "serviceRail");
    const listColumn = Check.find(root.panel(), "listColumn");
    const conversationView = Check.find(root.panel(), "conversationView");

    if (!rail || rail.width <= 0) return Check.fail("service rail has no width at the minimum size");
    if (!listColumn || listColumn.width <= 0) return Check.fail("list column has no width at the minimum size");
    if (!conversationView || conversationView.width <= 0) return Check.fail("conversation view has no width at the minimum size");
    if (listColumn.width > Style.space(360) + 1)
      return Check.fail("list column is " + listColumn.width + " wide, more than its maximum of " + Style.space(360));
    if (conversationView.width < Style.space(300))
      return Check.fail("conversation view is only " + conversationView.width + " wide at the minimum size");
    return true;
  }

  // askToQuit presses Ctrl+W, asking to close again.
  function askToQuit(): var {
    t.keyClick(Qt.Key_W, Qt.ControlModifier);
    return true;
  }

  // waitQuitQuestion holds until the close question is showing.
  function waitQuitQuestion(): var {
    const question = Check.find(root.panel(), "closeConfirm");
    return !!question && question.visible;
  }

  // chooseQuit moves from Keep in background to Quit and checks the
  // helper actually stops, then reopens the window to check it starts
  // again.
  function chooseQuit(): var {
    t.keyClick(Qt.Key_Left);
    t.keyClick(Qt.Key_Return);
    if (helperService.status !== "stopped")
      return Check.fail("Left then Enter on the close question left the helper " + helperService.status);

    root.panel().open("{}");
    return true;
  }

  // waitReadyAgain holds until reopening has restarted the helper.
  function waitReadyAgain(): var {
    return helperService.status === "ready";
  }

  // startCompositorClose closes the window the way the compositor does,
  // which cannot be refused, and records how many times it has been
  // hidden so far for the next step to compare against.
  function startCompositorClose(): var {
    root._hidesBefore = fakeShell.hideCalls.length;
    Check.find(root.panel(), "panelWindow").visible = false;
    return true;
  }

  // waitCompositorCloseQuestion holds until the window comes back asking,
  // checks it did not report itself hidden before asking, then cancels
  // the question with Escape, ending the suite.
  function waitCompositorCloseQuestion(): var {
    const win = Check.find(root.panel(), "panelWindow");
    const question = Check.find(root.panel(), "closeConfirm");
    if (!win || !win.visible || !question || !question.visible) return false;

    if (fakeShell.hideCalls.length !== root._hidesBefore)
      return Check.fail("the window reported hidden before asking");

    t.keyClick(Qt.Key_Escape);
    if (Check.find(root.panel(), "closeConfirm").visible)
      return Check.fail("Escape did not cancel the close question");
    return true;
  }

  // Named so Panel's own service property, inside the Loader, does not
  // shadow it and bind to itself.
  Service {
    id: helperService
  }

  // fakeShell stands in for Omarchy's shell facade. Unlike the shared
  // FakeShell.qml, it records every hide call: the close-question journeys
  // below need to tell "asked, then hid" apart from "hid without asking".
  QtObject {
    id: fakeShell

    property var hideCalls: []

    function hide(id) { fakeShell.hideCalls.push(id); root.panel().close(); }
    function serviceFor(id) { return helperService; }
    function toggle(id, payloadJson) { root.panel().open(payloadJson); }
    function summon(id, payloadJson) { root.panel().open(payloadJson); }
  }

  Loader {
    id: panelLoader

    sourceComponent: Panel {
      service: helperService
      shell: fakeShell
    }
  }

  BarWidget {
    id: barWidget

    bar: ({ shell: fakeShell })
  }

  TestCase {
    id: t

    when: false
  }

  Stepper {
    id: stepper
    name: "Flows"
    steps: root.steps
    deadlineMs: 55000
    startFn: () => { root.panel().open("{}"); stepper.runStep(); }
  }
}
