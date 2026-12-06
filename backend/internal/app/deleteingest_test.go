package app_test

// deleteingest_test.go covers Ingest.Deleted and DeletedBy, split out
// of ingest_test.go to stay under its own file-length limit.

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestDeleted_RemovesMessagesAndPublishes confirms message.removed
// still publishes at once, through the paced messageQueue, while the
// conversation's own summary and the unread total it may have moved
// are coalesced through scheduleConversationUpdate (see
// TestDeleted_PacesAFloodOfSingleMessageDeletesThroughTheSameCoalescer):
// the test runs inside synctest and waits out coalesceWindow for the
// latter two.
func TestDeleted_RemovesMessagesAndPublishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d1", "first"))
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d2", "second"))
		f.published.take()

		f.ingest.Deleted(ctx, "wa", []string{chat.RemoteID}, []string{"d2"})

		// message.removed publishes before the coalesce window even
		// starts: it never waits on the per-conversation coalescer.
		if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageRemoved}) {
			t.Errorf("events right after Deleted = %v, want exactly %v", got, []string{app.EventMessageRemoved})
		}

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		want := []string{app.EventConversationUpdated, app.EventUnreadChanged}
		if got := f.published.take(); !slices.Equal(got, want) {
			t.Errorf("events after the coalesce window = %v, want %v", got, want)
		}

		messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
		if err != nil || len(messages) != 1 || messages[0].Text != "first" {
			t.Fatalf("messages after delete = %+v, %v", messages, err)
		}

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Preview != "first" || got.Unread != 1 {
			t.Errorf("conversation after delete = %+v", got)
		}
	})
}

// TestDeleted_PacesAFloodOfSingleMessageDeletesThroughTheSameCoalescer
// reproduces whatsapp and signal reporting a delete flood one message
// at a time (see sink.Deleted in their own live.go/delete.go), each a
// separate Ingest.Deleted call: every one of 1000 deletes in the same
// conversation still removes its own message at once, but their
// conversation summary and unread total collapse into at most a
// handful of coalesced events rather than one uncoalesced pair per
// message.
func TestDeleted_PacesAFloodOfSingleMessageDeletesThroughTheSameCoalescer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		const n = 1000
		ids := make([]string, n)
		for i := range n {
			id := fmt.Sprintf("flood-%d", i)
			ids[i] = id
			f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming(id, "noise"))
		}
		f.published.take()

		for _, id := range ids {
			f.ingest.Deleted(ctx, "wa", []string{chat.RemoteID}, []string{id})
		}

		time.Sleep(time.Second) // past coalesceWindow
		synctest.Wait()

		got := f.published.take()
		removed, updated, unread := 0, 0, 0
		for _, name := range got {
			switch name {
			case app.EventMessageRemoved:
				removed++
			case app.EventConversationUpdated:
				updated++
			case app.EventUnreadChanged:
				unread++
			default:
				t.Errorf("unexpected event %q", name)
			}
		}

		if removed != n {
			t.Errorf("message.removed count = %d, want %d: every delete must still remove its own message", removed, n)
		}
		if updated == 0 || updated > 5 {
			t.Errorf("conversation.updated count = %d, want a small handful, not one per delete", updated)
		}
		if unread > 5 {
			t.Errorf("unread.changed count = %d, want a small handful, not one per delete", unread)
		}

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
			t.Errorf("conversation after the flood = %+v, want unread 0", got)
		}
	})
}

// TestDeleted_IgnoresAnEmptyOrUnknownBatch confirms a batch naming no
// known conversation or message publishes nothing, rather than
// scheduling an empty coalesced update.
func TestDeleted_IgnoresAnEmptyOrUnknownBatch(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.ingest.Deleted(t.Context(), "wa", []string{"nowhere"}, []string{"x"})
	f.ingest.Deleted(t.Context(), "wa", nil, nil)

	if len(f.published.take()) != 0 {
		t.Error("deleting nothing published an event")
	}
}

// TestDeletedBy_DropsADeleteFromADifferentSender is defence in depth
// for the WhatsApp connector's own id-reuse fix (see keys.go's
// putMessageKey): a connector's local record of who sent a message can
// have been poisoned before that fix shipped and stay that way, so a
// revoke whose connector-level check still agrees with the poisoned
// record must still never reach here, because the stored message's own
// sender is checked again.
func TestDeletedBy_DropsADeleteFromADifferentSender(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d1", "first"))
	f.published.take()

	f.ingest.DeletedBy(ctx, "wa", []string{chat.RemoteID}, []string{"d1"}, []string{"mallory"})

	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events = %v, want none for a delete from a different sender", got)
	}

	messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
	if err != nil || len(messages) != 1 || messages[0].Text != "first" {
		t.Fatalf("messages = %+v, %v; want the message to survive", messages, err)
	}
}

// TestDeletedBy_NeverMatchesAnEmptyActorID reproduces an incoming
// message whose sender id never resolved, stored with SenderID "":
// the same empty value this account's own messages are stored under
// (see Commands.Send). An empty actor id must never be treated as a
// match for either, or a hostile service could delete someone else's
// message just by naming no actor at all.
func TestDeletedBy_NeverMatchesAnEmptyActorID(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	if _, _, err := f.store.AddMessage(ctx, domain.Message{
		ConversationID: chat.ID, RemoteID: "d1", SenderID: "", Text: "unresolved sender", Created: 1,
	}); err != nil {
		t.Fatal(err)
	}

	f.ingest.DeletedBy(ctx, "wa", []string{chat.RemoteID}, []string{"d1"}, []string{""})

	messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
	if err != nil || len(messages) != 1 {
		t.Fatalf("messages = %+v, %v; want the message to survive an empty actor id", messages, err)
	}
}

// TestDeletedBy_AllowsADeleteFromTheStoredSender confirms the genuine
// case still works: the actor named matches the message's own stored
// sender.
func TestDeletedBy_AllowsADeleteFromTheStoredSender(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("d1", "first"))
	f.published.take()

	f.ingest.DeletedBy(ctx, "wa", []string{chat.RemoteID}, []string{"d1"}, []string{"alex"})

	if got := f.published.take(); !slices.Contains(got, app.EventMessageRemoved) {
		t.Errorf("events = %v, want a %s event", got, app.EventMessageRemoved)
	}

	if _, _, err := f.store.Messages(ctx, chat.ID, "", 10); err != nil {
		t.Fatal(err)
	}
}

// TestDeletedBy_AllowsOurOwnMessageDeletedFromAnotherDevice confirms
// this account's own message, stored with sender "self", can still be
// revoked by "self" - one of this account's own other linked devices.
func TestDeletedBy_AllowsOurOwnMessageDeletedFromAnotherDevice(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	m := outgoingSentMessage(t, f, chat, "hi")

	f.ingest.DeletedBy(ctx, "wa", []string{chat.RemoteID}, []string{m.RemoteID}, []string{"self"})

	if _, err := f.store.Message(ctx, m.ID); err == nil {
		t.Error("message still stored after a genuine self-delete")
	}
}
