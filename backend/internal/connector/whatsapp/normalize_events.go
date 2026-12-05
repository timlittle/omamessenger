package whatsapp

import (
	"context"
	"slices"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// isReaction reports whether msg is a reaction to another message
// rather than content of its own.
func isReaction(msg *waE2E.Message) bool {
	return msg.GetReactionMessage() != nil
}

// reaction reads which message msg reacts to and which emoji, or ""
// when it clears a previous reaction. WhatsApp reports one person's
// reaction at a time, not a conversation's full tally, so the connector
// folds this single change into that message's reaction list itself.
func reaction(msg *waE2E.Message) (messageRemoteID, emoji string) {
	r := msg.GetReactionMessage()
	return r.GetKey().GetID(), r.GetText()
}

// isRevoke reports whether msg deletes another message rather than
// being content of its own. ProtocolMessage_REVOKE is zero, the enum's
// default value, so a message with no protocol message at all must be
// ruled out explicitly, or every plain message would look like one.
func isRevoke(msg *waE2E.Message) bool {
	pm := msg.GetProtocolMessage()
	return pm != nil && pm.GetType() == waE2E.ProtocolMessage_REVOKE
}

// revoke reads which message a revoke protocol message deletes.
func revoke(msg *waE2E.Message) (messageRemoteID string) {
	return msg.GetProtocolMessage().GetKey().GetID()
}

// isEdit reports whether msg replaces the content of another message
// rather than being content of its own.
func isEdit(msg *waE2E.Message) bool {
	pm := msg.GetProtocolMessage()
	return pm != nil && pm.GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT
}

// isEphemeralSetting reports whether msg announces a chat's
// disappearing-message timer changing, rather than being content of
// its own.
func isEphemeralSetting(msg *waE2E.Message) bool {
	pm := msg.GetProtocolMessage()
	return pm != nil && pm.GetType() == waE2E.ProtocolMessage_EPHEMERAL_SETTING
}

// hdDualUploadAssociations are the MessageAssociation kinds marking an
// AssociatedChildMessage as the extra high-definition copy WhatsApp's
// own apps upload alongside a photo or video's normal-quality message,
// rather than an album child's own content (see isHDDualUploadChild).
var hdDualUploadAssociations = map[waE2E.MessageAssociation_AssociationType]bool{
	waE2E.MessageAssociation_HD_IMAGE_DUAL_UPLOAD: true,
	waE2E.MessageAssociation_HD_VIDEO_DUAL_UPLOAD: true,
}

// isHDDualUploadChild reports whether msg is the extra HD copy of a
// photo or video already shown through its own SD message, rather than
// an album child's content, which also arrives wrapped in
// AssociatedChildMessage but without this association. WhatsApp's own
// apps never show this copy as a second message, so this connector
// drops it the same way (see live.go's handleMessage and historyMessage).
func isHDDualUploadChild(msg *waE2E.Message) bool {
	if msg.GetAssociatedChildMessage() == nil {
		return false
	}

	return hdDualUploadAssociations[msg.GetMessageContextInfo().GetMessageAssociation().GetAssociationType()]
}

// edit turns a message-edit protocol message into the message it
// replaces, with its new text, media and reply: WhatsApp resends the
// whole message rather than a diff, so Sink.Edited's "replace
// unconditionally" contract fits exactly.
func edit(ctx context.Context, dev device, info types.MessageInfo, msg *waE2E.Message, placeholderLog *rateGate) domain.Message {
	pm := msg.GetProtocolMessage()
	out := message(ctx, dev, info, pm.GetEditedMessage(), placeholderLog)
	out.RemoteID, out.Edited = pm.GetKey().GetID(), true

	return out
}

// housekeepingProtocolTypes are the ProtocolMessage kinds this
// connector knows for certain carry nothing a person wrote: ephemeral
// setting changes, app-state and session key exchange, backfill
// bookkeeping and the account's own LID migration sync. WhatsApp keeps
// adding new ProtocolMessage types (see the proto's own growing Type
// enum); a type not listed here is treated as unknown rather than
// assumed safe to drop, so a future kind that does carry something
// worth showing falls through to the generic placeholder (see
// messageText) instead of silently vanishing, the same as any other
// content this connector does not recognise yet.
var housekeepingProtocolTypes = map[waE2E.ProtocolMessage_Type]bool{
	waE2E.ProtocolMessage_EPHEMERAL_SETTING:                            true,
	waE2E.ProtocolMessage_EPHEMERAL_SYNC_RESPONSE:                      true,
	waE2E.ProtocolMessage_HISTORY_SYNC_NOTIFICATION:                    true,
	waE2E.ProtocolMessage_APP_STATE_SYNC_KEY_SHARE:                     true,
	waE2E.ProtocolMessage_APP_STATE_SYNC_KEY_REQUEST:                   true,
	waE2E.ProtocolMessage_MSG_FANOUT_BACKFILL_REQUEST:                  true,
	waE2E.ProtocolMessage_INITIAL_SECURITY_NOTIFICATION_SETTING_SYNC:   true,
	waE2E.ProtocolMessage_APP_STATE_FATAL_EXCEPTION_NOTIFICATION:       true,
	waE2E.ProtocolMessage_SHARE_PHONE_NUMBER:                           true,
	waE2E.ProtocolMessage_PEER_DATA_OPERATION_REQUEST_MESSAGE:          true,
	waE2E.ProtocolMessage_PEER_DATA_OPERATION_REQUEST_RESPONSE_MESSAGE: true,
	waE2E.ProtocolMessage_LID_MIGRATION_MAPPING_SYNC:                   true,
}

// keyDistributionOnlyFields are the waE2E.Message top-level fields
// that carry nothing but encryption and delivery housekeeping: a
// group session's key distribution, in either of its two forms, and
// the message context info WhatsApp attaches for bot replies and
// multi-device delivery. Unlike the other housekeeping kinds
// isContentless already recognises below, WhatsApp routinely sends
// these alongside real content too (it often attaches a sender-key
// distribution to a group's first message in a new session), so
// isKeyDistributionOnly checks that these are the *only* fields msg
// populated before treating it as contentless, rather than matching on
// their presence alone the way the switch below does for a call, a
// pinned message and the rest.
var keyDistributionOnlyFields = map[string]bool{
	"senderKeyDistributionMessage":               true,
	"fastRatchetKeySenderKeyDistributionMessage": true,
	"messageContextInfo":                         true,
}

// isKeyDistributionOnly reports whether msg's only populated top-level
// fields are session key distribution and delivery housekeeping (see
// keyDistributionOnlyFields), with nothing a person wrote alongside
// them. A field this connector does not recognise at all, populated
// alongside one of these, is left for messageText's own placeholder
// fallback rather than assumed contentless: a kind this connector has
// not been taught to show real text for yet must still be found, not
// silently dropped.
func isKeyDistributionOnly(msg *waE2E.Message) bool {
	populated := false
	onlyHousekeeping := true

	msg.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		populated = true
		if !keyDistributionOnlyFields[string(fd.Name())] {
			onlyHousekeeping = false
		}

		return true
	})

	return populated && onlyHousekeeping
}

