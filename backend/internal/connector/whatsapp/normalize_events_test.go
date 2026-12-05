package whatsapp

import (
	"reflect"
	"testing"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestIsContentless_RecognisesHousekeepingKinds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		msg  *waE2E.Message
		want bool
	}{
		{"plain text", &waE2E.Message{Conversation: strPtr("hi")}, false},
		{"poll vote", &waE2E.Message{PollUpdateMessage: &waE2E.PollUpdateMessage{}}, true},
		{"pin in chat", &waE2E.Message{PinInChatMessage: &waE2E.PinInChatMessage{}}, true},
		{"keep in chat", &waE2E.Message{KeepInChatMessage: &waE2E.KeepInChatMessage{}}, true},
		{"call", &waE2E.Message{Call: &waE2E.Call{}}, true},
		{"call log", &waE2E.Message{CallLogMesssage: &waE2E.CallLogMessage{}}, true},
		{"group voice/video call", &waE2E.Message{BcallMessage: &waE2E.BCallMessage{}}, true},
		{"history sync bundle", &waE2E.Message{MessageHistoryBundle: &waE2E.MessageHistoryBundle{}}, true},
		{"history sync notice", &waE2E.Message{MessageHistoryNotice: &waE2E.MessageHistoryNotice{}}, true},
		{"placeholder", &waE2E.Message{PlaceholderMessage: &waE2E.PlaceholderMessage{}}, true},
		{"secret encrypted", &waE2E.Message{SecretEncryptedMessage: &waE2E.SecretEncryptedMessage{}}, true},
		{"group root key share", &waE2E.Message{GroupRootKeyShare: &waE2E.GroupRootKeyShare{}}, true},
		{"root secret distribute", &waE2E.Message{RootSecretDistributeMessage: &waE2E.RootSecretDistributeMessage{}}, true},
		{"album header", &waE2E.Message{AlbumMessage: &waE2E.AlbumMessage{}}, true},
		{"a real revoke stays its own kind", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum()}}, false},
		{"ephemeral setting change", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum()}}, true},
		{"app state sync key share", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_APP_STATE_SYNC_KEY_SHARE.Enum()}}, true},
		// A protocol message type this connector has not enumerated as
		// known housekeeping is not assumed content-free: WhatsApp keeps
		// adding new ones (see the proto's own Type enum), and treating
		// every unrecognised one as safe to drop risks silently losing a
		// future kind that does carry something worth showing. It falls
		// through to the generic placeholder instead (see messageText),
		// the same as any other content this connector does not
		// recognise yet.
		{"an unrecognised protocol message type", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REQUEST_WELCOME_MESSAGE.Enum()}}, false},
		// A sender-key distribution and the message context info
		// WhatsApp attaches for bot replies and multi-device delivery
		// are pure encryption and delivery housekeeping: WhatsApp
		// sends one ahead of a group's first message in a new
		// session, with nothing else set, so that message must be
		// dropped like any other contentless kind rather than shown
		// as the generic placeholder (see messageText).
		{"sender key distribution only", &waE2E.Message{SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: strPtr("g1")}}, true},
		{"message context info only", &waE2E.Message{MessageContextInfo: &waE2E.MessageContextInfo{DeviceListMetadataVersion: int32Ptr(2)}}, true},
		{
			"sender key distribution and message context info together",
			&waE2E.Message{
				SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: strPtr("g1")},
				MessageContextInfo:           &waE2E.MessageContextInfo{DeviceListMetadataVersion: int32Ptr(2)},
			},
			true,
		},
		// WhatsApp often attaches a sender-key distribution to a
		// group's first real message in a new session; that real
		// content must still show normally, not be dropped with it.
		{
			"sender key distribution alongside real text is still shown",
			&waE2E.Message{
				SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: strPtr("g1")},
				Conversation:                 strPtr("hi"),
			},
			false,
		},
		// A future message kind this connector does not recognise yet
		// must still fall through to the generic placeholder (see
		// messageText) instead of being silently dropped alongside the
		// housekeeping fields it happens to arrive with.
		{
			"sender key distribution alongside an unrecognised future field falls through to the placeholder",
			&waE2E.Message{
				SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: strPtr("g1")},
				EventMessage:                 &waE2E.EventMessage{},
			},
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := isContentless(tt.msg); got != tt.want {
				t.Errorf("isContentless(%s) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestIsHDDualUploadChild_TellsAnHDCopyApartFromAnAlbumChild(t *testing.T) {
	t.Parallel()

	imageChild := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}
	tests := []struct {
		name string
		msg  *waE2E.Message
		want bool
	}{
		{"plain text", &waE2E.Message{Conversation: strPtr("hi")}, false},
		{
			"album child carries no association",
			&waE2E.Message{AssociatedChildMessage: &waE2E.FutureProofMessage{Message: imageChild}},
			false,
		},
		{
			"HD image child",
			&waE2E.Message{
				AssociatedChildMessage: &waE2E.FutureProofMessage{Message: imageChild},
				MessageContextInfo: &waE2E.MessageContextInfo{
					MessageAssociation: &waE2E.MessageAssociation{AssociationType: waE2E.MessageAssociation_HD_IMAGE_DUAL_UPLOAD.Enum()},
				},
			},
			true,
		},
		{
			"HD video child",
			&waE2E.Message{
				AssociatedChildMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{VideoMessage: &waE2E.VideoMessage{}}},
				MessageContextInfo: &waE2E.MessageContextInfo{
					MessageAssociation: &waE2E.MessageAssociation{AssociationType: waE2E.MessageAssociation_HD_VIDEO_DUAL_UPLOAD.Enum()},
				},
			},
			true,
		},
		{
			"an unrelated association on a child carries no HD copy",
			&waE2E.Message{
				AssociatedChildMessage: &waE2E.FutureProofMessage{Message: imageChild},
				MessageContextInfo: &waE2E.MessageContextInfo{
					MessageAssociation: &waE2E.MessageAssociation{AssociationType: waE2E.MessageAssociation_MEDIA_ALBUM.Enum()},
				},
			},
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := isHDDualUploadChild(tt.msg); got != tt.want {
				t.Errorf("isHDDualUploadChild(%s) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestIsReaction_AndReaction_ReadTheTargetAndEmoji(t *testing.T) {
	t.Parallel()

	msg := &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{
		Key: &waCommon.MessageKey{ID: strPtr("M1")}, Text: strPtr("👍"),
	}}

	if !isReaction(msg) {
		t.Fatal("isReaction(a reaction) = false, want true")
	}

	id, emoji := reaction(msg)
	if id != "M1" || emoji != "👍" {
		t.Errorf("reaction = %q, %q; want M1, 👍", id, emoji)
	}

	if isReaction(&waE2E.Message{Conversation: strPtr("hi")}) {
		t.Error("isReaction(plain text) = true, want false")
	}
}

func TestReaction_EmptyTextClearsIt(t *testing.T) {
	t.Parallel()

	msg := &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Key: &waCommon.MessageKey{ID: strPtr("M1")}}}
	if _, emoji := reaction(msg); emoji != "" {
		t.Errorf("reaction emoji = %q, want empty for a cleared reaction", emoji)
	}
}

