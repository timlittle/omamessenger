.pragma library

// Navigation context and escape-chain logic: determines which key bindings apply
// and what Escape does based on UI state.

// keyContext determines the highest-priority context for key bindings based on
// the current UI state. Precedence: the close question > palette > account
// setup > the photo viewer > the health check report > the "What's new"
// overlay > reaction picker > poll vote mode > the delete question > the
// archive-all question > the block or report-spam question > the
// risky-open question > the mismatched-link question > dialog > search >
// compose > conversation > list.
// The palette can be summoned over setup, the viewer, the health check
// report or "What's new" (see WindowController.togglePalette), and must
// keep every key once open rather than leaving them with the overlay it
// now covers. The viewer, the reaction picker and poll vote mode are never
// open together, so their relative order only matters in theory.
function keyContext(state) {
  if (state.confirmOpen) return 'confirm';
  if (state.paletteOpen) return 'palette';
  // setupContext names the exact step showing (chooseService, qr, phone,
  // removeAccount, …) so each one can answer to its own keys; "setup"
  // is the fallback for a caller that only knows setup is open.
  if (state.setupOpen) return state.setupContext || 'setup';
  if (state.viewerOpen) return 'viewer';
  if (state.doctorOpen) return 'doctor';
  if (state.whatsNewOpen) return 'whatsNew';
  if (state.reactionPickerOpen) return 'reactionPicker';
  if (state.pollVoteOpen) return 'pollVote';
  if (state.deleteConfirmOpen) return 'deleteConfirm';
  if (state.archiveConfirmOpen) return 'archiveConfirm';
  if (state.blockConfirmOpen) return 'blockConfirm';
  if (state.openConfirmOpen) return 'openConfirm';
  if (state.linkConfirmOpen) return 'linkConfirm';
  if (state.dialogOpen) return 'dialog';
  if (state.searchFocused) return 'search';
  if (state.composeFocused) return 'compose';
  if (state.pane === 'conversation') return 'conversation';
  return 'list';
}

// escapeAction returns what Escape does: a visible helper-error banner
// clears first and alone, before anything else is checked, so dismissing
// it never also closes whatever is open behind it. The confirmation toast
// (copying, saving, the update hint, …) clears next, but only while focus
// is not in a text field - typing "Esc" to leave the composer or clear
// search must not instead swallow a notice that happens to be showing.
// Below that it undoes the innermost thing first (the palette, account
// setup, the photo viewer, the health check report, the "What's new"
// overlay, the reaction picker, the delete question, dialog, search,
// composer, open conversation, query, the all-unreads view) and hides the
// window only when there is nothing left to undo. The palette closes
// before whatever overlay it was summoned over, so a bare Escape never
// has to be pressed twice. Inside the composer: clear attachment, then
// cancel a scheduled edit, then a sent-message edit or reply, then leave
// the composer.
function escapeAction(state) {
  if (state.errorOpen) return 'dismiss-error';
  if (state.toastOpen && !state.composeFocused && !state.searchFocused) return 'dismiss-toast';
  if (state.confirmOpen) return 'cancel-close';
  if (state.paletteOpen) return 'close-palette';
  if (state.setupOpen) return 'close-setup';
  if (state.viewerOpen) return 'close-viewer';
  if (state.doctorOpen) return 'close-doctor';
  if (state.whatsNewOpen) return 'close-whatsNew';
  if (state.reactionPickerOpen) return 'close-reaction-picker';
  if (state.deleteConfirmOpen) return 'close-delete-confirm';
  if (state.archiveConfirmOpen) return 'cancel-archive-all';
  if (state.blockConfirmOpen) return 'cancel-block';
  if (state.openConfirmOpen) return 'cancel-risky-open';
  if (state.linkConfirmOpen) return 'cancel-link-confirm';
  if (state.dialogOpen) return 'close-dialog';

  if (state.searchFocused) {
    return state.query ? 'clear-search' : 'leave-search';
  }

  if (state.composeFocused) {
    if (state.hasAttachment) return 'clear-attachment';
    if (state.scheduledEditing) return 'cancel-scheduled-edit';
    if (state.editing) return 'cancel-edit';
    if (state.replying) return 'cancel-reply';
    return 'leave-compose';
  }

  if (state.activeId) {
    return 'close-conversation';
  }

  if (state.query) {
    return 'clear-search';
  }

  if (state.unreadView) {
    return 'leave-unread-view';
  }

  return 'hide-window';
}

// buildState assembles the state keyContext and escapeAction read from,
// out of whichever controllers ctx hands it. Panel's key router and
// WindowController's Escape chain each used to list every controller by
// hand in their own copy of this object, which is how Panel's once
// missed the health check report: a key pressed while it covered the
// window fell through to whatever context the conversation underneath
// was in. Both now call this one function instead, so a new piece of
// state only has to be wired in here.
function buildState(ctx) {
  const ui = ctx.service ? ctx.service.uiState : { pane: 'list', activeId: '' };

  return {
    errorOpen: ctx.windowController ? ctx.windowController.errorBannerText !== '' : false,
    toastOpen: ctx.windowController ? ctx.windowController.toastText !== '' : false,
    confirmOpen: ctx.windowController ? ctx.windowController.confirmingClose : false,
    setupOpen: ctx.accountController ? (ctx.accountController.open || ctx.accountController.removing || ctx.accountController.renaming) : false,
    setupContext: ctx.accountController ? ctx.accountController.navContext : '',
    viewerOpen: ctx.photoViewerController ? ctx.photoViewerController.viewerOpen : false,
    doctorOpen: ctx.windowController ? ctx.windowController.doctorOpen : false,
    whatsNewOpen: ctx.windowController ? ctx.windowController.whatsNewOpen : false,
    paletteOpen: ctx.windowController ? ctx.windowController.paletteOpen : false,
    reactionPickerOpen: ctx.reactionsController ? ctx.reactionsController.pickerOpen : false,
    pollVoteOpen: ctx.pollsController ? ctx.pollsController.voteTarget !== '' : false,
    deleteConfirmOpen: ctx.deleteController ? ctx.deleteController.open : false,
    archiveConfirmOpen: ctx.listController ? !!(ctx.listController.archiveAllOpen || ctx.listController.archiveOneOpen) : false,
    blockConfirmOpen: ctx.listController ? ctx.listController.blockConfirmOpen : false,
    openConfirmOpen: ctx.conversationController ? ctx.conversationController.riskyOpenConfirmOpen : false,
    linkConfirmOpen: ctx.windowController ? ctx.windowController.linkConfirmOpen : false,
    dialogOpen: ctx.dialogController ? ctx.dialogController.open : false,
    searchFocused: ctx.listController ? ctx.listController.searchFocused : false,
    composeFocused: ctx.composerController ? ctx.composerController.composeFocused : false,
    hasAttachment: ctx.composerController ? ctx.composerController.attachmentPath !== '' : false,
    replying: ctx.composerController ? ctx.composerController.replying : false,
    editing: ctx.composerController ? ctx.composerController.editing : false,
    scheduledEditing: ctx.composerController ? ctx.composerController.editingScheduled : false,
    pane: ctx.conversationController ? ctx.conversationController.pane : ui.pane,
    activeId: ui.activeId,
    query: ctx.listController ? ctx.listController.query : '',
    unreadView: ctx.listController ? ctx.listController.unreadView : false
  };
}
