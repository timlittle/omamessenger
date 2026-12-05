package whatsapp

// keys_test.go checks that message_keys round-trips a message's
// sender, from-me flag and timestamp, that an older database still
// missing the timestamp column is migrated to have one, that
// unreadMessageKeys and latestMessageKey read back what MarkRead needs
// from it, and that senderKeyID and targetKey turn a saved key into
// the key WhatsApp needs for a direct chat, a group and a message this
// account sent itself.

import (
	"database/sql"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestMessageKey_RoundTripsWhatItSaved(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: "sender-1@s.whatsapp.net", fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	key, found, err := media.messageKeyFor(t.Context(), "chat-1", "M1")
	if err != nil || !found {
		t.Fatalf("messageKeyFor = found=%v err=%v, want it found", found, err)
	}
	if key.senderID != "sender-1@s.whatsapp.net" || key.fromMe {
		t.Errorf("key = %+v, want the saved sender and fromMe", key)
	}
}

// TestMessageKey_PutDropsAnOversizedSenderID confirms a sender id past
// domain.MaxRemoteIDLength is cleared before being stored, never
// written verbatim: senderKeyID reads it straight off a JID with no
// length limit of its own, and clearing it - the same
// drop-rather-than-truncate treatment domain.CapRemoteID gives a
// reply quote's own RemoteID - is still a valid messageKey, since ""
// already means "sender unknown" there is nothing else to confuse it
// with.
func TestMessageKey_PutDropsAnOversizedSenderID(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	huge := strings.Repeat("s", domain.MaxRemoteIDLength+1)
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: huge, fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	key, found, err := media.messageKeyFor(t.Context(), "chat-1", "M1")
	if err != nil || !found {
		t.Fatalf("messageKeyFor = found=%v err=%v, want it found", found, err)
	}
	if key.senderID != "" {
		t.Errorf("senderID = %q, want it dropped for being over the cap", key.senderID)
	}
}

func TestMessageKey_UnknownMessageIsNotFound(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)

	_, found, err := media.messageKeyFor(t.Context(), "chat-1", "missing")
	if err != nil || found {
		t.Errorf("messageKeyFor = found=%v err=%v, want not found", found, err)
	}
}

// TestMessageKey_PutUpdatesTheTimestampWhenTheSameSenderSavesAgain
// confirms a later save under the exact identity (sender and from-me)
// already on record - a retried redelivery, or an undecryptable
// placeholder's own key saved again once it resolves - still updates
// fields such as the timestamp, so legitimate re-saves of the same
// message are never confused with the id-reuse case below.
func TestMessageKey_PutUpdatesTheTimestampWhenTheSameSenderSavesAgain(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 2000}); err != nil {
		t.Fatal(err)
	}

	key, found, err := media.messageKeyFor(t.Context(), "chat-1", "M1")
	if err != nil || !found || key.timestamp != 2000 {
		t.Errorf("key = %+v found=%v err=%v, want the same sender's later save to update the timestamp", key, found, err)
	}
}

// TestMessageKey_PutKeepsTheFirstSenderWhenAnotherOneReusesTheID covers
// the fix for an incomplete version of an earlier security fix: WhatsApp
// lets whoever sends a stanza choose its id, so a second sender naming
// the same (conversation, message) id as someone else's message must
// never be allowed to overwrite who message_keys remembers as its
// sender - authorize.go's authorizedActor trusts that record to decide
// who may revoke or edit a message, so overwriting it would let the
// second sender pass that check for a message they never sent.
func TestMessageKey_PutKeepsTheFirstSenderWhenAnotherOneReusesTheID(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: "alice@s.whatsapp.net", fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: "mallory@s.whatsapp.net", fromMe: false, timestamp: 2000}); err != nil {
		t.Fatal(err)
	}

	key, found, err := media.messageKeyFor(t.Context(), "chat-1", "M1")
	if err != nil || !found || key.senderID != "alice@s.whatsapp.net" {
		t.Errorf("key = %+v found=%v err=%v, want Alice kept as M1's sender, not overwritten by the id reused by Mallory", key, found, err)
	}
}

