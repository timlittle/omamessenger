import QtQuick
import "../lib/Selection.js" as Selection
import "../lib/Actions.js" as Actions
import "../lib/Rail.js" as Rail
import "../lib/Rpc.js" as Rpc
import "../lib/Links.js" as Links
import "../lib/Timeline.js" as TimelineJs

// Owns the open conversation itself: which one is open, paging through
// its messages, sending, retrying, scrolling and the typing indicator.
// The only controller that calls messages.send, messages.retry,
// conversations.markRead and ui.setFocus; paging through messages.list
// is delegated to the timeline child below, moving the highlighted
// message to the highlight child, and media downloads and playback to
// the media child, to keep this file within the size guideline.
//
// composer and photoViewer are set once, from whoever wires the
// controllers together, and are read through null-safe calls so this
// controller still works alone in a test that has no use for them.
// listController supplies the list cursor and the visible ids that
// chat.open, chat.next/prev and search.accept need.
//
// Item rather than QtObject: only a type with a default property can hold
// the timeline, highlight, media, Timer and Connections children below
// without naming them.
Item {
  id: root

  // service is the Service instance that owns the helper connection.
  property var service: null

  // listController supplies the list cursor and visible ids this
  // controller reads but does not own.
  property var listController: null

  // composer is the ComposerController whose draft, reply target and
  // attachment this controller reads when sending and clears when the
  // open conversation closes or switches.
  property var composer: null

  // photoViewer is the PhotoViewerController this controller hands a
  // photo to, and closes when the open conversation closes or switches.
  property var photoViewer: null

  // voiceController is the VoiceNoteController this controller asks to
  // play or pause a voice note, and reads playback state from for the
  // message list to show.
  property var voiceController: null

  // videoController is the VideoController this controller asks to
  // select, deselect or mute a video, and reads playback state from for
  // the message list to show.
  property var videoController: null

  // scheduledController owns the open conversation's queued "send later"
  // messages, so the highlight can move past the newest message into them.
  property var scheduledController: null

  // openExternally hands a local file to the user's own application, via
  // the helper's files.open method; a test overrides it with a recorder.
  property var openExternally: (path) => {
    if (!root.service) return;

    root.service.request("files.open", { path: path }, function(error) {
      if (error) console.warn("files.open failed: code=" + error.code);
    });
  }

  // mediaOpenCooldownMs is how long media (see MediaController) ignores
  // a repeat open of the same message after opening it; a test
  // shortens it to prove the cooldown clears rather than waiting out
  // the real default.
  property int mediaOpenCooldownMs: 5000

  // riskyConfirmIgnoreMs is how long a keyboard answer to the risky-open
  // question is dropped once it appears: the question can open on its
  // own, once a download finishes, while the user is still typing into
  // the composer, so the very next keystroke must not be read as a
  // deliberate "y" (see docs/decisions.md). A property, not a constant,
  // so a test can shorten it.
  property int riskyConfirmIgnoreMs: 600

  // _ignoringRiskyConfirmKeys is true for riskyConfirmIgnoreMs after the
  // risky-open question appears; run() drops its three key-driven
  // actions while this is true. A mouse click on one of its own buttons
  // still answers at once: aiming at a button is already deliberate.
  property bool _ignoringRiskyConfirmKeys: false

  // activeId is the open conversation's id, or "" when none is open.
  property string activeId: ""

  // conversation is the open Conversation, or null when none is open.
  property var conversation: null

  // pane is "list" or "conversation": which column a narrow window shows.
  property string pane: "list"

  // highlightedId is the message id j/k move through, by id rather than
  // index, so loading older history or a new message arriving never
  // moves it to a different message; see MessageHighlight, which owns
  // it, for the rest of the story.
  readonly property alias highlightedId: highlight.highlightedId

  // highlightedScheduledId is the queued "send later" message j/k point
  // at once past the newest loaded message; "" otherwise.
  readonly property alias highlightedScheduledId: highlight.highlightedScheduledId

  // messages is the loaded timeline, newest first.
  readonly property alias messages: timeline.model

  // annotations is Timeline.annotate's output, kept in step with messages.
  readonly property alias annotations: timeline.annotations

  // hasMore is true while an older page of messages may still exist.
  readonly property alias hasMore: timeline.hasMore

  // historyUnavailable is true once scrolling back asked the service for
  // older history and it could not be reached right now, such as a
  // WhatsApp account whose phone never answered; the UI shows this as a
  // note rather than treating it the same as genuinely having no more.
  readonly property alias historyUnavailable: timeline.historyUnavailable

  // timeline exposes the loaded messages to the sibling controllers that
  // read or change them: the composer, the photo viewer and reactions.
  readonly property alias timeline: timeline

  // riskyOpenConfirmOpen is true while media is asking whether to open
  // a file that could run code or load a web page, through media (see
  // MediaController.riskyConfirmOpen).
  readonly property alias riskyOpenConfirmOpen: media.riskyConfirmOpen

  // riskyOpenTarget is the sender's own claimed file name for
  // riskyOpenConfirmOpen's question (see MediaController.riskySentAs).
  readonly property alias riskyOpenTarget: media.riskySentAs

  // riskyOpenType is the real type riskyOpenConfirmOpen's question
  // will really open (see MediaController.riskyOpensAs).
  readonly property alias riskyOpenType: media.riskyOpensAs

  // typing is true while the other side is composing a reply.
  property bool typing: false

  // typingName is who is typing, for the header subtitle.
  property string typingName: ""

  // windowActive is whether the user can see the window: shown and
  // focused. The helper reads messages on arrival only while it is, and
  // otherwise notifies.
  property bool windowActive: true

  // subtitle is the line the header shows under the title: typing, group
  // size, or the account's connection status.
  readonly property string subtitle: root._subtitleText()

  // isGroup is true when the open conversation is a group chat.
  readonly property bool isGroup: root.conversation ? root.conversation.kind === "group" : false

  // groupMembers are the open group's members, for the composer's
  // @-mention picker; an empty list for a direct chat or while a
  // group's members are still loading.
  property var groupMembers: []

  // lastError is the safe text of the most recent request failure.
  property string lastError: timeline.lastError

  // notice is a brief, non-error confirmation for something that just
  // worked, such as copying or saving a message's photo or video (see
  // MediaController and MessageTimeline.notice).
  readonly property string notice: timeline.notice

  // voiceNotes is the playback state the message list reads for each
  // bubble's voice note player: which message, if any, is loaded,
  // whether it is actually playing right now (as opposed to loaded but
  // paused), how far into it, and whether in-window playback is
  // available at all. A plain summary rather than voiceController
  // itself, so a (recycled) bubble only ever reads data, never calls
  // into a controller. playing is its own field, separate from
  // playingId: a note stays "loaded" (playingId set) while paused, so a
  // bubble that only read playingId would show its pause glyph forever
  // once a note had played once.
  readonly property var voiceNotes: root.voiceController ? {
    available: root.voiceController.available,
    playingId: root.voiceController.playingId,
    playing: root.voiceController.playing,
    positionMs: root.voiceController.positionMs,
    durationMs: root.voiceController.durationMs
  } : ({ available: false, playingId: "", playing: false, positionMs: 0, durationMs: 0 })

  // videoPlayback is the playback state the message list reads for each
  // bubble's video: which message, if any, is selected to play, the
  // shared mute preference, and whether in-window playback is
  // available at all. A plain summary rather than videoController
  // itself, for the same reason voiceNotes is.
  readonly property var videoPlayback: root.videoController ? {
    playingId: root.videoController.playingId,
    muted: root.videoController.muted,
    available: root.videoController.available
  } : ({ playingId: "", muted: true, available: true })

  // scroll asks the caller to move the message view: "down", "up",
  // "pageDown", "pageUp", "newest" or "oldest".
  signal scroll(string direction)

  // scrollToMessageRequested asks the caller to scroll the message view
  // to a loaded message, by its local id.
  signal scrollToMessageRequested(string id)

  // linksRequested asks the caller to open the highlighted message's
  // link(s): one opens directly, several let the user choose.
  signal linksRequested(var urls)

  // handles reports whether this controller owns action.
  function handles(action: string): bool {
    return Actions.owner(action) === "conversation";
  }

  // run performs action, the only entry point a key router needs. It
  // returns false only for an action that found nothing to do, such as
  // pane.conversation with no conversation open, so the key router can
  // leave the key event unaccepted and let it fall through to the normal
  // focus chain instead of swallowing it for no reason.
  function run(action: string): bool {
    const handlers = {
      "chat.open": () => root._openSelected(),
      "search.accept": () => root._openFirstVisible(),
      "pane.conversation": () => root._showPane(),
      "pane.list": () => root._hidePane(),
      "message.highlightOlder": () => root._highlightOlder(),
      "message.highlightNewer": () => highlight.moveNewer(timeline, root._scheduledIds()),
      "message.open": () => root._openHighlighted(),
      "message.openLink": () => highlight.openLink(timeline),
      "message.goToQuote": () => highlight.goToQuote(timeline),
      "scroll.pageDown": () => root.scroll("pageDown"),
      "scroll.pageUp": () => root.scroll("pageUp"),
      "scroll.newest": () => root.scroll("newest"),
      "scroll.oldest": () => root.scroll("oldest"),
      "chat.next": () => root._step(1),
      "chat.prev": () => root._step(-1),
      "message.retry": () => root._retryHighlighted(),
      "message.play": () => root._playHighlighted(),
      "message.copyMedia": () => root._copyHighlighted(),
      "message.saveMedia": () => root._saveHighlighted(),
      "message.openExternal": () => root._openExternalHighlighted(),
      "unread.next": () => root._stepUnread(1),
      "unread.prev": () => root._stepUnread(-1),
      // Each one is a no-op, not a deferred answer, while the dialog
      // ignores keys (see riskyConfirmIgnoreMs): short-circuiting on
      // the flag both drops the key and skips the handler call.
      "openConfirm.save": () => root._ignoringRiskyConfirmKeys || root.saveRiskyToDownloads(),
      "openConfirm.accept": () => root._ignoringRiskyConfirmKeys || root.confirmRiskyOpen(),
      "openConfirm.cancel": () => root._ignoringRiskyConfirmKeys || root.cancelRiskyOpen(),
      "chat.playNotificationSound": () => root._previewNotificationSound()
    };

    const handler = handlers[action];
    return handler ? handler() !== false : true;
  }

  // open shows conversation: loads its messages, marks it read, tells the
  // helper the user is looking at it, and restores its draft.
  function open(conversation: var): void {
    if (!conversation || !conversation.id) return;

    root._setActive(conversation.id, conversation);
    if (root.listController) root.listController.selectId(conversation.id);
  }

  // openMessage opens conversation, the same as open(), then highlights
  // and scrolls to messageId once its initial page has loaded: the
  // command palette's "Messages" section needs Enter to land on the
  // exact message that matched, not just open the chat onto whatever
  // loads as newest. Best effort: a message older than the page that
  // loads is not found, and the highlight falls back to the newest
  // message, same as any other open.
  function openMessage(conversation: var, messageId: string): void {
    if (!conversation || !conversation.id) return;

    highlight.requestInitial(messageId);
    root._setActive(conversation.id, conversation);
    if (root.listController) root.listController.selectId(conversation.id);
  }

  // clearError dismisses the most recent request failure. lastError is a
  // binding onto timeline.lastError, so it cannot be assigned directly
  // without breaking that binding; this is the one place that clears the
  // real source instead.
  function clearError(): void {
    timeline.lastError = "";
  }

  // clearNotice dismisses the brief confirmation banner, the same way
  // clearError dismisses an error: a click on the banner, its own
  // auto-clear timer, or Escape (see WindowController).
  function clearNotice(): void {
    timeline.notice = "";
  }

  // closeIfOpen closes the open conversation if it is id: used when the
  // list reports id just folded out of the standard view, so the pane
  // goes back to the empty state instead of following the list's own
  // reselect onto a neighbour, which would mark that neighbour read as a
  // side effect of hiding or archiving this one.
  function closeIfOpen(id: string): void {
    if (root.activeId === id) root.close();
  }

  // close leaves the open conversation: tells the helper no one is
  // looking, and switches the pane back to the list.
  function close(): void {
    if (!root.activeId) return;

    root.service.request("ui.setFocus", { conversationId: "", windowActive: false }, function() {});
    root.activeId = "";
    root.conversation = null;
    root.groupMembers = [];
    root.pane = "list";
    highlight.clear();
    if (root.composer) root.composer.cancelReply();
    if (root.photoViewer) root.photoViewer.close();
    root.saveUiState({ activeId: "", pane: "list" });
    root._resetTyping();
  }

  // loadOlder fetches the page of messages before the oldest one loaded.
  // The conversation open right now is captured so the reply can be
  // dropped if the user has since closed it or switched to another one.
  function loadOlder(): void {
    if (!root.activeId) return;

    const id = root.activeId;
    timeline.loadOlder(root.service, id, Rpc.guard(() => root.activeId, id), root.isGroup);
  }

  // send submits text, and whatever the composer holds as its attachment,
  // to the open conversation, answering the message replyToId names, if
  // any, and carrying mentions, its resolved @-mention tokens. Sending
  // clears the attachment and the reply, whether or not it succeeds, the
  // same as it clears the composer's text, and drops any remembered
  // command-palette jump target: once the user has sent a message,
  // leaving writing mode should show the newest message again, not the
  // one they searched for earlier.
  function send(text: string, replyToId: string, mentions: var): void {
    const attachment = root.composer ? root.composer.attachmentPath : "";
    if (!root.activeId || (!text && !attachment)) return;

    const attachmentName = root.composer ? root.composer.attachmentName : "";
    const params = { conversationId: root.activeId, text: text };
    if (attachment) params.attachment = attachmentName ? { path: attachment, name: attachmentName } : { path: attachment };
    if (replyToId) params.replyTo = replyToId;
    if (mentions && mentions.length > 0) params.mentions = mentions;

    root.service.request("messages.send", params, function(error, result) {
      if (error) { timeline.lastError = Rpc.errorText(error); return; }
      timeline.lastError = "";
      root.applyMessage(result);
    });
    if (root.composer) {
      root.composer.removeAttachment();
      root.composer.cancelReply();
    }
    highlight.clearJump();
  }

  // scrollToReply asks the caller to scroll to the message a reply
  // quotes, by the remote id Telegram gave it, when it is loaded.
  function scrollToReply(remoteId: string): void {
    const id = timeline.localIdForRemote(remoteId);
    if (id) root.scrollToMessageRequested(id);
  }

  // fetchMedia downloads a message's photo, sticker or voice note and
  // shows it once it is here, through media (see MediaController): the
  // automatic fetch a row's own visibility asks for.
  function fetchMedia(id: string): void {
    media.fetchMedia(timeline, id);
  }

  // retryMedia downloads a message's photo, sticker or voice note
  // deliberately, through media (see MediaController): the tap-to-load
  // action offered once fetchMedia's own automatic fetch was refused
  // only for being too large.
  function retryMedia(id: string): void {
    media.retryMedia(timeline, id);
  }

  // openMedia opens a message's photo, video, file or voice note, through
  // media (see MediaController).
  function openMedia(id: string): void {
    media.openMedia(timeline, id);
  }

  // downloadMedia asks the helper for a message's media once, through
  // media (see MediaController); play also asks for the in-window play
  // copy for the photo viewer to open a video straight into.
  function downloadMedia(id: string, report: bool, play: bool, done: var): void {
    media.downloadMedia(timeline, id, report, false, play, done);
  }

  // toggleVideo selects, deselects or pauses a message's video, through
  // media (see MediaController).
  function toggleVideo(id: string): void {
    media.toggleVideo(timeline, id);
  }

  // toggleVideoMute flips the shared mute preference every video reads.
  function toggleVideoMute(): void {
    if (root.videoController) root.videoController.setMuted(!root.videoController.muted);
  }

  // copyMedia asks the helper to copy a message's photo or video to
  // the clipboard, through media (see MediaController).
  function copyMedia(id: string): void {
    media.copyMedia(timeline, id);
  }

  // saveMedia saves a message's photo or video into the downloads
  // directory, through media (see MediaController).
  function saveMedia(id: string): void {
    media.saveMedia(timeline, id);
  }

  // openMediaExternal opens a message's photo or video in the user's
  // own application, bypassing the in-app viewer or player, through
  // media (see MediaController).
  function openMediaExternal(id: string): void {
    media.openExternal(timeline, id);
  }

  // confirmRiskyOpen opens the file riskyOpenConfirmOpen's question is
  // about, through media (see MediaController).
  function confirmRiskyOpen(): void {
    media.confirmRiskyOpen();
  }

  // cancelRiskyOpen leaves riskyOpenConfirmOpen's question answered
  // without opening its file, through media (see MediaController).
  function cancelRiskyOpen(): void {
    media.cancelRiskyOpen();
  }

  // saveRiskyToDownloads saves riskyOpenConfirmOpen's question's file
  // into the downloads directory instead of opening it, through media
  // (see MediaController).
  function saveRiskyToDownloads(): void {
    media.saveRiskyToDownloads();
  }

  // retryMessage resends one failed outgoing message by id.
  function retryMessage(id: string): void {
    if (!id) return;

    root.service.request("messages.retry", { messageId: id }, function(error, result) {
      if (error) { timeline.lastError = Rpc.errorText(error); return; }
      timeline.lastError = "";
      root.applyMessage(result);
    });
  }

  // setWindowActive records whether the window is shown and focused, and
  // tells the helper.
  function setWindowActive(active: bool): void {
    if (root.windowActive === active) return;

    root.windowActive = active;
    root._reportFocus();
  }

  // _reportFocus tells the helper what the user is looking at. The panel
  // reports focus as it is created, possibly before Omarchy hands it the
  // service, so it is reported again when the service arrives.
  function _reportFocus(): void {
    if (!root.service) return;

    root.service.request("ui.setFocus", { conversationId: root.activeId, windowActive: root.windowActive }, function() {});
  }

  // _openSelected opens whatever the list cursor currently points at,
  // or the first visible row when nothing is selected yet: the footer
  // always calls this "Open chat", so Enter must do something the
  // first time it is pressed, not only once a j/k has set a cursor.
  function _openSelected(): void {
    if (!root.listController) return;

    const id = root.listController.selectedId || root.listController.visibleIds()[0];
    if (!id) return;

    root._openById(id);
  }

  // _openFirstVisible opens the first row a search matched.
  function _openFirstVisible(): void {
    if (!root.listController) return;

    const ids = root.listController.visibleIds();
    if (ids.length === 0) return;

    root.listController.leaveSearch();
    root._openById(ids[0]);
  }

  // _step opens the next or previous chat in the visible list, relative
  // to whichever chat is "current": the open conversation, or, with none
  // open, the list's own cursor, so this works the same browsing the
  // list as it does once a conversation is open.
  function _step(delta: int): void {
    if (!root.listController) return;

    const around = root.activeId || root.listController.selectedId;
    const next = Selection.move(root.listController.visibleIds(), around, delta);
    if (next && next !== around) root._openPreservingMode(next);
  }

  // _stepUnread jumps to the next, or with a negative delta the previous,
  // unread conversation and opens it, from any mode: the list, an open
  // conversation, or the all-unreads view, the same as _step does for
  // chat.next/prev.
  function _stepUnread(delta: int): void {
    if (!root.listController) return;

    const ids = root.listController.visibleIds();
    const conversations = root.listController.findConversations(ids);
    const ordered = delta > 0 ? conversations : conversations.slice().reverse();
    const around = root.activeId || root.listController.selectedId;
    const next = Selection.nextUnread(ordered, around);
    if (next) root._openPreservingMode(next);
  }

  // _openPreservingMode opens id the way chat.next/prev and
  // unread.next/prev do: opening a conversation always focuses the
  // composer by default (see MessengerLayout's onActiveIdChanged), which
  // would otherwise drag a scrolling user into writing, or move them
  // away from the keyboard they were already writing on. This keeps
  // whichever mode they were already in instead.
  function _openPreservingMode(id: string): void {
    const wasWriting = root.composer ? root.composer.composeFocused : false;
    root._openById(id);
    if (!wasWriting && root.composer) root.composer.leaveComposeRequested();
  }

  // _openById looks the conversation up through listController and opens it.
  function _openById(id: string): void {
    const conversation = root.listController ? root.listController.findConversation(id) : null;
    root._setActive(id, conversation);
    if (root.listController) root.listController.selectId(id);
  }

  // _setActive is the common work for opening a conversation, whatever
  // found it: the list cursor, a search result or the new-chat dialog.
  // conversation is copied into a plain object, since it may be a live
  // ListModel row that can change shape or trigger a Qt binding-loop
  // false positive if stored by reference.
  function _setActive(id: string, conversation: var): void {
    root.activeId = id;
    root.conversation = conversation ? Object.assign({}, conversation) : conversation;
    root.groupMembers = [];
    root.pane = "conversation";
    highlight.clear();
    if (root.composer) root.composer.restore(id);
    if (root.photoViewer) root.photoViewer.close();
    root._resetTyping();
    root.saveUiState({ activeId: id, pane: "conversation" });
    timeline.loadInitial(root.service, id, Rpc.guard(() => root.activeId, id), root.isGroup);
    root.service.request("conversations.markRead", { conversationId: id }, function() {});
    root.service.request("ui.setFocus", { conversationId: id, windowActive: root.windowActive }, function() {});
    root._loadMembers(id);
  }

  // _loadMembers fetches a group's members for the @-mention picker,
  // applying the result only if id is still the open conversation by
  // the time the helper answers. A direct chat, or a service that lists
  // no members, simply gets an empty list back; neither is an error
  // worth showing.
  function _loadMembers(id: string): void {
    if (!root.isGroup) return;

    const isCurrent = Rpc.guard(() => root.activeId, id);
    root.service.request("conversations.members", { conversationId: id }, function(error, result) {
      if (error || !isCurrent()) return;
      root.groupMembers = result.members || [];
    });
  }

  // _showPane brings the conversation column forward without reopening
  // it, or does nothing when there is no open conversation to show: that
  // no-op reports false, so Tab falls through to the normal focus chain
  // (reaching the empty state's own buttons) instead of being swallowed.
  function _showPane(): bool {
    if (!root.activeId) return false;

    root.pane = "conversation";
    root.saveUiState({ pane: "conversation" });
    return true;
  }

  // _hidePane brings the list column forward, leaving the conversation
  // open. Always a real change, since this is only ever reached from the
  // "conversation" key context, which already means the pane was showing
  // the conversation.
  function _hidePane(): bool {
    root.pane = "list";
    root.saveUiState({ pane: "list" });
    return true;
  }

  // resetHighlight moves the highlight for leaving writing mode with
  // Escape: back to a command-palette jump target that is still
  // remembered and still loaded, so searching for a message and then
  // looking around never loses it, or the newest loaded message
  // otherwise, the same as it always has. Idempotent: calling it again
  // while already there changes nothing.
  function resetHighlight(): void {
    highlight.leaveWriting(timeline);
  }

  // _highlightOlder moves the highlight one message toward older, or, at
  // the oldest loaded message, asks for more history instead of
  // overscrolling, leaving the highlight where it is until that page
  // arrives.
  function _highlightOlder(): void {
    if (highlight.moveOlder(timeline, root._scheduledIds())) root.loadOlder();
  }

  // _scheduledIds returns the open conversation's queued message ids,
  // soonest due first, for the highlight to move into.
  function _scheduledIds(): var {
    if (!root.scheduledController || !root.activeId) return [];
    return root.scheduledController.forConversation(root.activeId).map((m) => m.id);
  }

  // _reconcileHighlightedScheduled moves the highlight off a queued row
  // that just stopped being queued (sent or cancelled), onto the next
  // soonest due, or back to the newest loaded message.
  function _reconcileHighlightedScheduled(): void {
    if (!root.highlightedScheduledId) return;

    const ids = root._scheduledIds();
    if (ids.includes(root.highlightedScheduledId)) return;

    if (ids.length > 0) { highlight.highlightedScheduledId = ids[0]; return; }

    highlight.highlightedScheduledId = "";
    highlight.highlightedId = timeline.newestId();
  }

  // _openHighlighted opens the highlighted message's photo, video or
  // file, or the real link a link preview card stands in for, the same
  // one a click on the card itself would open (see
  // MessageBubbleContent.qml); a poll has no single action a click
  // would take either, so Enter does nothing for one, and for anything
  // else it carries none of, rather than guessing at some other action.
  function _openHighlighted(): void {
    const id = highlight.highlightedId;
    if (!id) return;

    const media = timeline.media(id);
    if (!media) return;
    if (media.kind === "poll") return;

    if (media.kind === "link") {
      root._openLinkPreview(id, media);
      return;
    }

    root.openMedia(id);
  }

  // _openLinkPreview asks the caller to open id's own link preview's
  // real target, exactly as a click on its card would (see
  // Links.previewTarget), through the same linksRequested path "o"
  // already uses for a link found in a message's own text.
  function _openLinkPreview(id: string, media: var): void {
    const url = media.url || "";
    if (!url) return;

    const message = timeline.find(id) || {};
    const text = message.text || "";
    const mentions = TimelineJs.mentions(message);
    const formatting = TimelineJs.formatting(message);
    root.linksRequested([Links.previewTarget(url, text, mentions, formatting, media.title || "")]);
  }

  // _retryHighlighted resends the highlighted message, only when it is
  // itself a failed outgoing one.
  function _retryHighlighted(): void {
    const m = timeline.find(highlight.highlightedId);
    if (m && m.outgoing && m.status === "failed") root.retryMessage(m.id);
  }

  // _playHighlighted starts or pauses the highlighted message's video,
  // the keyboard equivalent of clicking it; does nothing when the
  // highlighted message carries no video.
  function _playHighlighted(): void {
    const media = timeline.media(highlight.highlightedId);
    if (media && media.kind === "video") root.toggleVideo(highlight.highlightedId);
  }

  // _copyHighlighted copies the highlighted message's photo or video to
  // the clipboard; does nothing for any other kind.
  function _copyHighlighted(): void {
    if (root._hasCopyableMedia()) root.copyMedia(highlight.highlightedId);
  }

  // _saveHighlighted saves the highlighted message's photo or video
  // into the downloads directory; does nothing for any other kind.
  function _saveHighlighted(): void {
    if (root._hasCopyableMedia()) root.saveMedia(highlight.highlightedId);
  }

  // _openExternalHighlighted opens the highlighted message's photo or
  // video in the user's own application; does nothing for any other
  // kind.
  function _openExternalHighlighted(): void {
    if (root._hasCopyableMedia()) root.openMediaExternal(highlight.highlightedId);
  }

  // _previewNotificationSound plays the open conversation's notification
  // sound on demand, and reports why in a toast when nothing is heard.
  function _previewNotificationSound(): void {
    if (!root.service || !root.conversation) return;

    root.service.playNotificationSoundForConversation(root.conversation, function(outcome) {
      if (outcome === "silent") {
        timeline.notice = "No notification sound set for this chat · set one with Set notification sound…";
      } else if (outcome === "doNotDisturb") {
        timeline.notice = "Do not disturb is on";
      }
    });
  }

  // _hasCopyableMedia reports whether the highlighted message carries a
  // photo or video: the kinds copy, save and open-externally act on.
  function _hasCopyableMedia(): bool {
    const media = timeline.media(highlight.highlightedId);
    return !!media && (media.kind === "photo" || media.kind === "video");
  }

  // applyMessage applies a sent, retried or pushed message to the
  // timeline, ignoring one for a conversation that is not the open one.
  // Resets the highlight if the capped timeline just aged it out.
  function applyMessage(message: var): void {
    if (message.conversationId !== root.activeId) return;
    if (timeline.upsert(message, root.isGroup, highlight.highlightedId)) highlight.reset(timeline);
  }

  // _removeMessage drops a deleted message from the timeline, ignoring
  // one for a conversation that is not the open one. Moves the
  // highlight to the newest loaded message once its own row is the
  // one removed, the same as an evicted row's highlight already moves
  // (see applyMessage's own upsert call below): otherwise nothing
  // stays highlighted at all, and r/e/d/Enter do nothing until the
  // next j/k.
  function _removeMessage(data: var): void {
    if (data.conversationId !== root.activeId) return;

    const wasHighlighted = data.messageId === highlight.highlightedId;
    timeline.remove(data.messageId, root.isGroup);
    if (wasHighlighted) highlight.reset(timeline);
  }

  // _handleTyping applies a typing event for the open conversation; events
  // for any other conversation are ignored.
  function _handleTyping(data: var): void {
    if (data.conversationId !== root.activeId) return;

    if (data.active) {
      root.typing = true;
      root.typingName = data.name;
      typingTimer.restart();
    } else {
      root._resetTyping();
    }
  }

  // _resetTyping clears the typing indicator and its expiry timer.
  function _resetTyping(): void {
    typingTimer.stop();
    root.typing = false;
    root.typingName = "";
  }

  // _subtitleText computes the header's subtitle: typing wins, then group
  // size or the owning account's connection status, with that account's
  // own display name appended once more than one account shares its
  // service (see Rail.accountSuffix), so it is never ambiguous which
  // one a conversation belongs to.
  function _subtitleText(): string {
    if (root.typing) return root.typingName ? (root.typingName + " is typing…") : "typing…";
    if (!root.conversation) return "";

    const base = root.conversation.kind === "group" ? root.conversation.members + " members" : root._accountStatusText();

    return root._withAccountSuffix(base);
  }

  // _accountStatusText names the open conversation's own account's
  // connection state, for a direct chat's subtitle.
  function _accountStatusText(): string {
    const account = (root.service ? root.service.accounts : []).find((a) => a.id === root.conversation.accountId);
    return account ? (account.status.charAt(0).toUpperCase() + account.status.slice(1)) : "";
  }

  // _withAccountSuffix appends the open conversation's account's own
  // display name to base, only when its service has more than one
  // account; base alone otherwise.
  function _withAccountSuffix(base: string): string {
    const accounts = root.service ? root.service.accounts : [];
    const account = accounts.find((a) => a.id === root.conversation.accountId);
    const suffix = Rail.accountSuffix(account, accounts);
    if (!suffix) return base;

    return base ? base + " · " + suffix : suffix;
  }

  // saveUiState merges patch into service.uiState as a new object, so a
  // copy someone read earlier never changes underneath them. The composer
  // reuses this to save a draft under the same durable state.
  function saveUiState(patch: var): void {
    root.service.uiState = Object.assign({}, root.service.uiState, patch);
  }

  // Omarchy may hand over the service after the panel is created, or
  // replace it, so start-up runs whenever it arrives.
  onServiceChanged: {
    root._restore();
    root._reportFocus();
  }
  Component.onCompleted: root._restore()

  // Starts or clears the risky-open question's own key-ignore window
  // (see riskyConfirmIgnoreMs) whenever it opens or closes.
  onRiskyOpenConfirmOpenChanged: {
    if (root.riskyOpenConfirmOpen) {
      root._ignoringRiskyConfirmKeys = true;
      riskyConfirmIgnoreTimer.restart();
      return;
    }
    riskyConfirmIgnoreTimer.stop();
    root._ignoringRiskyConfirmKeys = false;
  }

  // _restore reopens the conversation that was open when the panel was
  // last destroyed, once the service is there.
  function _restore(): void {
    if (!root.service) return;

    const state = root.service.uiState ?? {}; // a service still starting has none yet
    root.pane = state.pane || "list";
    if (state.activeId) {
      root.activeId = state.activeId;
      root.conversation = root.listController ? root.listController.findConversation(state.activeId) : null;
      if (root.composer) root.composer.restore(state.activeId);
      if (root.service.status === "ready") {
        timeline.loadInitial(root.service, state.activeId, Rpc.guard(() => root.activeId, state.activeId), root.isGroup);
        root._loadMembers(state.activeId);
      }
    }
  }

  // A restored chat's page can load before the list says it is a group,
  // so sender names are recomputed whenever that becomes known.
  onIsGroupChanged: timeline.reannotate(root.isGroup)

  MessageTimeline {
    id: timeline
    onInitialLoaded: {
      timeline.reannotate(root.isGroup); // the page was annotated with isGroup as it was when requested
      highlight.applyInitial(timeline);
    }
  }

  MessageHighlight {
    id: highlight
    onScrollRequested: (id) => root.scrollToMessageRequested(id)
    onLinksRequested: (urls) => root.linksRequested(urls)
  }

  MediaController {
    id: media
    service: root.service
    photoViewer: root.photoViewer
    voiceController: root.voiceController
    videoController: root.videoController
    openExternally: root.openExternally
    cooldownMs: root.mediaOpenCooldownMs
  }

  Timer {
    id: typingTimer
    interval: 6000
    onTriggered: root._resetTyping()
  }

  // riskyConfirmIgnoreTimer clears _ignoringRiskyConfirmKeys once the
  // risky-open question has been showing long enough to read.
  Timer {
    id: riskyConfirmIgnoreTimer
    interval: root.riskyConfirmIgnoreMs
    onTriggered: root._ignoringRiskyConfirmKeys = false
  }

  Connections {
    target: root.service

    function onStatusChanged() {
      if (root.service.status !== "ready") return;

      // A helper that just restarted starts with nobody's focus
      // recorded, even though the UI never closed this conversation, so
      // it has to be told again who is looking (see Ingest.Looked in
      // backend/internal/app/ingest.go, which catches up any backlog
      // this uncovers).
      root._reportFocus();
      // Guarded the same way open() and _restoreActiveFromState guard
      // their own loadInitial: opening another conversation before
      // this reply lands must drop it, not merge a stale page into
      // whichever timeline is open by then.
      if (root.activeId) timeline.loadInitial(root.service, root.activeId, Rpc.guard(() => root.activeId, root.activeId), root.isGroup);
    }

    function onEvent(name, data) {
      if (name === "message.added" || name === "message.updated") root.applyMessage(data);
      else if (name === "message.removed") root._removeMessage(data);
      else if (name === "typing") root._handleTyping(data);
      else if (name === "conversation.updated" && data.id === root.activeId) root.conversation = data;
    }
  }

  // A recreated panel starts before the list has loaded, so the open
  // conversation is filled in, and the helper told it is being looked at,
  // as soon as the list knows it.
  Connections {
    target: root.listController

    function onRailItemsChanged() {
      if (!root.activeId || root.conversation) return;

      root.conversation = root.listController.findConversation(root.activeId);
      if (root.conversation)
        root.service.request("ui.setFocus", { conversationId: root.activeId, windowActive: root.windowActive }, function() {});
    }
  }

  // Keeps the highlight on a valid queued row whenever the queue changes.
  Connections {
    target: root.scheduledController

    function onAllChanged() {
      root._reconcileHighlightedScheduled();
    }
  }
}
