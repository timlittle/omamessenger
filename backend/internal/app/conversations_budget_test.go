package app_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// Split out of conversations_test.go to stay under its own line limit.

// TestConversations_TrimsFloodOfHostileConversationsToByteBudget
// reproduces the security finding directly: a remote contact can add
// the account to many groups, each with a hostile, HTML-escaping title
// and preview, and the reply must never grow past
// domain.MaxConversationsPageBytes, with every pinned or unread
// conversation among them kept over an older, plain one.
func TestConversations_TrimsFloodOfHostileConversationsToByteBudget(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)

	const count = 600
	hostile := strings.Repeat("<", domain.MaxDisplayNameLength)
	for i := range count {
		id := fmt.Sprintf("c%d", i)
		f.conversation(t, id, hostile, domain.KindGroup)

		// AddHistoryMessage never counts towards unread (see its own
		// doc comment), so it fills the hostile preview without
		// marking every conversation unread the way AddMessage would;
		// only the ones below are deliberately left unread.
		if _, _, err := f.store.AddHistoryMessage(ctx, domain.Message{
			ConversationID: id, RemoteID: "r", SenderID: "them", SenderName: hostile, Text: hostile,
			Created: int64(i), Status: domain.StatusReceived,
		}); err != nil {
			t.Fatalf("AddHistoryMessage %s: %v", id, err)
		}

		if i%200 == 0 {
			if err := f.store.SetPinned(ctx, id, true); err != nil {
				t.Fatalf("SetPinned %s: %v", id, err)
			}
		}
		if i%150 == 0 {
			if _, err := f.store.SetUnread(ctx, id, 2); err != nil {
				t.Fatalf("SetUnread %s: %v", id, err)
			}
		}
	}

	got, truncated, err := f.commands.Conversations(ctx, "")
	if err != nil {
		t.Fatalf("Conversations: %v", err)
	}
	if !truncated {
		t.Fatalf("truncated = false, want true for a flood of hostile conversations")
	}

	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatalf("EncodedSize: %v", err)
	}
	if size > domain.MaxConversationsPageBytes {
		t.Fatalf("Conversations encoded to %d bytes, want <= %d", size, domain.MaxConversationsPageBytes)
	}

	kept := map[string]bool{}
	for _, c := range got {
		kept[c.ID] = true
	}
	for i := range count {
		id := fmt.Sprintf("c%d", i)
		if (i%200 == 0 || i%150 == 0) && !kept[id] {
			t.Fatalf("pinned or unread conversation %s was dropped", id)
		}
	}
}
