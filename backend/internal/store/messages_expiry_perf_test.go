package store_test

// messages_expiry_perf_test.go reproduces the resource-exhaustion
// finding directly: a sweep used to call PendingExpiries, an
// unbounded `SELECT <every column>` that scanned and re-sanitized
// every pending row's thumbnail regardless of how far in the future
// it was due. DueExpiryIDs and NextExpiry replace it with an indexed
// id list and a MIN query, so a huge backlog of far-future expiries
// must cost the sweeper almost nothing (see docs/decisions.md).

import (
	"fmt"
	"testing"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestDueExpiryIDsAndNextExpiry_CostLittleWithManyFarFutureRows checks
// that re-arming the sweeper over thousands of pending rows, each
// carrying its own thumbnail, stays fast: these two lookups never
// touch a row's own columns, only its id and its indexed expires_at,
// so their cost cannot grow with how many rows carry media rather than
// with how many are actually due.
func TestDueExpiryIDsAndNextExpiry_CostLittleWithManyFarFutureRows(t *testing.T) {
	s, conv := openChatStore(t)
	ctx := t.Context()

	const rowCount = 5000
	farFuture := int64(domain.MaxDisappearingTimerSeconds) // every row due about a year out
	now := time.Now().UnixMilli()
	thumb := fakeThumb(t, 64, 64)

	for i := range rowCount {
		id := fmt.Sprintf("expiry-perf-%d", i)
		m := domain.Message{
			ID: id, ConversationID: conv.ID, RemoteID: id, Text: "hi", Created: now,
			ExpireAfter: farFuture,
			Media:       &domain.Media{Kind: domain.MediaPhoto, Thumb: thumb},
		}
		if _, _, err := s.AddMessage(ctx, m); err != nil {
			t.Fatalf("add message %d: %v", i, err)
		}
	}

	// None of these rows is due yet; a sweep right now should find
	// nothing to remove, only reschedule for the soonest of them. A
	// query that instead scanned and decoded every row (the old
	// PendingExpiries) would cost noticeably more than this as
	// rowCount grows; an indexed MIN and an indexed id list do not.
	start := time.Now()
	ids, err := s.DueExpiryIDs(ctx, now, 500)
	if err != nil || len(ids) != 0 {
		t.Fatalf("DueExpiryIDs = %v, %v, want none due yet", ids, err)
	}

	next, ok, err := s.NextExpiry(ctx)
	if err != nil || !ok {
		t.Fatalf("NextExpiry = %v, %t, %v, want the soonest of %d pending rows", next, ok, err, rowCount)
	}

	// Generous for a loaded CI host under -race; decoding every row's
	// thumbnail would take tens of seconds here.
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("DueExpiryIDs and NextExpiry took %s over %d far-future rows, want well under what scanning and decoding every row would cost", elapsed, rowCount)
	}
}
