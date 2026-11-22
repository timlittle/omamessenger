package whatsapp

// Split out of live_test.go to stay under its own file-length limit:
// the maintainer's sender-naming rule - your own saved contact name
// first, otherwise the sender's own WhatsApp name - proven for a live
// group message, alongside historyname_test.go's equivalent for a
// history-synced one.

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// TestHandleMessage_NamesAGroupSenderFromACachedContactOverTheirOwnPushName
// confirms the maintainer's rule holds even when this live message's
// own sender has no contact mapping of its own yet (such as a group
// member addressed by an unmapped LID right after linking a device),
// but a saved contact name for that same person is already cached
// from an earlier signal (a history sync's push name list, a contact
// event, or an earlier message; see contacts.go). Before this fix, a
// live message's own non-generic push name was kept as-is regardless
// of a better cached name, which is why a freshly linked device
// showed the saved full name in history and the bare push name once
// a new live message arrived.
func TestHandleMessage_NamesAGroupSenderFromACachedContactOverTheirOwnPushName(t *testing.T) {
	t.Parallel()

	c, dev, sink, media := handlerMediaFixture(t)
	dev.groupNames = map[string]string{"12345-1600000000@g.us": "Climbing Crew"}
	c.rememberName("987654@lid", "Jane Little", nameRankContact)

	group := types.NewJID("12345-1600000000", types.GroupServer)
	sender := types.NewJID("987654", types.HiddenUserServer)
	e := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: group, Sender: sender, IsGroup: true},
			ID:            "M2", PushName: "Jane", Timestamp: time.Unix(1, 0),
		},
		Message: &waE2E.Message{Conversation: strPtr("They do")},
	}
	c.handleMessage(t.Context(), sink, dev, media, e)

	messages := sink.LiveMessages()["12345-1600000000@g.us"]
	if len(messages) != 1 || messages[0].SenderName != "Jane Little" {
		t.Errorf("live messages = %+v, want the sender named from the cached saved contact, not their push name", messages)
	}
}

// TestHandleMessage_NamesAGroupSenderFromTheirPushNameWithNoSavedContact
// is the other side of the rule above: with nothing better cached for
// the sender, their own push name still shows, exactly as before.
func TestHandleMessage_NamesAGroupSenderFromTheirPushNameWithNoSavedContact(t *testing.T) {
	t.Parallel()

	c, dev, sink, media := handlerMediaFixture(t)
	dev.groupNames = map[string]string{"12345-1600000000@g.us": "Climbing Crew"}

	group := types.NewJID("12345-1600000000", types.GroupServer)
	sender := types.NewJID("987654", types.HiddenUserServer)
	e := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: group, Sender: sender, IsGroup: true},
			ID:            "M2", PushName: "Jane", Timestamp: time.Unix(1, 0),
		},
		Message: &waE2E.Message{Conversation: strPtr("hi all")},
	}
	c.handleMessage(t.Context(), sink, dev, media, e)

	messages := sink.LiveMessages()["12345-1600000000@g.us"]
	if len(messages) != 1 || messages[0].SenderName != "Jane" {
		t.Errorf("live messages = %+v, want the sender's push name with no saved contact cached", messages)
	}
}
