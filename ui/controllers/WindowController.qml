import QtQuick
import "../lib/Navigation.js" as Navigation
import "../lib/Actions.js" as Actions
import "../lib/Keymap.js" as Keymap
import "../lib/Palette.js" as Palette
import "../lib/ScheduledAction.js" as ScheduledAction
import "../lib/Rpc.js" as Rpc
import "../lib/ErrorBanner.js" as ErrorBanner
import "../lib/Links.js" as Links
import "../lib/WhatsNew.js" as WhatsNew
import "../lib/Toast.js" as Toast

// Owns the command palette, closing and quitting (which ask first), and
// the Escape chain. The palette runs commands through whichever
// controller owns them, and Escape needs to know what the others are
// showing, so it holds references to them, set once by whoever wires the
// controllers together.
//
// Item rather than QtObject: it holds the debounced message search timer
// below.
Item {
  id: root

  // service is the Service instance that owns the helper connection.
  property var service: null

  // listController supplies conversations for the palette and is read for
  // the Escape chain.
  property var listController: null

  // conversationController is read and closed by the Escape chain, opens
  // conversations chosen in the palette, and opens and highlights a
  // message chosen from its "Messages" section.
  property var conversationController: null

  // composerController is read and cleared by the Escape chain, and runs
  // the command palette's composer commands.
  property var composerController: null

  // photoViewerController is read and closed by the Escape chain.
  property var photoViewerController: null

  // reactionsController is read and closed by the Escape chain, and runs
  // the command palette's "react to the highlighted message" command.
  property var reactionsController: null

  // pollsController runs the command palette's "vote in the highlighted
  // poll" command. Vote mode's own Escape is bound directly in the
  // pollVote key context, not through this controller's Escape chain,
  // so it needs no entry in _navState or the "close-…" handlers below.
  property var pollsController: null

  // deleteController is read and closed by the Escape chain, and runs
  // the command palette's "delete the highlighted message" command.
  property var deleteController: null

  // dialogController is read and closed by the Escape chain.
  property var dialogController: null

  // accountController adds accounts from the palette and is closed by the
  // Escape chain.
  property var accountController: null

  // scheduledController owns queued "send later" messages.
  property var scheduledController: null

  // _scheduledAction is which action a "scheduledMessagesForChat" picker
  // pick will apply, set by _runScheduledAction below.
  property string _scheduledAction: ""

  // openExternalLink asks the helper to open an external URL through the
  // desktop portal rather than running xdg-open directly (see
  // docs/decisions.md). Overridable so a test can record the call instead
  // of truly opening it. Refuses anything Links.cannotOpenSafely would,
  // as defence in depth: openLink already keeps such a link out of this
  // direct path, but nothing else should be trusted to have checked.
  property var openExternalLink: (url) => {
    if (!root.service || Links.cannotOpenSafely(url)) return;

    root.service.request("links.open", { url: url }, function(error) {
      if (!error) return;

      root.lastError = Rpc.errorReason(error) === "unavailable"
        ? "Couldn't open the link: no desktop portal"
        : Rpc.errorText(error);
    });
  }

  // linkConfirmOpen is true while asking whether to open a link whose
  // own visible text does not read as the same destination as where
  // it actually goes (see openLink and Links.needsConfirmation).
  property bool linkConfirmOpen: false

  // pendingLinkURL is the link linkConfirmOpen's own question is
  // about, shown in full so the question answers exactly what the
  // link's own href is.
  property string pendingLinkURL: ""

  // paletteOpen shows the command palette.
  property bool paletteOpen: false

  // paletteMode is "commands", "conversations", "links" or
  // "keyBindings": what the palette lists.
  property string paletteMode: "commands"

  // bindings are the effective key bindings (defaults merged with the
  // user's keys.conf overrides), read for the palette's own commands
  // list and its "Show key bindings" dump.
  readonly property var bindings: Keymap.effectiveBindings(root.service)

  // paletteQuery is the palette's search text.
  property string paletteQuery: ""

  // paletteIndex is the highlighted row, counting the "Conversations"
  // section first and the "Messages" section after it, in "conversations"
  // mode; just paletteResults in every other mode.
  property int paletteIndex: 0

  // linkChoices are the links offered when the palette opens in "links"
  // mode: the highlighted message's own links, set by openLinkChooser.
  property var linkChoices: []

  // _messageSearchResults is the debounced message search's last answer:
  // conversations.list's own result shape, the same request Ctrl+G used
  // before it became an alias for this palette (see _searchMessages).
  property var _messageSearchResults: []

  // paletteResults are the matching commands, conversations, links, or,
  // in "snoozeCustom" mode, the one row previewing the typed time, best
  // first (or the only candidate, for snoozeCustom). In "conversations"
  // mode this is the palette's "Conversations" section alone, filtered
  // and ordered locally from whatever the list has already loaded;
  // paletteMessageResults is the separate "Messages" section, from the
  // server. See Palette.js's MODES table for what each mode matches.
  readonly property var paletteResults: Palette.results(root.paletteMode, root._paletteContext())

  // paletteMessageResults is the palette's "Messages" section: messages
  // whose text matched paletteQuery, newest or best match first, empty
  // outside "conversations" mode or before the debounce has fired.
  readonly property var paletteMessageResults: root.paletteMode === "conversations"
    ? Palette.messageRows(root._messageSearchResults) : []

  // _keyBindingConflicts/_keyBindingErrors read Service's report of
  // keys.conf, or nothing for a service too old to have one.
  readonly property var _keyBindingConflicts: (root.service && root.service.keyBindingConflicts) || []
  readonly property var _keyBindingErrors: (root.service && root.service.keyBindingErrors) || []

  // paletteItems are paletteResults turned into rows to show ({label,
  // detail, keys, unread, section}), by whichever mode owns
  // paletteMode; see Palette.js's MODES table. Conversations carry
  // their unread count so PaletteRow can show the same badge the list
  // does; a message row shows its sender and snippet as the label and
  // its conversation as the detail.
  readonly property var paletteItems: Palette.items(root.paletteMode, root.paletteResults, root._paletteContext())

  // confirmingClose shows the question asking what closing should do.
  property bool confirmingClose: false

  // confirmIndex is the close question's highlighted choice: 0 Cancel, 1
  // Quit, 2 Keep in background (its safe default), left to right.
  property int confirmIndex: 2

  // lastError is the safe text of the most recent request failure run
  // from this controller itself (the palette's message search and the
  // health check).
  property string lastError: ""

  // errorBannerTimeoutMs is how long the helper-error banner stays shown
  // before it clears itself; a property rather than a literal so a test
  // can shrink the wait instead of sitting through the real six seconds.
  property int errorBannerTimeoutMs: 6000

  // errorBannerText is the safe text of whichever controller most
  // recently failed a request, shown as Panel's dismissible banner.
  // ErrorBanner.pick keeps the priority among the seven sources (the
  // open conversation, reactions, delete, the list, the new-chat
  // dialog, polls, this controller itself) in one tested function
  // instead of inline QML.
  readonly property string errorBannerText: ErrorBanner.pick([
    root.conversationController ? root.conversationController.lastError : "",
    root.reactionsController ? root.reactionsController.lastError : "",
    root.deleteController ? root.deleteController.lastError : "",
    root.listController ? root.listController.lastError : "",
    root.dialogController ? root.dialogController.lastError : "",
    root.pollsController ? root.pollsController.lastError : "",
    root.lastError
  ])
  onErrorBannerTextChanged: {
    if (root.errorBannerText) errorBannerTimer.restart();
    else errorBannerTimer.stop();
  }

  // _updateHintDismissed is set once the one-time "Updated to vX" hint
  // (see toastText) has been dismissed, so it never comes back for the
  // rest of this run even though service.showUpdateHint itself stays
  // true until the next restart.
  property bool _updateHintDismissed: false

  // toastText is a brief, non-error heads-up shown in the toast pill above
  // the composer: the update hint takes priority, then whatever a
  // controller's own notice has to say.
  readonly property string toastText: Toast.pickText(
    !root._updateHintDismissed && !!root.service && root.service.showUpdateHint,
    root.service ? WhatsNew.hintText(root.service.appVersion) : "",
    (root.conversationController ? root.conversationController.notice : "")
      || (root.listController ? root.listController.notice : "")
      || (root.service ? root.service.accountNotice : "")
  )

  // doctorOpen shows the health check report.
  property bool doctorOpen: false

  // doctorChecks are the report's checks: [{name, ok, detail}], from the
  // helper's helper.doctor method.
  property var doctorChecks: []

  // whatsNewOpen shows the "What's new" overlay, listing
  // service.whatsNewReleases.
  property bool whatsNewOpen: false

  // whatsNewIndex is the release currently scrolled to in the overlay,
  // moved by j/k or the arrow keys; the overlay uses it to keep that
  // release in view.
  property int whatsNewIndex: 0

  // hideRequested asks the caller to hide the window. The panel turns
  // this into shell.hide, since only it holds the shell facade.
  signal hideRequested()

  // handles reports whether this controller owns action.
  function handles(action: string): bool {
    return Actions.owner(action) === "window";
  }

  // run performs action, the only entry point a key router needs.
  function run(action: string): void {
    const handlers = {
      "palette.commands": () => root.openPalette("commands"),
      "palette.conversations": () => root.openPalette("conversations"),
      // Ctrl+G used to focus the list's own inline search field; it now
      // opens this same palette, so there is one search to reach for
      // instead of two. See docs/shortcuts.md.
      "search.focus": () => root.openPalette("conversations"),
      "chat.snoozeCustom": () => root.openPalette("snoozeCustom"),
      // Nothing to schedule (no draft, no attachment) opens no
      // prompt: _scheduleDraft's own "no text" guard only ever runs
      // once a time is picked, so opening it anyway let a person pick
      // a time for nothing.
      "compose.sendLater": () => {
        const hasDraft = !!(root.composerController && (root.composerController.draft.trim() || root.composerController.attachmentPath));
        if (hasDraft) root.openPalette("sendLaterCustom");
      },
      "scheduled.show": () => root.openPalette("scheduledMessages"),
      "scheduled.sendNow": () => root._runScheduledAction("sendNow"),
      "scheduled.edit": () => root._runScheduledAction("edit"),
      "scheduled.cancel": () => root._runScheduledAction("cancel"),
      "palette.down": () => root.movePalette(1),
      "palette.up": () => root.movePalette(-1),
      "palette.accept": () => root.acceptPalette(root.paletteIndex),
      "window.hide": () => root.askToClose(),
      "app.quit": () => root.quit(),
      "helper.retryInstall": () => root.retryInstall(),
      "helper.doctor": () => root.runDoctor(),
      "whatsNew.show": () => root.openWhatsNew(),
      "whatsNew.down": () => root.moveWhatsNew(1),
      "whatsNew.up": () => root.moveWhatsNew(-1),
      "keys.openConfig": () => { if (root.service) root.service.openKeyConfigFile(); },
      "keys.showBindings": () => root.openPalette("keyBindings"),
      "settings.toggleReadReceipts": () => { if (root.service) root.service.toggleReadReceipts(); },
      "close.left": () => { root.confirmIndex = Math.max(0, root.confirmIndex - 1); },
      "close.right": () => { root.confirmIndex = Math.min(2, root.confirmIndex + 1); },
      "close.accept": () => root._acceptClose(),
      "close.cancel": () => root.cancelClose(),
      "close.quit": () => root.quit(),
      "close.keep": () => root.keepInBackground(),
      "escape": () => root._escape(),
      "linkConfirm.cancel": () => root.cancelledLinkConfirm(),
      "linkConfirm.copy": () => root.copiedLinkConfirm(),
      "linkConfirm.accept": () => root.confirmedOpenLink()
    };

    const handler = handlers[action];
    if (handler) handler();
  }

  // openPalette shows the palette listing commands or conversations.
  function openPalette(mode: string): void {
    root.paletteMode = mode;
    root.paletteQuery = "";
    root.paletteIndex = 0;
    root._messageSearchResults = [];
    root.paletteOpen = true;
  }

  // openLinkChooser shows the palette listing links for a message that
  // carries more than one.
  function openLinkChooser(links: var): void {
    root.linkChoices = links;
    root.openPalette("links");
  }

  // openLink opens url through openExternalLink, asking first when
  // displayText doesn't match url or suspicious forces the question
  // (see Links.needsConfirmation).
  function openLink(url: string, displayText: string, suspicious = false): void {
    if (Links.needsConfirmation(displayText, url, suspicious)) {
      root.pendingLinkURL = url;
      root.linkConfirmOpen = true;
      return;
    }

    root.openExternalLink(url);
  }

  // confirmedOpenLink opens the link linkConfirmOpen's own question is
  // about, the person's deliberate choice once they have seen its real
  // target.
  function confirmedOpenLink(): void {
    const url = root.pendingLinkURL;
    root._closeLinkConfirm();
    // "y" and "c" stay bound in the linkConfirm context even when the
    // dialog itself left Open off its choices: a link Links.isAllowed
    // refuses outright, or one too long to show in full, where
    // LinkOpenConfirm.qml shows only Cancel (or Cancel/Copy). Both
    // must do nothing but close in either case (see
    // Links.cannotOpenSafely).
    if (Links.cannotOpenSafely(url)) return;
    root.openExternalLink(url);
  }

  // cancelledLinkConfirm leaves linkConfirmOpen's own question's link
  // unopened.
  function cancelledLinkConfirm(): void {
    root._closeLinkConfirm();
  }

  // copiedLinkConfirm puts linkConfirmOpen's own question's link on
  // the clipboard instead of opening it, so a person who wants to
  // check or share a suspicious link never has to open it to do so.
  function copiedLinkConfirm(): void {
    const url = root.pendingLinkURL;
    root._closeLinkConfirm();
    if (!Links.isAllowed(url)) return;
    root._copyText(url);
  }

  // _closeLinkConfirm closes the link question and forgets which link
  // it was about.
  function _closeLinkConfirm(): void {
    root.linkConfirmOpen = false;
    root.pendingLinkURL = "";
  }

  // _copyText puts text on the system clipboard through
  // _clipboardProxy, the one local, no-helper way QML has to write one
  // plain string there.
  function _copyText(text: string): void {
    _clipboardProxy.text = text;
    _clipboardProxy.selectAll();
    _clipboardProxy.copy();
  }

  // _paletteContext gathers whatever Palette.js's per-mode table needs
  // to compute paletteResults and paletteItems for the current mode;
  // see Palette.js for which fields each mode actually reads.
  function _paletteContext(): var {
    return {
      query: root.paletteQuery,
      listController: root.listController,
      linkChoices: root.linkChoices,
      bindings: root.bindings,
      keyBindingConflicts: root._keyBindingConflicts,
      keyBindingErrors: root._keyBindingErrors,
      service: root.service,
      messageResults: root.paletteMessageResults,
      scheduledMessages: root.scheduledController ? root.scheduledController.all : [],
      conversationId: root.conversationController ? root.conversationController.activeId : "",
      now: Date.now()
    };
  }

  // retryInstall retries installing the helper. Guarded on the status
  // the Retry button itself only shows for, so the global key and the
  // palette command both do nothing at any other time.
  function retryInstall(): void {
    if (root.service && root.service.status === "installFailed") root.service.installHelper();
  }

  // closePalette hides the palette and stops any message search still
  // waiting on its debounce, so a reply for a closed palette never
  // applies to whatever opens next.
  function closePalette(): void {
    root.paletteOpen = false;
    messageSearchTimer.stop();
  }

  // runDoctor asks the helper for its own health report and shows it once
  // it answers; a request that fails surfaces the same way any other
  // one does, through lastError.
  function runDoctor(): void {
    if (!root.service) return;

    root.service.request("helper.doctor", {}, function(error, result) {
      if (error) { root.lastError = Rpc.errorText(error); return; }

      root.lastError = "";
      root.doctorChecks = result.checks ?? [];
      root.doctorOpen = true;
    });
  }

  // closeDoctor hides the health check report.
  function closeDoctor(): void {
    root.doctorOpen = false;
  }

  // openWhatsNew shows the "What's new" overlay, scrolled to the newest
  // release.
  function openWhatsNew(): void {
    root.whatsNewIndex = 0;
    root.whatsNewOpen = true;
  }

  // closeWhatsNew hides the "What's new" overlay.
  function closeWhatsNew(): void {
    root.whatsNewOpen = false;
  }

  // moveWhatsNew scrolls the overlay by delta releases, clamped to the
  // list service.whatsNewReleases actually has.
  function moveWhatsNew(delta: int): void {
    const count = root.service && root.service.whatsNewReleases ? root.service.whatsNewReleases.length : 0;
    if (count === 0) return;

    root.whatsNewIndex = Math.max(0, Math.min(count - 1, root.whatsNewIndex + delta));
  }

  // dismissErrorBanner hides the helper-error banner, by clearing every
  // controller's lastError it could currently be showing: a click on the
  // banner's own dismiss button, the auto-clear timer below, and Escape
  // (see Navigation.escapeAction's "dismiss-error" step) all call this.
  function dismissErrorBanner(): void {
    root.lastError = "";
    if (root.conversationController) root.conversationController.clearError();
    if (root.reactionsController) root.reactionsController.lastError = "";
    if (root.deleteController) root.deleteController.lastError = "";
    if (root.listController) root.listController.lastError = "";
    if (root.dialogController) root.dialogController.lastError = "";
    if (root.pollsController) root.pollsController.lastError = "";
  }

  // dismissToast hides the confirmation toast: a click on it, its own
  // auto-dismiss timer, or Escape while focus is not in a text field
  // (see Navigation.escapeAction's "dismiss-toast" step). Only marks
  // the update hint dismissed when it was actually the toast showing
  // (see toastText's own priority): dismissing some other notice -
  // a reply copied, a chat archived - while the hint is not currently
  // showing must never suppress it for later.
  function dismissToast(): void {
    if (!root._updateHintDismissed && root.service && root.service.showUpdateHint) root._updateHintDismissed = true;
    if (root.conversationController) root.conversationController.clearNotice();
    if (root.listController) root.listController.clearNotice();
    // typeof guard: some test harnesses script a bare service stub without this method.
    if (root.service && typeof root.service.clearAccountNotice === "function") root.service.clearAccountNotice();
  }

  // setPaletteQuery filters the palette and highlights the best match.
  // In "conversations" mode the "Conversations" section narrows at once,
  // from what is already loaded, while the "Messages" section waits for
  // messageSearchTimer's debounce before asking the helper, so typing
  // fast never fires one request per keystroke.
  function setPaletteQuery(text: string): void {
    root.paletteQuery = text;
    root.paletteIndex = 0;
    if (root.paletteMode === "conversations") messageSearchTimer.restart();
  }

  // _searchMessages asks the helper for the "Messages" section, once
  // messageSearchTimer's debounce fires. A reply for a query the palette
  // has since moved on from, or closed, is dropped.
  function _searchMessages(): void {
    const query = root.paletteQuery;
    if (!root.paletteOpen || root.paletteMode !== "conversations" || !query) {
      root._messageSearchResults = [];
      return;
    }

    const isCurrent = Rpc.guard(() => root.paletteQuery, query);
    root.service.request("conversations.list", { query: query }, function(error, result) {
      if (!isCurrent() || !root.paletteOpen) return;
      if (error) { root.lastError = Rpc.errorText(error); return; }

      root.lastError = "";
      root._messageSearchResults = result?.conversations ?? [];
    });
  }

  // movePalette moves the highlight, wrapping at the ends, across both
  // the "Conversations" and "Messages" sections in "conversations" mode.
  function movePalette(delta: int): void {
    const count = root.paletteResults.length + root.paletteMessageResults.length;
    if (count === 0) return;

    root.paletteIndex = ((root.paletteIndex + delta) % count + count) % count;
  }

  // acceptPalette runs the command, opens the conversation or the
  // matched message, opens the link, or applies the previewed custom
  // snooze time, at index. "keyBindings" rows are informational only:
  // Enter on one just closes the palette, same as clicking outside it
  // would.
  function acceptPalette(index: int): void {
    if (root.paletteMode === "conversations" && index >= root.paletteResults.length) {
      const message = root.paletteMessageResults[index - root.paletteResults.length];
      if (!message) return;

      root.closePalette();
      root._openMessage(message);
      return;
    }

    const chosen = root.paletteResults[index];
    if (!chosen) return;

    root.closePalette();
    if (root.paletteMode === "conversations") root._openConversation(chosen);
    else if (root.paletteMode === "links") root.openLink(chosen.url, chosen.displayText, chosen.suspicious === true);
    else if (root.paletteMode === "snoozeCustom") { if (root.listController) root.listController.setReminderOnCurrent(chosen.at); }
    else if (root.paletteMode === "sendLaterCustom") root._scheduleDraft(chosen.at);
    else if (root.paletteMode === "scheduledMessages") root._openScheduledMessage(chosen);
    else if (root.paletteMode === "scheduledMessagesForChat") root._applyScheduledAction(chosen, "");
    else if (root.paletteMode === "keyBindings") { /* informational only */ }
    else root.runCommand(chosen.action);
  }

  // _scheduleDraft queues the composer's current text to send at at (Unix
  // milliseconds), or reschedules the message being edited. Does nothing
  // with no conversation, no text, or an attachment pending: scheduling is
  // text only for now (see docs/decisions.md).
  function _scheduleDraft(at: real): void {
    if (!root.composerController || !root.conversationController || !root.scheduledController) return;

    const text = root.composerController.draft.trim();
    if (!text || root.composerController.attachmentPath) return;

    const editingId = root.composerController.scheduledEditId;
    const onDone = (error) => {
      if (error) { root.lastError = Rpc.errorText(error); return; }
      root.composerController.clearScheduledEdit();
      root.composerController.setDraft("");
      // The palette held focus, not the composer: ask for it back.
      root.composerController.composeFocusRequested();
    };

    if (editingId) root.scheduledController.edit(editingId, text, at, onDone);
    else {
      const conversationId = root.conversationController.activeId;
      if (!conversationId) return;
      root.scheduledController.schedule(conversationId, text, at, onDone);
    }
  }

  // _runScheduledAction runs action ("sendNow", "edit" or "cancel") on the
  // open chat's queued message, or opens a picker when there is more than
  // one.
  function _runScheduledAction(action: string): void {
    if (!root.scheduledController || !root.conversationController) return;

    const conversationId = root.conversationController.activeId;
    if (!conversationId) return;

    const outcome = ScheduledAction.resolve(root.scheduledController.forConversation(conversationId));
    if (outcome.kind === "none") {
      root.conversationController.timeline.notice = "No scheduled message in this chat · Ctrl+L to send later";
      return;
    }
    if (outcome.kind === "one") { root._applyScheduledAction(outcome.message, action); return; }

    root._scheduledAction = action;
    root.openPalette("scheduledMessagesForChat");
  }

  // _applyScheduledAction sends, edits or cancels message, using action or
  // the stashed _scheduledAction when action is empty.
  function _applyScheduledAction(message: var, action: string): void {
    const which = action !== "" ? action : root._scheduledAction;
    root._scheduledAction = "";

    if (which === "sendNow") root.scheduledController.sendNow(message.id);
    else if (which === "cancel") root.scheduledController.cancel(message.id);
    else if (which === "edit") root.editScheduledMessage(message.id, message.text);
  }

  // runScheduledActionOn runs which ("sendNow", "edit" or "cancel") on
  // scheduledId directly, skipping the picker. Does nothing if it is no
  // longer queued.
  function runScheduledActionOn(scheduledId: string, which: string): void {
    if (!root.scheduledController) return;

    const message = root.scheduledController.all.find((m) => m.id === scheduledId);
    if (!message) return;

    root._applyScheduledAction(message, which);
  }

  // editScheduledMessage loads a queued message's text into the composer,
  // focused and ready to edit.
  function editScheduledMessage(id: string, text: string): void {
    if (!root.composerController) return;

    root.composerController.startScheduledEdit(id, text);
    root.composerController.composeFocusRequested();
  }

  // _openScheduledMessage opens the conversation a "Scheduled messages"
  // row belongs to.
  function _openScheduledMessage(row: var): void {
    if (!root.listController || !root.conversationController) return;

    const conversation = root.listController.findConversation(row.conversationId);
    if (conversation) root.conversationController.open(conversation);
  }

  // _openMessage opens the conversation a "Messages" row belongs to and
  // highlights the matched message, so Enter there lands on what was
  // actually found rather than just the chat it is in.
  function _openMessage(message: var): void {
    if (!root.conversationController || !root.listController) return;

    const conversation = root.listController.findConversation(message.conversationId);
    if (conversation) root.conversationController.openMessage(conversation, message.messageId);
  }

  // runCommand runs action through the controller that owns it.
  function runCommand(action: string): void {
    const controllers = [root.listController, root.conversationController, root.composerController,
      root.photoViewerController, root.reactionsController, root.pollsController, root.deleteController, root.dialogController, root.accountController, root];
    const owner = controllers.find((c) => c && c.handles(action));
    if (owner) owner.run(action);
  }

  // askToClose shows the close question instead of closing at once,
  // highlighted on its safe default, Keep in background.
  function askToClose(): void {
    root.confirmingClose = true;
    root.confirmIndex = 2;
  }

  // _acceptClose runs whichever choice is highlighted, for Enter.
  function _acceptClose(): void {
    if (root.confirmIndex === 0) root.cancelClose();
    else if (root.confirmIndex === 1) root.quit();
    else root.keepInBackground();
  }

  // keepInBackground answers the close question: hide the window and keep
  // notifying.
  function keepInBackground(): void {
    root.confirmingClose = false;
    root.hideRequested();
  }

  // quit stops the helper, and with it every notification, until the
  // window is opened again. The window-closed record is sent before
  // the helper is told to stop, not after: hideRequested()'s own hide
  // path records it too, once the window actually hides, but by then
  // the helper has already been asked to stop and almost never
  // receives it.
  function quit(): void {
    root.confirmingClose = false;
    if (root.service) {
      root.service.markWindowClosed();
      root.service.quit();
    }
    root.hideRequested();
  }

  // cancelClose leaves the window open.
  function cancelClose(): void {
    root.confirmingClose = false;
  }

  // _leaveCompose blurs the composer and moves the highlighted message
  // for scroll mode: back to a command-palette jump target that is still
  // remembered, or the newest message otherwise, the same as opening a
  // conversation does (see ConversationController.resetHighlight).
  function _leaveCompose(): void {
    if (root.composerController) root.composerController.leaveComposeRequested();
    if (root.conversationController) root.conversationController.resetHighlight();
  }

  // _openConversation opens a conversation picked in the palette.
  function _openConversation(conversation: var): void {
    if (!root.conversationController) return;

    root.conversationController.open(conversation);
  }

  // _escape runs the one step Navigation.escapeAction says undoes the
  // innermost thing currently open.
  function _escape(): void {
    const steps = {
      "cancel-close": () => root.cancelClose(),
      "close-setup": () => { if (root.accountController) root.accountController.cancel(); },
      "close-palette": () => root.closePalette(),
      "close-viewer": () => { if (root.photoViewerController) root.photoViewerController.close(); },
      "close-doctor": () => root.closeDoctor(),
      "close-whatsNew": () => root.closeWhatsNew(),
      "close-reaction-picker": () => { if (root.reactionsController) root.reactionsController.closePicker(); },
      "close-delete-confirm": () => { if (root.deleteController) root.deleteController.close(); },
      "cancel-archive-all": () => { if (root.listController) root.listController.cancelArchiveAllRead(); },
      "cancel-block": () => { if (root.listController) root.listController.cancelBlock(); },
      "cancel-risky-open": () => { if (root.conversationController) root.conversationController.cancelRiskyOpen(); },
      "cancel-link-confirm": () => root.cancelledLinkConfirm(),
      "dismiss-error": () => root.dismissErrorBanner(),
      "dismiss-toast": () => root.dismissToast(),
      "close-dialog": () => { if (root.dialogController) root.dialogController.close(); },
      "clear-search": () => { if (root.listController) root.listController.clearSearch(); },
      "leave-search": () => { if (root.listController) root.listController.leaveSearch(); },
      "leave-unread-view": () => { if (root.listController) root.listController.setUnreadView(false); },
      "clear-attachment": () => { if (root.composerController) root.composerController.removeAttachment(); },
      "cancel-scheduled-edit": () => { if (root.composerController) root.composerController.cancelScheduledEdit(); },
      "cancel-edit": () => { if (root.composerController) root.composerController.cancelEdit(); },
      "cancel-reply": () => { if (root.composerController) root.composerController.cancelReply(); },
      "leave-compose": () => root._leaveCompose(),
      "close-conversation": () => { if (root.conversationController) root.conversationController.close(); },
      "hide-window": () => root.askToClose()
    };

    const step = steps[Navigation.escapeAction(root._navState())];
    if (step) step();
  }

  // _navState assembles what Navigation.keyContext and escapeAction need
  // to know, through the same Navigation.buildState Panel's own key
  // router uses, so the two cannot drift apart: pollVoteOpen is the one
  // field left out here on purpose, since poll vote mode's own Escape
  // is bound directly in the pollVote key context rather than going
  // through this chain.
  function _navState(): var {
    return Navigation.buildState({
      service: root.service,
      windowController: root,
      accountController: root.accountController,
      photoViewerController: root.photoViewerController,
      reactionsController: root.reactionsController,
      deleteController: root.deleteController,
      listController: root.listController,
      dialogController: root.dialogController,
      composerController: root.composerController,
      conversationController: root.conversationController
    });
  }

  // _clipboardProxy is kept only for _copyText: an otherwise-unused
  // TextEdit, since QML has no bare clipboard write of its own.
  // readOnly, so it never counts as a live editable field itself (see
  // tests/qml/OverlayLifecycle) - selectAll() and copy() work on a
  // read-only TextEdit's own text the same as on an editable one's.
  TextEdit {
    id: _clipboardProxy
    visible: false
    readOnly: true
    textFormat: TextEdit.PlainText
  }

  // messageSearchTimer debounces the palette's "Messages" section so a
  // burst of keystrokes produces one conversations.list call, not one
  // per keystroke; restarted by every setPaletteQuery while typing.
  Timer {
    id: messageSearchTimer
    interval: 250
    onTriggered: root._searchMessages()
  }

  // errorBannerTimer clears the helper-error banner on its own once it
  // has been up for errorBannerTimeoutMs; restarted every time a new
  // error replaces an old one (or the first one appears), so each
  // failure gets its own full look before it goes away unread.
  Timer {
    id: errorBannerTimer
    interval: root.errorBannerTimeoutMs
    onTriggered: root.dismissErrorBanner()
  }

  // Opening a different conversation is a fresh start: whatever failed
  // before it is no longer relevant, so the banner goes with it.
  Connections {
    target: root.conversationController

    function onActiveIdChanged() { root.dismissErrorBanner(); }
  }

  // The helper changing status (restarting, reinstalling, going away)
  // invalidates whatever was in flight when it happened: a request
  // cancelled by that restart (RpcClient's own "The helper restarted.")
  // would otherwise leave a stale banner sitting over the status row
  // that already explains what is actually going on.
  Connections {
    target: root.service

    function onStatusChanged() { root.dismissErrorBanner(); }
  }
}
