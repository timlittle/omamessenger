package whatsapp

// normalize_reply.go resolves an incoming message's quote to a local
// reply reference, scoped to the chat it actually belongs to.

import (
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
// happens to share it.
func replyTo(ctx *waE2E.ContextInfo, chat types.JID) *domain.Reply {
	id := ctx.GetStanzaID()
	if id == "" {
		return nil
	}

	if remote := ctx.GetRemoteJID(); remote != "" {
		quotedChat, err := types.ParseJID(remote)
		if err != nil || remoteID(quotedChat) != remoteID(chat) {
			return nil
		}
	}

	return &domain.Reply{RemoteID: id}
}