// TestMessageKey_PutKeepsOurOwnSentMessageWhenAnIncomingSenderReusesTheID
// covers the same fix for a message this account sent itself: an
// incoming message naming the same id must never be allowed to
// overwrite its from-me record either, or the forger could revoke or
// edit this account's own sent message under their own name.
func TestMessageKey_PutKeepsOurOwnSentMessageWhenAnIncomingSenderReusesTheID(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{fromMe: true, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: "mallory@s.whatsapp.net", fromMe: false, timestamp: 2000}); err != nil {
		t.Fatal(err)
	}

	key, found, err := media.messageKeyFor(t.Context(), "chat-1", "M1")
	if err != nil || !found || !key.fromMe || key.senderID != "" {
		t.Errorf("key = %+v found=%v err=%v, want our own sent message kept, not overwritten by the id reused by an incoming sender", key, found, err)
	}
}

func TestSaveMessageKey_DoesNothingWithoutAMediaStore(t *testing.T) {
	t.Parallel()

	// A nil media store means a test connector, or a run that could not
	// open one, was passed in; saveMessageKey must not panic, it must
	// just skip the save.
	saveMessageKey(t.Context(), nil, "chat-1", "M1", messageKey{senderID: "sender-1@s.whatsapp.net", timestamp: 1000})
}

func TestEnsureMessageKeysTable_AddsTimestampToAnOlderSchema(t *testing.T) {
	t.Parallel()

	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const oldSchema = `CREATE TABLE message_keys (
		conversation_id TEXT NOT NULL,
		message_id      TEXT NOT NULL,
		sender_id       TEXT NOT NULL,
		from_me         INTEGER NOT NULL,
		PRIMARY KEY (conversation_id, message_id)
	)`
	if _, err := db.ExecContext(t.Context(), oldSchema); err != nil {
		t.Fatal(err)
	}

	if err := ensureMessageKeysTable(t.Context(), db); err != nil {
		t.Fatal(err)
	}

	m := &mediaStore{db: db}
	if err := m.putMessageKey(t.Context(), "chat-1", "M1", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 1234}); err != nil {
		t.Fatal(err)
	}

	key, found, err := m.messageKeyFor(t.Context(), "chat-1", "M1")
	if err != nil || !found || key.senderID != "a@s.whatsapp.net" {
		t.Errorf("key = %+v found=%v err=%v, want the row saved after the migration added the missing column", key, found, err)
	}
}

func TestUnreadMessageKeys_GroupsTheNewestIncomingIDsBySender(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "old", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), "chat-1", "new", messageKey{senderID: "b@s.whatsapp.net", fromMe: false, timestamp: 2000}); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), "chat-1", "sent", messageKey{senderID: "", fromMe: true, timestamp: 3000}); err != nil {
		t.Fatal(err)
	}

	bySender, err := media.unreadMessageKeys(t.Context(), "chat-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(bySender) != 2 || len(bySender["a@s.whatsapp.net"]) != 1 || len(bySender["b@s.whatsapp.net"]) != 1 {
		t.Errorf("unread keys = %+v, want one incoming id for each of the two senders, never the sent one", bySender)
	}
}

func TestUnreadMessageKeys_LimitsToTheNewestOnes(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "old", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), "chat-1", "new", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 2000}); err != nil {
		t.Fatal(err)
	}

	bySender, err := media.unreadMessageKeys(t.Context(), "chat-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if ids := bySender["a@s.whatsapp.net"]; len(ids) != 1 || ids[0] != "new" {
		t.Errorf("unread keys = %+v, want only the newest id", bySender)
	}
}

func TestUnreadMessageKeys_ZeroLimitReportsNothingWithoutQuerying(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "m1", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	bySender, err := media.unreadMessageKeys(t.Context(), "chat-1", 0)
	if err != nil || len(bySender) != 0 {
		t.Errorf("unread keys = %+v err=%v, want none for a zero limit", bySender, err)
	}
}

