.pragma library

// Picking the highlighted message in an open conversation, and the
// key-hint text shown beside it. The highlight is a message id, never an
// index, so loading older history or a new message arriving never moves
// it to a different message: both only ever add rows to the loaded list,
// never touch the id itself, so whatever this file returns keeps pointing
// at the same message the user last chose.
//
// j and k reuse Selection.move, the same pure logic the conversation
// list's own cursor already uses, just with the delta sign flipped: the
// loaded messages are newest first, so moving toward older messages
// steps forward through that array and moving toward newer ones steps
// back.

.import "Selection.js" as Selection
.import "Timeline.js" as Timeline
.import "Keymap.js" as Keymap
.import "Edit.js" as Edit
.import "Format.js" as Format

// older returns the id before currentId when moving toward older
// messages (k/Up), stopping at the oldest loaded one rather than
// wrapping or returning nothing: pressing k at the end of the loaded
// history keeps the highlight exactly where it is, so the caller can
// tell "nothing moved" apart from "moved to the next message" by
// comparing the result against currentId. ids is newest first, so
// moving toward older messages steps forward through it.
function older(ids, currentId) {
  return Selection.move(ids, currentId, 1);
}

// newer returns the id before currentId when moving toward newer
// messages (j/Down), stopping at the newest loaded one the same way
// older() stops at the oldest.
function newer(ids, currentId) {
  return Selection.move(ids, currentId, -1);
}

// hints returns the key-hint text for message, naming what pressing a
// key does to it right now. Reply, react and delete are always on
// offer, since every message can take any of them; the rest only ever
// apply to this particular message, so they only show when it actually
// carries a photo, video, file, voice note or audio message, a link, a
// quote, is itself a failed outgoing send, or is this account's own
// already-sent text message, which Edit.isEditable accepts:
//   "r reply · e react · d delete"
//   "r reply · e react · d delete · Enter open"     (carries media)
//   "r reply · e react · d delete · Enter play"     (carries a voice note or audio message)
//   "r reply · e react · d delete · Enter open · c copy · s save · x open"
//                                                    (carries a photo or video)
//   "r reply · e react · d delete · o open link"    (carries a link)
//   "r reply · e react · d delete · p go to quote"  (is a reply)
//   "r reply · e react · d delete · t retry"        (failed to send)
//   "r reply · e react · d delete · v vote"         (carries an open poll)
//   "r reply · e react · d delete · E edit"         (your own sent text)
// Each key names the action's own effective key (see KeyBindings.js),
// so a keys.conf override shows up here too, not just its own default.
function hints(message, bindings) {
  const key = (action) => Keymap.keyFor(action, bindings);
  const parts = [`${key('message.reply')} reply`, `${key('message.react')} react`, `${key('message.delete')} delete`];
  const media = Timeline.media(message);
  // A poll has nothing for the open key to open: voting is its own key,
  // added below, only while it is still open.
  if (media && (media.kind === 'voice' || media.kind === 'audio' || media.kind === 'video')) parts.push(`${key('message.open')} play`);
  else if (media && media.kind !== 'poll') parts.push(`${key('message.open')} open`);
  // Copy, save and open-externally only ever do something for a photo
  // or video (see Media.mimeFor and MessageDelegate's own hasMedia),
  // the same hover toolbar buttons show for; otherwise these keys are
  // bound but silently do nothing, so there is no reason to hint them.
  if (media && (media.kind === 'photo' || media.kind === 'video')) {
    parts.push(`${key('message.copyMedia')} copy`, `${key('message.saveMedia')} save`, `${key('message.openExternal')} open`);
  }
  if (links(message).length > 0) parts.push(`${key('message.openLink')} open link`);
  if (Timeline.replyTo(message)) parts.push(`${key('message.goToQuote')} go to quote`);
  if (message.outgoing && message.status === 'failed') parts.push(`${key('message.retry')} retry`);
  if (media && media.kind === 'poll' && media.poll && !media.poll.closed) parts.push(`${key('message.vote')} vote`);
  if (Edit.isEditable(message)) parts.push(`${key('message.edit')} edit`);
  return parts.join(' · ');
}

// links returns every distinct link the message's open key (o) can
// reach, as {url, displayText, suspicious} entries, matching what the
// bubble itself renders (see Format.messageLinkAnchors) rather than a
// plain regex match, which could disagree with the bubble across a
// formatting or mention span boundary (see docs/decisions.md). A link
// preview's own URL is never included; only a click on its card
// reaches that. messageLinkAnchors reports one entry per href even
// when a nested style cuts a single link span into several adjoining
// anchors that share the same url and whole visible text (see
// Format.styledSegment) - each needs its own href there for a click to
// resolve correctly, but this chooser's own list must show that one
// link only once, carrying true for suspicious if any of its pieces
// did.
function links(message) {
  const text = message && message.text ? message.text : '';
  const mentions = Timeline.mentions(message);
  const formatting = Timeline.formatting(message);
  return dedupeLinks(Format.messageLinkAnchors(text, mentions, formatting));
}

// dedupeLinks collapses anchors sharing the same url and displayText
// into one entry each, in first-seen order, suspicious true if any of
// the pieces it stands in for was.
function dedupeLinks(anchors) {
  const byKey = new Map();
  for (const a of anchors) {
    const key = a.url + '\u0000' + a.displayText;
    const existing = byKey.get(key);
    if (existing) {
      existing.suspicious = existing.suspicious || a.suspicious;
    } else {
      byKey.set(key, Object.assign({}, a));
    }
  }
  return Array.from(byKey.values());
}

// primaryLink returns the one link the open key (o) opens when the
// message carries exactly one: the mouse path's own choice, the link
// preview's URL or the first link in the text. Callers needing every
// link, for a message with several, use links() instead.
function primaryLink(message) {
  const found = links(message);
  return found.length > 0 ? found[0].url : '';
}

// atOldest reports whether currentId is already the oldest loaded
// message, the moment pressing k should fetch more history instead of
// moving the highlight: the moment ConversationController.loadOlder()
// takes over, rather than Highlight.older() clamping on an id it cannot
// move past yet.
function atOldest(ids, currentId) {
  return ids.length > 0 && ids[ids.length - 1] === currentId;
}

// afterWriting decides what Escape should highlight once it leaves
// writing mode: jumpId, a message a command-palette jump landed on and
// nothing has invalidated since, when it is still loaded, so the search
// that opened the conversation is not lost the moment the user looks
// around; otherwise the newest loaded message, the same as opening a
// conversation fresh. ids is newest first, so that is ids[0].
function afterWriting(ids, jumpId) {
  if (jumpId && ids.includes(jumpId)) return jumpId;
  return ids.length > 0 ? ids[0] : '';
}
