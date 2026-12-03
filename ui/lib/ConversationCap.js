.pragma library

// Bounds how many conversations ListController ever holds in _all, the
// same backstop conversations.list's own row cap is (see
// domain.MaxConversationsPageRows in the Go helper): a remote contact
// can add the account to many groups, and a hostile service can report
// unlimited conversations, so this list must never grow without bound
// either, even though the helper already trims its own reply.

// MAX_ROWS mirrors domain.MaxConversationsPageRows.
var MAX_ROWS = 5000;

// capConversations keeps at most maxRows of conversations, which is
// already ordered pinned-first then newest-activity-first the way
// conversations.list orders its own reply. A pinned conversation, or
// one with unread messages, is always kept; the oldest, least recently
// active plain (not pinned, not unread) ones are dropped first.
function capConversations(conversations, maxRows) {
  if (conversations.length <= maxRows) return conversations;

  const essentialCount = conversations.filter(isEssential).length;
  const plainBudget = Math.max(0, maxRows - essentialCount);

  let plainSeen = 0;
  return conversations.filter((c) => {
    if (isEssential(c)) return true;
    plainSeen += 1;
    return plainSeen <= plainBudget;
  });
}

// isEssential reports whether a conversation must never be dropped by
// capConversations: pinned, or carrying unread messages.
function isEssential(c) {
  return !!(c.pinned || c.unread > 0);
}
