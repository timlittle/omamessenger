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
// whose stored sender disagrees with actorID first, as defence in
// depth behind a connector's own authorization check: a connector's
// own record of who sent a message can itself go stale, or be forged
// by a later message reusing the same id, in a way its own check
// alone cannot catch (see authorizedEdit's own comment).
func (in *Ingest) DeletedBy(ctx context.Context, accountID string, conversationRemoteIDs, remoteIDs []string, actorID string) {
	in.Deleted(ctx, accountID, conversationRemoteIDs, in.authorizedDeletes(ctx, accountID, conversationRemoteIDs, remoteIDs, actorID))
}

// authorizedDeletes keeps only the ids among remoteIDs whose stored
// sender, in any conversation named by conversationRemoteIDs, agrees
// with actorID. An id stored nowhere in that scope is kept regardless:
// DeleteMessages' own "not found" path drops it safely right after.
func (in *Ingest) authorizedDeletes(ctx context.Context, accountID string, conversationRemoteIDs, remoteIDs []string, actorID string) []string {
	allowed := make([]string, 0, len(remoteIDs))
	for _, id := range remoteIDs {
		if in.authorizedDelete(ctx, accountID, conversationRemoteIDs, id, actorID) {
			allowed = append(allowed, id)
		}
	}

	return allowed
}

// authorizedDelete reports whether actorID matches remoteID's stored
// sender in every conversation of conversationRemoteIDs that actually
// has it stored, logging and refusing on the first mismatch found.
func (in *Ingest) authorizedDelete(ctx context.Context, accountID string, conversationRemoteIDs []string, remoteID, actorID string) bool {
	for _, remote := range conversationRemoteIDs {
		conv, err := in.store.ConversationByRemote(ctx, accountID, remote)
		if err != nil {
			continue
		}

		existing, err := in.store.MessageByRemote(ctx, conv.ID, remoteID)
		if err != nil {
			continue
		}

		if !actorMatchesSender(actorID, existing) {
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

// actorMatchesSender reports whether actorID is who sent m. "self"
// matches any of this account's own messages, checked by m.Outgoing
// rather than m.SenderID: a message this account sent itself (see
// Commands.Send) is stored with no sender id of its own, while one a
// connector reports as this account's, echoed from another device,
// is stored with SenderID "self" (see the WhatsApp connector's
// message builder); Outgoing agrees with both.
func actorMatchesSender(actorID string, m domain.Message) bool {
	if actorID == "self" {
		return m.Outgoing
	}

	return m.SenderID == actorID
}
