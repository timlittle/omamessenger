.pragma library

// Bounds how many conversations ListController ever holds in _all, the
// same backstop conversations.list's own row cap is (see
// domain.MaxConversationsPageRows in the Go helper): a remote contact
// can add the account to many groups, and a hostile service can report
// unlimited conversations, so this list must never grow without bound
// either, even though the helper already trims its own reply.

// MAX_ROWS mirrors domain.MaxConversationsPageRows.
var MAX_ROWS = 5000;

// capConversations keeps at most maxRows of conversations: a hard cap,
// applied the same way whether conversations is a freshly loaded page or
// _all after a single event upsert, so a flood of attacker-made chats
// can never grow the list past maxRows. conversations is already
// ordered pinned-first then newest-activity-first, the way
// conversations.list orders its own reply, which is also what a sorted
// upsert preserves; within each tier below that order means "oldest
// last", so dropping from the end of a tier drops its oldest first.
// Plain (not pinned, not unread) conversations are dropped first, then
// unread ones once every plain one is already gone - the oldest active
// chats, even unread, are what a flood of new ones would otherwise be -
// and pinned ones last of all, only once nothing else remains to drop.
function capConversations(conversations, maxRows) {
  const toDrop = conversations.length - maxRows;
  if (toDrop <= 0) return conversations;

  const pinned = [];
  const unread = [];
  const plain = [];
  for (const c of conversations) {
    if (c.pinned) pinned.push(c);
    else if ((c.unread ?? 0) > 0) unread.push(c);
    else plain.push(c);
  }

  const dropped = new Set();
  let remaining = toDrop;
  remaining = _dropOldest(plain, remaining, dropped);
  remaining = _dropOldest(unread, remaining, dropped);
  _dropOldest(pinned, remaining, dropped);

  return conversations.filter((c) => !dropped.has(c));
}

// _dropOldest marks up to count of tier's own last (oldest) entries as
// dropped, and returns how many of count are still unused for the next
// tier to try.
function _dropOldest(tier, count, dropped) {
  for (let i = tier.length - 1; i >= 0 && count > 0; i--) {
    dropped.add(tier[i]);
    count -= 1;
  }
  return count;
}
