package whatsapp

// normalize_reply.go resolves an incoming message's quote to a local
// reply reference, scoped to the chat it actually belongs to.

import (
	"context"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// replyTo reports the message ctx quotes, from its stanza id, or nil
// when it quotes nothing. The store fills in the quote's sender and
// excerpt from its own copy of that message, if it has one, looked up
// within chat. A stanza id is only unique within the chat it was sent
// to, and WhatsApp's own "reply privately" feature lets someone quote
// a message from a different chat, naming it in ctx's RemoteJID: such
// a quote is left unresolved, rather than risk looking its id up
// against chat's own history and showing whichever unrelated message
// happens to share it. The reply also names the quoted author WhatsApp
// reports, so the store only fills it in from that author's message.
func replyTo(ctx context.Context, dev device, info *waE2E.ContextInfo, chat types.JID) *domain.Reply {
	id := info.GetStanzaID()
	if id == "" {
		return nil
	}

	if remote := info.GetRemoteJID(); remote != "" {
		quotedChat, err := types.ParseJID(remote)
		if err != nil || remoteID(quotedChat) != remoteID(chat) {
			return nil
		}
	}

	return &domain.Reply{RemoteID: id, SenderID: quotedAuthor(ctx, dev, info.GetParticipant())}
}

// quotedAuthor is the sender id a stored message by participant carries:
// "self" for the user's own, or "" when WhatsApp names no valid author.
func quotedAuthor(ctx context.Context, dev device, participant string) string {
	jid, err := types.ParseJID(participant)
	if participant == "" || err != nil {
		return ""
	}
	if dev.isSelfChat(ctx, jid) {
		return "self"
	}

	return remoteID(jid)
}
