package app_test

// deleteingest_test.go covers Ingest.DeletedBy, split out of
// ingest_test.go to stay under its own file-length limit.

import (
	"slices"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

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
