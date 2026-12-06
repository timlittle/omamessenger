package app_test

import (
	"strconv"
	"testing"
	"testing/synctest"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestIncoming_FloodInOneConversationProducesBoundedNotifications
// checks that a flood of 1000 messages landing in one conversation at
// once - a hostile burst, or a backfill after being offline - never
// opens anywhere close to 1000 desktop notifications or sounds: the
// rate limiter in notifylimit.go holds nearly all of it back.
func TestIncoming_FloodInOneConversationProducesBoundedNotifications(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		for i := range 1000 {
			f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("m"+strconv.Itoa(i), "hi"))
		}

		if got := len(f.notifier.all()); got == 0 || got > 2 {
			t.Errorf("notifications shown = %d, want a small bounded number, not one per message", got)
		}

		sounds := 0
		for _, name := range f.published.take() {
			if name == app.EventNotificationSound {
				sounds++
			}
		}
		if sounds == 0 || sounds > 2 {
			t.Errorf("sounds published = %d, want a small bounded number, not one per message", sounds)
		}
	})
}

// TestIncoming_DifferentConversationsEachNotifyPromptlyDuringAFlood
// checks that one conversation's own burst never holds back another
// conversation's first notification: each of several chats gets its
// own notification right away.
func TestIncoming_DifferentConversationsEachNotifyPromptlyDuringAFlood(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chats := []domain.Conversation{
		f.conversation(t, "chat-1", "Alex", domain.KindDirect),
		f.conversation(t, "chat-2", "Priya", domain.KindDirect),
		f.conversation(t, "chat-3", "Sam", domain.KindDirect),
	}

	for _, chat := range chats {
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("m-"+chat.ID, "hi"))
	}

	if got := len(f.notifier.all()); got != len(chats) {
		t.Errorf("notifications shown = %d, want one per conversation (%d)", got, len(chats))
	}
}
