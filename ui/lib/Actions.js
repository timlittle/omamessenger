.pragma library

// Maps every key action in Keymap.BINDINGS to the controller that owns it:
// the one whose run(action) performs the whole effect, from ui/controllers.

// OWNERS names the controller for each action: "list", "conversation",
// "composer", "photoViewer", "reactions", "dialog", "account" or "window".
// A key bound in more than one context (for example chat.mute in both
// "list" and "conversation") still has one owner, since the owning
// controller reads whatever extra state it needs itself.
var OWNERS = {
  // ListController: rail filter, the visible conversations, selection,
  // unread jump, mute. search.focus (Ctrl+G) now opens the command
  // palette instead (see WindowController), so it is owned there.
  'list.showAll': 'list',
  'list.unread': 'list',
  'list.focusSearch': 'list',
  'rail.all': 'list',
  'rail.whatsapp': 'list',
  'rail.telegram': 'list',
  'rail.signal': 'list',
  'rail.next': 'list',
  'rail.prev': 'list',
  'cursor.down': 'list',
  'cursor.up': 'list',
  'cursor.top': 'list',
  'cursor.bottom': 'list',
  'chat.mute': 'list',
  'chat.pin': 'list',
  'chat.movePinUp': 'list',
  'chat.movePinDown': 'list',
  'chat.archive': 'list',
  'chat.hide': 'list',
  'chat.markUnread': 'list',
  'chat.markRead': 'list',
  'chat.archiveRead': 'list',
  'list.archiveAllRead': 'list',
  'archiveAll.accept': 'list',
  'archiveAll.cancel': 'list',
  'chat.undo': 'list',
  'chat.snoozeLaterToday': 'list',
  'chat.snoozeTomorrow': 'list',
  'chat.snoozeNextWeek': 'list',
  'chat.unsnooze': 'list',
  'chat.block': 'list',
  'chat.unblock': 'list',
  'chat.reportSpam': 'list',
  'chat.setNotificationSound': 'list',
  'chat.resetNotificationSound': 'list',
  // chat.playNotificationSound previews the open chat's sound, so
  // ConversationController owns it.
  'chat.playNotificationSound': 'conversation',
  'blockConfirm.accept': 'list',
  'blockConfirm.cancel': 'list',

  // ConversationController: the open conversation itself, paging,
  // send, retry, scrolling, and moving between chats while one is open.
  'chat.open': 'conversation',
  'search.accept': 'conversation',
  'pane.conversation': 'conversation',
  'pane.list': 'conversation',
  'message.highlightNewer': 'conversation',
  'message.highlightOlder': 'conversation',
  'message.open': 'conversation',
  'scroll.pageDown': 'conversation',
  'scroll.pageUp': 'conversation',
  'scroll.newest': 'conversation',
  'scroll.oldest': 'conversation',
  'chat.next': 'conversation',
  'chat.prev': 'conversation',
  'message.retry': 'conversation',
  'message.openLink': 'conversation',
  'message.goToQuote': 'conversation',
  'message.play': 'conversation',
  'message.copyMedia': 'conversation',
  'message.saveMedia': 'conversation',
  'message.openExternal': 'conversation',
  // The risky-open question: a received file that can run code or load
  // a web page, asking the user to confirm before opening it, or save
  // it to Downloads instead. ConversationController owns it rather than
  // a controller of its own, the same as every other media action
  // above, since it already tracks which message is pending an answer.
  'openConfirm.save': 'conversation',
  'openConfirm.accept': 'conversation',
  'openConfirm.cancel': 'conversation',
  // unread.next/prev open the conversation they land on when one is
  // already showing, which is why ConversationController (which already
  // knows how to open one) owns them rather than ListController, which
  // only ever moves the list cursor.
  'unread.next': 'conversation',
  'unread.prev': 'conversation',

  // ComposerController: the draft, replying, editing, attaching and
  // sending.
  'compose.focus': 'composer',
  'message.reply': 'composer',
  'message.edit': 'composer',
  'compose.editLast': 'composer',
  'message.send': 'composer',
  'compose.newline': 'composer',
  'compose.attach': 'composer',
  'compose.attachFile': 'composer',
  // The @-mention picker is part of composing: it opens over the
  // composer's own text field and never leaves it.
  'mention.down': 'composer',
  'mention.up': 'composer',
  'mention.accept': 'composer',
  'mention.cancel': 'composer',
  // The spelling suggestions picker, same reasoning: it opens over the
  // composer's own text field for the flagged word under the caret.
  'compose.spellSuggestions': 'composer',
  'spell.down': 'composer',
  'spell.up': 'composer',
  'spell.accept': 'composer',
  'spell.addToDictionary': 'composer',
  'spell.ignore': 'composer',
  'spell.cancel': 'composer',

  // PhotoViewerController: stepping through the in-app photo viewer.
  'viewer.next': 'photoViewer',
  'viewer.prev': 'photoViewer',
  'viewer.openExternal': 'photoViewer',

  // ReactionsController: the emoji picker and reacting to a message.
  'message.react': 'reactions',
  'reaction.left': 'reactions',
  'reaction.right': 'reactions',
  'reaction.accept': 'reactions',

  // PollsController: vote mode and casting a vote in a poll.
  'message.vote': 'polls',
  'pollVote.down': 'polls',
  'pollVote.up': 'polls',
  'pollVote.toggle': 'polls',
  'pollVote.accept': 'polls',
  'pollVote.cancel': 'polls',

  // DeleteController: the delete question and deleting a message.
  'message.delete': 'delete',
  'delete.left': 'delete',
  'delete.right': 'delete',
  'delete.accept': 'delete',
  'delete.everyone': 'delete',
  'delete.forMe': 'delete',
  'delete.cancel': 'delete',

  // DialogController: the new-chat dialog.
  'chat.new': 'dialog',
  'dialog.down': 'dialog',
  'dialog.up': 'dialog',
  'dialog.accept': 'dialog',
  'dialog.nextAccount': 'dialog',

  // AccountController: adding an account and signing it in, choosing a
  // service and a step's own navigation, and removing an account.
  'account.add': 'account',
  'account.addOwnKeys': 'account',
  'account.remove': 'account',
  'account.rename': 'account',
  'setup.down': 'account',
  'setup.up': 'account',
  'setup.accept': 'account',
  'setup.chooseTelegram': 'account',
  'setup.chooseWhatsapp': 'account',
  'setup.chooseSignal': 'account',
  'qr.usePhone': 'account',
  'phone.useQr': 'account',
  'phone.back': 'account',
  'remove.down': 'account',
  'remove.up': 'account',
  'remove.pick1': 'account',
  'remove.pick2': 'account',
  'remove.pick3': 'account',
  'remove.pick4': 'account',
  'remove.pick5': 'account',
  'remove.pick6': 'account',
  'remove.pick7': 'account',
  'remove.pick8': 'account',
  'remove.pick9': 'account',
  'remove.accept': 'account',
  'remove.cancel': 'account',
  'rename.down': 'account',
  'rename.up': 'account',
  'rename.pick1': 'account',
  'rename.pick2': 'account',
  'rename.pick3': 'account',
  'rename.pick4': 'account',
  'rename.pick5': 'account',
  'rename.pick6': 'account',
  'rename.pick7': 'account',
  'rename.pick8': 'account',
  'rename.pick9': 'account',
  'rename.accept': 'account',
  'rename.cancel': 'account',

  // WindowController: the command palette, closing and quitting, the
  // close question's own navigation, and the Escape chain.
  'palette.commands': 'window',
  'palette.conversations': 'window',
  'search.focus': 'window',
  // chat.snoozeCustom opens the palette's custom-snooze prompt, which
  // WindowController owns along with every other palette mode; it is the
  // one chat.* action not owned by ListController, since the chat it
  // applies to is resolved only once the prompt is accepted.
  'chat.snoozeCustom': 'window',
  // compose.sendLater and scheduled.show open palette modes the same way
  // chat.snoozeCustom does.
  'compose.sendLater': 'window',
  'scheduled.show': 'window',
  // These act on the open chat's queued message via
  // WindowController._runScheduledAction.
  'scheduled.sendNow': 'window',
  'scheduled.edit': 'window',
  'scheduled.cancel': 'window',
  'palette.down': 'window',
  'palette.up': 'window',
  'palette.accept': 'window',
  'window.hide': 'window',
  'app.quit': 'window',
  'helper.retryInstall': 'window',
  'helper.doctor': 'window',
  'whatsNew.show': 'window',
  'whatsNew.down': 'window',
  'whatsNew.up': 'window',
  'keys.openConfig': 'window',
  'keys.showBindings': 'window',
  'settings.toggleReadReceipts': 'window',
  'close.left': 'window',
  'close.right': 'window',
  'close.accept': 'window',
  'close.cancel': 'window',
  'close.quit': 'window',
  'close.keep': 'window',
  'escape': 'window',
  // The mismatched-link question: WindowController already owns openLink
  // and the link it is about (see linkConfirmOpen).
  'linkConfirm.cancel': 'window',
  'linkConfirm.copy': 'window',
  'linkConfirm.accept': 'window',

  // field.paste has no controller owner: Panel.routeKey pastes directly
  // into whichever field has focus. "panel" keeps it in the
  // exhaustiveness check below.
  'field.paste': 'panel'
};

// owner returns the controller name that owns action, or "" if none does.
function owner(action) {
  return OWNERS[action] ?? '';
}
