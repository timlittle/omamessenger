package app

// deleteingest.go adds a stored-sender check in front of Ingest.Deleted,
// split out of ingest.go to stay under its own file-length limit.

import (
	"context"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

var _ connector.ActorDeleter = (*Ingest)(nil)

// DeletedBy is the same as Deleted, but drops any id among remoteIDs
// whose stored sender agrees with none of actorIDs first, as defence
// in depth behind a connector's own authorization check: a connector's
// own record of who sent a message can itself go stale, or be forged
// by a later message reusing the same id, in a way its own check
// alone cannot catch (see authorizedEdit's own comment). More than one
// id lets a genuine actor reported under a different address form
// than the message's own stored sender still agree (see
// connector.ActorDeleter's own doc comment).
func (in *Ingest) DeletedBy(ctx context.Context, accountID string, conversationRemoteIDs, remoteIDs []string, actorIDs []string) {
	in.Deleted(ctx, accountID, conversationRemoteIDs, in.authorizedDeletes(ctx, accountID, conversationRemoteIDs, remoteIDs, actorIDs))
}

// authorizedDeletes keeps only the ids among remoteIDs whose stored
// sender, in any conversation named by conversationRemoteIDs, agrees
// with one of actorIDs. An id stored nowhere in that scope is kept
// regardless: DeleteMessages' own "not found" path drops it safely
// right after.
func (in *Ingest) authorizedDeletes(ctx context.Context, accountID string, conversationRemoteIDs, remoteIDs []string, actorIDs []string) []string {
	allowed := make([]string, 0, len(remoteIDs))
	for _, id := range remoteIDs {
		if in.authorizedDelete(ctx, accountID, conversationRemoteIDs, id, actorIDs) {
			allowed = append(allowed, id)
		}
	}

	return allowed
}

// authorizedDelete reports whether one of actorIDs matches remoteID's
// stored sender in every conversation of conversationRemoteIDs that
// actually has it stored, logging and refusing on the first mismatch
// found.
func (in *Ingest) authorizedDelete(ctx context.Context, accountID string, conversationRemoteIDs []string, remoteID string, actorIDs []string) bool {
	for _, remote := range conversationRemoteIDs {
		conv, err := in.store.ConversationByRemote(ctx, accountID, remote)
		if err != nil {
			continue
		}

		existing, err := in.store.MessageByRemote(ctx, conv.ID, remoteID)
		if err != nil {
			continue
		}

		if !actorMatchesSender(actorIDs, existing) {
			in.logDroppedDelete()
			return false
		}
	}

	return true
}

// logDroppedDelete logs that a deletion was dropped for disagreeing
// with its message's stored sender, never the ids involved (see
// privacy.md).
func (in *Ingest) logDroppedDelete() {
	if in.logger != nil {
		in.logger.Printf("ingest: dropped delete (reason=sender mismatch)")
	}
}

// actorMatchesSender reports whether any of actorIDs is who sent m.
// "self" matches any of this account's own messages, checked by
// m.Outgoing rather than m.SenderID: a message this account sent
// itself (see Commands.Send) is stored with no sender id of its own,
// while one a connector reports as this account's, echoed from another
// device, is stored with SenderID "self" (see the WhatsApp connector's
// message builder); Outgoing agrees with both. More than one id lets a
// connector offer every address form it knows for the same genuine
// sender, since a service can report one person by more than one form
// depending on which of its own internal paths delivered a given
// message, and this package has no way to tell two such forms apart
// itself (see docs/decisions.md).
func actorMatchesSender(actorIDs []string, m domain.Message) bool {
	for _, id := range actorIDs {
		if id == "" {
			continue // never a real sender; m.SenderID can be "" too, but that is not this actor
		}
		if id == "self" {
			if m.Outgoing {
				return true
			}
			continue
		}
		if id == m.SenderID {
			return true
		}
	}

	return false
}
