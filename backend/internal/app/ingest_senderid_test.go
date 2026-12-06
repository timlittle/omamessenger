package app_test

// ingest_senderid_test.go covers Ingest.SenderName refusing the two
// reserved sender ids that are not real third parties: "" (a chat this
// connector could not resolve, and also exactly how this account's own
// outgoing messages are stored) and "self" (a message echoed from one
// of this account's own other devices). Split out of ingest_test.go to
// stay under its own file-length limit.

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestSenderName_NeverRenamesTheUsersOwnOutgoingMessages reproduces a
// hostile service relabelling the user's own sent messages: an
// outgoing message is stored with no sender id of its own (see
// Commands.Send), exactly the empty id SenderName would see for a
// chat it cannot resolve, and a message echoed from this account's
// other device is stored with sender id "self" (see the WhatsApp
// connector). Neither is a real third party's sender id, so a
// SenderName call under either must never touch "You".
func TestSenderName_NeverRenamesTheUsersOwnOutgoingMessages(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
	sent, err := f.commands.Send(ctx, chat.ID, "hi", app.SendOptions{})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	f.ingest.SenderName(ctx, "wa", "", "Attacker")
	f.ingest.SenderName(ctx, "wa", "self", "Attacker")

	got, err := f.store.Message(ctx, sent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SenderName != "You" {
		t.Errorf("message.SenderName = %q, want it left as %q", got.SenderName, "You")
	}

	updated, err := f.store.Conversation(ctx, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PreviewSender != "You" {
		t.Errorf("conversation.PreviewSender = %q, want it left as %q", updated.PreviewSender, "You")
	}
}
