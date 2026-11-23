package app

// blockreport.go implements Ingest.Blocked, split out of ingest.go to
// keep that file within the project's own line-length limit.

import (
	"context"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// Blocked records a direct conversation's contact being blocked or
// unblocked with the service - from another device, another client on
// the same account, or this account's own earlier request finally
// confirmed - publishing it only when it changed. A group ignores this:
// blocking applies to a direct chat's one contact only (see
// Commands.BlockContact), and nothing here can tell which member a
// service's own block notice for a group would even mean.
func (in *Ingest) Blocked(ctx context.Context, accountID, conversationRemoteID string, blocked bool) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil || conv.Kind != domain.KindDirect || conv.Blocked == blocked {
		return
	}

	if err := in.store.SetBlocked(ctx, conv.ID, blocked); err != nil {
		return
	}

	if _, err := in.events.publishConversation(ctx, conv.ID); err != nil {
		return
	}
}
