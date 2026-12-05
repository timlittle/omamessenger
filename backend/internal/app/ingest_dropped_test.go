package app_test

// ingest_dropped_test.go covers the two ways Ingest drops an update
// silently from the store's point of view - a conversation the store
// refuses, and a message whose conversation it has not seen yet - and
// confirms both are logged, never silently, and that a busy or broken
// chat cannot flood the log with the same drop over and over (see
// privacy.md and docs/decisions.md on log flooding).

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestContact_LogsARefusedContact confirms a contact whose remote id
// runs past domain.MaxRemoteIDLength is logged by account, never by
// its remote id, which can be a phone number.
func TestContact_LogsARefusedContact(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1)
	f.ingest.Contact(ctx, domain.Contact{AccountID: "wa", RemoteID: huge, Name: "Alex"})

	lines := f.logger.take()
	if len(lines) != 1 || !strings.Contains(lines[0], "contact") || !strings.Contains(lines[0], "wa") {
		t.Fatalf("logged lines = %v, want one mentioning the dropped contact and its account", lines)
	}
	if strings.Contains(lines[0], huge) {
		t.Errorf("logged line %q named the remote id", lines[0])
	}
}

// TestConversationRemoteIDChanged_LogsAnOversizedNewID confirms a
// connector's resolved remote id that runs past
// domain.MaxRemoteIDLength is logged by account, never by the remote
// id itself, and never stored.
func TestConversationRemoteIDChanged_LogsAnOversizedNewID(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	placeholder, _, _, err := f.store.EnsureConversation(ctx, domain.Conversation{
		AccountID: "wa", RemoteID: "user:42:0", Title: "Telegram user", Kind: domain.KindDirect,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.published.take()

	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1)
	f.ingest.ConversationRemoteIDChanged(ctx, "wa", "user:42:0", huge)

	lines := f.logger.take()
	if len(lines) != 1 || !strings.Contains(lines[0], "wa") {
		t.Fatalf("logged lines = %v, want one mentioning the account", lines)
	}
	if strings.Contains(lines[0], huge) {
		t.Errorf("logged line %q named the remote id", lines[0])
	}

	if got := f.published.take(); len(got) != 0 {
		t.Errorf("events = %v, want none", got)
	}

	unchanged, err := f.store.Conversation(ctx, placeholder.ID)
	if err != nil || unchanged.RemoteID != "user:42:0" {
		t.Errorf("conversation after the rejected upgrade = %+v, %v; want remote id unchanged", unchanged, err)
	}
}

// TestConversation_LogsARefusedConversation confirms an invalid
// conversation (missing account, remote id or title) is logged by
// service, never by title or remote id.
func TestConversation_LogsARefusedConversation(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	f.ingest.Conversation(ctx, domain.Conversation{AccountID: "wa", Service: domain.ServiceWhatsApp})

	lines := f.logger.take()
	if len(lines) != 1 || !strings.Contains(lines[0], "conversation") || !strings.Contains(lines[0], domain.ServiceWhatsApp) {
		t.Fatalf("logged lines = %v, want one mentioning the dropped conversation and its service", lines)
	}
	if strings.Contains(lines[0], "r1") {
		t.Errorf("logged line %q named the remote id", lines[0])
	}
}

// TestIncoming_LogsAMessageForAnUnknownConversation confirms a message
// for a conversation Ingest has not seen yet is logged, never by its
// remote id (a phone number for a direct chat on some services).
func TestIncoming_LogsAMessageForAnUnknownConversation(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	f.ingest.Incoming(t.Context(), "wa", "nowhere", incoming("x", "lost"))

	lines := f.logger.take()
	if len(lines) != 1 || !strings.Contains(lines[0], "message") {
		t.Fatalf("logged lines = %v, want one mentioning the dropped message", lines)
	}
	if strings.Contains(lines[0], "nowhere") {
		t.Errorf("logged line %q named the remote id", lines[0])
	}
}

// TestIncoming_DedupesRepeatedUnknownConversationDrops confirms a flood
// of messages for the same still-unknown conversation logs the drop
// once, not once per message, and logs again once the dedupe window
// has passed.
func TestIncoming_DedupesRepeatedUnknownConversationDrops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)

		for i := 0; i < 5; i++ {
			f.ingest.Incoming(t.Context(), "wa", "nowhere", incoming("x", "lost"))
		}

		if lines := f.logger.take(); len(lines) != 1 {
			t.Fatalf("logged lines after a burst = %v, want exactly one", lines)
		}

		time.Sleep(2 * time.Minute)

		f.ingest.Incoming(t.Context(), "wa", "nowhere", incoming("y", "lost"))
		if lines := f.logger.take(); len(lines) != 1 {
			t.Fatalf("logged lines after the dedupe window passed = %v, want exactly one more", lines)
		}
	})
}
