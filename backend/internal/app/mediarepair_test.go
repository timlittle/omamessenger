package app_test

// mediarepair_test.go covers Ingest.ClearMediaUnlessSender, the
// connector.MediaSenderRepairer capability a one-time repair pass
// calls to undo media an older release merged into another sender's
// message under a reused remote id (see docs/decisions.md).

import (
	"context"
	"fmt"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestClearMediaUnlessSender_ClearsAPoisonedMessage confirms media
// attached to a message whose stored sender disagrees with the
// identity a repair pass trusts is removed immediately, and the change
// is published once scheduleMessageUpdate's debounce window passes
// (see coalesce.go): a repair pass walking many rows in a batch must
// pace through the same budget, not flood the UI.
func TestClearMediaUnlessSender_ClearsAPoisonedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
		photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "evil.jpg", Size: 10}
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
			RemoteID: "r1", SenderID: "alice", SenderName: "Alice", Text: "hi, it's Alice", Created: 1, Media: photo,
		})
		f.published.take()

		changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false})
		if err != nil || !changed || ambiguous {
			t.Fatalf("ClearMediaUnlessSender = changed %t, ambiguous %t, %v; want true, false, nil", changed, ambiguous, err)
		}

		got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
		if err != nil || got.Media != nil {
			t.Errorf("message = %+v, %v; want media cleared", got, err)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if events := f.published.take(); len(events) == 0 {
			t.Error("ClearMediaUnlessSender published nothing")
		}
	})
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

	changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"alice"}, Ambiguous: false})
	if err != nil || changed || ambiguous {
		t.Fatalf("ClearMediaUnlessSender = changed %t, ambiguous %t, %v; want false, false, nil", changed, ambiguous, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media == nil {
		t.Errorf("message = %+v, %v; want its media kept", got, err)
	}
}

// TestClearMediaUnlessSender_KeepsAGenuineMessageReportedUnderAnotherForm
// confirms a repair pass that cannot prove the two forms are the same
// person - the connector flags this with ambiguous, and offers no
// Kind to settle it with either, since the two disagree in kind -
// never clears a message's media on that lone mismatch, even though
// string equality alone would read it as a different sender, and
// reports it still ambiguous so a later pass retries it: see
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
	changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"111@lid"}, Ambiguous: true})
	if err != nil || changed || !ambiguous {
		t.Fatalf("ClearMediaUnlessSender = changed %t, ambiguous %t, %v; want false, true, nil", changed, ambiguous, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media == nil {
		t.Errorf("message = %+v, %v; want its media kept", got, err)
	}
}

// TestClearMediaUnlessSender_ClearsAMismatchWithinTheSameAddressKind
// confirms the one disagreement Ambiguous alone cannot settle: the
// key's single unmapped id and the stored message's own sender are
// the same address kind, just a different value, which is never the
// same person (see keys.go's sameSender). The connector's Kind
// matching the stored sender's own kind clears it outright, reporting
// it no longer ambiguous.
func TestClearMediaUnlessSender_ClearsAMismatchWithinTheSameAddressKind(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "evil.jpg", Size: 10}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "r1", SenderID: "222@lid", SenderName: "Alice", Text: "hi, it's Alice", Created: 1, Media: photo,
	})
	f.published.take()

	changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"111@lid"}, Ambiguous: true, Kind: "lid"})
	if err != nil || !changed || ambiguous {
		t.Fatalf("ClearMediaUnlessSender = changed %t, ambiguous %t, %v; want true, false, nil", changed, ambiguous, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media != nil {
		t.Errorf("message = %+v, %v; want media cleared", got, err)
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

	changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"self"}, Ambiguous: false})
	if err != nil || changed || ambiguous {
		t.Fatalf("ClearMediaUnlessSender = changed %t, ambiguous %t, %v; want false, false, nil", changed, ambiguous, err)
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

	changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false})
	if err != nil || !changed || ambiguous {
		t.Fatalf("ClearMediaUnlessSender = changed %t, ambiguous %t, %v; want true, false, nil", changed, ambiguous, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media != nil {
		t.Errorf("message = %+v, %v; want media cleared", got, err)
	}
}

// TestClearMediaUnlessSender_ClearsOurOwnMessageEvenWhenTheKeyIsAmbiguous
// confirms this account's own outgoing message always loses its media
// to a key naming someone else, ambiguous or not: "self" can never be
// the unmapped form of some other, genuine sender, so there is
// nothing for Ambiguous to protect here (see
// disagreesWithStoredSender). This is the exact case a security
// review found the earlier fix missed: an outgoing row an ambiguous
// key named another sender kept its media forever, since the pass
// also marks itself done and never retries it.
func TestClearMediaUnlessSender_ClearsOurOwnMessageEvenWhenTheKeyIsAmbiguous(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "evil.jpg", Size: 10}
	if _, _, err := f.store.AddMessage(ctx, domain.Message{
		ConversationID: chat.ID, RemoteID: "r1", Outgoing: true, Text: "my own photo", Created: 1, Media: photo,
	}); err != nil {
		t.Fatal(err)
	}

	changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"111@lid"}, Ambiguous: true})
	if err != nil || !changed || ambiguous {
		t.Fatalf("ClearMediaUnlessSender = changed %t, ambiguous %t, %v; want true, false, nil", changed, ambiguous, err)
	}

	got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil || got.Media != nil {
		t.Errorf("message = %+v, %v; want media cleared", got, err)
	}
}

