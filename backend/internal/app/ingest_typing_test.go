package app_test

// ingest_typing_test.go covers Ingest.Typing, split out of
// ingest_test.go to keep that file within this codebase's file-length
// limit.

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestTyping_PublishesForKnownConversations confirms a typing event
// for a known conversation publishes its name and active flag
// unchanged, and that an unknown conversation publishes nothing.
func TestTyping_PublishesForKnownConversations(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Alex", true)
	want := app.Typing{ConversationID: chat.ID, Name: "Alex", Active: true}
	if got := f.published.last(); got != want {
		t.Errorf("typing = %+v, want %+v", got, want)
	}

	f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Mum", false)
	want = app.Typing{ConversationID: chat.ID, Name: "Mum", Active: false}
	if got := f.published.last(); got != want {
		t.Errorf("typing = %+v, want %+v", got, want)
	}

	f.ingest.Typing(t.Context(), "wa", "nowhere", "Alex", true)
	if got := f.published.take(); !slices.Equal(got, []string{app.EventTyping, app.EventTyping}) {
		t.Errorf("events = %v", got)
	}
}

// TestTyping_DropsAnImmediateRepeat reproduces the security finding: a
// service repeating its last report for the same sender in the same
// conversation (WhatsApp's own ChatPresence, Signal's TypingMessage or
// Telegram's UpdateUserTyping, each sent far faster than a human
// retypes) must not cost one typing event per call.
func TestTyping_DropsAnImmediateRepeat(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

	f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Alex", true)
	f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Alex", true)
	f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Alex", true)

	if got := f.published.take(); !slices.Equal(got, []string{app.EventTyping}) {
		t.Errorf("events = %v, want exactly one typing event for three identical repeats", got)
	}
}

// TestTyping_CoalescesAFloodKeepingLatestState reproduces the flood
// side of the finding: a key toggled far faster than its window still
// publishes at most a couple of events, the last of them carrying the
// flood's final state.
func TestTyping_CoalescesAFloodKeepingLatestState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		chat := f.conversation(t, "chat", "Chat", domain.KindDirect)

		for i := range 50 {
			f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Alex", i%2 == 0)
			time.Sleep(5 * time.Millisecond) // far faster than the coalesce window
		}

		time.Sleep(time.Second)
		synctest.Wait()

		want := app.Typing{ConversationID: chat.ID, Name: "Alex", Active: false}
		if last := f.published.last(); last != want {
			t.Errorf("last typing state = %+v, want the flood's final state %+v", last, want)
		}

		if got := f.published.take(); len(got) > 3 {
			t.Errorf("typing events = %d, want only a few for a 50-toggle flood on one key", len(got))
		}
	})
}

// TestTyping_DifferentSendersInOneConversationPublishIndependently
// confirms the coalescing key is per sender, not just per
// conversation: two people typing in the same group must not drop
// each other's events.
func TestTyping_DifferentSendersInOneConversationPublishIndependently(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	chat := f.conversation(t, "chat", "Chat", domain.KindGroup)

	f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Alex", true)
	f.ingest.Typing(t.Context(), "wa", chat.RemoteID, "Mum", true)

	if got := f.published.take(); !slices.Equal(got, []string{app.EventTyping, app.EventTyping}) {
		t.Errorf("events = %v, want both senders reported", got)
	}
}
