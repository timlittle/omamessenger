package app_test

// coalesce_test.go covers the message.updated and conversation.updated
// coalescing in coalesce.go: driven through Reacted, SenderName,
// Deleted, RemoveAccount and Run, since the coalescer and its own
// timers are unexported.

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestReacted_CoalescesABurstIntoOneEventWithTheLatestState
// reproduces the security finding directly: a reaction toggled many
// times in quick succession must produce at most one message.updated
// event, carrying the latest tally, rather than one per toggle.
func TestReacted_CoalescesABurstIntoOneEventWithTheLatestState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "hi"))
		f.published.take()

		for i := 1; i <= 5; i++ {
			f.ingest.Reacted(ctx, "wa", chat.RemoteID, "e1", []domain.Reaction{{Emoji: "👍", Count: i, Mine: true}})
			time.Sleep(50 * time.Millisecond) // well inside coalesceWindow
		}

		time.Sleep(time.Second)
		synctest.Wait()

		got, ok := f.published.lastOf(app.EventMessageUpdated).(domain.Message)
		if !ok {
			t.Fatal("no message.updated event was published for the burst")
		}
		if len(got.Reactions) != 1 || got.Reactions[0].Count != 5 {
			t.Errorf("published reactions = %+v, want the burst's latest count 5", got.Reactions)
		}

		if events := f.published.take(); !slices.Equal(events, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v, want exactly one %v for the whole burst", events, app.EventMessageUpdated)
		}
	})
}

// TestDeleted_CancelsAPendingCoalescedUpdateForTheSameMessage
// reproduces the ordering the security finding called out: a reaction
// still waiting out its coalesce window when the same message is
// deleted must never publish its own update afterwards and resurrect
// a message the UI was just told is gone.
func TestDeleted_CancelsAPendingCoalescedUpdateForTheSameMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d1", "first"))
		f.published.take()

		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "d1", []domain.Reaction{{Emoji: "👍", Count: 1}})
		f.ingest.Deleted(ctx, "wa", []string{chat.RemoteID}, []string{"d1"})

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); slices.Contains(got, app.EventMessageUpdated) {
			t.Errorf("events = %v, want no %s after the message was already removed", got, app.EventMessageUpdated)
		}
	})
}

// TestIngestRun_StopsAPendingCoalescedUpdateOnShutdown confirms a
// reaction still waiting out coalesceWindow when the helper's root
// context is cancelled never publishes afterwards: Run must stop that
// timer the same way it stops a pending read-receipt flush.
func TestIngestRun_StopsAPendingCoalescedUpdateOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "hello"))
		f.published.take()

		runDone := make(chan struct{})
		go func() {
			f.ingest.Run(ctx)
			close(runDone)
		}()
		synctest.Wait()

		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "in-1", []domain.Reaction{{Emoji: "👍", Count: 1}})
		cancel()
		synctest.Wait()

		select {
		case <-runDone:
		default:
			t.Fatal("Run did not return after the root context was cancelled")
		}

		time.Sleep(time.Second) // past coalesceWindow, had the timer not been stopped
		synctest.Wait()

		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events = %v, want none: shutdown must stop a still-pending coalesced update", got)
		}
	})
}

// TestSenderName_CoalescesFanOutAcrossConversationsIntoOneEventEach
// reproduces the security finding's first cause directly: one
// sender's name change, reported several times in quick succession
// as whatsmeow's push name event itself can repeat, must publish at
// most one conversation.updated per conversation it touches, rather
// than one per SenderName call for every one of them.
func TestSenderName_CoalescesFanOutAcrossConversationsIntoOneEventEach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chats := []domain.Conversation{
			f.conversation(t, "chat1", "group one", domain.KindGroup),
			f.conversation(t, "chat2", "group two", domain.KindGroup),
			f.conversation(t, "chat3", "group three", domain.KindGroup),
		}
		for _, chat := range chats {
			f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("m-"+chat.ID, "hi"))
		}
		f.published.take()

		for i := 1; i <= 5; i++ {
			f.ingest.SenderName(ctx, "wa", "alex", fmt.Sprintf("Alex %d", i))
			time.Sleep(50 * time.Millisecond) // well inside coalesceWindow
		}

		time.Sleep(time.Second)
		synctest.Wait()

		got := f.published.take()
		count := 0
		for _, name := range got {
			if name == app.EventConversationUpdated {
				count++
			}
		}
		if count != len(chats) {
			t.Errorf("conversation.updated events = %d, want %d: one per conversation the burst touched, not one per SenderName call", count, len(chats))
		}
	})
}

// TestSenderName_PendingConversationUpdateNeverOutlivesAccountRemoval
// checks the ordering the security finding called out: a
// conversation.updated still waiting out its coalesce window when the
// conversation's own account is removed must never publish afterwards
// and resurrect a conversation the UI was just told is gone.
func TestSenderName_PendingConversationUpdateNeverOutlivesAccountRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "group", domain.KindGroup)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("m1", "hi"))
		f.published.take()

		f.ingest.SenderName(ctx, "wa", "alex", "Alexander")
		if err := f.commands.RemoveAccount(ctx, "wa"); err != nil {
			t.Fatal(err)
		}

		if got := f.published.take(); !slices.Contains(got, app.EventAccountRemoved) {
			t.Fatalf("events = %v, want %s published for the removal", got, app.EventAccountRemoved)
		}

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		if got := f.published.take(); slices.Contains(got, app.EventConversationUpdated) {
			t.Errorf("events = %v, want no %s for a conversation whose account was removed before the pending update fired", got, app.EventConversationUpdated)
		}
	})
}