func TestIsRevoke_AndRevoke_ReadTheDeletedMessage(t *testing.T) {
	t.Parallel()

	msg := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_REVOKE.Enum(), Key: &waCommon.MessageKey{ID: strPtr("M2")},
	}}

	if !isRevoke(msg) {
		t.Fatal("isRevoke(a revoke) = false, want true")
	}

	if got := revoke(msg); got != "M2" {
		t.Errorf("revoke = %q, want M2", got)
	}

	if isRevoke(&waE2E.Message{Conversation: strPtr("hi")}) {
		t.Error("isRevoke(plain text) = true, want false")
	}
}

func TestIsEdit_AndEdit_ReplaceTheOriginalMessage(t *testing.T) {
	t.Parallel()

	msg := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
		Key:           &waCommon.MessageKey{ID: strPtr("M3")},
		EditedMessage: &waE2E.Message{Conversation: strPtr("corrected")},
	}}

	if !isEdit(msg) {
		t.Fatal("isEdit(an edit) = false, want true")
	}

	got := edit(t.Context(), newFakeDevice(), testInfo(), msg, nil)
	want := domain.Message{
		RemoteID: "M3", SenderID: "15551234567@s.whatsapp.net", SenderName: "Nadia Rahman",
		Text: "corrected", Status: domain.StatusReceived, Created: 1_800_000_000_000, Edited: true,
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("edit = %+v\nwant  %+v", got, want)
	}

	if isEdit(&waE2E.Message{Conversation: strPtr("hi")}) {
		t.Error("isEdit(plain text) = true, want false")
	}
}

