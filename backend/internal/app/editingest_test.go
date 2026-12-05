package app_test

// editingest_test.go covers Ingest.Edited (see editingest.go), split
// out of ingest_test.go to stay under its own file-length limit.

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestEdited_UpdatesTheStoredMessageAndPublishes confirms the store
// update is immediate, while the event it publishes is coalesced: it
// only appears once coalesceWindow has passed (see
// scheduleMessageUpdate), the same as a reaction update.
func TestEdited_UpdatesTheStoredMessageAndPublishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "first"))
		f.published.take()

		f.ingest.Edited(ctx, "wa", chat.RemoteID, domain.Message{RemoteID: "e1", SenderID: "alex", Text: "fixed"})

		messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
		if err != nil || len(messages) != 1 || messages[0].Text != "fixed" || !messages[0].Edited {
			t.Fatalf("messages = %+v, %v; want the text updated and edited set", messages, err)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); !slices.Equal(got, []string{app.EventMessageUpdated}) {
			t.Errorf("events = %v, want %v", got, []string{app.EventMessageUpdated})
		}
	})
}

func TestEdited_UpdatesFormatting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "first"))
		f.published.take()

		spans := []domain.Span{{Kind: domain.SpanBold, Start: 0, End: 5}}
		f.ingest.Edited(ctx, "wa", chat.RemoteID, domain.Message{RemoteID: "e1", SenderID: "alex", Text: "fixed", Formatting: spans})
		time.Sleep(time.Second)
		synctest.Wait()

		messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
		if err != nil || len(messages) != 1 || !slices.Equal(messages[0].Formatting, spans) {
			t.Fatalf("messages = %+v, %v; want formatting %+v", messages, err, spans)
		}
	})
}

// TestEdited_SkipsPublishingAnIdenticalRepeatedEdit reproduces the
// security finding: an edit report that leaves the stored message's
// text, formatting, mentions and media exactly as they stand must
// never mark it edited or publish a fresh update, so a sender cannot
// use it the way a reaction toggle could to flood the UI.
func TestEdited_SkipsPublishingAnIdenticalRepeatedEdit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("e1", "hello"))

		edit := domain.Message{RemoteID: "e1", SenderID: "alex", Text: "hello"}
		f.ingest.Edited(ctx, "wa", chat.RemoteID, edit)
		time.Sleep(time.Second)
		synctest.Wait()
		f.published.take()

		f.ingest.Edited(ctx, "wa", chat.RemoteID, edit)
		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events = %v, want none for an edit report that changes nothing", got)
		}

		messages, _, err := f.store.Messages(ctx, chat.ID, "", 10)
		if err != nil || len(messages) != 1 || messages[0].Edited {
			t.Fatalf("messages = %+v, %v; want edited left false, since the repeat changed nothing", messages, err)
		}
	})
}

// TestEdited_CoalescesABurstOfRealEditsAcrossMessages reproduces the
// security finding's own burst case for edits: a flood of real,
// changing edits across many messages must stay within
// updateByteBudget and end in each message's final state, the same
// guarantee a reaction burst already has (see
// TestReacted_CoalescesABurstIntoOneEventWithTheLatestState in
// coalesce_test.go).
func TestEdited_CoalescesABurstOfRealEditsAcrossMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		const messages = 10
		for i := range messages {
			id := fmt.Sprintf("e%d", i)
			f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming(id, "first"))
		}
		f.published.take()

		for round := 1; round <= 3; round++ {
			for i := range messages {
				id := fmt.Sprintf("e%d", i)
				text := fmt.Sprintf("edit %d for %s", round, id)
				f.ingest.Edited(ctx, "wa", chat.RemoteID, domain.Message{RemoteID: id, SenderID: "alex", Text: text})
			}
			time.Sleep(50 * time.Millisecond) // well inside coalesceWindow
		}

		time.Sleep(5 * time.Second)
		synctest.Wait()

		stored, _, err := f.store.Messages(ctx, chat.ID, "", messages+1)
		if err != nil || len(stored) != messages {
			t.Fatalf("messages = %+v, %v", stored, err)
		}
		for _, m := range stored {
			want := fmt.Sprintf("edit 3 for %s", m.RemoteID)
			if m.Text != want || !m.Edited {
				t.Errorf("message %s text = %q, edited %t; want %q and edited true", m.RemoteID, m.Text, m.Edited, want)
			}
		}
	})
}

func TestEdited_IgnoresUnknownConversationsAndMessages(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

	f.ingest.Edited(ctx, "wa", "nowhere", domain.Message{RemoteID: "e1", Text: "x"})
	f.ingest.Edited(ctx, "wa", chat.RemoteID, domain.Message{RemoteID: "missing", Text: "x"})

	if len(f.published.take()) != 0 {
		t.Error("an unknown edit published an event")
	}
}
