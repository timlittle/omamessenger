package whatsapp

// Split out of history_test.go to stay under its own file-length
// limit: the maintainer's sender-naming rule - your own saved contact
// name first, otherwise the sender's own WhatsApp name - proven for a
// history-synced message, alongside live_sendername_test.go's
// equivalent for a live one.

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
)

// TestHandleHistorySync_NamesAGroupSenderFromACachedContactOverTheirOwnPushName
// proves the fix's other half: a history-synced message that carries
// its sender's own push name is no longer kept as-is when a saved
// contact name for that exact same person is already cached at a
// higher nameRank (see contacts.go's syncPushnames, which runs before
// any conversation's messages) - matching the live-message case in
// live_sendername_test.go, so a freshly linked device shows the one
// name everywhere, not the full name in history and the push name
// once a live message of its own arrives.
func TestHandleHistorySync_NamesAGroupSenderFromACachedContactOverTheirOwnPushName(t *testing.T) {
	t.Parallel()

	c, dev, sink, media := handlerMediaFixture(t)
	jane := types.NewJID("987654", types.HiddenUserServer)
	c.rememberName(remoteID(jane), "Jane Little", nameRankContact)

	msg := &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{
		Key:              &waCommon.MessageKey{ID: strPtr("H1"), FromMe: boolPtr(false), Participant: strPtr(jane.String())},
		Message:          &waE2E.Message{Conversation: strPtr("They do")},
		PushName:         strPtr("Jane"),
		MessageTimestamp: u64(1),
	}}
	conv := &waHistorySync.Conversation{
		ID: strPtr("12345-1600000000@g.us"), DisplayName: strPtr("Climbing Crew"),
		Messages: []*waHistorySync.HistorySyncMsg{msg},
	}
	c.handleHistorySync(t.Context(), sink, dev, media, historySyncEvent(conv))

	history := sink.Messages()["12345-1600000000@g.us"]
	if len(history) != 1 || history[0].SenderName != "Jane Little" {
		t.Errorf("messages = %+v, want the sender named from the cached saved contact, not their push name", history)
	}
}

// TestHandleHistorySync_NamesAGroupSenderFromTheirPushNameWithNoSavedContact
// is the other side of the rule above, for history sync: with nothing
// better cached for the sender, their own push name still shows.
func TestHandleHistorySync_NamesAGroupSenderFromTheirPushNameWithNoSavedContact(t *testing.T) {
	t.Parallel()

	c, dev, sink, media := handlerMediaFixture(t)
	jane := types.NewJID("987654", types.HiddenUserServer)

	msg := &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{
		Key:              &waCommon.MessageKey{ID: strPtr("H1"), FromMe: boolPtr(false), Participant: strPtr(jane.String())},
		Message:          &waE2E.Message{Conversation: strPtr("hi all")},
		PushName:         strPtr("Jane"),
		MessageTimestamp: u64(1),
	}}
	conv := &waHistorySync.Conversation{
		ID: strPtr("12345-1600000000@g.us"), DisplayName: strPtr("Climbing Crew"),
		Messages: []*waHistorySync.HistorySyncMsg{msg},
	}
	c.handleHistorySync(t.Context(), sink, dev, media, historySyncEvent(conv))

	history := sink.Messages()["12345-1600000000@g.us"]
	if len(history) != 1 || history[0].SenderName != "Jane" {
		t.Errorf("messages = %+v, want the sender's push name with no saved contact cached", history)
	}
}
