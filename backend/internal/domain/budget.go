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