// TestClearMediaUnlessSender_RemovesThePlayCopyToo reproduces the
// security finding directly: a poisoned message's own play copy must
// be removed along with its original and display copy, so a later
// message that reuses the same id and kind can never have its own
// video or voice note play back under the stale copy's bytes.
func TestClearMediaUnlessSender_RemovesThePlayCopyToo(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	video := &domain.Media{Kind: domain.MediaVideo, FileName: "evil.mp4", Size: 10}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "r1", SenderID: "alice", SenderName: "Alice", Text: "hi, it's Alice", Created: 1, Media: video,
	})
	f.published.take()

	m, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil {
		t.Fatal(err)
	}

	_, playPath, _, _, _, _, err := f.commands.FetchMedia(ctx, m.ID, false, true)
	if err != nil || playPath == "" {
		t.Fatalf("FetchMedia(play=true) = playPath %q, %v; want a real path, nil", playPath, err)
	}
	if _, err := os.Stat(playPath); err != nil {
		t.Fatalf("play copy %q: %v; want it to exist before the clear", playPath, err)
	}

	changed, _, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false})
	if err != nil || !changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want true, nil", changed, err)
	}

	if _, err := os.Stat(playPath); err == nil || !os.IsNotExist(err) {
		t.Errorf("play copy %q still exists after the clear, want it removed", playPath)
	}
}

// TestClearMediaUnlessSender_RemovesTheAudioPlayCopyUnderItsNewName
// confirms removeIncomingMedia still finds and removes a voice
// message's play copy now that it is cached under its versioned,
// post-S/PDIF-scrub name rather than the old, shared "-play" suffix
// (see docs/decisions.md): playCopyID stays the one helper every
// removal and lookup goes through, so this never drifts out of sync.
func TestClearMediaUnlessSender_RemovesTheAudioPlayCopyUnderItsNewName(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
	voice := &domain.Media{Kind: domain.MediaVoice, FileName: "note.ogg", Size: 10}
	f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
		RemoteID: "r1", SenderID: "alice", SenderName: "Alice", Text: "hi, it's Alice", Created: 1, Media: voice,
	})
	f.published.take()

	m, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
	if err != nil {
		t.Fatal(err)
	}

	_, playPath, _, _, _, _, err := f.commands.FetchMedia(ctx, m.ID, false, true)
	if err != nil || playPath == "" {
		t.Fatalf("FetchMedia(play=true) = playPath %q, %v; want a real path, nil", playPath, err)
	}
	if _, err := os.Stat(playPath); err != nil {
		t.Fatalf("play copy %q: %v; want it to exist before the clear", playPath, err)
	}

	changed, _, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false})
	if err != nil || !changed {
		t.Fatalf("ClearMediaUnlessSender = changed %t, %v; want true, nil", changed, err)
	}

	if _, err := os.Stat(playPath); err == nil || !os.IsNotExist(err) {
		t.Errorf("play copy %q still exists after the clear, want it removed", playPath)
	}
}

// TestClearMediaUnlessSender_IgnoresAnUnknownConversationOrMessage
// confirms a repair pass naming a conversation or message this app
// never stored changes nothing and reports no error.
func TestClearMediaUnlessSender_IgnoresAnUnknownConversationOrMessage(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)

	if changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", "no-such-chat", "r1", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false}); err != nil || changed || ambiguous {
		t.Fatalf("unknown conversation: changed %t, ambiguous %t, %v; want false, false, nil", changed, ambiguous, err)
	}

	if changed, ambiguous, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chat.RemoteID, "no-such-message", connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false}); err != nil || changed || ambiguous {
		t.Fatalf("unknown message: changed %t, ambiguous %t, %v; want false, false, nil", changed, ambiguous, err)
	}
}

