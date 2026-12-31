package store

// replyquote.go fills a reply's quote from the stored message it answers,
// only when that message is from the author the quote names.

import (
	"context"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// resolveReply fills a reply's quoted sender id, name and excerpt from
// the message it answers, when the caller did not already supply all
// three. The lookup is scoped to m's own conversation, since a remote
// id is only unique within one. A quote that can't be resolved keeps no
// sender id: the sender chose it, and a later name refresh would label
// the quote with that person's name.
func (s *Store) resolveReply(ctx context.Context, m domain.Message) domain.Message {
	if m.ReplyTo == nil || m.ReplyTo.RemoteID == "" {
		return m
	}
	if m.ReplyTo.SenderID != "" && m.ReplyTo.SenderName != "" && m.ReplyTo.Text != "" {
		return m
	}

	reply := *m.ReplyTo
	m.ReplyTo = &reply

	quoted, err := s.MessageByRemote(ctx, m.ConversationID, reply.RemoteID)
	// A sender can reuse an id this device never stored, so a quote that
	// names its author only matches a message from that author.
	if err != nil || (reply.SenderID != "" && quotedAuthor(quoted) != reply.SenderID) {
		reply.SenderID = ""
		return m
	}

	reply.SenderID = quotedAuthor(quoted)
	reply.SenderName = quoted.SenderName
	reply.Text = domain.Excerpt(quoted.Text)

	return m
}

// quotedAuthor is who a quote of m names: "self" for the user's own
// message, which, sent from this app, has no sender id of its own.
func quotedAuthor(m domain.Message) string {
	if m.Outgoing {
		return "self"
	}

	return m.SenderID
}
