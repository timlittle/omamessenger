package domain

import (
	"encoding/json"
)

// budget.go bounds how large one JSON-RPC reply carrying many
// sender-controlled messages can grow, measured the same way it is
// actually put on the wire: sourcegraph/jsonrpc2's Response.SetResult
// and Request.SetParams marshal with json.Marshal, HTML escaping and
// all, before the connection's own stream ever sees the bytes, so a
// page of large messages can never produce the multi-megabyte line
// that stalls the UI's single-threaded JSON parse (see
// docs/decisions.md).

// MaxMessagesPageBytes bounds the encoded size of messages.list's own
// messages array. A page under this is sent whole; a page over it is
// cut down to the newest messages that fit, trading a shorter page for
// one the shell can parse without pausing noticeably.
const MaxMessagesPageBytes = 2 << 20 // 2 MiB

// EncodedSize returns how many bytes v encodes to with json.Marshal,
// the same call jsonrpc2 makes on every reply and notification before
// it ever reaches the connection's stream, HTML escaping included.
func EncodedSize(v any) (int, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}

	return len(b), nil
}

// TrimMessagesToBudget drops messages from the front of page - the
// oldest, since page is oldest-first - until what remains encodes
// under maxBytes, always keeping at least the single newest message.
// cut reports whether anything was dropped, so the caller can tell the
// UI more remains even though the store itself had none left to page
// to: the dropped messages are still there, and the next page (using
// the returned page's own oldest id as its cursor) reaches them.
// Dropping more messages can only shrink the encoded size, so the
// smallest drop that fits is found by binary search rather than
// encoding the page once per candidate length.
func TrimMessagesToBudget(page []Message, maxBytes int) (trimmed []Message, cut bool) {
	if len(page) <= 1 {
		return page, false
	}

	lo, hi := 0, len(page)-1
	drop := hi // falls back to the single newest message if even that alone would not fit
	for lo <= hi {
		mid := (lo + hi) / 2

		// A Message holds only plain strings, numbers, bools and
		// slices or maps of the same, so encoding it can never fail;
		// EncodedSize's error return exists for its other, more
		// general callers.
		size, _ := EncodedSize(page[mid:])
		if size <= maxBytes {
			drop, hi = mid, mid-1
			continue
		}
		lo = mid + 1
	}

	return page[drop:], drop > 0
}

// MaxConversationsPageBytes bounds the encoded size of
// conversations.list's own conversations array, measured and enforced
// the same way MaxMessagesPageBytes is (see this file's header).
const MaxConversationsPageBytes = MaxMessagesPageBytes

// MaxConversationsPageRows bounds how many conversations
// conversations.list ever returns, and how many the store query behind
// it ever loads: a remote contact can add the user to many groups, and
// a hostile service can report unlimited conversations, so this is the
// one limit that is never attacker-controlled.
const MaxConversationsPageRows = 5000

// TrimConversationsToBudget drops conversations from page until what
// remains encodes under maxBytes. page is already ordered most
// important first - pinned, then newest activity (see
// store.Conversations) - so the drop reaches for the least important
// conversation still present: a plain, read one, oldest first, since
// those sort towards the tail of page. Only once every plain
// conversation is gone does it start dropping an unread one, and only
// once every unread one is gone too does it reach a pinned one - so a
// pinned or unread conversation is never dropped while an older, plain
// one remains to go first instead. cut reports whether anything was
// dropped.
func TrimConversationsToBudget(page []Conversation, maxBytes int) (trimmed []Conversation, cut bool) {
	if len(page) <= 1 {
		return page, false
	}

	size, _ := EncodedSize(page)
	if size <= maxBytes {
		return page, false
	}

	order := conversationDropOrder(page)
	lo, hi := 0, len(order)-1 // always keep at least the single most important conversation
	drop := hi + 1
	for lo <= hi {
		mid := (lo + hi) / 2

		size, _ := EncodedSize(dropConversations(page, order[:mid+1]))
		if size <= maxBytes {
			drop, hi = mid+1, mid-1
			continue
		}
		lo = mid + 1
	}

	return dropConversations(page, order[:drop]), drop > 0
}

// conversationDropOrder lists page's own indexes from least to most
// important to keep: every plain, read conversation first (oldest,
// least recently active last, since page is itself newest first),
// then every unread one, then every pinned one.
func conversationDropOrder(page []Conversation) []int {
	var plain, unread, pinned []int
	for i := len(page) - 1; i >= 0; i-- {
		switch c := page[i]; {
		case c.Pinned:
			pinned = append(pinned, i)
		case c.Unread > 0:
			unread = append(unread, i)
		default:
			plain = append(plain, i)
		}
	}

	order := make([]int, 0, len(page))
	order = append(order, plain...)
	order = append(order, unread...)
	order = append(order, pinned...)

	return order
}

// dropConversations returns page without the conversations at drop's
// indexes, keeping every other one in its original order.
func dropConversations(page []Conversation, drop []int) []Conversation {
	gone := make(map[int]bool, len(drop))
	for _, i := range drop {
		gone[i] = true
	}

	kept := make([]Conversation, 0, len(page)-len(drop))
	for i, c := range page {
		if !gone[i] {
			kept = append(kept, c)
		}
	}

	return kept
}

// MaxMembersPageBytes bounds the encoded size of conversations.members'
// own members array, measured and enforced the same way
// MaxMessagesPageBytes is (see this file's header).
const MaxMembersPageBytes = MaxMessagesPageBytes

// TrimMembersToBudget drops members from the tail of page until what
// remains encodes under maxBytes, always keeping at least the single
// first member. Members carry no priority of their own, unlike a
// conversation's pinned or unread state, so the drop always reaches
// for whichever sits last. cut reports whether anything was dropped.
func TrimMembersToBudget(page []Member, maxBytes int) (trimmed []Member, cut bool) {
	if len(page) <= 1 {
		return page, false
	}

	lo, hi := 1, len(page)
	keep := 1
	for lo <= hi {
		mid := (lo + hi) / 2

		size, _ := EncodedSize(page[:mid])
		if size <= maxBytes {
			keep, lo = mid, mid+1
			continue
		}
		hi = mid - 1
	}

	return page[:keep], keep < len(page)
}
