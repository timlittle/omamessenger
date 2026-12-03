package app_test

// mediarepair_test.go covers Ingest.ClearMediaUnlessSender, the
// connector.MediaSenderRepairer capability a one-time repair pass
// calls to undo media an older release merged into another sender's
// message under a reused remote id (see docs/decisions.md).

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestClearMediaUnlessSender_ClearsAPoisonedMessage confirms media
// attached to a message whose stored sender disagrees with the
// identity a repair pass trusts is removed, and the change is
// published.
func TestClearMediaUnlessSender_ClearsAPoisonedMessage(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "evil.jpg", Size: 10}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "r1", SenderID: "alice", SenderName: "Alice", Text: "hi, it's Alice", Created: 1, Media: photo,
	})
	f.published.take()

	changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false})
	if err != nil || !changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want true, nil", changed, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media != nil {
		t.Errorf("message = %+v, %v; want media cleared", got, err)
	}

	if events := f.published.take(); len(events) == 0 {
		t.Error("ClearMediaUnlessSender published nothing")
	}
}

// TestClearMediaUnlessSender_KeepsAGenuineMessage confirms a message
// whose stored sender agrees with the repair pass's own identity is
// left untouched.
func TestClearMediaUnlessSender_KeepsAGenuineMessage(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "photo.jpg", Size: 10}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "r1", SenderID: "alice", SenderName: "Alice", Text: "my photo", Created: 1, Media: photo,
	})
	f.published.take()

	changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"alice"}, Ambiguous: false})
	if err != nil || changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want false, nil", changed, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media == nil {
		t.Errorf("message = %+v, %v; want its media kept", got, err)
	}
}

// TestClearMediaUnlessSender_KeepsAGenuineMessageReportedUnderAnotherForm
// confirms a repair pass that cannot prove the two forms are the same
// person - the connector flags this with ambiguous - never clears a
// message's media on that lone mismatch, even though string equality
// alone would read it as a different sender: see
// connector.MediaSenderRepairer's own doc comment.
func TestClearMediaUnlessSender_KeepsAGenuineMessageReportedUnderAnotherForm(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "photo.jpg", Size: 10}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "r1", SenderID: "111@s.whatsapp.net", SenderName: "Alice", Text: "my photo", Created: 1, Media: photo,
	})
	f.published.take()

	// The repair pass only has Alice's hidden id on record, with no
	// confirmed mapping to the phone JID the app stored: ambiguous, so
	// this non-match must not be trusted.
	changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"111@lid"}, Ambiguous: true})
	if err != nil || changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want false, nil", changed, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media == nil {
		t.Errorf("message = %+v, %v; want its media kept", got, err)
	}
}

// TestClearMediaUnlessSender_KeepsOurOwnMessageWhenKeyedAsFromMe
// confirms this account's own outgoing message, whose key agrees by
// naming "self", keeps its media.
func TestClearMediaUnlessSender_KeepsOurOwnMessageWhenKeyedAsFromMe(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "photo.jpg", Size: 10}
	if _, _, err := f.store.AddMessage(ctx, domain.Message{
		ConversationID: chat.ID, RemoteID: "r1", Outgoing: true, Text: "my own photo", Created: 1, Media: photo,
	}); err != nil {
		t.Fatal(err)
	}

	changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"self"}, Ambiguous: false})
	if err != nil || changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want false, nil", changed, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media == nil {
		t.Errorf("message = %+v, %v; want its media kept", got, err)
	}
}

// TestClearMediaUnlessSender_ClearsOurOwnMessageWhenKeyedAsAnotherSender
// confirms this account's own outgoing message loses its media when
// the key names someone else entirely: the id-reuse bug could poison
// either direction (see docs/decisions.md).
func TestClearMediaUnlessSender_ClearsOurOwnMessageWhenKeyedAsAnotherSender(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "evil.jpg", Size: 10}
	if _, _, err := f.store.AddMessage(ctx, domain.Message{
		ConversationID: chat.ID, RemoteID: "r1", Outgoing: true, Text: "my own text", Created: 1, Media: photo,
	}); err != nil {
		t.Fatal(err)
	}

	changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false})
	if err != nil || !changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want true, nil", changed, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media != nil {
		t.Errorf("message = %+v, %v; want media cleared", got, err)
	}
}

// TestClearMediaUnlessSender_SkipsOurOwnMessageWhenAmbiguous confirms
// the same ambiguous-skip rule applies to this account's own outgoing
// message, not only an incoming one.
func TestClearMediaUnlessSender_SkipsOurOwnMessageWhenAmbiguous(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "photo.jpg", Size: 10}
	if _, _, err := f.store.AddMessage(ctx, domain.Message{
		ConversationID: chat.ID, RemoteID: "r1", Outgoing: true, Text: "my own photo", Created: 1, Media: photo,
	}); err != nil {
		t.Fatal(err)
	}

	changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"111@lid"}, Ambiguous: true})
	if err != nil || changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want false, nil", changed, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media == nil {
		t.Errorf("message = %+v, %v; want its media kept", got, err)
	}
}

// TestClearMediaUnlessSender_IgnoresAnUnknownConversationOrMessage
// confirms a repair pass naming a conversation or message this app
// never stored changes nothing and reports no error.
func TestClearMediaUnlessSender_IgnoresAnUnknownConversationOrMessage(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)

	if changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", "no-such-chat", "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false}); err != nil || changed {
		t.Fatalf("unknown conversation: changed %t, %v; want false, nil", changed, err)
	}

	if changed, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "no-such-message", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false}); err != nil || changed {
		t.Fatalf("unknown message: changed %t, %v; want false, nil", changed, err)
	}
}