func TestReceiptStatus_MapsKnownTypesAndIgnoresTheRest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		receiptType types.ReceiptType
		want        string
	}{
		{types.ReceiptTypeDelivered, domain.StatusDelivered},
		{types.ReceiptTypeSender, domain.StatusDelivered},
		{types.ReceiptTypeRead, domain.StatusRead},
		{types.ReceiptTypeReadSelf, domain.StatusRead},
		{types.ReceiptTypeRetry, ""},
		{types.ReceiptTypePlayed, ""},
	}

	for _, tt := range tests {
		if got := receiptStatus(tt.receiptType); got != tt.want {
			t.Errorf("receiptStatus(%v) = %q, want %q", tt.receiptType, got, tt.want)
		}
	}
}

func TestReactionTally_GroupsCountsAndFindsOurOwn(t *testing.T) {
	t.Parallel()

	tally := reactionTally(map[string]string{
		"a@s.whatsapp.net": "👍",
		"b@s.whatsapp.net": "👍",
		"self":             "❤️",
	}, "self")

	want := []domain.Reaction{
		{Emoji: "❤️", Count: 1, Mine: true},
		{Emoji: "👍", Count: 2, Mine: false},
	}
	if !reflect.DeepEqual(tally, want) {
		t.Errorf("reactionTally = %+v, want %+v", tally, want)
	}
}

func TestReactionTally_EmptyWhenNobodyReacted(t *testing.T) {
	t.Parallel()

	if got := reactionTally(map[string]string{}, "self"); len(got) != 0 {
		t.Errorf("reactionTally(none) = %+v, want empty", got)
	}
}

func TestTypingActive_ComposingIsActivePausedIsNot(t *testing.T) {
	t.Parallel()

	if !typingActive(types.ChatPresenceComposing) {
		t.Error("typingActive(composing) = false, want true")
	}

	if typingActive(types.ChatPresencePaused) {
		t.Error("typingActive(paused) = true, want false")
	}
}

// FuzzReactionRevokeEdit checks that the reaction, revoke and edit
// readers never panic on a message decoded from arbitrary bytes,
// whatever protocol message type or key it claims to have.
func FuzzReactionRevokeEdit(f *testing.F) {
	seed, _ := proto.Marshal(&waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), Key: &waCommon.MessageKey{ID: strPtr("M")},
		EditedMessage: &waE2E.Message{Conversation: strPtr("x")},
	}})
	f.Add(seed)
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		var msg waE2E.Message
		if err := proto.Unmarshal(data, &msg); err != nil {
			return
		}

		if isReaction(&msg) {
			reaction(&msg)
		}

		if isRevoke(&msg) {
			revoke(&msg)
		}

		if isEdit(&msg) {
			edit(t.Context(), newFakeDevice(), testInfo(), &msg, nil)
		}
	})
}