func TestLatestMessageKey_ReturnsTheNewestMessageOfAnyKind(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)
	if err := media.putMessageKey(t.Context(), "chat-1", "m1", messageKey{senderID: "a@s.whatsapp.net", fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), "chat-1", "m2", messageKey{senderID: "", fromMe: true, timestamp: 2000}); err != nil {
		t.Fatal(err)
	}

	id, key, found, err := media.latestMessageKey(t.Context(), "chat-1")
	if err != nil || !found {
		t.Fatalf("latestMessageKey = found=%v err=%v, want it found", found, err)
	}
	if id != "m2" || !key.fromMe || key.timestamp != 2000 {
		t.Errorf("latest = id=%q key=%+v, want the newer outgoing message", id, key)
	}
}

func TestLatestMessageKey_NotFoundForAnUnknownConversation(t *testing.T) {
	t.Parallel()

	media := newTestMediaStore(t)

	_, _, found, err := media.latestMessageKey(t.Context(), "chat-1")
	if err != nil || found {
		t.Errorf("latestMessageKey = found=%v err=%v, want not found", found, err)
	}
}

func TestSenderKeyID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		info types.MessageInfo
		want string
	}{
		{
			name: "a message from us needs no sender",
			info: types.MessageInfo{MessageSource: types.MessageSource{
				IsFromMe: true, Sender: types.NewJID("15550000000", types.DefaultUserServer),
			}},
			want: "",
		},
		{
			name: "a message from someone else uses their JID",
			info: types.MessageInfo{MessageSource: types.MessageSource{
				Sender: types.NewJID("15551234567", types.DefaultUserServer),
			}},
			want: "15551234567@s.whatsapp.net",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := senderKeyID(tt.info); got != tt.want {
				t.Errorf("senderKeyID = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestSameSender_MapsAPhoneAndItsKnownLIDTogether covers mappedSameSender's
// phoneFormOf check: a phone JID and the LID whatsmeow's own LID store
// already maps it to are the same sender, even though message_keys and
// domain.Message.SenderID disagree on which form to use (see
// docs/decisions.md).
func TestSameSender_MapsAPhoneAndItsKnownLIDTogether(t *testing.T) {
	t.Parallel()

	phone := types.NewJID("15551234567", types.DefaultUserServer)
	lid := types.NewJID("987654321", types.HiddenUserServer)
	dev := &fakeDevice{lidPhones: map[string]types.JID{lid.String(): phone}}

	same, ok := sameSender(t.Context(), dev, remoteID(phone), remoteID(lid))
	if !same || !ok {
		t.Errorf("sameSender = %v, %v, want true, true for a phone JID and its mapped LID", same, ok)
	}
}

// TestSameSender_UnknownMappingIsUnresolved covers mappedSameSender's
// final fallback: a phone JID and a LID that whatsmeow's LID store has
// not yet mapped to each other cannot be told apart from two different
// people, so the caller must decide (see reusesAnotherSendersID, which
// treats this as a reuse).
func TestSameSender_UnknownMappingIsUnresolved(t *testing.T) {
	t.Parallel()

	phone := types.NewJID("15551234567", types.DefaultUserServer)
	lid := types.NewJID("987654321", types.HiddenUserServer)
	dev := &fakeDevice{}

	same, ok := sameSender(t.Context(), dev, remoteID(phone), remoteID(lid))
	if same || ok {
		t.Errorf("sameSender = %v, %v, want false, false for an unmapped phone JID and LID", same, ok)
	}
}

// TestSameSender_SameKindDifferentValueIsNeverTheSame covers the cheap
// short-circuit before any LID mapping is even consulted: two phone
// JIDs, or two LIDs, that differ can never be the same person.
func TestSameSender_SameKindDifferentValueIsNeverTheSame(t *testing.T) {
	t.Parallel()

	alice := types.NewJID("15551111111", types.DefaultUserServer)
	bob := types.NewJID("15552222222", types.DefaultUserServer)
	dev := &fakeDevice{}

	same, ok := sameSender(t.Context(), dev, remoteID(alice), remoteID(bob))
	if same || !ok {
		t.Errorf("sameSender = %v, %v, want false, true for two different phone JIDs", same, ok)
	}
}

func TestTargetKey(t *testing.T) {
	t.Parallel()

	direct := types.NewJID("15551234567", types.DefaultUserServer)
	group := types.NewJID("12345-1600000000", types.GroupServer)

	tests := []struct {
		name            string
		chat            types.JID
		key             messageKey
		wantParticipant string
		wantFromMe      bool
	}{
		{
			name:            "a direct chat never sets a participant",
			chat:            direct,
			key:             messageKey{senderID: remoteID(direct), fromMe: false},
			wantParticipant: "",
			wantFromMe:      false,
		},
		{
			name:            "a group message from someone else sets their participant",
			chat:            group,
			key:             messageKey{senderID: "15551234567@s.whatsapp.net", fromMe: false},
			wantParticipant: "15551234567@s.whatsapp.net",
			wantFromMe:      false,
		},
		{
			name:            "a group message we sent sets no participant",
			chat:            group,
			key:             messageKey{fromMe: true},
			wantParticipant: "",
			wantFromMe:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := targetKey(tt.chat, tt.key, "M1")
			if got.GetParticipant() != tt.wantParticipant {
				t.Errorf("participant = %q, want %q", got.GetParticipant(), tt.wantParticipant)
			}
			if got.GetFromMe() != tt.wantFromMe {
				t.Errorf("fromMe = %t, want %t", got.GetFromMe(), tt.wantFromMe)
			}
			if got.GetID() != "M1" || got.GetRemoteJID() != tt.chat.String() {
				t.Errorf("key = %+v, want id M1 and chat %s", got, tt.chat)
			}
		})
	}
}

func TestHandleMessage_SavesTheIncomingMessagesKey(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice()
	var sink connectortest.Sink
	c := connectedToWithMedia(t, dev, &sink)
	media := c.mediaFor()

	e := &events.Message{Info: liveInfo(), Message: &waE2E.Message{Conversation: strPtr("hi")}}
	c.handleMessage(t.Context(), &sink, dev, media, e)

	key, found, err := media.messageKeyFor(t.Context(), remoteID(liveInfo().Chat), "M1")
	if err != nil || !found {
		t.Fatalf("messageKeyFor = found=%v err=%v, want the live message's key saved", found, err)
	}
	if key.fromMe || key.senderID != remoteID(liveInfo().Sender) {
		t.Errorf("key = %+v, want Nadia's sender id and fromMe false", key)
	}
}

func TestHandleMessage_SavesAFromMeMessagesKeyWithNoSender(t *testing.T) {
	t.Parallel()

	dev := newFakeDevice()
	var sink connectortest.Sink
	c := connectedToWithMedia(t, dev, &sink)
	media := c.mediaFor()

	info := liveInfo()
	info.IsFromMe = true
	e := &events.Message{Info: info, Message: &waE2E.Message{Conversation: strPtr("sent from my phone")}}
	c.handleMessage(t.Context(), &sink, dev, media, e)

	key, found, err := media.messageKeyFor(t.Context(), remoteID(info.Chat), "M1")
	if err != nil || !found || !key.fromMe || key.senderID != "" {
		t.Errorf("key = %+v found=%v err=%v, want fromMe true with no sender", key, found, err)
	}
}

func TestHandleHistorySync_SavesEachMessagesKey(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa"}, t.TempDir())
	dev := newFakeDevice()
	media := newTestMediaStore(t)
	var sink connectortest.Sink

	e := &events.HistorySync{Data: &waHistorySync.HistorySync{
		Conversations: []*waHistorySync.Conversation{{
			ID:       strPtr("15551234567@s.whatsapp.net"),
			Messages: []*waHistorySync.HistorySyncMsg{historyMsg("H1", "hi", false)},
		}},
	}}
	c.handleHistorySync(t.Context(), &sink, dev, media, e)

	key, found, err := media.messageKeyFor(t.Context(), "15551234567@s.whatsapp.net", "H1")
	if err != nil || !found || key.fromMe {
		t.Errorf("key = %+v found=%v err=%v, want a synced message's key saved", key, found, err)
	}
}
