pragma ComponentBehavior: Bound
import QtQuick
import "../lib/Rail.js" as Rail
import "../lib/Selection.js" as Selection
import "../lib/ListSync.js" as ListSync
import "../lib/Actions.js" as Actions
import "../lib/Rpc.js" as Rpc
import "../lib/Snooze.js" as Snooze
import "../lib/Pin.js" as Pin
import "../lib/Undo.js" as Undo
import "../lib/TypingGuard.js" as TypingGuard
import "../lib/Keymap.js" as Keymap
import "../lib/ConversationCap.js" as ConversationCap

// Owns the rail filter, search and the visible conversation list: the
// only controller that calls conversations.list, conversations.setMuted,
// conversations.setPinned, conversations.movePin,
// conversations.setArchived, conversations.setHidden,
// conversations.setReminder, conversations.markUnread, contacts.block,
// contacts.unblock, conversations.reportSpam,
// conversations.setNotificationSound and
// conversations.resetNotificationSound.
// The list itself is a ListModel kept in sync in place with ListSync, so
// opening or scrolling never resets because of an unrelated event.
//
// Item rather than QtObject: only a type with a default property can hold
// the ListModel and Connections children below without naming them.
Item {
  id: root

  // service is the Service instance that owns the helper connection.
  property var service: null

  // model is the conversations visible under the current rail filter and
  // search, newest first.
  readonly property alias model: listModel

  // railItems is the rail's entries, from Rail.items.
  readonly property var railItems: Rail.items(root.service ? root.service.accounts : [], root._all,
    root.service ? root.service.services : [])

  // all is every conversation the helper reported, for the palette's
  // jump-to-conversation list.
  readonly property var all: root._all

  // railKey is the active rail filter, restored from service.uiState.
  property string railKey: "all"

  // query is the active search text, restored from service.uiState.
  property string query: ""

  // selectedId is the list cursor, restored from service.uiState.
  property string selectedId: ""

  // searchFocused is true while the search field holds keyboard focus.
  property bool searchFocused: false

  // lastError is the safe text of the most recent request failure.
  property string lastError: ""

  // notice is a brief, non-error confirmation for something that just worked.
  property string notice: ""

  // clearNotice dismisses the notice banner and whatever action it offered to undo.
  function clearNotice(): void {
    root.notice = "";
    root.pendingUndo = null;
  }

  // pendingUndo is the service call that would reverse the action notice just
  // confirmed, or null once there is nothing left to undo.
  property var pendingUndo: null

  // _offerUndo shows descriptor's own notice and remembers how to
  // reverse it, replacing whatever the previous action had offered.
  function _offerUndo(descriptor: var): void {
    root.pendingUndo = descriptor;
    root.notice = descriptor.notice;
  }

  // undo reverses whichever action _offerUndo last recorded, then forgets it.
  function undo(): void {
    const descriptor = root.pendingUndo;
    if (!descriptor) return;

    root.pendingUndo = null;
    root.service.request(descriptor.method, descriptor.params, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      if (result) root._applyConversationUpdated(result);
    });
  }

  // _typingGuardState tracks the burst this controller's guardTyping
  // reads and advances on every plain key (see ui/lib/TypingGuard.js);
  // {} until the first one, or after resetBurst.
  property var _typingGuardState: ({})

  // guardTyping reports whether action should be held back because it looks
  // like someone typing into the wrong place rather than reaching for a
  // shortcut (see docs/decisions.md), showing a toast naming the real
  // compose key instead.
  function guardTyping(action: string): bool {
    const result = TypingGuard.next(action, Date.now(), root._typingGuardState, TypingGuard.NAVIGATION_ACTIONS, TypingGuard.GUARDED_ACTIONS);
    root._typingGuardState = result.state;
    if (result.allow) return false;

    const bindings = Keymap.effectiveBindings(root.service);
    root.notice = "Press " + Keymap.keyFor('compose.focus', bindings) + " to write a message";

    return true;
  }

  // resetBurst drops whatever guardTyping has tracked so far, for Escape, so
  // a deliberate Esc then a shortcut never inherits an earlier burst.
  function resetBurst(): void {
    root._typingGuardState = TypingGuard.reset();
  }

  // showAll shows every chat the standard list would otherwise fold away:
  // older than a month, hidden by the user, or archived with the service,
  // each dimmed, unless they are unread or open.
  property bool showAll: false

  // unreadView shows every unread chat across every service and account,
  // overriding the rail filter, like Slack's all-unreads view. It is not
  // saved to uiState: unlike the rail filter and search, it is a momentary
  // view the Ctrl+Shift+A shortcut applies after opening the window, not a
  // durable preference to restore next time.
  property bool unreadView: false

  // hiddenCount is how many chats the standard list hides right now.
  property int hiddenCount: 0

  // archiveAllOpen shows the question asking whether to archive every
  // read, unpinned conversation in the current list.
  property bool archiveAllOpen: false

  // archiveAllCount is how many conversations that question would
  // archive, named in it so the user knows the scope before confirming.
  property int archiveAllCount: 0

  // _archiveAllIds are the conversations archiveAllOpen's question would
  // archive, captured when it was asked so a list change in the
  // meantime cannot alter what Enter actually does.
  property var _archiveAllIds: []

  // archiveOneOpen shows the question asking whether to archive a single
  // conversation before doing it (see docs/decisions.md); unarchiving never
  // asks. It shares archiveAllOpen's accept/cancel actions below.
  property bool archiveOneOpen: false
  // archiveOneTitle names the conversation the question applies to.
  property string archiveOneTitle: ""
  // _archiveOneId and _archiveOneKind are the conversation and the action to
  // run once confirmed: "toggle" for a plain archive, "archiveRead" to mark
  // it read first.
  property string _archiveOneId: ""
  property string _archiveOneKind: "toggle"

  // blockConfirmOpen shows the question asking whether to block a
  // contact or report one as spam; blockConfirmKind says which ("block"
  // or "spam"), for BlockConfirm to show the right title and wording.
  property bool blockConfirmOpen: false
  property string blockConfirmKind: "block"

  // _blockConfirmId is the conversation blockConfirmOpen's question
  // applies to, captured when it was asked so a list change in the
  // meantime cannot alter what confirming it actually does.
  property string _blockConfirmId: ""

  // _notificationSoundTargetId is the conversation the portal's file picker
  // applies to, captured when opened so a later list change cannot alter it.
  property string _notificationSoundTargetId: ""

  // _all holds every conversation the helper reported, unfiltered by the
  // rail or a search.
  property var _all: []

  // _rowCap bounds how many conversations _loadAll ever keeps in _all
  // (see ConversationCap.capConversations). A property, not a bare
  // constant reference, so a test can shrink it without needing
  // thousands of fake rows to exercise the wiring.
  property int _rowCap: ConversationCap.MAX_ROWS

  // _searchResults holds the server's matches for the active query.
  property var _searchResults: []

  // _pendingConversationUpdates queues conversation.updated events by
  // id, latest reported state per id wins, for _flushSync to apply in
  // one pass: a sender's single message can fan out into many events,
  // and applying each straight to _all cost an upsert, a cap check and
  // a reassignment of _all (which re-evaluates railItems and the
  // palette bindings) per event - K times the cost one batched pass
  // needs. null while no update is queued, a Map once one is (see
  // docs/decisions.md).
  property var _pendingConversationUpdates: null

  // _pendingFoldBeforeIds is visibleIds(), captured once for the whole
  // batch when the first event of it is queued, so the fold check
  // _flushSync runs afterwards compares against what was visible
  // before any of the batch landed, not a snapshot an earlier update
  // in the same batch already changed.
  property var _pendingFoldBeforeIds: null

  // conversationFolded fires when id has just dropped out of the standard
  // list (hidden or archived while visible), so a caller showing it open
  // can close it instead of following the list's own reselect onto a
  // neighbour, which would mark that neighbour read as a side effect.
  signal conversationFolded(string id)

  // searchFocusRequested asks the caller to move keyboard focus into
  // the list's own search field, the same as a click on it.
  signal searchFocusRequested()

  // handles reports whether this controller owns action.
  function handles(action: string): bool {
    return Actions.owner(action) === "list";
  }

  // run performs action, the only entry point a key router needs.
  function run(action: string): void {
    const handlers = {
      "rail.all": () => root._setRail("all"),
      "rail.whatsapp": () => root._setRail("service:whatsapp"),
      "rail.telegram": () => root._setRail("service:telegram"),
      "rail.signal": () => root._setRail("service:signal"),
      "rail.next": () => root._setRail(Rail.next(root.railItems, root.railKey, 1)),
      "rail.prev": () => root._setRail(Rail.next(root.railItems, root.railKey, -1)),
      "cursor.down": () => root._select(Selection.move(root.visibleIds(), root.selectedId, 1)),
      "cursor.up": () => root._select(Selection.move(root.visibleIds(), root.selectedId, -1)),
      "cursor.top": () => root._select(Selection.edge(root.visibleIds(), "top")),
      "cursor.bottom": () => root._select(Selection.edge(root.visibleIds(), "bottom")),
      "chat.mute": () => root._toggleMute(),
      "chat.pin": () => root._togglePin(),
      "chat.movePinUp": () => root._movePin("up"),
      "chat.movePinDown": () => root._movePin("down"),
      "chat.archive": () => root._toggleArchive(),
      "chat.hide": () => root._toggleHidden(),
      "chat.markUnread": () => root._markCurrentUnread(),
      "chat.markRead": () => root._markCurrentRead(),
      "chat.archiveRead": () => root._archiveAndMarkRead(),
      "list.archiveAllRead": () => root._askArchiveAllRead(),
      "archiveAll.accept": () => root.confirmArchiveAllRead(),
      "archiveAll.cancel": () => root.cancelArchiveAllRead(),
      "chat.block": () => root._askBlock(),
      "chat.unblock": () => root._unblockCurrent(),
      "chat.reportSpam": () => root._askReportSpam(),
      "blockConfirm.accept": () => root.confirmBlock(),
      "blockConfirm.cancel": () => root.cancelBlock(),
      "chat.undo": () => root.undo(),
      "chat.setNotificationSound": () => root._setNotificationSound(),
      "chat.resetNotificationSound": () => root._resetNotificationSound(),
      "chat.snoozeLaterToday": () => root.setReminderOnCurrent(Snooze.laterToday(Date.now())),
      "chat.snoozeTomorrow": () => root.setReminderOnCurrent(Snooze.tomorrow(Date.now())),
      "chat.snoozeNextWeek": () => root.setReminderOnCurrent(Snooze.nextWeek(Date.now())),
      "chat.unsnooze": () => root.setReminderOnCurrent(0),
      "list.showAll": () => root.setShowAll(!root.showAll),
      "list.unread": () => root.setUnreadView(!root.unreadView),
      "list.focusSearch": () => root.searchFocusRequested()
    };

    const handler = handlers[action];
    if (handler) handler();
  }

  // setQuery updates the search text and re-runs it against the helper.
  function setQuery(text: string): void {
    if (root.query === text) return;

    root.query = text;
    root._saveUiState({ query: text });
    root._search();
  }

  // setShowAll shows or hides every chat the standard list folds away
  // (older, hidden or archived), and remembers it.
  function setShowAll(show: bool): void {
    root.showAll = show;
    root._saveUiState({ showAll: show });
    root._syncModel();
  }

  // setUnreadView shows or hides the all-unreads view. It is left out of
  // uiState on purpose; see the unreadView property doc.
  function setUnreadView(show: bool): void {
    root.unreadView = show;
    root._syncModel();
  }

  // clearSearch empties the query and shows the rail-filtered list again.
  function clearSearch(): void {
    root.setQuery("");
  }

  // leaveSearch drops keyboard focus from the search field, without
  // changing the query.
  function leaveSearch(): void {
    root.searchFocused = false;
  }

  // selectId moves the list cursor to id without opening it.
  function selectId(id: string): void {
    root._select(id);
  }

  // setRail switches the active rail filter to key, for a click on a rail
  // entry the keyboard table has no binding for, such as one account
  // among several under the same service.
  function setRail(key: string): void {
    root._setRail(key);
  }

  // visibleIds returns the ids of the rows currently shown, in order.
  function visibleIds(): var {
    return root._visible().map((c) => c.id);
  }

  // findConversation returns the conversation with id, from whichever of
  // the full list or the search results holds it, or null.
  function findConversation(id: string): var {
    return root._all.find((c) => c.id === id) ?? root._searchResults.find((c) => c.id === id) ?? null;
  }

  // findConversations returns the conversations matching ids, in order,
  // skipping any id not found. Indexes _all and _searchResults once
  // rather than scanning them per id, so a caller stepping through many
  // ids at once (an unread jump) stays linear instead of quadratic.
  function findConversations(ids: var): var {
    const allById = ListSync.indexById(root._all);
    const searchById = ListSync.indexById(root._searchResults);
    return ids.map((id) => allById.get(id) ?? searchById.get(id)).filter((c) => c);
  }

  // _visible returns the conversations the rail filter currently covers,
  // from the search results while a query is active, otherwise the full
  // list, with any due reminder moved to the top (see Rail.dueFirst).
  // A search looks through every chat regardless of any other view;
  // otherwise the all-unreads view, when on, overrides the rail filter
  // rather than narrowing it; otherwise only the standard list shows,
  // unless show-all is on.
  function _visible(): var {
    const now = Date.now();

    if (root.query.length > 0) return Rail.dueFirst(Rail.filter(root._searchResults, root.railKey), now);
    if (root.unreadView) return Rail.dueFirst(Rail.unreadConversations(root._all, root._keepId()), now);

    const filtered = Rail.filter(root._all, root.railKey);
    if (root.showAll) return Rail.dueFirst(filtered, now);

    return Rail.dueFirst(Rail.standard(filtered, now, root._keepId()), now);
  }

  // _keepId is the open conversation's id, which must never disappear
  // from the standard list or be dimmed in show-all.
  function _keepId(): string {
    return root.service ? root.service.uiState.activeId : "";
  }

  // _select moves the list cursor to id and remembers it in uiState.
  function _select(id: string): void {
    if (!id) return;

    root.selectedId = id;
    root._saveUiState({ selectedId: id });
  }

  // _setRail changes the active rail filter and resyncs the list.
  function _setRail(key: string): void {
    root.railKey = key;
    root._saveUiState({ railKey: key });
    root._syncModel();
  }

  // _toggleMute mutes or unmutes whichever conversation is contextually
  // current: the open conversation if one is showing, else the list cursor.
  function _toggleMute(): void {
    root._setOnCurrent("conversations.setMuted", "muted", "Muted", "Unmuted");
  }

  // _togglePin pins or unpins whichever conversation is contextually
  // current, the same way _toggleMute does.
  function _togglePin(): void {
    root._setOnCurrent("conversations.setPinned", "pinned", "Pinned", "Unpinned");
  }

  // _movePin moves whichever conversation is contextually current one place
  // up or down among the pinned conversations. A no-op on an unpinned chat.
  function _movePin(direction: string): void {
    const id = root._currentId();
    const conversation = id ? root.findConversation(id) : null;
    if (!conversation || !conversation.pinned) return;

    root._requestMovePin(id, direction, null);
  }

  // movePinTo drags conversationId to toIndex within the pinned group, by
  // repeating the adjacent-swap request one step at a time, each waiting for
  // the previous reply so two swaps never race.
  function movePinTo(conversationId: string, toIndex: int): void {
    const pinnedIds = root._all.filter((c) => c.pinned).map((c) => c.id);
    const plan = Pin.planMove(pinnedIds, conversationId, toIndex);
    root._stepMovePin(conversationId, plan.direction, plan.count);
  }

  // _requestMovePin is movePin's own single request, shared by the
  // keyboard command and by _stepMovePin's chained steps.
  function _requestMovePin(id: string, direction: string, then: var): void {
    root.service.request("conversations.movePin", { conversationId: id, direction: direction }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
      if (then) then();
    });
  }

  // _stepMovePin asks for one adjacent swap, then, once it lands, asks
  // for the next: movePinTo's own chain, one request in flight at a time.
  function _stepMovePin(id: string, direction: string, remaining: int): void {
    if (remaining <= 0) return;

    root._requestMovePin(id, direction, () => root._stepMovePin(id, direction, remaining - 1));
  }

  // _toggleArchive archives or unarchives whichever conversation is
  // contextually current. Archiving always asks first; unarchiving applies
  // at once.
  function _toggleArchive(): void {
    const id = root._currentId();
    const conversation = id ? root.findConversation(id) : null;
    if (!conversation) return;

    if (!conversation.archived) {
      root._askArchiveOne(id, conversation.title, "toggle");
      return;
    }

    root._doArchive(id, conversation.title, false);
  }

  // _toggleHidden hides or unhides whichever conversation is contextually
  // current, the same way _toggleMute does. Hiding never reaches the
  // service: it is local to this computer only.
  function _toggleHidden(): void {
    root._setOnCurrent("conversations.setHidden", "hidden", "Hid", "Unhid");
  }

  // _markCurrentUnread flags whichever conversation is contextually
  // current unread again, the command palette's "Mark as unread".
  // Local to this computer only (see conversations.markUnread), so it
  // never asks the service anything, unlike mute, pin and archive.
  function _markCurrentUnread(): void {
    const id = root._currentId();
    if (!id || !root.findConversation(id)) return;

    root.service.request("conversations.markUnread", { conversationId: id }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
    });
  }

  // _markCurrentRead flags whichever conversation is contextually
  // current read, the command palette's "Mark as read": the same
  // conversations.markRead call opening a conversation already makes
  // (see ConversationController.open), offered on its own for a chat
  // read elsewhere that this computer still shows unread. The call
  // answers with nothing to apply - the service reports the change
  // through its own conversation.updated event instead, same as the
  // debounced mark-read a message arriving while reading already
  // triggers - so this only surfaces a failure.
  function _markCurrentRead(): void {
    const id = root._currentId();
    if (!id || !root.findConversation(id)) return;

    root.service.request("conversations.markRead", { conversationId: id }, function(error) {
      root.lastError = error ? Rpc.errorText(error) : "";
    });
  }

  // _archiveAndMarkRead asks to mark the current conversation read, then
  // archive it (asking first); already archived, it unarchives at once instead.
  function _archiveAndMarkRead(): void {
    const id = root._currentId();
    const conversation = id ? root.findConversation(id) : null;
    if (!conversation) return;

    if (conversation.archived) {
      root._doArchive(id, conversation.title, false);
      return;
    }

    root._askArchiveOne(id, conversation.title, "archiveRead");
  }

  // _askArchiveOne shows the question asking whether to archive id, naming
  // title and remembering kind ("toggle" or "archiveRead") for confirmArchiveAllRead.
  function _askArchiveOne(id: string, title: string, kind: string): void {
    root._archiveOneId = id;
    root.archiveOneTitle = title;
    root._archiveOneKind = kind;
    root.archiveOneOpen = true;
  }

  // _doArchive sends the conversations.setArchived request for id, applies
  // the reply and offers to undo it.
  function _doArchive(id: string, title: string, archived: bool): void {
    root.service.request("conversations.setArchived", { conversationId: id, archived: archived }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
      root._offerUndo(Undo.describeToggle("conversations.setArchived", "archived", id, archived, "Archived", "Unarchived", title));
    });
  }

  // _askArchiveAllRead shows the confirmation for archiving every read,
  // unpinned, not-already-archived conversation in the current list, or
  // does nothing when there is none.
  function _askArchiveAllRead(): void {
    const candidates = root._visible().filter((c) => !c.pinned && !c.archived && (c.unread ?? 0) === 0);
    if (candidates.length === 0) return;

    root._archiveAllIds = candidates.map((c) => c.id);
    root.archiveAllCount = candidates.length;
    root.archiveAllOpen = true;
  }

  // confirmArchiveAllRead runs whichever archive question is open - single
  // or bulk - closing it first.
  function confirmArchiveAllRead(): void {
    if (root.archiveOneOpen) {
      const id = root._archiveOneId;
      const title = root.archiveOneTitle;
      const kind = root._archiveOneKind;
      root.archiveOneOpen = false;
      root._archiveOneId = "";
      if (!id) return;

      if (kind === "archiveRead") {
        root.service.request("conversations.markRead", { conversationId: id }, function(error) {
          if (error) { root.lastError = Rpc.errorText(error); return; }
          root.lastError = "";
          root._doArchive(id, title, true);
        });
        return;
      }

      root._doArchive(id, title, true);
      return;
    }

    const ids = root._archiveAllIds;
    root.archiveAllOpen = false;
    root._archiveAllIds = [];

    for (const id of ids) {
      root.service.request("conversations.setArchived", { conversationId: id, archived: true }, function(error, result) {
        if (error) { root.lastError = Rpc.errorText(error); return; }
        root.lastError = "";
        root._applyConversationUpdated(result);
      });
    }
  }

  // cancelArchiveAllRead leaves every conversation as it is, closing whichever
  // archive question was open.
  function cancelArchiveAllRead(): void {
    if (root.archiveOneOpen) {
      root.archiveOneOpen = false;
      root._archiveOneId = "";
      return;
    }

    root.archiveAllOpen = false;
    root._archiveAllIds = [];
  }

  // _askBlock shows the question asking whether to block whichever
  // conversation is contextually current, or does nothing when there is
  // none, or it is already blocked. Blocking is the one point of this
  // command, so it asks first, unlike mute, pin, archive and hide.
  function _askBlock(): void {
    const id = root._currentId();
    const conversation = id ? root.findConversation(id) : null;
    if (!conversation || conversation.blocked) return;

    root._blockConfirmId = id;
    root.blockConfirmKind = "block";
    root.blockConfirmOpen = true;
  }

  // _unblockCurrent unblocks whichever conversation is contextually
  // current, with no confirmation: unblocking only ever reverses a
  // block already asked for once, so a second question here would be
  // asking the same thing twice.
  function _unblockCurrent(): void {
    const id = root._currentId();
    const conversation = id ? root.findConversation(id) : null;
    if (!conversation || !conversation.blocked) return;

    root.service.request("contacts.unblock", { conversationId: id }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
      root.notice = "Unblocked";
    });
  }

  // _askReportSpam shows the question asking whether to report
  // whichever conversation is contextually current as spam, or does
  // nothing when there is none: reporting also blocks and hides the
  // chat, so it asks first, the same as blocking alone.
  function _askReportSpam(): void {
    const id = root._currentId();
    if (!id || !root.findConversation(id)) return;

    root._blockConfirmId = id;
    root.blockConfirmKind = "spam";
    root.blockConfirmOpen = true;
  }

  // confirmBlock blocks, or reports as spam, the conversation
  // blockConfirmOpen's question named, then closes it: a plain block only
  // blocks, a spam report blocks and hides the chat (see app.Commands.ReportSpam).
  // A plain block offers "u to undo"; a spam report does not.
  function confirmBlock(): void {
    const id = root._blockConfirmId;
    const kind = root.blockConfirmKind;
    const conversation = id ? root.findConversation(id) : null;
    const title = conversation ? conversation.title : "";
    const method = kind === "spam" ? "conversations.reportSpam" : "contacts.block";
    root.blockConfirmOpen = false;
    root._blockConfirmId = "";
    if (!id) return;

    root.service.request(method, { conversationId: id }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);

      if (kind === "spam") {
        root.notice = result.service !== "whatsapp" ? "Reported as spam and blocked" : "Blocked";
        return;
      }

      root._offerUndo(Undo.describeBlock(id, title));
    });
  }

  // _setNotificationSound asks the helper to open a portal file picker
  // restricted to audio files (see docs/decisions.md), then stores the
  // chosen file as the current conversation's notification sound. A
  // cancelled pick does nothing; an unavailable portal reports through
  // lastError, never a fallback dialog of this UI's own - a security review
  // found Qt's non-native FileDialog could run a markup-named file as HTML the
  // moment the dialog merely listed its folder (see docs/decisions.md).
  function _setNotificationSound(): void {
    const id = root._currentId();
    if (!id || !root.findConversation(id)) return;

    root._notificationSoundTargetId = id;
    root.service.request("files.pick", { purpose: "sound", title: "Set notification sound" }, function(error, result) {
      if (error) {
        root._notificationSoundTargetId = "";
        if (Rpc.errorReason(error) === "unavailable") root.lastError = "Couldn't open the file picker: no desktop portal";
        return;
      }
      if (!result.path) { root._notificationSoundTargetId = ""; return; } // cancelled

      root.notificationSoundPicked(result.path);
    });
  }

  // notificationSoundPicked stores path as the captured conversation's
  // notification sound, the entry point the file picker's success reaches.
  // An invalid file reports through lastError.
  function notificationSoundPicked(path: string): void {
    const id = root._notificationSoundTargetId;
    root._notificationSoundTargetId = "";
    if (!id) return;

    root.service.request("conversations.setNotificationSound", { conversationId: id, path: path }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
    });
  }

  // _resetNotificationSound clears the current conversation's own sound, so
  // it inherits the service or global default again.
  function _resetNotificationSound(): void {
    const id = root._currentId();
    if (!id || !root.findConversation(id)) return;

    root.service.request("conversations.resetNotificationSound", { conversationId: id }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
    });
  }

  // cancelBlock leaves the conversation blockConfirmOpen's question
  // named as it is.
  function cancelBlock(): void {
    root.blockConfirmOpen = false;
    root._blockConfirmId = "";
  }

  // setReminderOnCurrent snoozes or unsnoozes whichever conversation is
  // contextually current, the same way the other chat.* actions choose
  // one. at is the time to snooze until, in milliseconds, or 0 to clear.
  // Public, unlike the other toggles, because the palette's own
  // custom-snooze prompt (owned by WindowController, since it opens the
  // palette) also calls it once the user picks a time.
  function setReminderOnCurrent(at: real): void {
    const id = root._currentId();
    if (!id) return;

    root.service.request("conversations.setReminder", { conversationId: id, at: at || null }, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
    });
  }

  // _currentId is whichever conversation is contextually current: the
  // open conversation if one is showing, else the list cursor. Shared by
  // every chat.* action that applies to "the selected or open chat".
  function _currentId(): string {
    const state = root.service.uiState;
    return (state.pane === "conversation" && state.activeId) ? state.activeId : root.selectedId;
  }

  // _setOnCurrent flips boolean field on the contextually current
  // conversation via method, then offers to undo it; labelOn/labelOff name
  // the toast for each direction.
  function _setOnCurrent(method: string, field: string, labelOn: string, labelOff: string): void {
    const id = root._currentId();
    const conversation = id ? root.findConversation(id) : null;
    if (!conversation) return;

    const newValue = !conversation[field];
    const title = conversation.title;
    const params = { conversationId: id };
    params[field] = newValue;
    root.service.request(method, params, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._applyConversationUpdated(result);
      root._offerUndo(Undo.describeToggle(method, field, id, newValue, labelOn, labelOff, title));
    });
  }

  // _search asks the helper for conversations matching the query, or
  // falls back to the unfiltered list once the query is empty.
  function _search(): void {
    if (root.query.length === 0) {
      root._searchResults = [];
      root._syncModel();
      return;
    }

    // The helper answers requests concurrently, so a reply for an earlier
    // query can arrive after the latest one; only the latest counts.
    const query = root.query;
    const isCurrent = Rpc.guard(() => root.query, query);
    root.service.request("conversations.list", { query: query }, function(error, result) {
      if (!isCurrent()) return;
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._searchResults = result ?? [];
      root._syncModel();
    });
  }

  // _loadInFlight is true while a conversations.list request from
  // _loadAll is outstanding: the helper answers it with whatever state
  // held when asked, so a conversation.updated (or the other events
  // below) for a later change can arrive first and would otherwise be
  // overwritten the moment that older snapshot lands, e.g. a chat
  // archived after _loadAll was sent staying listed once it answers.
  property bool _loadInFlight: false

  // _queuedEvents holds every onEvent conversation event that arrived
  // while _loadInFlight, replayed in order once that answer lands, so
  // none of them are ever lost to an answer reflecting an earlier state.
  property var _queuedEvents: []

  // _syncScheduled is true while a batched model sync from a burst of
  // conversation.updated or unread.changed events is already queued
  // (see _scheduleSync).
  property bool _syncScheduled: false

  // _loadAll fetches every conversation, run once the helper is ready.
  function _loadAll(): void {
    root._loadInFlight = true;
    root.service.request("conversations.list", {}, function(error, result) {
      root._loadInFlight = false;
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.lastError = "";
      root._all = ConversationCap.capConversations(result ?? [], root._rowCap);
      if (root.query.length > 0) root._search();
      else root._syncModel();
      root._replayQueuedEvents();
    });
  }

  // _replayQueuedEvents applies, in order, every conversation event
  // _loadAll's own request held back while it was outstanding, then
  // flushes any conversation.updated events that queued into
  // _pendingConversationUpdates at once: this is already a one-shot
  // catch-up over a known, finished batch, not a live stream, so there
  // is no reason to wait for the next tick's Qt.callLater before the
  // list reflects it.
  function _replayQueuedEvents(): void {
    const events = root._queuedEvents;
    root._queuedEvents = [];
    for (const e of events) root._dispatchEvent(e.name, e.data);

    if (root._pendingConversationUpdates !== null) {
      root._flushPendingConversationUpdates();
      root._syncModel();
    }
  }

  // _dispatchEvent is onEvent's own handling of a conversation event,
  // shared with _replayQueuedEvents so a queued one runs exactly the
  // same way a live one would. conversation.updated and unread.changed
  // can arrive in a flood (a hostile service adding many conversations
  // at once), so their model sync is batched; account.removed is rare
  // and runs at once.
  function _dispatchEvent(name: string, data: var): void {
    if (name === "conversation.updated") root._applyConversationUpdatedFromEvent(data);
    else if (name === "unread.changed") root._scheduleSync();
    else if (name === "account.removed") root._dropAccount(data.accountId);
  }

  // _applyConversationUpdated upserts one conversation into the full list
  // and, while it is already part of the active search, into the search
  // results too, then folds it away at once if hiding or archiving just
  // dropped it from the standard list. Used for a reply to the user's own
  // request, so the model sync runs at once: the user is waiting on it.
  function _applyConversationUpdated(conversation: var): void {
    const beforeIds = root.visibleIds();
    root._upsertConversation(conversation);
    root._syncModel();
    root._foldIfNeeded(conversation.id, beforeIds);
  }

  // _upsertConversation inserts or replaces conversation in _all, and in
  // _searchResults while it is already part of the active search, then
  // applies the row cap (see ConversationCap.capConversations): a hostile
  // service flooding the account with new conversations must never grow
  // _all past _rowCap, however many events it takes to do it.
  function _upsertConversation(conversation: var): void {
    root._all = ConversationCap.capConversations(
      ListSync.upsertById(root._all, conversation, Rail.compareConversations), root._rowCap);

    if (root.query.length > 0 && root._searchResults.some((c) => c.id === conversation.id)) {
      root._searchResults = ListSync.upsertById(root._searchResults, conversation, Rail.compareConversations);
    }
  }

  // _applyConversationUpdatedFromEvent is conversation.updated's own
  // handling when the event comes from the helper rather than from a
  // reply to this controller's own request: O(1), just queuing the
  // update into _pendingConversationUpdates for _flushSync to apply -
  // along with every other update that lands in the same tick - in one
  // pass (see _pendingConversationUpdates above and docs/decisions.md).
  function _applyConversationUpdatedFromEvent(conversation: var): void {
    if (root._pendingConversationUpdates === null) {
      root._pendingConversationUpdates = new Map();
      root._pendingFoldBeforeIds = root.visibleIds();
    }
    root._pendingConversationUpdates.set(conversation.id, conversation);
    root._scheduleSync();
  }

  // _scheduleSync coalesces _syncModel across a burst of events arriving
  // in the same tick into one call, rather than one per event.
  function _scheduleSync(): void {
    if (root._syncScheduled) return;

    root._syncScheduled = true;
    Qt.callLater(root._flushSync);
  }

  // _flushSync runs the batched sync _scheduleSync queued: first the
  // whole queued batch of conversation updates, if any, then one model
  // sync covering everything that changed this tick.
  function _flushSync(): void {
    root._syncScheduled = false;
    root._flushPendingConversationUpdates();
    root._syncModel();
  }

  // _flushPendingConversationUpdates applies the whole queued batch to
  // _all (and _searchResults) in one upsert pass and one reassignment
  // each, then runs the fold check for every id the batch touched.
  // A no-op while nothing is queued.
  function _flushPendingConversationUpdates(): void {
    const pending = root._pendingConversationUpdates;
    if (pending === null) return;

    const beforeIds = root._pendingFoldBeforeIds;
    root._pendingConversationUpdates = null;
    root._pendingFoldBeforeIds = null;

    root._all = ConversationCap.capConversations(
      ListSync.upsertManyById(root._all, pending, Rail.compareConversations), root._rowCap);

    if (root.query.length > 0) {
      const searchIds = new Set(root._searchResults.map((c) => c.id));
      const inSearch = new Map();
      for (const [id, conversation] of pending) {
        if (searchIds.has(id)) inSearch.set(id, conversation);
      }
      if (inSearch.size > 0) {
        root._searchResults = ListSync.upsertManyById(root._searchResults, inSearch, Rail.compareConversations);
      }
    }

    root._foldPendingIds(pending.keys(), beforeIds);
  }

  // _foldPendingIds runs the fold check (see _foldIfNeeded) for every
  // id in a just-applied batch against one shared before/after
  // snapshot, rather than recomputing _visible() once per id the way
  // calling _foldIfNeeded itself in a loop would.
  function _foldPendingIds(ids: var, beforeIds: var): void {
    const beforeSet = new Set(beforeIds);
    const afterIds = new Set(root._visible().map((c) => c.id));

    for (const id of ids) {
      if (!beforeSet.has(id) || afterIds.has(id)) continue;

      if (root.selectedId === id) {
        const neighbor = Selection.afterRemoval(beforeIds, id);
        root.selectedId = neighbor;
        root._saveUiState({ selectedId: neighbor });
      }

      root.conversationFolded(id);
    }
  }

  // _foldIfNeeded moves the highlight off id once its row has just
  // vanished from the standard list: the neighbouring row it left behind
  // takes the highlight, by id, never by index. A query or show-all keeps
  // every row in view, so this is a no-op then. The caller finds out
  // through conversationFolded, so it can close id instead of opening the
  // neighbour onto it, which would mark the neighbour read.
  function _foldIfNeeded(id: string, beforeIds: var): void {
    if (!beforeIds.includes(id) || root._visible().some((c) => c.id === id)) return;

    if (root.selectedId === id) {
      const neighbor = Selection.afterRemoval(beforeIds, id);
      root.selectedId = neighbor;
      root._saveUiState({ selectedId: neighbor });
    }

    root.conversationFolded(id);
  }

  // _start restores the saved list state and loads the conversations once
  // the service is there. showAll replaces the older showOlder and
  // showArchived keys; a state saved before that change still turns it on
  // if either was on, so no one's chats resurface unexpectedly.
  function _start(): void {
    if (!root.service) return;

    const state = root.service.uiState ?? {}; // a service still starting has none yet
    root.railKey = state.railKey || "all";
    root.selectedId = state.selectedId || "";
    root.query = state.query || "";
    root.showAll = state.showAll ?? (state.showOlder || state.showArchived || false);
    if (root.service.status === "ready") root._loadAll();
  }

  // _dropAccount removes a removed account's conversations from the list,
  // moves the cursor off any of them the same way folding one away does,
  // and reports each one that was visible so an open conversation among
  // them closes instead of lingering on a deleted account.
  function _dropAccount(accountId: string): void {
    const beforeIds = root.visibleIds();
    const removedIds = root._all.filter((c) => c.accountId === accountId).map((c) => c.id);

    root._all = root._all.filter((c) => c.accountId !== accountId);
    root._searchResults = root._searchResults.filter((c) => c.accountId !== accountId);
    root._syncModel();

    if (removedIds.includes(root.selectedId)) {
      const neighbor = Selection.afterRemoval(beforeIds, root.selectedId);
      root.selectedId = neighbor;
      root._saveUiState({ selectedId: neighbor });
    }

    for (const id of removedIds) {
      if (beforeIds.includes(id)) root.conversationFolded(id);
    }
  }

  // _syncModel brings the ListModel in line with the current visible set,
  // in place: structural changes through ListSync.planSync, then a field
  // refresh so unread counts, previews and the time-dependent fields
  // _row computes (dimmed, dimLabel, reminderDue) stay current. Only a
  // row whose own fields actually changed is written: listModel.set
  // triggers every delegate bound to that row, so rewriting every
  // visible row on every call, changed or not, is what made a flood of
  // unrelated events cost O(visible) writes each.
  function _syncModel(): void {
    const visible = root._visible();
    const filtered = Rail.filter(root._all, root.railKey);
    root.hiddenCount = root.query.length > 0 || root.showAll || root.unreadView ? 0 : filtered.length - visible.length;
    const oldIds = [];
    for (let i = 0; i < listModel.count; i++) oldIds.push(listModel.get(i).id);

    const byId = ListSync.indexById(visible);
    for (const op of ListSync.planSync(oldIds, visible.map((c) => c.id))) root._applyOp(op, byId);

    for (let i = 0; i < visible.length; i++) {
      const row = root._row(visible[i]);
      if (!root._rowMatches(listModel.get(i), row)) listModel.set(i, row);
    }
  }

  // _rowMatches reports whether modelRow already holds every field of
  // row: a cheap field-by-field compare, done once per visible row, so
  // _syncModel can skip the model write for a row nothing changed on.
  function _rowMatches(modelRow: var, row: var): bool {
    for (const key in row) {
      if (modelRow[key] !== row[key]) return false;
    }
    return true;
  }

  // _row is a conversation as a list row; every field is filled since
  // ConversationList's delegate requires them all. dimmed and dimLabel only
  // mean anything in show-all. reminderDue applies in every view.
  function _row(conversation: var): var {
    const now = Date.now();
    const keepId = root._keepId();
    return Object.assign({}, conversation, {
      match: conversation.match ?? "",
      reminderAt: conversation.reminderAt ?? 0,
      dimmed: root.showAll && Rail.isDimmed(conversation, now, keepId),
      dimLabel: root.showAll ? Rail.dimLabel(conversation, now, keepId) : "",
      reminderDue: Rail.isDueReminder(conversation, now),
      blocked: conversation.blocked ?? false
    });
  }

  // _applyOp performs one ListSync operation on the ListModel. byId is the
  // visible set indexed once by _syncModel, so an insert looks its row up
  // in O(1) instead of scanning the list again for each one.
  function _applyOp(op: var, byId: var): void {
    if (op.op === "remove") listModel.remove(op.index);
    else if (op.op === "insert") listModel.insert(op.index, root._row(byId.get(op.id)));
    else if (op.op === "move") listModel.move(op.from, op.to, 1);
  }

  // _saveUiState merges patch into service.uiState as a new object, so a
  // copy someone read earlier never changes underneath them.
  function _saveUiState(patch: var): void {
    root.service.uiState = Object.assign({}, root.service.uiState, patch);
  }

  // Omarchy may hand over the service after the panel is created, or
  // replace it, so start-up runs whenever it arrives.
  onServiceChanged: root._start()
  Component.onCompleted: root._start()

  ListModel { id: listModel }

  Connections {
    target: root.service

    function onStatusChanged() {
      if (root.service.status === "ready") root._loadAll();
    }

    function onEvent(name, data) {
      if (root._loadInFlight) { root._queuedEvents.push({ name: name, data: data }); return; }
      root._dispatchEvent(name, data);
    }
  }
}
