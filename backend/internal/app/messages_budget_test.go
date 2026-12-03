package app_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// Split out of messages_test.go to stay under its own line limit.

// TestMessages_TrimsPageToByteBudgetAndPagesThroughTheRest reproduces
// the security finding directly: a flood of messages each holding the
// maximum incoming text (64 KiB, every byte a "<") must never make
// messages.list's own page grow past domain.MaxMessagesPageBytes, and
// paging with the returned hasMore and the page's own oldest id must
// still reach every message, none lost to the trim.
func TestMessages_TrimsPageToByteBudgetAndPagesThroughTheRest(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.conversation(t, "chat", "Chat", domain.KindDirect)

	const count = 50
	text := strings.Repeat("<", domain.MaxIncomingTextLength)
	for i := range count {
		if _, _, err := f.store.AddMessage(ctx, domain.Message{
			ConversationID: "chat", RemoteID: fmt.Sprintf("r%d", i), SenderID: "them", Text: text,
			Created: int64(i), Status: domain.StatusReceived,
		}); err != nil {
			t.Fatalf("AddMessage %d: %v", i, err)
		}
	}

	seen := 0
	before := ""
	for {
		page, hasMore, _, err := f.commands.Messages(ctx, "chat", before, app.MaxPageSize)
		if err != nil {
			t.Fatalf("Messages: %v", err)
		}

		size, err := domain.EncodedSize(page)
		if err != nil {
			t.Fatalf("EncodedSize: %v", err)
		}
		if size > domain.MaxMessagesPageBytes {
			t.Fatalf("page encoded to %d bytes, want <= %d", size, domain.MaxMessagesPageBytes)
		}
		if len(page) == 0 {
			t.Fatalf("page was empty while hasMore reported more messages")
		}

		seen += len(page)
		before = page[0].ID
		if !hasMore {
			break
		}
	}

	if seen != count {
		t.Fatalf("paging reached %d of %d messages", seen, count)
	}
}