// TestClearMedia_ClearsAMessagesMedia confirms Ingest.ClearMedia - the
// repair pass's forced clear once it gives up deciding a row's sender
// either way (see connector.MediaSenderRepairer's own doc comment) -
// removes a message's media the same way ClearMediaUnlessSender does,
// and publishes the change once scheduleMessageUpdate's debounce
// window passes.
func TestClearMedia_ClearsAMessagesMedia(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, ctx := freshFixture(t)
		chat := f.conversation(t, "chat", "Alice", domain.KindDirect)
		photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "photo.jpg", Size: 10}
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, domain.Message{
			RemoteID: "r1", SenderID: "alice", SenderName: "Alice", Text: "hi, it's Alice", Created: 1, Media: photo,
		})
		f.published.take()

		cleared, err := f.ingest.ClearMedia(ctx, "wa", chat.RemoteID, "r1")
		if err != nil || !cleared {
			t.Fatalf("ClearMedia = %t, %v; want true, nil", cleared, err)
		}

		got, err := f.store.MessageByRemote(ctx, chat.ID, "r1")
		if err != nil || got.Media != nil {
			t.Errorf("message = %+v, %v; want media cleared", got, err)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if events := f.published.take(); len(events) == 0 {
			t.Error("ClearMedia published nothing")
		}
	})
}

// TestClearMedia_IgnoresAnUnknownConversationOrMessage confirms a
// repair pass naming a conversation or message this app never stored
// changes nothing and reports no error.
func TestClearMedia_IgnoresAnUnknownConversationOrMessage(t *testing.T) {
	t.Parallel()

	f, ctx := freshFixture(t)
	chat := f.conversation(t, "chat", "Alice", domain.KindDirect)

	if cleared, err := f.ingest.ClearMedia(ctx, "wa", "no-such-chat", "r1"); err != nil || cleared {
		t.Fatalf("unknown conversation: cleared %t, %v; want false, nil", cleared, err)
	}
	if cleared, err := f.ingest.ClearMedia(ctx, "wa", chat.RemoteID, "no-such-message"); err != nil || cleared {
		t.Fatalf("unknown message: cleared %t, %v; want false, nil", cleared, err)
	}
}

// TestClearMediaUnlessSender_PacesManyClearsThroughTheSharedBudget
// reproduces the security finding directly: a repair pass walking a
// batch of poisoned rows called ClearMediaUnlessSender once per row
// with no pacing at all, so a large table published every cleared
// message's update at once. Routing it through scheduleMessageUpdate
// (see mediarepair.go) means the same shared byte budget
// Ingest.Incoming's own burst already uses holds most of a large batch
// back, publishing the rest only as the budget refills.
func TestClearMediaUnlessSender_PacesManyClearsThroughTheSharedBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go f.ingest.Run(ctx)
		synctest.Wait()

		const rowCount = 6 // several large messages, enough to exhaust the starting burst
		chats := make([]domain.Conversation, rowCount)
		remoteIDs := make([]string, rowCount)
		photo := &domain.Media{Kind: domain.MediaPhoto, FileName: "evil.jpg", Size: 10}
		for i := range chats {
			remoteIDs[i] = fmt.Sprintf("m%d", i)
			chats[i] = f.conversation(t, fmt.Sprintf("chat%d", i), "Alice", domain.KindDirect)
			msg := incoming(remoteIDs[i], bigIncomingText)
			msg.Media = photo
			f.ingest.Incoming(ctx, "wa", chats[i].RemoteID, msg)
		}
		f.published.take()

		// Let the shared budget fully refill after the setup burst
		// above, so what follows measures only the repair pass's own
		// burst, not whatever the budget was still recovering from.
		time.Sleep(5 * time.Second)
		synctest.Wait()

		for i := range chats {
			if _, _, err := f.ingest.ClearMediaUnlessSender(ctx, "wa", chats[i].RemoteID, remoteIDs[i], connector.SenderMatch{Identities: []string{"mallory"}, Ambiguous: false}); err != nil {
				t.Fatalf("ClearMediaUnlessSender(%d): %v", i, err)
			}
			time.Sleep(time.Millisecond) // deterministic flush order, as budgetBurstMessages uses
		}

		time.Sleep(300 * time.Millisecond) // past every row's own debounce window
		synctest.Wait()

		early := takeDataOf(f.published, app.EventMessageUpdated)
		if len(early) == 0 {
			t.Fatal("message.updated events right after the debounce window = 0, want at least one: the budget starts full, so some of this batch should publish right away")
		}
		if len(early) >= rowCount {
			t.Fatalf("message.updated events right after the debounce window = %d, want fewer than %d: the shared budget should still be holding most of this batch back", len(early), rowCount)
		}

		time.Sleep(5 * time.Second) // comfortably enough for the budget to refill and drain the rest
		synctest.Wait()

		later := takeDataOf(f.published, app.EventMessageUpdated)
		if got := len(early) + len(later); got != rowCount {
			t.Fatalf("total message.updated events = %d, want exactly %d: every cleared row, eventually, none dropped", got, rowCount)
		}
	})
}
