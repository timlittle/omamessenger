package store_test

// messages_clearmedia_test.go covers ClearMessageMedia, which undoes
// media an older release merged into another sender's message under a
// reused remote id (see docs/decisions.md and messages_fillmedia_test.go
// for the guard that now stops a new write doing the same thing).

import (
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestClearMessageMedia_ClearsAStoredMessagesMedia confirms a message
// found by its conversation and remote id loses its media, and reports
// what it cleared.
func TestClearMessageMedia_ClearsAStoredMessagesMedia(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "evil.jpg", Size: 10}
	addMessages(t, s, domain.Message{
		ID: "poisoned", ConversationID: "chat", RemoteID: "r1", SenderID: "mallory", Text: "hi, it's Alice", Created: 1, Media: photo,
	})

	before, cleared, err := s.ClearMessageMedia(ctx, "chat", "r1")
	if err != nil || !cleared || before.ID != "poisoned" || before.Media == nil {
		t.Fatalf("ClearMessageMedia = %+v, cleared %t, %v; want the poisoned message with its old media", before, cleared, err)
	}

	if got, _ := s.Message(ctx, "poisoned"); got.Media != nil {
		t.Errorf("media still stored: %+v", got.Media)
	}
}

// TestClearMessageMedia_DoesNothingWhenThereIsNoMedia confirms a
// message with nothing to clear is reported as unchanged, not an error.
func TestClearMessageMedia_DoesNothingWhenThereIsNoMedia(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()
	addMessages(t, s, domain.Message{
		ID: "text", ConversationID: "chat", RemoteID: "r1", SenderID: "alice", Text: "hi", Created: 1,
	})

	if _, cleared, err := s.ClearMessageMedia(ctx, "chat", "r1"); err != nil || cleared {
		t.Fatalf("ClearMessageMedia = cleared %t, %v; want false, nil", cleared, err)
	}
}

// TestClearMessageMedia_DoesNothingForAMessageNotStored confirms an
// unknown remote id is reported as unchanged, not an error: a repair
// pass over a connector's own records may well name a message this
// store never saved.
func TestClearMessageMedia_DoesNothingForAMessageNotStored(t *testing.T) {
	t.Parallel()

	s, _ := openChatStore(t)
	ctx := t.Context()

	if _, cleared, err := s.ClearMessageMedia(ctx, "chat", "missing"); err != nil || cleared {
		t.Fatalf("ClearMessageMedia = cleared %t, %v; want false, nil", cleared, err)
	}
}