// isContentless reports whether msg is one of WhatsApp's own protocol
// or system notices rather than something a person sent: a known
// housekeeping ProtocolMessage kind other than a revoke or an edit
// (handled separately; see isRevoke, isEdit and
// housekeepingProtocolTypes), a message that carries only session key
// distribution and delivery housekeeping (see isKeyDistributionOnly), a
// message pinned or kept in a chat, a voice or video call's log entry,
// an album's own header (its photos and videos arrive as their own
// messages, each wrapped in an associatedChildMessage that unwrap
// peels away; see normalize_message.go), or one of the other
// housekeeping kinds WhatsApp's wire format carries alongside a
// session (a history-sync bundle or notice, a secret or key-share
// payload), none of which carry anything a person actually said. A
// poll vote is handled separately too (see handlePollVote in vote.go),
// never replayed from a bulk sync the same way a reaction is not.
func isContentless(msg *waE2E.Message) bool {
	if pm := msg.GetProtocolMessage(); pm != nil {
		return !isRevoke(msg) && !isEdit(msg) && housekeepingProtocolTypes[pm.GetType()]
	}

	if isKeyDistributionOnly(msg) {
		return true
	}

	switch {
	case msg.GetPollUpdateMessage() != nil,
		msg.GetPinInChatMessage() != nil,
		msg.GetKeepInChatMessage() != nil,
		msg.GetCall() != nil,
		msg.GetCallLogMesssage() != nil,
		msg.GetBcallMessage() != nil,
		msg.GetAlbumMessage() != nil,
		msg.GetMessageHistoryBundle() != nil,
		msg.GetMessageHistoryNotice() != nil,
		msg.GetPlaceholderMessage() != nil,
		msg.GetSecretEncryptedMessage() != nil,
		msg.GetGroupRootKeyShare() != nil,
		msg.GetRootSecretDistributeMessage() != nil:
		return true
	default:
		return false
	}
}

// receiptStatus maps a WhatsApp receipt type to a domain delivery
// status, or "" for a receipt kind the UI has no status for, such as a
// retry request or a view-once "played" notice.
func receiptStatus(t types.ReceiptType) string {
	switch t {
	case types.ReceiptTypeDelivered, types.ReceiptTypeSender:
		return domain.StatusDelivered
	case types.ReceiptTypeRead, types.ReceiptTypeReadSelf:
		return domain.StatusRead
	default:
		return ""
	}
}

// reactionTally turns one message's reactions, one per person who picked
// one, into the chips the UI shows: grouped by emoji, with how many
// people picked each one and whether selfKey is among them. WhatsApp
// reports one person's reaction change at a time, never a conversation's
// full tally, so the connector keeps bySender itself, keyed by who
// reacted, and recomputes this list on every change.
func reactionTally(bySender map[string]string, selfKey string) []domain.Reaction {
	counts := make(map[string]int, len(bySender))
	mine := make(map[string]bool, len(bySender))
	for sender, emoji := range bySender {
		counts[emoji]++
		if sender == selfKey {
			mine[emoji] = true
		}
	}

	emojis := make([]string, 0, len(counts))
	for emoji := range counts {
		emojis = append(emojis, emoji)
	}
	slices.Sort(emojis)

	reactions := make([]domain.Reaction, len(emojis))
	for i, emoji := range emojis {
		reactions[i] = domain.Reaction{Emoji: emoji, Count: counts[emoji], Mine: mine[emoji]}
	}

	return reactions
}

// typingActive reports whether a chat presence update means someone
// started typing, as opposed to pausing.
func typingActive(state types.ChatPresence) bool {
	return state == types.ChatPresenceComposing
}
