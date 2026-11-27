package whatsapp

// diagnostics.go logs privacy-safe lines to stderr for the three things
// that can make a message silently never appear: content this
// connector deliberately drops and why, a message whatsmeow received
// but could not decrypt, and a message content kind this connector
// does not recognise yet. Every line here carries only a reason, a
// count or a proto field name, never a JID, a name or message text;
// tools/nologcontent enforces that mechanically for the domain types it
// knows about, and this file never passes one of those to log.Printf in
// the first place. No command-line flag gates this: the helper has no
// log-level setting to check, so these go to the same stderr every
// other diagnostic in this helper already uses (see docs/decisions.md).

import (
	"errors"
	"log"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// reasonContentless is logDropped's reason for a message that is one of
// WhatsApp's own protocol or system notices (see isContentless).
const reasonContentless = "contentless"

// reasonForgedEdit is logDropped's reason for an edit whose sender is
// neither the message's original sender nor this account's own other
// device (see authorizedActor).
const reasonForgedEdit = "forged edit"

// reasonForgedRevoke is logDropped's reason for a revoke whose sender
// fails the same authorizedActor check as reasonForgedEdit.
const reasonForgedRevoke = "forged revoke"

// reasonReusedMessageID is logDropped's reason for a message whose id
// already names a different sender's message in message_keys, since a
// sender picks its own stanza id and must never take over another
// sender's id (see keys.go's putMessageKey).
const reasonReusedMessageID = "message id reused by a different sender"

// reasonHDDualUpload is logDropped's reason for a photo or video's
// extra HD copy, kept only as the SD message already shown (see
// isHDDualUploadChild).
const reasonHDDualUpload = "hd dual upload"

// reasonGroupEphemeralSetting is logDropped's reason for an
// EPHEMERAL_SETTING protocol message carrying a group chat: a real
// client never sends one for a group, whose own timer changes come
// through events.GroupInfo instead (see handleEphemeralSetting).
const reasonGroupEphemeralSetting = "ephemeral setting for a group"

// logDropped reports a message this connector deliberately did not
// store, and why, so a report of "messages missing" can be checked
// against what was dropped on purpose.
func logDropped(reason string) {
	log.Printf("whatsapp: dropped message (reason=%s)", reason)
}

// logSystemChatDropped reports a message in WhatsApp's own "0" system
// chat (see titleFallback) that was not stored, and why: that chat's
// only content is WhatsApp's own announcements and security notices,
// so a report that they never appear is worth telling apart from an
// everyday dropped message, without ever naming the chat by its JID,
// which this line has no need for since there is only the one.
func logSystemChatDropped(reason, fields string) {
	log.Printf("whatsapp: system chat message dropped (reason=%s, fields=%s)", reason, fields)
}

// logContentlessDrop reports a message that carried nothing a person
// sent (see isContentless): as logSystemChatDropped when chat is
// WhatsApp's own "0" system account, so its announcements and
// security notices missing from the conversation list is never
// confused with an everyday contentless drop, or as an ordinary
// logDropped otherwise.
func logContentlessDrop(chat types.JID, content *waE2E.Message) {
	if chat == types.PSAJID {
		logSystemChatDropped(reasonContentless, fieldPaths(content))
		return
	}

	logDropped(reasonContentless)
}

// logUndecryptable reports a message whatsmeow received but could not
// decrypt (see live.go's handleUndecryptable). mode is logged by its
// safe category (see decryptFailCategory), never verbatim: the raw
// attribute has no length limit of its own.
func logUndecryptable(unavailable bool, mode events.DecryptFailMode) {
	log.Printf("whatsapp: undecryptable message (unavailable=%v, mode=%s)", unavailable, decryptFailCategory(mode))
}

// decryptFailCategory is logUndecryptable's safe category for mode:
// "show" or "hide" for whatsmeow's own two values, "other" otherwise.
func decryptFailCategory(mode events.DecryptFailMode) string {
	switch mode {
	case events.DecryptFailShow:
		return "show"
	case events.DecryptFailHide:
		return "hide"
	default:
		return "other"
	}
}

// logUnknownKind reports a message content kind this connector does
// not recognise yet, by its proto field name alone.
func logUnknownKind(field string) {
	log.Printf("whatsapp: unknown message kind (field=%s)", field)
}

// logOrganizeReadFailed reports that reading a chat's pinned and
// archived state back out of whatsmeow's own chat settings store
// failed (see device.chatSettings), so a pin or archive change went
// unreported this one time rather than being guessed at; a later sync
// or live echo gets another chance to report it correctly. The error
// itself is never logged: whatsmeow's own store errors are not
// guaranteed free of a JID or similar detail.
func logOrganizeReadFailed(_ error) {
	log.Print("whatsapp: chat settings read failed")
}

// logPollVoteDecryptFailed reports a poll vote whatsmeow could not
// decrypt, most often one that arrived before this connector ever saw
// the poll it votes in, so its secret was never saved.
func logPollVoteDecryptFailed() {
	log.Print("whatsapp: poll vote decrypt failed")
}

// logBusinessLookupFailed reports that a batched verified-business-name
// request failed or timed out, so size chats went unanswered this run
// rather than being guessed at (see businesslookup.go). The error
// itself is never logged: it may carry a JID or similar detail.
func logBusinessLookupFailed(size int) {
	log.Printf("whatsapp: verified business name lookup failed (batch=%d)", size)
}

// expiredDownloadErrs are the whatsmeow download errors WhatsApp's CDN
// returns once a message's media link has aged out: the case retry.go
// asks the primary phone to fix by re-uploading, rather than one this
// connector can do anything else about on its own. 403 joins 404 and
// 410 here because WhatsApp answers a stale link with any of the
// three depending on the server that happens to field the request, and
// mautrix-whatsapp's own media-retry trigger treats them identically.
var expiredDownloadErrs = []error{
	whatsmeow.ErrMediaDownloadFailedWith403,
	whatsmeow.ErrMediaDownloadFailedWith404,
	whatsmeow.ErrMediaDownloadFailedWith410,
}

// isExpiredDownload reports whether err is one of expiredDownloadErrs.
func isExpiredDownload(err error) bool {
	for _, want := range expiredDownloadErrs {
		if errors.Is(err, want) {
			return true
		}
	}

	return false
}

// downloadFailureClass is the safe category logDownloadFailed reports
// for one failed download attempt: "decrypt" for a hash or HMAC
// mismatch, "expired" for the 403, 404 or 410 that sends retry.go to
// the primary phone, "http" for any other status WhatsApp's server
// answered with, and "network" for a failure that never reached it at
// all.
func downloadFailureClass(err error) string {
	switch {
	case isDecryptFailure(err):
		return "decrypt"
	case isExpiredDownload(err):
		return "expired"
	case isHTTPDownloadFailure(err):
		return "http"
	default:
		return "network"
	}
}

// isHTTPDownloadFailure reports whether err is any status WhatsApp's
// media server answered a download with, expired or not: isExpiredDownload
// already claims the handful retry.go knows how to recover from.
func isHTTPDownloadFailure(err error) bool {
	var httpErr whatsmeow.DownloadHTTPError

	return errors.As(err, &httpErr)
}

// downloadFailureStatus is the numeric HTTP status err carried, safe to
// log since it names nothing about the message or account, and whether
// err carried one at all: a decrypt mismatch or a plain network error
// has none.
func downloadFailureStatus(err error) (int, bool) {
	var httpErr whatsmeow.DownloadHTTPError
	if !errors.As(err, &httpErr) {
		return 0, false
	}

	return httpErr.StatusCode, true
}

// logDownloadFailed reports a failed media download attempt by its
// safe class (see downloadFailureClass) and, when it carried one, the
// numeric HTTP status (see downloadFailureStatus); never the path, JID
// or key the attempt carried.
func logDownloadFailed(err error) {
	class := downloadFailureClass(err)

	if status, ok := downloadFailureStatus(err); ok {
		log.Printf("whatsapp: media download failed (class=%s status=%d)", class, status)
		return
	}

	log.Printf("whatsapp: media download failed (class=%s)", class)
}

// logStaleDigestAccepted reports that a downloaded file did not match
// the plaintext hash its message declared, but was used anyway because
// the media-key HMAC already authenticated it (see recoverStaleDigest
// in fetch.go), so a report of a voice note or photo that looks wrong
// can be checked against how often this happens.
func logStaleDigestAccepted() {
	log.Printf("whatsapp: media download accepted a stale plaintext hash")
}

// logPhoneResend reports a message the primary phone resent after
// AutomaticMessageRerequestFromPhone asked it to (see device.go and
// live.go's handleContent), replacing a placeholder first reported as
// undecryptable, so a report of "messages missing" can confirm the
// phone actually answered the request.
func logPhoneResend() {
	log.Printf("whatsapp: phone resent an undecryptable message")
}

// recognizedContentFields are the waE2E.Message fields this connector
// already turns into a real message (see messageText and its helpers
// in normalize_message.go), handles as its own event (a reaction, an
// edit or a revoke; see normalize_events.go), drops as contentless
// housekeeping on its own (see isContentless), or that unwrap already
// peels away before a connector ever has to recognise them, plus the
// handful of companion fields WhatsApp sends alongside real content (a
// session's key distribution, or MessageContextInfo's bot and device
// metadata; see isKeyDistributionOnly for when those are dropped
// instead). Anything else reaching mediaPlaceholder's generic
// "[Message]" is content this connector has never been taught to show.
var recognizedContentFields = map[string]bool{
	"conversation": true, "extendedTextMessage": true, "imageMessage": true,
	"videoMessage": true, "ptvMessage": true, "audioMessage": true, "documentMessage": true,
	"stickerMessage": true, "contactMessage": true, "contactsArrayMessage": true,
	"locationMessage": true, "liveLocationMessage": true,
	"groupInviteMessage": true, "stickerPackMessage": true,
	"interactiveMessage": true, "buttonsMessage": true, "buttonsResponseMessage": true,
	"interactiveResponseMessage": true,
	"templateMessage":            true, "templateButtonReplyMessage": true,
	"listMessage": true, "listResponseMessage": true, "orderMessage": true,
	"productMessage": true, "highlyStructuredMessage": true,
	"albumMessage": true, "associatedChildMessage": true,
	"pollCreationMessage": true, "pollCreationMessageV2": true, "pollCreationMessageV3": true,
	"pollCreationMessageV4": true, "pollCreationMessageV5": true, "pollCreationMessageV6": true,
	"reactionMessage": true, "protocolMessage": true, "pollUpdateMessage": true,
	"pinInChatMessage": true, "keepInChatMessage": true,
	"ephemeralMessage": true, "viewOnceMessage": true, "viewOnceMessageV2": true,
	"viewOnceMessageV2Extension": true, "deviceSentMessage": true,
	"botInvokeMessage": true, "documentWithCaptionMessage": true, "lottieStickerMessage": true,
	"senderKeyDistributionMessage":               true,
	"fastRatchetKeySenderKeyDistributionMessage": true,
	"messageContextInfo":                         true,
	"call":                                       true, "callLogMesssage": true, "bcallMessage": true,
	"messageHistoryBundle": true, "messageHistoryNotice": true,
	"placeholderMessage": true, "secretEncryptedMessage": true,
	"groupRootKeyShare": true, "rootSecretDistributeMessage": true,
}

// fieldPathDepth bounds how many levels populatedFieldPaths descends
// into a message's own nested fields, so logPlaceholderMessage's line
// can never grow unbounded chasing a deeply nested proto.
const fieldPathDepth = 3

// logPlaceholderMessage reports that a message still fell back to the
// generic "[Message]" placeholder (see messageText), and which proto
// fields it populated, by name alone, up to fieldPathDepth deep, so a
// business message kind this connector has not been taught to show
// real text for yet can be found and fixed. fields never carries a
// field's own value, only that something at that path is set.
func logPlaceholderMessage(fields string) {
	log.Printf("whatsapp: placeholder message (fields=%s)", fields)
}

// fieldPaths is the comma-separated, depth-bounded field-name paths
// msg populated, for logPlaceholderMessage and logContentlessDrop.
func fieldPaths(msg *waE2E.Message) string {
	return strings.Join(populatedFieldPaths(msg.ProtoReflect(), fieldPathDepth), ",")
}

// populatedFieldPaths lists the dotted field-name paths msg populated,
// each read through reflection alone and never a field's own value: a
// nested message field is expanded into "<field>.<nested field>" up to
// depth levels deep, so a diagnostic can tell, say, an interactive
// message's unrecognised card shape apart from its header alone,
// while a list, map or a nested field with nothing populated inside
// it is reported by its own field name only.
func populatedFieldPaths(msg protoreflect.Message, depth int) []string {
	if depth <= 0 {
		return nil
	}

	var paths []string
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		name := string(fd.Name())
		if fd.Kind() == protoreflect.MessageKind && !fd.IsList() && !fd.IsMap() {
			if nested := populatedFieldPaths(v.Message(), depth-1); len(nested) > 0 {
				for _, n := range nested {
					paths = append(paths, name+"."+n)
				}

				return true
			}
		}
		paths = append(paths, name)

		return true
	})

	return paths
}

// unknownContentKind reports the proto field name of the first content
// msg carries that this connector does not recognise (see
// recognizedContentFields), or false when every field WhatsApp
// populated is already one this connector handles. It reads only field
// names through reflection, never a field's value, so this stays safe
// to log.
func unknownContentKind(msg *waE2E.Message) (string, bool) {
	var unknown string
	msg.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		if name := string(fd.Name()); unknown == "" && !recognizedContentFields[name] {
			unknown = name
		}

		return true
	})

	return unknown, unknown != ""
}
